package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var ErrNoDatabase = errors.New("database does not exist")

type Store struct {
	DatabasePath string
}

const sqliteBusyTimeoutMilliseconds = 10_000

func sqliteDSN(path string, mode string) string {
	return fmt.Sprintf("file:%s?mode=%s&_pragma=busy_timeout%%28%d%%29", path, mode, sqliteBusyTimeoutMilliseconds)
}

type ModelVersionData struct {
	OriginalFilename string
	StoredFilename   string
	FileSize         int64
	FileSHA1         string
	DisplayName      string
	Notes            string
	ThumbnailPath    string
	Metadata         map[string]any
}

type CommandPrinter struct {
	Serial            string
	Name              string
	Model             string
	AccessCode        string
	MachineGroup      string
	Host              string
	Online            bool
	PrintStatus       string
	NozzleDiameter    any
	NozzleType        string
	BedType           string
	LocalMQTTEnabled  bool
	LastStatusPayload map[string]any
}

type CloudCredentials struct {
	UID         int64
	Username    string
	AccessToken string
}

type CloudSession struct {
	UID          int64
	Username     string
	DisplayName  string
	AccessToken  string
	RefreshToken string
	ExpiresIn    int64
	SavedAt      string
}

type CloudPrinter struct {
	Serial          string
	Name            string
	CloudName       string
	CloudNameSource string
	Model           string
	AccessCode      string
	Online          bool
	PrintStatus     string
	NozzleDiameter  *float64
	NozzleType      string
	CloudBind       map[string]any
}

type StorageFileCache struct {
	Serial     string
	Source     string
	Files      []map[string]any
	LastReadAt string
	LastError  string
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

type Dashboard struct {
	Session           map[string]any   `json:"session"`
	CloudPrinterCache map[string]any   `json:"cloud_printer_cache"`
	CloudAccounts     []map[string]any `json:"cloud_accounts"`
	Groups            []map[string]any `json:"groups"`
	SelectedGroup     string           `json:"selected_group"`
	Printers          []map[string]any `json:"printers"`
	Events            []map[string]any `json:"events"`
}

func EmptyDashboard(selectedGroup string) Dashboard {
	if strings.TrimSpace(selectedGroup) == "" {
		selectedGroup = "__all__"
	}
	return Dashboard{
		Session:           nil,
		CloudPrinterCache: map[string]any{"printers": []any{}, "refreshed_at": "", "last_error": ""},
		CloudAccounts:     []map[string]any{},
		Groups:            []map[string]any{},
		SelectedGroup:     selectedGroup,
		Printers:          []map[string]any{},
		Events:            []map[string]any{},
	}
}

func (s Store) Dashboard(selectedGroup string) (Dashboard, error) {
	dashboard := EmptyDashboard(selectedGroup)
	db, err := s.openReadOnly()
	if err != nil {
		return dashboard, err
	}
	defer db.Close()
	session, cloudUID, _ := loadSession(db)
	dashboard.Session = session
	dashboard.CloudPrinterCache = loadCloudPrinterCache(db, cloudUID)
	dashboard.CloudAccounts = loadCloudAccounts(db)
	dashboard.Groups = loadGroups(db, cloudUID)
	dashboard.Printers = loadPrinters(db, dashboard.SelectedGroup, cloudUID)
	dashboard.Events = loadEvents(db, cloudUID, 30)
	return dashboard, nil
}

func (s Store) Models(query string, groupNames []string, tagNames []string) (map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return emptyModelsPayload(), err
	}
	defer db.Close()
	models := loadModels(db, query, groupNames, tagNames)
	filters := loadModelFilterOptions(db)
	return map[string]any{
		"models":      models,
		"groups":      filters["groups"],
		"tags":        filters["tags"],
		"collections": loadModelCollections(db, loadModels(db, "", nil, nil)),
	}, nil
}

func (s Store) ModelCollections() ([]map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return []map[string]any{}, err
	}
	defer db.Close()
	return loadModelCollections(db, loadModels(db, "", nil, nil)), nil
}

func (s Store) ModelDetail(modelID int64) (map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return loadModelDetail(db, modelID), nil
}

func (s Store) ModelVersion(versionID int64) (map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return loadModelVersionByID(db, versionID), nil
}

func (s Store) CreateModel(name string, groupName string, tags []string) (map[string]any, error) {
	return s.CreateModelInCollection(name, groupName, tags, nil)
}

func (s Store) CreateModelInCollection(name string, groupName string, tags []string, collectionID *int64) (map[string]any, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, fmt.Errorf("模型名称不能为空")
	}
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if err := requireModelCollection(db, collectionID); err != nil {
		return nil, err
	}
	now := utcNow()
	var cursor sql.Result
	if modelCollectionColumnExists(db) {
		cursor, err = db.Exec(`
			INSERT INTO models (name, group_name, tags_json, collection_id, cover_version_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, NULL, ?, ?)
		`, cleanName, strings.TrimSpace(groupName), jsonText(cleanTags(tags)), collectionID, now, now)
	} else {
		cursor, err = db.Exec(`
			INSERT INTO models (name, group_name, tags_json, cover_version_id, created_at, updated_at)
			VALUES (?, ?, ?, NULL, ?, ?)
		`, cleanName, strings.TrimSpace(groupName), jsonText(cleanTags(tags)), now, now)
	}
	if err != nil {
		return nil, err
	}
	modelID, err := cursor.LastInsertId()
	if err != nil {
		return nil, err
	}
	return loadModelDetail(db, modelID), nil
}

func (s Store) CreateModelCollection(name string, description string) (map[string]any, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, fmt.Errorf("合集名称不能为空")
	}
	cleanName = truncateText(cleanName, 80)
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	now := utcNow()
	result, err := db.Exec(`
		INSERT INTO model_collections (name, description, created_at, updated_at)
		VALUES (?, ?, ?, ?)
	`, cleanName, truncateText(strings.TrimSpace(description), 240), now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("合集名称已存在")
		}
		return nil, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}
	return loadModelCollection(db, id), nil
}

func (s Store) UpdateModelCollection(collectionID int64, name string, description string) (map[string]any, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, fmt.Errorf("合集名称不能为空")
	}
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	result, err := db.Exec(`
		UPDATE model_collections SET name=?, description=?, updated_at=? WHERE id=?
	`, truncateText(cleanName, 80), truncateText(strings.TrimSpace(description), 240), utcNow(), collectionID)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("合集名称已存在")
		}
		return nil, err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return nil, sql.ErrNoRows
	}
	return loadModelCollection(db, collectionID), nil
}

func (s Store) DeleteModelCollection(collectionID int64) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var existing int64
	if err := tx.QueryRow("SELECT id FROM model_collections WHERE id=?", collectionID).Scan(&existing); err != nil {
		return err
	}
	now := utcNow()
	if _, err := tx.Exec("UPDATE models SET collection_id=NULL, updated_at=? WHERE collection_id=?", now, collectionID); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM model_collections WHERE id=?", collectionID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s Store) ModelCollectionModelIDs(collectionID int64) ([]int64, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var existing int64
	if err := db.QueryRow("SELECT id FROM model_collections WHERE id=?", collectionID).Scan(&existing); err != nil {
		return nil, err
	}
	rows, err := db.Query("SELECT id FROM models WHERE collection_id=? ORDER BY id", collectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids, rows.Err()
}

func (s Store) SetModelCollection(modelID int64, collectionID *int64) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if err := requireModelCollection(db, collectionID); err != nil {
		return nil, err
	}
	result, err := db.Exec("UPDATE models SET collection_id=?, updated_at=? WHERE id=?", collectionID, utcNow(), modelID)
	if err != nil {
		return nil, err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return nil, sql.ErrNoRows
	}
	return loadModelDetail(db, modelID), nil
}

func requireModelCollection(db *sql.DB, collectionID *int64) error {
	if collectionID == nil {
		return nil
	}
	var id int64
	if err := db.QueryRow("SELECT id FROM model_collections WHERE id=?", *collectionID).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("模型合集不存在")
		}
		return err
	}
	return nil
}

func (s Store) UpdateModel(modelID int64, name *string, groupName *string, tags []string, updateTags bool) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	fields := []string{}
	args := []any{}
	if name != nil {
		cleanName := strings.TrimSpace(*name)
		if cleanName == "" {
			return nil, fmt.Errorf("模型名称不能为空")
		}
		fields = append(fields, "name=?")
		args = append(args, cleanName)
	}
	if groupName != nil {
		fields = append(fields, "group_name=?")
		args = append(args, strings.TrimSpace(*groupName))
	}
	if updateTags {
		fields = append(fields, "tags_json=?")
		args = append(args, jsonText(cleanTags(tags)))
	}
	if len(fields) == 0 {
		return loadModelDetail(db, modelID), nil
	}
	var existingID int64
	if err := db.QueryRow("SELECT id FROM models WHERE id=?", modelID).Scan(&existingID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, sql.ErrNoRows
		}
		return nil, err
	}
	fields = append(fields, "updated_at=?")
	args = append(args, utcNow(), modelID)
	if _, err := db.Exec("UPDATE models SET "+strings.Join(fields, ", ")+" WHERE id=?", args...); err != nil {
		return nil, err
	}
	return loadModelDetail(db, modelID), nil
}

func (s Store) UpdateModelVersionInfo(versionID int64, displayName string, notes string) (map[string]any, error) {
	cleanDisplayName := strings.TrimSpace(displayName)
	cleanNotes := strings.TrimSpace(notes)
	if len([]rune(cleanDisplayName)) > 120 {
		return nil, fmt.Errorf("版本名称最多 120 个字符")
	}
	if len([]rune(cleanNotes)) > 1000 {
		return nil, fmt.Errorf("版本备注最多 1000 个字符")
	}
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var modelID int64
	if err := db.QueryRow("SELECT model_id FROM model_versions WHERE id=? AND deleted_at=''", versionID).Scan(&modelID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, sql.ErrNoRows
		}
		return nil, err
	}
	if _, err := db.Exec("UPDATE model_versions SET display_name=?, notes=? WHERE id=?", cleanDisplayName, cleanNotes, versionID); err != nil {
		return nil, err
	}
	if _, err := db.Exec("UPDATE models SET updated_at=? WHERE id=?", utcNow(), modelID); err != nil {
		return nil, err
	}
	return loadModelVersionByID(db, versionID), nil
}

