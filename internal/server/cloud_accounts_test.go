package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"bambu-deck-go/internal/cloud"
	"bambu-deck-go/internal/printers"
)

type fakeCloudClient struct {
	sentAccounts    []string
	login           cloud.LoginResult
	printers        []cloud.Printer
	fetchErr        error
	tasks           cloud.TaskHistory
	profile         map[string]any
	reprintCalls    []string
	reprintOptions  []map[string]any
	reprintTasks    []cloud.TaskInfo
	mwDownloads     []string
	firmware        cloud.FirmwareInfo
	deviceInfo      map[string]any
	camera          map[string]any
	cameraRaw       map[string]any
	cameraRawCalls  int
	notifications   map[string]any
	slicerSettings  map[string]any
	slicerResources map[string]any
	renamed         []string
}

func (f *fakeCloudClient) SendCode(_ context.Context, account string) error {
	f.sentAccounts = append(f.sentAccounts, account)
	return nil
}

func (f *fakeCloudClient) LoginWithCode(_ context.Context, _, _ string) (cloud.LoginResult, error) {
	return f.login, nil
}

func (f *fakeCloudClient) LoginWithPassword(_ context.Context, _, _ string) (cloud.LoginResult, error) {
	return f.login, nil
}

func (f *fakeCloudClient) FetchPrinters(_ context.Context, _ string) ([]cloud.Printer, error) {
	return f.printers, f.fetchErr
}

func (f *fakeCloudClient) FetchCurrentPrints(_ context.Context, _ string, _ map[string]map[string]any) (map[string]cloud.TaskInfo, error) {
	return map[string]cloud.TaskInfo{}, nil
}

func (f *fakeCloudClient) FetchTasks(_ context.Context, _, _, _ string, _ int) (cloud.TaskHistory, error) {
	return f.tasks, nil
}

func (f *fakeCloudClient) FetchProfile(_ context.Context, _, _, _ string) (map[string]any, error) {
	return f.profile, f.fetchErr
}

func (f *fakeCloudClient) ReprintTask(_ context.Context, _ string, task cloud.TaskInfo, serial string, options map[string]any) (map[string]any, error) {
	f.reprintCalls = append(f.reprintCalls, serial+":"+fmt.Sprint(task["task_id"]))
	f.reprintOptions = append(f.reprintOptions, options)
	f.reprintTasks = append(f.reprintTasks, task)
	return map[string]any{"code": 0, "taskId": "new-task"}, f.fetchErr
}

func (f *fakeCloudClient) DownloadMakerWorld3MF(_ context.Context, _ string, task cloud.TaskInfo) ([]byte, error) {
	f.mwDownloads = append(f.mwDownloads, fmt.Sprint(task["task_id"])+":"+fmt.Sprint(task["instance_id"]))
	return []byte("mw-3mf"), f.fetchErr
}

func (f *fakeCloudClient) FetchFirmware(_ context.Context, _, _ string) (cloud.FirmwareInfo, error) {
	return f.firmware, nil
}

func (f *fakeCloudClient) FetchDeviceInfo(_ context.Context, _, _ string) (map[string]any, error) {
	return f.deviceInfo, f.fetchErr
}

func (f *fakeCloudClient) FetchCameraCredentials(_ context.Context, _, _ string) (map[string]any, error) {
	return f.camera, f.fetchErr
}

func (f *fakeCloudClient) FetchCameraCredentialsRaw(_ context.Context, _, _ string) (map[string]any, error) {
	f.cameraRawCalls++
	if f.cameraRaw != nil {
		return f.cameraRaw, f.fetchErr
	}
	return f.camera, f.fetchErr
}

func (f *fakeCloudClient) FetchNotifications(_ context.Context, _, _ string, _ bool) (map[string]any, error) {
	return f.notifications, f.fetchErr
}

func (f *fakeCloudClient) FetchSlicerSettings(_ context.Context, _, _, _ string) (map[string]any, error) {
	return f.slicerSettings, f.fetchErr
}

func (f *fakeCloudClient) FetchSlicerResources(_ context.Context, _, _, _ string) (map[string]any, error) {
	return f.slicerResources, f.fetchErr
}

func (f *fakeCloudClient) UpdateDeviceName(_ context.Context, _, serial, name string) error {
	f.renamed = append(f.renamed, serial+":"+name)
	return nil
}

