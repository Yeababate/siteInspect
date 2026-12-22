package service

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"siteinspect/internal/model"
)

var (
	ErrLastActiveProject = errors.New("Cannot archive the last active project.")
	ErrProjectMismatch   = errors.New("Floor plan does not belong to the same project as the defect.")
)

func (s *DefectService) ListProjects(ctx context.Context) ([]model.Project, error) {
	return s.repository.ListProjects(ctx)
}

func (s *DefectService) GetProject(ctx context.Context, id int64) (model.Project, error) {
	if id <= 0 {
		return model.Project{}, ErrNotFound
	}
	return s.repository.GetProject(ctx, id)
}

func (s *DefectService) CreateProject(ctx context.Context, name, code, location string) (model.Project, error) {
	name = strings.TrimSpace(name)
	code = strings.TrimSpace(code)
	location = strings.TrimSpace(location)

	if !validProjectName(name) || !validProjectCode(code) || !validProjectLocation(location) {
		return model.Project{}, ErrValidation
	}
	return s.repository.CreateProject(ctx, model.Project{
		Name:     name,
		Code:     code,
		Location: location,
	})
}

func (s *DefectService) UpdateProject(ctx context.Context, id int64, u model.ProjectUpdate) (model.Project, error) {
	if id <= 0 {
		return model.Project{}, ErrNotFound
	}
	if u.Name == nil && u.Code == nil && u.Location == nil && u.Archived == nil {
		return model.Project{}, ErrEmptyUpdate
	}
	var cleaned model.ProjectUpdate
	if u.Name != nil {
		v := strings.TrimSpace(*u.Name)
		if !validProjectName(v) {
			return model.Project{}, ErrValidation
		}
		cleaned.Name = &v
	}
	if u.Code != nil {
		v := strings.TrimSpace(*u.Code)
		if !validProjectCode(v) {
			return model.Project{}, ErrValidation
		}
		cleaned.Code = &v
	}
	if u.Location != nil {
		v := strings.TrimSpace(*u.Location)
		if !validProjectLocation(v) {
			return model.Project{}, ErrValidation
		}
		cleaned.Location = &v
	}
	if u.Archived != nil {
		existing, err := s.repository.GetProject(ctx, id)
		if err != nil {
			return model.Project{}, err
		}
		if *u.Archived && !existing.Archived {
			activeCount, err := s.repository.CountActiveProjects(ctx)
			if err != nil {
				return model.Project{}, err
			}
			if activeCount <= 1 {
				return model.Project{}, ErrLastActiveProject
			}
		}
		v := *u.Archived
		cleaned.Archived = &v
	}
	return s.repository.UpdateProject(ctx, id, cleaned)
}

func validProjectName(value string) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) < 1 || utf8.RuneCountInString(value) > 120 {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}

func validProjectCode(value string) bool {
	if value == "" {
		return true
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 40 {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}

func validProjectLocation(value string) bool {
	if value == "" {
		return true
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 160 {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}
