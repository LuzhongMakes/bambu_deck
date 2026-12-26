package storage

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"bambu-deck-go/internal/cloud"
)

var speedLabels = map[int]string{
	1: "静音",
	2: "标准",
	3: "运动",
	4: "狂暴",
}

var printErrorMessages = map[int]map[string]string{
	50364420: {
		"title":       "缺料暂停",
		"description": "打印机上报 print_error=50364420，通常表示当前打印因耗材不足或缺料进入暂停。",
		"suggestion":  "请检查耗材是否耗尽、断料或未正确送入，处理后在打印机或页面继续打印。",
	},
}

type printerSnapshot struct {
	Serial            string
	Name              string
	Model             string
	AccessCode        string
	MachineGroup      string
	Host              string
	Online            bool
	PrintStatus       string
	NozzleDiameter    any
	NozzleType        string
	BedType           string
	LocalMQTTEnabled  bool
	LastStatusSource  string
	LastStatusPayload map[string]any
	UpdatedAt         string
}

func buildPrinterView(printer printerSnapshot, hmsMappings ...map[string]map[string]string) map[string]any {
	payload := printer.LastStatusPayload
	printData := map[string]any{}
	if printer.Online {
		if value, ok := payload["print"].(map[string]any); ok {
			printData = value
		}
	}
	cloudTask := matchingCloudTask(payload, printData, printer.Serial)
	modelName := firstClean(cloudTask["name"], printData["subtask_name"], printData["gcode_file"], printData["project_name"])
	if modelName == "" {
		modelName = "未获取到模型名"
	}
	speedLevel := intFromAny(printData["spd_lvl"], 0)
	progress := intFromAny(printData["mc_percent"], 0)
	lightMode := lightMode(printData)
	statusRaw := cleanAny(printData["gcode_state"])
	if statusRaw == "" {
		statusRaw = printer.PrintStatus
	}
	status := jobStatus(statusRaw)
	state, _ := status["state"].(string)
	activeJob := state == "running" || state == "paused"
	startedAt, startedAtSource := "", ""
	if activeJob {
		startedAt, startedAtSource = jobStartedAt(printData, cloudTask)
	}
	if !activeJob {
		modelName = "未打印"
		progress = 0
	}
	nozzleType := cleanAny(printData["nozzle_type"])
	if nozzleType == "" {
		nozzleType = printer.NozzleType
	}
	nozzleDiameter := floatFromAny(printData["nozzle_diameter"])
	if nozzleDiameter == nil {
		nozzleDiameter = printer.NozzleDiameter
	}
	return map[string]any{
		"serial":             printer.Serial,
		"name":               printer.Name,
		"model":              printer.Model,
		"machine_group":      printer.MachineGroup,
		"bed_type":           printer.BedType,
		"host":               printer.Host,
		"online":             printer.Online,
		"print_status":       valueOrDefault(printer.PrintStatus, valueOrDefault(cleanAny(printData["gcode_state"]), "待同步")),
		"has_access_code":    strings.TrimSpace(printer.AccessCode) != "",
		"local_mqtt_enabled": printer.LocalMQTTEnabled,
		"updated_at":         printer.UpdatedAt,
		"connection":         connectionSource(printer.LastStatusSource, printer.LocalMQTTEnabled),
		"job": map[string]any{
			"name":              modelName,
			"file":              activeString(printData["gcode_file"], activeJob),
			"type":              activeString(printData["print_type"], activeJob),
			"status":            status,
			"progress":          progress,
			"remaining_minutes": activeInt(printData["mc_remaining_time"], activeJob),
			"current_layer":     activeInt(printData["layer_num"], activeJob),
			"total_layers":      activeInt(printData["total_layer_num"], activeJob),
			"thumbnail_url":     activeCloudThumbnail(cloudTask, printData, activeJob),
			"cloud_task":        activeCloudTask(cloudTask, activeJob),
			"started_at":        startedAt,
			"started_at_source": startedAtSource,
			"active":            activeJob,
		},
		"temperature": map[string]any{
			"nozzle":        floatFromAny(printData["nozzle_temper"]),
			"nozzle_target": floatFromAny(printData["nozzle_target_temper"]),
			"bed":           floatFromAny(printData["bed_temper"]),
			"bed_target":    floatFromAny(printData["bed_target_temper"]),
			"chamber":       floatFromAny(printData["chamber_temper"]),
		},
		"nozzle": map[string]any{
			"type":       nozzleType,
			"type_label": nozzleTypeLabel(nozzleType),
			"diameter":   nozzleDiameter,
		},
		"speed": map[string]any{
			"level":   speedLevel,
			"label":   valueOrDefault(speedLabels[speedLevel], "未知"),
			"percent": intFromAny(printData["spd_mag"], 0),
		},
		"light": map[string]any{
			"mode": lightMode,
			"on":   lightMode == "on",
		},
		"fans":           fansView(printData),
		"hms":            hmsView(printData, firstHMSMappings(hmsMappings)),
		"ams_units":      amsUnits(printData, activeJob),
		"external_spool": externalSpool(printData, activeJob),
		"offline":        offlineView(payload, printer.Online),
	}
}

