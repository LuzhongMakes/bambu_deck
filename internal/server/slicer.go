package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	farmstorage "bambu-deck-go/internal/storage"
)

func decodeSlicerThumbnailDataURL(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(value, prefix) {
		return nil, fmt.Errorf("切片缩略图必须是 PNG data URL")
	}
	if len(value) > 6*1024*1024 {
		return nil, fmt.Errorf("切片缩略图数据过大")
	}
	raw, err := base64.StdEncoding.DecodeString(value[len(prefix):])
	if err != nil {
		return nil, fmt.Errorf("切片缩略图编码无效")
	}
	if len(raw) < 24 || !bytes.Equal(raw[:8], []byte("\x89PNG\r\n\x1a\n")) || string(raw[12:16]) != "IHDR" {
		return nil, fmt.Errorf("切片缩略图不是有效 PNG")
	}
	if len(raw) > 4*1024*1024 {
		return nil, fmt.Errorf("切片缩略图文件过大")
	}
	width := binary.BigEndian.Uint32(raw[16:20])
	height := binary.BigEndian.Uint32(raw[20:24])
	if width < 128 || height < 128 || width > 2048 || height > 2048 {
		return nil, fmt.Errorf("切片缩略图尺寸无效")
	}
	return raw, nil
}

func (s *Server) handleSlicerSettings(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/slicer/settings" {
		s.notImplemented(w, r)
		return
	}
	if r.Method == http.MethodGet {
		settings, err := s.store.SlicerSettings()
		if errors.Is(err, farmstorage.ErrNoDatabase) {
			settings = map[string]string{}
		} else if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "settings": slicerSettingsPayload(settings)})
		return
	}
	if r.Method == http.MethodPut {
		var raw map[string]any
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
			return
		}
		values := map[string]string{}
		for key, value := range raw {
			values[key] = strings.TrimSpace(stringValue(value))
		}
		settings, err := s.store.SaveSlicerSettings(values)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "settings": slicerSettingsPayload(settings)})
		return
	}
	s.notImplemented(w, r)
}

func (s *Server) handleSlicerDetect(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/slicer/bambu-studio/detect" || r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	var payload struct {
		Path string `json:"path"`
	}
	_ = json.NewDecoder(r.Body).Decode(&payload)
	if strings.TrimSpace(payload.Path) == "" {
		settings, _ := s.store.SlicerSettings()
		payload.Path = settings["bambu_studio_bin"]
	}
	detected := detectBambuStudioGo(payload.Path)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": detected["ok"], "runtime": "go", "bambu_studio": detected})
}

func (s *Server) handleSlicerPresets(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/slicer/presets" || r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	configRoot := strings.TrimSpace(r.URL.Query().Get("config_root"))
	if configRoot == "" {
		settings, _ := s.store.SlicerSettings()
		configRoot = settings["bambu_studio_config_root"]
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "presets": listBambuStudioPresetsGo(configRoot)})
}

func (s *Server) handleSlicerSources(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/slicer/sources" || r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	filename, raw, err := readSlicerSourceUpload(r)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	source, err := s.saveSlicerSourceBytes(filename, raw)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "source": source})
}

func readSlicerSourceUpload(r *http.Request) (string, []byte, error) {
	file, header, err := r.FormFile("model_file")
	if err != nil {
		return "", nil, fmt.Errorf("请选择模型源文件")
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 1024*1024*1024+1))
	if err != nil || len(raw) == 0 || len(raw) > 1024*1024*1024 {
		return "", nil, fmt.Errorf("上传文件为空或超过 1GB")
	}
	filename := safeSlicerFilename(header.Filename)
	ext := slicerSourceExt(filename)
	if ext != "3mf" && ext != "stl" && ext != "obj" {
		return "", nil, fmt.Errorf("切片工作台目前只支持 3MF、STL、OBJ")
	}
	return filename, raw, nil
}

func (s *Server) saveSlicerSourceBytes(filename string, raw []byte) (map[string]any, error) {
	ext := slicerSourceExt(filename)
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	source, err := s.store.CreateSlicerSource(filename, ext, sum, int64(len(raw)), "")
	if err != nil {
		return nil, err
	}
	root := filepath.Join(s.cfg.AppRoot, "data", "slicer", "sources", fmt.Sprint(source["id"]))
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(root, filename)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return nil, err
	}
	source, err = s.store.UpdateSlicerSourcePath(int64Value(source["id"]), path)
	if err != nil {
		return nil, err
	}
	inspect := inspectSlicerSource(path, filename)
	_ = os.WriteFile(filepath.Join(root, "meta.json"), mustJSONBytes(inspect), 0o600)
	source["inspect"] = inspect
	return source, nil
}

func (s *Server) handleSlicerSourceDetail(w http.ResponseWriter, r *http.Request) {
	suffix := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/slicer/sources/"), "/")
	parts := strings.Split(suffix, "/")
	if len(parts) != 2 {
		s.notImplemented(w, r)
		return
	}
	sourceID, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || sourceID <= 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "源文件 ID 无效"})
		return
	}
	source, err := s.store.SlicerSource(sourceID)
	if farmstorage.SlicerNotFound(err) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "源文件不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	path := stringValue(source["path"])
	if _, err := os.Stat(path); err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "源文件不存在"})
		return
	}
	if parts[1] == "inspect" && r.Method == http.MethodPost {
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "inspect": inspectSlicerSource(path, stringValue(source["filename"]))})
		return
	}
	if parts[1] == "thumbnail" && r.Method == http.MethodGet {
		raw, mediaType := slicerSourceThumbnail(path, stringValue(source["filename"]))
		w.Header().Set("Content-Type", mediaType)
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(raw)
		return
	}
	if parts[1] != "download" || r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	mediaType := "application/octet-stream"
	switch strings.ToLower(stringValue(source["file_ext"])) {
	case "stl":
		mediaType = "model/stl"
	case "obj":
		mediaType = "model/obj"
	case "3mf":
		mediaType = "model/3mf"
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Content-Disposition", "inline; filename*=UTF-8''"+url.QueryEscape(filepath.Base(path)))
	setSecurityHeaders(w)
	http.ServeFile(w, r, path)
}

func (s *Server) handleSlicerDrafts(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/slicer/drafts" {
		s.notImplemented(w, r)
		return
	}
	if r.Method == http.MethodPost {
		s.handleCreateSlicerDraft(w, r)
		return
	}
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	includeDeleted := r.URL.Query().Get("include_deleted") == "true"
	drafts, err := s.store.SlicerDrafts(includeDeleted)
	if errors.Is(err, farmstorage.ErrNoDatabase) {
		drafts = []map[string]any{}
	} else if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	for _, draft := range drafts {
		manifest := s.readLatestSlicerDraftManifest(draft)
		sources := anySlice(manifest["sources"])
		if len(sources) == 0 {
			continue
		}
		first := mapValue(sources[0])
		if sourceID := int64Value(first["db_id"]); sourceID > 0 {
			draft["thumbnail_url"] = fmt.Sprintf("/api/slicer/sources/%d/thumbnail", sourceID)
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "drafts": drafts})
}

