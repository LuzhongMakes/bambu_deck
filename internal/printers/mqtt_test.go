package printers

import (
	"errors"
	"reflect"
	"testing"
)

func TestMQTTSessions(t *testing.T) {
	local := LocalMQTTSession(Printer{Host: " 192.168.1.8\r\n", AccessCode: " secret\r\n"})
	if local.Host != "192.168.1.8" || local.Port != 8883 || local.Username != "bblp" || !local.InsecureTLS {
		t.Fatalf("unexpected local session: %#v", local)
	}
	cloud := CloudMQTTSession("mqtts://cn.example.test:9999", 123, " token\r\n")
	if cloud.Host != "cn.example.test" || cloud.Port != 9999 || cloud.Username != "u_123" || cloud.Password != "token" || cloud.InsecureTLS {
		t.Fatalf("unexpected cloud session: %#v", cloud)
	}
	stored := CloudMQTTSessionWithUsername("mqtts://cn.example.test:8883", " u_987654321 ", 2, "token")
	if stored.Username != "u_987654321" {
		t.Fatalf("stored cloud username was ignored: %#v", stored)
	}
}

func TestMQTTTLSConfigUsesBrokerHostForCloudVerification(t *testing.T) {
	cloud := mqttTLSConfig(CloudMQTTSession("mqtts://cn.mqtt.bambulab.com:8883", 123, "token"))
	if cloud.ServerName != "cn.mqtt.bambulab.com" || cloud.InsecureSkipVerify {
		t.Fatalf("unexpected cloud TLS config: %#v", cloud)
	}

	local := mqttTLSConfig(LocalMQTTSession(Printer{Host: "192.168.1.8", AccessCode: "secret"}))
	if local.ServerName != "192.168.1.8" || !local.InsecureSkipVerify || local.ClientSessionCache == nil {
		t.Fatalf("unexpected local TLS config: %#v", local)
	}
}

func TestMergeStatusPayloadsMergesTopLevelSections(t *testing.T) {
	current := map[string]any{"print": map[string]any{"gcode_state": "RUNNING", "mc_percent": 10}, "info": map[string]any{"module": "P1S"}}
	incoming := map[string]any{"print": map[string]any{"mc_percent": 20, "bed_temper": 60}}
	merged := MergeStatusPayloads(current, incoming)
	want := map[string]any{"gcode_state": "RUNNING", "mc_percent": 20, "bed_temper": 60}
	if !reflect.DeepEqual(merged["print"], want) {
		t.Fatalf("unexpected merged print section: %#v", merged)
	}
}

func TestExtractIPAddressSupportsTextAndBambuInteger(t *testing.T) {
	if got := ExtractIPAddress(map[string]any{"print": map[string]any{"wifi_ip": "192.168.31.63"}}); got != "192.168.31.63" {
		t.Fatalf("unexpected text IP: %q", got)
	}
	if got := ExtractIPAddress(map[string]any{"print": map[string]any{"ip_address": float64(0x3f1fa8c0)}}); got != "192.168.31.63" {
		t.Fatalf("unexpected integer IP: %q", got)
	}
	if got := ExtractIPAddress(map[string]any{"print": map[string]any{"net": map[string]any{"info": []any{map[string]any{"ip": "192.168.31.88"}}}}}); got != "192.168.31.88" {
		t.Fatalf("unexpected nested network IP: %q", got)
	}
}

func TestMQTTConnectionErrorClassifiesAuthenticationSource(t *testing.T) {
	local := mqttConnectionError(MQTTSession{Source: "local"}, errors.New("not Authorized"))
	if local.Error() != "本地 MQTT 认证失败，请检查打印机 Access Code" {
		t.Fatalf("unexpected local auth error: %v", local)
	}
	cloud := mqttConnectionError(MQTTSession{Source: "cloud"}, errors.New("not Authorized"))
	if cloud.Error() != "云 MQTT 认证失败或连接频率受限，请确认当前 Windows 数据目录中的拓竹云登录状态" {
		t.Fatalf("unexpected cloud auth error: %v", cloud)
	}
	other := mqttConnectionError(MQTTSession{Source: "cloud"}, errors.New("network timeout"))
	if other.Error() != "MQTT 连接失败: network timeout" {
		t.Fatalf("unexpected generic error: %v", other)
	}
}

func TestUniqueSerialsNormalizesAndDeduplicates(t *testing.T) {
	got := uniqueSerials([]string{" 01ptest ", "01PTEST", "", "01PSECOND"})
	want := []string{"01PTEST", "01PSECOND"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected serials: %#v", got)
	}
}
