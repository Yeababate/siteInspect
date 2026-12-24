package handler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"siteinspect/internal/auth"
	"siteinspect/internal/mailer"
	"siteinspect/internal/middleware"
	"siteinspect/internal/model"
	"siteinspect/internal/service"
)

type Pages struct {
	templates *template.Template
	defects   *service.DefectService
	authSvc   *service.AuthService
	mailer    *mailer.Mailer
	secure    bool
}

func (p *Pages) SetAuthService(authSvc *service.AuthService) {
	p.authSvc = authSvc
}

func (p *Pages) SetMailer(m *mailer.Mailer) {
	p.mailer = m
}

type pageBase struct {
	CSRF          string
	User          model.User
	IsAdmin       bool
	IsInspector   bool
	IsContractor  bool
	IsViewer      bool
	Projects      []model.Project
	ActiveProject model.Project
	ActiveNav     string
	PageTitle     string
}

type landingData struct {
	CSRF            string
	IsAuthenticated bool
	User            model.User
	HasUsers        bool
}

func (p *Pages) newPageBase(r *http.Request) (pageBase, error) {
	user, _ := auth.UserFromContext(r.Context())
	active, allProjects, err := resolveActiveProject(r, p.defects, p.secure)
	if err != nil {
		return pageBase{}, err
	}
	visible := make([]model.Project, 0, len(allProjects))
	for _, proj := range allProjects {
		if !proj.Archived || proj.ID == active.ID {
			visible = append(visible, proj)
		}
	}
	return pageBase{
		CSRF:          middleware.Token(r),
		User:          user,
		IsAdmin:       user.Role == model.RoleAdmin,
		IsInspector:   user.Role == model.RoleAdmin || user.Role == model.RoleInspector,
		IsContractor:  user.Role == model.RoleContractor,
		IsViewer:      user.Role == model.RoleViewer,
		Projects:      visible,
		ActiveProject: active,
	}, nil
}

type registerData struct {
	pageBase
	Defects []model.Defect
	Summary model.Summary
	Error   string
	Values  model.Defect
}

type ReportFloorPlan struct {
	Plan model.FloorPlan
	Pins []model.Defect
}

type ReportDefect struct {
	Defect        model.Defect
	Photos        []model.Photo
	OmittedPhotos int
	Notes         []model.Note
	FloorPlanName string
}

type reportData struct {
	pageBase
	Summary       model.Summary
	GeneratedAt   string
	FilterSummary string
	FloorPlans    []ReportFloorPlan
	Defects       []ReportDefect
}

func New(defects *service.DefectService, directory string) (*Pages, error) {
	return NewWithSecure(defects, directory, false)
}

func NewWithSecure(defects *service.DefectService, directory string, secure bool) (*Pages, error) {
	templates, err := template.ParseGlob(filepath.Join(directory, "*.html"))
	if err != nil {
		return nil, err
	}
	return &Pages{templates: templates, defects: defects, secure: secure}, nil
}

func (p *Pages) Landing(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	hasUsers := true
	if !ok && p.authSvc != nil {
		var err error
		hasUsers, err = p.authSvc.HasUsers(r.Context())
		if err != nil {
			slog.Error("check user count failed", "error", err)
			http.Error(w, "Unable to load page", http.StatusInternalServerError)
			return
		}
	}
	p.render(w, r, "landing.html", http.StatusOK, landingData{
		CSRF:            middleware.Token(r),
		IsAuthenticated: ok,
		User:            user,
		HasUsers:        hasUsers,
	})
}

func (p *Pages) Home(w http.ResponseWriter, r *http.Request) {
	p.Overview(w, r)
}

type overviewData struct {
	pageBase
	Summary           model.Summary
	Recent            []model.Defect
	AssignedOpenCount int
	CategoryBreakdown []model.CategoryBreakdown
}

