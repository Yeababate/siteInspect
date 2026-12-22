package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"siteinspect/internal/model"
)

const projectSelectColumns = `SELECT p.id, p.name, p.code, p.location, p.archived,
	(SELECT COUNT(*) FROM defects d WHERE d.project_id = p.id) AS defect_count,
	(SELECT COUNT(*) FROM defects d WHERE d.project_id = p.id AND d.status != 'Resolved') AS open_count,
	(SELECT COUNT(*) FROM floor_plans f WHERE f.project_id = p.id) AS floor_plan_count,
	p.created_at
	FROM projects p`

func scanProject(scanner interface{ Scan(dest ...any) error }) (model.Project, error) {
	var (
		p        model.Project
		archived int
	)
	err := scanner.Scan(
		&p.ID,
		&p.Name,
		&p.Code,
		&p.Location,
		&archived,
		&p.DefectCount,
		&p.OpenCount,
		&p.FloorPlanCount,
		&p.CreatedAt,
	)
	if err != nil {
		return model.Project{}, err
	}
	p.Archived = archived != 0
	return p, nil
}

func (s *SQLite) ListProjects(ctx context.Context) ([]model.Project, error) {
	rows, err := s.db.QueryContext(ctx, projectSelectColumns+` ORDER BY p.archived ASC, p.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	projects := make([]model.Project, 0)
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		projects = append(projects, p)
	}
	return projects, rows.Err()
}

func (s *SQLite) GetProject(ctx context.Context, id int64) (model.Project, error) {
	p, err := scanProject(s.db.QueryRowContext(ctx, projectSelectColumns+` WHERE p.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return model.Project{}, ErrNotFound
	}
	return p, err
}

func (s *SQLite) CreateProject(ctx context.Context, p model.Project) (model.Project, error) {
	result, err := s.db.ExecContext(
		ctx,
		`INSERT INTO projects (name, code, location, archived, created_at)
		 VALUES (?, ?, ?, 0, CURRENT_TIMESTAMP)`,
		p.Name, p.Code, p.Location,
	)
	if err != nil {
		return model.Project{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return model.Project{}, err
	}
	return s.GetProject(ctx, id)
}

func (s *SQLite) UpdateProject(ctx context.Context, id int64, u model.ProjectUpdate) (model.Project, error) {
	var (
		sets []string
		args []any
	)
	if u.Name != nil {
		sets = append(sets, "name = ?")
		args = append(args, *u.Name)
	}
	if u.Code != nil {
		sets = append(sets, "code = ?")
		args = append(args, *u.Code)
	}
	if u.Location != nil {
		sets = append(sets, "location = ?")
		args = append(args, *u.Location)
	}
	if u.Archived != nil {
		val := 0
		if *u.Archived {
			val = 1
		}
		sets = append(sets, "archived = ?")
		args = append(args, val)
	}
	if len(sets) == 0 {
		return s.GetProject(ctx, id)
	}
	args = append(args, id)
	result, err := s.db.ExecContext(ctx, "UPDATE projects SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...)
	if err != nil {
		return model.Project{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return model.Project{}, err
	}
	if affected == 0 {
		return model.Project{}, ErrNotFound
	}
	return s.GetProject(ctx, id)
}

func (s *SQLite) CountActiveProjects(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE archived = 0`).Scan(&count)
	return count, err
}
