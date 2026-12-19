package repository

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"siteinspect/internal/model"
)

func strPtr(s string) *string { return &s }

func TestOpenFreshDatabaseSchemaAndMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fresh.db")
	repo, err := Open(path)
	if err != nil {
		t.Fatalf("Open fresh db: %v", err)
	}
	defer repo.Close()

	var version int
	if err := repo.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if version != 1 {
		t.Fatalf("user_version = %d, want 1", version)
	}

	cols := testTableColumns(t, repo.db, "defects")
	for _, want := range []string{"id", "title", "location", "description", "priority", "status", "created_at", "updated_at"} {
		if !cols[want] {
			t.Fatalf("missing column %q in defects table (have %v)", want, cols)
		}
	}

	indexed := testIndexedColumns(t, repo.db, "defects")
	for _, want := range []string{"status", "priority"} {
		if !indexed[want] {
			t.Fatalf("missing index on column %q (indexed: %v)", want, indexed)
		}
	}
}

func TestOpenLegacyDatabaseMigrationAndIdempotency(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")

	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	legacySchema := `
CREATE TABLE defects (
    id INTEGER PRIMARY KEY,
    title TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 160),
    location TEXT NOT NULL CHECK (length(location) BETWEEN 1 AND 160),
    priority TEXT NOT NULL DEFAULT 'Medium' CHECK (priority IN ('Low', 'Medium', 'High')),
    status TEXT NOT NULL DEFAULT 'Open' CHECK (status IN ('Open', 'In progress', 'Resolved')),
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO defects (id, title, location, priority, status, created_at) VALUES
    (1, 'Legacy crack', 'North stair', 'High', 'Open', '2025-01-15 10:00:00'),
    (2, 'Legacy seal', 'Roof hatch', 'Low', 'Resolved', '2025-01-16 11:30:00');
`
	if _, err := raw.Exec(legacySchema); err != nil {
		raw.Close()
		t.Fatalf("seed legacy db: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	repo, err := Open(path)
	if err != nil {
		t.Fatalf("Open migrated db: %v", err)
	}

	var version int
	if err := repo.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		repo.Close()
		t.Fatalf("read user_version: %v", err)
	}
	if version != 1 {
		repo.Close()
		t.Fatalf("user_version = %d, want 1", version)
	}

	ctx := context.Background()
	d1, err := repo.GetByID(ctx, 1)
	if err != nil {
		repo.Close()
		t.Fatalf("GetByID(1): %v", err)
	}
	if d1.Title != "Legacy crack" || d1.Description != "" || d1.CreatedAt != "2025-01-15 10:00:00" || d1.UpdatedAt != "2025-01-15 10:00:00" {
		repo.Close()
		t.Fatalf("unexpected migrated row 1: %+v", d1)
	}

	d2, err := repo.GetByID(ctx, 2)
	if err != nil {
		repo.Close()
		t.Fatalf("GetByID(2): %v", err)
	}
	if d2.Status != "Resolved" || d2.Description != "" || d2.UpdatedAt != "2025-01-16 11:30:00" {
		repo.Close()
		t.Fatalf("unexpected migrated row 2: %+v", d2)
	}

	if err := repo.Close(); err != nil {
		t.Fatalf("close repo: %v", err)
	}

	// Reopening an already-migrated database must be idempotent and preserve data.
	repo2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen migrated db: %v", err)
	}
	defer repo2.Close()

	list, err := repo2.List(ctx)
	if err != nil {
		t.Fatalf("List after reopen: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("len(list) = %d, want 2", len(list))
	}
}

func TestRepositoryCRUDAndNotFound(t *testing.T) {
	repo, err := Open(filepath.Join(t.TempDir(), "crud.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer repo.Close()

	ctx := context.Background()

	id, err := repo.Create(ctx, model.Defect{
		Title:       "Spalling concrete",
		Location:    "Level 02, east wing",
		Description: "Near column B4\nNeeds patching",
		Priority:    "High",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if id <= 0 {
		t.Fatalf("Create returned non-positive id: %d", id)
	}

	got, err := repo.GetByID(ctx, int(id))
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.ID != int(id) || got.Title != "Spalling concrete" || got.Location != "Level 02, east wing" ||
		got.Description != "Near column B4\nNeeds patching" || got.Priority != "High" || got.Status != "Open" {
		t.Fatalf("unexpected created defect: %+v", got)
	}
	if got.CreatedAt == "" || got.UpdatedAt == "" {
		t.Fatalf("expected timestamps to be populated: %+v", got)
	}

	if _, err := repo.GetByID(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID(9999) err = %v, want ErrNotFound", err)
	}

	// Backdate updated_at so Update's timestamp refresh is deterministically observable.
	if _, err := repo.db.ExecContext(ctx, "UPDATE defects SET updated_at = '2020-01-01 00:00:00' WHERE id = ?", id); err != nil {
		t.Fatalf("backdate updated_at: %v", err)
	}

	updated, err := repo.Update(ctx, int(id), model.DefectUpdate{
		Status:      strPtr("In progress"),
		Description: strPtr("Patching scheduled"),
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Title != "Spalling concrete" || updated.Location != "Level 02, east wing" || updated.Priority != "High" {
		t.Fatalf("partial update modified untouched fields: %+v", updated)
	}
	if updated.Status != "In progress" || updated.Description != "Patching scheduled" {
		t.Fatalf("partial update did not apply changes: %+v", updated)
	}
	if updated.UpdatedAt == "" || updated.UpdatedAt == "2020-01-01 00:00:00" {
		t.Fatalf("expected updated_at to refresh, got %q", updated.UpdatedAt)
	}

	if _, err := repo.Update(ctx, 9999, model.DefectUpdate{Status: strPtr("Resolved")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(9999) err = %v, want ErrNotFound", err)
	}

	if err := repo.Delete(ctx, int(id)); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.GetByID(ctx, int(id)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetByID after delete err = %v, want ErrNotFound", err)
	}
	if err := repo.Delete(ctx, int(id)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second Delete err = %v, want ErrNotFound", err)
	}
}

func TestRepositoryListFilteredAndEscaping(t *testing.T) {
	repo, err := Open(filepath.Join(t.TempDir(), "filter.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer repo.Close()

	ctx := context.Background()

	empty, err := repo.ListFiltered(ctx, model.DefectFilter{})
	if err != nil {
		t.Fatalf("ListFiltered empty: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}

	seed := []struct {
		defect model.Defect
		status string
	}{
		{model.Defect{Title: "100% waterproof membrane", Location: "Roof deck", Description: "Seam check", Priority: "High"}, "Open"},
		{model.Defect{Title: "1000mm expansion gap", Location: "Basement", Description: "Measured wide", Priority: "High"}, "Open"},
		{model.Defect{Title: "Check col_B4 joint", Location: "Level 02", Description: "Hairline crack", Priority: "Medium"}, "In progress"},
		{model.Defect{Title: "Check colXB4 joint", Location: "Level 02", Description: "Surface scuff", Priority: "Medium"}, "In progress"},
		{model.Defect{Title: "Drawing ref", Location: "Site office", Description: `See C:\site\plan for details`, Priority: "Low"}, "Resolved"},
	}
	for _, item := range seed {
		id, err := repo.Create(ctx, item.defect)
		if err != nil {
			t.Fatalf("seed Create: %v", err)
		}
		if item.status != "Open" {
			if _, err := repo.Update(ctx, int(id), model.DefectUpdate{Status: strPtr(item.status)}); err != nil {
				t.Fatalf("seed Update status: %v", err)
			}
		}
	}

	cases := []struct {
		name      string
		filter    model.DefectFilter
		wantCount int
		wantTitle string
	}{
		{"status filter", model.DefectFilter{Status: "In progress"}, 2, ""},
		{"priority filter", model.DefectFilter{Priority: "Low"}, 1, "Drawing ref"},
		{"combined status and priority", model.DefectFilter{Status: "Open", Priority: "High"}, 2, ""},
		{"case-insensitive title", model.DefectFilter{Query: "WATERPROOF"}, 1, "100% waterproof membrane"},
		{"case-insensitive location", model.DefectFilter{Query: "roof DECK"}, 1, "100% waterproof membrane"},
		{"case-insensitive description", model.DefectFilter{Query: "HAIRLINE"}, 1, "Check col_B4 joint"},
		{"percent literal escaped", model.DefectFilter{Query: "100%"}, 1, "100% waterproof membrane"},
		{"underscore literal escaped", model.DefectFilter{Query: "col_B4"}, 1, "Check col_B4 joint"},
		{"backslash literal escaped", model.DefectFilter{Query: `C:\site`}, 1, "Drawing ref"},
		{"no match", model.DefectFilter{Status: "Resolved", Priority: "High"}, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.ListFiltered(ctx, tc.filter)
			if err != nil {
				t.Fatalf("ListFiltered(%+v): %v", tc.filter, err)
			}
			if got == nil {
				t.Fatalf("ListFiltered(%+v) returned nil slice", tc.filter)
			}
			if len(got) != tc.wantCount {
				t.Fatalf("len = %d, want %d (got %+v)", len(got), tc.wantCount, got)
			}
			if tc.wantTitle != "" && got[0].Title != tc.wantTitle {
				t.Fatalf("got title %q, want %q", got[0].Title, tc.wantTitle)
			}
		})
	}
}

func TestRepositoryListCapOrderingAndSummary(t *testing.T) {
	repo, err := Open(filepath.Join(t.TempDir(), "cap.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer repo.Close()

	ctx := context.Background()
	for i := 1; i <= 205; i++ {
		id, err := repo.Create(ctx, model.Defect{
			Title:    "Observation",
			Location: "West wing",
			Priority: "Medium",
		})
		if err != nil {
			t.Fatalf("Create %d: %v", i, err)
		}
		if i <= 3 {
			if _, err := repo.Update(ctx, int(id), model.DefectUpdate{Status: strPtr("In progress")}); err != nil {
				t.Fatalf("Update In progress: %v", err)
			}
		} else if i <= 5 {
			if _, err := repo.Update(ctx, int(id), model.DefectUpdate{Status: strPtr("Resolved")}); err != nil {
				t.Fatalf("Update Resolved: %v", err)
			}
		}
	}

	listed, err := repo.ListFiltered(ctx, model.DefectFilter{})
	if err != nil {
		t.Fatalf("ListFiltered: %v", err)
	}
	if len(listed) != 200 {
		t.Fatalf("len(listed) = %d, want 200", len(listed))
	}
	if listed[0].ID != 205 || listed[199].ID != 6 {
		t.Fatalf("expected id DESC 205..6, got first=%d last=%d", listed[0].ID, listed[199].ID)
	}

	summary, err := repo.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if summary.Total != 205 || summary.Open != 200 || summary.InProgress != 3 || summary.Resolved != 2 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func testTableColumns(t *testing.T, db *sql.DB, table string) map[string]bool {
	t.Helper()
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		t.Fatalf("PRAGMA table_info: %v", err)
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
			t.Fatalf("scan table_info: %v", err)
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("table_info rows: %v", err)
	}
	return cols
}

func testIndexedColumns(t *testing.T, db *sql.DB, table string) map[string]bool {
	t.Helper()
	rows, err := db.Query("PRAGMA index_list(" + table + ")")
	if err != nil {
		t.Fatalf("PRAGMA index_list: %v", err)
	}
	defer rows.Close()
	var indexNames []string
	for rows.Next() {
		var (
			seq     int
			name    string
			unique  int
			origin  string
			partial int
		)
		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			t.Fatalf("scan index_list: %v", err)
		}
		indexNames = append(indexNames, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("index_list rows: %v", err)
	}

	cols := make(map[string]bool)
	for _, idx := range indexNames {
		infoRows, err := db.Query("PRAGMA index_info(" + idx + ")")
		if err != nil {
			t.Fatalf("PRAGMA index_info(%s): %v", idx, err)
		}
		for infoRows.Next() {
			var (
				seqno int
				cid   int
				name  sql.NullString
			)
			if err := infoRows.Scan(&seqno, &cid, &name); err != nil {
				infoRows.Close()
				t.Fatalf("scan index_info: %v", err)
			}
			if name.Valid {
				cols[name.String] = true
			}
		}
		infoRows.Close()
	}
	return cols
}
