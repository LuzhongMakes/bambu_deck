package storage

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

func (s Store) CreateSlicerSource(filename string, fileExt string, sha256 string, sizeBytes int64, path string) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if existing, err := scanSlicerSource(db.QueryRow(`SELECT id, filename, file_ext, sha256, size_bytes, path, created_at FROM slicer_sources WHERE sha256=?`, sha256)); err == nil {
		return existing, nil
	}
	now := time.Now().Format(time.RFC3339)
	result, err := db.Exec(`INSERT INTO slicer_sources (filename, file_ext, sha256, size_bytes, path, created_at) VALUES (?, ?, ?, ?, ?, ?)`, filename, fileExt, sha256, sizeBytes, path, now)
	if err != nil {
		return nil, err
	}
	id, _ := result.LastInsertId()
	return s.SlicerSource(id)
}

func (s Store) UpdateSlicerSourcePath(id int64, path string) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE slicer_sources SET path=? WHERE id=?", path, id); err != nil {
		return nil, err
	}
	return s.SlicerSource(id)
}

func (s Store) SlicerSource(id int64) (map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return scanSlicerSource(db.QueryRow(`SELECT id, filename, file_ext, sha256, size_bytes, path, created_at FROM slicer_sources WHERE id=?`, id))
}

func (s Store) SlicerSettings() (map[string]string, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return map[string]string{}, err
	}
	defer db.Close()
	rows, err := db.Query("SELECT key, value FROM slicer_settings ORDER BY key")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		result[key] = value
	}
	return result, rows.Err()
}

