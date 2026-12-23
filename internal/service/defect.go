package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"siteinspect/internal/auth"
	"siteinspect/internal/model"
	"siteinspect/internal/repository"
)

const (
	MaxPhotoBytes     = 20 * 1024 * 1024
	MaxFloorPlanBytes = 25 * 1024 * 1024
)

var (
	ErrValidation        = errors.New("Enter valid defect details. Title and location must be 1–160 characters, description up to 1000 characters, valid priority/category/assignee/due date, and no control characters.")
	ErrNotFound          = repository.ErrNotFound
	ErrInvalidFilter     = errors.New("Invalid filter parameters.")
	ErrEmptyUpdate       = errors.New("Provide at least one field to update.")
	ErrFileTooLarge      = errors.New("Photo exceeds the 20 MiB size limit.")
	ErrFloorPlanTooLarge = errors.New("Floor plan exceeds the 25 MiB size limit.")
	ErrForbidden         = errors.New("You do not have permission to perform this action.")
)

type DefectService struct {
	repository repository.DefectRepository
	uploadsDir string
}

func New(repo repository.DefectRepository) *DefectService {
	return NewWithUploads(repo, "uploads")
}

func NewWithUploads(repo repository.DefectRepository, uploadsDir string) *DefectService {
	if strings.TrimSpace(uploadsDir) == "" {
		uploadsDir = "uploads"
	}
	return &DefectService{repository: repo, uploadsDir: uploadsDir}
}

func (s *DefectService) List(ctx context.Context) ([]model.Defect, error) {
	return s.repository.List(ctx)
}

func validSort(value string) bool {
	switch value {
	case "", "newest", "oldest", "due_asc", "priority_desc", "status":
		return true
	default:
		return false
	}
}

func validateFilter(filter model.DefectFilter) (model.DefectFilter, error) {
	if filter.Status != "" && !validStatus(filter.Status) {
		return model.DefectFilter{}, ErrInvalidFilter
	}
	if filter.Priority != "" && !validPriority(filter.Priority) {
		return model.DefectFilter{}, ErrInvalidFilter
	}
	if filter.Category != "" && !validCategory(filter.Category) {
		return model.DefectFilter{}, ErrInvalidFilter
	}
	if !validSort(filter.Sort) {
		return model.DefectFilter{}, ErrInvalidFilter
	}
	if filter.Offset < 0 {
		return model.DefectFilter{}, ErrInvalidFilter
	}
	if !utf8.ValidString(filter.Location) {
		return model.DefectFilter{}, ErrInvalidFilter
	}
	filter.Location = strings.TrimSpace(filter.Location)
	if filter.Location != "" {
		if utf8.RuneCountInString(filter.Location) > 160 || strings.IndexFunc(filter.Location, unicode.IsControl) >= 0 {
			return model.DefectFilter{}, ErrInvalidFilter
		}
	}
	if !utf8.ValidString(filter.Assignee) {
		return model.DefectFilter{}, ErrInvalidFilter
	}
	filter.Assignee = strings.TrimSpace(filter.Assignee)
	if filter.Assignee != "" {
		if utf8.RuneCountInString(filter.Assignee) > 80 || strings.IndexFunc(filter.Assignee, unicode.IsControl) >= 0 {
			return model.DefectFilter{}, ErrInvalidFilter
		}
	}
	if !utf8.ValidString(filter.Query) {
		return model.DefectFilter{}, ErrInvalidFilter
	}
	filter.Query = strings.TrimSpace(filter.Query)
	if filter.Query != "" {
		if utf8.RuneCountInString(filter.Query) > 160 || strings.IndexFunc(filter.Query, unicode.IsControl) >= 0 {
			return model.DefectFilter{}, ErrInvalidFilter
		}
	}
	return filter, nil
}

func (s *DefectService) ListFiltered(ctx context.Context, filter model.DefectFilter) ([]model.Defect, error) {
	cleaned, err := validateFilter(filter)
	if err != nil {
		return nil, err
	}
	return s.repository.ListFiltered(ctx, cleaned)
}

