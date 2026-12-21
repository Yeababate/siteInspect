package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"siteinspect/internal/model"
)

var validCategories = map[string]bool{
	"General":    true,
	"Structural": true,
	"Electrical": true,
	"Plumbing":   true,
	"HVAC":       true,
	"Finishing":  true,
	"Safety":     true,
}

var validPriorities = map[string]bool{
	"Low":    true,
	"Medium": true,
	"High":   true,
}

var validSeverities = map[string]bool{
	"None":     true,
	"Hairline": true,
	"Moderate": true,
	"Severe":   true,
}

func makeCrackedConcretePNG(t *testing.T) []byte {
	t.Helper()
	const w, h = 160, 160
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	// Uniform light gray concrete background.
	bg := color.RGBA{R: 205, G: 205, B: 205, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, bg)
		}
	}

	// Draw a jagged dark crack line spanning across the image plus a secondary branch.
	crack := color.RGBA{R: 20, G: 20, B: 20, A: 255}
	y := 48
	for x := 10; x < 150; x++ {
		switch x % 7 {
		case 0, 1:
			y++
		case 3:
			y--
		case 5:
			y++
		}
		if y < 10 {
			y = 10
		}
		if y > h-12 {
			y = h - 12
		}
		for dy := -1; dy <= 1; dy++ {
			img.SetRGBA(x, y+dy, crack)
		}
		// Secondary branching crack from midpoint.
		if x >= 60 && x <= 125 {
			by := y - (x-60)/2
			if by >= 8 && by < h-8 {
				img.SetRGBA(x, by, crack)
				img.SetRGBA(x, by+1, crack)
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode cracked concrete png: %v", err)
	}
	return buf.Bytes()
}

func makeUniformGrayPNG(t *testing.T) []byte {
	t.Helper()
	const w, h = 160, 160
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{R: 185, G: 185, B: 185, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, bg)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode uniform gray png: %v", err)
	}
	return buf.Bytes()
}

func TestLocalCVDetectsSyntheticConcreteCrack(t *testing.T) {
	analyzer := New("", "")
	pngBytes := makeCrackedConcretePNG(t)

	res, err := analyzer.Analyze(context.Background(), model.Defect{
		Title:       "Concrete surface observation",
		Location:    "Basement column B4",
		Description: "Visible dark line on wall face",
		Category:    "General",
		Priority:    "Medium",
	}, pngBytes, "image/png")
	if err != nil {
		t.Fatalf("Analyze cracked concrete PNG: %v", err)
	}

	if res.Engine != "local-cv" {
		t.Fatalf("Engine = %q, want local-cv", res.Engine)
	}
	if !res.CrackDetected {
		t.Fatalf("expected CrackDetected=true, got %+v", res)
	}
	if !validSeverities[res.Severity] || res.Severity == "None" {
		t.Fatalf("Severity = %q, want non-None valid severity", res.Severity)
	}
	if res.Confidence <= 0 || res.Confidence > 1 {
		t.Fatalf("Confidence = %v, want (0, 1]", res.Confidence)
	}
	if res.CrackCoveragePct <= 0 {
		t.Fatalf("CrackCoveragePct = %v, want > 0", res.CrackCoveragePct)
	}
	if len(res.Recommendations) < 3 {
		t.Fatalf("len(Recommendations) = %d, want >= 3 (%v)", len(res.Recommendations), res.Recommendations)
	}
	if !validCategories[res.SuggestedCategory] {
		t.Fatalf("invalid SuggestedCategory %q", res.SuggestedCategory)
	}
	if !validPriorities[res.SuggestedPriority] {
		t.Fatalf("invalid SuggestedPriority %q", res.SuggestedPriority)
	}
	if res.Summary == "" {
		t.Fatalf("expected non-empty Summary")
	}
}

func TestLocalCVUniformSmoothGrayNoCrack(t *testing.T) {
	analyzer := New("", "")
	pngBytes := makeUniformGrayPNG(t)

	res, err := analyzer.Analyze(context.Background(), model.Defect{
		Title:       "Painted corridor wall",
		Location:    "Level 01 hallway",
		Description: "Routine finish check",
		Category:    "Finishing",
		Priority:    "Low",
	}, pngBytes, "image/png")
	if err != nil {
		t.Fatalf("Analyze uniform gray PNG: %v", err)
	}

	if res.Engine != "local-cv" {
		t.Fatalf("Engine = %q, want local-cv", res.Engine)
	}
	if res.CrackDetected {
		t.Fatalf("expected CrackDetected=false for uniform gray PNG, got %+v", res)
	}
	if res.Severity != "None" {
		t.Fatalf("Severity = %q, want None", res.Severity)
	}
	if !validCategories[res.SuggestedCategory] || !validPriorities[res.SuggestedPriority] {
		t.Fatalf("invalid suggestions: category=%q priority=%q", res.SuggestedCategory, res.SuggestedPriority)
	}
	if len(res.Recommendations) == 0 {
		t.Fatalf("expected non-empty Recommendations")
	}
}