func (s *Server) handleCreateSlicerDraft(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Name      string  `json:"name"`
		SourceID  int64   `json:"source_id"`
		SourceIDs []int64 `json:"source_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	sourceIDs := payload.SourceIDs
	if len(sourceIDs) == 0 && payload.SourceID > 0 {
		sourceIDs = []int64{payload.SourceID}
	}
	if len(sourceIDs) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请先上传至少一个模型源文件"})
		return
	}
	sources := []map[string]any{}
	for _, sourceID := range sourceIDs {
		source, err := s.store.SlicerSource(sourceID)
		if farmstorage.SlicerNotFound(err) {
			s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "源文件不存在"})
			return
		}
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		source["inspect"] = inspectSlicerSource(stringValue(source["path"]), stringValue(source["filename"]))
		sources = append(sources, source)
	}
	manifest := initialSlicerManifest(payload.Name, sources)
	draft, err := s.store.CreateSlicerDraft(stringValue(manifest["name"]), "", int64(len(anySlice(manifest["plates"]))), int64(len(mapValue(manifest["instances"]))), stringValue(mapValue(manifest["slice_params"])["layer_height"]))
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	root := filepath.Join(s.cfg.AppRoot, "data", "slicer", "drafts", fmt.Sprint(draft["id"]))
	if err := os.MkdirAll(root, 0o700); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	manifestPath := filepath.Join(root, "manifest.json")
	if err := os.WriteFile(manifestPath, mustJSONBytes(manifest), 0o600); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	draft, _ = s.store.UpdateSlicerDraftManifestPath(int64Value(draft["id"]), manifestPath)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "draft": draft, "manifest": manifest})
}

func (s *Server) handleSlicerDraftDetail(w http.ResponseWriter, r *http.Request) {
	id, action, ok := parseSlicerActionPath(r.URL.Path, "/api/slicer/drafts/")
	if !ok {
		s.notImplemented(w, r)
		return
	}
	if action == "autosave" && r.Method == http.MethodPost {
		s.handleSlicerDraftSave(w, r, id, true)
		return
	}
	if action == "sources" && r.Method == http.MethodPost {
		s.handleAppendSlicerDraftSource(w, r, id)
		return
	}
	if action == "duplicate" && r.Method == http.MethodPost {
		s.handleSlicerDraftDuplicate(w, r, id)
		return
	}
	if action == "restore" && r.Method == http.MethodPost {
		draft, err := s.store.RestoreSlicerDraft(id)
		if farmstorage.SlicerNotFound(err) {
			s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "切片草稿不存在"})
			return
		}
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "draft": draft})
		return
	}
	if action != "" {
		s.notImplemented(w, r)
		return
	}
	if r.Method == http.MethodPut {
		s.handleSlicerDraftSave(w, r, id, false)
		return
	}
	if r.Method == http.MethodDelete {
		draft, err := s.store.DeleteSlicerDraft(id)
		if farmstorage.SlicerNotFound(err) {
			s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "切片草稿不存在"})
			return
		}
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "draft": draft})
		return
	}
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	draft, err := s.store.SlicerDraft(id)
	if farmstorage.SlicerNotFound(err) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "切片草稿不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "draft": draft, "manifest": s.readLatestSlicerDraftManifest(draft)})
}

func (s *Server) handleAppendSlicerDraftSource(w http.ResponseWriter, r *http.Request, id int64) {
	draft, err := s.store.SlicerDraft(id)
	if farmstorage.SlicerNotFound(err) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "切片草稿不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	manifest := s.readLatestSlicerDraftManifest(draft)
	if len(manifest) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "切片草稿 manifest 不存在"})
		return
	}
	filename, raw, err := readSlicerSourceUpload(r)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	source, err := s.saveSlicerSourceBytes(filename, raw)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	manifest, addedIDs := appendSlicerSourcesToManifest(manifest, []map[string]any{source})
	manifestPath, err := s.writeSlicerDraftManifest(id, manifest, false)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	_ = os.Remove(filepath.Join(s.cfg.AppRoot, "data", "slicer", "drafts", fmt.Sprint(id), "autosave.json"))
	presets := mapValue(manifest["presets"])
	sliceParams := mapValue(manifest["slice_params"])
	updated, err := s.store.UpdateSlicerDraft(id, map[string]any{
		"name": firstNonEmpty(stringValue(manifest["name"]), stringValue(draft["name"])), "manifest_path": manifestPath,
		"plate_count": int64(len(anySlice(manifest["plates"]))), "object_count": int64(len(mapValue(manifest["instances"]))),
		"printer_preset": stringValue(presets["printer"]), "process_preset": stringValue(presets["process"]),
		"layer_height": stringValue(sliceParams["layer_height"]),
	})
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "runtime": "go", "draft": updated, "manifest": manifest, "source": source,
		"added_instance_ids": addedIDs, "added_count": len(addedIDs),
	})
}

func (s *Server) handleSlicerDraftSave(w http.ResponseWriter, r *http.Request, id int64, autosave bool) {
	draft, err := s.store.SlicerDraft(id)
	if farmstorage.SlicerNotFound(err) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "切片草稿不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	var payload map[string]any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "manifest 格式无效"})
		return
	}
	manifest := mapValue(payload["manifest"])
	if len(manifest) == 0 {
		manifest = payload
	}
	if len(manifest) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "manifest 格式无效"})
		return
	}
	manifestPath, err := s.writeSlicerDraftManifest(id, manifest, autosave)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	if autosave {
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "autosave_path": manifestPath})
		return
	}
	presets := mapValue(manifest["presets"])
	sliceParams := mapValue(manifest["slice_params"])
	name := strings.TrimSpace(stringValue(manifest["name"]))
	if name == "" {
		name = stringValue(draft["name"])
	}
	updated, err := s.store.UpdateSlicerDraft(id, map[string]any{
		"name": name, "manifest_path": manifestPath, "plate_count": int64(len(anySlice(manifest["plates"]))),
		"object_count": int64(len(mapValue(manifest["instances"]))), "printer_preset": stringValue(presets["printer"]),
		"process_preset": stringValue(presets["process"]), "layer_height": stringValue(sliceParams["layer_height"]),
	})
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "draft": updated, "manifest": manifest})
}

func (s *Server) handleSlicerDraftDuplicate(w http.ResponseWriter, r *http.Request, id int64) {
	draft, err := s.store.SlicerDraft(id)
	if farmstorage.SlicerNotFound(err) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "切片草稿不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	var payload map[string]any
	_ = json.NewDecoder(r.Body).Decode(&payload)
	manifest := s.readLatestSlicerDraftManifest(draft)
	if len(manifest) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "切片草稿 manifest 不存在"})
		return
	}
	copied := map[string]any{}
	for key, value := range manifest {
		copied[key] = value
	}
	name := strings.TrimSpace(stringValue(payload["name"]))
	if name == "" {
		name = fmt.Sprintf("%s 副本", stringValue(draft["name"]))
	}
	copied["name"] = name
	now := time.Now().Format(time.RFC3339)
	copied["created_at"] = now
	copied["updated_at"] = now
	presets := mapValue(copied["presets"])
	sliceParams := mapValue(copied["slice_params"])
	newDraft, err := s.store.CreateSlicerDraft(name, "", int64(len(anySlice(copied["plates"]))), int64(len(mapValue(copied["instances"]))), stringValue(sliceParams["layer_height"]))
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	manifestPath, err := s.writeSlicerDraftManifest(int64Value(newDraft["id"]), copied, false)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	newDraft, err = s.store.UpdateSlicerDraft(int64Value(newDraft["id"]), map[string]any{
		"name": name, "manifest_path": manifestPath, "plate_count": int64(len(anySlice(copied["plates"]))),
		"object_count": int64(len(mapValue(copied["instances"]))), "printer_preset": stringValue(presets["printer"]),
		"process_preset": stringValue(presets["process"]), "layer_height": stringValue(sliceParams["layer_height"]),
	})
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "draft": newDraft, "manifest": copied})
}

func (s *Server) handleSlicerJobs(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/slicer/jobs" {
		s.notImplemented(w, r)
		return
	}
	if r.Method == http.MethodPost {
		s.handleCreateSlicerJob(w, r)
		return
	}
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	var draftID *int64
	if raw := strings.TrimSpace(r.URL.Query().Get("draft_id")); raw != "" {
		if value, err := strconv.ParseInt(raw, 10, 64); err == nil && value > 0 {
			draftID = &value
		}
	}
	jobs, err := s.store.SlicerJobs(draftID)
	if errors.Is(err, farmstorage.ErrNoDatabase) {
		jobs = []map[string]any{}
	} else if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "jobs": jobs})
}

func (s *Server) pruneAllSlicerJobHistory() {
	drafts, err := s.store.SlicerDrafts(true)
	if err != nil {
		return
	}
	for _, draft := range drafts {
		stale, pruneErr := s.store.PruneSlicerJobs(int64Value(draft["id"]), 3)
		if pruneErr != nil {
			continue
		}
		for _, job := range stale {
			_ = os.RemoveAll(filepath.Join(s.cfg.AppRoot, "data", "slicer", "jobs", fmt.Sprint(job["id"])))
		}
	}
}

func (s *Server) handleCreateSlicerJob(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		DraftID          int64  `json:"draft_id"`
		TargetPlateID    string `json:"target_plate_id"`
		DryRun           bool   `json:"dry_run"`
		ThumbnailDataURL string `json:"thumbnail_data_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	thumbnailRaw, err := decodeSlicerThumbnailDataURL(payload.ThumbnailDataURL)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	payload.ThumbnailDataURL = ""
	if payload.DraftID <= 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "draft_id 无效"})
		return
	}
	draft, err := s.store.SlicerDraft(payload.DraftID)
	if farmstorage.SlicerNotFound(err) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "切片草稿不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	if strings.TrimSpace(payload.TargetPlateID) == "" {
		payload.TargetPlateID = "plate_1"
	}
	root := filepath.Join(s.cfg.AppRoot, "data", "slicer", "jobs", fmt.Sprintf("go_%d", time.Now().UnixNano()))
	if err := os.MkdirAll(root, 0o700); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	requestPath := filepath.Join(root, "request.json")
	_ = os.WriteFile(requestPath, mustJSONBytes(payload), 0o600)
	job, err := s.store.CreateSlicerJob(payload.DraftID, payload.TargetPlateID, requestPath)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	jobRoot := filepath.Join(s.cfg.AppRoot, "data", "slicer", "jobs", fmt.Sprint(job["id"]))
	_ = os.MkdirAll(jobRoot, 0o700)
	if len(thumbnailRaw) > 0 {
		if err := os.WriteFile(filepath.Join(jobRoot, "thumbnail.png"), thumbnailRaw, 0o600); err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
	}
	logPath := filepath.Join(jobRoot, "slicer.log")
	release, err := s.acquireSlicerQueueLock()
	if err != nil {
		result := map[string]any{"ok": false, "runtime": "go", "error": err.Error()}
		resultPath := filepath.Join(jobRoot, "result.json")
		_ = os.WriteFile(resultPath, mustJSONBytes(result), 0o600)
		job, _ = s.store.FinishSlicerJob(int64Value(job["id"]), "failed", 0, resultPath, "", err.Error())
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": false, "runtime": "go", "job": job, "result": result, "error": err.Error()})
		return
	}
	defer release()
	job, err = s.store.StartSlicerJob(int64Value(job["id"]), "go", int64(os.Getpid()), logPath)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	if stringValue(job["status"]) == "cancelled" {
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": false, "runtime": "go", "job": job, "error": "用户取消", "result": map[string]any{"ok": false, "runtime": "go", "error": "用户取消"}})
		return
	}
	manifest := s.readLatestSlicerDraftManifest(draft)
	if len(manifest) > 0 {
		if manifestPath, err := s.writeSlicerDraftManifest(payload.DraftID, manifest, false); err == nil {
			draft["manifest_path"] = manifestPath
		}
	}
	outputPath := filepath.Join(jobRoot, fmt.Sprintf("%s_plate_%d.gcode.3mf", safeSlicerFilename(stringValue(draft["name"])), targetPlateIndex(payload.TargetPlateID)))
	result := map[string]any{"ok": false, "runtime": "go", "mode": "not_started"}
	status := "failed"
	errorMessage := ""
	appendSlicerLog(logPath, fmt.Sprintf("任务开始 · draft=%d plate=%s dry_run=%v", payload.DraftID, payload.TargetPlateID, payload.DryRun))
	if payload.DryRun {
		diagnosticPath := filepath.Join(jobRoot, fmt.Sprintf("validation_plate_%d.diagnostic.gcode.3mf", targetPlateIndex(payload.TargetPlateID)))
		outputPath = ""
		if err := writeSlicerDryRunPackage(diagnosticPath, manifest, payload.TargetPlateID, targetPlateIndex(payload.TargetPlateID)); err != nil {
			errorMessage = err.Error()
			result = map[string]any{"ok": false, "runtime": "go", "mode": "dry_run", "error": errorMessage}
		} else {
			status = "succeeded"
			result = map[string]any{
				"ok": true, "runtime": "go", "mode": "dry_run", "validation_only": true, "printable": false,
				"message": "切片参数校验完成；未调用 Bambu Studio，不生成可打印文件", "output_path": "",
				"diagnostic_output_path": diagnosticPath, "target_plate_index": targetPlateIndex(payload.TargetPlateID),
			}
		}
	} else {
		result = s.runSlicerWorker(int64Value(job["id"]), jobRoot, stringValue(draft["manifest_path"]), payload.TargetPlateID, logPath)
		if result["runtime"] == nil {
			result["runtime"] = "go"
		}
		outputPath = stringValue(result["output_path"])
		if boolValue(result["ok"]) {
			status = "succeeded"
		} else {
			errorMessage = stringValue(result["error"])
			if errorMessage == "" {
				errorMessage = stringValue(result["stderr"])
			}
			if errorMessage == "" {
				errorMessage = "切片任务失败"
			}
			if stringValue(result["error_type"]) == "Cancelled" || errorMessage == "用户取消" {
				status = "cancelled"
			}
		}
	}
	appendSlicerLog(logPath, fmt.Sprintf("任务结束 · status=%s ok=%v", status, boolValue(result["ok"])))
	if outputPath != "" {
		appendSlicerLog(logPath, "输出文件: "+outputPath)
	}
	if errorMessage != "" {
		appendSlicerLog(logPath, "错误摘要: "+errorMessage)
	}
	resultPath := filepath.Join(jobRoot, "result.json")
	_ = os.WriteFile(resultPath, mustJSONBytes(result), 0o600)
	job, _ = s.store.FinishSlicerJob(int64Value(job["id"]), status, 100, resultPath, outputPath, errorMessage)
	if stale, pruneErr := s.store.PruneSlicerJobs(payload.DraftID, 3); pruneErr == nil {
		for _, staleJob := range stale {
			_ = os.RemoveAll(filepath.Join(s.cfg.AppRoot, "data", "slicer", "jobs", fmt.Sprint(staleJob["id"])))
		}
	}
	response := map[string]any{"ok": status == "succeeded", "runtime": "go", "job": job, "result": result}
	if errorMessage != "" {
		response["error"] = errorMessage
	}
	s.writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleSlicerJobDetail(w http.ResponseWriter, r *http.Request) {
	id, action, ok := parseSlicerActionPath(r.URL.Path, "/api/slicer/jobs/")
	if !ok {
		s.notImplemented(w, r)
		return
	}
	job, err := s.store.SlicerJob(id)
	if farmstorage.SlicerNotFound(err) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "切片任务不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	if action == "cancel" && r.Method == http.MethodPost {
		cancelled, err := s.store.CancelSlicerJob(id)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		if stale, pruneErr := s.store.PruneSlicerJobs(int64Value(cancelled["draft_id"]), 3); pruneErr == nil {
			for _, staleJob := range stale {
				_ = os.RemoveAll(filepath.Join(s.cfg.AppRoot, "data", "slicer", "jobs", fmt.Sprint(staleJob["id"])))
			}
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "job": cancelled})
		return
	}
	if action == "log" && r.Method == http.MethodGet {
		text := ""
		if path := stringValue(job["log_path"]); strings.TrimSpace(path) != "" {
			if raw, err := os.ReadFile(path); err == nil {
				text = string(raw)
			}
		}
		if text == "" {
			if path := stringValue(job["result_path"]); strings.TrimSpace(path) != "" {
				if raw, err := os.ReadFile(path); err == nil {
					text = string(raw)
				}
			}
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(text))
		return
	}
	if action == "thumbnail" && r.Method == http.MethodGet {
		paths := [][2]string{}
		if outputPath := strings.TrimSpace(stringValue(job["output_path"])); outputPath != "" {
			paths = append(paths, [2]string{outputPath, filepath.Base(outputPath)})
		}
		if draft, draftErr := s.store.SlicerDraft(int64Value(job["draft_id"])); draftErr == nil {
			manifest := s.readLatestSlicerDraftManifest(draft)
			for _, item := range anySlice(manifest["sources"]) {
				source := mapValue(item)
				path := strings.TrimSpace(stringValue(source["path"]))
				if path != "" {
					paths = append(paths, [2]string{path, firstNonEmpty(stringValue(source["filename"]), filepath.Base(path))})
				}
			}
		}
		raw, mediaType := slicerSourceThumbnail("", "")
		for _, candidate := range paths {
			if _, statErr := os.Stat(candidate[0]); statErr != nil {
				continue
			}
			raw, mediaType = slicerSourceThumbnail(candidate[0], candidate[1])
			if mediaType != "image/svg+xml" {
				break
			}
		}
		w.Header().Set("Content-Type", mediaType)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(raw)
		return
	}
	if action == "download" && r.Method == http.MethodGet {
		if slicerJobIsValidation(job) {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "切片校验不生成可打印文件，请先执行正式切片"})
			return
		}
		outputPath := stringValue(job["output_path"])
		if strings.TrimSpace(outputPath) == "" {
			s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "切片输出文件不存在"})
			return
		}
		raw, err := os.ReadFile(outputPath)
		if err != nil {
			s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "切片输出文件不存在"})
			return
		}
		filename := filepath.Base(outputPath)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", attachmentHeader(filename))
		_, _ = w.Write(raw)
		return
	}
	if action == "import-model-library" && r.Method == http.MethodPost {
		s.handleSlicerJobImport(w, r, job)
		return
	}
	if action != "" || r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "job": job, "result": readJSONMapFile(stringValue(job["result_path"]))})
}

