package main

import (
	"context"
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"siteinspect/internal/middleware"
	"siteinspect/internal/repository"
	"siteinspect/internal/service"
)

func TestDeploymentConfig(t *testing.T) {
	for _, tc := range []struct {
		addr, origin, password string
		valid                  bool
	}{
		{"127.0.0.1:8080", "http://127.0.0.1:8080", "", true},
		{"0.0.0.0:8080", "http://example.com", "", false},
		{"0.0.0.0:8080", "https://example.com", "", true},
		{"127.0.0.1:8080", "https://example.com", "", true},
		{"0.0.0.0:8080", "https://example.com", "a-long-test-password", true},
		{"127.0.0.1:8080", "http://127.0.0.1:8080", "short", false},
		{"127.0.0.1:8080", "http://127.0.0.1:8080/path", "", false},
	} {
		if err := validateConfig(tc.addr, tc.origin, tc.password); (err == nil) != tc.valid {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}

func TestLoadDotEnv(t *testing.T) {
	dir := t.TempDir()
	if err := loadDotEnv(filepath.Join(dir, "missing.env")); err != nil {
		t.Fatalf("missing file should be ignored: %v", err)
	}
	envPath := filepath.Join(dir, ".env")
	content := "# comment\n\nTEST_DOTENV_PLAIN=hello\nexport TEST_DOTENV_QUOTED=\"quoted value\"\nTEST_DOTENV_EXISTING=from-file\n"
	if err := os.WriteFile(envPath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_DOTENV_EXISTING", "from-process")
	t.Cleanup(func() {
		os.Unsetenv("TEST_DOTENV_PLAIN")
		os.Unsetenv("TEST_DOTENV_QUOTED")
	})
	if err := loadDotEnv(envPath); err != nil {
		t.Fatalf("loadDotEnv: %v", err)
	}
	if got := os.Getenv("TEST_DOTENV_PLAIN"); got != "hello" {
		t.Fatalf("plain = %q, want hello", got)
	}
	if got := os.Getenv("TEST_DOTENV_QUOTED"); got != "quoted value" {
		t.Fatalf("quoted = %q, want 'quoted value'", got)
	}
	if got := os.Getenv("TEST_DOTENV_EXISTING"); got != "from-process" {
		t.Fatalf("existing = %q, want from-process", got)
	}
}

func TestHealthzHandlerAndCLIProbe(t *testing.T) {
	repo, err := repository.Open(filepath.Join(t.TempDir(), "healthz.db"))
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthzHandler(repo))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Healthy DB -> 200 OK JSON {"status":"ok"} and CLI probe succeeds.
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	var payload map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		resp.Body.Close()
		t.Fatalf("decode healthy response: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthy status = %d, want 200", resp.StatusCode)
	}
	if payload["status"] != "ok" {
		t.Fatalf("healthy payload = %v, want status=ok", payload)
	}
	if err := runHealthcheck(srv.URL + "/healthz"); err != nil {
		t.Fatalf("runHealthcheck healthy: %v", err)
	}

	// Closed DB -> 503 Service Unavailable JSON {"status":"error"} and CLI probe fails.
	if err := repo.Close(); err != nil {
		t.Fatalf("close repo: %v", err)
	}
	resp, err = http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz (unhealthy): %v", err)
	}
	payload = nil
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		resp.Body.Close()
		t.Fatalf("decode unhealthy response: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("unhealthy status = %d, want 503", resp.StatusCode)
	}
	if payload["status"] != "error" {
		t.Fatalf("unhealthy payload = %v, want status=error", payload)
	}
	if err := runHealthcheck(srv.URL + "/healthz"); err == nil {
		t.Fatalf("runHealthcheck unhealthy: expected error, got nil")
	}
}

type fakeSessionPruner struct {
	calls atomic.Int32
}

func (f *fakeSessionPruner) DeleteExpiredSessions(ctx context.Context, now time.Time) error {
	f.calls.Add(1)
	return nil
}

func TestStartSessionPruner(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	pruner := &fakeSessionPruner{}
	done := startSessionPruner(ctx, pruner, 15*time.Millisecond)

	deadline := time.Now().Add(time.Second)
	for pruner.calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := pruner.calls.Load(); got < 2 {
		cancel()
		<-done
		t.Fatalf("expected at least 2 prune calls (startup + tick), got %d", got)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("session pruner did not exit cleanly after context cancellation")
	}
}

func TestIsLoopbackOrigin(t *testing.T) {
	for _, tc := range []struct {
		origin string
		want   bool
	}{
		{"http://127.0.0.1:8080", true},
		{"http://localhost:8080", true},
		{"https://localhost", true},
		{"http://[::1]:8080", true},
		{"https://inspect.example.com", false},
		{"https://10.0.0.5", false},
	} {
		if got := isLoopbackOrigin(tc.origin); got != tc.want {
			t.Fatalf("isLoopbackOrigin(%q) = %v, want %v", tc.origin, got, tc.want)
		}
	}
}