func (s Store) CreateModelVersionStub(modelID int64, originalFilename string) (map[string]any, error) {
	cleanFilename := strings.TrimSpace(originalFilename)
	if cleanFilename == "" {
		cleanFilename = "upload.3mf"
	}
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var existingID int64
	if err := tx.QueryRow("SELECT id FROM models WHERE id=?", modelID).Scan(&existingID); err != nil {
		return nil, err
	}
	now := utcNow()
	var versionNo int
	if err := tx.QueryRow("SELECT COALESCE(MAX(version_no), 0) + 1 FROM model_versions WHERE model_id=?", modelID).Scan(&versionNo); err != nil {
		return nil, err
	}
	cursor, err := tx.Exec(`
		INSERT INTO model_versions (
			model_id, version_no, original_filename, stored_filename, file_size, file_sha1,
			display_name, notes, thumbnail_path, metadata_json, plate_gcode, bed_type,
			nozzle_json, filaments_json, created_at, deleted_at
		)
		VALUES (?, ?, ?, '', 0, '', '', '', '', '{}', '', '', '{}', '[]', ?, '')
	`, modelID, versionNo, cleanFilename, now)
	if err != nil {
		return nil, err
	}
	versionID, err := cursor.LastInsertId()
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec("UPDATE models SET cover_version_id=?, updated_at=? WHERE id=?", versionID, now, modelID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{
		"id": versionID, "model_id": modelID, "version_no": versionNo, "original_filename": cleanFilename,
	}, nil
}

func (s Store) FinalizeModelVersion(versionID int64, data ModelVersionData) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var modelID int64
	var currentFilename string
	if err := tx.QueryRow("SELECT model_id, original_filename FROM model_versions WHERE id=? AND deleted_at=''", versionID).Scan(&modelID, &currentFilename); err != nil {
		return nil, err
	}
	metadata := data.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	originalFilename := strings.TrimSpace(data.OriginalFilename)
	if originalFilename == "" {
		originalFilename = currentFilename
	}
	plateGcode := strings.TrimSpace(stringValue(metadata["plate_gcode"]))
	bedType := strings.TrimSpace(stringValue(metadata["bed_type"]))
	nozzle := objectFromAny(metadata["nozzle"])
	filaments := listFromAny(metadata["filaments"])
	if _, err := tx.Exec(`
		UPDATE model_versions SET
			original_filename=?, stored_filename=?, file_size=?, file_sha1=?, display_name=?, notes=?,
			thumbnail_path=?, metadata_json=?, plate_gcode=?, bed_type=?, nozzle_json=?, filaments_json=?
		WHERE id=?
	`, originalFilename, strings.TrimSpace(data.StoredFilename), data.FileSize, strings.TrimSpace(data.FileSHA1),
		strings.TrimSpace(data.DisplayName), strings.TrimSpace(data.Notes), strings.TrimSpace(data.ThumbnailPath),
		jsonText(metadata), plateGcode, bedType, jsonText(nozzle), jsonText(filaments), versionID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec("UPDATE models SET cover_version_id=?, updated_at=? WHERE id=?", versionID, utcNow(), modelID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return loadModelVersionByID(db, versionID), nil
}

func (s Store) RemoveModelVersionStub(versionID int64) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	var modelID int64
	var storedFilename, fileSHA1 string
	if err := db.QueryRow("SELECT model_id, stored_filename, file_sha1 FROM model_versions WHERE id=?", versionID).Scan(&modelID, &storedFilename, &fileSHA1); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if strings.TrimSpace(storedFilename) != "" || strings.TrimSpace(fileSHA1) != "" {
		return fmt.Errorf("refusing to remove finalized model version %d", versionID)
	}
	if _, err := db.Exec("DELETE FROM model_versions WHERE id=?", versionID); err != nil {
		return err
	}
	var coverVersionID sql.NullInt64
	_ = db.QueryRow(`
		SELECT id FROM model_versions
		WHERE model_id=? AND deleted_at=''
		ORDER BY version_no DESC, id DESC LIMIT 1
	`, modelID).Scan(&coverVersionID)
	_, err = db.Exec("UPDATE models SET cover_version_id=?, updated_at=? WHERE id=?", nullableInt(coverVersionID), utcNow(), modelID)
	return err
}

func (s Store) DeleteModelIfEmpty(modelID int64) (bool, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return false, err
	}
	defer db.Close()
	var versionCount, jobCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM model_versions WHERE model_id=?", modelID).Scan(&versionCount); err != nil {
		return false, err
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM model_print_jobs WHERE model_id=?", modelID).Scan(&jobCount); err != nil {
		return false, err
	}
	if versionCount != 0 || jobCount != 0 {
		return false, nil
	}
	result, err := db.Exec("DELETE FROM models WHERE id=?", modelID)
	if err != nil {
		return false, err
	}
	count, _ := result.RowsAffected()
	return count > 0, nil
}

func (s Store) DeleteModelVersion(versionID int64) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var modelID int64
	if err := tx.QueryRow("SELECT model_id FROM model_versions WHERE id=?", versionID).Scan(&modelID); err != nil {
		return nil, err
	}
	if err := ensureNoPendingBatch(tx, modelID, versionID); err != nil {
		return nil, err
	}
	now := utcNow()
	if _, err := tx.Exec("UPDATE model_versions SET deleted_at=? WHERE id=?", now, versionID); err != nil {
		return nil, err
	}
	var coverVersionID sql.NullInt64
	if err := tx.QueryRow("SELECT cover_version_id FROM models WHERE id=?", modelID).Scan(&coverVersionID); err != nil {
		return nil, err
	}
	if coverVersionID.Valid && coverVersionID.Int64 == versionID {
		var nextVersionID sql.NullInt64
		_ = tx.QueryRow(`
			SELECT id FROM model_versions
			WHERE model_id=? AND deleted_at=''
			ORDER BY version_no DESC, id DESC LIMIT 1
		`, modelID).Scan(&nextVersionID)
		if _, err := tx.Exec("UPDATE models SET cover_version_id=?, updated_at=? WHERE id=?", nullableInt(nextVersionID), now, modelID); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{"id": versionID, "model_id": modelID}, nil
}

