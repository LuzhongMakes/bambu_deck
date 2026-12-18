package cloudcamera

import (
	"errors"
	"runtime"
	"testing"
	"time"
)

func testEchoCommand(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("lifecycle test uses the POSIX cat command")
	}
	return "/bin/cat"
}

func TestManagerReusesWorkerForSameSerial(t *testing.T) {
	manager := NewManager(Config{BridgeCommand: testEchoCommand(t), MaxWorkers: 2, IdleTimeout: time.Minute})
	defer manager.Close()
	first, err := manager.GetOrStart("01ptest", map[string]any{"ttcode": "test"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.GetOrStart("01PTEST", map[string]any{"ttcode": "test"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("same serial started more than one worker")
	}
}

func TestManagerResetStopsActiveWorkersAndRemainsReusable(t *testing.T) {
	manager := NewManager(Config{BridgeCommand: testEchoCommand(t), MaxWorkers: 1, IdleTimeout: time.Minute})
	defer manager.Close()
	active, err := manager.GetOrStart("OLD", map[string]any{"ttcode": "test"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	active.Subscribe()
	if cleaned := manager.Reset(); len(cleaned) != 1 || cleaned[0] != "OLD" {
		t.Fatalf("unexpected reset result: %#v", cleaned)
	}
	if status := manager.Status("OLD"); status != nil {
		t.Fatalf("old worker remained after reset: %#v", status)
	}
	current, err := manager.GetOrStart("NEW", map[string]any{"ttcode": "test"}, 1)
	if err != nil {
		t.Fatalf("manager was not reusable after reset: %v", err)
	}
	if current.serial != "NEW" {
		t.Fatalf("unexpected current worker: %s", current.serial)
	}
}

func TestManagerDoesNotEvictActiveViewer(t *testing.T) {
	manager := NewManager(Config{BridgeCommand: testEchoCommand(t), MaxWorkers: 1, IdleTimeout: time.Minute})
	defer manager.Close()
	active, err := manager.GetOrStart("ACTIVE", map[string]any{"ttcode": "test"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	active.Subscribe()
	defer active.Unsubscribe()
	if _, err := manager.GetOrStart("OTHER", map[string]any{"ttcode": "test"}, 1); !errors.Is(err, ErrCapacity) {
		t.Fatalf("expected capacity error, got %v", err)
	}
}