func (s *Server) handleSlicerJobImport(w http.ResponseWriter, r *http.Request, job map[string]any) {
	if stringValue(job["status"]) != "succeeded" {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "只有成功的切片任务可以导入模型库"})
		return
	}
	if slicerJobIsValidation(job) {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "切片校验不生成可打印文件，请先执行正式切片"})
		return
	}
	var payload map[string]any
	_ = json.NewDecoder(r.Body).Decode(&payload)
	modelID := int64Value(payload["model_id"])
	if modelID <= 0 {
		draft, _ := s.store.SlicerDraft(int64Value(job["draft_id"]))
		name := strings.TrimSpace(stringValue(payload["model_name"]))
		if name == "" {
			name = strings.TrimSpace(stringValue(draft["name"]))
		}
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(stringValue(job["output_path"])), filepath.Ext(stringValue(job["output_path"])))
		}
		model, err := s.store.CreateModel(name, "", []string{"切片工作台"})
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		modelID = int64Value(model["id"])
	}
	outputPath := stringValue(job["output_path"])
	raw, err := os.ReadFile(outputPath)
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "切片输出文件不存在"})
		return
	}
	version, err := s.importModelVersion(modelID, filepath.Base(outputPath), map[string]any{"notes": fmt.Sprintf("由切片工作台任务 #%d 导入", int64Value(job["id"]))}, raw, sha1Hex(raw))
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	model, _ := s.store.ModelDetail(modelID)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "model": model, "version": version})
}

func slicerJobIsValidation(job map[string]any) bool {
	result := readJSONMapFile(stringValue(job["result_path"]))
	return strings.EqualFold(strings.TrimSpace(stringValue(result["mode"])), "dry_run") || boolValue(result["validation_only"])
}

func slicerSettingsPayload(values map[string]string) map[string]any {
	autoSave := int64(2000)
	timeout := int64(0)
	if value, err := strconv.ParseInt(strings.TrimSpace(values["auto_save_delay_ms"]), 10, 64); err == nil && value > 0 {
		autoSave = value
	}
	if value, err := strconv.ParseInt(strings.TrimSpace(values["slice_timeout_seconds"]), 10, 64); err == nil && value > 0 {
		timeout = value
	}
	return map[string]any{"bambu_studio_bin": values["bambu_studio_bin"], "auto_save_delay_ms": autoSave, "slice_timeout_seconds": timeout}
}

func detectBambuStudioGo(explicit string) map[string]any {
	candidates := []string{}
	if strings.TrimSpace(explicit) != "" {
		candidates = append(candidates, strings.TrimSpace(explicit))
	}
	if env := strings.TrimSpace(os.Getenv("BAMBU_STUDIO_BIN")); env != "" {
		candidates = append(candidates, env)
	}
	if runtime.GOOS == "darwin" {
		candidates = append(candidates, "/Applications/BambuStudio.app/Contents/MacOS/BambuStudio")
	}
	if runtime.GOOS == "windows" {
		programFiles := os.Getenv("ProgramFiles")
		localApp := os.Getenv("LOCALAPPDATA")
		candidates = append(candidates,
			filepath.Join(programFiles, "Bambu Studio", "bambu-studio.exe"),
			filepath.Join(programFiles, "BambuStudio", "bambu-studio.exe"),
			filepath.Join(localApp, "Programs", "Bambu Studio", "bambu-studio.exe"),
		)
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return map[string]any{"ok": true, "path": candidate, "version": "", "searched": candidates}
		}
	}
	return map[string]any{"ok": false, "path": "", "version": "", "searched": candidates}
}

func bambuStudioConfigRootGo(explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		if info, err := os.Stat(strings.TrimSpace(explicit)); err == nil && info.IsDir() {
			return strings.TrimSpace(explicit)
		}
	}
	if env := strings.TrimSpace(os.Getenv("BAMBU_STUDIO_CONFIG_ROOT")); env != "" {
		return env
	}
	if runtime.GOOS == "windows" {
		if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
			return filepath.Join(appData, "BambuStudio")
		}
		if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
			return filepath.Join(localApp, "BambuStudio")
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "BambuStudio")
}

func listBambuStudioPresetsGo(configRoot string) map[string]any {
	root := bambuStudioConfigRootGo(configRoot)
	return map[string]any{
		"config_root": root,
		"machines":    slicerPresetItemsGo(root, "machine"),
		"processes":   slicerPresetItemsGo(root, "process"),
		"filaments":   slicerPresetItemsGo(root, "filament"),
	}
}