func TestCloudDetailRoutes(t *testing.T) {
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
			t.Fatalf("schema: %v", err)
		}
	}
	if _, err := db.Exec(`INSERT INTO cloud_accounts (uid, username, access_token, saved_at, active) VALUES (88, 'u_88', 'token', 'now', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO cloud_session (id, uid, username, access_token, saved_at) VALUES (1, 88, 'u_88', 'token', 'now')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO cloud_printer_cache (uid, printers_json, refreshed_at, last_error) VALUES (88, '[{"serial":"01PTEST","name":"测试机"}]', 'now', '')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO printers VALUES ('01PTEST','测试机','P1S','access','工作室','192.168.1.9',1,'IDLE',0.4,'stainless_steel','',1,1,'cloud','{"print":{"gcode_state":"IDLE"}}','now')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	fake := &fakeCloudClient{
		tasks: cloud.TaskHistory{Total: 2, Tasks: []cloud.TaskInfo{
			{"task_id": "task-1", "serial": "01PTEST", "name": "历史任务", "profile_id": "12345", "model_id": "model-1", "thumbnail_url": "https://example.test/history.png", "plate_index": 4, "reprintable": true, "use_ams": true, "ams_mapping": []int{0}, "ams_mapping2": []map[string]any{{"amsId": 255, "slotId": 255}}, "ams_detail_mapping": []map[string]any{{"ams": 0}}, "instance_id": "987", "makerworld_export_available": true},
			{"task_id": "task-original", "serial": "01PTEST", "name": "原始历史任务", "profile_id": "12345", "model_id": "model-1", "thumbnail_url": "https://example.test/original.png", "plate_index": 4, "reprintable": true, "use_ams": true, "ams_mapping": []int{2}, "ams_mapping2": []map[string]any{{"amsId": 0, "slotId": 2}}, "ams_detail_mapping": []map[string]any{{"ams": 2, "filamentType": "PLA"}}, "filament_setting_ids": []string{"GFA00"}},
		}},
		profile:         map[string]any{"filename": "历史任务.gcode.3mf", "url": "https://model-file.bambulab.com/signed/task-1"},
		firmware:        cloud.FirmwareInfo{"serial": "01PTEST", "current_version": "01.07.00.00"},
		deviceInfo:      map[string]any{"dev_id": "01PTEST", "name": "测试机"},
		camera:          map[string]any{"available": true, "ttcode_hint": "ABC****9XYZ", "has_authkey": true},
		cameraRaw:       map[string]any{"ttcode": "ABC123456789XYZ", "authkey": "auth-secret", "passwd": "video-password", "region": "cn", "type": "tutk"},
		notifications:   map[string]any{"notifications": []any{map[string]any{"id": "n-1"}}},
		slicerSettings:  map[string]any{"settings": []any{map[string]any{"id": "s-1"}}},
		slicerResources: map[string]any{"resources": []any{map[string]any{"type": "plugin"}}},
		printers:        []cloud.Printer{{Serial: "01PTEST", Name: "新名称", CloudName: "新名称", Model: "P1S"}},
	}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath}, nil, &fakeCommander{
		fetchResults: []printers.Result{{
			OK: true, Serial: "01PTEST", Source: "cloud",
			Payload: map[string]any{"print": map[string]any{"gcode_state": "IDLE"}},
		}, {
			OK: true, Serial: "01PTEST", Source: "cloud",
			Payload: map[string]any{"print": map[string]any{"gcode_state": "IDLE"}},
		}},
	})
	srv.cloudClient = fake
	if err := srv.store.Initialize(); err != nil {
		t.Fatal(err)
	}

	for _, target := range []string{
		"/api/cloud/tasks?serial=01PTEST&limit=5",
		"/api/cloud/printers/01PTEST/firmware",
		"/api/cloud/printers/01PTEST/device-info",
		"/api/cloud/printers/01PTEST/camera-credentials",
		"/api/cloud/printers/01PTEST/camera-stream-status",
		"/api/cloud/notifications?unread=true",
		"/api/cloud/slicer-settings",
		"/api/cloud/slicer-resources",
	} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		srv.mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("cloud detail request failed: %s status=%d body=%s", target, rec.Code, rec.Body.String())
		}
	}

	if fake.cameraRawCalls != 1 {
		t.Fatalf("camera credential endpoint bypassed cache: calls=%d", fake.cameraRawCalls)
	}

	previewReq := httptest.NewRequest(http.MethodGet, "/api/cloud/tasks/task-1/reprint?serial=01PTEST", nil)
	previewRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(previewRec, previewReq)
	if previewRec.Code != http.StatusOK || !strings.Contains(previewRec.Body.String(), `"plate_index":4`) || len(fake.reprintCalls) != 0 {
		t.Fatalf("cloud task reprint preview failed: %d %s calls=%#v", previewRec.Code, previewRec.Body.String(), fake.reprintCalls)
	}
	reprintReq := httptest.NewRequest(http.MethodPost, "/api/cloud/tasks/task-1/reprint?serial=01PTEST", nil)
	reprintRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(reprintRec, reprintReq)
	if reprintRec.Code != http.StatusOK || !strings.Contains(reprintRec.Body.String(), `"status":"submitted"`) || len(fake.reprintCalls) != 1 || fake.reprintCalls[0] != "01PTEST:task-1" || fake.reprintOptions[0]["bed_leveling"] != false || fake.reprintOptions[0]["timelapse"] != false {
		t.Fatalf("cloud task reprint failed: %d %s calls=%#v", reprintRec.Code, reprintRec.Body.String(), fake.reprintCalls)
	}
	if fake.reprintTasks[0]["ams_context_recovered"] != true || !reflect.DeepEqual(fake.reprintTasks[0]["ams_mapping"], []int{2}) {
		t.Fatalf("server did not recover AMS context: %#v", fake.reprintTasks[0])
	}
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE printers SET model='A1 mini' WHERE serial='01PTEST'`); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		rec := httptest.NewRecorder()
		srv.mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/cloud/tasks/task-1/reprint?serial=01PTEST", nil))
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "暂不支持该机型") || len(fake.reprintCalls) != 1 {
			t.Fatalf("unexpected reprint result: %s %d %s", method, rec.Code, rec.Body.String())
		}
	}
	history := httptest.NewRecorder()
	srv.mux.ServeHTTP(history, httptest.NewRequest(http.MethodGet, "/api/cloud/tasks?serial=01PTEST", nil))
	if history.Code != http.StatusOK || !strings.Contains(history.Body.String(), "暂不支持该机型") || !strings.Contains(history.Body.String(), "task-1") {
		t.Fatalf("history should remain readable: %d %s", history.Code, history.Body.String())
	}

	mwReq := httptest.NewRequest(http.MethodGet, "/api/cloud/tasks/task-1/makerworld-3mf?serial=01PTEST", nil)
	mwRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(mwRec, mwReq)
	if mwRec.Code != http.StatusOK || mwRec.Body.String() != "mw-3mf" || len(fake.mwDownloads) != 1 || !strings.Contains(mwRec.Header().Get("Content-Disposition"), "filename*=UTF-8''") {
		t.Fatalf("makerworld download failed: %d %s downloads=%#v", mwRec.Code, mwRec.Body.String(), fake.mwDownloads)
	}

	renameReq := httptest.NewRequest(http.MethodPatch, "/api/cloud/printers/01PTEST/name", bytes.NewBufferString(`{"name":"新名称"}`))
	renameReq.Header.Set("Content-Type", "application/json")
	renameRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(renameRec, renameReq)
	if renameRec.Code != http.StatusOK || len(fake.renamed) != 1 || fake.renamed[0] != "01PTEST:新名称" {
		t.Fatalf("rename failed: status=%d body=%s calls=%#v", renameRec.Code, renameRec.Body.String(), fake.renamed)
	}

	unknownReq := httptest.NewRequest(http.MethodGet, "/api/cloud/printers/01PUNKNOWN/firmware", nil)
	unknownRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(unknownRec, unknownReq)
	if unknownRec.Code != http.StatusNotFound {
		t.Fatalf("unknown cloud printer was accepted: %d %s", unknownRec.Code, unknownRec.Body.String())
	}
}

