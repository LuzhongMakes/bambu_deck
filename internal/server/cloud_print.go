package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"bambu-deck-go/internal/cloudprint"
	"bambu-deck-go/internal/printers"
	farmstorage "bambu-deck-go/internal/storage"
)

const maxCloudPrintUploadBytes = int64(1024 * 1024 * 1024)

func (s *Server) handleCloudPrintCapability(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "cloud_print": s.cloudPrintManager.Capability()})
}

func (s *Server) handleCloudPrintUploads(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/api/cloud-print/uploads" {
		s.notImplemented(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxCloudPrintUploadBytes)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "切片文件为空或超过 1 GB"})
		return
	}
	file, header, err := r.FormFile("model_file")
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请选择已切片 3MF 文件"})
		return
	}
	defer file.Close()
	if !strings.HasSuffix(strings.ToLower(header.Filename), ".3mf") {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "云打印只支持已切片 .3mf 或 .gcode.3mf 文件"})
		return
	}
	token, err := randomCloudPrintToken()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	root := filepath.Join(s.cfg.AppRoot, "data", "cloud_print_uploads")
	if err := os.MkdirAll(root, 0o755); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	path := filepath.Join(root, token+".gcode.3mf")
	target, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	_, copyErr := io.Copy(target, file)
	closeErr := target.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(path)
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "保存切片文件失败"})
		return
	}
	details, err := cloudprint.Inspect3MF(path, filepath.Base(header.Filename))
	if err != nil {
		_ = os.Remove(path)
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	metadata := map[string]any{"token": token, "filename": filepath.Base(header.Filename), "created_at": time.Now().Unix(), "details": details}
	metadataBytes, _ := json.Marshal(metadata)
	if err := os.WriteFile(filepath.Join(root, token+".json"), metadataBytes, 0o600); err != nil {
		_ = os.Remove(path)
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "token": token, "details": details})
}

func (s *Server) handleCloudPrintUploadAction(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/cloud-print/uploads/"), "/"), "/")
	if len(parts) != 2 || parts[1] != "dispatch" || r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	token := strings.ToLower(strings.TrimSpace(parts[0]))
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(token) {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "云打印上传 token 无效"})
		return
	}
	root := filepath.Join(s.cfg.AppRoot, "data", "cloud_print_uploads")
	path := filepath.Join(root, token+".gcode.3mf")
	metadataBytes, err := os.ReadFile(filepath.Join(root, token+".json"))
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "上传文件不存在或已过期"})
		return
	}
	var metadata map[string]any
	if json.Unmarshal(metadataBytes, &metadata) != nil || time.Now().Unix()-int64Value(metadata["created_at"]) > 86400 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "上传文件不存在或已过期"})
		return
	}
	var payload map[string]any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	details := objectOrEmpty(metadata["details"])
	plate, err := cloudprint.SelectPlate(details, int(int64Value(payload["plate"])))
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	plate = cloneObject(plate)
	if bedType := strings.TrimSpace(stringValue(payload["bed_type"])); bedType != "" {
		plate["bed_type"] = bedType
	}
	serial := strings.ToUpper(strings.TrimSpace(stringValue(payload["serial"])))
	printer, view, err := s.batchCommandPrinter(serial)
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "打印机不存在"})
		return
	}
	mappingValues := listOrEmpty(payload["ams_mapping"])
	useAMS := boolFromAny(payload["use_ams"])
	mapping, err := validateCloudPrinter(printer, view, cloudRequirements(plate), mappingValues, useAMS)
	if err != nil {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	options := normalizeBatchPrintOptions(objectOrEmpty(payload["options"]))
	result, err := s.executeCloudPrint(r.Context(), printer, view, path, plate, firstNonEmpty(stringValue(payload["project_name"]), stringValue(metadata["filename"])), mapping, useAMS, options)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, result)
}

