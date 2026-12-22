package server

import (
	"context"
	"database/sql"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const batchPair = `"printers":[{"serial":"01POK","ams_mapping":["1"]},{"serial":"01PFAILED","ams_mapping":["1"]}]`

func pacingFixture(t *testing.T) (*Server, *fakePrinterTransport, *sql.DB) {
	t.Helper()
	root, path := createBatchPrintFixture(t)
	tr := &fakePrinterTransport{}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return newServer(Config{Host: "127.0.0.1", Port: "0", AppRoot: root, DatabasePath: path}, tr), tr, db
}

func TestBatchIntervalValidation(t *testing.T) {
	s, tr, _ := pacingFixture(t)
	for _, value := range []string{"null", "true", `"60"`, "-1", "1.5", "1801", "999999999999999999999"} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{`+batchPair+`,"start_interval_seconds":`+value+`}`))
		if _, code, _ := s.prepareBatchPrintExecution(req, 2); code != 400 {
			t.Errorf("accepted %s", value)
		}
	}
	for body, want := range map[string]int{
		`{` + batchPair + `}`:                                                   0,
		`{` + batchPair + `,"start_interval_seconds":0}`:                        0,
		`{` + batchPair + `,"transport":"cloud","start_interval_seconds":1800}`: 1800,
		`{"printers":[{"serial":"01POK"}],"start_interval_seconds":60}`:         0,
		`{"printers":[{"serial":"01POK"},{"serial":" 01pok "}]}`:                -1,
	} {
		exec, code, err := s.prepareBatchPrintExecution(httptest.NewRequest("POST", "/", strings.NewReader(body)), 2)
		if want < 0 && code == 400 {
			continue
		}
		if err != nil || exec.interval != time.Duration(want)*time.Second {
			t.Errorf("%s: %v, %v", body, exec.interval, err)
		}
	}
	if len(tr.publishes) != 0 {
		t.Fatal("unexpected dispatch")
	}
}

func TestBatchStreamWaitsBetweenCommands(t *testing.T) {
	s, tr, _ := pacingFixture(t)
	rec := httptest.NewRecorder()
	start := time.Now()
	req := httptest.NewRequest("POST", "/api/model-versions/2/batch-print-stream", strings.NewReader(`{`+batchPair+`,"start_interval_seconds":1}`))
	accessLogMiddleware(s.mux).ServeHTTP(rec, req)
	body := rec.Body.String()
	wait := strings.Index(body, `"event":"printer_wait"`)
	if time.Since(start) < time.Second || len(tr.publishes) != 2 || !rec.Flushed ||
		strings.Count(body, `"event":"printer_wait"`) != 1 ||
		wait < strings.Index(body, `"event":"printer_done"`) ||
		wait > strings.LastIndex(body, `"event":"printer_start"`) ||
		!strings.Contains(body, `"remaining_seconds":1`) || !strings.Contains(body, `"success_count":2`) {
		t.Fatal(body)
	}
	if !s.batch.acquire() {
		t.Fatal("batch lane not released")
	}
	s.batch.release()
}

func TestBatchStopPendingAndDisconnect(t *testing.T) {
	for _, mode := range []string{"cancelled", "interrupted"} {
		t.Run(mode, func(t *testing.T) {
			s, tr, db := pacingFixture(t)
			body := `{` + batchPair + `,"start_interval_seconds":1800}`
			exec, _, err := s.prepareBatchPrintExecution(httptest.NewRequest("POST", "/", strings.NewReader(body)), 2)
			if err != nil || !s.batch.acquire() {
				t.Fatal(err)
			}
			defer s.batch.release()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var id int64
			post := func(path string, expected int) {
				t.Helper()
				rec := httptest.NewRecorder()
				s.mux.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
				if rec.Code != expected {
					t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
				}
			}
			result, err := s.runBatchPrint(ctx, exec, func(e map[string]any) error {
				switch e["event"] {
				case "job_created":
					id = mustNumericID(e["job"].(map[string]any)["id"])
				case "printer_wait":
					if id == 0 || e["serial"] != "01PFAILED" || len(tr.publishes) != 1 {
						t.Fatalf("wrong turn: %v", e)
					}
					if mode == "interrupted" {
						cancel()
						return nil
					}
					post("/api/model-versions/2/batch-print", 409)
					const route = "/api/model-print-jobs/%d/stop-pending"
					post(fmt.Sprintf(route, id+1), 409)
					post(fmt.Sprintf(route, id), 200)
					post(fmt.Sprintf(route, id), 200)
				}
				return nil
			})
			if mode == "cancelled" && (err != nil || result["cancelled_count"] != 1 || result["failed_count"] != 0 ||
				result["success_count"] != 1 || result["results"].([]map[string]any)[1]["cancelled"] != true) {
				t.Fatalf("%v %v", result, err)
			}
			if mode == "interrupted" && err != context.Canceled {
				t.Fatal(err)
			}
			var status, first, second string
			if err := db.QueryRow(`SELECT j.status,a.status,b.status FROM model_print_jobs j
   JOIN model_print_job_items a ON j.id=a.job_id AND a.serial='01POK'
   JOIN model_print_job_items b ON j.id=b.job_id AND b.serial='01PFAILED'
   WHERE j.id=?`, id).Scan(&status, &first, &second); err != nil {
				t.Fatal(err)
			}
			if status != mode || first != "ok" || second != mode || len(tr.publishes) != 1 || len(tr.uploads) != 1 {
				t.Fatalf("%s %s %s", status, first, second)
			}
		})
	}
}

// A printer that went offline during the countdown must not receive a file.
func TestBatchRevalidatesAfterWait(t *testing.T) {
	s, tr, db := pacingFixture(t)
	exec, _, err := s.prepareBatchPrintExecution(httptest.NewRequest("POST", "/", strings.NewReader(`{`+batchPair+`,"start_interval_seconds":1}`)), 2)
	if err != nil || !s.batch.acquire() {
		t.Fatal(err)
	}
	defer s.batch.release()
	result, err := s.runBatchPrint(t.Context(), exec, func(event map[string]any) error {
		if event["event"] == "printer_wait" {
			_, err := db.Exec(`UPDATE printers SET online=0 WHERE serial='01PFAILED'`)
			return err
		}
		return nil
	})
	if err != nil || result["failed_count"] != 1 || len(tr.uploads) != 1 || len(tr.publishes) != 1 {
		t.Fatalf("unexpected dispatch after going offline: %v %v", result, err)
	}
}
