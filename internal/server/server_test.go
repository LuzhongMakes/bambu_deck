package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestHealthEndpoint(t *testing.T) {
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: "../.."})
	req := httptest.NewRequest(http.MethodGet, "/api/go/health", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	capabilities, _ := payload["capabilities"].([]any)
	if payload["runtime"] != "go" || payload["ok"] != true || payload["api_contract"] != goAPIContract || len(capabilities) == 0 {
		t.Fatalf("unexpected payload: %#v", payload)
	}
}

func TestDashboardShape(t *testing.T) {
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: "../.."})
	req := httptest.NewRequest(http.MethodGet, "/api/ui/dashboard", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	for _, key := range []string{"printers", "groups", "selected_group", "events", "cloud_accounts"} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("missing key %q in %#v", key, payload)
		}
	}
}

func TestNewInitializesFreshDatabaseForColdStart(t *testing.T) {
	appRoot := t.TempDir()
	dbPath := filepath.Join(appRoot, "data", "bambu_deck.sqlite3")
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath})
	if srv.initializationErr != nil {
		t.Fatalf("cold start initialization failed: %v", srv.initializationErr)
	}
	body := bytes.NewBufferString(`{"name":"冷启动模型","group_name":"测试","tags":[]}`)
	req := httptest.NewRequest(http.MethodPost, "/api/models", body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("fresh database model create failed: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("cold start database missing: %v", err)
	}
}

func TestModelDetailRoute(t *testing.T) {
	appRoot, dbPath := createModelFixture(t)
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath})
	req := httptest.NewRequest(http.MethodGet, "/api/models/1", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d with %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	model := payload["model"].(map[string]any)
	if model["name"] != "拼豆笔" {
		t.Fatalf("unexpected model: %#v", model)
	}
}

