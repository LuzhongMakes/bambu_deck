package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"regexp"

	"bambu-deck-go/internal/storage"
)

var labelCode = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)

// No database lookup or printer information before login, even for revoked tags.
func (s *Server) handleTap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	code := r.PathValue("code")
	if !labelCode.MatchString(code) {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/h5/#/pages/printer/index?tag="+code, http.StatusSeeOther)
}

func (s *Server) handleLabelTarget(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	code := r.PathValue("code")
	serial, err := s.store.LabelTarget(code)
	if errors.Is(err, sql.ErrNoRows) || !labelCode.MatchString(code) {
		s.writeJSON(w, 404, map[string]any{"ok": false, "detail": "标签已作废、设备已移除或不属于当前账号"})
		return
	}
	if err != nil {
		s.writeJSON(w, 500, map[string]any{"ok": false, "detail": "暂时无法读取标签"})
		return
	}
	s.writeJSON(w, 200, map[string]any{"ok": true, "serial": serial})
}

func (s *Server) handleLabels(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodPost {
		if media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); media != "application/json" {
			s.writeJSON(w, 415, map[string]any{"ok": false, "detail": "标签操作需要 JSON"})
			return
		}
		var change struct {
			Action, Code, Previous string
			Serials                []string
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&change) != nil {
			s.writeJSON(w, 400, map[string]any{"ok": false, "detail": "无效的标签请求"})
			return
		}
		n := len(change.Serials)
		bound := labelCode.MatchString(change.Code) && change.Previous != ""
		switch {
		case change.Action == "create" && n > 0 && n <= 100:
		case change.Action == "revoke" && bound && n == 0:
		case change.Action == "move" && bound && n == 1:
		default:
			s.writeJSON(w, 400, map[string]any{"ok": false, "detail": "请选择有效操作和设备（单次最多 100 台）"})
			return
		}
		err := s.store.ChangeLabels(change.Action, change.Code, change.Previous, change.Serials)
		if errors.Is(err, storage.ErrLabelConflict) {
			s.writeJSON(w, 409, map[string]any{"ok": false, "detail": err.Error()})
			return
		}
		if err != nil {
			s.writeJSON(w, 500, map[string]any{"ok": false, "detail": "保存设备标签失败"})
			return
		}
	}
	items, err := s.store.PrinterLabels()
	if err != nil {
		s.writeJSON(w, 500, map[string]any{"ok": false, "detail": "读取设备标签失败"})
		return
	}
	s.writeJSON(w, 200, map[string]any{"ok": true, "items": items})
}
