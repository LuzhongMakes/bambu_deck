package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	pathpkg "path"
	"strconv"
	"strings"
	"sync"
	"time"

	"bambu-deck-go/internal/printers"
	farmstorage "bambu-deck-go/internal/storage"
	"bambu-deck-go/internal/threemf"
)

type storageThumbnailCacheEntry struct {
	data      []byte
	mediaType string
	expiresAt time.Time
	failure   bool
}

const storageCacheTTL = 10 * time.Minute

func (s *Server) handleStorageFiles(w http.ResponseWriter, r *http.Request, serial string) {
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	if errorText := localStorageUnavailableReason(printer); errorText != "" {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": errorText})
		return
	}
	if !s.storageReadEnabled() {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": "后台已关闭打印机存储读取"})
		return
	}
	source := storageSource(r.URL.Query().Get("source"))
	offset := queryInt(r, "offset", 0, 0, 1_000_000)
	limit := queryInt(r, "limit", 12, 1, 12)
	force := queryBool(r.URL.Query().Get("force"))
	if force && offset == 0 {
		if !s.allowStorageRefresh(printer.Serial, source, true) {
			force = false
		}
	}
	if force && offset == 0 {
		s.refreshStorageFiles(r.Context(), printer, source)
	}
	cache, err := s.store.GetStorageFileCache(printer.Serial, source)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	refreshing := false
	if !force && offset == 0 && storageCacheExpiredWithTTL(cache, s.cfg.StorageCacheTTL) {
		refreshing = s.scheduleStorageRefresh(printer, source)
	}
	end := offset + limit
	if end > len(cache.Files) {
		end = len(cache.Files)
	}
	page := []map[string]any{}
	if offset < len(cache.Files) {
		page = cloneMapList(cache.Files[offset:end])
	}
	changed := false
	for index, file := range page {
		if !storageFileNeedsHydration(file) {
			continue
		}
		data, downloadErr := s.downloadStorageFile(r.Context(), printer, stringValue(file["path"]))
		if downloadErr != nil {
			file["metadata_checked_at"] = time.Now().UTC().Format(time.RFC3339)
			file["metadata_error"] = downloadErr.Error()
			page[index] = file
			changed = true
			continue
		}
		metadata := threemf.Inspect(data).Metadata
		applyStorageMetadata(file, metadata)
		file["metadata_checked_at"] = time.Now().UTC().Format(time.RFC3339)
		delete(file, "metadata_error")
		page[index] = file
		changed = true
	}
	if changed {
		updated := cloneMapList(cache.Files)
		copy(updated[offset:end], page)
		_ = s.store.UpdateStorageFileCacheFiles(printer.Serial, source, updated)
	}
	for _, file := range page {
		path := stringValue(file["path"])
		file["thumbnail_url"] = "/api/printers/" + url.PathEscape(printer.Serial) + "/storage-thumbnail?path=" + url.QueryEscape(path)
		file["printable"] = strings.HasSuffix(strings.ToLower(path), ".3mf")
	}
	view := commandPrinterView(farmstorage.CommandPrinter{Serial: printer.Serial, Name: printer.Name, Model: printer.Model, Host: printer.Host, AccessCode: printer.AccessCode, Online: printer.Online, PrintStatus: printer.PrintStatus, NozzleDiameter: printer.NozzleDiameter, NozzleType: printer.NozzleType, BedType: printer.BedType, LocalMQTTEnabled: printer.LocalMQTTEnabled, LastStatusPayload: printer.LastStatusPayload})
	contextData := objectOrEmpty(view["storage_context"])
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "runtime": "go", "serial": printer.Serial, "limit": limit, "offset": offset,
		"print_block_reason": farmstorage.PrintBlockReason(printer.Model),
		"next_offset":        offset + len(page), "source": source, "refreshing": refreshing,
		"has_more": offset+len(page) < len(cache.Files), "last_read_at": cache.LastReadAt, "last_error": cache.LastError,
		"current_nozzle": map[string]any{"diameter": printer.NozzleDiameter, "type": printer.NozzleType},
		"ams_options":    listOrEmpty(contextData["ams_options"]), "files": page,
	})
}

