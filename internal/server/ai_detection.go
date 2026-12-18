package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"bambu-deck-go/internal/cloud"
	farmstorage "bambu-deck-go/internal/storage"
)

const (
	qwenVisionEndpoint   = "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions"
	xiaomiVisionEndpoint = "https://api.xiaomimimo.com/v1/chat/completions"
	xiaomiSystemPrompt   = "你是3D打印质量检测助手。炒面指废料乱丝、空挤或模型塌陷。只输出JSON，不输出其他文字。"
	xiaomiUserPrompt     = "判断3D打印画面是否炒面。仅输出JSON：{\"status\":\"normal|spaghetti|suspect_spaghetti\",\"description\":\"客观描述\",\"reason\":\"理由\",\"confidence\":0.0}"
)

type aiAnalysisResult struct {
	OK           bool    `json:"ok"`
	Provider     string  `json:"provider"`
	Message      string  `json:"message"`
	Raw          string  `json:"raw"`
	Status       string  `json:"status"`
	Description  string  `json:"description"`
	Reason       string  `json:"reason"`
	Confidence   float64 `json:"confidence"`
	Attempts     int     `json:"attempts"`
	FinishReason string  `json:"finish_reason"`
}

type aiInspectionResult struct {
	OK          bool                         `json:"ok"`
	Serial      string                       `json:"serial"`
	PrinterName string                       `json:"printer_name"`
	Job         string                       `json:"job"`
	FrameSource string                       `json:"frame_source"`
	Alerted     bool                         `json:"alerted"`
	AlertError  string                       `json:"alert_error"`
	Result      aiAnalysisResult             `json:"result"`
	State       farmstorage.AIDetectionState `json:"state"`
}

