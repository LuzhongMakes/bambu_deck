package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"bambu-deck-go/internal/printers"
	farmstorage "bambu-deck-go/internal/storage"
)

const queueURL = "/api/model-versions/2/batch-print-queue"
const singleA = `{"printers":[{"serial":"01POK","ams_mapping":["1"]}]}`
const singleB = `{"printers":[{"serial":"01PFAILED","ams_mapping":["1"]}]}`
const groupedBody = `{"grouped":true,"start_interval_seconds":60,"printers":[{"serial":"01POK","machine_group":"生产","ams_mapping":["1"]},{"serial":"01PFAILED","machine_group":"生产","ams_mapping":["1"]},{"serial":"01PEXTERNAL","machine_group":"测试组","ams_mapping":["__external_spool__"]}]}`

func queueFixture(t *testing.T) (*Server, *fakePrinterTransport, *sql.DB) {
	t.Helper()
	s, tr, db := pacingFixture(t)
	if _, err := db.Exec(`CREATE TABLE cloud_session(uid INTEGER); CREATE TABLE printer_cloud_bindings(uid INTEGER, serial TEXT); UPDATE printers SET machine_group='测试组' WHERE serial='01PEXTERNAL'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.batch.shutdown)
	return s, tr, db
}

func queueRequest(t *testing.T, s *Server, path, body string, want int) int64 {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, "POST", path, strings.NewReader(body)))
	if rec.Code != want {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
	}
	var obj struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	return obj.ID
}

func queueSnapshot(t *testing.T, s *Server) []farmstorage.QueueJob {
	t.Helper()
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/model-print-jobs", nil))
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "access_code") || strings.Contains(rec.Body.String(), "payload") || strings.Contains(rec.Body.String(), "secret") {
		t.Fatal("bad queue response", rec.Code)
	}
	var obj struct {
		Jobs []farmstorage.QueueJob `json:"jobs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &obj); err != nil {
		t.Fatal(err)
	}
	return obj.Jobs
}

func queueDrain(t *testing.T, s *Server) {
	t.Helper()
	s.batch.mu.Lock()
	done := s.batch.drained
	s.batch.mu.Unlock()
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("queue did not drain")
	}
}

