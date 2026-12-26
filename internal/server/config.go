package server

import (
	"bufio"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Config struct {
	Host                           string
	Port                           string
	AppRoot                        string
	ResourceRoot                   string
	MacBundle                      string
	PortableInstall                bool
	DatabasePath                   string
	AuthEnabled                    bool
	AuthUsername                   string
	AuthPasswordHash               string
	AuthJWTSecret                  string
	AuthTokenTTLSeconds            int64
	AuthCookieName                 string
	BambuCNBaseURL                 string
	BambuCNMQTTURL                 string
	ControlSettleDelay             time.Duration
	PageRefreshWorkers             int
	GlobalAutoRefreshEnabled       bool
	GlobalAutoRefreshInterval      time.Duration
	StorageReadEnabled             bool
	StorageReadConfigured          bool
	StorageCacheTTL                time.Duration
	StorageManualRefreshCooldown   time.Duration
	StorageMaxWorkers              int
	StorageThumbnailTTL            time.Duration
	StorageThumbnailFailureBackoff time.Duration
	CloudMQTTStatusCooldown        time.Duration
	CloudTaskCacheTTL              time.Duration
	CloudCameraBridgeCommand       string
	CloudCameraFirstFrameTimeout   time.Duration
	CloudCameraMaxWorkers          int
	CloudCameraIdleTimeout         time.Duration
	CloudCameraFailureCooldown     time.Duration
	CloudCameraCredentialsTTL      time.Duration
	CloudCameraCredentialsBackoff  time.Duration
	CloudPrintBridgeCommand        string
	CloudPrintPluginPath           string
	CloudPrintConfigDir            string
	CloudPrintCertDir              string
	HMSUpdateEnabled               bool
	HMSReleaseAPIURL               string
	HMSDownloadBaseURL             string
}

func ConfigFromEnv() Config {
	return configFromPaths(appPathsFromEnv())
}

// AppRootFromEnv locates the installation without reading its configuration.
func AppRootFromEnv() string {
	return appPathsFromEnv().AppRoot
}

type resolvedAppPaths struct {
	AppRoot         string
	ResourceRoot    string
	MacBundle       string
	PortableInstall bool
}

func appPathsFromEnv() resolvedAppPaths {
	cwd, err := os.Getwd()
	if err != nil || cwd == "" {
		cwd = "."
	}
	executable, _ := os.Executable()
	home, _ := os.UserHomeDir()
	return resolveAppPaths(cwd, executable, os.Getenv("BAMBU_DECK_APP_ROOT"), home, runtime.GOOS)
}

func resolveAppPaths(cwd, executable, envRoot, home, goos string) resolvedAppPaths {
	if goos == "darwin" && executable != "" {
		if bundle, resources, installDir, ok := macBundleLayout(executable); ok {
			if envRoot != "" {
				root := absoluteClean(envRoot)
				portableRoot := macPortableRoot(installDir)
				return resolvedAppPaths{
					AppRoot: root, ResourceRoot: resources, MacBundle: bundle,
					PortableInstall: portableRoot != "" && filepath.Clean(root) == filepath.Clean(portableRoot),
				}
			}
			if portableRoot := macPortableRoot(installDir); portableRoot != "" {
				return resolvedAppPaths{AppRoot: portableRoot, ResourceRoot: resources, MacBundle: bundle, PortableInstall: true}
			}
			return resolvedAppPaths{
				AppRoot:      absoluteClean(filepath.Join(home, "Library", "Application Support", "Bambu Deck")),
				ResourceRoot: resources,
				MacBundle:    bundle,
			}
		}
	}
	root := cwd
	if envRoot != "" {
		root = envRoot
	} else {
		executableDir := ""
		if executable != "" {
			executableDir = filepath.Dir(executable)
		}
		if executableDir != "" && isAppRoot(executableDir) {
			root = executableDir
		} else if filepath.Base(executableDir) == "MacOS" && filepath.Base(filepath.Dir(executableDir)) == "Contents" {
			root = filepath.Clean(filepath.Join(executableDir, "../../.."))
		} else {
			root = discoverAppRoot(root, executableDir)
		}
	}
	root = absoluteClean(root)
	return resolvedAppPaths{AppRoot: root, ResourceRoot: root}
}

func absoluteClean(path string) string {
	if path == "" {
		return ""
	}
	root := filepath.Clean(path)
	if absRoot, err := filepath.Abs(root); err == nil {
		root = absRoot
	}
	return root
}

// macBundleLayout recognizes a complete macOS .app bundle. Resources stay
// inside the signed bundle even when AppTranslocation mounts it read-only.
func macBundleLayout(executable string) (bundle, resources, installDir string, ok bool) {
	exeDir := filepath.Dir(filepath.Clean(executable))
	contents := filepath.Dir(exeDir)
	bundle = filepath.Dir(contents)
	if filepath.Base(exeDir) != "MacOS" || filepath.Base(contents) != "Contents" || filepath.Ext(bundle) != ".app" {
		return "", "", "", false
	}
	resources = filepath.Join(contents, "Resources")
	if info, err := os.Stat(resources); err != nil || !info.IsDir() {
		return "", "", "", false
	}
	return absoluteClean(bundle), absoluteClean(resources), absoluteClean(filepath.Dir(bundle)), true
}

func macPortableRoot(installDir string) string {
	clean := absoluteClean(installDir)
	if clean == "" || clean == string(filepath.Separator) {
		return ""
	}
	slashPath := filepath.ToSlash(clean) + "/"
	if strings.Contains(slashPath, "/AppTranslocation/") {
		return ""
	}
	for _, name := range []string{
		"static/element-ui/.vite/manifest.json",
		"static/h5/index.html",
		"slicer/slicer_worker.py",
	} {
		info, err := os.Stat(filepath.Join(clean, filepath.FromSlash(name)))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return ""
		}
	}
	probe, err := os.CreateTemp(clean, ".bambu-deck-write-*")
	if err != nil {
		return ""
	}
	probePath := probe.Name()
	_ = probe.Close()
	if os.Remove(probePath) != nil {
		return ""
	}
	return clean
}

