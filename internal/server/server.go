package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"bambu-deck-go/internal/camera"
	"bambu-deck-go/internal/cloud"
	"bambu-deck-go/internal/cloudcamera"
	"bambu-deck-go/internal/cloudprint"
	"bambu-deck-go/internal/printers"
	farmstorage "bambu-deck-go/internal/storage"
	"bambu-deck-go/internal/threemf"
)

type Server struct {
	batch                  batchLane
	mcpMu                  sync.Mutex
	cfg                    Config
	mux                    *http.ServeMux
	store                  farmstorage.Store
	printerTransport       printers.Transport
	commander              printers.Commander
	storageTransport       printers.StorageTransport
	cloudClient            cloud.Client
	cameraManager          *camera.Manager
	cloudCameraManager     *cloudcamera.Manager
	cloudCameraCredentials *cloudcamera.CredentialCache
	cloudPrintManager      *cloudprint.Manager
	refreshMu              sync.Mutex
	refreshingGroups       map[string]struct{}
	localRetryMu           sync.Mutex
	localRetryAfter        map[string]time.Time
	localEverConnected     map[string]bool
	localRefreshInFlight   map[string]bool
	storageRefreshMu       sync.Mutex
	refreshingStorage      map[string]struct{}
	storageRefreshNext     map[string]time.Time
	storageLocksMu         sync.Mutex
	storageLocks           map[string]*sync.Mutex
	storageWorkers         chan struct{}
	storageThumbnailMu     sync.Mutex
	storageThumbnails      map[string]storageThumbnailCacheEntry
	cloudStatusMu          sync.Mutex
	cloudStatusNext        map[string]time.Time
	cloudTaskMu            sync.Mutex
	cloudTaskCache         map[int64]cloudTaskCacheEntry
	cloudTaskInFlight      map[int64]bool
	initializationErr      error
	aiDetectionMu          sync.Mutex
	hmsUpdateMu            sync.Mutex
	hmsUpdateInFlight      bool
	hmsUnknownRequested    map[string]bool
	hmsHTTPClient          *http.Client
}

type elementAssetManifest struct {
	File   string   `json:"file"`
	CSS    []string `json:"css"`
	Assets []string `json:"assets"`
}

type elementAssets struct {
	Ready bool
	JS    []string
	CSS   []string
}

const goAPIContract = "go-parity-2026-07-22-v1"

func (s *Server) recordPrinterDebug(serial, operation string, err error, duration time.Duration, detail string) {
	status := http.StatusOK
	if err != nil {
		status = http.StatusBadGateway
		detail = firstNonEmpty(err.Error(), detail)
	}
	_ = s.store.AddPrinterDebugEvent(serial, operation, status, detail, duration.Milliseconds())
}

func errorFromResult(result printers.Result) error {
	if result.OK && !result.Rejected() {
		return nil
	}
	return fmt.Errorf("%s", firstNonEmpty(result.Error, "设备未确认操作"))
}

func New(cfg Config) *Server {
	server := newServerWithDependencies(cfg, printers.NewLocalTransport(), printers.NewMQTTCommander())
	if strings.TrimSpace(cfg.DatabasePath) != "" {
		server.initializationErr = server.store.Initialize()
		if server.initializationErr == nil {
			server.pruneAllSlicerJobHistory()
			server.importBundledHMSMappings()
		}
	}
	return server
}

func newServer(cfg Config, printerTransport printers.Transport) *Server {
	return newServerWithDependencies(cfg, printerTransport, printers.NewMQTTCommander())
}

func newServerWithDependencies(cfg Config, printerTransport printers.Transport, commander printers.Commander) *Server {
	if printerTransport == nil {
		printerTransport = printers.NewLocalTransport()
	}
	if commander == nil {
		commander = printers.NewMQTTCommander()
	}
	s := &Server{
		cfg: cfg, mux: http.NewServeMux(), store: farmstorage.Store{DatabasePath: cfg.DatabasePath},
		printerTransport: printerTransport, commander: commander, storageTransport: printers.NewLocalStorageTransport(),
		cloudClient: cloud.NewHTTPClient(cfg.BambuCNBaseURL), cameraManager: camera.NewManager(nil),
		cloudCameraManager: cloudcamera.NewManager(cloudcamera.Config{
			AppRoot: cfg.AppRoot, BridgeCommand: cfg.CloudCameraBridgeCommand, MaxWorkers: cfg.CloudCameraMaxWorkers,
			IdleTimeout: cfg.CloudCameraIdleTimeout, FailureCooldown: cfg.CloudCameraFailureCooldown,
		}),
		cloudCameraCredentials: cloudcamera.NewCredentialCache(cfg.CloudCameraCredentialsTTL, cfg.CloudCameraCredentialsBackoff),
		cloudPrintManager: cloudprint.New(cloudprint.Config{
			AppRoot: cfg.AppRoot, DataDir: filepath.Join(cfg.AppRoot, "data"), Bridge: cfg.CloudPrintBridgeCommand,
			Plugin: cfg.CloudPrintPluginPath, StudioConfig: cfg.CloudPrintConfigDir, CertDir: cfg.CloudPrintCertDir,
		}),
		refreshingGroups: map[string]struct{}{}, localRetryAfter: map[string]time.Time{},
		localEverConnected: map[string]bool{}, localRefreshInFlight: map[string]bool{}, refreshingStorage: map[string]struct{}{},
		storageRefreshNext: map[string]time.Time{}, storageLocks: map[string]*sync.Mutex{},
		storageWorkers:    make(chan struct{}, positiveConfigInt(cfg.StorageMaxWorkers, 2)),
		storageThumbnails: map[string]storageThumbnailCacheEntry{}, cloudStatusNext: map[string]time.Time{},
		cloudTaskCache: map[int64]cloudTaskCacheEntry{}, cloudTaskInFlight: map[int64]bool{},
		hmsUnknownRequested: map[string]bool{},
		hmsHTTPClient:       &http.Client{Timeout: 2 * time.Minute, CheckRedirect: hmsReleaseRedirect},
	}
	s.routes()
	return s
}

func (s *Server) ListenAndServe() error { return s.ListenAndNotify(nil) }

func (s *Server) ListenAndNotify(ready func()) error {
	return s.ServeContext(context.Background(), ready)
}

func (s *Server) ServeContext(ctx context.Context, ready func()) error {
	if s.initializationErr != nil {
		return fmt.Errorf("初始化 Go 后端数据库失败: %w", s.initializationErr)
	}
	defer s.cloudCameraManager.Close()
	defer s.cloudCameraCredentials.Clear()
	listener, err := net.Listen("tcp", s.cfg.Addr())
	if err != nil {
		return err
	}
	defer listener.Close()
	if s.cfg.DatabasePath != "" {
		if err := s.store.RecoverDispatchQueue(); err != nil {
			return err
		}
	}
	defer s.batch.shutdown()
	stopAutoRefresh := s.startGlobalAutoRefresh()
	defer stopAutoRefresh()
	stopAIDetection := s.startAIDetectionMonitor()
	defer stopAIDetection()
	stopHooks := s.startWebhookWorker()
	defer stopHooks()
	httpd := &http.Server{Handler: accessLogMiddleware(s.mux, s.store)}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		s.batch.shutdown()
		drain, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if httpd.Shutdown(drain) != nil {
			_ = httpd.Close()
		}
	})
	defer func() {
		if !stop() {
			<-done
		}
	}()
	if ready != nil {
		go ready()
	}
	err = httpd.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) && ctx.Err() != nil {
		return nil
	}
	return err
}

func (s *Server) routes() {
	s.mux.HandleFunc("/api/webhook", s.requireAuth(s.handleWebhook))
	s.mux.HandleFunc("/api/mcp/settings", s.requireAuth(s.handleMCPSettings))
	s.mux.Handle("/mcp", s.mcpHandler())
	s.mux.HandleFunc("/", s.requireAuth(s.handleRoot))
	s.mux.HandleFunc("/ui", s.requireAuth(s.handleUI))
	s.mux.HandleFunc("GET /t/{code}", s.handleTap)
	s.mux.HandleFunc("GET /api/printer-labels", s.requireAuth(s.handleLabels))
	s.mux.HandleFunc("POST /api/printer-labels", s.requireAuth(s.handleLabels))
	s.mux.HandleFunc("GET /api/printer-labels/{code}", s.requireAuth(s.handleLabelTarget))
	s.mux.HandleFunc("/h5", s.handleH5)
	s.mux.HandleFunc("/h5/", s.handleH5)
	s.mux.HandleFunc("/models", s.requireAuth(s.handleModelsPage))
	s.mux.HandleFunc("/login", s.handleLogin)
	s.mux.HandleFunc("/healthz", s.handleHealth)
	s.mux.HandleFunc("/api/go/health", s.handleHealth)
	s.mux.HandleFunc("/api/ui/dashboard", s.requireAuth(s.handleDashboard))
	s.mux.HandleFunc("/api/dashboard/refresh", s.requireAuth(s.handleDashboardRefresh))
	s.mux.HandleFunc("/api/models", s.requireAuth(s.handleModels))
	s.mux.HandleFunc("/api/models/export", s.requireAuth(s.handleModelsExport))
	s.mux.HandleFunc("/api/models/import-preview", s.requireAuth(s.handleModelsImportPreview))
	s.mux.HandleFunc("/api/models/import", s.requireAuth(s.handleModelsImport))
	s.mux.HandleFunc("/api/model-collections", s.requireAuth(s.handleModelCollections))
	s.mux.HandleFunc("/api/model-collections/", s.requireAuth(s.handleModelCollectionDetail))
	s.mux.HandleFunc("/api/models/", s.requireAuth(s.handleModelDetail))
	s.mux.HandleFunc("GET /api/model-print-jobs", s.requireAuth(s.handleDispatchQueue))
	s.mux.HandleFunc("POST /api/model-print-jobs/{id}/stop-pending", s.requireAuth(s.handleStopBatch))
	s.mux.HandleFunc("/api/model-versions/", s.requireAuth(s.handleModelVersion))
	s.mux.HandleFunc("/api/slicer/settings", s.requireAuth(s.handleSlicerSettings))
	s.mux.HandleFunc("/api/slicer/bambu-studio/detect", s.requireAuth(s.handleSlicerDetect))
	s.mux.HandleFunc("/api/slicer/presets", s.requireAuth(s.handleSlicerPresets))
	s.mux.HandleFunc("/api/slicer/sources", s.requireAuth(s.handleSlicerSources))
	s.mux.HandleFunc("/api/slicer/sources/", s.requireAuth(s.handleSlicerSourceDetail))
	s.mux.HandleFunc("/api/slicer/drafts", s.requireAuth(s.handleSlicerDrafts))
	s.mux.HandleFunc("/api/slicer/drafts/", s.requireAuth(s.handleSlicerDraftDetail))
	s.mux.HandleFunc("/api/slicer/jobs", s.requireAuth(s.handleSlicerJobs))
	s.mux.HandleFunc("/api/slicer/jobs/", s.requireAuth(s.handleSlicerJobDetail))
	s.mux.HandleFunc("/api/printers", s.requireAuth(s.handlePrinters))
	s.mux.HandleFunc("/api/printers/manual", s.requireAuth(s.handleManualPrinter))
	s.mux.HandleFunc("/api/printers/order", s.requireAuth(s.handlePrinterOrder))
	s.mux.HandleFunc("/api/printer-debug/settings", s.requireAuth(s.handlePrinterDebugSettings))
	s.mux.HandleFunc("/api/printer-debug/printers/", s.requireAuth(s.handlePrinterDebugLogs))
	s.mux.HandleFunc("/api/printers/", s.requireAuth(s.handlePrinterAction))
	s.mux.HandleFunc("/api/cloud/accounts", s.requireAuth(s.handleCloudAccounts))
	s.mux.HandleFunc("/api/cloud/accounts/", s.requireAuth(s.handleCloudAccountAction))
	s.mux.HandleFunc("/api/cloud/send-code", s.requireAuth(s.handleCloudSendCode))
	s.mux.HandleFunc("/api/cloud/login", s.requireAuth(s.handleCloudLogin))
	s.mux.HandleFunc("/api/cloud/login-code", s.requireAuth(s.handleCloudLoginCode))
	s.mux.HandleFunc("/api/cloud/import-printers", s.requireAuth(s.handleCloudImportPrinters))
	s.mux.HandleFunc("/api/cloud/import-selected-printers", s.requireAuth(s.handleCloudImportSelectedPrinters))
	s.mux.HandleFunc("/api/cloud/printers", s.requireAuth(s.handleCloudPrinters))
	s.mux.HandleFunc("/api/cloud/printers/", s.requireAuth(s.handleCloudPrinterAction))
	s.mux.HandleFunc("/api/cloud/tasks", s.requireAuth(s.handleCloudTasks))
	s.mux.HandleFunc("/api/cloud/tasks/", s.requireAuth(s.handleCloudTaskAction))
	s.mux.HandleFunc("/api/cloud/notifications", s.requireAuth(s.handleCloudNotifications))
	s.mux.HandleFunc("/api/cloud/slicer-settings", s.requireAuth(s.handleCloudSlicerSettings))
	s.mux.HandleFunc("/api/cloud/slicer-resources", s.requireAuth(s.handleCloudSlicerResources))
	s.mux.HandleFunc("/api/cloud/camera-workers/cleanup", s.requireAuth(s.handleCloudCameraCleanup))
	s.mux.HandleFunc("/api/cloud-print/capability", s.requireAuth(s.handleCloudPrintCapability))
	s.mux.HandleFunc("/api/cloud-print/uploads", s.requireAuth(s.handleCloudPrintUploads))
	s.mux.HandleFunc("/api/cloud-print/uploads/", s.requireAuth(s.handleCloudPrintUploadAction))
	s.mux.HandleFunc("/api/cameras/status", s.requireAuth(s.handleCameras))
	s.mux.HandleFunc("/api/ai-detection/", s.requireAuth(s.handleAIDetection))
	s.mux.HandleFunc("/api/filament-color-mappings", s.requireAuth(s.handleFilamentColorMappings))
	s.mux.HandleFunc("/api/hms-message-mappings", s.requireAuth(s.handleHMSMessageMappings))
	s.mux.HandleFunc("/api/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("/api/auth/logout", s.handleAuthLogout)
	s.mux.HandleFunc("/api/auth/session", s.handleAuthSession)
	s.mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.Dir(s.elementAssetsDir()))))
	s.mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir(filepath.Join(s.cfg.resourceRoot(), "static")))))
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		s.notImplemented(w, r)
		return
	}
	http.Redirect(w, r, "/ui", http.StatusFound)
}

