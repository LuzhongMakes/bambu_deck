package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"bambu-deck-go/internal/server"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func fakeResponse(code int, b []byte) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(b))}
}

func TestUpdateVersionAndAssetSelection(t *testing.T) {
	const filename = "bambu-deck-windows-amd64.zip"
	valid := releaseAsset{Name: filename, State: "uploaded", Size: 100, Digest: "sha256:" + strings.Repeat("a", 64)}
	list := []githubRelease{{Tag: "v1.0.1-rc.2"}, {Tag: "v8.0.0", Draft: true}, {Tag: "v1.0.0", Assets: []releaseAsset{{Name: "bambu-deck-source.zip", Size: 10}, valid}}, {Tag: "v1.0.1-rc.10", Prerelease: true}, {Tag: "../v9.0.0"}}
	for _, row := range []struct {
		current string
		preview bool
		want    string
		newer   bool
	}{
		{"1.0.0-rc.2", false, "v1.0.0", true}, {"1.0.0", false, "v1.0.0", false}, {"2.0.0", true, "v1.0.1-rc.10", false}, {"1.0.1-rc.9", true, "v1.0.1-rc.10", true},
	} {
		o, err := selectUpdate(list, row.current, "windows-amd64", row.preview, false)
		if err != nil || o.Tag != row.want || o.Newer != row.newer {
			t.Fatal(o, err)
		}
		if row.newer && !row.preview && (o.Filename != filename || o.Problem != "") {
			t.Fatal(o)
		}
	}
	for _, bad := range []releaseAsset{{Name: filename, State: "uploaded", Size: 20}, {Name: filename, State: "uploaded", Size: 1, Digest: "sha256:invalid"}, {Name: filename, State: "uploaded", Size: maxArchiveSize + 1, Digest: valid.Digest}, {Name: "bambu-deck-darwin-arm64.zip", State: "uploaded", Size: 2, Digest: valid.Digest}} {
		o, err := selectUpdate([]githubRelease{{Tag: "v1.2.3", Assets: []releaseAsset{bad}}}, "1.0.0", "windows-amd64", false, false)
		if err != nil || o.Problem == "" {
			t.Fatal(o, err)
		}
	}
}

func TestUpdateSelectsBothMacArchitectures(t *testing.T) {
	digest := strings.Repeat("a", 64)
	assets := []releaseAsset{}
	for _, platform := range []string{"darwin-arm64", "darwin-amd64", "windows-amd64"} {
		name := "bambu-deck-" + platform + ".zip"
		if strings.HasPrefix(platform, "darwin-") {
			name = "bambu-deck-" + platform + ".dmg"
			assets = append(assets, releaseAsset{Name: "bambu-deck-" + platform + ".zip", State: "uploaded", Size: 100, Digest: "sha256:" + digest})
		}
		assets = append(assets, releaseAsset{
			Name: name, State: "uploaded", Size: 123, Digest: "sha256:" + digest,
		})
	}
	list := []githubRelease{{Tag: "v1.0.0-rc.5", Prerelease: true, Assets: assets}}
	for _, platform := range []string{"darwin-arm64", "darwin-amd64", "windows-amd64"} {
		o, err := selectUpdate(list, "1.0.0-rc.4", platform, true, false)
		wantFilename := "bambu-deck-" + platform + ".zip"
		wantSaveOpen := false
		if strings.HasPrefix(platform, "darwin-") {
			wantFilename = "bambu-deck-" + platform + ".dmg"
			wantSaveOpen = true
		}
		if err != nil || !o.Newer || o.Tag != "v1.0.0-rc.5" || o.Filename != wantFilename || o.SaveOpen != wantSaveOpen || o.Size != 123 || o.digest != digest || o.Problem != "" {
			t.Fatalf("%s: %+v, %v", platform, o, err)
		}
	}
}

