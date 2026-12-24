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

	"siteinspect/internal/auth"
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
	withInspector := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithUser(r.Context(), model.User{ID: 1, Username: "inspector", DisplayName: "Inspector", Role: model.RoleInspector, Active: true})
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
	secured := middleware.Security(withInspector, "http://example.com")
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
		pages.Overview(response, httptest.NewRequest("GET", "/overview", nil))
		if response.Code != http.StatusOK {
			t.Fatalf("overview: %d %s", response.Code, response.Body.String())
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

func TestPagesRenderLightOnlyTheme(t *testing.T) {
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
		{name: "landing", handler: pages.Landing, target: "/"},
		{name: "overview", handler: pages.Overview, target: "/overview"},
		{name: "defects", handler: pages.Defects, target: "/defects"},
		{name: "floor_plans", handler: pages.FloorPlans, target: "/floor-plans"},
		{name: "login", handler: pages.Login, target: "/login"},
		{name: "setup", handler: pages.Setup, target: "/setup"},
		{name: "forgot_password", handler: pages.ForgotPassword, target: "/forgot-password"},
		{name: "reset_password", handler: pages.ResetPassword, target: "/reset-password?token=abc"},
		{name: "accept_invite", handler: pages.AcceptInvite, target: "/invite"},
		{name: "team", handler: pages.Team, target: "/team"},
		{name: "report", handler: pages.Report, target: "/reports/print"},
	}

	inspector := model.User{
		ID:          1,
		Username:    "inspector",
		DisplayName: "Inspector",
		Role:        model.RoleInspector,
		Active:      true,
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			req = req.WithContext(auth.WithUser(req.Context(), inspector))
			rr := httptest.NewRecorder()
			tc.handler(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
			}
			body := rr.Body.String()
			if !strings.Contains(body, `<meta name="color-scheme" content="light">`) {
				t.Fatalf("missing light-only color-scheme meta tag on %s", tc.name)
			}
			if strings.Contains(body, `content="light dark"`) {
				t.Fatalf("unexpected dark color-scheme meta tag on %s", tc.name)
			}
			if !strings.Contains(body, `<link rel="stylesheet" href="/static/css/style.css">`) {
				t.Fatalf("missing stylesheet link on %s", tc.name)
			}
			if strings.Contains(body, `/static/js/theme.js`) {
				t.Fatalf("unexpected theme.js reference on %s", tc.name)
			}
			if strings.Contains(body, `id="theme-toggle"`) {
				t.Fatalf("unexpected theme-toggle button on %s", tc.name)
			}
		})
	}
}