func matchingCloudTask(payload map[string]any, printData map[string]any, serial string) map[string]any {
	task, ok := payload["bambu_deck_cloud_task"].(map[string]any)
	if !ok || task["active"] != true || !strings.EqualFold(cleanAny(task["serial"]), strings.TrimSpace(serial)) {
		return map[string]any{}
	}
	if !cloud.TaskMatchesPrint(task, printData) {
		return map[string]any{}
	}
	return task
}

func activeCloudThumbnail(task map[string]any, printData map[string]any, active bool) string {
	if !active {
		return ""
	}
	return firstClean(task["thumbnail_url"], activeThumbnail(printData, true))
}

func activeCloudTask(task map[string]any, active bool) map[string]any {
	if !active || len(task) == 0 {
		return map[string]any{}
	}
	return task
}

func jobStartedAt(printData map[string]any, cloudTask map[string]any) (string, string) {
	for _, key := range []string{"gcode_start_time", "task_start_time", "start_time", "startTime"} {
		if normalized := normalizeJobTime(printData[key]); normalized != "" {
			return normalized, "mqtt"
		}
	}
	if normalized := normalizeJobTime(cloudTask["start_time"]); normalized != "" {
		return normalized, "cloud_api"
	}
	return "", ""
}

func normalizeJobTime(value any) string {
	raw := cleanAny(value)
	if raw == "" || raw == "0" || raw == "-1" {
		return ""
	}
	if timestamp, err := strconv.ParseFloat(raw, 64); err == nil {
		if timestamp > 10_000_000_000 {
			timestamp /= 1000
		}
		if timestamp < 946_684_800 {
			return ""
		}
		return time.Unix(int64(timestamp), 0).UTC().Format(time.RFC3339)
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
			if candidate, candidateErr := time.ParseInLocation(layout, raw, time.UTC); candidateErr == nil {
				return candidate.UTC().Format(time.RFC3339)
			}
		}
		return ""
	}
	return parsed.UTC().Format(time.RFC3339)
}

func hmsView(printData map[string]any, hmsMappings map[string]map[string]string) map[string]any {
	rawItems, _ := printData["hms"].([]any)
	items := []any{}
	for index, raw := range rawItems {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		code := hmsCode(item["attr"], item["code"])
		items = append(items, map[string]any{
			"index":      index + 1,
			"hms_code":   code,
			"message":    hmsMessage(code, hmsMappings),
			"wiki_url":   "https://wiki.bambulab.com/en/x1/troubleshooting/hmscode",
			"code":       valueOrDefault(cleanAny(item["code"]), "-"),
			"attr":       valueOrDefault(cleanAny(item["attr"]), "-"),
			"action":     valueOrDefault(cleanAny(item["action"]), "-"),
			"timestamp":  valueOrDefault(cleanAny(item["timestamp"]), "-"),
			"time_label": hmsTimeLabel(cleanAny(item["timestamp"])),
		})
	}
	printError := intFromAny(printData["print_error"], 0)
	if printError != 0 {
		if item := printErrorItem(printError, len(items)+1); item != nil {
			items = append(items, item)
		}
	}
	msg := intFromAny(printData["msg"], 0)
	active := len(items) > 0 || printError != 0 || msg != 0
	return map[string]any{
		"active":      active,
		"severity":    map[bool]string{true: "error", false: "ok"}[active],
		"label":       map[bool]string{true: "发现异常", false: "正常"}[active],
		"count":       len(items),
		"print_error": printError,
		"msg":         msg,
		"items":       items,
	}
}

