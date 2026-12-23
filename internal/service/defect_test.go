package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"siteinspect/internal/model"
	"siteinspect/internal/repository"
)

type stubRepo struct {
	defects         map[int]model.Defect
	photos          map[int]model.Photo
	notes           []model.Note
	floorPlans      map[int64]model.FloorPlan
	projects        map[int64]model.Project
	nextID          int
	nextPhotoID     int
	nextNoteID      int
	nextFloorPlanID int64
	nextProjectID   int64
	lastCreate      model.Defect
	lastFilter      model.DefectFilter
	lastUpdate      model.DefectUpdate
	called          bool
}

var _ repository.DefectRepository = (*stubRepo)(nil)

func newStubRepo() *stubRepo {
	return &stubRepo{
		defects:    make(map[int]model.Defect),
		photos:     make(map[int]model.Photo),
		floorPlans: make(map[int64]model.FloorPlan),
		projects: map[int64]model.Project{
			1: {ID: 1, Name: "Main Site", Code: "SITE-01"},
		},
		nextID:          1,
		nextPhotoID:     1,
		nextNoteID:      1,
		nextFloorPlanID: 1,
		nextProjectID:   2,
	}
}

func (r *stubRepo) List(_ context.Context) ([]model.Defect, error) {
	r.called = true
	out := make([]model.Defect, 0, len(r.defects))
	for _, d := range r.defects {
		out = append(out, d)
	}
	return out, nil
}

func (r *stubRepo) ListFiltered(_ context.Context, filter model.DefectFilter) ([]model.Defect, error) {
	r.called = true
	r.lastFilter = filter
	return make([]model.Defect, 0), nil
}

func (r *stubRepo) CountFiltered(_ context.Context, filter model.DefectFilter) (int, error) {
	r.called = true
	r.lastFilter = filter
	return len(r.defects), nil
}

func (r *stubRepo) ListLocations(ctx context.Context) ([]string, error) {
	return r.ListLocationsByProject(ctx, 0)
}

func (r *stubRepo) ListLocationsByProject(_ context.Context, projectID int64) ([]string, error) {
	r.called = true
	seen := make(map[string]string)
	for _, d := range r.defects {
		if projectID > 0 && d.ProjectID != projectID {
			continue
		}
		trimmed := strings.TrimSpace(d.Location)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if cur, ok := seen[key]; !ok || trimmed < cur {
			seen[key] = trimmed
		}
	}
	out := make([]string, 0, len(seen))
	for _, v := range seen {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out, nil
}

func (r *stubRepo) GetByID(_ context.Context, id int) (model.Defect, error) {
	r.called = true
	d, ok := r.defects[id]
	if !ok {
		return model.Defect{}, repository.ErrNotFound
	}
	return d, nil
}

func (r *stubRepo) Summary(ctx context.Context) (model.Summary, error) {
	return r.SummaryByProject(ctx, 0)
}

func (r *stubRepo) SummaryByProject(_ context.Context, projectID int64) (model.Summary, error) {
	r.called = true
	total := 0
	for _, d := range r.defects {
		if projectID > 0 && d.ProjectID != projectID {
			continue
		}
		total++
	}
	return model.Summary{Total: total}, nil
}

func (r *stubRepo) CountAssignedOpenByProject(_ context.Context, projectID int64, assignees []string) (int, error) {
	r.called = true
	want := make(map[string]struct{}, len(assignees))
	for _, a := range assignees {
		norm := strings.ToLower(strings.TrimSpace(a))
		if norm != "" {
			want[norm] = struct{}{}
		}
	}
	if len(want) == 0 {
		return 0, nil
	}
	count := 0
	for _, d := range r.defects {
		if projectID > 0 && d.ProjectID != projectID {
			continue
		}
		if d.Status == "Resolved" {
			continue
		}
		if _, ok := want[strings.ToLower(strings.TrimSpace(d.Assignee))]; ok {
			count++
		}
	}
	return count, nil
}

func (r *stubRepo) CategoryBreakdownByProject(_ context.Context, projectID int64) ([]model.CategoryBreakdown, error) {
	r.called = true
	byCat := make(map[string]*model.CategoryBreakdown)
	for _, d := range r.defects {
		if projectID > 0 && d.ProjectID != projectID {
			continue
		}
		item, ok := byCat[d.Category]
		if !ok {
			item = &model.CategoryBreakdown{Category: d.Category}
			byCat[d.Category] = item
		}
		item.TotalCount++
		if d.Status != "Resolved" {
			item.OpenCount++
		}
	}
	out := make([]model.CategoryBreakdown, 0, len(byCat))
	for _, item := range byCat {
		out = append(out, *item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].OpenCount != out[j].OpenCount {
			return out[i].OpenCount > out[j].OpenCount
		}
		return out[i].Category < out[j].Category
	})
	return out, nil
}

func (r *stubRepo) Create(_ context.Context, d model.Defect) (int64, error) {
	r.called = true
	r.lastCreate = d
	id := r.nextID
	r.nextID++
	d.ID = id
	d.Status = "Open"
	r.defects[id] = d
	return int64(id), nil
}

func (r *stubRepo) Update(_ context.Context, id int, u model.DefectUpdate) (model.Defect, error) {
	r.called = true
	r.lastUpdate = u
	d, ok := r.defects[id]
	if !ok {
		return model.Defect{}, repository.ErrNotFound
	}
	if u.Title != nil {
		d.Title = *u.Title
	}
	if u.Location != nil {
		d.Location = *u.Location
	}
	if u.Description != nil {
		d.Description = *u.Description
	}
	if u.Priority != nil {
		d.Priority = *u.Priority
	}
	if u.Status != nil {
		d.Status = *u.Status
	}
	if u.Category != nil {
		d.Category = *u.Category
	}
	if u.Assignee != nil {
		d.Assignee = *u.Assignee
	}
	if u.DueDate != nil {
		d.DueDate = *u.DueDate
	}
	if u.FloorPlanID != nil {
		d.FloorPlanID = *u.FloorPlanID
	}
	if u.PinX != nil {
		d.PinX = *u.PinX
	}
	if u.PinY != nil {
		d.PinY = *u.PinY
	}
	r.defects[id] = d
	return d, nil
}

func (r *stubRepo) Delete(_ context.Context, id int) error {
	r.called = true
	if _, ok := r.defects[id]; !ok {
		return repository.ErrNotFound
	}
	delete(r.defects, id)
	// Mirror SQLite ON DELETE CASCADE so tests verify service lists photos before Delete.
	for pid, p := range r.photos {
		if p.DefectID == id {
			delete(r.photos, pid)
		}
	}
	kept := r.notes[:0]
	for _, n := range r.notes {
		if n.DefectID != id {
			kept = append(kept, n)
		}
	}
	r.notes = kept
	return nil
}