func TestTextOnlyKeywordAnalysis(t *testing.T) {
	analyzer := New("", "")
	ctx := context.Background()

	cases := []struct {
		name           string
		defect         model.Defect
		wantCategory   string
		wantPriority   string
		wantSafetyFlag bool
	}{
		{
			name: "electrical spark hazard",
			defect: model.Defect{
				Title:       "Electrical spark at distribution panel",
				Location:    "Switchgear room",
				Description: "Exposed live wiring arcing near main breaker",
				Category:    "General",
				Priority:    "Medium",
			},
			wantCategory:   "Electrical",
			wantPriority:   "High",
			wantSafetyFlag: true,
		},
		{
			name: "water leak plumbing",
			defect: model.Defect{
				Title:       "Active water leak under riser pipe",
				Location:    "Mechanical room B1",
				Description: "Steady dripping from flange joint pooling on floor",
				Category:    "General",
				Priority:    "Low",
			},
			wantCategory:   "Plumbing",
			wantPriority:   "",
			wantSafetyFlag: false,
		},
		{
			name: "structural beam crack",
			defect: model.Defect{
				Title:       "Structural beam crack",
				Location:    "Level 03 grid C4",
				Description: "Deep fracture across load-bearing concrete beam",
				Category:    "General",
				Priority:    "Medium",
			},
			wantCategory:   "Structural",
			wantPriority:   "High",
			wantSafetyFlag: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := analyzer.Analyze(ctx, tc.defect, nil, "")
			if err != nil {
				t.Fatalf("Analyze text-only: %v", err)
			}
			if res.Engine != "local-cv" {
				t.Fatalf("Engine = %q, want local-cv", res.Engine)
			}
			if res.SuggestedCategory != tc.wantCategory {
				t.Fatalf("SuggestedCategory = %q, want %q", res.SuggestedCategory, tc.wantCategory)
			}
			if !validPriorities[res.SuggestedPriority] {
				t.Fatalf("invalid SuggestedPriority %q", res.SuggestedPriority)
			}
			if tc.wantPriority != "" && res.SuggestedPriority != tc.wantPriority {
				t.Fatalf("SuggestedPriority = %q, want %q", res.SuggestedPriority, tc.wantPriority)
			}
			if tc.wantSafetyFlag && !res.SafetyFlag {
				t.Fatalf("expected SafetyFlag=true for %s, got %+v", tc.name, res)
			}
			if len(res.Recommendations) == 0 {
				t.Fatalf("expected non-empty Recommendations")
			}
			if res.Summary == "" {
				t.Fatalf("expected non-empty Summary")
			}
		})
	}
}

func TestWebPFallbackDoesNotError(t *testing.T) {
	analyzer := New("", "")
	webpBytes := []byte{'R', 'I', 'F', 'F', 0x24, 0x00, 0x00, 0x00, 'W', 'E', 'B', 'P', 'V', 'P', '8', ' '}

	res, err := analyzer.Analyze(context.Background(), model.Defect{
		Title:       "Damp ceiling near HVAC duct",
		Location:    "Level 02 office",
		Description: "Condensation staining around supply vent",
		Category:    "General",
		Priority:    "Medium",
	}, webpBytes, "image/webp")
	if err != nil {
		t.Fatalf("Analyze WebP fallback returned error: %v", err)
	}
	if res.Engine != "local-cv" {
		t.Fatalf("Engine = %q, want local-cv", res.Engine)
	}
	if !validCategories[res.SuggestedCategory] {
		t.Fatalf("invalid SuggestedCategory %q", res.SuggestedCategory)
	}
	if !validPriorities[res.SuggestedPriority] {
		t.Fatalf("invalid SuggestedPriority %q", res.SuggestedPriority)
	}
	if !validSeverities[res.Severity] {
		t.Fatalf("invalid Severity %q", res.Severity)
	}
	if len(res.Recommendations) == 0 {
		t.Fatalf("expected non-empty Recommendations")
	}
	if res.Summary == "" {
		t.Fatalf("expected non-empty Summary")
	}
}

func makeVividLogoPNG(t *testing.T) []byte {
	t.Helper()
	const w, h = 160, 160
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	bg := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, bg)
		}
	}

	// Bold red and blue geometric logo bars on a white background.
	red := color.RGBA{R: 225, G: 25, B: 25, A: 255}
	blue := color.RGBA{R: 20, G: 75, B: 220, A: 255}
	for y := 30; y < 80; y++ {
		for x := 25; x < 135; x++ {
			img.SetRGBA(x, y, red)
		}
	}
	for y := 90; y < 130; y++ {
		for x := 40; x < 120; x++ {
			img.SetRGBA(x, y, blue)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode vivid logo png: %v", err)
	}
	return buf.Bytes()
}

