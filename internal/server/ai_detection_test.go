package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	farmstorage "bambu-deck-go/internal/storage"
)

func TestAnalyzeXiaomiFrameRetriesTruncatedJSON(t *testing.T) {
	attempts := 0
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		attempts++
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Fatalf("missing authorization header")
		}
		content := `{"status":"`
		finish := "length"
		if attempts == 2 {
			content = `{"status":"spaghetti","description":"发现乱丝","reason":"无序挤出","confidence":0.93}`
			finish = "stop"
		}
		data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
			"message": map[string]any{"content": content}, "finish_reason": finish,
		}}})
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       ioNopCloser{Reader: strings.NewReader(string(data))},
		}, nil
	})}
	result := analyzeXiaomiFrame(context.Background(), client, "https://api.example.test/chat/completions", "secret", "mimo-v2.5", []byte("jpeg"), 2, time.Millisecond)
	if !result.OK || result.Status != "spaghetti" || result.Attempts != 2 || attempts != 2 {
		t.Fatalf("unexpected result: %#v attempts=%d", result, attempts)
	}
}

func TestSendFeishuTextValidatesAndSendsPayload(t *testing.T) {
	if _, err := validateFeishuWebhook("http://127.0.0.1/hook"); err == nil {
		t.Fatal("unsafe webhook should be rejected")
	}
	var payload map[string]any
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       ioNopCloser{Reader: strings.NewReader(`{"code":0,"msg":"success"}`)},
		}, nil
	})
	client := &http.Client{Transport: transport}
	if err := sendFeishuText(context.Background(), client, "https://open.feishu.cn/open-apis/bot/v2/hook/test", "test message"); err != nil {
		t.Fatal(err)
	}
	content, _ := payload["content"].(map[string]any)
	if content["text"] != "test message" {
		t.Fatalf("unexpected payload: %#v", payload)
	}
}

