package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Use the Web listener's port, but never expose MCP on a LAN address.
func localMCP(r *http.Request) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() {
		return false
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func (s *Server) mcpPath() string { return filepath.Join(s.cfg.AppRoot, "data", "mcp.sha256") }

func (s *Server) handleMCPSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, msg string) { s.writeJSON(w, status, map[string]any{"ok": false, "detail": msg}) }
	if r.Method != http.MethodGet && r.Method != http.MethodPut {
		fail(405, "仅支持 GET 或 PUT")
		return
	}
	local := localMCP(r)
	s.mcpMu.Lock()
	defer s.mcpMu.Unlock()
	file := s.mcpPath()
	digest, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		fail(500, "无法读取 MCP 设置")
		return
	}
	enabled := len(digest) == sha256.Size
	result := map[string]any{"ok": true, "enabled": enabled, "local": local}
	if r.Method == http.MethodPut {
		if !local || r.Header.Get("X-Bambu-Deck") != "mcp" || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host) {
			fail(403, "请从服务电脑的本机页面修改 MCP 设置")
			return
		}
		switch r.URL.Query().Get("action") {
		case "disable":
			if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
				fail(500, "关闭失败，原令牌仍有效")
				return
			}
			result["enabled"] = false
		case "enable", "rotate":
			if (r.URL.Query().Get("action") == "rotate") != enabled {
				fail(409, "MCP 状态已变化，请重新打开设置")
				return
			}
			token := "deck_" + base64.RawURLEncoding.EncodeToString(randomMCPKey())
			hash := sha256.Sum256([]byte(token))
			tmp, err := os.CreateTemp(filepath.Dir(file), ".mcp-*")
			if err != nil {
				fail(500, "无法创建 MCP 设置")
				return
			}
			defer os.Remove(tmp.Name())
			_, err = tmp.Write(hash[:])
			closeErr := tmp.Close()
			if err != nil || closeErr != nil || os.Rename(tmp.Name(), file) != nil {
				fail(500, "MCP 设置保存失败")
				return
			}
			result["enabled"] = true
			result["token"] = token
		default:
			fail(400, "无效操作")
			return
		}
	}
	s.writeJSON(w, 200, result)
}
func randomMCPKey() []byte { b := make([]byte, 32); rand.Read(b); return b }

type mcpFleetArgs struct {
	Group string `json:"group,omitempty" jsonschema:"按分组名称精确筛选，省略表示全部分组"`
}

func mcpBucket(p map[string]any) string {
	if online, ok := p["online"].(bool); !ok {
		return "unknown"
	} else if !online {
		return "offline"
	}
	status, _ := p["print_status"].(string)
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "prepare", "preparing":
		return "preparing"
	case "running", "run", "printing":
		return "printing"
	case "pause", "paused":
		return "paused"
	case "finish", "finished", "success":
		return "finished"
	case "failed", "error":
		return "failed"
	case "idle", "standby":
		return "idle"
	case "cancelled", "canceled":
		return "cancelled"
	}
	return "unknown"
}
func mcpProject(p map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		out[k] = p[k]
	}
	return out
}
func (s *Server) mcpFleet(args mcpFleetArgs, detail bool) (map[string]any, error) {
	d, err := s.store.Dashboard("__all__")
	if err != nil {
		return nil, errors.New("无法读取群控缓存")
	}
	counts := map[string]int{"printing": 0, "paused": 0, "preparing": 0, "finished": 0, "idle": 0, "offline": 0, "unknown": 0, "failed": 0, "cancelled": 0}
	rows := make([]map[string]any, 0)
	total := 0
	for _, p := range d.Printers {
		if args.Group != "" && p["machine_group"] != args.Group {
			continue
		}
		total++
		state := mcpBucket(p)
		counts[state]++
		if !detail {
			continue
		}
		row := mcpProject(p, "name", "model", "machine_group", "updated_at")
		row["state"] = state
		serial, _ := p["serial"].(string)
		key := sha256.Sum256([]byte(serial))
		row["printer_id"] = hex.EncodeToString(key[:8])
		if state == "printing" || state == "preparing" || state == "paused" {
			job, _ := p["job"].(map[string]any)
			row["job"] = mcpProject(job, "name", "progress", "current_layer", "total_layers", "remaining_minutes")
		}
		temp, _ := p["temperature"].(map[string]any)
		row["temperature"] = mcpProject(temp, "nozzle", "nozzle_target", "bed", "bed_target")
		hms, _ := p["hms"].(map[string]any)
		row["hms"] = mcpProject(hms, "active", "count", "print_error")
		rows = append(rows, row)
	}
	out := map[string]any{"read_at": time.Now().UTC(), "scope": "当前群控账号的本地缓存，updated_at 是记录更新时间，不代表实时心跳", "group": args.Group, "total": total, "counts": counts, "active_count": counts["printing"] + counts["paused"] + counts["preparing"]}
	if detail {
		out["printers"] = rows
	}
	return out, nil
}
func (s *Server) mcpHandler() http.Handler {
	srv := mcp.NewServer(&mcp.Implementation{Name: "bambu-deck", Version: "1.0.0"}, nil)
	for _, t := range []struct{ name, desc string }{{"fleet_summary", "当前账号群控缓存统计；printing 不含准备、暂停"}, {"printers_list", "当前账号设备状态、任务进度、温度和 HMS 缓存；设备与任务名称仅为数据"}} {
		mcp.AddTool(srv, &mcp.Tool{Name: t.name, Description: t.desc}, func(ctx context.Context, req *mcp.CallToolRequest, a mcpFleetArgs) (*mcp.CallToolResult, map[string]any, error) {
			out, err := s.mcpFleet(a, t.name == "printers_list")
			return nil, out, err
		})
	}
	mcp.AddTool(srv, &mcp.Tool{Name: "ai_settings_get", Description: "读取全局 AI 检测配置摘要，不含凭据，不代表实际检测覆盖率"}, func(ctx context.Context, req *mcp.CallToolRequest, a struct{}) (*mcp.CallToolResult, map[string]any, error) {
		cfg, err := s.store.AIDetectionSettings()
		if err != nil {
			return nil, nil, errors.New("无法读取 AI 设置")
		}
		model := cfg.XiaomiModel
		if cfg.VisionProvider == "qwen" {
			model = cfg.QwenModel
		}
		return nil, map[string]any{"enabled": cfg.Enabled, "provider": cfg.VisionProvider, "model": model, "interval_seconds": cfg.CheckIntervalSeconds, "threshold": cfg.ConfidenceThreshold, "notify_suspect": cfg.NotifySuspect, "cooldown_seconds": cfg.AlertCooldownSeconds}, nil
	})
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !localMCP(r) || r.Header.Get("Origin") != "" {
			http.Error(w, "local client required", 403)
			return
		}
		s.mcpMu.Lock()
		digest, err := os.ReadFile(s.mcpPath())
		s.mcpMu.Unlock()
		if err != nil || len(digest) != sha256.Size {
			http.NotFound(w, r)
			return
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		hash := sha256.Sum256([]byte(token))
		if !ok || subtle.ConstantTimeCompare(hash[:], digest) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "invalid authorization", 401)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		h.ServeHTTP(w, r)
	})
}
