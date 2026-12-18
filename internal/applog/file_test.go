package applog

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRotatingFileCreatesDirectoryAndRotates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "bambu-deck-go.log")
	w, err := Open(path, 8, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("123456\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("abcdef\n")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != "abcdef\n" || string(backup) != "123456\n" {
		t.Fatalf("unexpected rotated logs: current=%q backup=%q", current, backup)
	}
}

func TestRotatingFileValidatesLimitsAndClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	if _, err := Open(path, 0, 1); err == nil {
		t.Fatal("expected max size validation")
	}
	if _, err := Open(path, 10, -1); err == nil {
		t.Fatal("expected backup count validation")
	}
	w, err := Open(path, 10, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("closed")); err == nil {
		t.Fatal("expected write after close to fail")
	}
}