func TestNotFoundHandlerHTMLAndAPIJSON(t *testing.T) {
	tmpl, err := template.ParseFiles(filepath.Join("..", "..", "templates", "error.html"))
	if err != nil {
		t.Fatalf("parse error.html: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", notFoundHandler(tmpl))

	// Unknown browser route -> branded HTML 404.
	req := httptest.NewRequest(http.MethodGet, "/unknown-page", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("browser 404 status = %d, want 404", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("browser 404 Content-Type = %q, want text/html", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{"SiteInspect", "HTTP 404", "Page not found", "/static/css/style.css", "/overview"} {
		if !strings.Contains(body, want) {
			t.Fatalf("browser 404 body missing %q", want)
		}
	}

	// Unknown API route -> structured JSON 404.
	apiReq := httptest.NewRequest(http.MethodGet, "/api/unknown-endpoint", nil)
	apiRec := httptest.NewRecorder()
	mux.ServeHTTP(apiRec, apiReq)
	if apiRec.Code != http.StatusNotFound {
		t.Fatalf("api 404 status = %d, want 404", apiRec.Code)
	}
	if ct := apiRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("api 404 Content-Type = %q, want application/json", ct)
	}
	var payload struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(apiRec.Body).Decode(&payload); err != nil {
		t.Fatalf("decode api 404 json: %v", err)
	}
	if payload.Error.Code != "not_found" || payload.Error.Message == "" {
		t.Fatalf("unexpected api 404 payload: %+v", payload)
	}
}

func TestRequestLogPanicRecoveryHTMLAndJSON(t *testing.T) {
	panicHandler := middleware.RequestLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	}))

	// Browser route panic -> branded HTML 500.
	req := httptest.NewRequest(http.MethodGet, "/overview", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	rec := httptest.NewRecorder()
	panicHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("browser 500 status = %d, want 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("browser 500 Content-Type = %q, want text/html", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{"SiteInspect", "HTTP 500", "/static/css/style.css"} {
		if !strings.Contains(body, want) {
			t.Fatalf("browser 500 body missing %q", want)
		}
	}

	// API route panic -> structured JSON 500.
	apiReq := httptest.NewRequest(http.MethodGet, "/api/defects", nil)
	apiRec := httptest.NewRecorder()
	panicHandler.ServeHTTP(apiRec, apiReq)
	if apiRec.Code != http.StatusInternalServerError {
		t.Fatalf("api 500 status = %d, want 500", apiRec.Code)
	}
	if ct := apiRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("api 500 Content-Type = %q, want application/json", ct)
	}
	var payload struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(apiRec.Body).Decode(&payload); err != nil {
		t.Fatalf("decode api 500 json: %v", err)
	}
	if payload.Error.Code != "internal_error" {
		t.Fatalf("unexpected api 500 payload: %+v", payload)
	}

	// Non-API request preferring JSON -> structured JSON 500.
	jsonReq := httptest.NewRequest(http.MethodGet, "/overview", nil)
	jsonReq.Header.Set("Accept", "application/json")
	jsonRec := httptest.NewRecorder()
	panicHandler.ServeHTTP(jsonRec, jsonReq)
	if jsonRec.Code != http.StatusInternalServerError {
		t.Fatalf("json-accept 500 status = %d, want 500", jsonRec.Code)
	}
	if ct := jsonRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("json-accept 500 Content-Type = %q, want application/json", ct)
	}
}

func TestStaticAndPWARoutes(t *testing.T) {
	repo, err := repository.Open(filepath.Join(t.TempDir(), "static_routes.db"))
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}
	defer repo.Close()

	tmpl, err := template.ParseFiles(filepath.Join("..", "..", "templates", "error.html"))
	if err != nil {
		t.Fatalf("parse error.html: %v", err)
	}

	authSvc := service.NewAuthService(repo)
	if _, _, err := authSvc.SetupFirstInspector(context.Background(), "Alex Admin", "alex", "password123"); err != nil {
		t.Fatalf("setup inspector: %v", err)
	}

	mux := http.NewServeMux()
	registerStaticRoutes(mux, filepath.Join("..", ".."))
	mux.HandleFunc("/", notFoundHandler(tmpl))

	secured := middleware.Security(middleware.RequireAuth(mux, authSvc, false), "http://example.com")

	for _, tc := range []struct {
		path       string
		wantPrefix string
	}{
		{"/static/img/icon-192.png", "image/png"},
		{"/static/img/icon-512.png", "image/png"},
		{"/static/img/apple-touch-icon.png", "image/png"},
		{"/static/js/common.js", "javascript"},
		{"/static/offline.html", "text/html"},
		{"/manifest.webmanifest", "application/manifest+json"},
		{"/sw.js", "application/javascript"},
	} {
		req := httptest.NewRequest(http.MethodGet, "http://example.com"+tc.path, nil)
		rec := httptest.NewRecorder()
		secured.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", tc.path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, tc.wantPrefix) {
			t.Fatalf("GET %s Content-Type = %q, want substring %q", tc.path, ct, tc.wantPrefix)
		}
	}

	for _, unlisted := range []string{"/static/", "/static/img/", "/static/js/", "/static/js/.gitkeep"} {
		req := httptest.NewRequest(http.MethodGet, "http://example.com"+unlisted, nil)
		rec := httptest.NewRecorder()
		secured.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404 (no directory listing)", unlisted, rec.Code)
		}
	}
}
