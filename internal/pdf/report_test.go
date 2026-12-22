package pdf

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"siteinspect/internal/model"
)

func assertValidPDFStructure(t *testing.T, data []byte) {
	t.Helper()
	if !bytes.HasPrefix(data, []byte("%PDF-1.4\n")) {
		t.Fatalf("missing %%PDF-1.4 header, got prefix %q", string(data[:min(20, len(data))]))
	}
	if !bytes.HasSuffix(data, []byte("%%EOF\n")) {
		t.Fatalf("missing %%%%EOF trailer, got suffix %q", string(data[max(0, len(data)-20):]))
	}

	s := string(data)
	startxrefIdx := strings.LastIndex(s, "startxref\n")
	if startxrefIdx < 0 {
		t.Fatal("missing startxref")
	}
	rest := strings.TrimSpace(s[startxrefIdx+len("startxref\n"):])
	lines := strings.Split(rest, "\n")
	if len(lines) < 2 {
		t.Fatalf("malformed startxref section: %q", rest)
	}
	xrefOffset, err := strconv.Atoi(strings.TrimSpace(lines[0]))
	if err != nil || xrefOffset <= 0 || xrefOffset >= startxrefIdx {
		t.Fatalf("invalid xref offset %q: %v", lines[0], err)
	}
	if !strings.HasPrefix(s[xrefOffset:], "xref\n") {
		t.Fatalf("startxref offset %d does not point to xref table (got %q)", xrefOffset, s[xrefOffset:min(len(s), xrefOffset+20)])
	}

	// Verify every active xref entry points to the exact "<id> 0 obj" offset.
	xrefBlock := s[xrefOffset:startxrefIdx]
	entryRe := regexp.MustCompile(`(?m)^(\d{10}) (\d{5}) ([fn]) $`)
	matches := entryRe.FindAllStringSubmatch(xrefBlock, -1)
	if len(matches) < 8 {
		t.Fatalf("expected at least 8 xref entries, got %d", len(matches))
	}
	for id, m := range matches {
		if id == 0 {
			if m[3] != "f" || m[1] != "0000000000" {
				t.Fatalf("xref entry 0 = %v, want free 0000000000", m)
			}
			continue
		}
		off, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatalf("bad xref offset %q: %v", m[1], err)
		}
		wantObjHeader := fmt.Sprintf("%d 0 obj\n", id)
		if !strings.HasPrefix(s[off:], wantObjHeader) {
			t.Fatalf("xref entry %d offset %d points to %q, want %q", id, off, s[off:min(len(s), off+20)], wantObjHeader)
		}
	}
}

func TestGenerateEmptyReport(t *testing.T) {
	data, err := Generate(Report{
		ProjectName:     "Harbor Tower",
		ProjectCode:     "HT-01",
		ProjectLocation: "Waterfront",
		PreparedBy:      "Alex Admin",
		GeneratedAt:     "2026-12-23 00:00 UTC",
		FilterSummary:   "Status: Open",
		Summary:         model.Summary{},
		Defects:         nil,
	})
	if err != nil {
		t.Fatalf("Generate empty report: %v", err)
	}
	assertValidPDFStructure(t, data)

	s := string(data)
	for _, want := range []string{
		"/Type /Page ",
		"(Harbor Tower)",
		"(HT-01)",
		"(No defects match the selected filters.)",
		"(Page 1 of 1)",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("empty PDF missing %q", want)
		}
	}
	if got := strings.Count(s, "/Type /Page "); got != 1 {
		t.Fatalf("page count = %d, want 1", got)
	}
}

func TestGenerateMultiPageReportAndSpecialChars(t *testing.T) {
	items := make([]DefectItem, 0, 25)
	for i := 1; i <= 25; i++ {
		status := "Open"
		priority := "Medium"
		overdue := false
		if i%4 == 0 {
			status = "Resolved"
			priority = "Low"
		} else if i%3 == 0 {
			status = "Ready for review"
			priority = "High"
			overdue = true
		} else if i%2 == 0 {
			status = "In progress"
		}
		title := fmt.Sprintf("Defect item %d — crack (zone %d) \\ check", i, i)
		desc := "Inspect joint \u2014 verify \u201Cseal\u201D & \u2018anchors\u2019 \u2013 re-check (north) \\ slab.\nSecond line with middot \u00B7 detail and extra description text to exercise line wrapping cleanly across the A4 page width."
		items = append(items, DefectItem{
			Defect: model.Defect{
				ID:          i,
				Title:       title,
				Location:    fmt.Sprintf("Level %02d · Grid A%d", (i%5)+1, i),
				Category:    "Structural",
				Priority:    priority,
				Status:      status,
				Assignee:    "Bob Builder",
				DueDate:     "2026-11-30",
				PhotoCount:  2,
				Overdue:     overdue,
				Description: desc,
			},
			FloorPlanName: "Ground Floor Plan",
			NotesCount:    3,
		})
	}

	data, err := Generate(Report{
		ProjectName:     "North Campus — Phase 2",
		ProjectCode:     "NC-02",
		ProjectLocation: "Block B",
		PreparedBy:      "Alex Admin",
		GeneratedAt:     "2026-12-23 01:00 UTC",
		FilterSummary:   "All defects",
		Summary: model.Summary{
			Total:          25,
			Open:           7,
			InProgress:     6,
			ReadyForReview: 6,
			Resolved:       6,
			HighOpen:       6,
			Overdue:        6,
		},
		Defects: items,
	})
	if err != nil {
		t.Fatalf("Generate multi-page report: %v", err)
	}
	assertValidPDFStructure(t, data)

	s := string(data)
	pageCount := strings.Count(s, "/Type /Page ")
	if pageCount < 3 {
		t.Fatalf("expected multi-page PDF (>= 3 pages) for 25 rich defects, got %d pages", pageCount)
	}

	// Verify escaping of parentheses and backslashes, plus transliteration of em-dash.
	for _, want := range []string{
		"(North Campus -- Phase 2)",
		`Defect item 1 -- crack \(zone 1\) \\ check`,
		"(OVERDUE)",
		"(Ready for review)",
		fmt.Sprintf("(Page 1 of %d)", pageCount),
		fmt.Sprintf("(Page %d of %d)", pageCount, pageCount),
		"(Defect register \\(continued\\))",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("multi-page PDF missing %q", want)
		}
	}

	// Ensure no unescaped control chars or raw UTF-8 em-dash leaked into content streams.
	if strings.Contains(s, "\u2014") || strings.Contains(s, "\u2013") || strings.Contains(s, "\u201C") {
		t.Fatalf("unexpected untransliterated Unicode punctuation in PDF output")
	}
}