func makeMonochromeLogoPNG(t *testing.T) []byte {
	t.Helper()
	const w, h = 160, 160
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	bg := color.RGBA{R: 252, G: 252, B: 252, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, bg)
		}
	}

	// Heavy solid black emblem (>20% area) on a flat white background.
	ink := color.RGBA{R: 15, G: 15, B: 15, A: 255}
	for y := 24; y < 136; y++ {
		for x := 24; x < 136; x++ {
			if y < 48 || y >= 112 || x < 48 || x >= 112 {
				img.SetRGBA(x, y, ink)
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode monochrome logo png: %v", err)
	}
	return buf.Bytes()
}

func makeDarkWingedLogoJPEG(t *testing.T) []byte {
	t.Helper()
	const w, h = 240, 150
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	// Pitch-black background with a small (~6% area) dark-gray winged emblem,
	// matching the Van Halen logo failure mode after JPEG compression.
	bg := color.RGBA{R: 0, G: 0, B: 0, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, bg)
		}
	}
	metal := color.RGBA{R: 58, G: 58, B: 58, A: 255}
	// Three horizontal wing bars on left and right.
	for _, barY := range []int{44, 52, 60} {
		for y := barY; y < barY+4; y++ {
			for x := 56; x < 96; x++ {
				img.SetRGBA(x, y, metal)
			}
			for x := 144; x < 184; x++ {
				img.SetRGBA(x, y, metal)
			}
		}
	}
	// Central V/H chevron strokes.
	for i := 0; i < 54; i++ {
		y := 44 + i
		lx := 98 + i/3
		rx := 142 - i/3
		for dx := 0; dx < 5; dx++ {
			img.SetRGBA(lx+dx, y, metal)
			img.SetRGBA(rx-dx, y, metal)
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 75}); err != nil {
		t.Fatalf("encode dark winged logo jpeg: %v", err)
	}
	return buf.Bytes()
}

func makeWhiteBgMonochromeLogoJPEG(t *testing.T) []byte {
	t.Helper()
	const w, h = 240, 160
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	bg := color.RGBA{R: 250, G: 250, B: 250, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, bg)
		}
	}
	// Bold black geometric emblem (~8% area) on pure white, JPEG compressed.
	ink := color.RGBA{R: 18, G: 18, B: 18, A: 255}
	for y := 48; y < 112; y++ {
		for x := 60; x < 180; x++ {
			if (y >= 48 && y < 60) || (y >= 100 && y < 112) || (x >= 112 && x < 128) {
				img.SetRGBA(x, y, ink)
			}
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 70}); err != nil {
		t.Fatalf("encode white bg monochrome logo jpeg: %v", err)
	}
	return buf.Bytes()
}

func makeGrayBgThickLogoJPEG(t *testing.T) []byte {
	t.Helper()
	const w, h = 240, 160
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	bg := color.RGBA{R: 185, G: 185, B: 185, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, bg)
		}
	}
	// Thick solid shaded metallic emblem on a flat mid-tone gray background.
	for y := 38; y < 122; y++ {
		for x := 44; x < 196; x++ {
			if y < 56 || y >= 104 || x < 64 || x >= 176 {
				shade := uint8(20 + ((y - 38) / 3))
				img.SetRGBA(x, y, color.RGBA{R: shade, G: shade, B: shade, A: 255})
			}
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 75}); err != nil {
		t.Fatalf("encode gray bg thick logo jpeg: %v", err)
	}
	return buf.Bytes()
}

func makeTexturedWallBase(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	// Deterministic fine concrete/plaster micro-texture (lum ~ 190..230).
	var seed uint32 = 0x12345678
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			seed = seed*1664525 + 1013904223
			grain := int((seed >> 24) % 35)
			v := uint8(192 + grain)
			img.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	return img
}

