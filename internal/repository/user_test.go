package repository

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"siteinspect/internal/model"
)

func TestMigrationV6PreservesDataAndEnablesReadyForReview(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "v5.db")
	// Seed a v5 database with existing defect, floor plan, photo, and note.
	raw, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`PRAGMA foreign_keys = ON`,
		`CREATE TABLE defects (
			id INTEGER PRIMARY KEY,
			title TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 160),
			location TEXT NOT NULL CHECK (length(location) BETWEEN 1 AND 160),
			priority TEXT NOT NULL DEFAULT 'Medium' CHECK (priority IN ('Low', 'Medium', 'High')),
			status TEXT NOT NULL DEFAULT 'Open' CHECK (status IN ('Open', 'In progress', 'Resolved')),
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
			description TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT '',
			category TEXT NOT NULL DEFAULT 'General',
			assignee TEXT NOT NULL DEFAULT '',
			due_date TEXT NOT NULL DEFAULT '',
			floor_plan_id INTEGER NOT NULL DEFAULT 0,
			pin_x REAL NOT NULL DEFAULT 0,
			pin_y REAL NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE floor_plans (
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
		)`,
		`CREATE TABLE defect_photos (
			id INTEGER PRIMARY KEY,
			defect_id INTEGER NOT NULL REFERENCES defects(id) ON DELETE CASCADE,
			storage_name TEXT NOT NULL UNIQUE,
			original_name TEXT NOT NULL,
			content_type TEXT NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
			size_bytes INTEGER NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 20971520),
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE defect_notes (
			id INTEGER PRIMARY KEY,
			defect_id INTEGER NOT NULL REFERENCES defects(id) ON DELETE CASCADE,
			kind TEXT NOT NULL DEFAULT 'comment' CHECK (kind IN ('comment', 'status_change')),
			author TEXT NOT NULL DEFAULT 'Inspector',
			body TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 1000),
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`INSERT INTO floor_plans (id, name, level, storage_name, original_name, content_type, source_type, width, height, size_bytes)
		 VALUES (1, 'Ground Floor', 'L1', 'plan_abc.png', 'l1.png', 'image/png', 'image', 100, 100, 1024)`,
		`INSERT INTO defects (id, title, location, description, category, priority, status, assignee, due_date, floor_plan_id, pin_x, pin_y, updated_at)
		 VALUES (1, 'Wall crack', 'North corridor', 'Hairline', 'Structural', 'High', 'Open', 'Bob', '2026-12-31', 1, 0.25, 0.75, CURRENT_TIMESTAMP)`,
		`INSERT INTO defect_photos (id, defect_id, storage_name, original_name, content_type, size_bytes)
		 VALUES (1, 1, 'photo1.jpg', 'crack.jpg', 'image/jpeg', 2048)`,
		`INSERT INTO defect_notes (id, defect_id, kind, author, body)
		 VALUES (1, 1, 'comment', 'Inspector', 'Initial note')`,
		`PRAGMA user_version = 5`,
	}
	for _, stmt := range stmts {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("seed v5 stmt failed: %v\n%s", err, stmt)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	// Open runs migration v6.
	repo, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open (migrate v6): %v", err)
	}
	defer repo.Close()

	ctx := context.Background()
	d, err := repo.GetByID(ctx, 1)
	if err != nil {
		t.Fatalf("GetByID after v6: %v", err)
	}
	if d.Title != "Wall crack" || d.FloorPlanID != 1 || d.PinX != 0.25 || d.PinY != 0.75 || d.PhotoCount != 1 {
		t.Fatalf("existing defect data lost after migration: %+v", d)
	}
	notes, err := repo.ListNotes(ctx, 1)
	if err != nil || len(notes) != 1 {
		t.Fatalf("existing notes lost: %+v, %v", notes, err)
	}

	// Ready for review status is now allowed.
	ready := "Ready for review"
	updated, err := repo.Update(ctx, 1, model.DefectUpdate{Status: &ready})
	if err != nil {
		t.Fatalf("Update to Ready for review failed: %v", err)
	}
	if updated.Status != "Ready for review" {
		t.Fatalf("status = %q, want Ready for review", updated.Status)
	}
	summary, err := repo.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if summary.ReadyForReview != 1 || summary.Total != 1 {
		t.Fatalf("summary = %+v, want ReadyForReview=1 Total=1", summary)
	}
}

func TestUserAndSessionRepository(t *testing.T) {
	repo, err := Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	ctx := context.Background()

	count, err := repo.CountUsers(ctx)
	if err != nil || count != 0 {
		t.Fatalf("initial CountUsers = %d, %v", count, err)
	}

	created, err := repo.CreateUser(ctx, model.User{
		Username:     "alice",
		DisplayName:  "Alice Inspector",
		Role:         model.RoleInspector,
		Trade:        "QA",
		PasswordHash: "hash1",
		Active:       true,
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if created.ID == 0 || !created.Active {
		t.Fatalf("unexpected created user: %+v", created)
	}

	// Duplicate username rejected.
	if _, err := repo.CreateUser(ctx, model.User{
		Username:     "alice",
		DisplayName:  "Dup",
		Role:         model.RoleViewer,
		PasswordHash: "hash2",
		Active:       true,
	}); !errors.Is(err, ErrDuplicateUsername) {
		t.Fatalf("duplicate username err = %v, want ErrDuplicateUsername", err)
	}

	// Session create & lookup.
	exp := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	if err := repo.CreateSession(ctx, model.Session{
		TokenHash: "tokhash1",
		UserID:    created.ID,
		ExpiresAt: exp,
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	sess, user, err := repo.GetSessionWithUser(ctx, "tokhash1")
	if err != nil {
		t.Fatalf("GetSessionWithUser: %v", err)
	}
	if sess.UserID != created.ID || user.Username != "alice" {
		t.Fatalf("got sess=%+v user=%+v", sess, user)
	}

	// Delete session.
	if err := repo.DeleteSession(ctx, "tokhash1"); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, _, err := repo.GetSessionWithUser(ctx, "tokhash1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestMigrationV8PromotesAdminAndAllowsAllRoles(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "v7.db")
	raw, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	exp := time.Now().UTC().Add(time.Hour).Truncate(time.Second).Format(time.RFC3339)
	stmts := []string{
		`PRAGMA foreign_keys = ON`,
		`CREATE TABLE defects (
			id INTEGER PRIMARY KEY,
			project_id INTEGER NOT NULL DEFAULT 1,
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
		)`,
		`CREATE TABLE floor_plans (
			id INTEGER PRIMARY KEY,
			project_id INTEGER NOT NULL DEFAULT 1,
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
		)`,
		`CREATE TABLE projects (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
			code TEXT NOT NULL DEFAULT '',
			location TEXT NOT NULL DEFAULT '',
			archived INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`INSERT INTO projects (id, name, code, location) VALUES (1, 'Main Site', 'SITE-01', '')`,
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY,
			username TEXT NOT NULL UNIQUE,
			display_name TEXT NOT NULL,
			role TEXT NOT NULL CHECK (role IN ('inspector','contractor','viewer')),
			trade TEXT NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL,
			active INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE sessions (
			token_hash TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`INSERT INTO users (id, username, display_name, role, trade, password_hash, active)
		 VALUES (1, 'alex', 'Alex Lead', 'inspector', '', 'hash_alex', 1)`,
		`INSERT INTO users (id, username, display_name, role, trade, password_hash, active)
		 VALUES (2, 'sam', 'Sam Inspector', 'inspector', '', 'hash_sam', 1)`,
		`INSERT INTO users (id, username, display_name, role, trade, password_hash, active)
		 VALUES (3, 'bob', 'Bob Contractor', 'contractor', 'Electrical', 'hash_bob', 1)`,
		`INSERT INTO sessions (token_hash, user_id, expires_at)
		 VALUES ('sess_alex_v7', 1, '` + exp + `')`,
		`PRAGMA user_version = 7`,
	}
	for _, stmt := range stmts {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("seed v7 stmt failed: %v\n%s", err, stmt)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	repo, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open (migrate v8): %v", err)
	}
	defer repo.Close()

	ctx := context.Background()

	// Earliest active inspector (id=1) is promoted to admin; others keep their roles.
	u1, err := repo.GetUserByID(ctx, 1)
	if err != nil {
		t.Fatalf("GetUserByID(1): %v", err)
	}
	if u1.Role != model.RoleAdmin {
		t.Fatalf("user 1 role = %q, want %q", u1.Role, model.RoleAdmin)
	}
	u2, err := repo.GetUserByID(ctx, 2)
	if err != nil || u2.Role != model.RoleInspector {
		t.Fatalf("user 2 = %+v, %v; want role inspector", u2, err)
	}
	u3, err := repo.GetUserByID(ctx, 3)
	if err != nil || u3.Role != model.RoleContractor {
		t.Fatalf("user 3 = %+v, %v; want role contractor", u3, err)
	}

	// Existing session is preserved and resolves to promoted admin.
	sess, sessUser, err := repo.GetSessionWithUser(ctx, "sess_alex_v7")
	if err != nil {
		t.Fatalf("GetSessionWithUser after v8: %v", err)
	}
	if sess.UserID != 1 || sessUser.Role != model.RoleAdmin {
		t.Fatalf("session after v8 = %+v user=%+v", sess, sessUser)
	}

	// All 4 roles are accepted by the new users CHECK constraint.
	for _, role := range []string{model.RoleAdmin, model.RoleInspector, model.RoleContractor, model.RoleViewer} {
		created, err := repo.CreateUser(ctx, model.User{
			Username:     "user_" + role,
			DisplayName:  "User " + role,
			Role:         role,
			PasswordHash: "hash_" + role,
			Active:       true,
		})
		if err != nil {
			t.Fatalf("CreateUser role=%s: %v", role, err)
		}
		if created.Role != role {
			t.Fatalf("created role = %q, want %q", created.Role, role)
		}
	}
}

