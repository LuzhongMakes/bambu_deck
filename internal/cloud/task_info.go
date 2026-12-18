package cloud

import (
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

type TaskInfo map[string]any

type TaskHistory struct {
	Total int        `json:"total"`
	Tasks []TaskInfo `json:"tasks"`
}

type FirmwareInfo map[string]any

func NormalizeCurrentPrints(payload map[string]any) map[string]TaskInfo {
	result := map[string]TaskInfo{}
	items, _ := payload["devices"].([]any)
	for _, raw := range items {
		device, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		task := normalizeCloudTask(device)
		serial := cleanString(task["serial"])
		if serial != "" {
			result[serial] = task
		}
	}
	return result
}

func NormalizeTaskHistory(payload map[string]any) TaskHistory {
	items, _ := payload["hits"].([]any)
	tasks := make([]TaskInfo, 0, len(items))
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		task := normalizeCloudTask(item)
		task["feedback_status"] = cleanString(firstValue(item, "feedbackStatus", "feedback_status"))
		tasks = append(tasks, task)
	}
	return TaskHistory{Total: int(numberValue(payload["total"])), Tasks: tasks}
}

func MergeCurrentPrintsWithHistory(current map[string]TaskInfo, history []TaskInfo, expected map[string]map[string]any) map[string]TaskInfo {
	result := make(map[string]TaskInfo, len(current))
	for serial, task := range current {
		result[serial] = cloneTask(task)
	}
	expectedBySerial := make(map[string]map[string]any, len(expected))
	for serial, printData := range expected {
		expectedBySerial[strings.ToUpper(strings.TrimSpace(serial))] = printData
	}
	historyBySerial := map[string][]TaskInfo{}
	for _, task := range history {
		serial := strings.ToUpper(cleanString(task["serial"]))
		if serial != "" && TaskHasIdentity(task) {
			historyBySerial[serial] = append(historyBySerial[serial], task)
		}
	}
	for serial, currentTask := range result {
		expectedPrint := expectedBySerial[serial]
		expectedHasIdentity := TaskHasIdentity(expectedPrint)
		if TaskHasIdentity(currentTask) && (!expectedHasIdentity || TaskMatchesPrint(currentTask, expectedPrint)) {
			continue
		}
		var selected TaskInfo
		for _, candidate := range historyBySerial[serial] {
			if expectedHasIdentity && TaskMatchesPrint(candidate, expectedPrint) {
				selected = candidate
				break
			}
		}
		if selected == nil && !expectedHasIdentity && len(historyBySerial[serial]) > 0 {
			selected = historyBySerial[serial][0]
		}
		if selected != nil {
			result[serial] = cloneTask(selected)
		}
	}
	return result
}

func TaskContextKey(expected map[string]map[string]any) string {
	expectedBySerial := make(map[string]map[string]any, len(expected))
	for serial, printData := range expected {
		expectedBySerial[strings.ToUpper(strings.TrimSpace(serial))] = printData
	}
	serials := make([]string, 0, len(expectedBySerial))
	for serial := range expectedBySerial {
		serials = append(serials, serial)
	}
	sort.Strings(serials)
	parts := make([]string, 0, len(serials))
	for _, serial := range serials {
		printData := expectedBySerial[serial]
		identities := make([]string, 0, 4)
		for _, key := range []string{"task_id", "subtask_id", "profile_id", "project_id"} {
			identities = append(identities, key+"="+taskIdentity(printData[key]))
		}
		parts = append(parts, serial+":"+strings.Join(identities, ","))
	}
	return strings.Join(parts, "|")
}

func TaskHasIdentity(task map[string]any) bool {
	for _, key := range []string{"task_id", "subtask_id", "profile_id", "project_id"} {
		if taskIdentity(task[key]) != "" {
			return true
		}
	}
	return false
}

func cloneTask(task map[string]any) TaskInfo {
	result := make(TaskInfo, len(task))
	for key, value := range task {
		result[key] = value
	}
	return result
}