func makeTexturedCrackedWallJPEG(t *testing.T) []byte {
	t.Helper()
	const w, h = 220, 180
	img := makeTexturedWallBase(w, h)

	// Jagged thin 2-3px dark crack traversing diagonally across the textured wall.
	crack := color.RGBA{R: 22, G: 22, B: 22, A: 255}
	x := 64
	for y := 4; y < h-4; y++ {
		switch y % 6 {
		case 0, 2:
			x++
		case 4:
			if y%12 == 4 {
				x--
			}
		}
		if x < 10 {
			x = 10
		}
		if x > w-10 {
			x = w - 10
		}
		img.SetRGBA(x, y, crack)
		img.SetRGBA(x+1, y, crack)
		if y%3 != 0 {
			img.SetRGBA(x-1, y, color.RGBA{R: 55, G: 55, B: 55, A: 255})
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode textured cracked wall jpeg: %v", err)
	}
	return buf.Bytes()
}

func makeTexturedWallWithSolidBlobJPEG(t *testing.T) []byte {
	t.Helper()
	const w, h = 220, 180
	img := makeTexturedWallBase(w, h)

	// Thick solid dark 32x32 square block on a textured concrete wall (not a crack filament).
	dark := color.RGBA{R: 20, G: 20, B: 20, A: 255}
	for y := 70; y < 102; y++ {
		for x := 90; x < 122; x++ {
			img.SetRGBA(x, y, dark)
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode textured wall with solid blob jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestLocalCVRejectsGraphicLogoFalsePositive(t *testing.T) {
	analyzer := New("", "")
	cases := []struct {
		name        string
		data        []byte
		contentType string
	}{
		{name: "vivid colored logo", data: makeVividLogoPNG(t), contentType: "image/png"},
		{name: "bold monochrome logo", data: makeMonochromeLogoPNG(t), contentType: "image/png"},
		{name: "jpeg dark-bg winged metallic logo", data: makeDarkWingedLogoJPEG(t), contentType: "image/jpeg"},
		{name: "jpeg white-bg monochrome logo", data: makeWhiteBgMonochromeLogoJPEG(t), contentType: "image/jpeg"},
		{name: "jpeg gray-bg thick metallic logo", data: makeGrayBgThickLogoJPEG(t), contentType: "image/jpeg"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := analyzer.Analyze(context.Background(), model.Defect{
				Title:       "Concrete crack test upload",
				Location:    "Level 02 lobby",
				Description: "Uploaded graphic logo by mistake",
				Category:    "General",
				Priority:    "Medium",
			}, tc.data, tc.contentType)
			if err != nil {
				t.Fatalf("Analyze %s: %v", tc.name, err)
			}
			if res.Engine != "local-cv" {
				t.Fatalf("Engine = %q, want local-cv", res.Engine)
			}
			if res.CrackDetected {
				t.Fatalf("expected CrackDetected=false for %s, got %+v", tc.name, res)
			}
			if res.Severity != "None" {
				t.Fatalf("Severity = %q, want None", res.Severity)
			}
			if res.Confidence != 0.15 {
				t.Fatalf("Confidence = %v, want 0.15", res.Confidence)
			}
			if res.CrackCoveragePct != 0 {
				t.Fatalf("CrackCoveragePct = %v, want 0", res.CrackCoveragePct)
			}
			if res.Pattern != "Non-construction / Graphic image" {
				t.Fatalf("Pattern = %q, want Non-construction / Graphic image", res.Pattern)
			}
			if res.SafetyFlag {
				t.Fatalf("expected SafetyFlag=false for graphic logo")
			}
			if !strings.Contains(res.Summary, "GEMINI_API_KEY") {
				t.Fatalf("Summary %q should recommend GEMINI_API_KEY", res.Summary)
			}
			if len(res.Recommendations) == 0 {
				t.Fatalf("expected non-empty Recommendations")
			}
		})
	}
}

func TestLocalCVTexturedWallCrackVsSolidBlob(t *testing.T) {
	analyzer := New("", "")

	t.Run("textured wall with thin crack filament", func(t *testing.T) {
		res, err := analyzer.Analyze(context.Background(), model.Defect{
			Title:       "Diagonal plaster crack",
			Location:    "Exterior stairwell",
			Description: "Vertical to diagonal fissure in stucco wall",
			Category:    "General",
			Priority:    "Medium",
		}, makeTexturedCrackedWallJPEG(t), "image/jpeg")
		if err != nil {
			t.Fatalf("Analyze textured cracked wall: %v", err)
		}
		if !res.CrackDetected {
			t.Fatalf("expected CrackDetected=true for textured cracked wall, got %+v", res)
		}
		if !validSeverities[res.Severity] || res.Severity == "None" {
			t.Fatalf("Severity = %q, want non-None severity", res.Severity)
		}
		if res.Confidence < 0.55 || res.Confidence > 0.95 {
			t.Fatalf("Confidence = %v, want calibrated value in [0.55, 0.95]", res.Confidence)
		}
		if res.CrackCoveragePct <= 0 {
			t.Fatalf("CrackCoveragePct = %v, want > 0", res.CrackCoveragePct)
		}
	})

	t.Run("textured wall with thick solid dark blob", func(t *testing.T) {
		res, err := analyzer.Analyze(context.Background(), model.Defect{
			Title:       "Wall surface check",
			Location:    "Utility room",
			Description: "Dark patch on concrete wall",
			Category:    "General",
			Priority:    "Low",
		}, makeTexturedWallWithSolidBlobJPEG(t), "image/jpeg")
		if err != nil {
			t.Fatalf("Analyze textured wall with solid blob: %v", err)
		}
		if res.CrackDetected {
			t.Fatalf("expected CrackDetected=false for thick solid dark blob, got %+v", res)
		}
		if res.Severity != "None" {
			t.Fatalf("Severity = %q, want None", res.Severity)
		}
	})
}

func TestDefaultGeminiModelAndHardenedPrompt(t *testing.T) {
	a := New("dummy-key", "")
	h, ok := a.(*hybridAnalyzer)
	if !ok {
		t.Fatalf("expected *hybridAnalyzer when apiKey is set, got %T", a)
	}
	if h.modelName != "gemini-2.5-pro" {
		t.Fatalf("default modelName = %q, want gemini-2.5-pro", h.modelName)
	}

	prompt := buildGeminiPrompt(model.Defect{Title: "Wall check"}, true)
	for _, want := range []string{"Non-construction / Graphic image", "logo", "construction"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing expected guard text %q", want)
		}
	}
}

func TestNewWithConfigOllamaDefaults(t *testing.T) {
	t.Run("url without model defaults to gemma3:4b", func(t *testing.T) {
		a := NewWithConfig(Config{OllamaURL: "http://127.0.0.1:11434/"})
		h, ok := a.(*hybridAnalyzer)
		if !ok {
			t.Fatalf("expected *hybridAnalyzer, got %T", a)
		}
		if h.ollamaModel != "gemma3:4b" {
			t.Fatalf("ollamaModel = %q, want gemma3:4b", h.ollamaModel)
		}
		if h.ollamaURL != "http://127.0.0.1:11434" {
			t.Fatalf("ollamaURL = %q, want http://127.0.0.1:11434", h.ollamaURL)
		}
	})

	t.Run("model without url defaults to localhost", func(t *testing.T) {
		a := NewWithConfig(Config{OllamaModel: "qwen2.5vl:7b"})
		h, ok := a.(*hybridAnalyzer)
		if !ok {
			t.Fatalf("expected *hybridAnalyzer, got %T", a)
		}
		if h.ollamaURL != "http://127.0.0.1:11434" {
			t.Fatalf("ollamaURL = %q, want http://127.0.0.1:11434", h.ollamaURL)
		}
		if h.ollamaModel != "qwen2.5vl:7b" {
			t.Fatalf("ollamaModel = %q, want qwen2.5vl:7b", h.ollamaModel)
		}
	})

	t.Run("invalid ollama url falls back to local-cv", func(t *testing.T) {
		a := NewWithConfig(Config{OllamaURL: "ftp://127.0.0.1:11434", OllamaModel: "gemma3:4b"})
		if _, ok := a.(*localCVAnalyzer); !ok {
			t.Fatalf("expected *localCVAnalyzer for invalid url, got %T", a)
		}
	})
}

func TestOllamaVisionRequestPayloadAndSuccess(t *testing.T) {
	photoBytes := makeCrackedConcretePNG(t)
	wantB64 := base64.StdEncoding.EncodeToString(photoBytes)

	t.Run("with photo", func(t *testing.T) {
		var gotMethod, gotPath string
		var gotReq ollamaChatRequest

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod = r.Method
			gotPath = r.URL.Path
			if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			resp := map[string]any{
				"message": map[string]any{
					"role": "assistant",
					"content": `{
						"crack_detected": true,
						"severity": "Moderate",
						"confidence": 0.87,
						"crack_coverage_pct": 1.85,
						"pattern": "Linear / Structural",
						"suggested_category": "Structural",
						"suggested_priority": "High",
						"safety_flag": true,
						"safety_note": "Monitor beam for active shear cracking.",
						"summary": "Moderate linear structural crack detected across concrete column face.",
						"recommendations": [
							"Measure crack width with a comparator gauge.",
							"Install tell-tale crack monitors.",
							"Schedule structural engineer review prior to epoxy injection."
						]
					}`,
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		}))
		defer srv.Close()

		analyzer := NewWithConfig(Config{
			OllamaURL: srv.URL,
		})
		res, err := analyzer.Analyze(context.Background(), model.Defect{
			Title:       "Column crack",
			Location:    "Basement B2",
			Description: "Diagonal fissure on concrete column",
			Category:    "General",
			Priority:    "Medium",
		}, photoBytes, "image/png")
		if err != nil {
			t.Fatalf("Analyze via Ollama: %v", err)
		}

		if gotMethod != http.MethodPost || gotPath != "/api/chat" {
			t.Fatalf("request = %s %s, want POST /api/chat", gotMethod, gotPath)
		}
		if gotReq.Model != "gemma3:4b" {
			t.Fatalf("model = %q, want gemma3:4b", gotReq.Model)
		}
		if gotReq.Stream {
			t.Fatalf("stream = true, want false")
		}
		if gotReq.Format != "json" {
			t.Fatalf("format = %q, want json", gotReq.Format)
		}
		if len(gotReq.Messages) != 1 || gotReq.Messages[0].Role != "user" {
			t.Fatalf("unexpected messages: %+v", gotReq.Messages)
		}
		if len(gotReq.Messages[0].Images) != 1 || gotReq.Messages[0].Images[0] != wantB64 {
			t.Fatalf("expected 1 base64 image matching photoBytes, got %d images", len(gotReq.Messages[0].Images))
		}

		if res.Engine != "ollama:gemma3:4b" {
			t.Fatalf("Engine = %q, want ollama:gemma3:4b", res.Engine)
		}
		if !res.CrackDetected {
			t.Fatalf("expected CrackDetected=true, got %+v", res)
		}
		if res.Severity != "Moderate" {
			t.Fatalf("Severity = %q, want Moderate", res.Severity)
		}
		if res.Confidence != 0.87 {
			t.Fatalf("Confidence = %v, want 0.87", res.Confidence)
		}
		if res.CrackCoveragePct != 1.85 {
			t.Fatalf("CrackCoveragePct = %v, want 1.85", res.CrackCoveragePct)
		}
		if res.Pattern != "Linear / Structural" {
			t.Fatalf("Pattern = %q, want Linear / Structural", res.Pattern)
		}
		if res.SuggestedCategory != "Structural" || res.SuggestedPriority != "High" {
			t.Fatalf("suggestions = (%q, %q), want (Structural, High)", res.SuggestedCategory, res.SuggestedPriority)
		}
		if !res.SafetyFlag || res.SafetyNote == "" {
			t.Fatalf("expected SafetyFlag=true and non-empty SafetyNote, got %+v", res)
		}
		if len(res.Recommendations) != 3 {
			t.Fatalf("len(Recommendations) = %d, want 3", len(res.Recommendations))
		}
	})

	t.Run("text-only omits images", func(t *testing.T) {
		var rawPayload map[string]any

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := json.NewDecoder(r.Body).Decode(&rawPayload); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			resp := map[string]any{
				"message": map[string]any{
					"role": "assistant",
					"content": `{
						"crack_detected": false,
						"severity": "None",
						"confidence": 0.65,
						"crack_coverage_pct": 0,
						"pattern": "Surface Staining / Moisture",
						"suggested_category": "Plumbing",
						"suggested_priority": "Medium",
						"safety_flag": false,
						"safety_note": "",
						"summary": "Text-only assessment indicates likely pipe condensation or seepage.",
						"recommendations": [
							"Check substrate moisture levels.",
							"Inspect overhead supply piping.",
							"Dry area before re-finishing."
						]
					}`,
				},
			}
			_ = json.NewEncoder(w).Encode(resp)
		}))
		defer srv.Close()

		analyzer := NewWithConfig(Config{
			OllamaURL:   srv.URL,
			OllamaModel: "qwen2.5vl:7b",
		})
		res, err := analyzer.Analyze(context.Background(), model.Defect{
			Title:       "Damp ceiling spot",
			Location:    "Level 02 corridor",
			Description: "Water staining near riser shaft",
			Category:    "General",
			Priority:    "Low",
		}, nil, "")
		if err != nil {
			t.Fatalf("Analyze text-only via Ollama: %v", err)
		}

		msgs, ok := rawPayload["messages"].([]any)
		if !ok || len(msgs) != 1 {
			t.Fatalf("unexpected messages in raw payload: %+v", rawPayload)
		}
		msgMap, ok := msgs[0].(map[string]any)
		if !ok {
			t.Fatalf("unexpected message object: %T", msgs[0])
		}
		if _, hasImages := msgMap["images"]; hasImages {
			t.Fatalf("expected images field to be omitted for text-only request, got %+v", msgMap["images"])
		}
		if res.Engine != "ollama:qwen2.5vl:7b" {
			t.Fatalf("Engine = %q, want ollama:qwen2.5vl:7b", res.Engine)
		}
		if res.CrackDetected {
			t.Fatalf("expected CrackDetected=false for text-only")
		}
		if res.SuggestedCategory != "Plumbing" {
			t.Fatalf("SuggestedCategory = %q, want Plumbing", res.SuggestedCategory)
		}
	})
}

