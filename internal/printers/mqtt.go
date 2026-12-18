package printers

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type MQTTSession struct {
	Host        string
	Port        int
	Username    string
	Password    string
	Source      string
	InsecureTLS bool
}

type Commander interface {
	FetchStatus(ctx context.Context, session MQTTSession, serial string) Result
	PublishFast(ctx context.Context, session MQTTSession, serial string, payload map[string]any) Result
	Publish(ctx context.Context, session MQTTSession, serial string, payload map[string]any) Result
}

type BatchStatusCommander interface {
	FetchStatuses(ctx context.Context, session MQTTSession, serials []string) map[string]Result
}

type MQTTCommander struct {
	StatusTimeout  time.Duration
	CommandTimeout time.Duration
}

func NewMQTTCommander() *MQTTCommander {
	return &MQTTCommander{StatusTimeout: 15 * time.Second, CommandTimeout: 8 * time.Second}
}

func LocalMQTTSession(printer Printer) MQTTSession {
	return MQTTSession{Host: strings.TrimSpace(printer.Host), Port: 8883, Username: "bblp", Password: strings.TrimSpace(printer.AccessCode), Source: "local", InsecureTLS: true}
}

func CloudMQTTSession(mqttURL string, uid int64, accessToken string) MQTTSession {
	return CloudMQTTSessionWithUsername(mqttURL, fmt.Sprintf("u_%d", uid), uid, accessToken)
}

func CloudMQTTSessionWithUsername(mqttURL string, username string, uid int64, accessToken string) MQTTSession {
	host := "cn.mqtt.bambulab.com"
	port := 8883
	if parsed, err := url.Parse(strings.TrimSpace(mqttURL)); err == nil {
		if parsed.Hostname() != "" {
			host = parsed.Hostname()
		}
		if parsed.Port() != "" {
			if parsedPort, parseErr := strconv.Atoi(parsed.Port()); parseErr == nil && parsedPort > 0 {
				port = parsedPort
			}
		}
	}
	username = strings.TrimSpace(username)
	if username == "" {
		username = fmt.Sprintf("u_%d", uid)
	}
	return MQTTSession{Host: host, Port: port, Username: username, Password: strings.TrimSpace(accessToken), Source: "cloud"}
}

type statusReport struct {
	serial  string
	payload map[string]any
}

func (c *MQTTCommander) FetchStatuses(ctx context.Context, session MQTTSession, serials []string) map[string]Result {
	cleanSerials := uniqueSerials(serials)
	results := make(map[string]Result, len(cleanSerials))
	for _, serial := range cleanSerials {
		results[serial] = Result{Serial: serial, Source: session.Source}
	}
	if len(cleanSerials) == 0 {
		return results
	}

	timeout := durationOr(c.StatusTimeout, 15*time.Second)
	client, err := connectMQTT(ctx, session, "batch-status", timeout)
	if err != nil {
		for _, serial := range cleanSerials {
			result := results[serial]
			result.Error = err.Error()
			results[serial] = result
		}
		return results
	}
	defer client.Disconnect(250)

	reports := make(chan statusReport, len(cleanSerials)*8)
	for _, serial := range cleanSerials {
		serial := serial
		token := client.Subscribe("device/"+serial+"/report", 0, func(_ mqtt.Client, message mqtt.Message) {
			var payload map[string]any
			if json.Unmarshal(message.Payload(), &payload) == nil {
				select {
				case reports <- statusReport{serial: serial, payload: payload}:
				default:
				}
			}
		})
		if !token.WaitTimeout(timeout) || token.Error() != nil {
			errorText := mqttTokenError("订阅", token, timeout)
			for _, pendingSerial := range cleanSerials {
				result := results[pendingSerial]
				result.Error = errorText
				results[pendingSerial] = result
			}
			return results
		}
	}

	for _, serial := range cleanSerials {
		for _, payload := range warmupPayloads()[:2] {
			if err := publishJSON(client, "device/"+serial+"/request", payload, minDuration(time.Second, timeout)); err != nil {
				result := results[serial]
				result.Error = err.Error()
				results[serial] = result
				break
			}
		}
	}

	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	pending := make(map[string]struct{}, len(cleanSerials))
	for _, serial := range cleanSerials {
		if results[serial].Error == "" {
			pending[serial] = struct{}{}
		}
	}
	for len(pending) > 0 {
		select {
		case <-waitCtx.Done():
			for serial := range pending {
				result := results[serial]
				if len(result.Payload) > 0 {
					result.OK = true
					result.Host = ExtractIPAddress(result.Payload)
				} else {
					result.Error = "等待打印机状态超时"
				}
				results[serial] = result
			}
			return results
		case report := <-reports:
			if _, exists := pending[report.serial]; !exists {
				continue
			}
			result := results[report.serial]
			result.Payload = MergeStatusPayloads(result.Payload, report.payload)
			if _, ok := report.payload["print"].(map[string]any); ok {
				result.OK = true
				result.Host = ExtractIPAddress(result.Payload)
				results[report.serial] = result
				delete(pending, report.serial)
			} else {
				results[report.serial] = result
			}
		}
	}
	return results
}

