package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"bambu-deck-go/internal/printers"
)

type commanderCall struct {
	Session printers.MQTTSession
	Serial  string
	Payload map[string]any
}

type fakeCommander struct {
	mu           sync.Mutex
	fastCalls    []commanderCall
	publishCalls []commanderCall
	fetchCalls   []commanderCall
	fastResults  []printers.Result
	results      []printers.Result
	fetchResults []printers.Result
	fetchStarted chan struct{}
	fetchRelease chan struct{}
}

func (f *fakeCommander) FetchStatus(_ context.Context, session printers.MQTTSession, serial string) printers.Result {
	f.mu.Lock()
	f.fetchCalls = append(f.fetchCalls, commanderCall{Session: session, Serial: serial})
	result := popCommanderResult(&f.fetchResults, printers.Result{OK: false, Serial: serial, Source: session.Source, Error: "no fake status"})
	started := f.fetchStarted
	release := f.fetchRelease
	f.mu.Unlock()
	if started != nil {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	if release != nil {
		<-release
	}
	return result
}

type fakeBatchCommander struct {
	*fakeCommander
	batchCalls   [][]string
	batchResults map[string]printers.Result
}

func (f *fakeBatchCommander) FetchStatuses(_ context.Context, _ printers.MQTTSession, serials []string) map[string]printers.Result {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.batchCalls = append(f.batchCalls, append([]string(nil), serials...))
	return f.batchResults
}

func (f *fakeCommander) PublishFast(_ context.Context, session printers.MQTTSession, serial string, payload map[string]any) printers.Result {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fastCalls = append(f.fastCalls, commanderCall{Session: session, Serial: serial, Payload: payload})
	return popCommanderResult(&f.fastResults, printers.Result{OK: true, Serial: serial, Source: session.Source, Payload: payload})
}

func (f *fakeCommander) Publish(_ context.Context, session printers.MQTTSession, serial string, payload map[string]any) printers.Result {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.publishCalls = append(f.publishCalls, commanderCall{Session: session, Serial: serial, Payload: payload})
	return popCommanderResult(&f.results, printers.Result{OK: true, Serial: serial, Source: session.Source, Payload: payload})
}

func (f *fakeCommander) fetchCallSnapshot() []commanderCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]commanderCall(nil), f.fetchCalls...)
}

func popCommanderResult(values *[]printers.Result, fallback printers.Result) printers.Result {
	if len(*values) == 0 {
		return fallback
	}
	result := (*values)[0]
	*values = (*values)[1:]
	return result
}

func TestCloudOnlyLightUsesCloudFastCommander(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, false)
	commander := &fakeCommander{fastResults: []printers.Result{{OK: true, Serial: "01PCONTROL", Source: "cloud"}}}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath, BambuCNMQTTURL: "mqtts://cn.mqtt.bambulab.com:8883"}, nil, commander)
	req := httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/command/light-on", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(commander.fastCalls) != 1 || commander.fastCalls[0].Session.Source != "cloud" || commander.fastCalls[0].Session.Username != "u_7" {
		t.Fatalf("light did not use cloud fast session: %#v", commander.fastCalls)
	}
	systemPayload := commander.fastCalls[0].Payload["system"].(map[string]any)
	if systemPayload["command"] != "ledctrl" || systemPayload["led_mode"] != "on" {
		t.Fatalf("unexpected light payload: %#v", systemPayload)
	}
}