func NormalizeFirmware(payload map[string]any, serial string) FirmwareInfo {
	items, _ := payload["devices"].([]any)
	target := map[string]any{}
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if ok && strings.EqualFold(cleanString(item["dev_id"]), strings.TrimSpace(serial)) {
			target = item
			break
		}
	}
	releases := []map[string]any{}
	firmware, _ := target["firmware"].([]any)
	for _, raw := range firmware {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		releases = append(releases, map[string]any{
			"version": cleanString(item["version"]), "force_update": boolValue(item["force_update"]),
			"description": cleanString(item["description"]),
		})
	}
	return FirmwareInfo{
		"serial":          strings.ToUpper(firstString(target["dev_id"], serial)),
		"current_version": cleanString(target["version"]), "releases": releases, "ams": normalizeAMSComponents(target["ams"]),
	}
}

func normalizeAMSComponents(value any) []map[string]any {
	items := []any{}
	switch typed := value.(type) {
	case []any:
		items = typed
	case map[string]any:
		items = []any{typed}
	}
	if len(items) > 8 {
		items = items[:8]
	}
	components := make([]map[string]any, 0, len(items))
	for index, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		trays, _ := item["tray"].([]any)
		trayCount := len(trays)
		if trayCount > 16 {
			trayCount = 16
		}
		unitID := cleanString(firstValue(item, "id", "unit_id", "ams_id"))
		if unitID == "" {
			unitID = fmt.Sprintf("%d", index)
		}
		components = append(components, map[string]any{
			"unit_id":          unitID,
			"software_version": cleanString(firstValue(item, "sw_ver", "software_version", "version")),
			"hardware_version": cleanString(firstValue(item, "hw_ver", "hardware_version", "model")),
			"tray_count":       trayCount,
		})
	}
	return components
}

func TaskMatchesPrint(task map[string]any, printData map[string]any) bool {
	cloudIDs := identitySet(task, "task_id", "subtask_id")
	mqttIDs := identitySet(printData, "task_id", "subtask_id")
	if len(cloudIDs) > 0 && len(mqttIDs) > 0 {
		for id := range cloudIDs {
			if mqttIDs[id] {
				return true
			}
		}
		return false
	}
	for _, key := range []string{"profile_id", "project_id"} {
		cloudValue := taskIdentity(task[key])
		mqttValue := taskIdentity(printData[key])
		if cloudValue != "" && mqttValue != "" {
			return cloudValue == mqttValue
		}
	}
	return false
}

func TaskNeedsProfile(task map[string]any) bool {
	if taskIdentity(task["profile_id"]) == "" {
		return false
	}
	printTime, _ := task["print_time"].(map[string]any)
	usage, _ := task["filament_usage"].(map[string]any)
	return cleanString(task["thumbnail_url"]) == "" || printTime["known"] != true || usage["known"] != true
}

func ResolveReprintTaskContext(task TaskInfo, history []TaskInfo) (TaskInfo, error) {
	result := cloneTask(task)
	if !boolValue(result["use_ams"]) {
		result["materials"] = CloudTaskMaterials(result)
		return result, nil
	}
	if validAMSReprintContext(result) {
		result["ams_context_recovered"] = false
		result["materials"] = CloudTaskMaterials(result)
		return result, nil
	}
	for _, candidate := range history {
		if taskIdentity(candidate["task_id"]) == taskIdentity(result["task_id"]) || !sameReprintProfile(result, candidate) || !validAMSReprintContext(candidate) {
			continue
		}
		for _, key := range []string{
			"ams_mapping", "ams_mapping2", "ams_detail_mapping", "filament_setting_ids",
			"enable_filament_dynamic_map", "match_filament_mode",
		} {
			result[key] = candidate[key]
		}
		result["ams_context_recovered"] = true
		delete(result, "materials")
		result["materials"] = CloudTaskMaterials(result)
		return result, nil
	}
	return nil, fmt.Errorf("该云历史任务缺少完整 AMS 映射，不能安全重打")
}

func CloudTaskMaterials(task TaskInfo) []map[string]any {
	if existing := taskMapList(task["materials"]); len(existing) > 0 {
		result := make([]map[string]any, 0, len(existing))
		for _, item := range existing {
			result = append(result, cloneMap(item))
		}
		return result
	}
	return cloudTaskMaterials(taskMapList(task["filaments"]), taskMapList(task["ams_detail_mapping"]), taskIntList(task["ams_mapping"]))
}

