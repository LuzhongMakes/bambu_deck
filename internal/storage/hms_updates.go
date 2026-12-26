package storage

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"bambu-deck-go/internal/hms"
)

type HMSUpdateState struct {
	RequestedVersion string `json:"requested_version"`
	AppliedVersion   string `json:"applied_version"`
	RequestedAt      string `json:"requested_at"`
	AppliedAt        string `json:"applied_at"`
	ManifestSHA256   string `json:"manifest_sha256"`
	LastError        string `json:"last_error"`
}

type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func (s Store) HMSUpdateState() (HMSUpdateState, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return HMSUpdateState{}, err
	}
	defer db.Close()
	return loadHMSUpdateState(db), nil
}

func loadHMSUpdateState(q rowQuerier) HMSUpdateState {
	var state HMSUpdateState
	_ = q.QueryRow(`SELECT requested_version, applied_version, requested_at, applied_at, manifest_sha256, last_error
		FROM hms_update_state WHERE id=1`).Scan(
		&state.RequestedVersion, &state.AppliedVersion, &state.RequestedAt, &state.AppliedAt,
		&state.ManifestSHA256, &state.LastError,
	)
	return state
}

func (s Store) ImportBundledHMSMappings(version, digest string, entries map[string]hms.Entry) (bool, error) {
	version = strings.TrimSpace(version)
	if !hms.ValidVersion(version) {
		return false, fmt.Errorf("HMS 中文说明清单版本无效: %q", version)
	}
	db, err := s.openReadWrite()
	if err != nil {
		return false, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	state := loadHMSUpdateState(tx)
	if state.AppliedVersion != "" && hms.CompareVersion(state.AppliedVersion, version) >= 0 {
		return false, nil
	}
	now := utcNow()
	if err := replaceReleaseHMSMappings(tx, version, entries, now); err != nil {
		return false, err
	}
	if _, err := tx.Exec(`
		INSERT INTO hms_update_state (
			id, requested_version, applied_version, requested_at, applied_at, manifest_sha256, last_error
		) VALUES (1, ?, ?, ?, ?, ?, '')
		ON CONFLICT(id) DO UPDATE SET
			requested_version=excluded.requested_version,
			requested_at=excluded.requested_at,
			applied_version=excluded.applied_version,
			applied_at=excluded.applied_at,
			manifest_sha256=excluded.manifest_sha256,
			last_error=''
	`, state.RequestedVersion, version, state.RequestedAt, now, strings.TrimSpace(digest)); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (s Store) ApplyHMSReleaseMappings(version, digest string, entries map[string]hms.Entry) error {
	version = strings.TrimSpace(version)
	if !hms.ValidVersion(version) {
		return fmt.Errorf("HMS 中文说明清单版本无效: %q", version)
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
	now := utcNow()
	if err := replaceReleaseHMSMappings(tx, version, entries, now); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO hms_update_state (
			id, requested_version, applied_version, requested_at, applied_at, manifest_sha256, last_error
		) VALUES (1, ?, ?, ?, ?, ?, '')
		ON CONFLICT(id) DO UPDATE SET
			requested_version=excluded.requested_version,
			applied_version=excluded.applied_version,
			requested_at=excluded.requested_at,
			applied_at=excluded.applied_at,
			manifest_sha256=excluded.manifest_sha256,
			last_error=''
	`, version, version, now, now, strings.TrimSpace(digest)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return nil
}

func (s Store) RecordHMSUpdateCheck(version string, errText string) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	cleanErr := []rune(strings.TrimSpace(errText))
	if len(cleanErr) > 500 {
		cleanErr = append(cleanErr[:500], '…')
	}
	now := utcNow()
	_, err = db.Exec(`
		INSERT INTO hms_update_state (
			id, requested_version, applied_version, requested_at, applied_at, manifest_sha256, last_error
		) VALUES (1, ?, '', ?, '', '', ?)
		ON CONFLICT(id) DO UPDATE SET
			requested_version=CASE WHEN excluded.requested_version != '' THEN excluded.requested_version ELSE hms_update_state.requested_version END,
			requested_at=excluded.requested_at,
			last_error=excluded.last_error
	`, strings.TrimSpace(version), now, string(cleanErr))
	return err
}

func replaceReleaseHMSMappings(tx *sql.Tx, version string, entries map[string]hms.Entry, now string) error {
	if _, err := tx.Exec("DELETE FROM hms_release_mappings"); err != nil {
		return err
	}
	cleanEntries := make(map[string]hms.Entry, len(entries))
	for code, entry := range entries {
		cleanCode := hms.NormalizeCode(code)
		if cleanCode == "" || strings.TrimSpace(entry.Title) == "" {
			continue
		}
		cleanEntries[cleanCode] = hms.Entry{
			Title:       strings.TrimSpace(entry.Title),
			Description: strings.TrimSpace(entry.Description),
			Suggestion:  strings.TrimSpace(entry.Suggestion),
		}
	}
	codes := make([]string, 0, len(cleanEntries))
	for code := range cleanEntries {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		entry := cleanEntries[code]
		if _, err := tx.Exec(`
			INSERT INTO hms_release_mappings (hms_code, title, description, suggestion, version, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
		`, code, entry.Title, entry.Description, entry.Suggestion, version, now); err != nil {
			return err
		}
	}
	return nil
}