func (r *stubRepo) ListPhotos(_ context.Context, defectID int) ([]model.Photo, error) {
	r.called = true
	out := make([]model.Photo, 0)
	for _, p := range r.photos {
		if p.DefectID == defectID {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (r *stubRepo) ListPhotosByDefectIDs(_ context.Context, defectIDs []int) (map[int][]model.Photo, error) {
	r.called = true
	want := make(map[int]struct{}, len(defectIDs))
	for _, id := range defectIDs {
		want[id] = struct{}{}
	}
	out := make(map[int][]model.Photo)
	for _, p := range r.photos {
		if _, ok := want[p.DefectID]; ok {
			out[p.DefectID] = append(out[p.DefectID], p)
		}
	}
	for k := range out {
		sort.Slice(out[k], func(i, j int) bool { return out[k][i].ID < out[k][j].ID })
	}
	return out, nil
}

func (r *stubRepo) GetPhoto(_ context.Context, defectID, photoID int) (model.Photo, error) {
	r.called = true
	p, ok := r.photos[photoID]
	if !ok || p.DefectID != defectID {
		return model.Photo{}, repository.ErrNotFound
	}
	return p, nil
}

func (r *stubRepo) CreatePhoto(_ context.Context, p model.Photo) (model.Photo, error) {
	r.called = true
	if _, ok := r.defects[p.DefectID]; !ok {
		return model.Photo{}, repository.ErrNotFound
	}
	p.ID = r.nextPhotoID
	r.nextPhotoID++
	if p.CreatedAt == "" {
		p.CreatedAt = "2026-12-19 20:00:00"
	}
	if p.URL == "" {
		p.URL = fmt.Sprintf("/api/defects/%d/photos/%d", p.DefectID, p.ID)
	}
	r.photos[p.ID] = p
	return p, nil
}

func (r *stubRepo) DeletePhoto(_ context.Context, defectID, photoID int) (model.Photo, error) {
	r.called = true
	p, ok := r.photos[photoID]
	if !ok || p.DefectID != defectID {
		return model.Photo{}, repository.ErrNotFound
	}
	delete(r.photos, photoID)
	return p, nil
}

func (r *stubRepo) ListNotes(_ context.Context, defectID int) ([]model.Note, error) {
	r.called = true
	out := make([]model.Note, 0)
	for _, n := range r.notes {
		if n.DefectID == defectID {
			out = append(out, n)
		}
	}
	return out, nil
}

func (r *stubRepo) ListNotesByDefectIDs(_ context.Context, defectIDs []int) (map[int][]model.Note, error) {
	r.called = true
	want := make(map[int]struct{}, len(defectIDs))
	for _, id := range defectIDs {
		want[id] = struct{}{}
	}
	out := make(map[int][]model.Note)
	for _, n := range r.notes {
		if _, ok := want[n.DefectID]; ok {
			out[n.DefectID] = append(out[n.DefectID], n)
		}
	}
	return out, nil
}

func (r *stubRepo) CreateNote(_ context.Context, n model.Note) (model.Note, error) {
	r.called = true
	if _, ok := r.defects[n.DefectID]; !ok {
		return model.Note{}, repository.ErrNotFound
	}
	n.ID = r.nextNoteID
	r.nextNoteID++
	if n.CreatedAt == "" {
		n.CreatedAt = "2026-12-19 20:00:00"
	}
	r.notes = append(r.notes, n)
	return n, nil
}

func (r *stubRepo) ListFloorPlans(ctx context.Context) ([]model.FloorPlan, error) {
	return r.ListFloorPlansByProject(ctx, 0)
}

func (r *stubRepo) ListFloorPlansByProject(_ context.Context, projectID int64) ([]model.FloorPlan, error) {
	r.called = true
	out := make([]model.FloorPlan, 0, len(r.floorPlans))
	for _, fp := range r.floorPlans {
		if projectID > 0 && fp.ProjectID != projectID {
			continue
		}
		out = append(out, fp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

func (r *stubRepo) GetFloorPlan(_ context.Context, id int64) (model.FloorPlan, error) {
	r.called = true
	fp, ok := r.floorPlans[id]
	if !ok {
		return model.FloorPlan{}, repository.ErrNotFound
	}
	return fp, nil
}

func (r *stubRepo) CreateFloorPlan(_ context.Context, fp model.FloorPlan) (model.FloorPlan, error) {
	r.called = true
	fp.ID = r.nextFloorPlanID
	r.nextFloorPlanID++
	if fp.CreatedAt == "" {
		fp.CreatedAt = "2026-12-22 12:00:00"
	}
	fp.ImageURL = fmt.Sprintf("/api/floor-plans/%d/image", fp.ID)
	r.floorPlans[fp.ID] = fp
	return fp, nil
}

func (r *stubRepo) DeleteFloorPlan(_ context.Context, id int64) (model.FloorPlan, error) {
	r.called = true
	fp, ok := r.floorPlans[id]
	if !ok {
		return model.FloorPlan{}, repository.ErrNotFound
	}
	delete(r.floorPlans, id)
	for did, d := range r.defects {
		if d.FloorPlanID == id {
			d.FloorPlanID = 0
			d.PinX = 0
			d.PinY = 0
			r.defects[did] = d
		}
	}
	return fp, nil
}

func (r *stubRepo) SetDefectPin(_ context.Context, defectID int, floorPlanID int64, pinX, pinY float64) (model.Defect, error) {
	r.called = true
	d, ok := r.defects[defectID]
	if !ok {
		return model.Defect{}, repository.ErrNotFound
	}
	d.FloorPlanID = floorPlanID
	d.PinX = pinX
	d.PinY = pinY
	r.defects[defectID] = d
	return d, nil
}

func (r *stubRepo) ListProjects(_ context.Context) ([]model.Project, error) {
	out := make([]model.Project, 0, len(r.projects))
	for _, p := range r.projects {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (r *stubRepo) GetProject(_ context.Context, id int64) (model.Project, error) {
	p, ok := r.projects[id]
	if !ok {
		return model.Project{}, repository.ErrNotFound
	}
	return p, nil
}

func (r *stubRepo) CreateProject(_ context.Context, p model.Project) (model.Project, error) {
	p.ID = r.nextProjectID
	r.nextProjectID++
	r.projects[p.ID] = p
	return p, nil
}

func (r *stubRepo) UpdateProject(_ context.Context, id int64, u model.ProjectUpdate) (model.Project, error) {
	p, ok := r.projects[id]
	if !ok {
		return model.Project{}, repository.ErrNotFound
	}
	if u.Name != nil {
		p.Name = *u.Name
	}
	if u.Code != nil {
		p.Code = *u.Code
	}
	if u.Location != nil {
		p.Location = *u.Location
	}
	if u.Archived != nil {
		p.Archived = *u.Archived
	}
	r.projects[id] = p
	return p, nil
}

func (r *stubRepo) CountActiveProjects(_ context.Context) (int, error) {
	count := 0
	for _, p := range r.projects {
		if !p.Archived {
			count++
		}
	}
	return count, nil
}

func strPtr(s string) *string { return &s }

func TestCreateValidationAndNormalization(t *testing.T) {
	ctx := context.Background()

	t.Run("valid trimming, unicode runes, and description normalization", func(t *testing.T) {
		repo := newStubRepo()
		svc := New(repo)

		title160 := strings.Repeat("é", 160)
		loc160 := strings.Repeat("日", 160)
		desc1000 := strings.Repeat("a", 996) + "\r\n\tok"

		id, err := svc.Create(ctx, model.Defect{
			Title:       "  " + title160 + "  ",
			Location:    " " + loc160 + " ",
			Description: "  " + desc1000 + "  ",
			Priority:    "High",
		})
		if err != nil {
			t.Fatalf("Create valid defect failed: %v", err)
		}
		if id != 1 {
			t.Fatalf("id = %d, want 1", id)
		}
		if repo.lastCreate.Title != title160 {
			t.Fatalf("title not trimmed properly")
		}
		if repo.lastCreate.Location != loc160 {
			t.Fatalf("location not trimmed properly")
		}
		wantDesc := strings.Repeat("a", 996) + "\n\tok"
		if repo.lastCreate.Description != wantDesc {
			t.Fatalf("description = %q, want %q", repo.lastCreate.Description, wantDesc)
		}
	})

	invalidCases := []struct {
		name   string
		defect model.Defect
	}{
		{"empty title", model.Defect{Title: "", Location: "L1", Priority: "Low"}},
		{"whitespace title", model.Defect{Title: "   ", Location: "L1", Priority: "Low"}},
		{"title 161 runes", model.Defect{Title: strings.Repeat("é", 161), Location: "L1", Priority: "Low"}},
		{"title newline", model.Defect{Title: "line1\nline2", Location: "L1", Priority: "Low"}},
		{"title tab", model.Defect{Title: "col1\tcol2", Location: "L1", Priority: "Low"}},
		{"title nul", model.Defect{Title: "bad\x00title", Location: "L1", Priority: "Low"}},
		{"title DEL", model.Defect{Title: "bad\x7ftitle", Location: "L1", Priority: "Low"}},
		{"title C1 control", model.Defect{Title: "bad\u0085title", Location: "L1", Priority: "Low"}},
		{"title invalid utf8", model.Defect{Title: string([]byte{0xff, 0xfe}), Location: "L1", Priority: "Low"}},
		{"empty location", model.Defect{Title: "Crack", Location: "  ", Priority: "Low"}},
		{"location 161 runes", model.Defect{Title: "Crack", Location: strings.Repeat("日", 161), Priority: "Low"}},
		{"location control", model.Defect{Title: "Crack", Location: "Floor\x1b1", Priority: "Low"}},
		{"description 1001 runes", model.Defect{Title: "Crack", Location: "L1", Description: strings.Repeat("é", 1001), Priority: "Low"}},
		{"description bare CR", model.Defect{Title: "Crack", Location: "L1", Description: "line1\rline2", Priority: "Low"}},
		{"description NUL", model.Defect{Title: "Crack", Location: "L1", Description: "abc\x00def", Priority: "Low"}},
		{"description ESC", model.Defect{Title: "Crack", Location: "L1", Description: "abc\x1bdef", Priority: "Low"}},
		{"description DEL", model.Defect{Title: "Crack", Location: "L1", Description: "abc\x7fdef", Priority: "Low"}},
		{"description C1 control", model.Defect{Title: "Crack", Location: "L1", Description: "abc\u0085def", Priority: "Low"}},
		{"description invalid utf8", model.Defect{Title: "Crack", Location: "L1", Description: string([]byte{0xff}), Priority: "Low"}},
		{"invalid priority empty", model.Defect{Title: "Crack", Location: "L1", Priority: ""}},
		{"invalid priority case", model.Defect{Title: "Crack", Location: "L1", Priority: "high"}},
		{"invalid priority unknown", model.Defect{Title: "Crack", Location: "L1", Priority: "Critical"}},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newStubRepo()
			svc := New(repo)
			if _, err := svc.Create(ctx, tc.defect); !errors.Is(err, ErrValidation) {
				t.Fatalf("Create(%s) err = %v, want ErrValidation", tc.name, err)
			}
			if repo.called {
				t.Fatalf("repo should not be called on validation failure")
			}
		})
	}
}

func TestUpdateValidationAndErrors(t *testing.T) {
	ctx := context.Background()
	repo := newStubRepo()
	svc := New(repo)

	id, err := svc.Create(ctx, model.Defect{Title: "Initial", Location: "Floor 1", Priority: "Medium"})
	if err != nil {
		t.Fatalf("seed Create: %v", err)
	}

	for _, badID := range []int{0, -1, -100} {
		repo.called = false
		if _, err := svc.Update(ctx, badID, model.DefectUpdate{Status: strPtr("Resolved")}); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Update(%d) err = %v, want ErrNotFound", badID, err)
		}
		if repo.called {
			t.Fatalf("Update(%d) should not hit repo", badID)
		}
	}

	if _, err := svc.Update(ctx, int(id), model.DefectUpdate{}); !errors.Is(err, ErrEmptyUpdate) {
		t.Fatalf("empty Update err = %v, want ErrEmptyUpdate", err)
	}

	if _, err := svc.Update(ctx, 999, model.DefectUpdate{Status: strPtr("Resolved")}); !errors.Is(err, ErrNotFound) || !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Update(999) err = %v, want ErrNotFound wrapping repository.ErrNotFound", err)
	}

	invalidUpdates := []struct {
		name   string
		update model.DefectUpdate
	}{
		{"blank title", model.DefectUpdate{Title: strPtr("   ")}},
		{"long title", model.DefectUpdate{Title: strPtr(strings.Repeat("x", 161))}},
		{"control title", model.DefectUpdate{Title: strPtr("a\nb")}},
		{"blank location", model.DefectUpdate{Location: strPtr("")}},
		{"bare CR description", model.DefectUpdate{Description: strPtr("a\rb")}},
		{"long description", model.DefectUpdate{Description: strPtr(strings.Repeat("d", 1001))}},
		{"invalid priority", model.DefectUpdate{Priority: strPtr("Urgent")}},
		{"invalid status", model.DefectUpdate{Status: strPtr("Closed")}},
		{"invalid status case", model.DefectUpdate{Status: strPtr("open")}},
	}
	for _, tc := range invalidUpdates {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Update(ctx, int(id), tc.update); !errors.Is(err, ErrValidation) {
				t.Fatalf("Update(%s) err = %v, want ErrValidation", tc.name, err)
			}
		})
	}

	updated, err := svc.Update(ctx, int(id), model.DefectUpdate{
		Title:       strPtr("  Updated title  "),
		Description: strPtr("  Line 1\r\nLine 2\tinfo  "),
		Status:      strPtr("In progress"),
		Priority:    strPtr("High"),
	})
	if err != nil {
		t.Fatalf("valid Update failed: %v", err)
	}
	if updated.Title != "Updated title" || updated.Description != "Line 1\nLine 2\tinfo" ||
		updated.Status != "In progress" || updated.Priority != "High" {
		t.Fatalf("unexpected updated defect: %+v", updated)
	}

	// Clearing description to empty string is allowed.
	cleared, err := svc.Update(ctx, int(id), model.DefectUpdate{Description: strPtr("   ")})
	if err != nil {
		t.Fatalf("clear description failed: %v", err)
	}
	if cleared.Description != "" {
		t.Fatalf("expected empty description, got %q", cleared.Description)
	}
}

func TestListFilteredValidation(t *testing.T) {
	ctx := context.Background()

	validCases := []struct {
		name      string
		filter    model.DefectFilter
		wantQuery string
	}{
		{"empty filter", model.DefectFilter{}, ""},
		{"whitespace-only q trims to empty", model.DefectFilter{Query: "   "}, ""},
		{"trimmed q and valid enums", model.DefectFilter{Status: "In progress", Priority: "High", Query: "  crack  "}, "crack"},
		{"160 multi-byte runes q", model.DefectFilter{Query: strings.Repeat("é", 160)}, strings.Repeat("é", 160)},
	}
	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newStubRepo()
			svc := New(repo)
			if _, err := svc.ListFiltered(ctx, tc.filter); err != nil {
				t.Fatalf("ListFiltered(%+v) unexpected error: %v", tc.filter, err)
			}
			if repo.lastFilter.Query != tc.wantQuery {
				t.Fatalf("repo query = %q, want %q", repo.lastFilter.Query, tc.wantQuery)
			}
		})
	}

	invalidCases := []struct {
		name   string
		filter model.DefectFilter
	}{
		{"bad status", model.DefectFilter{Status: "Closed"}},
		{"bad status case", model.DefectFilter{Status: "open"}},
		{"bad priority", model.DefectFilter{Priority: "Urgent"}},
		{"q over 160 runes", model.DefectFilter{Query: strings.Repeat("é", 161)}},
		{"q with newline", model.DefectFilter{Query: "a\nb"}},
		{"q with nul", model.DefectFilter{Query: "a\x00b"}},
		{"q with DEL", model.DefectFilter{Query: "a\x7fb"}},
		{"q invalid utf8", model.DefectFilter{Query: string([]byte{0xff, 0xfe})}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newStubRepo()
			svc := New(repo)
			if _, err := svc.ListFiltered(ctx, tc.filter); !errors.Is(err, ErrInvalidFilter) {
				t.Fatalf("ListFiltered(%s) err = %v, want ErrInvalidFilter", tc.name, err)
			}
			if repo.called {
				t.Fatalf("repo should not be called on invalid filter")
			}
		})
	}
}

