package repository

import (
	"context"
	"path/filepath"
	"testing"

	"siteinspect/internal/model"
)

func TestRepositoryProjectsIsolationAndAssigneeFilter(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "projects.db")
	repo, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer repo.Close()

	// Default project seeded by v7 migration.
	projects, err := repo.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(projects) != 1 || projects[0].ID != 1 || projects[0].Name != "Main Site" || projects[0].Code != "SITE-01" {
		t.Fatalf("unexpected default projects: %+v", projects)
	}

	// Create a second project.
	p2, err := repo.CreateProject(ctx, model.Project{
		Name:     "Tower B",
		Code:     "TWR-B",
		Location: "East Parcel",
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if p2.ID != 2 || p2.Name != "Tower B" || p2.Code != "TWR-B" || p2.Location != "East Parcel" || p2.Archived {
		t.Fatalf("unexpected created project: %+v", p2)
	}

	// Create defects in project 1 and project 2.
	d1ID, err := repo.Create(ctx, model.Defect{
		ProjectID: 1,
		Title:     "Pipe leak",
		Location:  "Level 01",
		Priority:  "High",
		Assignee:  "Maya Plumber",
	})
	if err != nil {
		t.Fatalf("Create d1: %v", err)
	}
	d2ID, err := repo.Create(ctx, model.Defect{
		ProjectID: 1,
		Title:     "Door hinge",
		Location:  "Level 02",
		Priority:  "Low",
		Assignee:  "Sam Joiner",
	})
	if err != nil {
		t.Fatalf("Create d2: %v", err)
	}
	resolved := "Resolved"
	if _, err := repo.Update(ctx, int(d2ID), model.DefectUpdate{Status: &resolved}); err != nil {
		t.Fatalf("resolve d2: %v", err)
	}

	if _, err := repo.Create(ctx, model.Defect{
		ProjectID: p2.ID,
		Title:     "Tower B crack",
		Location:  "Roof Deck",
		Priority:  "Medium",
		Assignee:  "maya plumber",
	}); err != nil {
		t.Fatalf("Create d3: %v", err)
	}

	// Create floor plans in project 1 and project 2.
	if _, err := repo.CreateFloorPlan(ctx, model.FloorPlan{
		ProjectID:    1,
		Name:         "P1 Ground",
		StorageName:  "p1_ground.png",
		OriginalName: "p1.png",
		ContentType:  "image/png",
		SourceType:   "image",
		SizeBytes:    100,
	}); err != nil {
		t.Fatalf("CreateFloorPlan p1: %v", err)
	}
	if _, err := repo.CreateFloorPlan(ctx, model.FloorPlan{
		ProjectID:    p2.ID,
		Name:         "P2 Roof",
		StorageName:  "p2_roof.png",
		OriginalName: "p2.png",
		ContentType:  "image/png",
		SourceType:   "image",
		SizeBytes:    100,
	}); err != nil {
		t.Fatalf("CreateFloorPlan p2: %v", err)
	}

	// Verify project counts.
	p1Loaded, err := repo.GetProject(ctx, 1)
	if err != nil {
		t.Fatalf("GetProject(1): %v", err)
	}
	if p1Loaded.DefectCount != 2 || p1Loaded.OpenCount != 1 || p1Loaded.FloorPlanCount != 1 {
		t.Fatalf("unexpected p1 counts: %+v", p1Loaded)
	}
	p2Loaded, err := repo.GetProject(ctx, p2.ID)
	if err != nil {
		t.Fatalf("GetProject(2): %v", err)
	}
	if p2Loaded.DefectCount != 1 || p2Loaded.OpenCount != 1 || p2Loaded.FloorPlanCount != 1 {
		t.Fatalf("unexpected p2 counts: %+v", p2Loaded)
	}

	// Verify project-scoped ListFiltered + case-insensitive Assignee filter.
	p1Maya, err := repo.ListFiltered(ctx, model.DefectFilter{ProjectID: 1, Assignee: "  MAYA PLUMBER "})
	if err != nil {
		t.Fatalf("ListFiltered p1 Maya: %v", err)
	}
	if len(p1Maya) != 1 || int64(p1Maya[0].ID) != d1ID || p1Maya[0].ProjectID != 1 {
		t.Fatalf("unexpected p1 Maya defects: %+v", p1Maya)
	}

	// Verify project-scoped Summary & Locations & FloorPlans.
	sum1, err := repo.SummaryByProject(ctx, 1)
	if err != nil || sum1.Total != 2 || sum1.Open != 1 || sum1.Resolved != 1 {
		t.Fatalf("SummaryByProject(1) = (%+v, %v)", sum1, err)
	}
	sum2, err := repo.SummaryByProject(ctx, p2.ID)
	if err != nil || sum2.Total != 1 || sum2.Open != 1 {
		t.Fatalf("SummaryByProject(2) = (%+v, %v)", sum2, err)
	}
	locs1, err := repo.ListLocationsByProject(ctx, 1)
	if err != nil || len(locs1) != 2 {
		t.Fatalf("ListLocationsByProject(1) = (%v, %v)", locs1, err)
	}
	locs2, err := repo.ListLocationsByProject(ctx, p2.ID)
	if err != nil || len(locs2) != 1 || locs2[0] != "Roof Deck" {
		t.Fatalf("ListLocationsByProject(2) = (%v, %v)", locs2, err)
	}
	plans2, err := repo.ListFloorPlansByProject(ctx, p2.ID)
	if err != nil || len(plans2) != 1 || plans2[0].Name != "P2 Roof" {
		t.Fatalf("ListFloorPlansByProject(2) = (%+v, %v)", plans2, err)
	}

	// Archive project 2 and verify CountActiveProjects.
	archived := true
	updatedP2, err := repo.UpdateProject(ctx, p2.ID, model.ProjectUpdate{Archived: &archived})
	if err != nil || !updatedP2.Archived {
		t.Fatalf("UpdateProject archive = (%+v, %v)", updatedP2, err)
	}
	activeCount, err := repo.CountActiveProjects(ctx)
	if err != nil || activeCount != 1 {
		t.Fatalf("CountActiveProjects = (%d, %v), want 1", activeCount, err)
	}

	// Reopen DB to confirm migration v7 idempotency and data preservation.
	if err := repo.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	repo2, err := Open(path)
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	defer repo2.Close()
	projectsAfter, err := repo2.ListProjects(ctx)
	if err != nil || len(projectsAfter) != 2 {
		t.Fatalf("ListProjects after reopen = (%+v, %v)", projectsAfter, err)
	}
}
