package server

import (
	"os"
	"path/filepath"
	"testing"
)

func macFixture(t *testing.T, root string) string {
	t.Helper()
	for _, dir := range []string{"BambuDeckLauncher.app/Contents/MacOS", "BambuDeckLauncher.app/Contents/Resources"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(root, "BambuDeckLauncher.app", "Contents", "MacOS", "bambu-deck")
}

func writePortableMarkers(t *testing.T, root string) {
	t.Helper()
	for _, name := range []string{"static/element-ui/.vite/manifest.json", "static/h5/index.html", "slicer/slicer_worker.py"} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResolveMacInstalledBundleUsesApplicationSupport(t *testing.T) {
	home := t.TempDir()
	installDir := filepath.Join(home, "Applications")
	exe := macFixture(t, installDir)
	paths := resolveAppPaths(filepath.Join(home, "cwd"), exe, "", home, "darwin")
	want := filepath.Join(home, "Library", "Application Support", "Bambu Deck")
	if paths.AppRoot != want || paths.ResourceRoot != filepath.Join(installDir, "BambuDeckLauncher.app", "Contents", "Resources") ||
		paths.MacBundle != filepath.Join(installDir, "BambuDeckLauncher.app") || paths.PortableInstall {
		t.Fatalf("unexpected installed paths: %#v", paths)
	}
}

func TestResolveMacPortableBundleKeepsSiblingData(t *testing.T) {
	home := t.TempDir()
	portable := filepath.Join(home, "Downloads", "bambu-deck-darwin-amd64")
	exe := macFixture(t, portable)
	writePortableMarkers(t, portable)
	paths := resolveAppPaths(home, exe, "", home, "darwin")
	resources := filepath.Join(portable, "BambuDeckLauncher.app", "Contents", "Resources")
	if paths.AppRoot != portable || paths.ResourceRoot != resources || !paths.PortableInstall {
		t.Fatalf("unexpected portable paths: %#v", paths)
	}
	override := filepath.Join(home, "custom data")
	paths = resolveAppPaths(home, exe, override, home, "darwin")
	if paths.AppRoot != override || paths.ResourceRoot != resources || paths.PortableInstall {
		t.Fatalf("explicit root was not respected: %#v", paths)
	}
	paths = resolveAppPaths(home, exe, portable, home, "darwin")
	if paths.AppRoot != portable || !paths.PortableInstall {
		t.Fatalf("portable env root not recognized: %#v", paths)
	}
}

func TestResolveMacTranslocatedBundleUsesApplicationSupport(t *testing.T) {
	home := t.TempDir()
	transient := filepath.Join(home, "private", "var", "folders", "AppTranslocation", "UUID", "d")
	exe := macFixture(t, transient)
	writePortableMarkers(t, transient)
	paths := resolveAppPaths(home, exe, "", home, "darwin")
	want := filepath.Join(home, "Library", "Application Support", "Bambu Deck")
	if paths.AppRoot != want || paths.PortableInstall || paths.ResourceRoot == "" {
		t.Fatalf("translocated app did not use Application Support: %#v", paths)
	}
}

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
