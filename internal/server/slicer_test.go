package server

import (
	"archive/zip"
	farmstorage "bambu-deck-go/internal/storage"
	"encoding/base64"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testSlicerThumbnailPNG() []byte {
	return []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x02\x00\x00\x00\x02\x00")
}

func TestDecodeSlicerThumbnailDataURL(t *testing.T) {
	png := testSlicerThumbnailPNG()
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	decoded, err := decodeSlicerThumbnailDataURL(dataURL)
	if err != nil || string(decoded) != string(png) {
		t.Fatalf("unexpected decoded thumbnail: bytes=%d err=%v", len(decoded), err)
	}
	if _, err := decodeSlicerThumbnailDataURL("data:image/jpeg;base64,AAAA"); err == nil {
		t.Fatal("expected non-PNG data URL to fail")
	}
}

func TestInspectSlicerSourceSeedsMultiPlate3MFManifest(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "project.3mf")
	handle, err := os.Create(path)
	if err != nil {
		t.Fatalf("create 3mf: %v", err)
	}
	archive := zip.NewWriter(handle)
	modelSettings := `<?xml version="1.0" encoding="UTF-8"?>
<config>
  <object id="7"><metadata key="name" value="第二盘模型"/></object>
  <plate>
    <metadata key="plater_id" value="1"/>
  </plate>
  <plate>
    <metadata key="plater_id" value="2"/>
    <metadata key="plater_name" value="自定义盘"/>
    <metadata key="bed_type" value="Textured PEI Plate"/>
    <model_instance>
      <metadata key="object_id" value="7"/>
      <metadata key="instance_id" value="3"/>
      <metadata key="identify_id" value="abc"/>
    </model_instance>
  </plate>
  <assemble>
    <assemble_item object_id="7" instance_id="3" transform="1 0 0 0 1 0 0 0 1 10 20 30"/>
  </assemble>
</config>`
	writeZipFile := func(name string, raw []byte) {
		entry, createErr := archive.Create(name)
		if createErr != nil {
			t.Fatalf("create zip entry %s: %v", name, createErr)
		}
		if _, writeErr := entry.Write(raw); writeErr != nil {
			t.Fatalf("write zip entry %s: %v", name, writeErr)
		}
	}
	writeZipFile("Metadata/model_settings.config", []byte(modelSettings))
	writeZipFile("Metadata/project_settings.config", []byte(`{
  "printer_model":"Bambu Lab P1S",
  "printer_variant":"0.4",
  "default_print_profile":"0.20mm Standard @BBL P1S",
  "curr_bed_type":"Textured PEI Plate",
  "printable_area":["0x0","200x0","200x200","0x200"],
  "bed_exclude_area":["0x0","18x0","18x28","0x28"],
  "printable_height":"180"
}`))
	writeZipFile("3D/3dmodel.model", []byte(`<model xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02" unit="millimeter">
  <resources><object id="7" type="model"><mesh><vertices/><triangles/></mesh></object></resources>
  <build><item objectid="7" transform="1 0 0 0 1 0 0 0 1 70 80 15"/></build>
</model>`))
	if err := archive.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	if err := handle.Close(); err != nil {
		t.Fatalf("close 3mf: %v", err)
	}

	inspect := inspectSlicerSource(path, "project.3mf")
	source := map[string]any{
		"id": int64(1), "filename": "project.3mf", "path": path,
		"sha256": "test", "inspect": inspect,
	}
	manifest := initialSlicerManifest("工程草稿", []map[string]any{source})

	plates := anySlice(inspect["plates"])
	if len(plates) != 2 {
		t.Fatalf("expected two plates from model_settings.config, got %#v", plates)
	}
	if stringValue(mapValue(plates[1])["name"]) != "自定义盘" {
		t.Fatalf("unexpected second plate: %#v", plates[1])
	}
	if len(anySlice(inspect["project_instances"])) != 1 {
		t.Fatalf("unexpected project instances: %#v", inspect["project_instances"])
	}
	buildVolume := mapValue(inspect["build_volume"])
	if int64Value(buildVolume["width"]) != 200 || int64Value(buildVolume["height"]) != 180 {
		t.Fatalf("unexpected build volume: %#v", buildVolume)
	}
	exclude := anySlice(buildVolume["bed_exclude_area"])
	if len(exclude) != 4 || int64Value(anySlice(exclude[2])[0]) != 18 || int64Value(anySlice(exclude[2])[1]) != 28 {
		t.Fatalf("unexpected excluded bed area: %#v", exclude)
	}
	if len(anySlice(manifest["staging"])) != 0 {
		t.Fatalf("3mf project instances must not be staged: %#v", manifest["staging"])
	}
	manifestPlates := anySlice(manifest["plates"])
	if objects := anySlice(mapValue(manifestPlates[1])["objects"]); len(objects) != 1 || stringValue(objects[0]) != "inst_1" {
		t.Fatalf("unexpected second plate objects: %#v", objects)
	}
	instance := mapValue(mapValue(manifest["instances"])["inst_1"])
	if stringValue(instance["name"]) != "第二盘模型" || stringValue(instance["plate_id"]) != "plate_2" {
		t.Fatalf("unexpected manifest instance: %#v", instance)
	}
	position := anySlice(mapValue(instance["transform"])["position"])
	if len(position) != 3 || int64Value(position[0]) != -30 || int64Value(position[1]) != -20 || int64Value(position[2]) != 0 {
		t.Fatalf("unexpected transform position: %#v", position)
	}
	sourcePosition := anySlice(mapValue(instance["source_transform"])["position"])
	if len(sourcePosition) != 3 || int64Value(sourcePosition[0]) != 70 || int64Value(sourcePosition[1]) != 80 || int64Value(sourcePosition[2]) != 15 {
		t.Fatalf("unexpected source transform position: %#v", sourcePosition)
	}
	if int64Value(instance["source_build_index"]) != 0 {
		t.Fatalf("unexpected source build index: %#v", instance["source_build_index"])
	}
	if stringValue(mapValue(manifest["presets"])["process"]) != "0.20mm Standard @BBL P1S" {
		t.Fatalf("unexpected process preset: %#v", manifest["presets"])
	}
	if stringValue(mapValue(manifest["slice_params"])["bed_type"]) != "textured_plate" {
		t.Fatalf("unexpected bed type: %#v", manifest["slice_params"])
	}
}