func (s *DefectService) CountFiltered(ctx context.Context, filter model.DefectFilter) (int, error) {
	cleaned, err := validateFilter(filter)
	if err != nil {
		return 0, err
	}
	return s.repository.CountFiltered(ctx, cleaned)
}

func (s *DefectService) ListLocations(ctx context.Context) ([]string, error) {
	return s.repository.ListLocations(ctx)
}

func (s *DefectService) ListLocationsByProject(ctx context.Context, projectID int64) ([]string, error) {
	return s.repository.ListLocationsByProject(ctx, projectID)
}

func (s *DefectService) GetByID(ctx context.Context, id int) (model.Defect, error) {
	if id <= 0 {
		return model.Defect{}, ErrNotFound
	}
	return s.repository.GetByID(ctx, id)
}

func (s *DefectService) Create(ctx context.Context, d model.Defect) (int64, error) {
	d.Title = strings.TrimSpace(d.Title)
	d.Location = strings.TrimSpace(d.Location)
	if !validText(d.Title) || !validText(d.Location) {
		return 0, ErrValidation
	}
	desc, ok := normalizeDescription(d.Description)
	if !ok {
		return 0, ErrValidation
	}
	d.Description = desc

	d.Category = strings.TrimSpace(d.Category)
	if d.Category == "" {
		d.Category = "General"
	} else if !validCategory(d.Category) {
		return 0, ErrValidation
	}

	if !validPriority(d.Priority) {
		return 0, ErrValidation
	}

	d.Assignee = strings.TrimSpace(d.Assignee)
	if !validAssignee(d.Assignee) {
		return 0, ErrValidation
	}

	d.DueDate = strings.TrimSpace(d.DueDate)
	if !validDueDate(d.DueDate) {
		return 0, ErrValidation
	}

	if d.ProjectID <= 0 {
		d.ProjectID = 1
	}

	if d.FloorPlanID < 0 {
		return 0, ErrValidation
	}
	if d.FloorPlanID == 0 {
		d.PinX = 0
		d.PinY = 0
	} else {
		if !validPinCoord(d.PinX) || !validPinCoord(d.PinY) {
			return 0, ErrValidation
		}
		fp, err := s.repository.GetFloorPlan(ctx, d.FloorPlanID)
		if err != nil {
			return 0, err
		}
		fpProjectID := fp.ProjectID
		if fpProjectID <= 0 {
			fpProjectID = 1
		}
		if fpProjectID != d.ProjectID {
			return 0, ErrProjectMismatch
		}
	}

	return s.repository.Create(ctx, d)
}

