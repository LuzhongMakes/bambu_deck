package cloudprint

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"bambu-deck-go/internal/threemf"
)

type Config struct {
	AppRoot      string
	DataDir      string
	Bridge       string
	Plugin       string
	StudioConfig string
	CertDir      string
}

type Runtime struct {
	Bridge       string
	Plugin       string
	StudioConfig string
	CertDir      string
}

type Manager struct {
	cfg     Config
	runtime Runtime
	mu      sync.Mutex
	locks   map[string]*sync.Mutex
}

type Request struct {
	Serial               string
	FilePath             string
	Plate                map[string]any
	ProjectName          string
	BedType              string
	UseAMS               bool
	AMSMapping           []int
	AMSOptions           []map[string]any
	BedLeveling          bool
	FlowCalibration      bool
	VibrationCalibration bool
	LayerInspection      bool
	Timelapse            bool
}

type Result struct {
	OK             bool             `json:"ok"`
	TaskID         string           `json:"task_id"`
	PluginResult   int              `json:"plugin_result"`
	BridgeExitCode int              `json:"bridge_exit_code"`
	Events         []map[string]any `json:"events"`
	AMSMapping     []int            `json:"ams_mapping"`
	AMSMapping2    []map[string]int `json:"ams_mapping2"`
	AMSMappingInfo []map[string]any `json:"ams_mapping_info"`
}

func New(cfg Config) *Manager {
	return &Manager{cfg: cfg, runtime: discover(cfg), locks: map[string]*sync.Mutex{}}
}

func (m *Manager) Capability() map[string]any {
	bridgeOK := regularFile(m.runtime.Bridge)
	pluginOK := regularFile(m.runtime.Plugin)
	sessionOK := directory(m.runtime.StudioConfig)
	reason := ""
	if !bridgeOK {
		reason = "云打印 bridge 不可用"
	} else if !pluginOK {
		reason = "Bambu Studio 网络插件不可用"
	} else if !sessionOK {
		reason = "Bambu Studio 配置目录不可用"
	}
	return map[string]any{
		"available": bridgeOK && pluginOK && sessionOK,
		"platform":  runtime.GOOS,
		"reason":    reason,
		"stages": []map[string]any{
			{"key": "bridge", "label": "云打印 bridge", "ok": bridgeOK, "path": m.runtime.Bridge},
			{"key": "plugin", "label": "Bambu Studio 网络插件", "ok": pluginOK, "path": m.runtime.Plugin},
			{"key": "session", "label": "Bambu Studio 配置目录", "ok": sessionOK, "path": m.runtime.StudioConfig},
		},
	}
}

