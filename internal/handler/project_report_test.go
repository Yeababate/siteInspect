package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"siteinspect/internal/auth"
	"siteinspect/internal/middleware"
	"siteinspect/internal/model"
	"siteinspect/internal/repository"
	"siteinspect/internal/service"
)

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 200, G: 50, B: 50, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func setupProjectTestServer(t *testing.T) (http.Handler, *repository.SQLite, *service.DefectService, *Pages) {
	t.Helper()
	dir := t.TempDir()
	repo, err := repository.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	defects := service.NewWithUploads(repo, filepath.Join(dir, "uploads"))
	authSvc := service.NewAuthService(repo)

	// Build a temporary templates dir copying ../../templates/*.html and ensuring report.html exists.
	tplDir := filepath.Join(dir, "templates")
	if err := os.MkdirAll(tplDir, 0700); err != nil {
		t.Fatalf("mkdir templates: %v", err)
	}
	entries, err := filepath.Glob("../../templates/*.html")
	if err != nil {
		t.Fatalf("glob templates: %v", err)
	}
	for _, src := range entries {
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatalf("read template %s: %v", src, err)
		}
		if err := os.WriteFile(filepath.Join(tplDir, filepath.Base(src)), data, 0600); err != nil {
			t.Fatalf("write template %s: %v", src, err)
		}
	}
	reportPath := filepath.Join(tplDir, "report.html")
	if _, err := os.Stat(reportPath); os.IsNotExist(err) {
		stubReport := `<!doctype html><html><body>
<h1>{{.ActiveProject.Name}} ({{.ActiveProject.Code}})</h1>
<div class="meta">{{.GeneratedAt}} | {{.FilterSummary}} | Total={{.Summary.Total}} Open={{.Summary.Open}}</div>
{{range .FloorPlans}}<div class="report-plan-card">{{.Plan.Name}}{{range .Pins}}<span class="report-pin" data-x="{{.PinX}}" data-y="{{.PinY}}">#{{.ID}}</span>{{end}}</div>{{end}}
{{range .Defects}}<div class="report-defect-card">#{{.Defect.ID}} {{.Defect.Title}} | {{.Defect.Assignee}} | Plan={{.FloorPlanName}} | Photos={{len .Photos}} | Notes={{len .Notes}}</div>{{end}}
</body></html>`
		if err := os.WriteFile(reportPath, []byte(stubReport), 0600); err != nil {
			t.Fatalf("write stub report.html: %v", err)
		}
	}

	pages, err := NewWithSecure(defects, tplDir, false)
	if err != nil {
		t.Fatalf("NewWithSecure: %v", err)
	}
	pages.SetAuthService(authSvc)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", pages.Landing)
	mux.HandleFunc("GET /overview", pages.Overview)
	mux.HandleFunc("GET /defects", pages.Defects)
	mux.HandleFunc("GET /floor-plans", pages.FloorPlans)
	mux.HandleFunc("GET /team", pages.Team)
	mux.HandleFunc("GET /reports/print", pages.Report)
	NewAPI(defects, authSvc, false).RegisterRoutes(mux)

	withAuth := middleware.RequireAuth(mux, authSvc, false)
	secured := middleware.Security(withAuth, "http://example.com")
	return secured, repo, defects, pages
}

