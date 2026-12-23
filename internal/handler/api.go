package handler

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"siteinspect/internal/auth"
	"siteinspect/internal/mailer"
	"siteinspect/internal/model"
	"siteinspect/internal/pdf"
	"siteinspect/internal/repository"
	"siteinspect/internal/service"
)

type API struct {
	defects     *service.DefectService
	auth        *service.AuthService
	mailer      *mailer.Mailer
	origin      string
	secure      bool
	idempotency idempotencyCache
}

func NewAPI(defects *service.DefectService, authSvc *service.AuthService, secure bool) *API {
	return &API{
		defects: defects,
		auth:    authSvc,
		secure:  secure,
		idempotency: idempotencyCache{
			entries:  make(map[idempotencyCacheKey]idempotencyEntry),
			inflight: make(map[string]*inflightLock),
			ttl:      idempotencyTTL,
			maxSize:  idempotencyMaxEntries,
		},
	}
}

func (a *API) SetMailer(m *mailer.Mailer, origin string) {
	a.mailer = m
	a.origin = strings.TrimRight(strings.TrimSpace(origin), "/")
}

func (a *API) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/setup", a.authSetup)
	mux.HandleFunc("POST /api/auth/login", a.authLogin)
	mux.HandleFunc("POST /api/auth/logout", a.authLogout)
	mux.HandleFunc("GET /api/auth/me", a.authMe)
	mux.HandleFunc("POST /api/auth/password", a.authChangePassword)
	mux.HandleFunc("POST /api/auth/accept-invite", a.authAcceptInvite)
	mux.HandleFunc("POST /api/auth/forgot-password", a.authForgotPassword)
	mux.HandleFunc("POST /api/auth/reset-password", a.authResetPassword)

	mux.HandleFunc("GET /api/users", a.listUsers)
	mux.HandleFunc("POST /api/users", a.createUser)
	mux.HandleFunc("PATCH /api/users/{id}", a.updateUser)

	mux.HandleFunc("GET /api/projects", a.listProjects)
	mux.HandleFunc("POST /api/projects", a.createProject)
	mux.HandleFunc("PATCH /api/projects/{id}", a.updateProject)
	mux.HandleFunc("POST /api/projects/select", a.selectProject)

	mux.HandleFunc("GET /api/defects", a.listDefects)
	mux.HandleFunc("GET /api/defects/export.csv", a.exportCSV)
	mux.HandleFunc("GET /api/defects/export.pdf", a.exportDefectsPDF)
	mux.HandleFunc("POST /api/defects", a.withIdempotency(a.createDefect))
	mux.HandleFunc("GET /api/defects/{id}", a.getDefect)
	mux.HandleFunc("PATCH /api/defects/{id}", a.updateDefect)
	mux.HandleFunc("DELETE /api/defects/{id}", a.deleteDefect)
	mux.HandleFunc("POST /api/defects/{id}/status", a.withIdempotency(a.transitionDefectStatus))
	mux.HandleFunc("GET /api/defects/{id}/photos", a.listPhotos)
	mux.HandleFunc("POST /api/defects/{id}/photos", a.withIdempotency(a.uploadPhoto))
	mux.HandleFunc("GET /api/defects/{id}/photos/{photoId}", a.getPhoto)
	mux.HandleFunc("DELETE /api/defects/{id}/photos/{photoId}", a.deletePhoto)
	mux.HandleFunc("GET /api/defects/{id}/notes", a.listNotes)
	mux.HandleFunc("POST /api/defects/{id}/notes", a.withIdempotency(a.createNote))
	mux.HandleFunc("PUT /api/defects/{id}/pin", a.setDefectPin)
	mux.HandleFunc("GET /api/floor-plans", a.listFloorPlans)
	mux.HandleFunc("POST /api/floor-plans", a.uploadFloorPlan)
	mux.HandleFunc("GET /api/floor-plans/{id}/image", a.getFloorPlanImage)
	mux.HandleFunc("DELETE /api/floor-plans/{id}", a.deleteFloorPlan)
	mux.HandleFunc("GET /api/summary", a.summary)
}

type createDefectRequest struct {
	Title       string  `json:"title"`
	Location    string  `json:"location"`
	Description string  `json:"description"`
	Category    string  `json:"category"`
	Priority    string  `json:"priority"`
	Assignee    string  `json:"assignee"`
	DueDate     string  `json:"due_date"`
	FloorPlanID int64   `json:"floor_plan_id"`
	PinX        float64 `json:"pin_x"`
	PinY        float64 `json:"pin_y"`
}