func (s *Server) handleUI(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/ui" {
		s.notImplemented(w, r)
		return
	}
	data := struct {
		Assets  elementAssets
		Session *struct{ Username string }
	}{
		Assets:  s.elementAssets(),
		Session: nil,
	}
	const page = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Bambu Deck · Go</title>
  {{range .Assets.CSS}}<link rel="stylesheet" href="{{.}}">{{end}}
</head>
<body>
  <div id="element-app" data-session-label="未登录拓竹账号">
    {{if not .Assets.Ready}}
    <main style="max-width:720px;margin:72px auto;font-family:system-ui,sans-serif;line-height:1.7;">
      <h1>Bambu Deck Go 后端</h1>
      <p>未找到已构建的 Element Plus 前端产物。请先在项目根目录执行 <code>cd frontend && npm install && npm run build</code>。</p>
    </main>
    {{end}}
  </div>
	{{range .Assets.JS}}<script type="module" src="{{.}}"></script>{{end}}
</body>
</html>`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	setSecurityHeaders(w)
	_ = template.Must(template.New("ui").Parse(page)).Execute(w, data)
}

func (s *Server) handleModelsPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/models" || r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	http.Redirect(w, r, "/ui", http.StatusFound)
}

func (s *Server) handleH5(w http.ResponseWriter, r *http.Request) {
	if (r.URL.Path != "/h5" && r.URL.Path != "/h5/") || r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	indexPath := filepath.Join(s.cfg.resourceRoot(), "static", "h5", "index.html")
	if _, err := os.Stat(indexPath); err != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		setSecurityHeaders(w)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("<main style='max-width:680px;margin:72px auto;font-family:system-ui,sans-serif'><h1>移动端前端未构建</h1><p>请执行 <code>cd frontend_h5 &amp;&amp; npm install &amp;&amp; npm run build:h5</code>。</p></main>"))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	setSecurityHeaders(w)
	http.ServeFile(w, r, indexPath)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"runtime":       "go",
		"app":           "bambu-deck",
		"api_contract":  goAPIContract,
		"capabilities":  []string{"dashboard", "models", "batch_print", "cloud_cn", "mqtt", "storage", "camera"},
		"time":          time.Now().Format(time.RFC3339),
		"app_root":      s.cfg.AppRoot,
		"resource_root": s.cfg.resourceRoot(),
	})
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	selectedGroup := r.URL.Query().Get("group")
	dashboard, err := s.dashboard(selectedGroup)
	if err == nil || errors.Is(err, farmstorage.ErrNoDatabase) {
		payload := map[string]any{
			"ok":                  true,
			"runtime":             "go",
			"session":             dashboard.Session,
			"cloud_printer_cache": dashboard.CloudPrinterCache,
			"cloud_accounts":      dashboard.CloudAccounts,
			"groups":              dashboard.Groups,
			"selected_group":      dashboard.SelectedGroup,
			"printers":            dashboard.Printers,
			"events":              dashboard.Events,
		}
		if errors.Is(err, farmstorage.ErrNoDatabase) {
			payload["warning"] = "Go 后端未找到 SQLite 数据库，已返回空 dashboard"
		}
		s.writeJSON(w, http.StatusOK, payload)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"runtime":        "go",
		"printers":       []any{},
		"groups":         []any{},
		"selected_group": "__all__",
		"events":         []any{},
		"session":        nil,
		"cloud_accounts": []any{},
		"cloud_printer_cache": map[string]any{
			"printers":     []any{},
			"refreshed_at": "",
			"last_error":   "Go 后端数据库不可用",
		},
		"warning": err.Error(),
	})
}

func (s *Server) handleDashboardRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "runtime": "go", "detail": "method not allowed"})
		return
	}
	selectedGroup := strings.TrimSpace(r.URL.Query().Get("group"))
	if selectedGroup == "" {
		selectedGroup = "__all__"
	}
	printerList, err := s.store.CommandPrinters(selectedGroup)
	if errors.Is(err, farmstorage.ErrNoDatabase) {
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "group": selectedGroup, "scheduled": false, "count": 0, "warning": "Go 后端未找到 SQLite 数据库，未启动刷新"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	scheduled := s.scheduleDashboardRefresh(selectedGroup, queryBool(r.URL.Query().Get("force")))
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "group": selectedGroup, "scheduled": scheduled, "count": len(printerList)})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/models" {
		s.notImplemented(w, r)
		return
	}
	if r.Method == http.MethodPost {
		s.handleCreateModel(w, r)
		return
	}
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	query := r.URL.Query().Get("query")
	groups := r.URL.Query()["groups"]
	if group := r.URL.Query().Get("group"); group != "" {
		groups = append(groups, group)
	}
	tags := r.URL.Query()["tags"]
	if tag := r.URL.Query().Get("tag"); tag != "" {
		tags = append(tags, tag)
	}
	payload, err := s.store.Models(query, groups, tags)
	payload["ok"] = true
	payload["runtime"] = "go"
	if errors.Is(err, farmstorage.ErrNoDatabase) {
		payload["warning"] = "Go 后端未找到 SQLite 数据库，已返回空模型库"
	} else if err != nil {
		payload["warning"] = err.Error()
	}
	s.writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleCreateModel(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Name         string   `json:"name"`
		GroupName    string   `json:"group_name"`
		Tags         []string `json:"tags"`
		CollectionID *int64   `json:"collection_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	model, err := s.store.CreateModelInCollection(payload.Name, payload.GroupName, payload.Tags, payload.CollectionID)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "模型名称不能为空") {
			status = http.StatusBadRequest
		}
		s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "model": model})
}

func (s *Server) handleModelCollections(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/model-collections" {
		s.notImplemented(w, r)
		return
	}
	if r.Method == http.MethodGet {
		collections, err := s.store.ModelCollections()
		if err != nil && !errors.Is(err, farmstorage.ErrNoDatabase) {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "collections": collections})
		return
	}
	if r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	var payload struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	collection, err := s.store.CreateModelCollection(payload.Name, payload.Description)
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "合集名称") {
			status = http.StatusBadRequest
		}
		s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "collection": collection})
}

func (s *Server) handleModelCollectionDetail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/model-collections/"), "/"), 10, 64)
	if err != nil || id <= 0 {
		s.notImplemented(w, r)
		return
	}
	if r.Method == http.MethodDelete {
		modelIDs, err := s.store.ModelCollectionModelIDs(id)
		if errors.Is(err, sql.ErrNoRows) {
			s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "模型合集不存在"})
			return
		}
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		deleteModels, _ := strconv.ParseBool(r.URL.Query().Get("delete_models"))
		deletedModelIDs := []int64{}
		if deleteModels {
			for _, modelID := range modelIDs {
				versionIDs, deleteErr := s.store.DeleteModel(modelID)
				if errors.Is(deleteErr, farmstorage.ErrBatchPending) {
					s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": farmstorage.ErrBatchPending.Error()})
					return
				}
				if deleteErr != nil {
					s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": deleteErr.Error()})
					return
				}
				for _, versionID := range versionIDs {
					if versionDir := s.safeModelVersionDir(modelID, versionID); versionDir != "" {
						_ = os.RemoveAll(versionDir)
					}
				}
				if modelDir := s.safeModelDir(modelID); modelDir != "" {
					_ = os.Remove(modelDir)
				}
				deletedModelIDs = append(deletedModelIDs, modelID)
			}
		}
		err = s.store.DeleteModelCollection(id)
		if err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		releasedModelIDs := modelIDs
		if deleteModels {
			releasedModelIDs = []int64{}
		}
		s.writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "runtime": "go", "deleted": id, "delete_models": deleteModels,
			"deleted_model_ids": deletedModelIDs, "released_model_ids": releasedModelIDs,
		})
		return
	}
	if r.Method != http.MethodPatch {
		s.notImplemented(w, r)
		return
	}
	var payload struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	collection, err := s.store.UpdateModelCollection(id, payload.Name, payload.Description)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "模型合集不存在"})
		return
	}
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "合集名称") {
			status = http.StatusBadRequest
		}
		s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "collection": collection})
}

func (s *Server) handleModelsExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "runtime": "go", "detail": "method not allowed"})
		return
	}
	var payload map[string]any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	exportFormat := strings.ToLower(strings.TrimSpace(stringValue(payload["format"])))
	if exportFormat == "" {
		exportFormat = "bundle"
	}
	if exportFormat != "bundle" && exportFormat != "3mf" {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "不支持的模型导出格式"})
		return
	}
	modelIDs := modelIDsFromPayload(payload["model_ids"])
	if len(modelIDs) == 0 {
		modelsPayload, err := s.store.Models("", nil, nil)
		if err != nil && !errors.Is(err, farmstorage.ErrNoDatabase) {
			s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		for _, model := range modelsFromPayload(modelsPayload["models"]) {
			if id, ok := numericID(model["id"]); ok {
				modelIDs = append(modelIDs, id)
			}
		}
	}
	models := []map[string]any{}
	for _, modelID := range modelIDs {
		model, err := s.store.ModelDetail(modelID)
		if err != nil || model == nil {
			continue
		}
		models = append(models, model)
	}
	if len(models) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "没有可导出的模型"})
		return
	}
	var data []byte
	var filename, contentType string
	var warningCount int
	var err error
	if exportFormat == "3mf" {
		data, filename, contentType, warningCount, err = s.exportModel3MFFiles(models)
	} else {
		data, warningCount, err = s.exportModelBundle(models)
		filename = "bambu_deck_models_" + time.Now().UTC().Format("20060102_150405") + ".zip"
		contentType = "application/zip"
	}
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, errNoExportable3MF) {
			status = http.StatusBadRequest
		}
		s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", attachmentHeader(filename))
	w.Header().Set("X-Bambu-Deck-Runtime", "go")
	w.Header().Set("X-Bambu-Deck-Model-Count", strconv.Itoa(len(models)))
	w.Header().Set("X-Bambu-Deck-Warning-Count", strconv.Itoa(warningCount))
	setSecurityHeaders(w)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleModelsImportPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "runtime": "go", "detail": "method not allowed"})
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请上传模型导出 zip 包"})
		return
	}
	file, header, err := r.FormFile("bundle_file")
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请上传模型导出 zip 包"})
		return
	}
	defer file.Close()
	filename := "models.zip"
	if header != nil && strings.TrimSpace(header.Filename) != "" {
		filename = header.Filename
	}
	if !strings.HasSuffix(strings.ToLower(filename), ".zip") {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请上传模型导出 zip 包"})
		return
	}
	raw, err := io.ReadAll(file)
	if err != nil || len(raw) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "上传文件为空"})
		return
	}
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "模型包不是有效 zip 文件"})
		return
	}
	manifest, err := readModelBundleManifest(reader)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	existingModels, err := s.allModelDetails()
	if err != nil && !errors.Is(err, farmstorage.ErrNoDatabase) {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	preview := modelImportPreviewFromArchive(reader, manifest, existingModels)
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "filename": filename, "preview": preview})
}

