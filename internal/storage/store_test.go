package storage

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestStoreWaitsForConcurrentSQLiteWriter(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bambu_deck.sqlite3")
	store := Store{DatabasePath: dbPath}
	if err := store.Initialize(); err != nil {
		t.Fatal(err)
	}
	locker, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Close()
	tx, err := locker.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("INSERT INTO events (serial, kind, message, payload_json, created_at) VALUES ('01PLOCK','test','lock','{}','now')"); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(150 * time.Millisecond)
		_ = tx.Commit()
		close(released)
	}()
	started := time.Now()
	if err := store.AddEvent("01PWAIT", "test", "waited", map[string]any{}); err != nil {
		t.Fatalf("write did not wait for SQLite lock: %v", err)
	}
	<-released
	if time.Since(started) < 100*time.Millisecond {
		t.Fatal("test write completed before the competing transaction released its lock")
	}
}

func TestPrinterDebugEventsRespectSwitchIsolationAndLimit(t *testing.T) {
	store := Store{DatabasePath: filepath.Join(t.TempDir(), "bambu_deck.sqlite3")}
	if err := store.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := store.AddPrinterDebugEvent("01PDEBUG1", "storage.download", 200, "path=cache/test.3mf", 12); err != nil {
		t.Fatal(err)
	}
	logs, err := store.PrinterDebugLogs("01PDEBUG1", 10)
	if err != nil || len(logs) != 0 {
		t.Fatalf("debug logging should be disabled by default: logs=%v err=%v", logs, err)
	}
	if err := store.SetPrinterDebugEnabled(true); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 3005; index++ {
		if err := store.AddPrinterDebugEvent("01PDEBUG1", "mqtt.status.cloud", 200, "dashboard refresh", int64(index)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.AddPrinterDebugEvent("01PDEBUG2", "storage.scan.cache", 200, "files=1", 5); err != nil {
		t.Fatal(err)
	}
	logs, err = store.PrinterDebugLogs("01PDEBUG1", 3000)
	if err != nil || len(logs) != 3000 {
		t.Fatalf("expected per-printer limit of 3000: count=%d err=%v", len(logs), err)
	}
	first := logs[0]
	if first["operation"] != "mqtt.status.cloud" || first["detail"] != "dashboard refresh" {
		t.Fatalf("event fields were not preserved: %#v", first)
	}
	other, err := store.PrinterDebugLogs("01PDEBUG2", 10)
	if err != nil || len(other) != 1 || other[0]["serial"] != "01PDEBUG2" {
		t.Fatalf("printer logs were not isolated: %#v err=%v", other, err)
	}
	if err := store.SetPrinterDebugEnabled(false); err != nil {
		t.Fatal(err)
	}
	if err := store.AddPrinterDebugEvent("01PDEBUG1", "storage.download", 200, "path=cache/after.3mf", 1); err != nil {
		t.Fatal(err)
	}
	logs, err = store.PrinterDebugLogs("01PDEBUG1", 3000)
	if err != nil || len(logs) != 3000 || logs[len(logs)-1]["detail"] != "dashboard refresh" {
		t.Fatalf("disabled diagnostics should stop collecting without deleting prior data: count=%d err=%v", len(logs), err)
	}
}

func TestPruneSlicerJobsKeepsThreeTerminalAndPreservesRunning(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bambu_deck.sqlite3")
	store := Store{DatabasePath: dbPath}
	if err := store.Initialize(); err != nil {
		t.Fatal(err)
	}
	draft, err := store.CreateSlicerDraft("history", "", 1, 1, "0.20")
	if err != nil {
		t.Fatal(err)
	}
	terminalIDs := []int64{}
	for index := 0; index < 5; index++ {
		job, createErr := store.CreateSlicerJob(int64Value(draft["id"]), "plate_1", "request.json")
		if createErr != nil {
			t.Fatal(createErr)
		}
		jobID := int64Value(job["id"])
		terminalIDs = append(terminalIDs, jobID)
		if _, finishErr := store.FinishSlicerJob(jobID, "succeeded", 100, "result.json", "output.gcode.3mf", ""); finishErr != nil {
			t.Fatal(finishErr)
		}
	}
	running, err := store.CreateSlicerJob(int64Value(draft["id"]), "plate_1", "running.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.StartSlicerJob(int64Value(running["id"]), "test", int64(os.Getpid()), "running.log"); err != nil {
		t.Fatal(err)
	}
	stale, err := store.PruneSlicerJobs(int64Value(draft["id"]), 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 2 {
		t.Fatalf("expected 2 stale jobs, got %d", len(stale))
	}
	jobs, err := store.SlicerJobs(func() *int64 { value := int64Value(draft["id"]); return &value }())
	if err != nil {
		t.Fatal(err)
	}
	terminalCount := 0
	runningFound := false
	for _, job := range jobs {
		if stringValue(job["status"]) == "succeeded" {
			terminalCount++
		}
		if int64Value(job["id"]) == int64Value(running["id"]) && stringValue(job["status"]) == "running" {
			runningFound = true
		}
	}
	if terminalCount != 3 || !runningFound {
		t.Fatalf("unexpected retained jobs: %#v", jobs)
	}
}

func TestCommandStatusPersistenceAndOfflineLifecycle(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bambu_deck.sqlite3")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE cloud_session (uid INTEGER PRIMARY KEY, username TEXT, display_name TEXT NOT NULL DEFAULT '', access_token TEXT, saved_at TEXT)`,
		`CREATE TABLE printers (serial TEXT PRIMARY KEY, name TEXT, model TEXT, access_code TEXT, machine_group TEXT, host TEXT, online INTEGER, print_status TEXT, nozzle_diameter REAL, nozzle_type TEXT, bed_type TEXT NOT NULL DEFAULT '', local_mqtt_enabled INTEGER, sort_order INTEGER, last_status_source TEXT, last_status_json TEXT, updated_at TEXT)`,
		`CREATE TABLE events (id INTEGER PRIMARY KEY AUTOINCREMENT, serial TEXT, kind TEXT, message TEXT, payload_json TEXT, created_at TEXT)`,
		`INSERT INTO cloud_session (uid, username, access_token, saved_at) VALUES (7, 'account', 'cloud-token', 'now')`,
		`INSERT INTO printers VALUES ('01PSTATUS','P1S','P1S','access','group','192.168.1.8',0,'离线',0.4,'stainless_steel','',0,1,'offline','{"print":{"mc_percent":12},"bambu_deck_offline":{"error":"old"}}','now')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()
	store := Store{DatabasePath: dbPath}
	credentials, err := store.ActiveCloudCredentials()
	if err != nil || credentials.UID != 7 || credentials.AccessToken != "cloud-token" {
		t.Fatalf("unexpected credentials: %#v %v", credentials, err)
	}
	local := true
	if err := store.UpdatePrinterStatus("01PSTATUS", map[string]any{"print": map[string]any{"gcode_state": "RUNNING", "nozzle_diameter": 0.6, "nozzle_type": "hardened_steel"}}, "192.168.1.9", "page-local", &local); err != nil {
		t.Fatal(err)
	}
	db, _ = sql.Open("sqlite", dbPath)
	defer db.Close()
	var host, status, nozzleType, statusJSON string
	var online, localEnabled int
	var diameter float64
	if err := db.QueryRow("SELECT host, online, print_status, nozzle_diameter, nozzle_type, local_mqtt_enabled, last_status_json FROM printers WHERE serial='01PSTATUS'").Scan(&host, &online, &status, &diameter, &nozzleType, &localEnabled, &statusJSON); err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	_ = json.Unmarshal([]byte(statusJSON), &payload)
	if host != "192.168.1.9" || online != 1 || status != "RUNNING" || diameter != 0.6 || nozzleType != "hardened_steel" || localEnabled != 1 || payload["bambu_deck_offline"] != nil {
		t.Fatalf("unexpected updated status: %s %d %s %g %s %d %#v", host, online, status, diameter, nozzleType, localEnabled, payload)
	}
	if objectFromAny(payload["print"])["mc_percent"] != float64(12) {
		t.Fatalf("existing print fields were not merged: %#v", payload)
	}
	if err := store.UpdatePrinterStatus("01PSTATUS", map[string]any{"print": map[string]any{"gcode_state": "RUNNING", "mc_percent": 13}}, "192.168.1.9", "page-local", &local); err != nil {
		t.Fatal(err)
	}
	var eventCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM events WHERE serial='01PSTATUS'").Scan(&eventCount); err != nil || eventCount != 1 {
		t.Fatalf("unchanged status created duplicate event: count=%d err=%v", eventCount, err)
	}
	if err := store.UpdatePrinterStatus("01PSTATUS", map[string]any{"print": map[string]any{"gcode_state": "PAUSE"}}, "192.168.1.9", "page-local", &local); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM events WHERE serial='01PSTATUS'").Scan(&eventCount); err != nil || eventCount != 2 {
		t.Fatalf("print status transition was not recorded: count=%d err=%v", eventCount, err)
	}
	if err := store.MarkPrinterOffline("01PSTATUS", "等待打印机状态超时", "cloud-offline", false); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT host, online, print_status, local_mqtt_enabled, last_status_json FROM printers WHERE serial='01PSTATUS'").Scan(&host, &online, &status, &localEnabled, &statusJSON); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(statusJSON), &payload)
	if host != "192.168.1.9" || online != 0 || status != "离线" || localEnabled != 0 || objectFromAny(payload["bambu_deck_offline"])["error"] != "等待打印机状态超时" {
		t.Fatalf("unexpected offline state: %s %d %s %d %#v", host, online, status, localEnabled, payload)
	}
	if err := store.MarkPrinterOffline("01PSTATUS", "等待打印机状态超时", "cloud-offline", false); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM events WHERE serial='01PSTATUS'").Scan(&eventCount); err != nil || eventCount != 3 {
		t.Fatalf("repeated offline result created duplicate event: count=%d err=%v", eventCount, err)
	}
}

func TestStorageFileCacheReplacementRemovesStaleModels(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bambu_deck.sqlite3")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE storage_file_cache (serial TEXT, source TEXT, files_json TEXT, last_read_at TEXT, last_error TEXT, PRIMARY KEY(serial, source))`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO storage_file_cache VALUES ('01PCACHE','cache','[{"path":"cache/old.3mf"}]','old','')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	store := Store{DatabasePath: dbPath}
	if err := store.SaveStorageFileCache("01PCACHE", "cache", []map[string]any{}, ""); err != nil {
		t.Fatal(err)
	}
	cache, err := store.GetStorageFileCache("01PCACHE", "cache")
	if err != nil || len(cache.Files) != 0 || cache.LastReadAt == "" {
		t.Fatalf("empty scan did not clear stale cache: %#v %v", cache, err)
	}
	newFile := map[string]any{"path": "cache/new.3mf", "name": "new.3mf"}
	if err := store.PrependStorageFileCache("01PCACHE", "cache", newFile); err != nil {
		t.Fatal(err)
	}
	if err := store.PrependStorageFileCache("01PCACHE", "cache", map[string]any{"path": "/cache/new.3mf", "name": "newer label"}); err != nil {
		t.Fatal(err)
	}
	cache, _ = store.GetStorageFileCache("01PCACHE", "cache")
	if len(cache.Files) != 1 || cache.Files[0]["name"] != "newer label" {
		t.Fatalf("prepend did not deduplicate normalized path: %#v", cache.Files)
	}
	if err := store.RemoveStorageFileCache("01PCACHE", "cache", "cache/new.3mf"); err != nil {
		t.Fatal(err)
	}
	cache, _ = store.GetStorageFileCache("01PCACHE", "cache")
	if len(cache.Files) != 0 {
		t.Fatalf("delete did not remove cached model: %#v", cache.Files)
	}
}

func TestDashboardReadsSQLiteSnapshot(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bambu_deck.sqlite3")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE cloud_session (uid INTEGER PRIMARY KEY, username TEXT, display_name TEXT NOT NULL DEFAULT '', access_token TEXT, refresh_token TEXT, expires_in INTEGER, saved_at TEXT)`,
		`CREATE TABLE cloud_printer_cache (uid INTEGER PRIMARY KEY, printers_json TEXT NOT NULL DEFAULT '[]', refreshed_at TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE cloud_accounts (uid INTEGER PRIMARY KEY, username TEXT, display_name TEXT NOT NULL DEFAULT '', access_token TEXT, refresh_token TEXT, expires_in INTEGER, saved_at TEXT, active INTEGER)`,
		`CREATE TABLE printer_cloud_bindings (uid INTEGER, serial TEXT, PRIMARY KEY(uid, serial))`,
		`CREATE TABLE printers (
			serial TEXT PRIMARY KEY, name TEXT, model TEXT, access_code TEXT, machine_group TEXT, host TEXT,
			online INTEGER, print_status TEXT, nozzle_diameter REAL, nozzle_type TEXT, bed_type TEXT NOT NULL DEFAULT '', local_mqtt_enabled INTEGER,
			sort_order INTEGER, last_status_source TEXT, last_status_json TEXT, updated_at TEXT
		)`,
		`CREATE TABLE events (id INTEGER PRIMARY KEY AUTOINCREMENT, serial TEXT, kind TEXT, message TEXT, created_at TEXT)`,
		`INSERT INTO cloud_session (uid, username, access_token, saved_at) VALUES (7, 'cn-user', 'token', '2026-07-22T00:00:00Z')`,
		`INSERT INTO cloud_accounts (uid, username, access_token, saved_at, active) VALUES (7, 'cn-user', 'token', '2026-07-22T00:00:00Z', 1)`,
		`INSERT INTO cloud_printer_cache (uid, printers_json, refreshed_at, last_error) VALUES (7, '[{"serial":"01PTEST"}]', 'now', '')`,
		`INSERT INTO printers (serial, name, model, access_code, machine_group, host, online, print_status, nozzle_diameter, nozzle_type, local_mqtt_enabled, sort_order, last_status_source, last_status_json, updated_at)
		 VALUES ('01PTEST', '测试 P1S', 'P1S', 'secret', '工作室', '192.168.1.10', 1, '空闲', 0.4, 'hardened_steel', 1, 1, 'local', '{}', 'now')`,
		`INSERT INTO printer_cloud_bindings (uid, serial) VALUES (7, '01PTEST')`,
		`INSERT INTO events (serial, kind, message, created_at) VALUES ('01PTEST', 'status', 'ok', 'now')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	store := Store{DatabasePath: dbPath}
	dashboard, err := store.Dashboard("__all__")
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	if dashboard.Session["username"] != "cn-user" {
		t.Fatalf("unexpected session: %#v", dashboard.Session)
	}
	if len(dashboard.Printers) != 1 || dashboard.Printers[0]["name"] != "测试 P1S" {
		t.Fatalf("unexpected printers: %#v", dashboard.Printers)
	}
	if len(dashboard.Groups) != 1 || dashboard.Groups[0]["name"] != "工作室" {
		t.Fatalf("unexpected groups: %#v", dashboard.Groups)
	}
	if len(dashboard.Events) != 1 || dashboard.Events[0]["message"] != "ok" {
		t.Fatalf("unexpected events: %#v", dashboard.Events)
	}
}

func TestDashboardMissingDatabaseReturnsEmpty(t *testing.T) {
	store := Store{DatabasePath: filepath.Join(t.TempDir(), "missing.sqlite3")}
	dashboard, err := store.Dashboard("__all__")
	if err != ErrNoDatabase {
		t.Fatalf("expected ErrNoDatabase, got %v", err)
	}
	if len(dashboard.Printers) != 0 || len(dashboard.Groups) != 0 {
		t.Fatalf("expected empty dashboard, got %#v", dashboard)
	}
}

func TestInitializeCreatesFreshSchemaAndPreservesData(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "nested", "bambu_deck.sqlite3")
	store := Store{DatabasePath: dbPath}
	if err := store.Initialize(); err != nil {
		t.Fatalf("initialize fresh database: %v", err)
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("database was not created: %v", err)
	}
	model, err := store.CreateModel("冷启动模型", "测试", []string{"P1S"})
	if err != nil || model["name"] != "冷启动模型" {
		t.Fatalf("fresh model CRUD failed: %#v %v", model, err)
	}
	session := CloudSession{UID: 77, Username: "u_77", AccessToken: "secret", SavedAt: "now"}
	if err := store.SaveCloudSession(session); err != nil {
		t.Fatalf("save session: %v", err)
	}
	if err := store.Initialize(); err != nil {
		t.Fatalf("second initialize: %v", err)
	}
	credentials, err := store.ActiveCloudCredentials()
	if err != nil || credentials.UID != 77 || credentials.AccessToken != "secret" {
		t.Fatalf("initialize changed existing session: %#v %v", credentials, err)
	}
}

func TestModelCollectionsMoveAndReleaseModels(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bambu_deck.sqlite3")
	store := Store{DatabasePath: dbPath}
	if err := store.Initialize(); err != nil {
		t.Fatal(err)
	}
	first, err := store.CreateModelCollection("第一批", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.CreateModelCollection("第二批", "")
	if err != nil {
		t.Fatal(err)
	}
	firstID := int64Value(first["id"])
	secondID := int64Value(second["id"])
	model, err := store.CreateModelInCollection("测试模型", "", nil, &firstID)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := store.SetModelCollection(int64Value(model["id"]), &secondID)
	if err != nil {
		t.Fatal(err)
	}
	if int64Value(moved["collection_id"]) != secondID {
		t.Fatalf("model was not moved to the second collection: %#v", moved)
	}
	if err := store.DeleteModelCollection(secondID); err != nil {
		t.Fatal(err)
	}
	detail, err := store.ModelDetail(int64Value(model["id"]))
	if err != nil {
		t.Fatal(err)
	}
	if detail["collection_id"] != nil {
		t.Fatalf("deleting a collection should release its models: %#v", detail)
	}
}

func TestInitializeMigratesLegacyStorageCacheWithoutDeletingRows(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.sqlite3")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE storage_file_cache (
		serial TEXT PRIMARY KEY, files_json TEXT NOT NULL DEFAULT '[]', last_read_at TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT ''
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO storage_file_cache VALUES ('01PLEGACY', '[{"path":"cache/keep.3mf"}]', 'old', '')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	store := Store{DatabasePath: dbPath}
	if err := store.Initialize(); err != nil {
		t.Fatalf("migrate legacy cache: %v", err)
	}
	cache, err := store.GetStorageFileCache("01PLEGACY", "cache")
	if err != nil || len(cache.Files) != 1 || cache.Files[0]["path"] != "cache/keep.3mf" {
		t.Fatalf("legacy cache row was not preserved: %#v %v", cache, err)
	}
}

func TestInitializeMigratesSingleCloudSessionAndKnownBindings(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy-session.sqlite3")
	store := Store{DatabasePath: dbPath}
	if err := store.Initialize(); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCloudSession(CloudSession{UID: 91, Username: "u_91", AccessToken: "legacy-token", SavedAt: "saved"}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddManualPrinter(CommandPrinter{Serial: "01PKNOWN", Name: "已导入", Model: "P1S", AccessCode: "code"}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM cloud_accounts"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM printer_cloud_bindings"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT OR REPLACE INTO cloud_printer_cache (uid, printers_json, refreshed_at, last_error)
		VALUES (91, '[{"serial":"01PKNOWN"},{"serial":"01PNOTLOCAL"}]', 'old', '')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := store.Initialize(); err != nil {
		t.Fatalf("migrate single session: %v", err)
	}
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var active, bindingCount, unknownBindingCount int
	if err := db.QueryRow("SELECT active FROM cloud_accounts WHERE uid=91").Scan(&active); err != nil || active != 1 {
		t.Fatalf("legacy account was not activated: active=%d err=%v", active, err)
	}
	_ = db.QueryRow("SELECT COUNT(*) FROM printer_cloud_bindings WHERE uid=91 AND serial='01PKNOWN'").Scan(&bindingCount)
	_ = db.QueryRow("SELECT COUNT(*) FROM printer_cloud_bindings WHERE uid=91 AND serial='01PNOTLOCAL'").Scan(&unknownBindingCount)
	if bindingCount != 1 || unknownBindingCount != 0 {
		t.Fatalf("unexpected migrated bindings: known=%d unknown=%d", bindingCount, unknownBindingCount)
	}
}

func TestDashboardHydratesPrinterStatusAndCloudCache(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bambu_deck.sqlite3")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()
	statusJSON := `{
		"print": {
			"gcode_state": "RUNNING",
			"subtask_name": "bambu_deck_test.3mf",
			"gcode_file": "bambu_deck_test.3mf",
			"mc_percent": 42,
			"mc_remaining_time": 18,
			"layer_num": 3,
			"total_layer_num": 20,
			"nozzle_temper": 219.6,
			"nozzle_target_temper": 220,
			"bed_temper": 59.9,
			"bed_target_temper": 60,
			"spd_lvl": 2,
			"spd_mag": 100,
			"lights_report": [{"node": "chamber_light", "mode": "on"}],
			"ams": {"tray_now": "1", "ams": [{"id": "0", "tray": [
				{"id": "0", "tray_type": "PLA", "tray_color": "FFFFFFFF"},
				{"id": "1", "tray_type": "PETG", "tray_color": "0ACC38FF", "tray_id_name": "绿色 PETG"}
			]}]},
			"hms": [{"attr": 117448192, "code": 131077, "timestamp": "1784707200"}]
		}
	}`
	for _, stmt := range []string{
		`CREATE TABLE cloud_session (uid INTEGER PRIMARY KEY, username TEXT, display_name TEXT NOT NULL DEFAULT '', access_token TEXT, refresh_token TEXT, expires_in INTEGER, saved_at TEXT)`,
		`CREATE TABLE cloud_printer_cache (uid INTEGER PRIMARY KEY, printers_json TEXT NOT NULL DEFAULT '[]', refreshed_at TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE cloud_accounts (uid INTEGER PRIMARY KEY, username TEXT, display_name TEXT NOT NULL DEFAULT '', access_token TEXT, refresh_token TEXT, expires_in INTEGER, saved_at TEXT, active INTEGER)`,
		`CREATE TABLE printer_cloud_bindings (uid INTEGER, serial TEXT, PRIMARY KEY(uid, serial))`,
		`CREATE TABLE printers (
			serial TEXT PRIMARY KEY, name TEXT, model TEXT, access_code TEXT, machine_group TEXT, host TEXT,
			online INTEGER, print_status TEXT, nozzle_diameter REAL, nozzle_type TEXT, bed_type TEXT NOT NULL DEFAULT '', local_mqtt_enabled INTEGER,
			sort_order INTEGER, last_status_source TEXT, last_status_json TEXT, updated_at TEXT
		)`,
		`CREATE TABLE storage_file_cache (serial TEXT, source TEXT, files_json TEXT, last_read_at TEXT, last_error TEXT, PRIMARY KEY(serial, source))`,
		`CREATE TABLE filament_color_mappings (rgb_code TEXT PRIMARY KEY, label TEXT, updated_at TEXT)`,
		`CREATE TABLE events (id INTEGER PRIMARY KEY AUTOINCREMENT, serial TEXT, kind TEXT, message TEXT, created_at TEXT)`,
		`CREATE TABLE models (id INTEGER PRIMARY KEY, name TEXT, group_name TEXT, tags_json TEXT, cover_version_id INTEGER, created_at TEXT, updated_at TEXT)`,
		`CREATE TABLE model_versions (id INTEGER PRIMARY KEY, model_id INTEGER, version_no INTEGER, original_filename TEXT, stored_filename TEXT, file_size INTEGER, file_sha1 TEXT, display_name TEXT, notes TEXT, thumbnail_path TEXT, metadata_json TEXT, plate_gcode TEXT, bed_type TEXT, nozzle_json TEXT, filaments_json TEXT, created_at TEXT, deleted_at TEXT)`,
		`CREATE TABLE model_print_jobs (id INTEGER PRIMARY KEY, model_id INTEGER, version_id INTEGER, status TEXT, total_count INTEGER, success_count INTEGER, failed_count INTEGER, created_at TEXT, completed_at TEXT, request_json TEXT)`,
		`CREATE TABLE model_print_job_items (id INTEGER PRIMARY KEY, job_id INTEGER, serial TEXT, printer_name TEXT, status TEXT, ams_mapping_json TEXT, error TEXT, result_json TEXT, print_file TEXT, display_name TEXT, started_at TEXT, completed_at TEXT)`,
		`INSERT INTO cloud_session (uid, username, access_token, saved_at) VALUES (9, 'account-a', 'token-a', 'saved')`,
		`INSERT INTO cloud_accounts (uid, username, access_token, saved_at, active) VALUES (9, 'account-a', 'token-a', 'saved', 1)`,
		`INSERT INTO cloud_printer_cache (uid, printers_json, refreshed_at, last_error) VALUES (9, '[{"serial":"01PHYDRATE"}]', 'fresh', '')`,
		`INSERT INTO printer_cloud_bindings (uid, serial) VALUES (9, '01PHYDRATE')`,
		`INSERT INTO filament_color_mappings (rgb_code, label, updated_at) VALUES ('FFFFFFFF', '白色', 'now')`,
		`INSERT INTO storage_file_cache (serial, source, files_json, last_read_at, last_error) VALUES ('01PHYDRATE', 'cache', '[{"name":"demo.gcode.3mf"}]', 'read', '')`,
		`INSERT INTO models (id, name, group_name, tags_json, cover_version_id, created_at, updated_at) VALUES (1, '真实模型名', '', '[]', 2, 'now', 'now')`,
		`INSERT INTO model_versions (id, model_id, version_no, original_filename, stored_filename, file_size, file_sha1, display_name, notes, thumbnail_path, metadata_json, plate_gcode, bed_type, nozzle_json, filaments_json, created_at, deleted_at)
		 VALUES (2, 1, 1, 'source.gcode.3mf', 'source.3mf', 1, 'sha1', '', '', '', '{"print_time":{"total_label":"1小时"},"filament_usage":{"summary_label":"12g · 4m"}}', 'Metadata/plate_1.gcode', 'textured_plate', '{}', '[]', 'now', '')`,
		`INSERT INTO model_print_jobs (id, model_id, version_id, status, total_count, success_count, failed_count, created_at, completed_at, request_json) VALUES (3, 1, 2, 'completed', 1, 1, 0, 'now', 'now', '{}')`,
		`INSERT INTO model_print_job_items (id, job_id, serial, printer_name, status, ams_mapping_json, error, result_json, print_file, display_name, started_at, completed_at)
		 VALUES (4, 3, '01PHYDRATE', '水合机', 'success', '[1]', '', '{}', 'bambu_deck_test.3mf', '真实模型名', 'now', 'now')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	if _, err := db.Exec(`INSERT INTO printers (serial, name, model, access_code, machine_group, host, online, print_status, nozzle_diameter, nozzle_type, local_mqtt_enabled, sort_order, last_status_source, last_status_json, updated_at)
		VALUES (?, '水合机', 'P1S', 'secret', '工作室', '192.168.1.11', 1, 'RUNNING', 0.4, 'hardened_steel', 1, 1, 'local', ?, 'now')`, "01PHYDRATE", statusJSON); err != nil {
		t.Fatalf("insert printer: %v", err)
	}
	store := Store{DatabasePath: dbPath}
	accountsPayload, err := store.CloudAccountsPayload()
	if err != nil {
		t.Fatalf("cloud accounts: %v", err)
	}
	accounts := accountsPayload["accounts"].([]map[string]any)
	if len(accounts) != 1 || accounts[0]["username"] != "account-a" {
		t.Fatalf("unexpected accounts: %#v", accountsPayload)
	}
	printersPayload, err := store.CloudPrintersPayload()
	if err != nil {
		t.Fatalf("cloud printers: %v", err)
	}
	if printersPayload["refreshed_at"] != "fresh" {
		t.Fatalf("unexpected cloud printer cache: %#v", printersPayload)
	}
	dashboard, err := store.Dashboard("__all__")
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	printer := dashboard.Printers[0]
	job := printer["job"].(map[string]any)
	if job["name"] != "真实模型名" || job["progress"] != 42 {
		t.Fatalf("unexpected job: %#v", job)
	}
	temperature := printer["temperature"].(map[string]any)
	if temperature["nozzle"] != 219.6 || temperature["bed_target"] != float64(60) {
		t.Fatalf("unexpected temperature: %#v", temperature)
	}
	light := printer["light"].(map[string]any)
	if light["on"] != true {
		t.Fatalf("unexpected light: %#v", light)
	}
	amsUnits := printer["ams_units"].([]any)
	trays := amsUnits[0].(map[string]any)["trays"].([]any)
	if trays[0].(map[string]any)["color_label"] != "白色" || trays[1].(map[string]any)["active"] != true {
		t.Fatalf("unexpected ams trays: %#v", trays)
	}
	storageContext := printer["storage_context"].(map[string]any)
	options := storageContext["ams_options"].([]any)
	if len(options) != 2 || options[0].(map[string]any)["color_label"] != "白色" {
		t.Fatalf("unexpected ams options: %#v", options)
	}
	hms := printer["hms"].(map[string]any)
	if hms["active"] != true || hms["count"] != 1 {
		t.Fatalf("unexpected hms: %#v", hms)
	}
}

func TestFilamentColorMappingSaveAndCloudAccountSwitch(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bambu_deck.sqlite3")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE filament_color_mappings (rgb_code TEXT PRIMARY KEY, label TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL)`,
		`CREATE TABLE cloud_session (id INTEGER PRIMARY KEY CHECK (id = 1), uid INTEGER NOT NULL, username TEXT NOT NULL, display_name TEXT NOT NULL DEFAULT '', access_token TEXT NOT NULL, refresh_token TEXT NOT NULL DEFAULT '', expires_in INTEGER NOT NULL DEFAULT 0, saved_at TEXT NOT NULL)`,
		`CREATE TABLE cloud_accounts (uid INTEGER PRIMARY KEY, username TEXT, display_name TEXT NOT NULL DEFAULT '', access_token TEXT, refresh_token TEXT, expires_in INTEGER, saved_at TEXT, active INTEGER)`,
		`CREATE TABLE cloud_printer_cache (uid INTEGER PRIMARY KEY, printers_json TEXT NOT NULL DEFAULT '[]', refreshed_at TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE printer_cloud_bindings (uid INTEGER, serial TEXT, PRIMARY KEY(uid, serial))`,
		`INSERT INTO cloud_accounts (uid, username, access_token, refresh_token, expires_in, saved_at, active) VALUES (1, 'old', 'old-token', '', 0, 'old-saved', 1)`,
		`INSERT INTO cloud_accounts (uid, username, access_token, refresh_token, expires_in, saved_at, active) VALUES (2, 'new', 'new-token', '', 0, 'new-saved', 0)`,
		`INSERT INTO cloud_session (id, uid, username, access_token, refresh_token, expires_in, saved_at) VALUES (1, 1, 'old', 'old-token', '', 0, 'old-saved')`,
		`INSERT INTO cloud_printer_cache (uid, printers_json, refreshed_at, last_error) VALUES (2, '[{"serial":"01PNEW"}]', 'fresh', '')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	store := Store{DatabasePath: dbPath}
	mapping, err := store.SaveFilamentColorMapping("ffFFffFF", "白色")
	if err != nil {
		t.Fatalf("save color mapping: %v", err)
	}
	if mapping["rgb_code"] != "FFFFFFFF" || mapping["label"] != "白色" {
		t.Fatalf("unexpected mapping: %#v", mapping)
	}
	payload, err := store.FilamentColorMappingsPayload()
	if err != nil {
		t.Fatalf("list color mappings: %v", err)
	}
	mappings := payload["mappings"].(map[string]string)
	if mappings["FFFFFFFF"] != "白色" {
		t.Fatalf("unexpected mappings: %#v", payload)
	}
	if _, err := store.SaveFilamentColorMapping("FFFFFFFF", ""); err != nil {
		t.Fatalf("delete color mapping: %v", err)
	}
	payload, _ = store.FilamentColorMappingsPayload()
	if len(payload["mappings"].(map[string]string)) != 0 {
		t.Fatalf("expected mapping deleted: %#v", payload)
	}
	session, err := store.SwitchCloudAccount(2)
	if err != nil {
		t.Fatalf("switch account: %v", err)
	}
	if session["username"] != "new" || session["has_access_token"] != true {
		t.Fatalf("unexpected session: %#v", session)
	}
	accountsPayload, err := store.CloudAccountsPayload()
	if err != nil {
		t.Fatalf("accounts payload: %v", err)
	}
	accounts := accountsPayload["accounts"].([]map[string]any)
	if accounts[0]["uid"] != int64(2) || accounts[0]["active"] != true {
		t.Fatalf("expected uid 2 active first: %#v", accounts)
	}
	cache := accountsPayload["cloud_printer_cache"].(map[string]any)
	if cache["refreshed_at"] != "fresh" {
		t.Fatalf("unexpected switched cache: %#v", cache)
	}
}

func TestModelsReadsSQLiteSummaries(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bambu_deck.sqlite3")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE models (
			id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, group_name TEXT, tags_json TEXT,
			cover_version_id INTEGER, created_at TEXT, updated_at TEXT
		)`,
		`CREATE TABLE model_versions (
			id INTEGER PRIMARY KEY AUTOINCREMENT, model_id INTEGER, version_no INTEGER,
			original_filename TEXT, stored_filename TEXT, file_size INTEGER, file_sha1 TEXT,
			display_name TEXT, notes TEXT, thumbnail_path TEXT, metadata_json TEXT, plate_gcode TEXT,
			bed_type TEXT, nozzle_json TEXT, filaments_json TEXT, created_at TEXT, deleted_at TEXT
		)`,
		`CREATE TABLE model_print_jobs (
			id INTEGER PRIMARY KEY AUTOINCREMENT, model_id INTEGER, version_id INTEGER, status TEXT,
			total_count INTEGER, success_count INTEGER, failed_count INTEGER, created_at TEXT,
			completed_at TEXT, request_json TEXT
		)`,
		`CREATE TABLE model_print_job_items (
			id INTEGER PRIMARY KEY AUTOINCREMENT, job_id INTEGER, serial TEXT, printer_name TEXT, status TEXT,
			ams_mapping_json TEXT, error TEXT, result_json TEXT, print_file TEXT, display_name TEXT,
			started_at TEXT, completed_at TEXT
		)`,
		`INSERT INTO models (id, name, group_name, tags_json, cover_version_id, created_at, updated_at)
		 VALUES (1, '拼豆笔', '工具', '["PETG","笔"]', 2, 'old', 'now')`,
		`INSERT INTO model_versions (
			id, model_id, version_no, original_filename, stored_filename, file_size, file_sha1,
			display_name, notes, thumbnail_path, metadata_json, plate_gcode, bed_type, nozzle_json,
			filaments_json, created_at, deleted_at
		) VALUES (
			2, 1, 1, 'pen.gcode.3mf', 'pen.3mf', 1024, 'sha1', '细笔', '',
			'thumb.png', '{"print_time":{"total_label":"1h"},"filament_usage":{"weight_label":"12g"}}',
			'Metadata/plate_1.gcode', 'textured_plate', '{"diameter":0.4}', '[{"type":"PETG"}]', 'now', ''
		)`,
		`INSERT INTO model_print_jobs (model_id, version_id, status, total_count, success_count, failed_count, created_at, completed_at, request_json)
		 VALUES (1, 2, 'completed', 2, 2, 0, 'now', 'now', '{}')`,
		`INSERT INTO model_print_job_items (job_id, serial, printer_name, status, ams_mapping_json, error, result_json, print_file, display_name, started_at, completed_at)
		 VALUES (1, '01PTEST', '测试 P1S', 'success', '[0]', '', '{}', 'bambu_deck_test.3mf', '拼豆笔', 'now', 'now')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	store := Store{DatabasePath: dbPath}
	payload, err := store.Models("拼豆", []string{"工具"}, []string{"petg"})
	if err != nil {
		t.Fatalf("models: %v", err)
	}
	models := payload["models"].([]map[string]any)
	if len(models) != 1 || models[0]["name"] != "拼豆笔" {
		t.Fatalf("unexpected models: %#v", models)
	}
	latest := models[0]["latest_version"].(map[string]any)
	if latest["original_filename"] != "pen.gcode.3mf" {
		t.Fatalf("unexpected latest version: %#v", latest)
	}
	if models[0]["total_success_count"] != 2 {
		t.Fatalf("unexpected print history: %#v", models[0])
	}
	detail, err := store.ModelDetail(1)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	versions := detail["versions"].([]map[string]any)
	if len(versions) != 1 {
		t.Fatalf("unexpected versions: %#v", versions)
	}
	history := versions[0]["history"].(map[string]any)
	if history["job_count"] != 1 {
		t.Fatalf("unexpected version history: %#v", history)
	}
	printHistory := detail["print_history"].(map[string]any)
	if printHistory["total_jobs"] != 1 {
		t.Fatalf("unexpected print history: %#v", printHistory)
	}
}