func slicerPresetItemsGo(root string, kind string) []map[string]any {
	paths := []string{}
	scopes := map[string]string{}
	seen := map[string]bool{}
	for _, scope := range []string{"user", "system"} {
		scopeRoot := filepath.Join(root, scope)
		info, err := os.Stat(scopeRoot)
		if err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.WalkDir(scopeRoot, func(path string, entry os.DirEntry, err error) error {
			if err != nil || !entry.IsDir() || entry.Name() != kind {
				return nil
			}
			children, err := os.ReadDir(path)
			if err != nil {
				return nil
			}
			for _, child := range children {
				if child.IsDir() || !strings.EqualFold(filepath.Ext(child.Name()), ".json") {
					continue
				}
				presetPath := filepath.Join(path, child.Name())
				if seen[presetPath] {
					continue
				}
				seen[presetPath] = true
				paths = append(paths, presetPath)
				scopes[presetPath] = scope
			}
			return nil
		})
	}
	payloads := map[string]map[string]any{}
	nameIndex := map[string][]string{}
	for _, path := range paths {
		payload := readJSONMapFile(path)
		payloads[path] = payload
		for _, name := range []string{slicerPresetNameFromPayloadGo(path, payload), strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))} {
			if strings.TrimSpace(name) != "" {
				nameIndex[name] = append(nameIndex[name], path)
			}
		}
	}
	type resolvedPreset struct {
		payload map[string]any
		chain   []string
	}
	cache := map[string]resolvedPreset{}
	var resolve func(string, map[string]bool, int) resolvedPreset
	resolve = func(path string, stack map[string]bool, depth int) resolvedPreset {
		if value, ok := cache[path]; ok {
			return value
		}
		payload := payloads[path]
		merged := map[string]any{}
		chain := []string{}
		inherits := strings.TrimSpace(stringValue(payload["inherits"]))
		if inherits != "" && depth < 32 && !stack[path] {
			parentName := strings.TrimSuffix(inherits, ".json")
			parentPath := filepath.Join(filepath.Dir(path), parentName+".json")
			if _, ok := payloads[parentPath]; !ok {
				candidates := append([]string{}, nameIndex[inherits]...)
				candidates = append(candidates, nameIndex[parentName]...)
				candidateSeen := map[string]bool{}
				unique := []string{}
				for _, candidate := range candidates {
					if !candidateSeen[candidate] {
						candidateSeen[candidate] = true
						unique = append(unique, candidate)
					}
				}
				sort.Slice(unique, func(i, j int) bool {
					if scopes[unique[i]] != scopes[unique[j]] {
						return scopes[unique[i]] == "system"
					}
					return unique[i] < unique[j]
				})
				if len(unique) > 0 {
					parentPath = unique[0]
				} else {
					parentPath = ""
				}
			}
			if parentPath != "" && !stack[parentPath] {
				nextStack := map[string]bool{}
				for item, active := range stack {
					nextStack[item] = active
				}
				nextStack[path] = true
				parent := resolve(parentPath, nextStack, depth+1)
				for key, value := range parent.payload {
					merged[key] = value
				}
				chain = append(chain, parent.chain...)
				parentLabel := slicerPresetNameFromPayloadGo(parentPath, payloads[parentPath])
				if parentLabel != "" && !containsStringGo(chain, parentLabel) {
					chain = append(chain, parentLabel)
				}
			}
		}
		for key, value := range payload {
			merged[key] = value
		}
		result := resolvedPreset{payload: merged, chain: chain}
		cache[path] = result
		return result
	}

	items := []map[string]any{}
	for _, path := range paths {
		payload := payloads[path]
		resolved := resolve(path, map[string]bool{}, 0)
		instantiation := strings.ToLower(strings.TrimSpace(slicerPresetTextGo(payload["instantiation"])))
		if instantiation == "" {
			instantiation = strings.ToLower(strings.TrimSpace(slicerPresetTextGo(resolved.payload["instantiation"])))
		}
		item := map[string]any{
			"name":                          slicerPresetNameFromPayloadGo(path, payload),
			"path":                          path,
			"scope":                         scopes[path],
			"preset_group":                  slicerPresetGroupGo(root, path, scopes[path]),
			"kind":                          kind,
			"inherits":                      strings.TrimSpace(stringValue(payload["inherits"])),
			"inherits_chain":                resolved.chain,
			"selectable":                    scopes[path] == "user" || instantiation != "false",
			"printer_model":                 slicerPresetScalarGo(resolved.payload["printer_model"]),
			"printer_variant":               slicerPresetScalarGo(resolved.payload["printer_variant"]),
			"nozzle_diameters":              slicerPresetStringListGo(resolved.payload["nozzle_diameter"]),
			"default_print_profile":         slicerPresetScalarGo(resolved.payload["default_print_profile"]),
			"compatible_printers":           slicerPresetStringListGo(resolved.payload["compatible_printers"]),
			"compatible_printers_condition": strings.TrimSpace(stringValue(resolved.payload["compatible_printers_condition"])),
			"compatible_prints":             slicerPresetStringListGo(resolved.payload["compatible_prints"]),
			"compatible_prints_condition":   strings.TrimSpace(stringValue(resolved.payload["compatible_prints_condition"])),
			"layer_height":                  slicerPresetScalarGo(resolved.payload["layer_height"]),
			"filament_type":                 slicerPresetScalarGo(resolved.payload["filament_type"]),
		}
		if kind == "machine" {
			item["build_volume"] = slicer3MFBuildVolume(map[string]any{
				"printable_area":   resolved.payload["printable_area"],
				"bed_exclude_area": resolved.payload["bed_exclude_area"],
				"printable_height": resolved.payload["printable_height"],
			})
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		leftScope := stringValue(items[i]["scope"])
		rightScope := stringValue(items[j]["scope"])
		if leftScope != rightScope {
			return leftScope == "user"
		}
		leftName := stringValue(items[i]["name"])
		rightName := stringValue(items[j]["name"])
		if leftName != rightName {
			return leftName < rightName
		}
		return stringValue(items[i]["path"]) < stringValue(items[j]["path"])
	})
	return items
}

func slicerPresetGroupGo(root string, path string, scope string) string {
	if scope == "user" {
		return "user"
	}
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return "generic"
	}
	parts := strings.Split(filepath.Clean(relative), string(os.PathSeparator))
	if len(parts) > 1 && strings.EqualFold(parts[1], "BBL") {
		return "bambu"
	}
	return "generic"
}

func slicerPresetStringListGo(value any) []string {
	result := []string{}
	switch items := value.(type) {
	case []any:
		for _, item := range items {
			if text := strings.TrimSpace(slicerPresetTextGo(item)); text != "" {
				result = append(result, text)
			}
		}
	case []string:
		for _, item := range items {
			if text := strings.TrimSpace(item); text != "" {
				result = append(result, text)
			}
		}
	case string:
		if text := strings.TrimSpace(items); text != "" {
			result = append(result, text)
		}
	default:
		if text := strings.TrimSpace(slicerPresetTextGo(value)); text != "" {
			result = append(result, text)
		}
	}
	return result
}

func slicerPresetTextGo(value any) string {
	switch item := value.(type) {
	case string:
		return item
	case json.Number:
		return item.String()
	case float64:
		return strconv.FormatFloat(item, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(item), 'f', -1, 32)
	case int:
		return strconv.Itoa(item)
	case int64:
		return strconv.FormatInt(item, 10)
	case bool:
		return strconv.FormatBool(item)
	default:
		return ""
	}
}

func slicerPresetScalarGo(value any) string {
	items := slicerPresetStringListGo(value)
	if len(items) > 0 {
		return items[0]
	}
	return ""
}

