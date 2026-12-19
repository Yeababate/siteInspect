package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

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
	repo    *repository.SQLite
	handler http.Handler
	cookie  *http.Cookie
}

func newAPIEnv(t *testing.T) *apiEnv {
	t.Helper()
	repo, err := repository.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("repository.Open: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	svc := service.New(repo)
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
	return &apiEnv{repo: repo, handler: secured, cookie: cookies[0]}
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
