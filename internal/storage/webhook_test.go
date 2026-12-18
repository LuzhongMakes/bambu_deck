package storage

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebhookTransitionsAndQueue(t *testing.T) {
	s := Store{DatabasePath: filepath.Join(t.TempDir(), "test.sqlite3")}
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(s.Initialize())
	const serial = "MOCK-90"
	check(s.AddManualPrinter(CommandPrinter{Serial: serial, Name: "Demo", Host: "192.0.2.5", Model: "P1S", AccessCode: "sample"}))
	c := HookConfig{Enabled: true, Completion: true, Faults: true, Endpoint: "http://127.0.0.1:8888/receive"}
	check(s.SaveHook(c))
	update := func(status string, code int, hms []any) {
		t.Helper()
		check(s.UpdatePrinterStatus(serial, map[string]any{"print": map[string]any{"gcode_state": status, "print_error": code, "hms": hms, "subtask_name": "demo"}}, "", "cloud", nil))
	}
	update("FINISH", 0, nil)
	update("RUNNING", 0, nil)
	update("PAUSE", 50364420, nil)
	update("PAUSE", 50364420, nil)
	update("RUNNING", 0, nil)
	update("PAUSE", 50364420, nil)
	update("RUNNING", 0, nil)
	update("FINISH", 0, nil)
	update("FINISH", 0, nil)
	fault := []any{map[string]any{"attr": 23, "code": 42}}
	update("IDLE", 0, fault)
	update("IDLE", 0, fault)
	_, rows, err := s.HookStatus()
	check(err)
	if len(rows) != 4 || rows[1].Kind != "print.completed" {
		t.Fatalf("unexpected events: %+v", rows)
	}
	_, d, err := s.NextHook()
	check(err)
	if strings.Contains(d.Body, serial) || !strings.Contains(d.Body, "50364420") {
		t.Fatal("incorrect payload")
	}
	check(s.FinishHook(d, "HTTP 503", false, true))
	_, d2, err := s.NextHook()
	check(err)
	if d.ID == d2.ID {
		t.Fatal("retry didn't back off")
	}
	check(s.FinishHook(d2, "HTTP 204", true, false))
	c.Endpoint += "2"
	check(s.SaveHook(c))
	_, _, err = s.NextHook()
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("pending event carried to different endpoint")
	}
}