func (s *Server) startAIDetectionMonitor() func() {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			if _, err := s.runAIDetection(ctx, "", false); err != nil && !errors.Is(err, context.Canceled) {
				log.Printf("AI detection loop failed: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return cancel
}

func (s *Server) runAIDetection(ctx context.Context, serial string, force bool) ([]aiInspectionResult, error) {
	if !s.aiDetectionMu.TryLock() {
		return []aiInspectionResult{}, nil
	}
	defer s.aiDetectionMu.Unlock()
	settings, err := s.store.AIDetectionSettings()
	if err != nil {
		return nil, err
	}
	if !force && !settings.Enabled {
		return []aiInspectionResult{}, nil
	}
	if visionFor(settings).key == "" {
		return []aiInspectionResult{}, nil
	}

	var printersToCheck []farmstorage.CommandPrinter
	if strings.TrimSpace(serial) != "" {
		printer, err := s.store.PrinterForCommand(serial)
		if err != nil {
			return nil, err
		}
		printersToCheck = []farmstorage.CommandPrinter{printer}
	} else {
		printersToCheck, err = s.store.AIDetectionPrinters()
		if err != nil {
			return nil, err
		}
	}
	results := []aiInspectionResult{}
	for _, printer := range printersToCheck {
		if ctx.Err() != nil {
			return results, ctx.Err()
		}
		job, active := activeAIPrintJob(printer)
		if !printer.Online || !active {
			continue
		}
		state, err := s.store.AIDetectionState(printer.Serial)
		if err != nil {
			return results, err
		}
		if !force && !aiTimeDue(state.LastCheckedAt, time.Duration(settings.CheckIntervalSeconds)*time.Second) {
			continue
		}
		results = append(results, s.inspectPrinterWithAI(ctx, settings, state, printer, job))
	}
	return results, nil
}

func activeAIPrintJob(printer farmstorage.CommandPrinter) (map[string]any, bool) {
	printData, _ := printer.LastStatusPayload["print"].(map[string]any)
	if printData == nil {
		printData = map[string]any{}
	}
	status := strings.ToUpper(strings.TrimSpace(firstNonEmpty(stringValue(printData["gcode_state"]), printer.PrintStatus)))
	active := status == "RUNNING" || status == "PAUSE" || status == "PAUSED"
	return map[string]any{
		"name":       firstNonEmpty(stringValue(printData["subtask_name"]), stringValue(printData["gcode_file"]), "当前任务"),
		"file":       stringValue(printData["gcode_file"]),
		"started_at": firstNonEmpty(stringValue(printData["gcode_start_time"]), stringValue(printData["task_start_time"])),
		"progress":   aiIntAny(printData["mc_percent"], 0),
	}, active
}

func (s *Server) inspectPrinterWithAI(ctx context.Context, settings farmstorage.AIDetectionSettings, previous farmstorage.AIDetectionState, printer farmstorage.CommandPrinter, job map[string]any) aiInspectionResult {
	checkedAt := time.Now().UTC().Format(time.RFC3339Nano)
	printData, _ := printer.LastStatusPayload["print"].(map[string]any)
	identity := aiTaskIdentity(printer.LastStatusPayload, printData)
	signature := printer.Serial + "|"
	if identity != "" {
		signature += "task:" + identity
	} else {
		signature += strings.Join([]string{stringValue(job["file"]), stringValue(job["name"]), stringValue(job["started_at"])}, "|")
	}
	frameStarted := time.Now()
	frame, source, capturedAt, frameErr := s.loadAIDetectionFrame(ctx, printer)
	s.recordPrinterDebug(printer.Serial, "ai.frame."+firstNonEmpty(source, "unknown"), frameErr, time.Since(frameStarted), fmt.Sprintf("bytes=%d", len(frame)))
	target := visionFor(settings)
	result := aiAnalysisResult{Provider: target.provider, Status: "unknown"}
	var reference []byte
	_, referenceSource, referenceSkipped := "", "", ""
	if frameErr == nil {
		reference, _, referenceSource, referenceSkipped = s.matchedAIReference(ctx, printer.LastStatusPayload, printData, printer.Serial)
	}
	if frameErr != nil {
		result.Message = fmt.Sprintf("AI 检测取帧失败: %v", frameErr)
	} else {
		analysisStarted := time.Now()
		result = analyzeXiaomiFrameWithReference(ctx, &http.Client{Timeout: 45 * time.Second}, target.endpoint, target.key, target.model, frame, reference, 2, 2*time.Second)
		var analysisErr error
		if !result.OK {
			analysisErr = fmt.Errorf("%s", firstNonEmpty(result.Message, result.Status))
		}
		s.recordPrinterDebug(printer.Serial, "ai.analyze", analysisErr, time.Since(analysisStarted), fmt.Sprintf("model=%s attempts=%d status=%s", target.model, result.Attempts, result.Status))
	}
	shouldAlert := result.OK && result.Confidence >= settings.ConfidenceThreshold &&
		(result.Status == "spaghetti" || result.Status == "suspect_spaghetti" && settings.NotifySuspect)
	alerted, alertError := false, ""
	if shouldAlert && aiAlertDue(previous, signature, time.Duration(settings.AlertCooldownSeconds)*time.Second) {
		if settings.FeishuWebhookURL == "" {
			alertError = "未配置飞书 Webhook"
		} else if err := sendFeishuText(ctx, &http.Client{Timeout: 12 * time.Second}, settings.FeishuWebhookURL, aiAlertText(printer, job, result, source, checkedAt)); err != nil {
			alertError = err.Error()
		} else {
			alerted = true
		}
	}
	state := farmstorage.AIDetectionState{
		Serial: printer.Serial, JobSignature: signature, LastCheckedAt: checkedAt,
		LastStatus: result.Status, LastConfidence: result.Confidence,
		LastDescription: result.Description, LastReason: result.Reason,
		LastAlertedAt: previous.LastAlertedAt, FrameSource: source,
	}
	if alertError != "" {
		state.LastError = alertError
	} else if !result.OK {
		state.LastError = result.Message
	}
	if alerted {
		state.LastAlertedAt = checkedAt
	}
	saved, err := s.store.SaveAIDetectionState(state)
	if err != nil {
		state.LastError = err.Error()
	} else {
		state = saved
	}
	payload := aiInspectionResult{OK: result.OK, Serial: printer.Serial, PrinterName: printer.Name,
		Job: stringValue(job["name"]), FrameSource: source, Alerted: alerted, AlertError: alertError,
		Result: result, State: state}
	logError := firstNonEmpty(alertError, state.LastError)
	logEntry := farmstorage.AIDetectionLog{
		Serial: printer.Serial, PrinterName: printer.Name, Job: stringValue(job["name"]), JobSignature: signature,
		CheckedAt: checkedAt, Status: result.Status, Confidence: result.Confidence, Description: result.Description,
		Reason: result.Reason, Raw: result.Raw, FrameSource: source, OK: result.OK, Error: logError,
		Alerted: alerted, Attempts: result.Attempts, FrameCapturedAt: capturedAt,
		ReferenceImageSource: referenceSource, ReferenceImageSkippedReason: referenceSkipped,
	}
	if len(frame) > 0 {
		if relative, mimeType, writeErr := s.writeAIDetectionImage(frame); writeErr == nil {
			logEntry.FrameImagePath, logEntry.FrameImageMIME, logEntry.FrameImageBytes = relative, mimeType, int64(len(frame))
		} else {
			logEntry.ImageStorageError = "现场帧保存失败: " + writeErr.Error()
		}
	}
	if len(reference) > 0 {
		if relative, mimeType, writeErr := s.writeAIDetectionImage(reference); writeErr == nil {
			logEntry.ReferenceImagePath, logEntry.ReferenceImageMIME, logEntry.ReferenceImageBytes = relative, mimeType, int64(len(reference))
		} else {
			logEntry.ReferenceImageSkippedReason = "参考图保存失败: " + writeErr.Error()
		}
	}
	removed, saveErr := s.store.SaveAIDetectionLogWithImages(logEntry, settings.ImageStorageMaxBytes)
	if saveErr != nil {
		log.Printf("AI detection log save failed for %s: %v", printer.Serial, saveErr)
		removed = []string{logEntry.FrameImagePath, logEntry.ReferenceImagePath}
	}
	for _, relative := range removed {
		_ = os.Remove(s.resolveAIDetectionImagePath(relative))
	}
	if shouldAlert || !result.OK {
		eventPayload, _ := json.Marshal(payload)
		var event map[string]any
		_ = json.Unmarshal(eventPayload, &event)
		_ = s.store.AddEvent(printer.Serial, "ai_detection", result.Message, event)
	}
	return payload
}

func (s *Server) loadAIDetectionFrame(ctx context.Context, printer farmstorage.CommandPrinter) ([]byte, string, string, error) {
	if printer.LocalMQTTEnabled && strings.TrimSpace(printer.Host) != "" && strings.TrimSpace(printer.AccessCode) != "" {
		worker := s.cameraManager.GetOrStart(printer.Serial, printer.Host, printer.AccessCode)
		frame, at := worker.Snapshot()
		if len(frame) > 0 {
			return frame, "local", time.Unix(0, int64(at*1e9)).UTC().Format(time.RFC3339Nano), nil
		}
		waitCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		frame, _, err := worker.WaitAfter(waitCtx, at)
		cancel()
		if err == nil && len(frame) > 0 {
			return frame, "local", time.Unix(0, int64(at*1e9)).UTC().Format(time.RFC3339Nano), nil
		}
	}
	credentials, err := s.store.CloudCredentialsForPrinter(printer.Serial)
	if err != nil {
		return nil, "", "", fmt.Errorf("打印机没有可用的云账号绑定，且本地摄像头未取得画面")
	}
	raw, err := s.cachedCloudCameraCredentials(ctx, credentials, printer.Serial, false)
	if err != nil {
		return nil, "", "", err
	}
	worker, err := s.cloudCameraManager.GetOrStart(printer.Serial, raw, 0)
	if err != nil {
		return nil, "", "", err
	}
	frame, _, status := worker.WaitNext(ctx, 0, s.cfg.CloudCameraFirstFrameTimeout)
	if len(frame) == 0 {
		return nil, "", "", fmt.Errorf("%s", firstNonEmpty(status.Error, "云摄像头正在连接并缓冲首帧"))
	}
	capturedAt := time.Now().UTC()
	if status.LastFrameAt > 0 {
		capturedAt = time.UnixMilli(int64(status.LastFrameAt * 1000)).UTC()
	}
	return frame, "cloud", capturedAt.Format(time.RFC3339Nano), nil
}

type visionTarget struct{ provider, endpoint, key, model string }

func visionFor(v farmstorage.AIDetectionSettings) visionTarget {
	switch v.VisionProvider {
	case "qwen":
		return visionTarget{"qwen", qwenVisionEndpoint, v.QwenAPIKey, v.QwenModel}
	case "", "xiaomi":
		return visionTarget{"xiaomi", xiaomiVisionEndpoint, v.XiaomiAPIKey, v.XiaomiModel}
	default:
		return visionTarget{}
	}
}

func analyzeXiaomiFrame(ctx context.Context, client *http.Client, endpoint, apiKey, model string, frame []byte, retry int, retryDelay time.Duration) aiAnalysisResult {
	return analyzeXiaomiFrameWithReference(ctx, client, endpoint, apiKey, model, frame, nil, retry, retryDelay)
}

func analyzeXiaomiFrameWithReference(ctx context.Context, client *http.Client, endpoint, apiKey, model string, frame, reference []byte, retry int, retryDelay time.Duration) aiAnalysisResult {
	result := aiAnalysisResult{Provider: "xiaomi", Status: "unknown"}
	if endpoint == qwenVisionEndpoint {
		result.Provider = "qwen"
	}
	if strings.TrimSpace(apiKey) == "" {
		result.Message = "未配置所选视觉服务的 API Key"
		return result
	}
	if len(frame) == 0 {
		result.Message = "摄像头画面为空"
		return result
	}
	frameMIME := aiImageMIME(frame)
	imageURL := "data:" + frameMIME + ";base64," + base64.StdEncoding.EncodeToString(frame)
	var lastError string
	for attempt := 1; attempt <= retry+1; attempt++ {
		result.Attempts = attempt
		content := []any{
			map[string]any{"type": "text", "text": xiaomiUserPrompt},
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": imageURL}},
		}
		if len(reference) > 0 {
			refURL := "data:" + aiImageMIME(reference) + ";base64," + base64.StdEncoding.EncodeToString(reference)
			content = append(content,
				map[string]any{"type": "text", "text": "参考图 B 是与当前打印任务通过稳定任务 ID 匹配的模型缩略图，仅用于理解预期物体形状；现场图 A 才是判定依据。视角、颜色、缩放和支撑差异不是炒面证据。"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": refURL}},
			)
		}
		payload := map[string]any{
			"model": firstNonEmpty(model, "mimo-v2.5"), "temperature": 0.1, "max_tokens": 400,
			"messages": []any{
				map[string]any{"role": "system", "content": xiaomiSystemPrompt},
				map[string]any{"role": "user", "content": content},
			},
		}
		if result.Provider == "qwen" {
			payload["enable_thinking"] = false
		}
		body, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err == nil {
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
			req.Header.Set("Content-Type", "application/json")
			var response *http.Response
			response, err = client.Do(req)
			if err == nil {
				data, readErr := io.ReadAll(io.LimitReader(response.Body, 2<<20))
				_ = response.Body.Close()
				if readErr != nil {
					err = readErr
				} else if response.StatusCode < 200 || response.StatusCode >= 300 {
					err = fmt.Errorf("%s HTTP %d", result.Provider, response.StatusCode)
					if response.StatusCode >= 400 && response.StatusCode < 500 && response.StatusCode != 429 {
						result.Message = err.Error()
						return result
					}
				} else {
					var envelope struct {
						Choices []struct {
							Message struct {
								Content string `json:"content"`
							} `json:"message"`
							FinishReason string `json:"finish_reason"`
						} `json:"choices"`
					}
					if json.Unmarshal(data, &envelope) == nil && len(envelope.Choices) > 0 {
						result.Raw = envelope.Choices[0].Message.Content
						result.FinishReason = envelope.Choices[0].FinishReason
						var parsed struct {
							Status      string  `json:"status"`
							Description string  `json:"description"`
							Reason      string  `json:"reason"`
							Confidence  float64 `json:"confidence"`
						}
						if err = parseAIJSON(result.Raw, &parsed); err == nil {
							if parsed.Status != "normal" && parsed.Status != "spaghetti" && parsed.Status != "suspect_spaghetti" {
								err = fmt.Errorf("status 不符合约定: %s", parsed.Status)
							} else {
								result.OK, result.Status = true, parsed.Status
								result.Description, result.Reason = parsed.Description, parsed.Reason
								result.Confidence = max(0, min(1, parsed.Confidence))
								result.Message = fmt.Sprintf("状态: %s | 置信度: %.2f | 描述: %s | 理由: %s", parsed.Status, result.Confidence, parsed.Description, parsed.Reason)
								normalized, _ := json.Marshal(parsed)
								result.Raw = string(normalized)
								return result
							}
						}
					} else {
						err = errors.New("模型返回格式无效")
					}
				}
			}
		}
		if err != nil {
			lastError = err.Error()
		}
		if attempt <= retry {
			select {
			case <-ctx.Done():
				result.Message = ctx.Err().Error()
				return result
			case <-time.After(retryDelay):
			}
		}
	}
	if result.FinishReason == "length" {
		lastError = "输出达到 max_tokens，JSON 被截断"
	}
	if len(result.Raw) > 240 {
		result.Raw = result.Raw[:240]
	}
	result.Message = fmt.Sprintf("AI 分析失败（已尝试 %d 次）: %s", result.Attempts, firstNonEmpty(lastError, "没有获得有效响应"))
	return result
}

func aiTaskIdentity(payload, printData map[string]any) string {
	values := []string{}
	if task, ok := payload["bambu_deck_cloud_task"].(map[string]any); ok && printData != nil && cloud.TaskMatchesPrint(task, printData) {
		values = append(values, stringValue(task["task_id"]), stringValue(task["subtask_id"]))
	}
	if printData != nil {
		values = append(values, stringValue(printData["task_id"]), stringValue(printData["subtask_id"]))
	}
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" && value != "0" {
			return value
		}
	}
	return ""
}

func parseAIJSON(text string, target any) error {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return errors.New("模型返回空内容")
	}
	if strings.HasPrefix(clean, "```") {
		clean = strings.TrimPrefix(clean, "```")
		clean = strings.TrimPrefix(strings.TrimSpace(clean), "json")
		clean = strings.TrimSuffix(strings.TrimSpace(clean), "```")
	}
	start, end := strings.Index(clean, "{"), strings.LastIndex(clean, "}")
	if start >= 0 && end > start {
		clean = clean[start : end+1]
	}
	return json.Unmarshal([]byte(clean), target)
}

