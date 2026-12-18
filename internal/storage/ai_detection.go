package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
)

const DefaultAIImageStorageMaxBytes int64 = 2 << 30

type AIDetectionSettings struct {
	VisionProvider       string  `json:"vision_provider"`
	QwenModel            string  `json:"qwen_model"`
	QwenAPIKey           string  `json:"-"`
	Enabled              bool    `json:"enabled"`
	XiaomiAPIKey         string  `json:"xiaomi_api_key,omitempty"`
	XiaomiModel          string  `json:"xiaomi_model"`
	FeishuWebhookURL     string  `json:"feishu_webhook_url,omitempty"`
	CheckIntervalSeconds int     `json:"check_interval_seconds"`
	ConfidenceThreshold  float64 `json:"confidence_threshold"`
	NotifySuspect        bool    `json:"notify_suspect"`
	AlertCooldownSeconds int     `json:"alert_cooldown_seconds"`
	ImageStorageMaxBytes int64   `json:"image_storage_max_bytes"`
	UpdatedAt            string  `json:"updated_at"`
}

type AIDetectionLog struct {
	ID                          int64   `json:"id"`
	Serial                      string  `json:"serial"`
	PrinterName                 string  `json:"printer_name"`
	Job                         string  `json:"job"`
	JobSignature                string  `json:"job_signature"`
	CheckedAt                   string  `json:"checked_at"`
	Status                      string  `json:"status"`
	Confidence                  float64 `json:"confidence"`
	Description                 string  `json:"description"`
	Reason                      string  `json:"reason"`
	Raw                         string  `json:"raw"`
	FrameSource                 string  `json:"frame_source"`
	OK                          bool    `json:"ok"`
	Error                       string  `json:"error"`
	Alerted                     bool    `json:"alerted"`
	Attempts                    int     `json:"attempts"`
	CreatedAt                   string  `json:"created_at"`
	FrameImagePath              string  `json:"-"`
	FrameImageMIME              string  `json:"-"`
	FrameImageBytes             int64   `json:"-"`
	FrameCapturedAt             string  `json:"frame_captured_at"`
	FrameImageURL               string  `json:"frame_image_url"`
	FrameImageAvailable         bool    `json:"frame_image_available"`
	ReferenceImagePath          string  `json:"-"`
	ReferenceImageMIME          string  `json:"-"`
	ReferenceImageBytes         int64   `json:"-"`
	ReferenceImageURL           string  `json:"reference_image_url"`
	ReferenceImageAvailable     bool    `json:"reference_image_available"`
	ReferenceImageSource        string  `json:"reference_image_source"`
	ReferenceImageSkippedReason string  `json:"reference_image_skipped_reason"`
	ImageStorageError           string  `json:"image_storage_error,omitempty"`
	StoredImageBytes            int64   `json:"stored_image_bytes"`
}

type AIDetectionState struct {
	Serial          string  `json:"serial"`
	JobSignature    string  `json:"job_signature"`
	LastCheckedAt   string  `json:"last_checked_at"`
	LastStatus      string  `json:"last_status"`
	LastConfidence  float64 `json:"last_confidence"`
	LastDescription string  `json:"last_description"`
	LastReason      string  `json:"last_reason"`
	LastAlertedAt   string  `json:"last_alerted_at"`
	LastError       string  `json:"last_error"`
	FrameSource     string  `json:"frame_source"`
	UpdatedAt       string  `json:"updated_at"`
}

func DefaultAIDetectionSettings() AIDetectionSettings {
	return AIDetectionSettings{VisionProvider: "xiaomi", QwenModel: "qwen3-vl-flash", XiaomiModel: "mimo-v2.5", CheckIntervalSeconds: 120, ConfidenceThreshold: 0.8, AlertCooldownSeconds: 1800, ImageStorageMaxBytes: DefaultAIImageStorageMaxBytes}
}