func (s *Server) handleModelsImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "runtime": "go", "detail": "method not allowed"})
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请上传模型导出 zip 包"})
		return
	}
	file, header, err := r.FormFile("bundle_file")
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请上传模型导出 zip 包"})
		return
	}
	defer file.Close()
	filename := "models.zip"
	if header != nil && strings.TrimSpace(header.Filename) != "" {
		filename = header.Filename
	}
	if !strings.HasSuffix(strings.ToLower(filename), ".zip") {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请上传模型导出 zip 包"})
		return
	}
	raw, err := io.ReadAll(file)
	if err != nil || len(raw) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "上传文件为空"})
		return
	}
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "模型包不是有效 zip 文件"})
		return
	}
	manifest, err := readModelBundleManifest(reader)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	existingModels, err := s.allModelDetails()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	result, err := s.importModelBundle(reader, manifest, existingModels)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	result["ok"] = true
	result["runtime"] = "go"
	s.writeJSON(w, http.StatusOK, result)
}

type modelBundleVersion struct {
	Manifest  map[string]any
	Data      []byte
	SHA1      string
	AssetPath string
}

func (s *Server) importModelBundle(reader *zip.Reader, manifest map[string]any, existingModels []map[string]any) (map[string]any, error) {
	existingSHA1 := existingModelVersionSHA1(existingModels)
	importedModels := []map[string]any{}
	importedVersions := 0
	skippedVersions := 0
	warnings := []string{}
	rawModels, _ := manifest["models"].([]any)
	for _, rawModel := range rawModels {
		modelManifest, ok := rawModel.(map[string]any)
		if !ok {
			continue
		}
		modelName := valueOrFallback(modelManifest["name"], "导入模型")
		importableVersions := []modelBundleVersion{}
		rawVersions, _ := modelManifest["versions"].([]any)
		for _, rawVersion := range rawVersions {
			versionManifest, ok := rawVersion.(map[string]any)
			if !ok {
				continue
			}
			assetPath := safeModelBundleAssetName(stringValue(versionManifest["asset_path"]))
			if assetPath == "" {
				warnings = append(warnings, "模型 "+modelName+" 有版本缺少文件路径，已跳过")
				continue
			}
			data, ok := readZipAsset(reader, assetPath)
			if !ok {
				warnings = append(warnings, "模型 "+modelName+" 缺少版本文件 "+assetPath+"，已跳过")
				continue
			}
			fileSHA1 := sha1Hex(data)
			if existingSHA1[fileSHA1] {
				skippedVersions++
				continue
			}
			importableVersions = append(importableVersions, modelBundleVersion{
				Manifest: versionManifest, Data: data, SHA1: fileSHA1, AssetPath: assetPath,
			})
		}
		if len(importableVersions) == 0 {
			continue
		}
		model := findExistingModelForImport(existingModels, modelManifest)
		createdModel := false
		if model == nil {
			tags := stringsFromList(listOrEmpty(modelManifest["tags"]))
			created, createErr := s.store.CreateModel(modelName, valueOrEmpty(modelManifest["group_name"]), tags)
			if createErr != nil {
				return nil, createErr
			}
			model = created
			createdModel = true
			existingModels = append(existingModels, model)
		}
		modelID, ok := numericID(model["id"])
		if !ok {
			return nil, fmt.Errorf("导入模型 %s 缺少有效 ID", modelName)
		}
		beforeCount := importedVersions
		for _, version := range importableVersions {
			if existingSHA1[version.SHA1] {
				skippedVersions++
				continue
			}
			originalFilename := strings.TrimSpace(stringValue(version.Manifest["original_filename"]))
			if originalFilename == "" {
				originalFilename = pathpkg.Base(version.AssetPath)
			}
			if originalFilename == "." || originalFilename == "" {
				originalFilename = "import.3mf"
			}
			if _, err := s.importModelVersion(modelID, originalFilename, version.Manifest, version.Data, version.SHA1); err != nil {
				if createdModel && importedVersions == beforeCount {
					_, _ = s.store.DeleteModelIfEmpty(modelID)
				}
				return nil, fmt.Errorf("导入模型 %s 的版本失败: %w", modelName, err)
			}
			importedVersions++
			existingSHA1[version.SHA1] = true
		}
		if importedVersions == beforeCount {
			if createdModel {
				_, _ = s.store.DeleteModelIfEmpty(modelID)
			}
			continue
		}
		importedModel, err := s.store.ModelDetail(modelID)
		if err != nil || importedModel == nil {
			return nil, fmt.Errorf("读取导入模型 %s 失败", modelName)
		}
		importedModels = append(importedModels, importedModel)
		existingModels = replaceModelDetail(existingModels, importedModel)
	}
	return map[string]any{
		"models": importedModels, "model_count": len(importedModels), "version_count": importedVersions,
		"skipped_count": skippedVersions, "warnings": warnings,
	}, nil
}

func (s *Server) importModelVersion(modelID int64, originalFilename string, manifest map[string]any, data []byte, fileSHA1 string) (map[string]any, error) {
	originalFilename = safeImportedFilename(originalFilename)
	stub, err := s.store.CreateModelVersionStub(modelID, originalFilename)
	if err != nil {
		return nil, err
	}
	versionID, ok := numericID(stub["id"])
	if !ok {
		return nil, fmt.Errorf("无法创建模型版本")
	}
	versionDir := s.safeModelVersionDir(modelID, versionID)
	if versionDir == "" {
		_ = s.store.RemoveModelVersionStub(versionID)
		return nil, fmt.Errorf("模型版本目录非法")
	}
	inspection := threemf.Inspect(data)
	storedFilename := importedStoredFilename(modelID, versionID, originalFilename)
	versionPath := filepath.Join(versionDir, storedFilename)
	thumbnail := inspection.Thumbnail
	thumbnailSuffix := ".svg"
	if inspection.ThumbnailMediaType == "image/png" {
		thumbnailSuffix = ".png"
	} else if inspection.ThumbnailMediaType == "image/jpeg" {
		thumbnailSuffix = ".jpg"
	}
	if len(thumbnail) == 0 {
		thumbnail = placeholderThumbnail(originalFilename)
	}
	thumbnailPath := filepath.Join(versionDir, strings.TrimSuffix(storedFilename, filepath.Ext(storedFilename))+thumbnailSuffix)
	if err := os.MkdirAll(versionDir, 0o700); err != nil {
		_ = s.store.RemoveModelVersionStub(versionID)
		return nil, err
	}
	if err := writeAtomicFile(versionPath, data); err != nil {
		_ = os.RemoveAll(versionDir)
		_ = s.store.RemoveModelVersionStub(versionID)
		return nil, err
	}
	if err := writeAtomicFile(thumbnailPath, thumbnail); err != nil {
		_ = os.RemoveAll(versionDir)
		_ = s.store.RemoveModelVersionStub(versionID)
		return nil, err
	}
	version, err := s.store.FinalizeModelVersion(versionID, farmstorage.ModelVersionData{
		OriginalFilename: originalFilename,
		StoredFilename:   storedFilename,
		FileSize:         int64(len(data)),
		FileSHA1:         fileSHA1,
		DisplayName:      valueOrEmpty(manifest["display_name"]),
		Notes:            valueOrEmpty(manifest["notes"]),
		ThumbnailPath:    thumbnailPath,
		Metadata:         inspection.Metadata,
	})
	if err != nil {
		_ = os.RemoveAll(versionDir)
		_ = s.store.RemoveModelVersionStub(versionID)
		return nil, err
	}
	return version, nil
}

func (s *Server) exportModelBundle(models []map[string]any) ([]byte, int, error) {
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	manifest := map[string]any{
		"format":      "bambu_deck_model_bundle",
		"version":     1,
		"exported_at": time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		"model_count": len(models),
		"models":      []any{},
	}
	warnings := []string{}
	manifestModels := []any{}
	for _, model := range models {
		manifestModel := modelExportManifestItem(model)
		manifestModels = append(manifestModels, manifestModel)
		for _, version := range versionsFromModel(model) {
			storedFilename := strings.TrimSpace(stringValue(version["stored_filename"]))
			if storedFilename == "" {
				continue
			}
			modelID, okModel := numericID(version["model_id"])
			versionID, okVersion := numericID(version["id"])
			if !okModel || !okVersion {
				continue
			}
			versionPath := s.safeModelVersionFilePath(modelID, versionID, storedFilename)
			if versionPath == "" {
				continue
			}
			data, err := os.ReadFile(versionPath)
			if err != nil {
				warnings = append(warnings, "模型 "+stringValue(model["name"])+" v"+cleanNumberLabel(version["version_no"])+" 文件缺失，已跳过")
				continue
			}
			writer, err := archive.Create(modelBundleAssetPath(modelID, versionID, storedFilename))
			if err != nil {
				_ = archive.Close()
				return nil, 0, err
			}
			if _, err := writer.Write(data); err != nil {
				_ = archive.Close()
				return nil, 0, err
			}
		}
	}
	manifest["models"] = manifestModels
	manifest["warnings"] = warnings
	manifestData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		_ = archive.Close()
		return nil, 0, err
	}
	writer, err := archive.Create("manifest.json")
	if err != nil {
		_ = archive.Close()
		return nil, 0, err
	}
	if _, err := writer.Write(manifestData); err != nil {
		_ = archive.Close()
		return nil, 0, err
	}
	if err := archive.Close(); err != nil {
		return nil, 0, err
	}
	return buffer.Bytes(), len(warnings), nil
}

var errNoExportable3MF = errors.New("没有可导出的 3MF 文件")

func (s *Server) exportModel3MFFiles(models []map[string]any) ([]byte, string, string, int, error) {
	type exportFile struct {
		model   map[string]any
		version map[string]any
		path    string
	}
	files := []exportFile{}
	warnings := 0
	for _, model := range models {
		for _, version := range versionsFromModel(model) {
			modelID, okModel := numericID(version["model_id"])
			versionID, okVersion := numericID(version["id"])
			storedFilename := strings.TrimSpace(stringValue(version["stored_filename"]))
			if !okModel || !okVersion || storedFilename == "" {
				continue
			}
			versionPath := s.safeModelVersionFilePath(modelID, versionID, storedFilename)
			if _, err := os.Stat(versionPath); versionPath == "" || err != nil {
				warnings++
				continue
			}
			files = append(files, exportFile{model: model, version: version, path: versionPath})
		}
	}
	if len(files) == 0 {
		return nil, "", "", warnings, errNoExportable3MF
	}
	if len(files) == 1 {
		item := files[0]
		data, err := os.ReadFile(item.path)
		if err != nil {
			return nil, "", "", warnings, err
		}
		filename := safe3MFDownloadFilename(valueOrFallback(item.version["original_filename"], filepath.Base(item.path)))
		return data, filename, "application/vnd.ms-package.3dmanufacturing-3dmodel+xml", warnings, nil
	}
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	usedNames := map[string]bool{}
	for _, item := range files {
		data, err := os.ReadFile(item.path)
		if err != nil {
			warnings++
			continue
		}
		modelName := safeArchiveComponent(valueOrFallback(item.model["name"], "模型"))
		versionNo := cleanNumberLabel(item.version["version_no"])
		originalName := safe3MFDownloadFilename(valueOrFallback(item.version["original_filename"], filepath.Base(item.path)))
		archiveName := modelName + "/V" + versionNo + "_" + originalName
		for collision := 2; usedNames[strings.ToLower(archiveName)]; collision++ {
			archiveName = modelName + "/V" + versionNo + "_" + strconv.Itoa(collision) + "_" + originalName
		}
		usedNames[strings.ToLower(archiveName)] = true
		writer, err := archive.Create(archiveName)
		if err != nil {
			_ = archive.Close()
			return nil, "", "", warnings, err
		}
		if _, err := writer.Write(data); err != nil {
			_ = archive.Close()
			return nil, "", "", warnings, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, "", "", warnings, err
	}
	filename := "bambu_deck_3mf_" + time.Now().UTC().Format("20060102_150405") + ".zip"
	return buffer.Bytes(), filename, "application/zip", warnings, nil
}

func safeArchiveComponent(value string) string {
	clean := strings.Map(func(r rune) rune {
		if r < 32 || r == '/' || r == '\\' {
			return '_'
		}
		return r
	}, strings.TrimSpace(value))
	if clean == "" {
		return "模型"
	}
	return truncateRunes(clean, 120)
}

func safe3MFDownloadFilename(value string) string {
	clean := safeArchiveComponent(filepath.Base(strings.ReplaceAll(strings.TrimSpace(value), "\\", "/")))
	if !strings.HasSuffix(strings.ToLower(clean), ".3mf") {
		clean += ".3mf"
	}
	return truncateRunes(clean, 180)
}

func attachmentHeader(filename string) string {
	ascii := strings.Map(func(r rune) rune {
		if r <= 127 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r)) {
			return r
		}
		return '_'
	}, filename)
	if ascii == "" {
		ascii = "model.3mf"
	}
	return `attachment; filename="` + ascii + `"; filename*=UTF-8''` + url.PathEscape(filename)
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func (s *Server) allModelDetails() ([]map[string]any, error) {
	payload, err := s.store.Models("", nil, nil)
	if err != nil {
		return nil, err
	}
	result := []map[string]any{}
	for _, summary := range modelsFromPayload(payload["models"]) {
		modelID, ok := numericID(summary["id"])
		if !ok {
			continue
		}
		model, err := s.store.ModelDetail(modelID)
		if err != nil || model == nil {
			continue
		}
		result = append(result, model)
	}
	return result, nil
}

