package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"bambu-deck-go/internal/printers"
	farmstorage "bambu-deck-go/internal/storage"
)

func TestEmptyStorageCacheHonorsSuccessfulReadTTL(t *testing.T) {
	recent := farmstorage.StorageFileCache{Files: []map[string]any{}, LastReadAt: time.Now().UTC().Format(time.RFC3339)}
	if storageCacheExpired(recent) {
		t.Fatal("recent successful empty scan must not refresh again")
	}
	old := recent
	old.LastReadAt = time.Now().UTC().Add(-storageCacheTTL - time.Second).Format(time.RFC3339)
	if !storageCacheExpired(old) {
		t.Fatal("expired empty scan must refresh")
	}
	recent.LastError = "temporary FTPS error"
	if !storageCacheExpired(recent) {
		t.Fatal("failed scan must be retryable")
	}
}

type fakeStorageTransport struct {
	files        []printers.StorageFile
	downloads    map[string][]byte
	scanCalls    int
	getCalls     []string
	uploadedName string
	uploadedData []byte
	deletedPaths []string
}

func (f *fakeStorageTransport) Scan(_ context.Context, _ printers.Printer, _ string) ([]printers.StorageFile, error) {
	f.scanCalls++
	return append([]printers.StorageFile(nil), f.files...), nil
}

func (f *fakeStorageTransport) Download(_ context.Context, _ printers.Printer, path string) ([]byte, error) {
	f.getCalls = append(f.getCalls, path)
	return append([]byte(nil), f.downloads[path]...), nil
}

func (f *fakeStorageTransport) UploadCache(_ context.Context, _ printers.Printer, name string, data []byte) (printers.StorageFile, error) {
	f.uploadedName = name
	f.uploadedData = append([]byte(nil), data...)
	return printers.StorageFile{Path: "cache/" + name, Name: name, Kind: "3mf", Size: int64(len(data))}, nil
}

func (f *fakeStorageTransport) DeleteCache(_ context.Context, _ printers.Printer, path string) error {
	f.deletedPaths = append(f.deletedPaths, path)
	return nil
}

