package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"bambu-deck-go/internal/cloudprint"
	"bambu-deck-go/internal/printers"
	farmstorage "bambu-deck-go/internal/storage"
	"bambu-deck-go/internal/threemf"
)

const externalSpoolMappingID = "__external_spool__"

type batchPrintRequest struct {
	Grouped  bool            `json:"grouped"`
	Interval json.RawMessage `json:"start_interval_seconds"`
	Plate    *int            `json:"plate"`
	Printers []struct {
		Serial     string `json:"serial"`
		Group      string `json:"machine_group"`
		AMSMapping []any  `json:"ams_mapping"`
	} `json:"printers"`
	Transport string         `json:"transport"`
	Options   map[string]any `json:"options"`
}

type batchPrintOptions struct {
	BedLeveling   bool
	FlowCali      bool
	VibrationCali bool
	Timelapse     bool
}

type batchPrintExecution struct {
	interval    time.Duration
	grouped     bool
	groups      []string
	background  bool
	owner       int64
	floor       time.Time
	job         map[string]any
	raw         []byte
	version     map[string]any
	model       map[string]any
	items       []map[string]any
	options     batchPrintOptions
	requestData map[string]any
	filePath    string
	transport   string
}

func (s *Server) handleBatchModelVersionPrint(w http.ResponseWriter, r *http.Request, versionID int64, stream bool) {
	execution, status, err := s.prepareBatchPrintExecution(r, versionID)
	if err != nil {
		s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	if !s.batch.acquire() {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "detail": "已有批次正在下发，请等该批次结束后再试"})
		return
	}
	defer s.batch.release()
	if !stream {
		result, runErr := s.runBatchPrint(r.Context(), execution, func(map[string]any) error { return nil })
		if runErr != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": runErr.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, result)
		return
	}

	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, _ := w.(http.Flusher)
	emit := func(event map[string]any) error {
		if err := json.NewEncoder(w).Encode(event); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	}
	if _, runErr := s.runBatchPrint(r.Context(), execution, emit); runErr != nil {
		_ = emit(map[string]any{"event": "error", "ok": false, "error": runErr.Error()})
	}
}

