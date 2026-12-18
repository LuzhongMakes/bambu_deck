package storage

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"github.com/google/uuid"
	"strings"
	"time"
)

type HookConfig struct {
	Enabled    bool   `json:"enabled"`
	Endpoint   string `json:"endpoint"`
	Secret     string `json:"secret,omitempty"`
	Completion bool   `json:"completion"`
	Faults     bool   `json:"faults"`
}
type HookDelivery struct {
	ID       string `json:"id"`
	Kind     string `json:"event"`
	Created  string `json:"created_at"`
	Attempts int    `json:"attempts"`
	State    string `json:"state"`
	Result   string `json:"result"`
	Body     string `json:"-"`
}
type hookReader interface{ QueryRow(string, ...any) *sql.Row }

func readHook(q hookReader) (HookConfig, error) {
	var c HookConfig
	err := q.QueryRow("SELECT enabled,endpoint,secret,completion,faults FROM webhook_config WHERE id=1").Scan(&c.Enabled, &c.Endpoint, &c.Secret, &c.Completion, &c.Faults)
	if errors.Is(err, sql.ErrNoRows) {
		return HookConfig{Completion: true, Faults: true}, nil
	}
	return c, err
}
func (s Store) HookStatus() (HookConfig, []HookDelivery, error) {
	db, err := s.openReadOnly()
	if err != nil {
		return HookConfig{}, nil, err
	}
	defer db.Close()
	c, err := readHook(db)
	if err != nil {
		return c, nil, err
	}
	rows, err := db.Query("SELECT id,kind,created,attempts,state,result FROM webhook_outbox ORDER BY rowid DESC LIMIT 20")
	if err != nil {
		return c, nil, err
	}
	defer rows.Close()
	list := []HookDelivery{}
	for rows.Next() {
		var d HookDelivery
		if err := rows.Scan(&d.ID, &d.Kind, &d.Created, &d.Attempts, &d.State, &d.Result); err != nil {
			return c, nil, err
		}
		list = append(list, d)
	}
	return c, list, rows.Err()
}
func (s Store) SaveHook(c HookConfig) error {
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
	old, err := readHook(tx)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT OR REPLACE INTO webhook_config(id,enabled,endpoint,secret,completion,faults) VALUES(1,?,?,?,?,?)", c.Enabled, c.Endpoint, c.Secret, c.Completion, c.Faults); err != nil {
		return err
	}
	if _, err = tx.Exec(`UPDATE webhook_outbox SET state='cancelled',body='' WHERE state='pending' AND (? OR (kind='print.completed' AND ?) OR (kind='printer.error' AND ?))`, !c.Enabled || old.Endpoint != c.Endpoint || old.Secret != c.Secret, !c.Completion, !c.Faults); err != nil {
		return err
	}
	return tx.Commit()
}
func hookState(v string) string {
	switch strings.ToUpper(strings.TrimSpace(v)) {
	case "RUNNING", "PRINTING", "RUN", "PAUSED", "PAUSE", "PREPARE", "PREPARING":
		return "active"
	case "FINISH", "FINISHED", "SUCCESS":
		return "finished"
	case "FAILED", "ERROR":
		return "failed"
	}
	return "other"
}
func faultCodes(p map[string]any) []string {
	codes := []string{}
	items, _ := p["hms"].([]any)
	for _, v := range items {
		if item, ok := v.(map[string]any); ok {
			codes = append(codes, hmsCode(item["attr"], item["code"]))
		}
	}
	return codes
}
func enqueuePrinterHooks(tx *sql.Tx, serial, prev, next string, before, after map[string]any, at string) error {
	complete := hookState(prev) == "active" && hookState(next) == "finished"
	code, msg := intFromAny(after["print_error"], 0), intFromAny(after["msg"], 0)
	fault := (hookState(next) == "failed" && hookState(prev) != "failed") || (code != 0 && code != intFromAny(before["print_error"], 0)) || (msg != 0 && msg != intFromAny(before["msg"], 0))
	codes := faultCodes(after)
	if len(codes) > 0 {
		old := map[string]bool{}
		for _, v := range faultCodes(before) {
			old[v] = true
		}
		for _, v := range codes {
			if !old[v] {
				fault = true
			}
		}
	}
	if !complete && !fault {
		return nil
	}
	c, err := readHook(tx)
	if err != nil || !c.Enabled {
		return err
	}
	var name, model, group string
	if err = tx.QueryRow("SELECT name,model,machine_group FROM printers WHERE UPPER(serial)=?", strings.ToUpper(strings.TrimSpace(serial))).Scan(&name, &model, &group); err != nil {
		return err
	}
	normalized := strings.ToUpper(strings.TrimSpace(serial))
	sum := sha256.Sum256([]byte(normalized))
	if strings.EqualFold(name, normalized) {
		name = model
	}
	for _, kind := range []string{"print.completed", "printer.error"} {
		if (kind == "print.completed" && (!complete || !c.Completion)) || (kind == "printer.error" && (!fault || !c.Faults)) {
			continue
		}
		payload := map[string]any{"printer": map[string]any{"id": hex.EncodeToString(sum[:8]), "name": name, "model": model, "group": group}, "previous_state": prev, "state": next, "task": firstStorageString(after["subtask_name"], before["subtask_name"]), "print_error": code, "msg": msg, "hms_codes": codes}
		if _, err = insertHook(tx, kind, at, payload); err != nil {
			return err
		}
	}
	return nil
}
func insertHook(tx *sql.Tx, kind, at string, data map[string]any) (string, error) {
	id := uuid.NewString()
	body := jsonText(map[string]any{"version": 1, "id": id, "event": kind, "observed_at": at, "data": data})
	_, err := tx.Exec("INSERT INTO webhook_outbox(id,kind,created,body,due) VALUES(?,?,?,?,?)", id, kind, at, body, time.Now().Unix())
	return id, err
}
func (s Store) HookTest() (string, error) {
	db, err := s.openReadWrite()
	if err != nil {
		return "", err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	c, err := readHook(tx)
	if err != nil || c.Endpoint == "" {
		return "", errors.New("请先保存回调地址")
	}
	id, err := insertHook(tx, "webhook.test", utcNow(), map[string]any{"message": "Bambu Deck 测试通知"})
	if err != nil {
		return "", err
	}
	return id, tx.Commit()
}
func (s Store) NextHook() (HookConfig, HookDelivery, error) {
	var d HookDelivery
	var c HookConfig
	db, err := s.openReadOnly()
	if err != nil {
		return c, d, err
	}
	defer db.Close()
	err = db.QueryRow(`SELECT o.id,o.body,o.attempts,o.kind,c.endpoint,c.secret FROM webhook_outbox o JOIN webhook_config c ON c.id=1 WHERE o.state='pending' AND o.due<=? AND (c.enabled OR o.kind='webhook.test') ORDER BY o.due,o.rowid LIMIT 1`, time.Now().Unix()).Scan(&d.ID, &d.Body, &d.Attempts, &d.Kind, &c.Endpoint, &c.Secret)
	return c, d, err
}
func (s Store) FinishHook(d HookDelivery, result string, success, retry bool) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	state := "failed"
	var delay int64
	delays := []int64{10, 60, 300}
	if success {
		state = "sent"
	} else if retry && d.Attempts < len(delays) && d.Kind != "webhook.test" {
		state = "pending"
		delay = delays[d.Attempts]
	}
	if _, err = db.Exec(`UPDATE webhook_outbox SET attempts=attempts+1,state=?,due=?,result=?,body=CASE WHEN ?='pending' THEN body ELSE '' END WHERE id=? AND state='pending'`, state, time.Now().Unix()+delay, result, state, d.ID); err != nil {
		return err
	}
	_, err = db.Exec(`DELETE FROM webhook_outbox WHERE rowid IN (SELECT rowid FROM webhook_outbox WHERE state!='pending' ORDER BY rowid DESC LIMIT -1 OFFSET 100)`)
	return err
}