func TestGetByIDAndDeleteNotFound(t *testing.T) {
	ctx := context.Background()
	repo := newStubRepo()
	svc := New(repo)

	for _, badID := range []int{0, -1} {
		repo.called = false
		if _, err := svc.GetByID(ctx, badID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetByID(%d) err = %v, want ErrNotFound", badID, err)
		}
		if repo.called {
			t.Fatalf("GetByID(%d) should not hit repo", badID)
		}
		if err := svc.Delete(ctx, badID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Delete(%d) err = %v, want ErrNotFound", badID, err)
		}
		if repo.called {
			t.Fatalf("Delete(%d) should not hit repo", badID)
		}
	}

	if _, err := svc.GetByID(ctx, 42); !errors.Is(err, ErrNotFound) || !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("GetByID(42) err = %v, want ErrNotFound wrapping repository.ErrNotFound", err)
	}
	if err := svc.Delete(ctx, 42); !errors.Is(err, ErrNotFound) || !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("Delete(42) err = %v, want ErrNotFound wrapping repository.ErrNotFound", err)
	}
}

func TestCreateAndUpdateV2FieldsValidation(t *testing.T) {
	ctx := context.Background()

	t.Run("create defaults category to General and validates V2 fields", func(t *testing.T) {
		repo := newStubRepo()
		svc := New(repo)

		if _, err := svc.Create(ctx, model.Defect{
			Title:    "Missing cover",
			Location: "Floor 2",
			Priority: "Medium",
		}); err != nil {
			t.Fatalf("Create default category: %v", err)
		}
		if repo.lastCreate.Category != "General" {
			t.Fatalf("default Category = %q, want General", repo.lastCreate.Category)
		}

		assignee100 := strings.Repeat("é", 100)
		for _, cat := range []string{"General", "Structural", "Electrical", "Plumbing", "HVAC", "Finishing", "Safety"} {
			if _, err := svc.Create(ctx, model.Defect{
				Title:    "Check item",
				Location: "Zone A",
				Priority: "Low",
				Category: cat,
				Assignee: "  " + assignee100 + "  ",
				DueDate:  "2024-02-29",
			}); err != nil {
				t.Fatalf("Create category %q failed: %v", cat, err)
			}
			if repo.lastCreate.Category != cat || repo.lastCreate.Assignee != assignee100 || repo.lastCreate.DueDate != "2024-02-29" {
				t.Fatalf("unexpected lastCreate: %+v", repo.lastCreate)
			}
		}
	})

	invalidCreates := []struct {
		name   string
		defect model.Defect
	}{
		{"invalid category", model.Defect{Title: "A", Location: "B", Priority: "Low", Category: "Roofing"}},
		{"invalid category case", model.Defect{Title: "A", Location: "B", Priority: "Low", Category: "electrical"}},
		{"assignee 101 runes", model.Defect{Title: "A", Location: "B", Priority: "Low", Assignee: strings.Repeat("é", 101)}},
		{"assignee control char", model.Defect{Title: "A", Location: "B", Priority: "Low", Assignee: "Jane\nDoe"}},
		{"assignee invalid utf8", model.Defect{Title: "A", Location: "B", Priority: "Low", Assignee: string([]byte{0xff})}},
		{"due_date bad format", model.Defect{Title: "A", Location: "B", Priority: "Low", DueDate: "2026-1-5"}},
		{"due_date invalid calendar", model.Defect{Title: "A", Location: "B", Priority: "Low", DueDate: "2026-02-29"}},
		{"due_date with time", model.Defect{Title: "A", Location: "B", Priority: "Low", DueDate: "2026-12-19T00:00:00Z"}},
	}
	for _, tc := range invalidCreates {
		t.Run("create_"+tc.name, func(t *testing.T) {
			repo := newStubRepo()
			svc := New(repo)
			if _, err := svc.Create(ctx, tc.defect); !errors.Is(err, ErrValidation) {
				t.Fatalf("Create(%s) err = %v, want ErrValidation", tc.name, err)
			}
			if repo.called {
				t.Fatalf("repo should not be called on validation failure")
			}
		})
	}

	t.Run("update V2 validation and clearing", func(t *testing.T) {
		repo := newStubRepo()
		svc := New(repo)
		id, err := svc.Create(ctx, model.Defect{
			Title:    "Conduit",
			Location: "Hall",
			Priority: "High",
			Category: "Electrical",
			Assignee: "Alex",
			DueDate:  "2026-12-31",
		})
		if err != nil {
			t.Fatalf("seed Create: %v", err)
		}

		// Empty category on PATCH must be rejected (default General is create-only).
		for _, bad := range []model.DefectUpdate{
			{Category: strPtr("")},
			{Category: strPtr("Unknown")},
			{Assignee: strPtr(strings.Repeat("x", 101))},
			{Assignee: strPtr("Bad\tName")},
			{DueDate: strPtr("2026-02-29")},
			{DueDate: strPtr("not-a-date")},
		} {
			if _, err := svc.Update(ctx, int(id), bad); !errors.Is(err, ErrValidation) {
				t.Fatalf("Update(%+v) err = %v, want ErrValidation", bad, err)
			}
		}

		// Clearing assignee and due_date with empty strings is allowed.
		cleared, err := svc.Update(ctx, int(id), model.DefectUpdate{
			Category: strPtr("Safety"),
			Assignee: strPtr("   "),
			DueDate:  strPtr(""),
		})
		if err != nil {
			t.Fatalf("Update clear V2 fields: %v", err)
		}
		if cleared.Category != "Safety" || cleared.Assignee != "" || cleared.DueDate != "" {
			t.Fatalf("unexpected cleared defect: %+v", cleared)
		}
	})
}

