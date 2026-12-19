package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"
	"siteinspect/database"
	"siteinspect/internal/model"
)

type DefectRepository interface {
	List(context.Context) ([]model.Defect, error)
	Summary(context.Context) (model.Summary, error)
	Create(context.Context, model.Defect) (int64, error)
}

type SQLite struct{ db *sql.DB }

func Open(path string) (*SQLite, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(absolute), 0700); err != nil {
		return nil, err
	}
	// Create private data before SQLite opens it; never expose this directory over HTTP.
	file, err := os.OpenFile(absolute, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}
	db, err := sql.Open("sqlite3", uri.String()+"?_busy_timeout=5000&_foreign_keys=on")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(database.Schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize database: %w", err)
	}
	return &SQLite{db: db}, nil
}

func (s *SQLite) Close() error { return s.db.Close() }

// List returns the latest 200 observations to bound response size.
func (s *SQLite) List(ctx context.Context) ([]model.Defect, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, title, location, priority, status FROM defects ORDER BY id DESC LIMIT 200")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	defects := make([]model.Defect, 0)
	for rows.Next() {
		var defect model.Defect
		if err := rows.Scan(&defect.ID, &defect.Title, &defect.Location, &defect.Priority, &defect.Status); err != nil {
			return nil, err
		}
		defects = append(defects, defect)
	}
	return defects, rows.Err()
}

func (s *SQLite) Create(ctx context.Context, d model.Defect) (int64, error) {
	result, err := s.db.ExecContext(ctx, "INSERT INTO defects (title, location, priority, status) VALUES (?, ?, ?, 'Open')", d.Title, d.Location, d.Priority)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (s *SQLite) Summary(ctx context.Context) (model.Summary, error) {
	var summary model.Summary
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*),
  COALESCE(SUM(status = 'Open'), 0),
  COALESCE(SUM(status = 'In progress'), 0),
  COALESCE(SUM(status = 'Resolved'), 0)
  FROM defects`).Scan(&summary.Total, &summary.Open, &summary.InProgress, &summary.Resolved)
	return summary, err
}
