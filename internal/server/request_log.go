package server

import (
	"log"
	"net/http"
	"strings"
	"time"

	farmstorage "bambu-deck-go/internal/storage"
)

type accessLogWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *accessLogWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *accessLogWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	written, err := w.ResponseWriter.Write(data)
	w.bytes += written
	return written, err
}

func (w *accessLogWriter) Flush() {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *accessLogWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func accessLogMiddleware(next http.Handler, stores ...farmstorage.Store) http.Handler {
	var store farmstorage.Store
	if len(stores) > 0 {
		store = stores[0]
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		serial := printerDebugSerial(r)
		writer := &accessLogWriter{ResponseWriter: w}
		next.ServeHTTP(writer, r)
		if writer.status == 0 {
			writer.status = http.StatusOK
		}
		duration := time.Since(started)
		if serial != "" {
			_ = store.AddPrinterDebugLog(serial, r.Method, r.URL.Path, writer.status, duration.Milliseconds())
		}
		if shouldLogRequest(r, writer.status, duration) {
			log.Printf("http method=%s path=%s status=%d bytes=%d duration=%s", r.Method, r.URL.Path, writer.status, writer.bytes, duration.Round(time.Millisecond))
		}
	})
}

func printerDebugSerial(r *http.Request) string {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	var serial string
	if len(parts) >= 3 && parts[0] == "api" && parts[1] == "printers" {
		serial = parts[2]
	} else if len(parts) >= 4 && parts[0] == "api" && parts[1] == "cloud" && parts[2] == "printers" {
		serial = parts[3]
	} else if parts[0] == "api" && len(parts) >= 3 && parts[1] == "cloud" && parts[2] == "tasks" {
		serial = r.URL.Query().Get("serial")
	}
	serial = strings.ToUpper(strings.TrimSpace(serial))
	if len(serial) < 5 || len(serial) > 32 {
		return ""
	}
	for _, char := range serial {
		if !(char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '-') {
			return ""
		}
	}
	return serial
}

func shouldLogRequest(r *http.Request, status int, duration time.Duration) bool {
	if status >= http.StatusBadRequest || duration >= time.Second {
		return true
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return true
	}
	path := r.URL.Path
	if path == "/healthz" || path == "/api/go/health" || path == "/api/ui/dashboard" || path == "/api/cameras/status" {
		return false
	}
	if strings.HasPrefix(path, "/assets/") || strings.HasPrefix(path, "/static/") || strings.HasSuffix(path, "/snapshot") || strings.HasSuffix(path, "/stream") {
		return false
	}
	return strings.HasPrefix(path, "/api/")
}
