package server

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"bambu-deck-go/internal/printers"
)

type fakeProjectUpload struct {
	Printer    printers.Printer
	SourceName string
	Data       []byte
	TargetName string
}

type fakeProjectPublish struct {
	Printer printers.Printer
	Payload map[string]any
}

type fakePrinterTransport struct {
	uploads   []fakeProjectUpload
	publishes []fakeProjectPublish
	results   map[string]printers.Result
}

func (f *fakePrinterTransport) UploadProject(_ context.Context, printer printers.Printer, sourceName string, data []byte) (string, error) {
	targetName := printers.ASCIIRootFilename(printer.Serial, sourceName, data)
	f.uploads = append(f.uploads, fakeProjectUpload{Printer: printer, SourceName: sourceName, Data: append([]byte(nil), data...), TargetName: targetName})
	return targetName, nil
}

func (f *fakePrinterTransport) PublishProject(_ context.Context, printer printers.Printer, payload map[string]any) printers.Result {
	f.publishes = append(f.publishes, fakeProjectPublish{Printer: printer, Payload: payload})
	if result, ok := f.results[printer.Serial]; ok {
		result.Serial = printer.Serial
		result.Payload = payload
		return result
	}
	return printers.Result{OK: true, Serial: printer.Serial, Source: "local", Payload: payload, Host: printer.Host}
}