func TestModelVersionThumbnailRoute(t *testing.T) {
	appRoot, dbPath := createModelFixture(t)
	thumbnailDir := filepath.Join(appRoot, "data", "model_library", "1", "2")
	if err := os.MkdirAll(thumbnailDir, 0o700); err != nil {
		t.Fatal(err)
	}
	var modelBuffer bytes.Buffer
	modelArchive := zip.NewWriter(&modelBuffer)
	for name, data := range map[string][]byte{
		"Metadata/plate_4.gcode":     []byte("; plate 4"),
		"Metadata/plate_4.png":       []byte("full-thumbnail"),
		"Metadata/plate_4_small.png": []byte("small-thumbnail"),
	} {
		writer, err := modelArchive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := modelArchive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(thumbnailDir, "pen.3mf"), modelBuffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	thumbnailPath := filepath.Join(thumbnailDir, "thumb.png")
	if err := os.WriteFile(thumbnailPath, []byte("stale-small-thumbnail"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE model_versions SET thumbnail_path=?, plate_gcode=? WHERE id=2", thumbnailPath, "Metadata/plate_4.gcode"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath})
	req := httptest.NewRequest(http.MethodGet, "/api/model-versions/2/thumbnail", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("unexpected content type: %s", got)
	}
	if rec.Body.String() != "full-thumbnail" {
		t.Fatalf("expected full plate thumbnail from 3MF, got %q", rec.Body.String())
	}
}

func TestModelManagementWriteRoutes(t *testing.T) {
	appRoot, dbPath := createModelFixture(t)
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath})

	createBody := bytes.NewBufferString(`{"name":"新模型","group_name":"工具","tags":["PETG","笔","PETG"]}`)
	createReq := httptest.NewRequest(http.MethodPost, "/api/models", createBody)
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK {
		t.Fatalf("expected create model 200, got %d with %s", createRec.Code, createRec.Body.String())
	}
	var createPayload map[string]any
	if err := json.Unmarshal(createRec.Body.Bytes(), &createPayload); err != nil {
		t.Fatalf("invalid create json: %v", err)
	}
	created := createPayload["model"].(map[string]any)
	if created["name"] != "新模型" {
		t.Fatalf("unexpected created model: %#v", created)
	}

	updateBody := bytes.NewBufferString(`{"name":"拼豆笔改名","group_name":"生产","tags":["PLA"]}`)
	updateReq := httptest.NewRequest(http.MethodPatch, "/api/models/1", updateBody)
	updateReq.Header.Set("Content-Type", "application/json")
	updateRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(updateRec, updateReq)
	if updateRec.Code != http.StatusOK {
		t.Fatalf("expected update model 200, got %d with %s", updateRec.Code, updateRec.Body.String())
	}
	var updatePayload map[string]any
	if err := json.Unmarshal(updateRec.Body.Bytes(), &updatePayload); err != nil {
		t.Fatalf("invalid update json: %v", err)
	}
	updated := updatePayload["model"].(map[string]any)
	if updated["name"] != "拼豆笔改名" || updated["group_name"] != "生产" {
		t.Fatalf("unexpected updated model: %#v", updated)
	}

	versionBody := bytes.NewBufferString(`{"display_name":"量产版","notes":"适合 PETG"}`)
	versionReq := httptest.NewRequest(http.MethodPatch, "/api/model-versions/2", versionBody)
	versionReq.Header.Set("Content-Type", "application/json")
	versionRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(versionRec, versionReq)
	if versionRec.Code != http.StatusOK {
		t.Fatalf("expected update version 200, got %d with %s", versionRec.Code, versionRec.Body.String())
	}
	var versionPayload map[string]any
	if err := json.Unmarshal(versionRec.Body.Bytes(), &versionPayload); err != nil {
		t.Fatalf("invalid version json: %v", err)
	}
	version := versionPayload["version"].(map[string]any)
	if version["display_name"] != "量产版" || version["notes"] != "适合 PETG" {
		t.Fatalf("unexpected version info: %#v", version)
	}
}

func TestModelsExportRouteProducesPythonCompatibleBundle(t *testing.T) {
	appRoot, dbPath := createModelFixture(t)
	versionDir := filepath.Join(appRoot, "data", "model_library", "1", "2")
	if err := os.MkdirAll(versionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	versionFile := filepath.Join(versionDir, "pen.3mf")
	if err := os.WriteFile(versionFile, []byte("fake-3mf"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath})
	req := httptest.NewRequest(http.MethodPost, "/api/models/export", bytes.NewBufferString(`{"model_ids":[1]}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected export 200, got %d with %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/zip" {
		t.Fatalf("unexpected content type: %s", got)
	}
	reader, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	files := map[string]*zip.File{}
	for _, file := range reader.File {
		files[file.Name] = file
	}
	if files["manifest.json"] == nil {
		t.Fatalf("manifest missing in zip: %#v", files)
	}
	if files["assets/1/2/pen.3mf"] == nil {
		t.Fatalf("asset missing in zip: %#v", files)
	}
	manifestFile, err := files["manifest.json"].Open()
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := io.ReadAll(manifestFile)
	_ = manifestFile.Close()
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("invalid manifest json: %v", err)
	}
	if manifest["format"] != "bambu_deck_model_bundle" || manifest["model_count"] != float64(1) {
		t.Fatalf("unexpected manifest: %#v", manifest)
	}
	models := manifest["models"].([]any)
	model := models[0].(map[string]any)
	versions := model["versions"].([]any)
	version := versions[0].(map[string]any)
	if version["asset_path"] != "assets/1/2/pen.3mf" || version["original_filename"] != "pen.gcode.3mf" {
		t.Fatalf("unexpected exported version: %#v", version)
	}
}

func TestModelsImportPreviewRouteDetectsDuplicates(t *testing.T) {
	appRoot, dbPath := createModelFixture(t)
	existingRaw := []byte("existing-version")
	existingSHA1 := sha1.Sum(existingRaw)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE model_versions SET file_sha1=? WHERE id=2", hexSHA1(existingSHA1)); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	bundle := buildPreviewBundle(t, existingRaw, buildImport3MF(t))
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("bundle_file", "models.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(bundle); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath})
	req := httptest.NewRequest(http.MethodPost, "/api/models/import-preview", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected preview 200, got %d with %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid preview json: %v", err)
	}
	preview := payload["preview"].(map[string]any)
	summary := preview["summary"].(map[string]any)
	if summary["model_count"] != float64(1) || summary["importable_version_count"] != float64(1) || summary["duplicate_version_count"] != float64(1) {
		t.Fatalf("unexpected preview summary: %#v", summary)
	}
	models := preview["models"].([]any)
	model := models[0].(map[string]any)
	if model["status"] != "append" || model["existing_model_id"] != float64(1) {
		t.Fatalf("unexpected preview model: %#v", model)
	}
	if thumbnail, _ := model["thumbnail_data_url"].(string); !strings.HasPrefix(thumbnail, "data:image/png;base64,") {
		t.Fatalf("expected preview thumbnail data URL, got %q", thumbnail)
	}
	versions := model["versions"].([]any)
	if versions[0].(map[string]any)["duplicate"] != true || versions[1].(map[string]any)["importable"] != true {
		t.Fatalf("unexpected preview versions: %#v", versions)
	}
}

func TestModelsImportRouteAppendsOnlyNewVersions(t *testing.T) {
	appRoot, dbPath := createModelFixture(t)
	existingRaw := []byte("existing-version")
	existingSHA1 := sha1.Sum(existingRaw)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE model_versions SET file_sha1=? WHERE id=2", hexSHA1(existingSHA1)); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	newRaw := buildImport3MF(t)
	bundle := buildPreviewBundle(t, existingRaw, newRaw)
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath})

	rec := performModelBundleUpload(t, srv, "/api/models/import", bundle)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected import 200, got %d with %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid import json: %v", err)
	}
	if payload["model_count"] != float64(1) || payload["version_count"] != float64(1) || payload["skipped_count"] != float64(1) {
		t.Fatalf("unexpected import counts: %#v", payload)
	}

	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var versionCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM model_versions WHERE model_id=1 AND deleted_at='' ").Scan(&versionCount); err != nil {
		t.Fatal(err)
	}
	if versionCount != 2 {
		t.Fatalf("expected two versions after import, got %d", versionCount)
	}
	var versionID int64
	var storedFilename, fileSHA1, displayName, notes, thumbnailPath, metadataJSON string
	if err := db.QueryRow(`
		SELECT id, stored_filename, file_sha1, display_name, notes, thumbnail_path, metadata_json
		FROM model_versions WHERE model_id=1 ORDER BY version_no DESC LIMIT 1
	`).Scan(&versionID, &storedFilename, &fileSHA1, &displayName, &notes, &thumbnailPath, &metadataJSON); err != nil {
		t.Fatal(err)
	}
	if displayName != "新增" || notes != "导入备注" || fileSHA1 != sha1HexForTest(newRaw) {
		t.Fatalf("unexpected imported version: id=%d sha1=%s display=%s notes=%s", versionID, fileSHA1, displayName, notes)
	}
	versionPath := filepath.Join(appRoot, "data", "model_library", "1", "3", storedFilename)
	storedRaw, err := os.ReadFile(versionPath)
	if err != nil || !bytes.Equal(storedRaw, newRaw) {
		t.Fatalf("imported model file mismatch: %v", err)
	}
	thumbnail, err := os.ReadFile(thumbnailPath)
	if err != nil || string(thumbnail) != "full-thumbnail" {
		t.Fatalf("expected full plate thumbnail, got %q error=%v", thumbnail, err)
	}
	var metadata map[string]any
	if err := json.Unmarshal([]byte(metadataJSON), &metadata); err != nil {
		t.Fatal(err)
	}
	printer := metadata["printer_model"].(map[string]any)
	if metadata["plate_gcode"] != "Metadata/plate_4.gcode" || printer["model"] != "P1S" {
		t.Fatalf("unexpected imported metadata: %#v", metadata)
	}

	second := performModelBundleUpload(t, srv, "/api/models/import", bundle)
	if second.Code != http.StatusOK {
		t.Fatalf("expected repeat import 200, got %d with %s", second.Code, second.Body.String())
	}
	var secondPayload map[string]any
	if err := json.Unmarshal(second.Body.Bytes(), &secondPayload); err != nil {
		t.Fatal(err)
	}
	if secondPayload["model_count"] != float64(0) || secondPayload["version_count"] != float64(0) || secondPayload["skipped_count"] != float64(2) {
		t.Fatalf("repeat import did not deduplicate: %#v", secondPayload)
	}
}

func TestModelVersionUploadAndDeleteRoutes(t *testing.T) {
	appRoot, dbPath := createModelFixture(t)
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath})
	raw := buildImport3MF(t)
	rec := performModelFileUpload(t, srv, "/api/models/1/versions", "production.gcode.3mf", raw)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected upload 200, got %d with %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	version := payload["version"].(map[string]any)
	versionID := int64(version["id"].(float64))
	if versionID != 3 || version["original_filename"] != "production.gcode.3mf" || version["plate_gcode"] != "Metadata/plate_4.gcode" {
		t.Fatalf("unexpected uploaded version: %#v", version)
	}
	versionDir := filepath.Join(appRoot, "data", "model_library", "1", "3")
	if _, err := os.Stat(filepath.Join(versionDir, version["stored_filename"].(string))); err != nil {
		t.Fatalf("uploaded version file missing: %v", err)
	}

	deleteReq := httptest.NewRequest(http.MethodDelete, "/api/model-versions/3", nil)
	deleteRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(deleteRec, deleteReq)
	if deleteRec.Code != http.StatusOK {
		t.Fatalf("expected version delete 200, got %d with %s", deleteRec.Code, deleteRec.Body.String())
	}
	if _, err := os.Stat(versionDir); !os.IsNotExist(err) {
		t.Fatalf("deleted version directory still exists: %v", err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var deletedAt string
	var coverVersionID int64
	if err := db.QueryRow("SELECT deleted_at FROM model_versions WHERE id=3").Scan(&deletedAt); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT cover_version_id FROM models WHERE id=1").Scan(&coverVersionID); err != nil {
		t.Fatal(err)
	}
	if deletedAt == "" || coverVersionID != 2 {
		t.Fatalf("unexpected version delete state: deleted_at=%q cover=%d", deletedAt, coverVersionID)
	}
}

func TestDeleteModelRouteRequiresConfirmationAndRemovesHistory(t *testing.T) {
	appRoot, dbPath := createModelFixture(t)
	versionDir := filepath.Join(appRoot, "data", "model_library", "1", "2")
	if err := os.MkdirAll(versionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionDir, "pen.3mf"), []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO model_print_jobs (id, model_id, version_id, status, total_count, success_count, failed_count, created_at, completed_at, request_json)
		VALUES (10, 1, 2, 'completed', 1, 1, 0, 'now', 'now', '{}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO model_print_job_items (id, job_id, serial, printer_name, status, ams_mapping_json, error, result_json, print_file, display_name, started_at, completed_at)
		VALUES (11, 10, '01PTEST', '测试机', 'success', '[]', '', '{}', 'pen.3mf', '拼豆笔', 'now', 'now')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath})

	withoutConfirm := httptest.NewRequest(http.MethodDelete, "/api/models/1", nil)
	withoutConfirmRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(withoutConfirmRec, withoutConfirm)
	if withoutConfirmRec.Code != http.StatusBadRequest {
		t.Fatalf("expected delete confirmation 400, got %d", withoutConfirmRec.Code)
	}
	deleteReq := httptest.NewRequest(http.MethodDelete, "/api/models/1?confirm=true", nil)
	deleteRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(deleteRec, deleteReq)
	if deleteRec.Code != http.StatusOK {
		t.Fatalf("expected model delete 200, got %d with %s", deleteRec.Code, deleteRec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(appRoot, "data", "model_library", "1")); !os.IsNotExist(err) {
		t.Fatalf("deleted model directory still exists: %v", err)
	}
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for table, expected := range map[string]int{"models": 0, "model_versions": 0, "model_print_jobs": 0, "model_print_job_items": 0} {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != expected {
			t.Fatalf("table %s still has %d rows", table, count)
		}
	}
}

func TestModelCollectionCascadeDeleteRoute(t *testing.T) {
	appRoot, dbPath := createModelFixture(t)
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath})

	createReq := httptest.NewRequest(http.MethodPost, "/api/model-collections", bytes.NewBufferString(`{"name":"待删除合集"}`))
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusOK {
		t.Fatalf("expected collection create 200, got %d with %s", createRec.Code, createRec.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	collectionID := int64(created["collection"].(map[string]any)["id"].(float64))

	moveReq := httptest.NewRequest(http.MethodPost, "/api/models/1/collection", bytes.NewBufferString(fmt.Sprintf(`{"collection_id":%d}`, collectionID)))
	moveReq.Header.Set("Content-Type", "application/json")
	moveRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(moveRec, moveReq)
	if moveRec.Code != http.StatusOK {
		t.Fatalf("expected model move 200, got %d with %s", moveRec.Code, moveRec.Body.String())
	}
	var moved map[string]any
	if err := json.Unmarshal(moveRec.Body.Bytes(), &moved); err != nil {
		t.Fatal(err)
	}
	if got := int64(moved["model"].(map[string]any)["collection_id"].(float64)); got != collectionID {
		t.Fatalf("model collection was not persisted: got %d want %d", got, collectionID)
	}

	deleteReq := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/model-collections/%d?delete_models=true", collectionID), nil)
	deleteRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(deleteRec, deleteReq)
	if deleteRec.Code != http.StatusOK {
		t.Fatalf("expected cascade delete 200, got %d with %s", deleteRec.Code, deleteRec.Body.String())
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var modelCount, collectionCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM models WHERE id=1").Scan(&modelCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM model_collections WHERE id=?", collectionID).Scan(&collectionCount); err != nil {
		t.Fatal(err)
	}
	if modelCount != 0 || collectionCount != 0 {
		t.Fatalf("cascade delete left rows: models=%d collections=%d", modelCount, collectionCount)
	}
}

func TestPrepareModelVersionPrintUsesCachedPrinterState(t *testing.T) {
	appRoot, dbPath := createModelFixture(t)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`UPDATE model_versions SET
			metadata_json='{"printer_model":{"raw":"Bambu Lab P1S","model":"P1S","name":"Bambu Lab P1S","label":"P1S","known":true,"source":"printer_model"},"print_time":{},"filament_usage":{}}',
			nozzle_json='{"diameter":0.4,"known":true}',
			filaments_json='[{"index":0,"type":"PLA","label":"PLA"}]',
			plate_gcode='Metadata/plate_1.gcode', bed_type='纹理 PEI 板'
		 WHERE id=2`,
		`CREATE TABLE printers (
			serial TEXT PRIMARY KEY, name TEXT, model TEXT, access_code TEXT, machine_group TEXT, host TEXT,
			online INTEGER, print_status TEXT, nozzle_diameter REAL, nozzle_type TEXT, local_mqtt_enabled INTEGER,
			sort_order INTEGER, last_status_source TEXT, last_status_json TEXT, updated_at TEXT
		)`,
		`INSERT INTO printers VALUES (
			'01PELIGIBLE', '可用机器', 'P1S', 'code', '生产', '192.168.1.10', 1, 'IDLE', 0.4, 'hardened_steel', 1,
			10, 'local', '{"print":{"gcode_state":"IDLE","ams":{"ams":[{"id":"0","tray":[{"id":"0","tray_type":"PLA","tray_color":"FF0000FF","tray_id_name":"Bambu PLA"}]}]},"vt_tray":{"id":"254","tray_type":"PLA","tray_color":"00FF00FF","tray_id_name":"外挂 PLA"}}}', 'now'
		)`,
		`INSERT INTO printers VALUES (
			'01PBUSY', '打印中机器', 'P1S', 'code', '生产', '192.168.1.11', 1, 'RUNNING', 0.4, 'hardened_steel', 1,
			20, 'local', '{"print":{"gcode_state":"RUNNING","mc_percent":30,"ams":{"ams":[{"id":"0","tray":[{"id":"1","tray_type":"PLA","tray_color":"FFFFFFFF"}]}]}}}', 'now'
		)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("exec prepare fixture: %v", err)
		}
	}
	_ = db.Close()
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath})
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE printers SET bed_type='supertack_plate' WHERE serial='01PELIGIBLE'"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	dir := filepath.Join(appRoot, "data", "model_library", "1", "2")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pen.3mf"), buildImport3MF(t), 0600); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/model-versions/2/prepare-print", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected prepare print 200, got %d with %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	printers := payload["printers"].([]any)
	if len(printers) != 2 {
		t.Fatalf("expected two printers, got %#v", printers)
	}
	eligible := printers[0].(map[string]any)
	eligiblePrinter := eligible["printer"].(map[string]any)
	if eligible["eligible"] != true || eligiblePrinter["serial"] != "01PELIGIBLE" || eligible["snapshot_enabled"] != true {
		t.Fatalf("unexpected eligible printer: %#v", eligible)
	}
	warnings := eligible["warnings"].([]any)
	if len(warnings) != 1 || !containsString(warnings, "打印板不一致：当前 冷打板，模型需要 纹理 PEI 板") {
		t.Fatalf("bed mismatch must remain eligible with a warning: %#v", eligible)
	}
	options := eligible["ams_options"].([]any)
	if len(options) != 2 {
		t.Fatalf("expected AMS and external spool options, got %#v", options)
	}
	busy := printers[1].(map[string]any)
	if busy["eligible"] != false || !containsString(busy["reasons"].([]any), "正在打印") {
		t.Fatalf("busy printer should be disabled: %#v", busy)
	}
	requirements := eligible["requirements"].(map[string]any)
	printerModel := requirements["printer_model"].(map[string]any)
	if printerModel["model"] != "P1S" {
		t.Fatalf("unexpected print requirements: %#v", requirements)
	}

	targetedReq := httptest.NewRequest(
		http.MethodPost,
		"/api/model-versions/2/prepare-print",
		strings.NewReader(`{"serials":["01PBUSY"]}`),
	)
	targetedReq.Header.Set("Content-Type", "application/json")
	targetedRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(targetedRec, targetedReq)
	if targetedRec.Code != http.StatusOK {
		t.Fatalf("expected targeted prepare print 200, got %d with %s", targetedRec.Code, targetedRec.Body.String())
	}
	var targetedPayload map[string]any
	if err := json.Unmarshal(targetedRec.Body.Bytes(), &targetedPayload); err != nil {
		t.Fatal(err)
	}
	targetedPrinters := targetedPayload["printers"].([]any)
	if len(targetedPrinters) != 1 {
		t.Fatalf("expected one targeted printer, got %#v", targetedPrinters)
	}
	targetedPrinter := targetedPrinters[0].(map[string]any)["printer"].(map[string]any)
	if targetedPrinter["serial"] != "01PBUSY" {
		t.Fatalf("unexpected targeted printer: %#v", targetedPrinter)
	}
}