func (s *DefectService) Update(ctx context.Context, id int, u model.DefectUpdate) (model.Defect, error) {
	if id <= 0 {
		return model.Defect{}, ErrNotFound
	}
	if u.Title == nil && u.Location == nil && u.Description == nil && u.Category == nil &&
		u.Priority == nil && u.Status == nil && u.Assignee == nil && u.DueDate == nil &&
		u.FloorPlanID == nil && u.PinX == nil && u.PinY == nil {
		return model.Defect{}, ErrEmptyUpdate
	}
	var cleaned model.DefectUpdate
	if u.Title != nil {
		v := strings.TrimSpace(*u.Title)
		if !validText(v) {
			return model.Defect{}, ErrValidation
		}
		cleaned.Title = &v
	}
	if u.Location != nil {
		v := strings.TrimSpace(*u.Location)
		if !validText(v) {
			return model.Defect{}, ErrValidation
		}
		cleaned.Location = &v
	}
	if u.Description != nil {
		v, ok := normalizeDescription(*u.Description)
		if !ok {
			return model.Defect{}, ErrValidation
		}
		cleaned.Description = &v
	}
	if u.Category != nil {
		v := strings.TrimSpace(*u.Category)
		if !validCategory(v) {
			return model.Defect{}, ErrValidation
		}
		cleaned.Category = &v
	}
	if u.Priority != nil {
		v := *u.Priority
		if !validPriority(v) {
			return model.Defect{}, ErrValidation
		}
		cleaned.Priority = &v
	}
	if u.Status != nil {
		v := *u.Status
		if !validStatus(v) {
			return model.Defect{}, ErrValidation
		}
		cleaned.Status = &v
	}
	if u.Assignee != nil {
		v := strings.TrimSpace(*u.Assignee)
		if !validAssignee(v) {
			return model.Defect{}, ErrValidation
		}
		cleaned.Assignee = &v
	}
	if u.DueDate != nil {
		v := strings.TrimSpace(*u.DueDate)
		if !validDueDate(v) {
			return model.Defect{}, ErrValidation
		}
		cleaned.DueDate = &v
	}
	if u.FloorPlanID != nil {
		fpID := *u.FloorPlanID
		if fpID < 0 {
			return model.Defect{}, ErrValidation
		}
		if fpID == 0 {
			zeroID := int64(0)
			zeroCoord := 0.0
			cleaned.FloorPlanID = &zeroID
			cleaned.PinX = &zeroCoord
			cleaned.PinY = &zeroCoord
		} else {
			if u.PinX != nil && !validPinCoord(*u.PinX) {
				return model.Defect{}, ErrValidation
			}
			if u.PinY != nil && !validPinCoord(*u.PinY) {
				return model.Defect{}, ErrValidation
			}
			fp, err := s.repository.GetFloorPlan(ctx, fpID)
			if err != nil {
				return model.Defect{}, err
			}
			existingDefect, err := s.repository.GetByID(ctx, id)
			if err != nil {
				return model.Defect{}, err
			}
			fpProjectID := fp.ProjectID
			if fpProjectID <= 0 {
				fpProjectID = 1
			}
			defectProjectID := existingDefect.ProjectID
			if defectProjectID <= 0 {
				defectProjectID = 1
			}
			if fpProjectID != defectProjectID {
				return model.Defect{}, ErrProjectMismatch
			}
			cleaned.FloorPlanID = &fpID
			if u.PinX != nil {
				x := *u.PinX
				cleaned.PinX = &x
			}
			if u.PinY != nil {
				y := *u.PinY
				cleaned.PinY = &y
			}
		}
	} else {
		if u.PinX != nil {
			if !validPinCoord(*u.PinX) {
				return model.Defect{}, ErrValidation
			}
			x := *u.PinX
			cleaned.PinX = &x
		}
		if u.PinY != nil {
			if !validPinCoord(*u.PinY) {
				return model.Defect{}, ErrValidation
			}
			y := *u.PinY
			cleaned.PinY = &y
		}
	}

	var prevStatus string
	if cleaned.Status != nil {
		existing, err := s.repository.GetByID(ctx, id)
		if err != nil {
			return model.Defect{}, err
		}
		prevStatus = existing.Status
	}

	updated, err := s.repository.Update(ctx, id, cleaned)
	if err != nil {
		return model.Defect{}, err
	}

	if cleaned.Status != nil && prevStatus != *cleaned.Status {
		author := "Inspector"
		if user, ok := auth.UserFromContext(ctx); ok && strings.TrimSpace(user.DisplayName) != "" {
			author = strings.TrimSpace(user.DisplayName)
		}
		_, err := s.repository.CreateNote(ctx, model.Note{
			DefectID: id,
			Kind:     "status_change",
			Author:   author,
			Body:     fmt.Sprintf("Status changed from %s to %s", prevStatus, *cleaned.Status),
		})
		if err != nil {
			return model.Defect{}, err
		}
	}

	return updated, nil
}

