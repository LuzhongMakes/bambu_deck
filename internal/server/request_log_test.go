package server

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAccessLogDoesNotIncludeQueryOrCredentials(t *testing.T) {
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)
	handler := accessLogMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/printers/01PTEST/refresh?access_code=secret&token=private", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	message := output.String()
	if !strings.Contains(message, "method=POST") || !strings.Contains(message, "path=/api/printers/01PTEST/refresh") || !strings.Contains(message, "status=503") {
		t.Fatalf("missing request context: %q", message)
	}
	if strings.Contains(message, "secret") || strings.Contains(message, "private") || strings.Contains(message, "access_code") {
		t.Fatalf("sensitive query leaked into log: %q", message)
	}
}

func TestAccessLogSkipsSuccessfulPollingButKeepsErrors(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/ui/dashboard", nil)
	if shouldLogRequest(req, http.StatusOK, 10*time.Millisecond) {
		t.Fatal("successful dashboard polling should not fill the log")
	}
	if !shouldLogRequest(req, http.StatusInternalServerError, 10*time.Millisecond) {
		t.Fatal("polling errors must remain visible")
	}
	if !shouldLogRequest(req, http.StatusOK, time.Second) {
		t.Fatal("slow polling requests must remain visible")
	}
}