func ReprintFilamentOptions(statusPayload map[string]any) map[string]any {
	printData, _ := statusPayload["print"].(map[string]any)
	channels := currentAMSChannels(printData)
	keys := make([]int, 0, len(channels))
	for channel := range channels {
		keys = append(keys, channel)
	}
	sort.Ints(keys)
	options := make([]map[string]any, 0, len(keys))
	for _, channel := range keys {
		item := channels[channel]
		options = append(options, map[string]any{
			"raw_id": fmt.Sprintf("%d", channel), "label": fmt.Sprintf("AMS %d 通道 %d", channel/4+1, channel%4+1),
			"type": item["type"], "name": item["name"], "color": item["color"], "color_text": item["color_text"], "external": false,
		})
	}
	var externalOption any
	if external := currentExternalChannel(printData); len(external) > 0 {
		externalOption = map[string]any{
			"raw_id": "__external_spool__", "label": "外挂耗材", "type": external["type"], "name": external["name"],
			"color": external["color"], "color_text": external["color_text"], "external": true,
		}
	}
	return map[string]any{"ams_options": options, "external_option": externalOption}
}

func PrepareReprintSelection(task TaskInfo, options map[string]any, statusPayload map[string]any) (TaskInfo, map[string]any, map[string]any, error) {
	selected := cloneTask(task)
	printOptions := map[string]any{"bed_leveling": boolValue(options["bed_leveling"]), "timelapse": boolValue(options["timelapse"])}
	if len(options) == 0 {
		validation := ValidateReprintMaterials(selected, statusPayload)
		return selected, printOptions, validation, nil
	}
	useAMS := boolValue(task["use_ams"])
	if raw, exists := options["use_ams"]; exists {
		useAMS = boolValue(raw)
	}
	selected["use_ams"] = useAMS
	requiredMaterials := CloudTaskMaterials(task)
	selected["materials"] = requiredMaterials
	if useAMS {
		mapping, err := reprintMapping(options["ams_mapping"])
		if err != nil {
			return nil, nil, nil, err
		}
		expectedCount := len(requiredMaterials)
		if expectedCount < 1 {
			expectedCount = 1
		}
		if len(mapping) != expectedCount || len(mapping) > 16 {
			return nil, nil, nil, fmt.Errorf("AMS 通道数量必须与耗材数量一致（需要 %d 个）", expectedCount)
		}
		selected["ams_mapping"] = mapping
		mapping2 := make([]map[string]any, 0, len(mapping))
		rebuiltDetails := make([]map[string]any, 0, len(mapping))
		details := taskMapList(task["ams_detail_mapping"])
		printData, _ := statusPayload["print"].(map[string]any)
		channels := currentAMSChannels(printData)
		for index, channel := range mapping {
			mapping2 = append(mapping2, map[string]any{"amsId": channel / 4, "slotId": channel % 4})
			detail := map[string]any{}
			if index < len(details) {
				detail = cloneMap(details[index])
			}
			detail["ams"] = channel
			if current := channels[channel]; len(current) > 0 {
				if current["type"] != "" {
					detail["targetFilamentType"] = current["type"]
				}
				if current["color_text"] != "" {
					detail["targetColor"] = current["color_text"]
				}
			}
			rebuiltDetails = append(rebuiltDetails, detail)
		}
		selected["ams_mapping2"] = mapping2
		selected["ams_detail_mapping"] = rebuiltDetails
	} else {
		selected["ams_mapping"] = []int{}
		selected["ams_mapping2"] = []map[string]any{}
		selected["ams_detail_mapping"] = []map[string]any{}
	}
	validation := ValidateReprintMaterials(selected, statusPayload)
	return selected, printOptions, validation, nil
}

func reprintMapping(value any) ([]int, error) {
	values := []any{}
	switch typed := value.(type) {
	case []any:
		values = typed
	case []int:
		values = make([]any, len(typed))
		for index, item := range typed {
			values[index] = item
		}
	default:
		return nil, fmt.Errorf("使用 AMS 时必须为每种耗材选择通道")
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("使用 AMS 时必须为每种耗材选择通道")
	}
	result := make([]int, 0, len(values))
	for _, value := range values {
		channel, err := strconv.Atoi(cleanString(value))
		if err != nil {
			return nil, fmt.Errorf("AMS 通道必须是整数")
		}
		if channel < 0 || channel > 15 {
			return nil, fmt.Errorf("AMS 通道超出有效范围")
		}
		result = append(result, channel)
	}
	return result, nil
}

