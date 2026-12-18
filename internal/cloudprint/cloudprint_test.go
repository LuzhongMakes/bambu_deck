package cloudprint

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBuildAMSContextUsesFourthChannel(t *testing.T) {
	plate := map[string]any{
		"filament_indices":    []any{0},
		"filament_types":      []any{"PLA"},
		"filament_colors":     []any{"#FFFFFF"},
		"filament_preset_ids": []any{"GFA00"},
	}
	options := []map[string]any{{"raw_id": "3", "type": "PLA", "color_text": "161616FF", "external": false}}

	mapping2, info, err := BuildAMSContext(plate, []int{3}, options)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(mapping2, []map[string]int{{"ams_id": 0, "slot_id": 3}}) {
		t.Fatalf("unexpected mapping2: %#v", mapping2)
	}
	if info[0]["ams"] != 3 || info[0]["filamentType"] != "PLA" || info[0]["targetColor"] != "161616FF" {
		t.Fatalf("unexpected mapping info: %#v", info)
	}
}

func TestInspect3MFReadsPlateMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.gcode.3mf")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	writeZipJSON(t, archive, "Metadata/project_settings.config", map[string]any{
		"filament_type": []string{"PLA"}, "filament_ids": []string{"GFA00"},
		"printer_settings_id": []string{"Bambu Lab P1S 0.4 nozzle"},
	})
	writeZipJSON(t, archive, "Metadata/plate_2.json", map[string]any{"bed_type": "supertack_plate", "filament_ids": []int{0}, "filament_colors": []string{"#FFFFFF"}, "nozzle_diameter": 0.4000000059604645})
	entry, _ := archive.Create("Metadata/plate_2.gcode")
	_, _ = entry.Write([]byte("; sliced\nG1 X1 E0.12"))
	thumbnail, _ := archive.Create("Metadata/plate_2.png")
	_, _ = thumbnail.Write([]byte("thumbnail-bytes"))
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	details, err := Inspect3MF(path, "样品.gcode.3mf")
	if err != nil {
		t.Fatal(err)
	}
	plate, err := SelectPlate(details, 2)
	if err != nil {
		t.Fatal(err)
	}
	if stringValue(plate["bed_type"]) != "supertack_plate" || listText(plate["filament_types"], 0) != "PLA" {
		t.Fatalf("unexpected plate: %#v", plate)
	}
	if plate["nozzle_diameter"] != float64(0.4) {
		t.Fatalf("nozzle diameter was not normalized: %#v", plate["nozzle_diameter"])
	}
	printerModel, _ := plate["printer_model"].(map[string]any)
	if stringValue(printerModel["model"]) != "P1S" || !strings.HasPrefix(stringValue(plate["thumbnail_data_url"]), "data:image/png;base64,") {
		t.Fatalf("missing printer model or thumbnail: %#v", plate)
	}
}

func writeZipJSON(t *testing.T, archive *zip.Writer, name string, value any) {
	t.Helper()
	entry, err := archive.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(value)
	if _, err := entry.Write(data); err != nil {
		t.Fatal(err)
	}
}
