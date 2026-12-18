package cloud

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendCodeUsesChinaEndpointsAndBambuHeaders(t *testing.T) {
	requests := []struct {
		path string
		body map[string]any
	}{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-BBL-Client-Name") != "OrcaSlicer" || r.Header.Get("X-BBL-Language") != "zh-CN" {
			t.Fatalf("missing Bambu headers: %#v", r.Header)
		}
		payload := map[string]any{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		requests = append(requests, struct {
			path string
			body map[string]any
		}{r.URL.Path, payload})
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	client := NewHTTPClient(server.URL)
	if err := client.SendCode(context.Background(), "13800138000"); err != nil {
		t.Fatal(err)
	}
	if err := client.SendCode(context.Background(), "user@example.com"); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 || requests[0].path != "/v1/user-service/user/sendsmscode" || requests[0].body["phone"] != "13800138000" {
		t.Fatalf("unexpected phone request: %#v", requests)
	}
	if requests[1].path != "/v1/user-service/user/sendemail/code" || requests[1].body["email"] != "user@example.com" {
		t.Fatalf("unexpected email request: %#v", requests)
	}
}

func TestLoginAndFetchPrinters(t *testing.T) {
	tokenPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"username":"u_42"}`))
	token := "header." + tokenPayload + ".signature"
	loginPayloads := []map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/user-service/user/login":
			payload := map[string]any{}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			loginPayloads = append(loginPayloads, payload)
			_, _ = fmt.Fprintf(w, `{"accessToken":%q,"refreshToken":"refresh","expiresIn":3600}`, token)
		case "/v1/iot-service/api/user/bind":
			if r.Header.Get("Authorization") != "Bearer "+token {
				t.Fatalf("unexpected authorization header: %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"devices":[{"dev_id":"01ptest","dev_name":"客厅","dev_product_name":"P1S","dev_access_code":"code","online":true,"print_status":"IDLE","nozzle_diameter":0.4,"nozzle_type":"hardened_steel"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := NewHTTPClient(server.URL)
	login, err := client.LoginWithCode(context.Background(), "13800138000", "123456")
	if err != nil || login.Session == nil {
		t.Fatalf("login failed: %#v %v", login, err)
	}
	if login.Session.UID != 42 || login.Session.AccessToken != token || login.Message != "登录成功" {
		t.Fatalf("unexpected login result: %#v", login)
	}
	passwordLogin, err := client.LoginWithPassword(context.Background(), "user@example.com", "password")
	if err != nil || passwordLogin.Session == nil || len(loginPayloads) != 2 {
		t.Fatalf("password login failed: %#v payloads=%#v err=%v", passwordLogin, loginPayloads, err)
	}
	if loginPayloads[0]["code"] != "123456" || loginPayloads[1]["password"] != "password" || loginPayloads[1]["apiError"] != "" {
		t.Fatalf("unexpected login payloads: %#v", loginPayloads)
	}
	printers, err := client.FetchPrinters(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	if len(printers) != 1 || printers[0].Serial != "01PTEST" || printers[0].Name != "客厅" || printers[0].NozzleDiameter == nil || *printers[0].NozzleDiameter != 0.4 {
		t.Fatalf("unexpected printers: %#v", printers)
	}
	if !strings.Contains(fmt.Sprint(printers[0].CloudBind), "bambu_deck_cloud_name") {
		t.Fatalf("cloud bind metadata missing: %#v", printers[0].CloudBind)
	}
}

func TestFetchCurrentPrintsNormalizesMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/iot-service/api/user/print" || r.URL.Query().Get("force") != "true" {
			t.Fatalf("unexpected request: %s", r.URL.String())
		}
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Fatalf("unexpected authorization header")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"devices":[{"dev_id":"01ptest","task_id":"task-7","profile_id":"profile-4","task_name":"拼豆笔","thumbnail":{"url":"https://example.test/plate_4.png"},"prediction":3661,"filaments":[{"type":"PETG","used_g":"12.6","used_m":"4.16"}]}]}`))
	}))
	defer server.Close()

	tasks, err := NewHTTPClient(server.URL).FetchCurrentPrints(context.Background(), "token", nil)
	if err != nil {
		t.Fatal(err)
	}
	task := tasks["01PTEST"]
	if task["thumbnail_url"] != "https://example.test/plate_4.png" || task["name"] != "拼豆笔" {
		t.Fatalf("unexpected task: %#v", task)
	}
	usage := task["filament_usage"].(map[string]any)
	if usage["weight_label"] != "12.6g" || usage["length_label"] != "4.16m" {
		t.Fatalf("unexpected usage: %#v", usage)
	}
	if !TaskMatchesPrint(task, map[string]any{"task_id": "task-7"}) || TaskMatchesPrint(task, map[string]any{"task_id": "task-old", "profile_id": "profile-4"}) {
		t.Fatalf("task identity matching failed")
	}
}