func printErrorItem(printError int, index int) map[string]any {
	message, ok := printErrorMessages[printError]
	if !ok {
		return nil
	}
	return map[string]any{
		"index":    index,
		"hms_code": fmt.Sprintf("PRINT_ERROR_%d", printError),
		"message": map[string]any{
			"known":       true,
			"source":      "print_error",
			"title":       message["title"],
			"description": message["description"],
			"suggestion":  message["suggestion"],
		},
		"wiki_url":   "",
		"code":       fmt.Sprintf("%d", printError),
		"attr":       "print_error",
		"action":     "-",
		"timestamp":  "-",
		"time_label": "打印错误码",
	}
}

func hmsCode(attr any, code any) string {
	attrInt, okAttr := int64FromAny(attr)
	codeInt, okCode := int64FromAny(code)
	if !okAttr || !okCode {
		return ""
	}
	attrHex := fmt.Sprintf("%08X", uint32(attrInt))
	codeHex := fmt.Sprintf("%08X", uint32(codeInt))
	return fmt.Sprintf("HMS_%s_%s_%s_%s", attrHex[:4], attrHex[4:], codeHex[:4], codeHex[4:])
}

func hmsMessage(code string, hmsMappings map[string]map[string]string) map[string]any {
	key := hmsCodeKey(code)
	if mapping, ok := hmsMappings[key]; ok && strings.TrimSpace(mapping["title"]) != "" {
		source := strings.TrimSpace(mapping["source"])
		if source == "" {
			source = "local"
		}
		return map[string]any{
			"known":       true,
			"source":      source,
			"title":       strings.TrimSpace(mapping["title"]),
			"description": strings.TrimSpace(mapping["description"]),
			"suggestion":  strings.TrimSpace(mapping["suggestion"]),
		}
	}
	return map[string]any{
		"known":       false,
		"source":      "unknown",
		"title":       "未知 HMS 异常",
		"description": "本地 HMS 维护表中还没有这个错误码。",
		"suggestion":  "点击维护说明，录入中文注释和处理建议后会保存到本地数据库。",
	}
}

func firstHMSMappings(values []map[string]map[string]string) map[string]map[string]string {
	if len(values) > 0 && values[0] != nil {
		return values[0]
	}
	return map[string]map[string]string{}
}

func amsUnits(printData map[string]any, activeJob bool) []any {
	ams, ok := printData["ams"].(map[string]any)
	if !ok {
		return []any{}
	}
	units, ok := ams["ams"].([]any)
	if !ok {
		return []any{}
	}
	activeTray := ""
	if activeJob {
		activeTray = cleanAny(ams["tray_now"])
	}
	result := []any{}
	for _, rawUnit := range units {
		unit, ok := rawUnit.(map[string]any)
		if !ok {
			continue
		}
		unitID := firstClean(unit["id"], unit["ams_id"])
		rawTrays, _ := unit["tray"].([]any)
		trays := []any{}
		for _, rawTray := range rawTrays {
			tray, ok := rawTray.(map[string]any)
			if !ok {
				continue
			}
			trays = append(trays, trayView(tray, isActiveAMSTray(activeTray, unitID, tray)))
		}
		result = append(result, map[string]any{
			"id":           valueOrDefault(unitID, "AMS"),
			"serial":       cleanAny(unit["ams_id"]),
			"humidity":     cleanAny(unit["humidity"]),
			"humidity_raw": cleanAny(unit["humidity_raw"]),
			"temp":         cleanAny(unit["temp"]),
			"trays":        trays,
		})
	}
	return result
}

func externalSpool(printData map[string]any, activeJob bool) any {
	tray, ok := printData["vt_tray"].(map[string]any)
	if !ok {
		return nil
	}
	view := trayView(tray, activeJob && trayInstalled(tray) && externalSpoolActive(printData))
	view["label"] = "外挂耗材"
	return view
}