func containsStringGo(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

func slicerPresetNameFromPayloadGo(path string, payload map[string]any) string {
	if name := strings.TrimSpace(stringValue(payload["name"])); name != "" {
		return name
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if strings.TrimSpace(name) == "" {
		return filepath.Base(path)
	}
	return name
}

func slicerPresetNameGo(path string) string {
	raw, err := os.ReadFile(path)
	if err == nil {
		var payload map[string]any
		if json.Unmarshal(raw, &payload) == nil {
			return slicerPresetNameFromPayloadGo(path, payload)
		}
	}
	return slicerPresetNameFromPayloadGo(path, map[string]any{})
}

func readJSONMapFile(path string) map[string]any {
	if strings.TrimSpace(path) == "" {
		return map[string]any{}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{}
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return map[string]any{}
	}
	return payload
}

func parseSlicerActionPath(path string, prefix string) (int64, string, bool) {
	suffix := strings.Trim(strings.TrimPrefix(path, prefix), "/")
	if suffix == "" || suffix == strings.Trim(path, "/") {
		return 0, "", false
	}
	parts := strings.Split(suffix, "/")
	if len(parts) > 2 || strings.TrimSpace(parts[0]) == "" {
		return 0, "", false
	}
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || id <= 0 {
		return 0, "", false
	}
	action := ""
	if len(parts) == 2 {
		action = strings.TrimSpace(parts[1])
	}
	return id, action, true
}

func (s *Server) writeSlicerDraftManifest(draftID int64, manifest map[string]any, autosave bool) (string, error) {
	root := filepath.Join(s.cfg.AppRoot, "data", "slicer", "drafts", fmt.Sprint(draftID))
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	filename := "manifest.json"
	if autosave {
		filename = "autosave.json"
	}
	next := map[string]any{}
	for key, value := range manifest {
		next[key] = value
	}
	next["updated_at"] = time.Now().Format(time.RFC3339)
	path := filepath.Join(root, filename)
	return path, os.WriteFile(path, mustJSONBytes(next), 0o600)
}

func (s *Server) readLatestSlicerDraftManifest(draft map[string]any) map[string]any {
	manifestPath := stringValue(draft["manifest_path"])
	autosavePath := filepath.Join(s.cfg.AppRoot, "data", "slicer", "drafts", fmt.Sprint(int64Value(draft["id"])), "autosave.json")
	if info, err := os.Stat(autosavePath); err == nil && !info.IsDir() {
		useAutosave := true
		if manifestInfo, manifestErr := os.Stat(manifestPath); manifestErr == nil && manifestInfo.ModTime().After(info.ModTime()) {
			useAutosave = false
		}
		if useAutosave {
			return readJSONMapFile(autosavePath)
		}
	}
	return readJSONMapFile(manifestPath)
}

func (s *Server) acquireSlicerQueueLock() (func(), error) {
	root := filepath.Join(s.cfg.AppRoot, "data", "slicer")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(root, "queue.lock")
	payload := mustJSONBytes(map[string]any{"pid": os.Getpid(), "created_at": time.Now().Unix(), "runtime": "go"})
	for {
		handle, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = handle.Write(payload)
			_ = handle.Close()
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > 12*time.Hour {
			_ = os.Remove(lockPath)
			continue
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func (s *Server) runSlicerWorker(jobID int64, jobRoot string, manifestPath string, targetPlateID string, logPath string) map[string]any {
	if strings.TrimSpace(manifestPath) == "" {
		return map[string]any{"ok": false, "runtime": "go", "error": "切片草稿 manifest 不存在"}
	}
	worker := filepath.Join(s.cfg.resourceRoot(), "slicer", "slicer_worker.py")
	if info, err := os.Stat(worker); err != nil || info.IsDir() {
		return map[string]any{"ok": false, "runtime": "go", "error": "缺少切片执行器 slicer/slicer_worker.py"}
	}
	settings, _ := s.store.SlicerSettings()
	args := []string{worker, "--manifest", manifestPath, "--job-dir", jobRoot, "--target-plate", targetPlateID}
	thumbnailPath := filepath.Join(jobRoot, "thumbnail.png")
	if _, err := os.Stat(thumbnailPath); err == nil {
		args = append(args, "--thumbnail-png", thumbnailPath)
	}
	if bin := strings.TrimSpace(settings["bambu_studio_bin"]); bin != "" {
		args = append(args, "--bambu-studio-bin", bin)
	}
	timeoutSeconds := 0
	if seconds, err := strconv.Atoi(strings.TrimSpace(settings["slice_timeout_seconds"])); err == nil && seconds > 0 {
		timeoutSeconds = seconds
		args = append(args, "--timeout", strconv.Itoa(seconds))
	}
	pythonBin, pythonPrefixArgs := slicerPythonCommand()
	ctx := context.Background()
	timeoutCancel := func() {}
	if timeoutSeconds > 0 {
		var child context.Context
		child, timeoutCancel = context.WithTimeout(ctx, time.Duration(timeoutSeconds)*time.Second)
		ctx = child
	}
	ctx, cancel := context.WithCancel(ctx)
	cancelled := make(chan struct{})
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				job, err := s.store.SlicerJob(jobID)
				if err == nil && stringValue(job["status"]) == "cancelled" {
					appendSlicerLog(logPath, "收到取消请求，正在终止 worker 子进程")
					close(cancelled)
					cancel()
					return
				}
			}
		}
	}()
	defer timeoutCancel()
	defer cancel()
	commandArgs := append(append([]string{}, pythonPrefixArgs...), args...)
	cmd := exec.CommandContext(ctx, pythonBin, commandArgs...)
	cmd.Env = os.Environ()
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	appendSlicerLog(logPath, "执行命令: "+strings.Join(append([]string{pythonBin}, commandArgs...), " "))
	runErr := cmd.Run()
	close(done)
	payload := map[string]any{}
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		payload = map[string]any{"ok": false, "stdout": strings.TrimSpace(stdout.String())}
	}
	payload["worker_command"] = append([]string{pythonBin}, commandArgs...)
	if text := strings.TrimSpace(stderr.String()); text != "" {
		payload["stderr"] = text
	}
	appendSlicerLog(logPath, fmt.Sprintf("worker 结束 · ok=%v", boolValue(payload["ok"])))
	appendSlicerLogBlock(logPath, "stdout:", stdout.String())
	appendSlicerLogBlock(logPath, "stderr:", stderr.String())
	wasCancelled := false
	select {
	case <-cancelled:
		wasCancelled = true
	default:
		if job, err := s.store.SlicerJob(jobID); err == nil && stringValue(job["status"]) == "cancelled" {
			wasCancelled = true
		}
	}
	if wasCancelled {
		payload["ok"] = false
		payload["error"] = "用户取消"
		payload["error_type"] = "Cancelled"
		appendSlicerLog(logPath, "任务已取消")
	} else if ctx.Err() == context.DeadlineExceeded {
		payload["ok"] = false
		payload["error"] = "切片任务超时"
		payload["error_type"] = "TimeoutExpired"
		appendSlicerLog(logPath, "任务超时")
	} else if runErr != nil {
		payload["ok"] = false
		if strings.TrimSpace(stringValue(payload["error"])) == "" {
			payload["error"] = runErr.Error()
		}
		appendSlicerLog(logPath, "worker 错误: "+runErr.Error())
	}
	return payload
}

func appendSlicerLog(path string, message string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	line := fmt.Sprintf("[%s] %s\n", time.Now().Format(time.RFC3339), strings.TrimRight(message, "\r\n"))
	handle, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer handle.Close()
	_, _ = handle.WriteString(line)
}

func appendSlicerLogBlock(path string, title string, text string) {
	if text == "" {
		return
	}
	appendSlicerLog(path, title)
	handle, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer handle.Close()
	_, _ = handle.WriteString(strings.TrimRight(text, "\r\n") + "\n")
}

func slicerPythonCommand() (string, []string) {
	return slicerPythonCommandFor(runtime.GOOS, os.Getenv("PYTHON"), exec.LookPath)
}

func slicerPythonCommandFor(goos string, configured string, lookup func(string) (string, error)) (string, []string) {
	raw := strings.TrimSpace(configured)
	if raw != "" {
		return parseSlicerPythonCommand(raw)
	}
	type candidate struct {
		bin  string
		args []string
	}
	candidates := []candidate{{bin: "python3"}, {bin: "python"}}
	if strings.EqualFold(strings.TrimSpace(goos), "windows") {
		candidates = []candidate{{bin: "py", args: []string{"-3"}}, {bin: "python"}, {bin: "python3"}}
	}
	for _, item := range candidates {
		if path, err := lookup(item.bin); err == nil && strings.TrimSpace(path) != "" {
			return path, append([]string(nil), item.args...)
		}
	}
	return candidates[0].bin, append([]string(nil), candidates[0].args...)
}

func parseSlicerPythonCommand(raw string) (string, []string) {
	if _, err := os.Stat(raw); err == nil {
		return raw, nil
	}
	if strings.HasPrefix(raw, "\"") {
		if end := strings.Index(raw[1:], "\""); end >= 0 {
			bin := raw[1 : end+1]
			rest := strings.TrimSpace(raw[end+2:])
			if rest == "" {
				return bin, nil
			}
			return bin, strings.Fields(rest)
		}
	}
	parts := strings.Fields(raw)
	if len(parts) > 1 {
		return parts[0], parts[1:]
	}
	return raw, nil
}

func boolValue(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true") || strings.TrimSpace(v) == "1"
	case float64:
		return v != 0
	case int:
		return v != 0
	case int64:
		return v != 0
	default:
		return false
	}
}

func safeSlicerFilename(filename string) string {
	name := pathpkg.Base(strings.ReplaceAll(strings.TrimSpace(filename), "\\", "/"))
	if name == "." || name == "/" || name == "" {
		return "model.3mf"
	}
	replacer := strings.NewReplacer("/", "_", "\\", "_", "\x00", "_")
	name = replacer.Replace(name)
	if len([]rune(name)) > 180 {
		runes := []rune(name)
		name = string(runes[:180])
	}
	return name
}

func slicerSourceExt(filename string) string {
	lower := strings.ToLower(filename)
	if strings.HasSuffix(lower, ".gcode.3mf") {
		return "3mf"
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), ".")
	return ext
}

func inspectSlicerSource(path string, filename string) map[string]any {
	ext := slicerSourceExt(filename)
	result := map[string]any{
		"filename": filename, "file_ext": ext, "format": strings.ToUpper(ext), "supported": true,
		"plates":       []any{map[string]any{"id": "plate_1", "index": 1, "name": "盘 1", "object_count": 1}},
		"object_count": 1, "warnings": []any{},
	}
	if ext != "3mf" {
		return result
	}
	reader, err := zip.OpenReader(path)
	if err != nil {
		result["supported"] = false
		result["warnings"] = []any{"3MF 文件不是有效的 zip 包"}
		return result
	}
	defer reader.Close()
	indices := map[int]bool{}
	names := map[string]bool{}
	for _, item := range reader.File {
		names[item.Name] = true
		if strings.HasPrefix(item.Name, "Metadata/plate_") {
			raw := strings.TrimPrefix(filepath.Base(item.Name), "plate_")
			raw = strings.TrimSuffix(raw, filepath.Ext(raw))
			if index, err := strconv.Atoi(raw); err == nil && index > 0 {
				indices[index] = true
			}
		}
	}
	project := readBambu3MFProjectSettings(reader.File, names)
	buildVolume := slicer3MFBuildVolume(project)
	metadata := readBambu3MFMetadata(reader.File, names, buildVolume)
	plateMetaByIndex := map[int]map[string]any{}
	for _, item := range anySlice(metadata["plates"]) {
		meta := mapValue(item)
		index := int(int64Value(meta["index"]))
		if index > 0 {
			indices[index] = true
			plateMetaByIndex[index] = meta
		}
	}
	plates := []any{}
	for index := 1; index <= 64; index++ {
		if !indices[index] {
			continue
		}
		meta := plateMetaByIndex[index]
		plates = append(plates, map[string]any{
			"id":             fmt.Sprintf("plate_%d", index),
			"index":          index,
			"name":           firstNonEmpty(stringValue(meta["name"]), fmt.Sprintf("盘 %d", index)),
			"bed_type":       stringValue(meta["bed_type"]),
			"object_count":   int64Value(meta["object_count"]),
			"has_gcode":      names[fmt.Sprintf("Metadata/plate_%d.gcode", index)],
			"has_thumbnail":  names[fmt.Sprintf("Metadata/plate_%d.png", index)] || names[fmt.Sprintf("Metadata/plate_%d.jpg", index)],
			"thumbnail_file": stringValue(meta["thumbnail_file"]),
			"gcode_file":     stringValue(meta["gcode_file"]),
		})
	}
	if len(plates) == 0 {
		plates = []any{map[string]any{"id": "plate_1", "index": 1, "name": "盘 1", "object_count": 1}}
	}
	result["plates"] = plates
	result["entry_count"] = len(reader.File)
	result["objects"] = anySlice(metadata["objects"])
	result["project_instances"] = anySlice(metadata["project_instances"])
	result["project"] = project
	result["build_volume"] = buildVolume
	if count := len(anySlice(metadata["project_instances"])); count > 0 {
		result["object_count"] = count
	} else if count := len(anySlice(metadata["objects"])); count > 0 {
		result["object_count"] = count
	}
	return result
}

