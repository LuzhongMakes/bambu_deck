package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPAccessLifecycle(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "data"), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := Config{AppRoot: root, DatabasePath: filepath.Join(root, "data", "db.sqlite3")}
	s := New(cfg)
	request := func(method, path, token, body string, want int) map[string]any {
		t.Helper()
		r := httptest.NewRequest(method, "http://127.0.0.1:8020"+path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:41234"
		r.Header.Set("X-Bambu-Deck", "mcp")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		s.mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d", path, w.Code, want)
		}
		var data map[string]any
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
				t.Fatal(err)
			}
			if data["error"] != nil {
				t.Fatal(data["error"])
			}
		}
		return data
	}
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`
	const url = "/api/mcp/settings"
	request("POST", "/mcp", "", list, 404)
	key := request("PUT", url+"?action=enable", "", "", 200)["token"].(string)
	if request("GET", url, "", "", 200)["token"] != nil {
		t.Fatal("credential exposed")
	}
	request("POST", "/mcp", "", list, 401)
	if len(request("POST", "/mcp", key, list, 200)["result"].(map[string]any)["tools"].([]any)) != 3 {
		t.Fatal("tool count")
	}
	for _, tool := range []string{"fleet_summary", "printers_list", "ai_settings_get"} {
		body := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"` + tool + `","arguments":{}}}`
		out := request("POST", "/mcp", key, body, 200)["result"].(map[string]any)
		if out["structuredContent"] == nil {
			t.Fatalf("%s: %v", tool, out)
		}
	}
	next := request("PUT", url+"?action=rotate", "", "", 200)["token"].(string)
	request("POST", "/mcp", key, list, 401)
	request("POST", "/mcp", next, list, 200)
	r := httptest.NewRequest(http.MethodPost, "http://localhost/mcp", nil)
	r.RemoteAddr = "192.0.2.2:5000"
	r.Header.Set("Authorization", "Bearer "+next)
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("remote access allowed")
	}
	request("PUT", url+"?action=disable", "", "", 200)
	request("POST", "/mcp", next, list, 404)
}
