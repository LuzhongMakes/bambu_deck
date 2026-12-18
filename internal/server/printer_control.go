package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bambu-deck-go/internal/cloud"
	"bambu-deck-go/internal/printers"
)

func (s *Server) handlePrinterStatusAction(w http.ResponseWriter, r *http.Request, serial string, action string) {
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	var result printers.Result
	switch action {
	case "local-status":
		if strings.TrimSpace(printer.Host) == "" {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "缺少打印机 IP，请先运行云状态/IP 探测或手动填写 IP"})
			return
		}
		result = s.fetchAndPersistLocalStatus(r.Context(), printer, "local", true)
	case "cloud-status":
		result, err = s.fetchAndPersistCloudStatus(r.Context(), printer, "cloud")
		if err != nil {
			s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "runtime": "go", "detail": "请先登录拓竹账号"})
			return
		}
	case "refresh":
		result = s.refreshPrinterStatus(r.Context(), printer)
	}
	s.writeJSON(w, http.StatusOK, printerResultPayload(result))
}

func (s *Server) handlePrinterControlCommand(w http.ResponseWriter, r *http.Request, serial string, command string) {
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	payload, err := printers.ControlPayload(command)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	var result printers.Result
	session, sessionErr := s.controlMQTTSession(printer)
	if sessionErr != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": sessionErr.Error()})
		return
	}
	if printers.FastControlCommand(command) {
		result = s.commander.PublishFast(r.Context(), session, printer.Serial, payload)
	} else {
		result = s.commander.Publish(r.Context(), session, printer.Serial, payload)
	}
	s.recordPrinterDebug(printer.Serial, "mqtt.command."+command, errorFromResult(result), 0, "source="+session.Source)
	_ = s.store.AddEvent(printer.Serial, "command", fmt.Sprintf("%s: %s", command, resultStatusText(result)), map[string]any{"payload": payload, "result": printerResultPayload(result)})
	response := printerResultPayload(result)
	response["command"] = command
	s.writeJSON(w, http.StatusOK, response)
}