func (s *Server) handleModelDetail(w http.ResponseWriter, r *http.Request) {
	suffix := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/models/"), "/")
	parts := strings.Split(suffix, "/")
	modelID, err := strconv.ParseInt(parts[0], 10, 64)
	if len(parts) == 0 || err != nil || modelID <= 0 {
		s.notImplemented(w, r)
		return
	}
	if len(parts) == 2 && parts[1] == "versions" && r.Method == http.MethodPost {
		s.handleUploadModelVersion(w, r, modelID)
		return
	}
	if len(parts) == 2 && parts[1] == "collection" && r.Method == http.MethodPost {
		s.handleSetModelCollection(w, r, modelID)
		return
	}
	if len(parts) != 1 {
		s.notImplemented(w, r)
		return
	}
	if r.Method == http.MethodPatch {
		s.handleUpdateModel(w, r, modelID)
		return
	}
	if r.Method == http.MethodDelete {
		s.handleDeleteModel(w, r, modelID)
		return
	}
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	model, err := s.store.ModelDetail(modelID)
	if errors.Is(err, farmstorage.ErrNoDatabase) || model == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "模型不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "model": model})
}

func (s *Server) handleUploadModelVersion(w http.ResponseWriter, r *http.Request, modelID int64) {
	model, err := s.store.ModelDetail(modelID)
	if errors.Is(err, farmstorage.ErrNoDatabase) || model == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "模型不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请上传模型文件"})
		return
	}
	file, header, err := r.FormFile("model_file")
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请上传模型文件"})
		return
	}
	defer file.Close()
	filename := "upload.3mf"
	if header != nil && strings.TrimSpace(header.Filename) != "" {
		filename = header.Filename
	}
	if !strings.HasSuffix(strings.ToLower(filename), ".3mf") {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "只支持上传 .3mf 或 .gcode.3mf 文件"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(file, (256<<20)+1))
	if err != nil || len(raw) == 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "上传文件为空"})
		return
	}
	if len(raw) > 256<<20 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "模型文件过大，最大支持 256MB"})
		return
	}
	version, err := s.importModelVersion(modelID, filename, map[string]any{}, raw, sha1Hex(raw))
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "version": version})
}

func (s *Server) handleDeleteModel(w http.ResponseWriter, r *http.Request, modelID int64) {
	confirm, _ := strconv.ParseBool(r.URL.Query().Get("confirm"))
	if !confirm {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请确认删除模型"})
		return
	}
	model, err := s.store.ModelDetail(modelID)
	if errors.Is(err, farmstorage.ErrNoDatabase) || model == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "模型不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	versionIDs, err := s.store.DeleteModel(modelID)
	if errors.Is(err, farmstorage.ErrBatchPending) {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": farmstorage.ErrBatchPending.Error()})
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "模型不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	for _, versionID := range versionIDs {
		if versionDir := s.safeModelVersionDir(modelID, versionID); versionDir != "" {
			_ = os.RemoveAll(versionDir)
		}
	}
	if modelDir := s.safeModelDir(modelID); modelDir != "" {
		_ = os.Remove(modelDir)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "deleted": modelID})
}

func (s *Server) handleUpdateModel(w http.ResponseWriter, r *http.Request, modelID int64) {
	var raw map[string]any
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	var name *string
	if value, ok := raw["name"]; ok {
		text := stringValue(value)
		name = &text
	}
	var groupName *string
	if value, ok := raw["group_name"]; ok {
		text := stringValue(value)
		groupName = &text
	}
	tags, updateTags := stringSliceValue(raw["tags"])
	model, err := s.store.UpdateModel(modelID, name, groupName, tags, updateTags)
	if errors.Is(err, sql.ErrNoRows) || model == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "模型不存在"})
		return
	}
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "模型名称不能为空") {
			status = http.StatusBadRequest
		}
		s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	if value, updateCollection := raw["collection_id"]; updateCollection {
		collectionID, parseErr := optionalModelCollectionID(value)
		if parseErr != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": parseErr.Error()})
			return
		}
		model, err = s.store.SetModelCollection(modelID, collectionID)
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, sql.ErrNoRows) {
				status = http.StatusNotFound
			} else if strings.Contains(err.Error(), "合集") {
				status = http.StatusBadRequest
			}
			s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "model": model})
}

func (s *Server) handleSetModelCollection(w http.ResponseWriter, r *http.Request, modelID int64) {
	var payload map[string]any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	collectionID, err := optionalModelCollectionID(payload["collection_id"])
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	model, err := s.store.SetModelCollection(modelID, collectionID)
	if errors.Is(err, sql.ErrNoRows) || model == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "模型不存在"})
		return
	}
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "合集") {
			status = http.StatusBadRequest
		}
		s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "model": model})
}

func optionalModelCollectionID(value any) (*int64, error) {
	if value == nil {
		return nil, nil
	}
	if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
		return nil, nil
	}
	id, ok := numericID(value)
	if !ok || id <= 0 {
		return nil, errors.New("模型合集 ID 无效")
	}
	return &id, nil
}

func (s *Server) handleModelVersion(w http.ResponseWriter, r *http.Request) {
	suffix := strings.TrimPrefix(r.URL.Path, "/api/model-versions/")
	parts := strings.Split(strings.Trim(suffix, "/"), "/")
	if len(parts) == 1 && r.Method == http.MethodPatch {
		versionID, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || versionID <= 0 {
			s.notImplemented(w, r)
			return
		}
		s.handleUpdateModelVersionInfo(w, r, versionID)
		return
	}
	if len(parts) == 1 && r.Method == http.MethodDelete {
		versionID, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || versionID <= 0 {
			s.notImplemented(w, r)
			return
		}
		s.handleDeleteModelVersion(w, r, versionID)
		return
	}
	if len(parts) == 2 && parts[1] == "prepare-print" && r.Method == http.MethodPost {
		versionID, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || versionID <= 0 {
			s.notImplemented(w, r)
			return
		}
		s.handlePrepareModelVersionPrint(w, r, versionID)
		return
	}
	if len(parts) == 2 && (parts[1] == "batch-print" || parts[1] == "batch-print-stream" || parts[1] == "batch-print-queue") && r.Method == http.MethodPost {
		versionID, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || versionID <= 0 {
			s.notImplemented(w, r)
			return
		}
		if parts[1] == "batch-print-queue" {
			s.enqueueDispatch(w, r, versionID)
			return
		}
		s.handleBatchModelVersionPrint(w, r, versionID, parts[1] == "batch-print-stream")
		return
	}
	if len(parts) == 2 && r.Method == http.MethodGet && (parts[1] == "plates" || parts[1] == "source" || (parts[1] == "thumbnail" && r.URL.Query().Has("plate"))) {
		id, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil || id <= 0 {
			http.NotFound(w, r)
			return
		}
		s.handlePlateRead(w, r, id, parts[1])
		return
	}
	if len(parts) != 2 || parts[1] != "thumbnail" {
		s.notImplemented(w, r)
		return
	}
	versionID, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || versionID <= 0 {
		s.notImplemented(w, r)
		return
	}
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	version, err := s.store.ModelVersion(versionID)
	if errors.Is(err, farmstorage.ErrNoDatabase) || version == nil {
		s.writeThumbnail(w, placeholderThumbnail("3MF"), "image/svg+xml")
		return
	}
	if err != nil {
		s.writeThumbnail(w, placeholderThumbnail("3MF"), "image/svg+xml")
		return
	}
	modelID, hasModelID := numericID(version["model_id"])
	storedFilename := strings.TrimSpace(stringValue(version["stored_filename"]))
	if hasModelID && storedFilename != "" {
		if versionPath := s.safeModelVersionFilePath(modelID, versionID, storedFilename); versionPath != "" {
			if raw, readErr := os.ReadFile(versionPath); readErr == nil {
				if data, mediaType := threemf.ExtractThumbnail(raw, stringValue(version["plate_gcode"])); len(data) > 0 && mediaType != "" {
					s.writeThumbnail(w, data, mediaType)
					return
				}
			}
		}
	}
	if path := strings.TrimSpace(stringValue(version["thumbnail_path"])); path != "" {
		if data, mediaType, ok := s.safeReadThumbnail(path); ok {
			s.writeThumbnail(w, data, mediaType)
			return
		}
	}
	s.writeThumbnail(w, placeholderThumbnail(stringValue(version["original_filename"])), "image/svg+xml")
}

func (s *Server) handlePrepareModelVersionPrint(w http.ResponseWriter, r *http.Request, versionID int64) {
	var plate int
	targetSerials, filterSerials, transport, err := preparePrintSerialFilter(r, &plate)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	version, err := s.store.ModelVersion(versionID)
	if errors.Is(err, farmstorage.ErrNoDatabase) || version == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "版本不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	modelID, _ := numericID(version["model_id"])
	model, err := s.store.ModelDetail(modelID)
	if err != nil || model == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "模型不存在"})
		return
	}
	raw, err := os.ReadFile(s.librarySource(version))
	if err != nil {
		s.writeJSON(w, 404, map[string]any{"detail": "版本文件不存在"})
		return
	}
	if err := applyPlate(version, raw, plate); err != nil {
		s.writeJSON(w, 409, map[string]any{"detail": err.Error()})
		return
	}
	requirements := map[string]any{
		"nozzle":         objectOrEmpty(version["nozzle"]),
		"filaments":      listOrEmpty(version["filaments"]),
		"plate_gcode":    valueOrEmpty(version["plate_gcode"]),
		"bed_type":       valueOrEmpty(version["bed_type"]),
		"printer_model":  modelVersionPrinterModel(version),
		"print_time":     objectOrEmpty(version["print_time"]),
		"filament_usage": objectOrEmpty(version["filament_usage"]),
	}
	dashboard, dashboardErr := s.dashboard("__all__")
	if dashboardErr != nil && !errors.Is(dashboardErr, farmstorage.ErrNoDatabase) {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": dashboardErr.Error()})
		return
	}
	items := make([]map[string]any, 0, len(dashboard.Printers))
	for _, printer := range dashboard.Printers {
		if filterSerials {
			if _, selected := targetSerials[strings.TrimSpace(stringValue(printer["serial"]))]; !selected {
				continue
			}
		}
		reasons := []string{}
		warnings := []string{}
		if reason := farmstorage.PrintBlockReason(stringValue(printer["model"])); reason != "" {
			reasons = append(reasons, reason)
		}
		if !boolFromAny(printer["online"]) {
			reasons = append(reasons, "打印机离线")
		}
		if transport == "local" {
			if !boolFromAny(printer["local_mqtt_enabled"]) {
				reasons = append(reasons, "本地 MQTT 未连接")
			}
			if strings.TrimSpace(stringValue(printer["host"])) == "" {
				reasons = append(reasons, "缺少打印机 IP")
			}
			if !boolFromAny(printer["has_access_code"]) {
				reasons = append(reasons, "缺少 Access Code")
			}
		} else if !boolFromAny(s.cloudPrintManager.Capability()["available"]) {
			reasons = append(reasons, firstNonEmptyString(s.cloudPrintManager.Capability()["reason"], "云打印运行环境不可用"))
		}
		if reason := nozzleMismatchReason(printer, objectOrEmpty(requirements["nozzle"])); reason != "" {
			reasons = append(reasons, reason)
		}
		if reason := printerModelMismatchReason(printer, objectOrEmpty(requirements["printer_model"])); reason != "" {
			reasons = append(reasons, reason)
		}
		if reason := batchPrinterBusyReason(printer); reason != "" {
			reasons = append(reasons, reason)
		}
		if warning := bedTypeWarning(stringValue(printer["bed_type"]), stringValue(requirements["bed_type"])); warning != "" {
			warnings = append(warnings, warning)
		}
		amsOptions := batchFilamentOptions(printer, listOrEmpty(requirements["filaments"]))
		if len(listOrEmpty(requirements["filaments"])) > 0 && len(amsOptions) == 0 {
			reasons = append(reasons, "没有可用的 AMS 通道或外挂耗材")
		}
		job := objectOrEmpty(printer["job"])
		currentNozzle := objectOrEmpty(printer["nozzle"])
		items = append(items, map[string]any{
			"printer":          preparePrinterPublic(printer),
			"eligible":         len(reasons) == 0,
			"reasons":          reasons,
			"warnings":         warnings,
			"job_status":       objectOrEmpty(job["status"]),
			"current_nozzle":   map[string]any{"diameter": currentNozzle["diameter"], "type": currentNozzle["type"]},
			"ams_options":      amsOptions,
			"requirements":     requirements,
			"snapshot_enabled": boolFromAny(printer["online"]) && boolFromAny(printer["local_mqtt_enabled"]) && strings.TrimSpace(stringValue(printer["host"])) != "" && boolFromAny(printer["has_access_code"]),
		})
	}
	sortPreparePrinters(items)
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "runtime": "go", "transport": transport, "model": model, "version": version, "printers": items,
		"max_start_interval_seconds": maxBatchInterval, "background_dispatch": true, "grouped_dispatch": true,
	})
}

