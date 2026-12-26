package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bambu-deck-go/internal/hms"
	farmstorage "bambu-deck-go/internal/storage"
)

func hmsHTTPResponse(status int, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body))}
}

func hmsManifest(version, code, title string) []byte {
	mappings := "{}"
	if title != "" {
		mappings = fmt.Sprintf(`{%q:{"title":%q,"description":"说明","suggestion":"建议"}}`, code, title)
	}
	return []byte(fmt.Sprintf(`{"schema":1,"version":%q,"updated_at":"2026-12-26","mappings":%s}`, version, mappings))
}

func hmsReleaseList(version string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte(fmt.Sprintf(`[{"tag_name":%q,"prerelease":true,"assets":[{"name":%q,"state":"uploaded","size":%d,"digest":"sha256:%s"}]}]`,
		version, hms.AssetName, len(body), hex.EncodeToString(sum[:])))
}

func TestPassiveHMSManifestRefreshVerifiesAndDeduplicatesVersions(t *testing.T) {
	root := t.TempDir()
	const apiURL = "https://api.github.test/releases"
	const downloadBase = "https://downloads.github.test/releases/download"
	code := "HMS_0300_1000_0002_0001"
	manifest6 := hmsManifest("v1.0.0-rc.6", code, "X 轴共振频率偏低")
	manifest7 := hmsManifest("v1.0.0-rc.7", code, "X 轴共振（新说明）")
	apiBody := hmsReleaseList("v1.0.0-rc.6", manifest6)
	url6, _ := hmsDownloadURL(downloadBase, "v1.0.0-rc.6", hms.AssetName)
	url7, _ := hmsDownloadURL(downloadBase, "v1.0.0-rc.7", hms.AssetName)

	var mu sync.Mutex
	requests := map[string]int{}
	srv := New(Config{AppRoot: root, DatabasePath: filepath.Join(root, "data", "bambu_deck.sqlite3"), HMSUpdateEnabled: true, HMSReleaseAPIURL: apiURL, HMSDownloadBaseURL: downloadBase})
	srv.hmsHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		requests[r.URL.String()]++
		currentAPI := append([]byte(nil), apiBody...)
		mu.Unlock()
		switch r.URL.String() {
		case apiURL:
			return hmsHTTPResponse(http.StatusOK, currentAPI), nil
		case url6:
			return hmsHTTPResponse(http.StatusOK, manifest6), nil
		case url7:
			return hmsHTTPResponse(http.StatusOK, manifest7), nil
		default:
			t.Fatalf("unexpected HMS update request: %s", r.URL)
			return nil, nil
		}
	})}
	ctx := context.Background()
	if err := srv.refreshHMSManifest(ctx); err != nil {
		t.Fatal(err)
	}
	state, err := srv.store.HMSUpdateState()
	if err != nil {
		t.Fatal(err)
	}
	if state.RequestedVersion != "v1.0.0-rc.6" || state.AppliedVersion != "v1.0.0-rc.6" || len(state.ManifestSHA256) != 64 {
		t.Fatalf("unexpected state after first refresh: %#v", state)
	}
	payload, err := srv.store.HMSMessageMappingsPayload()
	if err != nil {
		t.Fatal(err)
	}
	mappings := payload["mappings"].(map[string]map[string]string)
	if mappings[code]["title"] != "X 轴共振频率偏低" || mappings[code]["source"] != "release" {
		t.Fatalf("manifest was not applied: %#v", mappings[code])
	}
	if requests[url6] != 1 {
		t.Fatalf("expected one manifest download, got %d", requests[url6])
	}
	if err := srv.refreshHMSManifest(ctx); err != nil {
		t.Fatal(err)
	}
	if requests[apiURL] != 2 || requests[url6] != 1 {
		t.Fatalf("same manifest version was downloaded again: %#v", requests)
	}

	mu.Lock()
	apiBody = hmsReleaseList("v1.0.0-rc.7", manifest7)
	mu.Unlock()
	if err := srv.refreshHMSManifest(ctx); err != nil {
		t.Fatal(err)
	}
	state, _ = srv.store.HMSUpdateState()
	if state.RequestedVersion != "v1.0.0-rc.7" || state.AppliedVersion != "v1.0.0-rc.7" || requests[url7] != 1 {
		t.Fatalf("new release was not applied: state=%#v requests=%#v", state, requests)
	}
	payload, _ = srv.store.HMSMessageMappingsPayload()
	mappings = payload["mappings"].(map[string]map[string]string)
	if mappings[code]["title"] != "X 轴共振（新说明）" {
		t.Fatalf("updated manifest did not replace release mapping: %#v", mappings[code])
	}
}

