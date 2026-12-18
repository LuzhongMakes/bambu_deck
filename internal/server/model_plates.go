package server

import (
	"bambu-deck-go/internal/threemf"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
)

func (s *Server) librarySource(v map[string]any) string {
	return s.safeModelVersionFilePath(mustNumericID(v["model_id"]), mustNumericID(v["id"]), stringValue(v["stored_filename"]))
}
func (s *Server) handlePlateRead(w http.ResponseWriter, r *http.Request, id int64, action string) {
	v, err := s.store.ModelVersion(id)
	if err != nil || v == nil {
		http.NotFound(w, r)
		return
	}
	p := s.librarySource(v)
	if p == "" {
		http.NotFound(w, r)
		return
	}
	if action == "source" {
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeFile(w, r, p)
		return
	}
	plates, err := readPlates(p, r.URL.Query().Has("refresh"))
	if err != nil {
		s.writeJSON(w, 422, map[string]any{"detail": err.Error()})
		return
	}
	if action == "plates" {
		s.writeJSON(w, 200, map[string]any{"plates": plates})
		return
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("plate"))
	for _, plate := range plates {
		if int64Value(plate["index"]) == int64(n) {
			raw, _ := os.ReadFile(p)
			if data, kind := threemf.PlateImage(raw, stringValue(plate["thumbnail"])); len(data) > 0 {
				s.writeThumbnail(w, data, kind)
				return
			}
		}
	}
	s.writeThumbnail(w, placeholderThumbnail("3MF"), "image/svg+xml")
}
func applyPlate(v map[string]any, raw []byte, index int) error {
	plates, err := threemf.Plates(raw)
	if err != nil {
		return err
	}
	var selected map[string]any
	for _, p := range plates {
		if index != 0 && p["index"] != index {
			continue
		}
		if index == 0 && p["printable"] != true {
			continue
		}
		if selected != nil {
			return fmt.Errorf("请选择要打印的盘")
		}
		selected = p
	}
	if selected == nil {
		return fmt.Errorf("未找到对应的有效切片，请选择已切片的打印盘")
	}
	if selected["printable"] != true {
		return fmt.Errorf("%v", selected["reason"])
	}
	for _, k := range []string{"plate_gcode", "nozzle", "bed_type", "filaments", "printer_model", "print_time", "filament_usage"} {
		v[k] = selected[k]
	}
	v["plate_index"] = selected["index"]
	return nil
}

type plateCache struct {
	Stamp  string           `json:"stamp"`
	Plates []map[string]any `json:"plates"`
}

func readPlates(path string, refresh bool) ([]map[string]any, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("版本文件不存在")
	}
	stamp := fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
	cache := path[:len(path)-len(filepath.Ext(path))] + ".plates-v2.json"
	if !refresh {
		var c plateCache
		if data, err := os.ReadFile(cache); err == nil && json.Unmarshal(data, &c) == nil && c.Stamp == stamp {
			return c.Plates, nil
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	plates, err := threemf.Plates(raw)
	if err != nil {
		return nil, err
	}
	if f, err := os.CreateTemp(filepath.Dir(path), ".plates-*"); err == nil {
		defer os.Remove(f.Name())
		err = json.NewEncoder(f).Encode(plateCache{stamp, plates})
		if f.Close() == nil && err == nil {
			os.Rename(f.Name(), cache)
		}
	}
	return plates, nil
}