func validateFeishuWebhook(value string) (string, error) {
	clean := strings.TrimSpace(value)
	parsed, err := url.Parse(clean)
	if err != nil || parsed.Scheme != "https" || (parsed.Hostname() != "open.feishu.cn" && parsed.Hostname() != "open.larksuite.com") {
		return "", errors.New("飞书 Webhook 必须使用官方 HTTPS 地址")
	}
	if !strings.HasPrefix(parsed.Path, "/open-apis/bot/v2/hook/") {
		return "", errors.New("飞书 Webhook 路径格式不正确")
	}
	return clean, nil
}

func sendFeishuText(ctx context.Context, client *http.Client, webhook, text string) error {
	validated, err := validateFeishuWebhook(webhook)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]any{"msg_type": "text", "content": map[string]any{"text": strings.TrimSpace(text)}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, validated, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("飞书 Webhook HTTP %d", response.StatusCode)
	}
	var payload map[string]any
	if json.Unmarshal(data, &payload) != nil {
		return errors.New("飞书 Webhook 返回了无效 JSON")
	}
	code := aiIntAny(payload["code"], aiIntAny(payload["StatusCode"], 0))
	if code != 0 {
		return fmt.Errorf("飞书 Webhook 请求失败: %s", firstNonEmpty(stringValue(payload["msg"]), stringValue(payload["StatusMessage"]), "未知错误"))
	}
	return nil
}