func TestCloudLoginImportAndManualPrinter(t *testing.T) {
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
			t.Fatalf("schema: %v", err)
		}
	}
	if _, err := db.Exec(`
		INSERT INTO printers (
			serial, name, model, access_code, machine_group, host, online, print_status,
			nozzle_diameter, nozzle_type, local_mqtt_enabled, sort_order, last_status_source, last_status_json, updated_at
		) VALUES ('01PKEEP', '旧名称', 'P1S', 'old', '工作室', '192.168.1.8', 1, 'IDLE', 0.4, 'stainless_steel', 1, 30, 'local', '{"print":{"gcode_state":"IDLE"}}', 'old')
	`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	diameter := 0.4
	fake := &fakeCloudClient{
		login: cloud.LoginResult{Session: &cloud.Session{
			UID: 88, Username: "u_88", AccessToken: "secret-cloud-token", RefreshToken: "refresh", ExpiresIn: 3600, SavedAt: "2026-07-22T00:00:00Z",
		}, Message: "登录成功"},
		printers: []cloud.Printer{
			{Serial: "01PKEEP", Name: "云名称", CloudName: "云名称", CloudNameSource: "dev_name", Model: "P1S", AccessCode: "new-code", Online: true, PrintStatus: "IDLE", NozzleDiameter: &diameter, NozzleType: "hardened_steel", CloudBind: map[string]any{"dev_id": "01PKEEP"}},
			{Serial: "01PSKIP", Name: "未选择", Model: "P1S", AccessCode: "skip-code", Online: true, CloudBind: map[string]any{"dev_id": "01PSKIP"}},
		},
	}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath}, nil, &fakeCommander{})
	srv.cloudClient = fake

	loginForm := url.Values{"account": {"13800138000"}, "code": {"123456"}}
	loginReq := httptest.NewRequest(http.MethodPost, "/api/cloud/login-code", strings.NewReader(loginForm.Encode()))
	loginReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK || strings.Contains(loginRec.Body.String(), "secret-cloud-token") {
		t.Fatalf("unsafe login response: status=%d body=%s", loginRec.Code, loginRec.Body.String())
	}
	var loginPayload map[string]any
	if err := json.Unmarshal(loginRec.Body.Bytes(), &loginPayload); err != nil {
		t.Fatal(err)
	}
	if loginPayload["ok"] != true || loginPayload["session"].(map[string]any)["has_access_token"] != true {
		t.Fatalf("unexpected login response: %#v", loginPayload)
	}
	passwordForm := url.Values{"account": {"user@example.com"}, "password": {"password"}}
	passwordReq := httptest.NewRequest(http.MethodPost, "/api/cloud/login", strings.NewReader(passwordForm.Encode()))
	passwordReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	passwordRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(passwordRec, passwordReq)
	if passwordRec.Code != http.StatusOK || strings.Contains(passwordRec.Body.String(), "secret-cloud-token") || strings.Contains(passwordRec.Body.String(), "password") {
		t.Fatalf("unsafe password login response: status=%d body=%s", passwordRec.Code, passwordRec.Body.String())
	}

	importReq := httptest.NewRequest(http.MethodPost, "/api/cloud/import-selected-printers", bytes.NewBufferString(`{"serials":["01PKEEP"]}`))
	importReq.Header.Set("Content-Type", "application/json")
	importRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(importRec, importReq)
	if importRec.Code != http.StatusOK {
		t.Fatalf("import failed: %d %s", importRec.Code, importRec.Body.String())
	}

	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var token string
	if err := db.QueryRow("SELECT access_token FROM cloud_session WHERE id=1").Scan(&token); err != nil || token != "secret-cloud-token" {
		t.Fatalf("session not saved: token=%q err=%v", token, err)
	}
	var group, host string
	var localMQTT, sortOrder int
	if err := db.QueryRow("SELECT machine_group, host, local_mqtt_enabled, sort_order FROM printers WHERE serial='01PKEEP'").Scan(&group, &host, &localMQTT, &sortOrder); err != nil {
		t.Fatal(err)
	}
	if group != "工作室" || host != "192.168.1.8" || localMQTT != 1 || sortOrder != 30 {
		t.Fatalf("local fields changed: group=%s host=%s mqtt=%d sort=%d", group, host, localMQTT, sortOrder)
	}
	var skipped int
	_ = db.QueryRow("SELECT COUNT(*) FROM printers WHERE serial='01PSKIP'").Scan(&skipped)
	if skipped != 0 {
		t.Fatal("unselected cloud printer was imported")
	}
	allReq := httptest.NewRequest(http.MethodPost, "/api/cloud/import-printers", nil)
	allRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(allRec, allReq)
	if allRec.Code != http.StatusOK {
		t.Fatalf("import all failed: %d %s", allRec.Code, allRec.Body.String())
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM printers WHERE serial='01PSKIP'").Scan(&skipped); err != nil || skipped != 1 {
		t.Fatalf("all import did not include second printer: count=%d err=%v", skipped, err)
	}
	if _, err := db.Exec("INSERT INTO printer_cloud_bindings (uid, serial, bound_at) VALUES (999, '01PKEEP', 'test')"); err != nil {
		t.Fatal(err)
	}
	removeReq := httptest.NewRequest(http.MethodDelete, "/api/cloud/printers/01PKEEP/binding", nil)
	removeRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(removeRec, removeReq)
	if removeRec.Code != http.StatusOK {
		t.Fatalf("unbind failed: %d %s", removeRec.Code, removeRec.Body.String())
	}
	var currentBindings, otherBindings, retainedPrinter int
	if err := db.QueryRow("SELECT COUNT(*) FROM printer_cloud_bindings WHERE uid=88 AND serial='01PKEEP'").Scan(&currentBindings); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM printer_cloud_bindings WHERE uid=999 AND serial='01PKEEP'").Scan(&otherBindings); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM printers WHERE serial='01PKEEP'").Scan(&retainedPrinter); err != nil {
		t.Fatal(err)
	}
	if currentBindings != 0 || otherBindings != 1 || retainedPrinter != 1 {
		t.Fatalf("unbind affected unexpected records: current=%d other=%d printer=%d", currentBindings, otherBindings, retainedPrinter)
	}

	manualForm := url.Values{"serial": {"01PMANUAL"}, "name": {"手动机"}, "model": {"P1S"}, "machine_group": {"手动组"}, "host": {"192.168.1.9"}, "access_code": {"manual-code"}}
	manualReq := httptest.NewRequest(http.MethodPost, "/api/printers/manual", strings.NewReader(manualForm.Encode()))
	manualReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	manualRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(manualRec, manualReq)
	if manualRec.Code != http.StatusOK || strings.Contains(manualRec.Body.String(), "manual-code") {
		t.Fatalf("manual add failed or leaked access code: %d %s", manualRec.Code, manualRec.Body.String())
	}
	var bindingCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM printer_cloud_bindings WHERE uid=88 AND serial='01PMANUAL'").Scan(&bindingCount); err != nil || bindingCount != 1 {
		t.Fatalf("manual printer not bound: count=%d err=%v", bindingCount, err)
	}
}