func makeTestPNG(t *testing.T, w, h int, transparent bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := uint8(255)
			if transparent && (x+y)%2 == 0 {
				a = 0
			}
			img.SetNRGBA(x, y, color.NRGBA{R: 30, G: 90, B: 200, A: a})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func makeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 210, G: 80, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestGenerateWithFloorPlansPhotosAndUnsupportedFormats(t *testing.T) {
	planPNG := makeTestPNG(t, 1200, 600, true)
	photoJPEG := makeTestJPEG(t, 640, 480)
	photoPNG := makeTestPNG(t, 320, 240, true)
	fakeWebP := []byte("RIFF\x00\x00\x00\x00WEBPVP8 ")

	d1 := model.Defect{
		ID:            1,
		Title:         "Cracked slab edge",
		Location:      "Level 01",
		Category:      "Structural",
		Priority:      "High",
		Status:        "Open",
		PhotoCount:    6,
		FloorPlanID:   10,
		PinX:          0.25,
		PinY:          0.75,
		Description:   "Inspect expansion joint.",
	}
	d2 := model.Defect{
		ID:            2,
		Title:         "Damaged gasket",
		Location:      "Level 01",
		Category:      "Plumbing",
		Priority:      "Medium",
		Status:        "Resolved",
		PhotoCount:    1,
		FloorPlanID:   10,
		PinX:          0.80,
		PinY:          0.20,
		Description:   "Replaced seal.",
	}

	data, err := Generate(Report{
		ProjectName:   "Harbor Tower",
		ProjectCode:   "HT-01",
		GeneratedAt:   "2026-12-23 10:00 UTC",
		FilterSummary: "All defects",
		Summary: model.Summary{
			Total:    2,
			Open:     1,
			Resolved: 1,
			HighOpen: 1,
		},
		FloorPlans: []FloorPlanSection{
			{
				Name:      "Level 01 Plan",
				Level:     "L1",
				ImageData: planPNG,
				Pins:      []model.Defect{d1, d2},
			},
			{
				Name:      "Corrupt WebP Plan",
				Level:     "L2",
				ImageData: fakeWebP,
				Pins:      []model.Defect{d1},
			},
		},
		Defects: []DefectItem{
			{
				Defect:        d1,
				FloorPlanName: "Level 01 Plan",
				NotesCount:    1,
				Photos: []EmbeddedImage{
					{Caption: "p1.jpg", Data: photoJPEG},
					{Caption: "p2.png", Data: photoPNG},
					{Caption: "p3.jpg", Data: photoJPEG},
					{Caption: "p4.png", Data: photoPNG},
					{Caption: "p5.jpg", Data: photoJPEG},
					{Caption: "p6.png", Data: photoPNG},
				},
			},
			{
				Defect:        d2,
				FloorPlanName: "Level 01 Plan",
				Photos: []EmbeddedImage{
					{Caption: "corrupt.webp", Data: fakeWebP},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("Generate with images failed: %v", err)
	}
	assertValidPDFStructure(t, data)

	s := string(data)
	for _, want := range []string{
		"/Subtype /Image",
		"/Filter /DCTDecode",
		"/ColorSpace /DeviceRGB",
		"/BitsPerComponent 8",
		"/XObject <<",
		"/Im1 Do",
		"/Im5 Do",
		"/Width 1100 /Height 550",
		"/Width 480 /Height 360",
		"(PINNED FLOOR PLANS)",
		"(Level 01 Plan)",
		"(L1)",
		"(2 pinned defects)",
		"(DEFECT REGISTER)",
		`\(+2 more\)`,
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("image PDF missing %q", want)
		}
	}
	if strings.Contains(s, "/Im6") {
		t.Fatalf("unexpected /Im6 XObject: defect photos should be capped at 4 and invalid WebP skipped")
	}
	if strings.Contains(s, "Corrupt WebP Plan") {
		t.Fatalf("corrupt WebP floor plan should have been skipped")
	}
}