func (s Store) DeleteModel(modelID int64) ([]int64, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var existingID int64
	if err := tx.QueryRow("SELECT id FROM models WHERE id=?", modelID).Scan(&existingID); err != nil {
		return nil, err
	}
	if err := ensureNoPendingBatch(tx, modelID, 0); err != nil {
		return nil, err
	}
	rows, err := tx.Query("SELECT id FROM model_versions WHERE model_id=?", modelID)
	if err != nil {
		return nil, err
	}
	versionIDs := []int64{}
	for rows.Next() {
		var versionID int64
		if err := rows.Scan(&versionID); err != nil {
			_ = rows.Close()
			return nil, err
		}
		versionIDs = append(versionIDs, versionID)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if _, err := tx.Exec("DELETE FROM model_print_job_items WHERE job_id IN (SELECT id FROM model_print_jobs WHERE model_id=?)", modelID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec("DELETE FROM model_print_jobs WHERE model_id=?", modelID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec("DELETE FROM model_versions WHERE model_id=?", modelID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec("DELETE FROM models WHERE id=?", modelID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return versionIDs, nil
}

func (s Store) PrinterForCommand(serial string) (CommandPrinter, error) {
	cleanSerial := strings.ToUpper(strings.TrimSpace(serial))
	db, err := s.openReadOnly()
	if err != nil {
		return CommandPrinter{}, err
	}
	defer db.Close()
	row := db.QueryRow(`
		SELECT serial, name, model, access_code, machine_group, host, online, print_status,
		       nozzle_diameter, nozzle_type, bed_type, local_mqtt_enabled, last_status_json
		FROM printers WHERE UPPER(serial)=?
	`, cleanSerial)
	var printer CommandPrinter
	var online, localMQTT int
	var nozzleDiameter sql.NullFloat64
	var lastStatusJSON string
	if err := row.Scan(
		&printer.Serial, &printer.Name, &printer.Model, &printer.AccessCode, &printer.MachineGroup,
		&printer.Host, &online, &printer.PrintStatus, &nozzleDiameter, &printer.NozzleType, &printer.BedType,
		&localMQTT, &lastStatusJSON,
	); err != nil {
		return CommandPrinter{}, err
	}
	printer.Online = online != 0
	printer.LocalMQTTEnabled = localMQTT != 0
	printer.NozzleDiameter = nullableFloat64(nozzleDiameter)
	printer.LastStatusPayload = jsonObject(lastStatusJSON)
	return printer, nil
}

func (s Store) AIDetectionPrinters() ([]CommandPrinter, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`
		SELECT serial, name, model, access_code, machine_group, host, online, print_status,
		       nozzle_diameter, nozzle_type, bed_type, local_mqtt_enabled, last_status_json
		FROM printers
		ORDER BY CASE WHEN sort_order > 0 THEN 0 ELSE 1 END, sort_order, name, serial
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []CommandPrinter{}
	for rows.Next() {
		var printer CommandPrinter
		var online, localMQTT int
		var nozzle sql.NullFloat64
		var lastStatusJSON string
		if err := rows.Scan(&printer.Serial, &printer.Name, &printer.Model, &printer.AccessCode, &printer.MachineGroup,
			&printer.Host, &online, &printer.PrintStatus, &nozzle, &printer.NozzleType, &printer.BedType,
			&localMQTT, &lastStatusJSON); err != nil {
			return nil, err
		}
		printer.Online = online != 0
		printer.LocalMQTTEnabled = localMQTT != 0
		printer.NozzleDiameter = nullableFloat64(nozzle)
		printer.LastStatusPayload = jsonObject(lastStatusJSON)
		result = append(result, printer)
	}
	return result, rows.Err()
}

func (s Store) CommandPrinters(group string) ([]CommandPrinter, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var cloudUID int64
	hasCloudUID := db.QueryRow("SELECT uid FROM cloud_session LIMIT 1").Scan(&cloudUID) == nil
	joins := ""
	where := []string{}
	args := []any{}
	if hasCloudUID {
		joins = "JOIN printer_cloud_bindings AS bindings ON bindings.serial=printers.serial"
		where = append(where, "bindings.uid=?")
		args = append(args, cloudUID)
	}
	cleanGroup := strings.TrimSpace(group)
	if cleanGroup != "" && cleanGroup != "__all__" {
		where = append(where, "printers.machine_group=?")
		args = append(args, cleanGroup)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}
	rows, err := db.Query(fmt.Sprintf(`
		SELECT printers.serial, printers.name, printers.model, printers.access_code, printers.machine_group,
		       printers.host, printers.online, printers.print_status, printers.nozzle_diameter,
		       printers.nozzle_type, printers.bed_type, printers.local_mqtt_enabled, printers.last_status_json
		FROM printers %s %s
		ORDER BY CASE WHEN printers.sort_order > 0 THEN 0 ELSE 1 END, printers.sort_order, printers.name, printers.serial
	`, joins, whereSQL), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []CommandPrinter{}
	for rows.Next() {
		var printer CommandPrinter
		var online, localMQTT int
		var nozzle sql.NullFloat64
		var lastStatusJSON string
		if err := rows.Scan(&printer.Serial, &printer.Name, &printer.Model, &printer.AccessCode, &printer.MachineGroup,
			&printer.Host, &online, &printer.PrintStatus, &nozzle, &printer.NozzleType, &printer.BedType, &localMQTT, &lastStatusJSON); err != nil {
			return nil, err
		}
		printer.Online = online != 0
		printer.LocalMQTTEnabled = localMQTT != 0
		printer.NozzleDiameter = nullableFloat64(nozzle)
		printer.LastStatusPayload = jsonObject(lastStatusJSON)
		result = append(result, printer)
	}
	return result, rows.Err()
}

func (s Store) ActiveCloudCredentials() (CloudCredentials, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return CloudCredentials{}, err
	}
	defer db.Close()
	var result CloudCredentials
	err = db.QueryRow("SELECT uid, username, access_token FROM cloud_session LIMIT 1").Scan(&result.UID, &result.Username, &result.AccessToken)
	if err != nil {
		return CloudCredentials{}, err
	}
	if strings.TrimSpace(result.AccessToken) == "" {
		return CloudCredentials{}, fmt.Errorf("拓竹云账号缺少 access token")
	}
	return result, nil
}

func (s Store) SaveCloudSession(session CloudSession) error {
	if session.UID <= 0 || strings.TrimSpace(session.AccessToken) == "" {
		return fmt.Errorf("拓竹云登录会话无效")
	}
	if strings.TrimSpace(session.SavedAt) == "" {
		session.SavedAt = utcNow()
	}
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE cloud_accounts SET active=0"); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO cloud_accounts (uid, username, display_name, access_token, refresh_token, expires_in, saved_at, active)
		VALUES (?, ?, COALESCE((SELECT display_name FROM cloud_accounts WHERE uid=?), ''), ?, ?, ?, ?, 1)
		ON CONFLICT(uid) DO UPDATE SET
			username=excluded.username, display_name=COALESCE(NULLIF(cloud_accounts.display_name, ''), excluded.display_name),
			access_token=excluded.access_token, refresh_token=excluded.refresh_token, expires_in=excluded.expires_in,
			saved_at=excluded.saved_at, active=1
	`, session.UID, session.Username, session.UID, session.AccessToken, session.RefreshToken, session.ExpiresIn, session.SavedAt); err != nil {
		return err
	}
	var displayName string
	_ = tx.QueryRow("SELECT display_name FROM cloud_accounts WHERE uid=?", session.UID).Scan(&displayName)
	if _, err := tx.Exec(`
		INSERT INTO cloud_session (id, uid, username, display_name, access_token, refresh_token, expires_in, saved_at)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			uid=excluded.uid, username=excluded.username, display_name=excluded.display_name, access_token=excluded.access_token,
			refresh_token=excluded.refresh_token, expires_in=excluded.expires_in, saved_at=excluded.saved_at
	`, session.UID, session.Username, displayName, session.AccessToken, session.RefreshToken, session.ExpiresIn, session.SavedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func (s Store) SaveCloudPrinterCache(uid int64, printers []map[string]any, lastError string) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(`
		INSERT INTO cloud_printer_cache (uid, printers_json, refreshed_at, last_error)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(uid) DO UPDATE SET
			printers_json=excluded.printers_json, refreshed_at=excluded.refreshed_at, last_error=excluded.last_error
	`, uid, jsonText(printers), utcNow(), strings.TrimSpace(lastError))
	return err
}

func (s Store) MarkCloudPrinterCacheError(uid int64, lastError string) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(`
		INSERT INTO cloud_printer_cache (uid, printers_json, refreshed_at, last_error)
		VALUES (?, '[]', ?, ?)
		ON CONFLICT(uid) DO UPDATE SET refreshed_at=excluded.refreshed_at, last_error=excluded.last_error
	`, uid, utcNow(), strings.TrimSpace(lastError))
	return err
}

func (s Store) UpsertCloudPrinter(printer CloudPrinter) error {
	printer.Serial = strings.ToUpper(strings.TrimSpace(printer.Serial))
	if printer.Serial == "" {
		return fmt.Errorf("打印机序列号不能为空")
	}
	if strings.TrimSpace(printer.Name) == "" {
		printer.Name = printer.Serial
	}
	if strings.TrimSpace(printer.Model) == "" {
		printer.Model = "unknown"
	}
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	existing := map[string]any{}
	var existingJSON string
	if err := db.QueryRow("SELECT last_status_json FROM printers WHERE serial=?", printer.Serial).Scan(&existingJSON); err == nil {
		existing = jsonObject(existingJSON)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	incoming := map[string]any{"cloud_bind": printer.CloudBind}
	statusJSON := mergeStatusObjects(existing, incoming)
	online := 0
	if printer.Online {
		online = 1
	}
	_, err = db.Exec(`
		INSERT INTO printers (
			serial, name, model, access_code, machine_group, host, online, print_status,
			nozzle_diameter, nozzle_type, local_mqtt_enabled, sort_order, last_status_source, last_status_json, updated_at
		) VALUES (?, ?, ?, ?, '未分组', '', ?, ?, ?, ?, 0, 0, '', ?, ?)
		ON CONFLICT(serial) DO UPDATE SET
			name=excluded.name, model=excluded.model, access_code=excluded.access_code,
			online=excluded.online, print_status=excluded.print_status,
			nozzle_diameter=excluded.nozzle_diameter,
			nozzle_type=COALESCE(NULLIF(excluded.nozzle_type, ''), printers.nozzle_type),
			last_status_json=excluded.last_status_json, updated_at=excluded.updated_at
	`, printer.Serial, printer.Name, printer.Model, printer.AccessCode, online, printer.PrintStatus,
		printer.NozzleDiameter, printer.NozzleType, jsonText(statusJSON), utcNow())
	return err
}

func (s Store) BindPrintersToCloudAccount(uid int64, serials []string) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	boundAt := utcNow()
	seen := map[string]bool{}
	for _, serial := range serials {
		clean := strings.ToUpper(strings.TrimSpace(serial))
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		if _, err := tx.Exec(`
			INSERT INTO printer_cloud_bindings (uid, serial, bound_at) VALUES (?, ?, ?)
			ON CONFLICT(uid, serial) DO UPDATE SET bound_at=excluded.bound_at
		`, uid, clean, boundAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s Store) UnbindPrinterFromCloudAccount(uid int64, serial string) (bool, error) {
	clean := strings.ToUpper(strings.TrimSpace(serial))
	if clean == "" {
		return false, nil
	}
	db, err := s.openReadWrite()
	if err != nil {
		return false, err
	}
	defer db.Close()
	result, err := db.Exec("DELETE FROM printer_cloud_bindings WHERE uid=? AND serial=?", uid, clean)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}

func (s Store) AddManualPrinter(printer CommandPrinter) error {
	serial := strings.ToUpper(strings.TrimSpace(printer.Serial))
	if serial == "" {
		return fmt.Errorf("打印机序列号不能为空")
	}
	name := strings.TrimSpace(printer.Name)
	if name == "" {
		name = serial
	}
	model := strings.TrimSpace(printer.Model)
	if model == "" {
		model = "P1S"
	}
	group := strings.TrimSpace(printer.MachineGroup)
	if group == "" {
		group = "未分组"
	}
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(`
		INSERT INTO printers (
			serial, name, model, access_code, machine_group, host, online, print_status,
			nozzle_diameter, nozzle_type, local_mqtt_enabled, sort_order, last_status_source, last_status_json, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, 0, '', NULL, '', 0, 0, '', '{}', ?)
		ON CONFLICT(serial) DO UPDATE SET
			name=excluded.name, model=excluded.model, access_code=excluded.access_code,
			machine_group=excluded.machine_group,
			host=COALESCE(NULLIF(excluded.host, ''), printers.host), updated_at=excluded.updated_at
	`, serial, name, model, strings.TrimSpace(printer.AccessCode), group, strings.TrimSpace(printer.Host), utcNow())
	return err
}

func (s Store) UpdatePrinterStatus(serial string, payload map[string]any, host string, source string, localMQTT *bool) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var existingJSON, existingStatus, existingSource string
	var existingOnline int
	if err := tx.QueryRow("SELECT online, print_status, last_status_source, last_status_json FROM printers WHERE UPPER(serial)=?", strings.ToUpper(strings.TrimSpace(serial))).Scan(&existingOnline, &existingStatus, &existingSource, &existingJSON); err != nil {
		return err
	}
	merged := mergeStatusObjects(jsonObject(existingJSON), payload)
	delete(merged, "bambu_deck_offline")
	printData := objectFromAny(merged["print"])
	printStatus := firstStorageString(printData["gcode_state"], printData["print_status"], printData["stg_cur"])
	nozzleDiameter := optionalStorageFloat(printData["nozzle_diameter"])
	nozzleType := strings.TrimSpace(stringValue(printData["nozzle_type"]))
	localValue := -1
	if localMQTT != nil {
		if *localMQTT {
			localValue = 1
		} else {
			localValue = 0
		}
	}
	updatedAt := utcNow()
	if _, err := tx.Exec(`
		UPDATE printers SET
			host=CASE WHEN ? != '' THEN ? ELSE host END, online=1,
			print_status=CASE WHEN ? != '' THEN ? ELSE print_status END,
			nozzle_diameter=COALESCE(?, nozzle_diameter),
			nozzle_type=CASE WHEN ? != '' THEN ? ELSE nozzle_type END,
			local_mqtt_enabled=CASE WHEN ? >= 0 THEN ? ELSE local_mqtt_enabled END,
			last_status_source=?, last_status_json=?, updated_at=?
		WHERE UPPER(serial)=?
	`, strings.TrimSpace(host), strings.TrimSpace(host), printStatus, printStatus, nozzleDiameter,
		nozzleType, nozzleType, localValue, localValue, source, jsonText(merged), updatedAt,
		strings.ToUpper(strings.TrimSpace(serial))); err != nil {
		return err
	}
	finalStatus := printStatus
	if finalStatus == "" {
		finalStatus = existingStatus
	}
	if shouldRecordOnlineTransition(existingOnline != 0, existingStatus, finalStatus, existingSource, source) {
		addEventTx(tx, serial, "status", source+" status transition", map[string]any{
			"online": true, "print_status": finalStatus, "source": source,
		}, updatedAt)
	}
	if err := enqueuePrinterHooks(tx, serial, existingStatus, finalStatus, objectFromAny(jsonObject(existingJSON)["print"]), printData, updatedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func (s Store) UpdatePrinterCloudTasks(tasks map[string]map[string]any) error {
	if len(tasks) == 0 {
		return nil
	}
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for serial, task := range tasks {
		var existingJSON string
		cleanSerial := strings.ToUpper(strings.TrimSpace(serial))
		if err := tx.QueryRow("SELECT last_status_json FROM printers WHERE UPPER(serial)=?", cleanSerial).Scan(&existingJSON); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return err
		}
		payload := jsonObject(existingJSON)
		payload["bambu_deck_cloud_task"] = task
		if _, err := tx.Exec("UPDATE printers SET last_status_json=? WHERE UPPER(serial)=?", jsonText(payload), cleanSerial); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s Store) UpdatePrinterName(serial string, name string) error {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return fmt.Errorf("打印机名称不能为空")
	}
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec("UPDATE printers SET name=?, updated_at=? WHERE UPPER(serial)=?", cleanName, utcNow(), strings.ToUpper(strings.TrimSpace(serial)))
	return err
}

func (s Store) MarkPrinterOffline(serial string, errorText string, source string, clearHost bool) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var existingJSON, existingSource string
	var existingOnline int
	if err := tx.QueryRow("SELECT online, last_status_source, last_status_json FROM printers WHERE UPPER(serial)=?", strings.ToUpper(strings.TrimSpace(serial))).Scan(&existingOnline, &existingSource, &existingJSON); err != nil {
		return err
	}
	updatedAt := utcNow()
	offline := map[string]any{"ok": false, "error": errorText, "source": source, "updated_at": updatedAt}
	merged := mergeStatusObjects(jsonObject(existingJSON), map[string]any{"bambu_deck_offline": offline})
	if _, err := tx.Exec(`
		UPDATE printers SET host=CASE WHEN ? THEN '' ELSE host END, online=0, print_status='离线',
			local_mqtt_enabled=0, last_status_source=?, last_status_json=?, updated_at=? WHERE UPPER(serial)=?
	`, clearHost, source, jsonText(merged), updatedAt, strings.ToUpper(strings.TrimSpace(serial))); err != nil {
		return err
	}
	previousOffline := objectFromAny(jsonObject(existingJSON)["bambu_deck_offline"])
	previousError := strings.TrimSpace(stringValue(previousOffline["error"]))
	previousSource := firstStorageString(previousOffline["source"], existingSource)
	if existingOnline != 0 || previousError != strings.TrimSpace(errorText) || statusSourceFamily(previousSource) != statusSourceFamily(source) {
		addEventTx(tx, serial, "status", source+" status offline: "+valueOrDefault(errorText, "offline"), map[string]any{"bambu_deck_offline": offline}, updatedAt)
	}
	return tx.Commit()
}

func shouldRecordOnlineTransition(wasOnline bool, previousStatus string, nextStatus string, previousSource string, nextSource string) bool {
	return !wasOnline ||
		!strings.EqualFold(strings.TrimSpace(previousStatus), strings.TrimSpace(nextStatus)) ||
		statusSourceFamily(previousSource) != statusSourceFamily(nextSource)
}

func statusSourceFamily(source string) string {
	clean := strings.ToLower(strings.TrimSpace(source))
	switch {
	case strings.Contains(clean, "local"):
		return "local"
	case strings.Contains(clean, "cloud"):
		return "cloud"
	default:
		return clean
	}
}

func (s Store) SetLocalMQTTEnabled(serial string, enabled bool) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	value := 0
	if enabled {
		value = 1
	}
	_, err = db.Exec("UPDATE printers SET local_mqtt_enabled=?, updated_at=? WHERE UPPER(serial)=?", value, utcNow(), strings.ToUpper(strings.TrimSpace(serial)))
	return err
}

func (s Store) AddEvent(serial string, kind string, message string, payload map[string]any) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec("INSERT INTO events (serial, kind, message, payload_json, created_at) VALUES (?, ?, ?, ?, ?)", serial, kind, message, jsonText(payload), utcNow())
	return err
}

func (s Store) PrinterDebugEnabled() (bool, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return false, err
	}
	defer db.Close()
	var enabled int
	err = db.QueryRow("SELECT enabled FROM printer_debug_settings WHERE id=1").Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return enabled != 0, err
}

func (s Store) SetPrinterDebugEnabled(enabled bool) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	value := 0
	if enabled {
		value = 1
	}
	_, err = db.Exec(`INSERT INTO printer_debug_settings (id, enabled, updated_at) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET enabled=excluded.enabled, updated_at=excluded.updated_at`, value, utcNow())
	return err
}

func (s Store) AddPrinterDebugLog(serial, method, path string, status int, durationMS int64) error {
	clean := strings.ToUpper(strings.TrimSpace(serial))
	if clean == "" {
		return nil
	}
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	var enabled int
	if err := db.QueryRow("SELECT enabled FROM printer_debug_settings WHERE id=1").Scan(&enabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if enabled == 0 {
		return nil
	}
	if len(method) > 12 {
		method = method[:12]
	}
	if len(path) > 240 {
		path = path[:240]
	}
	if _, err := db.Exec("INSERT INTO printer_debug_logs (serial, method, path, status, duration_ms, operation, detail, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)", clean, method, path, status, max(int64(0), durationMS), "http", "", utcNow()); err != nil {
		return err
	}
	_, err = db.Exec(`DELETE FROM printer_debug_logs WHERE serial=? AND id NOT IN
		(SELECT id FROM printer_debug_logs WHERE serial=? ORDER BY id DESC LIMIT 3000)`, clean, clean)
	return err
}

// AddPrinterDebugEvent writes a bounded, credential-free diagnostic event.
// It intentionally checks the runtime switch inside the same write path so
// callers do not need to coordinate the setting themselves.
func (s Store) AddPrinterDebugEvent(serial, operation string, status int, detail string, durationMS int64) error {
	clean := strings.ToUpper(strings.TrimSpace(serial))
	if clean == "" {
		return nil
	}
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	var enabled int
	if err := db.QueryRow("SELECT enabled FROM printer_debug_settings WHERE id=1").Scan(&enabled); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if enabled == 0 {
		return nil
	}
	if len(operation) > 48 {
		operation = operation[:48]
	}
	if len(detail) > 512 {
		detail = detail[:512]
	}
	if _, err := db.Exec("INSERT INTO printer_debug_logs (serial, method, path, status, duration_ms, operation, detail, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)", clean, "EVENT", "", status, max(int64(0), durationMS), operation, detail, utcNow()); err != nil {
		return err
	}
	_, err = db.Exec(`DELETE FROM printer_debug_logs WHERE serial=? AND id NOT IN
		(SELECT id FROM printer_debug_logs WHERE serial=? ORDER BY id DESC LIMIT 3000)`, clean, clean)
	return err
}

func (s Store) PrinterDebugLogs(serial string, limit int) ([]map[string]any, error) {
	clean := strings.ToUpper(strings.TrimSpace(serial))
	if limit < 1 {
		limit = 1000
	}
	if limit > 3000 {
		limit = 3000
	}
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query("SELECT serial, method, path, status, duration_ms, operation, detail, created_at FROM (SELECT serial, method, path, status, duration_ms, operation, detail, created_at, id FROM printer_debug_logs WHERE serial=? ORDER BY id DESC LIMIT ?) ORDER BY id", clean, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []map[string]any{}
	for rows.Next() {
		var rowSerial, method, path, operation, detail, createdAt string
		var status int
		var duration int64
		if err := rows.Scan(&rowSerial, &method, &path, &status, &duration, &operation, &detail, &createdAt); err != nil {
			return nil, err
		}
		result = append(result, map[string]any{"serial": rowSerial, "method": method, "path": path, "status": status, "duration_ms": duration, "operation": operation, "detail": detail, "created_at": createdAt})
	}
	return result, rows.Err()
}

func (s Store) GetStorageFileCache(serial string, source string) (StorageFileCache, error) {
	cleanSerial := strings.ToUpper(strings.TrimSpace(serial))
	cleanSource := storageCacheSource(source)
	result := StorageFileCache{Serial: cleanSerial, Source: cleanSource, Files: []map[string]any{}}
	db, err := s.openReadOnly()
	if err != nil {
		return result, err
	}
	defer db.Close()
	var filesJSON string
	err = db.QueryRow("SELECT files_json, last_read_at, last_error FROM storage_file_cache WHERE UPPER(serial)=? AND source=?", cleanSerial, cleanSource).Scan(&filesJSON, &result.LastReadAt, &result.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.Files = mapListFromJSON(filesJSON)
	return result, nil
}

func (s Store) SaveStorageFileCache(serial string, source string, files []map[string]any, errorText string) error {
	cleanSerial := strings.ToUpper(strings.TrimSpace(serial))
	cleanSource := storageCacheSource(source)
	if files == nil {
		files = []map[string]any{}
	}
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec(`
		INSERT INTO storage_file_cache (serial, source, files_json, last_read_at, last_error)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(serial, source) DO UPDATE SET files_json=excluded.files_json,
			last_read_at=excluded.last_read_at, last_error=excluded.last_error
	`, cleanSerial, cleanSource, jsonText(files), utcNow(), errorText)
	return err
}

func (s Store) PrependStorageFileCache(serial string, source string, file map[string]any) error {
	cache, err := s.GetStorageFileCache(serial, source)
	if err != nil {
		return err
	}
	path := normalizeStorageCachePath(stringValue(file["path"]))
	files := make([]map[string]any, 0, len(cache.Files)+1)
	if path != "" {
		file["path"] = path
		files = append(files, file)
	}
	for _, item := range cache.Files {
		if normalizeStorageCachePath(stringValue(item["path"])) != path {
			files = append(files, item)
		}
	}
	return s.SaveStorageFileCache(serial, source, files, "")
}

func (s Store) RemoveStorageFileCache(serial string, source string, path string) error {
	cache, err := s.GetStorageFileCache(serial, source)
	if err != nil {
		return err
	}
	target := normalizeStorageCachePath(path)
	files := make([]map[string]any, 0, len(cache.Files))
	for _, item := range cache.Files {
		if normalizeStorageCachePath(stringValue(item["path"])) != target {
			files = append(files, item)
		}
	}
	return s.SaveStorageFileCache(serial, source, files, cache.LastError)
}

func (s Store) UpdateStorageFileCacheFiles(serial string, source string, files []map[string]any) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.Exec("UPDATE storage_file_cache SET files_json=? WHERE UPPER(serial)=? AND source=?", jsonText(files), strings.ToUpper(strings.TrimSpace(serial)), storageCacheSource(source))
	return err
}

func (s Store) CreateModelPrintJob(versionID int64, items []map[string]any, request map[string]any) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var modelID int64
	if err := tx.QueryRow("SELECT model_id FROM model_versions WHERE id=? AND deleted_at=''", versionID).Scan(&modelID); err != nil {
		return nil, err
	}
	cursor, err := tx.Exec(`
		INSERT INTO model_print_jobs (
			model_id, version_id, status, total_count, success_count, failed_count, created_at, completed_at, request_json
		)
		VALUES (?, ?, 'created', ?, 0, 0, ?, '', ?)
	`, modelID, versionID, len(items), utcNow(), jsonText(request))
	if err != nil {
		return nil, err
	}
	jobID, err := cursor.LastInsertId()
	if err != nil {
		return nil, err
	}
	jobItems := make([]map[string]any, 0, len(items))
	for _, item := range items {
		serial := strings.ToUpper(strings.TrimSpace(stringValue(item["serial"])))
		printerName := strings.TrimSpace(stringValue(item["printer_name"]))
		mapping := listFromAny(item["ams_mapping"])
		printFile := strings.TrimSpace(stringValue(item["print_file"]))
		displayName := strings.TrimSpace(stringValue(item["display_name"]))
		cursor, err := tx.Exec(`
			INSERT INTO model_print_job_items (
				job_id, serial, printer_name, status, ams_mapping_json, print_file, display_name,
				error, result_json, started_at, completed_at
			)
			VALUES (?, ?, ?, 'pending', ?, ?, ?, '', '{}', '', '')
		`, jobID, serial, printerName, jsonText(mapping), printFile, displayName)
		if err != nil {
			return nil, err
		}
		itemID, err := cursor.LastInsertId()
		if err != nil {
			return nil, err
		}
		jobItems = append(jobItems, map[string]any{
			"id": itemID, "job_id": jobID, "serial": serial, "printer_name": printerName,
			"status": "pending", "ams_mapping": mapping, "print_file": printFile, "display_name": displayName,
		})
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{
		"id": jobID, "model_id": modelID, "version_id": versionID, "status": "created", "items": jobItems,
	}, nil
}

func (s Store) UpdateModelPrintJobItem(jobItemID int64, status string, result map[string]any, errorText string, printFile string, displayName string) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	completedAt := utcNow()
	if _, err := tx.Exec(`
		UPDATE model_print_job_items SET
			status=?, error=?, result_json=?,
			print_file=CASE WHEN ? != '' THEN ? ELSE print_file END,
			display_name=CASE WHEN ? != '' THEN ? ELSE display_name END,
			completed_at=?
		WHERE id=?
	`, status, errorText, jsonText(result), strings.TrimSpace(printFile), strings.TrimSpace(printFile),
		strings.TrimSpace(displayName), strings.TrimSpace(displayName), completedAt, jobItemID); err != nil {
		return err
	}
	var jobID int64
	if err := tx.QueryRow("SELECT job_id FROM model_print_job_items WHERE id=?", jobItemID).Scan(&jobID); err != nil {
		return err
	}
	var totalCount, successCount, failedCount int
	if err := tx.QueryRow(`
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN status='ok' THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN status IN ('failed', 'error') THEN 1 ELSE 0 END), 0)
		FROM model_print_job_items WHERE job_id=?
	`, jobID).Scan(&totalCount, &successCount, &failedCount); err != nil {
		return err
	}
	jobStatus := "created"
	jobCompletedAt := ""
	if successCount+failedCount >= totalCount {
		jobStatus = "completed"
		jobCompletedAt = completedAt
	} else if failedCount > 0 {
		jobStatus = "partial"
	}
	if _, err := tx.Exec(`
		UPDATE model_print_jobs SET total_count=?, success_count=?, failed_count=?, status=?, completed_at=? WHERE id=?
	`, totalCount, successCount, failedCount, jobStatus, jobCompletedAt, jobID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s Store) CloudAccountsPayload() (map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return map[string]any{
			"session":             nil,
			"accounts":            []map[string]any{},
			"cloud_accounts":      []map[string]any{},
			"cloud_printer_cache": map[string]any{"printers": []any{}, "refreshed_at": "", "last_error": ""},
		}, err
	}
	defer db.Close()
	session, cloudUID, _ := loadSession(db)
	cache := loadCloudPrinterCache(db, cloudUID)
	markCloudCacheImported(db, cache, cloudUID)
	accounts := loadCloudAccounts(db)
	return map[string]any{
		"session":             session,
		"accounts":            accounts,
		"cloud_accounts":      accounts,
		"cloud_printer_cache": cache,
	}, nil
}

func (s Store) CloudPrintersPayload() (map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return map[string]any{"printers": []any{}, "refreshed_at": "", "last_error": ""}, err
	}
	defer db.Close()
	_, cloudUID, _ := loadSession(db)
	cache := loadCloudPrinterCache(db, cloudUID)
	markCloudCacheImported(db, cache, cloudUID)
	return cache, nil
}

func (s Store) FilamentColorMappingsPayload() (map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return map[string]any{"mappings": map[string]string{}, "items": []map[string]any{}}, err
	}
	defer db.Close()
	mappings := loadFilamentColorMappings(db)
	items := make([]map[string]any, 0, len(mappings))
	for _, code := range sortedStringKeys(mappings) {
		items = append(items, map[string]any{"rgb_code": code, "label": mappings[code]})
	}
	return map[string]any{"mappings": mappings, "items": items}, nil
}

