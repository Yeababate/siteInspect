package repository

import (
	"context"
	"database/sql"
	"encoding/json"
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

// ErrNotFound is returned when a requested defect or child resource does not exist.
var ErrNotFound = errors.New("defect not found")

type DefectRepository interface {
	List(ctx context.Context) ([]model.Defect, error)
	ListFiltered(ctx context.Context, filter model.DefectFilter) ([]model.Defect, error)
	GetByID(ctx context.Context, id int) (model.Defect, error)
	Summary(ctx context.Context) (model.Summary, error)
	Create(ctx context.Context, d model.Defect) (int64, error)
	Update(ctx context.Context, id int, u model.DefectUpdate) (model.Defect, error)
	Delete(ctx context.Context, id int) error

	ListPhotos(ctx context.Context, defectID int) ([]model.Photo, error)
	GetPhoto(ctx context.Context, defectID, photoID int) (model.Photo, error)
	CreatePhoto(ctx context.Context, p model.Photo) (model.Photo, error)
	DeletePhoto(ctx context.Context, defectID, photoID int) (model.Photo, error)

	ListNotes(ctx context.Context, defectID int) ([]model.Note, error)
	CreateNote(ctx context.Context, n model.Note) (model.Note, error)

	SaveAnalysis(ctx context.Context, a model.Analysis) (model.Analysis, error)
	LatestAnalysis(ctx context.Context, defectID int) (*model.Analysis, error)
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
	if version < 2 {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		cols, err := tableColumns(tx, "defects")
		if err != nil {
			return err
		}
		if !cols["category"] {
			if _, err := tx.Exec("ALTER TABLE defects ADD COLUMN category TEXT NOT NULL DEFAULT 'General'"); err != nil {
				return err
			}
		}
		if !cols["assignee"] {
			if _, err := tx.Exec("ALTER TABLE defects ADD COLUMN assignee TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
		}
		if !cols["due_date"] {
			if _, err := tx.Exec("ALTER TABLE defects ADD COLUMN due_date TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defects_category ON defects(category)"); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defects_due_date ON defects(due_date)"); err != nil {
			return err
		}
		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS defect_photos (
			id INTEGER PRIMARY KEY,
			defect_id INTEGER NOT NULL REFERENCES defects(id) ON DELETE CASCADE,
			storage_name TEXT NOT NULL UNIQUE,
			original_name TEXT NOT NULL,
			content_type TEXT NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
			size_bytes INTEGER NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 5242880),
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defect_photos_defect_id ON defect_photos(defect_id)"); err != nil {
			return err
		}
		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS defect_notes (
			id INTEGER PRIMARY KEY,
			defect_id INTEGER NOT NULL REFERENCES defects(id) ON DELETE CASCADE,
			kind TEXT NOT NULL DEFAULT 'comment' CHECK (kind IN ('comment', 'status_change')),
			author TEXT NOT NULL DEFAULT 'Inspector',
			body TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 1000),
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defect_notes_defect_id ON defect_notes(defect_id)"); err != nil {
			return err
		}
		if _, err := tx.Exec("PRAGMA user_version = 2"); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 3 {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS defect_analyses (
			id INTEGER PRIMARY KEY,
			defect_id INTEGER NOT NULL REFERENCES defects(id) ON DELETE CASCADE,
			photo_id INTEGER NOT NULL DEFAULT 0,
			engine TEXT NOT NULL,
			crack_detected INTEGER NOT NULL DEFAULT 0,
			severity TEXT NOT NULL,
			confidence REAL NOT NULL DEFAULT 0,
			crack_coverage_pct REAL NOT NULL DEFAULT 0,
			pattern TEXT NOT NULL DEFAULT '',
			suggested_category TEXT NOT NULL DEFAULT 'General',
			suggested_priority TEXT NOT NULL DEFAULT 'Medium',
			safety_flag INTEGER NOT NULL DEFAULT 0,
			safety_note TEXT NOT NULL DEFAULT '',
			summary TEXT NOT NULL DEFAULT '',
			recommendations_json TEXT NOT NULL DEFAULT '[]',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defect_analyses_defect_id ON defect_analyses(defect_id)"); err != nil {
			return err
		}
		if _, err := tx.Exec("PRAGMA user_version = 3"); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 4 {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		if _, err := tx.Exec(`CREATE TABLE defect_photos_v4 (
			id INTEGER PRIMARY KEY,
			defect_id INTEGER NOT NULL REFERENCES defects(id) ON DELETE CASCADE,
			storage_name TEXT NOT NULL UNIQUE,
			original_name TEXT NOT NULL,
			content_type TEXT NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
			size_bytes INTEGER NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 20971520),
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO defect_photos_v4 (id, defect_id, storage_name, original_name, content_type, size_bytes, created_at)
			SELECT id, defect_id, storage_name, original_name, content_type, size_bytes, created_at FROM defect_photos`); err != nil {
			return err
		}
		if _, err := tx.Exec(`DROP TABLE defect_photos`); err != nil {
			return err
		}
		if _, err := tx.Exec(`ALTER TABLE defect_photos_v4 RENAME TO defect_photos`); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defect_photos_defect_id ON defect_photos(defect_id)"); err != nil {
			return err
		}
		if _, err := tx.Exec("PRAGMA user_version = 4"); err != nil {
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

const defectSelectColumns = `SELECT d.id, d.title, d.location, d.description, d.category, d.priority, d.status,
	d.assignee, d.due_date,
	(SELECT COUNT(*) FROM defect_photos p WHERE p.defect_id = d.id) AS photo_count,
	(d.due_date != '' AND d.due_date < date('now') AND d.status != 'Resolved') AS overdue,
	d.created_at, d.updated_at
	FROM defects d`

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
		conditions = append(conditions, "d.status = ?")
		args = append(args, filter.Status)
	}
	if filter.Priority != "" {
		conditions = append(conditions, "d.priority = ?")
		args = append(args, filter.Priority)
	}
	if filter.Category != "" {
		conditions = append(conditions, "d.category = ?")
		args = append(args, filter.Category)
	}
	if filter.Overdue {
		conditions = append(conditions, "(d.due_date != '' AND d.due_date < date('now') AND d.status != 'Resolved')")
	}
	if filter.Query != "" {
		pattern := "%" + likeEscaper.Replace(filter.Query) + "%"
		conditions = append(conditions, `(d.title LIKE ? ESCAPE '\' OR d.location LIKE ? ESCAPE '\' OR d.description LIKE ? ESCAPE '\' OR d.assignee LIKE ? ESCAPE '\')`)
		args = append(args, pattern, pattern, pattern, pattern)
	}
	query := defectSelectColumns
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	query += " ORDER BY d.id DESC LIMIT 200"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	defects := make([]model.Defect, 0)
	for rows.Next() {
		var (
			defect  model.Defect
			overdue int
		)
		if err := rows.Scan(
			&defect.ID,
			&defect.Title,
			&defect.Location,
			&defect.Description,
			&defect.Category,
			&defect.Priority,
			&defect.Status,
			&defect.Assignee,
			&defect.DueDate,
			&defect.PhotoCount,
			&overdue,
			&defect.CreatedAt,
			&defect.UpdatedAt,
		); err != nil {
			return nil, err
		}
		defect.Overdue = overdue != 0
		defects = append(defects, defect)
	}
	return defects, rows.Err()
}

func (s *SQLite) GetByID(ctx context.Context, id int) (model.Defect, error) {
	var (
		defect  model.Defect
		overdue int
	)
	err := s.db.QueryRowContext(
		ctx,
		defectSelectColumns+" WHERE d.id = ?",
		id,
	).Scan(
		&defect.ID,
		&defect.Title,
		&defect.Location,
		&defect.Description,
		&defect.Category,
		&defect.Priority,
		&defect.Status,
		&defect.Assignee,
		&defect.DueDate,
		&defect.PhotoCount,
		&overdue,
		&defect.CreatedAt,
		&defect.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Defect{}, ErrNotFound
	}
	defect.Overdue = overdue != 0
	return defect, err
}

func (s *SQLite) Create(ctx context.Context, d model.Defect) (int64, error) {
	category := d.Category
	if category == "" {
		category = "General"
	}
	result, err := s.db.ExecContext(
		ctx,
		`INSERT INTO defects (title, location, description, category, priority, status, assignee, due_date, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, 'Open', ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		d.Title, d.Location, d.Description, category, d.Priority, d.Assignee, d.DueDate,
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
	if u.Category != nil {
		sets = append(sets, "category = ?")
		args = append(args, *u.Category)
	}
	if u.Priority != nil {
		sets = append(sets, "priority = ?")
		args = append(args, *u.Priority)
	}
	if u.Status != nil {
		sets = append(sets, "status = ?")
		args = append(args, *u.Status)
	}
	if u.Assignee != nil {
		sets = append(sets, "assignee = ?")
		args = append(args, *u.Assignee)
	}
	if u.DueDate != nil {
		sets = append(sets, "due_date = ?")
		args = append(args, *u.DueDate)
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
  COALESCE(SUM(status = 'Resolved'), 0),
  COALESCE(SUM(priority = 'High' AND status != 'Resolved'), 0),
  COALESCE(SUM(due_date != '' AND due_date < date('now') AND status != 'Resolved'), 0)
  FROM defects`).Scan(
		&summary.Total,
		&summary.Open,
		&summary.InProgress,
		&summary.Resolved,
		&summary.HighOpen,
		&summary.Overdue,
	)
	return summary, err
}

func photoURL(defectID, photoID int) string {
	return fmt.Sprintf("/api/defects/%d/photos/%d", defectID, photoID)
}

func (s *SQLite) ListPhotos(ctx context.Context, defectID int) ([]model.Photo, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, defect_id, storage_name, original_name, content_type, size_bytes, created_at
		 FROM defect_photos WHERE defect_id = ? ORDER BY id ASC`,
		defectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	photos := make([]model.Photo, 0)
	for rows.Next() {
		var p model.Photo
		if err := rows.Scan(
			&p.ID,
			&p.DefectID,
			&p.StorageName,
			&p.Filename,
			&p.ContentType,
			&p.SizeBytes,
			&p.CreatedAt,
		); err != nil {
			return nil, err
		}
		p.URL = photoURL(p.DefectID, p.ID)
		photos = append(photos, p)
	}
	return photos, rows.Err()
}

func (s *SQLite) GetPhoto(ctx context.Context, defectID, photoID int) (model.Photo, error) {
	var p model.Photo
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, defect_id, storage_name, original_name, content_type, size_bytes, created_at
		 FROM defect_photos WHERE id = ? AND defect_id = ?`,
		photoID, defectID,
	).Scan(
		&p.ID,
		&p.DefectID,
		&p.StorageName,
		&p.Filename,
		&p.ContentType,
		&p.SizeBytes,
		&p.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Photo{}, ErrNotFound
	}
	if err != nil {
		return model.Photo{}, err
	}
	p.URL = photoURL(p.DefectID, p.ID)
	return p, nil
}

func (s *SQLite) CreatePhoto(ctx context.Context, p model.Photo) (model.Photo, error) {
	result, err := s.db.ExecContext(
		ctx,
		`INSERT INTO defect_photos (defect_id, storage_name, original_name, content_type, size_bytes, created_at)
		 VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		p.DefectID, p.StorageName, p.Filename, p.ContentType, p.SizeBytes,
	)
	if err != nil {
		return model.Photo{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return model.Photo{}, err
	}
	return s.GetPhoto(ctx, p.DefectID, int(id))
}

func (s *SQLite) DeletePhoto(ctx context.Context, defectID, photoID int) (model.Photo, error) {
	photo, err := s.GetPhoto(ctx, defectID, photoID)
	if err != nil {
		return model.Photo{}, err
	}
	result, err := s.db.ExecContext(
		ctx,
		"DELETE FROM defect_photos WHERE id = ? AND defect_id = ?",
		photoID, defectID,
	)
	if err != nil {
		return model.Photo{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return model.Photo{}, err
	}
	if affected == 0 {
		return model.Photo{}, ErrNotFound
	}
	return photo, nil
}

func (s *SQLite) ListNotes(ctx context.Context, defectID int) ([]model.Note, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, defect_id, kind, author, body, created_at
		 FROM defect_notes WHERE defect_id = ? ORDER BY id ASC`,
		defectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notes := make([]model.Note, 0)
	for rows.Next() {
		var n model.Note
		if err := rows.Scan(
			&n.ID,
			&n.DefectID,
			&n.Kind,
			&n.Author,
			&n.Body,
			&n.CreatedAt,
		); err != nil {
			return nil, err
		}
		notes = append(notes, n)
	}
	return notes, rows.Err()
}

func (s *SQLite) CreateNote(ctx context.Context, n model.Note) (model.Note, error) {
	kind := n.Kind
	if kind == "" {
		kind = "comment"
	}
	author := n.Author
	if author == "" {
		author = "Inspector"
	}
	result, err := s.db.ExecContext(
		ctx,
		`INSERT INTO defect_notes (defect_id, kind, author, body, created_at)
		 VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		n.DefectID, kind, author, n.Body,
	)
	if err != nil {
		return model.Note{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return model.Note{}, err
	}
	var created model.Note
	err = s.db.QueryRowContext(
		ctx,
		`SELECT id, defect_id, kind, author, body, created_at
		 FROM defect_notes WHERE id = ?`,
		id,
	).Scan(
		&created.ID,
		&created.DefectID,
		&created.Kind,
		&created.Author,
		&created.Body,
		&created.CreatedAt,
	)
	return created, err
}

func (s *SQLite) SaveAnalysis(ctx context.Context, a model.Analysis) (model.Analysis, error) {
	var exists int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM defects WHERE id = ?", a.DefectID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Analysis{}, ErrNotFound
	}
	if err != nil {
		return model.Analysis{}, err
	}

	recs := a.Recommendations
	if recs == nil {
		recs = make([]string, 0)
	}
	recsJSON, err := json.Marshal(recs)
	if err != nil {
		return model.Analysis{}, fmt.Errorf("encode recommendations: %w", err)
	}
	crackDetected := 0
	if a.CrackDetected {
		crackDetected = 1
	}
	safetyFlag := 0
	if a.SafetyFlag {
		safetyFlag = 1
	}

	result, err := s.db.ExecContext(
		ctx,
		`INSERT INTO defect_analyses (
			defect_id, photo_id, engine, crack_detected, severity, confidence,
			crack_coverage_pct, pattern, suggested_category, suggested_priority,
			safety_flag, safety_note, summary, recommendations_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		a.DefectID, a.PhotoID, a.Engine, crackDetected, a.Severity, a.Confidence,
		a.CrackCoveragePct, a.Pattern, a.SuggestedCategory, a.SuggestedPriority,
		safetyFlag, a.SafetyNote, a.Summary, string(recsJSON),
	)
	if err != nil {
		return model.Analysis{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return model.Analysis{}, err
	}
	row := s.db.QueryRowContext(
		ctx,
		`SELECT id, defect_id, photo_id, engine, crack_detected, severity, confidence,
			crack_coverage_pct, pattern, suggested_category, suggested_priority,
			safety_flag, safety_note, summary, recommendations_json, created_at
		 FROM defect_analyses WHERE id = ?`,
		id,
	)
	return scanAnalysis(row)
}

func (s *SQLite) LatestAnalysis(ctx context.Context, defectID int) (*model.Analysis, error) {
	var exists int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM defects WHERE id = ?", defectID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	row := s.db.QueryRowContext(
		ctx,
		`SELECT id, defect_id, photo_id, engine, crack_detected, severity, confidence,
			crack_coverage_pct, pattern, suggested_category, suggested_priority,
			safety_flag, safety_note, summary, recommendations_json, created_at
		 FROM defect_analyses WHERE defect_id = ? ORDER BY id DESC LIMIT 1`,
		defectID,
	)
	analysis, err := scanAnalysis(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &analysis, nil
}

func scanAnalysis(row *sql.Row) (model.Analysis, error) {
	var (
		a             model.Analysis
		crackDetected int
		safetyFlag    int
		recsJSON      string
	)
	if err := row.Scan(
		&a.ID,
		&a.DefectID,
		&a.PhotoID,
		&a.Engine,
		&crackDetected,
		&a.Severity,
		&a.Confidence,
		&a.CrackCoveragePct,
		&a.Pattern,
		&a.SuggestedCategory,
		&a.SuggestedPriority,
		&safetyFlag,
		&a.SafetyNote,
		&a.Summary,
		&recsJSON,
		&a.CreatedAt,
	); err != nil {
		return model.Analysis{}, err
	}
	a.CrackDetected = crackDetected != 0
	a.SafetyFlag = safetyFlag != 0
	var recs []string
	if recsJSON != "" {
		if err := json.Unmarshal([]byte(recsJSON), &recs); err != nil {
			return model.Analysis{}, fmt.Errorf("decode recommendations: %w", err)
		}
	}
	if recs == nil {
		recs = make([]string, 0)
	}
	a.Recommendations = recs
	return a, nil
}
