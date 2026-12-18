package cloudcamera

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

var ErrCapacity = errors.New("cloud camera worker capacity reached")

type Config struct {
	AppRoot         string
	BridgeCommand   string
	MaxWorkers      int
	IdleTimeout     time.Duration
	FailureCooldown time.Duration
}

type Status struct {
	Serial       string  `json:"serial"`
	State        string  `json:"state"`
	Running      bool    `json:"running"`
	HasFrame     bool    `json:"has_frame"`
	FrameVersion uint64  `json:"frame_version"`
	ViewerCount  int     `json:"viewer_count"`
	Priority     int     `json:"priority"`
	StartedAt    float64 `json:"started_at"`
	LastFrameAt  float64 `json:"last_frame_at"`
	LastAccessAt float64 `json:"last_access_at"`
	FailedAt     float64 `json:"failed_at"`
	Error        string  `json:"error"`
}

type Worker struct {
	cfg        Config
	serial     string
	raw        map[string]any
	command    []string
	mu         sync.Mutex
	cancel     context.CancelFunc
	done       chan struct{}
	frame      []byte
	version    uint64
	state      string
	errText    string
	viewers    int
	priority   int
	started    time.Time
	lastFrame  time.Time
	lastAccess time.Time
	failedAt   time.Time
}

type Manager struct {
	cfg     Config
	mu      sync.Mutex
	workers map[string]*Worker
	stop    chan struct{}
	done    chan struct{}
}

func NewManager(cfg Config) *Manager {
	if cfg.MaxWorkers < 1 {
		cfg.MaxWorkers = 3
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 60 * time.Second
	}
	if cfg.FailureCooldown <= 0 {
		cfg.FailureCooldown = 20 * time.Second
	}
	m := &Manager{cfg: cfg, workers: map[string]*Worker{}, stop: make(chan struct{}), done: make(chan struct{})}
	go m.reapLoop()
	return m
}

func (m *Manager) reapLoop() {
	defer close(m.done)
	interval := m.cfg.IdleTimeout / 2
	if interval < 2*time.Second {
		interval = 2 * time.Second
	}
	if interval > 10*time.Second {
		interval = 10 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			m.Cleanup(false)
		case <-m.stop:
			return
		}
	}
}

func (m *Manager) GetOrStart(serial string, raw map[string]any, priority int) (*Worker, error) {
	serial = strings.ToUpper(strings.TrimSpace(serial))
	m.Cleanup(false)
	m.mu.Lock()
	var stale *Worker
	if existing := m.workers[serial]; existing != nil {
		status := existing.Status()
		if status.State != "failed" || time.Since(time.UnixMilli(int64(status.FailedAt*1000))) < m.cfg.FailureCooldown {
			existing.Touch(priority)
			m.mu.Unlock()
			return existing, nil
		}
		delete(m.workers, serial)
		stale = existing
	}
	var evicted *Worker
	if len(m.workers) >= m.cfg.MaxWorkers {
		evicted = m.evictionCandidateLocked(priority)
		if evicted == nil {
			m.mu.Unlock()
			return nil, fmt.Errorf("%w: %d", ErrCapacity, m.cfg.MaxWorkers)
		}
		delete(m.workers, evicted.serial)
	}
	command := ResolveBridgeCommand(m.cfg.AppRoot, m.cfg.BridgeCommand)
	if len(command) == 0 {
		m.mu.Unlock()
		return nil, errors.New("云摄像头 bridge 或底层库未配置")
	}
	worker := newWorker(m.cfg, serial, raw, command, priority)
	m.workers[serial] = worker
	m.mu.Unlock()
	if stale != nil {
		stale.Stop()
	}
	if evicted != nil {
		evicted.Stop()
	}
	worker.Start()
	return worker, nil
}

func (m *Manager) evictionCandidateLocked(requestedPriority int) *Worker {
	candidates := make([]*Worker, 0, len(m.workers))
	for _, worker := range m.workers {
		status := worker.Status()
		if status.ViewerCount == 0 && status.Priority <= requestedPriority {
			candidates = append(candidates, worker)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		left, right := candidates[i].Status(), candidates[j].Status()
		if left.Priority != right.Priority {
			return left.Priority < right.Priority
		}
		return left.LastAccessAt < right.LastAccessAt
	})
	if len(candidates) == 0 {
		return nil
	}
	return candidates[0]
}