func preparePrintSerialFilter(r *http.Request, plate *int) (map[string]struct{}, bool, string, error) {
	var payload map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, false, "local", nil
		}
		return nil, false, "", errors.New("请求格式错误")
	}
	transport := "local"
	if n, found := payload["plate"]; found && (json.Unmarshal(n, plate) != nil || *plate < 1) {
		return nil, false, "", errors.New("盘号无效")
	}
	if rawTransport, found := payload["transport"]; found {
		if err := json.Unmarshal(rawTransport, &transport); err != nil {
			return nil, false, "", errors.New("transport 必须是字符串")
		}
		transport = strings.ToLower(strings.TrimSpace(transport))
		if transport != "local" && transport != "cloud" {
			return nil, false, "", errors.New("打印传输方式只支持 local 或 cloud")
		}
	}
	raw, found := payload["serials"]
	if !found {
		return nil, false, transport, nil
	}
	if string(raw) == "null" {
		return nil, false, "", errors.New("serials 必须是打印机序列号数组")
	}
	var serials []string
	if err := json.Unmarshal(raw, &serials); err != nil {
		return nil, false, "", errors.New("serials 必须是打印机序列号数组")
	}
	targets := make(map[string]struct{}, len(serials))
	for _, serial := range serials {
		serial = strings.TrimSpace(serial)
		if serial != "" {
			targets[serial] = struct{}{}
		}
	}
	if len(targets) > 200 {
		return nil, false, "", errors.New("单次最多刷新 200 台打印机")
	}
	return targets, true, transport, nil
}

func (s *Server) hydrateModelVersionMetadata(version map[string]any) {
	printerModel := modelVersionPrinterModel(version)
	printTime := objectOrEmpty(version["print_time"])
	filamentUsage := objectOrEmpty(version["filament_usage"])
	if boolFromAny(printerModel["known"]) && boolFromAny(printTime["known"]) && boolFromAny(filamentUsage["known"]) {
		return
	}
	modelID, okModel := numericID(version["model_id"])
	versionID, okVersion := numericID(version["id"])
	storedFilename := strings.TrimSpace(stringValue(version["stored_filename"]))
	if !okModel || !okVersion || storedFilename == "" {
		version["printer_model"] = printerModel
		return
	}
	versionPath := s.safeModelVersionFilePath(modelID, versionID, storedFilename)
	data, err := os.ReadFile(versionPath)
	if versionPath == "" || err != nil {
		version["printer_model"] = printerModel
		return
	}
	parsed := threemf.Inspect(data).Metadata
	parsedModel := objectOrEmpty(parsed["printer_model"])
	parsedTime := objectOrEmpty(parsed["print_time"])
	parsedUsage := objectOrEmpty(parsed["filament_usage"])
	if !boolFromAny(printerModel["known"]) && boolFromAny(parsedModel["known"]) {
		version["printer_model"] = parsedModel
	} else {
		version["printer_model"] = printerModel
	}
	if !boolFromAny(printTime["known"]) && boolFromAny(parsedTime["known"]) {
		version["print_time"] = parsedTime
	}
	if !boolFromAny(filamentUsage["known"]) && boolFromAny(parsedUsage["known"]) {
		version["filament_usage"] = parsedUsage
	}
}

func (s *Server) handleDeleteModelVersion(w http.ResponseWriter, r *http.Request, versionID int64) {
	deleted, err := s.store.DeleteModelVersion(versionID)
	if errors.Is(err, farmstorage.ErrBatchPending) {
		s.writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "runtime": "go", "detail": farmstorage.ErrBatchPending.Error()})
		return
	}
	if errors.Is(err, sql.ErrNoRows) || deleted == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "版本不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	modelID, _ := numericID(deleted["model_id"])
	if versionDir := s.safeModelVersionDir(modelID, versionID); versionDir != "" {
		_ = os.RemoveAll(versionDir)
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "runtime": "go", "deleted": versionID, "model_id": modelID,
	})
}

func (s *Server) handleUpdateModelVersionInfo(w http.ResponseWriter, r *http.Request, versionID int64) {
	var payload struct {
		DisplayName string `json:"display_name"`
		Notes       string `json:"notes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	version, err := s.store.UpdateModelVersionInfo(versionID, payload.DisplayName, payload.Notes)
	if errors.Is(err, sql.ErrNoRows) || version == nil {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "版本不存在"})
		return
	}
	if err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(err.Error(), "最多") {
			status = http.StatusBadRequest
		}
		s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "version": version})
}

func (s *Server) handlePrinters(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/printers" || r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	dashboard, err := s.dashboard("__all__")
	payload := map[string]any{"ok": true, "runtime": "go", "printers": dashboard.Printers}
	if errors.Is(err, farmstorage.ErrNoDatabase) {
		payload["warning"] = "Go 后端未找到 SQLite 数据库，已返回空打印机列表"
	} else if err != nil {
		payload["warning"] = err.Error()
	}
	s.writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handlePrinterOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "runtime": "go", "detail": "method not allowed"})
		return
	}
	var serials []string
	if err := json.NewDecoder(r.Body).Decode(&serials); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
		return
	}
	updated, kept, err := s.store.UpdatePrinterOrder(serials)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "updated": updated, "serials": kept})
}

func (s *Server) handlePrinterAction(w http.ResponseWriter, r *http.Request) {
	suffix := strings.TrimPrefix(r.URL.Path, "/api/printers/")
	parts := strings.Split(strings.Trim(suffix, "/"), "/")
	if len(parts) == 2 && parts[1] == "group" && r.Method == http.MethodPost {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			_ = r.ParseForm()
		}
		result, err := s.store.UpdatePrinterGroup(parts[0], r.FormValue("machine_group"))
		if errors.Is(err, sql.ErrNoRows) {
			s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "打印机不存在"})
			return
		}
		if err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "reload": true, "serial": result["serial"], "group": result["group"]})
		return
	}
	if len(parts) == 2 && parts[1] == "bed-type" && r.Method == http.MethodPost {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			_ = r.ParseForm()
		}
		bedType := strings.TrimSpace(r.FormValue("bed_type"))
		storedBedType := ""
		if bedType != "" {
			storedBedType = printers.ProjectBedType(bedType)
		}
		if err := s.store.UpdatePrinterBedType(parts[0], storedBedType); err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, sql.ErrNoRows) {
				status = http.StatusNotFound
			}
			s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runtime": "go", "serial": parts[0], "bed_type": storedBedType, "reload": true})
		return
	}
	if r.Method == http.MethodPost && len(parts) == 3 && parts[1] == "ai" && parts[2] == "analyze" {
		s.handlePrinterAIAnalyze(w, r, parts[0])
		return
	}
	if r.Method == http.MethodPost && len(parts) == 2 {
		switch parts[1] {
		case "local-status", "cloud-status", "refresh":
			s.handlePrinterStatusAction(w, r, parts[0], parts[1])
			return
		case "temperature":
			s.handlePrinterTemperature(w, r, parts[0])
			return
		case "fan":
			s.handlePrinterFan(w, r, parts[0])
			return
		case "axis-control":
			s.handlePrinterAxisControl(w, r, parts[0])
			return
		}
	}
	if r.Method == http.MethodGet && len(parts) == 2 && parts[1] == "storage-files" {
		s.handleStorageFiles(w, r, parts[0])
		return
	}
	if r.Method == http.MethodGet && len(parts) == 2 && parts[1] == "storage-thumbnail" {
		s.handleStorageThumbnail(w, r, parts[0])
		return
	}
	if r.Method == http.MethodGet && len(parts) == 2 && parts[1] == "storage-download" {
		s.handleStorageDownload(w, r, parts[0])
		return
	}
	if r.Method == http.MethodGet && len(parts) == 2 {
		switch parts[1] {
		case "snapshot":
			s.handlePrinterSnapshot(w, r, parts[0])
			return
		case "stream.mjpeg":
			s.handlePrinterMJPEG(w, r, parts[0])
			return
		case "model-image":
			s.handlePrinterModelImage(w, r, parts[0])
			return
		}
	}
	if r.Method == http.MethodPost && len(parts) == 2 {
		switch parts[1] {
		case "storage-upload":
			s.handleStorageUpload(w, r, parts[0])
			return
		case "storage-delete":
			s.handleStorageDelete(w, r, parts[0])
			return
		case "storage-import-model":
			s.handleStorageImportModel(w, r, parts[0])
			return
		case "print-storage-file":
			s.handlePrintStorageFile(w, r, parts[0])
			return
		}
	}
	if r.Method == http.MethodPost && len(parts) == 3 && parts[1] == "command" {
		s.handlePrinterControlCommand(w, r, parts[0], parts[2])
		return
	}
	if r.Method == http.MethodPost && len(parts) == 3 && parts[1] == "speed" {
		s.handlePrinterSpeed(w, r, parts[0], parts[2])
		return
	}
	s.notImplemented(w, r)
}

func (s *Server) handleCloudAccounts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	payload, err := s.store.CloudAccountsPayload()
	payload["ok"] = true
	payload["runtime"] = "go"
	if errors.Is(err, farmstorage.ErrNoDatabase) {
		payload["warning"] = "Go 后端未找到 SQLite 数据库，已返回空云账号列表"
	} else if err != nil {
		payload["warning"] = err.Error()
	}
	s.writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleCloudPrinters(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	credentials, credentialErr := s.store.ActiveCloudCredentials()
	if credentialErr != nil {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "runtime": "go", "detail": "请先登录拓竹账号"})
		return
	}
	session := farmstorage.CloudSession{UID: credentials.UID, Username: credentials.Username, AccessToken: credentials.AccessToken}
	_, refreshErr := s.refreshCloudPrinterCache(r.Context(), session)
	payload, err := s.store.CloudPrintersPayload()
	payload["ok"] = refreshErr == nil
	payload["runtime"] = "go"
	if refreshErr != nil {
		payload["error"] = refreshErr.Error()
	}
	if errors.Is(err, farmstorage.ErrNoDatabase) {
		payload["warning"] = "Go 后端未找到 SQLite 数据库，已返回空云端打印机缓存"
	} else if err != nil {
		payload["warning"] = err.Error()
	}
	s.writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleCloudAccountAction(w http.ResponseWriter, r *http.Request) {
	suffix := strings.TrimPrefix(r.URL.Path, "/api/cloud/accounts/")
	parts := strings.Split(strings.Trim(suffix, "/"), "/")
	if len(parts) == 1 && r.Method == http.MethodPatch {
		s.handleCloudAccountAlias(w, r, parts[0])
		return
	}
	if len(parts) != 2 || parts[1] != "switch" || r.Method != http.MethodPost {
		s.notImplemented(w, r)
		return
	}
	uid, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || uid <= 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "拓竹云账号 uid 无效"})
		return
	}
	session, err := s.store.SwitchCloudAccount(uid)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "拓竹云账号不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	s.cloudCameraManager.Reset()
	s.cloudCameraCredentials.Clear()
	payload, err := s.store.CloudAccountsPayload()
	payload["ok"] = true
	payload["runtime"] = "go"
	payload["session"] = session
	if err != nil {
		payload["warning"] = err.Error()
	}
	s.writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleCloudAccountAlias(w http.ResponseWriter, r *http.Request, uidText string) {
	uid, err := strconv.ParseInt(uidText, 10, 64)
	if err != nil || uid <= 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "拓竹云账号 uid 无效"})
		return
	}
	var payload map[string]any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求 JSON 无效"})
		return
	}
	displayName := stringValue(payload["display_name"])
	if strings.TrimSpace(displayName) == "" {
		displayName = stringValue(payload["alias"])
	}
	account, err := s.store.UpdateCloudAccountDisplayName(uid, displayName)
	if errors.Is(err, sql.ErrNoRows) {
		s.writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "runtime": "go", "detail": "拓竹云账号不存在"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
		return
	}
	payloadOut, err := s.store.CloudAccountsPayload()
	payloadOut["ok"] = true
	payloadOut["runtime"] = "go"
	payloadOut["account"] = account
	if err != nil {
		payloadOut["warning"] = err.Error()
	}
	s.writeJSON(w, http.StatusOK, payloadOut)
}

func (s *Server) handleFilamentColorMappings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		payload, err := s.store.FilamentColorMappingsPayload()
		payload["ok"] = true
		payload["runtime"] = "go"
		if errors.Is(err, farmstorage.ErrNoDatabase) {
			payload["warning"] = "Go 后端未找到 SQLite 数据库，已返回空颜色映射"
		} else if err != nil {
			payload["warning"] = err.Error()
		}
		s.writeJSON(w, http.StatusOK, payload)
	case http.MethodPost:
		var payload struct {
			RGBCode string `json:"rgb_code"`
			Label   string `json:"label"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
			return
		}
		mapping, err := s.store.SaveFilamentColorMapping(payload.RGBCode, payload.Label)
		if err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "颜色编码不能为空") {
				status = http.StatusBadRequest
			}
			s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		all, err := s.store.FilamentColorMappingsPayload()
		response := map[string]any{"ok": true, "runtime": "go", "mapping": mapping}
		if err == nil {
			response["mappings"] = all["mappings"]
			response["items"] = all["items"]
		}
		s.writeJSON(w, http.StatusOK, response)
	default:
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "runtime": "go", "detail": "method not allowed"})
	}
}

