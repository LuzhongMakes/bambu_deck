package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"os"
	"time"
)

const queueCapacity = 12

// A single worker owns the lane until the FIFO drains. Keep plans, not whole
// plates, in memory while waiting. Only the worker reloads a verified file.
type queuedBatch struct {
	id        int64
	plan      batchPrintExecution
	digest    [sha256.Size]byte
	current   int
	stage     string
	remaining int
}

func (s *Server) enqueueDispatch(w http.ResponseWriter, r *http.Request, versionID int64) {
	plan, status, err := s.prepareBatchPrintExecution(r, versionID)
	if err != nil {
		s.writeJSON(w, status, map[string]any{"ok": false, "detail": err.Error()})
		return
	}
	plan.background = true
	plan.requestData["background"] = true
	plan.owner, err = s.store.BatchAccount()
	if err != nil {
		s.writeJSON(w, 409, map[string]any{"ok": false, "detail": "无法确认当前账号"})
		return
	}
	for _, item := range plan.items {
		if err = s.store.CheckBatchTarget(plan.owner, stringValue(item["serial"])); err != nil {
			s.writeJSON(w, 409, map[string]any{"ok": false, "detail": err.Error()})
			return
		}
	}
	q := &queuedBatch{plan: plan, digest: sha256.Sum256(plan.raw)}
	q.plan.raw = nil
	// Do not retain model history (including old command results) in the FIFO.
	q.plan.model = map[string]any{"id": plan.model["id"], "name": plan.model["name"]}
	if err = s.queueBatch(r.Context(), q); err != nil {
		s.writeJSON(w, 409, map[string]any{"ok": false, "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "id": q.id})
}

func (s *Server) queueBatch(request context.Context, q *queuedBatch) error {
	b := &s.batch
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || len(b.queue) == 0 && b.stop != nil {
		return errors.New("服务正在关闭或有前台批次运行，请稍后再试")
	}
	if len(b.queue) >= queueCapacity {
		return errors.New("后台队列已满，请稍后再试")
	}
	occupied := map[string]bool{}
	for _, prev := range b.queue {
		for _, item := range prev.plan.items {
			occupied[stringValue(item["serial"])] = true
		}
	}
	for _, item := range q.plan.items {
		if occupied[stringValue(item["serial"])] {
			return errors.New("设备已在后台队列中，请先查看下发队列")
		}
	}
	if err := request.Err(); err != nil {
		return err
	}
	job, err := s.createBatchJob(q.plan)
	if err != nil {
		return errors.New("无法保存下发任务，请检查模型与数据库")
	}
	q.plan.job = job
	q.id = mustNumericID(job["id"])
	b.queue = append(b.queue, q)
	if len(b.queue) == 1 {
		ctx, cancel := context.WithCancel(context.Background())
		b.cancel = cancel
		b.drained = make(chan struct{})
		b.activate()
		go s.dispatchWorker(ctx)
	}
	return nil
}

// Called with the lane locked, so a stop can never be lost between batches.
func (b *batchLane) activate() {
	b.jobID = b.queue[0].id
	b.stop = make(chan struct{})
	b.queue[0].plan.floor = b.cooldown
}

func (b *batchLane) recordCooldown(due time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if due.After(b.cooldown) {
		b.cooldown = due
	}
}

func (s *Server) dispatchWorker(ctx context.Context) {
	b := &s.batch
	for {
		b.mu.Lock()
		q := b.queue[0]
		b.mu.Unlock()
		if err := s.processQueued(ctx, q); err != nil {
			// No automatic retries, including when the file has changed or disappeared.
			_ = s.store.InterruptModelPrintJob(q.id)
		}
		b.mu.Lock()
		b.queue[0] = nil
		b.queue = b.queue[1:]
		if len(b.queue) == 0 {
			b.cancel()
			b.cancel = nil
			b.jobID = 0
			b.stop = nil
			close(b.drained)
			b.mu.Unlock()
			return
		}
		b.activate()
		b.mu.Unlock()
	}
}

func (s *Server) processQueued(ctx context.Context, q *queuedBatch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	plan := q.plan
	raw, err := os.ReadFile(plan.filePath)
	if err != nil || sha256.Sum256(raw) != q.digest {
		return errors.New("模型文件不存在或已变更")
	}
	plan.raw = raw
	_, err = s.runBatchPrint(ctx, plan, func(e map[string]any) error {
		b := &s.batch
		b.mu.Lock()
		defer b.mu.Unlock()
		q.stage = stringValue(e["event"])
		q.current, _ = e["index"].(int)
		q.remaining, _ = e["remaining_seconds"].(int)
		return ctx.Err()
	})
	return err
}

func (s *Server) removeWaiting(id int64) (bool, error) {
	b := &s.batch
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, q := range b.queue {
		if i == 0 || q.id != id {
			continue
		}
		if err := s.store.CancelPendingModelPrintItems(id); err != nil {
			return false, err
		}
		b.queue = append(b.queue[:i], b.queue[i+1:]...)
		return true, nil
	}
	return false, nil
}

func (b *batchLane) shutdown() {
	b.mu.Lock()
	b.closed = true
	if b.cancel == nil {
		b.mu.Unlock()
		return
	}
	b.cancel()
	done := b.drained
	b.mu.Unlock()
	select {
	case <-done:
	case <-time.After(4 * time.Second):
	}
}

func (s *Server) handleDispatchQueue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	jobs, err := s.store.DispatchQueue()
	if err != nil {
		s.writeJSON(w, 500, map[string]any{"ok": false, "detail": "读取后台队列失败"})
		return
	}
	b := &s.batch
	b.mu.Lock()
	if len(b.queue) > 0 {
		q := b.queue[0]
		for i := range jobs {
			j := &jobs[i]
			if j.ID != q.id || j.Status != "queued" {
				continue
			}
			j.Status = "running"
			j.Stage = q.stage
			j.Current = q.current
			j.Remaining = q.remaining
			select {
			case <-b.stop:
				j.Stopping = true
			default:
			}
		}
	}
	b.mu.Unlock()
	s.writeJSON(w, 200, map[string]any{"ok": true, "jobs": jobs})
}
