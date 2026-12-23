package handler

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"siteinspect/internal/middleware"
	"siteinspect/internal/model"
	"siteinspect/internal/repository"
	"siteinspect/internal/service"
)

type apiErrorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type apiEnv struct {
	repo          *repository.SQLite
	authSvc       *service.AuthService
	api           *API
	uploadsDir    string
	handler       http.Handler
	cookie        *http.Cookie
	sessionCookie *http.Cookie
}

func newAPIEnv(t *testing.T) *apiEnv {
	t.Helper()
	tmp := t.TempDir()
	repo, err := repository.Open(filepath.Join(tmp, "api.db"))
	if err != nil {
		t.Fatalf("repository.Open: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	uploadsDir := filepath.Join(tmp, "uploads")
	svc := service.NewWithUploads(repo, uploadsDir)
	authSvc := service.NewAuthService(repo)
	pages, err := New(svc, "../../templates")
	if err != nil {
		t.Fatalf("handler.New: %v", err)
	}
	pages.SetAuthService(authSvc)
	api := NewAPI(svc, authSvc, false)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", pages.Landing)
	mux.HandleFunc("GET /overview", pages.Overview)
	mux.HandleFunc("GET /defects", pages.Defects)
	mux.HandleFunc("POST /defects", pages.CreateDefect)
	mux.HandleFunc("GET /floor-plans", pages.FloorPlans)
	mux.HandleFunc("GET /team", pages.Team)
	mux.HandleFunc("GET /reports/print", pages.Report)
	mux.HandleFunc("GET /login", pages.Login)
	mux.HandleFunc("GET /setup", pages.Setup)
	api.RegisterRoutes(mux)

	secured := middleware.Security(middleware.RequireAuth(mux, authSvc, false), "http://example.com")

	// Bootstrap CSRF cookie with a public GET, then complete initial inspector setup.
	rr := httptest.NewRecorder()
	secured.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "http://example.com/api/summary", nil))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 before setup, got %d %s", rr.Code, rr.Body.String())
	}
	var csrfCookie *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == "siteinspect_csrf" {
			csrfCookie = c
		}
	}
	if csrfCookie == nil {
		t.Fatal("expected CSRF cookie on initial GET")
	}

	setupReq := httptest.NewRequest(http.MethodPost, "http://example.com/api/auth/setup", strings.NewReader(`{"display_name":"Inspector","username":"inspector","password":"password123"}`))
	setupReq.Header.Set("Content-Type", "application/json")
	setupReq.Header.Set("Origin", "http://example.com")
	setupReq.Header.Set("X-CSRF-Token", csrfCookie.Value)
	setupReq.AddCookie(csrfCookie)
	setupRR := httptest.NewRecorder()
	secured.ServeHTTP(setupRR, setupReq)
	if setupRR.Code != http.StatusCreated {
		t.Fatalf("bootstrap setup failed: %d %s", setupRR.Code, setupRR.Body.String())
	}
	var sessCookie *http.Cookie
	for _, c := range setupRR.Result().Cookies() {
		if c.Name == "siteinspect_session" {
			sessCookie = c
		}
	}
	if sessCookie == nil {
		t.Fatal("expected session cookie after setup")
	}
	return &apiEnv{repo: repo, authSvc: authSvc, uploadsDir: uploadsDir, handler: secured, cookie: csrfCookie, sessionCookie: sessCookie}
}

func (e *apiEnv) doMultipart(t *testing.T, target, fieldName, filename string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if fieldName != "" {
		part, err := mw.CreateFormFile(fieldName, filename)
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatalf("write multipart data: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://example.com"+target, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", "http://example.com")
	req.Header.Set("X-CSRF-Token", e.cookie.Value)
	req.AddCookie(e.cookie)
	if e.sessionCookie != nil {
		req.AddCookie(e.sessionCookie)
	}
	rr := httptest.NewRecorder()
	e.handler.ServeHTTP(rr, req)
	return rr
}

func (e *apiEnv) doJSON(method, target, body string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, "http://example.com"+target, reader)
	req.Header.Set("Origin", "http://example.com")
	req.AddCookie(e.cookie)
	if e.sessionCookie != nil {
		req.AddCookie(e.sessionCookie)
	}
	if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
		req.Header.Set("X-CSRF-Token", e.cookie.Value)
		if method != http.MethodDelete {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	rr := httptest.NewRecorder()
	e.handler.ServeHTTP(rr, req)
	return rr
}

func assertJSONContentType(t *testing.T, rr *httptest.ResponseRecorder) {
	t.Helper()
	ct := rr.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
}

func assertAPIError(t *testing.T, rr *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rr.Code != wantStatus {
		t.Fatalf("status = %d, want %d; body = %s", rr.Code, wantStatus, rr.Body.String())
	}
	assertJSONContentType(t, rr)
	var env apiErrorEnvelope
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal error envelope: %v (body: %s)", err, rr.Body.String())
	}
	if env.Error.Code != wantCode {
		t.Fatalf("error.code = %q, want %q (body: %s)", env.Error.Code, wantCode, rr.Body.String())
	}
	if env.Error.Message == "" {
		t.Fatalf("expected non-empty error.message (body: %s)", rr.Body.String())
	}
}

func TestAPIListDefectsEmptyAndFiltered(t *testing.T) {
	env := newAPIEnv(t)

	// Empty state must return [] (never null).
	rr := env.doJSON(http.MethodGet, "/api/defects", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/defects empty: %d %s", rr.Code, rr.Body.String())
	}
	assertJSONContentType(t, rr)
	if strings.Contains(rr.Body.String(), `"defects":null`) {
		t.Fatalf("expected non-null empty defects array, got %s", rr.Body.String())
	}
	var listResp struct {
		Defects []model.Defect `json:"defects"`
		Summary model.Summary  `json:"summary"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list response: %v", err)
	}
	if listResp.Defects == nil || len(listResp.Defects) != 0 || listResp.Summary.Total != 0 {
		t.Fatalf("unexpected empty response: %+v", listResp)
	}

	// Seed via repository directly to avoid consuming write rate-limit tokens.
	ctx := context.Background()
	id1, err := env.repo.Create(ctx, model.Defect{Title: "100% waterproof seal", Location: "Roof deck", Description: "Check seam", Priority: "High"})
	if err != nil {
		t.Fatalf("seed 1: %v", err)
	}
	id2, err := env.repo.Create(ctx, model.Defect{Title: "Check col_B4", Location: "Level 02", Description: "Hairline crack", Priority: "Medium"})
	if err != nil {
		t.Fatalf("seed 2: %v", err)
	}
	resolved := "Resolved"
	if _, err := env.repo.Update(ctx, int(id2), model.DefectUpdate{Status: &resolved}); err != nil {
		t.Fatalf("seed update: %v", err)
	}
	_, err = env.repo.Create(ctx, model.Defect{Title: "1000mm gap", Location: "Basement", Description: "colXB4 ref", Priority: "Low"})
	if err != nil {
		t.Fatalf("seed 3: %v", err)
	}

	// Filter by status + priority.
	rr = env.doJSON(http.MethodGet, "/api/defects?status=Open&priority=High", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("filtered GET: %d %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal filtered: %v", err)
	}
	if len(listResp.Defects) != 1 || listResp.Defects[0].ID != int(id1) {
		t.Fatalf("expected only defect %d, got %+v", id1, listResp.Defects)
	}
	if listResp.Summary.Total != 3 || listResp.Summary.Open != 2 || listResp.Summary.Resolved != 1 {
		t.Fatalf("expected overall summary regardless of filter, got %+v", listResp.Summary)
	}

	// Escaped LIKE wildcards: 100% and col_B4.
	rr = env.doJSON(http.MethodGet, "/api/defects?q="+url.QueryEscape("100%"), "")
	if rr.Code != http.StatusOK {
		t.Fatalf("q=100%%: %d %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal q=100%%: %v", err)
	}
	if len(listResp.Defects) != 1 || listResp.Defects[0].ID != int(id1) {
		t.Fatalf("q=100%% matched %+v, want only id %d", listResp.Defects, id1)
	}

	rr = env.doJSON(http.MethodGet, "/api/defects?q="+url.QueryEscape("col_B4"), "")
	if rr.Code != http.StatusOK {
		t.Fatalf("q=col_B4: %d %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal q=col_B4: %v", err)
	}
	if len(listResp.Defects) != 1 || listResp.Defects[0].ID != int(id2) {
		t.Fatalf("q=col_B4 matched %+v, want only id %d", listResp.Defects, id2)
	}

	// Whitespace-only q is treated as unfiltered 200 OK.
	rr = env.doJSON(http.MethodGet, "/api/defects?q=%20%20%20", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("whitespace q: %d %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal whitespace q: %v", err)
	}
	if len(listResp.Defects) != 3 {
		t.Fatalf("whitespace q len = %d, want 3", len(listResp.Defects))
	}

	// Invalid filter parameters -> 400 bad_request.
	for _, target := range []string{
		"/api/defects?status=Closed",
		"/api/defects?priority=Urgent",
		"/api/defects?q=" + strings.Repeat("a", 161),
		"/api/defects?q=bad%00query",
	} {
		assertAPIError(t, env.doJSON(http.MethodGet, target, ""), http.StatusBadRequest, "bad_request")
	}
}

func TestAPICreateDefect(t *testing.T) {
	t.Run("valid create with description and omitted description", func(t *testing.T) {
		env := newAPIEnv(t)

		rr := env.doJSON(http.MethodPost, "/api/defects", `{"title":"  Cracked slab  ","location":"Level 02","priority":"High","description":"Line 1\r\nLine 2"}`)
		if rr.Code != http.StatusCreated {
			t.Fatalf("POST /api/defects: %d %s", rr.Code, rr.Body.String())
		}
		assertJSONContentType(t, rr)
		if loc := rr.Header().Get("Location"); loc != "/api/defects/1" {
			t.Fatalf("Location = %q, want /api/defects/1", loc)
		}
		var resp struct {
			Defect  model.Defect  `json:"defect"`
			Summary model.Summary `json:"summary"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal create resp: %v", err)
		}
		if resp.Defect.ID != 1 || resp.Defect.Title != "Cracked slab" || resp.Defect.Description != "Line 1\nLine 2" ||
			resp.Defect.Status != "Open" || resp.Defect.CreatedAt == "" || resp.Defect.UpdatedAt == "" {
			t.Fatalf("unexpected created defect: %+v", resp.Defect)
		}
		if resp.Summary.Total != 1 || resp.Summary.Open != 1 {
			t.Fatalf("unexpected summary: %+v", resp.Summary)
		}

		// Omitted description defaults to empty string.
		rr2 := env.doJSON(http.MethodPost, "/api/defects", `{"title":"Loose rail","location":"Stair B","priority":"Low"}`)
		if rr2.Code != http.StatusCreated {
			t.Fatalf("POST without description: %d %s", rr2.Code, rr2.Body.String())
		}
		if loc := rr2.Header().Get("Location"); loc != "/api/defects/2" {
			t.Fatalf("Location = %q, want /api/defects/2", loc)
		}
	})

	t.Run("bad request json errors", func(t *testing.T) {
		env := newAPIEnv(t)
		for _, body := range []string{
			``,
			`{not json}`,
			`{"title":"A","location":"B","priority":"Low","unknown":1}`,
			`{"title":"A","location":"B","priority":"Low","status":"Resolved"}`,
			`{"title":"A","location":"B","priority":"Low"}{}`,
		} {
			assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects", body), http.StatusBadRequest, "bad_request")
		}
	})

	t.Run("validation errors and payload too large", func(t *testing.T) {
		env := newAPIEnv(t)
		for _, body := range []string{
			`{"title":"   ","location":"B","priority":"Low"}`,
			`{"title":"` + strings.Repeat("a", 161) + `","location":"B","priority":"Low"}`,
			`{"title":"A","location":"B","priority":"Invalid"}`,
			`{"title":"A","location":"B","priority":"Low","description":"bad\rchar"}`,
		} {
			assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects", body), http.StatusUnprocessableEntity, "validation_error")
		}

		oversized := `{"title":"A","location":"B","priority":"Low","description":"` + strings.Repeat("x", 9000) + `"}`
		assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects", oversized), http.StatusRequestEntityTooLarge, "payload_too_large")
	})
}