// TransitionStatus applies a role-checked status transition and records an
// audit note (plus an optional comment note) stamped with the actor's display name.
func (s *DefectService) TransitionStatus(ctx context.Context, id int, actor model.User, newStatus, note string) (model.Defect, error) {
	if id <= 0 {
		return model.Defect{}, ErrNotFound
	}
	if actor.Role == model.RoleViewer {
		return model.Defect{}, ErrForbidden
	}
	if actor.Role != model.RoleAdmin && actor.Role != model.RoleInspector && actor.Role != model.RoleContractor {
		return model.Defect{}, ErrForbidden
	}
	if !validStatus(newStatus) {
		return model.Defect{}, ErrValidation
	}
	cleanNote, ok := normalizeDescription(note)
	if !ok {
		return model.Defect{}, ErrValidation
	}

	existing, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return model.Defect{}, err
	}

	if actor.Role == model.RoleContractor {
		allowed := (existing.Status == "Open" && (newStatus == "In progress" || newStatus == "Ready for review")) ||
			(existing.Status == "In progress" && newStatus == "Ready for review")
		if !allowed {
			return model.Defect{}, ErrForbidden
		}
	}

	statusCopy := newStatus
	updated, err := s.repository.Update(ctx, id, model.DefectUpdate{Status: &statusCopy})
	if err != nil {
		return model.Defect{}, err
	}

	author := strings.TrimSpace(actor.DisplayName)
	if author == "" {
		author = "Inspector"
	}

	if existing.Status != newStatus {
		if _, err := s.repository.CreateNote(ctx, model.Note{
			DefectID: id,
			Kind:     "status_change",
			Author:   author,
			Body:     fmt.Sprintf("Status changed from %s to %s", existing.Status, newStatus),
		}); err != nil {
			return model.Defect{}, err
		}
	}
	if cleanNote != "" {
		if _, err := s.repository.CreateNote(ctx, model.Note{
			DefectID: id,
			Kind:     "comment",
			Author:   author,
			Body:     cleanNote,
		}); err != nil {
			return model.Defect{}, err
		}
	}

	return updated, nil
}

func (s *DefectService) Delete(ctx context.Context, id int) error {
	if id <= 0 {
		return ErrNotFound
	}
	photos, err := s.repository.ListPhotos(ctx, id)
	if err != nil {
		return err
	}
	if err := s.repository.Delete(ctx, id); err != nil {
		return err
	}
	for _, p := range photos {
		if fullPath, err := s.safePhotoPath(p.StorageName); err == nil {
			_ = os.Remove(fullPath)
		}
	}
	return nil
}

func (s *DefectService) Summary(ctx context.Context) (model.Summary, error) {
	return s.repository.Summary(ctx)
}

func (s *DefectService) SummaryByProject(ctx context.Context, projectID int64) (model.Summary, error) {
	return s.repository.SummaryByProject(ctx, projectID)
}

func (s *DefectService) CountAssignedOpenByProject(ctx context.Context, projectID int64, assignees ...string) (int, error) {
	return s.repository.CountAssignedOpenByProject(ctx, projectID, assignees)
}

func (s *DefectService) CategoryBreakdownByProject(ctx context.Context, projectID int64) ([]model.CategoryBreakdown, error) {
	return s.repository.CategoryBreakdownByProject(ctx, projectID)
}

func (s *DefectService) ListPhotos(ctx context.Context, defectID int) ([]model.Photo, error) {
	if defectID <= 0 {
		return nil, ErrNotFound
	}
	if _, err := s.repository.GetByID(ctx, defectID); err != nil {
		return nil, err
	}
	return s.repository.ListPhotos(ctx, defectID)
}

func (s *DefectService) ListPhotosByDefectIDs(ctx context.Context, defectIDs []int) (map[int][]model.Photo, error) {
	return s.repository.ListPhotosByDefectIDs(ctx, defectIDs)
}

// PhotoFilePath returns the validated on-disk path for a photo record.
func (s *DefectService) PhotoFilePath(photo model.Photo) (string, error) {
	return s.safePhotoPath(photo.StorageName)
}

func (s *DefectService) GetPhoto(ctx context.Context, defectID, photoID int) (model.Photo, string, error) {
	if defectID <= 0 || photoID <= 0 {
		return model.Photo{}, "", ErrNotFound
	}
	photo, err := s.repository.GetPhoto(ctx, defectID, photoID)
	if err != nil {
		return model.Photo{}, "", err
	}
	fullPath, err := s.safePhotoPath(photo.StorageName)
	if err != nil {
		return model.Photo{}, "", err
	}
	return photo, fullPath, nil
}