func (s *Server) handleStorageThumbnail(w http.ResponseWriter, r *http.Request, serial string) {
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	if errorText := localStorageUnavailableReason(printer); errorText != "" {
		s.writeThumbnail(w, placeholderThumbnail("3MF"), "image/svg+xml")
		return
	}
	if !s.storageReadEnabled() {
		s.writeThumbnail(w, placeholderThumbnail("3MF"), "image/svg+xml")
		return
	}
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	data, mediaType, err := s.loadStorageThumbnail(r.Context(), printer, path)
	if err != nil {
		s.writeThumbnail(w, placeholderThumbnail(pathpkg.Base(path)), "image/svg+xml")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=600")
	s.writeThumbnail(w, data, mediaType)
}

func (s *Server) handleStorageDownload(w http.ResponseWriter, r *http.Request, serial string) {
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	if errorText := localStorageUnavailableReason(printer); errorText != "" {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": errorText})
		return
	}
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if !strings.HasSuffix(strings.ToLower(path), ".3mf") {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "只支持下载 .3mf 或 .gcode.3mf 文件"})
		return
	}
	data, err := s.downloadStorageFile(r.Context(), printer, path)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": "读取存储卡模型失败: " + err.Error()})
		return
	}
	filename := safe3MFDownloadFilename(pathpkg.Base(strings.ReplaceAll(path, "\\", "/")))
	w.Header().Set("Content-Type", "application/vnd.ms-package.3dmanufacturing-3dmodel+xml")
	w.Header().Set("Content-Disposition", attachmentHeader(filename))
	w.Header().Set("X-Bambu-Deck-Runtime", "go")
	setSecurityHeaders(w)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleStorageImportModel(w http.ResponseWriter, r *http.Request, serial string) {
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	if errorText := localStorageUnavailableReason(printer); errorText != "" {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": errorText})
		return
	}
	var payload struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	path := strings.TrimSpace(payload.Path)
	if !strings.HasSuffix(strings.ToLower(path), ".3mf") {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "只支持导入 .3mf 或 .gcode.3mf 文件"})
		return
	}
	data, err := s.downloadStorageFile(r.Context(), printer, path)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "runtime": "go", "detail": "读取存储卡模型失败: " + err.Error()})
		return
	}
	filename := safe3MFDownloadFilename(pathpkg.Base(strings.ReplaceAll(path, "\\", "/")))
	modelName := storageModelName(filename)
	fileSHA1 := sha1Hex(data)
	models, err := s.allModelDetails()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	for _, model := range models {
		for _, version := range versionsFromModel(model) {
			if strings.EqualFold(strings.TrimSpace(stringValue(version["file_sha1"])), fileSHA1) {
				s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "duplicate": true, "model_id": model["id"], "version_id": version["id"], "model_name": valueOrFallback(model["name"], modelName)})
				return
			}
		}
	}
	var targetModel map[string]any
	for _, model := range models {
		if strings.TrimSpace(stringValue(model["name"])) == modelName {
			targetModel = model
			break
		}
	}
	createdModel := targetModel == nil
	if createdModel {
		targetModel, err = s.store.CreateModel(modelName, "", nil)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
	}
	modelID, ok := numericID(targetModel["id"])
	if !ok {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": "模型编号无效"})
		return
	}
	version, err := s.importModelVersion(modelID, filename, map[string]any{}, data, fileSHA1)
	if err != nil {
		if createdModel {
			_, _ = s.store.DeleteModelIfEmpty(modelID)
		}
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": "导入模型库失败: " + err.Error()})
		return
	}
	_ = s.store.AddEvent(printer.Serial, "storage", "import model library "+path, map[string]any{"path": path, "model_id": modelID, "version_id": version["id"]})
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "duplicate": false, "model_id": modelID, "version_id": version["id"], "model_name": modelName})
}

