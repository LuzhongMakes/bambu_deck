package cloud

import (
	"reflect"
	"testing"
)

func TestNormalizeTaskHistoryPreservesAMSReprintContext(t *testing.T) {
	history := NormalizeTaskHistory(map[string]any{
		"total": float64(1),
		"hits": []any{map[string]any{
			"id": "task-1", "deviceId": "01ptest", "modelId": "model-1", "profileId": float64(12345),
			"plateIndex": float64(4), "useAms": true, "amsMapping": []any{float64(1), float64(3)},
			"amsMapping2": []any{map[string]any{"amsId": float64(0), "slotId": float64(1)}, map[string]any{"amsId": float64(0), "slotId": float64(3)}},
			"amsDetailMapping": []any{
				map[string]any{"ams": float64(1), "filamentId": "GFA00", "filamentType": "PLA"},
				map[string]any{"ams": float64(3), "filamentId": "GFG00", "filamentType": "PETG"},
			},
			"filamentSettingIds": []any{"GFA00", "GFG00"}, "enableFilamentDynamicMap": float64(1), "matchFilamentMode": "auto",
		}},
	})
	if len(history.Tasks) != 1 {
		t.Fatalf("unexpected history: %#v", history)
	}
	task := history.Tasks[0]
	if !reflect.DeepEqual(task["ams_mapping"], []int{1, 3}) || !reflect.DeepEqual(task["ams_mapping2"], []map[string]any{{"amsId": 0, "slotId": 1}, {"amsId": 0, "slotId": 3}}) {
		t.Fatalf("AMS mapping was not normalized: %#v", task)
	}
	if !reflect.DeepEqual(task["filament_setting_ids"], []string{"GFA00", "GFG00"}) || task["enable_filament_dynamic_map"] != 1 || task["match_filament_mode"] != "auto" {
		t.Fatalf("filament matching context was not normalized: %#v", task)
	}
	materials, _ := task["materials"].([]map[string]any)
	if len(materials) != 2 || materials[0]["type"] != "PLA" || materials[1]["channel"] != 3 {
		t.Fatalf("cloud materials were not normalized: %#v", task["materials"])
	}
}

func TestNormalizeTaskHistoryBuildsMakerWorldURLFromNumericDesignID(t *testing.T) {
	history := NormalizeTaskHistory(map[string]any{
		"hits": []any{
			map[string]any{"id": "task-nonnumeric", "deviceId": "01PTEST", "modelId": "model-628181", "designId": "design-7"},
			map[string]any{"id": "task-design", "deviceId": "01PTEST", "modelId": "CN784353b2d54b13", "designId": float64(865227)},
			map[string]any{"id": "task-both", "deviceId": "01PTEST", "modelId": float64(628181), "designId": float64(865227)},
		},
	})
	if len(history.Tasks) != 3 {
		t.Fatalf("unexpected history: %#v", history)
	}
	if history.Tasks[0]["makerworld_model_id"] != "" || history.Tasks[0]["makerworld_url"] != "" {
		t.Fatalf("non-numeric ids should not produce MakerWorld URL: %#v", history.Tasks[0])
	}
	for _, task := range history.Tasks[1:] {
		if task["makerworld_model_id"] != "865227" || task["makerworld_url"] != "https://makerworld.com.cn/zh/models/865227" {
			t.Fatalf("numeric design id should produce MakerWorld URL and win over model id: %#v", task)
		}
	}
}

func TestValidateReprintMaterialsUsesMappedAMSChannel(t *testing.T) {
	task := TaskInfo{
		"use_ams": true, "ams_mapping": []int{2},
		"filaments":          []map[string]any{{"type": "PLA", "color": "FFFFFFFF", "used_g": 12.5}},
		"ams_detail_mapping": []map[string]any{{"ams": 2, "filamentType": "PLA", "filamentId": "GFA00"}},
	}
	matching := ValidateReprintMaterials(task, map[string]any{"print": map[string]any{"ams": map[string]any{"ams": []any{map[string]any{"id": "0", "tray": []any{map[string]any{"id": "2", "tray_type": "PLA"}}}}}}})
	if matching["status"] != "passed" || matching["blocking"] != false {
		t.Fatalf("matching AMS material was rejected: %#v", matching)
	}
	mismatched := ValidateReprintMaterials(task, map[string]any{"print": map[string]any{"ams": map[string]any{"ams": []any{map[string]any{"id": "0", "tray": []any{map[string]any{"id": "2", "tray_type": "PETG"}}}}}}})
	if mismatched["status"] != "blocked" || mismatched["blocking"] != true {
		t.Fatalf("mismatched AMS material was accepted: %#v", mismatched)
	}
}

func TestValidateReprintMaterialsAllowsUnavailableMQTTMaterialData(t *testing.T) {
	task := TaskInfo{"use_ams": true, "ams_mapping": []int{2}, "filaments": []map[string]any{{"type": "PLA"}}}
	result := ValidateReprintMaterials(task, map[string]any{"print": map[string]any{}})
	if result["status"] != "unavailable" || result["blocking"] != false {
		t.Fatalf("missing MQTT material data should warn but allow: %#v", result)
	}
}

