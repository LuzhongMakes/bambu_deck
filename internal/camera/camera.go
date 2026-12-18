package camera

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

const maxFrameSize = 20 << 20

type Connector interface {
	Connect(context.Context, string, string) (io.ReadCloser, error)
}

type TLSConnector struct {
	DialTimeout time.Duration
}

func (c TLSConnector) Connect(ctx context.Context, host string, accessCode string) (io.ReadCloser, error) {
	timeout := c.DialTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialer := &net.Dialer{Timeout: timeout}
	raw, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, "6000"))
	if err != nil {
		return nil, err
	}
	tlsConn := tls.Client(raw, &tls.Config{InsecureSkipVerify: true}) // P1S uses a device-local self-signed certificate.
	if deadline, ok := ctx.Deadline(); ok {
		_ = tlsConn.SetDeadline(deadline)
	}
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	_ = tlsConn.SetDeadline(time.Time{})
	if _, err := tlsConn.Write(BuildAuth(accessCode)); err != nil {
		_ = tlsConn.Close()
		return nil, err
	}
	return tlsConn, nil
}

func BuildAuth(accessCode string) []byte {
	auth := make([]byte, 80)
	binary.LittleEndian.PutUint32(auth[0:4], 0x40)
	binary.LittleEndian.PutUint32(auth[4:8], 0x3000)
	copy(auth[16:48], []byte("bblp"))
	copy(auth[48:80], []byte(accessCode))
	return auth
}

type Status struct {
	Serial      string  `json:"serial"`
	Host        string  `json:"host"`
	Running     bool    `json:"running"`
	LastError   string  `json:"last_error"`
	LastFrameAt float64 `json:"last_frame_at"`
	HasFrame    bool    `json:"has_frame"`
}

type Worker struct {
	serial     string
	host       string
	accessCode string
	connector  Connector
	retryDelay time.Duration

	mu        sync.RWMutex
	frame     []byte
	frameAt   float64
	lastError string
	running   bool
	started   bool
	active    io.ReadCloser
	notify    chan struct{}
	cancel    context.CancelFunc
	done      chan struct{}
	startOnce sync.Once
}

func newWorker(serial string, host string, accessCode string, connector Connector) *Worker {
	return &Worker{
		serial: strings.ToUpper(strings.TrimSpace(serial)), host: strings.TrimSpace(host), accessCode: accessCode,
		connector: connector, retryDelay: 2 * time.Second, notify: make(chan struct{}), done: make(chan struct{}),
	}
}

func (w *Worker) Start() {
	w.startOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		w.mu.Lock()
		w.cancel = cancel
		w.started = true
		w.mu.Unlock()
		go w.run(ctx)
	})
}

func (w *Worker) Stop() {
	w.mu.RLock()
	started := w.started
	cancel := w.cancel
	active := w.active
	w.mu.RUnlock()
	if !started {
		return
	}
	if cancel != nil {
		cancel()
	}
	if active != nil {
		_ = active.Close()
	}
	<-w.done
}

func (w *Worker) Snapshot() ([]byte, float64) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return append([]byte(nil), w.frame...), w.frameAt
}

func (w *Worker) WaitAfter(ctx context.Context, after float64) ([]byte, float64, error) {
	for {
		w.mu.RLock()
		frame := append([]byte(nil), w.frame...)
		frameAt := w.frameAt
		notify := w.notify
		lastError := w.lastError
		w.mu.RUnlock()
		if len(frame) > 0 && frameAt > after {
			return frame, frameAt, nil
		}
		select {
		case <-ctx.Done():
			if lastError != "" {
				return nil, frameAt, fmt.Errorf("%s", lastError)
			}
			return nil, frameAt, ctx.Err()
		case <-notify:
		}
	}
}

func (w *Worker) Status() Status {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return Status{
		Serial: w.serial, Host: w.host, Running: w.running, LastError: w.lastError,
		LastFrameAt: w.frameAt, HasFrame: len(w.frame) > 0,
	}
}

