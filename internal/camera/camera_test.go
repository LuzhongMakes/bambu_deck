package camera

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"sync"
	"testing"
	"time"
)

type blockingStream struct {
	*io.PipeReader
}

type fakeConnector struct {
	mu     sync.Mutex
	stream io.ReadCloser
	calls  int
}

func (f *fakeConnector) Connect(context.Context, string, string) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.stream, nil
}

func TestBuildAuthAndWorkerFrameLifecycle(t *testing.T) {
	auth := BuildAuth("12345678")
	if len(auth) != 80 || binary.LittleEndian.Uint32(auth[:4]) != 0x40 || string(bytes.TrimRight(auth[16:48], "\x00")) != "bblp" || string(bytes.TrimRight(auth[48:], "\x00")) != "12345678" {
		t.Fatalf("unexpected auth frame: %#v", auth)
	}
	reader, writer := io.Pipe()
	connector := &fakeConnector{stream: &blockingStream{reader}}
	manager := NewManager(connector)
	defer manager.StopAll()
	worker := manager.GetOrStart("01ptest", "192.168.1.2", "12345678")
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 1, 2, 3, 0xff, 0xd9}
	header := make([]byte, 16)
	header[0] = byte(len(jpeg))
	go func() {
		_, _ = writer.Write(append(header, jpeg...))
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	frame, frameAt, err := worker.WaitAfter(ctx, 0)
	if err != nil || !bytes.Equal(frame, jpeg) || frameAt <= 0 {
		t.Fatalf("unexpected frame: %x at=%f err=%v", frame, frameAt, err)
	}
	status := worker.Status()
	if status.Serial != "01PTEST" || !status.Running || !status.HasFrame || status.LastError != "" {
		t.Fatalf("unexpected status: %#v", status)
	}
	_ = writer.Close()
}
