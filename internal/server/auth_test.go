package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func authTestConfig(t *testing.T) Config {
	t.Helper()
	return Config{
		Host:                "127.0.0.1",
		Port:                "0",
		AppRoot:             t.TempDir(),
		AuthEnabled:         true,
		AuthUsername:        "admin",
		AuthPasswordHash:    "pbkdf2_sha256$310000$YmFtYnUtZmFybS1kZWZhdWx0LWFkbWluLXYx$huMtvx6VQN4xX9MQqWQaLiV9H40lNRRkXCvddUe47uI",
		AuthTokenTTLSeconds: 86400,
		AuthCookieName:      "bambu_deck_auth",
	}
}

func TestVerifyDefaultPasswordHash(t *testing.T) {
	cfg := authTestConfig(t)
	srv := New(cfg)
	if !srv.verifySystemCredentials("admin", "admin") {
		t.Fatal("expected default admin/admin credentials to verify")
	}
	if srv.verifySystemCredentials("admin", "wrong") {
		t.Fatal("expected wrong password to fail")
	}
}

func TestAuthTokenRoundTrip(t *testing.T) {
	srv := New(authTestConfig(t))
	now := time.Unix(1000, 0)
	token, expires, err := srv.createAuthToken("admin", now)
	if err != nil {
		t.Fatalf("create token: %v", err)
	}
	if expires != now.Unix()+86400 {
		t.Fatalf("unexpected expiration: %d", expires)
	}
	claims, err := srv.verifyAuthToken(token, now.Add(time.Second))
	if err != nil {
		t.Fatalf("verify token: %v", err)
	}
	if claims.Username != "admin" {
		t.Fatalf("unexpected username: %q", claims.Username)
	}
}

func TestProtectedAPIRequiresLogin(t *testing.T) {
	srv := New(authTestConfig(t))
	req := httptest.NewRequest(http.MethodGet, "/api/ui/dashboard", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d with %s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if payload["ok"] != false || !strings.Contains(String(payload["login_url"]), "/login") {
		t.Fatalf("unexpected payload: %#v", payload)
	}
}

func TestMobileH5ShellIsAvailableBeforeLogin(t *testing.T) {
	srv := New(authTestConfig(t))
	req := httptest.NewRequest(http.MethodGet, "/h5", nil)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected build hint without static assets, got %d with %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "移动端前端未构建") {
		t.Fatalf("unexpected mobile shell response: %s", rec.Body.String())
	}
}

func TestLoginCookieAllowsProtectedAPI(t *testing.T) {
	srv := New(authTestConfig(t))
	body := bytes.NewBufferString(`{"username":"admin","password":"admin","next":"/ui"}`)
	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", body)
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	srv.mux.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("expected login 200, got %d with %s", loginRec.Code, loginRec.Body.String())
	}
	cookies := loginRec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected auth cookie")
	}
	req := httptest.NewRequest(http.MethodGet, "/api/ui/dashboard", nil)
	req.AddCookie(cookies[0])
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected dashboard 200, got %d with %s", rec.Code, rec.Body.String())
	}
}

func String(value any) string {
	text, _ := value.(string)
	return text
}
