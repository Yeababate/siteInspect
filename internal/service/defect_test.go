package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"siteinspect/internal/model"
	"siteinspect/internal/repository"
)

type stubRepo struct {
	defects    map[int]model.Defect
	nextID     int
	lastCreate model.Defect
	lastFilter model.DefectFilter
	lastUpdate model.DefectUpdate
	called     bool
}

var _ repository.DefectRepository = (*stubRepo)(nil)

func newStubRepo() *stubRepo {
	return &stubRepo{
		defects: make(map[int]model.Defect),
		nextID:  1,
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

func (r *stubRepo) GetByID(_ context.Context, id int) (model.Defect, error) {
	r.called = true
	d, ok := r.defects[id]
	if !ok {
		return model.Defect{}, repository.ErrNotFound
	}
	return d, nil
}

func (r *stubRepo) Summary(_ context.Context) (model.Summary, error) {
	r.called = true
	return model.Summary{Total: len(r.defects)}, nil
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
	r.defects[id] = d
	return d, nil
}

func (r *stubRepo) Delete(_ context.Context, id int) error {
	r.called = true
	if _, ok := r.defects[id]; !ok {
		return repository.ErrNotFound
	}
	delete(r.defects, id)
	return nil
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