func aiTimeDue(value string, interval time.Duration) bool {
	at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value))
	return err != nil || time.Since(at) >= interval
}

func aiAlertDue(state farmstorage.AIDetectionState, signature string, cooldown time.Duration) bool {
	return state.JobSignature != signature || aiTimeDue(state.LastAlertedAt, cooldown)
}

func aiAlertText(printer farmstorage.CommandPrinter, job map[string]any, result aiAnalysisResult, source, checkedAt string) string {
	level := "炒面"
	if result.Status == "suspect_spaghetti" {
		level = "疑似炒面"
	}
	return strings.Join([]string{
		"【3D 打印 AI 告警】检测到" + level,
		fmt.Sprintf("打印机：%s（%s）", printer.Name, printer.Serial),
		"任务：" + firstNonEmpty(stringValue(job["name"]), stringValue(job["file"]), "当前任务"),
		fmt.Sprintf("进度：%d%%", aiIntAny(job["progress"], 0)),
		fmt.Sprintf("置信度：%.0f%%", result.Confidence*100),
		"画面描述：" + firstNonEmpty(result.Description, "-"),
		"判定理由：" + firstNonEmpty(result.Reason, "-"),
		"取帧来源：" + firstNonEmpty(source, "unknown"),
		"检测时间：" + checkedAt,
	}, "\n")
}