func uniqueSerials(serials []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(serials))
	for _, serial := range serials {
		clean := strings.ToUpper(strings.TrimSpace(serial))
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true
		result = append(result, clean)
	}
	return result
}

func (c *MQTTCommander) FetchStatus(ctx context.Context, session MQTTSession, serial string) Result {
	result := Result{Serial: serial, Source: session.Source}
	timeout := durationOr(c.StatusTimeout, 15*time.Second)
	client, err := connectMQTT(ctx, session, "status", timeout)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer client.Disconnect(250)
	reports := make(chan map[string]any, 64)
	topic := "device/" + serial + "/report"
	token := client.Subscribe(topic, 0, func(_ mqtt.Client, message mqtt.Message) {
		var payload map[string]any
		if json.Unmarshal(message.Payload(), &payload) == nil {
			select {
			case reports <- payload:
			default:
			}
		}
	})
	if !token.WaitTimeout(timeout) || token.Error() != nil {
		result.Error = mqttTokenError("订阅", token, timeout)
		return result
	}
	requestTopic := "device/" + serial + "/request"
	for _, payload := range warmupPayloads()[:2] {
		if err := publishJSON(client, requestTopic, payload, minDuration(time.Second, timeout)); err != nil {
			result.Error = err.Error()
			return result
		}
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var merged map[string]any
	for {
		select {
		case <-waitCtx.Done():
			if len(merged) > 0 {
				result.OK = true
				result.Payload = merged
				result.Host = ExtractIPAddress(merged)
				return result
			}
			result.Error = "等待打印机状态超时"
			return result
		case payload := <-reports:
			merged = MergeStatusPayloads(merged, payload)
			if _, ok := payload["print"].(map[string]any); ok {
				result.OK = true
				result.Payload = merged
				result.Host = ExtractIPAddress(merged)
				return result
			}
		}
	}
}

func (c *MQTTCommander) PublishFast(ctx context.Context, session MQTTSession, serial string, payload map[string]any) Result {
	result := Result{Serial: serial, Source: session.Source, Payload: payload, Host: session.Host}
	timeout := durationOr(c.CommandTimeout, 8*time.Second)
	client, err := connectMQTT(ctx, session, "fast-command", minDuration(3*time.Second, timeout))
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer client.Disconnect(250)
	if err := publishJSON(client, "device/"+serial+"/request", payload, minDuration(2*time.Second, timeout)); err != nil {
		result.Error = err.Error()
		return result
	}
	result.OK = true
	return result
}

func (c *MQTTCommander) Publish(ctx context.Context, session MQTTSession, serial string, payload map[string]any) Result {
	result := Result{Serial: serial, Source: session.Source, Payload: payload, Host: session.Host}
	timeout := durationOr(c.CommandTimeout, 8*time.Second)
	client, err := connectMQTT(ctx, session, "command", timeout)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer client.Disconnect(250)
	reports := make(chan map[string]any, 32)
	reportTopic := "device/" + serial + "/report"
	token := client.Subscribe(reportTopic, 0, func(_ mqtt.Client, message mqtt.Message) {
		var report map[string]any
		if json.Unmarshal(message.Payload(), &report) == nil {
			select {
			case reports <- report:
			default:
			}
		}
	})
	if !token.WaitTimeout(timeout) || token.Error() != nil {
		result.Error = mqttTokenError("订阅", token, timeout)
		return result
	}
	requestTopic := "device/" + serial + "/request"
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
	reportCtx, cancel := context.WithTimeout(ctx, minDuration(3*time.Second, timeout))
	defer cancel()
	result.Report = waitForCommandReport(reportCtx, reports, payload)
	if errorText := commandReportError(result.Report); errorText != "" {
		result.Error = errorText
		return result
	}
	result.OK = true
	return result
}

func connectMQTT(ctx context.Context, session MQTTSession, prefix string, timeout time.Duration) (mqtt.Client, error) {
	if strings.TrimSpace(session.Host) == "" {
		return nil, fmt.Errorf("缺少 MQTT 主机")
	}
	if strings.TrimSpace(session.Username) == "" || strings.TrimSpace(session.Password) == "" {
		return nil, fmt.Errorf("缺少 MQTT 凭据")
	}
	port := session.Port
	if port <= 0 {
		port = 8883
	}
	tlsConfig := mqttTLSConfig(session)
	options := mqtt.NewClientOptions().
		AddBroker("tls://" + net.JoinHostPort(session.Host, strconv.Itoa(port))).
		SetClientID("bambu-deck-go-" + prefix + "-" + randomID()).
		SetUsername(session.Username).SetPassword(session.Password).
		SetCleanSession(true).SetAutoReconnect(false).SetConnectRetry(false).
		SetKeepAlive(30 * time.Second).SetPingTimeout(5 * time.Second).SetWriteTimeout(timeout).
		SetOrderMatters(false).SetTLSConfig(tlsConfig)
	client := mqtt.NewClient(options)
	token := client.Connect()
	if !token.WaitTimeout(timeout) {
		return nil, fmt.Errorf("等待 MQTT 连接超时")
	}
	if err := token.Error(); err != nil {
		return nil, mqttConnectionError(session, err)
	}
	if err := ctx.Err(); err != nil {
		client.Disconnect(0)
		return nil, err
	}
	return client, nil
}

func mqttConnectionError(session MQTTSession, err error) error {
	message := strings.ToLower(strings.TrimSpace(err.Error()))
	if strings.Contains(message, "not authorized") || strings.Contains(message, "not authorised") || strings.Contains(message, "bad user name or password") {
		if session.Source == "local" {
			return fmt.Errorf("本地 MQTT 认证失败，请检查打印机 Access Code")
		}
		if session.Source == "cloud" {
			return fmt.Errorf("云 MQTT 认证失败或连接频率受限，请确认当前 Windows 数据目录中的拓竹云登录状态")
		}
	}
	return fmt.Errorf("MQTT 连接失败: %w", err)
}

func mqttTLSConfig(session MQTTSession) *tls.Config {
	config := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		ServerName:         strings.TrimSpace(session.Host),
		InsecureSkipVerify: session.InsecureTLS,
	}
	if session.InsecureTLS {
		config.ClientSessionCache = tls.NewLRUClientSessionCache(8)
	}
	return config
}