func NormalizeAIDetectionSettings(value AIDetectionSettings) AIDetectionSettings {
	if value.VisionProvider == "" {
		value.VisionProvider = "xiaomi"
	}
	value.QwenAPIKey = strings.TrimSpace(value.QwenAPIKey)
	if value.QwenModel == "" {
		value.QwenModel = "qwen3-vl-flash"
	}
	value.XiaomiAPIKey = strings.TrimSpace(value.XiaomiAPIKey)
	value.XiaomiModel = strings.TrimSpace(value.XiaomiModel)
	if value.XiaomiModel == "" {
		value.XiaomiModel = "mimo-v2.5"
	}
	if len(value.XiaomiModel) > 80 {
		value.XiaomiModel = value.XiaomiModel[:80]
	}
	value.FeishuWebhookURL = strings.TrimSpace(value.FeishuWebhookURL)
	if value.CheckIntervalSeconds < 30 {
		value.CheckIntervalSeconds = 30
	}
	if value.CheckIntervalSeconds > 3600 {
		value.CheckIntervalSeconds = 3600
	}
	if math.IsNaN(value.ConfidenceThreshold) || value.ConfidenceThreshold < 0.5 {
		value.ConfidenceThreshold = 0.5
	}
	if value.ConfidenceThreshold > 1 {
		value.ConfidenceThreshold = 1
	}
	if value.AlertCooldownSeconds < 300 {
		value.AlertCooldownSeconds = 300
	}
	if value.AlertCooldownSeconds > 86400 {
		value.AlertCooldownSeconds = 86400
	}
	if value.ImageStorageMaxBytes <= 0 {
		value.ImageStorageMaxBytes = DefaultAIImageStorageMaxBytes
	}
	return value
}