func TestCloudOnlyPauseResumeAndStopUseCloudCommander(t *testing.T) {
	for _, test := range []struct {
		command string
		fast    bool
	}{
		{command: "pause", fast: true},
		{command: "resume", fast: true},
		{command: "stop", fast: false},
	} {
		t.Run(test.command, func(t *testing.T) {
			appRoot, dbPath := createPrinterControlFixture(t, false)
			commander := &fakeCommander{}
			srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath, BambuCNMQTTURL: "mqtts://cn.mqtt.bambulab.com:8883"}, nil, commander)
			req := httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/command/"+test.command, nil)
			rec := httptest.NewRecorder()
			srv.mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
			}
			calls := commander.publishCalls
			if test.fast {
				calls = commander.fastCalls
			}
			if len(calls) != 1 || calls[0].Session.Source != "cloud" || calls[0].Session.Username != "u_7" {
				t.Fatalf("%s did not use cloud MQTT: %#v", test.command, calls)
			}
			printPayload := calls[0].Payload["print"].(map[string]any)
			if printPayload["sequence_id"] != "0" || printPayload["command"] != test.command {
				t.Fatalf("unexpected %s payload: %#v", test.command, printPayload)
			}
		})
	}
}

func TestControlCommandsKeepLocalPriority(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, true)
	commander := &fakeCommander{}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath, BambuCNMQTTURL: "mqtts://cn.mqtt.bambulab.com:8883"}, nil, commander)
	req := httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/command/pause", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(commander.fastCalls) != 1 || commander.fastCalls[0].Session.Source != "local" {
		t.Fatalf("local control priority changed: status=%d calls=%#v", rec.Code, commander.fastCalls)
	}
}

func TestAxisControlUsesFixedPayloadAndLocalPriority(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, true)
	commander := &fakeCommander{}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath, BambuCNMQTTURL: "mqtts://cn.mqtt.bambulab.com:8883"}, nil, commander)
	req := httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/axis-control", bytes.NewBufferString(`{"axis":"Z","distance":-10}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(commander.fastCalls) != 1 {
		t.Fatalf("expected axis command, status=%d body=%s calls=%#v", rec.Code, rec.Body.String(), commander.fastCalls)
	}
	if commander.fastCalls[0].Session.Source != "local" {
		t.Fatalf("axis command did not keep local priority: %#v", commander.fastCalls[0])
	}
	printPayload := commander.fastCalls[0].Payload["print"].(map[string]any)
	if printPayload["sequence_id"] != "0" || printPayload["command"] != "gcode_line" || !strings.Contains(printPayload["param"].(string), "G1 Z-10.0 F900\n") {
		t.Fatalf("unexpected axis payload: %#v", printPayload)
	}
}

func TestAxisControlCloudFallbackAndHome(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, false)
	commander := &fakeCommander{}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath, BambuCNMQTTURL: "mqtts://cn.mqtt.bambulab.com:8883"}, nil, commander)
	req := httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/axis-control", bytes.NewBufferString(`{"axis":"HOME"}`))
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(commander.fastCalls) != 1 || commander.fastCalls[0].Session.Source != "cloud" {
		t.Fatalf("home did not use cloud fallback: status=%d body=%s calls=%#v", rec.Code, rec.Body.String(), commander.fastCalls)
	}
	printPayload := commander.fastCalls[0].Payload["print"].(map[string]any)
	if printPayload["param"] != "G28\n" {
		t.Fatalf("unexpected home payload: %#v", printPayload)
	}
}