func (s *Server) handleHMSMessageMappings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		payload, err := s.store.HMSMessageMappingsPayload()
		payload["ok"] = true
		payload["runtime"] = "go"
		if errors.Is(err, farmstorage.ErrNoDatabase) {
			payload["warning"] = "Go 后端未找到 SQLite 数据库，已返回空 HMS 映射"
		} else if err != nil {
			payload["warning"] = err.Error()
		}
		s.writeJSON(w, http.StatusOK, payload)
	case http.MethodPost:
		var payload struct {
			HMSCode     string `json:"hms_code"`
			Code        string `json:"code"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Suggestion  string `json:"suggestion"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "runtime": "go", "detail": "请求格式错误"})
			return
		}
		code := payload.HMSCode
		if strings.TrimSpace(code) == "" {
			code = payload.Code
		}
		mapping, err := s.store.SaveHMSMessageMapping(code, payload.Title, payload.Description, payload.Suggestion)
		if err != nil {
			status := http.StatusInternalServerError
			if strings.Contains(err.Error(), "HMS 错误代码不能为空") {
				status = http.StatusBadRequest
			}
			s.writeJSON(w, status, map[string]any{"ok": false, "runtime": "go", "detail": err.Error()})
			return
		}
		all, err := s.store.HMSMessageMappingsPayload()
		response := map[string]any{"ok": true, "runtime": "go", "mapping": mapping}
		if err == nil {
			response["mappings"] = all["mappings"]
			response["items"] = all["items"]
		}
		s.writeJSON(w, http.StatusOK, response)
	default:
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "runtime": "go", "detail": "method not allowed"})
	}
}

func (s *Server) handleCameras(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.notImplemented(w, r)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"runtime": "go",
		"cameras": s.cameraManager.Status(),
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
		return
	}
	var payload struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Next     string `json:"next"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "detail": "请求格式错误"})
		return
	}
	redirect := safeNextURL(payload.Next)
	if !s.cfg.AuthEnabled {
		s.writeJSON(w, http.StatusOK, map[string]any{"ok": true, "redirect": redirect})
		return
	}
	if !s.verifySystemCredentials(payload.Username, payload.Password) {
		s.writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "detail": "账号或密码错误"})
		return
	}
	token, expiresAt, err := s.createAuthToken(strings.TrimSpace(payload.Username), time.Now())
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "detail": "创建登录态失败"})
		return
	}
	ttl := int(s.cfg.AuthTokenTTLSeconds)
	if ttl < 60 {
		ttl = 60
	}
	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.AuthCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   ttl,
		Expires:  time.Now().Add(time.Duration(ttl) * time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("x-forwarded-proto"), "https"),
	})
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"runtime":    "go",
		"user":       map[string]any{"username": strings.TrimSpace(payload.Username)},
		"expires_at": expiresAt,
		"redirect":   redirect,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cfg.AuthCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"runtime":  "go",
		"redirect": "/login",
	})
}

func (s *Server) handleAuthSession(w http.ResponseWriter, r *http.Request) {
	claims, ok := s.authenticateRequest(r)
	if !s.cfg.AuthEnabled {
		s.writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"authenticated": true,
			"user":          map[string]any{"username": "disabled"},
			"expires_at":    nil,
		})
		return
	}
	var user any
	var expires any
	if ok {
		user = map[string]any{"username": claims.Username}
		expires = claims.Expires
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"runtime":       "go",
		"authenticated": ok,
		"user":          user,
		"expires_at":    expires,
	})
}

func (s *Server) notImplemented(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusNotImplemented, map[string]any{
		"ok":      false,
		"runtime": "go",
		"error":   "接口不存在或请求方法不受支持",
		"path":    r.URL.Path,
		"method":  r.Method,
	})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, payload map[string]any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	setSecurityHeaders(w)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func (s *Server) elementAssetsDir() string {
	return filepath.Join(s.cfg.resourceRoot(), "static", "element-ui", "assets")
}

func (s *Server) elementAssets() elementAssets {
	manifestPath := filepath.Join(s.cfg.resourceRoot(), "static", "element-ui", ".vite", "manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return elementAssets{}
	}
	var manifest map[string]elementAssetManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return elementAssets{}
	}
	entry, ok := manifest["src/main.ts"]
	if !ok || entry.File == "" {
		return elementAssets{}
	}
	assets := elementAssets{Ready: true}
	for _, href := range entry.CSS {
		if strings.TrimSpace(href) != "" {
			assets.CSS = append(assets.CSS, "/"+href)
		}
	}
	assets.JS = append(assets.JS, "/"+entry.File)
	return assets
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if s.cfg.AuthEnabled {
		if _, ok := s.authenticateRequest(r); ok {
			http.Redirect(w, r, safeNextURL(r.URL.Query().Get("next")), http.StatusSeeOther)
			return
		}
	}
	data := struct {
		NextURL         string
		DefaultUsername string
		TTLHours        int64
	}{
		NextURL:         safeNextURL(r.URL.Query().Get("next")),
		DefaultUsername: s.cfg.AuthUsername,
		TTLHours:        maxInt64(1, s.cfg.AuthTokenTTLSeconds/3600),
	}
	const page = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Bambu Deck · 系统登录</title>
  <style>
    :root { color-scheme: light; font-family: Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; background: #e6edf5; color: #0f172a; }
    * { box-sizing: border-box; }
    body { min-height: 100vh; margin: 0; display: grid; place-items: center; padding: 28px; background: linear-gradient(135deg, #d8e1ea 0%, #f8fafc 48%, #dbeafe 100%); }
    .login-shell { width: min(440px, 100%); display: grid; gap: 16px; }
    .brand { display: flex; align-items: center; gap: 12px; }
    .brand-mark { width: 42px; height: 42px; border: 1px solid #0f172a; border-radius: 14px; display: grid; place-items: center; background: #111827; color: #67e8f9; font-weight: 1000; }
    .brand strong, .brand span { display: block; }
    .brand strong { font-size: 24px; }
    .brand span { margin-top: 2px; color: #475569; font-size: 13px; font-weight: 800; }
    .login-card { border: 1px solid #111827; border-radius: 16px; background: rgba(248, 250, 252, 0.94); box-shadow: 0 22px 70px rgba(15, 23, 42, 0.18); overflow: hidden; }
    .login-head { padding: 22px 22px 14px; border-bottom: 1px solid #cbd5e1; background: linear-gradient(135deg, #111827, #1e3a8a); color: #f8fafc; }
    .login-head strong { display: block; font-size: 20px; }
    .login-head span { display: block; margin-top: 6px; color: #bfdbfe; font-size: 13px; font-weight: 800; }
    form { display: grid; gap: 14px; padding: 22px; }
    label { display: grid; gap: 7px; color: #334155; font-size: 13px; font-weight: 900; }
    input { width: 100%; min-height: 44px; padding: 10px 13px; border: 1px solid #111827; border-radius: 999px; background: #fff; color: #0f172a; font: inherit; font-weight: 800; outline: none; }
    input:focus { border-color: #2563eb; box-shadow: 0 0 0 4px rgba(37, 99, 235, 0.14); }
    button { min-height: 46px; border: 1px solid #111827; border-radius: 999px; background: linear-gradient(135deg, #2563eb, #06b6d4); color: #fff; font: inherit; font-weight: 1000; cursor: pointer; }
    button:disabled { cursor: wait; opacity: 0.68; }
    .status { min-height: 20px; margin: 0; color: #dc2626; font-size: 13px; font-weight: 900; }
    .note { margin: 0; padding: 0 22px 20px; color: #64748b; font-size: 12px; line-height: 1.7; }
  </style>
</head>
<body>
  <main class="login-shell">
    <section class="brand" aria-label="Bambu Deck">
      <span class="brand-mark">拓</span>
      <span><strong>Bambu Deck</strong><span>Go 后端 · JWT Cookie · {{.TTLHours}} 小时有效</span></span>
    </section>
    <section class="login-card">
      <div class="login-head">
        <strong>登录系统</strong>
        <span>默认账号 {{.DefaultUsername}}，首次启动密码见 data/initial-password.txt。</span>
      </div>
      <form data-login-form data-next="{{.NextURL}}">
        <label>账号<input name="username" autocomplete="username" value="{{.DefaultUsername}}" required></label>
        <label>密码<input name="password" type="password" autocomplete="current-password" required autofocus></label>
        <button type="submit">登录</button>
        <p class="status" data-login-status></p>
      </form>
      <p class="note">登录态保存在 HttpOnly Cookie 中，前端脚本不能读取。远程访问时建议在 HTTPS 或可信内网下使用。</p>
    </section>
  </main>
  <script>
    const form = document.querySelector("[data-login-form]");
    const statusNode = document.querySelector("[data-login-status]");
    form.addEventListener("submit", async (event) => {
      event.preventDefault();
      const button = form.querySelector("button");
      button.disabled = true;
      statusNode.textContent = "";
      try {
        const response = await fetch("/api/auth/login", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ username: form.username.value, password: form.password.value, next: form.dataset.next || "/ui" })
        });
        const data = await response.json().catch(() => ({}));
        if (!response.ok || data.ok === false) throw new Error(data.detail || data.error || "登录失败");
        window.location.href = data.redirect || form.dataset.next || "/ui";
      } catch (error) {
        statusNode.textContent = error instanceof Error ? error.message : "登录失败";
      } finally {
        button.disabled = false;
      }
    });
  </script>
</body>
</html>`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	setSecurityHeaders(w)
	_ = template.Must(template.New("login").Parse(page)).Execute(w, data)
}

func (s *Server) loginURL(r *http.Request) string {
	nextURL := r.URL.Path
	if r.URL.RawQuery != "" {
		nextURL += "?" + r.URL.RawQuery
	}
	return "/login?next=" + url.QueryEscape(safeNextURL(nextURL))
}

func safeNextURL(value string) string {
	text := strings.TrimSpace(value)
	if text == "" || !strings.HasPrefix(text, "/") || strings.HasPrefix(text, "//") {
		return "/ui"
	}
	if strings.ContainsAny(text, "\\\n\r") {
		return "/ui"
	}
	if strings.HasPrefix(text, "/login") || strings.HasPrefix(text, "/api/auth/") {
		return "/ui"
	}
	return text
}

func maxInt64(left int64, right int64) int64 {
	if left > right {
		return left
	}
	return right
}

func setSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	w.Header().Set("Permissions-Policy", "camera=(self), microphone=(), geolocation=()")
}

func parseIDPath(path string, prefix string) (int64, bool) {
	suffix := strings.TrimPrefix(path, prefix)
	if suffix == path || suffix == "" || strings.Contains(suffix, "/") {
		return 0, false
	}
	id, err := strconv.ParseInt(suffix, 10, 64)
	return id, err == nil && id > 0
}

func stringSliceValue(value any) ([]string, bool) {
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		text := strings.TrimSpace(stringValue(item))
		if text != "" {
			result = append(result, text)
		}
	}
	return result, true
}