func TestAppendSlicerSourcesToManifestPlacesObjectsInStaging(t *testing.T) {
	first := map[string]any{
		"id": int64(1), "filename": "first.stl", "path": "/tmp/first.stl", "sha256": "first",
		"inspect": map[string]any{"file_ext": "stl", "plates": []any{map[string]any{"id": "plate_1", "name": "盘 1"}}},
	}
	second := map[string]any{
		"id": int64(2), "filename": "second.obj", "path": "/tmp/second.obj", "sha256": "second",
		"inspect": map[string]any{"file_ext": "obj", "plates": []any{map[string]any{"id": "plate_1", "name": "盘 1"}}},
	}
	manifest := initialSlicerManifest("追加模型", []map[string]any{first})
	mapValue(mapValue(manifest["instances"])["inst_1"])["plate_id"] = "plate_1"
	mapValue(anySlice(manifest["plates"])[0])["objects"] = []any{"inst_1"}
	manifest["staging"] = []any{}

	updated, addedIDs := appendSlicerSourcesToManifest(manifest, []map[string]any{second})

	if len(addedIDs) != 1 || addedIDs[0] != "inst_2" {
		t.Fatalf("unexpected added IDs: %#v", addedIDs)
	}
	appended := mapValue(mapValue(updated["instances"])["inst_2"])
	if stringValue(appended["plate_id"]) != "" || stringValue(appended["source_id"]) != "src_2" {
		t.Fatalf("appended instance must be staged: %#v", appended)
	}
	if staging := anySlice(updated["staging"]); len(staging) != 1 || stringValue(staging[0]) != "inst_2" {
		t.Fatalf("unexpected staging list: %#v", staging)
	}
	if objects := anySlice(mapValue(anySlice(updated["plates"])[0])["objects"]); len(objects) != 1 || stringValue(objects[0]) != "inst_1" {
		t.Fatalf("existing plate objects changed: %#v", objects)
	}
}