func storageModelName(filename string) string {
	name := strings.TrimSpace(pathpkg.Base(strings.ReplaceAll(filename, "\\", "/")))
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, ".gcode.3mf") {
		name = name[:len(name)-len(".gcode.3mf")]
	} else if strings.HasSuffix(lower, ".3mf") {
		name = name[:len(name)-len(".3mf")]
	}
	if strings.TrimSpace(name) == "" {
		return "存储卡模型"
	}
	return strings.TrimSpace(name)
}

func (s *Server) handleStorageUpload(w http.ResponseWriter, r *http.Request, serial string) {
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	if errorText := localStorageUnavailableReason(printer); errorText != "" {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": errorText})
		return
	}
	if err := r.ParseMultipartForm(520 << 20); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "上传表单无效"})
		return
	}
	file, header, err := r.FormFile("model_file")
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请选择 .3mf 文件"})
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 512*1024*1024+1))
	if err != nil || len(data) == 0 || len(data) > 512*1024*1024 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "上传文件为空或超过 512MB"})
		return
	}
	var stored printers.StorageFile
	started := time.Now()
	err = s.withStorageAccess(r.Context(), printer.Serial, func() error {
		stored, err = s.storageTransport.UploadCache(r.Context(), printer, header.Filename, data)
		return err
	})
	s.recordPrinterDebug(printer.Serial, "storage.upload", err, time.Since(started), fmt.Sprintf("name=%s bytes=%d", pathpkg.Base(strings.ReplaceAll(header.Filename, "\\", "/")), len(data)))
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "serial": printer.Serial, "error": err.Error()})
		return
	}
	publicFile := storageFilePublic(stored)
	applyStorageMetadata(publicFile, threemf.Inspect(data).Metadata)
	publicFile["thumbnail_url"] = "/api/printers/" + url.PathEscape(printer.Serial) + "/storage-thumbnail?path=" + url.QueryEscape(stored.Path)
	publicFile["printable"] = true
	_ = s.store.PrependStorageFileCache(printer.Serial, "cache", publicFile)
	s.invalidateStorageThumbnail(printer.Serial, stored.Path)
	_ = s.store.AddEvent(printer.Serial, "storage", "upload "+stored.Path, map[string]any{"path": stored.Path, "size": stored.Size})
	view := commandPrinterView(commandPrinterRecord(printer))
	contextData := objectOrEmpty(view["storage_context"])
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "runtime": "go", "serial": printer.Serial, "file": publicFile,
		"current_nozzle": map[string]any{"diameter": printer.NozzleDiameter, "type": printer.NozzleType},
		"ams_options":    listOrEmpty(contextData["ams_options"]),
	})
}

func (s *Server) handleStorageDelete(w http.ResponseWriter, r *http.Request, serial string) {
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	if errorText := localStorageUnavailableReason(printer); errorText != "" {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": errorText})
		return
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		_ = r.ParseForm()
	}
	path := strings.TrimSpace(r.FormValue("path"))
	if err := s.withStorageAccess(r.Context(), printer.Serial, func() error {
		started := time.Now()
		err := s.storageTransport.DeleteCache(r.Context(), printer, path)
		s.recordPrinterDebug(printer.Serial, "storage.delete", err, time.Since(started), "path="+path)
		return err
	}); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "serial": printer.Serial, "path": path, "error": err.Error()})
		return
	}
	_ = s.store.RemoveStorageFileCache(printer.Serial, "cache", path)
	s.invalidateStorageThumbnail(printer.Serial, path)
	_ = s.store.AddEvent(printer.Serial, "storage", "delete "+path, map[string]any{"path": path})
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "serial": printer.Serial, "path": path, "command": "storage-delete"})
}

