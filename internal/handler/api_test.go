package handler

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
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
	repo       *repository.SQLite
	uploadsDir string
	handler    http.Handler
	cookie     *http.Cookie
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
	pages, err := New(svc, "../../templates")
	if err != nil {
		t.Fatalf("handler.New: %v", err)
	}
	api := NewAPI(svc)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", pages.Home)
	mux.HandleFunc("GET /defects", pages.Defects)
	mux.HandleFunc("POST /defects", pages.CreateDefect)
	api.RegisterRoutes(mux)

	secured := middleware.Security(mux, "http://example.com", "", "")

	// Bootstrap CSRF cookie with a safe API request.
	rr := httptest.NewRecorder()
	secured.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "http://example.com/api/summary", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("bootstrap GET /api/summary: %d %s", rr.Code, rr.Body.String())
	}
	cookies := rr.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected CSRF cookie on GET /api/summary")
	}
	return &apiEnv{repo: repo, uploadsDir: uploadsDir, handler: secured, cookie: cookies[0]}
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

	for _, path := range []string{"/", "/defects"} {
		req := httptest.NewRequest(http.MethodGet, "http://example.com"+path, nil)
		req.AddCookie(env.cookie)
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
	assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects/1/notes", `{"author":"`+strings.Repeat("a", 81)+`","body":"hi"}`), http.StatusUnprocessableEntity, "validation_error")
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

func makeTestPNG(t *testing.T, withCrack bool) []byte {
	t.Helper()
	const w, h = 160, 160
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{R: 205, G: 205, B: 205, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, bg)
		}
	}
	if withCrack {
		crack := color.RGBA{R: 20, G: 20, B: 20, A: 255}
		y := 48
		for x := 10; x < 150; x++ {
			switch x % 7 {
			case 0, 1:
				y++
			case 3:
				y--
			case 5:
				y++
			}
			if y < 10 {
				y = 10
			}
			if y > h-12 {
				y = h - 12
			}
			for dy := -1; dy <= 1; dy++ {
				img.SetRGBA(x, y+dy, crack)
			}
			if x >= 60 && x <= 125 {
				by := y - (x-60)/2
				if by >= 8 && by < h-8 {
					img.SetRGBA(x, by, crack)
					img.SetRGBA(x, by+1, crack)
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	return buf.Bytes()
}

func TestAPIAnalyzeDefectAndGetAnalysis(t *testing.T) {
	t.Run("text-only, synthetic crack PNG, explicit photo_id, and persistence", func(t *testing.T) {
		env := newAPIEnv(t)
		ctx := context.Background()

		if _, err := env.repo.Create(ctx, model.Defect{
			Title:       "Concrete beam crack",
			Location:    "Level 02, column B4",
			Description: "Visible dark fissure across slab edge",
			Priority:    "Medium",
			Category:    "General",
		}); err != nil {
			t.Fatalf("seed 1: %v", err)
		}

		// GET /api/defects/1/analysis before running -> {"analysis": null}.
		beforeRR := env.doJSON(http.MethodGet, "/api/defects/1/analysis", "")
		if beforeRR.Code != http.StatusOK {
			t.Fatalf("GET analysis before run: %d %s", beforeRR.Code, beforeRR.Body.String())
		}
		assertJSONContentType(t, beforeRR)
		var getResp struct {
			Analysis *model.Analysis `json:"analysis"`
		}
		if err := json.Unmarshal(beforeRR.Body.Bytes(), &getResp); err != nil {
			t.Fatalf("unmarshal before analysis: %v", err)
		}
		if getResp.Analysis != nil {
			t.Fatalf("expected nil analysis before run, got %+v", getResp.Analysis)
		}

		// POST {} with no photos runs text-only analysis and persists it.
		textRR := env.doJSON(http.MethodPost, "/api/defects/1/analyze", `{}`)
		if textRR.Code != http.StatusOK {
			t.Fatalf("POST text-only analyze: %d %s", textRR.Code, textRR.Body.String())
		}
		assertJSONContentType(t, textRR)
		var analyzeResp struct {
			Analysis model.Analysis `json:"analysis"`
		}
		if err := json.Unmarshal(textRR.Body.Bytes(), &analyzeResp); err != nil {
			t.Fatalf("unmarshal text-only analyze: %v", err)
		}
		if analyzeResp.Analysis.DefectID != 1 || analyzeResp.Analysis.PhotoID != 0 || analyzeResp.Analysis.Engine != "local-cv" || len(analyzeResp.Analysis.Recommendations) < 3 {
			t.Fatalf("unexpected text-only analysis: %+v", analyzeResp.Analysis)
		}

		// Upload smooth gray PNG (photo 1) and synthetic crack PNG (photo 2).
		smoothPNG := makeTestPNG(t, false)
		crackPNG := makeTestPNG(t, true)
		if up1 := env.doMultipart(t, "/api/defects/1/photos", "photo", "smooth.png", smoothPNG); up1.Code != http.StatusCreated {
			t.Fatalf("upload smooth png: %d %s", up1.Code, up1.Body.String())
		}
		if up2 := env.doMultipart(t, "/api/defects/1/photos", "photo", "crack.png", crackPNG); up2.Code != http.StatusCreated {
			t.Fatalf("upload crack png: %d %s", up2.Code, up2.Body.String())
		}

		// POST {} auto-selects latest photo (photo 2, cracked PNG) -> crack_detected: true.
		crackRR := env.doJSON(http.MethodPost, "/api/defects/1/analyze", `{}`)
		if crackRR.Code != http.StatusOK {
			t.Fatalf("POST crack analyze: %d %s", crackRR.Code, crackRR.Body.String())
		}
		if err := json.Unmarshal(crackRR.Body.Bytes(), &analyzeResp); err != nil {
			t.Fatalf("unmarshal crack analyze: %v", err)
		}
		if analyzeResp.Analysis.PhotoID != 2 || !analyzeResp.Analysis.CrackDetected || analyzeResp.Analysis.Severity == "None" || analyzeResp.Analysis.Confidence <= 0 {
			t.Fatalf("expected crack detected on photo 2, got %+v", analyzeResp.Analysis)
		}

		// GET /api/defects/1/analysis returns the persisted crack analysis.
		afterRR := env.doJSON(http.MethodGet, "/api/defects/1/analysis", "")
		if afterRR.Code != http.StatusOK {
			t.Fatalf("GET analysis after crack run: %d %s", afterRR.Code, afterRR.Body.String())
		}
		if err := json.Unmarshal(afterRR.Body.Bytes(), &getResp); err != nil {
			t.Fatalf("unmarshal persisted analysis: %v", err)
		}
		if getResp.Analysis == nil || getResp.Analysis.ID != analyzeResp.Analysis.ID || !getResp.Analysis.CrackDetected || getResp.Analysis.PhotoID != 2 {
			t.Fatalf("persisted analysis mismatch: %+v", getResp.Analysis)
		}

		// POST explicit photo_id: 1 (smooth PNG) -> crack_detected: false.
		explicitRR := env.doJSON(http.MethodPost, "/api/defects/1/analyze", `{"photo_id":1}`)
		if explicitRR.Code != http.StatusOK {
			t.Fatalf("POST explicit photo_id analyze: %d %s", explicitRR.Code, explicitRR.Body.String())
		}
		if err := json.Unmarshal(explicitRR.Body.Bytes(), &analyzeResp); err != nil {
			t.Fatalf("unmarshal explicit analyze: %v", err)
		}
		if analyzeResp.Analysis.PhotoID != 1 || analyzeResp.Analysis.CrackDetected || analyzeResp.Analysis.Severity != "None" {
			t.Fatalf("expected no crack on smooth photo 1, got %+v", analyzeResp.Analysis)
		}
	})

	t.Run("error handling and CSRF protection", func(t *testing.T) {
		env := newAPIEnv(t)
		ctx := context.Background()

		if _, err := env.repo.Create(ctx, model.Defect{Title: "Defect 1", Location: "L1", Priority: "High"}); err != nil {
			t.Fatalf("seed 1: %v", err)
		}
		if _, err := env.repo.Create(ctx, model.Defect{Title: "Defect 2", Location: "L2", Priority: "Low"}); err != nil {
			t.Fatalf("seed 2: %v", err)
		}
		if up := env.doMultipart(t, "/api/defects/2/photos", "photo", "other.png", makeTestPNG(t, false)); up.Code != http.StatusCreated {
			t.Fatalf("upload photo for defect 2: %d %s", up.Code, up.Body.String())
		}

		// Missing CSRF token -> 403 forbidden.
		req := httptest.NewRequest(http.MethodPost, "http://example.com/api/defects/1/analyze", strings.NewReader(`{}`))
		req.Header.Set("Origin", "http://example.com")
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(env.cookie)
		csrfRR := httptest.NewRecorder()
		env.handler.ServeHTTP(csrfRR, req)
		assertAPIError(t, csrfRR, http.StatusForbidden, "forbidden")

		// Bad JSON, unknown field, trailing JSON, negative photo_id -> 400 bad_request.
		for _, body := range []string{
			`{"unknown":1}`,
			`{"photo_id":-1}`,
			`{malformed`,
			`{}{}`,
		} {
			assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects/1/analyze", body), http.StatusBadRequest, "bad_request")
		}

		// Invalid defect IDs -> 400 bad_request.
		for _, path := range []string{"/api/defects/abc/analyze", "/api/defects/0/analyze", "/api/defects/-2/analyze"} {
			assertAPIError(t, env.doJSON(http.MethodPost, path, `{}`), http.StatusBadRequest, "bad_request")
		}
		for _, path := range []string{"/api/defects/abc/analysis", "/api/defects/0/analysis"} {
			assertAPIError(t, env.doJSON(http.MethodGet, path, ""), http.StatusBadRequest, "bad_request")
		}

		// Missing defect or missing/cross-defect photo -> 404 not_found.
		assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects/999/analyze", `{}`), http.StatusNotFound, "not_found")
		assertAPIError(t, env.doJSON(http.MethodGet, "/api/defects/999/analysis", ""), http.StatusNotFound, "not_found")
		assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects/1/analyze", `{"photo_id":999}`), http.StatusNotFound, "not_found")
		assertAPIError(t, env.doJSON(http.MethodPost, "/api/defects/1/analyze", `{"photo_id":1}`), http.StatusNotFound, "not_found")
	})
}