func (s Store) HMSMessageMappingsPayload() (map[string]any, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return map[string]any{"mappings": map[string]map[string]string{}, "items": []map[string]any{}}, err
	}
	defer db.Close()
	mappings := loadHMSMessageMappings(db)
	items := make([]map[string]any, 0, len(mappings))
	for _, code := range sortedNestedStringKeys(mappings) {
		message := mappings[code]
		items = append(items, map[string]any{
			"hms_code":    code,
			"title":       message["title"],
			"description": message["description"],
			"suggestion":  message["suggestion"],
			"source":      message["source"],
		})
	}
	state := loadHMSUpdateState(db)
	return map[string]any{
		"mappings": mappings,
		"items":    items,
		"sync": map[string]any{
			"requested_version": state.RequestedVersion,
			"applied_version":   state.AppliedVersion,
			"requested_at":      state.RequestedAt,
			"applied_at":        state.AppliedAt,
			"manifest_sha256":   state.ManifestSHA256,
			"last_error":        state.LastError,
		},
	}, nil
}

func (s Store) UpdatePrinterGroup(serial string, group string) (map[string]any, error) {
	cleanSerial := strings.ToUpper(strings.TrimSpace(serial))
	if cleanSerial == "" {
		return nil, fmt.Errorf("打印机序列号不能为空")
	}
	cleanGroup := strings.TrimSpace(group)
	if cleanGroup == "" {
		cleanGroup = "未分组"
	}
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	result, err := db.Exec("UPDATE printers SET machine_group=?, updated_at=? WHERE UPPER(serial)=?", cleanGroup, utcNow(), cleanSerial)
	if err != nil {
		return nil, err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return nil, sql.ErrNoRows
	}
	addEvent(db, cleanSerial, "group", "set group: "+cleanGroup, map[string]any{"group": cleanGroup})
	return map[string]any{"serial": cleanSerial, "group": cleanGroup}, nil
}