func (s *Server) handlePrintStorageFile(w http.ResponseWriter, r *http.Request, serial string) {
	printer, err := s.commandPrinter(serial)
	if err != nil {
		s.writePrinterLookupError(w, err)
		return
	}
	if reason := farmstorage.PrintBlockReason(printer.Model); reason != "" {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": reason})
		return
	}
	if errorText := localStorageUnavailableReason(printer); errorText != "" {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": errorText})
		return
	}
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		_ = r.ParseForm()
	}
	path := strings.TrimSpace(strings.TrimLeft(r.FormValue("path"), "/"))
	if !strings.HasSuffix(strings.ToLower(path), ".3mf") {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "Go 存储卡打印当前只支持 .3mf/.gcode.3mf"})
		return
	}
	raw, err := s.downloadStorageFile(r.Context(), printer, path)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "error": err.Error()})
		return
	}
	metadata := threemf.Inspect(raw).Metadata
	requirements := map[string]any{
		"nozzle": objectOrEmpty(metadata["nozzle"]), "filaments": listOrEmpty(metadata["filaments"]),
		"plate_gcode": valueOrFallback(metadata["plate_gcode"], "Metadata/plate_1.gcode"),
		"bed_type":    valueOrEmpty(metadata["bed_type"]), "printer_model": objectOrEmpty(metadata["printer_model"]),
	}
	useAMS := formBoolDefault(r.FormValue("use_ams"), true)
	selected := []any{}
	if r.MultipartForm != nil {
		for _, value := range r.MultipartForm.Value["ams_mapping"] {
			selected = append(selected, value)
		}
	} else {
		for _, value := range r.Form["ams_mapping"] {
			selected = append(selected, value)
		}
	}
	validationRequirements := requirements
	if !useAMS {
		validationRequirements = map[string]any{}
		for key, value := range requirements {
			validationRequirements[key] = value
		}
		validationRequirements["filaments"] = []any{}
		selected = nil
	}
	view := commandPrinterView(commandPrinterRecord(printer))
	mapping, err := validateBatchPrinter(printer, view, validationRequirements, selected)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	mirrorName, err := s.printerTransport.UploadProject(r.Context(), printer, pathpkg.Base(path), raw)
	if err != nil {
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": false, "runtime": "go", "serial": printer.Serial, "source": "local", "error": err.Error()})
		return
	}
	options := printOptionsForPrinter(batchPrintOptions{
		BedLeveling: formBoolDefault(r.FormValue("bed_leveling"), true), FlowCali: formBoolDefault(r.FormValue("flow_cali"), false),
		VibrationCali: formBoolDefault(r.FormValue("vibration_cali"), false), Timelapse: formBoolDefault(r.FormValue("timelapse"), false),
	}, printer)
	payload := printers.ProjectPayload(mirrorName, printers.ProjectOptions{
		PlateGCode: stringValue(requirements["plate_gcode"]), BedType: stringValue(requirements["bed_type"]),
		BedLeveling: options.BedLeveling, FlowCali: options.FlowCali, VibrationCali: options.VibrationCali,
		Timelapse: options.Timelapse, UseAMS: useAMS && len(mapping) > 0, AMSMapping: mapping,
	})
	result := s.printerTransport.PublishProject(r.Context(), printer, payload)
	if result.OK && !result.Rejected() && strings.TrimSpace(stringValue(requirements["bed_type"])) != "" {
		_ = s.store.UpdatePrinterBedType(printer.Serial, printers.ProjectBedType(stringValue(requirements["bed_type"])))
	}
	response := printerResultPayload(result)
	response["command"] = "print-storage-file"
	response["path"] = path
	response["print_file"] = mirrorName
	response["payload"] = payload
	response["requirements"] = requirements
	_ = s.store.AddEvent(printer.Serial, "print", fmt.Sprintf("storage print %s: %s", path, resultStatusText(result)), response)
	s.writeJSON(w, http.StatusOK, response)
}