func TestAPIGetDefectByID(t *testing.T) {
	env := newAPIEnv(t)
	id, err := env.repo.Create(context.Background(), model.Defect{Title: "Door frame", Location: "Lobby", Priority: "Medium"})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	rr := env.doJSON(http.MethodGet, "/api/defects/1", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/defects/1: %d %s", rr.Code, rr.Body.String())
	}
	assertJSONContentType(t, rr)
	var resp struct {
		Defect model.Defect `json:"defect"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Defect.ID != int(id) || resp.Defect.Title != "Door frame" {
		t.Fatalf("unexpected defect: %+v", resp.Defect)
	}

	for _, bad := range []string{"/api/defects/abc", "/api/defects/0", "/api/defects/-1"} {
		assertAPIError(t, env.doJSON(http.MethodGet, bad, ""), http.StatusBadRequest, "bad_request")
	}
	assertAPIError(t, env.doJSON(http.MethodGet, "/api/defects/999", ""), http.StatusNotFound, "not_found")
}

func TestAPIPatchDefect(t *testing.T) {
	t.Run("partial updates and summary refresh", func(t *testing.T) {
		env := newAPIEnv(t)
		if _, err := env.repo.Create(context.Background(), model.Defect{Title: "Seal window", Location: "East wing", Priority: "Medium"}); err != nil {
			t.Fatalf("seed: %v", err)
		}

		rr := env.doJSON(http.MethodPatch, "/api/defects/1", `{"status":"In progress","description":"Assigned to glazier"}`)
		if rr.Code != http.StatusOK {
			t.Fatalf("PATCH: %d %s", rr.Code, rr.Body.String())
		}
		assertJSONContentType(t, rr)
		var resp struct {
			Defect  model.Defect  `json:"defect"`
			Summary model.Summary `json:"summary"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal patch: %v", err)
		}
		if resp.Defect.Status != "In progress" || resp.Defect.Description != "Assigned to glazier" || resp.Defect.Title != "Seal window" {
			t.Fatalf("unexpected patched defect: %+v", resp.Defect)
		}
		if resp.Summary.Total != 1 || resp.Summary.InProgress != 1 || resp.Summary.Open != 0 {
			t.Fatalf("unexpected summary after patch: %+v", resp.Summary)
		}
	})

	t.Run("bad request, not found, validation, and size limit", func(t *testing.T) {
		env := newAPIEnv(t)
		if _, err := env.repo.Create(context.Background(), model.Defect{Title: "Seal window", Location: "East wing", Priority: "Medium"}); err != nil {
			t.Fatalf("seed: %v", err)
		}

		for _, body := range []string{
			`{}`,
			`{"title":null}`,
			`{"unknown":"value"}`,
			`{malformed`,
			`{"status":"Resolved"}{}`,
		} {
			assertAPIError(t, env.doJSON(http.MethodPatch, "/api/defects/1", body), http.StatusBadRequest, "bad_request")
		}
		for _, bad := range []string{"/api/defects/abc", "/api/defects/0", "/api/defects/-5"} {
			assertAPIError(t, env.doJSON(http.MethodPatch, bad, `{"status":"Resolved"}`), http.StatusBadRequest, "bad_request")
		}
		assertAPIError(t, env.doJSON(http.MethodPatch, "/api/defects/999", `{"status":"Resolved"}`), http.StatusNotFound, "not_found")
		assertAPIError(t, env.doJSON(http.MethodPatch, "/api/defects/1", `{"status":"Closed"}`), http.StatusUnprocessableEntity, "validation_error")
		assertAPIError(t, env.doJSON(http.MethodPatch, "/api/defects/1", `{"title":"   "}`), http.StatusUnprocessableEntity, "validation_error")
		assertAPIError(t, env.doJSON(http.MethodPatch, "/api/defects/1", `{"description":"bad\rchar"}`), http.StatusUnprocessableEntity, "validation_error")

		oversized := `{"description":"` + strings.Repeat("x", 9000) + `"}`
		assertAPIError(t, env.doJSON(http.MethodPatch, "/api/defects/1", oversized), http.StatusRequestEntityTooLarge, "payload_too_large")
	})
}

func TestAPIDeleteDefectAndSummary(t *testing.T) {
	env := newAPIEnv(t)
	if _, err := env.repo.Create(context.Background(), model.Defect{Title: "Temp defect", Location: "Yard", Priority: "Low"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// DELETE without Content-Type or body must succeed with 204 No Content.
	req := httptest.NewRequest(http.MethodDelete, "http://example.com/api/defects/1", nil)
	req.Header.Set("Origin", "http://example.com")
	req.Header.Set("X-CSRF-Token", env.cookie.Value)
	req.AddCookie(env.cookie)
	req.AddCookie(env.sessionCookie)
	rr := httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/defects/1: %d %s", rr.Code, rr.Body.String())
	}
	if rr.Body.Len() != 0 {
		t.Fatalf("expected empty body on 204, got %q", rr.Body.String())
	}

	assertAPIError(t, env.doJSON(http.MethodGet, "/api/defects/1", ""), http.StatusNotFound, "not_found")
	assertAPIError(t, env.doJSON(http.MethodDelete, "/api/defects/1", ""), http.StatusNotFound, "not_found")
	for _, bad := range []string{"/api/defects/abc", "/api/defects/0", "/api/defects/-1"} {
		assertAPIError(t, env.doJSON(http.MethodDelete, bad, ""), http.StatusBadRequest, "bad_request")
	}

	sumRR := env.doJSON(http.MethodGet, "/api/summary", "")
	if sumRR.Code != http.StatusOK {
		t.Fatalf("GET /api/summary: %d %s", sumRR.Code, sumRR.Body.String())
	}
	var sumResp struct {
		Summary model.Summary `json:"summary"`
	}
	if err := json.Unmarshal(sumRR.Body.Bytes(), &sumResp); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	if sumResp.Summary.Total != 0 || sumResp.Summary.Open != 0 || sumResp.Summary.InProgress != 0 || sumResp.Summary.Resolved != 0 {
		t.Fatalf("unexpected summary after delete: %+v", sumResp.Summary)
	}
}

func TestHTMLRoutesBackwardsCompatibilityAndCSRFMeta(t *testing.T) {
	env := newAPIEnv(t)

	for _, path := range []string{"/", "/overview", "/defects"} {
		req := httptest.NewRequest(http.MethodGet, "http://example.com"+path, nil)
		req.AddCookie(env.cookie)
		req.AddCookie(env.sessionCookie)
		rr := httptest.NewRecorder()
		env.handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s: %d", path, rr.Code)
		}
		wantMeta := `<meta name="csrf-token" content="` + env.cookie.Value + `">`
		if !strings.Contains(rr.Body.String(), wantMeta) {
			t.Fatalf("GET %s missing CSRF meta tag %s", path, wantMeta)
		}
	}

	form := url.Values{
		"csrf_token": {env.cookie.Value},
		"title":      {"Legacy HTML form defect"},
		"location":   {"North gate"},
		"priority":   {"Medium"},
	}
	req := httptest.NewRequest(http.MethodPost, "http://example.com/defects", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "http://example.com")
	req.AddCookie(env.cookie)
	req.AddCookie(env.sessionCookie)
	rr := httptest.NewRecorder()
	env.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusSeeOther {
		t.Fatalf("POST /defects: %d %s", rr.Code, rr.Body.String())
	}

	// Defect created via HTML form is visible via JSON API.
	apiRR := env.doJSON(http.MethodGet, "/api/defects", "")
	if apiRR.Code != http.StatusOK || !strings.Contains(apiRR.Body.String(), "Legacy HTML form defect") {
		t.Fatalf("HTML-created defect not returned by API: %d %s", apiRR.Code, apiRR.Body.String())
	}
}

func TestAPIV2FieldsFiltersAndSummary(t *testing.T) {
	env := newAPIEnv(t)
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	today := time.Now().UTC().Format("2006-01-02")

	// Create defect with V2 fields.
	rr := env.doJSON(http.MethodPost, "/api/defects", `{"title":"Exposed wire","location":"Level 3","priority":"High","category":"Electrical","assignee":"Elena Vance","due_date":"`+yesterday+`"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("POST V2 defect: %d %s", rr.Code, rr.Body.String())
	}
	var createResp struct {
		Defect  model.Defect  `json:"defect"`
		Summary model.Summary `json:"summary"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("unmarshal create V2: %v", err)
	}
	if createResp.Defect.Category != "Electrical" || createResp.Defect.Assignee != "Elena Vance" ||
		createResp.Defect.DueDate != yesterday || !createResp.Defect.Overdue || createResp.Defect.PhotoCount != 0 {
		t.Fatalf("unexpected created V2 defect: %+v", createResp.Defect)
	}
	if createResp.Summary.HighOpen != 1 || createResp.Summary.Overdue != 1 {
		t.Fatalf("unexpected V2 summary: %+v", createResp.Summary)
	}

	// Omitted category defaults to General; due today is not overdue.
	rr2 := env.doJSON(http.MethodPost, "/api/defects", `{"title":"Paint scuff","location":"Hallway","priority":"Low","due_date":"`+today+`"}`)
	if rr2.Code != http.StatusCreated {
		t.Fatalf("POST default category: %d %s", rr2.Code, rr2.Body.String())
	}
	if err := json.Unmarshal(rr2.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("unmarshal create 2: %v", err)
	}
	if createResp.Defect.Category != "General" || createResp.Defect.Overdue {
		t.Fatalf("unexpected default category/overdue: %+v", createResp.Defect)
	}

	// Filter by category, overdue, and q matching assignee.
	var listResp struct {
		Defects []model.Defect `json:"defects"`
		Summary model.Summary  `json:"summary"`
	}
	for _, tc := range []struct {
		query     string
		wantCount int
	}{
		{"/api/defects?category=Electrical", 1},
		{"/api/defects?overdue=true", 1},
		{"/api/defects?overdue=1", 1},
		{"/api/defects?overdue=false", 2},
		{"/api/defects?overdue=0", 2},
		{"/api/defects?q=elena", 1},
	} {
		rec := env.doJSON(http.MethodGet, tc.query, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", tc.query, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.query, err)
		}
		if len(listResp.Defects) != tc.wantCount {
			t.Fatalf("GET %s len=%d, want %d", tc.query, len(listResp.Defects), tc.wantCount)
		}
	}

	// Invalid V2 filters -> 400 bad_request.
	for _, bad := range []string{
		"/api/defects?category=InvalidTrade",
		"/api/defects?overdue=maybe",
		"/api/defects?overdue=yes",
	} {
		assertAPIError(t, env.doJSON(http.MethodGet, bad, ""), http.StatusBadRequest, "bad_request")
	}

	// PATCH rejects empty category (422) and clears due_date/assignee on "".
	assertAPIError(t, env.doJSON(http.MethodPatch, "/api/defects/1", `{"category":""}`), http.StatusUnprocessableEntity, "validation_error")
	assertAPIError(t, env.doJSON(http.MethodPatch, "/api/defects/1", `{"due_date":"2026-02-29"}`), http.StatusUnprocessableEntity, "validation_error")
	patchRR := env.doJSON(http.MethodPatch, "/api/defects/1", `{"category":"Safety","assignee":"","due_date":""}`)
	if patchRR.Code != http.StatusOK {
		t.Fatalf("PATCH clear V2 fields: %d %s", patchRR.Code, patchRR.Body.String())
	}
	if err := json.Unmarshal(patchRR.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("unmarshal patch V2: %v", err)
	}
	if createResp.Defect.Category != "Safety" || createResp.Defect.Assignee != "" || createResp.Defect.DueDate != "" || createResp.Defect.Overdue {
		t.Fatalf("unexpected patched V2 defect: %+v", createResp.Defect)
	}
	if createResp.Summary.Overdue != 0 || createResp.Summary.HighOpen != 1 {
		t.Fatalf("unexpected summary after clearing due_date: %+v", createResp.Summary)
	}
}