func (s Store) UpdatePrinterBedType(serial string, bedType string) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	cleanSerial := strings.ToUpper(strings.TrimSpace(serial))
	result, err := db.Exec("UPDATE printers SET bed_type=?, updated_at=? WHERE UPPER(serial)=?", strings.TrimSpace(bedType), utcNow(), cleanSerial)
	if err != nil {
		return err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return sql.ErrNoRows
	}
	addEvent(db, cleanSerial, "printer", "set bed type", map[string]any{"bed_type": strings.TrimSpace(bedType)})
	return nil
}

func (s Store) UpdatePrinterOrder(serials []string) (int, []string, error) {
	cleanSerials := []string{}
	seen := map[string]bool{}
	for _, serial := range serials {
		clean := strings.ToUpper(strings.TrimSpace(serial))
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		cleanSerials = append(cleanSerials, clean)
	}
	if len(cleanSerials) == 0 {
		return 0, []string{}, fmt.Errorf("没有可保存的打印机顺序")
	}
	db, err := s.openReadWrite()
	if err != nil {
		return 0, nil, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return 0, nil, err
	}
	updatedAt := utcNow()
	updated := 0
	kept := []string{}
	for index, serial := range cleanSerials {
		result, err := tx.Exec("UPDATE printers SET sort_order=?, updated_at=? WHERE UPPER(serial)=?", (index+1)*10, updatedAt, serial)
		if err != nil {
			_ = tx.Rollback()
			return 0, nil, err
		}
		affected, _ := result.RowsAffected()
		if affected > 0 {
			updated++
			kept = append(kept, serial)
		}
	}
	if updated == 0 {
		_ = tx.Rollback()
		return 0, []string{}, fmt.Errorf("没有可保存的打印机顺序")
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	db.Exec("INSERT INTO events (serial, kind, message, payload_json, created_at) VALUES (?, ?, ?, ?, ?)", "system", "order", fmt.Sprintf("printer order updated: %d", updated), jsonText(map[string]any{"serials": kept}), utcNow())
	return updated, kept, nil
}

func (s Store) SaveFilamentColorMapping(rgbCode string, label string) (map[string]string, error) {
	cleanCode := filamentColorKey(rgbCode)
	if cleanCode == "" {
		return nil, fmt.Errorf("颜色编码不能为空")
	}
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	cleanLabel := strings.TrimSpace(label)
	if cleanLabel == "" {
		if _, err := db.Exec("DELETE FROM filament_color_mappings WHERE rgb_code=?", cleanCode); err != nil {
			return nil, err
		}
	} else {
		_, err := db.Exec(`
			INSERT INTO filament_color_mappings (rgb_code, label, updated_at)
			VALUES (?, ?, ?)
			ON CONFLICT(rgb_code) DO UPDATE SET
				label=excluded.label,
				updated_at=excluded.updated_at
		`, cleanCode, cleanLabel, time.Now().UTC().Format(time.RFC3339))
		if err != nil {
			return nil, err
		}
	}
	return map[string]string{"rgb_code": cleanCode, "label": cleanLabel}, nil
}

func (s Store) SaveHMSMessageMapping(hmsCode string, title string, description string, suggestion string) (map[string]string, error) {
	cleanCode := hmsCodeKey(hmsCode)
	if cleanCode == "" {
		return nil, fmt.Errorf("HMS 错误代码不能为空")
	}
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	cleanTitle := strings.TrimSpace(title)
	cleanDescription := strings.TrimSpace(description)
	cleanSuggestion := strings.TrimSpace(suggestion)
	if cleanTitle == "" {
		if _, err := db.Exec("DELETE FROM hms_message_mappings WHERE hms_code=?", cleanCode); err != nil {
			return nil, err
		}
	} else {
		_, err := db.Exec(`
			INSERT INTO hms_message_mappings (hms_code, title, description, suggestion, updated_at)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(hms_code) DO UPDATE SET
				title=excluded.title,
				description=excluded.description,
				suggestion=excluded.suggestion,
				updated_at=excluded.updated_at
		`, cleanCode, cleanTitle, cleanDescription, cleanSuggestion, time.Now().UTC().Format(time.RFC3339))
		if err != nil {
			return nil, err
		}
	}
	return map[string]string{"hms_code": cleanCode, "title": cleanTitle, "description": cleanDescription, "suggestion": cleanSuggestion}, nil
}

func (s Store) UpdateCloudAccountDisplayName(uid int64, displayName string) (map[string]any, error) {
	cleanName := strings.TrimSpace(displayName)
	if len([]rune(cleanName)) > 80 {
		cleanName = string([]rune(cleanName)[:80])
	}
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	row := db.QueryRow("SELECT username, access_token, saved_at, active FROM cloud_accounts WHERE uid=?", uid)
	var username, accessToken, savedAt string
	var active int
	if err := row.Scan(&username, &accessToken, &savedAt, &active); err != nil {
		return nil, err
	}
	if _, err := db.Exec("UPDATE cloud_accounts SET display_name=? WHERE uid=?", cleanName, uid); err != nil {
		return nil, err
	}
	if active != 0 {
		if _, err := db.Exec("UPDATE cloud_session SET display_name=? WHERE id=1", cleanName); err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"uid": uid, "username": username, "display_name": cleanName, "label": firstNonEmpty(cleanName, username),
		"saved_at": savedAt, "active": active != 0, "has_access_token": strings.TrimSpace(accessToken) != "",
	}, nil
}

func (s Store) SwitchCloudAccount(uid int64) (map[string]any, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	row := db.QueryRow("SELECT uid, username, display_name, access_token, refresh_token, expires_in, saved_at FROM cloud_accounts WHERE uid=?", uid)
	var sessionUID int64
	var username, displayName, accessToken, refreshToken, savedAt string
	var expiresIn int64
	if err := row.Scan(&sessionUID, &username, &displayName, &accessToken, &refreshToken, &expiresIn, &savedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, sql.ErrNoRows
		}
		return nil, err
	}
	if _, err := db.Exec("UPDATE cloud_accounts SET active=CASE WHEN uid=? THEN 1 ELSE 0 END", uid); err != nil {
		return nil, err
	}
	_, err = db.Exec(`
		INSERT INTO cloud_session (id, uid, username, display_name, access_token, refresh_token, expires_in, saved_at)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			uid=excluded.uid,
			username=excluded.username,
			display_name=excluded.display_name,
			access_token=excluded.access_token,
			refresh_token=excluded.refresh_token,
			expires_in=excluded.expires_in,
			saved_at=excluded.saved_at
	`, sessionUID, username, displayName, accessToken, refreshToken, expiresIn, savedAt)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"uid":              sessionUID,
		"username":         username,
		"display_name":     displayName,
		"label":            firstNonEmpty(displayName, username),
		"has_access_token": strings.TrimSpace(accessToken) != "",
		"saved_at":         savedAt,
	}, nil
}

func (s Store) openReadOnly() (*sql.DB, error) {
	if strings.TrimSpace(s.DatabasePath) == "" {
		return nil, ErrNoDatabase
	}
	if _, err := os.Stat(s.DatabasePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNoDatabase
		}
		return nil, err
	}
	db, err := sql.Open("sqlite", sqliteDSN(s.DatabasePath, "ro"))
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func (s Store) openReadWrite() (*sql.DB, error) {
	if strings.TrimSpace(s.DatabasePath) == "" {
		return nil, ErrNoDatabase
	}
	if _, err := os.Stat(s.DatabasePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNoDatabase
		}
		return nil, err
	}
	db, err := sql.Open("sqlite", sqliteDSN(s.DatabasePath, "rw"))
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func loadSession(db *sql.DB) (map[string]any, *int64, error) {
	row := db.QueryRow("SELECT uid, username, display_name, access_token, saved_at FROM cloud_session LIMIT 1")
	var uid int64
	var username string
	var displayName string
	var accessToken string
	var savedAt string
	if err := row.Scan(&uid, &username, &displayName, &accessToken, &savedAt); err != nil {
		return nil, nil, err
	}
	return map[string]any{
		"uid":              uid,
		"username":         username,
		"display_name":     displayName,
		"label":            firstNonEmpty(displayName, username),
		"has_access_token": strings.TrimSpace(accessToken) != "",
		"saved_at":         savedAt,
	}, &uid, nil
}

