package repository

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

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
	if version != 9 {
		t.Fatalf("user_version = %d, want 9", version)
	}

	cols := testTableColumns(t, repo.db, "defects")
	for _, want := range []string{"id", "project_id", "title", "location", "description", "priority", "status", "category", "assignee", "due_date", "floor_plan_id", "pin_x", "pin_y", "created_at", "updated_at"} {
		if !cols[want] {
			t.Fatalf("missing column %q in defects table (have %v)", want, cols)
		}
	}

	indexed := testIndexedColumns(t, repo.db, "defects")
	for _, want := range []string{"status", "priority", "category", "due_date", "floor_plan_id", "project_id"} {
		if !indexed[want] {
			t.Fatalf("missing index on column %q (indexed: %v)", want, indexed)
		}
	}

	for _, table := range []string{"defect_photos", "defect_notes", "floor_plans", "projects"} {
		if !testTableExists(t, repo.db, table) {
			t.Fatalf("missing table %q", table)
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
	if version != 9 {
		repo.Close()
		t.Fatalf("user_version = %d, want 9", version)
	}

	ctx := context.Background()
	d1, err := repo.GetByID(ctx, 1)
	if err != nil {
		repo.Close()
		t.Fatalf("GetByID(1): %v", err)
	}
	if d1.Title != "Legacy crack" || d1.Description != "" || d1.Category != "General" || d1.Assignee != "" || d1.DueDate != "" ||
		d1.CreatedAt != "2025-01-15 10:00:00" || d1.UpdatedAt != "2025-01-15 10:00:00" {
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

func testTableExists(t *testing.T, db *sql.DB, table string) bool {
	t.Helper()
	var name string
	err := db.QueryRow("SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&name)
	return err == nil && name == table
}

func TestOpenV1DatabaseMigrationToV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	v1Schema := `
CREATE TABLE defects (
    id INTEGER PRIMARY KEY,
    title TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 160),
    location TEXT NOT NULL CHECK (length(location) BETWEEN 1 AND 160),
    description TEXT NOT NULL DEFAULT '',
    priority TEXT NOT NULL DEFAULT 'Medium' CHECK (priority IN ('Low', 'Medium', 'High')),
    status TEXT NOT NULL DEFAULT 'Open' CHECK (status IN ('Open', 'In progress', 'Resolved')),
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_defects_status ON defects(status);
CREATE INDEX idx_defects_priority ON defects(priority);
INSERT INTO defects (id, title, location, description, priority, status, created_at, updated_at) VALUES
    (1, 'V1 defect', 'Tower A', 'Existing note', 'High', 'Open', '2026-01-10 09:00:00', '2026-01-10 09:00:00');
PRAGMA user_version = 1;
`
	if _, err := raw.Exec(v1Schema); err != nil {
		raw.Close()
		t.Fatalf("seed v1 db: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	repo, err := Open(path)
	if err != nil {
		t.Fatalf("Open v1 db: %v", err)
	}
	defer repo.Close()

	var version int
	if err := repo.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if version != 9 {
		t.Fatalf("user_version = %d, want 9", version)
	}

	d, err := repo.GetByID(context.Background(), 1)
	if err != nil {
		t.Fatalf("GetByID(1): %v", err)
	}
	if d.Title != "V1 defect" || d.Description != "Existing note" || d.Category != "General" || d.Assignee != "" || d.DueDate != "" || d.PhotoCount != 0 || d.Overdue {
		t.Fatalf("unexpected migrated v1 defect: %+v", d)
	}
}

func TestRepositoryV2FieldsFilteringAndSummary(t *testing.T) {
	repo, err := Open(filepath.Join(t.TempDir(), "v2.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer repo.Close()

	ctx := context.Background()
	today := time.Now().UTC().Format("2006-01-02")
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")

	id1, err := repo.Create(ctx, model.Defect{
		Title:       "Exposed conduit",
		Location:    "Level 03",
		Description: "Needs junction cover",
		Priority:    "High",
		Category:    "Electrical",
		Assignee:    "Elena Vance",
		DueDate:     yesterday,
	})
	if err != nil {
		t.Fatalf("create 1: %v", err)
	}
	id2, err := repo.Create(ctx, model.Defect{
		Title:    "Rebar spacing",
		Location: "Basement",
		Priority: "High",
		Category: "Structural",
		Assignee: "Marcus Cole",
		DueDate:  today,
	})
	if err != nil {
		t.Fatalf("create 2: %v", err)
	}
	id3, err := repo.Create(ctx, model.Defect{
		Title:    "Pipe flange leak",
		Location: "Mechanical room",
		Priority: "Medium",
		Category: "Plumbing",
		Assignee: "Samira Patel",
		DueDate:  yesterday,
	})
	if err != nil {
		t.Fatalf("create 3: %v", err)
	}
	if _, err := repo.Update(ctx, int(id3), model.DefectUpdate{Status: strPtr("Resolved")}); err != nil {
		t.Fatalf("resolve 3: %v", err)
	}
	id4, err := repo.Create(ctx, model.Defect{
		Title:    "Guardrail bolt",
		Location: "Roof deck",
		Priority: "Low",
		Category: "Safety",
		Assignee: "Elena Vance",
		DueDate:  tomorrow,
	})
	if err != nil {
		t.Fatalf("create 4: %v", err)
	}

	// Verify Overdue boundary: yesterday+Open => true; today+Open => false; yesterday+Resolved => false; tomorrow+Open => false.
	d1, err := repo.GetByID(ctx, int(id1))
	if err != nil {
		t.Fatalf("GetByID(1): %v", err)
	}
	if !d1.Overdue || d1.Category != "Electrical" || d1.Assignee != "Elena Vance" || d1.DueDate != yesterday {
		t.Fatalf("unexpected d1: %+v", d1)
	}
	d2, err := repo.GetByID(ctx, int(id2))
	if err != nil {
		t.Fatalf("GetByID(2): %v", err)
	}
	if d2.Overdue {
		t.Fatalf("due today should not be overdue: %+v", d2)
	}
	d3, err := repo.GetByID(ctx, int(id3))
	if err != nil {
		t.Fatalf("GetByID(3): %v", err)
	}
	if d3.Overdue {
		t.Fatalf("resolved defect should not be overdue: %+v", d3)
	}
	d4, err := repo.GetByID(ctx, int(id4))
	if err != nil {
		t.Fatalf("GetByID(4): %v", err)
	}
	if d4.Overdue {
		t.Fatalf("future due_date should not be overdue: %+v", d4)
	}

	// Summary HighOpen & Overdue counts.
	sum, err := repo.Summary(ctx)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if sum.Total != 4 || sum.Open != 3 || sum.Resolved != 1 || sum.HighOpen != 2 || sum.Overdue != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	// Filter by category.
	elec, err := repo.ListFiltered(ctx, model.DefectFilter{Category: "Electrical"})
	if err != nil || len(elec) != 1 || elec[0].ID != int(id1) {
		t.Fatalf("category filter got (%+v, %v), want id %d", elec, err, id1)
	}

	// Filter by overdue.
	overdue, err := repo.ListFiltered(ctx, model.DefectFilter{Overdue: true})
	if err != nil || len(overdue) != 1 || overdue[0].ID != int(id1) {
		t.Fatalf("overdue filter got (%+v, %v), want id %d", overdue, err, id1)
	}

	// Search q matches assignee case-insensitively.
	byAssignee, err := repo.ListFiltered(ctx, model.DefectFilter{Query: "elena vance"})
	if err != nil || len(byAssignee) != 2 {
		t.Fatalf("assignee search got (%d, %v), want 2", len(byAssignee), err)
	}

	// Update V2 fields (change category, clear assignee and due_date).
	updated, err := repo.Update(ctx, int(id1), model.DefectUpdate{
		Category: strPtr("HVAC"),
		Assignee: strPtr(""),
		DueDate:  strPtr(""),
	})
	if err != nil {
		t.Fatalf("Update V2 fields: %v", err)
	}
	if updated.Category != "HVAC" || updated.Assignee != "" || updated.DueDate != "" || updated.Overdue {
		t.Fatalf("unexpected updated V2 defect: %+v", updated)
	}
}

func TestRepositoryPhotosNotesAndCascade(t *testing.T) {
	repo, err := Open(filepath.Join(t.TempDir(), "photos_notes.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer repo.Close()

	ctx := context.Background()
	id1, err := repo.Create(ctx, model.Defect{Title: "Wall crack", Location: "L1", Priority: "High", Category: "Structural"})
	if err != nil {
		t.Fatalf("create 1: %v", err)
	}
	id2, err := repo.Create(ctx, model.Defect{Title: "Loose tile", Location: "L2", Priority: "Low", Category: "Finishing"})
	if err != nil {
		t.Fatalf("create 2: %v", err)
	}

	// Empty lists are non-nil.
	emptyPhotos, err := repo.ListPhotos(ctx, int(id1))
	if err != nil || emptyPhotos == nil || len(emptyPhotos) != 0 {
		t.Fatalf("empty ListPhotos = (%#v, %v)", emptyPhotos, err)
	}
	emptyNotes, err := repo.ListNotes(ctx, int(id1))
	if err != nil || emptyNotes == nil || len(emptyNotes) != 0 {
		t.Fatalf("empty ListNotes = (%#v, %v)", emptyNotes, err)
	}

	// Create photos for defect 1.
	p1, err := repo.CreatePhoto(ctx, model.Photo{
		DefectID:    int(id1),
		StorageName: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.jpg",
		Filename:    "crack-1.jpg",
		ContentType: "image/jpeg",
		SizeBytes:   1024,
	})
	if err != nil {
		t.Fatalf("CreatePhoto 1: %v", err)
	}
	if p1.ID <= 0 || p1.DefectID != int(id1) || p1.CreatedAt == "" {
		t.Fatalf("unexpected created photo 1: %+v", p1)
	}
	p2, err := repo.CreatePhoto(ctx, model.Photo{
		DefectID:    int(id1),
		StorageName: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.png",
		Filename:    "crack-2.png",
		ContentType: "image/png",
		SizeBytes:   2048,
	})
	if err != nil {
		t.Fatalf("CreatePhoto 2: %v", err)
	}

	// PhotoCount populated on GetByID and ListFiltered.
	got1, err := repo.GetByID(ctx, int(id1))
	if err != nil || got1.PhotoCount != 2 {
		t.Fatalf("GetByID photo_count = %d (err %v), want 2", got1.PhotoCount, err)
	}
	listed, err := repo.ListFiltered(ctx, model.DefectFilter{Category: "Structural"})
	if err != nil || len(listed) != 1 || listed[0].PhotoCount != 2 {
		t.Fatalf("ListFiltered photo_count = %+v (err %v), want 2", listed, err)
	}

	// GetPhoto works for owning defect, returns ErrNotFound for another defect.
	fetched, err := repo.GetPhoto(ctx, int(id1), p1.ID)
	if err != nil || fetched.StorageName != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.jpg" {
		t.Fatalf("GetPhoto = (%+v, %v)", fetched, err)
	}
	if _, err := repo.GetPhoto(ctx, int(id2), p1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-defect GetPhoto err = %v, want ErrNotFound", err)
	}

	// DeletePhoto works for owning defect and rejects cross-defect.
	if _, err := repo.DeletePhoto(ctx, int(id2), p1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-defect DeletePhoto err = %v, want ErrNotFound", err)
	}
	deleted, err := repo.DeletePhoto(ctx, int(id1), p1.ID)
	if err != nil || deleted.StorageName != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.jpg" {
		t.Fatalf("DeletePhoto = (%+v, %v)", deleted, err)
	}
	if _, err := repo.DeletePhoto(ctx, int(id1), p1.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second DeletePhoto err = %v, want ErrNotFound", err)
	}

	// Create notes and verify chronological oldest-first ordering (ORDER BY id ASC).
	n1, err := repo.CreateNote(ctx, model.Note{
		DefectID: int(id1),
		Kind:     "comment",
		Author:   "Elena",
		Body:     "First observation",
	})
	if err != nil {
		t.Fatalf("CreateNote 1: %v", err)
	}
	n2, err := repo.CreateNote(ctx, model.Note{
		DefectID: int(id1),
		Kind:     "status_change",
		Author:   "System",
		Body:     "Status changed from Open to In progress",
	})
	if err != nil {
		t.Fatalf("CreateNote 2: %v", err)
	}
	notes, err := repo.ListNotes(ctx, int(id1))
	if err != nil || len(notes) != 2 {
		t.Fatalf("ListNotes = (%+v, %v), want 2", notes, err)
	}
	if notes[0].ID != n1.ID || notes[1].ID != n2.ID {
		t.Fatalf("expected chronological id ASC (%d, %d), got (%d, %d)", n1.ID, n2.ID, notes[0].ID, notes[1].ID)
	}

	// Deleting defect cascades to defect_photos and defect_notes.
	if err := repo.Delete(ctx, int(id1)); err != nil {
		t.Fatalf("Delete defect 1: %v", err)
	}
	if _, err := repo.GetPhoto(ctx, int(id1), p2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected photo cascaded on defect delete, got err = %v", err)
	}
	var noteCount int
	if err := repo.db.QueryRow("SELECT COUNT(*) FROM defect_notes WHERE defect_id = ?", id1).Scan(&noteCount); err != nil {
		t.Fatalf("count cascaded notes: %v", err)
	}
	if noteCount != 0 {
		t.Fatalf("expected 0 notes after cascade delete, got %d", noteCount)
	}
}

func TestOpenV2DatabaseMigrationToV3(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v2_to_v3.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	v2Schema := `
CREATE TABLE defects (
    id INTEGER PRIMARY KEY,
    title TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 160),
    location TEXT NOT NULL CHECK (length(location) BETWEEN 1 AND 160),
    description TEXT NOT NULL DEFAULT '',
    priority TEXT NOT NULL DEFAULT 'Medium' CHECK (priority IN ('Low', 'Medium', 'High')),
    status TEXT NOT NULL DEFAULT 'Open' CHECK (status IN ('Open', 'In progress', 'Resolved')),
    category TEXT NOT NULL DEFAULT 'General',
    assignee TEXT NOT NULL DEFAULT '',
    due_date TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE defect_photos (
    id INTEGER PRIMARY KEY,
    defect_id INTEGER NOT NULL REFERENCES defects(id) ON DELETE CASCADE,
    storage_name TEXT NOT NULL UNIQUE,
    original_name TEXT NOT NULL,
    content_type TEXT NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
    size_bytes INTEGER NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 5242880),
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE defect_notes (
    id INTEGER PRIMARY KEY,
    defect_id INTEGER NOT NULL REFERENCES defects(id) ON DELETE CASCADE,
    kind TEXT NOT NULL DEFAULT 'comment' CHECK (kind IN ('comment', 'status_change')),
    author TEXT NOT NULL DEFAULT 'Inspector',
    body TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 1000),
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO defects (id, title, location, description, priority, status, category, assignee, due_date, created_at, updated_at) VALUES
    (1, 'V2 beam crack', 'Tower B', 'Spotted on walkthrough', 'High', 'Open', 'Structural', 'Elena', '', '2026-06-01 08:00:00', '2026-06-01 08:00:00');
PRAGMA user_version = 2;
`
	if _, err := raw.Exec(v2Schema); err != nil {
		raw.Close()
		t.Fatalf("seed v2 db: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	repo, err := Open(path)
	if err != nil {
		t.Fatalf("Open v2 db: %v", err)
	}
	defer repo.Close()

	var version int
	if err := repo.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if version != 9 {
		t.Fatalf("user_version = %d, want 9", version)
	}

	if !testTableExists(t, repo.db, "floor_plans") {
		t.Fatalf("missing floor_plans table after v2->v5 migration")
	}
	cols := testTableColumns(t, repo.db, "floor_plans")
	for _, want := range []string{
		"id", "name", "level", "storage_name", "original_name",
		"content_type", "source_type", "width", "height", "size_bytes", "created_at",
	} {
		if !cols[want] {
			t.Fatalf("missing column %q in floor_plans (have %v)", want, cols)
		}
	}

	d, err := repo.GetByID(context.Background(), 1)
	if err != nil {
		t.Fatalf("GetByID(1): %v", err)
	}
	if d.Title != "V2 beam crack" || d.Category != "Structural" || d.FloorPlanID != 0 || d.PinX != 0 || d.PinY != 0 {
		t.Fatalf("existing v2 defect altered by migration: %+v", d)
	}
}

func TestRepositoryFloorPlansAndDefectPinning(t *testing.T) {
	repo, err := Open(filepath.Join(t.TempDir(), "floorplans.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer repo.Close()

	ctx := context.Background()

	empty, err := repo.ListFloorPlans(ctx)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty ListFloorPlans = (%#v, %v)", empty, err)
	}

	fp1, err := repo.CreateFloorPlan(ctx, model.FloorPlan{
		Name:         "Level 1 Structural",
		Level:        "Level 01",
		StorageName:  "plan_1111.png",
		OriginalName: "level1.pdf",
		ContentType:  "image/png",
		SourceType:   "pdf",
		Width:        1200,
		Height:       900,
		SizeBytes:    4096,
	})
	if err != nil {
		t.Fatalf("CreateFloorPlan 1: %v", err)
	}
	if fp1.ID <= 0 || fp1.ImageURL != "/api/floor-plans/1/image" || fp1.SourceType != "pdf" || fp1.Width != 1200 || fp1.Height != 900 {
		t.Fatalf("unexpected fp1: %+v", fp1)
	}

	fp2, err := repo.CreateFloorPlan(ctx, model.FloorPlan{
		Name:         "Roof Plan",
		Level:        "Roof",
		StorageName:  "plan_2222.jpg",
		OriginalName: "roof.jpg",
		ContentType:  "image/jpeg",
		SourceType:   "image",
		Width:        800,
		Height:       600,
		SizeBytes:    2048,
	})
	if err != nil {
		t.Fatalf("CreateFloorPlan 2: %v", err)
	}

	plans, err := repo.ListFloorPlans(ctx)
	if err != nil || len(plans) != 2 || plans[0].ID != fp2.ID || plans[1].ID != fp1.ID {
		t.Fatalf("ListFloorPlans = (%+v, %v), want 2 plans newest first", plans, err)
	}

	if _, err := repo.GetFloorPlan(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetFloorPlan(9999) err = %v, want ErrNotFound", err)
	}

	// Create defect pinned to fp1.
	d1ID, err := repo.Create(ctx, model.Defect{
		Title:       "Column crack",
		Location:    "Grid B4",
		Priority:    "High",
		FloorPlanID: fp1.ID,
		PinX:        0.25,
		PinY:        0.75,
	})
	if err != nil {
		t.Fatalf("Create pinned defect: %v", err)
	}
	d1, err := repo.GetByID(ctx, int(d1ID))
	if err != nil || d1.FloorPlanID != fp1.ID || d1.PinX != 0.25 || d1.PinY != 0.75 {
		t.Fatalf("unexpected pinned defect: %+v (err %v)", d1, err)
	}

	// Move pin via SetDefectPin.
	moved, err := repo.SetDefectPin(ctx, int(d1ID), fp2.ID, 0.6, 0.4)
	if err != nil || moved.FloorPlanID != fp2.ID || moved.PinX != 0.6 || moved.PinY != 0.4 {
		t.Fatalf("SetDefectPin move = (%+v, %v)", moved, err)
	}
	if _, err := repo.SetDefectPin(ctx, 9999, fp2.ID, 0.5, 0.5); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetDefectPin missing defect err = %v, want ErrNotFound", err)
	}

	// Delete fp2 clears pin on linked defect d1.
	deleted, err := repo.DeleteFloorPlan(ctx, fp2.ID)
	if err != nil || deleted.StorageName != "plan_2222.jpg" {
		t.Fatalf("DeleteFloorPlan(fp2) = (%+v, %v)", deleted, err)
	}
	d1After, err := repo.GetByID(ctx, int(d1ID))
	if err != nil || d1After.FloorPlanID != 0 || d1After.PinX != 0 || d1After.PinY != 0 {
		t.Fatalf("expected pin cleared after deleting floor plan, got %+v (err %v)", d1After, err)
	}
	if _, err := repo.DeleteFloorPlan(ctx, fp2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second DeleteFloorPlan err = %v, want ErrNotFound", err)
	}
}

func TestRepositoryLocationFilterAndListLocations(t *testing.T) {
	repo, err := Open(filepath.Join(t.TempDir(), "locations.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer repo.Close()

	ctx := context.Background()

	// Empty DB returns non-nil empty slice.
	emptyLocs, err := repo.ListLocations(ctx)
	if err != nil {
		t.Fatalf("ListLocations empty: %v", err)
	}
	if emptyLocs == nil || len(emptyLocs) != 0 {
		t.Fatalf("ListLocations empty = %#v, want non-nil empty slice", emptyLocs)
	}

	// Seed defects across locations with case/whitespace variations.
	id1, err := repo.Create(ctx, model.Defect{
		Title:    "Slab crack",
		Location: "Level 01",
		Category: "Structural",
		Priority: "High",
	})
	if err != nil {
		t.Fatalf("seed 1: %v", err)
	}
	id2, err := repo.Create(ctx, model.Defect{
		Title:    "Loose outlet",
		Location: "  level 01  ",
		Category: "Electrical",
		Priority: "Medium",
	})
	if err != nil {
		t.Fatalf("seed 2: %v", err)
	}
	if _, err := repo.Update(ctx, int(id2), model.DefectUpdate{Status: strPtr("Resolved")}); err != nil {
		t.Fatalf("resolve 2: %v", err)
	}
	_, err = repo.Create(ctx, model.Defect{
		Title:    "Pipe leak",
		Location: "Level 02",
		Category: "Plumbing",
		Priority: "High",
	})
	if err != nil {
		t.Fatalf("seed 3: %v", err)
	}
	_, err = repo.Create(ctx, model.Defect{
		Title:    "Membrane tear",
		Location: "Roof",
		Category: "Structural",
		Priority: "Low",
	})
	if err != nil {
		t.Fatalf("seed 4: %v", err)
	}

	locs, err := repo.ListLocations(ctx)
	if err != nil {
		t.Fatalf("ListLocations: %v", err)
	}
	wantLocs := []string{"Level 01", "Level 02", "Roof"}
	if len(locs) != len(wantLocs) {
		t.Fatalf("ListLocations = %v, want %v", locs, wantLocs)
	}
	for i := range wantLocs {
		if locs[i] != wantLocs[i] {
			t.Fatalf("ListLocations[%d] = %q, want %q (full: %v)", i, locs[i], wantLocs[i], locs)
		}
	}

	// Case-insensitive + trimmed location matching.
	l1, err := repo.ListFiltered(ctx, model.DefectFilter{Location: "Level 01"})
	if err != nil || len(l1) != 2 {
		t.Fatalf("Location='Level 01' got (%d, %v), want 2", len(l1), err)
	}
	l1Trimmed, err := repo.ListFiltered(ctx, model.DefectFilter{Location: "  LEVEL 01  "})
	if err != nil || len(l1Trimmed) != 2 {
		t.Fatalf("Location='  LEVEL 01  ' got (%d, %v), want 2", len(l1Trimmed), err)
	}

	// Combined with status, priority, category, and query.
	combined, err := repo.ListFiltered(ctx, model.DefectFilter{
		Location: "level 01",
		Status:   "Open",
		Priority: "High",
		Category: "Structural",
		Query:    "crack",
	})
	if err != nil || len(combined) != 1 || combined[0].ID != int(id1) {
		t.Fatalf("combined filter got (%+v, %v), want only id %d", combined, err, id1)
	}

	// Non-matching location returns empty non-nil slice.
	none, err := repo.ListFiltered(ctx, model.DefectFilter{Location: "Basement"})
	if err != nil || none == nil || len(none) != 0 {
		t.Fatalf("non-matching location got (%#v, %v), want empty non-nil slice", none, err)
	}
}