func TestAxisControlRejectsBusyAndInvalidDistance(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, true)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE printers SET print_status='RUNNING', last_status_json='{"print":{"gcode_state":"RUNNING"}}' WHERE serial='01PCONTROL'`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath}, nil, &fakeCommander{})
	req := httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/axis-control", bytes.NewBufferString(`{"axis":"X","distance":1}`))
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("busy printer should be rejected: %d %s", rec.Code, rec.Body.String())
	}

	appRoot, dbPath = createPrinterControlFixture(t, true)
	srv = newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath}, nil, &fakeCommander{})
	req = httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/axis-control", bytes.NewBufferString(`{"axis":"X","distance":2}`))
	rec = httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid distance should be rejected: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAxisControlAllowsFailedAndUnknownNonActiveStates(t *testing.T) {
	for _, status := range []string{"FAILED", "FINISH", "UNKNOWN"} {
		printer := printers.Printer{Serial: "01PCONTROL", Model: "P1S", Online: true, PrintStatus: status, LastStatusPayload: map[string]any{"print": map[string]any{"gcode_state": status}}}
		if err := validateAxisControlPrinter(printer); err != nil {
			t.Fatalf("status %s should allow axis control: %v", status, err)
		}
	}
	paused := printers.Printer{Serial: "01PCONTROL", Model: "P1S", Online: true, PrintStatus: "PAUSE", LastStatusPayload: map[string]any{"print": map[string]any{"gcode_state": "PAUSE"}}}
	if err := validateAxisControlPrinter(paused); err == nil {
		t.Fatal("paused active print should reject axis control")
	}
}

func TestCloudSessionRepairsLegacyUIDFromAccessToken(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, false)
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"username":"u_2123456789012345678"}`))
	token := "header." + payload + ".signature"
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE cloud_session SET uid=2, username='u_2', access_token=?`, token); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE printer_cloud_bindings SET uid=2`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath, BambuCNMQTTURL: "mqtts://cn.mqtt.bambulab.com:8883"}, nil, &fakeCommander{})
	session, ok := srv.cloudSession()
	if !ok || session.Username != "u_2123456789012345678" {
		t.Fatalf("legacy cloud identity was not recovered: ok=%v session=%#v", ok, session)
	}
}

func TestLocalStatusRoutePersistsFreshSnapshot(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, true)
	commander := &fakeCommander{fetchResults: []printers.Result{{OK: true, Serial: "01PCONTROL", Source: "local", Host: "192.168.1.9", Payload: map[string]any{"print": map[string]any{"gcode_state": "RUNNING", "mc_percent": 33}}}}}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath}, nil, commander)
	req := httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/local-status", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	db, _ := sql.Open("sqlite", dbPath)
	defer db.Close()
	var host, status, statusJSON string
	var online, localEnabled int
	if err := db.QueryRow("SELECT host, online, print_status, local_mqtt_enabled, last_status_json FROM printers WHERE serial='01PCONTROL'").Scan(&host, &online, &status, &localEnabled, &statusJSON); err != nil {
		t.Fatal(err)
	}
	if host != "192.168.1.9" || online != 1 || status != "RUNNING" || localEnabled != 1 {
		t.Fatalf("status not persisted: %s %d %s %d", host, online, status, localEnabled)
	}
	var payload map[string]any
	_ = json.Unmarshal([]byte(statusJSON), &payload)
	if objectOrEmpty(payload["print"])["mc_percent"] != float64(33) {
		t.Fatalf("unexpected persisted payload: %#v", payload)
	}
}