func (s *DefectService) AddPhoto(ctx context.Context, defectID int, filename string, data []byte) (model.Photo, error) {
	if defectID <= 0 {
		return model.Photo{}, ErrNotFound
	}
	if len(data) > MaxPhotoBytes {
		return model.Photo{}, ErrFileTooLarge
	}
	if len(data) == 0 {
		return model.Photo{}, ErrValidation
	}
	contentType, ext, ok := detectImageType(data)
	if !ok {
		return model.Photo{}, ErrValidation
	}
	if _, err := s.repository.GetByID(ctx, defectID); err != nil {
		return model.Photo{}, err
	}

	var randomBytes [16]byte
	if _, err := rand.Read(randomBytes[:]); err != nil {
		return model.Photo{}, fmt.Errorf("generate photo name: %w", err)
	}
	storageName := hex.EncodeToString(randomBytes[:]) + ext
	displayName := sanitizeFilename(filename, ext)

	if err := os.MkdirAll(s.uploadsDir, 0700); err != nil {
		return model.Photo{}, fmt.Errorf("create uploads directory: %w", err)
	}
	fullPath, err := s.safePhotoPath(storageName)
	if err != nil {
		return model.Photo{}, err
	}
	if err := os.WriteFile(fullPath, data, 0600); err != nil {
		return model.Photo{}, fmt.Errorf("write photo file: %w", err)
	}

	created, err := s.repository.CreatePhoto(ctx, model.Photo{
		DefectID:    defectID,
		Filename:    displayName,
		ContentType: contentType,
		SizeBytes:   int64(len(data)),
		StorageName: storageName,
	})
	if err != nil {
		_ = os.Remove(fullPath)
		return model.Photo{}, err
	}
	return created, nil
}

func (s *DefectService) DeletePhoto(ctx context.Context, defectID, photoID int) error {
	if defectID <= 0 || photoID <= 0 {
		return ErrNotFound
	}
	photo, err := s.repository.DeletePhoto(ctx, defectID, photoID)
	if err != nil {
		return err
	}
	if fullPath, err := s.safePhotoPath(photo.StorageName); err == nil {
		_ = os.Remove(fullPath)
	}
	return nil
}

func (s *DefectService) ListNotes(ctx context.Context, defectID int) ([]model.Note, error) {
	if defectID <= 0 {
		return nil, ErrNotFound
	}
	if _, err := s.repository.GetByID(ctx, defectID); err != nil {
		return nil, err
	}
	return s.repository.ListNotes(ctx, defectID)
}

func (s *DefectService) ListNotesByDefectIDs(ctx context.Context, defectIDs []int) (map[int][]model.Note, error) {
	return s.repository.ListNotesByDefectIDs(ctx, defectIDs)
}

func (s *DefectService) AddNote(ctx context.Context, defectID int, author, body string) (model.Note, error) {
	if defectID <= 0 {
		return model.Note{}, ErrNotFound
	}
	author = strings.TrimSpace(author)
	if !validAuthor(author) {
		return model.Note{}, ErrValidation
	}
	if author == "" {
		author = "Inspector"
	}
	cleanBody, ok := normalizeNoteBody(body)
	if !ok {
		return model.Note{}, ErrValidation
	}
	if _, err := s.repository.GetByID(ctx, defectID); err != nil {
		return model.Note{}, err
	}
	return s.repository.CreateNote(ctx, model.Note{
		DefectID: defectID,
		Kind:     "comment",
		Author:   author,
		Body:     cleanBody,
	})
}

func (s *DefectService) ListFloorPlans(ctx context.Context) ([]model.FloorPlan, error) {
	return s.repository.ListFloorPlans(ctx)
}

func (s *DefectService) ListFloorPlansByProject(ctx context.Context, projectID int64) ([]model.FloorPlan, error) {
	return s.repository.ListFloorPlansByProject(ctx, projectID)
}