func (s *Server) prepareBatchPrintExecution(r *http.Request, versionID int64) (batchPrintExecution, int, error) {
	var request batchPrintRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		return batchPrintExecution{}, http.StatusBadRequest, fmt.Errorf("请求格式错误")
	}
	var seconds int
	if request.Interval != nil && (string(request.Interval) == "null" || json.Unmarshal(request.Interval, &seconds) != nil || seconds < 0 || seconds > maxBatchInterval) {
		return batchPrintExecution{}, http.StatusBadRequest, fmt.Errorf("错峰间隔须为 0 至 %d 的整数秒，0 表示不等待", maxBatchInterval)
	}
	if len(request.Printers) == 0 {
		return batchPrintExecution{}, http.StatusBadRequest, fmt.Errorf("请选择至少一台打印机")
	}
	transport := strings.ToLower(strings.TrimSpace(request.Transport))
	if transport == "" {
		transport = "local"
	}
	if transport != "local" && transport != "cloud" {
		return batchPrintExecution{}, http.StatusBadRequest, fmt.Errorf("打印传输方式只支持 local 或 cloud")
	}
	version, err := s.store.ModelVersion(versionID)
	if errors.Is(err, farmstorage.ErrNoDatabase) || version == nil {
		return batchPrintExecution{}, http.StatusNotFound, fmt.Errorf("版本不存在")
	}
	if err != nil {
		return batchPrintExecution{}, http.StatusInternalServerError, err
	}
	modelID, ok := numericID(version["model_id"])
	if !ok {
		return batchPrintExecution{}, http.StatusInternalServerError, fmt.Errorf("模型版本缺少模型 ID")
	}
	model, err := s.store.ModelDetail(modelID)
	if err != nil || model == nil {
		return batchPrintExecution{}, http.StatusNotFound, fmt.Errorf("模型不存在")
	}

	storedFilename := strings.TrimSpace(stringValue(version["stored_filename"]))
	filePath := s.safeModelVersionFilePath(modelID, versionID, storedFilename)
	if filePath == "" {
		return batchPrintExecution{}, http.StatusBadRequest, fmt.Errorf("版本文件路径无效")
	}
	if info, statErr := os.Stat(filePath); statErr != nil || info.IsDir() {
		return batchPrintExecution{}, http.StatusNotFound, fmt.Errorf("版本文件不存在")
	}
	var index int
	if request.Plate != nil {
		index = *request.Plate
		if index < 1 {
			return batchPrintExecution{}, 400, fmt.Errorf("盘号无效")
		}
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return batchPrintExecution{}, 404, fmt.Errorf("版本文件不存在")
	}
	if err := applyPlate(version, raw, index); err != nil {
		return batchPrintExecution{}, 409, err
	}
	items := make([]map[string]any, 0, len(request.Printers))
	seen := make(map[string]bool)
	groups := make(map[string]string)
	ranks := make(map[string]int)
	counts := make(map[string]int)
	for _, raw := range request.Printers {
		serial := strings.ToUpper(strings.TrimSpace(raw.Serial))
		if serial == "" {
			continue
		}
		if seen[serial] {
			return batchPrintExecution{}, http.StatusBadRequest, errors.New("同一批次不能重复选择打印机")
		}
		seen[serial] = true
		printer, printerErr := s.store.PrinterForCommand(serial)
		if errors.Is(printerErr, sql.ErrNoRows) {
			return batchPrintExecution{}, http.StatusNotFound, fmt.Errorf("打印机不存在: %s", serial)
		}
		if printerErr != nil {
			return batchPrintExecution{}, http.StatusInternalServerError, printerErr
		}
		group := strings.TrimSpace(printer.MachineGroup)
		if request.Grouped && (group == "" || group == "未分组" || group != strings.TrimSpace(raw.Group)) {
			return batchPrintExecution{}, 409, errors.New("设备未分组或分组已变化，请刷新后重新确认供电回路")
		}
		groups[printer.Serial] = group
		ranks[printer.Serial] = counts[group]
		counts[group]++
		items = append(items, map[string]any{
			"serial": printer.Serial, "printer_name": printer.Name, "ams_mapping": normalizeBatchMapping(raw.AMSMapping),
		})
	}
	if len(items) == 0 {
		return batchPrintExecution{}, http.StatusBadRequest, fmt.Errorf("请选择至少一台有效打印机")
	}
	if len(items) == 1 {
		seconds = 0
	}
	if request.Grouped {
		if seconds == 0 || len(counts) < 2 {
			return batchPrintExecution{}, 400, errors.New("分组错峰需要正数间隔和至少两个设备分组")
		}
		// First printer from each group, then second, etc.; preserve input order within a round.
		sort.SliceStable(items, func(i, j int) bool {
			return ranks[stringValue(items[i]["serial"])] < ranks[stringValue(items[j]["serial"])]
		})
	}
	orderedGroups := make([]string, len(items))
	for i, item := range items {
		orderedGroups[i] = groups[stringValue(item["serial"])]
	}
	options := normalizeBatchPrintOptions(request.Options)
	requestData := map[string]any{
		"grouped": request.Grouped, "groups": orderedGroups,
		"version_id": versionID, "plate": version["plate_index"], "start_interval_seconds": seconds,
		"model_id": modelID,
		"options": map[string]any{
			"bed_leveling": options.BedLeveling, "flow_cali": options.FlowCali,
			"vibration_cali": options.VibrationCali, "timelapse": options.Timelapse,
		},
		"transport": transport,
	}
	return batchPrintExecution{groups: orderedGroups, grouped: request.Grouped, interval: time.Duration(seconds) * time.Second, raw: raw, version: version, model: model, items: items, options: options, requestData: requestData, filePath: filePath, transport: transport}, http.StatusOK, nil
}