func maskAISecret(value string, prefix, suffix int) string {
	clean := strings.TrimSpace(value)
	if clean == "" {
		return ""
	}
	if len(clean) <= prefix+suffix {
		return strings.Repeat("*", len(clean))
	}
	return clean[:prefix] + strings.Repeat("*", 8) + clean[len(clean)-suffix:]
}

func publicAISettings(value farmstorage.AIDetectionSettings) map[string]any {
	return map[string]any{
		"vision_provider": value.VisionProvider, "qwen_model": value.QwenModel, "has_qwen_api_key": value.QwenAPIKey != "",
		"enabled": value.Enabled, "xiaomi_model": value.XiaomiModel,
		"has_xiaomi_api_key": value.XiaomiAPIKey != "", "xiaomi_api_key_masked": maskAISecret(value.XiaomiAPIKey, 3, 4),
		"has_feishu_webhook": value.FeishuWebhookURL != "", "feishu_webhook_masked": maskAISecret(value.FeishuWebhookURL, 28, 8),
		"check_interval_seconds": value.CheckIntervalSeconds, "confidence_threshold": value.ConfidenceThreshold,
		"notify_suspect": value.NotifySuspect, "alert_cooldown_seconds": value.AlertCooldownSeconds,
		"image_storage_max_bytes": value.ImageStorageMaxBytes, "updated_at": value.UpdatedAt,
	}
}

func (s *Server) publicAIDetectionSettings(value farmstorage.AIDetectionSettings) map[string]any {
	settings := publicAISettings(value)
	if used, err := s.store.AIDetectionStoredImageBytes(); err == nil {
		settings["stored_image_bytes"] = used
	} else {
		settings["stored_image_bytes"] = int64(0)
	}
	return settings
}