func (m *Manager) Print(ctx context.Context, request Request) (Result, error) {
	if available, _ := m.Capability()["available"].(bool); !available {
		return Result{}, errors.New(stringValue(m.Capability()["reason"]))
	}
	serial := strings.ToUpper(strings.TrimSpace(request.Serial))
	lock := m.printerLock(serial)
	if !lock.TryLock() {
		return Result{}, errors.New("该打印机已有云打印任务正在下发")
	}
	defer lock.Unlock()

	mapping2, mappingInfo, err := BuildAMSContext(request.Plate, request.AMSMapping, request.AMSOptions)
	if err != nil && request.UseAMS {
		return Result{}, err
	}
	if !request.UseAMS {
		request.AMSMapping, mapping2, mappingInfo = []int{}, []map[string]int{}, []map[string]any{}
	}
	staging := filepath.Join(m.cfg.DataDir, "cloud_print_staging")
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return Result{}, err
	}
	token := strconv.FormatInt(time.Now().UnixNano(), 36)
	printPath := filepath.Join(staging, token+".gcode.3mf")
	configPath := filepath.Join(staging, token+".config.3mf")
	if err := copyFile(request.FilePath, printPath); err != nil {
		return Result{}, err
	}
	if err := copyFile(request.FilePath, configPath); err != nil {
		_ = os.Remove(printPath)
		return Result{}, err
	}
	defer os.Remove(printPath)
	defer os.Remove(configPath)

	plateIndex := intValue(request.Plate["index"], 1)
	args := m.baseArgs("print")
	args = append(args,
		"--serial", serial,
		"--file", printPath,
		"--config-file", configPath,
		"--plate", strconv.Itoa(plateIndex),
		"--task-name", request.ProjectName,
		"--project-name", request.ProjectName,
		"--preset-name", fmt.Sprintf("%s_plate_%d", request.ProjectName, plateIndex),
		"--bed-type", firstNonEmpty(request.BedType, stringValue(request.Plate["bed_type"])),
		"--ams-mapping", compactJSON(request.AMSMapping),
		"--ams-mapping2", compactJSON(mapping2),
		"--ams-mapping-info", compactJSON(mappingInfo),
		"--bed-leveling", boolText(request.BedLeveling),
		"--flow-calibration", boolText(request.FlowCalibration),
		"--vibration-calibration", boolText(request.VibrationCalibration),
		"--layer-inspection", boolText(request.LayerInspection),
		"--timelapse", boolText(request.Timelapse),
		"--use-ams", boolText(request.UseAMS),
		"--confirm", "EXECUTE_CLOUD_PRINT",
	)
	command := exec.CommandContext(ctx, m.runtime.Bridge, args...)
	output, runErr := command.CombinedOutput()
	events := parseEvents(string(output))
	pluginResult := eventInt(events, "print_call_finished", "result")
	taskID := eventTaskID(events)
	exitCode := 0
	if runErr != nil {
		if exitErr := new(exec.ExitError); errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}
	if runErr != nil || pluginResult != 0 {
		return Result{}, fmt.Errorf("云打印插件返回 %d (bridge=%d)", pluginResult, exitCode)
	}
	return Result{
		OK: true, TaskID: taskID, PluginResult: pluginResult, BridgeExitCode: exitCode,
		Events: PublicEvents(events), AMSMapping: request.AMSMapping, AMSMapping2: mapping2, AMSMappingInfo: mappingInfo,
	}, nil
}

func BuildAMSContext(plate map[string]any, mapping []int, options []map[string]any) ([]map[string]int, []map[string]any, error) {
	indices := anyList(plate["filament_indices"])
	if len(indices) == 0 {
		return nil, nil, errors.New("切片文件缺少耗材信息")
	}
	if len(mapping) != len(indices) {
		return nil, nil, fmt.Errorf("AMS 通道数量必须与耗材数量一致（需要 %d 个）", len(indices))
	}
	byChannel := map[string]map[string]any{}
	for _, option := range options {
		if !boolValue(option["external"]) {
			byChannel[stringValue(option["raw_id"])] = option
		}
	}
	mapping2 := make([]map[string]int, 0, len(mapping))
	info := make([]map[string]any, 0, len(mapping))
	for index, channel := range mapping {
		if channel < 0 || channel > 15 {
			return nil, nil, errors.New("AMS 全局通道必须在 0-15 之间")
		}
		target := byChannel[strconv.Itoa(channel)]
		if target == nil {
			return nil, nil, fmt.Errorf("AMS 全局通道 %d 当前不可用", channel)
		}
		sourceType := listText(plate["filament_types"], index)
		targetType := strings.ToUpper(strings.TrimSpace(stringValue(target["type"])))
		if sourceType != "" && targetType != "" && strings.ToUpper(sourceType) != targetType {
			return nil, nil, fmt.Errorf("耗材槽 %d 材质不匹配：模型需要 %s，所选通道是 %s", index+1, sourceType, targetType)
		}
		color, err := rgbaColor(target["color_text"])
		if err != nil {
			return nil, nil, err
		}
		mapping2 = append(mapping2, map[string]int{"ams_id": channel / 4, "slot_id": channel % 4})
		info = append(info, map[string]any{
			"ams": channel, "filamentType": firstNonEmpty(targetType, sourceType),
			"filamentId":  listText(plate["filament_preset_ids"], index),
			"sourceColor": listText(plate["filament_colors"], index), "targetColor": color, "nozzleId": 0,
		})
	}
	return mapping2, info, nil
}