func TestListFilteredV2CategoryAndOverdue(t *testing.T) {
	ctx := context.Background()
	repo := newStubRepo()
	svc := New(repo)

	if _, err := svc.ListFiltered(ctx, model.DefectFilter{Category: "Plumbing", Overdue: true}); err != nil {
		t.Fatalf("valid V2 filter failed: %v", err)
	}
	if repo.lastFilter.Category != "Plumbing" || !repo.lastFilter.Overdue {
		t.Fatalf("unexpected forwarded filter: %+v", repo.lastFilter)
	}

	repo.called = false
	if _, err := svc.ListFiltered(ctx, model.DefectFilter{Category: "NotACategory"}); !errors.Is(err, ErrInvalidFilter) {
		t.Fatalf("invalid category err = %v, want ErrInvalidFilter", err)
	}
	if repo.called {
		t.Fatalf("repo should not be called on invalid category filter")
	}
}

func TestListFilteredLocationAndListLocations(t *testing.T) {
	ctx := context.Background()
	repo := newStubRepo()
	svc := New(repo)

	if _, err := svc.ListFiltered(ctx, model.DefectFilter{Location: "  Level 01  "}); err != nil {
		t.Fatalf("valid location filter failed: %v", err)
	}
	if repo.lastFilter.Location != "Level 01" {
		t.Fatalf("forwarded Location = %q, want %q", repo.lastFilter.Location, "Level 01")
	}

	if _, err := svc.ListFiltered(ctx, model.DefectFilter{Location: "   "}); err != nil {
		t.Fatalf("whitespace location filter failed: %v", err)
	}
	if repo.lastFilter.Location != "" {
		t.Fatalf("whitespace Location = %q, want empty", repo.lastFilter.Location)
	}

	for _, bad := range []model.DefectFilter{
		{Location: strings.Repeat("a", 161)},
		{Location: "Level\n01"},
		{Location: "Level\x0001"},
		{Location: string([]byte{0xff, 0xfe})},
	} {
		repo.called = false
		if _, err := svc.ListFiltered(ctx, bad); !errors.Is(err, ErrInvalidFilter) {
			t.Fatalf("ListFiltered(%+v) err = %v, want ErrInvalidFilter", bad, err)
		}
		if repo.called {
			t.Fatalf("repo should not be called on invalid location filter")
		}
	}

	if _, err := svc.Create(ctx, model.Defect{Title: "A", Location: "Roof", Priority: "Low"}); err != nil {
		t.Fatalf("Create 1: %v", err)
	}
	if _, err := svc.Create(ctx, model.Defect{Title: "B", Location: "Level 01", Priority: "High"}); err != nil {
		t.Fatalf("Create 2: %v", err)
	}
	locs, err := svc.ListLocations(ctx)
	if err != nil {
		t.Fatalf("ListLocations: %v", err)
	}
	if len(locs) != 2 || locs[0] != "Level 01" || locs[1] != "Roof" {
		t.Fatalf("ListLocations = %v, want [Level 01 Roof]", locs)
	}
}

