package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"bambu-deck-go/internal/printers"
	farmstorage "bambu-deck-go/internal/storage"
	"bambu-deck-go/internal/threemf"
)

func (s *Server) handlePrinterSnapshot(w http.ResponseWriter, r *http.Request, serial string) {
	printer, ok := s.requireCameraPrinter(w, serial)
	if !ok {
		return
	}
	after := 0.0
	if raw := strings.TrimSpace(r.URL.Query().Get("after")); raw != "" {
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || value < 0 {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "after 参数无效"})
			return
		}
		after = value
	}
	timeout := 10 * time.Second
	if after > 0 {
		timeout = 4 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	worker := s.cameraManager.GetOrStart(printer.Serial, printer.Host, printer.AccessCode)
	frame, _, err := worker.WaitAfter(ctx, after)
	if err != nil {
		detail := worker.Status().LastError
		if detail == "" {
			if after > 0 {
				detail = "暂未取得更新后的摄像头画面"
			} else {
				detail = "暂未取得摄像头画面"
			}
		}
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "runtime": "go", "detail": detail})
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(frame)
}

func (s *Server) handlePrinterMJPEG(w http.ResponseWriter, r *http.Request, serial string) {
	printer, ok := s.requireCameraPrinter(w, serial)
	if !ok {
		return
	}
	worker := s.cameraManager.GetOrStart(printer.Serial, printer.Host, printer.AccessCode)
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	w.Header().Set("Cache-Control", "no-store, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	flusher, _ := w.(http.Flusher)
	lastFrameAt := 0.0
	for {
		frame, frameAt, err := worker.WaitAfter(r.Context(), lastFrameAt)
		if err != nil {
			return
		}
		lastFrameAt = frameAt
		if _, err := fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(frame)); err != nil {
			return
		}
		if _, err := w.Write(frame); err != nil {
			return
		}
		if _, err := w.Write([]byte("\r\n")); err != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
}

func (s *Server) handlePrinterModelImage(w http.ResponseWriter, r *http.Request, serial string) {
	record, err := s.store.PrinterForCommand(serial)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "打印机不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	printData, _ := record.LastStatusPayload["print"].(map[string]any)
	status := strings.ToLower(firstNonEmpty(stringValue(printData["gcode_state"]), record.PrintStatus))
	if !map[string]bool{"running": true, "run": true, "printing": true, "prepare": true, "pause": true, "paused": true}[status] {
		s.writeModelImage(w, placeholderThumbnail("未打印"), "image/svg+xml")
		return
	}
	modelName := firstNonEmpty(stringValue(printData["subtask_name"]), stringValue(printData["gcode_file"]), record.Name)
	gcodeFile := strings.TrimSpace(stringValue(printData["gcode_file"]))
	if strings.HasSuffix(strings.ToLower(gcodeFile), ".3mf") {
		genericSlicerName := isGenericSlicerFilename(gcodeFile)
		if !genericSlicerName {
			if data, mediaType, ok := s.cachedPrinterModelImage(record.Serial, gcodeFile); ok {
				s.writeModelImage(w, data, mediaType)
				return
			}
		}
		if record.Online && record.LocalMQTTEnabled && record.Host != "" && record.AccessCode != "" {
			printer := printers.Printer{Serial: record.Serial, Name: record.Name, Model: record.Model, Host: record.Host, AccessCode: record.AccessCode}
			ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
			defer cancel()
			for _, candidate := range []string{gcodeFile, "/" + gcodeFile, "cache/" + gcodeFile, "/cache/" + gcodeFile, "sdcard/" + gcodeFile, "/sdcard/" + gcodeFile} {
				raw, downloadErr := s.storageTransport.Download(ctx, printer, candidate)
				if downloadErr != nil || len(raw) == 0 {
					continue
				}
				inspection := threemf.Inspect(raw)
				if len(inspection.Thumbnail) == 0 || inspection.ThumbnailMediaType == "" {
					continue
				}
				s.cachePrinterModelImage(record.Serial, gcodeFile, inspection.Thumbnail, inspection.ThumbnailMediaType)
				s.writeModelImage(w, inspection.Thumbnail, inspection.ThumbnailMediaType)
				return
			}
		}
	}
	s.writeModelImage(w, placeholderThumbnail(modelName), "image/svg+xml")
}

func (s *Server) writeModelImage(w http.ResponseWriter, data []byte, mediaType string) {
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) cachedPrinterModelImage(serial string, filename string) ([]byte, string, bool) {
	for _, stem := range printerModelImageCacheStems(serial, filename) {
		base := filepath.Join(s.cfg.AppRoot, "data", "model_cache", stem)
		for _, item := range []struct{ suffix, mediaType string }{{".png", "image/png"}, {".jpg", "image/jpeg"}, {".jpeg", "image/jpeg"}} {
			data, err := os.ReadFile(base + item.suffix)
			if err == nil && len(data) > 0 {
				return data, item.mediaType, true
			}
		}
	}
	return nil, "", false
}

func (s *Server) cachePrinterModelImage(serial string, filename string, data []byte, mediaType string) {
	if len(data) == 0 {
		return
	}
	suffix := ".jpg"
	if mediaType == "image/png" {
		suffix = ".png"
	}
	directory := filepath.Join(s.cfg.AppRoot, "data", "model_cache")
	if os.MkdirAll(directory, 0o700) != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(directory, printerModelImageStem(serial, filename)+suffix), data, 0o600)
}