func ValidateReprintMaterials(task TaskInfo, statusPayload map[string]any) map[string]any {
	materials := CloudTaskMaterials(task)
	if len(materials) == 0 {
		return materialValidation("unavailable", "云历史任务没有可校验的材质信息", materials, nil)
	}
	printData, _ := statusPayload["print"].(map[string]any)
	if boolValue(task["use_ams"]) {
		channels, available := currentAMSMaterials(printData)
		if !available {
			return materialValidation("unavailable", "当前 MQTT 状态未提供 AMS 通道材质，请人工核对", materials, nil)
		}
		mapping := taskIntList(task["ams_mapping"])
		checks := make([]map[string]any, 0, len(materials))
		failed := []map[string]any{}
		for index, material := range materials {
			channel := int(numberValue(material["channel"]))
			if index < len(mapping) {
				channel = mapping[index]
			}
			required, actual := materialType(material["type"]), materialType(channels[channel])
			check := map[string]any{
				"channel": channel, "channel_label": fmt.Sprintf("AMS 通道 %d", channel+1),
				"required": required, "actual": actual, "matched": required != "" && actual != "" && required == actual,
			}
			checks = append(checks, check)
			if check["matched"] != true {
				failed = append(failed, check)
			}
		}
		if len(failed) > 0 {
			parts := make([]string, 0, len(failed))
			for _, item := range failed {
				parts = append(parts, fmt.Sprintf("%s 需要 %s，当前 %s", item["channel_label"], valueOrUnknown(item["required"], "未知"), valueOrUnknown(item["actual"], "未读取到耗材")))
			}
			return materialValidation("blocked", strings.Join(parts, "；"), materials, checks)
		}
		return materialValidation("passed", "历史任务材质与当前 AMS 映射通道一致", materials, checks)
	}

	external, available := currentExternalMaterial(printData)
	if !available {
		return materialValidation("unavailable", "当前 MQTT 状态未提供外挂耗材材质，请人工核对", materials, nil)
	}
	required, actual := materialType(materials[0]["type"]), materialType(external)
	matched := required != "" && actual != "" && required == actual
	check := map[string]any{"channel": "external", "channel_label": "外挂耗材", "required": required, "actual": actual, "matched": matched}
	if !matched {
		return materialValidation("blocked", fmt.Sprintf("外挂耗材需要 %s，当前 %s", valueOrUnknown(required, "未知"), valueOrUnknown(actual, "未读取到耗材")), materials, []map[string]any{check})
	}
	return materialValidation("passed", "历史任务材质与当前外挂耗材一致", materials, []map[string]any{check})
}

func materialValidation(status string, summary string, materials []map[string]any, checks []map[string]any) map[string]any {
	if checks == nil {
		checks = []map[string]any{}
	}
	return map[string]any{
		"status": status, "checked": status == "passed" || status == "blocked", "passed": status == "passed",
		"blocking": status == "blocked", "summary": summary, "materials": materials, "checks": checks,
	}
}

func currentAMSMaterials(printData map[string]any) (map[int]string, bool) {
	channelDetails := currentAMSChannels(printData)
	channels := make(map[int]string, len(channelDetails))
	for channel, item := range channelDetails {
		channels[channel] = item["type"]
	}
	return channels, len(channels) > 0
}

func currentAMSChannels(printData map[string]any) map[int]map[string]string {
	ams, _ := printData["ams"].(map[string]any)
	units, _ := ams["ams"].([]any)
	channels := map[int]map[string]string{}
	for unitIndex, rawUnit := range units {
		unit, ok := rawUnit.(map[string]any)
		if !ok {
			continue
		}
		unitID := unitIndex
		if rawID := cleanString(firstValue(unit, "id", "ams_id")); rawID != "" {
			unitID = int(numberValue(rawID))
		}
		trays, _ := unit["tray"].([]any)
		for _, rawTray := range trays {
			tray, ok := rawTray.(map[string]any)
			if !ok {
				continue
			}
			rawSlot, material := cleanString(tray["id"]), materialType(tray["tray_type"])
			if rawSlot == "" || material == "" {
				continue
			}
			slot := int(numberValue(rawSlot))
			channel := unitID*4 + slot
			if slot >= 4 {
				channel = slot
			}
			colorText := materialColorText(tray["tray_color"])
			channels[channel] = map[string]string{
				"type": material, "name": firstString(tray["tray_id_name"], cleanString(tray["tray_sub_brands"])),
				"color_text": colorText, "color": materialColor(colorText),
			}
		}
	}
	return channels
}

