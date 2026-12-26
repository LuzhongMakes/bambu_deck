package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (s Store) Initialize() error {
	path := strings.TrimSpace(s.DatabasePath)
	if path == "" {
		return ErrNoDatabase
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", sqliteDSN(path, "rwc"))
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, statement := range schemaStatements {
		if _, err := tx.Exec(statement); err != nil {
			return fmt.Errorf("初始化 SQLite schema: %w", err)
		}
	}
	for _, column := range schemaColumns {
		if err := ensureSchemaColumn(tx, column.table, column.name, column.definition); err != nil {
			return err
		}
	}
	if err := ensureStorageCacheSchema(tx); err != nil {
		return err
	}
	if err := migrateSingleCloudSession(tx); err != nil {
		return err
	}
	return tx.Commit()
}

var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS printer_labels (
  code TEXT PRIMARY KEY, owner INTEGER NOT NULL, serial TEXT NOT NULL, UNIQUE(owner, serial)
 )`,
	`CREATE TABLE IF NOT EXISTS webhook_config (id INTEGER PRIMARY KEY CHECK(id=1), enabled INTEGER NOT NULL, endpoint TEXT NOT NULL, secret TEXT NOT NULL, completion INTEGER NOT NULL, faults INTEGER NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS webhook_outbox (id TEXT PRIMARY KEY, kind TEXT NOT NULL, created TEXT NOT NULL, body TEXT NOT NULL, attempts INTEGER DEFAULT 0, due INTEGER NOT NULL, state TEXT NOT NULL DEFAULT 'pending', result TEXT DEFAULT '')`,
	`CREATE INDEX IF NOT EXISTS webhook_due ON webhook_outbox(state,due)`,
	`CREATE TABLE IF NOT EXISTS cloud_session (
		id INTEGER PRIMARY KEY CHECK (id = 1), uid INTEGER NOT NULL, username TEXT NOT NULL,
		display_name TEXT NOT NULL DEFAULT '', access_token TEXT NOT NULL, refresh_token TEXT NOT NULL DEFAULT '', expires_in INTEGER NOT NULL DEFAULT 0,
		saved_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS cloud_printer_cache (
		uid INTEGER PRIMARY KEY, printers_json TEXT NOT NULL DEFAULT '[]', refreshed_at TEXT NOT NULL DEFAULT '',
		last_error TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE IF NOT EXISTS cloud_accounts (
		uid INTEGER PRIMARY KEY, username TEXT NOT NULL, display_name TEXT NOT NULL DEFAULT '', access_token TEXT NOT NULL,
		refresh_token TEXT NOT NULL DEFAULT '', expires_in INTEGER NOT NULL DEFAULT 0,
		saved_at TEXT NOT NULL, active INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE TABLE IF NOT EXISTS printer_cloud_bindings (
		uid INTEGER NOT NULL, serial TEXT NOT NULL, bound_at TEXT NOT NULL DEFAULT '', PRIMARY KEY (uid, serial)
	)`,
	`CREATE TABLE IF NOT EXISTS printers (
		serial TEXT PRIMARY KEY, name TEXT NOT NULL, model TEXT NOT NULL, access_code TEXT NOT NULL,
		machine_group TEXT NOT NULL DEFAULT '未分组', host TEXT NOT NULL DEFAULT '', online INTEGER NOT NULL DEFAULT 0,
		print_status TEXT NOT NULL DEFAULT '', nozzle_diameter REAL, nozzle_type TEXT NOT NULL DEFAULT '', bed_type TEXT NOT NULL DEFAULT '',
		local_mqtt_enabled INTEGER NOT NULL DEFAULT 0, sort_order INTEGER NOT NULL DEFAULT 0,
		last_status_source TEXT NOT NULL DEFAULT '', last_status_json TEXT NOT NULL DEFAULT '{}', updated_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS events (
		id INTEGER PRIMARY KEY AUTOINCREMENT, serial TEXT NOT NULL, kind TEXT NOT NULL, message TEXT NOT NULL,
		payload_json TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS printer_debug_settings (
		id INTEGER PRIMARY KEY CHECK (id=1), enabled INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE IF NOT EXISTS printer_debug_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT, serial TEXT NOT NULL, method TEXT NOT NULL, path TEXT NOT NULL,
		status INTEGER NOT NULL DEFAULT 0, duration_ms INTEGER NOT NULL DEFAULT 0,
		operation TEXT NOT NULL DEFAULT '', detail TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_printer_debug_logs_serial_id ON printer_debug_logs(serial, id DESC)`,
	`CREATE TABLE IF NOT EXISTS ai_detection_settings (
		id INTEGER PRIMARY KEY CHECK (id = 1), enabled INTEGER NOT NULL DEFAULT 0,
		xiaomi_api_key TEXT NOT NULL DEFAULT '', xiaomi_model TEXT NOT NULL DEFAULT 'mimo-v2.5',
		feishu_webhook_url TEXT NOT NULL DEFAULT '', check_interval_seconds INTEGER NOT NULL DEFAULT 120,
		confidence_threshold REAL NOT NULL DEFAULT 0.8, notify_suspect INTEGER NOT NULL DEFAULT 0,
		alert_cooldown_seconds INTEGER NOT NULL DEFAULT 1800, image_storage_max_bytes INTEGER NOT NULL DEFAULT 2147483648,
		updated_at TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE IF NOT EXISTS ai_detection_states (
		serial TEXT PRIMARY KEY, job_signature TEXT NOT NULL DEFAULT '', last_checked_at TEXT NOT NULL DEFAULT '',
		last_status TEXT NOT NULL DEFAULT 'unknown', last_confidence REAL NOT NULL DEFAULT 0,
		last_description TEXT NOT NULL DEFAULT '', last_reason TEXT NOT NULL DEFAULT '',
		last_alerted_at TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '',
		frame_source TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE IF NOT EXISTS ai_detection_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT, serial TEXT NOT NULL, printer_name TEXT NOT NULL DEFAULT '',
		job TEXT NOT NULL DEFAULT '', job_signature TEXT NOT NULL DEFAULT '', checked_at TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'unknown', confidence REAL NOT NULL DEFAULT 0, description TEXT NOT NULL DEFAULT '',
		reason TEXT NOT NULL DEFAULT '', raw TEXT NOT NULL DEFAULT '', frame_source TEXT NOT NULL DEFAULT '',
		ok INTEGER NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '', alerted INTEGER NOT NULL DEFAULT 0,
		attempts INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL DEFAULT '',
		frame_image_path TEXT NOT NULL DEFAULT '', frame_image_mime TEXT NOT NULL DEFAULT '',
		frame_image_bytes INTEGER NOT NULL DEFAULT 0, frame_captured_at TEXT NOT NULL DEFAULT '', reference_image_path TEXT NOT NULL DEFAULT '',
		reference_image_mime TEXT NOT NULL DEFAULT '', reference_image_source TEXT NOT NULL DEFAULT '',
		reference_image_bytes INTEGER NOT NULL DEFAULT 0, reference_image_skipped_reason TEXT NOT NULL DEFAULT '', image_storage_error TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE IF NOT EXISTS storage_file_cache (
		serial TEXT NOT NULL, source TEXT NOT NULL DEFAULT 'cache', files_json TEXT NOT NULL DEFAULT '[]',
		last_read_at TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '', PRIMARY KEY (serial, source)
	)`,
	`CREATE TABLE IF NOT EXISTS filament_color_mappings (
		rgb_code TEXT PRIMARY KEY, label TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS hms_message_mappings (
		hms_code TEXT PRIMARY KEY, title TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '',
		suggestion TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS hms_release_mappings (
		hms_code TEXT PRIMARY KEY, title TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '',
		suggestion TEXT NOT NULL DEFAULT '', version TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS hms_update_state (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		requested_version TEXT NOT NULL DEFAULT '', applied_version TEXT NOT NULL DEFAULT '',
		requested_at TEXT NOT NULL DEFAULT '', applied_at TEXT NOT NULL DEFAULT '',
		manifest_sha256 TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE IF NOT EXISTS model_collections (
		id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE COLLATE NOCASE,
		description TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS models (
		id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, group_name TEXT NOT NULL DEFAULT '',
		tags_json TEXT NOT NULL DEFAULT '[]', cover_version_id INTEGER, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS model_versions (
		id INTEGER PRIMARY KEY AUTOINCREMENT, model_id INTEGER NOT NULL, version_no INTEGER NOT NULL,
		original_filename TEXT NOT NULL, stored_filename TEXT NOT NULL, file_size INTEGER NOT NULL DEFAULT 0,
		file_sha1 TEXT NOT NULL DEFAULT '', display_name TEXT NOT NULL DEFAULT '', notes TEXT NOT NULL DEFAULT '',
		thumbnail_path TEXT NOT NULL DEFAULT '', metadata_json TEXT NOT NULL DEFAULT '{}', plate_gcode TEXT NOT NULL DEFAULT '',
		bed_type TEXT NOT NULL DEFAULT '', nozzle_json TEXT NOT NULL DEFAULT '{}', filaments_json TEXT NOT NULL DEFAULT '[]',
		created_at TEXT NOT NULL, deleted_at TEXT NOT NULL DEFAULT '', FOREIGN KEY(model_id) REFERENCES models(id)
	)`,
	`CREATE TABLE IF NOT EXISTS model_print_jobs (
		id INTEGER PRIMARY KEY AUTOINCREMENT, model_id INTEGER NOT NULL, version_id INTEGER NOT NULL,
		status TEXT NOT NULL DEFAULT 'created', total_count INTEGER NOT NULL DEFAULT 0,
		success_count INTEGER NOT NULL DEFAULT 0, failed_count INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL, completed_at TEXT NOT NULL DEFAULT '', request_json TEXT NOT NULL DEFAULT '{}',
		FOREIGN KEY(model_id) REFERENCES models(id), FOREIGN KEY(version_id) REFERENCES model_versions(id)
	)`,
	`CREATE TABLE IF NOT EXISTS model_print_job_items (
		id INTEGER PRIMARY KEY AUTOINCREMENT, job_id INTEGER NOT NULL, serial TEXT NOT NULL,
		printer_name TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'pending',
		ams_mapping_json TEXT NOT NULL DEFAULT '[]', error TEXT NOT NULL DEFAULT '', result_json TEXT NOT NULL DEFAULT '{}',
		print_file TEXT NOT NULL DEFAULT '', display_name TEXT NOT NULL DEFAULT '', started_at TEXT NOT NULL DEFAULT '',
		completed_at TEXT NOT NULL DEFAULT '', FOREIGN KEY(job_id) REFERENCES model_print_jobs(id)
	)`,
	`CREATE TABLE IF NOT EXISTS slicer_sources (
		id INTEGER PRIMARY KEY AUTOINCREMENT, filename TEXT NOT NULL, file_ext TEXT NOT NULL DEFAULT '',
		sha256 TEXT NOT NULL UNIQUE, size_bytes INTEGER NOT NULL DEFAULT 0, path TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS slicer_drafts (
		id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active',
		manifest_path TEXT NOT NULL DEFAULT '', thumbnail_path TEXT NOT NULL DEFAULT '', plate_count INTEGER NOT NULL DEFAULT 1,
		object_count INTEGER NOT NULL DEFAULT 0, printer_preset TEXT NOT NULL DEFAULT '', process_preset TEXT NOT NULL DEFAULT '',
		layer_height TEXT NOT NULL DEFAULT '', last_job_id INTEGER, deleted_at TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS slicer_jobs (
		id INTEGER PRIMARY KEY AUTOINCREMENT, draft_id INTEGER NOT NULL, target_plate_id TEXT NOT NULL DEFAULT 'plate_1',
		status TEXT NOT NULL DEFAULT 'queued', progress INTEGER NOT NULL DEFAULT 0, owner_runtime TEXT NOT NULL DEFAULT '',
		owner_pid INTEGER NOT NULL DEFAULT 0, request_path TEXT NOT NULL DEFAULT '', result_path TEXT NOT NULL DEFAULT '',
		output_path TEXT NOT NULL DEFAULT '', log_path TEXT NOT NULL DEFAULT '', error_message TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL, started_at TEXT NOT NULL DEFAULT '', finished_at TEXT NOT NULL DEFAULT '',
		FOREIGN KEY(draft_id) REFERENCES slicer_drafts(id)
	)`,
	`CREATE TABLE IF NOT EXISTS slicer_settings (
		key TEXT PRIMARY KEY, value TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL
	)`,
}

var schemaColumns = []struct {
	table      string
	name       string
	definition string
}{
	{"cloud_session", "display_name", "TEXT NOT NULL DEFAULT ''"},
	{"cloud_accounts", "display_name", "TEXT NOT NULL DEFAULT ''"},
	{"printers", "machine_group", "TEXT NOT NULL DEFAULT '未分组'"},
	{"printers", "nozzle_type", "TEXT NOT NULL DEFAULT ''"},
	{"printers", "bed_type", "TEXT NOT NULL DEFAULT ''"},
	{"printers", "sort_order", "INTEGER NOT NULL DEFAULT 0"},
	{"ai_detection_settings", "vision_provider", "TEXT NOT NULL DEFAULT 'xiaomi'"},
	{"ai_detection_settings", "qwen_model", "TEXT NOT NULL DEFAULT 'qwen3-vl-flash'"},
	{"ai_detection_settings", "qwen_api_key", "TEXT NOT NULL DEFAULT ''"},
	{"ai_detection_settings", "image_storage_max_bytes", "INTEGER NOT NULL DEFAULT 2147483648"},
	{"ai_detection_logs", "frame_image_path", "TEXT NOT NULL DEFAULT ''"},
	{"ai_detection_logs", "frame_image_mime", "TEXT NOT NULL DEFAULT ''"},
	{"ai_detection_logs", "frame_image_bytes", "INTEGER NOT NULL DEFAULT 0"},
	{"ai_detection_logs", "frame_captured_at", "TEXT NOT NULL DEFAULT ''"},
	{"ai_detection_logs", "reference_image_path", "TEXT NOT NULL DEFAULT ''"},
	{"ai_detection_logs", "reference_image_mime", "TEXT NOT NULL DEFAULT ''"},
	{"ai_detection_logs", "reference_image_bytes", "INTEGER NOT NULL DEFAULT 0"},
	{"ai_detection_logs", "reference_image_source", "TEXT NOT NULL DEFAULT ''"},
	{"ai_detection_logs", "reference_image_skipped_reason", "TEXT NOT NULL DEFAULT ''"},
	{"ai_detection_logs", "image_storage_error", "TEXT NOT NULL DEFAULT ''"},
	{"printers", "last_status_source", "TEXT NOT NULL DEFAULT ''"},
	{"printer_cloud_bindings", "bound_at", "TEXT NOT NULL DEFAULT ''"},
	{"printer_debug_logs", "operation", "TEXT NOT NULL DEFAULT ''"},
	{"printer_debug_logs", "detail", "TEXT NOT NULL DEFAULT ''"},
	{"model_versions", "display_name", "TEXT NOT NULL DEFAULT ''"},
	{"model_versions", "notes", "TEXT NOT NULL DEFAULT ''"},
	{"models", "collection_id", "INTEGER"},
	{"model_print_job_items", "print_file", "TEXT NOT NULL DEFAULT ''"},
	{"model_print_job_items", "display_name", "TEXT NOT NULL DEFAULT ''"},
}

func ensureSchemaColumn(tx *sql.Tx, table string, column string, definition string) error {
	columns, _, err := schemaTableInfo(tx, table)
	if err != nil {
		return err
	}
	if columns[column] {
		return nil
	}
	if _, err := tx.Exec("ALTER TABLE " + table + " ADD COLUMN " + column + " " + definition); err != nil {
		return fmt.Errorf("补齐 SQLite 字段 %s.%s: %w", table, column, err)
	}
	return nil
}

func ensureStorageCacheSchema(tx *sql.Tx) error {
	columns, primaryKeys, err := schemaTableInfo(tx, "storage_file_cache")
	if err != nil {
		return err
	}
	if columns["source"] && primaryKeys == 2 {
		return nil
	}
	if _, err := tx.Exec("DROP TABLE IF EXISTS storage_file_cache_legacy"); err != nil {
		return err
	}
	if _, err := tx.Exec("ALTER TABLE storage_file_cache RENAME TO storage_file_cache_legacy"); err != nil {
		return err
	}
	storageSchema := ""
	for _, statement := range schemaStatements {
		if strings.Contains(statement, "CREATE TABLE IF NOT EXISTS storage_file_cache") {
			storageSchema = statement
			break
		}
	}
	if storageSchema == "" {
		return errors.New("缺少 storage_file_cache schema")
	}
	if _, err := tx.Exec(storageSchema); err != nil {
		return err
	}
	if columns["source"] {
		_, err = tx.Exec(`INSERT OR REPLACE INTO storage_file_cache (serial, source, files_json, last_read_at, last_error)
			SELECT serial, COALESCE(NULLIF(source, ''), 'cache'), files_json, last_read_at, last_error FROM storage_file_cache_legacy`)
	} else {
		_, err = tx.Exec(`INSERT OR REPLACE INTO storage_file_cache (serial, source, files_json, last_read_at, last_error)
			SELECT serial, 'cache', files_json, last_read_at, last_error FROM storage_file_cache_legacy`)
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec("DROP TABLE storage_file_cache_legacy")
	return err
}

func schemaTableInfo(tx *sql.Tx, table string) (map[string]bool, int, error) {
	rows, err := tx.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	columns := map[string]bool{}
	primaryKeys := 0
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, kind string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primaryKey); err != nil {
			return nil, 0, err
		}
		columns[name] = true
		if primaryKey > 0 {
			primaryKeys++
		}
	}
	return columns, primaryKeys, rows.Err()
}

func migrateSingleCloudSession(tx *sql.Tx) error {
	var uid, expiresIn int64
	var username, accessToken, refreshToken, savedAt string
	err := tx.QueryRow(`SELECT uid, username, access_token, refresh_token, expires_in, saved_at
		FROM cloud_session WHERE id=1`).Scan(&uid, &username, &accessToken, &refreshToken, &expiresIn, &savedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO cloud_accounts (uid, username, display_name, access_token, refresh_token, expires_in, saved_at, active)
		VALUES (?, ?, '', ?, ?, ?, ?, 1) ON CONFLICT(uid) DO NOTHING`, uid, username, accessToken, refreshToken, expiresIn, savedAt); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE cloud_accounts SET active=CASE WHEN uid=? THEN 1 ELSE 0 END", uid); err != nil {
		return err
	}
	var printersJSON string
	if err := tx.QueryRow("SELECT printers_json FROM cloud_printer_cache WHERE uid=?", uid).Scan(&printersJSON); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	cacheSerials := map[string]bool{}
	for _, item := range jsonList(printersJSON) {
		printer, ok := item.(map[string]any)
		if !ok {
			continue
		}
		serial := strings.ToUpper(strings.TrimSpace(stringValue(printer["serial"])))
		if serial != "" {
			cacheSerials[serial] = true
		}
	}
	if len(cacheSerials) == 0 {
		return nil
	}
	rows, err := tx.Query("SELECT serial FROM printers")
	if err != nil {
		return err
	}
	knownSerials := []string{}
	for rows.Next() {
		var serial string
		if err := rows.Scan(&serial); err != nil {
			_ = rows.Close()
			return err
		}
		serial = strings.ToUpper(strings.TrimSpace(serial))
		if cacheSerials[serial] {
			knownSerials = append(knownSerials, serial)
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	for _, serial := range knownSerials {
		if _, err := tx.Exec(`INSERT INTO printer_cloud_bindings (uid, serial, bound_at) VALUES (?, ?, ?)
			ON CONFLICT(uid, serial) DO NOTHING`, uid, serial, utcNow()); err != nil {
			return err
		}
	}
	return nil
}
