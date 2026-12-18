package cloud

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

func ReprintTaskPreview(task TaskInfo, serial string) (map[string]any, error) {
	payload, err := reprintTaskPayload(task, serial)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"target_serial_hint": maskCloudIdentifier(cleanString(payload["deviceId"])),
		"task_name":          payload["title"], "model_id_available": cleanString(payload["modelId"]) != "",
		"profile_id_available": cleanString(payload["profileId"]) != "", "cover_available": cleanString(payload["cover"]) != "",
		"plate_index": payload["plateIndex"],
		"bed_type":    payload["bedType"], "use_ams": payload["useAms"], "ams_mapping": payload["amsMapping"],
		"ams_context_recovered": boolValue(task["ams_context_recovered"]),
		"materials":             CloudTaskMaterials(task),
		"endpoint":              "/v1/user-service/my/task",
	}, nil
}

func (c *HTTPClient) ReprintTask(ctx context.Context, accessToken string, task TaskInfo, serial string, options map[string]any) (map[string]any, error) {
	payload, err := reprintTaskPayloadWithOptions(task, serial, options)
	if err != nil {
		return nil, err
	}
	result, _, err := c.doJSON(ctx, http.MethodPost, "/v1/user-service/my/task", accessToken, payload)
	if err != nil {
		return nil, err
	}
	code := cleanString(result["code"])
	if code != "" && code != "0" {
		message := cleanString(firstValue(result, "message", "error"))
		if message == "" {
			message = "云端任务创建失败 code=" + code
		}
		return nil, fmt.Errorf("%s", message)
	}
	return publicCloudMap(result), nil
}

func reprintTaskPayloadWithOptions(task TaskInfo, serial string, options map[string]any) (map[string]any, error) {
	payload, err := reprintTaskPayload(task, serial)
	if err != nil {
		return nil, err
	}
	if options != nil {
		payload["bedLeveling"] = boolValue(options["bed_leveling"])
		payload["timelapse"] = boolValue(options["timelapse"])
	}
	return payload, nil
}

func reprintTaskPayload(task TaskInfo, serial string) (map[string]any, error) {
	serial = strings.ToUpper(strings.TrimSpace(serial))
	modelID := cleanString(task["model_id"])
	profileIDText := cleanString(task["profile_id"])
	cover := cleanString(task["thumbnail_url"])
	plateIndex := int(numberValue(task["plate_index"]))
	if serial == "" {
		return nil, fmt.Errorf("打印机序列号不能为空")
	}
	if !boolValue(task["reprintable"]) {
		return nil, fmt.Errorf("该云历史任务未标记为可再次打印")
	}
	if modelID == "" || profileIDText == "" || cover == "" || plateIndex < 1 {
		return nil, fmt.Errorf("该云历史任务缺少 modelId、profileId、cover 或盘号，不能直接重打")
	}
	profileID, err := strconv.ParseInt(profileIDText, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("该云历史任务的 profileId 不是有效数字，不能直接重打")
	}
	useAMS := boolValue(task["use_ams"])
	payload := map[string]any{
		"modelId": modelID, "profileId": profileID, "cover": cover, "title": cleanString(task["name"]),
		"deviceId": serial, "plateIndex": plateIndex, "jobType": 1, "repetitions": 1,
		"mode": cleanString(task["mode"]), "useAms": useAMS, "bedType": cleanString(task["bed_type"]),
	}
	if useAMS {
		mapping, mapping2, details := taskIntList(task["ams_mapping"]), taskMapList(task["ams_mapping2"]), taskMapList(task["ams_detail_mapping"])
		if len(mapping) == 0 || len(mapping) != len(mapping2) || len(mapping) != len(details) {
			return nil, fmt.Errorf("该云历史任务缺少完整 AMS 映射，不能安全重打")
		}
		payload["amsMapping"] = mapping
		payload["amsMapping2"] = mapping2
		payload["amsDetailMapping"] = details
		payload["filamentSettingIds"] = task["filament_setting_ids"]
		payload["enableFilamentDynamicMap"] = int(numberValue(task["enable_filament_dynamic_map"]))
		payload["matchFilamentMode"] = cleanString(task["match_filament_mode"])
	}
	if cleanString(payload["title"]) == "" {
		payload["title"] = "历史任务重打"
	}
	if cleanString(payload["mode"]) == "" {
		payload["mode"] = "cloud_file"
	}
	return payload, nil
}