type slicerXMLNode struct {
	XMLName  xml.Name        `xml:""`
	Attr     []xml.Attr      `xml:",any,attr"`
	Children []slicerXMLNode `xml:",any"`
}

func readSlicerZipEntry(files []*zip.File, name string, limit int64) []byte {
	for _, item := range files {
		if item.Name != name {
			continue
		}
		handle, err := item.Open()
		if err != nil {
			return nil
		}
		data, readErr := io.ReadAll(io.LimitReader(handle, limit))
		_ = handle.Close()
		if readErr != nil {
			return nil
		}
		return data
	}
	return nil
}

func readBambu3MFProjectSettings(files []*zip.File, names map[string]bool) map[string]any {
	if !names["Metadata/project_settings.config"] {
		return map[string]any{}
	}
	raw := readSlicerZipEntry(files, "Metadata/project_settings.config", 32*1024*1024)
	var payload map[string]any
	if len(raw) == 0 || json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}), &payload) != nil {
		return map[string]any{}
	}
	result := map[string]any{}
	for _, key := range []string{"printer_model", "printer_variant", "default_print_profile", "curr_bed_type", "printable_area", "bed_exclude_area", "printable_height"} {
		value := payload[key]
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			continue
		}
		result[key] = value
	}
	return result
}

func slicer3MFBuildVolume(project map[string]any) map[string]any {
	parsePoints := func(value any) [][2]float64 {
		points := [][2]float64{}
		for _, raw := range anySlice(value) {
			parts := strings.SplitN(strings.ToLower(strings.TrimSpace(stringValue(raw))), "x", 2)
			if len(parts) != 2 {
				continue
			}
			x, xErr := strconv.ParseFloat(parts[0], 64)
			y, yErr := strconv.ParseFloat(parts[1], 64)
			if xErr == nil && yErr == nil {
				points = append(points, [2]float64{x, y})
			}
		}
		return points
	}
	points := parsePoints(project["printable_area"])
	excludePoints := parsePoints(project["bed_exclude_area"])
	if len(points) == 0 {
		points = [][2]float64{{0, 0}, {256, 0}, {256, 256}, {0, 256}}
	}
	pointValues := func(points [][2]float64) []any {
		result := make([]any, 0, len(points))
		for _, point := range points {
			result = append(result, []any{point[0], point[1]})
		}
		return result
	}
	minX, maxX, minY, maxY := 0.0, 256.0, 0.0, 256.0
	if len(points) > 0 {
		minX, maxX, minY, maxY = points[0][0], points[0][0], points[0][1], points[0][1]
		for _, point := range points[1:] {
			if point[0] < minX {
				minX = point[0]
			}
			if point[0] > maxX {
				maxX = point[0]
			}
			if point[1] < minY {
				minY = point[1]
			}
			if point[1] > maxY {
				maxY = point[1]
			}
		}
	}
	height, _ := float64FromAny(project["printable_height"])
	return map[string]any{
		"width": maxX - minX, "depth": maxY - minY, "height": height,
		"origin": []any{minX, minY}, "center": []any{(minX + maxX) / 2, (minY + maxY) / 2},
		"printable_area": pointValues(points), "bed_exclude_area": pointValues(excludePoints),
	}
}