func TestServicePhotosLifecycleAndValidation(t *testing.T) {
	ctx := context.Background()
	uploadsDir := filepath.Join(t.TempDir(), "uploads")
	repo := newStubRepo()
	svc := NewWithUploads(repo, uploadsDir)

	id1, err := svc.Create(ctx, model.Defect{Title: "Crack", Location: "L1", Priority: "High"})
	if err != nil {
		t.Fatalf("Create 1: %v", err)
	}
	id2, err := svc.Create(ctx, model.Defect{Title: "Leak", Location: "L2", Priority: "Low"})
	if err != nil {
		t.Fatalf("Create 2: %v", err)
	}

	jpegBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0x01}
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n', 0x00, 0x00, 0x00, 0x0D}
	webpBytes := []byte{'R', 'I', 'F', 'F', 0x24, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P', '8', ' '}

	// Valid JPEG, PNG, WebP uploads with path-traversal filename sanitized.
	p1, err := svc.AddPhoto(ctx, int(id1), "../../evil/crack.jpg", jpegBytes)
	if err != nil {
		t.Fatalf("AddPhoto jpeg: %v", err)
	}
	if p1.ContentType != "image/jpeg" || p1.SizeBytes != int64(len(jpegBytes)) || strings.Contains(p1.Filename, "/") || strings.Contains(p1.Filename, "..") {
		t.Fatalf("unexpected jpeg photo: %+v", p1)
	}
	if !strings.HasSuffix(p1.StorageName, ".jpg") || len(p1.StorageName) != 36 {
		t.Fatalf("expected 32-hex + .jpg storage name, got %q", p1.StorageName)
	}

	p2, err := svc.AddPhoto(ctx, int(id1), "slab.png", pngBytes)
	if err != nil {
		t.Fatalf("AddPhoto png: %v", err)
	}
	if p2.ContentType != "image/png" || !strings.HasSuffix(p2.StorageName, ".png") {
		t.Fatalf("unexpected png photo: %+v", p2)
	}

	p3, err := svc.AddPhoto(ctx, int(id2), "pipe.webp", webpBytes)
	if err != nil {
		t.Fatalf("AddPhoto webp: %v", err)
	}
	if p3.ContentType != "image/webp" || !strings.HasSuffix(p3.StorageName, ".webp") {
		t.Fatalf("unexpected webp photo: %+v", p3)
	}

	// GetPhoto returns metadata + readable file path inside uploadsDir.
	gotPhoto, gotPath, err := svc.GetPhoto(ctx, int(id1), p1.ID)
	if err != nil {
		t.Fatalf("GetPhoto: %v", err)
	}
	if gotPhoto.ID != p1.ID {
		t.Fatalf("GetPhoto ID = %d, want %d", gotPhoto.ID, p1.ID)
	}
	onDisk, err := os.ReadFile(gotPath)
	if err != nil || !bytes.Equal(onDisk, jpegBytes) {
		t.Fatalf("stored photo mismatch: err=%v len=%d", err, len(onDisk))
	}

	// Reject invalid/disallowed files.
	if _, err := svc.AddPhoto(ctx, int(id1), "empty.jpg", nil); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty file err = %v, want ErrValidation", err)
	}
	for _, bad := range [][]byte{
		[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		[]byte(`<!doctype html><html><body>hi</body></html>`),
		[]byte(`plain text file`),
		[]byte{'R', 'I', 'F', 'F', 0x00, 0x00, 0x00, 0x00, 'W', 'A', 'V', 'E'},
	} {
		if _, err := svc.AddPhoto(ctx, int(id1), "bad.jpg", bad); !errors.Is(err, ErrValidation) {
			t.Fatalf("bad MIME %q err = %v, want ErrValidation", string(bad), err)
		}
	}

	// > 20 MiB returns ErrFileTooLarge.
	oversized := make([]byte, 20*1024*1024+1)
	copy(oversized, jpegBytes)
	if _, err := svc.AddPhoto(ctx, int(id1), "huge.jpg", oversized); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("oversized photo err = %v, want ErrFileTooLarge", err)
	}

	// Non-existent or invalid defect ID returns ErrNotFound.
	if _, err := svc.AddPhoto(ctx, 0, "a.jpg", jpegBytes); !errors.Is(err, ErrNotFound) {
		t.Fatalf("AddPhoto(0) err = %v, want ErrNotFound", err)
	}
	if _, err := svc.AddPhoto(ctx, 999, "a.jpg", jpegBytes); !errors.Is(err, ErrNotFound) {
		t.Fatalf("AddPhoto(999) err = %v, want ErrNotFound", err)
	}
	if _, err := svc.ListPhotos(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ListPhotos(999) err = %v, want ErrNotFound", err)
	}

	// DeletePhoto removes the file from disk.
	if err := svc.DeletePhoto(ctx, int(id1), p1.ID); err != nil {
		t.Fatalf("DeletePhoto: %v", err)
	}
	if _, err := os.Stat(gotPath); !os.IsNotExist(err) {
		t.Fatalf("expected deleted photo file to be removed, stat err = %v", err)
	}

	// Deleting defect 1 removes its remaining photo file (p2) while keeping defect 2's file (p3).
	_, p2Path, err := svc.GetPhoto(ctx, int(id1), p2.ID)
	if err != nil {
		t.Fatalf("GetPhoto p2: %v", err)
	}
	_, p3Path, err := svc.GetPhoto(ctx, int(id2), p3.ID)
	if err != nil {
		t.Fatalf("GetPhoto p3: %v", err)
	}
	if err := svc.Delete(ctx, int(id1)); err != nil {
		t.Fatalf("Delete defect 1: %v", err)
	}
	if _, err := os.Stat(p2Path); !os.IsNotExist(err) {
		t.Fatalf("expected defect 1 photo file removed on defect delete, stat err = %v", err)
	}
	if _, err := os.Stat(p3Path); err != nil {
		t.Fatalf("expected defect 2 photo file preserved, stat err = %v", err)
	}
}