func modelIDsFromPayload(value any) []int64 {
	items, ok := value.([]any)
	if !ok {
		return []int64{}
	}
	result := []int64{}
	seen := map[int64]bool{}
	for _, item := range items {
		id, ok := numericID(item)
		if ok && !seen[id] {
			seen[id] = true
			result = append(result, id)
		}
	}
	return result
}

func modelsFromPayload(value any) []map[string]any {
	items, ok := value.([]map[string]any)
	if ok {
		return items
	}
	rawItems, ok := value.([]any)
	if !ok {
		return []map[string]any{}
	}
	result := []map[string]any{}
	for _, raw := range rawItems {
		if item, ok := raw.(map[string]any); ok {
			result = append(result, item)
		}
	}
	return result
}

func versionsFromModel(model map[string]any) []map[string]any {
	return modelsFromPayload(model["versions"])
}

func numericID(value any) (int64, bool) {
	switch item := value.(type) {
	case int64:
		return item, item > 0
	case int:
		return int64(item), item > 0
	case float64:
		id := int64(item)
		return id, id > 0
	case json.Number:
		id, err := item.Int64()
		return id, err == nil && id > 0
	case string:
		id, err := strconv.ParseInt(strings.TrimSpace(item), 10, 64)
		return id, err == nil && id > 0
	default:
		return 0, false
	}
}

func modelExportManifestItem(model map[string]any) map[string]any {
	versions := []any{}
	modelID, _ := numericID(model["id"])
	for _, version := range versionsFromModel(model) {
		versionID, _ := numericID(version["id"])
		storedFilename := strings.TrimSpace(stringValue(version["stored_filename"]))
		assetPath := ""
		if modelID > 0 && versionID > 0 && storedFilename != "" {
			assetPath = modelBundleAssetPath(modelID, versionID, storedFilename)
		}
		versions = append(versions, map[string]any{
			"id":                version["id"],
			"version_no":        version["version_no"],
			"original_filename": version["original_filename"],
			"stored_filename":   storedFilename,
			"file_size":         version["file_size"],
			"file_sha1":         version["file_sha1"],
			"display_name":      valueOrEmpty(version["display_name"]),
			"notes":             valueOrEmpty(version["notes"]),
			"metadata":          objectOrEmpty(version["metadata"]),
			"nozzle":            objectOrEmpty(version["nozzle"]),
			"filaments":         listOrEmpty(version["filaments"]),
			"plate_gcode":       valueOrEmpty(version["plate_gcode"]),
			"bed_type":          valueOrEmpty(version["bed_type"]),
			"printer_model":     objectOrEmpty(version["printer_model"]),
			"print_time":        objectOrEmpty(version["print_time"]),
			"filament_usage":    objectOrEmpty(version["filament_usage"]),
			"history":           objectOrEmpty(version["history"]),
			"asset_path":        assetPath,
		})
	}
	return map[string]any{
		"id":            model["id"],
		"name":          valueOrEmpty(model["name"]),
		"group_name":    valueOrEmpty(model["group_name"]),
		"tags":          listOrEmpty(model["tags"]),
		"created_at":    valueOrEmpty(model["created_at"]),
		"updated_at":    valueOrEmpty(model["updated_at"]),
		"print_history": objectOrEmpty(model["print_history"]),
		"versions":      versions,
	}
}

func readModelBundleManifest(reader *zip.Reader) (map[string]any, error) {
	file := findZipFile(reader, "manifest.json")
	if file == nil {
		return nil, fmt.Errorf("模型包缺少 manifest.json")
	}
	handle, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("模型包 manifest.json 读取失败")
	}
	defer handle.Close()
	data, err := io.ReadAll(handle)
	if err != nil {
		return nil, fmt.Errorf("模型包 manifest.json 读取失败")
	}
	var manifest map[string]any
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("模型包 manifest.json 格式错误")
	}
	if manifest["format"] != "bambu_deck_model_bundle" {
		return nil, fmt.Errorf("模型包格式不匹配")
	}
	if _, ok := manifest["models"].([]any); !ok {
		return nil, fmt.Errorf("模型包 manifest 缺少 models 列表")
	}
	return manifest, nil
}

func modelImportPreviewFromArchive(reader *zip.Reader, manifest map[string]any, existingModels []map[string]any) map[string]any {
	existingSHA1 := existingModelVersionSHA1(existingModels)
	seenSHA1 := map[string]bool{}
	items := []any{}
	totals := map[string]int{
		"model_count":              0,
		"version_count":            0,
		"importable_version_count": 0,
		"duplicate_version_count":  0,
		"warning_count":            0,
	}
	rawModels, _ := manifest["models"].([]any)
	for _, rawModel := range rawModels {
		model, ok := rawModel.(map[string]any)
		if !ok {
			continue
		}
		existingModel := findExistingModelForImport(existingModels, model)
		versions := []any{}
		warnings := []string{}
		thumbnailDataURL := ""
		fallbackThumbnailDataURL := ""
		importableCount := 0
		duplicateCount := 0
		rawVersions, _ := model["versions"].([]any)
		for _, rawVersion := range rawVersions {
			version, ok := rawVersion.(map[string]any)
			if !ok {
				continue
			}
			assetPath := safeModelBundleAssetName(stringValue(version["asset_path"]))
			originalFilename := stringValue(version["original_filename"])
			if originalFilename == "" {
				originalFilename = filepath.Base(assetPath)
				if originalFilename == "." || originalFilename == "" {
					originalFilename = "import.3mf"
				}
			}
			versionItem := map[string]any{
				"version_no":        version["version_no"],
				"original_filename": originalFilename,
				"display_name":      valueOrEmpty(version["display_name"]),
				"asset_path":        assetPath,
				"file_sha1":         "",
				"importable":        false,
				"duplicate":         false,
				"duplicate_reason":  "",
				"warning":           "",
			}
			if assetPath == "" {
				versionItem["warning"] = "缺少版本文件路径"
				warnings = append(warnings, stringValue(versionItem["warning"]))
				versions = append(versions, versionItem)
				continue
			}
			data, ok := readZipAsset(reader, assetPath)
			if !ok {
				versionItem["warning"] = "缺少版本文件 " + assetPath
				warnings = append(warnings, stringValue(versionItem["warning"]))
				versions = append(versions, versionItem)
				continue
			}
			fileSHA1 := sha1Hex(data)
			versionItem["file_sha1"] = fileSHA1
			inspection := threemf.Inspect(data)
			versionThumbnail := thumbnailDataURLForInspection(inspection)
			if versionThumbnail != "" && fallbackThumbnailDataURL == "" {
				fallbackThumbnailDataURL = versionThumbnail
			}
			if existingSHA1[fileSHA1] {
				duplicateCount++
				versionItem["duplicate"] = true
				versionItem["duplicate_reason"] = "当前模型库已存在相同版本文件"
			} else if seenSHA1[fileSHA1] {
				duplicateCount++
				versionItem["duplicate"] = true
				versionItem["duplicate_reason"] = "导入包内已有相同版本文件"
			} else {
				importableCount++
				versionItem["importable"] = true
				seenSHA1[fileSHA1] = true
				if versionThumbnail != "" && thumbnailDataURL == "" {
					thumbnailDataURL = versionThumbnail
				}
			}
			versions = append(versions, versionItem)
		}
		status := "importable"
		statusLabel := "重复已有"
		if len(versions) > 0 && duplicateCount == len(versions) {
			status = "duplicate"
		}
		if importableCount > 0 && existingModel != nil {
			status = "append"
			statusLabel = "追加新版本"
		} else if importableCount > 0 {
			status = "new"
			statusLabel = "可导入新模型"
		} else if len(warnings) > 0 && duplicateCount == 0 {
			status = "warning"
			statusLabel = "需要检查"
		}
		item := map[string]any{
			"name":                     valueOrFallback(model["name"], "导入模型"),
			"group_name":               valueOrEmpty(model["group_name"]),
			"tags":                     listOrEmpty(model["tags"]),
			"existing_model_id":        nil,
			"existing_model_name":      "",
			"status":                   status,
			"status_label":             statusLabel,
			"thumbnail_data_url":       valueOrFallback(thumbnailDataURL, fallbackThumbnailDataURL),
			"version_count":            len(versions),
			"importable_version_count": importableCount,
			"duplicate_version_count":  duplicateCount,
			"warning_count":            len(warnings),
			"warnings":                 warnings,
			"versions":                 versions,
		}
		if existingModel != nil {
			item["existing_model_id"] = existingModel["id"]
			item["existing_model_name"] = valueOrEmpty(existingModel["name"])
		}
		totals["model_count"]++
		totals["version_count"] += len(versions)
		totals["importable_version_count"] += importableCount
		totals["duplicate_version_count"] += duplicateCount
		totals["warning_count"] += len(warnings)
		items = append(items, item)
	}
	return map[string]any{"summary": totals, "models": items}
}

func existingModelVersionSHA1(models []map[string]any) map[string]bool {
	result := map[string]bool{}
	for _, model := range models {
		for _, version := range versionsFromModel(model) {
			fileSHA1 := strings.TrimSpace(stringValue(version["file_sha1"]))
			if fileSHA1 != "" {
				result[fileSHA1] = true
			}
		}
	}
	return result
}

func findExistingModelForImport(models []map[string]any, rawModel map[string]any) map[string]any {
	targetName := valueOrFallback(rawModel["name"], "导入模型")
	targetGroup := valueOrEmpty(rawModel["group_name"])
	targetTags := modelImportTagsKey(listOrEmpty(rawModel["tags"]))
	for _, model := range models {
		if valueOrEmpty(model["name"]) != targetName {
			continue
		}
		if valueOrEmpty(model["group_name"]) != targetGroup {
			continue
		}
		if strings.Join(modelImportTagsKey(listOrEmpty(model["tags"])), "\x00") != strings.Join(targetTags, "\x00") {
			continue
		}
		return model
	}
	return nil
}

func modelImportTagsKey(tags []any) []string {
	set := map[string]bool{}
	for _, tag := range tags {
		clean := strings.ToLower(strings.TrimSpace(stringValue(tag)))
		if clean != "" {
			set[clean] = true
		}
	}
	result := make([]string, 0, len(set))
	for tag := range set {
		result = append(result, tag)
	}
	for i := 0; i < len(result); i++ {
		for j := i + 1; j < len(result); j++ {
			if result[j] < result[i] {
				result[i], result[j] = result[j], result[i]
			}
		}
	}
	return result
}

func modelBundleAssetPath(modelID int64, versionID int64, storedFilename string) string {
	safeName := filepath.Base(strings.TrimSpace(storedFilename))
	if safeName == "." || safeName == "" {
		safeName = "model.3mf"
	}
	return "assets/" + strconv.FormatInt(modelID, 10) + "/" + strconv.FormatInt(versionID, 10) + "/" + safeName
}

func safeModelBundleAssetName(value string) string {
	clean := strings.TrimLeft(strings.TrimSpace(strings.ReplaceAll(value, "\\", "/")), "/")
	if clean == "" || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
		return ""
	}
	if !strings.HasPrefix(clean, "assets/") {
		return ""
	}
	return clean
}

func findZipFile(reader *zip.Reader, name string) *zip.File {
	for _, file := range reader.File {
		if file.Name == name {
			return file
		}
	}
	return nil
}

func readZipAsset(reader *zip.Reader, assetPath string) ([]byte, bool) {
	file := findZipFile(reader, assetPath)
	if file == nil || file.UncompressedSize64 > 256<<20 {
		return nil, false
	}
	handle, err := file.Open()
	if err != nil {
		return nil, false
	}
	defer handle.Close()
	data, err := io.ReadAll(io.LimitReader(handle, (256<<20)+1))
	return data, err == nil && len(data) <= 256<<20
}

func sha1Hex(data []byte) string {
	sum := sha1.Sum(data)
	return fmt.Sprintf("%x", sum[:])
}

func thumbnailDataURLForInspection(inspection threemf.Inspection) string {
	if len(inspection.Thumbnail) == 0 || inspection.ThumbnailMediaType == "" {
		return ""
	}
	return "data:" + inspection.ThumbnailMediaType + ";base64," + base64.StdEncoding.EncodeToString(inspection.Thumbnail)
}

func (s *Server) safeModelVersionFilePath(modelID int64, versionID int64, storedFilename string) string {
	safeName := filepath.Base(strings.TrimSpace(storedFilename))
	if safeName == "." || safeName == "" {
		return ""
	}
	root, err := filepath.Abs(filepath.Join(s.cfg.AppRoot, "data", "model_library"))
	if err != nil {
		return ""
	}
	candidate, err := filepath.Abs(filepath.Join(root, strconv.FormatInt(modelID, 10), strconv.FormatInt(versionID, 10), safeName))
	if err != nil {
		return ""
	}
	if candidate != root && strings.HasPrefix(candidate, root+string(os.PathSeparator)) {
		return candidate
	}
	return ""
}

