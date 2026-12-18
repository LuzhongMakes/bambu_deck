package cloud

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCloudReadonlyCapabilitiesAndRedaction(t *testing.T) {
	requests := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.String())
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/iot-service/api/user/device/info":
			_, _ = w.Write([]byte(`{"dev_id":"01PTEST","dev_access_code":"secret-code","name":"测试机"}`))
		case "/v1/iot-service/api/user/ttcode":
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["dev_id"] != "01PTEST" {
				t.Fatalf("unexpected ttcode body: %#v", body)
			}
			_, _ = w.Write([]byte(`{"ttcode":"ABC123456789XYZ","authkey":"auth-secret","passwd":"video-password","region":"cn","type":"tutk","streams":[{"channel":0}]}`))
		case "/v1/iot-service/api/user/notification":
			_, _ = w.Write([]byte(`{"notifications":[{"id":1,"accessToken":"secret-token"}]}`))
		case "/v1/iot-service/api/slicer/setting":
			_, _ = w.Write([]byte(`{"settings":[{"id":"setting-1"}]}`))
		case "/v1/iot-service/api/slicer/resource":
			_, _ = w.Write([]byte(`{"resources":[{"type":"plugin"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client := NewHTTPClient(server.URL)

	device, err := client.FetchDeviceInfo(context.Background(), "token", "01ptest")
	if err != nil || device["dev_access_code"] != "[redacted]" {
		t.Fatalf("device info was not redacted: %#v %v", device, err)
	}
	camera, err := client.FetchCameraCredentials(context.Background(), "token", "01ptest")
	if err != nil || camera["available"] != true || camera["ttcode_hint"] != "ABC********9XYZ" || camera["has_authkey"] != true {
		t.Fatalf("unexpected camera summary: %#v %v", camera, err)
	}
	if strings.Contains(strings.ToLower(toJSON(camera)), "auth-secret") || strings.Contains(strings.ToLower(toJSON(camera)), "video-password") {
		t.Fatalf("camera secrets leaked: %#v", camera)
	}
	notifications, err := client.FetchNotifications(context.Background(), "token", "upload", true)
	if err != nil || !strings.Contains(toJSON(notifications), "[redacted]") {
		t.Fatalf("unexpected notifications: %#v %v", notifications, err)
	}
	if _, err := client.FetchSlicerSettings(context.Background(), "token", "01.09", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := client.FetchSlicerResources(context.Background(), "token", "slicer/plugins/cloud", "01.09"); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(requests, "\n")
	for _, expected := range []string{"device_id=01PTEST", "action=upload", "unread=true", "version=01.09", "type=slicer%2Fplugins%2Fcloud"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("missing %q in requests:\n%s", expected, joined)
		}
	}
}

func toJSON(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