func (s *Server) handleAIDetection(w http.ResponseWriter, r *http.Request) {
	suffix := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/ai-detection"), "/")
	if strings.HasPrefix(suffix, "logs/") {
		if r.Method != http.MethodGet {
			s.notImplemented(w, r)
			return
		}
		parts := strings.Split(strings.TrimPrefix(suffix, "logs/"), "/")
		if len(parts) < 2 || parts[1] != "image" || len(parts) > 3 {
			http.NotFound(w, r)
			return
		}
		role := r.URL.Query().Get("role")
		if len(parts) == 3 {
			role = parts[2]
			if role == "thumbnail" {
				role = "reference"
			}
		}
		if role == "" {
			role = parts[1]
		}
		if role != "frame" && role != "reference" {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "detail": "role must be frame or reference"})
			return
		}
		id, parseErr := strconv.ParseInt(parts[0], 10, 64)
		if parseErr != nil || id <= 0 {
			http.NotFound(w, r)
			return
		}
		item, err := s.store.AIDetectionLogImage(id, role)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		imagePath := s.resolveAIDetectionImagePath(item.Path)
		if imagePath == "" {
			http.NotFound(w, r)
			return
		}
		root, err := os.OpenRoot(filepath.Dir(imagePath))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		data, err := root.ReadFile(filepath.Base(imagePath))
		_ = root.Close()
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", item.MIME)
		w.Header().Set("Cache-Control", "private, max-age=300")
		setSecurityHeaders(w)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		return
	}
	switch suffix {
	case "settings":
		s.handleAIDetectionSettings(w, r)
	case "test-webhook":
		s.handleAIDetectionTestWebhook(w, r)
	case "logs":
		if r.Method != http.MethodGet {
			s.notImplemented(w, r)
			return
		}
		limit := aiIntAny(r.URL.Query().Get("limit"), 0)
		logs, err := s.store.ListAIDetectionLogs(r.URL.Query().Get("serial"), limit)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "detail": err.Error()})
			return
		}
		for i := range logs {
			if logs[i].FrameImageAvailable && s.aiDetectionImageExists(logs[i].FrameImagePath) {
				logs[i].FrameImageURL = fmt.Sprintf("/api/ai-detection/logs/%d/image?role=frame", logs[i].ID)
			} else {
				logs[i].FrameImageAvailable = false
			}
			if logs[i].ReferenceImageAvailable && s.aiDetectionImageExists(logs[i].ReferenceImagePath) {
				logs[i].ReferenceImageURL = fmt.Sprintf("/api/ai-detection/logs/%d/image?role=reference", logs[i].ID)
			} else {
				logs[i].ReferenceImageAvailable = false
			}
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "logs": logs})
	case "status":
		if r.Method != http.MethodGet {
			s.notImplemented(w, r)
			return
		}
		settings, err := s.store.AIDetectionSettings()
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "detail": err.Error()})
			return
		}
		states, err := s.store.ListAIDetectionStates()
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "detail": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "settings": s.publicAIDetectionSettings(settings), "printers": states})
	default:
		s.notImplemented(w, r)
	}
}

func (s *Server) handleAIDetectionSettings(w http.ResponseWriter, r *http.Request) {
	current, err := s.store.AIDetectionSettings()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "detail": err.Error()})
		return
	}
	if r.Method == http.MethodGet {
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "settings": s.publicAIDetectionSettings(current)})
		return
	}
	if r.Method != http.MethodPut {
		s.notImplemented(w, r)
		return
	}
	var payload map[string]any
	if json.NewDecoder(r.Body).Decode(&payload) != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "detail": "请求格式错误"})
		return
	}
	if value, ok := payload["enabled"]; ok {
		current.Enabled = boolFromAny(value)
	}
	if value, ok := payload["vision_provider"]; ok {
		current.VisionProvider = stringValue(value)
	}
	if value, ok := payload["qwen_model"]; ok {
		current.QwenModel = stringValue(value)
	}
	if (current.VisionProvider != "qwen" && current.VisionProvider != "xiaomi") || (current.QwenModel != "qwen3-vl-flash" && current.QwenModel != "qwen3-vl-plus") {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "detail": "不支持的视觉服务或模型"})
		return
	}
	if boolFromAny(payload["clear_qwen_api_key"]) {
		current.QwenAPIKey = ""
	} else if key := strings.TrimSpace(stringValue(payload["qwen_api_key"])); key != "" {
		current.QwenAPIKey = key
	}
	if value, ok := payload["xiaomi_model"]; ok {
		current.XiaomiModel = stringValue(value)
	}
	if value, ok := payload["check_interval_seconds"]; ok {
		current.CheckIntervalSeconds = aiIntAny(value, current.CheckIntervalSeconds)
	}
	if value, ok := payload["confidence_threshold"]; ok {
		if parsed, parseErr := strconv.ParseFloat(stringValue(value), 64); parseErr == nil {
			current.ConfidenceThreshold = parsed
		} else if number, ok := value.(float64); ok {
			current.ConfidenceThreshold = number
		}
	}
	if value, ok := payload["notify_suspect"]; ok {
		current.NotifySuspect = boolFromAny(value)
	}
	if value, ok := payload["alert_cooldown_seconds"]; ok {
		current.AlertCooldownSeconds = aiIntAny(value, current.AlertCooldownSeconds)
	}
	if value, ok := payload["image_storage_max_bytes"]; ok {
		current.ImageStorageMaxBytes = int64(aiIntAny(value, int(current.ImageStorageMaxBytes)))
	}
	if boolFromAny(payload["clear_xiaomi_api_key"]) {
		current.XiaomiAPIKey = ""
	} else if value := strings.TrimSpace(stringValue(payload["xiaomi_api_key"])); value != "" {
		current.XiaomiAPIKey = value
	}
	if boolFromAny(payload["clear_feishu_webhook"]) {
		current.FeishuWebhookURL = ""
	} else if value := strings.TrimSpace(stringValue(payload["feishu_webhook_url"])); value != "" {
		current.FeishuWebhookURL = value
	}
	if current.FeishuWebhookURL != "" {
		if _, err := validateFeishuWebhook(current.FeishuWebhookURL); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "detail": err.Error()})
			return
		}
	}
	if current.Enabled && visionFor(current).key == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "detail": "启用 AI 炒面检测前必须配置所选视觉服务的 API Key"})
		return
	}
	if current.Enabled && current.FeishuWebhookURL == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "detail": "启用 AI 炒面检测前必须配置飞书 Webhook"})
		return
	}
	saved, err := s.store.SaveAIDetectionSettings(current)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "settings": s.publicAIDetectionSettings(saved)})
}