// Entirely synthetic portable release. Files are inert text, never executed.
func fixturePackage(t *testing.T, folder, extra string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	paths := []string{"static/element-ui/.vite/manifest.json", "static/h5/index.html"}
	if strings.Contains(folder, "darwin") {
		paths = append(paths, "BambuDeckLauncher.app/Contents/MacOS/bambu-deck", "BambuDeckLauncher.app/Contents/Info.plist")
	} else {
		paths = append(paths, "bambu-deck.exe")
	}
	if extra != "" {
		paths = append(paths, extra)
	}
	for _, name := range paths {
		h := &zip.FileHeader{Name: folder + "/" + name}
		if name == "link" {
			h.SetMode(os.ModeSymlink | 0777)
		}
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(f, "demo"); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func fixtureController(t *testing.T) *controller {
	t.Helper()
	for _, key := range []string{"BAMBU_DECK_UPDATE_URL", "BAMBU_DECK_APP_ROOT", "DATABASE_PATH", "BAMBU_DECK_LOG_PATH"} {
		t.Setenv(key, "")
	}
	root := filepath.Join(t.TempDir(), "old")
	for _, dir := range []string{"data", "logs"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "demo.txt"), []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return newController(server.Config{AppRoot: root, DatabasePath: filepath.Join(root, "data", "bambu_deck.sqlite3"), Host: "127.0.0.1", Port: "0"})
}

func fixtureMacInstalledPackage(t *testing.T, folder, version string, complete bool) []byte {
	t.Helper()
	files := map[string]string{
		"static/element-ui/.vite/manifest.json":           "portable",
		"static/h5/index.html":                            "portable",
		"BambuDeckLauncher.app/Contents/Info.plist":       "version=" + version,
		"BambuDeckLauncher.app/Contents/MacOS/bambu-deck": "binary-" + version,
	}
	if complete {
		files["BambuDeckLauncher.app/Contents/Resources/static/element-ui/.vite/manifest.json"] = "manifest-" + version
		files["BambuDeckLauncher.app/Contents/Resources/static/h5/index.html"] = "h5-" + version
		files["BambuDeckLauncher.app/Contents/Resources/slicer/slicer_worker.py"] = "worker-" + version
		files["BambuDeckLauncher.app/Contents/Resources/hms/hms-zh.json"] = "{}"
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, content := range files {
		f, err := w.Create(folder + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestInstalledMacBundleUpdateReplacesAppAndKeepsData(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS bundle update")
	}
	base := t.TempDir()
	appBundle := filepath.Join(base, "Applications", "BambuDeckLauncher.app")
	writeFile := func(name, content string) {
		t.Helper()
		path := filepath.Join(appBundle, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("Contents/Info.plist", "old")
	writeFile("Contents/MacOS/bambu-deck", "old-binary")
	dataRoot := filepath.Join(base, "Library", "Application Support", "Bambu Deck")
	if err := os.MkdirAll(filepath.Join(dataRoot, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dataRoot, "data", "bambu_deck.sqlite3")
	if err := os.WriteFile(dbPath, []byte("existing-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := newController(server.Config{AppRoot: dataRoot, DatabasePath: dbPath, MacBundle: appBundle, Host: "127.0.0.1", Port: "0"})
	folder := "bambu-deck-darwin-amd64"
	raw := fixtureMacInstalledPackage(t, folder, "new-version", true)
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	archive := filepath.Join(t.TempDir(), "update.zip")
	if err := os.WriteFile(archive, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	u := updateSession{
		archive: archive,
		offer:   updateOffer{Tag: "v3.1.0", Filename: folder + ".zip", Size: int64(len(raw)), digest: sum, Newer: true, Installed: true},
	}
	destination, err := u.install(c)
	if err != nil {
		t.Fatal(err)
	}
	if destination != filepath.Dir(appBundle) || u.archive != "" {
		t.Fatalf("unexpected destination=%q archive=%q", destination, u.archive)
	}
	got, err := os.ReadFile(filepath.Join(appBundle, "Contents", "MacOS", "bambu-deck"))
	if err != nil || string(got) != "binary-new-version" {
		t.Fatalf("new app was not installed: %q err=%v", got, err)
	}
	if b, err := os.ReadFile(dbPath); err != nil || string(b) != "existing-data" {
		t.Fatal("installed update changed application data")
	}
	backups, err := filepath.Glob(filepath.Join(filepath.Dir(appBundle), "BambuDeckLauncher.previous-3.1.0*.app", "Contents", "MacOS", "bambu-deck"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("missing app backup: %v %#v", err, backups)
	}
	if old, _ := os.ReadFile(backups[0]); string(old) != "old-binary" {
		t.Fatalf("unexpected backup content: %q", old)
	}
}

func TestInstalledMacBundleUpdateRejectsIncompleteOrTranslocatedApp(t *testing.T) {
	base := t.TempDir()
	appBundle := filepath.Join(base, "Applications", "BambuDeckLauncher.app")
	if err := os.MkdirAll(filepath.Join(appBundle, "Contents", "MacOS"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appBundle, "Contents", "MacOS", "bambu-deck"), []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	folder := "bambu-deck-darwin-amd64"
	raw := fixtureMacInstalledPackage(t, folder, "incomplete", false)
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	archive := filepath.Join(t.TempDir(), "update.zip")
	if err := os.WriteFile(archive, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	offer := updateOffer{Tag: "v3.2.0", Filename: folder + ".zip", Size: int64(len(raw)), digest: sum}
	if _, err := prepareMacBundleUpdate(appBundle, archive, offer); err == nil {
		t.Fatal("incomplete self-contained app was accepted")
	}
	if old, _ := os.ReadFile(filepath.Join(appBundle, "Contents", "MacOS", "bambu-deck")); string(old) != "old" {
		t.Fatal("rejected update changed current app")
	}
	translocated := filepath.Join(base, "private", "var", "folders", "AppTranslocation", "UUID", "d", "BambuDeckLauncher.app")
	if err := os.MkdirAll(filepath.Join(translocated, "Contents", "MacOS"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareMacBundleUpdate(translocated, archive, offer); err == nil || !strings.Contains(err.Error(), "临时只读") {
		t.Fatalf("translocated app was accepted: %v", err)
	}
}

func TestUpdateDownloadAndInstall(t *testing.T) {
	for _, sidecar := range []bool{false, true} {
		t.Run(fmt.Sprint("sidecar=", sidecar), func(t *testing.T) {
			c := fixtureController(t)
			folder := "bambu-deck-" + runtime.GOOS + "-" + runtime.GOARCH
			filename := folder + ".zip"
			raw := fixturePackage(t, folder, "")
			sum := fmt.Sprintf("%x", sha256.Sum256(raw))
			asset := releaseSite + "/download/v3.1.0/" + filename
			offerDigest := sum
			if sidecar {
				offerDigest = ""
			}
			u := updateSession{offer: updateOffer{Tag: "v3.1.0", Filename: filename, Size: int64(len(raw)), digest: offerDigest, Newer: true}, transport: releaseTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Fatal("unexpected credentials")
				}
				switch r.URL.String() {
				case asset + ".sha256":
					if !sidecar {
						t.Fatal("unneeded sidecar")
					}
					return fakeResponse(200, []byte(sum+"  "+filename+"\n")), nil
				case asset:
					resp := fakeResponse(302, nil)
					resp.Header.Set("Location", "https://release-assets.githubusercontent.com/fixture")
					return resp, nil
				case "https://release-assets.githubusercontent.com/fixture":
					return fakeResponse(200, raw), nil
				}
				t.Fatal("unexpected endpoint")
				return nil, nil
			})}
			defer u.close()
			call := func(action, body string, wantError bool) string {
				t.Helper()
				req := httptest.NewRequest("POST", "/control/"+action, strings.NewReader(body))
				result, err := u.handle(c, req, nil, nil)
				if (err != nil) != wantError {
					t.Fatal(action, err)
				}
				return result
			}
			const accepted = `{"tag":"v3.1.0","confirm":true}`
			call("update-download", `{"tag":"v3.0.0"}`, true)
			if call("update-download", accepted, false) != sum {
				t.Fatal("digest mismatch")
			}
			progress := u.progressSnapshot()
			if progress.Action != "download" || progress.Phase != "ready" || progress.Percent != 100 || progress.Current != int64(len(raw)) || progress.Total != int64(len(raw)) {
				t.Fatalf("download progress not completed: %#v", progress)
			}
			call("update-install", `{"tag":"v3.1.0"}`, true)
			c.view.State = "running"
			call("update-install", accepted, true)
			c.view.State = "stopped"
			path := call("update-install", accepted, false)
			progress = u.progressSnapshot()
			if progress.Action != "install" || progress.Phase != "ready" || progress.Percent != 100 {
				t.Fatalf("install progress not completed: %#v", progress)
			}
			if path == c.cfg.AppRoot || filepath.Dir(path) != filepath.Dir(c.cfg.AppRoot) {
				t.Fatal(path)
			}
			for _, root := range []string{path, c.cfg.AppRoot} {
				for _, name := range []string{"data", "logs"} {
					b, err := os.ReadFile(filepath.Join(root, name, "demo.txt"))
					if err != nil || string(b) != "original" {
						t.Fatal(err)
					}
				}
			}
			if _, err := os.Stat(filepath.Join(path, "static", "h5", "index.html")); err != nil {
				t.Fatal(err)
			}
			call("update-install", accepted, true)
		})
	}
}

func TestMacDiskImageSaveAndOpen(t *testing.T) {
	for _, sidecar := range []bool{false, true} {
		t.Run(fmt.Sprint("sidecar=", sidecar), func(t *testing.T) {
			raw := []byte("synthetic-dmg-archive")
			sum := fmt.Sprintf("%x", sha256.Sum256(raw))
			folder := "bambu-deck-darwin-" + runtime.GOARCH
			filename := folder + ".dmg"
			asset := releaseSite + "/download/v3.1.0/" + filename
			digest := sum
			if sidecar {
				digest = ""
			}
			u := updateSession{
				offer: updateOffer{Tag: "v3.1.0", Filename: filename, Size: int64(len(raw)), digest: digest, Newer: true, SaveOpen: true},
				pickSave: func(defaultName string) (string, error) {
					if defaultName != filename {
						t.Fatalf("unexpected default name: %q", defaultName)
					}
					return filepath.Join(t.TempDir(), "chosen-update"), nil
				},
				transport: releaseTransport(func(r *http.Request) (*http.Response, error) {
					switch r.URL.String() {
					case asset + ".sha256":
						if !sidecar {
							t.Fatal("unneeded sidecar")
						}
						return fakeResponse(200, []byte(sum+"  "+filename+"\n")), nil
					case asset:
						resp := fakeResponse(302, nil)
						resp.Header.Set("Location", "https://release-assets.githubusercontent.com/fixture")
						return resp, nil
					case "https://release-assets.githubusercontent.com/fixture":
						return fakeResponse(200, raw), nil
					}
					t.Fatalf("unexpected endpoint: %s", r.URL)
					return nil, nil
				}),
			}
			defer u.close()
			opened := ""
			req := httptest.NewRequest("POST", "/control/update-download", strings.NewReader(`{"tag":"v3.1.0"}`))
			result, err := u.handle(nil, req, func(path string) error { opened = path; return nil }, nil)
			if err != nil {
				t.Fatal(err)
			}
			if result == "" || opened != result || filepath.Ext(result) != ".dmg" {
				t.Fatalf("unexpected save/open result: result=%q opened=%q", result, opened)
			}
			if data, err := os.ReadFile(result); err != nil || string(data) != string(raw) {
				t.Fatalf("saved dmg mismatch: %v", err)
			}
			if u.destination != filepath.Dir(result) {
				t.Fatalf("unexpected destination: %q", u.destination)
			}
			progress := u.progressSnapshot()
			if progress.Action != "download" || progress.Phase != "ready" || progress.Percent != 100 {
				t.Fatalf("unexpected disk image progress: %#v", progress)
			}
		})
	}
}

func TestMacDiskImageSaveCancelled(t *testing.T) {
	u := updateSession{
		offer:    updateOffer{Tag: "v3.1.0", Filename: "bambu-deck-darwin-amd64.dmg", Size: 10, digest: strings.Repeat("a", 64), Newer: true, SaveOpen: true},
		pickSave: func(string) (string, error) { return "", nil },
	}
	opened := false
	req := httptest.NewRequest("POST", "/control/update-download", strings.NewReader(`{"tag":"v3.1.0"}`))
	result, err := u.handle(nil, req, func(string) error { opened = true; return nil }, nil)
	if err != nil || result != "" || opened {
		t.Fatalf("cancel save produced an action: result=%q opened=%v err=%v", result, opened, err)
	}
}

func TestUpdateProgressTracksBytesAndClampsPercent(t *testing.T) {
	var session updateSession
	session.setProgress("download", "downloading", "正在下载安装包", 50, 100)
	if progress := session.progressSnapshot(); progress.Percent != 50 || progress.Current != 50 || progress.Total != 100 {
		t.Fatalf("unexpected progress: %#v", progress)
	}
	session.setProgress("download", "downloading", "正在下载安装包", 150, 100)
	if progress := session.progressSnapshot(); progress.Percent != 100 || progress.Current != 100 {
		t.Fatalf("progress was not clamped: %#v", progress)
	}
	session.setProgress("install", "preparing", "正在安装", 0, 0)
	if progress := session.progressSnapshot(); progress.Percent != -1 {
		t.Fatalf("indeterminate progress should report -1: %#v", progress)
	}
	var reported int64
	writer := &updateProgressWriter{writer: io.Discard, report: func(current int64) { reported = current }}
	if n, err := writer.Write([]byte("hello")); err != nil || n != 5 || reported != 5 {
		t.Fatalf("progress writer failed: n=%d reported=%d err=%v", n, reported, err)
	}
}

func TestUpgradeRejectsUntrustedOrIncompletePackages(t *testing.T) {
	const folder = "bambu-deck-windows-amd64"
	c := fixtureController(t)
	for _, extra := range []string{"../escape", "link", "data/config", "Logs/log.txt", "bambu-deck.exe", `windows\file`, ""} {
		raw := fixturePackage(t, folder, extra)
		sum := fmt.Sprintf("%x", sha256.Sum256(raw))
		if extra == "" {
			sum = strings.Repeat("f", 64)
		}
		p := filepath.Join(t.TempDir(), "fake.zip")
		if err := os.WriteFile(p, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := prepareInstallation(c.cfg.AppRoot, p, updateOffer{Tag: "v3.1.0", Filename: folder + ".zip", Size: int64(len(raw)), digest: sum}); err == nil {
			t.Fatal(extra)
		}
		entries, err := os.ReadDir(filepath.Dir(c.cfg.AppRoot))
		if err != nil || len(entries) != 1 || entries[0].Name() != "old" {
			t.Fatal("partial installation left behind", err)
		}
	}
}

func TestUpdateSourceErrors(t *testing.T) {
	t.Setenv("BAMBU_DECK_UPDATE_URL", "")
	for _, code := range []int{200, 403, 429, 500} {
		u := updateSession{transport: releaseTransport(func(r *http.Request) (*http.Response, error) { return fakeResponse(code, []byte("not json")), nil })}
		if _, err := u.check(t.Context(), true); err == nil {
			t.Fatal(code)
		}
	}
	u := updateSession{transport: releaseTransport(func(r *http.Request) (*http.Response, error) {
		return fakeResponse(200, []byte(`{"tag_name":"v4.0.0"}`)), nil
	})}
	t.Setenv("BAMBU_DECK_UPDATE_URL", "https://example.invalid/check")
	offer, err := u.check(t.Context(), true)
	if err != nil || !offer.Custom || !offer.Newer || offer.Problem == "" {
		t.Fatal(offer, err)
	}
	u.offer = offer
	if u.download(t.Context()) == nil {
		t.Fatal("custom source should not install")
	}
	t.Setenv("BAMBU_DECK_UPDATE_URL", "http://example.invalid/check")
	if _, err := u.check(t.Context(), true); err == nil {
		t.Fatal("insecure source accepted")
	}
	for _, addr := range []string{"http://release-assets.githubusercontent.com/file", "https://other.invalid/file"} {
		r := httptest.NewRequest("GET", addr, nil)
		if releaseRedirect(r, nil) == nil {
			t.Fatal(addr)
		}
	}
	u.offer = updateOffer{Tag: "v4.0.0", Filename: "test.zip", Newer: true, Size: int64(len(`{"tag_name":"v4.0.0"}`)), digest: strings.Repeat("0", 64)}
	if err := u.download(t.Context()); err == nil || u.archive != "" {
		t.Fatal("bad checksum accepted")
	}
}