func TestTemperatureUsesCloudFastAndRequiresTargetVerification(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, true)
	commander := &fakeCommander{
		fastResults: []printers.Result{
			{OK: true, Serial: "01PCONTROL", Source: "cloud"},
			{OK: true, Serial: "01PCONTROL", Source: "cloud"},
		},
		fetchResults: []printers.Result{{OK: true, Serial: "01PCONTROL", Source: "local", Payload: map[string]any{"print": map[string]any{"nozzle_target_temper": 220.0, "bed_target_temper": 65.0}}}},
	}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath, BambuCNMQTTURL: "mqtts://cn.mqtt.bambulab.com:8883"}, nil, commander)
	form := url.Values{"nozzle_temp": {"220"}, "bed_temp": {"65"}}
	req := httptest.NewRequest(http.MethodPost, "/api/printers/01PCONTROL/temperature", bytes.NewBufferString(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["ok"] != true || response["source"] != "cloud-fast" || len(commander.fastCalls) != 2 {
		t.Fatalf("unexpected temperature response/calls: %#v %#v", response, commander.fastCalls)
	}
	for _, call := range commander.fastCalls {
		if call.Session.Source != "cloud" || call.Payload["print"].(map[string]any)["sequence_id"] != "0" {
			t.Fatalf("temperature did not use cloud fast contract: %#v", call)
		}
	}
	if len(commander.fetchCalls) != 1 || commander.fetchCalls[0].Session.Source != "local" {
		t.Fatalf("temperature was not verified from fresh status: %#v", commander.fetchCalls)
	}
}

func TestAutomaticRefreshRetriesLocalMQTTAfterCooldown(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, false)
	commander := &fakeCommander{fetchResults: []printers.Result{
		{OK: false, Serial: "01PCONTROL", Source: "local", Error: "temporary local failure"},
		{OK: true, Serial: "01PCONTROL", Source: "cloud", Payload: map[string]any{"print": map[string]any{"gcode_state": "IDLE"}}},
		{OK: true, Serial: "01PCONTROL", Source: "cloud", Payload: map[string]any{"print": map[string]any{"gcode_state": "IDLE"}}},
		{OK: true, Serial: "01PCONTROL", Source: "local", Host: "192.168.1.8", Payload: map[string]any{"print": map[string]any{"gcode_state": "IDLE", "mc_percent": 0}}},
	}}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath}, nil, commander)
	printer, err := srv.commandPrinter("01PCONTROL")
	if err != nil {
		t.Fatal(err)
	}
	if result := srv.refreshPrinterStatus(context.Background(), printer); !result.OK || result.Source != "cloud" {
		t.Fatalf("initial local failure did not fall back to cloud: %#v", result)
	}
	db, _ := sql.Open("sqlite", dbPath)
	var offlineEvents int
	if err := db.QueryRow("SELECT COUNT(*) FROM events WHERE serial='01PCONTROL' AND message LIKE '%offline%'").Scan(&offlineEvents); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	if offlineEvents != 0 {
		t.Fatalf("local failure wrote transient offline event before cloud fallback: %d", offlineEvents)
	}
	printer, _ = srv.commandPrinter("01PCONTROL")
	if result := srv.refreshPrinterStatus(context.Background(), printer); !result.OK || result.Source != "cloud" {
		t.Fatalf("cooldown refresh did not stay on cloud: %#v", result)
	}
	calls := commander.fetchCallSnapshot()
	if len(calls) != 3 || calls[0].Session.Source != "local" || calls[1].Session.Source != "cloud" || calls[2].Session.Source != "cloud" {
		t.Fatalf("unexpected calls before retry: %#v", calls)
	}
	srv.localRetryMu.Lock()
	srv.localRetryAfter["01PCONTROL"] = time.Now().Add(-time.Second)
	srv.localRetryMu.Unlock()
	printer, _ = srv.commandPrinter("01PCONTROL")
	if result := srv.refreshPrinterStatus(context.Background(), printer); !result.OK || result.Source != "local" {
		t.Fatalf("local MQTT was not retried after cooldown: %#v", result)
	}
	printer, _ = srv.commandPrinter("01PCONTROL")
	if !printer.LocalMQTTEnabled {
		t.Fatal("successful automatic local retry did not restore local MQTT state")
	}
}

func TestLocalMQTTRetryBecomesFastAfterProcessSuccessAndDeduplicates(t *testing.T) {
	srv := &Server{
		localRetryAfter: map[string]time.Time{}, localEverConnected: map[string]bool{}, localRefreshInFlight: map[string]bool{},
	}
	if !srv.beginLocalMQTTAttempt("01PFAST", false) {
		t.Fatal("first local probe should start")
	}
	if srv.beginLocalMQTTAttempt("01PFAST", true) {
		t.Fatal("same serial started an overlapping local probe")
	}
	if cooldown := srv.recordLocalMQTTResult("01PFAST", true); cooldown != 0 {
		t.Fatalf("successful probe returned cooldown %s", cooldown)
	}
	if !srv.beginLocalMQTTAttempt("01PFAST", true) {
		t.Fatal("forced probe after success should start")
	}
	if cooldown := srv.recordLocalMQTTResult("01PFAST", false); cooldown != localMQTTFastRetryCooldown {
		t.Fatalf("expected fast retry %s, got %s", localMQTTFastRetryCooldown, cooldown)
	}
	if srv.beginLocalMQTTAttempt("01PFAST", false) {
		t.Fatal("probe started before fast retry cooldown expired")
	}
}