type aiDetectionImage struct{ Path, MIME string }

func (s *Server) aiDetectionImageDir() string {
	return filepath.Join(s.cfg.AppRoot, "data", "ai_detection", "images")
}

func (s *Server) resolveAIDetectionImagePath(relative string) string {
	clean := filepath.ToSlash(strings.TrimSpace(relative))
	if clean == "" {
		return ""
	}
	if strings.HasPrefix(clean, "data/") {
		clean = strings.TrimPrefix(clean, "data/")
	}
	if strings.Contains(clean, "..") || strings.HasPrefix(clean, "/") {
		return ""
	}
	if strings.Contains(clean, "/") {
		return filepath.Join(s.cfg.AppRoot, "data", filepath.FromSlash(clean))
	}
	// Compatibility with early Go records that stored only the random basename.
	return filepath.Join(s.aiDetectionImageDir(), filepath.Base(clean))
}

func (s *Server) aiDetectionImageExists(relative string) bool {
	path := s.resolveAIDetectionImagePath(relative)
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (s *Server) writeAIDetectionImage(data []byte) (string, string, error) {
	mimeType := aiImageMIME(data)
	if mimeType == "" {
		return "", "", fmt.Errorf("unsupported image format")
	}
	if len(data) == 0 || len(data) > 20<<20 {
		return "", "", fmt.Errorf("image size is outside allowed range")
	}
	if err := os.MkdirAll(s.aiDetectionImageDir(), 0o700); err != nil {
		return "", "", err
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", "", err
	}
	ext := map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp"}[mimeType]
	name := hex.EncodeToString(token[:]) + ext
	path := filepath.Join(s.aiDetectionImageDir(), name)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", "", err
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil {
		_ = os.Remove(path)
		return "", "", writeErr
	}
	if closeErr != nil {
		_ = os.Remove(path)
		return "", "", closeErr
	}
	return filepath.ToSlash(filepath.Join("ai_detection", "images", name)), mimeType, nil
}

func aiImageMIME(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	mimeType := http.DetectContentType(data)
	switch mimeType {
	case "image/jpeg", "image/png", "image/webp":
		return mimeType
	default:
		return ""
	}
}

func decodeAIImage(data []byte) (string, error) {
	mimeType := aiImageMIME(data)
	if mimeType == "image/webp" {
		return "", fmt.Errorf("webp decoder unavailable")
	}
	if mimeType != "image/jpeg" && mimeType != "image/png" {
		return "", fmt.Errorf("unsupported image format")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 40_000_000 {
		return "", fmt.Errorf("invalid image data")
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return "", fmt.Errorf("invalid image data: %w", err)
	}
	return mimeType, nil
}

func decodeAIImageDataURL(value string) ([]byte, string) {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "data:image/") {
		return nil, ""
	}
	comma := strings.IndexByte(value, ',')
	if comma < 0 || !strings.Contains(value[:comma], ";base64") {
		return nil, ""
	}
	data, err := base64.StdEncoding.DecodeString(value[comma+1:])
	if err != nil {
		return nil, ""
	}
	mimeType, err := decodeAIImage(data)
	if err != nil {
		return nil, ""
	}
	return data, mimeType
}

func (s *Server) matchedAIReference(ctx context.Context, payload, printData map[string]any, serial string) ([]byte, string, string, string) {
	if printData == nil {
		return nil, "", "", "当前打印载荷缺少任务身份，未使用参考图"
	}
	task, ok := payload["bambu_deck_cloud_task"].(map[string]any)
	if !ok || !boolFromAny(task["active"]) || !cloud.TaskMatchesPrint(task, printData) {
		return nil, "", "", "未找到与当前打印任务身份匹配的活动云任务缩略图"
	}
	taskSerial := strings.TrimSpace(stringValue(task["serial"]))
	if taskSerial == "" || !strings.EqualFold(taskSerial, serial) {
		return nil, "", "", "匹配的云任务未确认属于当前打印机，未使用参考图"
	}
	if !cloud.TaskHasIdentity(task) {
		if cloud.TaskHasIdentity(printData) {
			return nil, "", "", "未找到与当前打印任务身份匹配的云任务缩略图"
		}
		return nil, "", "", "当前打印任务身份不足，无法安全匹配参考图"
	}
	for _, candidate := range []struct {
		value  any
		source string
	}{
		{task["thumbnail_data_url"], "matched_cloud_task_payload"},
		{task["thumbnail_base64"], "matched_cloud_task_payload"},
	} {
		if raw, ok := candidate.value.(string); ok {
			if strings.HasPrefix(raw, "data:image/") {
				if data, mimeType := decodeAIImageDataURL(raw); len(data) > 0 {
					return data, mimeType, candidate.source, ""
				}
			}
			if data, err := base64.StdEncoding.DecodeString(raw); err == nil {
				if mimeType, decodeErr := decodeAIImage(data); decodeErr == nil {
					return data, mimeType, candidate.source, ""
				}
			}
		}
	}
	if strings.TrimSpace(stringValue(task["thumbnail_url"])) != "" {
		data, mimeType, err := s.downloadAIDetectionThumbnail(ctx, stringValue(task["thumbnail_url"]))
		if err != nil {
			return nil, "", "", "任务缩略图下载或校验失败: " + err.Error()
		}
		return data, mimeType, "matched_cloud_task_https_thumbnail", ""
	}
	return nil, "", "", "匹配到的云任务没有可安全读取的本地缩略图字节"
}

func (s *Server) downloadAIDetectionThumbnail(ctx context.Context, rawURL string) ([]byte, string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Host == "" {
		return nil, "", fmt.Errorf("缩略图 URL 必须是 HTTPS")
	}
	requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, "", err
	}
	request.Header.Set("Accept", "image/jpeg,image/png,image/*;q=0.8")
	request.Header.Set("User-Agent", "bambu-deck-ai-detection/1")
	client := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(next *http.Request, _ []*http.Request) error {
			if !strings.EqualFold(next.URL.Scheme, "https") {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, "", fmt.Errorf("thumbnail HTTP %d", response.StatusCode)
	}
	const maxThumbnailBytes = 10 << 20
	if response.ContentLength > maxThumbnailBytes {
		return nil, "", fmt.Errorf("缩略图超过 10 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxThumbnailBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxThumbnailBytes {
		return nil, "", fmt.Errorf("缩略图超过 10 MiB")
	}
	mimeType, err := decodeAIImage(data)
	if err != nil {
		return nil, "", err
	}
	return data, mimeType, nil
}

func (s *Server) handleAIDetectionTestWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	var payload map[string]any
	_ = json.NewDecoder(r.Body).Decode(&payload)
	settings, err := s.store.AIDetectionSettings()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "detail": err.Error()})
		return
	}
	webhook := firstNonEmpty(stringValue(payload["feishu_webhook_url"]), settings.FeishuWebhookURL)
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if err := sendFeishuText(ctx, &http.Client{Timeout: 12 * time.Second}, webhook, "【Bambu Deck】AI 炒面检测飞书通知测试成功。"); err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "飞书测试消息发送成功"})
}