func TestPassiveHMSManifestUsesSidecarAndRejectsBadDigest(t *testing.T) {
	root := t.TempDir()
	const apiURL = "https://api.github.test/releases"
	const downloadBase = "https://downloads.github.test/releases/download"
	code := "HMS_0300_1000_0002_0001"
	manifest := hmsManifest("v1.0.0-rc.6", code, "侧车校验")
	sum := sha256.Sum256(manifest)
	digest := hex.EncodeToString(sum[:])
	apiBody := []byte(fmt.Sprintf(`[{"tag_name":"v1.0.0-rc.6","assets":[{"name":%q,"state":"uploaded","size":%d}]}]`, hms.AssetName, len(manifest)))
	manifestURL, _ := hmsDownloadURL(downloadBase, "v1.0.0-rc.6", hms.AssetName)
	sidecarURL, _ := hmsDownloadURL(downloadBase, "v1.0.0-rc.6", hms.AssetName+".sha256")
	srv := New(Config{AppRoot: root, DatabasePath: filepath.Join(root, "data", "bambu_deck.sqlite3"), HMSUpdateEnabled: true, HMSReleaseAPIURL: apiURL, HMSDownloadBaseURL: downloadBase})
	badDigest := true
	srv.hmsHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case apiURL:
			return hmsHTTPResponse(http.StatusOK, apiBody), nil
		case sidecarURL:
			return hmsHTTPResponse(http.StatusOK, []byte(digest+"  "+hms.AssetName+"\n")), nil
		case manifestURL:
			if badDigest {
				return hmsHTTPResponse(http.StatusOK, []byte(string(manifest)+" ")), nil
			}
			return hmsHTTPResponse(http.StatusOK, manifest), nil
		default:
			t.Fatalf("unexpected request: %s", r.URL)
			return nil, nil
		}
	})}
	if err := srv.refreshHMSManifest(context.Background()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("bad digest was accepted: %v", err)
	}
	state, _ := srv.store.HMSUpdateState()
	if state.RequestedVersion != "v1.0.0-rc.6" || state.AppliedVersion != "" || state.LastError == "" {
		t.Fatalf("failed check was not persisted: %#v", state)
	}
	badDigest = false
	if err := srv.refreshHMSManifest(context.Background()); err != nil {
		t.Fatal(err)
	}
	payload, _ := srv.store.HMSMessageMappingsPayload()
	mappings := payload["mappings"].(map[string]map[string]string)
	if mappings[code]["title"] != "侧车校验" {
		t.Fatalf("sidecar verified manifest not applied: %#v", mappings)
	}
}

func TestSelectHMSReleasePrefersHighestValidUndraftedVersion(t *testing.T) {
	releases := []hmsRelease{
		{Tag: "v1.0.0-rc.5"},
		{Tag: "v1.0.0-rc.7"},
		{Tag: "v9.0.0", Draft: true},
		{Tag: "not-a-version"},
		{Tag: "v1.0.0-rc.10"},
	}
	release, err := selectHMSRelease(releases)
	if err != nil || release.Tag != "v1.0.0-rc.10" {
		t.Fatalf("unexpected selection: %#v err=%v", release, err)
	}
}

func TestDashboardUnknownHMSTriggersSinglePassiveRequest(t *testing.T) {
	root := t.TempDir()
	const apiURL = "https://api.github.test/releases"
	const downloadBase = "https://downloads.github.test/releases/download"
	manifest := hmsManifest("v1.0.0-rc.6", "", "")
	apiBody := hmsReleaseList("v1.0.0-rc.6", manifest)
	manifestURL, _ := hmsDownloadURL(downloadBase, "v1.0.0-rc.6", hms.AssetName)
	var mu sync.Mutex
	apiRequests := 0
	manifestRequests := 0
	manifestServed := make(chan struct{}, 1)
	srv := New(Config{AppRoot: root, DatabasePath: filepath.Join(root, "data", "bambu_deck.sqlite3"), HMSUpdateEnabled: true, HMSReleaseAPIURL: apiURL, HMSDownloadBaseURL: downloadBase})
	srv.hmsHTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.String() {
		case apiURL:
			apiRequests++
			return hmsHTTPResponse(http.StatusOK, apiBody), nil
		case manifestURL:
			manifestRequests++
			select {
			case manifestServed <- struct{}{}:
			default:
			}
			return hmsHTTPResponse(http.StatusOK, manifest), nil
		default:
			t.Fatalf("unexpected request: %s", r.URL)
			return nil, nil
		}
	})}
	if err := srv.store.AddManualPrinter(farmstorage.CommandPrinter{Serial: "01PHMS", Name: "告警机", Model: "P1S"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.store.UpdatePrinterStatus("01PHMS", map[string]any{
		"print": map[string]any{"gcode_state": "RUNNING", "hms": []any{map[string]any{"attr": 0x03001000, "code": 0x00020001}}},
	}, "", "test", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.dashboard("__all__"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-manifestServed:
	case <-time.After(3 * time.Second):
		t.Fatal("unknown HMS did not trigger passive release check")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		state, err := srv.store.HMSUpdateState()
		if err == nil && state.AppliedVersion == "v1.0.0-rc.6" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("manifest state was not applied: %#v err=%v", state, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := srv.dashboard("__all__"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if apiRequests != 1 || manifestRequests != 1 {
		t.Fatalf("same unknown HMS triggered repeated requests: api=%d manifest=%d", apiRequests, manifestRequests)
	}
}