func (s Store) AIDetectionSettings() (AIDetectionSettings, error) {
	result := DefaultAIDetectionSettings()
	db, err := s.openReadOnly()
	if err != nil {
		return result, err
	}
	defer db.Close()
	var enabled, notifySuspect int
	err = db.QueryRow(`
		SELECT enabled, vision_provider, qwen_model, qwen_api_key, xiaomi_api_key, xiaomi_model, feishu_webhook_url,
		       check_interval_seconds, confidence_threshold, notify_suspect,
	       alert_cooldown_seconds, image_storage_max_bytes, updated_at
		FROM ai_detection_settings WHERE id=1
	`).Scan(&enabled, &result.VisionProvider, &result.QwenModel, &result.QwenAPIKey, &result.XiaomiAPIKey, &result.XiaomiModel, &result.FeishuWebhookURL,
		&result.CheckIntervalSeconds, &result.ConfidenceThreshold, &notifySuspect,
		&result.AlertCooldownSeconds, &result.ImageStorageMaxBytes, &result.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.Enabled = enabled != 0
	result.NotifySuspect = notifySuspect != 0
	return NormalizeAIDetectionSettings(result), nil
}

func (s Store) SaveAIDetectionSettings(value AIDetectionSettings) (AIDetectionSettings, error) {
	value = NormalizeAIDetectionSettings(value)
	value.UpdatedAt = utcNow()
	db, err := s.openReadWrite()
	if err != nil {
		return value, err
	}
	defer db.Close()
	_, err = db.Exec(`
		INSERT INTO ai_detection_settings (
			id, enabled, vision_provider, qwen_model, qwen_api_key, xiaomi_api_key, xiaomi_model, feishu_webhook_url,
			check_interval_seconds, confidence_threshold, notify_suspect,
			alert_cooldown_seconds, image_storage_max_bytes, updated_at
		) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			vision_provider=excluded.vision_provider, qwen_model=excluded.qwen_model, qwen_api_key=excluded.qwen_api_key,
 enabled=excluded.enabled, xiaomi_api_key=excluded.xiaomi_api_key,
			xiaomi_model=excluded.xiaomi_model, feishu_webhook_url=excluded.feishu_webhook_url,
			check_interval_seconds=excluded.check_interval_seconds,
			confidence_threshold=excluded.confidence_threshold, notify_suspect=excluded.notify_suspect,
			alert_cooldown_seconds=excluded.alert_cooldown_seconds,
			image_storage_max_bytes=excluded.image_storage_max_bytes, updated_at=excluded.updated_at
	`, boolInt(value.Enabled), value.VisionProvider, value.QwenModel, value.QwenAPIKey, value.XiaomiAPIKey, value.XiaomiModel, value.FeishuWebhookURL,
		value.CheckIntervalSeconds, value.ConfidenceThreshold, boolInt(value.NotifySuspect),
		value.AlertCooldownSeconds, value.ImageStorageMaxBytes, value.UpdatedAt)
	return value, err
}

func (s Store) AIDetectionState(serial string) (AIDetectionState, error) {
	var result AIDetectionState
	cleanSerial := strings.ToUpper(strings.TrimSpace(serial))
	db, err := s.openReadOnly()
	if err != nil {
		return result, err
	}
	defer db.Close()
	err = db.QueryRow(`
		SELECT serial, job_signature, last_checked_at, last_status, last_confidence,
		       last_description, last_reason, last_alerted_at, last_error, frame_source, updated_at
		FROM ai_detection_states WHERE serial=?
	`, cleanSerial).Scan(&result.Serial, &result.JobSignature, &result.LastCheckedAt, &result.LastStatus,
		&result.LastConfidence, &result.LastDescription, &result.LastReason,
		&result.LastAlertedAt, &result.LastError, &result.FrameSource, &result.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return AIDetectionState{Serial: cleanSerial, LastStatus: "unknown"}, nil
	}
	return result, err
}

func (s Store) SaveAIDetectionState(value AIDetectionState) (AIDetectionState, error) {
	value.Serial = strings.ToUpper(strings.TrimSpace(value.Serial))
	if value.Serial == "" {
		return value, fmt.Errorf("打印机序列号不能为空")
	}
	if value.LastStatus == "" {
		value.LastStatus = "unknown"
	}
	value.UpdatedAt = utcNow()
	db, err := s.openReadWrite()
	if err != nil {
		return value, err
	}
	defer db.Close()
	_, err = db.Exec(`
		INSERT INTO ai_detection_states (
			serial, job_signature, last_checked_at, last_status, last_confidence,
			last_description, last_reason, last_alerted_at, last_error, frame_source, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(serial) DO UPDATE SET
			job_signature=excluded.job_signature, last_checked_at=excluded.last_checked_at,
			last_status=excluded.last_status, last_confidence=excluded.last_confidence,
			last_description=excluded.last_description, last_reason=excluded.last_reason,
			last_alerted_at=excluded.last_alerted_at, last_error=excluded.last_error,
			frame_source=excluded.frame_source, updated_at=excluded.updated_at
	`, value.Serial, value.JobSignature, value.LastCheckedAt, value.LastStatus,
		value.LastConfidence, value.LastDescription, value.LastReason, value.LastAlertedAt,
		value.LastError, value.FrameSource, value.UpdatedAt)
	return value, err
}

func (s Store) ListAIDetectionStates() ([]AIDetectionState, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`
		SELECT serial, job_signature, last_checked_at, last_status, last_confidence,
		       last_description, last_reason, last_alerted_at, last_error, frame_source, updated_at
		FROM ai_detection_states ORDER BY updated_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []AIDetectionState{}
	for rows.Next() {
		var item AIDetectionState
		if err := rows.Scan(&item.Serial, &item.JobSignature, &item.LastCheckedAt, &item.LastStatus,
			&item.LastConfidence, &item.LastDescription, &item.LastReason,
			&item.LastAlertedAt, &item.LastError, &item.FrameSource, &item.UpdatedAt); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s Store) CloudCredentialsForPrinter(serial string) (CloudCredentials, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return CloudCredentials{}, err
	}
	defer db.Close()
	var result CloudCredentials
	err = db.QueryRow(`
		SELECT accounts.uid, accounts.username, accounts.access_token
		FROM cloud_accounts AS accounts
		JOIN printer_cloud_bindings AS bindings ON bindings.uid=accounts.uid
		WHERE UPPER(bindings.serial)=? AND accounts.access_token!=''
		ORDER BY accounts.active DESC, bindings.bound_at DESC LIMIT 1
	`, strings.ToUpper(strings.TrimSpace(serial))).Scan(&result.UID, &result.Username, &result.AccessToken)
	return result, err
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (s Store) SaveAIDetectionLog(value AIDetectionLog) error {
	_, err := s.SaveAIDetectionLogWithImages(value, DefaultAIImageStorageMaxBytes)
	return err
}

func (s Store) SaveAIDetectionLogWithImages(value AIDetectionLog, maxBytes int64) ([]string, error) {
	value.Serial = strings.ToUpper(strings.TrimSpace(value.Serial))
	if value.Serial == "" {
		return nil, fmt.Errorf("打印机序列号不能为空")
	}
	if maxBytes <= 0 {
		maxBytes = DefaultAIImageStorageMaxBytes
	}
	if value.Status == "" {
		value.Status = "unknown"
	}
	if value.CreatedAt == "" {
		value.CreatedAt = utcNow()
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
	_, err = tx.Exec(`INSERT INTO ai_detection_logs
		(serial, printer_name, job, job_signature, checked_at, status, confidence, description, reason, raw,
		 frame_source, ok, error, alerted, attempts, created_at, frame_image_path, frame_image_mime, frame_image_bytes,
		 frame_captured_at, reference_image_path, reference_image_mime, reference_image_bytes,
		 reference_image_source, reference_image_skipped_reason, image_storage_error)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		value.Serial, value.PrinterName, value.Job, value.JobSignature, value.CheckedAt, value.Status,
		value.Confidence, value.Description, value.Reason, value.Raw, value.FrameSource, boolInt(value.OK),
		value.Error, boolInt(value.Alerted), value.Attempts, value.CreatedAt, value.FrameImagePath, value.FrameImageMIME,
		value.FrameImageBytes, value.FrameCapturedAt, value.ReferenceImagePath, value.ReferenceImageMIME,
		value.ReferenceImageBytes, value.ReferenceImageSource, value.ReferenceImageSkippedReason, value.ImageStorageError)
	if err != nil {
		return nil, err
	}
	var currentID int64
	if err = tx.QueryRow("SELECT last_insert_rowid()").Scan(&currentID); err != nil {
		return nil, err
	}
	removed := []string{}
	rows, err := tx.Query(`SELECT id, job_signature, frame_image_path, reference_image_path
		FROM ai_detection_logs WHERE serial=? ORDER BY id DESC`, value.Serial)
	if err != nil {
		return nil, err
	}
	type oldLog struct {
		id                          int64
		signature, frame, reference string
	}
	var logs []oldLog
	groups := map[string]int{}
	for rows.Next() {
		var item oldLog
		if err = rows.Scan(&item.id, &item.signature, &item.frame, &item.reference); err != nil {
			rows.Close()
			return nil, err
		}
		group := item.signature
		if group == "" {
			group = fmt.Sprintf("log:%d", item.id)
		}
		if groups[group] == 0 {
			groups[group] = len(groups) + 1
		}
		if groups[group] > 3 {
			logs = append(logs, item)
		}
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, item := range logs {
		if item.frame != "" {
			removed = append(removed, item.frame)
		}
		if item.reference != "" {
			removed = append(removed, item.reference)
		}
		if _, err = tx.Exec("DELETE FROM ai_detection_logs WHERE id=?", item.id); err != nil {
			return nil, err
		}
	}
	var used int64
	if err = tx.QueryRow("SELECT COALESCE(SUM(frame_image_bytes + reference_image_bytes),0) FROM ai_detection_logs").Scan(&used); err != nil {
		return nil, err
	}
	if used > maxBytes {
		rows, err = tx.Query(`SELECT id, serial, job_signature, frame_image_path, reference_image_path,
			frame_image_bytes + reference_image_bytes FROM ai_detection_logs ORDER BY id ASC`)
		if err != nil {
			return nil, err
		}
		type imageLog struct {
			id                                  int64
			serial, signature, frame, reference string
			bytes                               int64
		}
		var candidates []imageLog
		for rows.Next() {
			var item imageLog
			if err = rows.Scan(&item.id, &item.serial, &item.signature, &item.frame, &item.reference, &item.bytes); err != nil {
				rows.Close()
				return nil, err
			}
			candidates = append(candidates, item)
		}
		if err = rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		removedGroups := map[string]bool{}
		protectedGroup := value.Serial + "|" + value.JobSignature
		for _, item := range candidates {
			if used <= maxBytes {
				break
			}
			group := item.serial + "|" + item.signature
			if item.signature == "" {
				group = fmt.Sprintf("%s|log:%d", item.serial, item.id)
			}
			if removedGroups[group] || item.id == currentID || group == protectedGroup {
				continue
			}
			removedGroups[group] = true
			if item.signature == "" {
				if item.frame != "" {
					removed = append(removed, item.frame)
				}
				if item.reference != "" {
					removed = append(removed, item.reference)
				}
				used -= item.bytes
				if _, err = tx.Exec("DELETE FROM ai_detection_logs WHERE id=?", item.id); err != nil {
					return nil, err
				}
				continue
			}
			members, queryErr := tx.Query(`SELECT frame_image_path, reference_image_path,
				frame_image_bytes + reference_image_bytes FROM ai_detection_logs WHERE serial=? AND job_signature=?`, item.serial, item.signature)
			if queryErr != nil {
				return nil, queryErr
			}
			for members.Next() {
				var frame, ref string
				var size int64
				if err = members.Scan(&frame, &ref, &size); err != nil {
					members.Close()
					return nil, err
				}
				if frame != "" {
					removed = append(removed, frame)
				}
				if ref != "" {
					removed = append(removed, ref)
				}
				used -= size
			}
			if err = members.Err(); err != nil {
				members.Close()
				return nil, err
			}
			members.Close()
			var deleteErr error
			if item.signature == "" {
				_, deleteErr = tx.Exec("DELETE FROM ai_detection_logs WHERE id=?", item.id)
			} else {
				_, deleteErr = tx.Exec("DELETE FROM ai_detection_logs WHERE serial=? AND job_signature=?", item.serial, item.signature)
			}
			if deleteErr != nil {
				return nil, deleteErr
			}
		}
		if used > maxBytes {
			var frame, ref string
			_ = tx.QueryRow("SELECT frame_image_path, reference_image_path FROM ai_detection_logs WHERE id=?", currentID).Scan(&frame, &ref)
			if frame != "" {
				removed = append(removed, frame)
			}
			if ref != "" {
				removed = append(removed, ref)
			}
			_, err = tx.Exec(`UPDATE ai_detection_logs SET frame_image_path='', frame_image_mime='', frame_image_bytes=0,
				reference_image_path='', reference_image_mime='', reference_image_bytes=0,
				image_storage_error='图片超过配置的存储空间上限，未保留本次图片' WHERE id=?`, currentID)
			if err != nil {
				return nil, err
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return uniqueStrings(removed), nil
}

func (s Store) ListAIDetectionLogs(serial string, limit int) ([]AIDetectionLog, error) {
	_ = limit // The endpoint returns all rows from the three newest task groups.
	cleanSerial := strings.ToUpper(strings.TrimSpace(serial))
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	query := `WITH task_groups AS (
		SELECT serial, CASE WHEN job_signature='' THEN 'log:' || id ELSE job_signature END AS task_key, MAX(id) AS latest_id
		FROM ai_detection_logs GROUP BY serial, task_key
	), ranked_groups AS (
		SELECT serial, task_key, ROW_NUMBER() OVER (PARTITION BY serial ORDER BY latest_id DESC) AS task_rank FROM task_groups
	)
	SELECT l.id, l.serial, l.printer_name, l.job, l.job_signature, l.checked_at, l.status, l.confidence,
		l.description, l.reason, l.raw, l.frame_source, l.ok, l.error, l.alerted, l.attempts, l.created_at,
		l.frame_image_path, l.frame_image_mime, l.frame_image_bytes, l.frame_captured_at,
		l.reference_image_path, l.reference_image_mime, l.reference_image_bytes, l.reference_image_source,
		l.reference_image_skipped_reason, l.image_storage_error
		FROM ai_detection_logs l JOIN ranked_groups g ON g.serial=l.serial AND g.task_key=CASE WHEN l.job_signature='' THEN 'log:' || l.id ELSE l.job_signature END
		WHERE g.task_rank<=3`
	args := []any{}
	if cleanSerial != "" {
		query += ` AND UPPER(l.serial)=?`
		args = append(args, cleanSerial)
	}
	query += ` ORDER BY l.id DESC`
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []AIDetectionLog{}
	for rows.Next() {
		var item AIDetectionLog
		var ok, alerted int
		if err := rows.Scan(&item.ID, &item.Serial, &item.PrinterName, &item.Job, &item.JobSignature,
			&item.CheckedAt, &item.Status, &item.Confidence, &item.Description, &item.Reason, &item.Raw,
			&item.FrameSource, &ok, &item.Error, &alerted, &item.Attempts, &item.CreatedAt,
			&item.FrameImagePath, &item.FrameImageMIME, &item.FrameImageBytes, &item.FrameCapturedAt,
			&item.ReferenceImagePath, &item.ReferenceImageMIME, &item.ReferenceImageBytes, &item.ReferenceImageSource,
			&item.ReferenceImageSkippedReason, &item.ImageStorageError); err != nil {
			return nil, err
		}
		item.OK, item.Alerted = ok != 0, alerted != 0
		item.FrameImageAvailable = item.FrameImagePath != ""
		item.ReferenceImageAvailable = item.ReferenceImagePath != ""
		item.StoredImageBytes = item.FrameImageBytes + item.ReferenceImageBytes
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s Store) AIDetectionLogImage(id int64, role string) (struct{ Path, MIME string }, error) {
	var result struct{ Path, MIME string }
	if role != "frame" && role != "reference" {
		return result, fmt.Errorf("invalid image role")
	}
	db, err := s.openReadOnly()
	if err != nil {
		return result, err
	}
	defer db.Close()
	columns := map[string]string{"frame": "frame_image_path, frame_image_mime", "reference": "reference_image_path, reference_image_mime"}
	parts := strings.Split(columns[role], ", ")
	err = db.QueryRow("SELECT "+parts[0]+", "+parts[1]+" FROM ai_detection_logs WHERE id=?", id).Scan(&result.Path, &result.MIME)
	if err == nil && result.Path == "" {
		err = sql.ErrNoRows
	}
	return result, err
}

func (s Store) AIDetectionStoredImageBytes() (int64, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var total int64
	err = db.QueryRow("SELECT COALESCE(SUM(frame_image_bytes + reference_image_bytes),0) FROM ai_detection_logs").Scan(&total)
	return total, err
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}
