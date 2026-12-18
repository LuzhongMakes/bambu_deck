package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bambu-deck-go/internal/cloud"
	"bambu-deck-go/internal/cloudcamera"
	farmstorage "bambu-deck-go/internal/storage"
)

func (s *Server) cloudTaskPrintBlockReason(serial string) string {
	if serial == "" {
		return ""
	}
	printer, err := s.store.PrinterForCommand(serial)
	if err != nil {
		return ""
	}
	return farmstorage.PrintBlockReason(printer.Model)
}

func (s *Server) handleCloudTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	credentials, err := s.store.ActiveCloudCredentials()
	if err != nil {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "runtime": "go", "detail": "请先登录拓竹账号"})
		return
	}
	serial := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("serial")))
	if serial != "" && !s.activeCloudAccountHasPrinter(serial) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "当前云账号中不存在该打印机"})
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	after := strings.TrimSpace(r.URL.Query().Get("after"))
	if after != "" {
		page = 1
	}
	if after != "" {
		history, err := s.cloudClient.FetchTasks(r.Context(), credentials.AccessToken, serial, after, limit)
		if err != nil {
			s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		nextAfter := cloudTaskNextAfter(history.Tasks)
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "total": history.Total, "tasks": history.Tasks, "page": 1, "page_size": limit, "page_count": 1, "has_more": nextAfter != "", "next_after": nextAfter, "print_block_reason": s.cloudTaskPrintBlockReason(serial)})
		return
	}
	pagePayload, err := s.cloudTaskHistoryPage(r.Context(), credentials.AccessToken, serial, page, limit)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	pagePayload["runtime"] = "go"
	pagePayload["print_block_reason"] = s.cloudTaskPrintBlockReason(serial)
	s.writeJSON(w, http.StatusOK, pagePayload)
}

func (s *Server) cloudTaskHistoryPage(ctx context.Context, accessToken string, serial string, page int, pageSize int) (map[string]any, error) {
	fetchLimit := 100
	currentAfter := ""
	allTasks := []cloud.TaskInfo{}
	seenAfter := map[string]bool{}
	cloudTotal := 0
	truncated := false
	for i := 0; i < 50; i++ {
		history, err := s.cloudClient.FetchTasks(ctx, accessToken, serial, currentAfter, fetchLimit)
		if err != nil {
			return nil, err
		}
		if history.Total > 0 {
			cloudTotal = history.Total
		}
		if len(history.Tasks) == 0 {
			break
		}
		allTasks = append(allTasks, history.Tasks...)
		nextAfter := cloudTaskNextAfter(history.Tasks)
		if nextAfter == "" || nextAfter == currentAfter || seenAfter[nextAfter] {
			break
		}
		seenAfter[nextAfter] = true
		currentAfter = nextAfter
		if len(history.Tasks) < fetchLimit {
			break
		}
		if i == 49 {
			truncated = true
		}
	}
	realTotal := len(allTasks)
	pageCount := 1
	if realTotal > 0 {
		pageCount = (realTotal + pageSize - 1) / pageSize
	}
	if page < 1 {
		page = 1
	}
	requestedPage := page
	if page > pageCount {
		page = pageCount
	}
	start := (page - 1) * pageSize
	end := start + pageSize
	if start > realTotal {
		start = realTotal
	}
	if end > realTotal {
		end = realTotal
	}
	pageTasks := allTasks[start:end]
	nextAfter := ""
	if page < pageCount {
		nextAfter = cloudTaskNextAfter(pageTasks)
	}
	return map[string]any{"ok": true, "total": realTotal, "cloud_total": cloudTotal, "tasks": pageTasks, "page": page, "requested_page": requestedPage, "page_size": pageSize, "page_count": pageCount, "has_more": page < pageCount, "next_after": nextAfter, "total_source": "cursor_count", "truncated": truncated}, nil
}

func cloudTaskNextAfter(tasks []cloud.TaskInfo) string {
	if len(tasks) == 0 {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(tasks[len(tasks)-1]["task_id"]))
}