func TestMigrationV9AndAuthTokensRepository(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "v8.db")
	raw, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`PRAGMA foreign_keys = ON`,
		`CREATE TABLE defects (
			id INTEGER PRIMARY KEY,
			project_id INTEGER NOT NULL DEFAULT 1,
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
		)`,
		`CREATE TABLE floor_plans (
			id INTEGER PRIMARY KEY,
			project_id INTEGER NOT NULL DEFAULT 1,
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
		)`,
		`CREATE TABLE projects (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
			code TEXT NOT NULL DEFAULT '',
			location TEXT NOT NULL DEFAULT '',
			archived INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`INSERT INTO projects (id, name, code, location) VALUES (1, 'Main Site', 'SITE-01', '')`,
		`CREATE TABLE users (
			id INTEGER PRIMARY KEY,
			username TEXT NOT NULL UNIQUE,
			display_name TEXT NOT NULL,
			role TEXT NOT NULL CHECK (role IN ('admin','inspector','contractor','viewer')),
			trade TEXT NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL,
			active INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE sessions (
			token_hash TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`INSERT INTO users (id, username, display_name, role, trade, password_hash, active)
		 VALUES (1, 'alex', 'Alex Admin', 'admin', '', 'hash_alex', 1)`,
		`PRAGMA user_version = 8`,
	}
	for _, stmt := range stmts {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("seed v8 stmt failed: %v\n%s", err, stmt)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	repo, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open (migrate v9): %v", err)
	}
	defer repo.Close()

	var version int
	if err := repo.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 10 {
		t.Fatalf("user_version = %d, want 10", version)
	}

	ctx := context.Background()

	// Empty email lookup returns ErrNotFound even if existing user has empty email.
	if _, err := repo.GetUserByEmail(ctx, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetUserByEmail empty err = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetUserByEmail(ctx, "   "); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetUserByEmail whitespace err = %v, want ErrNotFound", err)
	}

	// Multiple users with empty email are allowed (partial unique index), while duplicate non-empty email is rejected.
	u1, err := repo.CreateUser(ctx, model.User{
		Username:     "bob",
		Email:        "Bob@Example.com",
		DisplayName:  "Bob Builder",
		Role:         model.RoleContractor,
		PasswordHash: "hash_bob",
		Active:       true,
	})
	if err != nil {
		t.Fatalf("CreateUser bob: %v", err)
	}
	if u1.Email != "bob@example.com" {
		t.Fatalf("normalized email = %q, want bob@example.com", u1.Email)
	}

	if _, err := repo.CreateUser(ctx, model.User{
		Username:     "bob2",
		Email:        "bob@example.com",
		DisplayName:  "Bob Dup",
		Role:         model.RoleViewer,
		PasswordHash: "hash_bob2",
		Active:       true,
	}); !errors.Is(err, ErrDuplicateEmail) {
		t.Fatalf("duplicate email err = %v, want ErrDuplicateEmail", err)
	}

	if _, err := repo.CreateUser(ctx, model.User{
		Username:     "noemail",
		Email:        "",
		DisplayName:  "No Email",
		Role:         model.RoleViewer,
		PasswordHash: "hash_ne",
		Active:       true,
	}); err != nil {
		t.Fatalf("second empty email user should succeed: %v", err)
	}

	found, err := repo.GetUserByEmail(ctx, "BOB@example.com")
	if err != nil || found.ID != u1.ID {
		t.Fatalf("GetUserByEmail = %+v, %v; want id=%d", found, err, u1.ID)
	}

	// Auth token lifecycle: create, lookup, single-use consume, second consume fails.
	now := time.Now().UTC().Truncate(time.Second)
	if err := repo.CreateAuthToken(ctx, model.AuthToken{
		TokenHash: "inv_hash_1",
		UserID:    u1.ID,
		Kind:      model.AuthTokenKindInvite,
		ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatalf("CreateAuthToken invite: %v", err)
	}

	tok, tokUser, err := repo.GetAuthTokenWithUser(ctx, "inv_hash_1", model.AuthTokenKindInvite)
	if err != nil || tokUser.ID != u1.ID || tok.UsedAt != "" {
		t.Fatalf("GetAuthTokenWithUser = %+v, %+v, %v", tok, tokUser, err)
	}
	if _, _, err := repo.GetAuthTokenWithUser(ctx, "inv_hash_1", model.AuthTokenKindPasswordReset); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong kind lookup err = %v, want ErrNotFound", err)
	}

	consumedUser, err := repo.ConsumeAuthToken(ctx, "inv_hash_1", model.AuthTokenKindInvite, now)
	if err != nil || consumedUser.ID != u1.ID {
		t.Fatalf("ConsumeAuthToken = %+v, %v", consumedUser, err)
	}
	if _, err := repo.ConsumeAuthToken(ctx, "inv_hash_1", model.AuthTokenKindInvite, now); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("second ConsumeAuthToken err = %v, want ErrInvalidToken", err)
	}

	// Expired token fails ConsumeAuthToken.
	if err := repo.CreateAuthToken(ctx, model.AuthToken{
		TokenHash: "reset_expired",
		UserID:    u1.ID,
		Kind:      model.AuthTokenKindPasswordReset,
		ExpiresAt: now.Add(-time.Minute),
	}); err != nil {
		t.Fatalf("CreateAuthToken expired: %v", err)
	}
	if _, err := repo.ConsumeAuthToken(ctx, "reset_expired", model.AuthTokenKindPasswordReset, now); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expired ConsumeAuthToken err = %v, want ErrInvalidToken", err)
	}

	// DeleteUserAuthTokens deletes by kind.
	if err := repo.CreateAuthToken(ctx, model.AuthToken{
		TokenHash: "reset_live",
		UserID:    u1.ID,
		Kind:      model.AuthTokenKindPasswordReset,
		ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteUserAuthTokens(ctx, u1.ID, model.AuthTokenKindPasswordReset); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.GetAuthTokenWithUser(ctx, "reset_live", model.AuthTokenKindPasswordReset); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after DeleteUserAuthTokens, got %v", err)
	}
}