func printerModelImageStem(serial string, filename string) string {
	runes := make([]rune, 0, 80)
	for _, character := range filename {
		if len(runes) >= 80 {
			break
		}
		if unicode.IsLetter(character) || unicode.IsNumber(character) {
			runes = append(runes, character)
		} else {
			runes = append(runes, '_')
		}
	}
	return strings.ToUpper(strings.TrimSpace(serial)) + "_thumb_v2_" + string(runes)
}

func printerModelImageCacheStems(serial string, filename string) []string {
	cleanSerial := strings.ToUpper(strings.TrimSpace(serial))
	storageRunes := make([]rune, 0, 96)
	for _, character := range filename {
		if len(storageRunes) >= 96 {
			break
		}
		if unicode.IsLetter(character) || unicode.IsNumber(character) {
			storageRunes = append(storageRunes, character)
		} else {
			storageRunes = append(storageRunes, '_')
		}
	}
	storageStem := string(storageRunes)
	return []string{
		printerModelImageStem(cleanSerial, filename),
		cleanSerial + "_storage_thumb_v3_full_cache_" + storageStem,
		cleanSerial + "_storage_thumb_v3_full_" + storageStem,
		cleanSerial + "_storage_thumb_v2_cache_" + storageStem,
		cleanSerial + "_storage_cache_" + storageStem,
	}
}

func isGenericSlicerFilename(filename string) bool {
	value := strings.ToLower(strings.TrimSpace(filepath.Base(filename)))
	if strings.HasSuffix(value, ".3mf") && strings.Contains(value, "mm") {
		return (strings.Contains(value, "层高") && strings.Contains(value, "填充")) ||
			(strings.Contains(value, "layer") && (strings.Contains(value, "infill") || strings.Contains(value, "wall")))
	}
	return false
}

func (s *Server) requireCameraPrinter(w http.ResponseWriter, serial string) (farmstorage.CommandPrinter, bool) {
	printer, err := s.store.PrinterForCommand(serial)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "打印机不存在"})
		return farmstorage.CommandPrinter{}, false
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return farmstorage.CommandPrinter{}, false
	}
	status := http.StatusBadRequest
	detail := ""
	switch {
	case !printer.Online:
		status, detail = http.StatusConflict, "打印机离线，跳过摄像头快照"
	case !printer.LocalMQTTEnabled:
		status, detail = http.StatusConflict, "本地 MQTT 未连接，跳过摄像头快照"
	case strings.TrimSpace(printer.Host) == "":
		detail = "缺少打印机 IP"
	case strings.TrimSpace(printer.AccessCode) == "":
		detail = "缺少 Access Code"
	}
	if detail != "" {
		s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": detail})
		return farmstorage.CommandPrinter{}, false
	}
	return printer, true
}