func Inspect3MF(path string, displayName string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	inspected, err := threemf.Plates(raw)
	if err != nil {
		return nil, err
	}
	archive, err := zip.OpenReader(path)
	if err != nil {
		return nil, errors.New("文件不是有效的 3MF ZIP 容器")
	}
	defer archive.Close()
	project := archiveJSON(&archive.Reader, "Metadata/project_settings.config")
	indexes := []int{}
	plates := []any{}
	reason := "3MF 不包含已切片 G-code"
	for _, item := range inspected {
		if item["printable"] != true {
			if stringValue(item["reason"]) != "" {
				reason = stringValue(item["reason"])
			}
			continue
		}
		index := item["index"].(int)
		indexes = append(indexes, index)
		meta := archiveJSON(&archive.Reader, fmt.Sprintf("Metadata/plate_%d.json", index))
		ids := anyList(meta["filament_ids"])
		colors := anyList(meta["filament_colors"])
		var types []any
		for pos, rawFil := range anyList(item["filaments"]) {
			fil := rawFil.(map[string]any)
			types = append(types, fil["type"])
			if len(ids) <= pos {
				ids = append(ids, fil["index"])
			}
			if len(colors) <= pos {
				colors = append(colors, fil["color"])
			}
		}
		thumbnail, kind := threemf.PlateImage(raw, stringValue(item["thumbnail"]))
		image := ""
		if len(thumbnail) > 0 && len(thumbnail) <= 8<<20 {
			image = "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(thumbnail)
		}
		plates = append(plates, map[string]any{"index": index, "gcode_file": item["plate_gcode"], "bed_type": item["bed_type"], "printer_model": item["printer_model"], "nozzle_diameter": item["nozzle"].(map[string]any)["diameter"], "filament_indices": ids, "filament_types": types, "filament_colors": colors, "filament_preset_ids": plateValues(ids, anyList(project["filament_ids"]), false), "thumbnail_data_url": image})
	}
	if len(plates) == 0 {
		return nil, errors.New(reason)
	}
	info, _ := os.Stat(path)
	first := plates[0].(map[string]any)
	return map[string]any{
		"name": filepath.Base(displayName), "size": info.Size(), "entries": len(archive.File), "plate_indices": indexes,
		"recommended_plate": indexes[0], "recommended_bed_type": first["bed_type"], "printer_model": first["printer_model"], "plates": plates, "printable": true,
	}, nil
}

func SelectPlate(details map[string]any, wanted int) (map[string]any, error) {
	for _, raw := range anyList(details["plates"]) {
		plate, _ := raw.(map[string]any)
		if intValue(plate["index"], 0) == wanted {
			return plate, nil
		}
	}
	return nil, fmt.Errorf("所选盘号 %d 不存在于该 3MF", wanted)
}

func PublicEvents(events []map[string]any) []map[string]any {
	allowed := map[string]bool{"event": true, "stage": true, "code": true, "message": true, "result": true, "job_info": true, "serial": true, "bytes": true, "count": true, "message_count": true}
	result := make([]map[string]any, 0, len(events))
	for _, event := range events {
		item := map[string]any{}
		for key, value := range event {
			if allowed[key] {
				item[key] = value
			}
		}
		result = append(result, item)
	}
	return result
}

func discover(cfg Config) Runtime {
	executable := "cloud-print-bridge"
	if runtime.GOOS == "windows" {
		executable += ".exe"
	}
	bridge := firstExisting(cfg.Bridge, filepath.Join(cfg.AppRoot, "cloud-print", executable), filepath.Join(cfg.AppRoot, "dist", executable))
	if runtime.GOOS == "windows" {
		appData := firstNonEmpty(os.Getenv("APPDATA"), filepath.Join(os.Getenv("USERPROFILE"), "AppData", "Roaming"))
		programFiles := firstNonEmpty(os.Getenv("ProgramFiles"), `C:\Program Files`)
		studio := firstNonEmpty(cfg.StudioConfig, filepath.Join(appData, "BambuStudio"))
		plugin := firstExisting(cfg.Plugin, filepath.Join(studio, "plugins", "bambu_networking.dll"), filepath.Join(programFiles, "Bambu Studio", "plugins", "bambu_networking.dll"))
		return Runtime{Bridge: bridge, Plugin: plugin, StudioConfig: studio, CertDir: firstNonEmpty(cfg.CertDir, filepath.Join(programFiles, "Bambu Studio", "resources", "cert"))}
	}
	studio := firstNonEmpty(cfg.StudioConfig, filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "BambuStudio"))
	plugin := firstExisting(cfg.Plugin, filepath.Join(studio, "plugins", "libbambu_networking.dylib"))
	return Runtime{Bridge: bridge, Plugin: plugin, StudioConfig: studio, CertDir: firstNonEmpty(cfg.CertDir, "/Applications/BambuStudio.app/Contents/Resources/cert")}
}