func (p *Pages) buildOverviewData(ctx context.Context, base pageBase) (overviewData, error) {
	summary, err := p.defects.SummaryByProject(ctx, base.ActiveProject.ID)
	if err != nil {
		return overviewData{}, err
	}
	recent, err := p.defects.ListFiltered(ctx, model.DefectFilter{ProjectID: base.ActiveProject.ID, Limit: 5})
	if err != nil {
		return overviewData{}, err
	}
	if len(recent) > 5 {
		recent = recent[:5]
	}
	assignedOpenCount, err := p.defects.CountAssignedOpenByProject(ctx, base.ActiveProject.ID, base.User.DisplayName, base.User.Username)
	if err != nil {
		return overviewData{}, err
	}
	categoryBreakdown, err := p.defects.CategoryBreakdownByProject(ctx, base.ActiveProject.ID)
	if err != nil {
		return overviewData{}, err
	}
	return overviewData{
		pageBase:          base,
		Summary:           summary,
		Recent:            recent,
		AssignedOpenCount: assignedOpenCount,
		CategoryBreakdown: categoryBreakdown,
	}, nil
}

func (p *Pages) Overview(w http.ResponseWriter, r *http.Request) {
	base, err := p.newPageBase(r)
	if err != nil {
		slog.Error("load projects failed", "error", err)
		http.Error(w, "Unable to load overview", http.StatusInternalServerError)
		return
	}
	base.ActiveNav = "overview"
	base.PageTitle = "Overview"
	data, err := p.buildOverviewData(r.Context(), base)
	if err != nil {
		slog.Error("load overview failed", "error", err)
		http.Error(w, "Unable to load overview", http.StatusInternalServerError)
		return
	}
	p.render(w, r, "index.html", http.StatusOK, data)
}

func (p *Pages) Defects(w http.ResponseWriter, r *http.Request) {
	p.register(w, r, http.StatusOK, "", model.Defect{Priority: "Medium", Category: "General"})
}

func (p *Pages) FloorPlans(w http.ResponseWriter, r *http.Request) {
	base, err := p.newPageBase(r)
	if err != nil {
		slog.Error("load projects failed", "error", err)
		http.Error(w, "Unable to load floor plans", http.StatusInternalServerError)
		return
	}
	base.ActiveNav = "floor-plans"
	base.PageTitle = "Floor plans"
	p.render(w, r, "floor_plans.html", http.StatusOK, base)
}