func (m *Manager) Restart(serial string, raw map[string]any) (*Worker, error) {
	serial = strings.ToUpper(strings.TrimSpace(serial))
	m.mu.Lock()
	old := m.workers[serial]
	delete(m.workers, serial)
	m.mu.Unlock()
	if old != nil {
		old.Stop()
	}
	return m.GetOrStart(serial, raw, 1)
}

func (m *Manager) Status(serial string) any {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(serial) != "" {
		if worker := m.workers[strings.ToUpper(strings.TrimSpace(serial))]; worker != nil {
			return worker.Status()
		}
		return nil
	}
	result := make([]Status, 0, len(m.workers))
	for _, worker := range m.workers {
		result = append(result, worker.Status())
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Serial < result[j].Serial })
	return result
}

func (m *Manager) Cleanup(forceIdle bool) []string {
	now := time.Now()
	stale := []*Worker{}
	m.mu.Lock()
	for serial, worker := range m.workers {
		status := worker.Status()
		lastAccess := time.UnixMilli(int64(status.LastAccessAt * 1000))
		if status.ViewerCount == 0 && (forceIdle || now.Sub(lastAccess) >= m.cfg.IdleTimeout) {
			delete(m.workers, serial)
			stale = append(stale, worker)
		}
	}
	m.mu.Unlock()
	cleaned := make([]string, 0, len(stale))
	for _, worker := range stale {
		cleaned = append(cleaned, worker.serial)
		worker.Stop()
	}
	return cleaned
}

func (m *Manager) Reset() []string {
	m.mu.Lock()
	workers := make([]*Worker, 0, len(m.workers))
	for _, worker := range m.workers {
		workers = append(workers, worker)
	}
	m.workers = map[string]*Worker{}
	m.mu.Unlock()

	cleaned := make([]string, 0, len(workers))
	for _, worker := range workers {
		cleaned = append(cleaned, worker.serial)
		worker.Stop()
	}
	sort.Strings(cleaned)
	return cleaned
}

func (m *Manager) Close() {
	select {
	case <-m.stop:
	default:
		close(m.stop)
	}
	m.Reset()
	<-m.done
}

func newWorker(cfg Config, serial string, raw map[string]any, command []string, priority int) *Worker {
	copyRaw := map[string]any{}
	for key, value := range raw {
		copyRaw[key] = value
	}
	copyRaw["serial"] = serial
	now := time.Now()
	return &Worker{
		cfg: cfg, serial: serial, raw: copyRaw, command: command, done: make(chan struct{}),
		state: "idle", priority: priority, lastAccess: now,
	}
}

func (w *Worker) Start() {
	w.mu.Lock()
	if w.state == "connecting" || w.state == "streaming" {
		w.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.state = "connecting"
	w.errText = ""
	w.started = time.Now()
	w.lastAccess = w.started
	w.mu.Unlock()
	go w.run(ctx)
}

func (w *Worker) run(ctx context.Context) {
	defer close(w.done)
	payload, err := json.Marshal(w.raw)
	if err != nil {
		w.fail(err)
		return
	}
	cmd := exec.CommandContext(ctx, w.command[0], w.command[1:]...)
	cmd.Stdin = bytes.NewReader(payload)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		w.fail(err)
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		w.fail(err)
		return
	}
	if err := cmd.Start(); err != nil {
		w.fail(err)
		return
	}
	go func() {
		scanner := bufio.NewScanner(stderr)
		scanner.Buffer(make([]byte, 4096), 1024*1024)
		for scanner.Scan() {
			if message := strings.TrimSpace(scanner.Text()); message != "" {
				log.Printf("cloud camera bridge [%s]: %s", w.serial, message)
			}
		}
	}()
	parser := &mjpegParser{}
	buffer := make([]byte, 8192)
	for {
		n, readErr := stdout.Read(buffer)
		if n > 0 {
			for _, frame := range parser.Feed(buffer[:n]) {
				w.publish(frame)
			}
		}
		if readErr != nil {
			if readErr != io.EOF && ctx.Err() == nil {
				w.fail(readErr)
			}
			break
		}
	}
	waitErr := cmd.Wait()
	if ctx.Err() == nil {
		if waitErr != nil {
			w.fail(waitErr)
		} else {
			w.fail(errors.New("cloud camera bridge 已退出"))
		}
	} else {
		w.mu.Lock()
		w.state = "stopped"
		w.mu.Unlock()
	}
}

