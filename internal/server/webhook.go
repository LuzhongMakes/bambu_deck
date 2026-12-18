package server

import (
	store "bambu-deck-go/internal/storage"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func validHookEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	if ip != nil && (ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast()) {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (ip.IsLoopback() || ip.IsPrivate() || u.Hostname() == "localhost"))
}
func (s *Server) handleWebhook(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(code int, msg string) { s.writeJSON(w, code, map[string]any{"ok": false, "detail": msg}) }
	if !localMCP(r) || r.Header.Get("X-Bambu-Deck") != "webhook" || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host) {
		fail(403, "请在服务电脑上通过 127.0.0.1 配置事件通知")
		return
	}
	c, list, err := s.store.HookStatus()
	if err != nil {
		fail(500, "读取通知配置失败")
		return
	}
	switch r.Method {
	case "GET":
		has := c.Secret != ""
		c.Secret = ""
		host := ""
		if u, err := url.Parse(c.Endpoint); err == nil {
			host = u.Host
		}
		c.Endpoint = ""
		s.writeJSON(w, 200, map[string]any{"ok": true, "config": c, "has_secret": has, "host": host, "history": list})
	case "PUT":
		var input struct {
			store.HookConfig
			ClearSecret   bool `json:"clear_secret"`
			ClearEndpoint bool `json:"clear_endpoint"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12288))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(&struct{}{}) != io.EOF {
			fail(400, "配置格式不正确")
			return
		}
		input.Endpoint = strings.TrimSpace(input.Endpoint)
		if input.ClearEndpoint {
			input.Endpoint = ""
			input.Enabled = false
			input.ClearSecret = true
		} else if input.Endpoint == "" {
			input.Endpoint = c.Endpoint
		}
		if input.ClearSecret {
			input.Secret = ""
		} else if input.Secret == "" {
			input.Secret = c.Secret
		}
		if (input.Endpoint != "" && !validHookEndpoint(input.Endpoint)) || (input.Enabled && input.Endpoint == "") {
			fail(400, "请填写 HTTPS 回调地址；HTTP 仅支持本机或局域网 IP")
			return
		}
		if input.Enabled && !input.Completion && !input.Faults {
			fail(400, "至少订阅一项事件")
			return
		}
		if err = s.store.SaveHook(input.HookConfig); err != nil {
			fail(500, "保存通知设置失败")
			return
		}
		s.writeJSON(w, 200, map[string]any{"ok": true})
	case "POST":
		if c.Endpoint == "" {
			fail(400, "请先保存回调地址")
			return
		}
		id, err := s.store.HookTest()
		if err != nil {
			fail(500, "测试通知排队失败")
			return
		}
		s.writeJSON(w, 202, map[string]any{"ok": true, "id": id})
	default:
		fail(405, "不支持此操作")
	}
}
func sendHook(ctx context.Context, c store.HookConfig, d store.HookDelivery) (string, bool, bool) {
	if !validHookEndpoint(c.Endpoint) {
		return "地址无效", false, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, strings.NewReader(d.Body))
	if err != nil {
		return "地址无效", false, false
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Deck-Event", d.Kind)
	req.Header.Set("X-Deck-ID", d.ID)
	req.Header.Set("X-Deck-Timestamp", ts)
	if c.Secret != "" {
		mac := hmac.New(sha256.New, []byte(c.Secret))
		io.WriteString(mac, ts+"."+d.Body)
		req.Header.Set("X-Deck-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "连接失败或超时", false, true
	}
	res.Body.Close()
	n := res.StatusCode
	return "HTTP " + strconv.Itoa(n), n >= 200 && n < 300, n == 408 || n == 429 || n >= 500
}
func (s *Server) startWebhookWorker() context.CancelFunc {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			for ctx.Err() == nil {
				c, d, err := s.store.NextHook()
				if err != nil {
					if !errors.Is(err, sql.ErrNoRows) {
						log.Print("webhook: 读取待投递事件失败")
					}
					break
				}
				result, ok, retry := sendHook(ctx, c, d)
				if ctx.Err() != nil {
					return
				}
				if s.store.FinishHook(d, result, ok, retry) != nil {
					log.Print("webhook: 保存投递状态失败")
					break
				}
			}
		}
	}()
	return cancel
}