func trayView(tray map[string]any, active bool) map[string]any {
	installed := trayInstalled(tray)
	material := cleanAny(tray["tray_type"])
	knownMaterial := installed && material != "" && !stringIn(strings.ToLower(material), "unknown", "unknow", "n/a", "na")
	rawID := cleanAny(tray["id"])
	statusState := "ready"
	statusLabel := "已识别"
	statusType := material
	statusDetail := ""
	if !installed {
		statusState, statusLabel, statusType, statusDetail = "empty", "空槽", "空槽", "未安装耗材"
	} else if !knownMaterial {
		statusState, statusLabel, statusType, statusDetail = "unknown", "未设置", "未设置", "有耗材，未设置规格/颜色"
	}
	colorText := cleanAny(tray["tray_color"])
	color := "#f8fafc"
	if installed {
		color = cssColor(colorText)
	}
	return map[string]any{
		"id":             displayTrayID(rawID),
		"raw_id":         rawID,
		"active":         active && installed,
		"installed":      installed,
		"known_material": knownMaterial,
		"type":           statusType,
		"status":         statusLabel,
		"status_class":   statusState,
		"detail":         statusDetail,
		"name":           cleanAny(tray["tray_id_name"]),
		"sub_brand":      cleanAny(tray["tray_sub_brands"]),
		"color":          color,
		"color_text":     colorText,
		"remain":         intFromAny(tray["remain"], -1),
		"state":          cleanAny(tray["state"]),
		"temp_min":       cleanAny(tray["nozzle_temp_min"]),
		"temp_max":       cleanAny(tray["nozzle_temp_max"]),
	}
}

func amsOptions(payload map[string]any, colorMappings map[string]string) []any {
	printData, _ := payload["print"].(map[string]any)
	ams, _ := printData["ams"].(map[string]any)
	units, _ := ams["ams"].([]any)
	result := []any{}
	for _, rawUnit := range units {
		unit, ok := rawUnit.(map[string]any)
		if !ok {
			continue
		}
		unitID := valueOrDefault(firstClean(unit["id"], unit["ams_id"]), "AMS")
		unitIndex, unitErr := strconv.Atoi(unitID)
		rawTrays, _ := unit["tray"].([]any)
		for _, rawTray := range rawTrays {
			tray, ok := rawTray.(map[string]any)
			if !ok || !trayInstalled(tray) {
				continue
			}
			slotID := cleanAny(tray["id"])
			if slotID == "" {
				continue
			}
			rawID := slotID
			if slotIndex, slotErr := strconv.Atoi(slotID); unitErr == nil && slotErr == nil {
				rawID = strconv.Itoa(unitIndex*4 + slotIndex)
			}
			colorText := cleanAny(tray["tray_color"])
			result = append(result, map[string]any{
				"raw_id":      rawID,
				"label":       "AMS " + unitID + " 通道 " + displayAMSSlot(slotID),
				"type":        strings.ToUpper(cleanAny(tray["tray_type"])),
				"name":        firstClean(tray["tray_id_name"], tray["tray_sub_brands"]),
				"color":       cssColor(colorText),
				"color_text":  colorText,
				"color_label": filamentColorLabel(colorText, colorMappings),
			})
		}
	}
	if tray, ok := printData["vt_tray"].(map[string]any); ok && trayInstalled(tray) {
		colorText := cleanAny(tray["tray_color"])
		result = append(result, map[string]any{
			"raw_id":      "__external_spool__",
			"label":       "外挂耗材",
			"type":        strings.ToUpper(cleanAny(tray["tray_type"])),
			"name":        firstClean(tray["tray_id_name"], tray["tray_sub_brands"]),
			"color":       cssColor(colorText),
			"color_text":  colorText,
			"color_label": filamentColorLabel(colorText, colorMappings),
			"source":      "external_spool",
			"external":    true,
		})
	}
	return result
}

func applyFilamentColorMappings(view map[string]any, colorMappings map[string]string) {
	units, _ := view["ams_units"].([]any)
	for _, rawUnit := range units {
		unit, ok := rawUnit.(map[string]any)
		if !ok {
			continue
		}
		trays, _ := unit["trays"].([]any)
		for _, rawTray := range trays {
			if tray, ok := rawTray.(map[string]any); ok {
				tray["color_label"] = filamentColorLabel(cleanAny(tray["color_text"]), colorMappings)
			}
		}
	}
	if external, ok := view["external_spool"].(map[string]any); ok {
		external["color_label"] = filamentColorLabel(cleanAny(external["color_text"]), colorMappings)
	}
}

