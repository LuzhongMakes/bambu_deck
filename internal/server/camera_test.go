package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"bambu-deck-go/internal/camera"
)

type frameConnector struct {
	packet []byte
}

func (f frameConnector) Connect(context.Context, string, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(f.packet)), nil
}

func TestSnapshotUsesSharedCameraWorkerAndRejectsOfflinePrinter(t *testing.T) {
	appRoot := t.TempDir()
	dbPath := filepath.Join(appRoot, "data", "bambu_deck.sqlite3")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range cloudSchemaStatements() {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	insert := `INSERT INTO printers (
		serial, name, model, access_code, machine_group, host, online, print_status,
		nozzle_diameter, nozzle_type, local_mqtt_enabled, sort_order, last_status_source, last_status_json, updated_at
	) VALUES (?, ?, 'P1S', ?, '测试', ?, ?, 'IDLE', 0.4, 'hardened_steel', ?, 0, 'local', '{}', 'now')`
	if _, err := db.Exec(insert, "01PCAMERA", "摄像头", "access", "192.168.1.20", 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(insert, "01POFFLINE", "离线", "access", "192.168.1.21", 0, 0); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	jpeg := []byte{0xff, 0xd8, 0xff, 0xe0, 1, 2, 3, 0xff, 0xd9}
	header := make([]byte, 16)
	binary.LittleEndian.PutUint32(header[:4], uint32(len(jpeg)))
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath}, nil, &fakeCommander{})
	srv.cameraManager.StopAll()
	srv.cameraManager = camera.NewManager(frameConnector{packet: append(header, jpeg...)})
	defer srv.cameraManager.StopAll()

	req := httptest.NewRequest(http.MethodGet, "/api/printers/01PCAMERA/snapshot", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), jpeg) {
		t.Fatalf("unexpected snapshot: %d %x", rec.Code, rec.Body.Bytes())
	}
	if rec.Header().Get("Content-Type") != "image/jpeg" || rec.Header().Get("Cache-Control") != "no-store, max-age=0" {
		t.Fatalf("unexpected snapshot headers: %#v", rec.Header())
	}

	statusReq := httptest.NewRequest(http.MethodGet, "/api/cameras/status", nil)
	statusRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(statusRec, statusReq)
	if statusRec.Code != http.StatusOK || !bytes.Contains(statusRec.Body.Bytes(), []byte(`"serial":"01PCAMERA"`)) || !bytes.Contains(statusRec.Body.Bytes(), []byte(`"has_frame":true`)) {
		t.Fatalf("unexpected camera status: %d %s", statusRec.Code, statusRec.Body.String())
	}

	offlineReq := httptest.NewRequest(http.MethodGet, "/api/printers/01POFFLINE/snapshot", nil)
	offlineRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(offlineRec, offlineReq)
	if offlineRec.Code != http.StatusConflict || !bytes.Contains(offlineRec.Body.Bytes(), []byte("打印机离线")) {
		t.Fatalf("offline snapshot should be rejected: %d %s", offlineRec.Code, offlineRec.Body.String())
	}

	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE printers SET print_status='RUNNING', last_status_json='{"print":{"gcode_state":"RUNNING","gcode_file":"job.gcode.3mf","subtask_name":"测试模型"}}' WHERE serial='01PCAMERA'`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	storage := &fakeStorageTransport{downloads: map[string][]byte{"job.gcode.3mf": buildImport3MF(t)}}
	srv.storageTransport = storage
	modelReq := httptest.NewRequest(http.MethodGet, "/api/printers/01PCAMERA/model-image", nil)
	modelRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(modelRec, modelReq)
	if modelRec.Code != http.StatusOK || modelRec.Header().Get("Content-Type") != "image/png" || modelRec.Body.String() != "full-thumbnail" {
		t.Fatalf("unexpected model image: %d %s %q", modelRec.Code, modelRec.Header().Get("Content-Type"), modelRec.Body.String())
	}
	if len(storage.getCalls) != 1 || storage.getCalls[0] != "job.gcode.3mf" {
		t.Fatalf("unexpected model image downloads: %#v", storage.getCalls)
	}

	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	cachedFilename := "拼豆笔.3mf"
	if _, err := db.Exec(`UPDATE printers SET print_status='RUNNING', local_mqtt_enabled=0, last_status_json=? WHERE serial='01PCAMERA'`, `{"print":{"gcode_state":"RUNNING","gcode_file":"拼豆笔.3mf","subtask_name":"缓存模型"}}`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	cacheDir := filepath.Join(appRoot, "data", "model_cache")
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheDir, printerModelImageCacheStems("01PCAMERA", cachedFilename)[1]+".png"), []byte("cached-storage-thumbnail"), 0o600); err != nil {
		t.Fatal(err)
	}
	storage.getCalls = nil
	cachedReq := httptest.NewRequest(http.MethodGet, "/api/printers/01PCAMERA/model-image", nil)
	cachedRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(cachedRec, cachedReq)
	if cachedRec.Code != http.StatusOK || cachedRec.Header().Get("Content-Type") != "image/png" || cachedRec.Body.String() != "cached-storage-thumbnail" {
		t.Fatalf("unexpected cached model image: %d %s %q", cachedRec.Code, cachedRec.Header().Get("Content-Type"), cachedRec.Body.String())
	}
	if len(storage.getCalls) != 0 {
		t.Fatalf("cached model image should not download 3MF: %#v", storage.getCalls)
	}

	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	genericFilename := "0.16mm 层高, 2 层墙, 15% 填充.3mf"
	if _, err := db.Exec(`UPDATE printers SET print_status='RUNNING', local_mqtt_enabled=0, last_status_json=? WHERE serial='01PCAMERA'`, `{"print":{"gcode_state":"RUNNING","gcode_file":"0.16mm 层高, 2 层墙, 15% 填充.3mf","subtask_name":"默认参数名"}}`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := os.WriteFile(filepath.Join(cacheDir, printerModelImageCacheStems("01PCAMERA", genericFilename)[1]+".png"), []byte("stale-storage-thumbnail"), 0o600); err != nil {
		t.Fatal(err)
	}
	storage.getCalls = nil
	genericReq := httptest.NewRequest(http.MethodGet, "/api/printers/01PCAMERA/model-image", nil)
	genericRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(genericRec, genericReq)
	if genericRec.Code != http.StatusOK || genericRec.Header().Get("Content-Type") != "image/svg+xml" || bytes.Contains(genericRec.Body.Bytes(), []byte("stale-storage-thumbnail")) {
		t.Fatalf("generic slicer name should not reuse stale cache: %d %s %q", genericRec.Code, genericRec.Header().Get("Content-Type"), genericRec.Body.String())
	}
	if len(storage.getCalls) != 0 {
		t.Fatalf("generic only-cloud image should not download 3MF: %#v", storage.getCalls)
	}
}