func (s *Server) handleCloudTaskAction(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/cloud/tasks/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
		s.notImplemented(w, r)
		return
	}
	if parts[1] == "makerworld-3mf" && r.Method == http.MethodGet {
		s.handleCloudTaskMakerWorld3MF(w, r, strings.TrimSpace(parts[0]))
		return
	}
	if parts[1] != "reprint" || (r.Method != http.MethodGet && r.Method != http.MethodPost) {
		s.notImplemented(w, r)
		return
	}
	credentials, err := s.store.ActiveCloudCredentials()
	if err != nil {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "runtime": "go", "detail": "请先登录拓竹账号"})
		return
	}
	serial := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("serial")))
	if serial == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "打印机序列号不能为空"})
		return
	}
	if !s.activeCloudAccountHasPrinter(serial) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "当前云账号中不存在该打印机"})
		return
	}
	if reason := s.cloudTaskPrintBlockReason(serial); reason != "" {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": reason})
		return
	}
	history, err := s.cloudClient.FetchTasks(r.Context(), credentials.AccessToken, serial, "", 100)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	var task cloud.TaskInfo
	for _, item := range history.Tasks {
		if strings.TrimSpace(fmt.Sprint(item["task_id"])) == strings.TrimSpace(parts[0]) && strings.EqualFold(strings.TrimSpace(fmt.Sprint(item["serial"])), serial) {
			task = item
			break
		}
	}
	if task == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "当前云账号中没有找到该历史任务"})
		return
	}
	task, err = cloud.ResolveReprintTaskContext(task, history.Tasks)
	if err != nil {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	preview, err := cloud.ReprintTaskPreview(task, serial)
	if err != nil {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	statusGuard, guardErr := s.cloudReprintPrinterStatus(r.Context(), credentials, serial)
	if guardErr != nil {
		s.writePrinterLookupError(w, guardErr)
		return
	}
	statusPayload := map[string]any{}
	if payload, ok := statusGuard["payload"].(map[string]any); ok {
		statusPayload = payload
	}
	filamentValidation := cloud.ValidateReprintMaterials(task, statusPayload)
	preview["filament_validation"] = filamentValidation
	preview["target_status"] = publicCloudReprintStatus(statusGuard)
	for key, value := range cloud.ReprintFilamentOptions(statusPayload) {
		preview[key] = value
	}
	if r.Method == http.MethodGet {
		if !boolFromAny(statusGuard["printable"]) {
			s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": valueOrFallback(statusGuard["reason"], "当前打印机状态不允许云历史重打")})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "preview": preview})
		return
	}
	if !boolFromAny(statusGuard["printable"]) {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": valueOrFallback(statusGuard["reason"], "当前打印机状态不允许云历史重打")})
		return
	}
	options := map[string]any{}
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&options); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "重打参数不是有效 JSON"})
			return
		}
	}
	selectedTask, printOptions, filamentValidation, err := cloud.PrepareReprintSelection(task, options, statusPayload)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	if filamentValidation["blocking"] == true {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": filamentValidation["summary"]})
		return
	}
	result, err := s.cloudClient.ReprintTask(r.Context(), credentials.AccessToken, selectedTask, serial, printOptions)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "runtime": "go", "status": "submitted", "message": "云端历史重打任务已提交", "target_status": publicCloudReprintStatus(statusGuard), "cloud_response": result,
	})
}