func currentExternalMaterial(printData map[string]any) (string, bool) {
	channel := currentExternalChannel(printData)
	material := channel["type"]
	return material, material != ""
}

func currentExternalChannel(printData map[string]any) map[string]string {
	tray, _ := printData["vt_tray"].(map[string]any)
	material := materialType(tray["tray_type"])
	if material == "" {
		return map[string]string{}
	}
	colorText := materialColorText(tray["tray_color"])
	return map[string]string{
		"type": material, "name": firstString(tray["tray_id_name"], cleanString(tray["tray_sub_brands"])),
		"color_text": colorText, "color": materialColor(colorText),
	}
}

func materialColor(value string) string {
	clean := strings.TrimPrefix(strings.TrimSpace(value), "#")
	if len(clean) >= 6 {
		return "#" + clean[:6]
	}
	return ""
}

func materialColorText(value any) string {
	upper := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(cleanString(value)), "#"))
	var builder strings.Builder
	for _, char := range upper {
		if strings.ContainsRune("0123456789ABCDEF", char) {
			builder.WriteRune(char)
		}
	}
	clean := builder.String()
	if len(clean) == 6 {
		clean += "FF"
	}
	if len(clean) >= 8 {
		return clean[:8]
	}
	return ""
}

func cloudTaskMaterials(filaments []map[string]any, details []map[string]any, mapping []int) []map[string]any {
	count := len(filaments)
	if len(details) > count {
		count = len(details)
	}
	result := make([]map[string]any, 0, count)
	for index := 0; index < count; index++ {
		filament, detail := map[string]any{}, map[string]any{}
		if index < len(filaments) {
			filament = filaments[index]
		}
		if index < len(details) {
			detail = details[index]
		}
		material := materialType(firstValue(detail, "targetFilamentType", "filamentType"))
		if material == "" {
			material = materialType(filament["type"])
		}
		color := cleanString(firstValue(detail, "targetColor", "sourceColor"))
		if color == "" {
			color = cleanString(filament["color"])
		}
		usedG := numberValue(detail["weight"])
		if usedG == 0 {
			usedG = numberValue(filament["used_g"])
		}
		channel := int(numberValue(detail["ams"]))
		if index < len(mapping) {
			channel = mapping[index]
		}
		filamentID := cleanString(firstValue(detail, "filamentId", "filament_id"))
		if filamentID == "" {
			filamentID = cleanString(filament["id"])
		}
		if material == "" && color == "" && usedG == 0 && filamentID == "" {
			continue
		}
		result = append(result, map[string]any{"index": index, "type": material, "color": color, "used_g": taskRound(usedG), "channel": channel, "filament_id": filamentID})
	}
	return result
}

func materialType(value any) string {
	return strings.ToUpper(strings.TrimSpace(cleanString(value)))
}

func valueOrUnknown(value any, fallback string) string {
	if clean := cleanString(value); clean != "" {
		return clean
	}
	return fallback
}

func sameReprintProfile(task TaskInfo, candidate TaskInfo) bool {
	for _, key := range []string{"model_id", "profile_id"} {
		left, right := taskIdentity(task[key]), taskIdentity(candidate[key])
		if left == "" || left != right {
			return false
		}
	}
	leftPlate, rightPlate := int(numberValue(task["plate_index"])), int(numberValue(candidate["plate_index"]))
	return leftPlate > 0 && leftPlate == rightPlate
}

func validAMSReprintContext(task TaskInfo) bool {
	mapping, mapping2, details := taskIntList(task["ams_mapping"]), taskMapList(task["ams_mapping2"]), taskMapList(task["ams_detail_mapping"])
	if len(mapping) == 0 || len(mapping) != len(mapping2) || len(mapping) != len(details) {
		return false
	}
	for index, channel := range mapping {
		amsID, slotID := int(numberValue(mapping2[index]["amsId"])), int(numberValue(mapping2[index]["slotId"]))
		if amsID < 0 || amsID > 3 || slotID < 0 || slotID > 3 || channel != amsID*4+slotID {
			return false
		}
		if int(numberValue(details[index]["ams"])) != channel {
			return false
		}
	}
	return true
}

