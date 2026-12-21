package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"siteinspect/internal/ai"
	"siteinspect/internal/model"
	"siteinspect/internal/repository"
)

const MaxPhotoBytes = 20 * 1024 * 1024

var (
	ErrValidation    = errors.New("Enter valid defect details. Title and location must be 1–160 characters, description up to 1000 characters, valid priority/category/assignee/due date, and no control characters.")
	ErrNotFound      = repository.ErrNotFound
	ErrInvalidFilter = errors.New("Invalid filter parameters.")
	ErrEmptyUpdate   = errors.New("Provide at least one field to update.")
	ErrFileTooLarge  = errors.New("Photo exceeds the 20 MiB size limit.")
)

type DefectService struct {
	repository repository.DefectRepository
	uploadsDir string
	analyzer   ai.Analyzer
}

func New(repo repository.DefectRepository) *DefectService {
	return NewWithUploads(repo, "uploads")
}

func NewWithUploads(repo repository.DefectRepository, uploadsDir string) *DefectService {
	return NewWithDeps(repo, uploadsDir, ai.New("", ""))
}

func NewWithDeps(repo repository.DefectRepository, uploadsDir string, analyzer ai.Analyzer) *DefectService {
	if strings.TrimSpace(uploadsDir) == "" {
		uploadsDir = "uploads"
	}
	if analyzer == nil {
		analyzer = ai.New("", "")
	}
	return &DefectService{repository: repo, uploadsDir: uploadsDir, analyzer: analyzer}
}

func (s *DefectService) List(ctx context.Context) ([]model.Defect, error) {
	return s.repository.List(ctx)
}

func (s *DefectService) ListFiltered(ctx context.Context, filter model.DefectFilter) ([]model.Defect, error) {
	if filter.Status != "" && !validStatus(filter.Status) {
		return nil, ErrInvalidFilter
	}
	if filter.Priority != "" && !validPriority(filter.Priority) {
		return nil, ErrInvalidFilter
	}
	if filter.Category != "" && !validCategory(filter.Category) {
		return nil, ErrInvalidFilter
	}
	if !utf8.ValidString(filter.Query) {
		return nil, ErrInvalidFilter
	}
	filter.Query = strings.TrimSpace(filter.Query)
	if filter.Query != "" {
		if utf8.RuneCountInString(filter.Query) > 160 || strings.IndexFunc(filter.Query, unicode.IsControl) >= 0 {
			return nil, ErrInvalidFilter
		}
	}
	return s.repository.ListFiltered(ctx, filter)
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

	return s.repository.Create(ctx, d)
}

func (s *DefectService) Update(ctx context.Context, id int, u model.DefectUpdate) (model.Defect, error) {
	if id <= 0 {
		return model.Defect{}, ErrNotFound
	}
	if u.Title == nil && u.Location == nil && u.Description == nil && u.Category == nil &&
		u.Priority == nil && u.Status == nil && u.Assignee == nil && u.DueDate == nil {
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
		_, err := s.repository.CreateNote(ctx, model.Note{
			DefectID: id,
			Kind:     "status_change",
			Author:   "Inspector",
			Body:     fmt.Sprintf("Status changed from %s to %s", prevStatus, *cleaned.Status),
		})
		if err != nil {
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

func (s *DefectService) ListPhotos(ctx context.Context, defectID int) ([]model.Photo, error) {
	if defectID <= 0 {
		return nil, ErrNotFound
	}
	if _, err := s.repository.GetByID(ctx, defectID); err != nil {
		return nil, err
	}
	return s.repository.ListPhotos(ctx, defectID)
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

func (s *DefectService) AnalyzeDefect(ctx context.Context, defectID, photoID int) (model.Analysis, error) {
	if defectID <= 0 {
		return model.Analysis{}, ErrNotFound
	}
	if photoID < 0 {
		return model.Analysis{}, ErrValidation
	}
	defect, err := s.repository.GetByID(ctx, defectID)
	if err != nil {
		return model.Analysis{}, err
	}

	var (
		usedPhotoID int
		photoData   []byte
		contentType string
	)
	if photoID > 0 {
		photo, err := s.repository.GetPhoto(ctx, defectID, photoID)
		if err != nil {
			return model.Analysis{}, err
		}
		fullPath, err := s.safePhotoPath(photo.StorageName)
		if err != nil {
			return model.Analysis{}, err
		}
		data, err := os.ReadFile(fullPath)
		if err != nil {
			if os.IsNotExist(err) {
				return model.Analysis{}, ErrNotFound
			}
			return model.Analysis{}, fmt.Errorf("read photo file: %w", err)
		}
		usedPhotoID = photo.ID
		photoData = data
		contentType = photo.ContentType
	} else {
		photos, err := s.repository.ListPhotos(ctx, defectID)
		if err != nil {
			return model.Analysis{}, err
		}
		if len(photos) > 0 {
			latest := photos[len(photos)-1]
			if fullPath, err := s.safePhotoPath(latest.StorageName); err == nil {
				if data, err := os.ReadFile(fullPath); err == nil {
					usedPhotoID = latest.ID
					photoData = data
					contentType = latest.ContentType
				}
			}
		}
	}

	result, err := s.analyzer.Analyze(ctx, defect, photoData, contentType)
	if err != nil {
		return model.Analysis{}, err
	}
	result.DefectID = defectID
	result.PhotoID = usedPhotoID
	if result.Recommendations == nil {
		result.Recommendations = make([]string, 0)
	}
	return s.repository.SaveAnalysis(ctx, result)
}

const maxMultiAnalyzePhotos = 4

func (s *DefectService) AnalyzeDefectAllPhotos(ctx context.Context, defectID int) (model.Analysis, error) {
	if defectID <= 0 {
		return model.Analysis{}, ErrNotFound
	}
	defect, err := s.repository.GetByID(ctx, defectID)
	if err != nil {
		return model.Analysis{}, err
	}
	photos, err := s.repository.ListPhotos(ctx, defectID)
	if err != nil {
		return model.Analysis{}, err
	}
	if len(photos) > maxMultiAnalyzePhotos {
		photos = photos[len(photos)-maxMultiAnalyzePhotos:]
	}
	inputs := make([]ai.PhotoInput, 0, len(photos))
	for _, p := range photos {
		fullPath, err := s.safePhotoPath(p.StorageName)
		if err != nil {
			continue
		}
		data, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		inputs = append(inputs, ai.PhotoInput{Data: data, ContentType: p.ContentType})
	}

	var result model.Analysis
	if multi, ok := s.analyzer.(ai.MultiPhotoAnalyzer); ok {
		result, err = multi.AnalyzePhotos(ctx, defect, inputs)
	} else if len(inputs) > 0 {
		last := inputs[len(inputs)-1]
		result, err = s.analyzer.Analyze(ctx, defect, last.Data, last.ContentType)
	} else {
		result, err = s.analyzer.Analyze(ctx, defect, nil, "")
	}
	if err != nil {
		return model.Analysis{}, err
	}
	result.DefectID = defectID
	result.PhotoID = 0
	if result.Recommendations == nil {
		result.Recommendations = make([]string, 0)
	}
	return s.repository.SaveAnalysis(ctx, result)
}

func (s *DefectService) LatestAnalysis(ctx context.Context, defectID int) (*model.Analysis, error) {
	if defectID <= 0 {
		return nil, ErrNotFound
	}
	return s.repository.LatestAnalysis(ctx, defectID)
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
	case "Open", "In progress", "Resolved":
		return true
	default:
		return false
	}
}