func (s *Server) handleCloudTaskMakerWorld3MF(w http.ResponseWriter, r *http.Request, taskID string) {
	credentials, err := s.store.ActiveCloudCredentials()
	if err != nil {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "runtime": "go", "detail": "请先登录拓竹账号"})
		return
	}
	serial := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("serial")))
	if serial == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "打印机序列号不能为空"})
		return
	}
	if !s.activeCloudAccountHasPrinter(serial) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "当前云账号中不存在该打印机"})
		return
	}
	history, err := s.cloudClient.FetchTasks(r.Context(), credentials.AccessToken, serial, "", 100)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	var task cloud.TaskInfo
	for _, item := range history.Tasks {
		if strings.TrimSpace(fmt.Sprint(item["task_id"])) == strings.TrimSpace(taskID) && strings.EqualFold(strings.TrimSpace(fmt.Sprint(item["serial"])), serial) {
			task = item
			break
		}
	}
	if task == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "当前云账号中没有找到该历史任务"})
		return
	}
	if !boolFromAny(task["makerworld_export_available"]) {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": "该云历史任务没有 MakerWorld 工程文件"})
		return
	}
	data, err := s.cloudClient.DownloadMakerWorld3MF(r.Context(), credentials.AccessToken, task)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	filename := safe3MFDownloadFilename(fmt.Sprintf("%s.mw.3mf", valueOrFallback(task["name"], valueOrFallback(task["task_id"], "makerworld"))))
	w.Header().Set("Content-Type", "application/vnd.ms-package.3dmanufacturing-3dmodel+xml")
	w.Header().Set("Content-Disposition", attachmentHeader(filename))
	w.Header().Set("X-Bambu-Deck-Runtime", "go")
	setSecurityHeaders(w)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) cloudReprintPrinterStatus(ctx context.Context, credentials farmstorage.CloudCredentials, serial string) (map[string]any, error) {
	record, err := s.store.PrinterForCommand(serial)
	if err != nil {
		return nil, err
	}
	if reason := farmstorage.PrintBlockReason(record.Model); reason != "" {
		return map[string]any{"printable": false, "reason": reason}, nil
	}
	session := s.cloudMQTTSession(credentials.UID, credentials.Username, credentials.AccessToken)
	result := s.commander.FetchStatus(ctx, session, serial)
	if !result.OK || result.Payload == nil {
		_ = s.store.MarkPrinterOffline(record.Serial, valueOrFallback(result.Error, "云 MQTT 未返回有效状态"), "cloud-reprint-offline", result.Host == "")
		return map[string]any{
			"ok": false, "printable": false, "reason": "未收到打印机实时状态：" + valueOrFallback(result.Error, "云 MQTT 未返回有效状态"),
			"source": valueOrFallback(result.Source, "cloud"), "payload": map[string]any{},
		}, nil
	}
	_ = s.store.UpdatePrinterStatus(record.Serial, result.Payload, valueOrFallback(result.Host, record.Host), "cloud-reprint", nil)
	refreshed, err := s.store.PrinterForCommand(serial)
	if err != nil {
		return nil, err
	}
	view := commandPrinterView(refreshed)
	reason := ""
	if !refreshed.Online {
		reason = "打印机离线"
	} else if busy := batchPrinterBusyReason(view); busy != "" {
		reason = "打印机" + busy
	} else {
		status := objectOrEmpty(objectOrEmpty(view["job"])["status"])
		state := strings.ToLower(strings.TrimSpace(stringValue(status["state"])))
		if !map[string]bool{"idle": true, "finish": true, "finished": true, "failed": true, "error": true, "offline": true}[state] {
			reason = "打印机状态未确认可打印：" + valueOrFallback(status["label"], valueOrFallback(state, "未知"))
		}
	}
	job := objectOrEmpty(view["job"])
	return map[string]any{
		"ok": true, "printable": reason == "", "reason": reason, "source": valueOrFallback(result.Source, "cloud"),
		"payload": result.Payload, "status": objectOrEmpty(job["status"]), "print_status": refreshed.PrintStatus, "job_active": boolFromAny(job["active"]),
	}, nil
}

func publicCloudReprintStatus(status map[string]any) map[string]any {
	return map[string]any{
		"ok": boolFromAny(status["ok"]), "printable": boolFromAny(status["printable"]),
		"reason": valueOrFallback(status["reason"], ""), "source": valueOrFallback(status["source"], ""),
		"status": objectOrEmpty(status["status"]), "print_status": valueOrFallback(status["print_status"], ""), "job_active": boolFromAny(status["job_active"]),
	}
}

func (s *Server) cachedCloudCameraCredentials(
	ctx context.Context,
	credentials farmstorage.CloudCredentials,
	serial string,
	force bool,
) (map[string]any, error) {
	key := fmt.Sprintf("%d:%s", credentials.UID, strings.ToUpper(strings.TrimSpace(serial)))
	return s.cloudCameraCredentials.Get(ctx, key, force, func() (map[string]any, error) {
		return s.cloudClient.FetchCameraCredentialsRaw(ctx, credentials.AccessToken, serial)
	})
}