func EnrichTaskFromProfile(task map[string]any, payload map[string]any) TaskInfo {
	context, _ := payload["context"].(map[string]any)
	plates, _ := context["plates"].([]any)
	targetIndex := int(numberValue(task["plate_index"]))
	var plate map[string]any
	for _, raw := range plates {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if targetIndex > 0 && int(numberValue(firstValue(item, "index", "plate_index", "plate_idx"))) == targetIndex {
			plate = item
			break
		}
	}
	if plate == nil && len(plates) == 1 {
		plate, _ = plates[0].(map[string]any)
	}
	result := TaskInfo{}
	for key, value := range task {
		result[key] = value
	}
	if plate == nil {
		return result
	}
	if plateIndex := int(numberValue(firstValue(plate, "index", "plate_index", "plate_idx"))); plateIndex > 0 {
		result["plate_index"] = plateIndex
	}
	if thumbnail := taskURL(firstValue(plate, "thumbnail", "thumbnail_url", "cover")); thumbnail != "" {
		result["thumbnail_url"] = thumbnail
	}
	if prediction := int(numberValue(firstValue(plate, "prediction", "cost_time", "costTime"))); prediction > 0 {
		result["print_time"] = taskPrintTime(prediction)
	}
	if filaments := normalizeFilaments(plate["filaments"]); len(filaments) > 0 {
		var weightG, lengthM float64
		for _, filament := range filaments {
			weightG += numberValue(filament["used_g"])
			lengthM += numberValue(filament["used_m"])
		}
		result["filaments"] = filaments
		result["filament_usage"] = taskFilamentUsage(weightG, lengthM)
	}
	result["detail_source"] = "bambu-cloud-profile"
	return result
}

func normalizeCloudTask(raw map[string]any) TaskInfo {
	filaments := normalizeFilaments(raw["filaments"])
	amsMapping := normalizeIntegerList(firstValue(raw, "amsMapping", "ams_mapping"))
	amsDetailMapping := normalizeAMSDetailMapping(firstValue(raw, "amsDetailMapping", "ams_detail_mapping"))
	weightG := numberValue(firstValue(raw, "weight", "used_g", "filament_weight"))
	lengthM := numberValue(firstValue(raw, "used_m", "filament_length_m"))
	if len(filaments) > 0 && weightG == 0 {
		for _, filament := range filaments {
			weightG += numberValue(filament["used_g"])
		}
	}
	if len(filaments) > 0 && lengthM == 0 {
		for _, filament := range filaments {
			lengthM += numberValue(filament["used_m"])
		}
	}
	prediction := int(numberValue(firstValue(raw, "prediction", "cost_time", "costTime", "estimated_time")))
	instanceID := taskIdentity(firstValue(raw, "instance_id", "instanceId"))
	modelID := taskIdentity(firstValue(raw, "model_id", "modelId"))
	designID := taskIdentity(firstValue(raw, "design_id", "designId"))
	makerWorldModelID := makerWorldNumericModelID(designID, modelID)
	return TaskInfo{
		"serial":                      strings.ToUpper(cleanString(firstValue(raw, "dev_id", "device_id", "deviceId"))),
		"task_id":                     taskIdentity(firstValue(raw, "task_id", "taskId", "id")),
		"subtask_id":                  taskIdentity(firstValue(raw, "subtask_id", "subtaskId")),
		"project_id":                  taskIdentity(firstValue(raw, "project_id", "projectId")),
		"profile_id":                  taskIdentity(firstValue(raw, "profile_id", "profileId")),
		"model_id":                    modelID,
		"design_id":                   designID,
		"makerworld_model_id":         makerWorldModelID,
		"makerworld_url":              makerWorldModelURL(makerWorldModelID),
		"instance_id":                 instanceID,
		"makerworld_export_available": instanceID != "",
		"makerworld_export_label":     makerWorldExportLabel(instanceID),
		"name":                        cleanString(firstValue(raw, "task_name", "subtask_name", "designTitle", "design_title", "title", "name")),
		"status":                      cleanString(firstValue(raw, "task_status", "gcode_state", "status")),
		"thumbnail_url":               taskURL(firstValue(raw, "thumbnail_url", "thumbnail", "cover_url", "cover", "image_url")),
		"plate_index":                 int(numberValue(firstValue(raw, "plate_index", "plate_idx", "plateIndex"))),
		"bed_type":                    cleanString(firstValue(raw, "bed_type", "bedType", "plate_type")),
		"reprintable":                 boolValue(firstValue(raw, "isPrintable", "is_printable")),
		"use_ams":                     boolValue(firstValue(raw, "useAms", "use_ams")),
		"ams_mapping":                 amsMapping,
		"ams_mapping2":                normalizeAMSMapping2(firstValue(raw, "amsMapping2", "ams_mapping2")),
		"ams_detail_mapping":          amsDetailMapping,
		"filament_setting_ids":        normalizeStringList(firstValue(raw, "filamentSettingIds", "filament_setting_ids")),
		"enable_filament_dynamic_map": int(numberValue(firstValue(raw, "enableFilamentDynamicMap", "enable_filament_dynamic_map"))),
		"match_filament_mode":         cleanString(firstValue(raw, "matchFilamentMode", "match_filament_mode")),
		"print_time":                  taskPrintTime(prediction),
		"filament_usage":              taskFilamentUsage(weightG, lengthM),
		"filaments":                   filaments,
		"materials":                   cloudTaskMaterials(filaments, amsDetailMapping, amsMapping),
		"source":                      "bambu-cloud-current-print",
		"active":                      true,
		"start_time":                  cleanString(firstValue(raw, "startTime", "start_time")),
		"end_time":                    cleanString(firstValue(raw, "endTime", "end_time")),
		"mode":                        cleanString(raw["mode"]),
	}
}