func (c Config) resourceRoot() string {
	if strings.TrimSpace(c.ResourceRoot) != "" {
		return filepath.Clean(c.ResourceRoot)
	}
	if strings.TrimSpace(c.AppRoot) != "" {
		return filepath.Clean(c.AppRoot)
	}
	return "."
}

// ConfigFromRoot loads settings for an explicit installation or data root.
func ConfigFromRoot(root string) Config {
	root = absoluteClean(root)
	return configFromPaths(resolvedAppPaths{AppRoot: root, ResourceRoot: root})
}

func configFromPaths(paths resolvedAppPaths) Config {
	root := absoluteClean(paths.AppRoot)
	resources := absoluteClean(paths.ResourceRoot)
	if resources == "" {
		resources = root
	}
	fileEnv := loadDataEnv(filepath.Join(root, "data", ".env"))
	return Config{
		Host:                           configValue(fileEnv, "BAMBU_DECK_HOST", "127.0.0.1"),
		Port:                           configValue(fileEnv, "BAMBU_DECK_PORT", "8020"),
		AppRoot:                        root,
		ResourceRoot:                   resources,
		MacBundle:                      absoluteClean(paths.MacBundle),
		PortableInstall:                paths.PortableInstall,
		DatabasePath:                   configValue(fileEnv, "DATABASE_PATH", filepath.Join(root, "data", "bambu_deck.sqlite3")),
		AuthEnabled:                    configBool(fileEnv, "AUTH_ENABLED", true),
		AuthUsername:                   configValue(fileEnv, "AUTH_USERNAME", "admin"),
		AuthPasswordHash:               configValue(fileEnv, "AUTH_PASSWORD_HASH", ""),
		AuthJWTSecret:                  configValue(fileEnv, "AUTH_JWT_SECRET", ""),
		AuthTokenTTLSeconds:            configInt64(fileEnv, "AUTH_TOKEN_TTL_SECONDS", 86400),
		AuthCookieName:                 configValue(fileEnv, "AUTH_COOKIE_NAME", "bambu_deck_auth"),
		BambuCNBaseURL:                 configValue(fileEnv, "BAMBU_CN_BASE_URL", "https://api.bambulab.cn"),
		BambuCNMQTTURL:                 configValue(fileEnv, "BAMBU_CN_MQTT_URL", "mqtts://cn.mqtt.bambulab.com:8883"),
		ControlSettleDelay:             800 * time.Millisecond,
		PageRefreshWorkers:             int(configInt64(fileEnv, "PAGE_REFRESH_WORKERS", 4)),
		GlobalAutoRefreshEnabled:       configBool(fileEnv, "GLOBAL_AUTO_REFRESH_ENABLED", true),
		GlobalAutoRefreshInterval:      time.Duration(configInt64(fileEnv, "GLOBAL_AUTO_REFRESH_INTERVAL_SECONDS", 30)) * time.Second,
		StorageReadEnabled:             configBool(fileEnv, "PRINTER_STORAGE_READ_ENABLED", true),
		StorageReadConfigured:          true,
		StorageCacheTTL:                time.Duration(configInt64(fileEnv, "PRINTER_STORAGE_SCAN_CACHE_TTL_SECONDS", 600)) * time.Second,
		StorageManualRefreshCooldown:   time.Duration(configInt64(fileEnv, "PRINTER_STORAGE_MANUAL_REFRESH_COOLDOWN_SECONDS", 300)) * time.Second,
		StorageMaxWorkers:              int(configInt64(fileEnv, "PRINTER_STORAGE_MAX_WORKERS", 2)),
		StorageThumbnailTTL:            time.Duration(configInt64(fileEnv, "PRINTER_STORAGE_THUMBNAIL_TTL_SECONDS", 600)) * time.Second,
		StorageThumbnailFailureBackoff: time.Duration(configInt64(fileEnv, "PRINTER_STORAGE_THUMBNAIL_FAILURE_BACKOFF_SECONDS", 60)) * time.Second,
		CloudMQTTStatusCooldown:        time.Duration(configInt64(fileEnv, "CLOUD_MQTT_STATUS_COOLDOWN_SECONDS", 60)) * time.Second,
		CloudTaskCacheTTL:              time.Duration(configInt64(fileEnv, "CLOUD_TASK_CACHE_TTL_SECONDS", 30)) * time.Second,
		CloudCameraBridgeCommand:       configValue(fileEnv, "CLOUD_CAMERA_BRIDGE_COMMAND", ""),
		CloudCameraFirstFrameTimeout:   time.Duration(configInt64(fileEnv, "CLOUD_CAMERA_FIRST_FRAME_TIMEOUT_SECONDS", 45)) * time.Second,
		CloudCameraMaxWorkers:          int(configInt64(fileEnv, "CLOUD_CAMERA_MAX_WORKERS", 5)),
		CloudCameraIdleTimeout:         time.Duration(configInt64(fileEnv, "CLOUD_CAMERA_IDLE_TIMEOUT_SECONDS", 60)) * time.Second,
		CloudCameraFailureCooldown:     time.Duration(configInt64(fileEnv, "CLOUD_CAMERA_FAILURE_COOLDOWN_SECONDS", 20)) * time.Second,
		CloudCameraCredentialsTTL:      time.Duration(configInt64(fileEnv, "CLOUD_CAMERA_CREDENTIALS_TTL_SECONDS", 3600)) * time.Second,
		CloudCameraCredentialsBackoff:  time.Duration(configInt64(fileEnv, "CLOUD_CAMERA_CREDENTIALS_FAILURE_BACKOFF_SECONDS", 300)) * time.Second,
		CloudPrintBridgeCommand:        configValue(fileEnv, "CLOUD_PRINT_BRIDGE_COMMAND", ""),
		CloudPrintPluginPath:           configValue(fileEnv, "CLOUD_PRINT_PLUGIN_PATH", ""),
		CloudPrintConfigDir:            configValue(fileEnv, "CLOUD_PRINT_CONFIG_DIR", ""),
		CloudPrintCertDir:              configValue(fileEnv, "CLOUD_PRINT_CERT_DIR", ""),
		HMSUpdateEnabled:               configBool(fileEnv, "HMS_UPDATE_ENABLED", true),
		HMSReleaseAPIURL:               configValue(fileEnv, "HMS_RELEASE_API_URL", defaultHMSReleaseAPIURL),
		HMSDownloadBaseURL:             configValue(fileEnv, "HMS_DOWNLOAD_BASE_URL", defaultHMSDownloadBaseURL),
	}
}