func TestSlicerPythonCommandSupportsLauncherArguments(t *testing.T) {
	t.Setenv("PYTHON", "py -3")

	bin, args := slicerPythonCommand()

	if bin != "py" {
		t.Fatalf("expected python launcher, got %q", bin)
	}
	if len(args) != 1 || args[0] != "-3" {
		t.Fatalf("expected -3 launcher arg, got %#v", args)
	}
}

func TestSlicerPythonCommandDefaultsToAvailablePython3(t *testing.T) {
	lookup := func(name string) (string, error) {
		if name == "python3" {
			return "/opt/python3", nil
		}
		return "", os.ErrNotExist
	}

	bin, args := slicerPythonCommandFor("darwin", "", lookup)

	if bin != "/opt/python3" {
		t.Fatalf("expected resolved python3, got %q", bin)
	}
	if len(args) != 0 {
		t.Fatalf("expected no prefix args, got %#v", args)
	}
}

func TestSlicerPythonCommandPrefersWindowsLauncher(t *testing.T) {
	lookup := func(name string) (string, error) {
		if name == "py" {
			return `C:\Windows\py.exe`, nil
		}
		return "", os.ErrNotExist
	}

	bin, args := slicerPythonCommandFor("windows", "", lookup)

	if bin != `C:\Windows\py.exe` {
		t.Fatalf("expected resolved py launcher, got %q", bin)
	}
	if len(args) != 1 || args[0] != "-3" {
		t.Fatalf("expected py -3 arguments, got %#v", args)
	}
}

func TestSlicerPythonCommandFallsBackToWindowsPython(t *testing.T) {
	lookup := func(name string) (string, error) {
		if name == "python" {
			return `C:\Python312\python.exe`, nil
		}
		return "", os.ErrNotExist
	}

	bin, args := slicerPythonCommandFor("windows", "", lookup)

	if bin != `C:\Python312\python.exe` {
		t.Fatalf("expected resolved python.exe, got %q", bin)
	}
	if len(args) != 0 {
		t.Fatalf("expected no prefix args, got %#v", args)
	}
}

func TestSlicerPythonCommandSupportsQuotedPath(t *testing.T) {
	t.Setenv("PYTHON", `"C:\Program Files\Python312\python.exe" -X utf8`)

	bin, args := slicerPythonCommand()

	if bin != `C:\Program Files\Python312\python.exe` {
		t.Fatalf("expected quoted python path, got %q", bin)
	}
	if len(args) != 2 || args[0] != "-X" || args[1] != "utf8" {
		t.Fatalf("expected prefix args, got %#v", args)
	}
}

func TestSelectedSlicerSourcePathsFiltersTargetPlate(t *testing.T) {
	root := t.TempDir()
	one := filepath.Join(root, "one.stl")
	two := filepath.Join(root, "two.stl")
	writeFileForTest(t, one, []byte("solid one\nendsolid one\n"))
	writeFileForTest(t, two, []byte("solid two\nendsolid two\n"))
	manifest := map[string]any{
		"sources": []any{
			map[string]any{"id": "src_1", "path": one},
			map[string]any{"id": "src_2", "path": two},
		},
		"plates": []any{
			map[string]any{"id": "plate_1", "objects": []any{"inst_1"}},
			map[string]any{"id": "plate_2", "objects": []any{"inst_2"}},
		},
		"instances": map[string]any{
			"inst_1": map[string]any{"source_id": "src_1", "plate_id": "plate_1", "visible": true},
			"inst_2": map[string]any{"source_id": "src_2", "plate_id": "plate_2", "visible": true},
		},
	}

	paths, instances, err := selectedSlicerSourcePaths(manifest, "plate_2")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(instances) != 1 || instances[0] != "inst_2" {
		t.Fatalf("unexpected instances: %#v", instances)
	}
	if len(paths) != 1 || paths[0] != two {
		t.Fatalf("unexpected paths: %#v", paths)
	}
}