func TestLandingPageStates(t *testing.T) {
	repo, err := repository.Open(filepath.Join(t.TempDir(), "landing.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	authSvc := service.NewAuthService(repo)
	pages, err := New(service.New(repo), "../../templates")
	if err != nil {
		t.Fatal(err)
	}
	pages.SetAuthService(authSvc)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", pages.Landing)
	secured := middleware.Security(middleware.RequireAuth(mux, authSvc, false), "http://example.com")

	// (a) Unauthenticated before setup -> shows setup CTA.
	rr := httptest.NewRecorder()
	secured.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "http://example.com/", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("unauth before setup status = %d: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, `href="/setup"`) {
		t.Fatalf("expected setup CTA before setup, got:\n%s", body)
	}
	if !strings.Contains(body, `<meta name="csrf-token" content="`) {
		t.Fatalf("missing CSRF meta tag on landing page")
	}

	// Create initial inspector user.
	user, token, err := authSvc.SetupFirstInspector(context.Background(), "Alex Morgan", "alex", "password123")
	if err != nil {
		t.Fatal(err)
	}

	// (b) Unauthenticated after setup -> shows login CTA.
	rr = httptest.NewRecorder()
	secured.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "http://example.com/", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("unauth after setup status = %d: %s", rr.Code, rr.Body.String())
	}
	body = rr.Body.String()
	if !strings.Contains(body, `href="/login"`) {
		t.Fatalf("expected login CTA after setup, got:\n%s", body)
	}
	if strings.Count(body, `href="/login"`) != 1 {
		t.Fatalf("expected exactly 1 login link (in navbar) after setup, got %d:\n%s", strings.Count(body, `href="/login"`), body)
	}
	if strings.Contains(body, `href="/setup"`) {
		t.Fatalf("unexpected setup CTA after setup")
	}
	if strings.Contains(body, `>Open</a>`) {
		t.Fatalf("unexpected redundant Open button on landing navbar after setup")
	}

	// (c) Authenticated user -> shows /overview CTA and display name.
	authReq := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	authReq.AddCookie(&http.Cookie{Name: auth.CookieName(false), Value: token})
	rr = httptest.NewRecorder()
	secured.ServeHTTP(rr, authReq)
	if rr.Code != http.StatusOK {
		t.Fatalf("authenticated landing status = %d: %s", rr.Code, rr.Body.String())
	}
	body = rr.Body.String()
	if !strings.Contains(body, `href="/overview"`) {
		t.Fatalf("expected /overview CTA for authenticated user")
	}
	if !strings.Contains(body, user.DisplayName) {
		t.Fatalf("expected display name %q on authenticated landing page", user.DisplayName)
	}

	// Verify interactive SiteAssist-style landing markup and CSP constraints.
	for _, want := range []string{
		`Total Control of Your Site`,
		`Precision defect tracking from first inspection to final sign-off.`,
		`Project Leadership`,
		`Site Inspection`,
		`Field Execution`,
		`Client Visibility`,
		`&copy; 2026 SITEINSPECT`,
		`class="sa-footer-minimal"`,
		`src="/static/video/hero.mp4"`,
		`poster="/static/img/hero-poster.avif"`,
		`<script src="/static/js/landing.js" defer></script>`,
		`data-sa-tabs="outcomes"`,
		`data-tab-trigger="0"`,
		`data-tab-panel="0"`,
		`id="sa-nav-toggle"`,
		`id="sa-nav-menu"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("landing page missing %q", want)
		}
	}
	for _, forbiddenLanding := range []string{
		`>Open</a>`,
		`Built for site walks, snagging, and clean handover.`,
		`sa-blink-dot`,
		`sa-dot"`,
		`>Admins<`,
		`sa-footer-minimal-link`,
		`data-coord-x`,
		`data-coord-y`,
		`data-video-toggle`,
		`Pause video`,
	} {
		if strings.Contains(body, forbiddenLanding) {
			t.Fatalf("landing page unexpectedly contained %q", forbiddenLanding)
		}
	}
	if strings.Count(strings.ToLower(body), "<script") != 1 {
		t.Fatalf("expected exactly 1 script tag on landing page")
	}
	for _, forbidden := range []string{
		`style=`,
		`<style`,
		`data:`,
		`https://`,
		`http://`,
	} {
		if strings.Contains(strings.ToLower(body), forbidden) {
			t.Fatalf("landing page contains forbidden CSP/external pattern %q", forbidden)
		}
	}
}

func TestSidebarShellRenderedOnAppPages(t *testing.T) {
	repo, err := repository.Open(filepath.Join(t.TempDir(), "shell.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	pages, err := New(service.New(repo), "../../templates")
	if err != nil {
		t.Fatal(err)
	}

	inspector := model.User{
		ID:          1,
		Username:    "inspector",
		DisplayName: "Alex Inspector",
		Role:        model.RoleInspector,
		Active:      true,
	}
	contractor := model.User{
		ID:          2,
		Username:    "contractor",
		DisplayName: "Bob Contractor",
		Role:        model.RoleContractor,
		Active:      true,
	}

	appPages := []struct {
		name      string
		handler   http.HandlerFunc
		target    string
		allowTeam bool
	}{
		{name: "overview", handler: pages.Overview, target: "/overview", allowTeam: true},
		{name: "defects", handler: pages.Defects, target: "/defects", allowTeam: true},
		{name: "floor_plans", handler: pages.FloorPlans, target: "/floor-plans", allowTeam: true},
		{name: "team", handler: pages.Team, target: "/team", allowTeam: false},
	}

	for _, tc := range appPages {
		t.Run("inspector/"+tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			req = req.WithContext(auth.WithUser(req.Context(), inspector))
			rr := httptest.NewRecorder()
			tc.handler(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
			}
			body := rr.Body.String()
			for _, want := range []string{
				`id="app-sidebar"`,
				`id="project-switcher"`,
				`id="change-password-btn"`,
				`id="signout-btn"`,
				`href="/overview"`,
				`href="/defects"`,
				`href="/floor-plans"`,
				`href="/team"`,
			} {
				if !strings.Contains(body, want) {
					t.Fatalf("%s missing %q", tc.name, want)
				}
			}
			if tc.name == "team" {
				if strings.Contains(body, `id="team-deactivated-section"`) {
					t.Fatalf("inspector team unexpectedly contained deactivated disclosure section")
				}
				for _, forbiddenTeam := range []string{
					`Trade / Company`,
					`id="team-trade"`,
					`>Status<`,
					`id="reset-pw-dialog"`,
				} {
					if strings.Contains(body, forbiddenTeam) {
						t.Fatalf("team unexpectedly contained %q", forbiddenTeam)
					}
				}
			}
			if tc.name == "overview" || tc.name == "defects" {
				if !strings.Contains(body, `/api/defects/export.pdf`) {
					t.Fatalf("%s missing /api/defects/export.pdf", tc.name)
				}
			}
			if tc.name == "defects" {
				for _, want := range []string{
					`id="export-menu"`,
					`id="export-pdf"`,
					`id="export-csv"`,
					`id="export-print"`,
					`/api/defects/export.csv`,
					`/reports/print`,
					`id="offline-outbox-bar"`,
				} {
					if !strings.Contains(body, want) {
						t.Fatalf("defects missing %s", want)
					}
				}
			}
			forbidden := []string{
				`Resources`,
				`Landing page`,
				`print-report-btn`,
			}
			if tc.name != "defects" {
				forbidden = append(forbidden, `/reports/print`, `export-csv`)
			}
			for _, f := range forbidden {
				if strings.Contains(body, f) {
					t.Fatalf("%s unexpectedly contained %q", tc.name, f)
				}
			}
		})

		if tc.allowTeam {
			t.Run("contractor/"+tc.name, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodGet, tc.target, nil)
				req = req.WithContext(auth.WithUser(req.Context(), contractor))
				rr := httptest.NewRecorder()
				tc.handler(rr, req)
				if rr.Code != http.StatusOK {
					t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
				}
				body := rr.Body.String()
				for _, want := range []string{
					`id="app-sidebar"`,
					`id="project-switcher"`,
					`id="change-password-btn"`,
					`id="signout-btn"`,
					`href="/overview"`,
					`href="/defects"`,
					`href="/floor-plans"`,
				} {
					if !strings.Contains(body, want) {
						t.Fatalf("%s missing %q", tc.name, want)
					}
				}
				if strings.Contains(body, `href="/team"`) {
					t.Fatalf("%s unexpectedly showed /team link to contractor", tc.name)
				}
				if tc.name == "defects" {
					for _, want := range []string{
						`id="export-menu"`,
						`id="export-pdf"`,
						`id="export-csv"`,
						`id="export-print"`,
						`id="offline-outbox-bar"`,
					} {
						if !strings.Contains(body, want) {
							t.Fatalf("%s missing %s", tc.name, want)
						}
					}
				}
				forbidden := []string{
					`Resources`,
					`Landing page`,
					`print-report-btn`,
				}
				if tc.name != "defects" {
					forbidden = append(forbidden, `/reports/print`, `export-csv`)
				}
				for _, f := range forbidden {
					if strings.Contains(body, f) {
						t.Fatalf("%s unexpectedly contained %q", tc.name, f)
					}
				}
			})
		}
	}
}