type createNoteRequest struct {
	Author string `json:"author"`
	Body   string `json:"body"`
}

type setPinRequest struct {
	FloorPlanID int64   `json:"floor_plan_id"`
	PinX        float64 `json:"pin_x"`
	PinY        float64 `json:"pin_y"`
}

type statusTransitionRequest struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

func parseFilter(r *http.Request) (model.DefectFilter, error) {
	q := r.URL.Query()
	var overdue bool
	switch q.Get("overdue") {
	case "", "false", "0":
		overdue = false
	case "true", "1":
		overdue = true
	default:
		return model.DefectFilter{}, service.ErrInvalidFilter
	}
	sortVal := q.Get("sort")
	switch sortVal {
	case "", "newest", "oldest", "due_asc", "priority_desc", "status":
	default:
		return model.DefectFilter{}, service.ErrInvalidFilter
	}
	var limit int
	if rawLimit := q.Get("limit"); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > 500 {
			return model.DefectFilter{}, service.ErrInvalidFilter
		}
		limit = parsed
	}
	var offset int
	if rawOffset := q.Get("offset"); rawOffset != "" {
		parsed, err := strconv.Atoi(rawOffset)
		if err != nil || parsed < 0 {
			return model.DefectFilter{}, service.ErrInvalidFilter
		}
		offset = parsed
	}
	return model.DefectFilter{
		Status:   q.Get("status"),
		Priority: q.Get("priority"),
		Category: q.Get("category"),
		Location: q.Get("location"),
		Assignee: q.Get("assignee"),
		Overdue:  overdue,
		Query:    q.Get("q"),
		Sort:     sortVal,
		Limit:    limit,
		Offset:   offset,
	}, nil
}

func (a *API) listDefects(w http.ResponseWriter, r *http.Request) {
	filter, err := parseFilter(r)
	if errors.Is(err, service.ErrInvalidFilter) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	activeProject, _, err := resolveActiveProject(r, a.defects, a.secure)
	if err != nil {
		slog.Error("resolve active project failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load project")
		return
	}
	filter.ProjectID = activeProject.ID
	defects, err := a.defects.ListFiltered(r.Context(), filter)
	if errors.Is(err, service.ErrInvalidFilter) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if err != nil {
		slog.Error("list defects failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load defects")
		return
	}
	totalCount, err := a.defects.CountFiltered(r.Context(), filter)
	if errors.Is(err, service.ErrInvalidFilter) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if err != nil {
		slog.Error("count defects failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load defects")
		return
	}
	summary, err := a.defects.SummaryByProject(r.Context(), activeProject.ID)
	if err != nil {
		slog.Error("load summary failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load summary")
		return
	}
	locations, err := a.defects.ListLocationsByProject(r.Context(), activeProject.ID)
	if err != nil {
		slog.Error("load locations failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load locations")
		return
	}
	if defects == nil {
		defects = make([]model.Defect, 0)
	}
	if locations == nil {
		locations = make([]string, 0)
	}
	effectiveLimit := filter.Limit
	if effectiveLimit == 0 {
		effectiveLimit = 100
	}
	hasMore := filter.Offset+len(defects) < totalCount
	writeJSON(w, http.StatusOK, map[string]any{
		"defects":     defects,
		"locations":   locations,
		"summary":     summary,
		"total_count": totalCount,
		"limit":       effectiveLimit,
		"offset":      filter.Offset,
		"has_more":    hasMore,
	})
}

