package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/mattn/go-sqlite3"
	"siteinspect/database"
	"siteinspect/internal/model"
)

// ErrNotFound is returned when a requested defect does not exist.
var ErrNotFound = errors.New("defect not found")

type DefectRepository interface {
	List(ctx context.Context) ([]model.Defect, error)
	ListFiltered(ctx context.Context, filter model.DefectFilter) ([]model.Defect, error)
	GetByID(ctx context.Context, id int) (model.Defect, error)
	Summary(ctx context.Context) (model.Summary, error)
	Create(ctx context.Context, d model.Defect) (int64, error)
	Update(ctx context.Context, id int, u model.DefectUpdate) (model.Defect, error)
	Delete(ctx context.Context, id int) error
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
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}
	return &SQLite{db: db}, nil
}

func migrate(db *sql.DB) error {
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 1 {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		cols, err := tableColumns(tx, "defects")
		if err != nil {
			return err
		}
		if !cols["description"] {
			if _, err := tx.Exec("ALTER TABLE defects ADD COLUMN description TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
		}
		if !cols["updated_at"] {
			if _, err := tx.Exec("ALTER TABLE defects ADD COLUMN updated_at TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("UPDATE defects SET updated_at = created_at WHERE updated_at = ''"); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defects_status ON defects(status)"); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defects_priority ON defects(priority)"); err != nil {
			return err
		}
		if _, err := tx.Exec("PRAGMA user_version = 1"); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func tableColumns(tx *sql.Tx, table string) (map[string]bool, error) {
	rows, err := tx.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := make(map[string]bool)
	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

func (s *SQLite) Close() error { return s.db.Close() }

// List returns the latest 200 observations to bound response size.
func (s *SQLite) List(ctx context.Context) ([]model.Defect, error) {
	return s.ListFiltered(ctx, model.DefectFilter{})
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// ListFiltered returns the latest 200 observations matching the filter.
func (s *SQLite) ListFiltered(ctx context.Context, filter model.DefectFilter) ([]model.Defect, error) {
	var (
		conditions []string
		args       []any
	)
	if filter.Status != "" {
		conditions = append(conditions, "status = ?")
		args = append(args, filter.Status)
	}
	if filter.Priority != "" {
		conditions = append(conditions, "priority = ?")
		args = append(args, filter.Priority)
	}
	if filter.Query != "" {
		pattern := "%" + likeEscaper.Replace(filter.Query) + "%"
		conditions = append(conditions, `(title LIKE ? ESCAPE '\' OR location LIKE ? ESCAPE '\' OR description LIKE ? ESCAPE '\')`)
		args = append(args, pattern, pattern, pattern)
	}
	query := "SELECT id, title, location, description, priority, status, created_at, updated_at FROM defects"
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY id DESC LIMIT 200"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	defects := make([]model.Defect, 0)
	for rows.Next() {
		var defect model.Defect
		if err := rows.Scan(
			&defect.ID,
			&defect.Title,
			&defect.Location,
			&defect.Description,
			&defect.Priority,
			&defect.Status,
			&defect.CreatedAt,
			&defect.UpdatedAt,
		); err != nil {
			return nil, err
		}
		defects = append(defects, defect)
	}
	return defects, rows.Err()
}

func (s *SQLite) GetByID(ctx context.Context, id int) (model.Defect, error) {
	var defect model.Defect
	err := s.db.QueryRowContext(
		ctx,
		"SELECT id, title, location, description, priority, status, created_at, updated_at FROM defects WHERE id = ?",
		id,
	).Scan(
		&defect.ID,
		&defect.Title,
		&defect.Location,
		&defect.Description,
		&defect.Priority,
		&defect.Status,
		&defect.CreatedAt,
		&defect.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Defect{}, ErrNotFound
	}
	return defect, err
}

func (s *SQLite) Create(ctx context.Context, d model.Defect) (int64, error) {
	result, err := s.db.ExecContext(
		ctx,
		"INSERT INTO defects (title, location, description, priority, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'Open', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)",
		d.Title, d.Location, d.Description, d.Priority,
	)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (s *SQLite) Update(ctx context.Context, id int, u model.DefectUpdate) (model.Defect, error) {
	var (
		sets []string
		args []any
	)
	if u.Title != nil {
		sets = append(sets, "title = ?")
		args = append(args, *u.Title)
	}
	if u.Location != nil {
		sets = append(sets, "location = ?")
		args = append(args, *u.Location)
	}
	if u.Description != nil {
		sets = append(sets, "description = ?")
		args = append(args, *u.Description)
	}
	if u.Priority != nil {
		sets = append(sets, "priority = ?")
		args = append(args, *u.Priority)
	}
	if u.Status != nil {
		sets = append(sets, "status = ?")
		args = append(args, *u.Status)
	}
	sets = append(sets, "updated_at = CURRENT_TIMESTAMP")
	args = append(args, id)

	result, err := s.db.ExecContext(ctx, "UPDATE defects SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...)
	if err != nil {
		return model.Defect{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return model.Defect{}, err
	}
	if affected == 0 {
		return model.Defect{}, ErrNotFound
	}
	return s.GetByID(ctx, id)
}

func (s *SQLite) Delete(ctx context.Context, id int) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM defects WHERE id = ?", id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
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