func applyModelLibraryJobName(db *sql.DB, serial string, view map[string]any) {
	job, ok := view["job"].(map[string]any)
	if !ok || job["active"] != true {
		return
	}
	candidates := []string{cleanAny(job["file"]), cleanAny(job["name"])}
	for _, candidate := range candidates {
		match := findModelPrintForFile(db, serial, candidate)
		if match == nil {
			continue
		}
		displayName := firstClean(match["display_name"], match["model_name"])
		if displayName == "" {
			return
		}
		rawName := cleanAny(job["name"])
		job["raw_name"] = rawName
		job["name"] = displayName
		job["mapped_from_model_library"] = true
		job["model_library"] = map[string]any{
			"job_id":           match["job_id"],
			"model_id":         match["model_id"],
			"version_id":       match["version_id"],
			"model_name":       match["model_name"],
			"version_filename": match["version_filename"],
			"print_file":       match["print_file"],
			"bed_type":         match["bed_type"],
			"plate_gcode":      match["plate_gcode"],
			"print_time":       match["print_time"],
			"filament_usage":   match["filament_usage"],
		}
		return
	}
}

func findModelPrintForFile(db *sql.DB, serial string, filename string) map[string]any {
	cleanSerial := strings.ToUpper(strings.TrimSpace(serial))
	cleanFile := filepath.Base(strings.TrimSpace(filename))
	if cleanSerial == "" || cleanFile == "." || cleanFile == "" {
		return nil
	}
	row := db.QueryRow(`
		SELECT
			items.print_file,
			items.display_name,
			items.status,
			jobs.id AS job_id,
			jobs.model_id,
			jobs.version_id,
			models.name AS model_name,
			versions.original_filename,
			versions.metadata_json,
			versions.bed_type,
			versions.plate_gcode
		FROM model_print_job_items AS items
		JOIN model_print_jobs AS jobs ON jobs.id = items.job_id
		JOIN models ON models.id = jobs.model_id
		JOIN model_versions AS versions ON versions.id = jobs.version_id
		WHERE UPPER(items.serial)=?
		  AND (
			items.print_file=?
			OR json_extract(items.result_json, '$.debug.ascii_root_mirror_path')=?
			OR json_extract(items.result_json, '$.payload.print.file')=?
		  )
		ORDER BY items.id DESC
		LIMIT 1
	`, cleanSerial, cleanFile, cleanFile, cleanFile)
	var printFile, displayName, status, modelName, originalFilename, metadataJSON, bedType, plateGcode string
	var jobID, modelID, versionID int64
	if err := row.Scan(&printFile, &displayName, &status, &jobID, &modelID, &versionID, &modelName, &originalFilename, &metadataJSON, &bedType, &plateGcode); err != nil {
		return nil
	}
	metadata := jsonObject(metadataJSON)
	return map[string]any{
		"job_id":           jobID,
		"model_id":         modelID,
		"version_id":       versionID,
		"model_name":       modelName,
		"version_filename": originalFilename,
		"print_file":       valueOrDefault(printFile, cleanFile),
		"display_name":     firstClean(displayName, modelName, originalFilename, cleanFile),
		"bed_type":         bedType,
		"plate_gcode":      plateGcode,
		"print_time":       objectField(metadata, "print_time"),
		"filament_usage":   objectField(metadata, "filament_usage"),
		"status":           status,
	}
}

func offlineView(payload map[string]any, online bool) map[string]any {
	if online {
		return map[string]any{"error": "", "source": "", "updated_at": ""}
	}
	offline, _ := payload["bambu_deck_offline"].(map[string]any)
	return map[string]any{
		"error":      cleanAny(offline["error"]),
		"source":     cleanAny(offline["source"]),
		"updated_at": cleanAny(offline["updated_at"]),
	}
}

func hmsTimeLabel(value string) string {
	if strings.TrimSpace(value) == "" {
		return "-"
	}
	var timestamp int64
	if _, err := fmt.Sscanf(value, "%d", &timestamp); err != nil {
		return value
	}
	return time.Unix(timestamp, 0).Format("2006-01-02 15:04:05")
}