func (s *Server) handleCloudPrinterAction(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/cloud/printers/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) < 2 || len(parts) > 3 || strings.TrimSpace(parts[0]) == "" {
		s.notImplemented(w, r)
		return
	}
	serial := strings.ToUpper(strings.TrimSpace(parts[0]))
	action := strings.Join(parts[1:], "/")
	credentials, err := s.store.ActiveCloudCredentials()
	if err != nil {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "runtime": "go", "detail": "请先登录拓竹账号"})
		return
	}
	if action == "binding" && r.Method == http.MethodDelete {
		removed, err := s.store.UnbindPrinterFromCloudAccount(credentials.UID, serial)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		if !removed {
			s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "该打印机未绑定到当前云账号"})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "serial": serial, "message": "已从当前账号移除；本地设备记录和历史数据已保留"})
		return
	}
	if !s.activeCloudAccountHasPrinter(serial) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "当前云账号中不存在该打印机"})
		return
	}
	switch action {
	case "firmware":
		if r.Method != http.MethodGet {
			s.notImplemented(w, r)
			return
		}
		firmware, err := s.cloudClient.FetchFirmware(r.Context(), credentials.AccessToken, serial)
		if err != nil {
			s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "firmware": firmware})
	case "device-info":
		if r.Method != http.MethodGet {
			s.notImplemented(w, r)
			return
		}
		deviceInfo, err := s.cloudClient.FetchDeviceInfo(r.Context(), credentials.AccessToken, serial)
		if err != nil {
			s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "device_info": deviceInfo})
	case "camera-credentials":
		if r.Method != http.MethodGet {
			s.notImplemented(w, r)
			return
		}
		raw, err := s.cachedCloudCameraCredentials(r.Context(), credentials, serial, false)
		if err != nil {
			s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "runtime": "go", "detail": "云摄像头凭据暂时不可用：" + err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "camera": cloud.CameraCredentialsSummary(raw)})
	case "camera-stream-status":
		if r.Method != http.MethodGet {
			s.notImplemented(w, r)
			return
		}
		raw, err := s.cachedCloudCameraCredentials(r.Context(), credentials, serial, false)
		if err != nil {
			s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "runtime": "go", "detail": "云摄像头凭据暂时不可用：" + err.Error()})
			return
		}
		camera := cloud.CameraCredentialsSummary(raw)
		command := cloudcamera.ResolveBridgeCommand(s.cfg.AppRoot, s.cfg.CloudCameraBridgeCommand)
		provider := "native"
		if strings.TrimSpace(s.cfg.CloudCameraBridgeCommand) != "" {
			provider = "configured"
		}
		bridgeOK := len(command) > 0
		cloudOK := boolFromAny(camera["available"])
		authOK := boolFromAny(camera["has_authkey"]) && boolFromAny(camera["has_password"])
		playable := cloudOK && authOK && bridgeOK
		reason := ""
		if !cloudOK {
			reason = "拓竹云未返回视频入口"
		} else if !authOK {
			reason = "云摄像头认证字段不完整"
		} else if !bridgeOK {
			reason = "云摄像头原生 bridge 未配置"
		}
		stages := []map[string]any{
			{"key": "cloud", "label": "拓竹云返回视频入口", "ok": cloudOK},
			{"key": "auth", "label": "认证字段可用", "ok": authOK},
			{"key": "bridge", "label": "原生云摄像头 bridge 可用", "ok": bridgeOK},
		}
		stream := map[string]any{
			"playable": playable, "bridge_configured": bridgeOK, "bridge_name": strings.Join(command, " "),
			"bridge_source": firstString(command), "library_source": "", "provider": provider, "reason": reason, "stages": stages,
			"worker": s.cloudCameraManager.Status(serial), "url": "", "frame_url": "",
		}
		if playable {
			stream["url"] = fmt.Sprintf("/api/cloud/printers/%s/camera-stream.mjpeg", serial)
			stream["frame_url"] = fmt.Sprintf("/api/cloud/printers/%s/camera-frame.jpg", serial)
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "camera": camera, "stream": stream})
	case "camera-frame.jpg":
		if r.Method != http.MethodGet {
			s.notImplemented(w, r)
			return
		}
		cameraStarted := time.Now()
		raw, err := s.cachedCloudCameraCredentials(r.Context(), credentials, serial, false)
		if err != nil {
			s.recordPrinterDebug(serial, "camera.cloud.credentials", err, time.Since(cameraStarted), "frame")
			s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "runtime": "go", "detail": "云摄像头凭据暂时不可用：" + err.Error()})
			return
		}
		worker, err := s.cloudCameraManager.GetOrStart(serial, raw, 0)
		s.recordPrinterDebug(serial, "camera.cloud.worker", err, time.Since(cameraStarted), "frame")
		if err != nil {
			s.writeCloudCameraError(w, err)
			return
		}
		frame, _, status := worker.WaitNext(r.Context(), 0, s.cfg.CloudCameraFirstFrameTimeout)
		if len(frame) == 0 && status.Error != "" {
			s.recordPrinterDebug(serial, "camera.cloud.frame", fmt.Errorf("%s", status.Error), time.Since(cameraStarted), status.State)
		}
		if len(frame) == 0 {
			detail := status.Error
			if detail == "" {
				detail = "云摄像头正在连接并缓冲首帧"
			}
			s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "runtime": "go", "detail": detail})
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		w.Header().Set("X-Cloud-Camera-State", status.State)
		_, _ = w.Write(frame)
	case "camera-stream.mjpeg":
		if r.Method != http.MethodGet {
			s.notImplemented(w, r)
			return
		}
		cameraStarted := time.Now()
		raw, err := s.cachedCloudCameraCredentials(r.Context(), credentials, serial, false)
		if err != nil {
			s.recordPrinterDebug(serial, "camera.cloud.credentials", err, time.Since(cameraStarted), "stream")
			s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "runtime": "go", "detail": "云摄像头凭据暂时不可用：" + err.Error()})
			return
		}
		worker, err := s.cloudCameraManager.GetOrStart(serial, raw, 1)
		s.recordPrinterDebug(serial, "camera.cloud.worker", err, time.Since(cameraStarted), "stream")
		if err != nil {
			s.writeCloudCameraError(w, err)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": "当前 HTTP 服务不支持流式响应"})
			return
		}
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		w.Header().Set("Cache-Control", "no-store")
		worker.Subscribe()
		defer worker.Unsubscribe()
		var version uint64
		for {
			frame, nextVersion, status := worker.WaitNext(r.Context(), version, 15*time.Second)
			if len(frame) > 0 && nextVersion > version {
				version = nextVersion
				_, _ = fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(frame))
				_, _ = w.Write(frame)
				_, _ = w.Write([]byte("\r\n"))
				flusher.Flush()
				continue
			}
			if r.Context().Err() != nil || status.State == "failed" || status.State == "stopped" {
				return
			}
		}
	case "camera-stream/restart":
		if r.Method != http.MethodPost {
			s.notImplemented(w, r)
			return
		}
		raw, err := s.cachedCloudCameraCredentials(r.Context(), credentials, serial, true)
		if err != nil {
			s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "runtime": "go", "detail": "云摄像头凭据暂时不可用：" + err.Error()})
			return
		}
		worker, err := s.cloudCameraManager.Restart(serial, raw)
		if err != nil {
			s.writeCloudCameraError(w, err)
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "worker": worker.Status()})
	case "name":
		if r.Method != http.MethodPatch {
			s.notImplemented(w, r)
			return
		}
		var payload struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || strings.TrimSpace(payload.Name) == "" {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "打印机名称不能为空"})
			return
		}
		if err := s.cloudClient.UpdateDeviceName(r.Context(), credentials.AccessToken, serial, payload.Name); err != nil {
			s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		if err := s.store.UpdatePrinterName(serial, payload.Name); err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		_, _ = s.refreshCloudPrinterCache(r.Context(), farmstorage.CloudSession{UID: credentials.UID, Username: credentials.Username, AccessToken: credentials.AccessToken})
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "printer": map[string]any{"serial": serial, "name": strings.TrimSpace(payload.Name)}})
	default:
		s.notImplemented(w, r)
	}
}