func (a *API) exportCSV(w http.ResponseWriter, r *http.Request) {
	filter, err := parseFilter(r)
	if errors.Is(err, service.ErrInvalidFilter) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	activeProject, _, err := resolveActiveProject(r, a.defects, a.secure)
	if err != nil {
		slog.Error("resolve active project failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load project")
		return
	}
	filter.ProjectID = activeProject.ID
	filter.Limit = -1
	filter.Offset = 0
	defects, err := a.defects.ListFiltered(r.Context(), filter)
	if errors.Is(err, service.ErrInvalidFilter) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if err != nil {
		slog.Error("export defects failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to export defects")
		return
	}
	totalCount, err := a.defects.CountFiltered(r.Context(), filter)
	if err != nil {
		slog.Error("count export defects failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to export defects")
		return
	}

	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	if err := cw.Write([]string{
		"ID", "Title", "Location", "Category", "Priority", "Status",
		"Assignee", "DueDate", "Overdue", "Description", "PhotoCount",
		"CreatedAt", "UpdatedAt",
	}); err != nil {
		slog.Error("write csv header failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to export defects")
		return
	}
	for _, d := range defects {
		if err := cw.Write([]string{
			strconv.Itoa(d.ID),
			csvSafe(d.Title),
			csvSafe(d.Location),
			csvSafe(d.Category),
			csvSafe(d.Priority),
			csvSafe(d.Status),
			csvSafe(d.Assignee),
			csvSafe(d.DueDate),
			strconv.FormatBool(d.Overdue),
			csvSafe(d.Description),
			strconv.Itoa(d.PhotoCount),
			csvSafe(d.CreatedAt),
			csvSafe(d.UpdatedAt),
		}); err != nil {
			slog.Error("write csv row failed", "error", err)
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to export defects")
			return
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		slog.Error("flush csv failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to export defects")
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="siteinspect-defects.csv"`)
	if totalCount > len(defects) {
		w.Header().Set("X-Export-Truncated", "true")
		w.Header().Set("X-Export-Total", strconv.Itoa(totalCount))
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(buf.Bytes())
	}
}

func csvSafe(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	default:
		return value
	}
}

func (a *API) exportDefectsPDF(w http.ResponseWriter, r *http.Request) {
	filter, err := parseFilter(r)
	if errors.Is(err, service.ErrInvalidFilter) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	activeProject, _, err := resolveActiveProject(r, a.defects, a.secure)
	if err != nil {
		slog.Error("resolve active project failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load project")
		return
	}
	filter.ProjectID = activeProject.ID
	filter.Limit = -1
	filter.Offset = 0
	defects, err := a.defects.ListFiltered(r.Context(), filter)
	if errors.Is(err, service.ErrInvalidFilter) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if err != nil {
		slog.Error("export pdf defects failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to export defects")
		return
	}
	totalCount, err := a.defects.CountFiltered(r.Context(), filter)
	if err != nil {
		slog.Error("count export pdf defects failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to export defects")
		return
	}
	plans, err := a.defects.ListFloorPlansByProject(r.Context(), activeProject.ID)
	if err != nil {
		slog.Error("export pdf floor plans failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to export defects")
		return
	}
	defectIDs := make([]int, len(defects))
	for i, d := range defects {
		defectIDs[i] = d.ID
	}
	notesByDefect, err := a.defects.ListNotesByDefectIDs(r.Context(), defectIDs)
	if err != nil {
		slog.Error("export pdf defect notes failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to export defects")
		return
	}
	photosByDefect, err := a.defects.ListPhotosByDefectIDs(r.Context(), defectIDs)
	if err != nil {
		slog.Error("export pdf defect photos failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to export defects")
		return
	}
	const maxPDFEmbedBytes = 20 << 20
	const maxPDFDefectPhotos = 4
	const maxTotalPDFPhotoBytes = 64 << 20

	planByID := make(map[int64]model.FloorPlan, len(plans))
	for _, fp := range plans {
		planByID[fp.ID] = fp
	}

	var summary model.Summary
	summary.Total = len(defects)
	var totalPhotoBytes int64
	pinsByPlan := make(map[int64][]model.Defect)
	items := make([]pdf.DefectItem, 0, len(defects))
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
		notes := notesByDefect[d.ID]
		photos := photosByDefect[d.ID]
		var embeddedPhotos []pdf.EmbeddedImage
		for _, ph := range photos {
			if len(embeddedPhotos) >= maxPDFDefectPhotos {
				break
			}
			filePath, err := a.defects.PhotoFilePath(ph)
			if err != nil {
				continue
			}
			info, err := os.Stat(filePath)
			if err != nil || info.IsDir() || info.Size() > maxPDFEmbedBytes {
				continue
			}
			if totalPhotoBytes+info.Size() > maxTotalPDFPhotoBytes {
				continue
			}
			data, err := os.ReadFile(filePath)
			if err != nil {
				continue
			}
			if totalPhotoBytes+int64(len(data)) > maxTotalPDFPhotoBytes {
				continue
			}
			totalPhotoBytes += int64(len(data))
			embeddedPhotos = append(embeddedPhotos, pdf.EmbeddedImage{
				Caption: ph.Filename,
				Data:    data,
			})
		}

		var fpName string
		if d.FloorPlanID > 0 {
			if fp, ok := planByID[d.FloorPlanID]; ok {
				fpName = fp.Name
				pinsByPlan[d.FloorPlanID] = append(pinsByPlan[d.FloorPlanID], d)
			}
		}

		items = append(items, pdf.DefectItem{
			Defect:        d,
			FloorPlanName: fpName,
			NotesCount:    len(notes),
			Photos:        embeddedPhotos,
		})
	}

	floorPlans := make([]pdf.FloorPlanSection, 0, len(pinsByPlan))
	for _, fp := range plans {
		pins := pinsByPlan[fp.ID]
		if len(pins) == 0 {
			continue
		}
		_, filePath, err := a.defects.GetFloorPlanImage(r.Context(), fp.ID)
		if err != nil {
			continue
		}
		info, err := os.Stat(filePath)
		if err != nil || info.IsDir() || info.Size() > maxPDFEmbedBytes {
			continue
		}
		data, err := os.ReadFile(filePath)
		if err != nil {
			continue
		}
		floorPlans = append(floorPlans, pdf.FloorPlanSection{
			Name:      fp.Name,
			Level:     fp.Level,
			ImageData: data,
			Pins:      pins,
		})
	}

	var preparedBy string
	if user, ok := auth.UserFromContext(r.Context()); ok {
		preparedBy = user.DisplayName
	}

	filterSummary := buildFilterSummary(filter)
	if totalCount > len(defects) {
		filterSummary += fmt.Sprintf(" · Showing latest %d of %d matching defects", len(defects), totalCount)
	}

	pdfBytes, err := pdf.Generate(pdf.Report{
		ProjectName:     activeProject.Name,
		ProjectCode:     activeProject.Code,
		ProjectLocation: activeProject.Location,
		PreparedBy:      preparedBy,
		GeneratedAt:     time.Now().In(resolveReportLocation(r)).Format("2006-01-02 15:04 MST"),
		FilterSummary:   filterSummary,
		Summary:         summary,
		FloorPlans:      floorPlans,
		Defects:         items,
	})
	if err != nil {
		slog.Error("generate pdf report failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to generate PDF report")
		return
	}

	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="siteinspect-defects.pdf"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if totalCount > len(defects) {
		w.Header().Set("X-Export-Truncated", "true")
		w.Header().Set("X-Export-Total", strconv.Itoa(totalCount))
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(pdfBytes)
	}
}

func resolveReportLocation(r *http.Request) *time.Location {
	tz := strings.TrimSpace(r.URL.Query().Get("tz"))
	if tz == "" || strings.EqualFold(tz, "Local") || len(tz) > 64 || strings.IndexFunc(tz, unicode.IsControl) >= 0 {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil || loc == nil {
		return time.UTC
	}
	return loc
}

func (a *API) createDefect(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector); !ok {
		return
	}
	var req createDefectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	activeProject, _, err := resolveActiveProject(r, a.defects, a.secure)
	if err != nil {
		slog.Error("resolve active project failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load project")
		return
	}
	id, err := a.defects.Create(r.Context(), model.Defect{
		ProjectID:   activeProject.ID,
		Title:       req.Title,
		Location:    req.Location,
		Description: req.Description,
		Category:    req.Category,
		Priority:    req.Priority,
		Assignee:    req.Assignee,
		DueDate:     req.DueDate,
		FloorPlanID: req.FloorPlanID,
		PinX:        req.PinX,
		PinY:        req.PinY,
	})
	if errors.Is(err, service.ErrProjectMismatch) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if errors.Is(err, service.ErrValidation) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", err.Error())
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Floor plan not found")
		return
	}
	if err != nil {
		slog.Error("create defect failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to save defect")
		return
	}
	defect, err := a.defects.GetByID(r.Context(), int(id))
	if err != nil {
		slog.Error("load created defect failed", "defect_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load created defect")
		return
	}
	summary, err := a.defects.SummaryByProject(r.Context(), defect.ProjectID)
	if err != nil {
		slog.Error("load summary failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load summary")
		return
	}
	slog.Info("defect created", "defect_id", id)
	w.Header().Set("Location", fmt.Sprintf("/api/defects/%d", id))
	writeJSON(w, http.StatusCreated, map[string]any{
		"defect":  defect,
		"summary": summary,
	})
}

func (a *API) getDefect(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	defect, err := a.defects.GetByID(r.Context(), id)
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Defect not found")
		return
	}
	if err != nil {
		slog.Error("get defect failed", "defect_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load defect")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"defect": defect,
	})
}

func (a *API) updateDefect(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector); !ok {
		return
	}
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	var update model.DefectUpdate
	if err := decodeJSON(r, &update); err != nil {
		writeDecodeError(w, err)
		return
	}
	defect, err := a.defects.Update(r.Context(), id, update)
	if errors.Is(err, service.ErrEmptyUpdate) || errors.Is(err, service.ErrProjectMismatch) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if errors.Is(err, service.ErrValidation) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", err.Error())
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Defect not found")
		return
	}
	if err != nil {
		slog.Error("update defect failed", "defect_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to update defect")
		return
	}
	summary, err := a.defects.SummaryByProject(r.Context(), defect.ProjectID)
	if err != nil {
		slog.Error("load summary failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load summary")
		return
	}
	slog.Info("defect updated", "defect_id", id)
	writeJSON(w, http.StatusOK, map[string]any{
		"defect":  defect,
		"summary": summary,
	})
}

func (a *API) deleteDefect(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector); !ok {
		return
	}
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	err := a.defects.Delete(r.Context(), id)
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Defect not found")
		return
	}
	if err != nil {
		slog.Error("delete defect failed", "defect_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to delete defect")
		return
	}
	slog.Info("defect deleted", "defect_id", id)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) transitionDefectStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector, model.RoleContractor)
	if !ok {
		return
	}
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	var req statusTransitionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	defect, err := a.defects.TransitionStatus(r.Context(), id, actor, req.Status, req.Note)
	if errors.Is(err, service.ErrForbidden) {
		writeAPIError(w, http.StatusForbidden, "forbidden", err.Error())
		return
	}
	if errors.Is(err, service.ErrValidation) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", "Provide a valid status and optional note (up to 1000 characters)")
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Defect not found")
		return
	}
	if err != nil {
		slog.Error("transition defect status failed", "defect_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to update defect status")
		return
	}
	summary, err := a.defects.SummaryByProject(r.Context(), defect.ProjectID)
	if err != nil {
		slog.Error("load summary failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load summary")
		return
	}
	slog.Info("defect status transitioned", "defect_id", id, "status", defect.Status, "actor", actor.Username)
	writeJSON(w, http.StatusOK, map[string]any{
		"defect":  defect,
		"summary": summary,
	})
}

func (a *API) listPhotos(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	photos, err := a.defects.ListPhotos(r.Context(), id)
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Defect not found")
		return
	}
	if err != nil {
		slog.Error("list photos failed", "defect_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load photos")
		return
	}
	if photos == nil {
		photos = make([]model.Photo, 0)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"photos": photos,
	})
}

func (a *API) uploadPhoto(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector, model.RoleContractor); !ok {
		return
	}
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "multipart/form-data" {
		writeAPIError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be multipart/form-data")
		return
	}
	if err := r.ParseMultipartForm(service.MaxPhotoBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeAPIError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "Photo exceeds 20 MiB limit")
			return
		}
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid multipart form")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, header, err := r.FormFile("photo")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Missing photo form field")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, service.MaxPhotoBytes+1))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeAPIError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "Photo exceeds 20 MiB limit")
			return
		}
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Unable to read photo upload")
		return
	}

	photo, err := a.defects.AddPhoto(r.Context(), id, header.Filename, data)
	if errors.Is(err, service.ErrFileTooLarge) {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "payload_too_large", err.Error())
		return
	}
	if errors.Is(err, service.ErrValidation) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", "Photo must be a valid JPEG, PNG, or WebP image (1 byte to 20 MiB)")
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Defect not found")
		return
	}
	if err != nil {
		slog.Error("upload photo failed", "defect_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to save photo")
		return
	}
	slog.Info("photo uploaded", "defect_id", id, "photo_id", photo.ID)
	w.Header().Set("Location", photo.URL)
	writeJSON(w, http.StatusCreated, map[string]any{
		"photo": photo,
	})
}

func (a *API) getPhoto(w http.ResponseWriter, r *http.Request) {
	defectID, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	photoID, ok := parsePathInt(r, "photoId")
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid photo ID")
		return
	}
	photo, filePath, err := a.defects.GetPhoto(r.Context(), defectID, photoID)
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Photo not found")
		return
	}
	if err != nil {
		slog.Error("get photo failed", "defect_id", defectID, "photo_id", photoID, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load photo")
		return
	}
	file, err := os.Open(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			writeAPIError(w, http.StatusNotFound, "not_found", "Photo not found")
			return
		}
		slog.Error("open photo file failed", "defect_id", defectID, "photo_id", photoID, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load photo")
		return
	}
	defer file.Close()

	w.Header().Set("Content-Type", photo.ContentType)
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, file)
	}
}

func (a *API) deletePhoto(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector); !ok {
		return
	}
	defectID, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	photoID, ok := parsePathInt(r, "photoId")
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid photo ID")
		return
	}
	err := a.defects.DeletePhoto(r.Context(), defectID, photoID)
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Photo not found")
		return
	}
	if err != nil {
		slog.Error("delete photo failed", "defect_id", defectID, "photo_id", photoID, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to delete photo")
		return
	}
	slog.Info("photo deleted", "defect_id", defectID, "photo_id", photoID)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) listNotes(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	notes, err := a.defects.ListNotes(r.Context(), id)
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Defect not found")
		return
	}
	if err != nil {
		slog.Error("list notes failed", "defect_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load notes")
		return
	}
	if notes == nil {
		notes = make([]model.Note, 0)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"notes": notes,
	})
}

func (a *API) createNote(w http.ResponseWriter, r *http.Request) {
	actor, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector, model.RoleContractor)
	if !ok {
		return
	}
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	var req createNoteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	author := actor.DisplayName
	if author == "" {
		author = req.Author
	}
	note, err := a.defects.AddNote(r.Context(), id, author, req.Body)
	if errors.Is(err, service.ErrValidation) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", "Enter a note body (1–1000 characters) and an optional author (up to 80 characters)")
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Defect not found")
		return
	}
	if err != nil {
		slog.Error("create note failed", "defect_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to save note")
		return
	}
	slog.Info("note created", "defect_id", id, "note_id", note.ID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"note": note,
	})
}

func (a *API) listFloorPlans(w http.ResponseWriter, r *http.Request) {
	activeProject, _, err := resolveActiveProject(r, a.defects, a.secure)
	if err != nil {
		slog.Error("resolve active project failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load project")
		return
	}
	plans, err := a.defects.ListFloorPlansByProject(r.Context(), activeProject.ID)
	if err != nil {
		slog.Error("list floor plans failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load floor plans")
		return
	}
	if plans == nil {
		plans = make([]model.FloorPlan, 0)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"floor_plans": plans,
	})
}

func (a *API) uploadFloorPlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector); !ok {
		return
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "multipart/form-data" {
		writeAPIError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be multipart/form-data")
		return
	}
	if err := r.ParseMultipartForm(service.MaxFloorPlanBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeAPIError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "Floor plan exceeds 25 MiB limit")
			return
		}
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid multipart form")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	name := r.FormValue("name")
	level := r.FormValue("level")
	file, header, err := r.FormFile("file")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Missing file form field")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, service.MaxFloorPlanBytes+1))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeAPIError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "Floor plan exceeds 25 MiB limit")
			return
		}
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Unable to read floor plan upload")
		return
	}

	activeProject, _, err := resolveActiveProject(r, a.defects, a.secure)
	if err != nil {
		slog.Error("resolve active project failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load project")
		return
	}

	plan, err := a.defects.CreateFloorPlanInProject(r.Context(), activeProject.ID, name, level, header.Filename, data)
	if errors.Is(err, service.ErrFloorPlanTooLarge) {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "payload_too_large", err.Error())
		return
	}
	if errors.Is(err, service.ErrValidation) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", "Provide a name (1–120 chars), optional level (up to 80 chars), and a valid PDF, PNG, JPEG, or WebP file (up to 25 MiB)")
		return
	}
	if err != nil {
		slog.Error("upload floor plan failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to save floor plan")
		return
	}
	slog.Info("floor plan uploaded", "floor_plan_id", plan.ID, "source_type", plan.SourceType)
	w.Header().Set("Location", plan.ImageURL)
	writeJSON(w, http.StatusCreated, map[string]any{
		"floor_plan": plan,
	})
}

func (a *API) getFloorPlanImage(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid floor plan ID")
		return
	}
	plan, filePath, err := a.defects.GetFloorPlanImage(r.Context(), int64(id))
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Floor plan not found")
		return
	}
	if err != nil {
		slog.Error("get floor plan image failed", "floor_plan_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load floor plan image")
		return
	}
	file, err := os.Open(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			writeAPIError(w, http.StatusNotFound, "not_found", "Floor plan image not found")
			return
		}
		slog.Error("open floor plan file failed", "floor_plan_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load floor plan image")
		return
	}
	defer file.Close()

	w.Header().Set("Content-Type", plan.ContentType)
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, file)
	}
}

func (a *API) deleteFloorPlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector); !ok {
		return
	}
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid floor plan ID")
		return
	}
	err := a.defects.DeleteFloorPlan(r.Context(), int64(id))
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Floor plan not found")
		return
	}
	if err != nil {
		slog.Error("delete floor plan failed", "floor_plan_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to delete floor plan")
		return
	}
	slog.Info("floor plan deleted", "floor_plan_id", id)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) setDefectPin(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector); !ok {
		return
	}
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	var req setPinRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	defect, err := a.defects.SetDefectPin(r.Context(), id, req.FloorPlanID, req.PinX, req.PinY)
	if errors.Is(err, service.ErrProjectMismatch) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if errors.Is(err, service.ErrValidation) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", "Pin coordinates must be between 0 and 1 with a valid floor_plan_id")
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Defect or floor plan not found")
		return
	}
	if err != nil {
		slog.Error("set defect pin failed", "defect_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to update defect pin")
		return
	}
	slog.Info("defect pin updated", "defect_id", id, "floor_plan_id", defect.FloorPlanID)
	writeJSON(w, http.StatusOK, map[string]any{
		"defect": defect,
	})
}

func (a *API) summary(w http.ResponseWriter, r *http.Request) {
	activeProject, _, err := resolveActiveProject(r, a.defects, a.secure)
	if err != nil {
		slog.Error("resolve active project failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load project")
		return
	}
	summary, err := a.defects.SummaryByProject(r.Context(), activeProject.ID)
	if err != nil {
		slog.Error("load summary failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load summary")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary": summary,
	})
}

func parseID(r *http.Request) (int, bool) {
	return parsePathInt(r, "id")
}

func parsePathInt(r *http.Request, name string) (int, bool) {
	raw := r.PathValue(name)
	if raw == "" || raw[0] == '+' || raw[0] == '-' {
		return 0, false
	}
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

func writeDecodeError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "Request body exceeds 8 KiB limit")
		return
	}
	writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid JSON request body")
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(payload); err != nil {
		slog.Error("encode json response failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to encode response")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

const (
	idempotencyTTL        = 24 * time.Hour
	idempotencyMaxEntries = 2000
	idempotencyMaxKeyLen  = 128
)

type idempotencyCacheKey struct {
	userID int64
	method string
	path   string
	key    string
}

type idempotencyEntry struct {
	status    int
	location  string
	body      []byte
	expiresAt time.Time
	seq       uint64
}

type inflightLock struct {
	mu   sync.Mutex
	refs int
}

type idempotencyCache struct {
	mu       sync.Mutex
	entries  map[idempotencyCacheKey]idempotencyEntry
	inflight map[string]*inflightLock
	ttl      time.Duration
	maxSize  int
	seq      uint64
}

func (c *idempotencyCache) acquireKey(strKey string) func() {
	c.mu.Lock()
	if c.inflight == nil {
		c.inflight = make(map[string]*inflightLock)
	}
	entry := c.inflight[strKey]
	if entry == nil {
		entry = &inflightLock{}
		c.inflight[strKey] = entry
	}
	entry.refs++
	c.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		c.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(c.inflight, strKey)
		}
		c.mu.Unlock()
	}
}

func (c *idempotencyCache) get(key idempotencyCacheKey, now time.Time) (idempotencyEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		return idempotencyEntry{}, false
	}
	entry, ok := c.entries[key]
	if !ok {
		return idempotencyEntry{}, false
	}
	if !entry.expiresAt.After(now) {
		delete(c.entries, key)
		return idempotencyEntry{}, false
	}
	return entry, true
}

func (c *idempotencyCache) set(key idempotencyCacheKey, entry idempotencyEntry, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[idempotencyCacheKey]idempotencyEntry)
	}
	if c.ttl <= 0 {
		c.ttl = idempotencyTTL
	}
	if c.maxSize <= 0 {
		c.maxSize = idempotencyMaxEntries
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= c.maxSize {
		for k, e := range c.entries {
			if !e.expiresAt.After(now) {
				delete(c.entries, k)
			}
		}
		for len(c.entries) >= c.maxSize {
			var oldestKey idempotencyCacheKey
			var oldestSeq uint64
			first := true
			for k, e := range c.entries {
				if first || e.seq < oldestSeq {
					oldestKey = k
					oldestSeq = e.seq
					first = false
				}
			}
			if first {
				break
			}
			delete(c.entries, oldestKey)
		}
	}
	c.seq++
	entry.seq = c.seq
	entry.expiresAt = now.Add(c.ttl)
	c.entries[key] = entry
}

func parseIdempotencyKey(r *http.Request) (string, bool) {
	key := strings.TrimSpace(r.Header.Get("X-Idempotency-Key"))
	if key == "" || len(key) > idempotencyMaxKeyLen {
		return "", false
	}
	for i := 0; i < len(key); i++ {
		b := key[i]
		if b < 0x21 || b > 0x7e {
			return "", false
		}
	}
	return key, true
}

type idempotencyResponseRecorder struct {
	w           http.ResponseWriter
	status      int
	wroteHeader bool
	body        bytes.Buffer
}

func (r *idempotencyResponseRecorder) Header() http.Header {
	return r.w.Header()
}

func (r *idempotencyResponseRecorder) WriteHeader(code int) {
	if r.wroteHeader {
		return
	}
	r.status = code
	r.wroteHeader = true
	r.w.WriteHeader(code)
}

func (r *idempotencyResponseRecorder) Write(p []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	if r.status >= 200 && r.status < 300 {
		r.body.Write(p)
	}
	return r.w.Write(p)
}

func (r *idempotencyResponseRecorder) Unwrap() http.ResponseWriter {
	return r.w
}

func (a *API) withIdempotency(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key, ok := parseIdempotencyKey(r)
		if !ok {
			next(w, r)
			return
		}
		user, ok := auth.UserFromContext(r.Context())
		if !ok {
			next(w, r)
			return
		}
		cacheKey := idempotencyCacheKey{
			userID: user.ID,
			method: r.Method,
			path:   r.URL.Path,
			key:    key,
		}
		strKey := fmt.Sprintf("%d:%s:%s:%s", user.ID, r.Method, r.URL.Path, key)
		release := a.idempotency.acquireKey(strKey)
		defer release()

		now := time.Now()
		writeReplay := func(status int, location string, body []byte) {
			if location != "" {
				w.Header().Set("Location", location)
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("X-Idempotent-Replay", "true")
			w.WriteHeader(status)
			_, _ = w.Write(body)
		}

		if rec, hit, err := a.defects.GetIdempotency(r.Context(), strKey, now); err != nil {
			slog.Warn("idempotency lookup failed", "error", err)
		} else if hit {
			writeReplay(rec.Status, rec.Location, rec.Body)
			return
		}
		if entry, hit := a.idempotency.get(cacheKey, now); hit {
			writeReplay(entry.status, entry.location, entry.body)
			return
		}

		rec := &idempotencyResponseRecorder{w: w}
		next(rec, r)
		if rec.status >= 200 && rec.status < 300 {
			doneAt := time.Now()
			location := w.Header().Get("Location")
			body := bytes.Clone(rec.body.Bytes())
			if err := a.defects.SaveIdempotency(r.Context(), strKey, repository.IdempotencyRecord{
				Status:    rec.status,
				Location:  location,
				Body:      body,
				ExpiresAt: doneAt.Add(idempotencyTTL),
			}); err != nil {
				slog.Warn("idempotency save failed", "error", err)
			}
			a.idempotency.set(cacheKey, idempotencyEntry{
				status:   rec.status,
				location: location,
				body:     body,
			}, doneAt)
		}
	}
}