func (s *Server) safeModelVersionDir(modelID int64, versionID int64) string {
	root, err := filepath.Abs(filepath.Join(s.cfg.AppRoot, "data", "model_library"))
	if err != nil {
		return ""
	}
	candidate, err := filepath.Abs(filepath.Join(root, strconv.FormatInt(modelID, 10), strconv.FormatInt(versionID, 10)))
	if err != nil {
		return ""
	}
	if candidate != root && strings.HasPrefix(candidate, root+string(os.PathSeparator)) {
		return candidate
	}
	return ""
}

func (s *Server) safeModelDir(modelID int64) string {
	root, err := filepath.Abs(filepath.Join(s.cfg.AppRoot, "data", "model_library"))
	if err != nil {
		return ""
	}
	candidate, err := filepath.Abs(filepath.Join(root, strconv.FormatInt(modelID, 10)))
	if err != nil {
		return ""
	}
	if candidate != root && strings.HasPrefix(candidate, root+string(os.PathSeparator)) {
		return candidate
	}
	return ""
}

func safeImportedFilename(filename string) string {
	name := pathpkg.Base(strings.ReplaceAll(strings.TrimSpace(filename), "\\", "/"))
	name = strings.ReplaceAll(name, "\x00", "_")
	if name == "." || name == "" {
		name = "upload.3mf"
	}
	runes := []rune(name)
	if len(runes) > 160 {
		name = string(runes[:160])
	}
	return name
}

func importedStoredFilename(modelID int64, versionID int64, originalFilename string) string {
	digest := sha1Hex([]byte(fmt.Sprintf("%d:%d:%s", modelID, versionID, originalFilename)))
	return "version_" + strconv.FormatInt(versionID, 10) + "_" + digest[:16] + ".3mf"
}

func writeAtomicFile(target string, data []byte) error {
	directory := filepath.Dir(target)
	temporary, err := os.CreateTemp(directory, ".bambu-deck-import-*")
	if err != nil {
		return err
	}
	temporaryName := temporary.Name()
	defer func() { _ = os.Remove(temporaryName) }()
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryName, target)
}

func stringsFromList(values []any) []string {
	result := []string{}
	for _, value := range values {
		if text := strings.TrimSpace(stringValue(value)); text != "" {
			result = append(result, text)
		}
	}
	return result
}

func replaceModelDetail(models []map[string]any, replacement map[string]any) []map[string]any {
	replacementID, _ := numericID(replacement["id"])
	result := make([]map[string]any, 0, len(models)+1)
	for _, model := range models {
		modelID, _ := numericID(model["id"])
		if replacementID > 0 && modelID == replacementID {
			continue
		}
		result = append(result, model)
	}
	return append(result, replacement)
}

func valueOrEmpty(value any) string {
	return stringValue(value)
}

func valueOrFallback(value any, fallback string) string {
	text := strings.TrimSpace(stringValue(value))
	if text == "" {
		return fallback
	}
	return text
}

func objectOrEmpty(value any) map[string]any {
	if item, ok := value.(map[string]any); ok {
		return item
	}
	return map[string]any{}
}

func listOrEmpty(value any) []any {
	if item, ok := value.([]any); ok {
		return item
	}
	if item, ok := value.([]string); ok {
		result := make([]any, 0, len(item))
		for _, value := range item {
			result = append(result, value)
		}
		return result
	}
	return []any{}
}

func modelVersionPrinterModel(version map[string]any) map[string]any {
	if printerModel := objectOrEmpty(version["printer_model"]); boolFromAny(printerModel["known"]) {
		return printerModel
	}
	metadata := objectOrEmpty(version["metadata"])
	if printerModel := objectOrEmpty(metadata["printer_model"]); boolFromAny(printerModel["known"]) {
		return printerModel
	}
	return map[string]any{"raw": "", "model": "", "name": "", "label": "未知机型", "known": false, "source": ""}
}

func nozzleMismatchReason(printer map[string]any, requirement map[string]any) string {
	requiredDiameter, ok := float64FromAny(requirement["diameter"])
	if !ok {
		return "无法读取模型喷嘴口径，已阻止直接打印"
	}
	current := objectOrEmpty(printer["nozzle"])
	actualDiameter, ok := float64FromAny(current["diameter"])
	if !ok {
		return "无法确认当前机器喷嘴口径，请先同步本地 MQTT 状态"
	}
	if math.Abs(actualDiameter-requiredDiameter) > 0.01 {
		return fmt.Sprintf("喷嘴口径不匹配：模型需要 %gmm，当前机器是 %gmm", requiredDiameter, actualDiameter)
	}
	return ""
}

func printerModelMismatchReason(printer map[string]any, requirement map[string]any) string {
	target := threemf.NormalizePrinterModel(firstNonEmptyString(requirement["model"], requirement["raw"], requirement["name"]))
	if target == "" {
		return "无法读取模型目标机型，已阻止直接打印"
	}
	actual := threemf.NormalizePrinterModel(stringValue(printer["model"]))
	if actual == "" {
		return valueOrFallback(printer["name"], "当前机器") + " 缺少打印机型号，不能批量打印"
	}
	if actual != target {
		return fmt.Sprintf("打印机型号不匹配：模型需要 %s，当前机器是 %s", target, actual)
	}
	return ""
}

func bedTypeWarning(current string, required string) string {
	requiredValue := strings.TrimSpace(required)
	if requiredValue == "" {
		return ""
	}
	requiredKey := printers.ProjectBedType(requiredValue)
	currentValue := strings.TrimSpace(current)
	if currentValue == "" {
		return fmt.Sprintf("打印板未维护，本次模型需要 %s", printBedTypeLabel(requiredKey))
	}
	currentKey := printers.ProjectBedType(currentValue)
	if currentKey != requiredKey {
		return fmt.Sprintf("打印板不一致：当前 %s，模型需要 %s", printBedTypeLabel(currentKey), printBedTypeLabel(requiredKey))
	}
	return ""
}

func printBedTypeLabel(value string) string {
	switch printers.ProjectBedType(value) {
	case "textured_plate":
		return "纹理 PEI 板"
	case "supertack_plate":
		return "冷打板"
	case "cool_plate":
		return "冷板"
	case "eng_plate":
		return "工程板"
	case "hot_plate":
		return "高温板"
	case "smooth_pei_plate":
		return "光面 PEI 板"
	default:
		return strings.TrimSpace(value)
	}
}

func batchPrinterBusyReason(printer map[string]any) string {
	job := objectOrEmpty(printer["job"])
	status := objectOrEmpty(job["status"])
	state := strings.ToLower(strings.TrimSpace(stringValue(status["state"])))
	statusText := strings.ToLower(strings.Join([]string{state, stringValue(status["label"]), stringValue(printer["print_status"])}, " "))
	if state == "paused" || strings.Contains(statusText, "pause") || strings.Contains(statusText, "暂停") {
		return "当前暂停中"
	}
	if boolFromAny(job["active"]) || state == "running" || strings.Contains(statusText, "running") || strings.Contains(statusText, "printing") || strings.Contains(statusText, "打印中") {
		return "正在打印"
	}
	return ""
}

func batchFilamentOptions(printer map[string]any, filaments []any) []any {
	context := objectOrEmpty(printer["storage_context"])
	rawOptions := listOrEmpty(context["ams_options"])
	result := []any{}
	for _, raw := range rawOptions {
		option, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if boolFromAny(option["external"]) && len(filaments) > 1 {
			continue
		}
		result = append(result, option)
	}
	return result
}

func preparePrinterPublic(printer map[string]any) map[string]any {
	result := map[string]any{}
	for _, key := range []string{
		"serial", "name", "cloud_name", "cloud_name_source", "model", "machine_group", "host", "online",
		"print_status", "has_access_code", "local_mqtt_enabled", "updated_at", "job", "nozzle", "bed_type",
	} {
		if value, ok := printer[key]; ok {
			result[key] = value
		}
	}
	nozzle := objectOrEmpty(printer["nozzle"])
	result["nozzle_diameter"] = nozzle["diameter"]
	result["nozzle_type"] = nozzle["type"]
	return result
}

func sortPreparePrinters(items []map[string]any) {
	sort.SliceStable(items, func(left int, right int) bool {
		leftEligible := boolFromAny(items[left]["eligible"])
		rightEligible := boolFromAny(items[right]["eligible"])
		if leftEligible != rightEligible {
			return leftEligible
		}
		leftPrinter := objectOrEmpty(items[left]["printer"])
		rightPrinter := objectOrEmpty(items[right]["printer"])
		leftRank := preparePrinterStatusRank(leftPrinter)
		rightRank := preparePrinterStatusRank(rightPrinter)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		leftGroup := strings.TrimSpace(stringValue(leftPrinter["machine_group"]))
		rightGroup := strings.TrimSpace(stringValue(rightPrinter["machine_group"]))
		if leftGroup != rightGroup {
			return leftGroup < rightGroup
		}
		leftName := firstNonEmptyString(leftPrinter["name"], leftPrinter["serial"])
		rightName := firstNonEmptyString(rightPrinter["name"], rightPrinter["serial"])
		return leftName < rightName
	})
}

func preparePrinterStatusRank(printer map[string]any) int {
	status := strings.ToLower(strings.TrimSpace(stringValue(printer["print_status"])))
	if strings.Contains(status, "print") || strings.Contains(status, "running") || strings.Contains(status, "打印中") {
		return 0
	}
	if strings.Contains(status, "pause") || strings.Contains(status, "暂停") {
		return 1
	}
	if strings.Contains(status, "idle") || strings.Contains(status, "空闲") {
		return 2
	}
	return 3
}

func boolFromAny(value any) bool {
	switch item := value.(type) {
	case bool:
		return item
	case int:
		return item != 0
	case int64:
		return item != 0
	case float64:
		return item != 0
	case string:
		parsed, _ := strconv.ParseBool(strings.TrimSpace(item))
		return parsed
	default:
		return false
	}
}

func float64FromAny(value any) (float64, bool) {
	switch item := value.(type) {
	case float64:
		return item, true
	case float32:
		return float64(item), true
	case int:
		return float64(item), true
	case int64:
		return float64(item), true
	case json.Number:
		parsed, err := item.Float64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(item), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func firstNonEmptyString(values ...any) string {
	for _, value := range values {
		if text := strings.TrimSpace(stringValue(value)); text != "" {
			return text
		}
	}
	return ""
}

func cleanNumberLabel(value any) string {
	text := strings.TrimSpace(stringValue(value))
	if text != "" {
		return text
	}
	if id, ok := numericID(value); ok {
		return strconv.FormatInt(id, 10)
	}
	return "-"
}

func (s *Server) safeReadThumbnail(path string) ([]byte, string, bool) {
	clean, err := filepath.Abs(path)
	if err != nil {
		return nil, "", false
	}
	dataRoot, err := filepath.Abs(filepath.Join(s.cfg.AppRoot, "data"))
	if err != nil {
		return nil, "", false
	}
	if clean != dataRoot && !strings.HasPrefix(clean, dataRoot+string(os.PathSeparator)) {
		return nil, "", false
	}
	data, err := os.ReadFile(clean)
	if err != nil {
		return nil, "", false
	}
	switch strings.ToLower(filepath.Ext(clean)) {
	case ".png":
		return data, "image/png", true
	case ".jpg", ".jpeg":
		return data, "image/jpeg", true
	case ".svg":
		return data, "image/svg+xml", true
	default:
		return nil, "", false
	}
}

func (s *Server) writeThumbnail(w http.ResponseWriter, data []byte, mediaType string) {
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("Cache-Control", "public, max-age=300")
	setSecurityHeaders(w)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func placeholderThumbnail(label string) []byte {
	text := strings.TrimSpace(label)
	if text == "" {
		text = "3MF"
	}
	if len([]rune(text)) > 22 {
		runes := []rune(text)
		text = string(runes[:22])
	}
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="512" height="320" viewBox="0 0 512 320">
  <rect width="512" height="320" rx="28" fill="#d8e1ea"/>
  <rect x="34" y="34" width="444" height="252" rx="22" fill="#f8fafc" stroke="#94a3b8" stroke-width="4"/>
  <text x="256" y="144" text-anchor="middle" font-family="Arial,sans-serif" font-size="54" font-weight="800" fill="#0f172a">3MF</text>
  <text x="256" y="204" text-anchor="middle" font-family="Arial,sans-serif" font-size="24" fill="#475569">` + html.EscapeString(text) + `</text>
</svg>`
	return []byte(svg)
}
