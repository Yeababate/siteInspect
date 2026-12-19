package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"siteinspect/internal/middleware"
	"siteinspect/internal/model"
	"siteinspect/internal/repository"
	"siteinspect/internal/service"
)

func TestReportDefectPersistenceAndSecurity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "defects.db")
	repo, err := repository.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { repo.Close() }()
	pages, err := New(service.New(repo), "../../templates")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /defects", pages.Defects)
	mux.HandleFunc("POST /defects", pages.CreateDefect)
	secured := middleware.Security(mux, "http://example.com", "", "")
	get := httptest.NewRecorder()
	secured.ServeHTTP(get, httptest.NewRequest("GET", "http://example.com/defects", nil))
	if get.Code != 200 {
		t.Fatalf("GET: %d", get.Code)
	}
	token := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindStringSubmatch(get.Body.String())
	if len(token) != 2 {
		t.Fatal("missing token")
	}
	cookie := get.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("insecure cookie")
	}
	if get.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("missing CSP")
	}
	submit := func(values url.Values, origin string, withCookie bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "http://example.com/defects", strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if withCookie {
			req.AddCookie(cookie)
		}
		rr := httptest.NewRecorder()
		secured.ServeHTTP(rr, req)
		return rr
	}
	values := url.Values{"csrf_token": {token[1]}, "title": {"<script>alert(1)</script> '); DROP TABLE defects;--"}, "location": {"North wing"}, "priority": {"High"}}
	if rr := submit(values, "http://evil.example", true); rr.Code != 403 {
		t.Fatalf("cross-origin %d", rr.Code)
	}
	if rr := submit(values, "http://example.com", false); rr.Code != 403 {
		t.Fatalf("missing cookie %d", rr.Code)
	}
	if rr := submit(values, "http://example.com", true); rr.Code != 303 {
		t.Fatalf("create %d: %s", rr.Code, rr.Body.String())
	}
	values.Set("title", "   ")
	if rr := submit(values, "", true); rr.Code != 422 {
		t.Fatalf("validation %d", rr.Code)
	}
	values.Set("title", strings.Repeat("a", 9000))
	if rr := submit(values, "", true); rr.Code != 413 {
		t.Fatalf("body limit %d", rr.Code)
	}
	get = httptest.NewRecorder()
	secured.ServeHTTP(get, httptest.NewRequest("GET", "http://example.com/defects", nil))
	if strings.Contains(get.Body.String(), "<script>") || !strings.Contains(get.Body.String(), "&lt;script&gt;") {
		t.Fatal("HTML escaping failed")
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	repo, err = repository.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := repo.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Status != "Open" || records[0].Location != "North wing" {
		t.Fatalf("persistence failed: %+v", records)
	}
}

func TestHomeOverviewUsesStoredRecords(t *testing.T) {
	repo, err := repository.Open(filepath.Join(t.TempDir(), "overview.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	pages, err := New(service.New(repo), "../../templates")
	if err != nil {
		t.Fatal(err)
	}
	render := func() string {
		t.Helper()
		response := httptest.NewRecorder()
		pages.Home(response, httptest.NewRequest("GET", "/", nil))
		if response.Code != http.StatusOK {
			t.Fatalf("home: %d %s", response.Code, response.Body.String())
		}
		return response.Body.String()
	}
	if !strings.Contains(render(), "No observations yet") {
		t.Fatal("missing empty state")
	}
	for i := 0; i < 201; i++ {
		if _, err := repo.Create(context.Background(), model.Defect{Title: "Stored observation", Location: "West wing", Priority: "High"}); err != nil {
			t.Fatal(err)
		}
	}
	summary, err := repo.Summary(context.Background())
	if err != nil || summary.Total != 201 || summary.Open != 201 || summary.Resolved != 0 {
		t.Fatalf("incorrect totals beyond list limit: %+v, %v", summary, err)
	}
	html := render()
	if strings.Count(html, "<h3>Stored observation</h3>") != 5 {
		t.Fatal("expected five recent observations")
	}
	if !strings.Contains(html, "#201") || strings.Contains(html, "#001") {
		t.Fatal("recent records not ordered newest first")
	}
	if !strings.Contains(html, "<strong>201</strong>") {
		t.Fatal("home summary is truncated")
	}
}

func TestPagesLoadThemeScriptBeforeStylesheet(t *testing.T) {
	repo, err := repository.Open(filepath.Join(t.TempDir(), "theme.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	pages, err := New(service.New(repo), "../../templates")
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name    string
		handler http.HandlerFunc
		target  string
	}{
		{name: "home", handler: pages.Home, target: "/"},
		{name: "defects", handler: pages.Defects, target: "/defects"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			tc.handler(rr, httptest.NewRequest(http.MethodGet, tc.target, nil))
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d", rr.Code)
			}
			body := rr.Body.String()
			if !strings.Contains(body, `<meta name="color-scheme" content="light dark">`) {
				t.Fatalf("missing color-scheme meta tag on %s", tc.name)
			}
			themeIdx := strings.Index(body, `<script src="/static/js/theme.js"></script>`)
			cssIdx := strings.Index(body, `<link rel="stylesheet" href="/static/css/style.css">`)
			if themeIdx == -1 || cssIdx == -1 || themeIdx >= cssIdx {
				t.Fatalf("expected synchronous theme.js before style.css on %s (theme=%d css=%d)", tc.name, themeIdx, cssIdx)
			}
		})
	}
}
