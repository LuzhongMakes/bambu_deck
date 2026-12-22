package server

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const maxBatchInterval = 1800

// Own one dispatch lane for this service. A second tab (including a legacy
// immediate client) must not interleave starts with an active batch.
type batchLane struct {
	mu       sync.Mutex
	jobID    int64
	stop     chan struct{}
	queue    []*queuedBatch
	cooldown time.Time
	closed   bool
	cancel   context.CancelFunc
	drained  chan struct{}
}

func (b *batchLane) acquire() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed || b.stop != nil {
		return false
	}
	b.stop = make(chan struct{})
	return true
}

func (b *batchLane) bind(id int64) <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.jobID = id
	return b.stop
}

func (b *batchLane) release() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.jobID, b.stop = 0, nil
}

func (b *batchLane) stopPending(id int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if id <= 0 || b.jobID != id || b.stop == nil {
		return false
	}
	select {
	case <-b.stop:
	default:
		close(b.stop)
	}
	return true
}

func (s *Server) handleStopBatch(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		removed, removeErr := s.removeWaiting(id)
		if removeErr != nil {
			s.writeJSON(w, 500, map[string]any{"ok": false, "detail": "取消记录保存失败"})
			return
		}
		if removed {
			s.writeJSON(w, 200, map[string]any{"ok": true})
			return
		}
	}
	if err != nil || !s.batch.stopPending(id) {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "detail": "该批次已结束或不存在"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// Wait BEFORE reloading printer state, never before the first or after the
// last target. A monotonic deadline avoids countdown drift on slow clients.
func waitBatchTurn(ctx context.Context, stop <-chan struct{}, due time.Time, tick func(int) error) (bool, error) {
	for {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-stop:
			return false, nil
		default:
		}
		left := time.Until(due)
		if left <= 0 {
			return true, nil
		}
		seconds := int((left + time.Second - 1) / time.Second)
		if err := tick(seconds); err != nil {
			return false, err
		}
		next := due.Add(-time.Duration(seconds-1) * time.Second)
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-stop:
			return false, nil
		case <-time.After(time.Until(next)):
		}
	}
}