func (s *Server) createBatchJob(execution batchPrintExecution) (map[string]any, error) {
	displayName := firstNonEmptyString(execution.model["name"], execution.version["original_filename"])
	jobItems := make([]map[string]any, 0, len(execution.items))
	for _, item := range execution.items {
		copyItem := map[string]any{}
		for key, value := range item {
			copyItem[key] = value
		}
		copyItem["display_name"] = displayName
		jobItems = append(jobItems, copyItem)
	}
	return s.store.CreateModelPrintJob(mustNumericID(execution.version["id"]), jobItems, execution.requestData)
}

// An upload may take long enough for a device to be reassigned. Check the
// confirmed circuit and account again immediately before issuing a start.
func (s *Server) checkDispatchTarget(ctx context.Context, plan batchPrintExecution, serial, group string) error {
	if plan.grouped {
		current, err := s.store.PrinterForCommand(serial)
		if err != nil || strings.TrimSpace(current.MachineGroup) != group {
			return errors.New("无法确认设备分组，请重新核对供电回路")
		}
	}
	if plan.background {
		if err := s.store.CheckBatchTarget(plan.owner, serial); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (s *Server) runBatchPrint(ctx context.Context, execution batchPrintExecution, emit func(map[string]any) error) (map[string]any, error) {
	displayName := firstNonEmptyString(execution.model["name"], execution.version["original_filename"])
	job := execution.job
	if job == nil {
		var err error
		job, err = s.createBatchJob(execution)
		if err != nil {
			return nil, err
		}
	}
	jobID := mustNumericID(job["id"])
	stop := s.batch.bind(jobID)
	// Even a dropped progress stream must leave a terminal history record.
	finished := false
	defer func() {
		if !finished && !execution.background {
			_ = s.store.InterruptModelPrintJob(jobID)
		}
	}()
	jobEvent := map[string]any{
		"start_interval_seconds": int(execution.interval / time.Second),
		"event":                  "job_created", "job": batchJobPublic(job),
		"model":   map[string]any{"id": execution.model["id"], "name": execution.model["name"]},
		"version": map[string]any{"id": execution.version["id"], "original_filename": execution.version["original_filename"]},
		"total":   len(execution.items), "grouped": execution.grouped,
	}
	if err := emit(jobEvent); err != nil {
		return nil, err
	}
	rawBytes := execution.raw
	if err := emit(map[string]any{"event": "file_ready", "filename": execution.version["original_filename"], "size": len(rawBytes)}); err != nil {
		return nil, err
	}
	requirements := map[string]any{
		"nozzle": objectOrEmpty(execution.version["nozzle"]), "filaments": listOrEmpty(execution.version["filaments"]),
		"plate_gcode": execution.version["plate_gcode"],
		"bed_type":    valueOrEmpty(execution.version["bed_type"]), "printer_model": modelVersionPrinterModel(execution.version),
	}
	var cloudPlate map[string]any
	if execution.transport == "cloud" {
		details, inspectErr := cloudprint.Inspect3MF(execution.filePath, stringValue(execution.version["original_filename"]))
		if inspectErr != nil {
			return nil, inspectErr
		}
		cloudPlate, inspectErr = cloudprint.SelectPlate(details, cloudPlateIndex(stringValue(requirements["plate_gcode"]), details))
		if inspectErr != nil {
			return nil, inspectErr
		}
	}
	createdItems, _ := job["items"].([]map[string]any)
	results := make([]map[string]any, 0, len(createdItems))
	deadlines := make(map[string]time.Time)
	var group string
	afterCommand := func() {
		due := time.Now().Add(execution.interval)
		deadlines[group] = due
		if execution.background {
			s.batch.recordCooldown(due)
		}
	}
	cancelled := 0
	for index, item := range createdItems {
		serial := strings.ToUpper(stringValue(item["serial"]))
		printerName := stringValue(item["printer_name"])
		if execution.grouped {
			group = execution.groups[index]
		}
		due := deadlines[group]
		if execution.floor.After(due) {
			due = execution.floor
		}
		proceed, waitErr := waitBatchTurn(ctx, stop, due, func(remaining int) error {
			return emit(map[string]any{"event": "printer_wait", "index": index + 1, "total": len(createdItems), "serial": serial, "printer_name": printerName, "remaining_seconds": remaining})
		})
		if waitErr != nil {
			return nil, waitErr
		}
		if !proceed {
			cancelled = len(createdItems) - index
			if err := s.store.CancelPendingModelPrintItems(jobID); err != nil {
				return nil, err
			}
			for _, rest := range createdItems[index:] {
				results = append(results, map[string]any{"serial": rest["serial"], "printer_name": rest["printer_name"], "ok": false, "cancelled": true, "error": "已取消，未下发"})
			}
			break
		}
		if execution.background {
			if err := s.store.CheckBatchTarget(execution.owner, serial); err != nil {
				return nil, err
			}
		}
		startEvent := map[string]any{"event": "printer_start", "index": index + 1, "total": len(createdItems), "serial": serial, "printer_name": printerName}
		if err := emit(startEvent); err != nil {
			return nil, err
		}
		printer, printerView, loadErr := s.batchCommandPrinter(serial)
		var mapping []int
		var validationErr error
		useAMS := !mappingUsesExternalSpool(normalizeBatchMapping(listOrEmpty(item["ams_mapping"]))) && len(listOrEmpty(item["ams_mapping"])) > 0
		if execution.transport == "cloud" {
			mapping, validationErr = validateCloudPrinter(printer, printerView, requirements, listOrEmpty(item["ams_mapping"]), useAMS)
		} else {
			mapping, validationErr = validateBatchPrinter(printer, printerView, requirements, listOrEmpty(item["ams_mapping"]))
		}
		if execution.grouped && strings.TrimSpace(stringValue(printerView["machine_group"])) != group {
			return nil, errors.New("无法确认设备分组，请重新核对供电回路")
		}
		if loadErr != nil {
			validationErr = loadErr
		}
		if validationErr != nil {
			itemResult := map[string]any{"serial": serial, "printer_name": printerName, "ok": false, "error": validationErr.Error()}
			if err := s.store.UpdateModelPrintJobItem(mustNumericID(item["id"]), "failed", map[string]any{"error": validationErr.Error()}, validationErr.Error(), "", ""); err != nil {
				return nil, fmt.Errorf("下发记录保存失败，请核对设备状态：%w", err)
			}
			results = append(results, itemResult)
			if err := emit(map[string]any{"event": "printer_done", "index": index + 1, "total": len(createdItems), "result": itemResult}); err != nil {
				return nil, err
			}
			continue
		}
		if err := emit(map[string]any{"event": "printer_upload", "index": index + 1, "total": len(createdItems), "serial": serial, "printer_name": printer.Name}); err != nil {
			return nil, err
		}
		printerOptions := printOptionsForPrinter(execution.options, printer)
		if execution.transport == "cloud" {
			if err := emit(map[string]any{"event": "printer_dispatch", "index": index + 1, "total": len(createdItems), "serial": serial, "printer_name": printer.Name, "print_file": execution.version["original_filename"], "transport": "cloud"}); err != nil {
				return nil, err
			}
			if err := s.checkDispatchTarget(ctx, execution, serial, group); err != nil {
				return nil, err
			}
			cloudResult, cloudErr := s.executeCloudPrint(ctx, printer, printerView, execution.filePath, cloudPlate, displayName, mapping, useAMS, printerOptions)
			// The bridge may have sent a start even when its receipt timed out.
			afterCommand()
			if cloudErr != nil {
				// The background queue is polled across clients. Never surface raw
				// bridge or transport diagnostics there (they may include connection data).
				if execution.background {
					cloudErr = errors.New("云下发未确认，请核对设备状态")
				}
				itemResult := batchFailureResult(printer, cloudErr)
				if err := s.store.UpdateModelPrintJobItem(mustNumericID(item["id"]), "failed", map[string]any{"error": cloudErr.Error()}, cloudErr.Error(), "", ""); err != nil {
					return nil, fmt.Errorf("下发记录保存失败，请核对设备状态：%w", err)
				}
				results = append(results, itemResult)
				if err := emit(map[string]any{"event": "printer_done", "index": index + 1, "total": len(createdItems), "result": itemResult}); err != nil {
					return nil, err
				}
				continue
			}
			ok := boolFromAny(cloudResult["ok"])
			errorText := stringValue(cloudResult["error"])
			status := "ok"
			if !ok {
				status = "failed"
				if errorText == "" {
					errorText = "云打印已下发，但未确认打印机进入任务"
				}
			}
			if ok && strings.TrimSpace(stringValue(requirements["bed_type"])) != "" {
				_ = s.store.UpdatePrinterBedType(serial, printers.ProjectBedType(stringValue(requirements["bed_type"])))
			}
			if execution.background && errorText != "" {
				errorText = "云下发未确认，请核对设备状态"
			}
			if err := s.store.UpdateModelPrintJobItem(mustNumericID(item["id"]), status, cloudResult, errorText, "cloud:"+stringValue(cloudResult["task_id"]), displayName); err != nil {
				return nil, fmt.Errorf("下发记录保存失败，请核对设备状态：%w", err)
			}
			itemResult := map[string]any{"serial": serial, "printer_name": printer.Name, "ok": ok, "transport": "cloud", "result": cloudResult, "error": errorText}
			results = append(results, itemResult)
			if err := emit(map[string]any{"event": "printer_done", "index": index + 1, "total": len(createdItems), "result": itemResult}); err != nil {
				return nil, err
			}
			continue
		}
		mirrorName, uploadErr := s.printerTransport.UploadProject(ctx, printer, stringValue(execution.version["stored_filename"]), rawBytes)
		if uploadErr != nil {
			if execution.background {
				uploadErr = errors.New("文件上传失败，请检查设备连接和存储空间")
			}
			itemResult := batchFailureResult(printer, uploadErr)
			if err := s.store.UpdateModelPrintJobItem(mustNumericID(item["id"]), "failed", map[string]any{"error": uploadErr.Error()}, uploadErr.Error(), "", ""); err != nil {
				return nil, fmt.Errorf("下发记录保存失败，请核对设备状态：%w", err)
			}
			results = append(results, itemResult)
			if err := emit(map[string]any{"event": "printer_done", "index": index + 1, "total": len(createdItems), "result": itemResult}); err != nil {
				return nil, err
			}
			continue
		}
		if err := emit(map[string]any{"event": "printer_dispatch", "index": index + 1, "total": len(createdItems), "serial": serial, "printer_name": printer.Name, "print_file": mirrorName}); err != nil {
			return nil, err
		}
		payload := printers.ProjectPayload(mirrorName, printers.ProjectOptions{
			PlateGCode: stringValue(requirements["plate_gcode"]), BedType: stringValue(requirements["bed_type"]),
			BedLeveling: printerOptions.BedLeveling, FlowCali: printerOptions.FlowCali,
			VibrationCali: printerOptions.VibrationCali, Timelapse: printerOptions.Timelapse,
			UseAMS: len(mapping) > 0, AMSMapping: mapping,
		})
		if err := s.checkDispatchTarget(ctx, execution, serial, group); err != nil {
			return nil, err
		}
		commandResult := s.printerTransport.PublishProject(ctx, printer, payload)
		afterCommand()
		ok := commandResult.OK && !commandResult.Rejected()
		if ok && strings.TrimSpace(stringValue(requirements["bed_type"])) != "" {
			_ = s.store.UpdatePrinterBedType(serial, printers.ProjectBedType(stringValue(requirements["bed_type"])))
		}
		itemResult := map[string]any{"serial": serial, "printer_name": printer.Name, "ok": ok, "result": commandResult, "payload": payload}
		errorText := commandResult.Error
		status := "ok"
		if !ok {
			status = "failed"
			if errorText == "" {
				errorText = "打印机拒绝打印命令"
			}
		}
		if execution.background && commandResult.Error != "" {
			errorText = "本地下发未确认，请核对设备状态"
		}
		storeResult := map[string]any{"payload": payload, "result": commandResult}
		if err := s.store.UpdateModelPrintJobItem(mustNumericID(item["id"]), status, storeResult, errorText, mirrorName, displayName); err != nil {
			return nil, fmt.Errorf("下发记录保存失败，请核对设备状态：%w", err)
		}
		results = append(results, itemResult)
		if err := emit(map[string]any{"event": "printer_done", "index": index + 1, "total": len(createdItems), "result": itemResult}); err != nil {
			return nil, err
		}
	}
	successCount := 0
	for _, result := range results {
		if boolFromAny(result["ok"]) {
			successCount++
		}
	}
	finished = true
	failedCount := len(results) - successCount - cancelled
	status := "completed"
	if cancelled > 0 {
		status = "cancelled"
	} else if failedCount > 0 && successCount > 0 {
		status = "partial_failed"
	} else if successCount == 0 {
		status = "failed"
	}
	result := map[string]any{
		"ok": successCount > 0, "status": status, "job": batchJobPublic(job),
		"version": map[string]any{"id": execution.version["id"], "model_id": execution.version["model_id"], "version_no": execution.version["version_no"], "original_filename": execution.version["original_filename"]},
		"results": results, "success_count": successCount, "failed_count": failedCount, "cancelled_count": cancelled,
	}
	if err := emit(map[string]any{"event": "complete", "result": result}); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Server) batchCommandPrinter(serial string) (printers.Printer, map[string]any, error) {
	record, err := s.store.PrinterForCommand(serial)
	if err != nil {
		return printers.Printer{}, nil, err
	}
	printer := printers.Printer{
		Serial: record.Serial, Name: record.Name, Model: record.Model, Host: record.Host, AccessCode: record.AccessCode,
		Online: record.Online, LocalMQTTEnabled: record.LocalMQTTEnabled, NozzleDiameter: record.NozzleDiameter,
		NozzleType: record.NozzleType, BedType: record.BedType, PrintStatus: record.PrintStatus, LastStatusPayload: record.LastStatusPayload,
	}
	return printer, commandPrinterView(record), nil
}

func commandPrinterView(record farmstorage.CommandPrinter) map[string]any {
	printData := objectOrEmpty(record.LastStatusPayload["print"])
	state := strings.ToLower(firstNonEmptyString(printData["gcode_state"], record.PrintStatus))
	active := strings.Contains(state, "running") || strings.Contains(state, "printing") || strings.Contains(state, "pause")
	return map[string]any{
		"machine_group": record.MachineGroup, "serial": record.Serial, "name": record.Name, "model": record.Model, "host": record.Host, "online": record.Online,
		"bed_type":           record.BedType,
		"local_mqtt_enabled": record.LocalMQTTEnabled, "has_access_code": strings.TrimSpace(record.AccessCode) != "", "print_status": record.PrintStatus,
		"nozzle":          map[string]any{"diameter": record.NozzleDiameter, "type": record.NozzleType},
		"job":             map[string]any{"active": active, "status": map[string]any{"state": state, "label": state}},
		"storage_context": map[string]any{"ams_options": commandFilamentOptions(printData)},
	}
}

func commandFilamentOptions(printData map[string]any) []any {
	result := []any{}
	ams := objectOrEmpty(printData["ams"])
	for _, rawUnit := range listOrEmpty(ams["ams"]) {
		unit, ok := rawUnit.(map[string]any)
		if !ok {
			continue
		}
		unitID, unitErr := strconv.Atoi(firstNonEmptyString(unit["id"], unit["ams_id"]))
		for _, rawTray := range listOrEmpty(unit["tray"]) {
			tray, ok := rawTray.(map[string]any)
			if !ok || !batchTrayInstalled(tray) {
				continue
			}
			slotID := stringValue(tray["id"])
			if slotID != "" {
				rawID := slotID
				if slot, slotErr := strconv.Atoi(slotID); unitErr == nil && slotErr == nil {
					rawID = strconv.Itoa(unitID*4 + slot)
				}
				result = append(result, map[string]any{
					"raw_id": rawID, "label": fmt.Sprintf("AMS %s 通道 %d", firstNonEmptyString(unit["id"], unit["ams_id"]), mustAtoi(slotID)+1),
					"type": strings.ToUpper(stringValue(tray["tray_type"])), "name": firstNonEmptyString(tray["tray_id_name"], tray["tray_sub_brands"]),
					"color_text": stringValue(tray["tray_color"]), "external": false,
				})
			}
		}
	}
	if tray := objectOrEmpty(printData["vt_tray"]); len(tray) > 0 && batchTrayInstalled(tray) {
		result = append(result, map[string]any{"raw_id": externalSpoolMappingID, "type": strings.ToUpper(stringValue(tray["tray_type"])), "external": true})
	}
	return result
}

func mustAtoi(value string) int {
	result, _ := strconv.Atoi(value)
	return result
}

func batchTrayInstalled(tray map[string]any) bool {
	if value, ok := tray["id"].(float64); ok && int(value) == 255 {
		return false
	}
	id := strings.ToLower(stringValue(tray["id"]))
	if id == "255" || id == "-1" || id == "none" || id == "null" {
		return false
	}
	return strings.TrimSpace(stringValue(tray["tray_type"])) != "" || strings.TrimSpace(stringValue(tray["tray_color"])) != "" || strings.TrimSpace(stringValue(tray["tray_id_name"])) != ""
}

func validateBatchPrinter(printer printers.Printer, view map[string]any, requirements map[string]any, selected []any) ([]int, error) {
	if reason := farmstorage.PrintBlockReason(printer.Model); reason != "" {
		return nil, errors.New(reason)
	}
	name := firstNonEmptyString(printer.Name, printer.Serial)
	if !printer.Online {
		return nil, fmt.Errorf("%s 离线，不能批量打印", name)
	}
	if !printer.LocalMQTTEnabled {
		return nil, fmt.Errorf("%s 本地 MQTT 未连接，不能批量打印", name)
	}
	if strings.TrimSpace(printer.Host) == "" {
		return nil, fmt.Errorf("%s 缺少 IP，不能批量打印", name)
	}
	if strings.TrimSpace(printer.AccessCode) == "" {
		return nil, fmt.Errorf("%s 缺少 Access Code，不能批量打印", name)
	}
	if reason := batchPrinterBusyReason(view); reason != "" {
		return nil, fmt.Errorf("%s %s，不能批量打印", name, reason)
	}
	if reason := nozzleMismatchReason(view, objectOrEmpty(requirements["nozzle"])); reason != "" {
		return nil, errors.New(reason)
	}
	if reason := printerModelMismatchReason(view, objectOrEmpty(requirements["printer_model"])); reason != "" {
		return nil, errors.New(reason)
	}
	return validateBatchMapping(view, listOrEmpty(requirements["filaments"]), selected)
}

func validateBatchMapping(view map[string]any, filaments []any, selected []any) ([]int, error) {
	selectedIDs := normalizeBatchMapping(selected)
	options := map[string]map[string]any{}
	for _, raw := range batchFilamentOptions(view, filaments) {
		if option, ok := raw.(map[string]any); ok {
			options[stringValue(option["raw_id"])] = option
		}
	}
	if mappingUsesExternalSpool(selectedIDs) {
		if len(filaments) > 1 {
			return nil, fmt.Errorf("多耗材模型不能仅使用外挂耗材")
		}
		external := options[externalSpoolMappingID]
		if external == nil {
			return nil, fmt.Errorf("外挂耗材不可用")
		}
		if len(filaments) == 1 {
			required := filamentType(filaments[0])
			actual := strings.ToUpper(stringValue(external["type"]))
			if required != "" && actual != "" && required != actual {
				return nil, fmt.Errorf("外挂耗材材质不匹配：模型需要 %s，外挂耗材是 %s", required, actual)
			}
		}
		return nil, nil
	}
	if len(filaments) == 0 {
		return nil, nil
	}
	if len(selectedIDs) < len(filaments) {
		return nil, fmt.Errorf("请为模型每个耗材槽选择 AMS 通道")
	}
	mapping := make([]int, 0, len(filaments))
	for index, rawFilament := range filaments {
		selectedID := selectedIDs[index]
		option := options[selectedID]
		if option == nil || boolFromAny(option["external"]) {
			return nil, fmt.Errorf("耗材槽 %d 选择的 AMS 通道不存在", index+1)
		}
		required := filamentType(rawFilament)
		actual := strings.ToUpper(stringValue(option["type"]))
		if required != "" && actual != "" && required != actual {
			return nil, fmt.Errorf("耗材槽 %d 材质不匹配：模型需要 %s，所选通道是 %s", index+1, required, actual)
		}
		channel, err := strconv.Atoi(selectedID)
		if err != nil {
			return nil, fmt.Errorf("AMS 通道编号无效：%s", selectedID)
		}
		mapping = append(mapping, channel)
	}
	return mapping, nil
}

func normalizeBatchMapping(values []any) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		text := strings.TrimSpace(fmt.Sprint(value))
		if number, ok := value.(float64); ok {
			text = strconv.FormatInt(int64(number), 10)
		}
		if text != "" {
			result = append(result, text)
		}
	}
	return result
}