func (s *Server) refreshStorageFiles(ctx context.Context, printer printers.Printer, source string) {
	if !s.storageReadEnabled() {
		return
	}
	var files []printers.StorageFile
	started := time.Now()
	err := s.withStorageAccess(ctx, printer.Serial, func() error {
		var scanErr error
		files, scanErr = s.storageTransport.Scan(ctx, printer, source)
		return scanErr
	})
	s.recordPrinterDebug(printer.Serial, "storage.scan."+source, err, time.Since(started), fmt.Sprintf("files=%d", len(files)))
	if err != nil {
		cache, _ := s.store.GetStorageFileCache(printer.Serial, source)
		_ = s.store.SaveStorageFileCache(printer.Serial, source, cache.Files, err.Error())
		_ = s.store.AddEvent(printer.Serial, "storage", "storage files refresh failed["+source+"]: "+err.Error(), map[string]any{"source": source})
		return
	}
	publicFiles := make([]map[string]any, 0, len(files))
	for _, file := range files {
		publicFiles = append(publicFiles, map[string]any{
			"path": file.Path, "name": file.Name, "kind": file.Kind, "size": file.Size, "modified": file.Modified,
			"nozzle": map[string]any{"diameter": nil, "type": "", "known": false}, "filaments": []any{},
			"plate_gcode": "", "bed_type": "", "printer_model": map[string]any{"known": false},
			"print_time": map[string]any{"known": false}, "filament_usage": map[string]any{"known": false},
		})
	}
	_ = s.store.SaveStorageFileCache(printer.Serial, source, publicFiles, "")
	_ = s.store.AddEvent(printer.Serial, "storage", fmt.Sprintf("storage files refreshed[%s]: %d", source, len(publicFiles)), map[string]any{"source": source, "count": len(publicFiles)})
}

func (s *Server) scheduleStorageRefresh(printer printers.Printer, source string) bool {
	key := printer.Serial + ":" + source
	if !s.allowStorageRefresh(printer.Serial, source, false) {
		return false
	}
	s.storageRefreshMu.Lock()
	if _, exists := s.refreshingStorage[key]; exists {
		s.storageRefreshMu.Unlock()
		return true
	}
	s.refreshingStorage[key] = struct{}{}
	s.storageRefreshMu.Unlock()
	go func() {
		defer func() {
			s.storageRefreshMu.Lock()
			delete(s.refreshingStorage, key)
			s.storageRefreshMu.Unlock()
		}()
		s.refreshStorageFiles(context.Background(), printer, source)
	}()
	return true
}

func storageCacheExpired(cache farmstorage.StorageFileCache) bool {
	return storageCacheExpiredWithTTL(cache, storageCacheTTL)
}

func storageCacheExpiredWithTTL(cache farmstorage.StorageFileCache, ttl time.Duration) bool {
	if cache.LastError != "" || cache.LastReadAt == "" {
		return true
	}
	readAt, err := time.Parse(time.RFC3339, cache.LastReadAt)
	if ttl <= 0 {
		ttl = storageCacheTTL
	}
	return err != nil || time.Since(readAt) >= ttl
}

func (s *Server) allowStorageRefresh(serial, source string, manual bool) bool {
	key := strings.ToUpper(strings.TrimSpace(serial)) + ":" + storageSource(source)
	now := time.Now()
	s.storageRefreshMu.Lock()
	defer s.storageRefreshMu.Unlock()
	if next, ok := s.storageRefreshNext[key]; ok && now.Before(next) {
		return false
	}
	cooldown := s.cfg.StorageCacheTTL
	if manual {
		cooldown = s.cfg.StorageManualRefreshCooldown
	}
	if cooldown <= 0 {
		return true
	}
	s.storageRefreshNext[key] = now.Add(cooldown)
	return true
}

