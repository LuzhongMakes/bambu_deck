package storage

import (
	"database/sql"
	"errors"
)

// Project only display fields. In particular, never put command payloads,
// connection details, or credentials on the polling endpoint.
type QueueItem struct {
	Serial string `json:"serial"`
	Name   string `json:"printer_name"`
	Group  string `json:"machine_group"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type QueueJob struct {
	ID        int64       `json:"id"`
	Name      string      `json:"model_name"`
	Plate     int         `json:"plate"`
	Transport string      `json:"transport"`
	Interval  int         `json:"start_interval_seconds"`
	Grouped   bool        `json:"grouped"`
	Created   string      `json:"created_at"`
	Status    string      `json:"status"`
	Items     []QueueItem `json:"items"`
	Current   int         `json:"current,omitempty"`
	Stage     string      `json:"stage,omitempty"`
	Remaining int         `json:"remaining_seconds,omitempty"`
	Stopping  bool        `json:"stopping,omitempty"`
}

// Keep completed jobs bounded, but never hide a still-pending batch.
func (s Store) DispatchQueue() ([]QueueJob, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`WITH recent AS (
   SELECT id, status, created_at, completed_at, request_json FROM model_print_jobs
   WHERE CASE WHEN json_valid(request_json) THEN json_extract(request_json,'$.background')=1 ELSE 0 END
   ORDER BY CASE WHEN completed_at='' THEN 0 ELSE 1 END, CASE WHEN completed_at='' THEN id ELSE -id END LIMIT 32
 ) SELECT j.id,j.status,j.created_at,j.request_json,i.serial,i.printer_name,i.display_name,i.status,i.error
 FROM recent j JOIN model_print_job_items i ON i.job_id=j.id
 ORDER BY CASE WHEN j.completed_at='' THEN 0 ELSE 1 END, CASE WHEN j.completed_at='' THEN j.id ELSE -j.id END,i.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []QueueJob{}
	var groups []any
	for rows.Next() {
		var j QueueJob
		var item QueueItem
		var data string
		if err := rows.Scan(&j.ID, &j.Status, &j.Created, &data, &item.Serial, &item.Name, &j.Name, &item.Status, &item.Error); err != nil {
			return nil, err
		}
		if len(jobs) == 0 || jobs[len(jobs)-1].ID != j.ID {
			req := jsonObject(data)
			groups, _ = req["groups"].([]any)
			j.Transport, _ = req["transport"].(string)
			j.Grouped, _ = req["grouped"].(bool)
			interval, _ := req["start_interval_seconds"].(float64)
			plate, _ := req["plate"].(float64)
			j.Interval, j.Plate = int(interval), int(plate)
			if j.Status == "created" || j.Status == "partial" {
				j.Status = "queued"
			}
			jobs = append(jobs, j)
		}
		job := &jobs[len(jobs)-1]
		if n := len(job.Items); n < len(groups) {
			item.Group, _ = groups[n].(string)
		}
		job.Items = append(job.Items, item)
	}
	return jobs, rows.Err()
}

// No automatic replay on launch: a start could have reached a printer before
// the previous process managed to write its receipt.
func (s Store) RecoverDispatchQueue() error {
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
	const unfinished = `SELECT id FROM model_print_jobs WHERE completed_at='' AND CASE WHEN json_valid(request_json) THEN json_extract(request_json,'$.background')=1 ELSE 0 END`
	if _, err = tx.Exec(`UPDATE model_print_job_items SET status='interrupted',error='服务重启，请核对设备状态',completed_at=? WHERE status='pending' AND job_id IN (`+unfinished+`)`, now); err != nil {
		return err
	}
	if _, err = tx.Exec(`UPDATE model_print_jobs SET status='interrupted',completed_at=? WHERE id IN (`+unfinished+`)`, now); err != nil {
		return err
	}
	return tx.Commit()
}

// Capture the selected account, not its credentials. No session means a
// local-only fleet. Never follow a later account switch with queued commands.
func (s Store) BatchAccount() (int64, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return 0, err
	}
	defer db.Close()
	var id int64
	err = db.QueryRow(`SELECT uid FROM cloud_session LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func (s Store) CheckBatchTarget(owner int64, serial string) error {
	db, err := s.openReadOnly()
	if err != nil {
		return errors.New("无法核对设备归属")
	}
	defer db.Close()
	var id int64
	var bound bool
	err = db.QueryRow(`SELECT COALESCE((SELECT uid FROM cloud_session LIMIT 1),0),
  EXISTS(SELECT 1 FROM printer_cloud_bindings WHERE uid=? AND UPPER(serial)=?)`, owner, serial).Scan(&id, &bound)
	if err != nil || id != owner {
		return errors.New("当前账号已变更或不可用，请重新核对设备")
	}
	if id != 0 && !bound {
		return errors.New("所选设备不属于当前账号")
	}
	return nil
}

var ErrBatchPending = errors.New("仍有后台下发任务，请先停止或等待完成")

func ensureNoPendingBatch(tx *sql.Tx, modelID, versionID int64) error {
	var pending bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM model_print_jobs WHERE model_id=? AND (?=0 OR version_id=?) AND completed_at='' AND CASE WHEN json_valid(request_json) THEN json_extract(request_json,'$.background')=1 ELSE 0 END)`, modelID, versionID, versionID).Scan(&pending)
	if err != nil {
		return err
	}
	if pending {
		return ErrBatchPending
	}
	return nil
}