func loadCloudPrinterCache(db *sql.DB, cloudUID *int64) map[string]any {
	result := map[string]any{"printers": []any{}, "refreshed_at": "", "last_error": ""}
	if cloudUID == nil {
		return result
	}
	row := db.QueryRow("SELECT printers_json, refreshed_at, last_error FROM cloud_printer_cache WHERE uid=?", *cloudUID)
	var printersJSON string
	var refreshedAt string
	var lastError string
	if err := row.Scan(&printersJSON, &refreshedAt, &lastError); err != nil {
		return result
	}
	result["printers"] = jsonList(printersJSON)
	result["refreshed_at"] = refreshedAt
	result["last_error"] = lastError
	return result
}

func markCloudCacheImported(db *sql.DB, cache map[string]any, cloudUID *int64) {
	if cloudUID == nil {
		return
	}
	rows, err := db.Query("SELECT serial FROM printer_cloud_bindings WHERE uid=?", *cloudUID)
	if err != nil {
		return
	}
	defer rows.Close()
	known := map[string]bool{}
	for rows.Next() {
		var serial string
		if rows.Scan(&serial) == nil {
			known[strings.ToUpper(strings.TrimSpace(serial))] = true
		}
	}
	items, ok := cache["printers"].([]any)
	if !ok {
		return
	}
	for _, item := range items {
		printer, ok := item.(map[string]any)
		if !ok {
			continue
		}
		serial := strings.ToUpper(strings.TrimSpace(stringValue(printer["serial"])))
		printer["serial"] = serial
		printer["imported"] = known[serial]
	}
}

func loadCloudAccounts(db *sql.DB) []map[string]any {
	rows, err := db.Query(`
		SELECT accounts.uid, accounts.username, accounts.display_name, accounts.access_token, accounts.saved_at, accounts.active,
		       COUNT(bindings.serial) AS printer_count
		FROM cloud_accounts AS accounts
		LEFT JOIN printer_cloud_bindings AS bindings ON bindings.uid=accounts.uid
		GROUP BY accounts.uid, accounts.username, accounts.display_name, accounts.access_token, accounts.saved_at, accounts.active
		ORDER BY accounts.active DESC, accounts.saved_at DESC
	`)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	var result []map[string]any
	for rows.Next() {
		var uid int64
		var username string
		var displayName string
		var accessToken string
		var savedAt string
		var active int
		var printerCount int
		if err := rows.Scan(&uid, &username, &displayName, &accessToken, &savedAt, &active, &printerCount); err != nil {
			continue
		}
		result = append(result, map[string]any{
			"uid":              uid,
			"username":         username,
			"display_name":     displayName,
			"label":            firstNonEmpty(displayName, username),
			"saved_at":         savedAt,
			"active":           active != 0,
			"printer_count":    printerCount,
			"has_access_token": strings.TrimSpace(accessToken) != "",
		})
	}
	if result == nil {
		return []map[string]any{}
	}
	return result
}

func loadGroups(db *sql.DB, cloudUID *int64) []map[string]any {
	query := `
		SELECT COALESCE(NULLIF(machine_group, ''), '未分组') AS name, COUNT(*) AS count
		FROM printers
		GROUP BY COALESCE(NULLIF(machine_group, ''), '未分组')
		ORDER BY name
	`
	var rows *sql.Rows
	var err error
	if cloudUID == nil {
		rows, err = db.Query(query)
	} else {
		rows, err = db.Query(`
			SELECT COALESCE(NULLIF(printers.machine_group, ''), '未分组') AS name, COUNT(*) AS count
			FROM printers
			JOIN printer_cloud_bindings AS bindings ON bindings.serial=printers.serial
			WHERE bindings.uid=?
			GROUP BY COALESCE(NULLIF(printers.machine_group, ''), '未分组')
			ORDER BY name
		`, *cloudUID)
	}
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	var result []map[string]any
	for rows.Next() {
		var name string
		var count int
		if err := rows.Scan(&name, &count); err != nil {
			continue
		}
		result = append(result, map[string]any{"name": name, "count": count})
	}
	if result == nil {
		return []map[string]any{}
	}
	return result
}

func loadPrinters(db *sql.DB, selectedGroup string, cloudUID *int64) []map[string]any {
	colorMappings := loadFilamentColorMappings(db)
	hmsMappings := loadHMSMessageMappings(db)
	where := []string{}
	args := []any{}
	join := ""
	if cloudUID != nil {
		join = "JOIN printer_cloud_bindings AS bindings ON bindings.serial=printers.serial"
		where = append(where, "bindings.uid=?")
		args = append(args, *cloudUID)
	}
	if selectedGroup != "" && selectedGroup != "__all__" {
		where = append(where, "printers.machine_group=?")
		args = append(args, selectedGroup)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}
	query := fmt.Sprintf(`
		SELECT printers.serial, printers.name, printers.model, printers.access_code, printers.machine_group,
		       printers.host, printers.online, printers.print_status, printers.nozzle_diameter,
		       printers.nozzle_type, printers.bed_type, printers.local_mqtt_enabled, printers.sort_order,
		       printers.last_status_source, printers.last_status_json, printers.updated_at
		FROM printers
		%s
		%s
		ORDER BY CASE WHEN printers.sort_order > 0 THEN 0 ELSE 1 END, printers.sort_order, printers.name, printers.serial
	`, join, whereSQL)
	rows, err := db.Query(query, args...)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	var result []map[string]any
	for rows.Next() {
		var serial, name, model, accessCode, group, host, printStatus, nozzleType, bedType, statusSource, lastStatusJSON, updatedAt string
		var online, localMQTT int
		var sortOrder int
		var nozzleDiameter sql.NullFloat64
		if err := rows.Scan(&serial, &name, &model, &accessCode, &group, &host, &online, &printStatus, &nozzleDiameter, &nozzleType, &bedType, &localMQTT, &sortOrder, &statusSource, &lastStatusJSON, &updatedAt); err != nil {
			continue
		}
		snapshot := printerSnapshot{
			Serial:            serial,
			Name:              name,
			Model:             model,
			AccessCode:        accessCode,
			MachineGroup:      valueOrDefault(group, "未分组"),
			Host:              host,
			Online:            online != 0,
			PrintStatus:       printStatus,
			NozzleDiameter:    nullableFloat64(nozzleDiameter),
			NozzleType:        nozzleType,
			BedType:           bedType,
			LocalMQTTEnabled:  localMQTT != 0,
			LastStatusSource:  statusSource,
			LastStatusPayload: jsonObject(lastStatusJSON),
			UpdatedAt:         updatedAt,
		}
		printer := buildPrinterView(snapshot, hmsMappings)
		printer["print_block_reason"] = PrintBlockReason(snapshot.Model)
		printer["snapshot_enabled"] = snapshot.Online && snapshot.LocalMQTTEnabled && strings.TrimSpace(snapshot.Host) != "" && strings.TrimSpace(snapshot.AccessCode) != ""
		printer["storage_enabled"] = snapshot.Online && snapshot.LocalMQTTEnabled && strings.TrimSpace(snapshot.Host) != "" && strings.TrimSpace(snapshot.AccessCode) != ""
		printer["storage_cache"] = loadStorageFileCache(db, snapshot.Serial, "cache")
		printer["sd_storage_cache"] = loadStorageFileCache(db, snapshot.Serial, "sd")
		cache := printer["storage_cache"].(map[string]any)
		sdCache := printer["sd_storage_cache"].(map[string]any)
		printer["storage_context"] = map[string]any{
			"current_nozzle": map[string]any{
				"diameter": snapshot.NozzleDiameter,
				"type":     snapshot.NozzleType,
			},
			"ams_options":      amsOptions(snapshot.LastStatusPayload, colorMappings),
			"cache_version":    fmt.Sprintf("cache|%s|%s", stringValue(cache["last_read_at"]), stringValue(cache["last_error"])),
			"sd_cache_version": fmt.Sprintf("sd|%s|%s", stringValue(sdCache["last_read_at"]), stringValue(sdCache["last_error"])),
		}
		applyFilamentColorMappings(printer, colorMappings)
		applyModelLibraryJobName(db, snapshot.Serial, printer)
		result = append(result, printer)
	}
	if result == nil {
		return []map[string]any{}
	}
	return result
}

func loadStorageFileCache(db *sql.DB, serial string, source string) map[string]any {
	cleanSource := "cache"
	if source == "sd" {
		cleanSource = "sd"
	}
	result := map[string]any{"files": []any{}, "last_read_at": "", "last_error": "", "source": cleanSource}
	row := db.QueryRow("SELECT files_json, last_read_at, last_error FROM storage_file_cache WHERE serial=? AND source=?", serial, cleanSource)
	var filesJSON, lastReadAt, lastError string
	if err := row.Scan(&filesJSON, &lastReadAt, &lastError); err != nil {
		return result
	}
	result["files"] = jsonList(filesJSON)
	result["last_read_at"] = lastReadAt
	result["last_error"] = lastError
	return result
}

func loadFilamentColorMappings(db *sql.DB) map[string]string {
	rows, err := db.Query("SELECT rgb_code, label FROM filament_color_mappings ORDER BY rgb_code")
	if err != nil {
		return map[string]string{}
	}
	defer rows.Close()
	result := map[string]string{}
	for rows.Next() {
		var rgbCode, label string
		if err := rows.Scan(&rgbCode, &label); err != nil {
			continue
		}
		key := filamentColorKey(rgbCode)
		if key != "" {
			result[key] = strings.TrimSpace(label)
		}
	}
	return result
}

func loadHMSMessageMappings(db *sql.DB) map[string]map[string]string {
	result := map[string]map[string]string{}
	for _, source := range []struct {
		table string
		name  string
	}{
		{"hms_release_mappings", "release"},
		{"hms_message_mappings", "local"},
	} {
		rows, err := db.Query("SELECT hms_code, title, description, suggestion FROM " + source.table + " ORDER BY hms_code")
		if err != nil {
			continue
		}
		for rows.Next() {
			var code, title, description, suggestion string
			if err := rows.Scan(&code, &title, &description, &suggestion); err != nil {
				continue
			}
			key := hmsCodeKey(code)
			if key != "" && strings.TrimSpace(title) != "" {
				result[key] = map[string]string{
					"title":       strings.TrimSpace(title),
					"description": strings.TrimSpace(description),
					"suggestion":  strings.TrimSpace(suggestion),
					"source":      source.name,
				}
			}
		}
		rows.Close()
	}
	return result
}

func loadEvents(db *sql.DB, cloudUID *int64, limit int) []map[string]any {
	var rows *sql.Rows
	var err error
	if cloudUID == nil {
		rows, err = db.Query("SELECT id, serial, kind, message, created_at FROM events ORDER BY id DESC LIMIT ?", limit)
	} else {
		rows, err = db.Query(`
			SELECT events.id, events.serial, events.kind, events.message, events.created_at
			FROM events
			LEFT JOIN printer_cloud_bindings AS bindings ON bindings.serial=events.serial AND bindings.uid=?
			WHERE events.serial='system' OR bindings.serial IS NOT NULL
			ORDER BY events.id DESC
			LIMIT ?
		`, *cloudUID, limit)
	}
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	var result []map[string]any
	for rows.Next() {
		var id int64
		var serial, kind, message, createdAt string
		if err := rows.Scan(&id, &serial, &kind, &message, &createdAt); err != nil {
			continue
		}
		result = append(result, map[string]any{
			"id":         id,
			"serial":     serial,
			"kind":       kind,
			"message":    message,
			"created_at": createdAt,
		})
	}
	if result == nil {
		return []map[string]any{}
	}
	return result
}