func (s *DefectService) GetFloorPlanImage(ctx context.Context, id int64) (model.FloorPlan, string, error) {
	if id <= 0 {
		return model.FloorPlan{}, "", ErrNotFound
	}
	fp, err := s.repository.GetFloorPlan(ctx, id)
	if err != nil {
		return model.FloorPlan{}, "", err
	}
	fullPath, err := s.safePhotoPath(fp.StorageName)
	if err != nil {
		return model.FloorPlan{}, "", err
	}
	return fp, fullPath, nil
}

func (s *DefectService) CreateFloorPlan(ctx context.Context, name, level, filename string, data []byte) (model.FloorPlan, error) {
	return s.CreateFloorPlanInProject(ctx, 1, name, level, filename, data)
}

func (s *DefectService) CreateFloorPlanInProject(ctx context.Context, projectID int64, name, level, filename string, data []byte) (model.FloorPlan, error) {
	if projectID <= 0 {
		projectID = 1
	}
	name = strings.TrimSpace(name)
	if !validFloorPlanName(name) {
		return model.FloorPlan{}, ErrValidation
	}
	level = strings.TrimSpace(level)
	if !validFloorPlanLevel(level) {
		return model.FloorPlan{}, ErrValidation
	}
	if len(data) > MaxFloorPlanBytes {
		return model.FloorPlan{}, ErrFloorPlanTooLarge
	}
	if len(data) == 0 {
		return model.FloorPlan{}, ErrValidation
	}

	var (
		sourceType  string
		contentType string
		ext         string
		storeData   []byte
		displayName string
		width       int
		height      int
	)

	if isPDF(data) {
		pngBytes, w, h, err := renderPDFPageOne(ctx, data)
		if err != nil {
			return model.FloorPlan{}, err
		}
		sourceType = "pdf"
		contentType = "image/png"
		ext = ".png"
		storeData = pngBytes
		displayName = sanitizeFilename(filename, ".pdf")
		width = w
		height = h
	} else if ct, imgExt, ok := detectImageType(data); ok {
		w, h, ok := decodeImageDimensions(ct, data)
		if !ok {
			return model.FloorPlan{}, ErrValidation
		}
		sourceType = "image"
		contentType = ct
		ext = imgExt
		storeData = data
		displayName = sanitizeFilename(filename, imgExt)
		width = w
		height = h
	} else {
		return model.FloorPlan{}, ErrValidation
	}

	var randomBytes [16]byte
	if _, err := rand.Read(randomBytes[:]); err != nil {
		return model.FloorPlan{}, fmt.Errorf("generate floor plan name: %w", err)
	}
	storageName := "plan_" + hex.EncodeToString(randomBytes[:]) + ext

	if err := os.MkdirAll(s.uploadsDir, 0700); err != nil {
		return model.FloorPlan{}, fmt.Errorf("create uploads directory: %w", err)
	}
	fullPath, err := s.safePhotoPath(storageName)
	if err != nil {
		return model.FloorPlan{}, err
	}
	if err := os.WriteFile(fullPath, storeData, 0600); err != nil {
		return model.FloorPlan{}, fmt.Errorf("write floor plan file: %w", err)
	}

	created, err := s.repository.CreateFloorPlan(ctx, model.FloorPlan{
		ProjectID:    projectID,
		Name:         name,
		Level:        level,
		OriginalName: displayName,
		ContentType:  contentType,
		SourceType:   sourceType,
		Width:        width,
		Height:       height,
		SizeBytes:    int64(len(storeData)),
		StorageName:  storageName,
	})
	if err != nil {
		_ = os.Remove(fullPath)
		return model.FloorPlan{}, err
	}
	return created, nil
}

func (s *DefectService) DeleteFloorPlan(ctx context.Context, id int64) error {
	if id <= 0 {
		return ErrNotFound
	}
	fp, err := s.repository.DeleteFloorPlan(ctx, id)
	if err != nil {
		return err
	}
	if fullPath, err := s.safePhotoPath(fp.StorageName); err == nil {
		_ = os.Remove(fullPath)
	}
	return nil
}

