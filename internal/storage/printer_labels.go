package storage

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
)

// Label codes identify a physical sticker, never an authenticated user.
type PrinterLabel struct {
	Serial   string `json:"serial"`
	Name     string `json:"name"`
	Group    string `json:"group"`
	Code     string `json:"code"`
	Detached bool   `json:"detached"`
}

var ErrLabelConflict = errors.New("设备或标签已变化，请刷新后再试")

// Keep the same account scope as the dashboard, including local-only installations.
const labelScope = `WITH account AS (SELECT COALESCE((SELECT uid FROM cloud_session LIMIT 1),0) AS owner),
 visible AS (SELECT p.serial,p.name,p.machine_group,a.owner FROM printers p CROSS JOIN account a
 WHERE a.owner=0 OR EXISTS(SELECT 1 FROM printer_cloud_bindings b WHERE b.uid=a.owner AND b.serial=p.serial)) `

func (s Store) PrinterLabels() ([]PrinterLabel, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(labelScope + `SELECT v.serial,v.name,v.machine_group,COALESCE(l.code,''),0 FROM visible v
 LEFT JOIN printer_labels l ON l.owner=v.owner AND l.serial=v.serial
 UNION ALL SELECT l.serial,'已移除设备','',l.code,1 FROM printer_labels l JOIN account a ON l.owner=a.owner
 WHERE NOT EXISTS(SELECT 1 FROM visible v WHERE v.serial=l.serial) ORDER BY 5,3,2,1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []PrinterLabel{}
	for rows.Next() {
		var row PrinterLabel
		if err := rows.Scan(&row.Serial, &row.Name, &row.Group, &row.Code, &row.Detached); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (s Store) LabelTarget(code string) (string, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return "", err
	}
	defer db.Close()
	var serial string
	err = db.QueryRow(labelScope+`SELECT v.serial FROM visible v JOIN printer_labels l ON l.owner=v.owner AND l.serial=v.serial WHERE l.code=?`, code).Scan(&serial)
	return serial, err
}

// All-or-nothing batch generation, with compare-and-swap on moves and revocations.
func (s Store) ChangeLabels(action, code, previous string, serials []string) error {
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
	var owner int64
	if err = tx.QueryRow(labelScope + `SELECT owner FROM account`).Scan(&owner); err != nil {
		return err
	}
	if action == "revoke" || action == "move" {
		res, err := tx.Exec(`DELETE FROM printer_labels WHERE owner=? AND code=? AND serial=?`, owner, code, previous)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrLabelConflict
		}
		if action == "revoke" {
			return tx.Commit()
		}
	} else if action != "create" {
		return ErrLabelConflict
	}
	for _, serial := range serials {
		if action == "create" {
			var id [16]byte
			rand.Read(id[:])
			code = base64.RawURLEncoding.EncodeToString(id[:])
		}
		res, err := tx.Exec(labelScope+`INSERT INTO printer_labels(code,owner,serial) SELECT ?,owner,serial FROM visible WHERE serial=? ON CONFLICT DO NOTHING`, code, serial)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrLabelConflict
		}
	}
	return tx.Commit()
}
