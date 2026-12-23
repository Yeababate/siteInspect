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
	"time"

	_ "github.com/mattn/go-sqlite3"
	"siteinspect/database"
	"siteinspect/internal/model"
)

// ErrNotFound is returned when a requested defect or child resource does not exist.
var ErrNotFound = errors.New("defect not found")

type DefectRepository interface {
	List(ctx context.Context) ([]model.Defect, error)
	ListFiltered(ctx context.Context, filter model.DefectFilter) ([]model.Defect, error)
	CountFiltered(ctx context.Context, filter model.DefectFilter) (int, error)
	ListLocations(ctx context.Context) ([]string, error)
	ListLocationsByProject(ctx context.Context, projectID int64) ([]string, error)
	GetByID(ctx context.Context, id int) (model.Defect, error)
	Summary(ctx context.Context) (model.Summary, error)
	SummaryByProject(ctx context.Context, projectID int64) (model.Summary, error)
	CountAssignedOpenByProject(ctx context.Context, projectID int64, assignees []string) (int, error)
	CategoryBreakdownByProject(ctx context.Context, projectID int64) ([]model.CategoryBreakdown, error)
	Create(ctx context.Context, d model.Defect) (int64, error)
	Update(ctx context.Context, id int, u model.DefectUpdate) (model.Defect, error)
	Delete(ctx context.Context, id int) error

	ListPhotos(ctx context.Context, defectID int) ([]model.Photo, error)
	ListPhotosByDefectIDs(ctx context.Context, defectIDs []int) (map[int][]model.Photo, error)
	GetPhoto(ctx context.Context, defectID, photoID int) (model.Photo, error)
	CreatePhoto(ctx context.Context, p model.Photo) (model.Photo, error)
	DeletePhoto(ctx context.Context, defectID, photoID int) (model.Photo, error)

	ListNotes(ctx context.Context, defectID int) ([]model.Note, error)
	ListNotesByDefectIDs(ctx context.Context, defectIDs []int) (map[int][]model.Note, error)
	CreateNote(ctx context.Context, n model.Note) (model.Note, error)

	ListFloorPlans(ctx context.Context) ([]model.FloorPlan, error)
	ListFloorPlansByProject(ctx context.Context, projectID int64) ([]model.FloorPlan, error)
	GetFloorPlan(ctx context.Context, id int64) (model.FloorPlan, error)
	CreateFloorPlan(ctx context.Context, fp model.FloorPlan) (model.FloorPlan, error)
	DeleteFloorPlan(ctx context.Context, id int64) (model.FloorPlan, error)
	SetDefectPin(ctx context.Context, defectID int, floorPlanID int64, pinX, pinY float64) (model.Defect, error)

	ListProjects(ctx context.Context) ([]model.Project, error)
	GetProject(ctx context.Context, id int64) (model.Project, error)
	CreateProject(ctx context.Context, p model.Project) (model.Project, error)
	UpdateProject(ctx context.Context, id int64, u model.ProjectUpdate) (model.Project, error)
	CountActiveProjects(ctx context.Context) (int, error)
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
	db, err := sql.Open("sqlite3", uri.String()+"?_journal_mode=WAL&_busy_timeout=5000&_foreign_keys=on")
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
	if version < 5 {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS floor_plans (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
			level TEXT NOT NULL DEFAULT '',
			storage_name TEXT NOT NULL UNIQUE,
			original_name TEXT NOT NULL,
			content_type TEXT NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
			source_type TEXT NOT NULL CHECK (source_type IN ('image', 'pdf')),
			width INTEGER NOT NULL DEFAULT 0,
			height INTEGER NOT NULL DEFAULT 0,
			size_bytes INTEGER NOT NULL CHECK (size_bytes > 0),
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
			return err
		}
		cols, err := tableColumns(tx, "defects")
		if err != nil {
			return err
		}
		if !cols["floor_plan_id"] {
			if _, err := tx.Exec("ALTER TABLE defects ADD COLUMN floor_plan_id INTEGER NOT NULL DEFAULT 0"); err != nil {
				return err
			}
		}
		if !cols["pin_x"] {
			if _, err := tx.Exec("ALTER TABLE defects ADD COLUMN pin_x REAL NOT NULL DEFAULT 0"); err != nil {
				return err
			}
		}
		if !cols["pin_y"] {
			if _, err := tx.Exec("ALTER TABLE defects ADD COLUMN pin_y REAL NOT NULL DEFAULT 0"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defects_floor_plan_id ON defects(floor_plan_id)"); err != nil {
			return err
		}
		if _, err := tx.Exec("PRAGMA user_version = 5"); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 6 {
		if _, err := db.Exec("PRAGMA foreign_keys = OFF"); err != nil {
			return err
		}
		defer func() {
			_, _ = db.Exec("PRAGMA foreign_keys = ON")
		}()

		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY,
			username TEXT NOT NULL UNIQUE,
			display_name TEXT NOT NULL,
			role TEXT NOT NULL CHECK (role IN ('inspector','contractor','viewer')),
			trade TEXT NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL,
			active INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
			return err
		}
		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS sessions (
			token_hash TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id)"); err != nil {
			return err
		}

		if _, err := tx.Exec(`CREATE TABLE defects_v6 (
			id INTEGER PRIMARY KEY,
			title TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 160),
			location TEXT NOT NULL CHECK (length(location) BETWEEN 1 AND 160),
			description TEXT NOT NULL DEFAULT '',
			category TEXT NOT NULL DEFAULT 'General',
			priority TEXT NOT NULL DEFAULT 'Medium' CHECK (priority IN ('Low', 'Medium', 'High')),
			status TEXT NOT NULL DEFAULT 'Open' CHECK (status IN ('Open', 'In progress', 'Ready for review', 'Resolved')),
			assignee TEXT NOT NULL DEFAULT '',
			due_date TEXT NOT NULL DEFAULT '',
			floor_plan_id INTEGER NOT NULL DEFAULT 0,
			pin_x REAL NOT NULL DEFAULT 0,
			pin_y REAL NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at TEXT NOT NULL DEFAULT ''
		)`); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO defects_v6 (id, title, location, description, category, priority, status, assignee, due_date, floor_plan_id, pin_x, pin_y, created_at, updated_at)
			SELECT id, title, location, description, category, priority, status, assignee, due_date, floor_plan_id, pin_x, pin_y, created_at, updated_at FROM defects`); err != nil {
			return err
		}
		if _, err := tx.Exec(`DROP TABLE defects`); err != nil {
			return err
		}
		if _, err := tx.Exec(`ALTER TABLE defects_v6 RENAME TO defects`); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defects_status ON defects(status)"); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defects_priority ON defects(priority)"); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defects_category ON defects(category)"); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defects_due_date ON defects(due_date)"); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defects_floor_plan_id ON defects(floor_plan_id)"); err != nil {
			return err
		}
		if _, err := tx.Exec("PRAGMA user_version = 6"); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
			return err
		}
	}
	if version < 7 {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS projects (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
			code TEXT NOT NULL DEFAULT '',
			location TEXT NOT NULL DEFAULT '',
			archived INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
			return err
		}
		var projectCount int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM projects`).Scan(&projectCount); err != nil {
			return err
		}
		if projectCount == 0 {
			if _, err := tx.Exec(`INSERT INTO projects (id, name, code, location) VALUES (1, 'Main Site', 'SITE-01', '')`); err != nil {
				return err
			}
		}
		defectCols, err := tableColumns(tx, "defects")
		if err != nil {
			return err
		}
		if !defectCols["project_id"] {
			if _, err := tx.Exec("ALTER TABLE defects ADD COLUMN project_id INTEGER NOT NULL DEFAULT 1"); err != nil {
				return err
			}
		}
		planCols, err := tableColumns(tx, "floor_plans")
		if err != nil {
			return err
		}
		if !planCols["project_id"] {
			if _, err := tx.Exec("ALTER TABLE floor_plans ADD COLUMN project_id INTEGER NOT NULL DEFAULT 1"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_defects_project_id ON defects(project_id)"); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_floor_plans_project_id ON floor_plans(project_id)"); err != nil {
			return err
		}
		if _, err := tx.Exec("PRAGMA user_version = 7"); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 8 {
		if _, err := db.Exec("PRAGMA foreign_keys = OFF"); err != nil {
			return err
		}
		defer func() {
			_, _ = db.Exec("PRAGMA foreign_keys = ON")
		}()

		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		if _, err := tx.Exec(`CREATE TABLE users_v8 (
			id INTEGER PRIMARY KEY,
			username TEXT NOT NULL UNIQUE,
			display_name TEXT NOT NULL,
			role TEXT NOT NULL CHECK (role IN ('admin','inspector','contractor','viewer')),
			trade TEXT NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL,
			active INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO users_v8 (id, username, display_name, role, trade, password_hash, active, created_at)
			SELECT id, username, display_name, role, trade, password_hash, active, created_at FROM users`); err != nil {
			return err
		}
		if _, err := tx.Exec(`DROP TABLE users`); err != nil {
			return err
		}
		if _, err := tx.Exec(`ALTER TABLE users_v8 RENAME TO users`); err != nil {
			return err
		}

		var totalUsers, adminCount int
		if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN role = 'admin' THEN 1 ELSE 0 END), 0) FROM users`).Scan(&totalUsers, &adminCount); err != nil {
			return err
		}
		if totalUsers > 0 && adminCount == 0 {
			if _, err := tx.Exec(`UPDATE users
				SET role = 'admin'
				WHERE id = (
					SELECT id FROM users
					ORDER BY CASE WHEN role = 'inspector' THEN 0 ELSE 1 END, active DESC, id ASC
					LIMIT 1
				)`); err != nil {
				return err
			}
		}

		if _, err := tx.Exec("PRAGMA user_version = 8"); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
			return err
		}
	}
	if version < 9 {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		userCols, err := tableColumns(tx, "users")
		if err != nil {
			return err
		}
		if !userCols["email"] {
			if _, err := tx.Exec("ALTER TABLE users ADD COLUMN email TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email_unique ON users(LOWER(email)) WHERE email != ''"); err != nil {
			return err
		}
		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS auth_tokens (
			token_hash TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			kind TEXT NOT NULL CHECK (kind IN ('invite', 'password_reset')),
			expires_at TEXT NOT NULL,
			used_at TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_auth_tokens_user_id ON auth_tokens(user_id)"); err != nil {
			return err
		}
		if _, err := tx.Exec("PRAGMA user_version = 9"); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	if version < 10 {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()

		if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS idempotency_keys (
			cache_key TEXT PRIMARY KEY,
			status INTEGER NOT NULL,
			location TEXT NOT NULL DEFAULT '',
			body BLOB NOT NULL,
			expires_at TEXT NOT NULL
		)`); err != nil {
			return err
		}
		if _, err := tx.Exec("CREATE INDEX IF NOT EXISTS idx_idempotency_keys_expires_at ON idempotency_keys(expires_at)"); err != nil {
			return err
		}
		if _, err := tx.Exec("PRAGMA user_version = 10"); err != nil {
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

func (s *SQLite) PingContext(ctx context.Context) error { return s.db.PingContext(ctx) }

const defectSelectColumns = `SELECT d.id, d.project_id, d.title, d.location, d.description, d.category, d.priority, d.status,
	d.assignee, d.due_date,
	(SELECT COUNT(*) FROM defect_photos p WHERE p.defect_id = d.id) AS photo_count,
	(d.due_date != '' AND d.due_date < date('now') AND d.status != 'Resolved') AS overdue,
	d.floor_plan_id, d.pin_x, d.pin_y,
	d.created_at, d.updated_at
	FROM defects d`

// List returns the latest 200 observations to bound response size.
func (s *SQLite) List(ctx context.Context) ([]model.Defect, error) {
	return s.ListFiltered(ctx, model.DefectFilter{Limit: 200})
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

const (
	defaultListLimit  = 100
	maxListLimit      = 500
	exportSafetyLimit = 2000
	inBatchSize       = 400
)

func buildFilterWhere(filter model.DefectFilter) (string, []any) {
	var (
		conditions []string
		args       []any
	)
	if filter.ProjectID > 0 {
		conditions = append(conditions, "d.project_id = ?")
		args = append(args, filter.ProjectID)
	}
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
	if strings.TrimSpace(filter.Location) != "" {
		conditions = append(conditions, "LOWER(TRIM(d.location)) = LOWER(TRIM(?))")
		args = append(args, filter.Location)
	}
	if strings.TrimSpace(filter.Assignee) != "" {
		conditions = append(conditions, "LOWER(TRIM(d.assignee)) = LOWER(TRIM(?))")
		args = append(args, filter.Assignee)
	}
	if filter.Overdue {
		conditions = append(conditions, "(d.due_date != '' AND d.due_date < date('now') AND d.status != 'Resolved')")
	}
	if filter.Query != "" {
		pattern := "%" + likeEscaper.Replace(filter.Query) + "%"
		conditions = append(conditions, `(d.title LIKE ? ESCAPE '\' OR d.location LIKE ? ESCAPE '\' OR d.description LIKE ? ESCAPE '\' OR d.assignee LIKE ? ESCAPE '\')`)
		args = append(args, pattern, pattern, pattern, pattern)
	}
	if len(conditions) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

func orderByClause(sort string) string {
	switch sort {
	case "oldest":
		return " ORDER BY d.id ASC"
	case "due_asc":
		return " ORDER BY CASE WHEN d.due_date = '' THEN 1 ELSE 0 END ASC, d.due_date ASC, d.id DESC"
	case "priority_desc":
		return " ORDER BY CASE d.priority WHEN 'High' THEN 1 WHEN 'Medium' THEN 2 ELSE 3 END ASC, d.id DESC"
	case "status":
		return " ORDER BY CASE d.status WHEN 'Open' THEN 1 WHEN 'In progress' THEN 2 WHEN 'Ready for review' THEN 3 ELSE 4 END ASC, d.id DESC"
	default:
		return " ORDER BY d.id DESC"
	}
}

// CountFiltered returns the total number of defects matching the filter.
func (s *SQLite) CountFiltered(ctx context.Context, filter model.DefectFilter) (int, error) {
	where, args := buildFilterWhere(filter)
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM defects d"+where, args...).Scan(&count)
	return count, err
}

// ListFiltered returns defects matching the filter with sorting and pagination.
func (s *SQLite) ListFiltered(ctx context.Context, filter model.DefectFilter) ([]model.Defect, error) {
	where, args := buildFilterWhere(filter)
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	var limit int
	switch {
	case filter.Limit < 0:
		limit = exportSafetyLimit
	case filter.Limit == 0:
		limit = defaultListLimit
	default:
		limit = filter.Limit
		if limit > maxListLimit {
			limit = maxListLimit
		}
	}
	query := defectSelectColumns + where + orderByClause(filter.Sort) + " LIMIT ? OFFSET ?"
	args = append(args, limit, offset)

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
			&defect.ProjectID,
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
			&defect.FloorPlanID,
			&defect.PinX,
			&defect.PinY,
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

// ListLocations returns sorted distinct non-empty trimmed locations across all defects,
// deduplicated case-insensitively.
func (s *SQLite) ListLocations(ctx context.Context) ([]string, error) {
	return s.ListLocationsByProject(ctx, 0)
}

// ListLocationsByProject returns sorted distinct non-empty trimmed locations for a project
// (or all projects when projectID <= 0), deduplicated case-insensitively.
func (s *SQLite) ListLocationsByProject(ctx context.Context, projectID int64) ([]string, error) {
	query := `SELECT MIN(TRIM(location))
		 FROM defects
		 WHERE TRIM(location) != ''`
	var args []any
	if projectID > 0 {
		query += ` AND project_id = ?`
		args = append(args, projectID)
	}
	query += ` GROUP BY LOWER(TRIM(location))
		 ORDER BY LOWER(TRIM(location)) ASC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	locations := make([]string, 0)
	for rows.Next() {
		var loc string
		if err := rows.Scan(&loc); err != nil {
			return nil, err
		}
		locations = append(locations, loc)
	}
	return locations, rows.Err()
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
		&defect.ProjectID,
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
		&defect.FloorPlanID,
		&defect.PinX,
		&defect.PinY,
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
	projectID := d.ProjectID
	if projectID <= 0 {
		projectID = 1
	}
	result, err := s.db.ExecContext(
		ctx,
		`INSERT INTO defects (project_id, title, location, description, category, priority, status, assignee, due_date, floor_plan_id, pin_x, pin_y, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, 'Open', ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		projectID, d.Title, d.Location, d.Description, category, d.Priority, d.Assignee, d.DueDate, d.FloorPlanID, d.PinX, d.PinY,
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
	if u.FloorPlanID != nil {
		sets = append(sets, "floor_plan_id = ?")
		args = append(args, *u.FloorPlanID)
	}
	if u.PinX != nil {
		sets = append(sets, "pin_x = ?")
		args = append(args, *u.PinX)
	}
	if u.PinY != nil {
		sets = append(sets, "pin_y = ?")
		args = append(args, *u.PinY)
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
	return s.SummaryByProject(ctx, 0)
}

func (s *SQLite) SummaryByProject(ctx context.Context, projectID int64) (model.Summary, error) {
	var summary model.Summary
	query := `SELECT COUNT(*),
  COALESCE(SUM(status = 'Open'), 0),
  COALESCE(SUM(status = 'In progress'), 0),
  COALESCE(SUM(status = 'Ready for review'), 0),
  COALESCE(SUM(status = 'Resolved'), 0),
  COALESCE(SUM(priority = 'High' AND status != 'Resolved'), 0),
  COALESCE(SUM(due_date != '' AND due_date < date('now') AND status != 'Resolved'), 0)
  FROM defects`
	var args []any
	if projectID > 0 {
		query += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	err := s.db.QueryRowContext(ctx, query, args...).Scan(
		&summary.Total,
		&summary.Open,
		&summary.InProgress,
		&summary.ReadyForReview,
		&summary.Resolved,
		&summary.HighOpen,
		&summary.Overdue,
	)
	return summary, err
}

// CountAssignedOpenByProject counts non-resolved defects in the project assigned
// to any of the provided display names or usernames (case-insensitive).
func (s *SQLite) CountAssignedOpenByProject(ctx context.Context, projectID int64, assignees []string) (int, error) {
	seen := make(map[string]struct{}, len(assignees))
	clean := make([]string, 0, len(assignees))
	for _, a := range assignees {
		norm := strings.ToLower(strings.TrimSpace(a))
		if norm == "" {
			continue
		}
		if _, ok := seen[norm]; ok {
			continue
		}
		seen[norm] = struct{}{}
		clean = append(clean, norm)
	}
	if len(clean) == 0 {
		return 0, nil
	}
	placeholders := strings.Repeat("?,", len(clean)-1) + "?"
	query := `SELECT COUNT(*) FROM defects WHERE status != 'Resolved'`
	args := make([]any, 0, len(clean)+1)
	if projectID > 0 {
		query += ` AND project_id = ?`
		args = append(args, projectID)
	}
	query += ` AND LOWER(TRIM(assignee)) IN (` + placeholders + `)`
	for _, name := range clean {
		args = append(args, name)
	}
	var count int
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&count)
	return count, err
}

// CategoryBreakdownByProject returns open and total defect counts grouped by category.
func (s *SQLite) CategoryBreakdownByProject(ctx context.Context, projectID int64) ([]model.CategoryBreakdown, error) {
	query := `SELECT category,
		COALESCE(SUM(CASE WHEN status != 'Resolved' THEN 1 ELSE 0 END), 0) AS open_count,
		COUNT(*) AS total_count
		FROM defects`
	var args []any
	if projectID > 0 {
		query += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	query += ` GROUP BY category ORDER BY open_count DESC, total_count DESC, category ASC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	breakdown := make([]model.CategoryBreakdown, 0)
	for rows.Next() {
		var item model.CategoryBreakdown
		if err := rows.Scan(&item.Category, &item.OpenCount, &item.TotalCount); err != nil {
			return nil, err
		}
		breakdown = append(breakdown, item)
	}
	return breakdown, rows.Err()
}

func uniquePositiveIDs(ids []int) []int {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[int]struct{}, len(ids))
	out := make([]int, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func photoURL(defectID, photoID int) string {
	return fmt.Sprintf("/api/defects/%d/photos/%d", defectID, photoID)
}

func (s *SQLite) ListPhotosByDefectIDs(ctx context.Context, defectIDs []int) (map[int][]model.Photo, error) {
	result := make(map[int][]model.Photo)
	unique := uniquePositiveIDs(defectIDs)
	if len(unique) == 0 {
		return result, nil
	}
	for start := 0; start < len(unique); start += inBatchSize {
		end := start + inBatchSize
		if end > len(unique) {
			end = len(unique)
		}
		chunk := unique[start:end]
		placeholders := strings.Repeat("?,", len(chunk)-1) + "?"
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := s.db.QueryContext(
			ctx,
			`SELECT id, defect_id, storage_name, original_name, content_type, size_bytes, created_at
			 FROM defect_photos WHERE defect_id IN (`+placeholders+`) ORDER BY id ASC`,
			args...,
		)
		if err != nil {
			return nil, err
		}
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
				rows.Close()
				return nil, err
			}
			p.URL = photoURL(p.DefectID, p.ID)
			result[p.DefectID] = append(result[p.DefectID], p)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return result, nil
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

func (s *SQLite) ListNotesByDefectIDs(ctx context.Context, defectIDs []int) (map[int][]model.Note, error) {
	result := make(map[int][]model.Note)
	unique := uniquePositiveIDs(defectIDs)
	if len(unique) == 0 {
		return result, nil
	}
	for start := 0; start < len(unique); start += inBatchSize {
		end := start + inBatchSize
		if end > len(unique) {
			end = len(unique)
		}
		chunk := unique[start:end]
		placeholders := strings.Repeat("?,", len(chunk)-1) + "?"
		args := make([]any, len(chunk))
		for i, id := range chunk {
			args[i] = id
		}
		rows, err := s.db.QueryContext(
			ctx,
			`SELECT id, defect_id, kind, author, body, created_at
			 FROM defect_notes WHERE defect_id IN (`+placeholders+`) ORDER BY id ASC`,
			args...,
		)
		if err != nil {
			return nil, err
		}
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
				rows.Close()
				return nil, err
			}
			result[n.DefectID] = append(result[n.DefectID], n)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return result, nil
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

func floorPlanImageURL(id int64) string {
	return fmt.Sprintf("/api/floor-plans/%d/image", id)
}

func (s *SQLite) ListFloorPlans(ctx context.Context) ([]model.FloorPlan, error) {
	return s.ListFloorPlansByProject(ctx, 0)
}

func (s *SQLite) ListFloorPlansByProject(ctx context.Context, projectID int64) ([]model.FloorPlan, error) {
	query := `SELECT id, project_id, name, level, storage_name, original_name, content_type, source_type, width, height, size_bytes, created_at
		 FROM floor_plans`
	var args []any
	if projectID > 0 {
		query += ` WHERE project_id = ?`
		args = append(args, projectID)
	}
	query += ` ORDER BY id DESC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plans := make([]model.FloorPlan, 0)
	for rows.Next() {
		var fp model.FloorPlan
		if err := rows.Scan(
			&fp.ID,
			&fp.ProjectID,
			&fp.Name,
			&fp.Level,
			&fp.StorageName,
			&fp.OriginalName,
			&fp.ContentType,
			&fp.SourceType,
			&fp.Width,
			&fp.Height,
			&fp.SizeBytes,
			&fp.CreatedAt,
		); err != nil {
			return nil, err
		}
		fp.ImageURL = floorPlanImageURL(fp.ID)
		plans = append(plans, fp)
	}
	return plans, rows.Err()
}

func (s *SQLite) GetFloorPlan(ctx context.Context, id int64) (model.FloorPlan, error) {
	var fp model.FloorPlan
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, project_id, name, level, storage_name, original_name, content_type, source_type, width, height, size_bytes, created_at
		 FROM floor_plans WHERE id = ?`,
		id,
	).Scan(
		&fp.ID,
		&fp.ProjectID,
		&fp.Name,
		&fp.Level,
		&fp.StorageName,
		&fp.OriginalName,
		&fp.ContentType,
		&fp.SourceType,
		&fp.Width,
		&fp.Height,
		&fp.SizeBytes,
		&fp.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.FloorPlan{}, ErrNotFound
	}
	if err != nil {
		return model.FloorPlan{}, err
	}
	fp.ImageURL = floorPlanImageURL(fp.ID)
	return fp, nil
}

func (s *SQLite) CreateFloorPlan(ctx context.Context, fp model.FloorPlan) (model.FloorPlan, error) {
	projectID := fp.ProjectID
	if projectID <= 0 {
		projectID = 1
	}
	result, err := s.db.ExecContext(
		ctx,
		`INSERT INTO floor_plans (project_id, name, level, storage_name, original_name, content_type, source_type, width, height, size_bytes, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		projectID, fp.Name, fp.Level, fp.StorageName, fp.OriginalName, fp.ContentType, fp.SourceType, fp.Width, fp.Height, fp.SizeBytes,
	)
	if err != nil {
		return model.FloorPlan{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return model.FloorPlan{}, err
	}
	return s.GetFloorPlan(ctx, id)
}

func (s *SQLite) DeleteFloorPlan(ctx context.Context, id int64) (model.FloorPlan, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.FloorPlan{}, err
	}
	defer tx.Rollback()

	var fp model.FloorPlan
	err = tx.QueryRowContext(
		ctx,
		`SELECT id, project_id, name, level, storage_name, original_name, content_type, source_type, width, height, size_bytes, created_at
		 FROM floor_plans WHERE id = ?`,
		id,
	).Scan(
		&fp.ID,
		&fp.ProjectID,
		&fp.Name,
		&fp.Level,
		&fp.StorageName,
		&fp.OriginalName,
		&fp.ContentType,
		&fp.SourceType,
		&fp.Width,
		&fp.Height,
		&fp.SizeBytes,
		&fp.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.FloorPlan{}, ErrNotFound
	}
	if err != nil {
		return model.FloorPlan{}, err
	}
	fp.ImageURL = floorPlanImageURL(fp.ID)

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE defects SET floor_plan_id = 0, pin_x = 0, pin_y = 0, updated_at = CURRENT_TIMESTAMP WHERE floor_plan_id = ?`,
		id,
	); err != nil {
		return model.FloorPlan{}, err
	}
	result, err := tx.ExecContext(ctx, "DELETE FROM floor_plans WHERE id = ?", id)
	if err != nil {
		return model.FloorPlan{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return model.FloorPlan{}, err
	}
	if affected == 0 {
		return model.FloorPlan{}, ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return model.FloorPlan{}, err
	}
	return fp, nil
}

func (s *SQLite) SetDefectPin(ctx context.Context, defectID int, floorPlanID int64, pinX, pinY float64) (model.Defect, error) {
	result, err := s.db.ExecContext(
		ctx,
		`UPDATE defects SET floor_plan_id = ?, pin_x = ?, pin_y = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		floorPlanID, pinX, pinY, defectID,
	)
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
	return s.GetByID(ctx, defectID)
}

// IdempotencyRecord holds a persisted HTTP response for X-Idempotency-Key replay.
type IdempotencyRecord struct {
	Status    int
	Location  string
	Body      []byte
	ExpiresAt time.Time
}

// IdempotencyStore is an optional repository capability for durable idempotency caching.
type IdempotencyStore interface {
	GetIdempotency(ctx context.Context, cacheKey string, now time.Time) (IdempotencyRecord, bool, error)
	SaveIdempotency(ctx context.Context, cacheKey string, rec IdempotencyRecord) error
}

func (s *SQLite) GetIdempotency(ctx context.Context, cacheKey string, now time.Time) (IdempotencyRecord, bool, error) {
	var (
		rec          IdempotencyRecord
		expiresAtStr string
	)
	err := s.db.QueryRowContext(
		ctx,
		`SELECT status, location, body, expires_at
		 FROM idempotency_keys
		 WHERE cache_key = ?`,
		cacheKey,
	).Scan(&rec.Status, &rec.Location, &rec.Body, &expiresAtStr)
	if errors.Is(err, sql.ErrNoRows) {
		return IdempotencyRecord{}, false, nil
	}
	if err != nil {
		return IdempotencyRecord{}, false, err
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, expiresAtStr)
	if err != nil {
		return IdempotencyRecord{}, false, err
	}
	if !expiresAt.After(now) {
		if _, delErr := s.db.ExecContext(ctx, `DELETE FROM idempotency_keys WHERE cache_key = ?`, cacheKey); delErr != nil {
			return IdempotencyRecord{}, false, delErr
		}
		return IdempotencyRecord{}, false, nil
	}
	rec.ExpiresAt = expiresAt
	return rec, true, nil
}

func (s *SQLite) SaveIdempotency(ctx context.Context, cacheKey string, rec IdempotencyRecord) error {
	now := time.Now().UTC()
	if _, err := s.db.ExecContext(
		ctx,
		`DELETE FROM idempotency_keys WHERE expires_at <= ?`,
		now.Format(time.RFC3339Nano),
	); err != nil {
		return err
	}
	body := rec.Body
	if body == nil {
		body = []byte{}
	}
	_, err := s.db.ExecContext(
		ctx,
		`INSERT OR REPLACE INTO idempotency_keys (cache_key, status, location, body, expires_at)
		 VALUES (?, ?, ?, ?, ?)`,
		cacheKey, rec.Status, rec.Location, body, rec.ExpiresAt.UTC().Format(time.RFC3339Nano),
	)
	return err
}