func makerWorldExportLabel(instanceID string) string {
	if instanceID != "" {
		return "导出 MW-3MF"
	}
	return "无 MakerWorld 工程"
}

func normalizeIntegerList(value any) []int {
	items, _ := value.([]any)
	if len(items) > 16 {
		items = items[:16]
	}
	result := make([]int, 0, len(items))
	for _, item := range items {
		text := cleanString(item)
		parsed, err := strconv.Atoi(text)
		if err == nil {
			result = append(result, parsed)
		}
	}
	return result
}

func normalizeStringList(value any) []string {
	items, _ := value.([]any)
	if len(items) > 16 {
		items = items[:16]
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		value := cleanString(item)
		if len(value) > 160 {
			value = value[:160]
		}
		result = append(result, value)
	}
	return result
}

func normalizeAMSMapping2(value any) []map[string]any {
	items, _ := value.([]any)
	if len(items) > 16 {
		items = items[:16]
	}
	result := make([]map[string]any, 0, len(items))
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		result = append(result, map[string]any{
			"amsId":  int(numberValue(firstValue(item, "amsId", "ams_id"))),
			"slotId": int(numberValue(firstValue(item, "slotId", "slot_id"))),
		})
	}
	return result
}

func normalizeAMSDetailMapping(value any) []map[string]any {
	items, _ := value.([]any)
	if len(items) > 16 {
		items = items[:16]
	}
	result := make([]map[string]any, 0, len(items))
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		result = append(result, map[string]any{
			"ams":                int(numberValue(item["ams"])),
			"sourceColor":        cleanString(firstValue(item, "sourceColor", "source_color")),
			"targetColor":        cleanString(firstValue(item, "targetColor", "target_color")),
			"filamentId":         cleanString(firstValue(item, "filamentId", "filament_id")),
			"filamentType":       cleanString(firstValue(item, "filamentType", "filament_type")),
			"targetFilamentType": cleanString(firstValue(item, "targetFilamentType", "target_filament_type")),
			"weight":             numberValue(item["weight"]),
			"nozzleId":           int(numberValue(firstValue(item, "nozzleId", "nozzle_id"))),
			"amsId":              int(numberValue(firstValue(item, "amsId", "ams_id"))),
			"slotId":             int(numberValue(firstValue(item, "slotId", "slot_id"))),
		})
	}
	return result
}