func (s *DefectService) SetDefectPin(ctx context.Context, defectID int, floorPlanID int64, pinX, pinY float64) (model.Defect, error) {
	if defectID <= 0 {
		return model.Defect{}, ErrNotFound
	}
	if floorPlanID < 0 {
		return model.Defect{}, ErrValidation
	}
	if floorPlanID == 0 {
		return s.repository.SetDefectPin(ctx, defectID, 0, 0, 0)
	}
	if !validPinCoord(pinX) || !validPinCoord(pinY) {
		return model.Defect{}, ErrValidation
	}
	defect, err := s.repository.GetByID(ctx, defectID)
	if err != nil {
		return model.Defect{}, err
	}
	fp, err := s.repository.GetFloorPlan(ctx, floorPlanID)
	if err != nil {
		return model.Defect{}, err
	}
	fpProjectID := fp.ProjectID
	if fpProjectID <= 0 {
		fpProjectID = 1
	}
	defectProjectID := defect.ProjectID
	if defectProjectID <= 0 {
		defectProjectID = 1
	}
	if fpProjectID != defectProjectID {
		return model.Defect{}, ErrProjectMismatch
	}
	return s.repository.SetDefectPin(ctx, defectID, floorPlanID, pinX, pinY)
}

func isPDF(data []byte) bool {
	return len(data) >= 5 && bytes.Equal(data[:5], []byte("%PDF-"))
}