func TestPrepareReprintSelectionRebuildsCompleteAMSContext(t *testing.T) {
	task := TaskInfo{
		"use_ams": true, "ams_mapping": []int{2}, "ams_mapping2": []map[string]any{{"amsId": 0, "slotId": 2}},
		"ams_detail_mapping": []map[string]any{{"ams": 2, "filamentType": "PLA", "targetColor": "FFFFFFFF"}},
		"filaments":          []map[string]any{{"type": "PLA", "used_g": 12.5}}, "materials": []map[string]any{{"type": "PLA", "used_g": 12.5, "channel": 2}},
	}
	status := map[string]any{"print": map[string]any{"ams": map[string]any{"ams": []any{map[string]any{"id": "0", "tray": []any{map[string]any{"id": "1", "tray_type": "PLA", "tray_color": "161616FF", "tray_id_name": "PLA Basic"}}}}}}}
	selected, printOptions, validation, err := PrepareReprintSelection(task, map[string]any{"use_ams": true, "ams_mapping": []int{1}, "bed_leveling": true, "timelapse": false}, status)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(selected["ams_mapping"], []int{1}) || !reflect.DeepEqual(selected["ams_mapping2"], []map[string]any{{"amsId": 0, "slotId": 1}}) {
		t.Fatalf("structured AMS mapping was not rebuilt: %#v", selected)
	}
	details := selected["ams_detail_mapping"].([]map[string]any)
	if details[0]["ams"] != 1 || details[0]["targetColor"] != "161616FF" || details[0]["targetFilamentType"] != "PLA" {
		t.Fatalf("AMS detail mapping was not rebuilt: %#v", details)
	}
	if printOptions["bed_leveling"] != true || printOptions["timelapse"] != false || validation["status"] != "passed" {
		t.Fatalf("reprint options or validation are wrong: %#v %#v", printOptions, validation)
	}
	previewOptions := ReprintFilamentOptions(status)
	amsOptions := previewOptions["ams_options"].([]map[string]any)
	if len(amsOptions) != 1 || amsOptions[0]["raw_id"] != "1" || amsOptions[0]["color"] != "#161616" {
		t.Fatalf("AMS preview options are wrong: %#v", previewOptions)
	}
}

func TestPrepareReprintSelectionExternalSpoolRemovesAMSContext(t *testing.T) {
	task := TaskInfo{
		"use_ams": true, "ams_mapping": []int{2}, "ams_mapping2": []map[string]any{{"amsId": 0, "slotId": 2}},
		"ams_detail_mapping": []map[string]any{{"ams": 2, "filamentType": "PLA"}}, "materials": []map[string]any{{"type": "PLA", "channel": 2}},
	}
	selected, _, validation, err := PrepareReprintSelection(task, map[string]any{"use_ams": false, "ams_mapping": []int{}, "timelapse": true}, map[string]any{"print": map[string]any{"vt_tray": map[string]any{"tray_type": "PLA"}}})
	if err != nil {
		t.Fatal(err)
	}
	if selected["use_ams"] != false || len(taskIntList(selected["ams_mapping"])) != 0 || len(taskMapList(selected["ams_mapping2"])) != 0 || len(taskMapList(selected["ams_detail_mapping"])) != 0 || validation["status"] != "passed" {
		t.Fatalf("external spool selection retained AMS context: %#v %#v", selected, validation)
	}
}

func TestMergeCurrentPrintsWithHistorySelectsExpectedMQTTTask(t *testing.T) {
	current := map[string]TaskInfo{"01PTEST": {"serial": "01PTEST", "active": true}}
	history := []TaskInfo{
		{"serial": "01PTEST", "task_id": "task-new", "thumbnail_url": "new.png"},
		{"serial": "01PTEST", "task_id": "task-current", "thumbnail_url": "current.png"},
		{"serial": "01PTEST", "task_id": "task-old", "thumbnail_url": "old.png"},
	}
	selected := MergeCurrentPrintsWithHistory(current, history, map[string]map[string]any{
		"01ptest": {"task_id": "task-current"},
	})
	if selected["01PTEST"]["task_id"] != "task-current" || selected["01PTEST"]["thumbnail_url"] != "current.png" {
		t.Fatalf("expected exact current task, got %#v", selected["01PTEST"])
	}
}

func TestMergeCurrentPrintsWithHistoryKeepsLatestPerPrinter(t *testing.T) {
	current := map[string]TaskInfo{
		"01PONE": {"serial": "01PONE", "active": true},
		"01PTWO": {"serial": "01PTWO", "active": true},
	}
	history := []TaskInfo{
		{"serial": "01PONE", "task_id": "one-latest"},
		{"serial": "01PTWO", "task_id": "two-latest"},
		{"serial": "01PONE", "task_id": "one-old"},
		{"serial": "01PTWO", "task_id": "two-old"},
	}
	selected := MergeCurrentPrintsWithHistory(current, history, nil)
	if selected["01PONE"]["task_id"] != "one-latest" || selected["01PTWO"]["task_id"] != "two-latest" {
		t.Fatalf("history order was overwritten: %#v", selected)
	}
}

func TestMergeCurrentPrintsWithHistoryDoesNotGuessOnIdentityMismatch(t *testing.T) {
	current := map[string]TaskInfo{"01PTEST": {"serial": "01PTEST", "active": true}}
	selected := MergeCurrentPrintsWithHistory(
		current,
		[]TaskInfo{{"serial": "01PTEST", "task_id": "task-old", "thumbnail_url": "old.png"}},
		map[string]map[string]any{"01PTEST": {"task_id": "task-current"}},
	)
	if selected["01PTEST"]["task_id"] != nil || selected["01PTEST"]["thumbnail_url"] != nil {
		t.Fatalf("stale history task was selected: %#v", selected["01PTEST"])
	}
}

func TestTaskContextKeyNormalizesSerialAndTracksIdentity(t *testing.T) {
	first := TaskContextKey(map[string]map[string]any{"01ptest": {"task_id": "task-1"}})
	second := TaskContextKey(map[string]map[string]any{"01PTEST": {"task_id": "task-2"}})
	if first == second || first == "" || second == "" {
		t.Fatalf("context key did not track task changes: %q %q", first, second)
	}
}