func taskIntList(value any) []int {
	switch typed := value.(type) {
	case []int:
		return typed
	case []any:
		return normalizeIntegerList(typed)
	default:
		return nil
	}
}

func taskMapList(value any) []map[string]any {
	switch typed := value.(type) {
	case []map[string]any:
		return typed
	case []any:
		result := make([]map[string]any, 0, len(typed))
		for _, raw := range typed {
			if item, ok := raw.(map[string]any); ok {
				result = append(result, item)
			}
		}
		return result
	default:
		return nil
	}
}

func normalizeFilaments(value any) []map[string]any {
	items, _ := value.([]any)
	result := make([]map[string]any, 0, len(items))
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		result = append(result, map[string]any{
			"id":     cleanString(item["id"]),
			"type":   cleanString(item["type"]),
			"color":  cleanString(item["color"]),
			"used_g": numberValue(item["used_g"]),
			"used_m": numberValue(item["used_m"]),
		})
	}
	return result
}

func taskPrintTime(seconds int) map[string]any {
	return map[string]any{
		"model_seconds": seconds,
		"total_seconds": seconds,
		"model_label":   taskDurationLabel(seconds),
		"total_label":   taskDurationLabel(seconds),
		"known":         seconds > 0,
	}
}

func taskFilamentUsage(weightG float64, lengthM float64) map[string]any {
	weightLabel, lengthLabel := "", ""
	if weightG != 0 {
		weightLabel = taskMetricLabel(weightG) + "g"
	}
	if lengthM != 0 {
		lengthLabel = taskMetricLabel(lengthM) + "m"
	}
	return map[string]any{
		"length_mm":     taskRound(lengthM * 1000),
		"length_m":      taskRound(lengthM),
		"volume_cm3":    float64(0),
		"weight_g":      taskRound(weightG),
		"weight_label":  weightLabel,
		"length_label":  lengthLabel,
		"volume_label":  "",
		"summary_label": strings.Join(taskNonEmpty(weightLabel, lengthLabel), " · "),
		"known":         weightG != 0 || lengthM != 0,
	}
}

func identitySet(value map[string]any, keys ...string) map[string]bool {
	result := map[string]bool{}
	for _, key := range keys {
		if item := taskIdentity(value[key]); item != "" {
			result[item] = true
		}
	}
	return result
}

func makerWorldNumericModelID(values ...any) string {
	for _, value := range values {
		cleanID := taskIdentity(value)
		if cleanID != "" && strings.IndexFunc(cleanID, func(r rune) bool { return r < '0' || r > '9' }) == -1 {
			return cleanID
		}
	}
	return ""
}

func makerWorldModelURL(modelID string) string {
	cleanID := makerWorldNumericModelID(modelID)
	if cleanID == "" {
		return ""
	}
	return "https://makerworld.com.cn/zh/models/" + url.PathEscape(cleanID)
}

func taskIdentity(value any) string {
	clean := cleanString(value)
	switch strings.ToLower(clean) {
	case "", "0", "none", "null":
		return ""
	default:
		return clean
	}
}

func firstValue(value map[string]any, keys ...string) any {
	for _, key := range keys {
		if item := value[key]; item != nil && cleanString(item) != "" {
			return item
		}
	}
	return ""
}

func taskURL(value any) string {
	if object, ok := value.(map[string]any); ok {
		return cleanString(firstValue(object, "url", "thumbnail_url", "cover_url"))
	}
	return cleanString(value)
}

func numberValue(value any) float64 {
	var result float64
	if _, err := fmt.Sscan(cleanString(value), &result); err != nil {
		return 0
	}
	return result
}

func taskRound(value float64) float64 {
	return math.Round(value*100) / 100
}

func taskMetricLabel(value float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", value), "0"), ".")
}

func taskNonEmpty(values ...string) []string {
	result := []string{}
	for _, value := range values {
		if value != "" {
			result = append(result, value)
		}
	}
	return result
}

func taskDurationLabel(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	hours, remain := seconds/3600, seconds%3600
	minutes, secs := remain/60, remain%60
	result := ""
	if hours > 0 {
		result += fmt.Sprintf("%d小时", hours)
	}
	if minutes > 0 {
		result += fmt.Sprintf("%d分", minutes)
	}
	if secs > 0 {
		result += fmt.Sprintf("%d秒", secs)
	}
	return result
}