func mappingUsesExternalSpool(values []string) bool {
	if len(values) == 0 {
		return false
	}
	for _, value := range values {
		if value != externalSpoolMappingID {
			return false
		}
	}
	return true
}

func filamentType(value any) string {
	filament, _ := value.(map[string]any)
	return strings.ToUpper(stringValue(filament["type"]))
}

func normalizeBatchPrintOptions(raw map[string]any) batchPrintOptions {
	return batchPrintOptions{
		BedLeveling: boolWithDefault(raw["bed_leveling"], true), FlowCali: boolWithDefault(raw["flow_cali"], false),
		VibrationCali: boolWithDefault(raw["vibration_cali"], false), Timelapse: boolWithDefault(raw["timelapse"], false),
	}
}

func printOptionsForPrinter(options batchPrintOptions, printer printers.Printer) batchPrintOptions {
	if threemf.NormalizePrinterModel(printer.Model) == "P1S" {
		options.FlowCali = false
		options.VibrationCali = false
	}
	return options
}

func boolWithDefault(value any, fallback bool) bool {
	if value == nil {
		return fallback
	}
	switch item := value.(type) {
	case bool:
		return item
	case float64:
		return item != 0
	case string:
		switch strings.ToLower(strings.TrimSpace(item)) {
		case "1", "true", "yes", "on", "y":
			return true
		case "0", "false", "no", "off", "n":
			return false
		}
	}
	return fallback
}

func batchJobPublic(job map[string]any) map[string]any {
	return map[string]any{"id": job["id"], "model_id": job["model_id"], "version_id": job["version_id"]}
}

func batchFailureResult(printer printers.Printer, err error) map[string]any {
	return map[string]any{"serial": printer.Serial, "printer_name": printer.Name, "ok": false, "error": err.Error()}
}

func mustNumericID(value any) int64 {
	result, _ := numericID(value)
	return result
}
