package printers

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/jlaffaye/ftp"
)

type Printer struct {
	Serial            string
	Name              string
	Model             string
	Host              string
	AccessCode        string
	Online            bool
	LocalMQTTEnabled  bool
	NozzleDiameter    any
	NozzleType        string
	BedType           string
	PrintStatus       string
	LastStatusPayload map[string]any
}

type ProjectOptions struct {
	PlateGCode    string
	BedType       string
	BedLeveling   bool
	FlowCali      bool
	VibrationCali bool
	Timelapse     bool
	UseAMS        bool
	AMSMapping    []int
}

type Result struct {
	OK      bool           `json:"ok"`
	Serial  string         `json:"serial"`
	Source  string         `json:"source"`
	Payload map[string]any `json:"payload,omitempty"`
	Report  map[string]any `json:"report,omitempty"`
	Host    string         `json:"host,omitempty"`
	Error   string         `json:"error,omitempty"`
}

func (r Result) Rejected() bool {
	printReport := objectValue(r.Report["print"])
	code, ok := int64Value(printReport["err_code"])
	return ok && code != 0
}

type Transport interface {
	UploadProject(ctx context.Context, printer Printer, sourceName string, data []byte) (string, error)
	PublishProject(ctx context.Context, printer Printer, payload map[string]any) Result
}

type LocalTransport struct {
	FTPTimeout  time.Duration
	MQTTTimeout time.Duration
}

func NewLocalTransport() *LocalTransport {
	return &LocalTransport{FTPTimeout: 180 * time.Second, MQTTTimeout: 8 * time.Second}
}

func (t *LocalTransport) UploadProject(ctx context.Context, printer Printer, sourceName string, data []byte) (string, error) {
	if strings.TrimSpace(printer.Host) == "" {
		return "", fmt.Errorf("缺少打印机 IP")
	}
	if strings.TrimSpace(printer.AccessCode) == "" {
		return "", fmt.Errorf("缺少 Access Code")
	}
	targetName := ASCIIRootFilename(printer.Serial, sourceName, data)
	timeout := t.FTPTimeout
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	connectCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		connectCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	tlsConfig := localTLSConfig()
	connection, err := ftp.Dial(
		net.JoinHostPort(printer.Host, "990"),
		ftp.DialWithContext(connectCtx),
		ftp.DialWithTimeout(timeout),
		ftp.DialWithTLS(tlsConfig),
	)
	if err != nil {
		return "", fmt.Errorf("FTPS 连接失败: %w", err)
	}
	defer connection.Quit()
	if err := connection.Login("bblp", printer.AccessCode); err != nil {
		return "", fmt.Errorf("FTPS 登录失败: %w", err)
	}
	if size, err := connection.FileSize(targetName); err == nil && size == int64(len(data)) {
		return targetName, nil
	}
	if err := connection.Stor(targetName, bytes.NewReader(data)); err != nil {
		return "", fmt.Errorf("FTPS 上传失败: %w", err)
	}
	return targetName, nil
}