func TestServiceNotesAndAutoStatusChangeAudit(t *testing.T) {
	ctx := context.Background()
	repo := newStubRepo()
	svc := New(repo)

	id, err := svc.Create(ctx, model.Defect{Title: "Door jamb", Location: "Lobby", Priority: "Medium"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Default author is "Inspector" and body normalizes \r\n -> \n.
	n1, err := svc.AddNote(ctx, int(id), "   ", "  Line 1\r\nLine 2  ")
	if err != nil {
		t.Fatalf("AddNote default author: %v", err)
	}
	if n1.Author != "Inspector" || n1.Kind != "comment" || n1.Body != "Line 1\nLine 2" {
		t.Fatalf("unexpected note 1: %+v", n1)
	}

	// Custom author.
	n2, err := svc.AddNote(ctx, int(id), "  Elena Vance  ", "Checked hinge alignment")
	if err != nil {
		t.Fatalf("AddNote custom author: %v", err)
	}
	if n2.Author != "Elena Vance" {
		t.Fatalf("Author = %q, want Elena Vance", n2.Author)
	}

	// Validation errors.
	for _, tc := range []struct {
		author, body string
	}{
		{"Elena", ""},
		{"Elena", "   "},
		{"Elena", strings.Repeat("a", 1001)},
		{"Elena", "bad\rcr"},
		{strings.Repeat("x", 81), "valid body"},
		{"Bad\nAuthor", "valid body"},
	} {
		if _, err := svc.AddNote(ctx, int(id), tc.author, tc.body); !errors.Is(err, ErrValidation) {
			t.Fatalf("AddNote(%q, %q) err = %v, want ErrValidation", tc.author, tc.body, err)
		}
	}
	if _, err := svc.AddNote(ctx, 999, "Elena", "Missing defect"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("AddNote(999) err = %v, want ErrNotFound", err)
	}
	if _, err := svc.ListNotes(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ListNotes(999) err = %v, want ErrNotFound", err)
	}

	// Non-status update does NOT create a status_change note.
	if _, err := svc.Update(ctx, int(id), model.DefectUpdate{Assignee: strPtr("Samira")}); err != nil {
		t.Fatalf("Update assignee: %v", err)
	}
	// Same-status update ("Open" -> "Open") does NOT create a status_change note.
	if _, err := svc.Update(ctx, int(id), model.DefectUpdate{Status: strPtr("Open")}); err != nil {
		t.Fatalf("Update same status: %v", err)
	}
	notes, err := svc.ListNotes(ctx, int(id))
	if err != nil || len(notes) != 2 {
		t.Fatalf("expected 2 notes before actual status change, got %d (err %v)", len(notes), err)
	}

	// Actual status change ("Open" -> "In progress") creates one status_change note.
	if _, err := svc.Update(ctx, int(id), model.DefectUpdate{Status: strPtr("In progress")}); err != nil {
		t.Fatalf("Update status change: %v", err)
	}
	notes, err = svc.ListNotes(ctx, int(id))
	if err != nil || len(notes) != 3 {
		t.Fatalf("expected 3 notes after status change, got %d (err %v)", len(notes), err)
	}
	last := notes[2]
	if last.Kind != "status_change" || !strings.Contains(last.Body, "Open") || !strings.Contains(last.Body, "In progress") {
		t.Fatalf("unexpected status_change note: %+v", last)
	}
}

func makeMinimalPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 240, G: 244, B: 248, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func makeMinimalPDF() []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 5)
	offsets[1] = buf.Len()
	buf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	offsets[2] = buf.Len()
	buf.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n")
	offsets[3] = buf.Len()
	buf.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 150] /Contents 4 0 R >>\nendobj\n")
	stream := "0.2 0.3 0.5 RG 2 w 10 10 180 130 re S\n"
	offsets[4] = buf.Len()
	fmt.Fprintf(&buf, "4 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", len(stream), stream)
	xrefPos := buf.Len()
	buf.WriteString("xref\n0 5\n0000000000 65535 f \n")
	for i := 1; i <= 4; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 5 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefPos)
	return buf.Bytes()
}