func TestBatchPrintMixedResultUsesVerifiedProjectPayloadAndPersistsHistory(t *testing.T) {
	appRoot, dbPath := createBatchPrintFixture(t)
	transport := &fakePrinterTransport{results: map[string]printers.Result{
		"01PFAILED": {OK: false, Source: "local", Error: "模拟打印机拒绝"},
	}}
	srv := newServer(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath}, transport)
	body := `{
		"printers":[
			{"serial":"01POK","ams_mapping":["1"]},
			{"serial":"01PFAILED","ams_mapping":["1"]}
		],
		"options":{"bed_leveling":true,"flow_cali":true,"vibration_cali":true,"timelapse":true}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/model-versions/2/batch-print", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d with %s", rec.Code, rec.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["status"] != "partial_failed" || response["success_count"] != float64(1) || response["failed_count"] != float64(1) {
		t.Fatalf("unexpected mixed result: %#v", response)
	}
	if len(transport.uploads) != 2 || len(transport.publishes) != 2 {
		t.Fatalf("expected two uploads and publishes, got %#v %#v", transport.uploads, transport.publishes)
	}
	for _, upload := range transport.uploads {
		if !strings.HasPrefix(upload.TargetName, "bambu_deck_") || !strings.HasSuffix(upload.TargetName, ".3mf") {
			t.Fatalf("upload target is not ASCII root mirror: %q", upload.TargetName)
		}
	}
	for _, publish := range transport.publishes {
		printPayload := publish.Payload["print"].(map[string]any)
		if printPayload["sequence_id"] != "10000000" || printPayload["command"] != "project_file" || printPayload["param"] != "Metadata/plate_4.gcode" {
			t.Fatalf("unexpected project payload: %#v", printPayload)
		}
		if printPayload["url"] != "ftp:///"+printPayload["file"].(string) {
			t.Fatalf("unexpected project URL: %#v", printPayload)
		}
		if printPayload["flow_cali"] != false || printPayload["vibration_cali"] != false || printPayload["timelapse"] != true {
			t.Fatalf("P1S options were not normalized: %#v", printPayload)
		}
		if printPayload["use_ams"] != true || !reflect.DeepEqual(printPayload["ams_mapping"], []int{1}) {
			t.Fatalf("unexpected AMS payload: %#v", printPayload)
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var status string
	var successCount, failedCount int
	if err := db.QueryRow("SELECT status, success_count, failed_count FROM model_print_jobs ORDER BY id DESC LIMIT 1").Scan(&status, &successCount, &failedCount); err != nil {
		t.Fatal(err)
	}
	if status != "completed" || successCount != 1 || failedCount != 1 {
		t.Fatalf("unexpected stored job summary: %s %d %d", status, successCount, failedCount)
	}
	var mappingJSON, printFile, displayName string
	if err := db.QueryRow("SELECT ams_mapping_json, print_file, display_name FROM model_print_job_items WHERE serial='01POK'").Scan(&mappingJSON, &printFile, &displayName); err != nil {
		t.Fatal(err)
	}
	if mappingJSON != `["1"]` || !strings.HasPrefix(printFile, "bambu_deck_") || displayName != "拼豆笔" {
		t.Fatalf("unexpected stored job item: %q %q %q", mappingJSON, printFile, displayName)
	}
	var successBedType, failedBedType string
	if err := db.QueryRow("SELECT bed_type FROM printers WHERE serial='01POK'").Scan(&successBedType); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT bed_type FROM printers WHERE serial='01PFAILED'").Scan(&failedBedType); err != nil {
		t.Fatal(err)
	}
	if successBedType != "textured_plate" || failedBedType != "" {
		t.Fatalf("bed type writeback must only update successful printers: success=%q failed=%q", successBedType, failedBedType)
	}
}

func TestBatchPrintStreamExternalSpoolEmitsOrderedEvents(t *testing.T) {
	appRoot, dbPath := createBatchPrintFixture(t)
	transport := &fakePrinterTransport{results: map[string]printers.Result{}}
	srv := newServer(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath}, transport)
	body := `{"printers":[{"serial":"01PEXTERNAL","ams_mapping":["__external_spool__"]}],"options":{"bed_leveling":false}}`
	req := httptest.NewRequest(http.MethodPost, "/api/model-versions/2/batch-print-stream", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d with %s", rec.Code, rec.Body.String())
	}
	if contentType := rec.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/x-ndjson") {
		t.Fatalf("unexpected stream content type: %q", contentType)
	}
	events := []string{}
	for _, line := range strings.Split(strings.TrimSpace(rec.Body.String()), "\n") {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("invalid NDJSON line %q: %v", line, err)
		}
		events = append(events, event["event"].(string))
	}
	wantEvents := []string{"job_created", "file_ready", "printer_start", "printer_upload", "printer_dispatch", "printer_done", "complete"}
	if !reflect.DeepEqual(events, wantEvents) {
		t.Fatalf("unexpected stream events: %#v", events)
	}
	if len(transport.publishes) != 1 {
		t.Fatalf("expected one publish, got %d", len(transport.publishes))
	}
	printPayload := transport.publishes[0].Payload["print"].(map[string]any)
	if printPayload["use_ams"] != false {
		t.Fatalf("external spool must disable AMS: %#v", printPayload)
	}
	if _, exists := printPayload["ams_mapping"]; exists {
		t.Fatalf("external spool must omit AMS mapping: %#v", printPayload)
	}
}

func TestMixedBatchSkipsUnsupportedPrinter(t *testing.T) {
	appRoot, dbPath := createBatchPrintFixture(t)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE printers SET model='A2L' WHERE serial='01PFAILED'`); err != nil {
		t.Fatal(err)
	}
	transport := &fakePrinterTransport{}
	srv := newServer(Config{Host: "127.0.0.1", Port: "0", AppRoot: appRoot, DatabasePath: dbPath}, transport)
	body := `{"printers":[{"serial":"01POK","ams_mapping":["1"]},{"serial":"01PFAILED","ams_mapping":["1"]}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/model-versions/2/batch-print", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "partial_failed") || !strings.Contains(rec.Body.String(), "暂不支持该机型") {
		t.Fatalf("unexpected batch response: %d %s", rec.Code, rec.Body.String())
	}
	if len(transport.uploads) != 1 || transport.uploads[0].Printer.Serial != "01POK" || len(transport.publishes) != 1 || transport.publishes[0].Printer.Serial != "01POK" {
		t.Fatal("only the supported printer should receive a file and a print command")
	}
	req = httptest.NewRequest(http.MethodPost, "/api/printers/01PFAILED/print-storage-file", strings.NewReader("path=test.3mf"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "暂不支持该机型") {
		t.Fatalf("storage print not blocked: %d %s", rec.Code, rec.Body.String())
	}
}

func TestCloudPrintModelRestrictions(t *testing.T) {
	for model, want := range map[string]bool{"A1": true, "A1 mini": true, "Bambu Lab A1-mini": true, "A2": true, "A2L": true, "P1S": false, "P2S": false, "X1 Carbon": false, "X1E": false} {
		_, err := validateCloudPrinter(printers.Printer{Model: model}, nil, nil, nil, false)
		blocked := err != nil && strings.Contains(err.Error(), "暂不支持该机型")
		if blocked != want {
			t.Errorf("unexpected cloud eligibility for %s: %v", model, err)
		}
	}
}

func batchFixture3MF(t *testing.T) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, err := w.Create("Metadata/plate_4.gcode")
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("; printer_model = Bambu Lab P1S\n; nozzle_diameter = 0.4\n; filament_type = PETG\n; curr_bed_type = textured_plate\nG1 X1 Y1 E0.1\n"))
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func createBatchPrintFixture(t *testing.T) (string, string) {
	t.Helper()
	appRoot, dbPath := createModelFixture(t)
	versionDir := filepath.Join(appRoot, "data", "model_library", "1", "2")
	if err := os.MkdirAll(versionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionDir, "pen.3mf"), batchFixture3MF(t), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	statements := []string{
		`UPDATE model_versions SET
			metadata_json='{"printer_model":{"raw":"Bambu Lab P1S","model":"P1S","name":"Bambu Lab P1S","label":"P1S","known":true,"source":"printer_model"},"print_time":{"known":true},"filament_usage":{"known":true}}',
			nozzle_json='{"diameter":0.4,"known":true}', filaments_json='[{"index":0,"type":"PETG","label":"PETG"}]',
			plate_gcode='Metadata/plate_4.gcode', bed_type='textured_plate' WHERE id=2`,
		`CREATE TABLE printers (
			serial TEXT PRIMARY KEY, name TEXT, model TEXT, access_code TEXT, machine_group TEXT, host TEXT,
			online INTEGER, print_status TEXT, nozzle_diameter REAL, nozzle_type TEXT, bed_type TEXT NOT NULL DEFAULT '', local_mqtt_enabled INTEGER,
			sort_order INTEGER, last_status_source TEXT, last_status_json TEXT, updated_at TEXT
		)`,
		`INSERT INTO printers VALUES ('01POK','成功机器','P1S','secret','生产','192.168.1.10',1,'IDLE',0.4,'hardened_steel','',1,1,'local','{"print":{"gcode_state":"IDLE","ams":{"ams":[{"id":"0","tray":[{"id":"1","tray_type":"PETG","tray_color":"FF0000FF"}]}]}}}','now')`,
		`INSERT INTO printers VALUES ('01PFAILED','失败机器','P1S','secret','生产','192.168.1.11',1,'IDLE',0.4,'hardened_steel','',1,2,'local','{"print":{"gcode_state":"IDLE","ams":{"ams":[{"id":"0","tray":[{"id":"1","tray_type":"PETG","tray_color":"00FF00FF"}]}]}}}','now')`,
		`INSERT INTO printers VALUES ('01PEXTERNAL','外挂机器','P1S','secret','生产','192.168.1.12',1,'IDLE',0.4,'hardened_steel','',1,3,'local','{"print":{"gcode_state":"IDLE","vt_tray":{"id":"254","tray_type":"PETG","tray_color":"0000FFFF","tray_id_name":"外挂 PETG"}}}','now')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("batch fixture statement failed: %v", err)
		}
	}
	return appRoot, dbPath
}