func (w *Worker) publish(frame []byte) {
	w.mu.Lock()
	w.frame = append(w.frame[:0], frame...)
	w.version++
	w.lastFrame = time.Now()
	w.lastAccess = w.lastFrame
	w.state = "streaming"
	w.errText = ""
	w.mu.Unlock()
}

func (w *Worker) fail(err error) {
	w.mu.Lock()
	w.state = "failed"
	w.errText = err.Error()
	w.failedAt = time.Now()
	w.mu.Unlock()
}

func (w *Worker) Touch(priority int) {
	w.mu.Lock()
	if priority > w.priority {
		w.priority = priority
	}
	w.lastAccess = time.Now()
	w.mu.Unlock()
}

func (w *Worker) Subscribe() {
	w.mu.Lock()
	w.viewers++
	w.priority = 1
	w.lastAccess = time.Now()
	w.mu.Unlock()
}

func (w *Worker) Unsubscribe() {
	w.mu.Lock()
	if w.viewers > 0 {
		w.viewers--
	}
	if w.viewers == 0 {
		w.priority = 0
	}
	w.lastAccess = time.Now()
	w.mu.Unlock()
}

func (w *Worker) WaitNext(ctx context.Context, after uint64, timeout time.Duration) ([]byte, uint64, Status) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		w.mu.Lock()
		status := w.statusLocked()
		if w.version > after {
			frame := append([]byte(nil), w.frame...)
			version := w.version
			w.lastAccess = time.Now()
			w.mu.Unlock()
			return frame, version, status
		}
		if status.State == "failed" || status.State == "stopped" {
			w.mu.Unlock()
			return nil, after, status
		}
		w.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, after, w.Status()
		case <-deadline.C:
			return nil, after, w.Status()
		case <-ticker.C:
		}
	}
}

func (w *Worker) Stop() {
	w.mu.Lock()
	cancel := w.cancel
	state := w.state
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if state != "idle" {
		select {
		case <-w.done:
		case <-time.After(3 * time.Second):
		}
	}
	w.mu.Lock()
	w.state = "stopped"
	w.mu.Unlock()
}

func (w *Worker) Status() Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.statusLocked()
}

func (w *Worker) statusLocked() Status {
	return Status{
		Serial: w.serial, State: w.state, Running: w.state == "connecting" || w.state == "streaming",
		HasFrame: len(w.frame) > 0, FrameVersion: w.version, ViewerCount: w.viewers, Priority: w.priority,
		StartedAt: unixSeconds(w.started), LastFrameAt: unixSeconds(w.lastFrame), LastAccessAt: unixSeconds(w.lastAccess),
		FailedAt: unixSeconds(w.failedAt), Error: w.errText,
	}
}

func unixSeconds(value time.Time) float64 {
	if value.IsZero() {
		return 0
	}
	return float64(value.UnixMilli()) / 1000
}

type mjpegParser struct {
	buffer []byte
}

func (p *mjpegParser) Feed(chunk []byte) [][]byte {
	p.buffer = append(p.buffer, chunk...)
	frames := [][]byte{}
	for {
		start := bytes.Index(p.buffer, []byte{0xff, 0xd8})
		if start < 0 {
			if len(p.buffer) > 1 {
				p.buffer = append([]byte(nil), p.buffer[len(p.buffer)-1:]...)
			}
			break
		}
		if start > 0 {
			p.buffer = p.buffer[start:]
		}
		endOffset := bytes.Index(p.buffer[2:], []byte{0xff, 0xd9})
		if endOffset < 0 {
			break
		}
		end := endOffset + 4
		frames = append(frames, append([]byte(nil), p.buffer[:end]...))
		p.buffer = p.buffer[end:]
	}
	if len(p.buffer) > 32*1024*1024 {
		p.buffer = nil
	}
	return frames
}

func ResolveBridgeCommand(appRoot, configured string) []string {
	configured = strings.TrimSpace(configured)
	if fileExists(configured) {
		return []string{configured}
	}
	if fields := strings.Fields(configured); len(fields) > 0 {
		return fields
	}
	name := "cloud-camera-bridge"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, candidate := range []string{
		filepath.Join(appRoot, "cloud-camera", name),
		filepath.Join(appRoot, "dist", name),
	} {
		if fileExists(candidate) {
			return []string{candidate}
		}
	}
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