func read3MFBuildItems(files []*zip.File, names map[string]bool) []map[string]any {
	candidates := []string{}
	if names["3D/3dmodel.model"] {
		candidates = append(candidates, "3D/3dmodel.model")
	}
	for name := range names {
		if strings.HasPrefix(name, "3D/") && strings.Count(name, "/") == 1 && strings.HasSuffix(name, ".model") && name != "3D/3dmodel.model" {
			candidates = append(candidates, name)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	if candidates[0] != "3D/3dmodel.model" {
		sort.Strings(candidates)
	}
	raw := readSlicerZipEntry(files, candidates[0], 64*1024*1024)
	var root slicerXMLNode
	if len(raw) == 0 || xml.Unmarshal(raw, &root) != nil {
		return nil
	}
	result := []map[string]any{}
	occurrences := map[string]int{}
	for _, child := range root.Children {
		if child.XMLName.Local != "build" {
			continue
		}
		for _, item := range child.Children {
			if item.XMLName.Local != "item" {
				continue
			}
			objectID := firstNonEmpty(xmlAttr(item.Attr, "objectid"), xmlAttr(item.Attr, "object_id"))
			occurrence := occurrences[objectID]
			occurrences[objectID] = occurrence + 1
			result = append(result, map[string]any{
				"index": len(result), "object_id": objectID, "occurrence": occurrence, "transform": parse3MFTransform(xmlAttr(item.Attr, "transform")),
			})
		}
		break
	}
	return result
}

// Bambu Studio spaces plates on a square grid with a 20% gap. Some exporters
// already write local coordinates; only translate points on the expected bed.
func slicerPlatePosition(x, y, width, depth float64, plate, count int) (float64, float64) {
	if plate <= 1 || plate > count || width <= 0 || depth <= 0 {
		return x, y
	}
	cols := int(math.Ceil(math.Sqrt(float64(count))))
	localX := x - float64((plate-1)%cols)*width*1.2
	localY := y + float64((plate-1)/cols)*depth*1.2
	if math.Abs(localX) <= width/2 && math.Abs(localY) <= depth/2 {
		return localX, localY
	}
	return x, y
}

func readBambu3MFMetadata(files []*zip.File, names map[string]bool, buildVolume map[string]any) map[string]any {
	result := map[string]any{"plates": []any{}, "objects": []any{}, "project_instances": []any{}}
	if !names["Metadata/model_settings.config"] {
		return result
	}
	raw := readSlicerZipEntry(files, "Metadata/model_settings.config", 32*1024*1024)
	if len(raw) == 0 {
		return result
	}
	var root slicerXMLNode
	if err := xml.Unmarshal(raw, &root); err != nil {
		return result
	}
	objects := map[string]map[string]any{}
	rawPlates := []map[string]any{}
	transforms := map[string]map[string]any{}
	buildItemsByObject := map[string][]map[string]any{}
	for _, item := range read3MFBuildItems(files, names) {
		objectID := stringValue(item["object_id"])
		buildItemsByObject[objectID] = append(buildItemsByObject[objectID], item)
	}
	for _, child := range root.Children {
		switch child.XMLName.Local {
		case "object":
			objectID := strings.TrimSpace(xmlAttr(child.Attr, "id"))
			if objectID == "" {
				continue
			}
			meta := xmlMetadataMap(child)
			objects[objectID] = map[string]any{"id": objectID, "name": firstNonEmpty(meta["name"], "对象 "+objectID), "metadata": stringMapToAny(meta)}
		case "plate":
			rawPlates = append(rawPlates, map[string]any{"metadata": stringMapToAny(xmlMetadataMap(child)), "model_instances": xmlPlateInstances(child)})
		case "assemble":
			for _, item := range child.Children {
				if item.XMLName.Local != "assemble_item" {
					continue
				}
				objectID := strings.TrimSpace(xmlAttr(item.Attr, "object_id"))
				instanceID := strings.TrimSpace(xmlAttr(item.Attr, "instance_id"))
				if objectID == "" && instanceID == "" {
					continue
				}
				transforms[objectID+"#"+instanceID] = parse3MFTransform(xmlAttr(item.Attr, "transform"))
			}
		}
	}
	plates := []any{}
	projectInstances := []any{}
	objectOccurrences := map[string]int{}
	center := anySlice(buildVolume["center"])
	centerX, centerY := 128.0, 128.0
	if len(center) > 0 {
		centerX, _ = float64FromAny(center[0])
	}
	if len(center) > 1 {
		centerY, _ = float64FromAny(center[1])
	}
	width, _ := float64FromAny(buildVolume["width"])
	depth, _ := float64FromAny(buildVolume["depth"])
	for fallbackIndex, plate := range rawPlates {
		meta := mapValue(plate["metadata"])
		index := positiveIntAny(meta["plater_id"], fallbackIndex+1)
		plateID := fmt.Sprintf("plate_%d", index)
		modelInstances := anySlice(plate["model_instances"])
		plates = append(plates, map[string]any{
			"id":             plateID,
			"index":          index,
			"name":           firstNonEmpty(stringValue(meta["plater_name"]), fmt.Sprintf("盘 %d", index)),
			"bed_type":       stringValue(meta["bed_type"]),
			"object_count":   len(modelInstances),
			"thumbnail_file": stringValue(meta["thumbnail_file"]),
			"gcode_file":     stringValue(meta["gcode_file"]),
		})
		for _, rawInstance := range modelInstances {
			modelInstance := mapValue(rawInstance)
			objectID := stringValue(modelInstance["object_id"])
			instanceID := stringValue(modelInstance["instance_id"])
			objectMeta := objects[objectID]
			occurrence := objectOccurrences[objectID]
			objectOccurrences[objectID] = occurrence + 1
			buildItems := buildItemsByObject[objectID]
			buildItem := map[string]any{}
			if occurrence < len(buildItems) {
				buildItem = buildItems[occurrence]
			}
			assembleTransform := transforms[objectID+"#"+instanceID]
			sourceTransform := mapValue(buildItem["transform"])
			if len(sourceTransform) == 0 {
				sourceTransform = assembleTransform
			}
			sourcePosition := anySlice(sourceTransform["position"])
			sourceX, sourceY := 0.0, 0.0
			if len(sourcePosition) > 0 {
				sourceX, _ = float64FromAny(sourcePosition[0])
			}
			if len(sourcePosition) > 1 {
				sourceY, _ = float64FromAny(sourcePosition[1])
			}
			localX, localY := slicerPlatePosition(sourceX-centerX, sourceY-centerY, width, depth, index, len(rawPlates))
			projectInstances = append(projectInstances, map[string]any{
				"source_plate_id":         plateID,
				"source_plate_index":      index,
				"object_id":               objectID,
				"instance_id":             instanceID,
				"identify_id":             stringValue(modelInstance["identify_id"]),
				"name":                    firstNonEmpty(stringValue(objectMeta["name"]), "对象 "+firstNonEmpty(objectID, instanceID)),
				"source_build_occurrence": occurrence,
				"source_build_index":      buildItem["index"],
				"source_transform":        sourceTransform,
				"assemble_transform":      assembleTransform,
				"transform": map[string]any{
					"position": []any{localX, localY, 0},
					"rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1},
				},
			})
		}
	}
	objectItems := []any{}
	for _, item := range objects {
		objectItems = append(objectItems, item)
	}
	result["plates"] = plates
	result["objects"] = objectItems
	result["project_instances"] = projectInstances
	return result
}

func xmlAttr(attrs []xml.Attr, name string) string {
	for _, attr := range attrs {
		if attr.Name.Local == name {
			return attr.Value
		}
	}
	return ""
}

func xmlMetadataMap(node slicerXMLNode) map[string]string {
	result := map[string]string{}
	for _, child := range node.Children {
		if child.XMLName.Local != "metadata" {
			continue
		}
		key := strings.TrimSpace(xmlAttr(child.Attr, "key"))
		if key != "" {
			result[key] = xmlAttr(child.Attr, "value")
		}
	}
	return result
}

func xmlPlateInstances(node slicerXMLNode) []any {
	result := []any{}
	for _, child := range node.Children {
		if child.XMLName.Local != "model_instance" {
			continue
		}
		meta := xmlMetadataMap(child)
		result = append(result, map[string]any{
			"object_id":   meta["object_id"],
			"instance_id": meta["instance_id"],
			"identify_id": meta["identify_id"],
		})
	}
	return result
}

func parse3MFTransform(raw string) map[string]any {
	values := []any{}
	floatValues := []float64{}
	for _, item := range strings.Fields(strings.ReplaceAll(raw, ",", " ")) {
		value, err := strconv.ParseFloat(item, 64)
		if err != nil {
			continue
		}
		values = append(values, value)
		floatValues = append(floatValues, value)
	}
	if len(floatValues) == 12 {
		return map[string]any{"matrix": values, "position": []any{floatValues[9], floatValues[10], floatValues[11]}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}
	}
	if len(floatValues) == 16 {
		return map[string]any{"matrix": values, "position": []any{floatValues[12], floatValues[13], floatValues[14]}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}
	}
	return map[string]any{"position": []any{0, 0, 0}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}
}

func stringMapToAny(values map[string]string) map[string]any {
	result := map[string]any{}
	for key, value := range values {
		result[key] = value
	}
	return result
}

func positiveIntAny(value any, fallback int) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(stringValue(value)))
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func slicerSourceThumbnail(path string, filename string) ([]byte, string) {
	if slicerSourceExt(filename) == "3mf" {
		reader, err := zip.OpenReader(path)
		if err == nil {
			defer reader.Close()
			candidates := []string{
				"Metadata/plate_1.png", "Metadata/plate_1.jpg", "Metadata/plate_1.jpeg",
				"Metadata/thumbnail.png", "Metadata/thumbnail.jpg", "Metadata/cover.png", "Metadata/cover.jpg",
			}
			for _, item := range reader.File {
				lower := strings.ToLower(item.Name)
				if strings.HasPrefix(item.Name, "Metadata/plate_") && (strings.HasSuffix(lower, ".png") || strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".jpeg")) {
					candidates = append(candidates, item.Name)
				}
			}
			files := map[string]*zip.File{}
			for _, item := range reader.File {
				files[item.Name] = item
			}
			for _, candidate := range candidates {
				item := files[candidate]
				if item == nil {
					continue
				}
				handle, err := item.Open()
				if err != nil {
					continue
				}
				raw, readErr := io.ReadAll(io.LimitReader(handle, 16*1024*1024))
				_ = handle.Close()
				if readErr != nil || len(raw) == 0 {
					continue
				}
				mediaType := "image/png"
				if strings.HasSuffix(strings.ToLower(candidate), ".jpg") || strings.HasSuffix(strings.ToLower(candidate), ".jpeg") {
					mediaType = "image/jpeg"
				}
				return raw, mediaType
			}
		}
	}
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="320" height="220" viewBox="0 0 320 220"><rect width="320" height="220" rx="24" fill="#f8fafc"/><path d="M72 152h176l-32-84H104z" fill="#e2e8f0" stroke="#94a3b8" stroke-width="4"/><path d="M104 68l56 38 56-38M160 106v74" fill="none" stroke="#64748b" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/><text x="160" y="202" text-anchor="middle" font-family="Arial,sans-serif" font-size="18" fill="#334155">3D MODEL</text></svg>`), "image/svg+xml"
}

func initialSlicerManifest(name string, sources []map[string]any) map[string]any {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" && len(sources) > 0 {
		cleanName = strings.TrimSuffix(stringValue(sources[0]["filename"]), filepath.Ext(stringValue(sources[0]["filename"])))
	}
	if cleanName == "" {
		cleanName = "未命名草稿"
	}
	firstInspect := map[string]any{}
	if len(sources) > 0 {
		firstInspect = mapValue(sources[0]["inspect"])
	}
	sourceProject := mapValue(firstInspect["project"])
	buildVolume := mapValue(firstInspect["build_volume"])
	if len(buildVolume) == 0 {
		buildVolume = slicer3MFBuildVolume(map[string]any{})
	}
	buildWidth, _ := float64FromAny(buildVolume["width"])
	buildDepth, _ := float64FromAny(buildVolume["depth"])
	plateCount := 1
	if len(sources) > 0 {
		inspect := mapValue(sources[0]["inspect"])
		plates := anySlice(inspect["plates"])
		if len(plates) > 0 {
			plateCount = len(plates)
		}
	}
	plates := []any{}
	if len(sources) > 0 {
		for index, item := range anySlice(mapValue(sources[0]["inspect"])["plates"]) {
			plate := mapValue(item)
			plates = append(plates, map[string]any{
				"id":       firstNonEmpty(stringValue(plate["id"]), fmt.Sprintf("plate_%d", index+1)),
				"name":     firstNonEmpty(stringValue(plate["name"]), fmt.Sprintf("盘 %d", index+1)),
				"bed_type": stringValue(plate["bed_type"]),
				"width":    buildWidth,
				"depth":    buildDepth,
				"objects":  []any{},
			})
		}
	}
	if len(plates) == 0 {
		for index := 1; index <= plateCount; index++ {
			plates = append(plates, map[string]any{"id": fmt.Sprintf("plate_%d", index), "name": fmt.Sprintf("盘 %d", index), "bed_type": "", "objects": []any{}})
		}
	}
	sourceItems := []any{}
	instances := map[string]any{}
	staging := []any{}
	for _, source := range sources {
		sourceID := fmt.Sprintf("src_%d", int64Value(source["id"]))
		sourceItems = append(sourceItems, map[string]any{
			"id": sourceID, "db_id": int64Value(source["id"]), "filename": source["filename"],
			"path": source["path"], "sha256": source["sha256"], "inspect": source["inspect"],
		})
	}
	if len(sources) == 1 && strings.EqualFold(stringValue(mapValue(sources[0]["inspect"])["file_ext"]), "3mf") {
		source := sources[0]
		sourceID := fmt.Sprintf("src_%d", int64Value(source["id"]))
		projectInstances := anySlice(mapValue(source["inspect"])["project_instances"])
		if len(projectInstances) > 0 {
			for index, raw := range projectInstances {
				item := mapValue(raw)
				instanceID := fmt.Sprintf("inst_%d", index+1)
				plateID := firstNonEmpty(stringValue(item["source_plate_id"]), "plate_1")
				transform := mapValue(item["transform"])
				normalizedTransform := defaultSlicerTransform(transform)
				instances[instanceID] = map[string]any{
					"source_id":               sourceID,
					"object_ref":              "object_" + firstNonEmpty(stringValue(item["object_id"]), fmt.Sprint(index+1)),
					"source_plate_id":         plateID,
					"source_plate_index":      item["source_plate_index"],
					"source_instance_id":      item["instance_id"],
					"source_build_occurrence": item["source_build_occurrence"],
					"source_build_index":      item["source_build_index"],
					"source_transform":        mapValue(item["source_transform"]),
					"assemble_transform":      mapValue(item["assemble_transform"]),
					"name":                    firstNonEmpty(stringValue(item["name"]), strings.TrimSuffix(stringValue(source["filename"]), filepath.Ext(stringValue(source["filename"])))),
					"plate_id":                plateID,
					"filament_index":          0,
					"transform":               normalizedTransform,
					"locked":                  false,
					"visible":                 true,
				}
				addSlicerObjectToPlate(plates, plateID, instanceID)
			}
		} else if len(plates) > 1 {
			baseName := strings.TrimSuffix(stringValue(source["filename"]), filepath.Ext(stringValue(source["filename"])))
			for index, rawPlate := range plates {
				plate := mapValue(rawPlate)
				instanceID := fmt.Sprintf("inst_%d", index+1)
				plateID := firstNonEmpty(stringValue(plate["id"]), fmt.Sprintf("plate_%d", index+1))
				instances[instanceID] = map[string]any{
					"source_id":          sourceID,
					"object_ref":         plateID,
					"source_plate_id":    plateID,
					"source_plate_index": index + 1,
					"name":               baseName + " · " + firstNonEmpty(stringValue(plate["name"]), fmt.Sprintf("盘 %d", index+1)),
					"plate_id":           plateID,
					"filament_index":     0,
					"transform":          map[string]any{"position": []any{0, 0, 0}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}},
					"locked":             false,
					"visible":            true,
				}
				addSlicerObjectToPlate(plates, plateID, instanceID)
			}
		} else {
			instanceID := "inst_1"
			staging = append(staging, instanceID)
			instances[instanceID] = defaultSlicerInstance(sourceID, stringValue(source["filename"]), 1)
		}
	} else {
		for index, source := range sources {
			instanceID := fmt.Sprintf("inst_%d", index+1)
			staging = append(staging, instanceID)
			instances[instanceID] = defaultSlicerInstance(fmt.Sprintf("src_%d", int64Value(source["id"])), stringValue(source["filename"]), index+1)
		}
	}
	now := time.Now().Format(time.RFC3339)
	return map[string]any{
		"schema": "bambu-deck.slicer-draft.v1", "name": cleanName, "sources": sourceItems,
		"source_project": sourceProject, "build_volume": buildVolume,
		"plates": plates, "staging": staging, "instances": instances,
		"presets": map[string]any{"printer": "", "process": stringValue(sourceProject["default_print_profile"]), "filaments": []any{}},
		"slice_params": map[string]any{
			"layer_height": "0.20", "bed_type": normalizedSlicerBedType(stringValue(sourceProject["curr_bed_type"])),
		},
		"created_at": now,
		"updated_at": now,
	}
}

func appendSlicerSourcesToManifest(manifest map[string]any, sources []map[string]any) (map[string]any, []string) {
	result := map[string]any{}
	if raw, err := json.Marshal(manifest); err == nil {
		_ = json.Unmarshal(raw, &result)
	}
	if len(result) == 0 {
		for key, value := range manifest {
			result[key] = value
		}
	}
	sourceItems := anySlice(result["sources"])
	instances := mapValue(result["instances"])
	existingSourceIDs := map[string]bool{}
	for _, raw := range sourceItems {
		if sourceID := stringValue(mapValue(raw)["id"]); sourceID != "" {
			existingSourceIDs[sourceID] = true
		}
	}
	nextInstance := 1
	for instanceID := range instances {
		if value, err := strconv.Atoi(strings.TrimPrefix(instanceID, "inst_")); err == nil && strings.HasPrefix(instanceID, "inst_") && value >= nextInstance {
			nextInstance = value + 1
		}
	}
	addedIDs := []string{}
	for _, source := range sources {
		seeded := initialSlicerManifest("", []map[string]any{source})
		for _, raw := range anySlice(seeded["sources"]) {
			item := mapValue(raw)
			sourceID := stringValue(item["id"])
			if sourceID != "" && !existingSourceIDs[sourceID] {
				sourceItems = append(sourceItems, item)
				existingSourceIDs[sourceID] = true
			}
		}
		for _, raw := range mapValue(seeded["instances"]) {
			for instances[fmt.Sprintf("inst_%d", nextInstance)] != nil {
				nextInstance++
			}
			instanceID := fmt.Sprintf("inst_%d", nextInstance)
			nextInstance++
			instance := mapValue(raw)
			instance["plate_id"] = ""
			instances[instanceID] = instance
			addedIDs = append(addedIDs, instanceID)
		}
	}
	staging := []any{}
	for instanceID, raw := range instances {
		if stringValue(mapValue(raw)["plate_id"]) == "" {
			staging = append(staging, instanceID)
		}
	}
	sort.Slice(staging, func(left, right int) bool { return stringValue(staging[left]) < stringValue(staging[right]) })
	for _, raw := range anySlice(result["plates"]) {
		plate := mapValue(raw)
		plateID := stringValue(plate["id"])
		objects := []any{}
		for instanceID, rawInstance := range instances {
			if stringValue(mapValue(rawInstance)["plate_id"]) == plateID {
				objects = append(objects, instanceID)
			}
		}
		sort.Slice(objects, func(left, right int) bool { return stringValue(objects[left]) < stringValue(objects[right]) })
		plate["objects"] = objects
	}
	result["sources"] = sourceItems
	result["instances"] = instances
	result["staging"] = staging
	return result, addedIDs
}

func normalizedSlicerBedType(value string) string {
	clean := strings.ToLower(strings.TrimSpace(value))
	clean = strings.NewReplacer(" ", "", "_", "", "-", "").Replace(clean)
	aliases := map[string]string{
		"texturedpeiplate": "textured_plate", "texturedplate": "textured_plate",
		"smoothpeiplate": "smooth_pei_plate", "highrectangleplate": "hot_plate", "hotplate": "hot_plate",
		"engineeringplate": "eng_plate", "engplate": "eng_plate", "supertackplate": "supertack_plate", "coolplate": "cool_plate",
	}
	if normalized := aliases[clean]; normalized != "" {
		return normalized
	}
	return value
}

func defaultSlicerInstance(sourceID string, filename string, index int) map[string]any {
	return map[string]any{
		"source_id": sourceID, "object_ref": fmt.Sprintf("object_%d", index),
		"name":     strings.TrimSuffix(filename, filepath.Ext(filename)),
		"plate_id": "", "filament_index": 0,
		"transform": map[string]any{"position": []any{0, 0, 0}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}},
		"locked":    false, "visible": true,
	}
}

func defaultSlicerTransform(values map[string]any) map[string]any {
	result := map[string]any{
		"position": []any{0, 0, 0},
		"rotation": []any{0, 0, 0},
		"scale":    []any{1, 1, 1},
	}
	for _, key := range []string{"position", "rotation", "scale", "matrix"} {
		if value := values[key]; value != nil {
			result[key] = value
		}
	}
	return result
}

func addSlicerObjectToPlate(plates []any, plateID string, instanceID string) {
	for _, raw := range plates {
		plate := mapValue(raw)
		if stringValue(plate["id"]) != plateID {
			continue
		}
		objects := anySlice(plate["objects"])
		plate["objects"] = append(objects, instanceID)
		return
	}
}

func writeSlicerDryRunPackage(path string, manifest map[string]any, targetPlateID string, plateIndex int) error {
	_, selectedInstanceIDs, err := selectedSlicerSourcePaths(manifest, targetPlateID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	defer archive.Close()
	gcodeName := fmt.Sprintf("Metadata/plate_%d.gcode", plateIndex)
	gcode := []byte(fmt.Sprintf("; generated by bambu-deck go slicer dry-run\n; project = %s\n; selected_instances = %d\n; filament_type = PLA\n; nozzle_diameter = 0.4\nM73 P100 R0\n", stringValue(manifest["name"]), len(selectedInstanceIDs)))
	if err := writeZipEntry(archive, gcodeName, gcode); err != nil {
		return err
	}
	if err := writeZipEntry(archive, gcodeName+".md5", []byte(fmt.Sprintf("%x", md5.Sum(gcode)))); err != nil {
		return err
	}
	if err := writeZipEntry(archive, fmt.Sprintf("Metadata/plate_%d.json", plateIndex), mustJSONBytes(map[string]any{"bed_type": "textured_plate", "filament_ids": []any{0}, "filament_colors": []any{"#FFFFFF"}, "nozzle_diameter": 0.4, "version": 2})); err != nil {
		return err
	}
	if err := writeZipEntry(archive, "Metadata/project_settings.config", mustJSONBytes(map[string]any{"printer_model": "P1S", "filament_type": []any{"PLA"}, "filament_colour": []any{"#FFFFFF"}, "layer_height": stringValue(mapValue(manifest["slice_params"])["layer_height"])})); err != nil {
		return err
	}
	if err := writeZipEntry(archive, "Metadata/model_settings.config", []byte("{}")); err != nil {
		return err
	}
	return writeZipEntry(archive, "Metadata/slice_info.config", []byte("{}"))
}

func selectedSlicerSourcePaths(manifest map[string]any, targetPlateID string) ([]string, []string, error) {
	instanceIDs, err := selectedSlicerInstanceIDs(manifest, targetPlateID)
	if err != nil {
		return nil, nil, err
	}
	if len(instanceIDs) == 0 {
		return nil, nil, fmt.Errorf("目标盘没有可切片模型，请先把模型放到当前盘")
	}
	sources := map[string]map[string]any{}
	for _, raw := range anySlice(manifest["sources"]) {
		item := mapValue(raw)
		if sourceID := stringValue(item["id"]); sourceID != "" {
			sources[sourceID] = item
		}
	}
	instances := mapValue(manifest["instances"])
	paths := []string{}
	seen := map[string]bool{}
	for _, instanceID := range instanceIDs {
		instance := mapValue(instances[instanceID])
		if visible, ok := instance["visible"].(bool); ok && !visible {
			continue
		}
		source := sources[stringValue(instance["source_id"])]
		path := stringValue(source["path"])
		if path == "" || seen[path] {
			continue
		}
		if info, statErr := os.Stat(path); statErr == nil && !info.IsDir() {
			paths = append(paths, path)
			seen[path] = true
		}
	}
	if len(paths) == 0 {
		return nil, instanceIDs, fmt.Errorf("目标盘模型源文件不存在或不可读取")
	}
	return paths, instanceIDs, nil
}

func selectedSlicerInstanceIDs(manifest map[string]any, targetPlateID string) ([]string, error) {
	target := strings.TrimSpace(targetPlateID)
	if target == "" {
		target = "plate_1"
	}
	plates := anySlice(manifest["plates"])
	instances := mapValue(manifest["instances"])
	knownPlate := len(plates) == 0
	seen := map[string]bool{}
	result := []string{}
	for _, raw := range plates {
		plate := mapValue(raw)
		if stringValue(plate["id"]) != target {
			continue
		}
		knownPlate = true
		for _, objectID := range anySlice(plate["objects"]) {
			id := stringValue(objectID)
			instance := mapValue(instances[id])
			assignedPlate := stringValue(instance["plate_id"])
			if assignedPlate != "" && assignedPlate != target {
				continue
			}
			if id != "" && !seen[id] {
				seen[id] = true
				result = append(result, id)
			}
		}
	}
	if !knownPlate {
		return nil, fmt.Errorf("目标盘不存在: %s", target)
	}
	for instanceID, raw := range instances {
		instance := mapValue(raw)
		if stringValue(instance["plate_id"]) != target {
			continue
		}
		if instanceID != "" && !seen[instanceID] {
			seen[instanceID] = true
			result = append(result, instanceID)
		}
	}
	return result, nil
}

func writeZipEntry(archive *zip.Writer, name string, data []byte) error {
	writer, err := archive.Create(name)
	if err != nil {
		return err
	}
	_, err = writer.Write(data)
	return err
}

func targetPlateIndex(targetPlateID string) int {
	raw := strings.TrimPrefix(strings.TrimSpace(targetPlateID), "plate_")
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 1
	}
	return value
}

func mustJSONBytes(value any) []byte {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return []byte("{}")
	}
	return raw
}

func mapValue(value any) map[string]any {
	if item, ok := value.(map[string]any); ok {
		return item
	}
	return map[string]any{}
}

func anySlice(value any) []any {
	if items, ok := value.([]any); ok {
		return items
	}
	return []any{}
}