func TestModelsPageRedirectsToUnifiedUI(t *testing.T) {
	srv := newServerWithDependencies(Config{AppRoot: t.TempDir()}, nil, &fakeCommander{})
	req := httptest.NewRequest(http.MethodGet, "/models", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/ui" {
		t.Fatalf("unexpected models redirect: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func cloudSchemaStatements() []string {
	return []string{
		`CREATE TABLE cloud_session (id INTEGER PRIMARY KEY CHECK (id = 1), uid INTEGER NOT NULL, username TEXT NOT NULL, display_name TEXT NOT NULL DEFAULT '', access_token TEXT NOT NULL, refresh_token TEXT NOT NULL DEFAULT '', expires_in INTEGER NOT NULL DEFAULT 0, saved_at TEXT NOT NULL)`,
		`CREATE TABLE cloud_accounts (uid INTEGER PRIMARY KEY, username TEXT NOT NULL, display_name TEXT NOT NULL DEFAULT '', access_token TEXT NOT NULL, refresh_token TEXT NOT NULL DEFAULT '', expires_in INTEGER NOT NULL DEFAULT 0, saved_at TEXT NOT NULL, active INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE cloud_printer_cache (uid INTEGER PRIMARY KEY, printers_json TEXT NOT NULL DEFAULT '[]', refreshed_at TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE printer_cloud_bindings (uid INTEGER NOT NULL, serial TEXT NOT NULL, bound_at TEXT NOT NULL, PRIMARY KEY(uid, serial))`,
		`CREATE TABLE printers (serial TEXT PRIMARY KEY, name TEXT NOT NULL, model TEXT NOT NULL, access_code TEXT NOT NULL, machine_group TEXT NOT NULL DEFAULT '未分组', host TEXT NOT NULL DEFAULT '', online INTEGER NOT NULL DEFAULT 0, print_status TEXT NOT NULL DEFAULT '', nozzle_diameter REAL, nozzle_type TEXT NOT NULL DEFAULT '', bed_type TEXT NOT NULL DEFAULT '', local_mqtt_enabled INTEGER NOT NULL DEFAULT 0, sort_order INTEGER NOT NULL DEFAULT 0, last_status_source TEXT NOT NULL DEFAULT '', last_status_json TEXT NOT NULL DEFAULT '{}', updated_at TEXT NOT NULL)`,
		`CREATE TABLE events (id INTEGER PRIMARY KEY AUTOINCREMENT, serial TEXT NOT NULL, kind TEXT NOT NULL, message TEXT NOT NULL, payload_json TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL)`,
	}
}