func (s *Server) handlePrinterAIAnalyze(w http.ResponseWriter, r *http.Request, serial string) {
	settings, settingsErr := s.store.AIDetectionSettings()
	if settingsErr != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "detail": settingsErr.Error()})
		return
	}
	if visionFor(settings).key == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "detail": "请先在 AI 炒面检测设置中配置所选视觉服务的 API Key"})
		return
	}
	results, err := s.runAIDetection(r.Context(), serial, true)
	if errors.Is(err, context.Canceled) {
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		s.writeJSON(w, http.StatusGatewayTimeout, map[string]any{"ok": false, "detail": "AI 检测超时"})
		return
	}
	if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
		return
	}
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, context.DeadlineExceeded) {
			status = http.StatusGatewayTimeout
		}
		s.writeJSON(w, status, map[string]any{"ok": false, "detail": err.Error()})
		return
	}
	if len(results) == 0 {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "detail": "打印机未处于在线打印状态，无法执行炒面检测"})
		return
	}
	encoded, _ := json.Marshal(results[0])
	payload := map[string]any{}
	_ = json.Unmarshal(encoded, &payload)
	s.writeJSON(w, http.StatusOK, payload)
}

func aiIntAny(value any, fallback int) int {
	switch item := value.(type) {
	case int:
		return item
	case int64:
		return int(item)
	case float64:
		return int(item)
	case json.Number:
		if parsed, err := item.Int64(); err == nil {
			return int(parsed)
		}
	}
	if parsed, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(value)), 64); err == nil {
		return int(parsed)
	}
	return fallback
}