func TestMultiProjectIsolationAssigneeAndReport(t *testing.T) {
	handler, _, _, _ := setupProjectTestServer(t)

	// 1. Obtain CSRF cookie via GET /login (or GET /setup).
	var cookies []*http.Cookie
	mergeCookies := func(resp *http.Response) {
		for _, nc := range resp.Cookies() {
			replaced := false
			for i, existing := range cookies {
				if existing.Name == nc.Name {
					cookies[i] = nc
					replaced = true
					break
				}
			}
			if !replaced {
				cookies = append(cookies, nc)
			}
		}
	}
	csrfValue := func() string {
		for _, c := range cookies {
			if c.Name == "siteinspect_csrf" {
				return c.Value
			}
		}
		return ""
	}
	doReq := func(method, target string, body string, contentType string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://example.com"+target, strings.NewReader(body))
		for _, c := range cookies {
			req.AddCookie(c)
		}
		if method != http.MethodGet && method != http.MethodHead {
			req.Header.Set("Origin", "http://example.com")
			req.Header.Set("X-CSRF-Token", csrfValue())
			if contentType != "" {
				req.Header.Set("Content-Type", contentType)
			}
		}
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		mergeCookies(rr.Result())
		return rr
	}

	// Seed CSRF cookie.
	rr := doReq(http.MethodGet, "/api/projects", "", "")
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/projects = %d, want 401", rr.Code)
	}

	// Complete initial setup as Inspector.
	rr = doReq(http.MethodPost, "/api/auth/setup", `{"display_name":"Alex Inspector","username":"alex","password":"password123"}`, "application/json")
	if rr.Code != http.StatusCreated {
		t.Fatalf("setup = %d: %s", rr.Code, rr.Body.String())
	}

	// 2. GET /api/projects returns default Main Site.
	rr = doReq(http.MethodGet, "/api/projects", "", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/projects = %d: %s", rr.Code, rr.Body.String())
	}
	var listResp struct {
		Projects        []model.Project `json:"projects"`
		ActiveProjectID int64           `json:"active_project_id"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode projects: %v", err)
	}
	if len(listResp.Projects) != 1 || listResp.ActiveProjectID != 1 || listResp.Projects[0].Name != "Main Site" {
		t.Fatalf("unexpected initial projects response: %+v", listResp)
	}

	// Cannot archive last active project -> 400.
	rr = doReq(http.MethodPatch, "/api/projects/1", `{"archived":true}`, "application/json")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("archive last active = %d, want 400: %s", rr.Code, rr.Body.String())
	}

	// 3. Create defect + floor plan + pin + note on Project 1.
	rr = doReq(http.MethodPost, "/api/defects", `{"title":"Leaking valve","location":"Level 01","priority":"High","assignee":"Maya Plumber"}`, "application/json")
	if rr.Code != http.StatusCreated {
		t.Fatalf("create defect p1 = %d: %s", rr.Code, rr.Body.String())
	}
	var createdDefect struct {
		Defect model.Defect `json:"defect"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &createdDefect)
	d1ID := createdDefect.Defect.ID
	if createdDefect.Defect.ProjectID != 1 {
		t.Fatalf("d1 project_id = %d, want 1", createdDefect.Defect.ProjectID)
	}

	// Create a second defect on Project 1 assigned to someone else.
	rr = doReq(http.MethodPost, "/api/defects", `{"title":"Loose handrail","location":"Level 02","priority":"Low","assignee":"Sam Builder"}`, "application/json")
	if rr.Code != http.StatusCreated {
		t.Fatalf("create defect 2 p1 = %d: %s", rr.Code, rr.Body.String())
	}

	// Upload PNG floor plan to Project 1.
	var fpBody bytes.Buffer
	mw := multipart.NewWriter(&fpBody)
	_ = mw.WriteField("name", "Level 01 Plan")
	_ = mw.WriteField("level", "L1")
	fw, _ := mw.CreateFormFile("file", "plan.png")
	_, _ = fw.Write(makeTinyPNG(t))
	_ = mw.Close()
	rr = doReq(http.MethodPost, "/api/floor-plans", fpBody.String(), mw.FormDataContentType())
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload floor plan p1 = %d: %s", rr.Code, rr.Body.String())
	}
	var fpResp struct {
		FloorPlan model.FloorPlan `json:"floor_plan"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &fpResp)
	fp1ID := fpResp.FloorPlan.ID
	if fpResp.FloorPlan.ProjectID != 1 {
		t.Fatalf("fp1 project_id = %d, want 1", fpResp.FloorPlan.ProjectID)
	}

	// Pin defect 1 onto floor plan 1.
	rr = doReq(http.MethodPut, fmt.Sprintf("/api/defects/%d/pin", d1ID), fmt.Sprintf(`{"floor_plan_id":%d,"pin_x":0.4,"pin_y":0.6}`, fp1ID), "application/json")
	if rr.Code != http.StatusOK {
		t.Fatalf("pin d1 = %d: %s", rr.Code, rr.Body.String())
	}

	// Add a note to defect 1.
	rr = doReq(http.MethodPost, fmt.Sprintf("/api/defects/%d/notes", d1ID), `{"body":"Checked shutoff valve"}`, "application/json")
	if rr.Code != http.StatusCreated {
		t.Fatalf("add note d1 = %d: %s", rr.Code, rr.Body.String())
	}

	// Upload a PNG photo to defect 1.
	var phBody bytes.Buffer
	pmw := multipart.NewWriter(&phBody)
	pfw, _ := pmw.CreateFormFile("photo", "valve.png")
	_, _ = pfw.Write(makeTinyPNG(t))
	_ = pmw.Close()
	rr = doReq(http.MethodPost, fmt.Sprintf("/api/defects/%d/photos", d1ID), phBody.String(), pmw.FormDataContentType())
	if rr.Code != http.StatusCreated {
		t.Fatalf("upload photo d1 = %d: %s", rr.Code, rr.Body.String())
	}

	// 4. Create Project 2 ("Tower B") — automatically switches active project cookie to Project 2.
	rr = doReq(http.MethodPost, "/api/projects", `{"name":"Tower B","code":"TWR-B","location":"East Wing"}`, "application/json")
	if rr.Code != http.StatusCreated {
		t.Fatalf("POST /api/projects = %d: %s", rr.Code, rr.Body.String())
	}
	var p2Resp struct {
		Project model.Project `json:"project"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &p2Resp)
	if p2Resp.Project.ID != 2 || p2Resp.Project.Name != "Tower B" {
		t.Fatalf("unexpected created project 2: %+v", p2Resp.Project)
	}

	// Verify Project 2 is isolated: defects, locations, summary, floor plans are all empty.
	rr = doReq(http.MethodGet, "/api/defects", "", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/defects p2 = %d", rr.Code)
	}
	var defectsResp struct {
		Defects   []model.Defect `json:"defects"`
		Locations []string       `json:"locations"`
		Summary   model.Summary  `json:"summary"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &defectsResp)
	if len(defectsResp.Defects) != 0 || len(defectsResp.Locations) != 0 || defectsResp.Summary.Total != 0 {
		t.Fatalf("expected empty project 2 defects, got: %+v", defectsResp)
	}

	rr = doReq(http.MethodGet, "/api/floor-plans", "", "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"floor_plans":[]`) {
		t.Fatalf("expected empty project 2 floor plans, got %d: %s", rr.Code, rr.Body.String())
	}

	// Create defect on Project 2, then try to pin it to Project 1's floor plan -> 400.
	rr = doReq(http.MethodPost, "/api/defects", `{"title":"Tower B snag","location":"Penthouse","priority":"Medium"}`, "application/json")
	if rr.Code != http.StatusCreated {
		t.Fatalf("create defect p2 = %d: %s", rr.Code, rr.Body.String())
	}
	var d3Resp struct {
		Defect model.Defect `json:"defect"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &d3Resp)
	if d3Resp.Defect.ProjectID != 2 {
		t.Fatalf("d3 project_id = %d, want 2", d3Resp.Defect.ProjectID)
	}

	rr = doReq(http.MethodPut, fmt.Sprintf("/api/defects/%d/pin", d3Resp.Defect.ID), fmt.Sprintf(`{"floor_plan_id":%d,"pin_x":0.5,"pin_y":0.5}`, fp1ID), "application/json")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("cross-project pin = %d, want 400: %s", rr.Code, rr.Body.String())
	}

	// Explicit ?project_id=1 overrides cookie (which is currently 2).
	rr = doReq(http.MethodGet, "/api/defects?project_id=1", "", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/defects?project_id=1 = %d", rr.Code)
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &defectsResp)
	if len(defectsResp.Defects) != 2 || defectsResp.Summary.Total != 2 {
		t.Fatalf("expected 2 defects on project 1 override, got %+v", defectsResp)
	}

	// 5. Switch back to Project 1 via POST /api/projects/select.
	rr = doReq(http.MethodPost, "/api/projects/select", `{"project_id":1}`, "application/json")
	if rr.Code != http.StatusOK {
		t.Fatalf("POST /api/projects/select = %d: %s", rr.Code, rr.Body.String())
	}

	// 6. Test Assignee filtering on GET /api/defects and GET /api/defects/export.csv.
	rr = doReq(http.MethodGet, "/api/defects?assignee=maya+plumber", "", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/defects?assignee = %d: %s", rr.Code, rr.Body.String())
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &defectsResp)
	if len(defectsResp.Defects) != 1 || defectsResp.Defects[0].ID != d1ID {
		t.Fatalf("assignee filter returned %+v, want only defect %d", defectsResp.Defects, d1ID)
	}

	rr = doReq(http.MethodGet, "/api/defects/export.csv?assignee=Maya+Plumber", "", "")
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Leaking valve") || strings.Contains(rr.Body.String(), "Loose handrail") {
		t.Fatalf("CSV assignee filter failed (%d): %s", rr.Code, rr.Body.String())
	}

	// 7. Test GET /reports/print with and without filters.
	rr = doReq(http.MethodGet, "/reports/print?assignee=Maya+Plumber", "", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /reports/print = %d: %s", rr.Code, rr.Body.String())
	}
	reportHTML := rr.Body.String()
	for _, want := range []string{"Main Site", "SITE-01", "Leaking valve", "Level 01 Plan", `data-x="0.4"`, `data-y="0.6"`, "Checked shutoff valve", "Assignee: Maya Plumber"} {
		if !strings.Contains(reportHTML, want) {
			t.Fatalf("report HTML missing %q:\n%s", want, reportHTML)
		}
	}
	if strings.Contains(reportHTML, "Loose handrail") || strings.Contains(reportHTML, "Tower B snag") {
		t.Fatalf("report HTML leaked filtered-out or other-project defects:\n%s", reportHTML)
	}

	// Invalid filter on /reports/print returns 400.
	rr = doReq(http.MethodGet, "/reports/print?status=Bogus", "", "")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid filter on /reports/print = %d, want 400", rr.Code)
	}

	// 8. Test GET /api/defects/export.pdf with project & filter isolation.
	rr = doReq(http.MethodGet, "/api/defects/export.pdf?assignee=Maya+Plumber", "", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /api/defects/export.pdf = %d: %s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); ct != "application/pdf" {
		t.Fatalf("Content-Type = %q, want application/pdf", ct)
	}
	if cd := rr.Header().Get("Content-Disposition"); cd != `attachment; filename="siteinspect-defects.pdf"` {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	pdfBytes := rr.Body.Bytes()
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-1.4")) || !bytes.HasSuffix(bytes.TrimSpace(pdfBytes), []byte("%%EOF")) {
		t.Fatalf("invalid PDF framing")
	}
	pdfText := string(pdfBytes)
	for _, want := range []string{
		"Main Site",
		"SITE-01",
		"Leaking valve",
		"Level 01 Plan",
		"Assignee: Maya Plumber",
		"PINNED FLOOR PLANS",
		"/Subtype /Image",
		"/Filter /DCTDecode",
		"/XObject <<",
		"/Im1 Do",
		"/Im2 Do",
	} {
		if !strings.Contains(pdfText, want) {
			t.Fatalf("PDF missing %q", want)
		}
	}
	if strings.Contains(pdfText, "Loose handrail") || strings.Contains(pdfText, "Tower B snag") {
		t.Fatalf("PDF leaked filtered-out or other-project defects")
	}

	rr = doReq(http.MethodGet, "/api/defects/export.pdf?status=Bogus", "", "")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid filter on /api/defects/export.pdf = %d, want 400", rr.Code)
	}
}

func TestProjectCookieNameHelper(t *testing.T) {
	if got := projectCookieName(false); got != "siteinspect_project" {
		t.Fatalf("projectCookieName(false) = %q", got)
	}
	if got := projectCookieName(true); got != "__Host-siteinspect_project" {
		t.Fatalf("projectCookieName(true) = %q", got)
	}
	// Ensure auth.WithUser works with Pages.Report and exportDefectsPDF directly for non-inspector role.
	_, _, defects, pages := setupProjectTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/reports/print", nil)
	viewer := model.User{ID: 2, Username: "viewer", DisplayName: "Viewer", Role: model.RoleViewer, Active: true}
	req = req.WithContext(auth.WithUser(req.Context(), viewer))
	rr := httptest.NewRecorder()
	pages.Report(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("viewer GET /reports/print = %d: %s", rr.Code, rr.Body.String())
	}

	api := NewAPI(defects, nil, false)
	pdfReq := httptest.NewRequest(http.MethodGet, "/api/defects/export.pdf", nil)
	pdfReq = pdfReq.WithContext(auth.WithUser(pdfReq.Context(), viewer))
	pdfRR := httptest.NewRecorder()
	api.exportDefectsPDF(pdfRR, pdfReq)
	if pdfRR.Code != http.StatusOK || pdfRR.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("viewer exportDefectsPDF = %d ct=%q", pdfRR.Code, pdfRR.Header().Get("Content-Type"))
	}
}