func loadDataEnv(path string) map[string]string {
	file, err := os.Open(path)
	if err != nil {
		return map[string]string{}
	}
	defer file.Close()
	values := map[string]string{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "export ") && strings.TrimSpace(strings.TrimPrefix(line, "export ")) == "" {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 {
			quote := value[0]
			if (quote == '\'' || quote == '"') && value[len(value)-1] == quote {
				value = value[1 : len(value)-1]
			}
		}
		values[key] = value
	}
	return values
}

func configValue(fileEnv map[string]string, key string, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	if value, ok := fileEnv[key]; ok && value != "" {
		return value
	}
	return fallback
}

func configBool(fileEnv map[string]string, key string, fallback bool) bool {
	value := os.Getenv(key)
	if value == "" {
		value = fileEnv[key]
	}
	if value == "" {
		return fallback
	}
	switch value {
	case "1", "true", "TRUE", "yes", "YES", "on", "ON":
		return true
	case "0", "false", "FALSE", "no", "NO", "off", "OFF":
		return false
	default:
		return fallback
	}
}

func configInt64(fileEnv map[string]string, key string, fallback int64) int64 {
	value := os.Getenv(key)
	if value == "" {
		value = fileEnv[key]
	}
	return parsePositiveInt64(value, fallback)
}