func renderPDFPageOne(ctx context.Context, pdfData []byte) ([]byte, int, int, error) {
	tmpDir, err := os.MkdirTemp("", "siteinspect-pdf-*")
	if err != nil {
		return nil, 0, 0, fmt.Errorf("create temp dir for pdf: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "in.pdf")
	if err := os.WriteFile(inPath, pdfData, 0600); err != nil {
		return nil, 0, 0, fmt.Errorf("write temp pdf: %w", err)
	}
	outPrefix := filepath.Join(tmpDir, "page")

	renderCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(renderCtx, "/usr/bin/pdftoppm", "-png", "-r", "150", "-f", "1", "-l", "1", "-singlefile", inPath, outPrefix)
	if out, err := cmd.CombinedOutput(); err != nil {
		if renderCtx.Err() != nil {
			return nil, 0, 0, fmt.Errorf("pdf conversion timed out: %w", renderCtx.Err())
		}
		return nil, 0, 0, fmt.Errorf("%w: pdf conversion failed: %s", ErrValidation, strings.TrimSpace(string(out)))
	}

	pngBytes, err := os.ReadFile(outPrefix + ".png")
	if err != nil {
		return nil, 0, 0, fmt.Errorf("read rendered pdf png: %w", err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(pngBytes))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, 0, 0, fmt.Errorf("%w: rendered pdf image invalid", ErrValidation)
	}
	return pngBytes, cfg.Width, cfg.Height, nil
}

func decodeImageDimensions(contentType string, data []byte) (int, int, bool) {
	if contentType == "image/webp" {
		w, h, ok := decodeWebPDimensions(data)
		return w, h, ok
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

func decodeWebPDimensions(data []byte) (int, int, bool) {
	if len(data) < 16 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0, false
	}
	chunk := string(data[12:16])
	switch chunk {
	case "VP8 ":
		if len(data) < 30 || data[23] != 0x9d || data[24] != 0x01 || data[25] != 0x2a {
			return 0, 0, true
		}
		w := int(binary.LittleEndian.Uint16(data[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(data[28:30]) & 0x3fff)
		return w, h, true
	case "VP8L":
		if len(data) < 25 || data[20] != 0x2f {
			return 0, 0, true
		}
		bits := binary.LittleEndian.Uint32(data[21:25])
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		return w, h, true
	case "VP8X":
		if len(data) < 30 {
			return 0, 0, true
		}
		w := int(uint32(data[24])|uint32(data[25])<<8|uint32(data[26])<<16) + 1
		h := int(uint32(data[27])|uint32(data[28])<<8|uint32(data[29])<<16) + 1
		return w, h, true
	default:
		return 0, 0, true
	}
}

func validPinCoord(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 1
}

func validFloorPlanName(value string) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) < 1 || utf8.RuneCountInString(value) > 120 {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}

func validFloorPlanLevel(value string) bool {
	if value == "" {
		return true
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 80 {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}

func (s *DefectService) safePhotoPath(storageName string) (string, error) {
	if storageName == "" || storageName == "." || storageName == ".." ||
		strings.ContainsAny(storageName, `/\`) || filepath.Base(storageName) != storageName {
		return "", errors.New("invalid photo storage name")
	}
	absDir, err := filepath.Abs(s.uploadsDir)
	if err != nil {
		return "", err
	}
	fullPath := filepath.Join(absDir, storageName)
	if !strings.HasPrefix(fullPath, absDir+string(filepath.Separator)) {
		return "", errors.New("invalid photo path")
	}
	return fullPath, nil
}

func detectImageType(data []byte) (string, string, bool) {
	switch http.DetectContentType(data) {
	case "image/jpeg":
		return "image/jpeg", ".jpg", true
	case "image/png":
		return "image/png", ".png", true
	case "image/webp":
		return "image/webp", ".webp", true
	}
	if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp", ".webp", true
	}
	return "", "", false
}

func sanitizeFilename(raw, ext string) string {
	normalized := strings.ReplaceAll(raw, `\`, "/")
	base := path.Base(normalized)
	if base == "." || base == "/" || base == ".." || !utf8.ValidString(base) {
		return "photo" + ext
	}
	var b strings.Builder
	count := 0
	for _, r := range strings.TrimSpace(base) {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			continue
		}
		if count >= 160 {
			break
		}
		b.WriteRune(r)
		count++
	}
	clean := strings.TrimSpace(b.String())
	if clean == "" || clean == "." || clean == ".." {
		return "photo" + ext
	}
	return clean
}

func validText(value string) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) < 1 || utf8.RuneCountInString(value) > 160 {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}

func normalizeDescription(value string) (string, bool) {
	if !utf8.ValidString(value) {
		return "", false
	}
	value = strings.ReplaceAll(value, "\r\n", "\n")
	if strings.IndexFunc(value, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\t'
	}) >= 0 {
		return "", false
	}
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > 1000 {
		return "", false
	}
	return value, true
}

func normalizeNoteBody(value string) (string, bool) {
	clean, ok := normalizeDescription(value)
	if !ok || utf8.RuneCountInString(clean) < 1 {
		return "", false
	}
	return clean, true
}

func validAssignee(value string) bool {
	if value == "" {
		return true
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 100 {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}

func validAuthor(value string) bool {
	if value == "" {
		return true
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 80 {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}

func validDueDate(value string) bool {
	if value == "" {
		return true
	}
	if len(value) != 10 {
		return false
	}
	t, err := time.Parse("2006-01-02", value)
	if err != nil {
		return false
	}
	return t.Format("2006-01-02") == value
}

func validCategory(value string) bool {
	switch value {
	case "General", "Structural", "Electrical", "Plumbing", "HVAC", "Finishing", "Safety":
		return true
	default:
		return false
	}
}

func validPriority(value string) bool {
	switch value {
	case "Low", "Medium", "High":
		return true
	default:
		return false
	}
}

func validStatus(value string) bool {
	switch value {
	case "Open", "In progress", "Ready for review", "Resolved":
		return true
	default:
		return false
	}
}

func (s *DefectService) GetIdempotency(ctx context.Context, cacheKey string, now time.Time) (repository.IdempotencyRecord, bool, error) {
	store, ok := s.repository.(repository.IdempotencyStore)
	if !ok {
		return repository.IdempotencyRecord{}, false, nil
	}
	return store.GetIdempotency(ctx, cacheKey, now)
}

func (s *DefectService) SaveIdempotency(ctx context.Context, cacheKey string, rec repository.IdempotencyRecord) error {
	store, ok := s.repository.(repository.IdempotencyStore)
	if !ok {
		return nil
	}
	return store.SaveIdempotency(ctx, cacheKey, rec)
}