func TestFetchCurrentPrintsFallsBackToHistoryIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/iot-service/api/user/print":
			_, _ = w.Write([]byte(`{"devices":[{"dev_id":"01ptest","dev_online":true}]}`))
		case "/v1/user-service/my/tasks":
			_, _ = w.Write([]byte(`{"total":2,"hits":[{"id":"task-7","deviceId":"01ptest","designTitle":"真实任务名","title":"0.16mm 层高","startTime":"2026-07-24T08:11:50Z"},{"id":"task-old","deviceId":"01ptest","designTitle":"旧任务"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	tasks, err := NewHTTPClient(server.URL).FetchCurrentPrints(context.Background(), "token", nil)
	if err != nil {
		t.Fatal(err)
	}
	task := tasks["01PTEST"]
	if task["task_id"] != "task-7" || task["name"] != "真实任务名" || task["start_time"] != "2026-07-24T08:11:50Z" {
		t.Fatalf("history fallback missing: %#v", task)
	}
}

func TestFetchCurrentPrintsUsesMatchingProfilePlateForMissingDetails(t *testing.T) {
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.String())
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/iot-service/api/user/print":
			_, _ = w.Write([]byte(`{"devices":[{"dev_id":"01ptest","task_id":"task-7","profile_id":"profile-4","model_id":"model-2","plate_index":4}]}`))
		case "/v1/iot-service/api/user/profile/profile-4":
			_, _ = w.Write([]byte(`{"context":{"plates":[{"index":1,"thumbnail":{"url":"https://example.test/wrong.png"}},{"index":4,"thumbnail":{"url":"https://example.test/plate_4.png"},"prediction":600,"filaments":[{"type":"PETG","used_g":"3.2","used_m":"1.1"}]}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	tasks, err := NewHTTPClient(server.URL).FetchCurrentPrints(context.Background(), "token", nil)
	if err != nil {
		t.Fatal(err)
	}
	task := tasks["01PTEST"]
	if task["thumbnail_url"] != "https://example.test/plate_4.png" || task["detail_source"] != "bambu-cloud-profile" {
		t.Fatalf("unexpected enriched task: %#v requests=%#v", task, requests)
	}
	if len(requests) != 2 || !strings.Contains(requests[1], "model_id=model-2") {
		t.Fatalf("unexpected profile requests: %#v", requests)
	}
}

func TestTaskHistoryFirmwareAndRenameRequests(t *testing.T) {
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.String())
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/user-service/my/tasks":
			_, _ = w.Write([]byte(`{"total":1,"hits":[{"id":"task-1","deviceId":"01PTEST","title":"历史模型","cover":"https://example.test/history.png","costTime":300}]}`))
		case "/v1/iot-service/api/user/device/version":
			_, _ = w.Write([]byte(`{"devices":[{"dev_id":"01PTEST","version":"01.07.00.00","firmware":[{"version":"01.08.00.00","description":"修复"}],"ams":[{"id":"0","sw_ver":"00.00.06.49","hw_ver":"AMS08","tag_uid":"must-not-leak","tray":[{"id":"0","tray_uuid":"must-not-leak"},{"id":"1"}]}]}]}`))
		case "/v1/iot-service/api/user/device/info":
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["dev_id"] != "01PTEST" || body["name"] != "新名称" {
				t.Fatalf("unexpected rename body: %#v", body)
			}
			_, _ = w.Write([]byte(`{"message":"success"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := NewHTTPClient(server.URL)
	history, err := client.FetchTasks(context.Background(), "token", "01ptest", "cursor", 25)
	if err != nil || history.Total != 1 || history.Tasks[0]["serial"] != "01PTEST" {
		t.Fatalf("unexpected history: %#v %v", history, err)
	}
	firmware, err := client.FetchFirmware(context.Background(), "token", "01ptest")
	if err != nil || firmware["current_version"] != "01.07.00.00" {
		t.Fatalf("unexpected firmware: %#v %v", firmware, err)
	}
	ams := firmware["ams"].([]map[string]any)
	if len(ams) != 1 || ams[0]["software_version"] != "00.00.06.49" || ams[0]["hardware_version"] != "AMS08" || ams[0]["tray_count"] != 2 {
		t.Fatalf("unexpected AMS summary: %#v", ams)
	}
	if strings.Contains(fmt.Sprintf("%v", firmware), "must-not-leak") {
		t.Fatalf("raw AMS identifiers leaked: %#v", firmware)
	}
	if err := client.UpdateDeviceName(context.Background(), "token", "01ptest", "新名称"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(requests[0], "deviceId=01PTEST") || !strings.Contains(requests[0], "after=cursor") || !strings.HasPrefix(requests[2], "PATCH ") {
		t.Fatalf("unexpected requests: %#v", requests)
	}
}

func TestLoginPreservesLargeUIDFromPreference(t *testing.T) {
	const expectedUID int64 = 2123456789012345678
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/user-service/user/login":
			_, _ = w.Write([]byte(`{"accessToken":"opaque-token","expiresIn":3600}`))
		case "/v1/design-user-service/my/preference":
			_, _ = w.Write([]byte(`{"uid":2123456789012345678}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	login, err := NewHTTPClient(server.URL).LoginWithCode(context.Background(), "13800138000", "123456")
	if err != nil || login.Session == nil {
		t.Fatalf("login failed: %#v %v", login, err)
	}
	if login.Session.UID != expectedUID || login.Session.Username != "u_2123456789012345678" {
		t.Fatalf("large UID lost precision: %#v", login.Session)
	}
}

func TestUsernameFromJWTPreservesCloudIdentity(t *testing.T) {
	tokenPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"username":"u_2123456789012345678"}`))
	token := "header." + tokenPayload + ".signature"
	if username := UsernameFromJWT(token); username != "u_2123456789012345678" {
		t.Fatalf("unexpected username: %q", username)
	}
	if uid := uidFromJWT(token); uid != 2123456789012345678 {
		t.Fatalf("unexpected uid: %d", uid)
	}
}

func TestInt64ValueRejectsLossyRepresentations(t *testing.T) {
	if value := int64Value("2.1234567890123457e+18"); value != 0 {
		t.Fatalf("scientific notation was partially parsed: %d", value)
	}
	if value := int64Value(float64(2123456789012345678)); value != 0 {
		t.Fatalf("unsafe float UID was accepted: %d", value)
	}
}