func (s *Server) acquireStorageWorker(ctx context.Context) bool {
	if s.storageWorkers == nil {
		s.storageWorkers = make(chan struct{}, 2)
	}
	select {
	case s.storageWorkers <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *Server) releaseStorageWorker() {
	select {
	case <-s.storageWorkers:
	default:
	}
}

func (s *Server) lockStoragePrinter(serial string) func() {
	key := strings.ToUpper(strings.TrimSpace(serial))
	s.storageLocksMu.Lock()
	lock := s.storageLocks[key]
	if lock == nil {
		lock = &sync.Mutex{}
		s.storageLocks[key] = lock
	}
	s.storageLocksMu.Unlock()
	lock.Lock()
	return lock.Unlock
}

func (s *Server) downloadStorageFile(ctx context.Context, printer printers.Printer, path string) ([]byte, error) {
	var data []byte
	started := time.Now()
	err := s.withStorageAccess(ctx, printer.Serial, func() error {
		var downloadErr error
		data, downloadErr = s.storageTransport.Download(ctx, printer, path)
		return downloadErr
	})
	s.recordPrinterDebug(printer.Serial, "storage.download", err, time.Since(started), fmt.Sprintf("path=%s bytes=%d", path, len(data)))
	return data, err
}

func (s *Server) storageReadEnabled() bool {
	return !s.cfg.StorageReadConfigured || s.cfg.StorageReadEnabled
}

func (s *Server) loadStorageThumbnail(ctx context.Context, printer printers.Printer, path string) ([]byte, string, error) {
	key := strings.ToUpper(strings.TrimSpace(printer.Serial)) + ":" + strings.TrimSpace(path)
	var data []byte
	var mediaType string
	started := time.Now()
	err := s.withStorageAccess(ctx, printer.Serial, func() error {
		now := time.Now()
		s.storageThumbnailMu.Lock()
		cached, found := s.storageThumbnails[key]
		if found && now.Before(cached.expiresAt) {
			data = append([]byte(nil), cached.data...)
			mediaType = cached.mediaType
			failure := cached.failure
			s.storageThumbnailMu.Unlock()
			if failure {
				return fmt.Errorf("缩略图缓存失败")
			}
			return nil
		}
		s.storageThumbnailMu.Unlock()

		raw, downloadErr := s.storageTransport.Download(ctx, printer, path)
		if downloadErr != nil {
			s.saveStorageThumbnailFailure(key)
			return downloadErr
		}
		inspection := threemf.Inspect(raw)
		if len(inspection.Thumbnail) == 0 || inspection.ThumbnailMediaType == "" {
			s.saveStorageThumbnailFailure(key)
			return fmt.Errorf("3MF 不包含缩略图")
		}
		data = append([]byte(nil), inspection.Thumbnail...)
		mediaType = inspection.ThumbnailMediaType
		s.storageThumbnailMu.Lock()
		s.storageThumbnails[key] = storageThumbnailCacheEntry{data: append([]byte(nil), data...), mediaType: mediaType, expiresAt: now.Add(s.storageThumbnailTTL()), failure: false}
		s.storageThumbnailMu.Unlock()
		return nil
	})
	s.recordPrinterDebug(printer.Serial, "storage.thumbnail", err, time.Since(started), "path="+path)
	return data, mediaType, err
}

func (s *Server) saveStorageThumbnailFailure(key string) {
	s.storageThumbnailMu.Lock()
	s.storageThumbnails[key] = storageThumbnailCacheEntry{expiresAt: time.Now().Add(s.storageThumbnailFailureBackoff()), failure: true}
	s.storageThumbnailMu.Unlock()
}

func (s *Server) invalidateStorageThumbnail(serial, path string) {
	key := strings.ToUpper(strings.TrimSpace(serial)) + ":" + strings.TrimSpace(path)
	s.storageThumbnailMu.Lock()
	delete(s.storageThumbnails, key)
	s.storageThumbnailMu.Unlock()
}

func (s *Server) storageThumbnailTTL() time.Duration {
	if s.cfg.StorageThumbnailTTL > 0 {
		return s.cfg.StorageThumbnailTTL
	}
	return 10 * time.Minute
}

func (s *Server) storageThumbnailFailureBackoff() time.Duration {
	if s.cfg.StorageThumbnailFailureBackoff > 0 {
		return s.cfg.StorageThumbnailFailureBackoff
	}
	return time.Minute
}

func (s *Server) withStorageAccess(ctx context.Context, serial string, operation func() error) error {
	if !s.acquireStorageWorker(ctx) {
		return ctx.Err()
	}
	defer s.releaseStorageWorker()
	unlock := s.lockStoragePrinter(serial)
	defer unlock()
	return operation()
}

func storageFileNeedsHydration(file map[string]any) bool {
	if checkedAt := strings.TrimSpace(stringValue(file["metadata_checked_at"])); checkedAt != "" {
		if parsed, err := time.Parse(time.RFC3339, checkedAt); err == nil && time.Since(parsed) < time.Minute {
			return false
		}
	}
	return !boolFromAny(objectOrEmpty(file["nozzle"])["known"]) || stringValue(file["plate_gcode"]) == "" || !boolFromAny(objectOrEmpty(file["print_time"])["known"]) || !boolFromAny(objectOrEmpty(file["filament_usage"])["known"])
}

func applyStorageMetadata(file map[string]any, metadata map[string]any) {
	for _, key := range []string{"nozzle", "filaments", "plate_gcode", "bed_type", "printer_model", "print_time", "filament_usage"} {
		if value, exists := metadata[key]; exists {
			file[key] = value
		}
	}
}

func storageFilePublic(file printers.StorageFile) map[string]any {
	return map[string]any{
		"path": file.Path, "name": file.Name, "kind": file.Kind, "size": file.Size, "modified": file.Modified,
		"nozzle": map[string]any{"diameter": nil, "type": "", "known": false}, "filaments": []any{},
		"plate_gcode": "", "bed_type": "", "printer_model": map[string]any{"known": false},
		"print_time": map[string]any{"known": false}, "filament_usage": map[string]any{"known": false},
	}
}

func commandPrinterRecord(printer printers.Printer) farmstorage.CommandPrinter {
	return farmstorage.CommandPrinter{Serial: printer.Serial, Name: printer.Name, Model: printer.Model, AccessCode: printer.AccessCode, Host: printer.Host, Online: printer.Online, PrintStatus: printer.PrintStatus, NozzleDiameter: printer.NozzleDiameter, NozzleType: printer.NozzleType, BedType: printer.BedType, LocalMQTTEnabled: printer.LocalMQTTEnabled, LastStatusPayload: printer.LastStatusPayload}
}

func localStorageUnavailableReason(printer printers.Printer) string {
	if !printer.Online {
		return "打印机离线，跳过存储卡读取"
	}
	if !printer.LocalMQTTEnabled {
		return "本地 MQTT 未连接，跳过存储卡读取"
	}
	if printer.Host == "" {
		return "缺少打印机 IP"
	}
	if printer.AccessCode == "" {
		return "缺少 Access Code"
	}
	return ""
}

func cloneMapList(values []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(values))
	for _, value := range values {
		copyValue := map[string]any{}
		for key, item := range value {
			copyValue[key] = item
		}
		result = append(result, copyValue)
	}
	return result
}

func storageSource(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "sd") {
		return "sd"
	}
	return "cache"
}

func queryInt(r *http.Request, key string, fallback int, minimum int, maximum int) int {
	value, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get(key)))
	if err != nil {
		return fallback
	}
	if value < minimum {
		return minimum
	}
	if value > maximum {
		return maximum
	}
	return value
}

func queryBool(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func formBoolDefault(value string, fallback bool) bool {
	text := strings.ToLower(strings.TrimSpace(value))
	if text == "" {
		return fallback
	}
	switch text {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
