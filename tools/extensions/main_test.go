package main

import (
	"os"
	"testing"
)

func TestInstallRollsBackOnUnmanagedDirectory(t *testing.T) {
	b := build{app: t.TempDir(), kinds: []string{"cloud-print", "cloud-camera"}, replace: true}
	work := t.TempDir()
	for _, kind := range b.kinds {
		for _, dir := range []string{work, b.app} {
			if err := os.Mkdir(join(dir, kind), 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	saved := join(b.app, "cloud-print", ".deck-local")
	if err := os.WriteFile(saved, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := b.install(work); err == nil {
		t.Fatal("unmanaged directory was replaced")
	}
	if data, err := os.ReadFile(saved); err != nil || string(data) != "old" {
		t.Fatal("previous print bridge was not restored")
	}
	if file(join(b.app, "cloud-camera", ".deck-local")) {
		t.Fatal("unmanaged directory changed")
	}
}
