package server

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLogRequests(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	h := logRequests(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("body"))
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/oidc/authentik/callback?code=s3cret&state=x", nil))
	if rec.Code != http.StatusTeapot || rec.Body.String() != "body" {
		t.Fatalf("response changed: %d %q", rec.Code, rec.Body.String())
	}

	if strings.Contains(buf.String(), "s3cret") {
		t.Fatalf("query string logged: %s", buf.String())
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 log lines, got %d: %s", len(lines), buf.String())
	}
	var started, finished map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &started); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &finished); err != nil {
		t.Fatal(err)
	}
	if started["msg"] != "request started" || finished["msg"] != "request finished" {
		t.Errorf("messages: %v, %v", started["msg"], finished["msg"])
	}
	if started["id"] != finished["id"] {
		t.Errorf("ids don't pair: %v, %v", started["id"], finished["id"])
	}
	if finished["path"] != "/api/v1/auth/oidc/authentik/callback" || finished["method"] != "GET" {
		t.Errorf("path/method: %v %v", finished["path"], finished["method"])
	}
	if finished["status"] != float64(http.StatusTeapot) {
		t.Errorf("status: %v", finished["status"])
	}
	if finished["client_gone"] != false {
		t.Errorf("client_gone: %v", finished["client_gone"])
	}
}

func TestLogRequestsDefaultStatus(t *testing.T) {
	var buf bytes.Buffer
	h := logRequests(slog.New(slog.NewJSONHandler(&buf, nil)), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok")) // no WriteHeader: net/http sends 200
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if !strings.Contains(buf.String(), `"status":200`) {
		t.Errorf("want status 200 logged: %s", buf.String())
	}
}