func TestSelectedSlicerSourcePathsRejectsEmptyPlate(t *testing.T) {
	manifest := map[string]any{
		"sources":   []any{},
		"plates":    []any{map[string]any{"id": "plate_1", "objects": []any{}}},
		"instances": map[string]any{},
	}

	_, _, err := selectedSlicerSourcePaths(manifest, "plate_1")

	if err == nil {
		t.Fatal("expected empty plate error")
	}
}

func TestSelectedSlicerInstanceIDsPrefersInstancePlateOverStaleObjects(t *testing.T) {
	manifest := map[string]any{
		"plates": []any{
			map[string]any{"id": "plate_1", "objects": []any{"inst_1"}},
			map[string]any{"id": "plate_2", "objects": []any{}},
		},
		"instances": map[string]any{
			"inst_1": map[string]any{"plate_id": "plate_2"},
		},
	}

	plateOne, err := selectedSlicerInstanceIDs(manifest, "plate_1")
	if err != nil {
		t.Fatalf("unexpected plate 1 error: %v", err)
	}
	if len(plateOne) != 0 {
		t.Fatalf("stale plate objects must not win: %#v", plateOne)
	}
	plateTwo, err := selectedSlicerInstanceIDs(manifest, "plate_2")
	if err != nil {
		t.Fatalf("unexpected plate 2 error: %v", err)
	}
	if len(plateTwo) != 1 || plateTwo[0] != "inst_1" {
		t.Fatalf("expected authoritative plate assignment, got %#v", plateTwo)
	}
}

func TestAppendSlicerLogWritesLinesAndBlocks(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "jobs", "1", "slicer.log")

	appendSlicerLog(logPath, "任务开始")
	appendSlicerLogBlock(logPath, "stdout:", "hello\n")

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read slicer log: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, "任务开始") {
		t.Fatalf("missing log line: %s", text)
	}
	if !strings.Contains(text, "stdout:") || !strings.Contains(text, "hello") {
		t.Fatalf("missing log block: %s", text)
	}
}

func TestListBambuStudioPresetsGoReadsConfigTree(t *testing.T) {
	root := t.TempDir()
	machine := filepath.Join(root, "system", "BBL", "machine", "Bambu Lab P1S 0.4 - FAST.json")
	process := filepath.Join(root, "system", "BBL", "process", "0.20mm Standard @BBL P1S.json")
	filament := filepath.Join(root, "user", "Custom", "filament", "PLA Basic-黑色-JD.json")
	writePresetForTest(t, machine, "Bambu Lab P1S 0.4 - FAST")
	writePresetForTest(t, process, "0.20mm Standard @BBL P1S")
	writePresetForTest(t, filament, "PLA Basic-黑色-JD")

	presets := listBambuStudioPresetsGo(root)
	machines := presets["machines"].([]map[string]any)
	processes := presets["processes"].([]map[string]any)
	filaments := presets["filaments"].([]map[string]any)

	if stringValue(presets["config_root"]) != root {
		t.Fatalf("unexpected config root: %#v", presets["config_root"])
	}
	if len(machines) != 1 || stringValue(machines[0]["name"]) != "Bambu Lab P1S 0.4 - FAST" {
		t.Fatalf("unexpected machines: %#v", machines)
	}
	if len(processes) != 1 || stringValue(processes[0]["name"]) != "0.20mm Standard @BBL P1S" {
		t.Fatalf("unexpected processes: %#v", processes)
	}
	if stringValue(processes[0]["preset_group"]) != "bambu" || stringValue(filaments[0]["preset_group"]) != "user" {
		t.Fatalf("unexpected preset groups: process=%#v filament=%#v", processes[0], filaments[0])
	}
	if group := slicerPresetGroupGo(root, filepath.Join(root, "system", "Voron", "process", "Standard.json"), "system"); group != "generic" {
		t.Fatalf("expected non-BBL system preset to be generic, got %q", group)
	}
	if len(filaments) != 1 || stringValue(filaments[0]["name"]) != "PLA Basic-黑色-JD" || stringValue(filaments[0]["scope"]) != "user" {
		t.Fatalf("unexpected filaments: %#v", filaments)
	}
}

