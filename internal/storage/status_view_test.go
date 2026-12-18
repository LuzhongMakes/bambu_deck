package storage

import "testing"

func TestFailedJobLabelIsDistinctFromHMS(t *testing.T) {
	status := jobStatus("FAILED")
	if status["state"] != "error" || status["label"] != "打印失败" {
		t.Fatalf("unexpected failed status: %#v", status)
	}
}

func TestBuildPrinterViewUsesOnlyMatchingCloudTask(t *testing.T) {
	printer := printerSnapshot{
		Serial: "01PTEST", Name: "测试机", Model: "P1S", Online: true, PrintStatus: "RUNNING",
		LastStatusPayload: map[string]any{
			"print": map[string]any{"gcode_state": "RUNNING", "task_id": "task-new", "subtask_name": "MQTT 名称"},
			"bambu_deck_cloud_task": map[string]any{
				"serial": "01PTEST", "active": true, "task_id": "task-new", "name": "云端当前模型",
				"thumbnail_url": "https://example.test/current.png", "start_time": "2026-07-24T01:00:00Z",
			},
		},
	}
	view := buildPrinterView(printer)
	job := view["job"].(map[string]any)
	if job["name"] != "云端当前模型" || job["thumbnail_url"] != "https://example.test/current.png" {
		t.Fatalf("unexpected matching cloud task: %#v", job)
	}
	if job["started_at"] != "2026-07-24T01:00:00Z" || job["started_at_source"] != "cloud_api" {
		t.Fatalf("cloud task start time missing: %#v", job)
	}
	printer.LastStatusPayload["print"].(map[string]any)["gcode_start_time"] = "1784858400"
	job = buildPrinterView(printer)["job"].(map[string]any)
	if job["started_at"] != "2026-07-24T02:00:00Z" || job["started_at_source"] != "mqtt" {
		t.Fatalf("MQTT start time should take priority: %#v", job)
	}
	delete(printer.LastStatusPayload["print"].(map[string]any), "gcode_start_time")
	printer.LastStatusPayload["bambu_deck_cloud_task"].(map[string]any)["task_id"] = "task-old"
	job = buildPrinterView(printer)["job"].(map[string]any)
	if job["name"] != "MQTT 名称" || job["thumbnail_url"] != "" {
		t.Fatalf("stale cloud task was used: %#v", job)
	}
}
