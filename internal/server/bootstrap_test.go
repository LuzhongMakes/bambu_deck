package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFirstRunPassword(t *testing.T) {
	cfg := Config{AuthEnabled: true, AppRoot: t.TempDir()}
	if err := EnsureAdmin(&cfg); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(cfg.AppRoot, "data")
	initial, err := os.ReadFile(filepath.Join(dir, "initial-password.txt"))
	if err != nil {
		t.Fatal(err)
	}
	hash := loadDataEnv(filepath.Join(dir, ".env"))["AUTH_PASSWORD_HASH"]
	if hash != cfg.AuthPasswordHash || !verifyPassword(strings.TrimSpace(string(initial)), hash) {
		t.Fatal("credential does not match stored hash")
	}
	if err := os.Remove(filepath.Join(dir, "initial-password.txt")); err != nil {
		t.Fatal(err)
	}
	if err := EnsureAdmin(&cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "initial-password.txt")); !os.IsNotExist(err) {
		t.Fatal("recreated initial password")
	}
}
