package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"siteinspect/internal/model"
)

func TestProjectServiceValidationAndLastActiveGuard(t *testing.T) {
	ctx := context.Background()
	repo := newStubRepo()
	svc := New(repo)

	if _, err := svc.CreateProject(ctx, "   ", "C1", ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty name err = %v, want ErrValidation", err)
	}
	if _, err := svc.CreateProject(ctx, strings.Repeat("a", 121), "", ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("long name err = %v, want ErrValidation", err)
	}

	// Cannot archive the only active project.
	archived := true
	if _, err := svc.UpdateProject(ctx, 1, model.ProjectUpdate{Archived: &archived}); !errors.Is(err, ErrLastActiveProject) {
		t.Fatalf("archive last active err = %v, want ErrLastActiveProject", err)
	}

	// Empty update rejected.
	if _, err := svc.UpdateProject(ctx, 1, model.ProjectUpdate{}); !errors.Is(err, ErrEmptyUpdate) {
		t.Fatalf("empty update err = %v, want ErrEmptyUpdate", err)
	}

	// Create second project, then archiving project 2 succeeds.
	p2, err := svc.CreateProject(ctx, "  Tower B  ", " TWR-B ", " East Wing ")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if p2.Name != "Tower B" || p2.Code != "TWR-B" || p2.Location != "East Wing" {
		t.Fatalf("unexpected trimmed project: %+v", p2)
	}
	updated, err := svc.UpdateProject(ctx, p2.ID, model.ProjectUpdate{Archived: &archived})
	if err != nil || !updated.Archived {
		t.Fatalf("archive p2 = (%+v, %v)", updated, err)
	}

	// Now project 1 is again the last active project.
	if _, err := svc.UpdateProject(ctx, 1, model.ProjectUpdate{Archived: &archived}); !errors.Is(err, ErrLastActiveProject) {
		t.Fatalf("archive remaining active err = %v, want ErrLastActiveProject", err)
	}
}

func TestCrossProjectPinRejected(t *testing.T) {
	ctx := context.Background()
	repo := newStubRepo()
	svc := NewWithUploads(repo, t.TempDir())

	p2, err := svc.CreateProject(ctx, "Tower B", "TWR-B", "")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	fp2, err := repo.CreateFloorPlan(ctx, model.FloorPlan{
		ProjectID:   p2.ID,
		Name:        "Tower B Level 1",
		StorageName: "t2.png",
		ContentType: "image/png",
		SourceType:  "image",
		SizeBytes:   10,
	})
	if err != nil {
		t.Fatalf("CreateFloorPlan: %v", err)
	}

	// Creating defect in project 1 with project 2 floor plan must fail with ErrProjectMismatch.
	if _, err := svc.Create(ctx, model.Defect{
		ProjectID:   1,
		Title:       "Wall crack",
		Location:    "L1",
		Priority:    "Medium",
		FloorPlanID: fp2.ID,
		PinX:        0.5,
		PinY:        0.5,
	}); !errors.Is(err, ErrProjectMismatch) {
		t.Fatalf("Create cross-project pin err = %v, want ErrProjectMismatch", err)
	}

	// Create defect in project 1 without pin, then try SetDefectPin to project 2 floor plan.
	d1ID, err := svc.Create(ctx, model.Defect{
		ProjectID: 1,
		Title:     "Wall crack",
		Location:  "L1",
		Priority:  "Medium",
	})
	if err != nil {
		t.Fatalf("Create d1: %v", err)
	}
	if _, err := svc.SetDefectPin(ctx, int(d1ID), fp2.ID, 0.25, 0.75); !errors.Is(err, ErrProjectMismatch) {
		t.Fatalf("SetDefectPin cross-project err = %v, want ErrProjectMismatch", err)
	}
}

func TestAssigneeFilterValidation(t *testing.T) {
	ctx := context.Background()
	repo := newStubRepo()
	svc := New(repo)

	if _, err := svc.ListFiltered(ctx, model.DefectFilter{Assignee: "  Maya Plumber  "}); err != nil {
		t.Fatalf("valid assignee filter failed: %v", err)
	}
	if repo.lastFilter.Assignee != "Maya Plumber" {
		t.Fatalf("trimmed assignee = %q, want %q", repo.lastFilter.Assignee, "Maya Plumber")
	}
	if _, err := svc.ListFiltered(ctx, model.DefectFilter{Assignee: "bad\x00name"}); !errors.Is(err, ErrInvalidFilter) {
		t.Fatalf("control char assignee err = %v, want ErrInvalidFilter", err)
	}
	if _, err := svc.ListFiltered(ctx, model.DefectFilter{Assignee: strings.Repeat("x", 81)}); !errors.Is(err, ErrInvalidFilter) {
		t.Fatalf("long assignee err = %v, want ErrInvalidFilter", err)
	}
}
