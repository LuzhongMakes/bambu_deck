package server

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"bambu-deck-go/internal/storage"
)

func labelFixture(t *testing.T) (*Server, *fakePrinterTransport) {
	t.Helper()
	root := t.TempDir()
	tr := &fakePrinterTransport{}
	s := newServer(Config{AppRoot: root, DatabasePath: filepath.Join(root, "labels.sqlite3")}, tr)
	if err := s.store.Initialize(); err != nil {
		t.Fatal(err)
	}
	for _, serial := range []string{"FAKE-A", "FAKE-B", "FAKE-C"} {
		if err := s.store.AddManualPrinter(storage.CommandPrinter{Serial: serial, Name: "模拟设备 " + serial, MachineGroup: "模拟分组", AccessCode: "private-test"}); err != nil {
			t.Fatal(err)
		}
	}
	return s, tr
}
func TestPrinterLabels(t *testing.T) {
	s, tr := labelFixture(t)
	const base = "/api/printer-labels"
	request := func(path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.mux.ServeHTTP(rec, req)
		if rec.Code != want || strings.Contains(rec.Body.String(), "private-test") {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		return rec
	}
	request(base, `{"action":"create","serials":["FAKE-A","absent"]}`, 409)
	created := request(base, `{"action":"create","serials":["FAKE-A","FAKE-B"]}`, 200)
	var result struct{ Items []storage.PrinterLabel }
	if err := json.Unmarshal(created.Body.Bytes(), &result); err != nil || len(result.Items) != 3 {
		t.Fatal(err)
	}
	code := result.Items[0].Code
	if !labelCode.MatchString(code) || result.Items[1].Code == code {
		t.Fatal("codes must be random and distinct")
	}
	target := base + "/" + code
	if !strings.Contains(request(target, "", 200).Body.String(), "FAKE-A") {
		t.Fatal("wrong printer")
	}
	move := `{"action":"move","code":"` + code + `","previous":"FAKE-A","serials":["FAKE-B"]}`
	request(base, move, 409)
	request(base, strings.Replace(move, "FAKE-B", "FAKE-C", 1), 200)
	if !strings.Contains(request(target, "", 200).Body.String(), "FAKE-C") {
		t.Fatal("move did not persist")
	}
	revoke := `{"action":"revoke","code":"` + code + `","previous":"FAKE-A"}`
	request(base, revoke, 409)
	request(base, strings.Replace(revoke, "FAKE-A", "FAKE-C", 1), 200)
	request(target, "", 404)
	s.cfg.AuthEnabled = true
	request(base, "", 401)
	request(target, "", 401)
	request(base, move, 401)
	hop := request("/t/"+code+"?op=resume&next=https://example.org", "", 303)
	if hop.Header().Get("Location") != "/h5/#/pages/printer/index?tag="+code || hop.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(hop.Header())
	}
	request("/t/bad", "", 404)
	if len(tr.publishes)+len(tr.uploads) != 0 {
		t.Fatal("tag navigation issued a command")
	}
}
func TestPrinterLabelScope(t *testing.T) {
	s, _ := labelFixture(t)
	db, err := sql.Open("sqlite", s.cfg.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	run := func(stmt string) {
		t.Helper()
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	run(`INSERT INTO cloud_session(id,uid,username,access_token,saved_at) VALUES(1,11,'demo','',''); INSERT INTO printer_cloud_bindings(uid,serial) VALUES(11,'FAKE-A'),(12,'FAKE-A')`)
	if s.store.ChangeLabels("create", "", "", []string{"FAKE-C"}) == nil {
		t.Fatal("unbound device")
	}
	if err := s.store.ChangeLabels("create", "", "", []string{"FAKE-A"}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.store.PrinterLabels()
	if err != nil || len(rows) != 1 {
		t.Fatal(err)
	}
	code := rows[0].Code
	run(`UPDATE cloud_session SET uid=12`)
	if _, err := s.store.LabelTarget(code); err == nil {
		t.Fatal("cross-account label")
	}
	if s.store.ChangeLabels("revoke", code, "FAKE-A", nil) == nil {
		t.Fatal("cross-account revoke")
	}
	run(`UPDATE cloud_session SET uid=11; DELETE FROM printer_cloud_bindings WHERE uid=11`)
	if _, err := s.store.LabelTarget(code); err == nil {
		t.Fatal("removed printer still reachable")
	}
	rows, err = s.store.PrinterLabels()
	if err != nil || len(rows) != 1 || !rows[0].Detached {
		t.Fatal(rows, err)
	}
}