func MergeStatusPayloads(current map[string]any, incoming map[string]any) map[string]any {
	merged := map[string]any{}
	for key, value := range current {
		merged[key] = value
	}
	for key, value := range incoming {
		if section, ok := value.(map[string]any); ok {
			if existing, exists := merged[key].(map[string]any); exists {
				copySection := map[string]any{}
				for childKey, childValue := range existing {
					copySection[childKey] = childValue
				}
				for childKey, childValue := range section {
					copySection[childKey] = childValue
				}
				merged[key] = copySection
				continue
			}
		}
		merged[key] = value
	}
	return merged
}

func ExtractIPAddress(payload map[string]any) string {
	candidates := []any{}
	printData := objectValue(payload["print"])
	infoData := objectValue(payload["info"])
	for _, key := range []string{"ip_address", "ipaddr", "wifi_ip", "wlan_ip", "lan_ip"} {
		candidates = append(candidates, printData[key])
	}
	network := objectValue(printData["net"])
	candidates = append(candidates, network["ip"], network["ip_address"])
	if networkInfo, ok := network["info"].([]any); ok {
		for _, item := range networkInfo {
			info := objectValue(item)
			candidates = append(candidates, info["ip"], info["ip_address"])
		}
	}
	for _, key := range []string{"ip_address", "ipaddr", "wifi_ip", "wlan_ip"} {
		candidates = append(candidates, infoData[key])
	}
	for _, candidate := range candidates {
		if number, ok := int64Value(candidate); ok && number > 0 {
			value := fmt.Sprintf("%d.%d.%d.%d", number&255, (number>>8)&255, (number>>16)&255, (number>>24)&255)
			if net.ParseIP(value) != nil && value != "0.0.0.0" {
				return value
			}
		}
		value := strings.TrimSpace(fmt.Sprint(candidate))
		if parsed := net.ParseIP(value); parsed != nil && parsed.To4() != nil && value != "0.0.0.0" {
			return value
		}
	}
	return ""
}

func durationOr(value time.Duration, fallback time.Duration) time.Duration {
	if value <= 0 {
		return fallback
	}
	return value
}

func mqttTokenError(action string, token mqtt.Token, _ time.Duration) string {
	if token.Error() != nil {
		return fmt.Sprintf("MQTT %s失败: %v", action, token.Error())
	}
	return fmt.Sprintf("等待 MQTT %s超时", action)
}