func (s Store) SaveSlicerSettings(values map[string]string) (map[string]string, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return map[string]string{}, err
	}
	defer db.Close()
	allowed := map[string]bool{"bambu_studio_bin": true, "auto_save_delay_ms": true, "slice_timeout_seconds": true}
	now := time.Now().Format(time.RFC3339)
	for key, value := range values {
		if !allowed[key] {
			continue
		}
		if _, err := db.Exec(`INSERT INTO slicer_settings (key, value, updated_at) VALUES (?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, key, value, now); err != nil {
			return nil, err
		}
	}
	return s.SlicerSettings()
}

func (s Store) SlicerDrafts(includeDeleted bool) ([]map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return []map[string]any{}, err
	}
	defer db.Close()
	query := `SELECT id, name, status, manifest_path, thumbnail_path, plate_count, object_count,
		printer_preset, process_preset, layer_height, last_job_id, deleted_at, created_at, updated_at
		FROM slicer_drafts`
	if !includeDeleted {
		query += " WHERE status='active'"
	}
	query += " ORDER BY updated_at DESC, id DESC"
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSlicerDraftRows(rows)
}

func (s Store) SlicerDraft(id int64) (map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	row := db.QueryRow(`SELECT id, name, status, manifest_path, thumbnail_path, plate_count, object_count,
		printer_preset, process_preset, layer_height, last_job_id, deleted_at, created_at, updated_at
		FROM slicer_drafts WHERE id=?`, id)
	return scanSlicerDraft(row)
}

func (s Store) CreateSlicerDraft(name string, manifestPath string, plateCount int64, objectCount int64, layerHeight string) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	now := time.Now().Format(time.RFC3339)
	result, err := db.Exec(`INSERT INTO slicer_drafts (
		name, status, manifest_path, thumbnail_path, plate_count, object_count, printer_preset, process_preset,
		layer_height, last_job_id, deleted_at, created_at, updated_at
	) VALUES (?, 'active', ?, '', ?, ?, '', '', ?, NULL, '', ?, ?)`, name, manifestPath, plateCount, objectCount, layerHeight, now, now)
	if err != nil {
		return nil, err
	}
	id, _ := result.LastInsertId()
	return s.SlicerDraft(id)
}

func (s Store) UpdateSlicerDraftManifestPath(id int64, manifestPath string) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE slicer_drafts SET manifest_path=?, updated_at=? WHERE id=?", manifestPath, time.Now().Format(time.RFC3339), id); err != nil {
		return nil, err
	}
	return s.SlicerDraft(id)
}

func (s Store) UpdateSlicerDraft(id int64, fields map[string]any) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	now := time.Now().Format(time.RFC3339)
	if _, err := db.Exec(`UPDATE slicer_drafts SET
		name=?, manifest_path=?, plate_count=?, object_count=?, printer_preset=?, process_preset=?,
		layer_height=?, updated_at=? WHERE id=?`,
		stringValue(fields["name"]), stringValue(fields["manifest_path"]), int64Value(fields["plate_count"]),
		int64Value(fields["object_count"]), stringValue(fields["printer_preset"]), stringValue(fields["process_preset"]),
		stringValue(fields["layer_height"]), now, id,
	); err != nil {
		return nil, err
	}
	return s.SlicerDraft(id)
}

func (s Store) DeleteSlicerDraft(id int64) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	now := time.Now().Format(time.RFC3339)
	result, err := db.Exec("UPDATE slicer_drafts SET status='deleted', deleted_at=?, updated_at=? WHERE id=?", now, now, id)
	if err != nil {
		return nil, err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return nil, sql.ErrNoRows
	}
	return s.SlicerDraft(id)
}

func (s Store) RestoreSlicerDraft(id int64) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	now := time.Now().Format(time.RFC3339)
	result, err := db.Exec("UPDATE slicer_drafts SET status='active', deleted_at='', updated_at=? WHERE id=?", now, id)
	if err != nil {
		return nil, err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return nil, sql.ErrNoRows
	}
	return s.SlicerDraft(id)
}

func (s Store) SlicerJobs(draftID *int64) ([]map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return []map[string]any{}, err
	}
	defer db.Close()
	query := `SELECT id, draft_id, target_plate_id, status, progress, owner_runtime, owner_pid,
		request_path, result_path, output_path, log_path, error_message, created_at, started_at, finished_at
		FROM slicer_jobs`
	args := []any{}
	if draftID != nil {
		query += " WHERE draft_id=?"
		args = append(args, *draftID)
	}
	query += " ORDER BY created_at DESC, id DESC"
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSlicerJobRows(rows)
}

func (s Store) SlicerJob(id int64) (map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	row := db.QueryRow(`SELECT id, draft_id, target_plate_id, status, progress, owner_runtime, owner_pid,
		request_path, result_path, output_path, log_path, error_message, created_at, started_at, finished_at
		FROM slicer_jobs WHERE id=?`, id)
	return scanSlicerJob(row)
}

func (s Store) PruneSlicerJobs(draftID int64, keep int64) ([]map[string]any, error) {
	if keep < 1 {
		keep = 1
	}
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT id, draft_id, target_plate_id, status, progress, owner_runtime, owner_pid,
		request_path, result_path, output_path, log_path, error_message, created_at, started_at, finished_at
		FROM slicer_jobs
		WHERE draft_id=? AND status IN ('succeeded', 'failed', 'cancelled')
		ORDER BY created_at DESC, id DESC LIMIT -1 OFFSET ?`, draftID, keep)
	if err != nil {
		return nil, err
	}
	stale, err := scanSlicerJobRows(rows)
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	for _, job := range stale {
		if _, err := db.Exec("DELETE FROM slicer_jobs WHERE id=?", int64Value(job["id"])); err != nil {
			return nil, err
		}
	}
	return stale, nil
}

func (s Store) CreateSlicerJob(draftID int64, targetPlateID string, requestPath string) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	now := time.Now().Format(time.RFC3339)
	result, err := db.Exec(`INSERT INTO slicer_jobs (
		draft_id, target_plate_id, status, progress, owner_runtime, owner_pid, request_path, result_path, output_path,
		log_path, error_message, created_at, started_at, finished_at
	) VALUES (?, ?, 'queued', 0, '', 0, ?, '', '', '', '', ?, '', '')`, draftID, targetPlateID, requestPath, now)
	if err != nil {
		return nil, err
	}
	id, _ := result.LastInsertId()
	_, _ = db.Exec("UPDATE slicer_drafts SET last_job_id=?, updated_at=? WHERE id=?", id, now, draftID)
	return s.SlicerJob(id)
}

func (s Store) StartSlicerJob(id int64, ownerRuntime string, ownerPID int64, logPath string) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	now := time.Now().Format(time.RFC3339)
	result, err := db.Exec(`UPDATE slicer_jobs
		SET status='running', progress=5, owner_runtime=?, owner_pid=?, log_path=?, started_at=?
		WHERE id=? AND status='queued'`, ownerRuntime, ownerPID, logPath, now, id)
	if err != nil {
		return nil, err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return s.SlicerJob(id)
	}
	return s.SlicerJob(id)
}

