package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"siteinspect/internal/model"
	"siteinspect/internal/service"
)

const projectCookieMaxAge = 365 * 24 * 60 * 60

func projectCookieName(secure bool) string {
	if secure {
		return "__Host-siteinspect_project"
	}
	return "siteinspect_project"
}

func setProjectCookie(w http.ResponseWriter, secure bool, projectID int64) {
	http.SetCookie(w, &http.Cookie{
		Name:     projectCookieName(secure),
		Value:    strconv.FormatInt(projectID, 10),
		Path:     "/",
		Secure:   secure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   projectCookieMaxAge,
	})
}

func resolveActiveProject(r *http.Request, defects *service.DefectService, secure bool) (model.Project, []model.Project, error) {
	projects, err := defects.ListProjects(r.Context())
	if err != nil {
		return model.Project{}, nil, err
	}
	findByID := func(id int64) (model.Project, bool) {
		for _, p := range projects {
			if p.ID == id {
				return p, true
			}
		}
		return model.Project{}, false
	}

	if raw := strings.TrimSpace(r.URL.Query().Get("project_id")); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			if p, ok := findByID(id); ok {
				return p, projects, nil
			}
		}
	}

	if cookie, err := r.Cookie(projectCookieName(secure)); err == nil && cookie.Value != "" {
		if id, err := strconv.ParseInt(strings.TrimSpace(cookie.Value), 10, 64); err == nil && id > 0 {
			if p, ok := findByID(id); ok {
				return p, projects, nil
			}
		}
	}

	for _, p := range projects {
		if !p.Archived {
			return p, projects, nil
		}
	}
	if len(projects) > 0 {
		return projects[0], projects, nil
	}
	return model.Project{ID: 1, Name: "Main Site", Code: "SITE-01"}, projects, nil
}

type createProjectRequest struct {
	Name     string `json:"name"`
	Code     string `json:"code"`
	Location string `json:"location"`
}

type selectProjectRequest struct {
	ProjectID int64 `json:"project_id"`
}

func (a *API) listProjects(w http.ResponseWriter, r *http.Request) {
	active, projects, err := resolveActiveProject(r, a.defects, a.secure)
	if err != nil {
		slog.Error("list projects failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load projects")
		return
	}
	if projects == nil {
		projects = make([]model.Project, 0)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"projects":          projects,
		"active_project_id": active.ID,
	})
}

func (a *API) createProject(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector); !ok {
		return
	}
	var req createProjectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	project, err := a.defects.CreateProject(r.Context(), req.Name, req.Code, req.Location)
	if errors.Is(err, service.ErrValidation) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", "Provide a valid project name (1–120 characters), optional code (up to 40 characters), and optional location (up to 160 characters)")
		return
	}
	if err != nil {
		slog.Error("create project failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to create project")
		return
	}
	setProjectCookie(w, a.secure, project.ID)
	slog.Info("project created", "project_id", project.ID, "name", project.Name)
	writeJSON(w, http.StatusCreated, map[string]any{
		"project": project,
	})
}

func (a *API) updateProject(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector); !ok {
		return
	}
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid project ID")
		return
	}
	var update model.ProjectUpdate
	if err := decodeJSON(r, &update); err != nil {
		writeDecodeError(w, err)
		return
	}
	project, err := a.defects.UpdateProject(r.Context(), int64(id), update)
	if errors.Is(err, service.ErrEmptyUpdate) || errors.Is(err, service.ErrLastActiveProject) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if errors.Is(err, service.ErrValidation) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", "Provide valid project fields")
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Project not found")
		return
	}
	if err != nil {
		slog.Error("update project failed", "project_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to update project")
		return
	}
	slog.Info("project updated", "project_id", project.ID, "archived", project.Archived)
	writeJSON(w, http.StatusOK, map[string]any{
		"project": project,
	})
}

func (a *API) selectProject(w http.ResponseWriter, r *http.Request) {
	var req selectProjectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.ProjectID <= 0 {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid project ID")
		return
	}
	project, err := a.defects.GetProject(r.Context(), req.ProjectID)
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Project not found")
		return
	}
	if err != nil {
		slog.Error("select project failed", "project_id", req.ProjectID, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to select project")
		return
	}
	setProjectCookie(w, a.secure, project.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"project": project,
	})
}