func TestAIDetectionStorageRoundTrip(t *testing.T) {
	store := farmstorage.Store{DatabasePath: t.TempDir() + "/farm.sqlite3"}
	if err := store.Initialize(); err != nil {
		t.Fatal(err)
	}
	settings, err := store.SaveAIDetectionSettings(farmstorage.AIDetectionSettings{
		Enabled: true, XiaomiAPIKey: "secret", XiaomiModel: "mimo-v2.5",
		FeishuWebhookURL:     "https://open.feishu.cn/open-apis/bot/v2/hook/test",
		CheckIntervalSeconds: 1, ConfidenceThreshold: 2, AlertCooldownSeconds: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if settings.CheckIntervalSeconds != 30 || settings.ConfidenceThreshold != 1 || settings.AlertCooldownSeconds != 300 {
		t.Fatalf("settings were not normalized: %#v", settings)
	}
	for _, value := range []farmstorage.AIDetectionLog{
		{Serial: "01p-test", PrinterName: "测试机", Job: "首件", Status: "normal", Confidence: 0.91, Description: "首层稳定", Reason: "轮廓清晰", Raw: `{"status":"normal"}`, FrameSource: "local", OK: true, Attempts: 1},
		{Serial: "01P-TEST", PrinterName: "测试机", Job: "第二次", Status: "spaghetti", Confidence: 0.98, Description: "出现乱丝", Reason: "悬空挤出", Raw: `{"status":"spaghetti"}`, FrameSource: "cloud", Alerted: true, Attempts: 2},
		{Serial: "other", PrinterName: "其他机", Status: "unknown", Error: "取帧失败", FrameSource: "cloud"},
	} {
		if err := store.SaveAIDetectionLog(value); err != nil {
			t.Fatal(err)
		}
	}
	logs, err := store.ListAIDetectionLogs("01p-test", 10)
	if err != nil || len(logs) != 2 {
		t.Fatalf("unexpected filtered logs: len=%d err=%v", len(logs), err)
	}
	if logs[0].Status != "spaghetti" || !logs[0].Alerted || logs[0].FrameSource != "cloud" {
		t.Fatalf("unexpected latest log: %#v", logs[0])
	}

	srv := New(Config{AppRoot: t.TempDir(), DatabasePath: store.DatabasePath})
	req := httptest.NewRequest(http.MethodGet, "/api/ai-detection/logs?serial=01p-test&limit=1", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logs route returned %d: %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Logs []farmstorage.AIDetectionLog `json:"logs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil || len(payload.Logs) != 2 {
		t.Fatalf("unexpected logs route payload: err=%v payload=%s", err, rec.Body.String())
	}
	settingsReq := httptest.NewRequest(http.MethodGet, "/api/ai-detection/settings", nil)
	settingsRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(settingsRec, settingsReq)
	if settingsRec.Code != http.StatusOK || !strings.Contains(settingsRec.Body.String(), "image_storage_max_bytes") || !strings.Contains(settingsRec.Body.String(), "stored_image_bytes") {
		t.Fatalf("settings image storage fields missing: %s", settingsRec.Body.String())
	}
}

func TestAIDetectionLogImagesAndTaskRetention(t *testing.T) {
	root := t.TempDir()
	store := farmstorage.Store{DatabasePath: filepath.Join(root, "data", "farm.sqlite3")}
	if err := store.Initialize(); err != nil {
		t.Fatal(err)
	}
	imageDir := filepath.Join(root, "data", "ai_detection", "images")
	if err := os.MkdirAll(imageDir, 0o700); err != nil {
		t.Fatal(err)
	}
	image := []byte("not-an-image-for-storage-route")
	nestedImagePath := filepath.Join(imageDir, "01P-IMAGE", "7")
	if err := os.MkdirAll(nestedImagePath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedImagePath, "frame.jpg"), image, 0o600); err != nil {
		t.Fatal(err)
	}
	for index, task := range []string{"task-1", "task-2", "task-3", "task-4"} {
		for sample := 0; sample < 2; sample++ {
			entry := farmstorage.AIDetectionLog{
				Serial: "01P-RETENTION", JobSignature: "01P-RETENTION|task:" + task,
				Status: "normal", FrameImagePath: "frame.bin", FrameImageMIME: "application/octet-stream",
				FrameImageBytes: int64(len(image)), FrameCapturedAt: "2026-10-20T00:00:00Z",
			}
			removed, err := store.SaveAIDetectionLogWithImages(entry, 1<<30)
			if err != nil {
				t.Fatal(err)
			}
			if index == 3 && sample == 0 && len(removed) == 0 {
				t.Fatal("expected the oldest task image to be scheduled for cleanup")
			}
		}
	}
	logs, err := store.ListAIDetectionLogs("01p-retention", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 6 {
		t.Fatalf("expected all records from three distinct task groups, got %d", len(logs))
	}

	server := New(Config{AppRoot: root, DatabasePath: store.DatabasePath})
	req := httptest.NewRequest(http.MethodGet, "/api/ai-detection/logs", nil)
	rec := httptest.NewRecorder()
	server.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logs route returned %d: %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Logs []map[string]any `json:"logs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil || len(payload.Logs) != 6 {
		t.Fatalf("unexpected logs payload: err=%v body=%s", err, rec.Body.String())
	}
	if _, ok := payload.Logs[0]["frame_image_url"]; !ok {
		t.Fatalf("missing frame_image_url: %#v", payload.Logs[0])
	}

	entry := farmstorage.AIDetectionLog{Serial: "01P-IMAGE", JobSignature: "task-image", Status: "normal", FrameImagePath: "ai_detection/images/01P-IMAGE/7/frame.jpg", FrameImageMIME: "application/octet-stream", FrameImageBytes: int64(len(image))}
	if err := store.SaveAIDetectionLog(entry); err != nil {
		t.Fatal(err)
	}
	logs, err = store.ListAIDetectionLogs("01P-IMAGE", 0)
	if err != nil || len(logs) != 1 || !logs[0].FrameImageAvailable {
		t.Fatalf("expected stored frame metadata: err=%v logs=%#v", err, logs)
	}
	imageReq := httptest.NewRequest(http.MethodGet, "/api/ai-detection/logs/"+fmt.Sprint(logs[0].ID)+"/image?role=frame", nil)
	imageRec := httptest.NewRecorder()
	server.mux.ServeHTTP(imageRec, imageReq)
	if imageRec.Code != http.StatusOK || imageRec.Body.String() != string(image) {
		t.Fatalf("unexpected image response: status=%d body=%q", imageRec.Code, imageRec.Body.String())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

type ioNopCloser struct{ Reader *strings.Reader }

func (c ioNopCloser) Read(p []byte) (int, error) { return c.Reader.Read(p) }
func (c ioNopCloser) Close() error               { return nil }

func TestVisionProviderIsolation(t *testing.T) {
	settings := farmstorage.AIDetectionSettings{VisionProvider: "qwen", XiaomiAPIKey: "unrelated", QwenModel: "qwen3-vl-flash"}
	if visionFor(settings).key != "" {
		t.Fatal("provider fallback leaked a credential")
	}
	settings.QwenAPIKey = "example-key"
	target := visionFor(settings)
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "dashscope.aliyuncs.com" || req.Header.Get("Authorization") != "Bearer example-key" {
			t.Fatal("unexpected endpoint or key")
		}
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["model"] != "qwen3-vl-flash" || payload["enable_thinking"] != false {
			t.Fatal("wrong vision payload")
		}
		return &http.Response{StatusCode: 401, Body: ioNopCloser{Reader: strings.NewReader("sensitive response")}}, nil
	})}
	result := analyzeXiaomiFrameWithReference(context.Background(), client, target.endpoint, target.key, target.model, []byte("frame"), nil, 0, 0)
	if result.Provider != "qwen" || result.OK || strings.Contains(result.Message, "sensitive response") {
		t.Fatal("wrong provider or response leaked")
	}
}