func TestAPIExportCSVAndFormulaInjection(t *testing.T) {
	env := newAPIEnv(t)
	ctx := context.Background()
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")

	// Seed defects with formula-injection prefixes (=, +, -, @, \t, \r) and RFC 4180 special chars.
	_, err := env.repo.Create(ctx, model.Defect{
		Title:       `=HYPERLINK("http://evil","click")`,
		Location:    `+123, "East" Wing`,
		Description: "\tindented\nline2",
		Priority:    "High",
		Category:    "Safety",
		Assignee:    "@admin",
		DueDate:     yesterday,
	})
	if err != nil {
		t.Fatalf("seed 1: %v", err)
	}
	_, err = env.repo.Create(ctx, model.Defect{
		Title:       `-2+3`,
		Location:    `Normal room`,
		Description: "plain",
		Priority:    "Low",
		Category:    "General",
		Assignee:    "Bob",
	})
	if err != nil {
		t.Fatalf("seed 2: %v", err)
	}

	// Route precedence: GET /api/defects/export.csv must NOT be captured by /api/defects/{id}.
	rr := env.doJSON(http.MethodGet, "/api/defects/export.csv", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/defects/export.csv: %d %s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Fatalf("Content-Type = %q, want text/csv", ct)
	}
	if cd := rr.Header().Get("Content-Disposition"); cd != `attachment; filename="siteinspect-defects.csv"` {
		t.Fatalf("Content-Disposition = %q", cd)
	}

	rows, err := csv.NewReader(strings.NewReader(rr.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v\nbody:\n%s", err, rr.Body.String())
	}
	if len(rows) != 3 {
		t.Fatalf("CSV row count = %d, want 3 (header + 2 rows)", len(rows))
	}
	wantHeader := []string{"ID", "Title", "Location", "Category", "Priority", "Status", "Assignee", "DueDate", "Overdue", "Description", "PhotoCount", "CreatedAt", "UpdatedAt"}
	for i, h := range wantHeader {
		if rows[0][i] != h {
			t.Fatalf("header[%d] = %q, want %q (full: %v)", i, rows[0][i], h, rows[0])
		}
	}

	// Ordered id DESC: rows[1] is defect 2 (-2+3), rows[2] is defect 1 (=HYPERLINK...).
	if !strings.HasPrefix(rows[1][1], "'-2+3") {
		t.Fatalf("expected '-' formula prefix escaped, got %q", rows[1][1])
	}
	if !strings.HasPrefix(rows[2][1], "'=HYPERLINK") {
		t.Fatalf("expected '=' formula prefix escaped, got %q", rows[2][1])
	}
	if !strings.HasPrefix(rows[2][2], "'+123") {
		t.Fatalf("expected '+' formula prefix escaped, got %q", rows[2][2])
	}
	if rows[2][6] != "'@admin" {
		t.Fatalf("expected '@' formula prefix escaped, got %q", rows[2][6])
	}
	if !strings.HasPrefix(rows[2][9], "'\tindented") {
		t.Fatalf("expected tab formula prefix escaped, got %q", rows[2][9])
	}
	if rows[2][8] != "true" {
		t.Fatalf("expected overdue=true in CSV, got %q", rows[2][8])
	}

	// Filtered export.
	filteredRR := env.doJSON(http.MethodGet, "/api/defects/export.csv?category=Safety&overdue=true", "")
	if filteredRR.Code != http.StatusOK {
		t.Fatalf("filtered CSV: %d %s", filteredRR.Code, filteredRR.Body.String())
	}
	fRows, err := csv.NewReader(strings.NewReader(filteredRR.Body.String())).ReadAll()
	if err != nil || len(fRows) != 2 {
		t.Fatalf("filtered CSV rows = %d (err %v), want 2", len(fRows), err)
	}

	// Invalid filter returns 400 JSON error envelope.
	assertAPIError(t, env.doJSON(http.MethodGet, "/api/defects/export.csv?overdue=invalid", ""), http.StatusBadRequest, "bad_request")
}

func TestAPIExportPDF(t *testing.T) {
	env := newAPIEnv(t)
	ctx := context.Background()
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")

	if _, err := env.repo.Create(ctx, model.Defect{
		Title:       "Exposed conduit (zone A)",
		Location:    "Level 01",
		Description: "Needs protective sleeve",
		Priority:    "High",
		Category:    "Safety",
		Assignee:    "Bob",
		DueDate:     yesterday,
	}); err != nil {
		t.Fatalf("seed 1: %v", err)
	}
	if _, err := env.repo.Create(ctx, model.Defect{
		Title:       "Minor scuff",
		Location:    "Lobby",
		Description: "Paint touch-up",
		Priority:    "Low",
		Category:    "General",
	}); err != nil {
		t.Fatalf("seed 2: %v", err)
	}

	rr := env.doJSON(http.MethodGet, "/api/defects/export.pdf", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/defects/export.pdf: %d %s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/pdf" {
		t.Fatalf("Content-Type = %q, want application/pdf", ct)
	}
	if cd := rr.Header().Get("Content-Disposition"); cd != `attachment; filename="siteinspect-defects.pdf"` {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	if nosniff := rr.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", nosniff)
	}
	body := rr.Body.Bytes()
	if !bytes.HasPrefix(body, []byte("%PDF-1.4")) {
		t.Fatalf("expected %%PDF-1.4 prefix, got %q", string(body[:min(16, len(body))]))
	}
	if !bytes.HasSuffix(bytes.TrimSpace(body), []byte("%%EOF")) {
		t.Fatalf("expected %%%%EOF suffix")
	}
	pdfText := string(body)
	if !strings.Contains(pdfText, `Exposed conduit \(zone A\)`) || !strings.Contains(pdfText, "Minor scuff") {
		t.Fatalf("PDF missing seeded defect titles")
	}

	// Filtered export excludes non-matching defects.
	filteredRR := env.doJSON(http.MethodGet, "/api/defects/export.pdf?category=Safety&overdue=true", "")
	if filteredRR.Code != http.StatusOK {
		t.Fatalf("filtered PDF: %d %s", filteredRR.Code, filteredRR.Body.String())
	}
	fText := filteredRR.Body.String()
	if !strings.Contains(fText, `Exposed conduit \(zone A\)`) || strings.Contains(fText, "Minor scuff") {
		t.Fatalf("filtered PDF contents unexpected")
	}

	// Invalid filter returns 400 JSON error envelope.
	assertAPIError(t, env.doJSON(http.MethodGet, "/api/defects/export.pdf?overdue=invalid", ""), http.StatusBadRequest, "bad_request")
}

func TestAPIExportPDFTimezone(t *testing.T) {
	env := newAPIEnv(t)
	ctx := context.Background()

	if _, err := env.repo.Create(ctx, model.Defect{
		Title:    "Timezone check defect",
		Location: "Level 01",
		Priority: "Medium",
		Category: "General",
	}); err != nil {
		t.Fatalf("seed defect: %v", err)
	}

	// Valid IANA timezone embeds EST or EDT in GeneratedAt.
	rr := env.doJSON(http.MethodGet, "/api/defects/export.pdf?tz=America/New_York", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/defects/export.pdf?tz=America/New_York: %d %s", rr.Code, rr.Body.String())
	}
	nyLoc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	nyZone, _ := time.Now().In(nyLoc).Zone()
	nyText := rr.Body.String()
	if !strings.Contains(nyText, " "+nyZone+")") {
		t.Fatalf("expected PDF GeneratedAt to embed %q, body did not contain it", nyZone)
	}

	// Invalid, Local, overly long, or control-char tz values safely fall back to UTC.
	for _, tc := range []string{"", "Local", "local", "Invalid/Zone", strings.Repeat("A", 65), "UTC%0A"} {
		fallbackRR := env.doJSON(http.MethodGet, "/api/defects/export.pdf?tz="+tc, "")
		if fallbackRR.Code != http.StatusOK {
			t.Fatalf("fallback tz=%q status=%d: %s", tc, fallbackRR.Code, fallbackRR.Body.String())
		}
		if !strings.Contains(fallbackRR.Body.String(), " UTC)") {
			t.Fatalf("expected fallback tz=%q to embed UTC", tc)
		}
	}
}

func TestAPIPhotosUploadStreamDeleteAndDefectCleanup(t *testing.T) {
	env := newAPIEnv(t)
	ctx := context.Background()

	id1, err := env.repo.Create(ctx, model.Defect{Title: "Slab crack", Location: "L1", Priority: "High", Category: "Structural"})
	if err != nil {
		t.Fatalf("seed 1: %v", err)
	}
	id2, err := env.repo.Create(ctx, model.Defect{Title: "Pipe drip", Location: "L2", Priority: "Low", Category: "Plumbing"})
	if err != nil {
		t.Fatalf("seed 2: %v", err)
	}

	// Empty photos list returns [] (never null).
	listRR := env.doJSON(http.MethodGet, "/api/defects/1/photos", "")
	if listRR.Code != http.StatusOK || strings.Contains(listRR.Body.String(), `"photos":null`) {
		t.Fatalf("GET empty photos: %d %s", listRR.Code, listRR.Body.String())
	}
	assertAPIError(t, env.doJSON(http.MethodGet, "/api/defects/abc/photos", ""), http.StatusBadRequest, "bad_request")
	assertAPIError(t, env.doJSON(http.MethodGet, "/api/defects/999/photos", ""), http.StatusNotFound, "not_found")

	jpegBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01}
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0x00, 0x00, 0x00, 0x0D}
	webpBytes := []byte{'R', 'I', 'F', 'F', 0x24, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P', '8', ' '}

	// Upload JPEG to defect 1.
	up1 := env.doMultipart(t, "/api/defects/1/photos", "photo", "crack.jpg", jpegBytes)
	if up1.Code != http.StatusCreated {
		t.Fatalf("POST jpeg photo: %d %s", up1.Code, up1.Body.String())
	}
	assertJSONContentType(t, up1)
	if strings.Contains(up1.Body.String(), "storage_name") {
		t.Fatalf("storage_name must not be exposed in JSON: %s", up1.Body.String())
	}
	var photoResp struct {
		Photo model.Photo `json:"photo"`
	}
	if err := json.Unmarshal(up1.Body.Bytes(), &photoResp); err != nil {
		t.Fatalf("unmarshal photo resp: %v", err)
	}
	if photoResp.Photo.ID != 1 || photoResp.Photo.DefectID != int(id1) || photoResp.Photo.ContentType != "image/jpeg" ||
		photoResp.Photo.URL != "/api/defects/1/photos/1" {
		t.Fatalf("unexpected photo resp: %+v", photoResp.Photo)
	}
	if loc := up1.Header().Get("Location"); loc != "/api/defects/1/photos/1" {
		t.Fatalf("Location = %q, want /api/defects/1/photos/1", loc)
	}

	// Upload PNG to defect 1 and WebP to defect 2.
	up2 := env.doMultipart(t, "/api/defects/1/photos", "photo", "slab.png", pngBytes)
	if up2.Code != http.StatusCreated {
		t.Fatalf("POST png photo: %d %s", up2.Code, up2.Body.String())
	}
	up3 := env.doMultipart(t, "/api/defects/2/photos", "photo", "pipe.webp", webpBytes)
	if up3.Code != http.StatusCreated {
		t.Fatalf("POST webp photo: %d %s", up3.Code, up3.Body.String())
	}

	// Stream photo binary with required security headers.
	streamRR := env.doJSON(http.MethodGet, "/api/defects/1/photos/1", "")
	if streamRR.Code != http.StatusOK {
		t.Fatalf("GET photo binary: %d %s", streamRR.Code, streamRR.Body.String())
	}
	if !bytes.Equal(streamRR.Body.Bytes(), jpegBytes) {
		t.Fatalf("streamed bytes mismatch")
	}
	if ct := streamRR.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("photo Content-Type = %q, want image/jpeg", ct)
	}
	if cd := streamRR.Header().Get("Content-Disposition"); cd != "inline" {
		t.Fatalf("photo Content-Disposition = %q, want inline", cd)
	}
	if nosniff := streamRR.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", nosniff)
	}
	if cc := streamRR.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}

	// Cross-defect photo access returns 404.
	assertAPIError(t, env.doJSON(http.MethodGet, "/api/defects/2/photos/1", ""), http.StatusNotFound, "not_found")
	assertAPIError(t, env.doJSON(http.MethodDelete, "/api/defects/2/photos/1", ""), http.StatusNotFound, "not_found")

	// Reject wrong Content-Type (415), invalid MIME / empty file (422), oversized file >20 MiB (413).
	assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects/1/photos", `{}`), http.StatusUnsupportedMediaType, "unsupported_media_type")
	assertAPIError(t, env.doMultipart(t, "/api/defects/1/photos", "photo", "xss.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)), http.StatusUnprocessableEntity, "validation_error")
	assertAPIError(t, env.doMultipart(t, "/api/defects/1/photos", "photo", "empty.jpg", nil), http.StatusUnprocessableEntity, "validation_error")
	over20MB := make([]byte, 20*1024*1024+1)
	copy(over20MB, jpegBytes)
	assertAPIError(t, env.doMultipart(t, "/api/defects/1/photos", "photo", "big.jpg", over20MB), http.StatusRequestEntityTooLarge, "payload_too_large")

	// Delete single photo -> 204 and file removed from disk (2 files remain: photo 2 and photo 3).
	delPhoto := env.doJSON(http.MethodDelete, "/api/defects/1/photos/1", "")
	if delPhoto.Code != http.StatusNoContent {
		t.Fatalf("DELETE photo 1: %d %s", delPhoto.Code, delPhoto.Body.String())
	}
	entries, err := os.ReadDir(env.uploadsDir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected 2 files in uploadsDir after deleting 1 of 3, got %d (err %v)", len(entries), err)
	}

	// Delete defect 1 -> removes defect 1's remaining photo file; defect 2's file stays on disk.
	delDefect := env.doJSON(http.MethodDelete, "/api/defects/1", "")
	if delDefect.Code != http.StatusNoContent {
		t.Fatalf("DELETE defect 1: %d %s", delDefect.Code, delDefect.Body.String())
	}
	entries, err = os.ReadDir(env.uploadsDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 file left in uploadsDir after deleting defect 1, got %d (err %v)", len(entries), err)
	}
	_ = id2
}

func TestAPINotesAndAutoStatusChange(t *testing.T) {
	env := newAPIEnv(t)
	if _, err := env.repo.Create(context.Background(), model.Defect{Title: "Loose duct", Location: "Mech 2", Priority: "Medium", Category: "HVAC"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	// Empty notes list returns [] (never null).
	rr := env.doJSON(http.MethodGet, "/api/defects/1/notes", "")
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), `"notes":null`) {
		t.Fatalf("GET empty notes: %d %s", rr.Code, rr.Body.String())
	}
	assertAPIError(t, env.doJSON(http.MethodGet, "/api/defects/999/notes", ""), http.StatusNotFound, "not_found")
	assertAPIError(t, env.doJSON(http.MethodGet, "/api/defects/abc/notes", ""), http.StatusBadRequest, "bad_request")

	// Create note with omitted author -> defaults to "Inspector".
	n1RR := env.doJSON(http.MethodPost, "/api/defects/1/notes", `{"body":"Checked hanger brackets"}`)
	if n1RR.Code != http.StatusCreated {
		t.Fatalf("POST note 1: %d %s", n1RR.Code, n1RR.Body.String())
	}
	var noteResp struct {
		Note model.Note `json:"note"`
	}
	if err := json.Unmarshal(n1RR.Body.Bytes(), &noteResp); err != nil {
		t.Fatalf("unmarshal note 1: %v", err)
	}
	if noteResp.Note.Author != "Inspector" || noteResp.Note.Kind != "comment" || noteResp.Note.Body != "Checked hanger brackets" {
		t.Fatalf("unexpected note 1: %+v", noteResp.Note)
	}

	// Unknown JSON field -> 400; blank body or too-long author -> 422; missing defect -> 404.
	assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects/1/notes", `{"body":"hi","extra":1}`), http.StatusBadRequest, "bad_request")
	assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects/1/notes", `{"body":"   "}`), http.StatusUnprocessableEntity, "validation_error")
	assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects/1/notes", `{"body":"`+strings.Repeat("a", 1001)+`"}`), http.StatusUnprocessableEntity, "validation_error")
	assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects/999/notes", `{"body":"hi"}`), http.StatusNotFound, "not_found")

	// PATCH changing status appends a status_change audit note; PATCH with same status does not.
	if rec := env.doJSON(http.MethodPatch, "/api/defects/1", `{"status":"In progress"}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH status: %d %s", rec.Code, rec.Body.String())
	}
	if rec := env.doJSON(http.MethodPatch, "/api/defects/1", `{"status":"In progress"}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH same status: %d %s", rec.Code, rec.Body.String())
	}

	listRR := env.doJSON(http.MethodGet, "/api/defects/1/notes", "")
	if listRR.Code != http.StatusOK {
		t.Fatalf("GET notes: %d %s", listRR.Code, listRR.Body.String())
	}
	var notesResp struct {
		Notes []model.Note `json:"notes"`
	}
	if err := json.Unmarshal(listRR.Body.Bytes(), &notesResp); err != nil {
		t.Fatalf("unmarshal notes: %v", err)
	}
	if len(notesResp.Notes) != 2 {
		t.Fatalf("expected 2 notes (1 comment + 1 status_change), got %d: %+v", len(notesResp.Notes), notesResp.Notes)
	}
	if notesResp.Notes[0].Kind != "comment" || notesResp.Notes[1].Kind != "status_change" {
		t.Fatalf("unexpected notes order/kinds: %+v", notesResp.Notes)
	}
}

func (e *apiEnv) doMultipartWithFields(t *testing.T, target string, fields map[string]string, fileField, filename string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatalf("WriteField(%s): %v", k, err)
		}
	}
	if fileField != "" {
		part, err := mw.CreateFormFile(fileField, filename)
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatalf("write multipart data: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://example.com"+target, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Origin", "http://example.com")
	req.Header.Set("X-CSRF-Token", e.cookie.Value)
	req.AddCookie(e.cookie)
	if e.sessionCookie != nil {
		req.AddCookie(e.sessionCookie)
	}
	rr := httptest.NewRecorder()
	e.handler.ServeHTTP(rr, req)
	return rr
}

func makeFloorPlanPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{R: 235, G: 240, B: 245, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, bg)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	return buf.Bytes()
}