func (t *LocalTransport) PublishProject(ctx context.Context, printer Printer, payload map[string]any) Result {
	result := Result{Serial: printer.Serial, Source: "local", Payload: payload, Host: printer.Host}
	if strings.TrimSpace(printer.Host) == "" {
		result.Error = "缺少打印机 IP"
		return result
	}
	if strings.TrimSpace(printer.AccessCode) == "" {
		result.Error = "缺少 Access Code"
		return result
	}
	timeout := t.MQTTTimeout
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	clientID := "bambu-deck-go-command-" + randomID()
	options := mqtt.NewClientOptions().
		AddBroker("tls://" + net.JoinHostPort(printer.Host, "8883")).
		SetClientID(clientID).
		SetUsername("bblp").
		SetPassword(printer.AccessCode).
		SetCleanSession(true).
		SetAutoReconnect(false).
		SetConnectRetry(false).
		SetKeepAlive(30 * time.Second).
		SetPingTimeout(5 * time.Second).
		SetWriteTimeout(timeout).
		SetOrderMatters(false).
		SetTLSConfig(localTLSConfig())
	client := mqtt.NewClient(options)
	connectToken := client.Connect()
	if !connectToken.WaitTimeout(timeout) {
		result.Error = "等待 MQTT 连接超时"
		return result
	}
	if err := connectToken.Error(); err != nil {
		result.Error = "MQTT 连接失败: " + err.Error()
		return result
	}
	defer client.Disconnect(250)
	reports := make(chan map[string]any, 32)
	reportTopic := "device/" + printer.Serial + "/report"
	requestTopic := "device/" + printer.Serial + "/request"
	subscribeToken := client.Subscribe(reportTopic, 0, func(_ mqtt.Client, message mqtt.Message) {
		var report map[string]any
		if json.Unmarshal(message.Payload(), &report) == nil {
			select {
			case reports <- report:
			default:
			}
		}
	})
	if !subscribeToken.WaitTimeout(timeout) || subscribeToken.Error() != nil {
		if subscribeToken.Error() != nil {
			result.Error = "MQTT 订阅失败: " + subscribeToken.Error().Error()
		} else {
			result.Error = "等待 MQTT 订阅超时"
		}
		return result
	}
	for _, warmup := range warmupPayloads() {
		if err := publishJSON(client, requestTopic, warmup, minDuration(time.Second, timeout)); err != nil {
			result.Error = err.Error()
			return result
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := publishJSON(client, requestTopic, payload, timeout); err != nil {
		result.Error = err.Error()
		return result
	}
	reportTimeout := minDuration(3*time.Second, timeout)
	reportCtx, cancel := context.WithTimeout(ctx, reportTimeout)
	defer cancel()
	result.Report = waitForCommandReport(reportCtx, reports, payload)
	if errorText := commandReportError(result.Report); errorText != "" {
		result.Error = errorText
		return result
	}
	result.OK = true
	return result
}

func ASCIIRootFilename(serial string, sourceName string, data []byte) string {
	dataHash := sha1.Sum(data)
	seed := strings.TrimSpace(serial) + "\x00" + sourceName + "\x00" + hex.EncodeToString(dataHash[:])
	digest := sha1.Sum([]byte(seed))
	return "bambu_deck_" + hex.EncodeToString(digest[:])[:12] + ".3mf"
}

func ProjectPayload(filename string, options ProjectOptions) map[string]any {
	cleanFilename := filepath.Base(strings.TrimSpace(strings.ReplaceAll(filename, "\\", "/")))
	if cleanFilename == "." || cleanFilename == "" {
		cleanFilename = "bambu_deck.3mf"
	}
	plateGCode := strings.TrimSpace(strings.TrimLeft(options.PlateGCode, "/"))
	if plateGCode == "" {
		plateGCode = "Metadata/plate_1.gcode"
	}
	printPayload := map[string]any{
		"sequence_id":    "10000000",
		"command":        "project_file",
		"param":          plateGCode,
		"file":           cleanFilename,
		"url":            "ftp:///" + url.PathEscape(cleanFilename),
		"bed_type":       ProjectBedType(options.BedType),
		"bed_leveling":   options.BedLeveling,
		"flow_cali":      options.FlowCali,
		"vibration_cali": options.VibrationCali,
		"timelapse":      options.Timelapse,
		"layer_inspect":  false,
		"use_ams":        options.UseAMS,
		"skip_objects":   nil,
	}
	if options.UseAMS {
		mapping := options.AMSMapping
		if len(mapping) == 0 {
			mapping = []int{0}
		}
		printPayload["ams_mapping"] = mapping
	}
	return map[string]any{"print": printPayload}
}

func ProjectBedType(value string) string {
	key := strings.NewReplacer("-", "_", " ", "_").Replace(strings.ToLower(strings.TrimSpace(value)))
	aliases := map[string]string{
		"textured_plate": "textured_plate", "textured_pei_plate": "textured_plate", "textured_pei": "textured_plate",
		"纹理_pei_板": "textured_plate", "纹理pei板": "textured_plate",
		"supertack_plate": "supertack_plate", "super_tack_plate": "supertack_plate", "冷打板": "supertack_plate",
		"cool_plate": "cool_plate", "cold_plate": "cool_plate", "冷板": "cool_plate",
		"eng_plate": "eng_plate", "engineering_plate": "eng_plate", "工程板": "eng_plate",
		"hot_plate": "hot_plate", "高温板": "hot_plate",
		"smooth_pei_plate": "smooth_pei_plate", "光面_pei_板": "smooth_pei_plate", "光面pei板": "smooth_pei_plate",
	}
	if result := aliases[key]; result != "" {
		return result
	}
	if strings.HasSuffix(key, "_plate") {
		return key
	}
	return "textured_plate"
}

func localTLSConfig() *tls.Config {
	return &tls.Config{
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS12,
		ClientSessionCache: tls.NewLRUClientSessionCache(8),
	}
}

func warmupPayloads() []map[string]any {
	return []map[string]any{
		{"info": map[string]any{"sequence_id": "0", "command": "get_version"}},
		{"pushing": map[string]any{"sequence_id": "0", "command": "pushall", "version": 1, "push_target": 1}},
		{"pushing": map[string]any{"sequence_id": "0", "command": "start"}},
	}
}

func publishJSON(client mqtt.Client, topic string, payload map[string]any, timeout time.Duration) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	token := client.Publish(topic, 0, false, data)
	if !token.WaitTimeout(timeout) {
		return fmt.Errorf("等待 MQTT 发布超时")
	}
	if err := token.Error(); err != nil {
		return fmt.Errorf("MQTT 发布失败: %w", err)
	}
	return nil
}

func waitForCommandReport(ctx context.Context, reports <-chan map[string]any, payload map[string]any) map[string]any {
	commandPrint := objectValue(payload["print"])
	command := stringValue(commandPrint["command"])
	sequenceID := stringValue(commandPrint["sequence_id"])
	var latest map[string]any
	for {
		select {
		case <-ctx.Done():
			return latest
		case report := <-reports:
			latest = report
			printReport := objectValue(report["print"])
			if sequenceID != "" && stringValue(printReport["sequence_id"]) == sequenceID {
				return report
			}
			if command != "" && stringValue(printReport["command"]) == command {
				return report
			}
			state := strings.ToLower(stringValue(printReport["gcode_state"]))
			if command == "project_file" && (state == "prepare" || state == "running" || state == "run" || state == "printing") {
				return report
			}
		}
	}
}

func commandReportError(report map[string]any) string {
	printReport := objectValue(report["print"])
	code, ok := int64Value(printReport["err_code"])
	if !ok || code == 0 {
		return ""
	}
	return fmt.Sprintf("Printer rejected command: err_code=%d hex=0x%08x", code, code)
}

func randomID() string {
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err == nil {
		return hex.EncodeToString(buffer)
	}
	return strconv.FormatInt(time.Now().UnixNano(), 10)
}

func objectValue(value any) map[string]any {
	result, _ := value.(map[string]any)
	if result == nil {
		return map[string]any{}
	}
	return result
}

func stringValue(value any) string {
	if result, ok := value.(string); ok {
		return strings.TrimSpace(result)
	}
	return ""
}

func int64Value(value any) (int64, bool) {
	switch item := value.(type) {
	case int:
		return int64(item), true
	case int64:
		return item, true
	case float64:
		return int64(item), true
	case json.Number:
		result, err := item.Int64()
		return result, err == nil
	case string:
		result, err := strconv.ParseInt(strings.TrimSpace(item), 10, 64)
		return result, err == nil
	default:
		return 0, false
	}
}

func minDuration(left time.Duration, right time.Duration) time.Duration {
	if left < right {
		return left
	}
	return right
}