func (s Store) FinishSlicerJob(id int64, status string, progress int64, resultPath string, outputPath string, errorMessage string) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	now := time.Now().Format(time.RFC3339)
	if _, err := db.Exec(`UPDATE slicer_jobs SET status=?, progress=?, owner_runtime='go', result_path=?, output_path=?, error_message=?, started_at=COALESCE(NULLIF(started_at, ''), ?), finished_at=? WHERE id=?`, status, progress, resultPath, outputPath, errorMessage, now, now, id); err != nil {
		return nil, err
	}
	return s.SlicerJob(id)
}

func (s Store) CancelSlicerJob(id int64) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	now := time.Now().Format(time.RFC3339)
	result, err := db.Exec("UPDATE slicer_jobs SET status='cancelled', error_message='用户取消', finished_at=? WHERE id=? AND status IN ('queued', 'running')", now, id)
	if err != nil {
		return nil, err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return s.SlicerJob(id)
	}
	return s.SlicerJob(id)
}

type slicerScanner interface {
	Scan(dest ...any) error
}

func scanSlicerDraft(row slicerScanner) (map[string]any, error) {
	var lastJobID sql.NullInt64
	var id, plateCount, objectCount int64
	var name, status, manifestPath, thumbnailPath, printerPreset, processPreset, layerHeight, deletedAt, createdAt, updatedAt string
	if err := row.Scan(&id, &name, &status, &manifestPath, &thumbnailPath, &plateCount, &objectCount, &printerPreset, &processPreset, &layerHeight, &lastJobID, &deletedAt, &createdAt, &updatedAt); err != nil {
		return nil, err
	}
	item := map[string]any{
		"id": id, "name": name, "status": status, "manifest_path": manifestPath, "thumbnail_path": thumbnailPath,
		"plate_count": plateCount, "object_count": objectCount, "printer_preset": printerPreset,
		"process_preset": processPreset, "layer_height": layerHeight, "last_job_id": nil,
		"deleted_at": deletedAt, "created_at": createdAt, "updated_at": updatedAt,
	}
	if lastJobID.Valid {
		item["last_job_id"] = lastJobID.Int64
	}
	return item, nil
}

func scanSlicerSource(row slicerScanner) (map[string]any, error) {
	var id, sizeBytes int64
	var filename, fileExt, sha256, path, createdAt string
	if err := row.Scan(&id, &filename, &fileExt, &sha256, &sizeBytes, &path, &createdAt); err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "filename": filename, "file_ext": fileExt, "sha256": sha256, "size_bytes": sizeBytes, "path": path, "created_at": createdAt}, nil
}

func scanSlicerDraftRows(rows *sql.Rows) ([]map[string]any, error) {
	result := []map[string]any{}
	for rows.Next() {
		item, err := scanSlicerDraft(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func scanSlicerJob(row slicerScanner) (map[string]any, error) {
	var id, draftID, progress, ownerPID int64
	var targetPlateID, status, ownerRuntime, requestPath, resultPath, outputPath, logPath, errorMessage, createdAt, startedAt, finishedAt string
	if err := row.Scan(&id, &draftID, &targetPlateID, &status, &progress, &ownerRuntime, &ownerPID, &requestPath, &resultPath, &outputPath, &logPath, &errorMessage, &createdAt, &startedAt, &finishedAt); err != nil {
		return nil, err
	}
	return map[string]any{
		"id": id, "draft_id": draftID, "target_plate_id": targetPlateID, "status": status, "progress": progress,
		"owner_runtime": ownerRuntime, "owner_pid": ownerPID, "request_path": requestPath,
		"result_path": resultPath, "output_path": outputPath, "log_path": logPath, "error_message": errorMessage,
		"created_at": createdAt, "started_at": startedAt, "finished_at": finishedAt,
	}, nil
}

func scanSlicerJobRows(rows *sql.Rows) ([]map[string]any, error) {
	result := []map[string]any{}
	for rows.Next() {
		item, err := scanSlicerJob(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func SlicerNotFound(err error) bool {
	return err == sql.ErrNoRows || strings.Contains(fmt.Sprint(err), "no rows")
}