func makeFloorPlanPDF() []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 5)
	offsets[1] = buf.Len()
	buf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	offsets[2] = buf.Len()
	buf.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	offsets[3] = buf.Len()
	buf.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 150] /Contents 4 0 R >>\nendobj\n")
	stream := "0.1 0.2 0.4 RG 2 w 15 15 170 120 re S\n"
	offsets[4] = buf.Len()
	fmt.Fprintf(&buf, "4 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", len(stream), stream)
	xrefPos := buf.Len()
	buf.WriteString("xref\n0 5\n0000000000 65535 f \n")
	for i := 1; i <= 4; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 5 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefPos)
	return buf.Bytes()
}

func TestAPIFloorPlansAndDefectPinning(t *testing.T) {
	t.Run("upload PNG and PDF floor plans, stream images, pin/move/unpin, and delete", func(t *testing.T) {
		env := newAPIEnv(t)

		// Empty floor plans list returns [] (never null).
		emptyRR := env.doJSON(http.MethodGet, "/api/floor-plans", "")
		if emptyRR.Code != http.StatusOK || strings.Contains(emptyRR.Body.String(), `"floor_plans":null`) {
			t.Fatalf("GET empty floor plans: %d %s", emptyRR.Code, emptyRR.Body.String())
		}

		// Upload PNG floor plan.
		pngBytes := makeFloorPlanPNG(t, 160, 120)
		upPNG := env.doMultipartWithFields(t, "/api/floor-plans", map[string]string{
			"name":  "Ground Floor",
			"level": "Level 00",
		}, "file", "ground.png", pngBytes)
		if upPNG.Code != http.StatusCreated {
			t.Fatalf("POST PNG floor plan: %d %s", upPNG.Code, upPNG.Body.String())
		}
		assertJSONContentType(t, upPNG)
		if strings.Contains(upPNG.Body.String(), "storage_name") {
			t.Fatalf("storage_name must not be exposed: %s", upPNG.Body.String())
		}
		var fpResp struct {
			FloorPlan model.FloorPlan `json:"floor_plan"`
		}
		if err := json.Unmarshal(upPNG.Body.Bytes(), &fpResp); err != nil {
			t.Fatalf("unmarshal png floor plan: %v", err)
		}
		fp1 := fpResp.FloorPlan
		if fp1.ID != 1 || fp1.SourceType != "image" || fp1.ContentType != "image/png" || fp1.Width != 160 || fp1.Height != 120 || fp1.ImageURL != "/api/floor-plans/1/image" {
			t.Fatalf("unexpected png floor plan: %+v", fp1)
		}

		// Upload real minimal PDF floor plan -> converted to PNG.
		upPDF := env.doMultipartWithFields(t, "/api/floor-plans", map[string]string{
			"name":  "Level 2 Structural",
			"level": "Level 02",
		}, "file", "level2.pdf", makeFloorPlanPDF())
		if upPDF.Code != http.StatusCreated {
			t.Fatalf("POST PDF floor plan: %d %s", upPDF.Code, upPDF.Body.String())
		}
		if err := json.Unmarshal(upPDF.Body.Bytes(), &fpResp); err != nil {
			t.Fatalf("unmarshal pdf floor plan: %v", err)
		}
		fp2 := fpResp.FloorPlan
		if fp2.ID != 2 || fp2.SourceType != "pdf" || fp2.ContentType != "image/png" || fp2.Width <= 0 || fp2.Height <= 0 || fp2.ImageURL != "/api/floor-plans/2/image" {
			t.Fatalf("unexpected pdf floor plan: %+v", fp2)
		}

		// Stream converted PDF floor plan image with security headers.
		imgRR := env.doJSON(http.MethodGet, fp2.ImageURL, "")
		if imgRR.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", fp2.ImageURL, imgRR.Code, imgRR.Body.String())
		}
		if ct := imgRR.Header().Get("Content-Type"); ct != "image/png" {
			t.Fatalf("Content-Type = %q, want image/png", ct)
		}
		if nosniff := imgRR.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
			t.Fatalf("X-Content-Type-Options = %q, want nosniff", nosniff)
		}
		if len(imgRR.Body.Bytes()) < 8 || !bytes.Equal(imgRR.Body.Bytes()[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}) {
			t.Fatalf("streamed PDF floor plan image is not valid PNG")
		}

		// Create defect pinned to fp1 via POST /api/defects.
		createRR := env.doJSON(http.MethodPost, "/api/defects", `{"title":"Slab crack","location":"Level 00","priority":"High","floor_plan_id":1,"pin_x":0.25,"pin_y":0.75}`)
		if createRR.Code != http.StatusCreated {
			t.Fatalf("POST pinned defect: %d %s", createRR.Code, createRR.Body.String())
		}
		var defectResp struct {
			Defect model.Defect `json:"defect"`
		}
		if err := json.Unmarshal(createRR.Body.Bytes(), &defectResp); err != nil {
			t.Fatalf("unmarshal created defect: %v", err)
		}
		if defectResp.Defect.FloorPlanID != 1 || defectResp.Defect.PinX != 0.25 || defectResp.Defect.PinY != 0.75 {
			t.Fatalf("unexpected created pinned defect: %+v", defectResp.Defect)
		}

		// Move pin to fp2 via PUT /api/defects/1/pin.
		putRR := env.doJSON(http.MethodPut, "/api/defects/1/pin", `{"floor_plan_id":2,"pin_x":0.6,"pin_y":0.4}`)
		if putRR.Code != http.StatusOK {
			t.Fatalf("PUT pin: %d %s", putRR.Code, putRR.Body.String())
		}
		if err := json.Unmarshal(putRR.Body.Bytes(), &defectResp); err != nil {
			t.Fatalf("unmarshal put pin: %v", err)
		}
		if defectResp.Defect.FloorPlanID != 2 || defectResp.Defect.PinX != 0.6 || defectResp.Defect.PinY != 0.4 {
			t.Fatalf("unexpected moved pin: %+v", defectResp.Defect)
		}

		// Delete fp2 -> 204 and clears defect 1's pin.
		delRR := env.doJSON(http.MethodDelete, "/api/floor-plans/2", "")
		if delRR.Code != http.StatusNoContent {
			t.Fatalf("DELETE floor plan 2: %d %s", delRR.Code, delRR.Body.String())
		}
		getDefectRR := env.doJSON(http.MethodGet, "/api/defects/1", "")
		if getDefectRR.Code != http.StatusOK {
			t.Fatalf("GET defect 1 after plan delete: %d %s", getDefectRR.Code, getDefectRR.Body.String())
		}
		var defectAfterResp struct {
			Defect model.Defect `json:"defect"`
		}
		if err := json.Unmarshal(getDefectRR.Body.Bytes(), &defectAfterResp); err != nil {
			t.Fatalf("unmarshal defect 1: %v", err)
		}
		if defectAfterResp.Defect.FloorPlanID != 0 || defectAfterResp.Defect.PinX != 0 || defectAfterResp.Defect.PinY != 0 {
			t.Fatalf("expected pin cleared after deleting floor plan 2, got %+v", defectAfterResp.Defect)
		}

		// Re-pin via PATCH and unpin via PUT floor_plan_id=0.
		patchRR := env.doJSON(http.MethodPatch, "/api/defects/1", `{"floor_plan_id":1,"pin_x":0.5,"pin_y":0.5}`)
		if patchRR.Code != http.StatusOK {
			t.Fatalf("PATCH pin: %d %s", patchRR.Code, patchRR.Body.String())
		}
		unpinRR := env.doJSON(http.MethodPut, "/api/defects/1/pin", `{"floor_plan_id":0,"pin_x":0,"pin_y":0}`)
		if unpinRR.Code != http.StatusOK {
			t.Fatalf("PUT unpin: %d %s", unpinRR.Code, unpinRR.Body.String())
		}
		var unpinResp struct {
			Defect model.Defect `json:"defect"`
		}
		if err := json.Unmarshal(unpinRR.Body.Bytes(), &unpinResp); err != nil {
			t.Fatalf("unmarshal unpin: %v", err)
		}
		if unpinResp.Defect.FloorPlanID != 0 || unpinResp.Defect.PinX != 0 || unpinResp.Defect.PinY != 0 {
			t.Fatalf("expected unpinned defect, got %+v", unpinResp.Defect)
		}
	})

	t.Run("validation, not found, and CSRF protection", func(t *testing.T) {
		env := newAPIEnv(t)
		ctx := context.Background()
		if _, err := env.repo.Create(ctx, model.Defect{Title: "Defect 1", Location: "L1", Priority: "High"}); err != nil {
			t.Fatalf("seed 1: %v", err)
		}
		up := env.doMultipartWithFields(t, "/api/floor-plans", map[string]string{"name": "Plan A"}, "file", "a.png", makeFloorPlanPNG(t, 40, 40))
		if up.Code != http.StatusCreated {
			t.Fatalf("seed floor plan: %d %s", up.Code, up.Body.String())
		}

		// Missing CSRF on PUT /api/defects/1/pin -> 403.
		req := httptest.NewRequest(http.MethodPut, "http://example.com/api/defects/1/pin", strings.NewReader(`{"floor_plan_id":1,"pin_x":0.5,"pin_y":0.5}`))
		req.Header.Set("Origin", "http://example.com")
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(env.cookie)
		req.AddCookie(env.sessionCookie)
		csrfRR := httptest.NewRecorder()
		env.handler.ServeHTTP(csrfRR, req)
		assertAPIError(t, csrfRR, http.StatusForbidden, "forbidden")

		// Invalid pin coordinates -> 422.
		assertAPIError(t, env.doJSON(http.MethodPut, "/api/defects/1/pin", `{"floor_plan_id":1,"pin_x":1.2,"pin_y":0.5}`), http.StatusUnprocessableEntity, "validation_error")
		assertAPIError(t, env.doJSON(http.MethodPut, "/api/defects/1/pin", `{"floor_plan_id":1,"pin_x":0.5,"pin_y":-0.1}`), http.StatusUnprocessableEntity, "validation_error")

		// Missing defect or floor plan -> 404.
		assertAPIError(t, env.doJSON(http.MethodPut, "/api/defects/999/pin", `{"floor_plan_id":1,"pin_x":0.5,"pin_y":0.5}`), http.StatusNotFound, "not_found")
		assertAPIError(t, env.doJSON(http.MethodPut, "/api/defects/1/pin", `{"floor_plan_id":999,"pin_x":0.5,"pin_y":0.5}`), http.StatusNotFound, "not_found")
		assertAPIError(t, env.doJSON(http.MethodGet, "/api/floor-plans/999/image", ""), http.StatusNotFound, "not_found")
		assertAPIError(t, env.doJSON(http.MethodDelete, "/api/floor-plans/999", ""), http.StatusNotFound, "not_found")

		// Invalid floor plan upload (missing name / invalid file type) -> 422.
		assertAPIError(t, env.doMultipartWithFields(t, "/api/floor-plans", map[string]string{"name": ""}, "file", "a.png", makeFloorPlanPNG(t, 20, 20)), http.StatusUnprocessableEntity, "validation_error")
		assertAPIError(t, env.doMultipartWithFields(t, "/api/floor-plans", map[string]string{"name": "Bad"}, "file", "bad.txt", []byte("not an image")), http.StatusUnprocessableEntity, "validation_error")
	})
}