func loadModels(db *sql.DB, queryText string, groupNames []string, tagNames []string) []map[string]any {
	where := []string{}
	args := []any{}
	groups := cleanStrings(groupNames)
	if len(groups) > 0 {
		placeholders := strings.TrimRight(strings.Repeat("?,", len(groups)), ",")
		where = append(where, "group_name IN ("+placeholders+")")
		for _, group := range groups {
			args = append(args, group)
		}
	}
	if strings.TrimSpace(queryText) != "" {
		where = append(where, "name LIKE ?")
		args = append(args, "%"+strings.TrimSpace(queryText)+"%")
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}
	collectionColumn := "NULL AS collection_id"
	if modelCollectionColumnExists(db) {
		collectionColumn = "collection_id"
	}
	rows, err := db.Query(fmt.Sprintf("SELECT id, name, group_name, tags_json, %s, cover_version_id, created_at, updated_at FROM models %s ORDER BY updated_at DESC, id DESC", collectionColumn, whereSQL), args...)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	wantedTags := lowerSet(tagNames)
	var result []map[string]any
	for rows.Next() {
		var id int64
		var name, groupName, tagsJSON, createdAt, updatedAt string
		var collectionID, coverVersionID sql.NullInt64
		if err := rows.Scan(&id, &name, &groupName, &tagsJSON, &collectionID, &coverVersionID, &createdAt, &updatedAt); err != nil {
			continue
		}
		tags := jsonStringList(tagsJSON)
		if len(wantedTags) > 0 && !hasAnyTag(tags, wantedTags) {
			continue
		}
		latestVersion := loadLatestModelVersion(db, id)
		versionCount := scalarInt(db, "SELECT COUNT(*) FROM model_versions WHERE model_id=? AND deleted_at=''", id)
		jobCount := scalarInt(db, "SELECT COUNT(*) FROM model_print_jobs WHERE model_id=?", id)
		successCount := scalarInt(db, "SELECT COALESCE(SUM(success_count), 0) FROM model_print_jobs WHERE model_id=?", id)
		failedCount := scalarInt(db, "SELECT COALESCE(SUM(failed_count), 0) FROM model_print_jobs WHERE model_id=?", id)
		model := map[string]any{
			"id":                  id,
			"name":                name,
			"group_name":          groupName,
			"tags":                tags,
			"collection_id":       nullableInt(collectionID),
			"cover_version_id":    nullableInt(coverVersionID),
			"created_at":          createdAt,
			"updated_at":          updatedAt,
			"version_count":       versionCount,
			"total_print_jobs":    jobCount,
			"total_success_count": successCount,
			"total_failed_count":  failedCount,
			"latest_version":      latestVersion,
			"cover_version":       nil,
		}
		if latestVersion != nil && coverVersionID.Valid && latestVersion["id"] == coverVersionID.Int64 {
			model["cover_version"] = latestVersion
		}
		result = append(result, model)
	}
	if result == nil {
		return []map[string]any{}
	}
	return result
}

func loadModelCollections(db *sql.DB, models []map[string]any) []map[string]any {
	rows, err := db.Query(`
		SELECT id, name, description, created_at, updated_at
		FROM model_collections
		ORDER BY updated_at DESC, id DESC
	`)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	grouped := map[int64][]map[string]any{}
	for _, model := range models {
		collectionID := int64Value(model["collection_id"])
		if collectionID > 0 && len(grouped[collectionID]) < 4 {
			grouped[collectionID] = append(grouped[collectionID], model)
		}
	}
	counts := map[int64]int{}
	for _, model := range models {
		if collectionID := int64Value(model["collection_id"]); collectionID > 0 {
			counts[collectionID]++
		}
	}
	result := []map[string]any{}
	for rows.Next() {
		var id int64
		var name, description, createdAt, updatedAt string
		if err := rows.Scan(&id, &name, &description, &createdAt, &updatedAt); err != nil {
			continue
		}
		previews := grouped[id]
		if previews == nil {
			previews = []map[string]any{}
		}
		result = append(result, map[string]any{
			"id": id, "name": name, "description": description,
			"model_count": counts[id], "preview_models": previews,
			"created_at": createdAt, "updated_at": updatedAt,
		})
	}
	return result
}

func modelCollectionColumnExists(db *sql.DB) bool {
	rows, err := db.Query("PRAGMA table_info(models)")
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue any
		if rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey) == nil && name == "collection_id" {
			return true
		}
	}
	return false
}

func loadModelCollection(db *sql.DB, collectionID int64) map[string]any {
	for _, collection := range loadModelCollections(db, loadModels(db, "", nil, nil)) {
		if int64Value(collection["id"]) == collectionID {
			return collection
		}
	}
	return nil
}

func loadLatestModelVersion(db *sql.DB, modelID int64) map[string]any {
	row := db.QueryRow(`
		SELECT id, model_id, version_no, original_filename, stored_filename, file_size, file_sha1,
		       display_name, notes, thumbnail_path, metadata_json, plate_gcode, bed_type,
		       nozzle_json, filaments_json, created_at, deleted_at
		FROM model_versions
		WHERE model_id=? AND deleted_at=''
		ORDER BY version_no DESC, id DESC
		LIMIT 1
	`, modelID)
	var id, rowModelID int64
	var versionNo int
	var originalFilename, storedFilename, fileSHA1, displayName, notes, thumbnailPath string
	var metadataJSON, plateGcode, bedType, nozzleJSON, filamentsJSON, createdAt, deletedAt string
	var fileSize int64
	if err := row.Scan(&id, &rowModelID, &versionNo, &originalFilename, &storedFilename, &fileSize, &fileSHA1, &displayName, &notes, &thumbnailPath, &metadataJSON, &plateGcode, &bedType, &nozzleJSON, &filamentsJSON, &createdAt, &deletedAt); err != nil {
		return nil
	}
	metadata := jsonObject(metadataJSON)
	return map[string]any{
		"id":                id,
		"model_id":          rowModelID,
		"version_no":        versionNo,
		"original_filename": originalFilename,
		"stored_filename":   storedFilename,
		"file_size":         fileSize,
		"file_sha1":         fileSHA1,
		"display_name":      displayName,
		"notes":             notes,
		"thumbnail_path":    thumbnailPath,
		"metadata":          metadata,
		"printer_model":     objectField(metadata, "printer_model"),
		"print_time":        objectField(metadata, "print_time"),
		"filament_usage":    objectField(metadata, "filament_usage"),
		"plate_gcode":       plateGcode,
		"bed_type":          bedType,
		"nozzle":            jsonObject(nozzleJSON),
		"filaments":         jsonList(filamentsJSON),
		"created_at":        createdAt,
		"deleted_at":        deletedAt,
	}
}

func loadModelVersionByID(db *sql.DB, versionID int64) map[string]any {
	row := db.QueryRow(`
		SELECT id, model_id, version_no, original_filename, stored_filename, file_size, file_sha1,
		       display_name, notes, thumbnail_path, metadata_json, plate_gcode, bed_type,
		       nozzle_json, filaments_json, created_at, deleted_at
		FROM model_versions
		WHERE id=?
	`, versionID)
	return scanModelVersion(row)
}

func loadModelVersions(db *sql.DB, modelID int64) []map[string]any {
	rows, err := db.Query(`
		SELECT id, model_id, version_no, original_filename, stored_filename, file_size, file_sha1,
		       display_name, notes, thumbnail_path, metadata_json, plate_gcode, bed_type,
		       nozzle_json, filaments_json, created_at, deleted_at
		FROM model_versions
		WHERE model_id=?
		ORDER BY version_no DESC, id DESC
	`, modelID)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	var versions []map[string]any
	for rows.Next() {
		version := scanModelVersion(rows)
		if version == nil || strings.TrimSpace(stringValue(version["deleted_at"])) != "" {
			continue
		}
		versions = append(versions, version)
	}
	if versions == nil {
		return []map[string]any{}
	}
	return versions
}

type scanner interface {
	Scan(dest ...any) error
}

func scanModelVersion(row scanner) map[string]any {
	var id, modelID int64
	var versionNo int
	var originalFilename, storedFilename, fileSHA1, displayName, notes, thumbnailPath string
	var metadataJSON, plateGcode, bedType, nozzleJSON, filamentsJSON, createdAt, deletedAt string
	var fileSize int64
	if err := row.Scan(&id, &modelID, &versionNo, &originalFilename, &storedFilename, &fileSize, &fileSHA1, &displayName, &notes, &thumbnailPath, &metadataJSON, &plateGcode, &bedType, &nozzleJSON, &filamentsJSON, &createdAt, &deletedAt); err != nil {
		return nil
	}
	metadata := jsonObject(metadataJSON)
	return map[string]any{
		"id":                id,
		"model_id":          modelID,
		"version_no":        versionNo,
		"original_filename": originalFilename,
		"stored_filename":   storedFilename,
		"file_size":         fileSize,
		"file_sha1":         fileSHA1,
		"display_name":      displayName,
		"notes":             notes,
		"thumbnail_path":    thumbnailPath,
		"metadata":          metadata,
		"printer_model":     objectField(metadata, "printer_model"),
		"print_time":        objectField(metadata, "print_time"),
		"filament_usage":    objectField(metadata, "filament_usage"),
		"plate_gcode":       plateGcode,
		"bed_type":          bedType,
		"nozzle":            jsonObject(nozzleJSON),
		"filaments":         jsonList(filamentsJSON),
		"created_at":        createdAt,
		"deleted_at":        deletedAt,
	}
}

func loadModelDetail(db *sql.DB, modelID int64) map[string]any {
	collectionColumn := "NULL AS collection_id"
	if modelCollectionColumnExists(db) {
		collectionColumn = "collection_id"
	}
	row := db.QueryRow("SELECT id, name, group_name, tags_json, "+collectionColumn+", cover_version_id, created_at, updated_at FROM models WHERE id=?", modelID)
	var id int64
	var name, groupName, tagsJSON, createdAt, updatedAt string
	var collectionID, coverVersionID sql.NullInt64
	if err := row.Scan(&id, &name, &groupName, &tagsJSON, &collectionID, &coverVersionID, &createdAt, &updatedAt); err != nil {
		return nil
	}
	versions := loadModelVersions(db, modelID)
	jobs := loadModelJobs(db, modelID)
	versionHistory := map[int64]map[string]any{}
	totalSuccess := 0
	totalFailed := 0
	for _, job := range jobs {
		versionID := int64Value(job["version_id"])
		bucket := versionHistory[versionID]
		if bucket == nil {
			bucket = map[string]any{"job_count": 0, "success_count": 0, "failed_count": 0, "jobs": []map[string]any{}}
			versionHistory[versionID] = bucket
		}
		success := int(int64Value(job["success_count"]))
		failed := int(int64Value(job["failed_count"]))
		bucket["job_count"] = intValue(bucket["job_count"]) + 1
		bucket["success_count"] = intValue(bucket["success_count"]) + success
		bucket["failed_count"] = intValue(bucket["failed_count"]) + failed
		bucket["jobs"] = append(bucket["jobs"].([]map[string]any), job)
		totalSuccess += success
		totalFailed += failed
	}
	for _, version := range versions {
		versionID := int64Value(version["id"])
		history := versionHistory[versionID]
		if history == nil {
			history = map[string]any{"job_count": 0, "success_count": 0, "failed_count": 0, "jobs": []map[string]any{}}
		}
		version["history"] = history
	}
	coverID := nullableInt(coverVersionID)
	if coverID == nil && len(versions) > 0 {
		coverID = versions[0]["id"]
	}
	return map[string]any{
		"id":                  id,
		"name":                name,
		"group_name":          groupName,
		"tags":                jsonStringList(tagsJSON),
		"collection_id":       nullableInt(collectionID),
		"cover_version_id":    coverID,
		"created_at":          createdAt,
		"updated_at":          updatedAt,
		"version_count":       len(versions),
		"total_print_jobs":    len(jobs),
		"total_success_count": totalSuccess,
		"total_failed_count":  totalFailed,
		"versions":            versions,
		"print_history": map[string]any{
			"jobs":          jobs,
			"total_jobs":    len(jobs),
			"success_count": totalSuccess,
			"failed_count":  totalFailed,
		},
	}
}