func TestDefectsPageCleanFilteringAndFocusReport(t *testing.T) {
	repo, err := repository.Open(filepath.Join(t.TempDir(), "defects_clean.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	pages, err := New(service.New(repo), "../../templates")
	if err != nil {
		t.Fatal(err)
	}

	inspector := model.User{
		ID:          1,
		Username:    "inspector",
		DisplayName: "Alex Inspector",
		Role:        model.RoleInspector,
		Active:      true,
	}

	req := httptest.NewRequest(http.MethodGet, "/defects", nil)
	req = req.WithContext(auth.WithUser(req.Context(), inspector))
	rr := httptest.NewRecorder()
	pages.Defects(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
	}

	body := rr.Body.String()
	for _, want := range []string{
		`id="register-content"`,
		`id="report-back"`,
		`class="status-tabs"`,
		`<input type="hidden" id="filter-status"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("/defects missing %q", want)
		}
	}

	for _, forbidden := range []string{
		`<select id="filter-status"`,
		`id="view-table"`,
		`id="view-board"`,
		`id="board-view"`,
	} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("/defects unexpectedly contained %q", forbidden)
		}
	}
}

func TestTeamPageAdminVsInspectorAndPasswordEye(t *testing.T) {
	repo, err := repository.Open(filepath.Join(t.TempDir(), "team_roles.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	pages, err := New(service.New(repo), "../../templates")
	if err != nil {
		t.Fatal(err)
	}

	admin := model.User{
		ID:          1,
		Username:    "admin",
		DisplayName: "Site Admin",
		Role:        model.RoleAdmin,
		Active:      true,
	}
	inspector := model.User{
		ID:          2,
		Username:    "inspector",
		DisplayName: "Alex Inspector",
		Role:        model.RoleInspector,
		Active:      true,
	}
	contractor := model.User{
		ID:          3,
		Username:    "contractor",
		DisplayName: "Bob Contractor",
		Role:        model.RoleContractor,
		Active:      true,
	}

	t.Run("admin/team", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/team", nil)
		req = req.WithContext(auth.WithUser(req.Context(), admin))
		rr := httptest.NewRecorder()
		pages.Team(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		for _, want := range []string{
			`<select id="team-role"`,
			`id="team-deactivated-section"`,
			`>Actions<`,
			`id="team-email"`,
			`Send invite`,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("admin /team missing %q", want)
			}
		}
		for _, forbidden := range []string{
			`<option value="admin"`,
			`id="team-password"`,
			`Initial password`,
		} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("admin /team unexpectedly contained %q", forbidden)
			}
		}
	})

	t.Run("inspector/team", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/team", nil)
		req = req.WithContext(auth.WithUser(req.Context(), inspector))
		rr := httptest.NewRecorder()
		pages.Team(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		for _, want := range []string{
			`Add contractor`,
			`<input type="hidden" id="team-role" name="role" value="contractor">`,
			`id="team-email"`,
			`Send invite`,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("inspector /team missing %q", want)
			}
		}
		for _, forbidden := range []string{
			`<select id="team-role"`,
			`>Actions<`,
			`id="team-deactivated-section"`,
			`id="team-password"`,
			`Initial password`,
		} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("inspector /team unexpectedly contained %q", forbidden)
			}
		}
	})

	t.Run("contractor/team forbidden", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/team", nil)
		req = req.WithContext(auth.WithUser(req.Context(), contractor))
		rr := httptest.NewRecorder()
		pages.Team(rr, req)
		if rr.Code != http.StatusForbidden {
			t.Fatalf("contractor /team status = %d, want 403", rr.Code)
		}
	})

	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		target  string
	}{
		{name: "login", handler: pages.Login, target: "/login"},
		{name: "setup", handler: pages.Setup, target: "/setup"},
		{name: "reset_password", handler: pages.ResetPassword, target: "/reset-password?token=sample"},
	} {
		t.Run(tc.name+"/password-eye", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			rr := httptest.NewRecorder()
			tc.handler(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
			}
			body := rr.Body.String()
			if !strings.Contains(body, `class="password-toggle-btn"`) {
				t.Fatalf("%s missing class=\"password-toggle-btn\"", tc.name)
			}
			if tc.name == "login" && !strings.Contains(body, `href="/forgot-password"`) {
				t.Fatalf("login page missing Forgot password? link")
			}
		})
	}

	t.Run("accept_invite/states", func(t *testing.T) {
		authSvc := service.NewAuthService(repo)
		pages.SetAuthService(authSvc)
		ctx := context.Background()
		adminUser, _, err := authSvc.SetupFirstInspectorWithEmail(ctx, "Site Admin", "admin", "admin@example.com", "password123")
		if err != nil {
			t.Fatal(err)
		}
		_, rawToken, err := authSvc.InviteUserByActor(ctx, adminUser, "Jordan", "jordan", "jordan@example.com", model.RoleContractor)
		if err != nil {
			t.Fatal(err)
		}

		// Valid token renders password form with eye toggle.
		req := httptest.NewRequest(http.MethodGet, "/invite?token="+url.QueryEscape(rawToken), nil)
		rr := httptest.NewRecorder()
		pages.AcceptInvite(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("valid invite status = %d", rr.Code)
		}
		body := rr.Body.String()
		if !strings.Contains(body, `class="password-toggle-btn"`) || !strings.Contains(body, `id="invite-form"`) {
			t.Fatalf("valid /invite missing invite form or password toggle")
		}

		// Invalid token renders invalid/expired message without form.
		reqBad := httptest.NewRequest(http.MethodGet, "/invite?token=badtoken", nil)
		rrBad := httptest.NewRecorder()
		pages.AcceptInvite(rrBad, reqBad)
		if rrBad.Code != http.StatusOK {
			t.Fatalf("invalid invite status = %d", rrBad.Code)
		}
		badBody := rrBad.Body.String()
		if strings.Contains(badBody, `id="invite-form"`) || !strings.Contains(badBody, `Invite link invalid or expired`) {
			t.Fatalf("invalid /invite should hide form and show invalid message, got:\n%s", badBody)
		}
	})

	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		target  string
		wantID  string
	}{
		{name: "defects", handler: pages.Defects, target: "/defects", wantID: `id="export-pdf"`},
		{name: "overview", handler: pages.Overview, target: "/overview"},
	} {
		t.Run(tc.name+"/export-pdf", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			req = req.WithContext(auth.WithUser(req.Context(), inspector))
			rr := httptest.NewRecorder()
			tc.handler(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
			}
			body := rr.Body.String()
			if !strings.Contains(body, `/api/defects/export.pdf`) {
				t.Fatalf("%s missing /api/defects/export.pdf", tc.name)
			}
			if tc.wantID != "" && !strings.Contains(body, tc.wantID) {
				t.Fatalf("%s missing %s", tc.name, tc.wantID)
			}
			if tc.name == "defects" {
				for _, want := range []string{`id="export-menu"`, `id="export-csv"`, `id="export-print"`, `/reports/print`} {
					if !strings.Contains(body, want) {
						t.Fatalf("%s missing %s", tc.name, want)
					}
				}
			} else {
				for _, forbidden := range []string{`export-csv`, `/reports/print`} {
					if strings.Contains(body, forbidden) {
						t.Fatalf("%s unexpectedly contained %q", tc.name, forbidden)
					}
				}
			}
		})
	}
}

func TestEmptyStatesByRole(t *testing.T) {
	repo, err := repository.Open(filepath.Join(t.TempDir(), "empty_roles.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	pages, err := New(service.New(repo), "../../templates")
	if err != nil {
		t.Fatal(err)
	}

	users := []model.User{
		{ID: 1, Username: "admin", DisplayName: "Site Admin", Role: model.RoleAdmin, Active: true},
		{ID: 2, Username: "inspector", DisplayName: "Alex Inspector", Role: model.RoleInspector, Active: true},
		{ID: 3, Username: "contractor", DisplayName: "Bob Contractor", Role: model.RoleContractor, Active: true},
		{ID: 4, Username: "viewer", DisplayName: "Pat Viewer", Role: model.RoleViewer, Active: true},
	}

	for _, u := range users {
		isInspector := u.Role == model.RoleAdmin || u.Role == model.RoleInspector

		t.Run("overview/"+string(u.Role), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/overview", nil)
			req = req.WithContext(auth.WithUser(req.Context(), u))
			rr := httptest.NewRecorder()
			pages.Overview(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
			}
			body := rr.Body.String()
			if !strings.Contains(body, "No observations yet") {
				t.Fatalf("expected 'No observations yet' for %s", u.Role)
			}
			if isInspector {
				if !strings.Contains(body, "Report your first defect") {
					t.Fatalf("expected 'Report your first defect' for %s", u.Role)
				}
			} else {
				if !strings.Contains(body, "Site observations will appear here once recorded.") {
					t.Fatalf("expected neutral overview empty state for %s", u.Role)
				}
				if strings.Contains(body, "Report your first defect") {
					t.Fatalf("unexpected 'Report your first defect' for %s", u.Role)
				}
			}
		})

		t.Run("defects/"+string(u.Role), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/defects", nil)
			req = req.WithContext(auth.WithUser(req.Context(), u))
			rr := httptest.NewRecorder()
			pages.Defects(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
			}
			body := rr.Body.String()
			if isInspector {
				if !strings.Contains(body, "No defects yet. Select Report defect to add your first observation.") {
					t.Fatalf("expected inspector defects empty state for %s", u.Role)
				}
			} else {
				if !strings.Contains(body, "No defects recorded yet.") {
					t.Fatalf("expected neutral defects empty state for %s", u.Role)
				}
				if strings.Contains(body, "Report your first") {
					t.Fatalf("unexpected 'Report your first' for %s", u.Role)
				}
			}
		})
	}
}

func TestDefectsPagePWAManifestMobileNavAndCameraCapture(t *testing.T) {
	repo, err := repository.Open(filepath.Join(t.TempDir(), "pwa_mobile.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	pages, err := New(service.New(repo), "../../templates")
	if err != nil {
		t.Fatal(err)
	}

	inspector := model.User{
		ID:          1,
		Username:    "inspector",
		DisplayName: "Alex Inspector",
		Role:        model.RoleInspector,
		Active:      true,
	}
	viewer := model.User{
		ID:          2,
		Username:    "viewer",
		DisplayName: "Pat Viewer",
		Role:        model.RoleViewer,
		Active:      true,
	}

	t.Run("inspector/defects", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/defects", nil)
		req = req.WithContext(auth.WithUser(req.Context(), inspector))
		rr := httptest.NewRecorder()
		pages.Defects(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		for _, want := range []string{
			`<meta name="theme-color" content="#6100fe">`,
			`<meta name="mobile-web-app-capable" content="yes">`,
			`<link rel="manifest" href="/manifest.webmanifest">`,
			`class="mobile-bottom-nav"`,
			`id="report-camera-input"`,
			`id="edit-camera-input"`,
			`capture="environment"`,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("/defects missing %q", want)
			}
		}
	})

	t.Run("viewer/defects hides upload and camera inputs", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/defects", nil)
		req = req.WithContext(auth.WithUser(req.Context(), viewer))
		rr := httptest.NewRecorder()
		pages.Defects(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		for _, want := range []string{
			`<link rel="manifest" href="/manifest.webmanifest">`,
			`class="mobile-bottom-nav"`,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("viewer /defects missing %q", want)
			}
		}
		for _, forbidden := range []string{
			`id="report-camera-input"`,
			`id="edit-camera-input"`,
			`href="/team"`,
		} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("viewer /defects unexpectedly contained %q", forbidden)
			}
		}
	})
}

func TestDefectsPageBulkActionBarAndShortcutHints(t *testing.T) {
	repo, err := repository.Open(filepath.Join(t.TempDir(), "bulk_bar.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	pages, err := New(service.New(repo), "../../templates")
	if err != nil {
		t.Fatal(err)
	}

	inspector := model.User{
		ID:          1,
		Username:    "inspector",
		DisplayName: "Alex Inspector",
		Role:        model.RoleInspector,
		Active:      true,
	}
	contractor := model.User{
		ID:          2,
		Username:    "contractor",
		DisplayName: "Bob Contractor",
		Role:        model.RoleContractor,
		Active:      true,
	}

	t.Run("inspector renders bulk action bar and keyboard hints", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/defects", nil)
		req = req.WithContext(auth.WithUser(req.Context(), inspector))
		rr := httptest.NewRecorder()
		pages.Defects(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		for _, want := range []string{
			`id="bulk-action-bar"`,
			`id="bulk-select-all"`,
			`id="bulk-selected-count"`,
			`data-bulk-status="In progress"`,
			`data-bulk-status="Ready for review"`,
			`data-bulk-status="Resolved"`,
			`id="bulk-clear-btn"`,
			`class="kbd-hints"`,
			`<kbd>/</kbd> Search`,
			`<kbd>N</kbd> New`,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("inspector /defects missing %q", want)
			}
		}
	})

	t.Run("contractor omits bulk action bar and new-defect shortcut hint", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/defects", nil)
		req = req.WithContext(auth.WithUser(req.Context(), contractor))
		rr := httptest.NewRecorder()
		pages.Defects(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		if !strings.Contains(body, `class="kbd-hints"`) || !strings.Contains(body, `<kbd>/</kbd> Search`) {
			t.Fatalf("contractor /defects missing search shortcut hint")
		}
		for _, forbidden := range []string{
			`id="bulk-action-bar"`,
			`id="bulk-select-all"`,
			`<kbd>N</kbd> New`,
		} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("contractor /defects unexpectedly contained %q", forbidden)
			}
		}
	})
}
