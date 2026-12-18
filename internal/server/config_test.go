package server

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverAppRootFromCompiledBinaryDirectory(t *testing.T) {
	root := t.TempDir()
	for _, directory := range []string{filepath.Join("cmd", "bambu-deck"), filepath.Join("bin")} {
		if err := os.MkdirAll(filepath.Join(root, directory), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	actual := discoverAppRoot(filepath.Join(root, "bin"))
	if actual != root {
		t.Fatalf("expected %q, got %q", root, actual)
	}
}

func TestDiscoverAppRootPrefersWorkingProject(t *testing.T) {
	workingRoot := t.TempDir()
	executableRoot := t.TempDir()
	for _, root := range []string{workingRoot, executableRoot} {
		if err := os.MkdirAll(filepath.Join(root, "cmd"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "cmd", "bambu-deck"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	actual := discoverAppRoot(workingRoot, filepath.Join(executableRoot, "bin"))
	if actual != workingRoot {
		t.Fatalf("expected working root %q, got %q", workingRoot, actual)
	}
}

func TestConfigFromDataEnv(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "static", "element-ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "data", ".env"), []byte("AUTH_USERNAME=env_admin\nAUTH_PASSWORD_HASH=hash-from-file\nBAMBU_DECK_PORT=8019\nPAGE_REFRESH_WORKERS=9\nGLOBAL_AUTO_REFRESH_ENABLED=false\nGLOBAL_AUTO_REFRESH_INTERVAL_SECONDS=17\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BAMBU_DECK_APP_ROOT", root)
	cfg := ConfigFromEnv()
	if cfg.AuthUsername != "env_admin" || cfg.AuthPasswordHash != "hash-from-file" || cfg.Port != "8019" || cfg.PageRefreshWorkers != 9 || cfg.GlobalAutoRefreshEnabled || cfg.GlobalAutoRefreshInterval.Seconds() != 17 {
		t.Fatalf("data env not applied: %+v", cfg)
	}
}

func TestConfigEnvOverridesDataEnv(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "static", "element-ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "data", ".env"), []byte("AUTH_USERNAME=from_file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BAMBU_DECK_APP_ROOT", root)
	t.Setenv("AUTH_USERNAME", "from_os")
	cfg := ConfigFromEnv()
	if cfg.AuthUsername != "from_os" {
		t.Fatalf("expected OS env override, got %q", cfg.AuthUsername)
	}
}
