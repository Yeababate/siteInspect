package service

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"siteinspect/internal/model"
	"siteinspect/internal/repository"
)

var ErrValidation = errors.New("Enter a title and location (1–160 characters each), and choose Low, Medium, or High priority. Control characters are not allowed.")

type DefectService struct{ repository repository.DefectRepository }

func New(repo repository.DefectRepository) *DefectService { return &DefectService{repository: repo} }
func (s *DefectService) List(ctx context.Context) ([]model.Defect, error) {
	return s.repository.List(ctx)
}
func (s *DefectService) Create(ctx context.Context, d model.Defect) (int64, error) {
	d.Title = strings.TrimSpace(d.Title)
	d.Location = strings.TrimSpace(d.Location)
	if !validText(d.Title) || !validText(d.Location) {
		return 0, ErrValidation
	}
	switch d.Priority {
	case "Low", "Medium", "High":
	default:
		return 0, ErrValidation
	}
	return s.repository.Create(ctx, d)
}
func validText(value string) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) < 1 || utf8.RuneCountInString(value) > 160 {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}

func (s *DefectService) Summary(ctx context.Context) (model.Summary, error) {
	return s.repository.Summary(ctx)
}