func TestOllamaVisionPreservesNonConstructionLogoResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"message": map[string]any{
				"role": "assistant",
				"content": `{
					"crack_detected": false,
					"severity": "None",
					"confidence": 0.05,
					"crack_coverage_pct": 0,
					"pattern": "Non-construction / Graphic image",
					"suggested_category": "General",
					"suggested_priority": "Low",
					"safety_flag": false,
					"safety_note": "",
					"summary": "The uploaded image appears to be a graphic logo rather than a construction surface.",
					"recommendations": [
						"Upload a real site inspection photograph of the building surface.",
						"Avoid uploading logos, icons, or screenshots.",
						"Include a scale reference when photographing structural defects."
					]
				}`,
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	analyzer := NewWithConfig(Config{
		OllamaURL:   srv.URL,
		OllamaModel: "gemma3:4b",
	})
	res, err := analyzer.Analyze(context.Background(), model.Defect{
		Title:       "Logo upload test",
		Location:    "Lobby",
		Description: "Accidental graphic upload",
		Category:    "General",
		Priority:    "Medium",
	}, makeVividLogoPNG(t), "image/png")
	if err != nil {
		t.Fatalf("Analyze logo via Ollama: %v", err)
	}
	if res.Engine != "ollama:gemma3:4b" {
		t.Fatalf("Engine = %q, want ollama:gemma3:4b", res.Engine)
	}
	if res.CrackDetected {
		t.Fatalf("expected CrackDetected=false, got %+v", res)
	}
	if res.Severity != "None" {
		t.Fatalf("Severity = %q, want None", res.Severity)
	}
	if res.Pattern != "Non-construction / Graphic image" {
		t.Fatalf("Pattern = %q, want Non-construction / Graphic image", res.Pattern)
	}
	if res.Confidence != 0.05 {
		t.Fatalf("Confidence = %v, want 0.05", res.Confidence)
	}
	if res.SafetyFlag {
		t.Fatalf("expected SafetyFlag=false")
	}
}