func positiveConfigInt(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func discoverAppRoot(starts ...string) string {
	for _, start := range starts {
		candidate := filepath.Clean(start)
		for depth := 0; depth < 6; depth++ {
			if isAppRoot(candidate) {
				return candidate
			}
			parent := filepath.Dir(candidate)
			if parent == candidate {
				break
			}
			candidate = parent
		}
	}
	if len(starts) > 0 {
		return starts[0]
	}
	return "."
}

func isAppRoot(candidate string) bool {
	for _, dir := range []string{filepath.Join("static", "element-ui"), filepath.Join("cmd", "bambu-deck")} {
		if st, err := os.Stat(filepath.Join(candidate, dir)); err == nil && st.IsDir() {
			return true
		}
	}
	return false
}

func (c Config) Addr() string {
	return net.JoinHostPort(c.Host, c.Port)
}

func envOrDefault(key string, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func envBoolOrDefault(key string, fallback bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	switch value {
	case "1", "true", "TRUE", "yes", "YES", "on", "ON":
		return true
	case "0", "false", "FALSE", "no", "NO", "off", "OFF":
		return false
	default:
		return fallback
	}
}

func envInt64OrDefault(key string, fallback int64) int64 {
	return parsePositiveInt64(os.Getenv(key), fallback)
}

func parsePositiveInt64(value string, fallback int64) int64 {
	if value == "" {
		return fallback
	}
	var result int64
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return fallback
		}
		result = result*10 + int64(ch-'0')
	}
	if result <= 0 {
		return fallback
	}
	return result
}