func TestStorageFilesForceScanClearsStaleCacheAndLazilyHydratesPage(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, true)
	db, _ := sql.Open("sqlite", dbPath)
	if _, err := db.Exec(`INSERT INTO storage_file_cache VALUES ('01PCONTROL','cache','[{"path":"cache/old.3mf","name":"old.3mf"}]','old','')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	storage := &fakeStorageTransport{downloads: map[string][]byte{}}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath}, nil, &fakeCommander{})
	srv.storageTransport = storage

	request := func(rawURL string) map[string]any {
		req := httptest.NewRequest(http.MethodGet, rawURL, nil)
		rec := httptest.NewRecorder()
		srv.mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("storage request failed: %d %s", rec.Code, rec.Body.String())
		}
		var response map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response
	}

	empty := request("/api/printers/01PCONTROL/storage-files?source=cache&offset=0&limit=12&force=1")
	if len(empty["files"].([]any)) != 0 || storage.scanCalls != 1 {
		t.Fatalf("empty scan did not clear stale response: %#v", empty)
	}
	db, _ = sql.Open("sqlite", dbPath)
	var filesJSON string
	if err := db.QueryRow("SELECT files_json FROM storage_file_cache WHERE serial='01PCONTROL' AND source='cache'").Scan(&filesJSON); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if filesJSON != "[]" {
		t.Fatalf("empty scan did not replace stored cache: %s", filesJSON)
	}

	storage.files = []printers.StorageFile{
		{Path: "cache/newest.gcode.3mf", Name: "newest.gcode.3mf", Kind: "3mf", Size: 100, Modified: "2026-07-22T10:00:00Z"},
		{Path: "cache/older.3mf", Name: "older.3mf", Kind: "3mf", Size: 90, Modified: "2026-07-21T10:00:00Z"},
	}
	storage.downloads["cache/newest.gcode.3mf"] = buildImport3MF(t)
	page := request("/api/printers/01PCONTROL/storage-files?source=cache&offset=0&limit=1&force=1")
	files := page["files"].([]any)
	if len(files) != 1 || page["has_more"] != true || len(storage.getCalls) != 1 || storage.getCalls[0] != "cache/newest.gcode.3mf" {
		t.Fatalf("storage page was not lazily hydrated: %#v calls=%#v", page, storage.getCalls)
	}
	file := files[0].(map[string]any)
	if file["plate_gcode"] != "Metadata/plate_4.gcode" || file["printable"] != true {
		t.Fatalf("3MF metadata missing from storage page: %#v", file)
	}
	nozzle := file["nozzle"].(map[string]any)
	if nozzle["diameter"] != 0.4 || nozzle["known"] != true {
		t.Fatalf("nozzle metadata missing: %#v", nozzle)
	}
}

func TestStorageThumbnailUploadDeleteAndProjectPrint(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, true)
	raw := buildImport3MF(t)
	storage := &fakeStorageTransport{downloads: map[string][]byte{"cache/source.gcode.3mf": raw}}
	project := &fakePrinterTransport{results: map[string]printers.Result{}}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath}, project, &fakeCommander{})
	srv.storageTransport = storage

	thumbReq := httptest.NewRequest(http.MethodGet, "/api/printers/01PCONTROL/storage-thumbnail?path=cache/source.gcode.3mf", nil)
	thumbRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(thumbRec, thumbReq)
	if thumbRec.Code != http.StatusOK || thumbRec.Header().Get("Content-Type") != "image/png" || thumbRec.Body.String() != "full-thumbnail" {
		t.Fatalf("unexpected storage thumbnail: %d %s %q", thumbRec.Code, thumbRec.Header().Get("Content-Type"), thumbRec.Body.String())
	}
	secondThumbRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(secondThumbRec, thumbReq)
	if secondThumbRec.Code != http.StatusOK || len(storage.getCalls) != 1 {
		t.Fatalf("thumbnail cache did not deduplicate the second read: status=%d calls=%#v", secondThumbRec.Code, storage.getCalls)
	}

	var uploadBody bytes.Buffer
	uploadWriter := multipart.NewWriter(&uploadBody)
	part, err := uploadWriter.CreateFormFile("model_file", "source.gcode.3mf")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(raw)
	_ = uploadWriter.Close()
	uploadReq := httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/storage-upload", &uploadBody)
	uploadReq.Header.Set("Content-Type", uploadWriter.FormDataContentType())
	uploadRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(uploadRec, uploadReq)
	if uploadRec.Code != http.StatusOK || storage.uploadedName != "source.gcode.3mf" || len(storage.uploadedData) == 0 {
		t.Fatalf("unexpected upload: %d %s", uploadRec.Code, uploadRec.Body.String())
	}
	cache, err := srv.store.GetStorageFileCache("01PCONTROL", "cache")
	if err != nil || len(cache.Files) != 1 || cache.Files[0]["plate_gcode"] != "Metadata/plate_4.gcode" {
		t.Fatalf("uploaded model cache missing metadata: %#v %v", cache, err)
	}

	deleteForm := url.Values{"path": {"cache/source.gcode.3mf"}}
	deleteReq := httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/storage-delete", bytes.NewBufferString(deleteForm.Encode()))
	deleteReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	deleteRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(deleteRec, deleteReq)
	cache, _ = srv.store.GetStorageFileCache("01PCONTROL", "cache")
	if deleteRec.Code != http.StatusOK || len(storage.deletedPaths) != 1 || len(cache.Files) != 0 {
		t.Fatalf("delete did not clear cache: %d %#v %#v", deleteRec.Code, storage.deletedPaths, cache.Files)
	}

	printForm := url.Values{
		"path": {"cache/source.gcode.3mf"}, "use_ams": {"false"}, "bed_leveling": {"true"},
		"flow_cali": {"true"}, "vibration_cali": {"true"}, "timelapse": {"true"},
	}
	printReq := httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/print-storage-file", bytes.NewBufferString(printForm.Encode()))
	printReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	printRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(printRec, printReq)
	if printRec.Code != http.StatusOK || len(project.uploads) != 1 || len(project.publishes) != 1 {
		t.Fatalf("storage print failed: %d %s uploads=%d publishes=%d", printRec.Code, printRec.Body.String(), len(project.uploads), len(project.publishes))
	}
	printPayload := project.publishes[0].Payload["print"].(map[string]any)
	if printPayload["command"] != "project_file" || printPayload["sequence_id"] != "10000000" || printPayload["param"] != "Metadata/plate_4.gcode" {
		t.Fatalf("unexpected storage project payload: %#v", printPayload)
	}
	if printPayload["url"] != "ftp:///"+printPayload["file"].(string) || printPayload["use_ams"] != false || printPayload["flow_cali"] != false || printPayload["vibration_cali"] != false || printPayload["timelapse"] != true {
		t.Fatalf("storage print contract mismatch: %#v", printPayload)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var bedType string
	if err := db.QueryRow("SELECT bed_type FROM printers WHERE serial='01PCONTROL'").Scan(&bedType); err != nil {
		t.Fatal(err)
	}
	if bedType != "textured_plate" {
		t.Fatalf("successful storage print did not write back bed type: %q", bedType)
	}
}

func TestStorageDownloadAndImportModelLibraryDeduplicates(t *testing.T) {
	appRoot, dbPath := createModelFixture(t)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE printers (serial TEXT PRIMARY KEY, name TEXT, model TEXT, access_code TEXT, machine_group TEXT, host TEXT, online INTEGER, print_status TEXT, nozzle_diameter REAL, nozzle_type TEXT, bed_type TEXT NOT NULL DEFAULT '', local_mqtt_enabled INTEGER, sort_order INTEGER, last_status_source TEXT, last_status_json TEXT, updated_at TEXT)`,
		`CREATE TABLE events (id INTEGER PRIMARY KEY AUTOINCREMENT, serial TEXT, kind TEXT, message TEXT, payload_json TEXT, created_at TEXT)`,
		`INSERT INTO printers VALUES ('01PCONTROL','控制机','P1S','access-code','生产','192.168.1.8',1,'IDLE',0.4,'hardened_steel','',1,1,'local','{"print":{"gcode_state":"IDLE"}}','now')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()
	raw := buildImport3MF(t)
	storage := &fakeStorageTransport{downloads: map[string][]byte{"cache/量产件.gcode.3mf": raw}}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath}, nil, &fakeCommander{})
	srv.storageTransport = storage

	downloadReq := httptest.NewRequest(http.MethodGet, "/api/printers/01PCONTROL/storage-download?path="+url.QueryEscape("cache/量产件.gcode.3mf"), nil)
	downloadRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(downloadRec, downloadReq)
	if downloadRec.Code != http.StatusOK || !bytes.Equal(downloadRec.Body.Bytes(), raw) {
		t.Fatalf("storage download failed: %d %s", downloadRec.Code, downloadRec.Body.String())
	}
	if disposition := downloadRec.Header().Get("Content-Disposition"); !strings.Contains(disposition, "filename*=UTF-8''") {
		t.Fatalf("unicode download filename missing: %s", disposition)
	}

	importBody := []byte(`{"path":"cache/量产件.gcode.3mf"}`)
	importOnce := func() map[string]any {
		req := httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/storage-import-model", bytes.NewReader(importBody))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		srv.mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("storage import failed: %d %s", rec.Code, rec.Body.String())
		}
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		return payload
	}
	first := importOnce()
	if first["duplicate"] != false || first["model_name"] != "量产件" {
		t.Fatalf("unexpected first import: %#v", first)
	}
	second := importOnce()
	if second["duplicate"] != true || second["model_id"] != first["model_id"] || second["version_id"] != first["version_id"] {
		t.Fatalf("duplicate import was not reused: first=%#v second=%#v", first, second)
	}
	models, err := srv.allModelDetails()
	var imported map[string]any
	for _, model := range models {
		if model["name"] == "量产件" {
			imported = model
		}
	}
	if err != nil || imported == nil || len(versionsFromModel(imported)) != 1 {
		t.Fatalf("unexpected imported models: %#v err=%v", models, err)
	}
}