func TestOllamaVisionFallsBackToLocalCV(t *testing.T) {
	photoBytes := makeCrackedConcretePNG(t)

	t.Run("http 500 error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "model failed to load", http.StatusInternalServerError)
		}))
		defer srv.Close()

		analyzer := NewWithConfig(Config{
			OllamaURL:   srv.URL,
			OllamaModel: "gemma3:4b",
		})
		res, err := analyzer.Analyze(context.Background(), model.Defect{
			Title:       "Concrete crack",
			Location:    "Basement column B4",
			Description: "Visible dark line on wall face",
			Category:    "General",
			Priority:    "Medium",
		}, photoBytes, "image/png")
		if err != nil {
			t.Fatalf("Analyze on Ollama HTTP 500 returned error: %v", err)
		}
		if res.Engine != "local-cv" {
			t.Fatalf("Engine = %q, want local-cv fallback", res.Engine)
		}
		if !res.CrackDetected {
			t.Fatalf("expected local-cv fallback to detect synthetic crack, got %+v", res)
		}
	})

	t.Run("unreachable server", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		closedURL := srv.URL
		srv.Close()

		analyzer := NewWithConfig(Config{
			OllamaURL:   closedURL,
			OllamaModel: "gemma3:4b",
		})
		res, err := analyzer.Analyze(context.Background(), model.Defect{
			Title:       "Concrete crack",
			Location:    "Basement column B4",
			Description: "Visible dark line on wall face",
			Category:    "General",
			Priority:    "Medium",
		}, photoBytes, "image/png")
		if err != nil {
			t.Fatalf("Analyze on unreachable Ollama returned error: %v", err)
		}
		if res.Engine != "local-cv" {
			t.Fatalf("Engine = %q, want local-cv fallback", res.Engine)
		}
		if !res.CrackDetected {
			t.Fatalf("expected local-cv fallback to detect synthetic crack, got %+v", res)
		}
	})
}