func (p *Pages) Team(w http.ResponseWriter, r *http.Request) {
	base, err := p.newPageBase(r)
	if err != nil {
		slog.Error("load projects failed", "error", err)
		http.Error(w, "Unable to load team", http.StatusInternalServerError)
		return
	}
	if !base.IsInspector {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	base.ActiveNav = "team"
	base.PageTitle = "Team"
	p.render(w, r, "team.html", http.StatusOK, base)
}

func (p *Pages) Report(w http.ResponseWriter, r *http.Request) {
	base, err := p.newPageBase(r)
	if err != nil {
		slog.Error("load projects failed", "error", err)
		http.Error(w, "Unable to load report", http.StatusInternalServerError)
		return
	}
	filter, err := parseFilter(r)
	if errors.Is(err, service.ErrInvalidFilter) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	filter.ProjectID = base.ActiveProject.ID
	filter.Limit = -1
	filter.Offset = 0
	defects, err := p.defects.ListFiltered(r.Context(), filter)
	if errors.Is(err, service.ErrInvalidFilter) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		slog.Error("load report defects failed", "error", err)
		http.Error(w, "Unable to load report", http.StatusInternalServerError)
		return
	}
	totalCount, err := p.defects.CountFiltered(r.Context(), filter)
	if err != nil {
		slog.Error("count report defects failed", "error", err)
		http.Error(w, "Unable to load report", http.StatusInternalServerError)
		return
	}
	plans, err := p.defects.ListFloorPlansByProject(r.Context(), base.ActiveProject.ID)
	if err != nil {
		slog.Error("load report floor plans failed", "error", err)
		http.Error(w, "Unable to load report", http.StatusInternalServerError)
		return
	}

	defectIDs := make([]int, len(defects))
	for i, d := range defects {
		defectIDs[i] = d.ID
	}
	photosByDefect, err := p.defects.ListPhotosByDefectIDs(r.Context(), defectIDs)
	if err != nil {
		slog.Error("load report defect photos failed", "error", err)
		http.Error(w, "Unable to load report", http.StatusInternalServerError)
		return
	}
	notesByDefect, err := p.defects.ListNotesByDefectIDs(r.Context(), defectIDs)
	if err != nil {
		slog.Error("load report defect notes failed", "error", err)
		http.Error(w, "Unable to load report", http.StatusInternalServerError)
		return
	}

	planByID := make(map[int64]model.FloorPlan, len(plans))
	for _, fp := range plans {
		planByID[fp.ID] = fp
	}

	const maxPrintDefectPhotos = 6
	const maxPrintTotalPhotos = 120
	const maxPrintTotalPhotoBytes int64 = 64 << 20

	pinsByPlan := make(map[int64][]model.Defect)
	reportDefects := make([]ReportDefect, 0, len(defects))
	var summary model.Summary
	summary.Total = len(defects)
	var totalPhotos int
	var totalPhotoBytes int64

	for _, d := range defects {
		switch d.Status {
		case "Open":
			summary.Open++
		case "In progress":
			summary.InProgress++
		case "Ready for review":
			summary.ReadyForReview++
		case "Resolved":
			summary.Resolved++
		}
		if d.Priority == "High" && d.Status != "Resolved" {
			summary.HighOpen++
		}
		if d.Overdue {
			summary.Overdue++
		}

		allPhotos := photosByDefect[d.ID]
		includedPhotos := make([]model.Photo, 0, min(len(allPhotos), maxPrintDefectPhotos))
		for _, ph := range allPhotos {
			if len(includedPhotos) >= maxPrintDefectPhotos || totalPhotos >= maxPrintTotalPhotos {
				break
			}
			sizeBytes := ph.SizeBytes
			if sizeBytes < 0 {
				sizeBytes = 0
			}
			if totalPhotoBytes+sizeBytes > maxPrintTotalPhotoBytes {
				continue
			}
			includedPhotos = append(includedPhotos, ph)
			totalPhotos++
			totalPhotoBytes += sizeBytes
		}
		omittedPhotos := len(allPhotos) - len(includedPhotos)

		notes := notesByDefect[d.ID]
		if notes == nil {
			notes = make([]model.Note, 0)
		}
		var fpName string
		if d.FloorPlanID > 0 {
			if fp, ok := planByID[d.FloorPlanID]; ok {
				fpName = fp.Name
				pinsByPlan[d.FloorPlanID] = append(pinsByPlan[d.FloorPlanID], d)
			}
		}
		reportDefects = append(reportDefects, ReportDefect{
			Defect:        d,
			Photos:        includedPhotos,
			OmittedPhotos: omittedPhotos,
			Notes:         notes,
			FloorPlanName: fpName,
		})
	}

	reportPlans := make([]ReportFloorPlan, 0, len(pinsByPlan))
	for _, fp := range plans {
		if pins := pinsByPlan[fp.ID]; len(pins) > 0 {
			reportPlans = append(reportPlans, ReportFloorPlan{
				Plan: fp,
				Pins: pins,
			})
		}
	}

	filterSummary := buildFilterSummary(filter)
	if totalCount > len(defects) {
		filterSummary += fmt.Sprintf(" · Showing latest %d of %d matching defects", len(defects), totalCount)
	}

	p.render(w, r, "report.html", http.StatusOK, reportData{
		pageBase:      base,
		Summary:       summary,
		GeneratedAt:   time.Now().UTC().Format("2006-01-02 15:04 UTC"),
		FilterSummary: filterSummary,
		FloorPlans:    reportPlans,
		Defects:       reportDefects,
	})
}