func lightMode(printData map[string]any) string {
	reports, _ := printData["lights_report"].([]any)
	for _, raw := range reports {
		item, ok := raw.(map[string]any)
		if ok && cleanAny(item["node"]) == "chamber_light" {
			return valueOrDefault(cleanAny(item["mode"]), "unknown")
		}
	}
	return "unknown"
}

func fansView(printData map[string]any) []any {
	return []any{
		fanView("part", "部件风扇", printData["cooling_fan_speed"]),
		fanView("aux", "辅助风扇", printData["big_fan1_speed"]),
		fanView("chamber", "机箱风扇", printData["big_fan2_speed"]),
	}
}

func fanView(key string, label string, raw any) map[string]any {
	rawInt, known := intFromFanRaw(raw)
	percent := 0
	if known {
		percent = fanPercent(rawInt)
	}
	rawValue := any(nil)
	if known {
		rawValue = rawInt
	}
	return map[string]any{"key": key, "label": label, "percent": percent, "raw": rawValue, "known": known}
}

func intFromFanRaw(value any) (int, bool) {
	if number, ok := int64FromAny(value); ok {
		return int(number), true
	}
	return 0, false
}

func fanPercent(raw int) int {
	if raw <= 0 {
		return 0
	}
	if raw <= 15 {
		percent := (raw*100 + 14) / 15
		return minInt(100, ((percent+9)/10)*10)
	}
	if raw <= 100 {
		return minInt(100, maxInt(0, raw))
	}
	return minInt(100, maxInt(0, int(float64(raw)/255.0*100.0+0.5)))
}

func minInt(left int, right int) int {
	if left < right {
		return left
	}
	return right
}

func maxInt(left int, right int) int {
	if left > right {
		return left
	}
	return right
}

func jobStatus(value string) map[string]any {
	normalized := strings.ToLower(strings.TrimSpace(value))
	switch normalized {
	case "running", "run", "printing", "prepare":
		return map[string]any{"state": "running", "label": "打印中", "icon": "play"}
	case "pause", "paused":
		return map[string]any{"state": "paused", "label": "暂停", "icon": "pause"}
	case "finish", "finished", "success":
		return map[string]any{"state": "finished", "label": "完成", "icon": "done"}
	case "failed", "error":
		return map[string]any{"state": "error", "label": "打印失败", "icon": "stop"}
	case "idle", "standby", "":
		return map[string]any{"state": "idle", "label": "空闲", "icon": "idle"}
	default:
		return map[string]any{"state": "unknown", "label": valueOrDefault(value, "未知"), "icon": "idle"}
	}
}

func nozzleTypeLabel(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "hardened_steel":
		return "硬化钢"
	case "stainless_steel", "stainless":
		return "不锈钢"
	case "steel":
		return "钢"
	default:
		return valueOrDefault(value, "未知")
	}
}

func connectionSource(source string, localMQTT bool) map[string]any {
	normalized := strings.ToLower(strings.TrimSpace(source))
	if localMQTT || strings.Contains(normalized, "local") {
		return map[string]any{"source": "local", "label": "local", "class": "local"}
	}
	if strings.Contains(normalized, "cloud") {
		return map[string]any{"source": "cloud", "label": "cloud", "class": "cloud"}
	}
	return map[string]any{"source": "unknown", "label": "未知", "class": "unknown"}
}

func activeString(value any, active bool) string {
	if !active {
		return ""
	}
	return cleanAny(value)
}

func activeInt(value any, active bool) int {
	if !active {
		return 0
	}
	return intFromAny(value, 0)
}

func activeThumbnail(printData map[string]any, active bool) string {
	if !active {
		return ""
	}
	return firstClean(printData["thumbnail"], printData["thumbnail_url"], printData["cover"], printData["cover_url"], printData["image_url"])
}

func isActiveAMSTray(activeTray string, unitID string, tray map[string]any) bool {
	if activeTray == "" {
		return false
	}
	rawID := cleanAny(tray["id"])
	unitIndex, okUnit := int64FromAny(unitID)
	trayIndex, okTray := int64FromAny(rawID)
	activeIndex, okActive := int64FromAny(activeTray)
	if okUnit && okTray && okActive {
		return unitIndex*4+trayIndex == activeIndex
	}
	return rawID == activeTray
}

