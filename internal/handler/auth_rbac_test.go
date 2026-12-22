package handler

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"siteinspect/internal/mailer"
	"siteinspect/internal/middleware"
	"siteinspect/internal/model"
	"siteinspect/internal/repository"
	"siteinspect/internal/service"
)

func newFullAuthTestEnv(t *testing.T) (*apiEnv, func(method, target, body string, sess *http.Cookie) *httptest.ResponseRecorder) {
	t.Helper()
	tmp := t.TempDir()
	tplDir := filepath.Join(tmp, "templates")
	if err := os.MkdirAll(tplDir, 0700); err != nil {
		t.Fatal(err)
	}
	// Minimal valid templates so auth/team/page routing tests don't depend on parallel UI edits.
	for name, content := range map[string]string{
		"landing.html":         `<html><body>landing:{{.IsAuthenticated}}:{{.HasUsers}}</body></html>`,
		"index.html":           `<html><body>home:{{.User.Username}}:{{.Summary.ReadyForReview}}</body></html>`,
		"defects.html":         `<html><body>defects:{{.User.Role}}</body></html>`,
		"floor_plans.html":     `<html><body>plans:{{.User.Role}}</body></html>`,
		"team.html":            `<html><body>team:{{.User.Username}}:{{.IsInspector}}</body></html>`,
		"login.html":           `<html><body>login:{{.CSRF}}</body></html>`,
		"setup.html":           `<html><body>setup:{{.CSRF}}</body></html>`,
		"forgot_password.html": `<html><body>forgot:{{.CSRF}}</body></html>`,
		"reset_password.html":  `<html><body>reset:{{.CSRF}}:{{.Token}}</body></html>`,
		"accept_invite.html":   `<html><body>invite:{{.CSRF}}:{{.Valid}}:{{.Token}}</body></html>`,
	} {
		if err := os.WriteFile(filepath.Join(tplDir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}

	repo, err := repository.Open(filepath.Join(tmp, "rbac.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.Close() })

	uploadsDir := filepath.Join(tmp, "uploads")
	svc := service.NewWithUploads(repo, uploadsDir)
	authSvc := service.NewAuthService(repo)
	pages, err := New(svc, tplDir)
	if err != nil {
		t.Fatal(err)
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
	mux.HandleFunc("GET /login", pages.Login)
	mux.HandleFunc("GET /setup", pages.Setup)
	mux.HandleFunc("GET /forgot-password", pages.ForgotPassword)
	mux.HandleFunc("GET /reset-password", pages.ResetPassword)
	mux.HandleFunc("GET /invite", pages.AcceptInvite)
	api.RegisterRoutes(mux)

	secured := middleware.Security(middleware.RequireAuth(mux, authSvc, false), "http://example.com")

	// Fetch initial CSRF cookie from public /setup.
	rr := httptest.NewRecorder()
	secured.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "http://example.com/setup", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /setup = %d", rr.Code)
	}
	var csrfCookie *http.Cookie
	for _, c := range rr.Result().Cookies() {
		if c.Name == "siteinspect_csrf" {
			csrfCookie = c
		}
	}
	if csrfCookie == nil {
		t.Fatal("missing csrf cookie")
	}

	env := &apiEnv{repo: repo, authSvc: authSvc, api: api, uploadsDir: uploadsDir, handler: secured, cookie: csrfCookie}
	do := func(method, target, body string, sess *http.Cookie) *httptest.ResponseRecorder {
		var r *http.Request
		if body != "" {
			r = httptest.NewRequest(method, "http://example.com"+target, strings.NewReader(body))
		} else {
			r = httptest.NewRequest(method, "http://example.com"+target, nil)
		}
		r.Header.Set("Origin", "http://example.com")
		r.AddCookie(csrfCookie)
		if sess != nil {
			r.AddCookie(sess)
		}
		if method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions {
			r.Header.Set("X-CSRF-Token", csrfCookie.Value)
			if method != http.MethodDelete && body != "" {
				r.Header.Set("Content-Type", "application/json")
			}
		}
		rec := httptest.NewRecorder()
		secured.ServeHTTP(rec, r)
		return rec
	}
	return env, do
}

func findCookie(rr *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rr.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestAuthSetupLoginLogoutAndTeamAPI(t *testing.T) {
	_, do := newFullAuthTestEnv(t)

	// 1. Before any user exists: public landing page returns 200 OK, protected page redirects 303 -> /setup, API returns 401 setup_required.
	rr := do(http.MethodGet, "/", "", nil)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "landing:false:false") {
		t.Fatalf("unauth GET / before setup: %d body=%q", rr.Code, rr.Body.String())
	}
	rr = do(http.MethodGet, "/overview", "", nil)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/setup" {
		t.Fatalf("unauth GET /overview before setup: %d loc=%q", rr.Code, rr.Header().Get("Location"))
	}
	assertAPIError(t, do(http.MethodGet, "/api/defects", "", nil), http.StatusUnauthorized, "setup_required")

	// 2. Setup rejects short password, succeeds with valid inspector, rejects second setup with 409.
	assertAPIError(t, do(http.MethodPost, "/api/auth/setup", `{"display_name":"Alex","username":"alex","password":"short"}`, nil), http.StatusUnprocessableEntity, "validation_error")

	setupRR := do(http.MethodPost, "/api/auth/setup", `{"display_name":"Alex Admin","username":"alex","password":"password123"}`, nil)
	if setupRR.Code != http.StatusCreated {
		t.Fatalf("setup = %d %s", setupRR.Code, setupRR.Body.String())
	}
	if !strings.Contains(setupRR.Body.String(), `"role":"admin"`) {
		t.Fatalf("expected initial setup user to have admin role, got: %s", setupRR.Body.String())
	}
	if strings.Contains(setupRR.Body.String(), "password_hash") || strings.Contains(setupRR.Body.String(), "pbkdf2") {
		t.Fatalf("password hash leaked in setup response: %s", setupRR.Body.String())
	}
	adminSess := findCookie(setupRR, "siteinspect_session")
	if adminSess == nil || !adminSess.HttpOnly || adminSess.SameSite != http.SameSiteLaxMode {
		t.Fatalf("invalid session cookie: %+v", adminSess)
	}

	assertAPIError(t, do(http.MethodPost, "/api/auth/setup", `{"display_name":"Second","username":"second","password":"password123"}`, nil), http.StatusConflict, "conflict")

	// After setup, unauthenticated protected pages redirect to /login and API returns 401 unauthorized.
	rr = do(http.MethodGet, "/defects", "", nil)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/login" {
		t.Fatalf("unauth GET /defects after setup: %d loc=%q", rr.Code, rr.Header().Get("Location"))
	}
	rr = do(http.MethodGet, "/overview", "", nil)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/login" {
		t.Fatalf("unauth GET /overview after setup: %d loc=%q", rr.Code, rr.Header().Get("Location"))
	}
	assertAPIError(t, do(http.MethodGet, "/api/defects", "", nil), http.StatusUnauthorized, "unauthorized")

	// 3. GET /api/auth/me returns admin.
	meRR := do(http.MethodGet, "/api/auth/me", "", adminSess)
	if meRR.Code != http.StatusOK || !strings.Contains(meRR.Body.String(), `"username":"alex"`) || !strings.Contains(meRR.Body.String(), `"role":"admin"`) {
		t.Fatalf("GET /api/auth/me = %d %s", meRR.Code, meRR.Body.String())
	}

	// 4. Admin accesses /team, creates contractor/inspector/viewer, cannot create second admin, cannot self-deactivate/demote, and can update other users.
	if rr := do(http.MethodGet, "/team", "", adminSess); rr.Code != http.StatusOK {
		t.Fatalf("admin GET /team = %d", rr.Code)
	}
	assertAPIError(t, do(http.MethodPost, "/api/users", `{"display_name":"Second Admin","username":"admin2","role":"admin","password":"password123"}`, adminSess), http.StatusForbidden, "forbidden")

	cRR := do(http.MethodPost, "/api/users", `{"display_name":"Bob Builder","username":"bob","role":"contractor","trade":"Electrical","password":"password123"}`, adminSess)
	if cRR.Code != http.StatusCreated {
		t.Fatalf("create contractor = %d %s", cRR.Code, cRR.Body.String())
	}
	iRR := do(http.MethodPost, "/api/users", `{"display_name":"Sam Inspector","username":"sam","role":"inspector","password":"password123"}`, adminSess)
	if iRR.Code != http.StatusCreated {
		t.Fatalf("create inspector = %d %s", iRR.Code, iRR.Body.String())
	}
	vRR := do(http.MethodPost, "/api/users", `{"display_name":"Vera Viewer","username":"vera","role":"viewer","password":"password123"}`, adminSess)
	if vRR.Code != http.StatusCreated {
		t.Fatalf("create viewer = %d %s", vRR.Code, vRR.Body.String())
	}
	assertAPIError(t, do(http.MethodPatch, "/api/users/1", `{"active":false}`, adminSess), http.StatusBadRequest, "bad_request")
	assertAPIError(t, do(http.MethodPatch, "/api/users/1", `{"role":"inspector"}`, adminSess), http.StatusBadRequest, "bad_request")

	// Deactivating Bob revokes his ability to sign in, and reactivating restores it.
	if rr := do(http.MethodPatch, "/api/users/2", `{"active":false}`, adminSess); rr.Code != http.StatusOK {
		t.Fatalf("deactivate contractor = %d %s", rr.Code, rr.Body.String())
	}
	assertAPIError(t, do(http.MethodPost, "/api/auth/login", `{"username":"bob","password":"password123"}`, nil), http.StatusUnauthorized, "unauthorized")
	if rr := do(http.MethodPatch, "/api/users/2", `{"active":true}`, adminSess); rr.Code != http.StatusOK {
		t.Fatalf("reactivate contractor = %d %s", rr.Code, rr.Body.String())
	}

	// 5. Logout without Content-Type succeeds (204) and invalidates session.
	logoutRR := do(http.MethodPost, "/api/auth/logout", "", adminSess)
	if logoutRR.Code != http.StatusNoContent {
		t.Fatalf("logout = %d %s", logoutRR.Code, logoutRR.Body.String())
	}
	assertAPIError(t, do(http.MethodGet, "/api/auth/me", "", adminSess), http.StatusUnauthorized, "unauthorized")
}

func TestFourRoleUserManagementRBAC(t *testing.T) {
	env, do := newFullAuthTestEnv(t)

	ctx := context.Background()
	_, adminToken, err := env.authSvc.SetupFirstInspector(ctx, "Alex Admin", "alex", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.authSvc.CreateUser(ctx, "Sam Inspector", "sam", model.RoleInspector, "", "password123"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.authSvc.CreateUser(ctx, "Bob Builder", "bob", model.RoleContractor, "Electrical", "password123"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.authSvc.CreateUser(ctx, "Vera Viewer", "vera", model.RoleViewer, "Client", "password123"); err != nil {
		t.Fatal(err)
	}
	_, inspectorToken, err := env.authSvc.Login(ctx, "sam", "password123")
	if err != nil {
		t.Fatal(err)
	}
	_, contractorToken, err := env.authSvc.Login(ctx, "bob", "password123")
	if err != nil {
		t.Fatal(err)
	}
	_, viewerToken, err := env.authSvc.Login(ctx, "vera", "password123")
	if err != nil {
		t.Fatal(err)
	}
	adminSess := &http.Cookie{Name: "siteinspect_session", Value: adminToken}
	inspectorSess := &http.Cookie{Name: "siteinspect_session", Value: inspectorToken}
	contractorSess := &http.Cookie{Name: "siteinspect_session", Value: contractorToken}
	viewerSess := &http.Cookie{Name: "siteinspect_session", Value: viewerToken}

	// Admin has full user management (except creating second admin or self-demoting/deactivating).
	if rr := do(http.MethodGet, "/team", "", adminSess); rr.Code != http.StatusOK {
		t.Fatalf("admin GET /team = %d, want 200", rr.Code)
	}
	if rr := do(http.MethodPatch, "/api/users/3", `{"active":false}`, adminSess); rr.Code != http.StatusOK {
		t.Fatalf("admin deactivate contractor = %d %s", rr.Code, rr.Body.String())
	}
	if rr := do(http.MethodPatch, "/api/users/3", `{"active":true}`, adminSess); rr.Code != http.StatusOK {
		t.Fatalf("admin reactivate contractor = %d %s", rr.Code, rr.Body.String())
	}
	_, contractorToken, err = env.authSvc.Login(ctx, "bob", "password123")
	if err != nil {
		t.Fatalf("contractor login after reactivation: %v", err)
	}
	contractorSess = &http.Cookie{Name: "siteinspect_session", Value: contractorToken}

	// Inspector CAN access /team and CAN create contractor, CANNOT create admin/inspector/viewer, and CANNOT PATCH /api/users/{id}.
	if rr := do(http.MethodGet, "/team", "", inspectorSess); rr.Code != http.StatusOK {
		t.Fatalf("inspector GET /team = %d, want 200", rr.Code)
	}
	if rr := do(http.MethodPost, "/api/users", `{"display_name":"Pat Plumber","username":"pat","role":"contractor","trade":"Plumbing","password":"password123"}`, inspectorSess); rr.Code != http.StatusCreated {
		t.Fatalf("inspector create contractor = %d %s", rr.Code, rr.Body.String())
	}
	assertAPIError(t, do(http.MethodPost, "/api/users", `{"display_name":"Bad Admin","username":"badadmin","role":"admin","password":"password123"}`, inspectorSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodPost, "/api/users", `{"display_name":"Bad Insp","username":"badinsp","role":"inspector","password":"password123"}`, inspectorSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodPost, "/api/users", `{"display_name":"Bad View","username":"badview","role":"viewer","password":"password123"}`, inspectorSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodPatch, "/api/users/3", `{"active":false}`, inspectorSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodPatch, "/api/users/3", `{"active":true}`, inspectorSess), http.StatusForbidden, "forbidden")

	// Contractor and Viewer remain blocked from /team, POST /api/users, and PATCH /api/users/{id}.
	if rr := do(http.MethodGet, "/team", "", contractorSess); rr.Code != http.StatusForbidden {
		t.Fatalf("contractor GET /team = %d, want 403", rr.Code)
	}
	assertAPIError(t, do(http.MethodPost, "/api/users", `{"display_name":"Z","username":"zed","role":"contractor","password":"password123"}`, contractorSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodPatch, "/api/users/3", `{"trade":"Plumbing"}`, contractorSess), http.StatusForbidden, "forbidden")

	if rr := do(http.MethodGet, "/team", "", viewerSess); rr.Code != http.StatusForbidden {
		t.Fatalf("viewer GET /team = %d, want 403", rr.Code)
	}
	assertAPIError(t, do(http.MethodPost, "/api/users", `{"display_name":"Z","username":"zedv","role":"contractor","password":"password123"}`, viewerSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodPatch, "/api/users/3", `{"active":false}`, viewerSess), http.StatusForbidden, "forbidden")
}

func TestRBACAndReadyForReviewWorkflow(t *testing.T) {
	env, do := newFullAuthTestEnv(t)

	// Seed admin, inspector, contractor, viewer directly via AuthService to stay well under rate-limit burst.
	ctx := context.Background()
	_, adminToken, err := env.authSvc.SetupFirstInspector(ctx, "Alex Admin", "alex", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.authSvc.CreateUser(ctx, "Sam Inspector", "sam", model.RoleInspector, "", "password123"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.authSvc.CreateUser(ctx, "Bob Builder", "bob", model.RoleContractor, "Electrical", "password123"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.authSvc.CreateUser(ctx, "Vera Viewer", "vera", model.RoleViewer, "Client", "password123"); err != nil {
		t.Fatal(err)
	}
	_, inspectorToken, err := env.authSvc.Login(ctx, "sam", "password123")
	if err != nil {
		t.Fatal(err)
	}
	_, contractorToken, err := env.authSvc.Login(ctx, "bob", "password123")
	if err != nil {
		t.Fatal(err)
	}
	_, viewerToken, err := env.authSvc.Login(ctx, "vera", "password123")
	if err != nil {
		t.Fatal(err)
	}
	adminSess := &http.Cookie{Name: "siteinspect_session", Value: adminToken}
	inspectorSess := &http.Cookie{Name: "siteinspect_session", Value: inspectorToken}
	contractorSess := &http.Cookie{Name: "siteinspect_session", Value: contractorToken}
	viewerSess := &http.Cookie{Name: "siteinspect_session", Value: viewerToken}

	// Admin and Inspector both retain full defect/project/resolve powers.
	dRR := do(http.MethodPost, "/api/defects", `{"title":"Loose conduit","location":"Level 2","priority":"High"}`, adminSess)
	if dRR.Code != http.StatusCreated {
		t.Fatalf("admin create defect = %d %s", dRR.Code, dRR.Body.String())
	}
	d2RR := do(http.MethodPost, "/api/defects", `{"title":"Damaged tile","location":"Level 1","priority":"Low"}`, inspectorSess)
	if d2RR.Code != http.StatusCreated {
		t.Fatalf("inspector create defect = %d %s", d2RR.Code, d2RR.Body.String())
	}
	if rr := do(http.MethodPost, "/api/projects", `{"name":"Annex","code":"ANX-1","location":"West"}`, inspectorSess); rr.Code != http.StatusCreated {
		t.Fatalf("inspector create project = %d %s", rr.Code, rr.Body.String())
	}
	if rr := do(http.MethodPost, "/api/projects", `{"name":"South Wing","code":"SW-1","location":"South"}`, adminSess); rr.Code != http.StatusCreated {
		t.Fatalf("admin create project = %d %s", rr.Code, rr.Body.String())
	}

	// Contractor forbidden on inspector/admin-only defect routes.
	assertAPIError(t, do(http.MethodPost, "/api/defects", `{"title":"X","location":"Y","priority":"Low"}`, contractorSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodPatch, "/api/defects/1", `{"title":"X"}`, contractorSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodDelete, "/api/defects/1", "", contractorSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodPut, "/api/defects/1/pin", `{"floor_plan_id":1,"pin_x":0.5,"pin_y":0.5}`, contractorSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodPost, "/api/defects/1/status", `{"status":"Resolved"}`, contractorSess), http.StatusForbidden, "forbidden")

	// Contractor CAN read GET /api/users, add note (auto-stamped author), and transition Open -> In progress -> Ready for review.
	if rr := do(http.MethodGet, "/api/users", "", contractorSess); rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "pbkdf2") {
		t.Fatalf("contractor GET /api/users = %d %s", rr.Code, rr.Body.String())
	}
	noteRR := do(http.MethodPost, "/api/defects/1/notes", `{"author":"Spoofed","body":"Starting conduit clamp repair"}`, contractorSess)
	if noteRR.Code != http.StatusCreated {
		t.Fatalf("contractor add note = %d %s", noteRR.Code, noteRR.Body.String())
	}
	var noteResp struct {
		Note model.Note `json:"note"`
	}
	if err := json.Unmarshal(noteRR.Body.Bytes(), &noteResp); err != nil {
		t.Fatal(err)
	}
	if noteResp.Note.Author != "Bob Builder" {
		t.Fatalf("expected auto-stamped author 'Bob Builder', got %q", noteResp.Note.Author)
	}

	st1 := do(http.MethodPost, "/api/defects/1/status", `{"status":"In progress"}`, contractorSess)
	if st1.Code != http.StatusOK || !strings.Contains(st1.Body.String(), `"status":"In progress"`) {
		t.Fatalf("contractor Open->In progress = %d %s", st1.Code, st1.Body.String())
	}
	st2 := do(http.MethodPost, "/api/defects/1/status", `{"status":"Ready for review","note":"Clamps secured and tested"}`, contractorSess)
	if st2.Code != http.StatusOK || !strings.Contains(st2.Body.String(), `"status":"Ready for review"`) || !strings.Contains(st2.Body.String(), `"ready_for_review":1`) {
		t.Fatalf("contractor In progress->Ready for review = %d %s", st2.Code, st2.Body.String())
	}
	assertAPIError(t, do(http.MethodPost, "/api/defects/1/status", `{"status":"In progress"}`, contractorSess), http.StatusForbidden, "forbidden")

	// Viewer is read-only everywhere.
	if rr := do(http.MethodGet, "/api/defects", "", viewerSess); rr.Code != http.StatusOK {
		t.Fatalf("viewer GET /api/defects = %d", rr.Code)
	}
	assertAPIError(t, do(http.MethodPost, "/api/defects/1/notes", `{"body":"nope"}`, viewerSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodPost, "/api/defects/1/status", `{"status":"In progress"}`, viewerSess), http.StatusForbidden, "forbidden")

	// Inspector verifies and resolves Ready for review -> Resolved, and Admin can resolve defect 2.
	st3 := do(http.MethodPost, "/api/defects/1/status", `{"status":"Resolved","note":"Verified on site"}`, inspectorSess)
	if st3.Code != http.StatusOK || !strings.Contains(st3.Body.String(), `"status":"Resolved"`) {
		t.Fatalf("inspector Ready for review->Resolved = %d %s", st3.Code, st3.Body.String())
	}
	st4 := do(http.MethodPost, "/api/defects/2/status", `{"status":"Resolved","note":"Verified by admin"}`, adminSess)
	if st4.Code != http.StatusOK || !strings.Contains(st4.Body.String(), `"status":"Resolved"`) {
		t.Fatalf("admin Open->Resolved = %d %s", st4.Code, st4.Body.String())
	}

	notes, err := env.repo.ListNotes(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) < 5 {
		t.Fatalf("expected >=5 audit/comment notes, got %d: %+v", len(notes), notes)
	}
}

func TestBootstrapInitialInspector(t *testing.T) {
	repo, err := repository.Open(filepath.Join(t.TempDir(), "boot.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	authSvc := service.NewAuthService(repo)
	ctx := context.Background()

	if err := authSvc.BootstrapInitialInspector(ctx, "chief", "supersecret123"); err != nil {
		t.Fatalf("BootstrapInitialInspector: %v", err)
	}
	u, _, err := authSvc.Login(ctx, "chief", "supersecret123")
	if err != nil || u.Role != model.RoleAdmin || u.DisplayName != "Workspace Admin" {
		t.Fatalf("bootstrapped login failed: %+v, %v", u, err)
	}
	// Idempotent when users already exist.
	if err := authSvc.BootstrapInitialInspector(ctx, "other", "anothersecret123"); err != nil {
		t.Fatalf("second bootstrap should be no-op: %v", err)
	}
	users, err := authSvc.ListUsers(ctx)
	if err != nil || len(users) != 1 {
		t.Fatalf("expected 1 user after idempotent bootstrap, got %d", len(users))
	}
}

func TestSelfOnlyPasswordChange(t *testing.T) {
	env, do := newFullAuthTestEnv(t)

	ctx := context.Background()
	_, adminToken, err := env.authSvc.SetupFirstInspector(ctx, "Alex Admin", "alex", "password123")
	if err != nil {
		t.Fatal(err)
	}
	inspector, err := env.authSvc.CreateUser(ctx, "Sam Inspector", "sam", model.RoleInspector, "", "password123")
	if err != nil {
		t.Fatal(err)
	}
	contractor, err := env.authSvc.CreateUser(ctx, "Bob Builder", "bob", model.RoleContractor, "", "password123")
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := env.authSvc.CreateUser(ctx, "Vera Viewer", "vera", model.RoleViewer, "", "password123")
	if err != nil {
		t.Fatal(err)
	}
	_, inspectorToken, err := env.authSvc.Login(ctx, "sam", "password123")
	if err != nil {
		t.Fatal(err)
	}
	_, contractorToken, err := env.authSvc.Login(ctx, "bob", "password123")
	if err != nil {
		t.Fatal(err)
	}
	_, viewerToken, err := env.authSvc.Login(ctx, "vera", "password123")
	if err != nil {
		t.Fatal(err)
	}

	adminSess := &http.Cookie{Name: "siteinspect_session", Value: adminToken}
	inspectorSess := &http.Cookie{Name: "siteinspect_session", Value: inspectorToken}
	contractorSess := &http.Cookie{Name: "siteinspect_session", Value: contractorToken}
	viewerSess := &http.Cookie{Name: "siteinspect_session", Value: viewerToken}

	// Unauthenticated call is rejected.
	assertAPIError(t, do(http.MethodPost, "/api/auth/password", `{"current_password":"password123","new_password":"newpassword123"}`, nil), http.StatusUnauthorized, "unauthorized")

	// Admin CANNOT change another user's password via PATCH /api/users/{id}.
	assertAPIError(t, do(http.MethodPatch, "/api/users/2", `{"password":"newpassword123"}`, adminSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodPatch, "/api/users/3", `{"password":"newpassword123"}`, adminSess), http.StatusForbidden, "forbidden")
	assertAPIError(t, do(http.MethodPatch, "/api/users/4", `{"password":"newpassword123"}`, adminSess), http.StatusForbidden, "forbidden")
	if inspector.ID != 2 || contractor.ID != 3 || viewer.ID != 4 {
		t.Fatalf("unexpected IDs: inspector=%d contractor=%d viewer=%d", inspector.ID, contractor.ID, viewer.ID)
	}

	// Wrong current_password returns 401 unauthorized; short new_password returns 422 validation_error.
	assertAPIError(t, do(http.MethodPost, "/api/auth/password", `{"current_password":"wrongpassword","new_password":"newpassword123"}`, adminSess), http.StatusUnauthorized, "unauthorized")
	assertAPIError(t, do(http.MethodPost, "/api/auth/password", `{"current_password":"password123","new_password":"short"}`, adminSess), http.StatusUnprocessableEntity, "validation_error")

	// Admin, Inspector, Contractor, and Viewer CAN change their own passwords via POST /api/auth/password.
	cases := []struct {
		name     string
		username string
		sess     *http.Cookie
		newPass  string
	}{
		{name: "admin", username: "alex", sess: adminSess, newPass: "admin-new-pw1"},
		{name: "inspector", username: "sam", sess: inspectorSess, newPass: "inspector-new-pw1"},
		{name: "contractor", username: "bob", sess: contractorSess, newPass: "contractor-new-pw1"},
		{name: "viewer", username: "vera", sess: viewerSess, newPass: "viewer-new-pw1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := do(http.MethodPost, "/api/auth/password", `{"current_password":"password123","new_password":"`+tc.newPass+`"}`, tc.sess)
			if rr.Code != http.StatusNoContent {
				t.Fatalf("%s POST /api/auth/password = %d %s", tc.name, rr.Code, rr.Body.String())
			}

			// Old password fails login, new password succeeds login.
			assertAPIError(t, do(http.MethodPost, "/api/auth/login", `{"username":"`+tc.username+`","password":"password123"}`, nil), http.StatusUnauthorized, "unauthorized")

			loginRR := do(http.MethodPost, "/api/auth/login", `{"username":"`+tc.username+`","password":"`+tc.newPass+`"}`, nil)
			if loginRR.Code != http.StatusOK {
				t.Fatalf("%s login with new password = %d %s", tc.name, loginRR.Code, loginRR.Body.String())
			}
		})
	}
}

func startMockSMTPServer(t *testing.T) (*mailer.Mailer, <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	messages := make(chan string, 16)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = c.Write([]byte("220 localhost ESMTP\r\n"))
				sc := bufio.NewScanner(c)
				var data strings.Builder
				inData := false
				for sc.Scan() {
					line := sc.Text()
					if inData {
						if line == "." {
							inData = false
							messages <- data.String()
							data.Reset()
							_, _ = c.Write([]byte("250 OK\r\n"))
							continue
						}
						data.WriteString(line + "\n")
						continue
					}
					upper := strings.ToUpper(line)
					switch {
					case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
						_, _ = c.Write([]byte("250-localhost\r\n250 OK\r\n"))
					case upper == "DATA":
						inData = true
						_, _ = c.Write([]byte("354 End data\r\n"))
					case upper == "QUIT":
						_, _ = c.Write([]byte("221 Bye\r\n"))
						return
					default:
						_, _ = c.Write([]byte("250 OK\r\n"))
					}
				}
			}(conn)
		}
	}()

	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return mailer.New(mailer.Config{
		Host: "127.0.0.1",
		Port: port,
		From: "SiteInspect <noreply@example.com>",
	}), messages
}

func TestInviteLifecycleAndRBAC(t *testing.T) {
	env, do := newFullAuthTestEnv(t)

	ctx := context.Background()
	_, adminToken, err := env.authSvc.SetupFirstInspectorWithEmail(ctx, "Alex Admin", "alex", "alex@example.com", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.authSvc.CreateUser(ctx, "Sam Inspector", "sam", model.RoleInspector, "", "password123"); err != nil {
		t.Fatal(err)
	}
	_, inspectorToken, err := env.authSvc.Login(ctx, "sam", "password123")
	if err != nil {
		t.Fatal(err)
	}
	adminSess := &http.Cookie{Name: "siteinspect_session", Value: adminToken}
	inspectorSess := &http.Cookie{Name: "siteinspect_session", Value: inspectorToken}

	// Admin invites Inspector (SMTP disabled -> invite_url returned, email_sent=false).
	invInspRR := do(http.MethodPost, "/api/users", `{"display_name":"Iris Inspector","username":"iris","email":"iris@example.com","role":"inspector"}`, adminSess)
	if invInspRR.Code != http.StatusCreated {
		t.Fatalf("admin invite inspector = %d %s", invInspRR.Code, invInspRR.Body.String())
	}
	var inspResp struct {
		User      model.User `json:"user"`
		InviteURL string     `json:"invite_url"`
		EmailSent bool       `json:"email_sent"`
	}
	if err := json.Unmarshal(invInspRR.Body.Bytes(), &inspResp); err != nil {
		t.Fatal(err)
	}
	if inspResp.EmailSent || !strings.HasPrefix(inspResp.InviteURL, "/invite?token=") || inspResp.User.Email != "iris@example.com" {
		t.Fatalf("unexpected invite response: %+v", inspResp)
	}

	// Admin invites Viewer.
	invViewRR := do(http.MethodPost, "/api/users", `{"display_name":"Vic Viewer","username":"vic","email":"vic@example.com","role":"viewer"}`, adminSess)
	if invViewRR.Code != http.StatusCreated {
		t.Fatalf("admin invite viewer = %d %s", invViewRR.Code, invViewRR.Body.String())
	}

	// Duplicate email rejected with 409 conflict.
	assertAPIError(t, do(http.MethodPost, "/api/users", `{"display_name":"Dup","username":"dupuser","email":"iris@example.com","role":"viewer"}`, adminSess), http.StatusConflict, "conflict")

	// Inspector invites Contractor (allowed -> 201 with invite_url) and CANNOT invite Inspector (403).
	invConRR := do(http.MethodPost, "/api/users", `{"display_name":"Carl Contractor","username":"carl","email":"carl@example.com","role":"contractor"}`, inspectorSess)
	if invConRR.Code != http.StatusCreated {
		t.Fatalf("inspector invite contractor = %d %s", invConRR.Code, invConRR.Body.String())
	}
	assertAPIError(t, do(http.MethodPost, "/api/users", `{"display_name":"Bad Insp","username":"badinsp2","email":"bad@example.com","role":"inspector"}`, inspectorSess), http.StatusForbidden, "forbidden")

	// Public GET /invite previews valid token cleanly.
	getInv := do(http.MethodGet, inspResp.InviteURL, "", nil)
	if getInv.Code != http.StatusOK || !strings.Contains(getInv.Body.String(), "invite:") || !strings.Contains(getInv.Body.String(), ":true:") {
		t.Fatalf("GET %s = %d %s", inspResp.InviteURL, getInv.Code, getInv.Body.String())
	}

	parsedURL, err := url.Parse(inspResp.InviteURL)
	if err != nil {
		t.Fatal(err)
	}
	rawToken := parsedURL.Query().Get("token")

	// Accept invite sets session cookie and grants access to /api/auth/me.
	acceptRR := do(http.MethodPost, "/api/auth/accept-invite", `{"token":"`+rawToken+`","password":"new-invite-pw1"}`, nil)
	if acceptRR.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/accept-invite = %d %s", acceptRR.Code, acceptRR.Body.String())
	}
	irisSess := findCookie(acceptRR, "siteinspect_session")
	if irisSess == nil {
		t.Fatal("expected session cookie after accepting invite")
	}
	meRR := do(http.MethodGet, "/api/auth/me", "", irisSess)
	if meRR.Code != http.StatusOK || !strings.Contains(meRR.Body.String(), `"username":"iris"`) {
		t.Fatalf("GET /api/auth/me after accept-invite = %d %s", meRR.Code, meRR.Body.String())
	}

	// Reusing the same invite token fails with 400.
	assertAPIError(t, do(http.MethodPost, "/api/auth/accept-invite", `{"token":"`+rawToken+`","password":"another-pw123"}`, nil), http.StatusBadRequest, "bad_request")
}

func TestPasswordResetLifecycle(t *testing.T) {
	env, do := newFullAuthTestEnv(t)
	smtpMailer, sentMsgs := startMockSMTPServer(t)
	env.api.SetMailer(smtpMailer, "http://example.com")

	ctx := context.Background()
	_, _, err := env.authSvc.SetupFirstInspectorWithEmail(ctx, "Alex Admin", "alex", "alex@example.com", "password123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.authSvc.CreateUserWithEmailByActor(ctx, model.User{Role: model.RoleAdmin}, "Bob Builder", "bob", "bob@example.com", model.RoleContractor, "Electrical", "old-password1"); err != nil {
		t.Fatal(err)
	}
	_, oldBobToken, err := env.authSvc.Login(ctx, "bob", "old-password1")
	if err != nil {
		t.Fatal(err)
	}
	oldBobSess := &http.Cookie{Name: "siteinspect_session", Value: oldBobToken}

	// Verify old session works before reset.
	if rr := do(http.MethodGet, "/api/auth/me", "", oldBobSess); rr.Code != http.StatusOK {
		t.Fatalf("old session pre-reset = %d", rr.Code)
	}

	// Unknown identifier returns generic 200 without sending email or leaking tokens.
	unknownRR := do(http.MethodPost, "/api/auth/forgot-password", `{"identifier":"nobody@example.com"}`, nil)
	if unknownRR.Code != http.StatusOK || strings.Contains(unknownRR.Body.String(), "token") {
		t.Fatalf("unknown forgot-password = %d %s", unknownRR.Code, unknownRR.Body.String())
	}

	// Known identifier returns the exact same generic 200 message and emails reset link.
	knownRR := do(http.MethodPost, "/api/auth/forgot-password", `{"identifier":"bob@example.com"}`, nil)
	if knownRR.Code != http.StatusOK || knownRR.Body.String() != unknownRR.Body.String() {
		t.Fatalf("known forgot-password = %d %s (want exact same body as unknown %q)", knownRR.Code, knownRR.Body.String(), unknownRR.Body.String())
	}

	var emailBody string
	select {
	case emailBody = <-sentMsgs:
	default:
		t.Fatal("expected password reset email to be sent")
	}
	re := regexp.MustCompile(`http://example\.com/reset-password\?token=([0-9a-f]+)`)
	match := re.FindStringSubmatch(emailBody)
	if len(match) != 2 {
		t.Fatalf("reset URL not found in email:\n%s", emailBody)
	}
	resetToken := match[1]

	// Public GET /reset-password renders token.
	getReset := do(http.MethodGet, "/reset-password?token="+resetToken, "", nil)
	if getReset.Code != http.StatusOK || !strings.Contains(getReset.Body.String(), resetToken) {
		t.Fatalf("GET /reset-password = %d %s", getReset.Code, getReset.Body.String())
	}

	// Complete reset: sets fresh session cookie, invalidates old sessions, updates password.
	resetRR := do(http.MethodPost, "/api/auth/reset-password", `{"token":"`+resetToken+`","password":"new-password99"}`, nil)
	if resetRR.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/reset-password = %d %s", resetRR.Code, resetRR.Body.String())
	}
	newBobSess := findCookie(resetRR, "siteinspect_session")
	if newBobSess == nil {
		t.Fatal("expected fresh session cookie after reset-password")
	}

	// Old session is revoked.
	assertAPIError(t, do(http.MethodGet, "/api/auth/me", "", oldBobSess), http.StatusUnauthorized, "unauthorized")

	// New session is valid.
	if rr := do(http.MethodGet, "/api/auth/me", "", newBobSess); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"username":"bob"`) {
		t.Fatalf("new session after reset = %d %s", rr.Code, rr.Body.String())
	}

	// Old password fails, new password succeeds, and reusing reset token fails (400).
	assertAPIError(t, do(http.MethodPost, "/api/auth/login", `{"username":"bob","password":"old-password1"}`, nil), http.StatusUnauthorized, "unauthorized")
	if rr := do(http.MethodPost, "/api/auth/login", `{"username":"bob","password":"new-password99"}`, nil); rr.Code != http.StatusOK {
		t.Fatalf("login with new password = %d %s", rr.Code, rr.Body.String())
	}
	assertAPIError(t, do(http.MethodPost, "/api/auth/reset-password", `{"token":"`+resetToken+`","password":"another-pw123"}`, nil), http.StatusBadRequest, "bad_request")
}

func TestPublicPWAManifestAndServiceWorkerRoutes(t *testing.T) {
	tmp := t.TempDir()
	repo, err := repository.Open(filepath.Join(tmp, "pwa_auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()

	authSvc := service.NewAuthService(repo)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
		http.ServeFile(w, r, "../../static/manifest.json")
	})
	mux.HandleFunc("GET /sw.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Service-Worker-Allowed", "/")
		http.ServeFile(w, r, "../../static/sw.js")
	})
	mux.HandleFunc("GET /overview", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	secured := middleware.Security(middleware.RequireAuth(mux, authSvc, false), "http://example.com")

	checkPublic := func(phase string) {
		t.Helper()
		for _, path := range []string{"/manifest.webmanifest", "/sw.js"} {
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				rr := httptest.NewRecorder()
				secured.ServeHTTP(rr, httptest.NewRequest(method, "http://example.com"+path, nil))
				if rr.Code != http.StatusOK {
					t.Fatalf("%s %s %s = %d (loc=%q), want 200", phase, method, path, rr.Code, rr.Header().Get("Location"))
				}
			}
		}
	}

	// Before initial setup (would otherwise redirect protected routes to /setup).
	checkPublic("before-setup")

	// After initial setup (would otherwise redirect protected routes to /login).
	if _, _, err := authSvc.SetupFirstInspector(context.Background(), "Alex Admin", "alex", "password123"); err != nil {
		t.Fatal(err)
	}
	checkPublic("after-setup")

	// Sanity check that protected routes still redirect to /login.
	rr := httptest.NewRecorder()
	secured.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "http://example.com/overview", nil))
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/login" {
		t.Fatalf("unauthenticated /overview = %d loc=%q, want 303 -> /login", rr.Code, rr.Header().Get("Location"))
	}
}