func buildFilterSummary(f model.DefectFilter) string {
	var parts []string
	if f.Status != "" {
		parts = append(parts, "Status: "+f.Status)
	}
	if f.Priority != "" {
		parts = append(parts, "Priority: "+f.Priority)
	}
	if f.Category != "" {
		parts = append(parts, "Category: "+f.Category)
	}
	if loc := strings.TrimSpace(f.Location); loc != "" {
		parts = append(parts, "Location: "+loc)
	}
	if assignee := strings.TrimSpace(f.Assignee); assignee != "" {
		parts = append(parts, "Assignee: "+assignee)
	}
	if f.Overdue {
		parts = append(parts, "Overdue only")
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		parts = append(parts, "Search: "+q)
	}
	if len(parts) == 0 {
		return "All defects"
	}
	return strings.Join(parts, " · ")
}
func (p *Pages) Login(w http.ResponseWriter, r *http.Request) {
	p.render(w, r, "login.html", http.StatusOK, struct {
		CSRF string
	}{CSRF: middleware.Token(r)})
}
func (p *Pages) Setup(w http.ResponseWriter, r *http.Request) {
	p.render(w, r, "setup.html", http.StatusOK, struct {
		CSRF string
	}{CSRF: middleware.Token(r)})
}
func (p *Pages) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	p.render(w, r, "forgot_password.html", http.StatusOK, struct {
		CSRF        string
		SMTPEnabled bool
	}{
		CSRF:        middleware.Token(r),
		SMTPEnabled: p.mailer != nil && p.mailer.Enabled(),
	})
}
func (p *Pages) ResetPassword(w http.ResponseWriter, r *http.Request) {
	p.render(w, r, "reset_password.html", http.StatusOK, struct {
		CSRF  string
		Token string
	}{
		CSRF:  middleware.Token(r),
		Token: strings.TrimSpace(r.URL.Query().Get("token")),
	})
}
func (p *Pages) AcceptInvite(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	var (
		user  model.User
		valid bool
	)
	if p.authSvc != nil && token != "" {
		if u, err := p.authSvc.PreviewInvite(r.Context(), token); err == nil {
			user = u
			valid = true
		}
	}
	p.render(w, r, "accept_invite.html", http.StatusOK, struct {
		CSRF  string
		Token string
		User  model.User
		Valid bool
	}{
		CSRF:  middleware.Token(r),
		Token: token,
		User:  user,
		Valid: valid,
	})
}
func (p *Pages) CreateDefect(w http.ResponseWriter, r *http.Request) {
	if user, ok := auth.UserFromContext(r.Context()); !ok || !user.CanInspect() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		http.Error(w, "Use an HTML form to report defects", http.StatusUnsupportedMediaType)
		return
	}
	activeProject, _, err := resolveActiveProject(r, p.defects, p.secure)
	if err != nil {
		slog.Error("resolve active project failed", "error", err)
		http.Error(w, "Unable to save defect. Please try again.", http.StatusInternalServerError)
		return
	}
	// CSRF middleware has already parsed the bounded form body.
	defect := model.Defect{
		ProjectID:   activeProject.ID,
		Title:       r.PostForm.Get("title"),
		Location:    r.PostForm.Get("location"),
		Description: r.PostForm.Get("description"),
		Category:    r.PostForm.Get("category"),
		Priority:    r.PostForm.Get("priority"),
		Assignee:    r.PostForm.Get("assignee"),
		DueDate:     r.PostForm.Get("due_date"),
	}
	id, err := p.defects.Create(r.Context(), defect)
	if errors.Is(err, service.ErrValidation) {
		p.register(w, r, http.StatusUnprocessableEntity, err.Error(), defect)
		return
	}
	if err != nil {
		slog.Error("create defect failed", "error", err)
		http.Error(w, "Unable to save defect. Please try again.", http.StatusInternalServerError)
		return
	}
	slog.Info("defect created", "defect_id", id)
	http.Redirect(w, r, "/defects", http.StatusSeeOther)
}
func (p *Pages) register(w http.ResponseWriter, r *http.Request, status int, message string, values model.Defect) {
	base, err := p.newPageBase(r)
	if err != nil {
		slog.Error("load projects failed", "error", err)
		http.Error(w, "Unable to load defects", http.StatusInternalServerError)
		return
	}
	base.ActiveNav = "defects"
	base.PageTitle = "Defect register"
	defects, err := p.defects.ListFiltered(r.Context(), model.DefectFilter{ProjectID: base.ActiveProject.ID})
	if err != nil {
		slog.Error("list defects failed", "error", err)
		http.Error(w, "Unable to load defects", http.StatusInternalServerError)
		return
	}
	summary, err := p.defects.SummaryByProject(r.Context(), base.ActiveProject.ID)
	if err != nil {
		slog.Error("load summary failed", "error", err)
		http.Error(w, "Unable to load defects", http.StatusInternalServerError)
		return
	}
	p.render(w, r, "defects.html", status, registerData{
		pageBase: base,
		Defects:  defects,
		Summary:  summary,
		Error:    message,
		Values:   values,
	})
}
func (p *Pages) render(w http.ResponseWriter, r *http.Request, name string, status int, data any) {
	var buffer bytes.Buffer
	if err := p.templates.ExecuteTemplate(&buffer, name, data); err != nil {
		slog.Error("template render failed", "template", name, "error", err)
		http.Error(w, "Unable to load page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(buffer.Bytes())
	}
}