func (s *Server) handlePrinterAxisControl(w http.ResponseWriter, r *http.Request, serial string) {
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	if err := validateAxisControlPrinter(printer); err != nil {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	var request struct {
		Axis     string `json:"axis"`
		Distance *int   `json:"distance"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	axis := strings.ToUpper(strings.TrimSpace(request.Axis))
	action := "move"
	distance := any(nil)
	var payload map[string]any
	if axis == "HOME" {
		action = "home"
		payload = printers.HomePayload()
	} else {
		if request.Distance == nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "缺少移动距离"})
			return
		}
		distance = *request.Distance
		payload, err = printers.AxisMovePayload(axis, *request.Distance)
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
	}
	session, err := s.controlMQTTSession(printer)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	result := s.commander.PublishFast(r.Context(), session, printer.Serial, payload)
	message := fmt.Sprintf("%s: %s", axis, resultStatusText(result))
	_ = s.store.AddEvent(printer.Serial, "axis-control", message, map[string]any{"axis": axis, "distance": distance, "result": printerResultPayload(result)})
	response := printerResultPayload(result)
	response["command"] = "axis-control"
	response["action"] = action
	response["axis"] = axis
	response["distance"] = distance
	s.writeJSON(w, http.StatusOK, response)
}

func (s *Server) handlePrinterFan(w http.ResponseWriter, r *http.Request, serial string) {
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		_ = r.ParseForm()
	}
	fan := strings.TrimSpace(r.FormValue("fan"))
	percent, err := strconv.Atoi(strings.TrimSpace(r.FormValue("percent")))
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "风扇速度必须是 0-100 的整数"})
		return
	}
	payload, err := printers.FanPayload(fan, percent)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	session, err := s.controlMQTTSession(printer)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	result := s.commander.PublishFast(r.Context(), session, printer.Serial, payload)
	_ = s.store.AddEvent(printer.Serial, "fan", fmt.Sprintf("fan %s %d%%: %s", fan, percent, resultStatusText(result)), map[string]any{"fan": fan, "percent": percent, "payload": payload, "result": printerResultPayload(result)})
	response := printerResultPayload(result)
	response["command"] = "fan"
	response["fan"] = fan
	response["percent"] = percent
	response["payload"] = payload
	s.writeJSON(w, http.StatusOK, response)
}

func validateAxisControlPrinter(printer printers.Printer) error {
	model := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(printer.Model), " ", ""), "-", ""))
	if model != "P1S" && model != "C12" && model != "BAMBULABP1S" && model != "BBLP1S" {
		return fmt.Errorf("当前轴控制面板仅支持 P1S")
	}
	if !printer.Online {
		return fmt.Errorf("打印机离线，不能移动轴")
	}
	printData := objectOrEmpty(printer.LastStatusPayload["print"])
	status := strings.ToLower(strings.TrimSpace(firstNonEmptyString(printData["gcode_state"], printer.PrintStatus)))
	if status == "running" || status == "run" || status == "printing" || status == "prepare" || status == "pause" || status == "paused" || strings.Contains(status, "打印中") || strings.Contains(status, "暂停") {
		return fmt.Errorf("打印任务仍处于活跃状态，不能移动轴")
	}
	return nil
}

func (s *Server) controlMQTTSession(printer printers.Printer) (printers.MQTTSession, error) {
	if printer.LocalMQTTEnabled && strings.TrimSpace(printer.Host) != "" && strings.TrimSpace(printer.AccessCode) != "" {
		return printers.LocalMQTTSession(printer), nil
	}
	credentials, err := s.store.ActiveCloudCredentials()
	if err != nil {
		return printers.MQTTSession{}, fmt.Errorf("本地 MQTT 不可用且未登录拓竹云账号")
	}
	return s.cloudMQTTSession(credentials.UID, credentials.Username, credentials.AccessToken), nil
}

func (s *Server) handlePrinterSpeed(w http.ResponseWriter, r *http.Request, serial string, rawLevel string) {
	level, err := strconv.Atoi(rawLevel)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "速度档位必须是 1-4"})
		return
	}
	payload, err := printers.SpeedPayload(level)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	result := s.commander.Publish(r.Context(), printers.LocalMQTTSession(printer), printer.Serial, payload)
	_ = s.store.AddEvent(printer.Serial, "command", fmt.Sprintf("speed %d: %s", level, resultStatusText(result)), map[string]any{"payload": payload, "result": printerResultPayload(result)})
	response := printerResultPayload(result)
	response["command"] = "speed"
	response["level"] = level
	s.writeJSON(w, http.StatusOK, response)
}

func (s *Server) handlePrinterTemperature(w http.ResponseWriter, r *http.Request, serial string) {
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		_ = r.ParseForm()
	}
	nozzle, hasNozzle, err := parseTemperature(r.FormValue("nozzle_temp"), "喷嘴温度", 285)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	bed, hasBed, err := parseTemperature(r.FormValue("bed_temp"), "热床温度", 90)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	if !hasNozzle && !hasBed {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请至少填写喷嘴温度或热床温度"})
		return
	}
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	payloads := []map[string]any{}
	lines := []string{}
	if hasNozzle {
		payload, _ := printers.TemperaturePayload("nozzle", nozzle)
		payloads = append(payloads, payload)
		lines = append(lines, fmt.Sprintf("M104 S%d", nozzle))
	}
	if hasBed {
		payload, _ := printers.TemperaturePayload("bed", bed)
		payloads = append(payloads, payload)
		lines = append(lines, fmt.Sprintf("M140 S%d", bed))
	}
	cloudResults := []map[string]any{}
	localResults := []map[string]any{}
	verified := map[string]any{"ok": false, "error": "缺少云端登录 session，无法优先使用云 MQTT"}
	credentials, cloudErr := s.store.ActiveCloudCredentials()
	if cloudErr == nil {
		cloudSession := s.cloudMQTTSession(credentials.UID, credentials.Username, credentials.AccessToken)
		cloudResults = s.publishTemperaturePayloads(r.Context(), cloudSession, printer.Serial, lines, payloads)
		s.controlSettle()
		verified = s.verifyTemperatureTargets(r.Context(), printer, nozzle, hasNozzle, bed, hasBed)
		if boolFromAny(verified["ok"]) {
			verified["command_source"] = "cloud-fast"
		}
	}
	if !boolFromAny(verified["ok"]) {
		localResults = s.publishTemperaturePayloads(r.Context(), printers.LocalMQTTSession(printer), printer.Serial, lines, payloads)
		s.controlSettle()
		verified = s.verifyTemperatureTargets(r.Context(), printer, nozzle, hasNozzle, bed, hasBed)
		if boolFromAny(verified["ok"]) {
			verified["command_source"] = "local-fast"
		}
	}
	ok := boolFromAny(verified["ok"])
	errorText := ""
	if !ok {
		errorText = valueOrFallback(verified["error"], "温度命令已发布，但目标温度未确认变化")
	}
	response := map[string]any{
		"ok": ok, "runtime": "go", "command": "temperature", "source": valueOrFallback(verified["command_source"], "local-fast"),
		"nozzle_temp": optionalTemperatureValue(nozzle, hasNozzle), "bed_temp": optionalTemperatureValue(bed, hasBed),
		"gcode": lines, "results": localResults, "cloud_results": cloudResults, "verified": verified, "error": errorText,
	}
	_ = s.store.AddEvent(printer.Serial, "temperature", fmt.Sprintf("temperature: %s", map[bool]string{true: "ok", false: errorText}[ok]), response)
	s.writeJSON(w, http.StatusOK, response)
}

func (s *Server) publishTemperaturePayloads(ctx context.Context, session printers.MQTTSession, serial string, lines []string, payloads []map[string]any) []map[string]any {
	results := []map[string]any{}
	for index, payload := range payloads {
		result := s.commander.PublishFast(ctx, session, serial, payload)
		results = append(results, map[string]any{"line": lines[index], "payload": payload, "result": printerResultPayload(result), "ok": result.OK})
		if !result.OK {
			break
		}
	}
	return results
}

func (s *Server) verifyTemperatureTargets(ctx context.Context, printer printers.Printer, nozzle int, hasNozzle bool, bed int, hasBed bool) map[string]any {
	checks := []map[string]any{}
	if printer.Host != "" && printer.AccessCode != "" {
		result := s.commander.FetchStatus(ctx, printers.LocalMQTTSession(printer), printer.Serial)
		check := temperatureCheck(result, nozzle, hasNozzle, bed, hasBed)
		checks = append(checks, check)
		if result.OK && result.Payload != nil {
			local := true
			_ = s.store.UpdatePrinterStatus(printer.Serial, result.Payload, valueOrFallback(result.Host, printer.Host), "temperature-local", &local)
		}
		if boolFromAny(check["ok"]) {
			return temperatureCheckWithHistory(check, checks)
		}
	}
	if credentials, err := s.store.ActiveCloudCredentials(); err == nil {
		result := s.commander.FetchStatus(ctx, s.cloudMQTTSession(credentials.UID, credentials.Username, credentials.AccessToken), printer.Serial)
		check := temperatureCheck(result, nozzle, hasNozzle, bed, hasBed)
		checks = append(checks, check)
		if result.OK && result.Payload != nil {
			_ = s.store.UpdatePrinterStatus(printer.Serial, result.Payload, valueOrFallback(result.Host, printer.Host), "temperature-cloud", nil)
		}
		if boolFromAny(check["ok"]) {
			return temperatureCheckWithHistory(check, checks)
		}
	}
	return map[string]any{"ok": false, "expected": map[string]any{"nozzle": optionalTemperatureValue(nozzle, hasNozzle), "bed": optionalTemperatureValue(bed, hasBed)}, "checks": checks, "error": "目标温度未确认变化"}
}

func temperatureCheckWithHistory(check map[string]any, checks []map[string]any) map[string]any {
	result := map[string]any{}
	for key, value := range check {
		result[key] = value
	}
	result["checks"] = checks
	return result
}

func temperatureCheck(result printers.Result, nozzle int, hasNozzle bool, bed int, hasBed bool) map[string]any {
	printData := objectOrEmpty(result.Payload["print"])
	actualNozzle, nozzleOK := roundedInt(printData["nozzle_target_temper"])
	actualBed, bedOK := roundedInt(printData["bed_target_temper"])
	ok := result.OK
	if hasNozzle {
		ok = ok && nozzleOK && actualNozzle == nozzle
	}
	if hasBed {
		ok = ok && bedOK && actualBed == bed
	}
	return map[string]any{"ok": ok, "source": result.Source, "actual": map[string]any{"nozzle": optionalTemperatureValue(actualNozzle, nozzleOK), "bed": optionalTemperatureValue(actualBed, bedOK)}, "expected": map[string]any{"nozzle": optionalTemperatureValue(nozzle, hasNozzle), "bed": optionalTemperatureValue(bed, hasBed)}, "error": map[bool]string{true: "", false: valueOrFallback(result.Error, "目标温度未变化")}[ok]}
}

const (
	localMQTTColdRetryCooldown = 10 * time.Second
	localMQTTFastRetryCooldown = 3 * time.Second
)

func (s *Server) refreshPrinterStatus(ctx context.Context, printer printers.Printer) printers.Result {
	return s.refreshPrinterStatusWithPolicy(ctx, printer, false)
}

func (s *Server) refreshPrinterStatusForDashboard(ctx context.Context, printer printers.Printer) printers.Result {
	return s.refreshPrinterStatusWithPolicy(ctx, printer, true)
}

func (s *Server) refreshPrinterStatusWithPolicy(ctx context.Context, printer printers.Printer, dashboard bool) printers.Result {
	_, cloudAvailable := s.cloudSession()
	localConfigured := printer.Host != "" && printer.AccessCode != ""
	forceLocal := printer.LocalMQTTEnabled || !cloudAvailable
	if localConfigured && s.beginLocalMQTTAttempt(printer.Serial, forceLocal) {
		result := s.fetchAndPersistLocalStatus(ctx, printer, "page-local", false)
		if result.OK {
			return result
		}
	}
	if dashboard && cloudAvailable && !s.claimCloudStatus(printer.Serial, false) {
		if len(printer.LastStatusPayload) > 0 {
			return printers.Result{OK: true, Serial: printer.Serial, Source: "cloud-cache", Payload: printer.LastStatusPayload, Host: printer.Host}
		}
		return printers.Result{Serial: printer.Serial, Source: "cloud-cache", Error: "云 MQTT 冷却中，暂无缓存状态"}
	}
	result, err := s.fetchAndPersistCloudStatus(ctx, printer, "page-cloud")
	if err == nil {
		return result
	}
	errorText := "缺少 IP 或 Access Code"
	_ = s.store.MarkPrinterOffline(printer.Serial, errorText, "page-local-offline", false)
	return printers.Result{Serial: printer.Serial, Source: "local", Error: errorText}
}

func (s *Server) beginLocalMQTTAttempt(serial string, force bool) bool {
	now := time.Now()
	key := strings.ToUpper(strings.TrimSpace(serial))
	s.localRetryMu.Lock()
	defer s.localRetryMu.Unlock()
	if s.localRefreshInFlight[key] {
		return false
	}
	if !force {
		if retryAfter, exists := s.localRetryAfter[key]; exists && now.Before(retryAfter) {
			return false
		}
	}
	if s.localRefreshInFlight == nil {
		s.localRefreshInFlight = map[string]bool{}
	}
	s.localRefreshInFlight[key] = true
	return true
}

func (s *Server) recordLocalMQTTResult(serial string, ok bool) time.Duration {
	key := strings.ToUpper(strings.TrimSpace(serial))
	s.localRetryMu.Lock()
	defer s.localRetryMu.Unlock()
	delete(s.localRefreshInFlight, key)
	if ok {
		if s.localEverConnected == nil {
			s.localEverConnected = map[string]bool{}
		}
		s.localEverConnected[key] = true
		delete(s.localRetryAfter, key)
		return 0
	}
	retryCooldown := localMQTTColdRetryCooldown
	if s.localEverConnected[key] {
		retryCooldown = localMQTTFastRetryCooldown
	}
	if s.localRetryAfter == nil {
		s.localRetryAfter = map[string]time.Time{}
	}
	s.localRetryAfter[key] = time.Now().Add(retryCooldown)
	return retryCooldown
}

func (s *Server) fetchAndPersistLocalStatus(ctx context.Context, printer printers.Printer, source string, markOffline bool) printers.Result {
	started := time.Now()
	result := s.commander.FetchStatus(ctx, printers.LocalMQTTSession(printer), printer.Serial)
	s.recordPrinterDebug(printer.Serial, "mqtt.status.local", errorFromResult(result), time.Since(started), "source="+source)
	if result.OK && result.Payload != nil {
		local := true
		_ = s.store.UpdatePrinterStatus(printer.Serial, result.Payload, valueOrFallback(result.Host, printer.Host), source, &local)
		s.recordLocalMQTTResult(printer.Serial, true)
		if !printer.LocalMQTTEnabled {
			log.Printf("printer local MQTT recovered serial=%s host=%s", printer.Serial, valueOrFallback(result.Host, printer.Host))
		}
	} else {
		errorText := valueOrFallback(result.Error, "本地 MQTT 未返回有效状态")
		retryCooldown := s.recordLocalMQTTResult(printer.Serial, false)
		log.Printf("printer local MQTT failed serial=%s host=%s error=%s; retry_after=%s", printer.Serial, printer.Host, errorText, retryCooldown)
		if markOffline {
			_ = s.store.MarkPrinterOffline(printer.Serial, errorText, source+"-offline", false)
		} else {
			_ = s.store.SetLocalMQTTEnabled(printer.Serial, false)
		}
	}
	return result
}

func (s *Server) fetchAndPersistCloudStatus(ctx context.Context, printer printers.Printer, source string) (printers.Result, error) {
	session, ok := s.cloudSession()
	if !ok {
		return printers.Result{}, sql.ErrNoRows
	}
	started := time.Now()
	result := s.commander.FetchStatus(ctx, session, printer.Serial)
	s.recordPrinterDebug(printer.Serial, "mqtt.status.cloud", errorFromResult(result), time.Since(started), "source="+source)
	if result.OK && result.Payload != nil {
		_ = s.store.UpdatePrinterStatus(printer.Serial, result.Payload, valueOrFallback(result.Host, printer.Host), source, nil)
	} else {
		_ = s.store.MarkPrinterOffline(printer.Serial, valueOrFallback(result.Error, "云 MQTT 未返回有效状态"), source+"-offline", result.Host == "")
	}
	return result, nil
}

func (s *Server) cloudSession() (printers.MQTTSession, bool) {
	credentials, err := s.store.ActiveCloudCredentials()
	if err != nil {
		return printers.MQTTSession{}, false
	}
	return s.cloudMQTTSession(credentials.UID, credentials.Username, credentials.AccessToken), true
}

func (s *Server) cloudMQTTSession(uid int64, username string, accessToken string) printers.MQTTSession {
	if tokenUsername := cloud.UsernameFromJWT(accessToken); tokenUsername != "" {
		username = tokenUsername
	}
	return printers.CloudMQTTSessionWithUsername(s.cfg.BambuCNMQTTURL, username, uid, accessToken)
}

func (s *Server) commandPrinter(serial string) (printers.Printer, error) {
	record, err := s.store.PrinterForCommand(serial)
	if err != nil {
		return printers.Printer{}, err
	}
	return printers.Printer{Serial: record.Serial, Name: record.Name, Model: record.Model, Host: record.Host, AccessCode: record.AccessCode, Online: record.Online, LocalMQTTEnabled: record.LocalMQTTEnabled, NozzleDiameter: record.NozzleDiameter, NozzleType: record.NozzleType, PrintStatus: record.PrintStatus, LastStatusPayload: record.LastStatusPayload}, nil
}

func (s *Server) writePrinterLookupError(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "打印机不存在"})
		return
	}
	s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
}

func printerResultPayload(result printers.Result) map[string]any {
	return map[string]any{"ok": result.OK, "runtime": "go", "serial": result.Serial, "source": result.Source, "payload": result.Payload, "report": result.Report, "host": result.Host, "error": result.Error}
}

func parseTemperature(raw string, label string, maximum int) (int, bool, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, false, nil
	}
	value, err := strconv.Atoi(text)
	if err != nil {
		return 0, false, fmt.Errorf("%s必须是整数", label)
	}
	if value < 0 || value > maximum {
		return 0, false, fmt.Errorf("%s范围必须是 0-%d°C", label, maximum)
	}
	return value, true, nil
}

func roundedInt(value any) (int, bool) {
	parsed, ok := float64FromAny(value)
	return int(math.Round(parsed)), ok
}

func optionalTemperatureValue(value int, exists bool) any {
	if !exists {
		return nil
	}
	return value
}

func resultStatusText(result printers.Result) string {
	if result.OK {
		return "ok"
	}
	return valueOrFallback(result.Error, "failed")
}

func (s *Server) controlSettle() {
	if s.cfg.ControlSettleDelay > 0 {
		time.Sleep(s.cfg.ControlSettleDelay)
	}
}
