package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) handlePrinterDebugSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		enabled, err := s.store.PrinterDebugEnabled()
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "detail": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": enabled})
	case http.MethodPut:
		var payload struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "detail": "请求 JSON 无效"})
			return
		}
		if err := s.store.SetPrinterDebugEnabled(payload.Enabled); err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "detail": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": payload.Enabled})
	default:
		s.notImplemented(w, r)
	}
}

func (s *Server) handlePrinterDebugLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	serial := strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/printer-debug/printers/")))
	if serial == "" || strings.Contains(serial, "/") {
		s.notImplemented(w, r)
		return
	}
	if _, err := s.commandPrinter(serial); err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	limit := 1000
	if value, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && value > 0 {
		limit = value
	}
	logs, err := s.store.PrinterDebugLogs(serial, limit)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "serial": serial, "logs": logs})
}