func TestLocalMQTTRetryUsesColdIntervalBeforeFirstProcessSuccess(t *testing.T) {
	srv := &Server{
		localRetryAfter: map[string]time.Time{}, localEverConnected: map[string]bool{}, localRefreshInFlight: map[string]bool{},
	}
	if !srv.beginLocalMQTTAttempt("01PCOLD", false) {
		t.Fatal("first local probe should start")
	}
	if cooldown := srv.recordLocalMQTTResult("01PCOLD", false); cooldown != localMQTTColdRetryCooldown {
		t.Fatalf("expected cold retry %s, got %s", localMQTTColdRetryCooldown, cooldown)
	}
}

func TestDashboardRefreshBatchesCloudOnlyPrintersIntoOneMQTTSession(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, false)
	db, _ := sql.Open("sqlite", dbPath)
	if _, err := db.Exec("UPDATE printers SET host='' WHERE serial='01PCONTROL'"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO printers VALUES ('01PSECOND','云端机器','P1S','second-code','生产','',1,'IDLE',0.4,'','',0,2,'cloud','{}','now')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO printer_cloud_bindings VALUES (7, '01PSECOND')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	base := &fakeCommander{}
	commander := &fakeBatchCommander{
		fakeCommander: base,
		batchResults: map[string]printers.Result{
			"01PCONTROL": {OK: true, Serial: "01PCONTROL", Source: "cloud", Host: "192.168.1.8", Payload: map[string]any{"print": map[string]any{"gcode_state": "IDLE"}}},
			"01PSECOND":  {OK: true, Serial: "01PSECOND", Source: "cloud", Host: "192.168.1.9", Payload: map[string]any{"print": map[string]any{"gcode_state": "RUNNING"}}},
		},
	}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath, BambuCNMQTTURL: "mqtts://cn.mqtt.bambulab.com:8883"}, nil, commander)
	srv.runDashboardRefresh("生产")

	if len(commander.batchCalls) != 1 || !reflect.DeepEqual(commander.batchCalls[0], []string{"01PCONTROL", "01PSECOND"}) {
		t.Fatalf("cloud-only printers did not share one batch: %#v", commander.batchCalls)
	}
	if len(base.fetchCallSnapshot()) != 0 {
		t.Fatalf("cloud-only batch unexpectedly opened per-printer sessions: %#v", base.fetchCallSnapshot())
	}
	db, _ = sql.Open("sqlite", dbPath)
	defer db.Close()
	rows, err := db.Query("SELECT serial, host, online, last_status_source FROM printers ORDER BY serial")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	persisted := map[string][]any{}
	for rows.Next() {
		var serial, host, source string
		var online int
		if err := rows.Scan(&serial, &host, &online, &source); err != nil {
			t.Fatal(err)
		}
		persisted[serial] = []any{host, online, source}
	}
	if !reflect.DeepEqual(persisted["01PCONTROL"], []any{"192.168.1.8", 1, "page-cloud-batch"}) || !reflect.DeepEqual(persisted["01PSECOND"], []any{"192.168.1.9", 1, "page-cloud-batch"}) {
		t.Fatalf("batch results were not persisted: %#v", persisted)
	}
}