func cloneObject(source map[string]any) map[string]any {
	result := make(map[string]any, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func (s *Server) executeCloudPrint(ctx context.Context, printer printers.Printer, view map[string]any, filePath string, plate map[string]any, projectName string, mapping []int, useAMS bool, options batchPrintOptions) (map[string]any, error) {
	result, err := s.cloudPrintManager.Print(ctx, cloudprint.Request{
		Serial: printer.Serial, FilePath: filePath, Plate: plate, ProjectName: strings.TrimSuffix(strings.TrimSuffix(projectName, ".3mf"), ".gcode"),
		BedType: stringValue(plate["bed_type"]), UseAMS: useAMS, AMSMapping: mapping,
		AMSOptions: cloudAMSOptions(view), BedLeveling: options.BedLeveling, FlowCalibration: options.FlowCali,
		VibrationCalibration: options.VibrationCali, Timelapse: options.Timelapse,
	})
	if err != nil {
		return nil, err
	}
	time.Sleep(12 * time.Second)
	refresh := s.refreshPrinterStatus(ctx, printer)
	verification := map[string]any{"ok": false, "source": refresh.Source, "error": "打印机尚未确认对应云任务，请刷新状态并检查设备"}
	if refreshed, loadErr := s.store.PrinterForCommand(printer.Serial); loadErr == nil {
		printData := objectOrEmpty(refreshed.LastStatusPayload["print"])
		state := strings.ToUpper(firstNonEmptyString(printData["gcode_state"], refreshed.PrintStatus))
		actualTaskID := firstNonEmptyString(printData["task_id"], printData["subtask_id"])
		active := state == "RUNNING" || state == "PREPARE" || state == "SLICING" || state == "PAUSE" || state == "PAUSED"
		taskMatches := result.TaskID == "" || actualTaskID == "" || result.TaskID == actualTaskID
		verified := refresh.OK && active && taskMatches
		verification = map[string]any{
			"ok": verified, "source": refresh.Source, "state": state, "task_id": actualTaskID, "expected_task_id": result.TaskID,
			"error": map[bool]string{true: "", false: "打印机尚未确认对应云任务，请刷新状态并检查设备"}[verified],
		}
	}
	verified := boolFromAny(verification["ok"])
	return map[string]any{
		"ok": verified, "submitted": result.OK, "runtime": "go", "transport": "cloud", "task_id": result.TaskID,
		"plugin_result": result.PluginResult, "events": result.Events, "ams_mapping": result.AMSMapping,
		"ams_mapping2": result.AMSMapping2, "verification": verification,
		"error": map[bool]string{true: "", false: stringValue(verification["error"])}[verified],
	}, nil
}

func validateCloudPrinter(printer printers.Printer, view map[string]any, requirements map[string]any, selected []any, useAMS bool) ([]int, error) {
	if reason := farmstorage.PrintBlockReason(printer.Model); reason != "" {
		return nil, errors.New(reason)
	}
	name := firstNonEmpty(printer.Name, printer.Serial)
	if !printer.Online {
		return nil, fmt.Errorf("%s 离线，不能云打印", name)
	}
	if reason := batchPrinterBusyReason(view); reason != "" {
		return nil, fmt.Errorf("%s %s，不能云打印", name, reason)
	}
	if reason := nozzleMismatchReason(view, objectOrEmpty(requirements["nozzle"])); reason != "" {
		return nil, errors.New(reason)
	}
	modelRequirement := objectOrEmpty(requirements["printer_model"])
	if firstNonEmptyString(modelRequirement["model"], modelRequirement["raw"], modelRequirement["name"]) != "" {
		if reason := printerModelMismatchReason(view, modelRequirement); reason != "" {
			return nil, errors.New(reason)
		}
	}
	selectedIDs := normalizeBatchMapping(selected)
	if mappingUsesExternalSpool(selectedIDs) || !useAMS {
		if mappingUsesExternalSpool(selectedIDs) {
			_, err := validateBatchMapping(view, listOrEmpty(requirements["filaments"]), selected)
			return nil, err
		}
		return nil, nil
	}
	return validateBatchMapping(view, listOrEmpty(requirements["filaments"]), selected)
}

func cloudRequirements(plate map[string]any) map[string]any {
	filaments := []any{}
	colors := listOrEmpty(plate["filament_colors"])
	for index, material := range listOrEmpty(plate["filament_types"]) {
		color := ""
		if index < len(colors) {
			color = stringValue(colors[index])
		}
		filaments = append(filaments, map[string]any{"index": index, "type": stringValue(material), "color": color})
	}
	return map[string]any{
		"nozzle":    map[string]any{"diameter": plate["nozzle_diameter"], "known": plate["nozzle_diameter"] != nil},
		"filaments": filaments, "plate_gcode": plate["gcode_file"], "bed_type": plate["bed_type"],
		"printer_model": objectOrEmpty(plate["printer_model"]),
	}
}

func cloudAMSOptions(view map[string]any) []map[string]any {
	result := []map[string]any{}
	for _, raw := range batchFilamentOptions(view, nil) {
		if item, ok := raw.(map[string]any); ok {
			result = append(result, item)
		}
	}
	return result
}

func randomCloudPrintToken() (string, error) {
	data := make([]byte, 16)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

func cloudPlateIndex(plateGCode string, details map[string]any) int {
	match := regexp.MustCompile(`(?i)plate_(\d+)\.gcode`).FindStringSubmatch(plateGCode)
	if len(match) == 2 {
		index, _ := strconv.Atoi(match[1])
		return index
	}
	return int(int64Value(details["recommended_plate"]))
}
