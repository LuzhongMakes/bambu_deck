package threemf

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestInspectExtractsMetadataAndFullPlateThumbnail(t *testing.T) {
	raw := build3MFFixture(t, map[string][]byte{
		"Metadata/plate_4.gcode": []byte("; model printing time: 1h 2m 3s; total estimated time: 1h 4m\n; total filament length [mm] = 1234.5\n; total filament weight [g] = 3.25\n"),
		"Metadata/project_settings.config": []byte(`{
  "nozzle_diameter": "0.4",
  "nozzle_type": "hardened_steel",
  "filament_type": ["PETG"],
  "filament_colour": ["0ACC38FF"],
  "filament_settings_id": ["Bambu PETG Basic"],
  "filament_vendor": ["Bambu Lab"],
  "curr_bed_type": "textured_plate",
  "printer_model": "Bambu Lab P1S"
}`),
		"Metadata/plate_4.png":       []byte("full-image"),
		"Metadata/plate_4_small.png": []byte("small-image"),
	})

	inspection := Inspect(raw)
	metadata := inspection.Metadata
	if metadata["plate_gcode"] != "Metadata/plate_4.gcode" {
		t.Fatalf("unexpected plate gcode: %#v", metadata["plate_gcode"])
	}
	nozzle := metadata["nozzle"].(map[string]any)
	if nozzle["diameter"] != 0.4 || nozzle["type"] != "hardened_steel" || nozzle["type_label"] != "硬化钢" {
		t.Fatalf("unexpected nozzle: %#v", nozzle)
	}
	printer := metadata["printer_model"].(map[string]any)
	if printer["model"] != "P1S" || printer["known"] != true {
		t.Fatalf("unexpected printer model: %#v", printer)
	}
	filaments := metadata["filaments"].([]any)
	filament := filaments[0].(map[string]any)
	if filament["type"] != "PETG" || filament["color"] != "#0ACC38" || filament["preset"] != "Bambu PETG Basic" {
		t.Fatalf("unexpected filament: %#v", filament)
	}
	printTime := metadata["print_time"].(map[string]any)
	if printTime["model_seconds"] != 3723 || printTime["total_seconds"] != 3840 {
		t.Fatalf("unexpected print time: %#v", printTime)
	}
	usage := metadata["filament_usage"].(map[string]any)
	if usage["weight_g"] != 3.25 || usage["length_m"] != 1.23 {
		t.Fatalf("unexpected filament usage: %#v", usage)
	}
	if string(inspection.Thumbnail) != "full-image" || inspection.ThumbnailMediaType != "image/png" {
		t.Fatalf("unexpected thumbnail: %q %s", inspection.Thumbnail, inspection.ThumbnailMediaType)
	}
}

func TestInspectInvalidArchiveReturnsStableEmptyShape(t *testing.T) {
	inspection := Inspect([]byte("not-a-3mf"))
	if inspection.Metadata["plate_gcode"] != "" || len(inspection.Thumbnail) != 0 {
		t.Fatalf("unexpected invalid archive result: %#v", inspection)
	}
	nozzle := inspection.Metadata["nozzle"].(map[string]any)
	if nozzle["known"] != false || nozzle["diameter"] != nil {
		t.Fatalf("unexpected empty nozzle: %#v", nozzle)
	}
}

func build3MFFixture(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	for name, data := range files {
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestPlatesIgnoreScriptNumbersAndRetraction(t *testing.T) {
	raw := build3MFFixture(t, map[string][]byte{
		"Metadata/project_settings.config": []byte(`{"machine_start_gcode":"{nozzle_diameter} M106","nozzle_diameter":["0.4"],"printer_model":"P1S"}`),
		"Metadata/plate_1.gcode":           []byte("G1 X3 E-1\nG1 E2\nG1 X1 ; E1\nG1 X1 E0"),
		"Metadata/plate_2.gcode":           []byte("; filament_type = PLA;PETG\n; sparse_infill_density = 17%\nG1 X1 E.03"),
		"Metadata/plate_2.json":            []byte(`{"filament_ids":[1]}`),
		"3D/3dmodel.model":                 []byte("<model><resources/></model>"),
	})
	plates, err := Plates(raw)
	if err != nil || len(plates) != 2 || plates[0]["printable"] != false || plates[1]["printable"] != true || plates[1]["has_mesh"] != false {
		t.Fatalf("%v %v", plates, err)
	}
	p := plates[1]
	fil := p["filaments"].([]any)
	if len(fil) != 1 || fil[0].(map[string]any)["type"] != "PETG" || p["nozzle"].(map[string]any)["diameter"] != 0.4 || p["parameters"].(map[string]string)["sparse_infill_density"] != "17%" {
		t.Fatalf("%v", p)
	}
}