func TestDashboardRefreshDeduplicatesActiveGroupAndFiltersPrinters(t *testing.T) {
	appRoot, dbPath := createPrinterControlFixture(t, true)
	db, _ := sql.Open("sqlite", dbPath)
	if _, err := db.Exec(`INSERT INTO printers VALUES ('01POTHER','其他组','P1S','access-code','其他','192.168.1.20',1,'IDLE',0.4,'hardened_steel','',1,2,'local','{}','now')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO printer_cloud_bindings VALUES (7, '01POTHER')`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	commander := &fakeCommander{fetchStarted: started, fetchRelease: release}
	srv := newServerWithDependencies(Config{AppRoot: appRoot, DatabasePath: dbPath, PageRefreshWorkers: 1}, nil, commander)
	requestRefresh := func() map[string]any {
		req := httptest.NewRequest(http.MethodPost, "/api/dashboard/refresh?group=%E7%94%9F%E4%BA%A7", nil)
		rec := httptest.NewRecorder()
		srv.mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("refresh failed: %d %s", rec.Code, rec.Body.String())
		}
		var response map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response
	}
	first := requestRefresh()
	if first["scheduled"] != true || first["count"] != float64(1) {
		t.Fatalf("unexpected first refresh: %#v", first)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("background refresh did not start")
	}
	second := requestRefresh()
	if second["scheduled"] != false || second["count"] != float64(1) {
		t.Fatalf("active group was not deduplicated: %#v", second)
	}
	close(release)
	deadline := time.Now().Add(time.Second)
	for srv.dashboardRefreshActive("生产") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	calls := commander.fetchCallSnapshot()
	if len(calls) != 2 || calls[0].Serial != "01PCONTROL" || calls[1].Serial != "01PCONTROL" || calls[0].Session.Source != "local" || calls[1].Session.Source != "cloud" {
		t.Fatalf("refresh ignored group/account filtering or duplicated calls: %#v", calls)
	}
}

func createPrinterControlFixture(t *testing.T, localEnabled bool) (string, string) {
	t.Helper()
	appRoot := t.TempDir()
	dbPath := filepath.Join(appRoot, "data", "bambu_deck.sqlite3")
	if err := ensureParentDir(dbPath); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	localValue := 0
	if localEnabled {
		localValue = 1
	}
	for _, stmt := range []string{
		`CREATE TABLE cloud_session (uid INTEGER PRIMARY KEY, username TEXT, display_name TEXT NOT NULL DEFAULT '', access_token TEXT, saved_at TEXT)`,
		`CREATE TABLE printer_cloud_bindings (uid INTEGER, serial TEXT, PRIMARY KEY(uid, serial))`,
		`CREATE TABLE printers (serial TEXT PRIMARY KEY, name TEXT, model TEXT, access_code TEXT, machine_group TEXT, host TEXT, online INTEGER, print_status TEXT, nozzle_diameter REAL, nozzle_type TEXT, bed_type TEXT NOT NULL DEFAULT '', local_mqtt_enabled INTEGER, sort_order INTEGER, last_status_source TEXT, last_status_json TEXT, updated_at TEXT)`,
		`CREATE TABLE events (id INTEGER PRIMARY KEY AUTOINCREMENT, serial TEXT, kind TEXT, message TEXT, payload_json TEXT, created_at TEXT)`,
		`CREATE TABLE storage_file_cache (serial TEXT, source TEXT, files_json TEXT, last_read_at TEXT, last_error TEXT, PRIMARY KEY(serial, source))`,
		`INSERT INTO cloud_session (uid, username, access_token, saved_at) VALUES (7, 'u_7', 'cloud-token', 'now')`,
		`INSERT INTO printer_cloud_bindings VALUES (7, '01PCONTROL')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO printers VALUES ('01PCONTROL','控制机','P1S','access-code','生产','192.168.1.8',1,'IDLE',0.4,'hardened_steel','',?,1,'local','{"print":{"gcode_state":"IDLE"}}','now')`, localValue); err != nil {
		t.Fatal(err)
	}
	return appRoot, dbPath
}

func ensureParentDir(path string) error {
	return os.MkdirAll(filepath.Dir(path), 0o700)
}
