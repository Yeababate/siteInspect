package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"siteinspect/internal/model"
	"siteinspect/internal/service"
)

type API struct {
	defects *service.DefectService
}

func NewAPI(defects *service.DefectService) *API {
	return &API{defects: defects}
}

func (a *API) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/defects", a.listDefects)
	mux.HandleFunc("POST /api/defects", a.createDefect)
	mux.HandleFunc("GET /api/defects/{id}", a.getDefect)
	mux.HandleFunc("PATCH /api/defects/{id}", a.updateDefect)
	mux.HandleFunc("DELETE /api/defects/{id}", a.deleteDefect)
	mux.HandleFunc("GET /api/summary", a.summary)
}

type createDefectRequest struct {
	Title       string `json:"title"`
	Location    string `json:"location"`
	Description string `json:"description"`
	Priority    string `json:"priority"`
}

func (a *API) listDefects(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := model.DefectFilter{
		Status:   q.Get("status"),
		Priority: q.Get("priority"),
		Query:    q.Get("q"),
	}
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
	summary, err := a.defects.Summary(r.Context())
	if err != nil {
		slog.Error("load summary failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load summary")
		return
	}
	if defects == nil {
		defects = make([]model.Defect, 0)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"defects": defects,
		"summary": summary,
	})
}

func (a *API) createDefect(w http.ResponseWriter, r *http.Request) {
	var req createDefectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	id, err := a.defects.Create(r.Context(), model.Defect{
		Title:       req.Title,
		Location:    req.Location,
		Description: req.Description,
		Priority:    req.Priority,
	})
	if errors.Is(err, service.ErrValidation) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", err.Error())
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
	summary, err := a.defects.Summary(r.Context())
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
	if errors.Is(err, service.ErrEmptyUpdate) {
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
	summary, err := a.defects.Summary(r.Context())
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

func (a *API) summary(w http.ResponseWriter, r *http.Request) {
	summary, err := a.defects.Summary(r.Context())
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
	raw := r.PathValue("id")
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