func loadModelJobs(db *sql.DB, modelID int64) []map[string]any {
	rows, err := db.Query(`
		SELECT id, model_id, version_id, status, total_count, success_count, failed_count, created_at, completed_at, request_json
		FROM model_print_jobs
		WHERE model_id=?
		ORDER BY id DESC
	`, modelID)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	var jobs []map[string]any
	for rows.Next() {
		var id, rowModelID, versionID int64
		var status, createdAt, completedAt, requestJSON string
		var totalCount, successCount, failedCount int
		if err := rows.Scan(&id, &rowModelID, &versionID, &status, &totalCount, &successCount, &failedCount, &createdAt, &completedAt, &requestJSON); err != nil {
			continue
		}
		job := map[string]any{
			"id":            id,
			"model_id":      rowModelID,
			"version_id":    versionID,
			"status":        status,
			"total_count":   totalCount,
			"success_count": successCount,
			"failed_count":  failedCount,
			"created_at":    createdAt,
			"completed_at":  completedAt,
			"request":       jsonObject(requestJSON),
			"items":         loadModelJobItems(db, id),
		}
		jobs = append(jobs, job)
	}
	if jobs == nil {
		return []map[string]any{}
	}
	return jobs
}

func loadModelJobItems(db *sql.DB, jobID int64) []map[string]any {
	rows, err := db.Query(`
		SELECT id, job_id, serial, printer_name, status, ams_mapping_json, error, result_json,
		       print_file, display_name, started_at, completed_at
		FROM model_print_job_items
		WHERE job_id=?
		ORDER BY id DESC
	`, jobID)
	if err != nil {
		return []map[string]any{}
	}
	defer rows.Close()
	var items []map[string]any
	for rows.Next() {
		var id, rowJobID int64
		var serial, printerName, status, mappingJSON, errorText, resultJSON, printFile, displayName, startedAt, completedAt string
		if err := rows.Scan(&id, &rowJobID, &serial, &printerName, &status, &mappingJSON, &errorText, &resultJSON, &printFile, &displayName, &startedAt, &completedAt); err != nil {
			continue
		}
		items = append(items, map[string]any{
			"id":           id,
			"job_id":       rowJobID,
			"serial":       serial,
			"printer_name": printerName,
			"status":       status,
			"ams_mapping":  jsonList(mappingJSON),
			"print_file":   printFile,
			"display_name": displayName,
			"error":        errorText,
			"result":       jsonObject(resultJSON),
			"started_at":   startedAt,
			"completed_at": completedAt,
		})
	}
	if items == nil {
		return []map[string]any{}
	}
	return items
}

func loadModelFilterOptions(db *sql.DB) map[string][]map[string]any {
	result := map[string][]map[string]any{"groups": {}, "tags": {}}
	groupRows, err := db.Query("SELECT group_name AS name, COUNT(*) AS count FROM models WHERE group_name != '' GROUP BY group_name ORDER BY group_name")
	if err == nil {
		defer groupRows.Close()
		for groupRows.Next() {
			var name string
			var count int
			if err := groupRows.Scan(&name, &count); err == nil {
				result["groups"] = append(result["groups"], map[string]any{"name": name, "count": count})
			}
		}
	}
	tagCounts := map[string]int{}
	tagRows, err := db.Query("SELECT tags_json FROM models")
	if err == nil {
		defer tagRows.Close()
		for tagRows.Next() {
			var tagsJSON string
			if err := tagRows.Scan(&tagsJSON); err != nil {
				continue
			}
			for _, tag := range jsonStringList(tagsJSON) {
				tagCounts[tag]++
			}
		}
	}
	for _, tag := range sortedKeys(tagCounts) {
		result["tags"] = append(result["tags"], map[string]any{"name": tag, "count": tagCounts[tag]})
	}
	return result
}

func emptyModelsPayload() map[string]any {
	return map[string]any{"models": []map[string]any{}, "groups": []map[string]any{}, "tags": []map[string]any{}}
}

func jsonList(value string) []any {
	var result []any
	if err := json.Unmarshal([]byte(value), &result); err != nil || result == nil {
		return []any{}
	}
	return result
}

func jsonObject(value string) map[string]any {
	var result map[string]any
	if err := json.Unmarshal([]byte(value), &result); err != nil || result == nil {
		return map[string]any{}
	}
	return result
}

func mapListFromJSON(value string) []map[string]any {
	var raw []map[string]any
	if err := json.Unmarshal([]byte(value), &raw); err != nil || raw == nil {
		return []map[string]any{}
	}
	return raw
}

func storageCacheSource(source string) string {
	if strings.EqualFold(strings.TrimSpace(source), "sd") {
		return "sd"
	}
	return "cache"
}

func normalizeStorageCachePath(value string) string {
	clean := filepath.ToSlash(filepath.Clean(strings.TrimSpace(strings.TrimLeft(value, "/"))))
	if clean == "." || strings.HasPrefix(clean, "../") || clean == ".." {
		return ""
	}
	return clean
}

func jsonText(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(data)
}

func jsonStringList(value string) []string {
	var result []string
	if err := json.Unmarshal([]byte(value), &result); err != nil || result == nil {
		return []string{}
	}
	clean := make([]string, 0, len(result))
	for _, item := range result {
		if strings.TrimSpace(item) != "" {
			clean = append(clean, item)
		}
	}
	return clean
}

func cleanTags(tags []string) []string {
	result := []string{}
	seen := map[string]bool{}
	for _, tag := range tags {
		clean := strings.TrimSpace(tag)
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		result = append(result, clean)
	}
	return result
}

func valueOrDefault(value string, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func nullableFloat(value sql.NullFloat64) any {
	if !value.Valid {
		return nil
	}
	return value.Float64
}

func nullableInt(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}

func int64Value(value any) int64 {
	switch item := value.(type) {
	case int64:
		return item
	case int:
		return int64(item)
	case int32:
		return int64(item)
	case float64:
		return int64(item)
	default:
		return 0
	}
}

func intValue(value any) int {
	return int(int64Value(value))
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func objectFromAny(value any) map[string]any {
	if item, ok := value.(map[string]any); ok {
		return item
	}
	return map[string]any{}
}

func listFromAny(value any) []any {
	if item, ok := value.([]any); ok {
		return item
	}
	if item, ok := value.([]string); ok {
		result := make([]any, 0, len(item))
		for _, value := range item {
			result = append(result, value)
		}
		return result
	}
	if item, ok := value.([]int); ok {
		result := make([]any, 0, len(item))
		for _, value := range item {
			result = append(result, value)
		}
		return result
	}
	return []any{}
}

func scalarInt(db *sql.DB, query string, args ...any) int {
	var value sql.NullInt64
	if err := db.QueryRow(query, args...).Scan(&value); err != nil || !value.Valid {
		return 0
	}
	return int(value.Int64)
}

func objectField(value map[string]any, key string) map[string]any {
	if item, ok := value[key].(map[string]any); ok {
		return item
	}
	return map[string]any{}
}

func cleanStrings(values []string) []string {
	var result []string
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			result = append(result, strings.TrimSpace(value))
		}
	}
	return result
}

func lowerSet(values []string) map[string]bool {
	result := map[string]bool{}
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			result[strings.ToLower(strings.TrimSpace(value))] = true
		}
	}
	return result
}

func hasAnyTag(tags []string, wanted map[string]bool) bool {
	for _, tag := range tags {
		if wanted[strings.ToLower(tag)] {
			return true
		}
	}
	return false
}

func addEvent(db *sql.DB, serial string, kind string, message string, payload map[string]any) {
	_, _ = db.Exec(
		"INSERT INTO events (serial, kind, message, payload_json, created_at) VALUES (?, ?, ?, ?, ?)",
		serial,
		kind,
		message,
		jsonText(payload),
		utcNow(),
	)
}

func addEventTx(tx *sql.Tx, serial string, kind string, message string, payload map[string]any, createdAt string) {
	_, _ = tx.Exec("INSERT INTO events (serial, kind, message, payload_json, created_at) VALUES (?, ?, ?, ?, ?)", serial, kind, message, jsonText(payload), createdAt)
}

func mergeStatusObjects(current map[string]any, incoming map[string]any) map[string]any {
	result := map[string]any{}
	for key, value := range current {
		result[key] = value
	}
	for key, value := range incoming {
		if section, ok := value.(map[string]any); ok {
			if existing, exists := result[key].(map[string]any); exists {
				merged := map[string]any{}
				for childKey, childValue := range existing {
					merged[childKey] = childValue
				}
				for childKey, childValue := range section {
					merged[childKey] = childValue
				}
				result[key] = merged
				continue
			}
		}
		result[key] = value
	}
	return result
}

func optionalStorageFloat(value any) any {
	switch item := value.(type) {
	case float64:
		return item
	case int:
		return float64(item)
	case int64:
		return float64(item)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(item), 64)
		if err == nil {
			return parsed
		}
	}
	return nil
}

func firstStorageString(values ...any) string {
	for _, value := range values {
		if text := strings.TrimSpace(stringValue(value)); text != "" {
			return text
		}
	}
	return ""
}

func utcNow() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func truncateText(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func sortedKeys(values map[string]int) []string {
	result := make([]string, 0, len(values))
	for key := range values {
		result = append(result, key)
	}
	for i := 0; i < len(result); i++ {
		for j := i + 1; j < len(result); j++ {
			if result[j] < result[i] {
				result[i], result[j] = result[j], result[i]
			}
		}
	}
	return result
}

func sortedStringKeys(values map[string]string) []string {
	result := make([]string, 0, len(values))
	for key := range values {
		result = append(result, key)
	}
	for i := 0; i < len(result); i++ {
		for j := i + 1; j < len(result); j++ {
			if result[j] < result[i] {
				result[i], result[j] = result[j], result[i]
			}
		}
	}
	return result
}

func sortedNestedStringKeys(values map[string]map[string]string) []string {
	result := make([]string, 0, len(values))
	for key := range values {
		result = append(result, key)
	}
	for i := 0; i < len(result); i++ {
		for j := i + 1; j < len(result); j++ {
			if result[j] < result[i] {
				result[i], result[j] = result[j], result[i]
			}
		}
	}
	return result
}

func connectionLabel(source string, localMQTT bool) string {
	if strings.TrimSpace(source) != "" {
		return source
	}
	if localMQTT {
		return "本地 MQTT"
	}
	return "待同步"
}