func TestServiceFloorPlansUploadPDFImageAndPinning(t *testing.T) {
	ctx := context.Background()
	uploadsDir := filepath.Join(t.TempDir(), "uploads")
	repo := newStubRepo()
	svc := NewWithUploads(repo, uploadsDir)

	// Upload PNG floor plan.
	pngBytes := makeMinimalPNG(t, 120, 80)
	fpImg, err := svc.CreateFloorPlan(ctx, "  Ground Floor  ", "  Level 00  ", "../../plan.png", pngBytes)
	if err != nil {
		t.Fatalf("CreateFloorPlan PNG: %v", err)
	}
	if fpImg.Name != "Ground Floor" || fpImg.Level != "Level 00" || fpImg.SourceType != "image" ||
		fpImg.ContentType != "image/png" || fpImg.Width != 120 || fpImg.Height != 80 ||
		!strings.HasPrefix(fpImg.StorageName, "plan_") || strings.Contains(fpImg.OriginalName, "/") {
		t.Fatalf("unexpected image floor plan: %+v", fpImg)
	}

	// Upload real minimal PDF floor plan -> converted to PNG via pdftoppm.
	pdfBytes := makeMinimalPDF()
	fpPDF, err := svc.CreateFloorPlan(ctx, "Level 2 Blueprint", "Level 02", "level2.pdf", pdfBytes)
	if err != nil {
		t.Fatalf("CreateFloorPlan PDF: %v", err)
	}
	if fpPDF.SourceType != "pdf" || fpPDF.ContentType != "image/png" || fpPDF.Width <= 0 || fpPDF.Height <= 0 ||
		!strings.HasPrefix(fpPDF.StorageName, "plan_") || !strings.HasSuffix(fpPDF.StorageName, ".png") {
		t.Fatalf("unexpected pdf floor plan: %+v", fpPDF)
	}
	_, pdfImgPath, err := svc.GetFloorPlanImage(ctx, fpPDF.ID)
	if err != nil {
		t.Fatalf("GetFloorPlanImage PDF: %v", err)
	}
	renderedBytes, err := os.ReadFile(pdfImgPath)
	if err != nil || len(renderedBytes) < 8 || !bytes.Equal(renderedBytes[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}) {
		t.Fatalf("rendered PDF file is not valid PNG: err=%v len=%d", err, len(renderedBytes))
	}

	// Validation errors.
	if _, err := svc.CreateFloorPlan(ctx, "   ", "", "a.png", pngBytes); !errors.Is(err, ErrValidation) {
		t.Fatalf("blank name err = %v, want ErrValidation", err)
	}
	if _, err := svc.CreateFloorPlan(ctx, strings.Repeat("a", 121), "", "a.png", pngBytes); !errors.Is(err, ErrValidation) {
		t.Fatalf("long name err = %v, want ErrValidation", err)
	}
	if _, err := svc.CreateFloorPlan(ctx, "Plan", strings.Repeat("b", 81), "a.png", pngBytes); !errors.Is(err, ErrValidation) {
		t.Fatalf("long level err = %v, want ErrValidation", err)
	}
	if _, err := svc.CreateFloorPlan(ctx, "Plan", "", "bad.txt", []byte("plain text")); !errors.Is(err, ErrValidation) {
		t.Fatalf("invalid file type err = %v, want ErrValidation", err)
	}
	oversized := make([]byte, MaxFloorPlanBytes+1)
	copy(oversized, pngBytes)
	if _, err := svc.CreateFloorPlan(ctx, "Huge", "", "huge.png", oversized); !errors.Is(err, ErrFloorPlanTooLarge) {
		t.Fatalf("oversized floor plan err = %v, want ErrFloorPlanTooLarge", err)
	}

	// Create defect with pin on fpImg.
	dID, err := svc.Create(ctx, model.Defect{
		Title:       "Crack near door",
		Location:    "Grid A1",
		Priority:    "High",
		FloorPlanID: fpImg.ID,
		PinX:        0.3,
		PinY:        0.7,
	})
	if err != nil {
		t.Fatalf("Create pinned defect: %v", err)
	}
	if _, err := svc.Create(ctx, model.Defect{
		Title:       "Bad pin",
		Location:    "Grid A1",
		Priority:    "Low",
		FloorPlanID: fpImg.ID,
		PinX:        1.5,
		PinY:        0.5,
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("out-of-range pin create err = %v, want ErrValidation", err)
	}
	if _, err := svc.Create(ctx, model.Defect{
		Title:       "Missing plan",
		Location:    "Grid A1",
		Priority:    "Low",
		FloorPlanID: 9999,
		PinX:        0.5,
		PinY:        0.5,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing floor plan create err = %v, want ErrNotFound", err)
	}

	// Move pin via SetDefectPin and validate bounds.
	moved, err := svc.SetDefectPin(ctx, int(dID), fpPDF.ID, 0.45, 0.55)
	if err != nil || moved.FloorPlanID != fpPDF.ID || moved.PinX != 0.45 || moved.PinY != 0.55 {
		t.Fatalf("SetDefectPin move = (%+v, %v)", moved, err)
	}
	if _, err := svc.SetDefectPin(ctx, int(dID), fpPDF.ID, -0.1, 0.5); !errors.Is(err, ErrValidation) {
		t.Fatalf("negative pin_x err = %v, want ErrValidation", err)
	}
	if _, err := svc.SetDefectPin(ctx, int(dID), 9999, 0.5, 0.5); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing plan SetDefectPin err = %v, want ErrNotFound", err)
	}

	// Delete fpPDF -> removes file on disk and clears defect pin.
	if err := svc.DeleteFloorPlan(ctx, fpPDF.ID); err != nil {
		t.Fatalf("DeleteFloorPlan: %v", err)
	}
	if _, err := os.Stat(pdfImgPath); !os.IsNotExist(err) {
		t.Fatalf("expected floor plan file removed on delete, stat err = %v", err)
	}
	dAfter, err := svc.GetByID(ctx, int(dID))
	if err != nil || dAfter.FloorPlanID != 0 || dAfter.PinX != 0 || dAfter.PinY != 0 {
		t.Fatalf("expected pin cleared after plan delete, got %+v (err %v)", dAfter, err)
	}

	// Unpin via SetDefectPin(floor_plan_id = 0).
	if _, err := svc.SetDefectPin(ctx, int(dID), fpImg.ID, 0.1, 0.9); err != nil {
		t.Fatalf("re-pin: %v", err)
	}
	unpinned, err := svc.SetDefectPin(ctx, int(dID), 0, 0.5, 0.5)
	if err != nil || unpinned.FloorPlanID != 0 || unpinned.PinX != 0 || unpinned.PinY != 0 {
		t.Fatalf("unpin = (%+v, %v)", unpinned, err)
	}
}

func TestServiceSortOffsetAndCountFilteredValidation(t *testing.T) {
	ctx := context.Background()

	for _, validSort := range []string{"", "newest", "oldest", "due_asc", "priority_desc", "status"} {
		repo := newStubRepo()
		svc := New(repo)
		filter := model.DefectFilter{Sort: validSort, Limit: 25, Offset: 10}
		if _, err := svc.ListFiltered(ctx, filter); err != nil {
			t.Fatalf("ListFiltered(sort=%q) unexpected error: %v", validSort, err)
		}
		if repo.lastFilter.Sort != validSort || repo.lastFilter.Limit != 25 || repo.lastFilter.Offset != 10 {
			t.Fatalf("forwarded filter mismatch: %+v", repo.lastFilter)
		}
		if _, err := svc.CountFiltered(ctx, filter); err != nil {
			t.Fatalf("CountFiltered(sort=%q) unexpected error: %v", validSort, err)
		}
	}

	for _, bad := range []model.DefectFilter{
		{Sort: "title_asc"},
		{Sort: "NEWEST"},
		{Offset: -1},
		{Status: "Invalid"},
	} {
		repo := newStubRepo()
		svc := New(repo)
		if _, err := svc.ListFiltered(ctx, bad); !errors.Is(err, ErrInvalidFilter) {
			t.Fatalf("ListFiltered(%+v) err = %v, want ErrInvalidFilter", bad, err)
		}
		if repo.called {
			t.Fatalf("repo should not be called on invalid ListFiltered(%+v)", bad)
		}
		if _, err := svc.CountFiltered(ctx, bad); !errors.Is(err, ErrInvalidFilter) {
			t.Fatalf("CountFiltered(%+v) err = %v, want ErrInvalidFilter", bad, err)
		}
		if repo.called {
			t.Fatalf("repo should not be called on invalid CountFiltered(%+v)", bad)
		}
	}
}

func TestServiceBatchPhotosNotesAndPhotoFilePath(t *testing.T) {
	ctx := context.Background()
	uploadsDir := filepath.Join(t.TempDir(), "uploads")
	repo := newStubRepo()
	svc := NewWithUploads(repo, uploadsDir)

	id1, err := svc.Create(ctx, model.Defect{Title: "Crack", Location: "L1", Priority: "High"})
	if err != nil {
		t.Fatalf("Create 1: %v", err)
	}
	id2, err := svc.Create(ctx, model.Defect{Title: "Leak", Location: "L2", Priority: "Low"})
	if err != nil {
		t.Fatalf("Create 2: %v", err)
	}
	pngBytes := makeMinimalPNG(t, 16, 16)
	ph, err := svc.AddPhoto(ctx, int(id1), "a.png", pngBytes)
	if err != nil {
		t.Fatalf("AddPhoto: %v", err)
	}
	if _, err := svc.AddNote(ctx, int(id2), "Inspector", "Check valve"); err != nil {
		t.Fatalf("AddNote: %v", err)
	}

	photosMap, err := svc.ListPhotosByDefectIDs(ctx, []int{int(id1), int(id2)})
	if err != nil || len(photosMap[int(id1)]) != 1 || len(photosMap[int(id2)]) != 0 {
		t.Fatalf("ListPhotosByDefectIDs = (%+v, %v)", photosMap, err)
	}
	notesMap, err := svc.ListNotesByDefectIDs(ctx, []int{int(id1), int(id2)})
	if err != nil || len(notesMap[int(id2)]) != 1 || len(notesMap[int(id1)]) != 0 {
		t.Fatalf("ListNotesByDefectIDs = (%+v, %v)", notesMap, err)
	}
	fp, err := svc.PhotoFilePath(ph)
	if err != nil || !strings.HasPrefix(fp, uploadsDir) {
		t.Fatalf("PhotoFilePath = (%q, %v)", fp, err)
	}
	if _, err := svc.PhotoFilePath(model.Photo{StorageName: "../evil.png"}); err == nil {
		t.Fatal("expected error for traversal storage name")
	}
}