func (w *Worker) run(ctx context.Context) {
	defer close(w.done)
	w.setRunning(true)
	defer w.setRunning(false)
	for ctx.Err() == nil {
		stream, err := w.connector.Connect(ctx, w.host, w.accessCode)
		if err == nil {
			w.mu.Lock()
			w.active = stream
			w.mu.Unlock()
			streamDone := make(chan struct{})
			go func() {
				select {
				case <-ctx.Done():
					_ = stream.Close()
				case <-streamDone:
				}
			}()
			err = w.readFrames(ctx, stream)
			close(streamDone)
			_ = stream.Close()
			w.mu.Lock()
			if w.active == stream {
				w.active = nil
			}
			w.mu.Unlock()
		}
		if ctx.Err() != nil {
			return
		}
		w.setError(err)
		timer := time.NewTimer(w.retryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (w *Worker) readFrames(ctx context.Context, stream io.Reader) error {
	for ctx.Err() == nil {
		header := make([]byte, 16)
		if _, err := io.ReadFull(stream, header); err != nil {
			return err
		}
		size := int(header[0]) | int(header[1])<<8 | int(header[2])<<16
		if size <= 0 || size > maxFrameSize {
			return fmt.Errorf("摄像头帧长度异常 %d", size)
		}
		frame := make([]byte, size)
		if _, err := io.ReadFull(stream, frame); err != nil {
			return err
		}
		if len(frame) < 4 || frame[0] != 0xff || frame[1] != 0xd8 || frame[len(frame)-2] != 0xff || frame[len(frame)-1] != 0xd9 {
			continue
		}
		w.setFrame(frame)
	}
	return ctx.Err()
}

func (w *Worker) setFrame(frame []byte) {
	w.mu.Lock()
	w.frame = append(w.frame[:0], frame...)
	w.frameAt = float64(time.Now().UnixNano()) / 1e9
	w.lastError = ""
	close(w.notify)
	w.notify = make(chan struct{})
	w.mu.Unlock()
}

func (w *Worker) setError(err error) {
	if err == nil {
		return
	}
	w.mu.Lock()
	w.lastError = err.Error()
	close(w.notify)
	w.notify = make(chan struct{})
	w.mu.Unlock()
}

func (w *Worker) setRunning(running bool) {
	w.mu.Lock()
	w.running = running
	w.mu.Unlock()
}

type Manager struct {
	mu        sync.Mutex
	workers   map[string]*Worker
	connector Connector
}

func NewManager(connector Connector) *Manager {
	if connector == nil {
		connector = TLSConnector{}
	}
	return &Manager{workers: map[string]*Worker{}, connector: connector}
}

func (m *Manager) GetOrStart(serial string, host string, accessCode string) *Worker {
	serial = strings.ToUpper(strings.TrimSpace(serial))
	m.mu.Lock()
	worker := m.workers[serial]
	if worker != nil && (worker.host != strings.TrimSpace(host) || worker.accessCode != accessCode) {
		delete(m.workers, serial)
		m.mu.Unlock()
		worker.Stop()
		m.mu.Lock()
		worker = nil
	}
	if worker == nil {
		worker = newWorker(serial, host, accessCode, m.connector)
		m.workers[serial] = worker
	}
	m.mu.Unlock()
	worker.Start()
	return worker
}

func (m *Manager) Status() []Status {
	m.mu.Lock()
	workers := make([]*Worker, 0, len(m.workers))
	for _, worker := range m.workers {
		workers = append(workers, worker)
	}
	m.mu.Unlock()
	result := make([]Status, 0, len(workers))
	for _, worker := range workers {
		result = append(result, worker.Status())
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Serial < result[j].Serial })
	return result
}

func (m *Manager) StopAll() {
	m.mu.Lock()
	workers := make([]*Worker, 0, len(m.workers))
	for _, worker := range m.workers {
		workers = append(workers, worker)
	}
	m.workers = map[string]*Worker{}
	m.mu.Unlock()
	for _, worker := range workers {
		worker.Stop()
	}
}
