package printers

import (
	"strings"
	"testing"
)

func TestASCIIRootFilenameIsStableAndASCII(t *testing.T) {
	data := []byte("3mf payload")
	first := ASCIIRootFilename("01PABC", "模型.gcode.3mf", data)
	second := ASCIIRootFilename("01PABC", "模型.gcode.3mf", data)
	if first != second {
		t.Fatalf("filename is not stable: %q != %q", first, second)
	}
	if !strings.HasPrefix(first, "bambu_deck_") || !strings.HasSuffix(first, ".3mf") || len(first) != len("bambu_deck_123456789012.3mf") {
		t.Fatalf("unexpected filename: %q", first)
	}
	for _, char := range first {
		if char > 127 {
			t.Fatalf("filename is not ASCII: %q", first)
		}
	}
	if first == ASCIIRootFilename("01POTHER", "模型.gcode.3mf", data) {
		t.Fatal("serial must participate in the mirror filename")
	}
}

func TestProjectPayloadUsesVerifiedProjectFileContract(t *testing.T) {
	payload := ProjectPayload("bambu_deck_123456789abc.3mf", ProjectOptions{
		PlateGCode:    "Metadata/plate_4.gcode",
		BedType:       "纹理 PEI 板",
		BedLeveling:   true,
		FlowCali:      false,
		VibrationCali: false,
		Timelapse:     true,
		UseAMS:        true,
		AMSMapping:    []int{1, 3},
	})
	printPayload := objectValue(payload["print"])
	want := map[string]any{
		"sequence_id": "10000000",
		"command":     "project_file",
		"param":       "Metadata/plate_4.gcode",
		"file":        "bambu_deck_123456789abc.3mf",
		"url":         "ftp:///bambu_deck_123456789abc.3mf",
		"bed_type":    "textured_plate",
		"use_ams":     true,
		"timelapse":   true,
	}
	for key, expected := range want {
		if actual := printPayload[key]; actual != expected {
			t.Fatalf("%s: expected %#v, got %#v", key, expected, actual)
		}
	}
	mapping, ok := printPayload["ams_mapping"].([]int)
	if !ok || len(mapping) != 2 || mapping[0] != 1 || mapping[1] != 3 {
		t.Fatalf("unexpected AMS mapping: %#v", printPayload["ams_mapping"])
	}
	if printPayload["flow_cali"] != false || printPayload["vibration_cali"] != false || printPayload["layer_inspect"] != false {
		t.Fatalf("unexpected P1S calibration payload: %#v", printPayload)
	}
}

func TestProjectPayloadExternalSpoolOmitsAMSMapping(t *testing.T) {
	printPayload := objectValue(ProjectPayload("mirror.3mf", ProjectOptions{
		PlateGCode: "Metadata/plate_1.gcode",
		UseAMS:     false,
	})["print"])
	if printPayload["use_ams"] != false {
		t.Fatalf("external spool must disable AMS: %#v", printPayload)
	}
	if _, exists := printPayload["ams_mapping"]; exists {
		t.Fatalf("external spool payload must omit ams_mapping: %#v", printPayload)
	}
}

func TestCommandReportErrorIncludesDecimalAndHexCode(t *testing.T) {
	report := map[string]any{"print": map[string]any{"err_code": float64(84033543)}}
	got := commandReportError(report)
	if got != "Printer rejected command: err_code=84033543 hex=0x05024007" {
		t.Fatalf("unexpected command error: %q", got)
	}
	if got := commandReportError(map[string]any{"print": map[string]any{"err_code": 0}}); got != "" {
		t.Fatalf("zero err_code must not fail: %q", got)
	}
}