func (s *Server) handleCloudNotifications(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	credentials, err := s.store.ActiveCloudCredentials()
	if err != nil {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "runtime": "go", "detail": "请先登录拓竹账号"})
		return
	}
	unread := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("unread")), "true") || r.URL.Query().Get("unread") == "1"
	notifications, err := s.cloudClient.FetchNotifications(r.Context(), credentials.AccessToken, r.URL.Query().Get("action"), unread)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "notifications": notifications})
}

func (s *Server) handleCloudSlicerSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	credentials, err := s.store.ActiveCloudCredentials()
	if err != nil {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "runtime": "go", "detail": "请先登录拓竹账号"})
		return
	}
	settings, err := s.cloudClient.FetchSlicerSettings(
		r.Context(), credentials.AccessToken, r.URL.Query().Get("version"), r.URL.Query().Get("setting_id"),
	)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "settings": settings})
}

func (s *Server) handleCloudSlicerResources(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	credentials, err := s.store.ActiveCloudCredentials()
	if err != nil {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "runtime": "go", "detail": "请先登录拓竹账号"})
		return
	}
	resources, err := s.cloudClient.FetchSlicerResources(
		r.Context(), credentials.AccessToken, r.URL.Query().Get("type"), r.URL.Query().Get("version"),
	)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "resources": resources})
}