func TestListBambuStudioPresetsGoExpandsCompatibilityMetadata(t *testing.T) {
	root := t.TempDir()
	writePresetPayloadForTest(t, filepath.Join(root, "system", "BBL", "machine", "Bambu Lab P1S 0.4 nozzle.json"), map[string]any{
		"type": "machine", "name": "Bambu Lab P1S 0.4 nozzle", "instantiation": false,
		"printer_model": "Bambu Lab P1S", "printer_variant": 0.4, "nozzle_diameter": []any{0.4},
		"default_print_profile": "0.20mm Standard @BBL X1C",
		"printable_area":        []string{"0x0", "256x0", "256x256", "0x256"},
		"bed_exclude_area":      []string{"0x0", "18x0", "18x28", "0x28"}, "printable_height": "256",
	})
	writePresetPayloadForTest(t, filepath.Join(root, "user", "Custom", "machine", "Bambu Lab P1S 0.4 - FAST.json"), map[string]any{
		"name": "Bambu Lab P1S 0.4 - FAST", "inherits": "Bambu Lab P1S 0.4 nozzle",
	})
	writePresetPayloadForTest(t, filepath.Join(root, "system", "BBL", "process", "base-process.json"), map[string]any{
		"type": "process", "name": "base-process", "instantiation": "false", "layer_height": "0.2",
	})
	writePresetPayloadForTest(t, filepath.Join(root, "system", "BBL", "process", "0.20mm Standard @BBL X1C.json"), map[string]any{
		"type": "process", "name": "0.20mm Standard @BBL X1C", "instantiation": "true", "inherits": "base-process",
		"compatible_printers": []string{"Bambu Lab P1S 0.4 nozzle"},
	})
	writePresetPayloadForTest(t, filepath.Join(root, "system", "BBL", "filament", "Bambu PLA Basic @BBL A1M.json"), map[string]any{
		"type": "filament", "name": "Bambu PLA Basic @BBL A1M",
		"compatible_printers": []string{"Bambu Lab A1 mini 0.4 nozzle"}, "filament_type": []string{"PLA"},
	})
	writePresetPayloadForTest(t, filepath.Join(root, "user", "Custom", "filament", "PLA Basic-黑色-JD.json"), map[string]any{
		"name": "PLA Basic-黑色-JD", "inherits": "Bambu PLA Basic @BBL A1M",
	})

	presets := listBambuStudioPresetsGo(root)
	machines := presetItemsByNameForTest(presets["machines"].([]map[string]any))
	processes := presetItemsByNameForTest(presets["processes"].([]map[string]any))
	filaments := presetItemsByNameForTest(presets["filaments"].([]map[string]any))

	machine := machines["Bambu Lab P1S 0.4 - FAST"]
	if stringValue(machine["printer_model"]) != "Bambu Lab P1S" || stringValue(machine["printer_variant"]) != "0.4" {
		t.Fatalf("machine inheritance was not expanded: %#v", machine)
	}
	volume := mapValue(machine["build_volume"])
	if int64Value(volume["width"]) != 256 || int64Value(volume["height"]) != 256 || len(anySlice(volume["bed_exclude_area"])) != 4 {
		t.Fatalf("machine build volume was not inherited: %#v", volume)
	}
	if boolValue(machines["Bambu Lab P1S 0.4 nozzle"]["selectable"]) {
		t.Fatalf("base machine must not be selectable: %#v", machines["Bambu Lab P1S 0.4 nozzle"])
	}
	if stringValue(processes["0.20mm Standard @BBL X1C"]["layer_height"]) != "0.2" {
		t.Fatalf("process inheritance was not expanded: %#v", processes["0.20mm Standard @BBL X1C"])
	}
	compatible := slicerPresetStringListGo(filaments["PLA Basic-黑色-JD"]["compatible_printers"])
	if len(compatible) != 1 || compatible[0] != "Bambu Lab A1 mini 0.4 nozzle" {
		t.Fatalf("filament compatibility was not inherited: %#v", filaments["PLA Basic-黑色-JD"])
	}
	if stringValue(filaments["PLA Basic-黑色-JD"]["filament_type"]) != "PLA" {
		t.Fatalf("filament type was not normalized: %#v", filaments["PLA Basic-黑色-JD"])
	}
}