func TestDispatchQueueIndependentGroups(t *testing.T) {
	s, tr, _ := queueFixture(t)
	queueRequest(t, s, queueURL, strings.Replace(groupedBody, "测试组", "伪造", 1), 409)
	queueRequest(t, s, queueURL, strings.Replace(groupedBody, "60", "0", 1), 400)
	id := queueRequest(t, s, queueURL, groupedBody, 202)
	// Request is already cancelled: the service-owned worker must still progress.
	deadline := time.Now().Add(3 * time.Second)
	for {
		jobs := queueSnapshot(t, s)
		if len(jobs) != 1 || jobs[0].ID != id {
			t.Fatal(jobs)
		}
		job := jobs[0]
		if job.Stage == "printer_wait" {
			if job.Remaining < 1 || job.Current != 3 || job.Items[1].Group != "测试组" || job.Items[0].Status != "ok" || job.Items[1].Status != "ok" || !job.Grouped || job.Interval != 60 || job.Plate != 4 {
				t.Fatal(job)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(job)
		}
		time.Sleep(10 * time.Millisecond)
	}
	queueRequest(t, s, fmt.Sprintf("/api/model-print-jobs/%d/stop-pending", id), "", 200)
	queueDrain(t, s)
	jobs := queueSnapshot(t, s)
	if len(tr.publishes) != 2 || tr.publishes[1].Printer.Serial != "01PEXTERNAL" || jobs[0].Status != "cancelled" || jobs[0].Items[2].Status != "cancelled" {
		t.Fatal(jobs)
	}
}

// Hold the first synthetic upload to exercise FIFO and cancellation deterministically.
type gatedTransport struct {
	*fakePrinterTransport
	gate      chan struct{}
	uploading chan struct{}
}

func (g *gatedTransport) UploadProject(ctx context.Context, p printers.Printer, n string, data []byte) (string, error) {
	if p.Serial == "01POK" {
		close(g.uploading)
		select {
		case <-g.gate:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return g.fakePrinterTransport.UploadProject(ctx, p, n, data)
}

func TestDispatchQueueFIFO(t *testing.T) {
	for _, mode := range []string{"complete", "cancel", "account", "shutdown", "changed-file"} {
		t.Run(mode, func(t *testing.T) {
			s, tr, db := queueFixture(t)
			gate := &gatedTransport{tr, make(chan struct{}), make(chan struct{})}
			s.printerTransport = gate
			first := queueRequest(t, s, queueURL, singleA, 202)
			gate.waitForUpload(t)
			second := queueRequest(t, s, queueURL, singleB, 202)
			queueRequest(t, s, queueURL, singleB, 409)
			queueRequest(t, s, "/api/model-versions/2/batch-print", singleB, 409)
			jobs := queueSnapshot(t, s)
			if len(jobs) != 2 || jobs[0].ID != first || jobs[0].Status != "running" || jobs[1].Status != "queued" {
				t.Fatal(jobs)
			}
			for _, path := range []string{"/api/model-versions/2", "/api/models/1?confirm=true"} {
				rec := httptest.NewRecorder()
				s.mux.ServeHTTP(rec, httptest.NewRequest("DELETE", path, nil))
				if rec.Code != 409 || !strings.Contains(rec.Body.String(), farmstorage.ErrBatchPending.Error()) {
					t.Fatal(path, rec.Code, rec.Body.String())
				}
			}
			switch mode {
			case "cancel":
				queueRequest(t, s, fmt.Sprintf("/api/model-print-jobs/%d/stop-pending", second), "", 200)
			case "account":
				if _, err := db.Exec("INSERT INTO cloud_session VALUES (999)"); err != nil {
					t.Fatal(err)
				}
			case "changed-file":
				if err := os.WriteFile(s.safeModelVersionFilePath(1, 2, "pen.3mf"), []byte("replacement"), 0600); err != nil {
					t.Fatal(err)
				}
			case "shutdown":
				s.batch.shutdown()
			}
			close(gate.gate)
			queueDrain(t, s)
			jobs = queueSnapshot(t, s)
			switch mode {
			case "changed-file":
				if len(tr.publishes) != 1 || jobs[0].ID != second || jobs[0].Status != "interrupted" {
					t.Fatal(jobs)
				}
			case "complete":
				if len(tr.publishes) != 2 || tr.publishes[0].Printer.Serial != "01POK" || tr.publishes[1].Printer.Serial != "01PFAILED" || jobs[0].Status != "completed" {
					t.Fatal(jobs)
				}
			case "cancel":
				if len(tr.publishes) != 1 || jobs[0].ID != second || jobs[0].Status != "cancelled" {
					t.Fatal(jobs)
				}
			default:
				if len(tr.publishes) != 0 || jobs[0].Status != "interrupted" {
					t.Fatal(jobs)
				}
			}
		})
	}
}

func TestDispatchQueueRestartNeverReplays(t *testing.T) {
	s, tr, _ := queueFixture(t)
	plan, _, err := s.prepareBatchPrintExecution(httptest.NewRequest("POST", "/", strings.NewReader(`{`+batchPair+`}`)), 2)
	if err != nil {
		t.Fatal(err)
	}
	plan.requestData["background"] = true
	job, err := s.createBatchJob(plan)
	if err != nil {
		t.Fatal(err)
	}
	first := job["items"].([]map[string]any)[0]
	if err := s.store.UpdateModelPrintJobItem(mustNumericID(first["id"]), "ok", nil, "", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.store.RecoverDispatchQueue(); err != nil {
		t.Fatal(err)
	}
	jobs := queueSnapshot(t, s)
	if jobs[0].Status != "interrupted" || jobs[0].Items[0].Status != "ok" || jobs[0].Items[1].Status != "interrupted" || len(tr.publishes) > 0 {
		t.Fatal(jobs)
	}
}

func (g *gatedTransport) waitForUpload(t *testing.T) {
	t.Helper()
	select {
	case <-g.uploading:
	case <-time.After(2 * time.Second):
		t.Fatal("no upload")
	}
}

func TestDispatchQueueRechecksBeforePublish(t *testing.T) {
	for _, change := range []string{"group", "binding"} {
		t.Run(change, func(t *testing.T) {
			s, tr, db := queueFixture(t)
			gate := &gatedTransport{tr, make(chan struct{}), make(chan struct{})}
			s.printerTransport = gate
			if _, err := db.Exec(`INSERT INTO cloud_session VALUES(987); INSERT INTO printer_cloud_bindings SELECT 987, serial FROM printers`); err != nil {
				t.Fatal(err)
			}
			queueRequest(t, s, queueURL, groupedBody, 202)
			gate.waitForUpload(t)
			stmt := `UPDATE printers SET machine_group='新组' WHERE serial='01POK'`
			if change == "binding" {
				stmt = `DELETE FROM printer_cloud_bindings WHERE serial='01POK'`
			}
			if _, err := db.Exec(stmt); err != nil {
				t.Fatal(err)
			}
			close(gate.gate)
			queueDrain(t, s)
			jobs := queueSnapshot(t, s)
			if len(tr.publishes) != 0 || jobs[0].Status != "interrupted" || jobs[0].Items[0].Status != "interrupted" {
				t.Fatal(jobs)
			}
		})
	}
}

func TestDispatchQueueCooldownAcrossBatches(t *testing.T) {
	s, tr, _ := queueFixture(t)
	gate := &gatedTransport{tr, make(chan struct{}), make(chan struct{})}
	s.printerTransport = gate
	queueRequest(t, s, queueURL, `{`+batchPair+`,"start_interval_seconds":1}`, 202)
	gate.waitForUpload(t)
	queueRequest(t, s, queueURL, `{"printers":[{"serial":"01PEXTERNAL","ams_mapping":["__external_spool__"]}]}`, 202)
	start := time.Now()
	close(gate.gate)
	queueDrain(t, s)
	if elapsed := time.Since(start); elapsed < 2*time.Second || len(tr.publishes) != 3 || tr.publishes[2].Printer.Serial != "01PEXTERNAL" {
		t.Fatalf("elapsed=%v publishes=%d", elapsed, len(tr.publishes))
	}
}

func TestDispatchQueueDoesNotExposeTransportDiagnostics(t *testing.T) {
	s, tr, _ := queueFixture(t)
	tr.results = map[string]printers.Result{"01POK": {Error: "synthetic secret diagnostic"}}
	queueRequest(t, s, queueURL, singleA, 202)
	queueDrain(t, s)
	item := queueSnapshot(t, s)[0].Items[0]
	if item.Status != "failed" || !strings.Contains(item.Error, "核对设备状态") {
		t.Fatal("expected safe failure message")
	}
}
