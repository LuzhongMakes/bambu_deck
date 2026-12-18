package cloud

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func reprintableTask() TaskInfo {
	return TaskInfo{
		"task_id": "task-1", "name": "历史模型", "model_id": "model-1", "profile_id": "12345",
		"thumbnail_url": "https://example.test/history.png",
		"plate_index":   4, "bed_type": "textured_plate", "reprintable": true, "use_ams": true,
		"ams_mapping":  []int{1, 3},
		"ams_mapping2": []map[string]any{{"amsId": 0, "slotId": 1}, {"amsId": 0, "slotId": 3}},
		"ams_detail_mapping": []map[string]any{
			{"ams": 1, "filamentType": "PLA", "filamentId": "GFA00"},
			{"ams": 3, "filamentType": "PETG", "filamentId": "GFG00"},
		},
		"filament_setting_ids":        []string{"GFA00", "GFG00"},
		"enable_filament_dynamic_map": 1,
		"match_filament_mode":         "auto",
	}
}

func TestReprintTaskPreviewDoesNotUseNetwork(t *testing.T) {
	preview, err := ReprintTaskPreview(reprintableTask(), "01ptest1234")
	if err != nil {
		t.Fatal(err)
	}
	if preview["plate_index"] != 4 || preview["target_serial_hint"] != "01P****1234" || preview["cover_available"] != true {
		t.Fatalf("unexpected preview: %#v", preview)
	}
}

func TestReprintTaskPostsExpectedPayload(t *testing.T) {
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/user-service/my/task" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer cloud-token" {
			t.Fatalf("missing cloud authorization")
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"taskId":"new-task","accessToken":"must-not-leak"}`))
	}))
	defer server.Close()

	result, err := NewHTTPClient(server.URL).ReprintTask(context.Background(), "cloud-token", reprintableTask(), "01ptest1234", map[string]any{
		"use_ams": false, "ams_mapping": []int{}, "bed_leveling": true, "timelapse": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if payload["deviceId"] != "01PTEST1234" || payload["profileId"] != float64(12345) || payload["cover"] != "https://example.test/history.png" || payload["plateIndex"] != float64(4) {
		t.Fatalf("unexpected payload: %#v", payload)
	}
	if payload["useAms"] != true || !reflect.DeepEqual(payload["amsMapping"], []any{float64(1), float64(3)}) || payload["bedType"] != "textured_plate" {
		t.Fatalf("historical print settings were not preserved: %#v", payload)
	}
	if !reflect.DeepEqual(payload["amsMapping2"], []any{map[string]any{"amsId": float64(0), "slotId": float64(1)}, map[string]any{"amsId": float64(0), "slotId": float64(3)}}) {
		t.Fatalf("structured AMS mapping missing: %#v", payload)
	}
	if !reflect.DeepEqual(payload["filamentSettingIds"], []any{"GFA00", "GFG00"}) || payload["enableFilamentDynamicMap"] != float64(1) || payload["matchFilamentMode"] != "auto" {
		t.Fatalf("filament matching context missing: %#v", payload)
	}
	if payload["bedLeveling"] != true || payload["timelapse"] != true {
		t.Fatalf("print preparation options were not applied: %#v", payload)
	}
	if result["accessToken"] != "[redacted]" {
		t.Fatalf("sensitive response was not redacted: %#v", result)
	}
}

func TestResolveReprintTaskContextRecoversDamagedAMSMapping(t *testing.T) {
	damaged := reprintableTask()
	damaged["task_id"] = "task-new"
	damaged["ams_mapping"] = []int{0}
	damaged["ams_mapping2"] = []map[string]any{{"amsId": 255, "slotId": 255}}
	damaged["ams_detail_mapping"] = []map[string]any{{"ams": 0}}
	complete := reprintableTask()
	complete["task_id"] = "task-original"
	resolved, err := ResolveReprintTaskContext(damaged, []TaskInfo{damaged, complete})
	if err != nil {
		t.Fatal(err)
	}
	if resolved["task_id"] != "task-new" || resolved["ams_context_recovered"] != true || !reflect.DeepEqual(resolved["ams_mapping"], []int{1, 3}) {
		t.Fatalf("damaged context was not recovered: %#v", resolved)
	}
}

func TestResolveReprintTaskContextRejectsMissingRecovery(t *testing.T) {
	damaged := reprintableTask()
	damaged["ams_mapping2"] = []map[string]any{{"amsId": 255, "slotId": 255}, {"amsId": 255, "slotId": 255}}
	if _, err := ResolveReprintTaskContext(damaged, []TaskInfo{damaged}); err == nil {
		t.Fatal("damaged AMS context was accepted")
	}
}

func TestReprintTaskRejectsIncompleteHistory(t *testing.T) {
	task := reprintableTask()
	task["profile_id"] = ""
	if _, err := ReprintTaskPreview(task, "01PTEST1234"); err == nil {
		t.Fatal("missing profile was accepted")
	}
	task = reprintableTask()
	task["profile_id"] = "not-a-number"
	if _, err := ReprintTaskPreview(task, "01PTEST1234"); err == nil {
		t.Fatal("non-numeric profile was accepted")
	}
	task = reprintableTask()
	task["thumbnail_url"] = ""
	if _, err := ReprintTaskPreview(task, "01PTEST1234"); err == nil {
		t.Fatal("missing cover was accepted")
	}
	task = reprintableTask()
	task["reprintable"] = false
	if _, err := ReprintTaskPreview(task, "01PTEST1234"); err == nil {
		t.Fatal("non-reprintable history was accepted")
	}
}
