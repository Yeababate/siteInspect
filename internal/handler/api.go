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
	mux.HandleFunc("GET /api/defects/export.csv", a.exportCSV)
	mux.HandleFunc("POST /api/defects", a.createDefect)
	mux.HandleFunc("GET /api/defects/{id}", a.getDefect)
	mux.HandleFunc("PATCH /api/defects/{id}", a.updateDefect)
	mux.HandleFunc("DELETE /api/defects/{id}", a.deleteDefect)
	mux.HandleFunc("GET /api/defects/{id}/photos", a.listPhotos)
	mux.HandleFunc("POST /api/defects/{id}/photos", a.uploadPhoto)
	mux.HandleFunc("GET /api/defects/{id}/photos/{photoId}", a.getPhoto)
	mux.HandleFunc("DELETE /api/defects/{id}/photos/{photoId}", a.deletePhoto)
	mux.HandleFunc("GET /api/defects/{id}/notes", a.listNotes)
	mux.HandleFunc("POST /api/defects/{id}/notes", a.createNote)
	mux.HandleFunc("POST /api/defects/{id}/analyze", a.analyzeDefect)
	mux.HandleFunc("GET /api/defects/{id}/analysis", a.getAnalysis)
	mux.HandleFunc("GET /api/summary", a.summary)
}

type createDefectRequest struct {
	Title       string `json:"title"`
	Location    string `json:"location"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Priority    string `json:"priority"`
	Assignee    string `json:"assignee"`
	DueDate     string `json:"due_date"`
}

type createNoteRequest struct {
	Author string `json:"author"`
	Body   string `json:"body"`
}

type analyzeDefectRequest struct {
	PhotoID   int  `json:"photo_id"`
	AllPhotos bool `json:"all_photos"`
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
	return model.DefectFilter{
		Status:   q.Get("status"),
		Priority: q.Get("priority"),
		Category: q.Get("category"),
		Overdue:  overdue,
		Query:    q.Get("q"),
	}, nil
}

func (a *API) listDefects(w http.ResponseWriter, r *http.Request) {
	filter, err := parseFilter(r)
	if errors.Is(err, service.ErrInvalidFilter) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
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

func (a *API) exportCSV(w http.ResponseWriter, r *http.Request) {
	filter, err := parseFilter(r)
	if errors.Is(err, service.ErrInvalidFilter) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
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
		Category:    req.Category,
		Priority:    req.Priority,
		Assignee:    req.Assignee,
		DueDate:     req.DueDate,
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
	note, err := a.defects.AddNote(r.Context(), id, req.Author, req.Body)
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

func (a *API) analyzeDefect(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	var req analyzeDefectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if req.PhotoID < 0 {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "photo_id must be a non-negative integer")
		return
	}
	if req.AllPhotos && req.PhotoID > 0 {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Specify either photo_id or all_photos, not both")
		return
	}
	var (
		analysis model.Analysis
		err      error
	)
	if req.AllPhotos {
		analysis, err = a.defects.AnalyzeDefectAllPhotos(r.Context(), id)
	} else {
		analysis, err = a.defects.AnalyzeDefect(r.Context(), id, req.PhotoID)
	}
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Defect or photo not found")
		return
	}
	if errors.Is(err, service.ErrValidation) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid analysis parameters")
		return
	}
	if err != nil {
		slog.Error("analyze defect failed", "defect_id", id, "photo_id", req.PhotoID, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to analyze defect")
		return
	}
	if analysis.Recommendations == nil {
		analysis.Recommendations = make([]string, 0)
	}
	slog.Info("defect analyzed", "defect_id", id, "photo_id", analysis.PhotoID, "engine", analysis.Engine, "crack_detected", analysis.CrackDetected)
	writeJSON(w, http.StatusOK, map[string]any{
		"analysis": analysis,
	})
}

func (a *API) getAnalysis(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid defect ID")
		return
	}
	analysis, err := a.defects.LatestAnalysis(r.Context(), id)
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "Defect not found")
		return
	}
	if err != nil {
		slog.Error("get analysis failed", "defect_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load analysis")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"analysis": analysis,
	})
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
