package handler

import (
	"bytes"
	"errors"
	"html/template"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"

	"siteinspect/internal/middleware"
	"siteinspect/internal/model"
	"siteinspect/internal/service"
)

type Pages struct {
	templates *template.Template
	defects   *service.DefectService
}
type registerData struct {
	Defects []model.Defect
	Summary model.Summary
	CSRF    string
	Error   string
	Values  model.Defect
}

func New(defects *service.DefectService, directory string) (*Pages, error) {
	templates, err := template.ParseGlob(filepath.Join(directory, "*.html"))
	if err != nil {
		return nil, err
	}
	return &Pages{templates: templates, defects: defects}, nil
}
func (p *Pages) Home(w http.ResponseWriter, r *http.Request) {
	summary, err := p.defects.Summary(r.Context())
	if err != nil {
		slog.Error("load overview failed", "error", err)
		http.Error(w, "Unable to load overview", http.StatusInternalServerError)
		return
	}
	recent, err := p.defects.List(r.Context())
	if err != nil {
		slog.Error("load recent defects failed", "error", err)
		http.Error(w, "Unable to load overview", http.StatusInternalServerError)
		return
	}
	if len(recent) > 5 {
		recent = recent[:5]
	}
	p.render(w, r, "index.html", http.StatusOK, struct {
		Summary model.Summary
		Recent  []model.Defect
		CSRF    string
	}{summary, recent, middleware.Token(r)})
}
func (p *Pages) Defects(w http.ResponseWriter, r *http.Request) {
	p.register(w, r, http.StatusOK, "", model.Defect{Priority: "Medium", Category: "General"})
}
func (p *Pages) CreateDefect(w http.ResponseWriter, r *http.Request) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		http.Error(w, "Use an HTML form to report defects", http.StatusUnsupportedMediaType)
		return
	}
	// CSRF middleware has already parsed the bounded form body.
	defect := model.Defect{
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
	defects, err := p.defects.List(r.Context())
	if err != nil {
		slog.Error("list defects failed", "error", err)
		http.Error(w, "Unable to load defects", http.StatusInternalServerError)
		return
	}
	summary, err := p.defects.Summary(r.Context())
	if err != nil {
		slog.Error("load summary failed", "error", err)
		http.Error(w, "Unable to load defects", http.StatusInternalServerError)
		return
	}
	p.render(w, r, "defects.html", status, registerData{Defects: defects, Summary: summary, CSRF: middleware.Token(r), Error: message, Values: values})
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
