package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"bambu-deck-go/internal/printers"
)

func TestCloudPrintCapabilityAndUploadRoutes(t *testing.T) {
	root := t.TempDir()
	srv := newServer(Config{AppRoot: root, DatabasePath: filepath.Join(root, "data", "test.sqlite3")}, nil)

	capabilityRequest := httptest.NewRequest(http.MethodGet, "/api/cloud-print/capability", nil)
	capabilityResponse := httptest.NewRecorder()
	srv.mux.ServeHTTP(capabilityResponse, capabilityRequest)
	if capabilityResponse.Code != http.StatusOK {
		t.Fatalf("capability status=%d body=%s", capabilityResponse.Code, capabilityResponse.Body.String())
	}

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("model_file", "fixture.gcode.3mf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(sliced3MFFixture(t)); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}

	uploadRequest := httptest.NewRequest(http.MethodPost, "/api/cloud-print/uploads", &body)
	uploadRequest.Header.Set("Content-Type", form.FormDataContentType())
	uploadResponse := httptest.NewRecorder()
	srv.mux.ServeHTTP(uploadResponse, uploadRequest)
	if uploadResponse.Code != http.StatusOK {
		t.Fatalf("upload status=%d body=%s", uploadResponse.Code, uploadResponse.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(uploadResponse.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["ok"] != true || payload["token"] == "" {
		t.Fatalf("unexpected upload response: %#v", payload)
	}
	details, _ := payload["details"].(map[string]any)
	if details["recommended_plate"] != float64(2) {
		t.Fatalf("unexpected parsed details: %#v", details)
	}
}

func TestValidateCloudPrinterOnlyChecksModelWhenRequirementIsKnown(t *testing.T) {
	printer := printers.Printer{Serial: "01PTEST", Name: "测试机器", Model: "P1S", Online: true}
	view := map[string]any{
		"model":           "P1S",
		"nozzle":          map[string]any{"diameter": 0.4},
		"job":             map[string]any{"active": false, "status": map[string]any{"state": "idle", "label": "空闲"}},
		"storage_context": map[string]any{"ams_options": []any{}},
	}
	unknownModel := map[string]any{
		"nozzle":    map[string]any{"diameter": 0.4, "known": true},
		"filaments": []any{}, "printer_model": map[string]any{},
	}
	if _, err := validateCloudPrinter(printer, view, unknownModel, nil, false); err != nil {
		t.Fatalf("unknown model metadata must not block direct cloud upload: %v", err)
	}

	knownMismatch := map[string]any{
		"nozzle":    map[string]any{"diameter": 0.4, "known": true},
		"filaments": []any{}, "printer_model": map[string]any{"model": "A1", "known": true},
	}
	if _, err := validateCloudPrinter(printer, view, knownMismatch, nil, false); err == nil {
		t.Fatal("known model mismatch must still be rejected")
	}
}

func sliced3MFFixture(t *testing.T) []byte {
	t.Helper()
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	entries := map[string]string{
		"Metadata/plate_2.gcode":           "; printer_model = P1S\nG1 X1 E0.12\n",
		"Metadata/plate_2.json":            `{"bed_type":"supertack_plate","filament_ids":[0],"filament_colors":["#FFFFFF"],"nozzle_diameter":0.4}`,
		"Metadata/project_settings.config": `{"filament_type":["PLA"],"filament_ids":["GFA00"]}`,
	}
	for name, value := range entries {
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}
