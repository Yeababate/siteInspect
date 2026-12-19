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

var (
	ErrValidation    = errors.New("Enter a title and location (1–160 characters each), an optional description (up to 1000 characters), and choose Low, Medium, or High priority. Control characters are not allowed.")
	ErrNotFound      = repository.ErrNotFound
	ErrInvalidFilter = errors.New("Invalid filter parameters.")
	ErrEmptyUpdate   = errors.New("Provide at least one field to update.")
)

type DefectService struct{ repository repository.DefectRepository }

func New(repo repository.DefectRepository) *DefectService { return &DefectService{repository: repo} }

func (s *DefectService) List(ctx context.Context) ([]model.Defect, error) {
	return s.repository.List(ctx)
}

func (s *DefectService) ListFiltered(ctx context.Context, filter model.DefectFilter) ([]model.Defect, error) {
	if filter.Status != "" && !validStatus(filter.Status) {
		return nil, ErrInvalidFilter
	}
	if filter.Priority != "" && !validPriority(filter.Priority) {
		return nil, ErrInvalidFilter
	}
	if !utf8.ValidString(filter.Query) {
		return nil, ErrInvalidFilter
	}
	filter.Query = strings.TrimSpace(filter.Query)
	if filter.Query != "" {
		if utf8.RuneCountInString(filter.Query) > 160 || strings.IndexFunc(filter.Query, unicode.IsControl) >= 0 {
			return nil, ErrInvalidFilter
		}
	}
	return s.repository.ListFiltered(ctx, filter)
}

func (s *DefectService) GetByID(ctx context.Context, id int) (model.Defect, error) {
	if id <= 0 {
		return model.Defect{}, ErrNotFound
	}
	return s.repository.GetByID(ctx, id)
}

func (s *DefectService) Create(ctx context.Context, d model.Defect) (int64, error) {
	d.Title = strings.TrimSpace(d.Title)
	d.Location = strings.TrimSpace(d.Location)
	if !validText(d.Title) || !validText(d.Location) {
		return 0, ErrValidation
	}
	desc, ok := normalizeDescription(d.Description)
	if !ok {
		return 0, ErrValidation
	}
	d.Description = desc
	if !validPriority(d.Priority) {
		return 0, ErrValidation
	}
	return s.repository.Create(ctx, d)
}

func (s *DefectService) Update(ctx context.Context, id int, u model.DefectUpdate) (model.Defect, error) {
	if id <= 0 {
		return model.Defect{}, ErrNotFound
	}
	if u.Title == nil && u.Location == nil && u.Description == nil && u.Priority == nil && u.Status == nil {
		return model.Defect{}, ErrEmptyUpdate
	}
	var cleaned model.DefectUpdate
	if u.Title != nil {
		v := strings.TrimSpace(*u.Title)
		if !validText(v) {
			return model.Defect{}, ErrValidation
		}
		cleaned.Title = &v
	}
	if u.Location != nil {
		v := strings.TrimSpace(*u.Location)
		if !validText(v) {
			return model.Defect{}, ErrValidation
		}
		cleaned.Location = &v
	}
	if u.Description != nil {
		v, ok := normalizeDescription(*u.Description)
		if !ok {
			return model.Defect{}, ErrValidation
		}
		cleaned.Description = &v
	}
	if u.Priority != nil {
		v := *u.Priority
		if !validPriority(v) {
			return model.Defect{}, ErrValidation
		}
		cleaned.Priority = &v
	}
	if u.Status != nil {
		v := *u.Status
		if !validStatus(v) {
			return model.Defect{}, ErrValidation
		}
		cleaned.Status = &v
	}
	return s.repository.Update(ctx, id, cleaned)
}

func (s *DefectService) Delete(ctx context.Context, id int) error {
	if id <= 0 {
		return ErrNotFound
	}
	return s.repository.Delete(ctx, id)
}

func validText(value string) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) < 1 || utf8.RuneCountInString(value) > 160 {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}

func normalizeDescription(value string) (string, bool) {
	if !utf8.ValidString(value) {
		return "", false
	}
	value = strings.ReplaceAll(value, "\r\n", "\n")
	if strings.IndexFunc(value, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\t'
	}) >= 0 {
		return "", false
	}
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > 1000 {
		return "", false
	}
	return value, true
}

func validPriority(value string) bool {
	switch value {
	case "Low", "Medium", "High":
		return true
	default:
		return false
	}
}

func validStatus(value string) bool {
	switch value {
	case "Open", "In progress", "Resolved":
		return true
	default:
		return false
	}
}

func (s *DefectService) Summary(ctx context.Context) (model.Summary, error) {
	return s.repository.Summary(ctx)
}