func makeTexturedWallWithJaggedHoleJPEG(t *testing.T) []byte {
	t.Helper()
	const w, h = 220, 180
	img := makeTexturedWallBase(w, h)

	// Draw an irregular jagged dark wall cavity (~2.2% of image area) with rough broken edges
	// and shaded 3D interior depth (darker toward center, chipped plaster around rim).
	const cx, cy = 110, 90
	var seed uint32 = 0x9e3779b9
	for y := cy - 28; y <= cy+28; y++ {
		for x := cx - 28; x <= cx+28; x++ {
			dx := float64(x - cx)
			dy := float64(y - cy)
			dist := dx*dx + dy*dy
			// Deterministic angular jaggedness simulating chipped drywall/plaster edges.
			angleBucket := int(((dx + 30) * 3) + ((dy + 30) * 5))
			jag := float64((angleBucket*37)%11 - 5)
			radius := 15.0 + jag*0.9
			if dist <= radius*radius {
				seed = seed*1664525 + 1013904223
				depthRatio := dist / (radius * radius)
				lum := int(14.0 + depthRatio*55.0 + float64((seed>>24)%28))
				if lum > 110 {
					lum = 110
				}
				v := uint8(lum)
				img.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
			}
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 82}); err != nil {
		t.Fatalf("encode jagged wall hole jpeg: %v", err)
	}
	return buf.Bytes()
}

func makeCleanTileGroutGridJPEG(t *testing.T) []byte {
	t.Helper()
	const w, h = 200, 200
	img := makeTexturedWallBase(w, h)

	// Perfectly straight axis-aligned 2px tile grout grid (every 40px).
	grout := color.RGBA{R: 65, G: 65, B: 65, A: 255}
	for _, gx := range []int{40, 80, 120, 160} {
		for y := 0; y < h; y++ {
			img.SetRGBA(gx, y, grout)
			img.SetRGBA(gx+1, y, grout)
		}
	}
	for _, gy := range []int{40, 80, 120, 160} {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, gy, grout)
			img.SetRGBA(x, gy+1, grout)
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode tile grout grid jpeg: %v", err)
	}
	return buf.Bytes()
}

func makeSmoothShadowRampJPEG(t *testing.T) []byte {
	t.Helper()
	const w, h = 220, 180
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	// Textured wall with a smooth global diagonal illumination / shadow gradient ramp
	// from bright (225) to shadowed (85) across the frame — no sharp crack or localized stain.
	var seed uint32 = 0x517cc1b7
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			seed = seed*1664525 + 1013904223
			grain := int((seed>>24)%14) - 7
			tRatio := (float64(x)/float64(w)*0.75 + float64(y)/float64(h)*0.25)
			lum := int(225.0-140.0*tRatio) + grain
			if lum < 0 {
				lum = 0
			} else if lum > 255 {
				lum = 255
			}
			v := uint8(lum)
			img.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode smooth shadow ramp jpeg: %v", err)
	}
	return buf.Bytes()
}