func (m *Manager) baseArgs(operation string) []string {
	args := []string{operation, "--plugin", m.runtime.Plugin, "--config-dir", m.runtime.StudioConfig, "--log-dir", filepath.Join(m.cfg.DataDir, "cloud_print_logs"), "--country", "CN", "--wait", "25", "--enc-wait", "45"}
	_ = os.MkdirAll(filepath.Join(m.cfg.DataDir, "cloud_print_logs"), 0o755)
	if directory(m.runtime.CertDir) {
		args = append(args, "--cert-dir", m.runtime.CertDir)
	}
	if deviceID := studioDeviceID(m.runtime.StudioConfig); deviceID != "" {
		args = append(args, "--device-id", deviceID)
	}
	return args
}

func (m *Manager) printerLock(serial string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.locks[serial] == nil {
		m.locks[serial] = &sync.Mutex{}
	}
	return m.locks[serial]
}

func parseEvents(output string) []map[string]any {
	events := []map[string]any{}
	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		var event map[string]any
		if json.Unmarshal(scanner.Bytes(), &event) == nil {
			events = append(events, event)
		}
	}
	return events
}

func eventInt(events []map[string]any, eventName, key string) int {
	for index := len(events) - 1; index >= 0; index-- {
		if stringValue(events[index]["event"]) == eventName {
			return intValue(events[index][key], -1)
		}
	}
	return -1
}

func eventTaskID(events []map[string]any) string {
	for _, event := range events {
		if stringValue(event["event"]) != "print_wait" {
			continue
		}
		var payload map[string]any
		if json.Unmarshal([]byte(stringValue(event["job_info"])), &payload) == nil {
			return stringValue(payload["job_id"])
		}
	}
	return ""
}

func studioDeviceID(configDir string) string {
	data, err := os.ReadFile(filepath.Join(configDir, "BambuStudio.conf"))
	if err != nil {
		return ""
	}
	var payload map[string]any
	if json.Unmarshal(data, &payload) != nil {
		return ""
	}
	app, _ := payload["app"].(map[string]any)
	return stringValue(app["slicer_uuid"])
}

func archiveJSON(archive *zip.Reader, name string) map[string]any {
	for _, file := range archive.File {
		if file.Name != name {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			return map[string]any{}
		}
		defer reader.Close()
		var payload map[string]any
		if json.NewDecoder(reader).Decode(&payload) == nil {
			return payload
		}
	}
	return map[string]any{}
}

func plateValues(indices, values []any, direct bool) []any {
	if direct && len(indices) == len(values) {
		return values
	}
	result := make([]any, 0, len(indices))
	for _, raw := range indices {
		index := intValue(raw, -1)
		if index >= 0 && index < len(values) {
			result = append(result, values[index])
		} else {
			result = append(result, "")
		}
	}
	return result
}

func rgbaColor(value any) (string, error) {
	clean := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(stringValue(value)), "#"))
	if len(clean) == 6 {
		clean += "FF"
	}
	if matched, _ := regexp.MatchString(`^[0-9A-F]{8}$`, clean); !matched {
		return "", errors.New("所选 AMS 通道缺少有效颜色")
	}
	return clean, nil
}

func copyFile(source, target string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o600)
}

func firstExisting(values ...string) string {
	for _, value := range values {
		if regularFile(value) {
			return value
		}
	}
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func regularFile(path string) bool { info, err := os.Stat(path); return err == nil && !info.IsDir() }
func directory(path string) bool   { info, err := os.Stat(path); return err == nil && info.IsDir() }
func compactJSON(value any) string { data, _ := json.Marshal(value); return string(data) }
func boolText(value bool) string {
	if value {
		return "true"
	}
	return "false"
}
func boolValue(value any) bool { result, _ := value.(bool); return result }
func anyList(value any) []any  { result, _ := value.([]any); return result }
func stringValue(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}
func intValue(value any, fallback int) int {
	number, err := strconv.Atoi(strings.TrimSuffix(stringValue(value), ".0"))
	if err != nil {
		return fallback
	}
	return number
}
func listText(value any, index int) string {
	values := anyList(value)
	if index >= 0 && index < len(values) {
		return stringValue(values[index])
	}
	return ""
}
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