func (s *Server) activeCloudAccountHasPrinter(serial string) bool {
	payload, err := s.store.CloudPrintersPayload()
	if err != nil {
		return false
	}
	items, _ := payload["printers"].([]any)
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		itemSerial, _ := item["serial"].(string)
		if ok && strings.EqualFold(strings.TrimSpace(itemSerial), serial) {
			return true
		}
	}
	return false
}

func (s *Server) handleCloudSendCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	_ = r.ParseMultipartForm(1 << 20)
	if err := s.cloudClient.SendCode(r.Context(), r.FormValue("account")); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "message": "验证码已请求"})
}

func (s *Server) handleCloudLoginCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	_ = r.ParseMultipartForm(1 << 20)
	result, err := s.cloudClient.LoginWithCode(r.Context(), r.FormValue("account"), r.FormValue("code"))
	s.finishCloudLogin(w, r, result, err)
}

func (s *Server) handleCloudLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	_ = r.ParseMultipartForm(1 << 20)
	result, err := s.cloudClient.LoginWithPassword(r.Context(), r.FormValue("account"), r.FormValue("password"))
	s.finishCloudLogin(w, r, result, err)
}

func (s *Server) finishCloudLogin(w http.ResponseWriter, r *http.Request, result cloud.LoginResult, err error) {
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	payload := map[string]any{
		"ok": result.Session != nil, "runtime": "go", "session": nil,
		"requires_code": result.RequiresCode, "requires_captcha": result.RequiresCaptcha,
		"message": result.Message, "captcha_id": result.CaptchaID,
	}
	if result.Session != nil {
		session := farmstorage.CloudSession{
			UID: result.Session.UID, Username: result.Session.Username, AccessToken: result.Session.AccessToken,
			RefreshToken: result.Session.RefreshToken, ExpiresIn: result.Session.ExpiresIn, SavedAt: result.Session.SavedAt,
		}
		if err := s.store.SaveCloudSession(session); err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		payload["session"] = publicCloudSession(session)
		_, _ = s.refreshCloudPrinterCache(r.Context(), session)
	}
	accounts, accountErr := s.store.CloudAccountsPayload()
	if accountErr == nil {
		payload["accounts"] = accounts["accounts"]
		payload["cloud_accounts"] = accounts["cloud_accounts"]
		payload["cloud_printer_cache"] = accounts["cloud_printer_cache"]
	}
	s.writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleCloudImportSelectedPrinters(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	var request struct {
		Serials []string `json:"serials"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	selected := map[string]bool{}
	for _, serial := range request.Serials {
		if clean := strings.ToUpper(strings.TrimSpace(serial)); clean != "" {
			selected[clean] = true
		}
	}
	if len(selected) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请选择至少一台打印机"})
		return
	}
	s.importCloudPrinters(w, r, selected)
}

func (s *Server) handleCloudImportPrinters(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	s.importCloudPrinters(w, r, nil)
}

func (s *Server) importCloudPrinters(w http.ResponseWriter, r *http.Request, selected map[string]bool) {
	credentials, err := s.store.ActiveCloudCredentials()
	if err != nil {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "runtime": "go", "detail": "请先登录拓竹账号"})
		return
	}
	printers, err := s.cloudClient.FetchPrinters(r.Context(), credentials.AccessToken)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	imported := make([]map[string]any, 0, len(selected))
	serials := make([]string, 0, len(selected))
	for _, printer := range printers {
		if selected != nil && !selected[printer.Serial] {
			continue
		}
		if err := s.store.UpsertCloudPrinter(storageCloudPrinter(printer)); err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		imported = append(imported, publicCloudPrinter(printer))
		serials = append(serials, printer.Serial)
	}
	if err := s.store.BindPrintersToCloudAccount(credentials.UID, serials); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "runtime": "go", "reload": true, "count": len(imported), "printers": imported,
	})
}

func (s *Server) handleManualPrinter(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	_ = r.ParseMultipartForm(1 << 20)
	serial := strings.ToUpper(strings.TrimSpace(r.FormValue("serial")))
	printer := farmstorage.CommandPrinter{
		Serial: serial, Name: strings.TrimSpace(r.FormValue("name")), Model: strings.TrimSpace(r.FormValue("model")),
		MachineGroup: strings.TrimSpace(r.FormValue("machine_group")), Host: strings.TrimSpace(r.FormValue("host")),
		AccessCode: strings.TrimSpace(r.FormValue("access_code")),
	}
	if err := s.store.AddManualPrinter(printer); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	if credentials, err := s.store.ActiveCloudCredentials(); err == nil {
		if err := s.store.BindPrintersToCloudAccount(credentials.UID, []string{serial}); err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "printer": map[string]any{
		"serial": serial, "name": firstNonEmpty(printer.Name, serial), "model": firstNonEmpty(printer.Model, "P1S"),
		"machine_group": firstNonEmpty(printer.MachineGroup, "未分组"), "host": printer.Host,
		"online": false, "print_status": "", "nozzle_diameter": nil, "nozzle_type": "",
		"has_access_code": printer.AccessCode != "", "local_mqtt_enabled": false,
	}})
}

func (s *Server) refreshCloudPrinterCache(ctx context.Context, session farmstorage.CloudSession) ([]map[string]any, error) {
	printers, err := s.cloudClient.FetchPrinters(ctx, session.AccessToken)
	if err != nil {
		_ = s.store.MarkCloudPrinterCacheError(session.UID, err.Error())
		return nil, err
	}
	public := make([]map[string]any, 0, len(printers))
	for _, printer := range printers {
		public = append(public, publicCloudPrinter(printer))
	}
	return public, s.store.SaveCloudPrinterCache(session.UID, public, "")
}

func storageCloudPrinter(printer cloud.Printer) farmstorage.CloudPrinter {
	return farmstorage.CloudPrinter{
		Serial: printer.Serial, Name: printer.Name, CloudName: printer.CloudName,
		CloudNameSource: printer.CloudNameSource, Model: printer.Model, AccessCode: printer.AccessCode,
		Online: printer.Online, PrintStatus: printer.PrintStatus, NozzleDiameter: printer.NozzleDiameter,
		NozzleType: printer.NozzleType, CloudBind: printer.CloudBind,
	}
}

func publicCloudPrinter(printer cloud.Printer) map[string]any {
	return map[string]any{
		"serial": printer.Serial, "name": printer.Name, "cloud_name": printer.CloudName,
		"cloud_name_source": printer.CloudNameSource, "model": printer.Model, "machine_group": "未分组",
		"host": "", "online": printer.Online, "print_status": printer.PrintStatus,
		"nozzle_diameter": printer.NozzleDiameter, "nozzle_type": printer.NozzleType,
		"has_access_code": strings.TrimSpace(printer.AccessCode) != "", "local_mqtt_enabled": false,
	}
}

func publicCloudSession(session farmstorage.CloudSession) map[string]any {
	return map[string]any{
		"uid": session.UID, "username": session.Username,
		"has_access_token": strings.TrimSpace(session.AccessToken) != "", "saved_at": session.SavedAt,
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if clean := strings.TrimSpace(value); clean != "" {
			return clean
		}
	}
	return ""
}

func firstString(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func (s *Server) writeCloudCameraError(w http.ResponseWriter, err error) {
	status := http.StatusServiceUnavailable
	if errors.Is(err, cloudcamera.ErrCapacity) {
		status = http.StatusTooManyRequests
	}
	s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
}

func (s *Server) handleCloudCameraCleanup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	cleaned := s.cloudCameraManager.Cleanup(true)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "cleaned": cleaned, "workers": s.cloudCameraManager.Status("")})
}