func makeTexturedRustStainJPEG(t *testing.T) []byte {
	t.Helper()
	const w, h = 220, 180
	img := makeTexturedWallBase(w, h)

	// Textured reddish-brown rust/corrosion patch (~10% of image area) on concrete wall.
	var seed uint32 = 0x243f6a88
	const cx, cy = 112, 92
	for y := cy - 36; y <= cy+36; y++ {
		for x := cx - 44; x <= cx+44; x++ {
			dx := float64(x-cx) / 42.0
			dy := float64(y-cy) / 34.0
			d2 := dx*dx + dy*dy
			if d2 <= 1.0 {
				seed = seed*1664525 + 1013904223
				n := int((seed >> 24) % 24)
				// Warm rust hue (~20 deg), moderate saturation (~0.55), textured value.
				r := uint8(152 + n)
				g := uint8(82 + n/2)
				b := uint8(52 + n/3)
				img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode textured rust stain jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestLocalCVv2Upgrades(t *testing.T) {
	analyzer := New("", "")
	ctx := context.Background()

	t.Run("textured wall with jagged dark wall hole", func(t *testing.T) {
		res, err := analyzer.Analyze(ctx, model.Defect{
			Title:       "Wall damage observation",
			Location:    "Corridor B2",
			Description: "Surface defect reported by inspector",
			Category:    "General",
			Priority:    "Medium",
		}, makeTexturedWallWithJaggedHoleJPEG(t), "image/jpeg")
		if err != nil {
			t.Fatalf("Analyze jagged wall hole: %v", err)
		}
		if !res.CrackDetected {
			t.Fatalf("expected CrackDetected=true for jagged wall hole, got %+v", res)
		}
		if res.Pattern != "Hole / Spalling / Impact Damage" {
			t.Fatalf("Pattern = %q, want Hole / Spalling / Impact Damage", res.Pattern)
		}
		if res.Severity != "Moderate" && res.Severity != "Severe" {
			t.Fatalf("Severity = %q, want Moderate or Severe", res.Severity)
		}
		if res.SuggestedCategory != "Structural" && res.SuggestedCategory != "Finishing" {
			t.Fatalf("SuggestedCategory = %q, want Structural or Finishing", res.SuggestedCategory)
		}
		if res.Confidence < 0.55 || res.Confidence > 0.95 {
			t.Fatalf("Confidence = %v, want calibrated value in [0.55, 0.95]", res.Confidence)
		}
		if res.CrackCoveragePct <= 0 {
			t.Fatalf("CrackCoveragePct = %v, want > 0", res.CrackCoveragePct)
		}
		if len(res.Recommendations) < 3 {
			t.Fatalf("expected >= 3 hole remediation recommendations, got %v", res.Recommendations)
		}
	})

	t.Run("clean straight tile-grout grid rejected", func(t *testing.T) {
		res, err := analyzer.Analyze(ctx, model.Defect{
			Title:       "Tiled wall inspection",
			Location:    "Restroom L2",
			Description: "Routine tile joint check",
			Category:    "Finishing",
			Priority:    "Low",
		}, makeCleanTileGroutGridJPEG(t), "image/jpeg")
		if err != nil {
			t.Fatalf("Analyze tile grout grid: %v", err)
		}
		if res.CrackDetected {
			t.Fatalf("expected CrackDetected=false for clean straight tile-grout grid, got %+v", res)
		}
		if res.Severity != "None" {
			t.Fatalf("Severity = %q, want None", res.Severity)
		}
	})

	t.Run("smooth shadow gradient ramp rejected", func(t *testing.T) {
		res, err := analyzer.Analyze(ctx, model.Defect{
			Title:       "Shaded corridor wall",
			Location:    "Stairwell A",
			Description: "Afternoon shadow across wall",
			Category:    "General",
			Priority:    "Low",
		}, makeSmoothShadowRampJPEG(t), "image/jpeg")
		if err != nil {
			t.Fatalf("Analyze smooth shadow ramp: %v", err)
		}
		if res.CrackDetected {
			t.Fatalf("expected CrackDetected=false for smooth shadow gradient ramp, got %+v", res)
		}
		if res.Pattern != "No obvious cracking" {
			t.Fatalf("Pattern = %q, want No obvious cracking", res.Pattern)
		}
	})

	t.Run("textured surface with rust stain patch", func(t *testing.T) {
		res, err := analyzer.Analyze(ctx, model.Defect{
			Title:       "Wall discoloration check",
			Location:    "Parking deck P1",
			Description: "Discolored patch near anchor plate",
			Category:    "General",
			Priority:    "Medium",
		}, makeTexturedRustStainJPEG(t), "image/jpeg")
		if err != nil {
			t.Fatalf("Analyze textured rust stain: %v", err)
		}
		if res.CrackDetected {
			t.Fatalf("expected CrackDetected=false for rust stain patch, got %+v", res)
		}
		if res.Pattern != "Surface Staining / Moisture" {
			t.Fatalf("Pattern = %q, want Surface Staining / Moisture", res.Pattern)
		}
		if !strings.Contains(strings.ToLower(res.Summary), "rust") && !strings.Contains(strings.ToLower(res.Summary), "corrosion") {
			t.Fatalf("Summary %q should mention rust/corrosion treatment", res.Summary)
		}
		if len(res.Recommendations) < 3 {
			t.Fatalf("expected >= 3 rust remediation recommendations, got %v", res.Recommendations)
		}
	})
}