func TestPlateSelectionCannotPrintWrongPlate(t *testing.T) {
	root, db := createBatchPrintFixture(t)
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range map[string]string{"Metadata/plate_1.png": "blank", "Metadata/plate_3.gcode": "; printer_model = P1S\n; nozzle_diameter = 0.6\nG1 X1 Y2 E1", "Metadata/plate_7.gcode": "; printer_model = P1S\n; nozzle_diameter = 0.4\n; filament_type = PETG\nG1 X3 Y4 E1", "Metadata/plate_9.gcode": "; empty"} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(body))
	}
	w.Close()
	if err := os.WriteFile(filepath.Join(root, "data", "model_library", "1", "2", "pen.3mf"), buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	tx := &fakePrinterTransport{}
	srv := newServer(Config{Host: "127.0.0.1", Port: "0", AppRoot: root, DatabasePath: db}, tx)
	for _, plate := range []string{"", "1", "2", "9", "7"} {
		body := `{"printers":[{"serial":"01POK","ams_mapping":["1"]}]`
		if plate != "" {
			body += `,"plate":` + plate
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/model-versions/2/batch-print", strings.NewReader(body+"}"))
		srv.mux.ServeHTTP(rec, req)
		if plate != "7" && rec.Code != 409 {
			t.Fatalf("plate %s: %s", plate, rec.Body.String())
		}
	}
	if len(tx.uploads) != 1 || len(tx.publishes) != 1 || tx.publishes[0].Payload["print"].(map[string]any)["param"] != "Metadata/plate_7.gcode" {
		t.Fatal("expected only plate 7 to be dispatched")
	}
}