func externalSpoolActive(printData map[string]any) bool {
	ams, ok := printData["ams"].(map[string]any)
	if !ok {
		return true
	}
	activeTray := cleanAny(ams["tray_now"])
	if stringIn(activeTray, "254", "255", "-1") {
		return true
	}
	units, ok := ams["ams"].([]any)
	return !ok || len(units) == 0
}

func trayInstalled(tray map[string]any) bool {
	if cleanAny(tray["tray_type"]) != "" || cleanAny(tray["state"]) != "" {
		return true
	}
	for _, key := range []string{"tray_id_name", "tray_sub_brands", "tray_info_idx", "tray_color", "nozzle_temp_min", "nozzle_temp_max"} {
		value := cleanAny(tray[key])
		if value != "" && !stringIn(value, "0", "0.00", "000000000000000000000000") {
			return true
		}
	}
	return false
}

func displayTrayID(value string) string {
	number, ok := int64FromAny(value)
	if !ok {
		return valueOrDefault(value, "-")
	}
	if number == 254 {
		return "外挂"
	}
	return fmt.Sprintf("%d", number+1)
}

func displayAMSSlot(value string) string {
	number, ok := int64FromAny(value)
	if !ok {
		return valueOrDefault(value, "-")
	}
	return fmt.Sprintf("%d", number+1)
}

func cssColor(value string) string {
	clean := strings.TrimPrefix(strings.TrimSpace(value), "#")
	if len(clean) >= 6 {
		return "#" + clean[:6]
	}
	return "#d1d5db"
}

func filamentColorLabel(value string, mappings map[string]string) string {
	return strings.TrimSpace(mappings[filamentColorKey(value)])
}

func filamentColorKey(value string) string {
	clean := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(value), "#"))
	var builder strings.Builder
	for _, char := range clean {
		if strings.ContainsRune("0123456789ABCDEF", char) {
			builder.WriteRune(char)
		}
	}
	return builder.String()
}

func hmsCodeKey(value string) string {
	clean := strings.NewReplacer("-", "_", " ", "_").Replace(strings.ToUpper(strings.TrimSpace(value)))
	parts := []string{}
	for _, part := range strings.Split(clean, "_") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, "_")
}

func cleanAny(value any) string {
	if value == nil {
		return ""
	}
	switch item := value.(type) {
	case string:
		return strings.TrimSpace(item)
	case json.Number:
		return strings.TrimSpace(item.String())
	default:
		return strings.TrimSpace(fmt.Sprint(item))
	}
}

func firstClean(values ...any) string {
	for _, value := range values {
		if text := cleanAny(value); text != "" {
			return text
		}
	}
	return ""
}

func intFromAny(value any, fallback int) int {
	if number, ok := int64FromAny(value); ok {
		return int(number)
	}
	return fallback
}

func int64FromAny(value any) (int64, bool) {
	switch item := value.(type) {
	case int64:
		return item, true
	case int:
		return int64(item), true
	case float64:
		return int64(item), true
	case float32:
		return int64(item), true
	case string:
		var parsed float64
		if _, err := fmt.Sscanf(strings.TrimSpace(item), "%f", &parsed); err == nil {
			return int64(parsed), true
		}
	}
	return 0, false
}

func floatFromAny(value any) any {
	switch item := value.(type) {
	case float64:
		return float64(int(item*10+0.5)) / 10
	case float32:
		value := float64(item)
		return float64(int(value*10+0.5)) / 10
	case int:
		return float64(item)
	case int64:
		return float64(item)
	case string:
		var parsed float64
		if _, err := fmt.Sscanf(strings.TrimSpace(item), "%f", &parsed); err == nil {
			return float64(int(parsed*10+0.5)) / 10
		}
	}
	return nil
}

func nullableFloat64(value sql.NullFloat64) any {
	if !value.Valid {
		return nil
	}
	return value.Float64
}

func stringIn(value string, candidates ...string) bool {
	for _, candidate := range candidates {
		if value == candidate {
			return true
		}
	}
	return false
}