func TestPrinterManagementAndRefreshRoutes(t *testing.T) {
	appRoot := t.TempDir()
	dbPath := filepath.Join(appRoot, "data", "bambu_deck.sqlite3")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	for _, stmt := range []string{
		`CREATE TABLE cloud_session (id INTEGER PRIMARY KEY CHECK (id = 1), uid INTEGER NOT NULL, username TEXT NOT NULL, display_name TEXT NOT NULL DEFAULT '', access_token TEXT NOT NULL, refresh_token TEXT NOT NULL DEFAULT '', expires_in INTEGER NOT NULL DEFAULT 0, saved_at TEXT NOT NULL)`,
		`CREATE TABLE cloud_accounts (uid INTEGER PRIMARY KEY, username TEXT, display_name TEXT NOT NULL DEFAULT '', access_token TEXT, refresh_token TEXT, expires_in INTEGER, saved_at TEXT, active INTEGER)`,
		`CREATE TABLE cloud_printer_cache (uid INTEGER PRIMARY KEY, printers_json TEXT NOT NULL DEFAULT '[]', refreshed_at TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE printer_cloud_bindings (uid INTEGER, serial TEXT, PRIMARY KEY(uid, serial))`,
		`CREATE TABLE printers (
			serial TEXT PRIMARY KEY, name TEXT, model TEXT, access_code TEXT, machine_group TEXT, host TEXT,
			online INTEGER, print_status TEXT, nozzle_diameter REAL, nozzle_type TEXT, bed_type TEXT NOT NULL DEFAULT '', local_mqtt_enabled INTEGER,
			sort_order INTEGER, last_status_source TEXT, last_status_json TEXT, updated_at TEXT
		)`,
		`CREATE TABLE events (id INTEGER PRIMARY KEY AUTOINCREMENT, serial TEXT, kind TEXT, message TEXT, payload_json TEXT NOT NULL DEFAULT '{}', created_at TEXT)`,
		`INSERT INTO printers (serial, name, model, access_code, machine_group, host, online, print_status, nozzle_diameter, nozzle_type, local_mqtt_enabled, sort_order, last_status_source, last_status_json, updated_at)
		 VALUES ('01PAAA', 'A', 'P1S', 'secret', '旧组', '192.168.1.2', 1, 'IDLE', 0.4, 'hardened_steel', 1, 20, 'local', '{}', 'now')`,
		`INSERT INTO printers (serial, name, model, access_code, machine_group, host, online, print_status, nozzle_diameter, nozzle_type, local_mqtt_enabled, sort_order, last_status_source, last_status_json, updated_at)
		 VALUES ('01PBBB', 'B', 'P1S', 'secret', '旧组', '192.168.1.3', 1, 'IDLE', 0.4, 'hardened_steel', 1, 10, 'local', '{}', 'now')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	_ = db.Close()
	srv := newServerWithDependencies(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath, PageRefreshWorkers: 2}, nil, &fakeCommander{})

	refreshReq := httptest.NewRequest(http.MethodPost, "/api/dashboard/refresh?group=__all__", nil)
	refreshRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(refreshRec, refreshReq)
	if refreshRec.Code != http.StatusOK {
		t.Fatalf("expected refresh 200, got %d with %s", refreshRec.Code, refreshRec.Body.String())
	}
	var refreshPayload map[string]any
	if err := json.Unmarshal(refreshRec.Body.Bytes(), &refreshPayload); err != nil {
		t.Fatalf("invalid refresh json: %v", err)
	}
	if refreshPayload["scheduled"] != true || refreshPayload["count"] != float64(2) {
		t.Fatalf("unexpected refresh payload: %#v", refreshPayload)
	}
	deadline := time.Now().Add(time.Second)
	for srv.dashboardRefreshActive("__all__") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if srv.dashboardRefreshActive("__all__") {
		t.Fatal("background refresh did not finish")
	}

	form := url.Values{"machine_group": {"新组"}}
	groupReq := httptest.NewRequest(http.MethodPost, "/api/printers/01PAAA/group", bytes.NewBufferString(form.Encode()))
	groupReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	groupRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(groupRec, groupReq)
	if groupRec.Code != http.StatusOK {
		t.Fatalf("expected group 200, got %d with %s", groupRec.Code, groupRec.Body.String())
	}

	var bedTypeBody bytes.Buffer
	bedTypeWriter := multipart.NewWriter(&bedTypeBody)
	if err := bedTypeWriter.WriteField("bed_type", "supertack_plate"); err != nil {
		t.Fatal(err)
	}
	_ = bedTypeWriter.Close()
	bedTypeReq := httptest.NewRequest(http.MethodPost, "/api/printers/01PAAA/bed-type", &bedTypeBody)
	bedTypeReq.Header.Set("Content-Type", bedTypeWriter.FormDataContentType())
	bedTypeRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(bedTypeRec, bedTypeReq)
	if bedTypeRec.Code != http.StatusOK {
		t.Fatalf("expected bed type 200, got %d with %s", bedTypeRec.Code, bedTypeRec.Body.String())
	}

	orderReq := httptest.NewRequest(http.MethodPost, "/api/printers/order", bytes.NewBufferString(`["01PAAA","01PBBB"]`))
	orderReq.Header.Set("Content-Type", "application/json")
	orderRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(orderRec, orderReq)
	if orderRec.Code != http.StatusOK {
		t.Fatalf("expected order 200, got %d with %s", orderRec.Code, orderRec.Body.String())
	}

	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var group, bedType string
	var sortOrder int
	if err := db.QueryRow("SELECT machine_group, sort_order, bed_type FROM printers WHERE serial='01PAAA'").Scan(&group, &sortOrder, &bedType); err != nil {
		t.Fatal(err)
	}
	if group != "新组" || sortOrder != 10 || bedType != "supertack_plate" {
		t.Fatalf("unexpected printer update: group=%s sort=%d bed=%s", group, sortOrder, bedType)
	}
}

func createModelFixture(t *testing.T) (string, string) {
	t.Helper()
	appRoot := t.TempDir()
	dbPath := filepath.Join(appRoot, "data", "bambu_deck.sqlite3")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE models (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, group_name TEXT, tags_json TEXT, cover_version_id INTEGER, created_at TEXT, updated_at TEXT)`,
		`CREATE TABLE model_versions (
			id INTEGER PRIMARY KEY AUTOINCREMENT, model_id INTEGER, version_no INTEGER, original_filename TEXT,
			stored_filename TEXT, file_size INTEGER, file_sha1 TEXT, display_name TEXT, notes TEXT,
			thumbnail_path TEXT, metadata_json TEXT, plate_gcode TEXT, bed_type TEXT, nozzle_json TEXT,
			filaments_json TEXT, created_at TEXT, deleted_at TEXT
		)`,
		`CREATE TABLE model_print_jobs (id INTEGER PRIMARY KEY AUTOINCREMENT, model_id INTEGER, version_id INTEGER, status TEXT, total_count INTEGER, success_count INTEGER, failed_count INTEGER, created_at TEXT, completed_at TEXT, request_json TEXT)`,
		`CREATE TABLE model_print_job_items (id INTEGER PRIMARY KEY AUTOINCREMENT, job_id INTEGER, serial TEXT, printer_name TEXT, status TEXT, ams_mapping_json TEXT, error TEXT, result_json TEXT, print_file TEXT, display_name TEXT, started_at TEXT, completed_at TEXT)`,
		`INSERT INTO models (id, name, group_name, tags_json, cover_version_id, created_at, updated_at) VALUES (1, '拼豆笔', '工具', '["PETG"]', 2, 'now', 'now')`,
		`INSERT INTO model_versions (id, model_id, version_no, original_filename, stored_filename, file_size, file_sha1, display_name, notes, thumbnail_path, metadata_json, plate_gcode, bed_type, nozzle_json, filaments_json, created_at, deleted_at)
		 VALUES (2, 1, 1, 'pen.gcode.3mf', 'pen.3mf', 1, 'sha1', '', '', '', '{}', 'Metadata/plate_1.gcode', 'textured_plate', '{}', '[]', 'now', '')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	return appRoot, dbPath
}

func buildPreviewBundle(t *testing.T, existingRaw []byte, newRaw []byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	manifest := map[string]any{
		"format":      "bambu_deck_model_bundle",
		"version":     1,
		"exported_at": "2026-07-22T00:00:00Z",
		"model_count": 1,
		"models": []any{
			map[string]any{
				"id":         99,
				"name":       "拼豆笔",
				"group_name": "工具",
				"tags":       []string{"PETG"},
				"versions": []any{
					map[string]any{
						"version_no":        1,
						"original_filename": "existing.gcode.3mf",
						"display_name":      "已有",
						"asset_path":        "assets/99/1/existing.3mf",
					},
					map[string]any{
						"version_no":        2,
						"original_filename": "new.gcode.3mf",
						"display_name":      "新增",
						"notes":             "导入备注",
						"asset_path":        "assets/99/2/new.3mf",
					},
				},
			},
		},
	}
	manifestData, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"manifest.json":            manifestData,
		"assets/99/1/existing.3mf": existingRaw,
		"assets/99/2/new.3mf":      newRaw,
	} {
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func buildImport3MF(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	files := map[string][]byte{
		"3D/3dmodel.model":                 []byte("<model />"),
		"Metadata/plate_4.gcode":           []byte("; model printing time: 10m; total estimated time: 12m\n; total filament weight [g] = 8.5\nG1 X2 Y4 E0.3\n"),
		"Metadata/project_settings.config": []byte(`{"nozzle_diameter":"0.4","filament_type":["PLA"],"printer_model":"Bambu Lab P1S","curr_bed_type":"textured_plate"}`),
		"Metadata/plate_4.png":             []byte("full-thumbnail"),
		"Metadata/plate_4_small.png":       []byte("small-thumbnail"),
	}
	for name, data := range files {
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func performModelBundleUpload(t *testing.T, srv *Server, route string, bundle []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("bundle_file", "models.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(bundle); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, route, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	return rec
}

func performModelFileUpload(t *testing.T, srv *Server, route string, filename string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("model_file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, route, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	return rec
}

func sha1HexForTest(data []byte) string {
	sum := sha1.Sum(data)
	return hexSHA1(sum)
}

func containsString(values []any, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func hexSHA1(sum [20]byte) string {
	return string([]byte{
		"0123456789abcdef"[sum[0]>>4], "0123456789abcdef"[sum[0]&0x0f],
		"0123456789abcdef"[sum[1]>>4], "0123456789abcdef"[sum[1]&0x0f],
		"0123456789abcdef"[sum[2]>>4], "0123456789abcdef"[sum[2]&0x0f],
		"0123456789abcdef"[sum[3]>>4], "0123456789abcdef"[sum[3]&0x0f],
		"0123456789abcdef"[sum[4]>>4], "0123456789abcdef"[sum[4]&0x0f],
		"0123456789abcdef"[sum[5]>>4], "0123456789abcdef"[sum[5]&0x0f],
		"0123456789abcdef"[sum[6]>>4], "0123456789abcdef"[sum[6]&0x0f],
		"0123456789abcdef"[sum[7]>>4], "0123456789abcdef"[sum[7]&0x0f],
		"0123456789abcdef"[sum[8]>>4], "0123456789abcdef"[sum[8]&0x0f],
		"0123456789abcdef"[sum[9]>>4], "0123456789abcdef"[sum[9]&0x0f],
		"0123456789abcdef"[sum[10]>>4], "0123456789abcdef"[sum[10]&0x0f],
		"0123456789abcdef"[sum[11]>>4], "0123456789abcdef"[sum[11]&0x0f],
		"0123456789abcdef"[sum[12]>>4], "0123456789abcdef"[sum[12]&0x0f],
		"0123456789abcdef"[sum[13]>>4], "0123456789abcdef"[sum[13]&0x0f],
		"0123456789abcdef"[sum[14]>>4], "0123456789abcdef"[sum[14]&0x0f],
		"0123456789abcdef"[sum[15]>>4], "0123456789abcdef"[sum[15]&0x0f],
		"0123456789abcdef"[sum[16]>>4], "0123456789abcdef"[sum[16]&0x0f],
		"0123456789abcdef"[sum[17]>>4], "0123456789abcdef"[sum[17]&0x0f],
		"0123456789abcdef"[sum[18]>>4], "0123456789abcdef"[sum[18]&0x0f],
		"0123456789abcdef"[sum[19]>>4], "0123456789abcdef"[sum[19]&0x0f],
	})
}

func TestModelsExport3MFDirectAndArchive(t *testing.T) {
	appRoot, dbPath := createModelFixture(t)
	versionDir := filepath.Join(appRoot, "data", "model_library", "1", "2")
	if err := os.MkdirAll(versionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionDir, "pen.3mf"), []byte("first-3mf"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := New(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath})
	req := httptest.NewRequest(http.MethodPost, "/api/models/export", bytes.NewBufferString(`{"model_ids":[1],"format":"3mf"}`))
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/vnd.ms-package.3dmanufacturing-3dmodel+xml" || rec.Body.String() != "first-3mf" {
		t.Fatalf("unexpected direct 3mf export: %d %s %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO model_versions (id, model_id, version_no, original_filename, stored_filename, file_size, file_sha1, display_name, notes, thumbnail_path, metadata_json, plate_gcode, bed_type, nozzle_json, filaments_json, created_at, deleted_at)
		VALUES (3, 1, 2, 'pen-v2.gcode.3mf', 'pen-v2.3mf', 1, 'sha2', '', '', '', '{}', '', '', '{}', '[]', 'now', '')`)
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	versionDir = filepath.Join(appRoot, "data", "model_library", "1", "3")
	if err := os.MkdirAll(versionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionDir, "pen-v2.3mf"), []byte("second-3mf"), 0o600); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/models/export", bytes.NewBufferString(`{"model_ids":[1],"format":"3mf"}`))
	rec = httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("unexpected 3mf archive response: %d %s", rec.Code, rec.Body.String())
	}
	reader, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.File) != 2 {
		t.Fatalf("expected two 3mf files, got %#v", reader.File)
	}
	for _, file := range reader.File {
		if file.Name == "manifest.json" || !strings.HasSuffix(strings.ToLower(file.Name), ".3mf") {
			t.Fatalf("3mf-only archive contains unexpected file: %s", file.Name)
		}
	}
}
