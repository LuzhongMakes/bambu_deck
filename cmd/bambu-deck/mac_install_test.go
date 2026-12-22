package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bambu-deck-go/internal/server"
)

func TestMacInstallSelection(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const bin = "BambuDeckLauncher.app/Contents/MacOS/bambu-deck"
	write := func(root, name, content string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pkg := func(name, version string) string {
		root := filepath.Join(base, name)
		write(root, bin, version)
		for _, name := range []string{"static/element-ui/.vite/manifest.json", "static/h5/index.html", "slicer/slicer_worker.py", "slicer/bambu_studio_slice.py"} {
			write(root, name, "fixture")
		}
		return root
	}
	transient := pkg("AppTranslocation/UUID/d", "new")
	exe := filepath.Join(transient, bin)
	good := pkg("实际安装 目录", "new")
	old := pkg("old", "previous")
	blocked := pkg("blocked", "new")
	write(blocked, "data", "not a directory")
	write(good, "data/.env", "BAMBU_DECK_PORT=17341\n")
	write(good, "data/launcher.json", `{"Mode":"local","Port":17342}`)
	t.Setenv("BAMBU_DECK_PORT", "")
	t.Setenv("DATABASE_PATH", "")
	t.Run("retry then reuse selected settings", func(t *testing.T) {
		choices := []string{transient, base, old, blocked, good}
		reasons := []string{"只读", "原始", "完整", "不匹配", "无法写入"}
		i := 0
		got := resolveMacInstall(transient, exe, func(msg string) string {
			if i >= len(choices) || !strings.Contains(msg, reasons[i]) {
				t.Fatalf("unexpected prompt %d: %s", i, msg)
			}
			i++
			return choices[i-1]
		})
		if got != good || i != len(choices) {
			t.Fatalf("root=%q prompts=%d", got, i)
		}
		cfg := server.ConfigFromRoot(got)
		if cfg.Port != "17341" || cfg.DatabasePath != filepath.Join(good, "data", "bambu_deck.sqlite3") || newController(cfg).read(-1).Network.Port != 17342 {
			t.Fatal("selected install settings not applied")
		}
	})
	t.Run("cancel never falls back", func(t *testing.T) {
		if resolveMacInstall(transient, exe, func(string) string { return "" }) != "" {
			t.Fatal("cancel fell back to another installation")
		}
		for _, root := range []string{transient, old, base} {
			if _, err := os.Stat(filepath.Join(root, "data")); !os.IsNotExist(err) {
				t.Fatal("unexpected data directory")
			}
		}
	})
	t.Run("normal installation skips dialog", func(t *testing.T) {
		if resolveMacInstall(good, filepath.Join(good, bin), func(string) string { t.Fatal("unexpected picker"); return "" }) != good {
			t.Fatal("normal root changed")
		}
	})
}