func TestRunSlicerWorkerStopsWhenJobCancelled(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(filepath.Join(root, "slicer"), 0o700); err != nil {
		t.Fatalf("mkdir scripts: %v", err)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir data: %v", err)
	}
	workerPath := filepath.Join(root, "slicer", "slicer_worker.py")
	writeFileForTest(t, workerPath, []byte("# fake worker checked by path only\n"))
	fakePython := filepath.Join(root, "fake-python.sh")
	writeFileForTest(t, fakePython, []byte("#!/bin/sh\nwhile true; do sleep 1; done\n"))
	if err := os.Chmod(fakePython, 0o700); err != nil {
		t.Fatalf("chmod fake python: %v", err)
	}
	t.Setenv("PYTHON", fakePython)

	store := farmstorage.Store{DatabasePath: filepath.Join(dataDir, "bambu_deck.sqlite3")}
	if err := store.Initialize(); err != nil {
		t.Fatalf("initialize store: %v", err)
	}
	draft, err := store.CreateSlicerDraft("cancel", filepath.Join(root, "manifest.json"), 1, 1, "0.20")
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	job, err := store.CreateSlicerJob(int64Value(draft["id"]), "plate_1", filepath.Join(root, "request.json"))
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	jobRoot := filepath.Join(dataDir, "slicer", "jobs", "1")
	logPath := filepath.Join(jobRoot, "slicer.log")
	if _, err := store.StartSlicerJob(int64Value(job["id"]), "go", int64(os.Getpid()), logPath); err != nil {
		t.Fatalf("start job: %v", err)
	}
	s := &Server{cfg: Config{AppRoot: root, DatabasePath: store.DatabasePath}, store: store}
	done := make(chan map[string]any, 1)
	go func() {
		done <- s.runSlicerWorker(int64Value(job["id"]), jobRoot, filepath.Join(root, "manifest.json"), "plate_1", logPath)
	}()
	time.Sleep(350 * time.Millisecond)
	if _, err := store.CancelSlicerJob(int64Value(job["id"])); err != nil {
		t.Fatalf("cancel job: %v", err)
	}

	select {
	case result := <-done:
		if stringValue(result["error_type"]) != "Cancelled" {
			t.Fatalf("expected cancelled result, got %#v", result)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not stop after cancellation")
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, "收到取消请求") || !strings.Contains(text, "任务已取消") {
		t.Fatalf("missing cancellation log: %s", text)
	}
}

func TestRunSlicerWorkerPassesTimeoutToSharedWorker(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(filepath.Join(root, "slicer"), 0o700); err != nil {
		t.Fatalf("mkdir scripts: %v", err)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir data: %v", err)
	}
	workerPath := filepath.Join(root, "slicer", "slicer_worker.py")
	writeFileForTest(t, workerPath, []byte("# fake worker checked by path only\n"))
	capturePath := filepath.Join(root, "args.txt")
	fakePython := filepath.Join(root, "fake-python.sh")
	writeFileForTest(t, fakePython, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$CAPTURE_ARGS\"\nprintf '{\"ok\":true,\"output_path\":\"\"}\\n'\n"))
	if err := os.Chmod(fakePython, 0o700); err != nil {
		t.Fatalf("chmod fake python: %v", err)
	}
	t.Setenv("PYTHON", fakePython)
	t.Setenv("CAPTURE_ARGS", capturePath)

	store := farmstorage.Store{DatabasePath: filepath.Join(dataDir, "bambu_deck.sqlite3")}
	if err := store.Initialize(); err != nil {
		t.Fatalf("initialize store: %v", err)
	}
	if _, err := store.SaveSlicerSettings(map[string]string{"slice_timeout_seconds": "17"}); err != nil {
		t.Fatalf("save slicer settings: %v", err)
	}
	draft, err := store.CreateSlicerDraft("timeout", filepath.Join(root, "manifest.json"), 1, 1, "0.20")
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	job, err := store.CreateSlicerJob(int64Value(draft["id"]), "plate_1", filepath.Join(root, "request.json"))
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	jobRoot := filepath.Join(dataDir, "slicer", "jobs", "1")
	if err := os.MkdirAll(jobRoot, 0o700); err != nil {
		t.Fatalf("mkdir job root: %v", err)
	}
	thumbnailPath := filepath.Join(jobRoot, "thumbnail.png")
	writeFileForTest(t, thumbnailPath, testSlicerThumbnailPNG())

	logPath := filepath.Join(jobRoot, "slicer.log")
	if _, err := store.StartSlicerJob(int64Value(job["id"]), "go", int64(os.Getpid()), logPath); err != nil {
		t.Fatalf("start job: %v", err)
	}
	s := &Server{cfg: Config{AppRoot: root, DatabasePath: store.DatabasePath}, store: store}

	result := s.runSlicerWorker(int64Value(job["id"]), jobRoot, filepath.Join(root, "manifest.json"), "plate_1", logPath)

	if !boolValue(result["ok"]) {
		t.Fatalf("expected ok result, got %#v", result)
	}
	raw, err := os.ReadFile(capturePath)
	if err != nil {
		t.Fatalf("read captured args: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	found := false
	for index, item := range lines {
		if item == "--timeout" && index+1 < len(lines) && lines[index+1] == "17" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("missing timeout args in command: %q", string(raw))
	}
	if !strings.Contains(string(raw), "--thumbnail-png\n"+thumbnailPath) {
		t.Fatalf("missing thumbnail args in command: %q", string(raw))
	}
}

func TestSlicerJobIsValidation(t *testing.T) {
	resultPath := filepath.Join(t.TempDir(), "result.json")
	writeFileForTest(t, resultPath, mustJSONBytes(map[string]any{"ok": true, "mode": "dry_run", "validation_only": true}))
	if !slicerJobIsValidation(map[string]any{"result_path": resultPath}) {
		t.Fatal("expected dry-run result to be treated as validation-only")
	}
	if slicerJobIsValidation(map[string]any{"result_path": filepath.Join(t.TempDir(), "missing.json")}) {
		t.Fatal("missing result must not be treated as validation-only")
	}
}

func writeFileForTest(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write test file: %v", err)
	}
}

func writePresetForTest(t *testing.T, path string, name string) {
	t.Helper()
	writePresetPayloadForTest(t, path, map[string]any{"name": name})
}

func writePresetPayloadForTest(t *testing.T, path string, payload map[string]any) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal preset: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir preset: %v", err)
	}
	writeFileForTest(t, path, raw)
}

func presetItemsByNameForTest(items []map[string]any) map[string]map[string]any {
	result := map[string]map[string]any{}
	for _, item := range items {
		result[stringValue(item["name"])] = item
	}
	return result
}

func TestSlicerPlatePosition(t *testing.T) {
	for _, tc := range []struct {
		plate, count       int
		x, y, wantX, wantY float64
	}{
		{1, 2, 250, 0, 250, 0}, // never wrap an out-of-bounds first plate
		{2, 2, 306.5, 5, -0.7, 5},
		{2, 2, 40, 5, 40, 5}, // already local
		{3, 4, 10, -230, 10, 10},
		{5, 5, 317.2, -240, 10, 0},
		{2, 2, 150, 5, 150, 5}, // gap between beds
	} {
		x, y := slicerPlatePosition(tc.x, tc.y, 256, 200, tc.plate, tc.count)
		if math.Abs(x-tc.wantX) > 1e-6 || math.Abs(y-tc.wantY) > 1e-6 {
			t.Errorf("%+v: got %v, %v", tc, x, y)
		}
	}
}