func TestAPILocationFilterAndLocationsList(t *testing.T) {
	env := newAPIEnv(t)

	// Empty state must include "locations":[] (never null).
	emptyRR := env.doJSON(http.MethodGet, "/api/defects", "")
	if emptyRR.Code != http.StatusOK {
		t.Fatalf("GET /api/defects empty: %d %s", emptyRR.Code, emptyRR.Body.String())
	}
	if strings.Contains(emptyRR.Body.String(), `"locations":null`) {
		t.Fatalf("expected non-null empty locations array, got %s", emptyRR.Body.String())
	}
	var resp struct {
		Defects   []model.Defect `json:"defects"`
		Locations []string       `json:"locations"`
		Summary   model.Summary  `json:"summary"`
	}
	if err := json.Unmarshal(emptyRR.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal empty response: %v", err)
	}
	if resp.Locations == nil || len(resp.Locations) != 0 {
		t.Fatalf("expected empty non-nil locations, got %#v", resp.Locations)
	}

	// Seed defects across multiple locations (including case variant).
	ctx := context.Background()
	id1, err := env.repo.Create(ctx, model.Defect{
		Title:    "Column crack",
		Location: "Level 01",
		Category: "Structural",
		Priority: "High",
	})
	if err != nil {
		t.Fatalf("seed 1: %v", err)
	}
	id2, err := env.repo.Create(ctx, model.Defect{
		Title:    "Switch plate loose",
		Location: "level 01",
		Category: "Electrical",
		Priority: "Low",
	})
	if err != nil {
		t.Fatalf("seed 2: %v", err)
	}
	resolved := "Resolved"
	if _, err := env.repo.Update(ctx, int(id2), model.DefectUpdate{Status: &resolved}); err != nil {
		t.Fatalf("resolve 2: %v", err)
	}
	_, err = env.repo.Create(ctx, model.Defect{
		Title:    "Duct rattle",
		Location: "Level 02",
		Category: "HVAC",
		Priority: "Medium",
	})
	if err != nil {
		t.Fatalf("seed 3: %v", err)
	}
	_, err = env.repo.Create(ctx, model.Defect{
		Title:    "Flashing gap",
		Location: "Roof",
		Category: "Structural",
		Priority: "High",
	})
	if err != nil {
		t.Fatalf("seed 4: %v", err)
	}

	wantLocs := []string{"Level 01", "Level 02", "Roof"}
	checkLocs := func(t *testing.T, got []string) {
		t.Helper()
		if len(got) != len(wantLocs) {
			t.Fatalf("locations = %v, want %v", got, wantLocs)
		}
		for i := range wantLocs {
			if got[i] != wantLocs[i] {
				t.Fatalf("locations[%d] = %q, want %q (full: %v)", i, got[i], wantLocs[i], got)
			}
		}
	}

	// Unfiltered GET returns all 4 defects and sorted distinct locations.
	allRR := env.doJSON(http.MethodGet, "/api/defects", "")
	if allRR.Code != http.StatusOK {
		t.Fatalf("GET /api/defects: %d %s", allRR.Code, allRR.Body.String())
	}
	if err := json.Unmarshal(allRR.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal all: %v", err)
	}
	if len(resp.Defects) != 4 {
		t.Fatalf("len(defects) = %d, want 4", len(resp.Defects))
	}
	checkLocs(t, resp.Locations)

	// Filtering by ?location=Level+01 returns only Level 01 defects (case-insensitive)
	// while still returning all 3 locations in "locations".
	locRR := env.doJSON(http.MethodGet, "/api/defects?location="+url.QueryEscape("Level 01"), "")
	if locRR.Code != http.StatusOK {
		t.Fatalf("GET location=Level 01: %d %s", locRR.Code, locRR.Body.String())
	}
	if err := json.Unmarshal(locRR.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal location filter: %v", err)
	}
	if len(resp.Defects) != 2 {
		t.Fatalf("len(defects) = %d, want 2 (got %+v)", len(resp.Defects), resp.Defects)
	}
	checkLocs(t, resp.Locations)

	// Combined filter: location + status + priority + category + q.
	comboPath := "/api/defects?location=" + url.QueryEscape("  level 01  ") + "&status=Open&priority=High&category=Structural&q=crack"
	comboRR := env.doJSON(http.MethodGet, comboPath, "")
	if comboRR.Code != http.StatusOK {
		t.Fatalf("GET combined: %d %s", comboRR.Code, comboRR.Body.String())
	}
	if err := json.Unmarshal(comboRR.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal combined: %v", err)
	}
	if len(resp.Defects) != 1 || resp.Defects[0].ID != int(id1) {
		t.Fatalf("combined filter got %+v, want only id %d", resp.Defects, id1)
	}
	checkLocs(t, resp.Locations)

	// CSV export respects ?location= filter.
	csvRR := env.doJSON(http.MethodGet, "/api/defects/export.csv?location="+url.QueryEscape("Level 01"), "")
	if csvRR.Code != http.StatusOK {
		t.Fatalf("GET export.csv?location=Level 01: %d %s", csvRR.Code, csvRR.Body.String())
	}
	csvRows, err := csv.NewReader(strings.NewReader(csvRR.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(csvRows) != 3 {
		t.Fatalf("CSV rows = %d, want 3 (header + 2 Level 01 defects)", len(csvRows))
	}

	// Invalid ?location= parameter -> 400 bad_request.
	assertAPIError(t, env.doJSON(http.MethodGet, "/api/defects?location="+strings.Repeat("a", 161), ""), http.StatusBadRequest, "bad_request")
	assertAPIError(t, env.doJSON(http.MethodGet, "/api/defects?location=bad%00loc", ""), http.StatusBadRequest, "bad_request")
}

func TestAPIPaginationAndSorting(t *testing.T) {
	env := newAPIEnv(t)
	ctx := context.Background()

	// Seed 5 defects with distinct priorities, statuses, and due dates.
	d1, err := env.repo.Create(ctx, model.Defect{Title: "First item", Location: "L1", Priority: "Low", DueDate: "2026-06-15"})
	if err != nil {
		t.Fatalf("seed d1: %v", err)
	}
	resolved := "Resolved"
	if _, err := env.repo.Update(ctx, int(d1), model.DefectUpdate{Status: &resolved}); err != nil {
		t.Fatalf("update d1: %v", err)
	}
	d2, err := env.repo.Create(ctx, model.Defect{Title: "Second item", Location: "L1", Priority: "High", DueDate: ""})
	if err != nil {
		t.Fatalf("seed d2: %v", err)
	}
	inProg := "In progress"
	if _, err := env.repo.Update(ctx, int(d2), model.DefectUpdate{Status: &inProg}); err != nil {
		t.Fatalf("update d2: %v", err)
	}
	d3, err := env.repo.Create(ctx, model.Defect{Title: "Third item", Location: "L1", Priority: "Medium", DueDate: "2026-02-01"})
	if err != nil {
		t.Fatalf("seed d3: %v", err)
	}
	review := "Ready for review"
	if _, err := env.repo.Update(ctx, int(d3), model.DefectUpdate{Status: &review}); err != nil {
		t.Fatalf("update d3: %v", err)
	}
	d4, err := env.repo.Create(ctx, model.Defect{Title: "Fourth item", Location: "L1", Priority: "High", DueDate: "2026-04-01"})
	if err != nil {
		t.Fatalf("seed d4: %v", err)
	}
	d5, err := env.repo.Create(ctx, model.Defect{Title: "Fifth item", Location: "L2", Priority: "Medium", DueDate: ""})
	if err != nil {
		t.Fatalf("seed d5: %v", err)
	}

	type listResponse struct {
		Defects    []model.Defect `json:"defects"`
		TotalCount int            `json:"total_count"`
		Limit      int            `json:"limit"`
		Offset     int            `json:"offset"`
		HasMore    bool           `json:"has_more"`
	}

	// Default pagination metadata.
	rr := env.doJSON(http.MethodGet, "/api/defects", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/defects: %d %s", rr.Code, rr.Body.String())
	}
	var resp listResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.TotalCount != 5 || resp.Limit != 100 || resp.Offset != 0 || resp.HasMore {
		t.Fatalf("unexpected default pagination: %+v", resp)
	}

	// Paginated pages with limit=2 and sort=oldest.
	p1 := env.doJSON(http.MethodGet, "/api/defects?sort=oldest&limit=2&offset=0", "")
	if p1.Code != http.StatusOK {
		t.Fatalf("page 1: %d %s", p1.Code, p1.Body.String())
	}
	if err := json.Unmarshal(p1.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal page 1: %v", err)
	}
	if len(resp.Defects) != 2 || resp.TotalCount != 5 || resp.Limit != 2 || resp.Offset != 0 || !resp.HasMore ||
		resp.Defects[0].ID != int(d1) || resp.Defects[1].ID != int(d2) {
		t.Fatalf("unexpected page 1: %+v", resp)
	}

	p2 := env.doJSON(http.MethodGet, "/api/defects?sort=oldest&limit=2&offset=2", "")
	if err := json.Unmarshal(p2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal page 2: %v", err)
	}
	if len(resp.Defects) != 2 || resp.TotalCount != 5 || resp.Limit != 2 || resp.Offset != 2 || !resp.HasMore ||
		resp.Defects[0].ID != int(d3) || resp.Defects[1].ID != int(d4) {
		t.Fatalf("unexpected page 2: %+v", resp)
	}

	p3 := env.doJSON(http.MethodGet, "/api/defects?sort=oldest&limit=2&offset=4", "")
	if err := json.Unmarshal(p3.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal page 3: %v", err)
	}
	if len(resp.Defects) != 1 || resp.TotalCount != 5 || resp.Limit != 2 || resp.Offset != 4 || resp.HasMore ||
		resp.Defects[0].ID != int(d5) {
		t.Fatalf("unexpected page 3: %+v", resp)
	}

	// Filtered pagination reports filtered total_count.
	filtered := env.doJSON(http.MethodGet, "/api/defects?location=L1&limit=2&offset=0", "")
	if err := json.Unmarshal(filtered.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal filtered: %v", err)
	}
	if len(resp.Defects) != 2 || resp.TotalCount != 4 || !resp.HasMore {
		t.Fatalf("unexpected filtered pagination: %+v", resp)
	}

	// Verify all 5 sort modes.
	checkSort := func(mode string, wantIDs ...int64) {
		t.Helper()
		rec := env.doJSON(http.MethodGet, "/api/defects?sort="+url.QueryEscape(mode), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("sort=%s: %d %s", mode, rec.Code, rec.Body.String())
		}
		var out listResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("unmarshal sort=%s: %v", mode, err)
		}
		if len(out.Defects) != len(wantIDs) {
			t.Fatalf("sort=%s len=%d, want %d", mode, len(out.Defects), len(wantIDs))
		}
		for i, want := range wantIDs {
			if int64(out.Defects[i].ID) != want {
				t.Fatalf("sort=%s [%d]=%d, want %d", mode, i, out.Defects[i].ID, want)
			}
		}
	}
	checkSort("newest", d5, d4, d3, d2, d1)
	checkSort("oldest", d1, d2, d3, d4, d5)
	checkSort("due_asc", d3, d4, d1, d5, d2)
	checkSort("priority_desc", d4, d2, d5, d3, d1)
	checkSort("status", d5, d4, d2, d3, d1)

	// Invalid sort, limit, and offset -> 400 bad_request.
	for _, bad := range []string{
		"/api/defects?sort=invalid",
		"/api/defects?sort=NEWEST",
		"/api/defects?limit=0",
		"/api/defects?limit=-5",
		"/api/defects?limit=501",
		"/api/defects?limit=abc",
		"/api/defects?offset=-1",
		"/api/defects?offset=xyz",
	} {
		assertAPIError(t, env.doJSON(http.MethodGet, bad, ""), http.StatusBadRequest, "bad_request")
	}
}

func TestAPIExportsExceed200ItemsAndBatchPDF(t *testing.T) {
	env := newAPIEnv(t)
	ctx := context.Background()

	// Seed 205 defects so exports must exceed the legacy 200 cap.
	for i := 1; i <= 205; i++ {
		id, err := env.repo.Create(ctx, model.Defect{
			Title:       fmt.Sprintf("Defect item %03d", i),
			Location:    "Zone A",
			Description: "Batch export verification",
			Priority:    "Medium",
		})
		if err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
		if i == 1 || i == 205 {
			if _, err := env.repo.CreateNote(ctx, model.Note{
				DefectID: int(id),
				Kind:     "comment",
				Author:   "Inspector",
				Body:     fmt.Sprintf("Note on %03d", i),
			}); err != nil {
				t.Fatalf("seed note %d: %v", i, err)
			}
		}
	}
	// Upload real PNG photos to defect 1 and defect 205 so PDF batch photo loading is exercised.
	pngBytes := makeFloorPlanPNG(t, 16, 16)
	if up := env.doMultipart(t, "/api/defects/1/photos", "photo", "first.png", pngBytes); up.Code != http.StatusCreated {
		t.Fatalf("upload photo 1: %d %s", up.Code, up.Body.String())
	}
	if up := env.doMultipart(t, "/api/defects/205/photos", "photo", "last.png", pngBytes); up.Code != http.StatusCreated {
		t.Fatalf("upload photo 205: %d %s", up.Code, up.Body.String())
	}

	// Default /api/defects returns 100 items with has_more=true and total_count=205.
	listRR := env.doJSON(http.MethodGet, "/api/defects", "")
	if listRR.Code != http.StatusOK {
		t.Fatalf("GET /api/defects: %d %s", listRR.Code, listRR.Body.String())
	}
	var listResp struct {
		Defects    []model.Defect `json:"defects"`
		TotalCount int            `json:"total_count"`
		Limit      int            `json:"limit"`
		Offset     int            `json:"offset"`
		HasMore    bool           `json:"has_more"`
	}
	if err := json.Unmarshal(listRR.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if len(listResp.Defects) != 100 || listResp.TotalCount != 205 || listResp.Limit != 100 || !listResp.HasMore {
		t.Fatalf("unexpected default list over 205 items: len=%d total=%d limit=%d has_more=%v",
			len(listResp.Defects), listResp.TotalCount, listResp.Limit, listResp.HasMore)
	}

	// CSV export includes all 205 defects (206 rows including header) without truncation headers.
	csvRR := env.doJSON(http.MethodGet, "/api/defects/export.csv", "")
	if csvRR.Code != http.StatusOK {
		t.Fatalf("GET export.csv: %d %s", csvRR.Code, csvRR.Body.String())
	}
	if got := csvRR.Header().Get("X-Export-Truncated"); got != "" {
		t.Fatalf("unexpected X-Export-Truncated on 205-item CSV: %q", got)
	}
	csvRows, err := csv.NewReader(strings.NewReader(csvRR.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(csvRows) != 206 {
		t.Fatalf("CSV rows = %d, want 206 (header + 205 defects)", len(csvRows))
	}

	// PDF export includes all 205 defects (both oldest 001 and newest 205) and embedded photos.
	pdfRR := env.doJSON(http.MethodGet, "/api/defects/export.pdf", "")
	if pdfRR.Code != http.StatusOK {
		t.Fatalf("GET export.pdf: %d %s", pdfRR.Code, pdfRR.Body.String())
	}
	if got := pdfRR.Header().Get("X-Export-Truncated"); got != "" {
		t.Fatalf("unexpected X-Export-Truncated on 205-item PDF: %q", got)
	}
	pdfText := pdfRR.Body.String()
	for _, want := range []string{"Defect item 001", "Defect item 205", "TOTAL", "(205)", "Notes: 1", "/Im1 Do", "/Im2 Do"} {
		if !strings.Contains(pdfText, want) {
			t.Fatalf("PDF export missing %q", want)
		}
	}
}

func TestAPIExportTruncationHeadersAndSummary(t *testing.T) {
	env := newAPIEnv(t)
	ctx := context.Background()

	// Seed 2003 defects to exceed the 2000-row export safety limit.
	for i := 1; i <= 2003; i++ {
		if _, err := env.repo.Create(ctx, model.Defect{
			Title:    fmt.Sprintf("Defect %04d", i),
			Location: "Zone A",
			Priority: "Medium",
		}); err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
	}

	csvRR := env.doJSON(http.MethodGet, "/api/defects/export.csv", "")
	if csvRR.Code != http.StatusOK {
		t.Fatalf("GET export.csv: %d %s", csvRR.Code, csvRR.Body.String())
	}
	if got := csvRR.Header().Get("X-Export-Truncated"); got != "true" {
		t.Fatalf("CSV X-Export-Truncated = %q, want true", got)
	}
	if got := csvRR.Header().Get("X-Export-Total"); got != "2003" {
		t.Fatalf("CSV X-Export-Total = %q, want 2003", got)
	}
	csvRows, err := csv.NewReader(strings.NewReader(csvRR.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(csvRows) != 2001 {
		t.Fatalf("CSV rows = %d, want 2001 (header + 2000 defects)", len(csvRows))
	}

	pdfRR := env.doJSON(http.MethodGet, "/api/defects/export.pdf", "")
	if pdfRR.Code != http.StatusOK {
		t.Fatalf("GET export.pdf: %d %s", pdfRR.Code, pdfRR.Body.String())
	}
	if got := pdfRR.Header().Get("X-Export-Truncated"); got != "true" {
		t.Fatalf("PDF X-Export-Truncated = %q, want true", got)
	}
	if got := pdfRR.Header().Get("X-Export-Total"); got != "2003" {
		t.Fatalf("PDF X-Export-Total = %q, want 2003", got)
	}
	pdfText := pdfRR.Body.String()
	for _, want := range []string{"Showing latest", "2000 of 2003"} {
		if !strings.Contains(pdfText, want) {
			t.Fatalf("PDF export missing truncation text %q", want)
		}
	}

	reportRR := env.doJSON(http.MethodGet, "/reports/print", "")
	if reportRR.Code != http.StatusOK {
		t.Fatalf("GET /reports/print: %d %s", reportRR.Code, reportRR.Body.String())
	}
	if !strings.Contains(reportRR.Body.String(), "Showing latest 2000 of 2003 matching defects") {
		t.Fatalf("HTML report missing truncation summary")
	}
}

func TestAPIIdempotencyKeyPreventsDuplicates(t *testing.T) {
	env := newAPIEnv(t)

	doJSONWithIdempotency := func(method, target, body, key string) *httptest.ResponseRecorder {
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, "http://example.com"+target, reader)
		req.Header.Set("Origin", "http://example.com")
		req.AddCookie(env.cookie)
		if env.sessionCookie != nil {
			req.AddCookie(env.sessionCookie)
		}
		req.Header.Set("X-CSRF-Token", env.cookie.Value)
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("X-Idempotency-Key", key)
		}
		rr := httptest.NewRecorder()
		env.handler.ServeHTTP(rr, req)
		return rr
	}

	doMultipartWithIdempotency := func(target, filename string, data []byte, key string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, err := mw.CreateFormFile("photo", filename)
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatalf("write multipart data: %v", err)
		}
		if err := mw.Close(); err != nil {
			t.Fatalf("close multipart writer: %v", err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://example.com"+target, &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Origin", "http://example.com")
		req.Header.Set("X-CSRF-Token", env.cookie.Value)
		req.AddCookie(env.cookie)
		if env.sessionCookie != nil {
			req.AddCookie(env.sessionCookie)
		}
		if key != "" {
			req.Header.Set("X-Idempotency-Key", key)
		}
		rr := httptest.NewRecorder()
		env.handler.ServeHTTP(rr, req)
		return rr
	}

	// 1. Validation error (422) must NOT be cached; a subsequent valid request with the same key succeeds.
	badRR := doJSONWithIdempotency(http.MethodPost, "/api/defects", `{"title":"","location":"Zone A","priority":"High"}`, "defect-key-1")
	assertAPIError(t, badRR, http.StatusUnprocessableEntity, "validation_error")

	// 2. Two POST /api/defects calls with the same X-Idempotency-Key return 201 and the same defect ID.
	defectBody := `{"title":"Cracked slab","location":"Zone A","priority":"High"}`
	d1 := doJSONWithIdempotency(http.MethodPost, "/api/defects", defectBody, "defect-key-1")
	if d1.Code != http.StatusCreated {
		t.Fatalf("first POST /api/defects = %d %s", d1.Code, d1.Body.String())
	}
	if got := d1.Header().Get("X-Idempotent-Replay"); got != "" {
		t.Fatalf("unexpected X-Idempotent-Replay on first call: %q", got)
	}
	var resp1 struct {
		Defect model.Defect `json:"defect"`
	}
	if err := json.Unmarshal(d1.Body.Bytes(), &resp1); err != nil {
		t.Fatalf("unmarshal first defect: %v", err)
	}

	d2 := doJSONWithIdempotency(http.MethodPost, "/api/defects", defectBody, "defect-key-1")
	if d2.Code != http.StatusCreated {
		t.Fatalf("second POST /api/defects = %d %s", d2.Code, d2.Body.String())
	}
	if got := d2.Header().Get("X-Idempotent-Replay"); got != "true" {
		t.Fatalf("X-Idempotent-Replay = %q, want true", got)
	}
	if got, want := d2.Header().Get("Location"), d1.Header().Get("Location"); got != want || got == "" {
		t.Fatalf("replay Location = %q, want %q", got, want)
	}
	assertJSONContentType(t, d2)
	var resp2 struct {
		Defect model.Defect `json:"defect"`
	}
	if err := json.Unmarshal(d2.Body.Bytes(), &resp2); err != nil {
		t.Fatalf("unmarshal second defect: %v", err)
	}
	if resp2.Defect.ID != resp1.Defect.ID {
		t.Fatalf("replayed defect ID = %d, want %d", resp2.Defect.ID, resp1.Defect.ID)
	}

	// Verify only 1 defect exists in the project.
	listRR := env.doJSON(http.MethodGet, "/api/defects", "")
	if listRR.Code != http.StatusOK {
		t.Fatalf("GET /api/defects: %d %s", listRR.Code, listRR.Body.String())
	}
	var listResp struct {
		Defects    []model.Defect `json:"defects"`
		TotalCount int            `json:"total_count"`
	}
	if err := json.Unmarshal(listRR.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal defect list: %v", err)
	}
	if listResp.TotalCount != 1 || len(listResp.Defects) != 1 {
		t.Fatalf("defect count = %d (len %d), want 1", listResp.TotalCount, len(listResp.Defects))
	}

	// 3. A different X-Idempotency-Key creates a new defect normally.
	d3 := doJSONWithIdempotency(http.MethodPost, "/api/defects", `{"title":"Leaking valve","location":"Zone B","priority":"Medium"}`, "defect-key-2")
	if d3.Code != http.StatusCreated {
		t.Fatalf("POST /api/defects with new key = %d %s", d3.Code, d3.Body.String())
	}
	if got := d3.Header().Get("X-Idempotent-Replay"); got != "" {
		t.Fatalf("unexpected X-Idempotent-Replay on distinct key: %q", got)
	}
	var resp3 struct {
		Defect model.Defect `json:"defect"`
	}
	if err := json.Unmarshal(d3.Body.Bytes(), &resp3); err != nil {
		t.Fatalf("unmarshal third defect: %v", err)
	}
	if resp3.Defect.ID == resp1.Defect.ID {
		t.Fatalf("distinct idempotency key reused defect ID %d", resp1.Defect.ID)
	}

	// 4. Two POST /api/defects/{id}/notes calls with the same X-Idempotency-Key return 201 and the same note ID.
	noteTarget := fmt.Sprintf("/api/defects/%d/notes", resp1.Defect.ID)
	n1 := doJSONWithIdempotency(http.MethodPost, noteTarget, `{"body":"Checked rebar spacing"}`, "note-key-1")
	if n1.Code != http.StatusCreated {
		t.Fatalf("first POST note = %d %s", n1.Code, n1.Body.String())
	}
	var noteResp1 struct {
		Note model.Note `json:"note"`
	}
	if err := json.Unmarshal(n1.Body.Bytes(), &noteResp1); err != nil {
		t.Fatalf("unmarshal first note: %v", err)
	}

	n2 := doJSONWithIdempotency(http.MethodPost, noteTarget, `{"body":"Checked rebar spacing"}`, "note-key-1")
	if n2.Code != http.StatusCreated {
		t.Fatalf("second POST note = %d %s", n2.Code, n2.Body.String())
	}
	if got := n2.Header().Get("X-Idempotent-Replay"); got != "true" {
		t.Fatalf("note X-Idempotent-Replay = %q, want true", got)
	}
	var noteResp2 struct {
		Note model.Note `json:"note"`
	}
	if err := json.Unmarshal(n2.Body.Bytes(), &noteResp2); err != nil {
		t.Fatalf("unmarshal second note: %v", err)
	}
	if noteResp2.Note.ID != noteResp1.Note.ID {
		t.Fatalf("replayed note ID = %d, want %d", noteResp2.Note.ID, noteResp1.Note.ID)
	}

	notesRR := env.doJSON(http.MethodGet, noteTarget, "")
	if notesRR.Code != http.StatusOK {
		t.Fatalf("GET notes = %d %s", notesRR.Code, notesRR.Body.String())
	}
	var notesList struct {
		Notes []model.Note `json:"notes"`
	}
	if err := json.Unmarshal(notesRR.Body.Bytes(), &notesList); err != nil {
		t.Fatalf("unmarshal notes list: %v", err)
	}
	if len(notesList.Notes) != 1 {
		t.Fatalf("notes count = %d, want 1", len(notesList.Notes))
	}

	// A different X-Idempotency-Key creates a new note normally.
	n3 := doJSONWithIdempotency(http.MethodPost, noteTarget, `{"body":"Second inspection note"}`, "note-key-2")
	if n3.Code != http.StatusCreated {
		t.Fatalf("third POST note with new key = %d %s", n3.Code, n3.Body.String())
	}
	var noteResp3 struct {
		Note model.Note `json:"note"`
	}
	if err := json.Unmarshal(n3.Body.Bytes(), &noteResp3); err != nil {
		t.Fatalf("unmarshal third note: %v", err)
	}
	if noteResp3.Note.ID == noteResp1.Note.ID {
		t.Fatalf("distinct note idempotency key reused note ID %d", noteResp1.Note.ID)
	}

	// 5. Two POST /api/defects/{id}/photos calls with the same X-Idempotency-Key return 201 and same photo ID.
	photoTarget := fmt.Sprintf("/api/defects/%d/photos", resp1.Defect.ID)
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0x00, 0x00, 0x00, 0x0D}
	p1 := doMultipartWithIdempotency(photoTarget, "slab.png", pngBytes, "photo-key-1")
	if p1.Code != http.StatusCreated {
		t.Fatalf("first POST photo = %d %s", p1.Code, p1.Body.String())
	}
	var photoResp1 struct {
		Photo model.Photo `json:"photo"`
	}
	if err := json.Unmarshal(p1.Body.Bytes(), &photoResp1); err != nil {
		t.Fatalf("unmarshal first photo: %v", err)
	}

	p2 := doMultipartWithIdempotency(photoTarget, "slab.png", pngBytes, "photo-key-1")
	if p2.Code != http.StatusCreated {
		t.Fatalf("second POST photo = %d %s", p2.Code, p2.Body.String())
	}
	if got := p2.Header().Get("X-Idempotent-Replay"); got != "true" {
		t.Fatalf("photo X-Idempotent-Replay = %q, want true", got)
	}
	if got, want := p2.Header().Get("Location"), p1.Header().Get("Location"); got != want || got == "" {
		t.Fatalf("photo replay Location = %q, want %q", got, want)
	}
	var photoResp2 struct {
		Photo model.Photo `json:"photo"`
	}
	if err := json.Unmarshal(p2.Body.Bytes(), &photoResp2); err != nil {
		t.Fatalf("unmarshal second photo: %v", err)
	}
	if photoResp2.Photo.ID != photoResp1.Photo.ID {
		t.Fatalf("replayed photo ID = %d, want %d", photoResp2.Photo.ID, photoResp1.Photo.ID)
	}

	photosRR := env.doJSON(http.MethodGet, photoTarget, "")
	if photosRR.Code != http.StatusOK {
		t.Fatalf("GET photos = %d %s", photosRR.Code, photosRR.Body.String())
	}
	var photosList struct {
		Photos []model.Photo `json:"photos"`
	}
	if err := json.Unmarshal(photosRR.Body.Bytes(), &photosList); err != nil {
		t.Fatalf("unmarshal photos list: %v", err)
	}
	if len(photosList.Photos) != 1 {
		t.Fatalf("photos count = %d, want 1", len(photosList.Photos))
	}

	// 6. Invalid X-Idempotency-Key (internal whitespace) is ignored and creates records normally without caching.
	inv1 := doJSONWithIdempotency(http.MethodPost, noteTarget, `{"body":"Invalid key note 1"}`, "bad key")
	inv2 := doJSONWithIdempotency(http.MethodPost, noteTarget, `{"body":"Invalid key note 2"}`, "bad key")
	if inv1.Code != http.StatusCreated || inv2.Code != http.StatusCreated {
		t.Fatalf("invalid key requests failed: %d, %d", inv1.Code, inv2.Code)
	}
	if inv2.Header().Get("X-Idempotent-Replay") != "" {
		t.Fatalf("invalid key should not trigger replay")
	}

	// 7. POST /api/defects/{id}/status is idempotent and does not duplicate audit/comment notes.
	beforeNotesRR := env.doJSON(http.MethodGet, noteTarget, "")
	if beforeNotesRR.Code != http.StatusOK {
		t.Fatalf("GET notes before status transition = %d %s", beforeNotesRR.Code, beforeNotesRR.Body.String())
	}
	var beforeNotes struct {
		Notes []model.Note `json:"notes"`
	}
	if err := json.Unmarshal(beforeNotesRR.Body.Bytes(), &beforeNotes); err != nil {
		t.Fatalf("unmarshal before notes: %v", err)
	}

	statusTarget := fmt.Sprintf("/api/defects/%d/status", resp1.Defect.ID)
	statusBody := `{"status":"In progress","note":"Starting structural repair"}`
	s1 := doJSONWithIdempotency(http.MethodPost, statusTarget, statusBody, "status-key-1")
	if s1.Code != http.StatusOK {
		t.Fatalf("first POST status = %d %s", s1.Code, s1.Body.String())
	}
	if got := s1.Header().Get("X-Idempotent-Replay"); got != "" {
		t.Fatalf("unexpected X-Idempotent-Replay on first status transition: %q", got)
	}

	s2 := doJSONWithIdempotency(http.MethodPost, statusTarget, statusBody, "status-key-1")
	if s2.Code != http.StatusOK {
		t.Fatalf("second POST status = %d %s", s2.Code, s2.Body.String())
	}
	if got := s2.Header().Get("X-Idempotent-Replay"); got != "true" {
		t.Fatalf("status X-Idempotent-Replay = %q, want true", got)
	}
	assertJSONContentType(t, s2)
	if s2.Body.String() != s1.Body.String() {
		t.Fatalf("replayed status body = %s, want %s", s2.Body.String(), s1.Body.String())
	}

	afterNotesRR := env.doJSON(http.MethodGet, noteTarget, "")
	if afterNotesRR.Code != http.StatusOK {
		t.Fatalf("GET notes after status transition = %d %s", afterNotesRR.Code, afterNotesRR.Body.String())
	}
	var afterNotes struct {
		Notes []model.Note `json:"notes"`
	}
	if err := json.Unmarshal(afterNotesRR.Body.Bytes(), &afterNotes); err != nil {
		t.Fatalf("unmarshal after notes: %v", err)
	}
	if len(afterNotes.Notes) != len(beforeNotes.Notes)+2 {
		t.Fatalf("notes count after replayed status transition = %d, want %d", len(afterNotes.Notes), len(beforeNotes.Notes)+2)
	}

	// 8. Durability across a fresh NewAPI instance (simulated server restart) backed by the same SQLite DB.
	defects2 := service.NewWithUploads(env.repo, env.uploadsDir)
	api2 := NewAPI(defects2, env.authSvc, false)
	mux2 := http.NewServeMux()
	api2.RegisterRoutes(mux2)
	restartedHandler := middleware.Security(middleware.RequireAuth(mux2, env.authSvc, false), "http://example.com")

	// Obtain a fresh CSRF cookie from the restarted middleware stack while reusing the persisted session cookie.
	csrfReq := httptest.NewRequest(http.MethodGet, "http://example.com/api/auth/me", nil)
	if env.sessionCookie != nil {
		csrfReq.AddCookie(env.sessionCookie)
	}
	csrfRR := httptest.NewRecorder()
	restartedHandler.ServeHTTP(csrfRR, csrfReq)
	var restartCSRF *http.Cookie
	for _, c := range csrfRR.Result().Cookies() {
		if c.Name == "siteinspect_csrf" {
			restartCSRF = c
		}
	}
	if restartCSRF == nil {
		t.Fatal("expected CSRF cookie from restarted handler")
	}

	reqRestart := httptest.NewRequest(http.MethodPost, "http://example.com/api/defects", strings.NewReader(defectBody))
	reqRestart.Header.Set("Origin", "http://example.com")
	reqRestart.AddCookie(restartCSRF)
	if env.sessionCookie != nil {
		reqRestart.AddCookie(env.sessionCookie)
	}
	reqRestart.Header.Set("X-CSRF-Token", restartCSRF.Value)
	reqRestart.Header.Set("Content-Type", "application/json")
	reqRestart.Header.Set("X-Idempotency-Key", "defect-key-1")
	rrRestart := httptest.NewRecorder()
	restartedHandler.ServeHTTP(rrRestart, reqRestart)
	if rrRestart.Code != http.StatusCreated {
		t.Fatalf("POST /api/defects after restart = %d %s", rrRestart.Code, rrRestart.Body.String())
	}
	if got := rrRestart.Header().Get("X-Idempotent-Replay"); got != "true" {
		t.Fatalf("restart X-Idempotent-Replay = %q, want true", got)
	}
	if got, want := rrRestart.Header().Get("Location"), d1.Header().Get("Location"); got != want || got == "" {
		t.Fatalf("restart replay Location = %q, want %q", got, want)
	}
	var respRestart struct {
		Defect model.Defect `json:"defect"`
	}
	if err := json.Unmarshal(rrRestart.Body.Bytes(), &respRestart); err != nil {
		t.Fatalf("unmarshal restart defect: %v", err)
	}
	if respRestart.Defect.ID != resp1.Defect.ID {
		t.Fatalf("restart replayed defect ID = %d, want %d", respRestart.Defect.ID, resp1.Defect.ID)
	}

	listAfterRestartRR := env.doJSON(http.MethodGet, "/api/defects", "")
	if listAfterRestartRR.Code != http.StatusOK {
		t.Fatalf("GET /api/defects after restart: %d %s", listAfterRestartRR.Code, listAfterRestartRR.Body.String())
	}
	var listAfterRestart struct {
		TotalCount int `json:"total_count"`
	}
	if err := json.Unmarshal(listAfterRestartRR.Body.Bytes(), &listAfterRestart); err != nil {
		t.Fatalf("unmarshal defect list after restart: %v", err)
	}
	if listAfterRestart.TotalCount != 2 {
		t.Fatalf("defect count after restart replay = %d, want 2", listAfterRestart.TotalCount)
	}
}

func TestAPIIdempotencyConcurrentSameKey(t *testing.T) {
	env := newAPIEnv(t)

	const workers = 6
	const idemKey = "concurrent-defect-key-1"
	const defectBody = `{"title":"Concurrent slab crack","location":"Zone C","priority":"High"}`

	start := make(chan struct{})
	recorders := make([]*httptest.ResponseRecorder, workers)

	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start

			req := httptest.NewRequest(http.MethodPost, "http://example.com/api/defects", strings.NewReader(defectBody))
			req.Header.Set("Origin", "http://example.com")
			req.AddCookie(env.cookie)
			if env.sessionCookie != nil {
				req.AddCookie(env.sessionCookie)
			}
			req.Header.Set("X-CSRF-Token", env.cookie.Value)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Idempotency-Key", idemKey)

			rr := httptest.NewRecorder()
			env.handler.ServeHTTP(rr, req)
			recorders[idx] = rr
		}(i)
	}

	close(start)
	wg.Wait()

	var expectedID int
	var expectedLocation string
	freshCount := 0
	replayCount := 0

	for i, rr := range recorders {
		if rr == nil {
			t.Fatalf("worker %d produced nil ResponseRecorder", i)
		}
		if rr.Code != http.StatusCreated {
			t.Fatalf("worker %d POST /api/defects = %d %s", i, rr.Code, rr.Body.String())
		}
		assertJSONContentType(t, rr)

		var resp struct {
			Defect model.Defect `json:"defect"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("worker %d unmarshal defect: %v", i, err)
		}
		if resp.Defect.ID <= 0 {
			t.Fatalf("worker %d returned invalid defect ID %d", i, resp.Defect.ID)
		}
		loc := rr.Header().Get("Location")
		if loc == "" {
			t.Fatalf("worker %d returned empty Location header", i)
		}

		if i == 0 {
			expectedID = resp.Defect.ID
			expectedLocation = loc
		} else {
			if resp.Defect.ID != expectedID {
				t.Fatalf("worker %d defect ID = %d, want %d", i, resp.Defect.ID, expectedID)
			}
			if loc != expectedLocation {
				t.Fatalf("worker %d Location = %q, want %q", i, loc, expectedLocation)
			}
		}

		switch replay := rr.Header().Get("X-Idempotent-Replay"); replay {
		case "":
			freshCount++
		case "true":
			replayCount++
		default:
			t.Fatalf("worker %d unexpected X-Idempotent-Replay = %q", i, replay)
		}
	}

	if freshCount != 1 || replayCount != workers-1 {
		t.Fatalf("freshCount=%d replayCount=%d, want freshCount=1 replayCount=%d", freshCount, replayCount, workers-1)
	}

	listRR := env.doJSON(http.MethodGet, "/api/defects", "")
	if listRR.Code != http.StatusOK {
		t.Fatalf("GET /api/defects: %d %s", listRR.Code, listRR.Body.String())
	}
	var listResp struct {
		Defects    []model.Defect `json:"defects"`
		TotalCount int            `json:"total_count"`
	}
	if err := json.Unmarshal(listRR.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal defect list: %v", err)
	}
	if listResp.TotalCount != 1 || len(listResp.Defects) != 1 {
		t.Fatalf("defect count = %d (len %d), want 1", listResp.TotalCount, len(listResp.Defects))
	}
}
