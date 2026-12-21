package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"siteinspect/internal/model"
)

const (
	defaultGeminiModel = "gemini-2.5-pro"
	geminiTimeout      = 15 * time.Second
	defaultOllamaURL   = "http://127.0.0.1:11434"
	defaultOllamaModel = "gemma3:4b"
	ollamaTimeout      = 120 * time.Second
	maxAnalysisDim     = 256
	maxMultiPhotos     = 4
)

// PhotoInput holds raw image bytes and validated MIME type for multi-angle analysis.
type PhotoInput struct {
	Data        []byte
	ContentType string
}

// MultiPhotoAnalyzer is an optional extension of Analyzer supporting multiple
// photos of the same defect taken from different angles.
type MultiPhotoAnalyzer interface {
	AnalyzePhotos(ctx context.Context, defect model.Defect, photos []PhotoInput) (model.Analysis, error)
}

// Config configures optional vision AI providers for the Analyzer.
type Config struct {
	GeminiAPIKey string
	GeminiModel  string
	OllamaURL    string
	OllamaModel  string
}

// Analyzer evaluates a defect and optional photo to detect surface cracking
// and generate trade-specific remediation recommendations.
type Analyzer interface {
	Analyze(ctx context.Context, defect model.Defect, photoData []byte, contentType string) (model.Analysis, error)
}

// New returns an Analyzer backed by the pure-Go offline local-cv engine,
// optionally attempting Gemini Vision first when apiKey is non-empty.
func New(apiKey, modelName string) Analyzer {
	return NewWithConfig(Config{
		GeminiAPIKey: apiKey,
		GeminiModel:  modelName,
	})
}

// NewWithConfig returns an Analyzer that attempts Gemini Vision (if configured),
// then Ollama Vision (if configured with a valid http/https URL), and falls back
// to the pure-Go offline local-cv engine.
func NewWithConfig(cfg Config) Analyzer {
	apiKey := strings.TrimSpace(cfg.GeminiAPIKey)
	modelName := strings.TrimSpace(cfg.GeminiModel)
	if modelName == "" {
		modelName = defaultGeminiModel
	}

	ollamaURL := strings.TrimRight(strings.TrimSpace(cfg.OllamaURL), "/")
	ollamaModel := strings.TrimSpace(cfg.OllamaModel)
	if ollamaURL != "" && ollamaModel == "" {
		ollamaModel = defaultOllamaModel
	}
	if ollamaModel != "" && ollamaURL == "" {
		ollamaURL = defaultOllamaURL
	}
	if ollamaURL != "" && !isValidHTTPURL(ollamaURL) {
		slog.Warn("ignoring invalid ollama url", "url", ollamaURL)
		ollamaURL = ""
		ollamaModel = ""
	}

	local := &localCVAnalyzer{}
	if apiKey == "" && ollamaModel == "" {
		return local
	}
	return &hybridAnalyzer{
		apiKey:       apiKey,
		modelName:    modelName,
		client:       &http.Client{Timeout: geminiTimeout},
		ollamaURL:    ollamaURL,
		ollamaModel:  ollamaModel,
		ollamaClient: &http.Client{Timeout: ollamaTimeout},
		fallback:     local,
	}
}

func isValidHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

type hybridAnalyzer struct {
	apiKey       string
	modelName    string
	client       *http.Client
	ollamaURL    string
	ollamaModel  string
	ollamaClient *http.Client
	fallback     *localCVAnalyzer
}

func (h *hybridAnalyzer) Analyze(ctx context.Context, defect model.Defect, photoData []byte, contentType string) (model.Analysis, error) {
	var photos []PhotoInput
	if len(photoData) > 0 {
		photos = []PhotoInput{{Data: photoData, ContentType: contentType}}
	}
	return h.AnalyzePhotos(ctx, defect, photos)
}

func (h *hybridAnalyzer) AnalyzePhotos(ctx context.Context, defect model.Defect, photos []PhotoInput) (model.Analysis, error) {
	if len(photos) > maxMultiPhotos {
		photos = photos[len(photos)-maxMultiPhotos:]
	}
	if h.apiKey != "" {
		analysis, err := h.analyzeGeminiPhotos(ctx, defect, photos)
		if err == nil {
			return analysis, nil
		}
		if h.ollamaModel != "" && isValidHTTPURL(h.ollamaURL) {
			slog.Warn("gemini vision analysis failed; falling back to ollama", "error", err)
		} else {
			slog.Warn("gemini vision analysis failed; falling back to local-cv", "error", err)
		}
	}

	if h.ollamaModel != "" && isValidHTTPURL(h.ollamaURL) {
		analysis, err := h.analyzeOllamaPhotos(ctx, defect, photos)
		if err == nil {
			return guardVisionGraphicHallucinationPhotos(analysis, defect, photos), nil
		}
		slog.Warn("ollama vision analysis failed; falling back to local-cv", "error", err)
	}

	return h.fallback.AnalyzePhotos(ctx, defect, photos)
}

// guardVisionGraphicHallucinationPhotos catches small vision models (e.g. 4B) that
// hallucinate construction cracks when ALL supplied photos are flat/dark-background logos.
func guardVisionGraphicHallucinationPhotos(analysis model.Analysis, defect model.Defect, photos []PhotoInput) model.Analysis {
	if !analysis.CrackDetected || len(photos) == 0 {
		return analysis
	}
	decodedCount := 0
	graphicCount := 0
	for _, p := range photos {
		if len(p.Data) == 0 {
			continue
		}
		metrics := analyzeImageCV(p.Data)
		if metrics.decoded {
			decodedCount++
			if metrics.pattern == "Non-construction / Graphic image" {
				graphicCount++
			}
		}
	}
	if decodedCount == 0 || graphicCount != decodedCount {
		return analysis
	}
	return model.Analysis{
		Engine:            analysis.Engine,
		CrackDetected:     false,
		Severity:          "None",
		Confidence:        0.15,
		CrackCoveragePct:  0,
		Pattern:           "Non-construction / Graphic image",
		SuggestedCategory: normalizeCategory(defect.Category, "General"),
		SuggestedPriority: normalizePriority(defect.Priority, "Low"),
		SafetyFlag:        false,
		SafetyNote:        "",
		Summary:           "The uploaded image appears to be a graphic, logo, or non-construction image rather than a building surface. Upload a clear, well-lit photo of the actual construction surface for crack detection.",
		Recommendations: []string{
			"Verify that the attached file is a real site inspection photograph rather than a logo, icon, or screenshot.",
			"Capture a well-lit, focused photo of the building surface showing surrounding wall/slab texture.",
			"Re-run AI analysis after attaching a construction surface photo.",
		},
	}
}

type geminiRequest struct {
	Contents         []geminiContent        `json:"contents"`
	GenerationConfig geminiGenerationConfig `json:"generationConfig"`
}

type geminiContent struct {
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text       string            `json:"text,omitempty"`
	InlineData *geminiInlineData `json:"inlineData,omitempty"`
}

type geminiInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiGenerationConfig struct {
	ResponseMimeType string  `json:"responseMimeType"`
	Temperature      float64 `json:"temperature"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

type visionAnalysisPayload struct {
	VisualDescription     string   `json:"visual_description"`
	IsConstructionSurface *bool    `json:"is_construction_surface"`
	CrackDetected         bool     `json:"crack_detected"`
	Severity              string   `json:"severity"`
	Confidence            float64  `json:"confidence"`
	CrackCoveragePct      float64  `json:"crack_coverage_pct"`
	Pattern               string   `json:"pattern"`
	SuggestedCategory     string   `json:"suggested_category"`
	SuggestedPriority     string   `json:"suggested_priority"`
	SafetyFlag            bool     `json:"safety_flag"`
	SafetyNote            string   `json:"safety_note"`
	Summary               string   `json:"summary"`
	Recommendations       []string `json:"recommendations"`
}

type ollamaChatRequest struct {
	Model    string              `json:"model"`
	Stream   bool                `json:"stream"`
	Format   string              `json:"format"`
	Messages []ollamaChatMessage `json:"messages"`
}

type ollamaChatMessage struct {
	Role    string   `json:"role"`
	Content string   `json:"content"`
	Images  []string `json:"images,omitempty"`
}

type ollamaChatResponse struct {
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
}

func (h *hybridAnalyzer) analyzeGeminiPhotos(ctx context.Context, defect model.Defect, photos []PhotoInput) (model.Analysis, error) {
	reqCtx, cancel := context.WithTimeout(ctx, geminiTimeout)
	defer cancel()

	prompt := buildVisionPromptCount(defect, len(photos))
	parts := []geminiPart{{Text: prompt}}
	for _, p := range photos {
		if len(p.Data) > 0 && p.ContentType != "" {
			parts = append(parts, geminiPart{
				InlineData: &geminiInlineData{
					MimeType: p.ContentType,
					Data:     base64.StdEncoding.EncodeToString(p.Data),
				},
			})
		}
	}

	payload := geminiRequest{
		Contents: []geminiContent{{Parts: parts}},
		GenerationConfig: geminiGenerationConfig{
			ResponseMimeType: "application/json",
			Temperature:      0.2,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return model.Analysis{}, err
	}

	endpoint := fmt.Sprintf(
		"https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent",
		url.PathEscape(h.modelName),
	)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return model.Analysis{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", h.apiKey)

	resp, err := h.client.Do(req)
	if err != nil {
		return model.Analysis{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return model.Analysis{}, fmt.Errorf("gemini api returned status %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return model.Analysis{}, err
	}

	var gResp geminiResponse
	if err := json.Unmarshal(raw, &gResp); err != nil {
		return model.Analysis{}, fmt.Errorf("decode gemini response: %w", err)
	}
	if len(gResp.Candidates) == 0 || len(gResp.Candidates[0].Content.Parts) == 0 {
		return model.Analysis{}, errors.New("gemini returned no candidates")
	}

	return parseVisionAnalysis(gResp.Candidates[0].Content.Parts[0].Text, defect, "gemini-vision:"+h.modelName)
}

func (h *hybridAnalyzer) analyzeOllamaPhotos(ctx context.Context, defect model.Defect, photos []PhotoInput) (model.Analysis, error) {
	reqCtx, cancel := context.WithTimeout(ctx, ollamaTimeout)
	defer cancel()

	prompt := buildVisionPromptCount(defect, len(photos))
	msg := ollamaChatMessage{
		Role:    "user",
		Content: prompt,
	}
	for _, p := range photos {
		if len(p.Data) > 0 {
			msg.Images = append(msg.Images, base64.StdEncoding.EncodeToString(p.Data))
		}
	}

	payload := ollamaChatRequest{
		Model:    h.ollamaModel,
		Stream:   false,
		Format:   "json",
		Messages: []ollamaChatMessage{msg},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return model.Analysis{}, err
	}

	endpoint := strings.TrimRight(h.ollamaURL, "/") + "/api/chat"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return model.Analysis{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	client := h.ollamaClient
	if client == nil {
		client = &http.Client{Timeout: ollamaTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return model.Analysis{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return model.Analysis{}, fmt.Errorf("ollama api returned status %d", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return model.Analysis{}, err
	}

	var oResp ollamaChatResponse
	if err := json.Unmarshal(raw, &oResp); err != nil {
		return model.Analysis{}, fmt.Errorf("decode ollama response: %w", err)
	}
	if strings.TrimSpace(oResp.Message.Content) == "" {
		return model.Analysis{}, errors.New("ollama returned empty message content")
	}

	return parseVisionAnalysis(oResp.Message.Content, defect, "ollama:"+h.ollamaModel)
}

func parseVisionAnalysis(rawText string, defect model.Defect, engine string) (model.Analysis, error) {
	text := stripCodeFences(strings.TrimSpace(rawText))
	var parsed visionAnalysisPayload
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return model.Analysis{}, fmt.Errorf("decode vision json payload: %w", err)
	}
	if strings.TrimSpace(parsed.Summary) == "" {
		return model.Analysis{}, errors.New("vision model returned empty summary")
	}

	if parsed.IsConstructionSurface != nil && !*parsed.IsConstructionSurface {
		parsed.CrackDetected = false
		parsed.Severity = "None"
		parsed.CrackCoveragePct = 0
		parsed.Pattern = "Non-construction / Graphic image"
		parsed.SafetyFlag = false
		parsed.SafetyNote = ""
		if parsed.Confidence > 0.15 {
			parsed.Confidence = 0.10
		}
	}

	severity := normalizeSeverity(parsed.Severity, parsed.CrackDetected)
	suggestedCategory := normalizeCategory(parsed.SuggestedCategory, defect.Category)
	suggestedPriority := normalizePriority(parsed.SuggestedPriority, defect.Priority)
	pattern := strings.TrimSpace(parsed.Pattern)
	contradictsNonConstruction := (parsed.IsConstructionSurface != nil && *parsed.IsConstructionSurface) || parsed.CrackDetected
	if contradictsNonConstruction && strings.EqualFold(pattern, "Non-construction / Graphic image") {
		pattern = inferConstructionPattern(parsed.Summary+" "+parsed.VisualDescription, parsed.CrackDetected)
	}
	if pattern == "" {
		pattern = inferConstructionPattern(parsed.Summary+" "+parsed.VisualDescription, parsed.CrackDetected)
	}

	recs := cleanRecommendations(parsed.Recommendations)
	if len(recs) == 0 {
		recs = buildRecommendations(
			suggestedCategory,
			parsed.CrackDetected,
			severity,
			pattern,
			parsed.SafetyFlag,
		)
	}

	return model.Analysis{
		Engine:            engine,
		CrackDetected:     parsed.CrackDetected,
		Severity:          severity,
		Confidence:        round2(clamp(parsed.Confidence, 0, 1)),
		CrackCoveragePct:  round2(clamp(parsed.CrackCoveragePct, 0, 100)),
		Pattern:           pattern,
		SuggestedCategory: suggestedCategory,
		SuggestedPriority: suggestedPriority,
		SafetyFlag:        parsed.SafetyFlag,
		SafetyNote:        strings.TrimSpace(parsed.SafetyNote),
		Summary:           strings.TrimSpace(parsed.Summary),
		Recommendations:   recs,
	}, nil
}

func buildGeminiPrompt(defect model.Defect, hasPhoto bool) string {
	return buildVisionPrompt(defect, hasPhoto)
}

func buildVisionPrompt(defect model.Defect, hasPhoto bool) string {
	if hasPhoto {
		return buildVisionPromptCount(defect, 1)
	}
	return buildVisionPromptCount(defect, 0)
}

func buildVisionPromptCount(defect model.Defect, photoCount int) string {
	var b strings.Builder
	b.WriteString("You are a construction site inspection AI specializing in structural crack detection and general building defect remediation (including cracks, water damage, mold, rust/corrosion, concrete spalling, exposed wiring, and site safety hazards).\n")
	if photoCount > 0 {
		if photoCount > 1 {
			fmt.Fprintf(&b, "You are given %d photos of the same defect taken from different angles. Cross-reference all %d angles to improve accuracy and distinguish real structural/surface damage from shadows, reflections, or non-construction images.\n", photoCount, photoCount)
		}
		b.WriteString("FIRST, look strictly at the pixels of the attached image(s) — IGNORE the defect title/description when deciding what is in the photo(s).\n")
		b.WriteString("Set \"visual_description\" to what is literally shown in the image, and set \"is_construction_surface\" to true ONLY if it is a real photograph of a building/construction surface, structure, or installation.\n")
		b.WriteString("Do NOT assume a crack or wall exists just because the defect title mentions one. If the image is a logo, band emblem, graphic, illustration, screenshot, text, or non-construction object, you MUST return:\n")
		b.WriteString(`- "is_construction_surface": false, "crack_detected": false, "severity": "None", "confidence": 0.05 (must be <= 0.15), "crack_coverage_pct": 0, "pattern": "Non-construction / Graphic image", "safety_flag": false, "safety_note": ""` + "\n")
		b.WriteString("and explain in \"summary\" that the uploaded image does not appear to be a construction surface.\n")
		b.WriteString("Otherwise, analyze the attached site inspection photo together with the defect metadata for structural cracks AND any other visible construction defects (water damage, moisture/mold, rust, spalling, exposed wiring, or safety hazards).\n")
	} else {
		b.WriteString("No photo is attached; provide a text-only engineering assessment based on the defect metadata (set crack_detected=false and crack_coverage_pct=0).\n")
	}
	fmt.Fprintf(&b, "Defect metadata:\n- Title: %s\n- Location: %s\n- Description: %s\n- Current Category: %s\n- Current Priority: %s\n\n",
		defect.Title, defect.Location, defect.Description, defect.Category, defect.Priority)
	b.WriteString(`Return strictly a single JSON object with keys:
- "visual_description": brief literal description of what is visible in the image
- "is_construction_surface": boolean (true only if the photo depicts a real construction/building surface or installation)
- "crack_detected": boolean
- "severity": one of "None", "Hairline", "Moderate", "Severe"
- "confidence": number from 0.0 to 1.0
- "crack_coverage_pct": number from 0.0 to 100.0
- "pattern": one of "Linear / Structural", "Map / Crazing", "Hole / Spalling / Impact Damage", "Surface Staining / Moisture", "Installation / Safety Defect", "No obvious cracking", or "Non-construction / Graphic image" (use "Non-construction / Graphic image" ONLY when is_construction_surface is false)
- "suggested_category": one of "General", "Structural", "Electrical", "Plumbing", "HVAC", "Finishing", "Safety"
- "suggested_priority": one of "Low", "Medium", "High"
- "safety_flag": boolean
- "safety_note": string (empty if safety_flag is false)
- "summary": concise 1-2 sentence technical summary
- "recommendations": array of 3 to 5 concrete, trade-specific remediation steps`)
	return b.String()
}

func inferConstructionPattern(text string, crackDetected bool) string {
	lower := strings.ToLower(text)
	switch {
	case hasAny(lower, "hole", "holes", "puncture", "spall", "spalling", "chip", "dent", "cavity", "broken drywall", "impact"):
		return "Hole / Spalling / Impact Damage"
	case hasAny(lower, "stain", "moisture", "damp", "water", "leak", "mold", "mould", "rust", "corrosion", "efflorescence"):
		return "Surface Staining / Moisture"
	case hasAny(lower, "wire", "wiring", "electrical", "outlet", "panel", "guardrail", "handrail", "safety", "exposed cable"):
		return "Installation / Safety Defect"
	case crackDetected:
		return "Linear / Structural"
	default:
		return "No obvious cracking"
	}
}

func stripCodeFences(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	return strings.TrimSpace(s)
}

type localCVAnalyzer struct{}

type cvMetrics struct {
	decoded       bool
	crackDetected bool
	severity      string
	confidence    float64
	coveragePct   float64
	pattern       string
	stainKind     string // "", "rust", or "moisture"
}

func (l *localCVAnalyzer) AnalyzePhotos(ctx context.Context, defect model.Defect, photos []PhotoInput) (model.Analysis, error) {
	if len(photos) == 0 {
		return l.Analyze(ctx, defect, nil, "")
	}
	if len(photos) == 1 {
		return l.Analyze(ctx, defect, photos[0].Data, photos[0].ContentType)
	}
	if len(photos) > maxMultiPhotos {
		photos = photos[len(photos)-maxMultiPhotos:]
	}
	severityRank := map[string]int{"None": 0, "Hairline": 1, "Moderate": 2, "Severe": 3}
	var (
		best           *model.Analysis
		bestReal       *model.Analysis
		realCount      int
		realCovSum     float64
		detectedAngles int
	)
	for _, p := range photos {
		res, err := l.Analyze(ctx, defect, p.Data, p.ContentType)
		if err != nil {
			continue
		}
		cp := res
		if best == nil || cp.Confidence > best.Confidence {
			best = &cp
		}
		if cp.Pattern != "Non-construction / Graphic image" {
			realCount++
			realCovSum += cp.CrackCoveragePct
			if cp.CrackDetected {
				detectedAngles++
			}
			if bestReal == nil ||
				severityRank[cp.Severity] > severityRank[bestReal.Severity] ||
				(severityRank[cp.Severity] == severityRank[bestReal.Severity] && cp.Confidence > bestReal.Confidence) {
				bestReal = &cp
			}
		}
	}
	if bestReal != nil {
		out := *bestReal
		out.CrackCoveragePct = round2(realCovSum / float64(realCount))
		if detectedAngles >= 2 {
			out.Confidence = round2(clamp(out.Confidence+0.05, 0, 0.96))
		}
		out.Summary = fmt.Sprintf("Multi-angle CV analysis across %d photos: %s", len(photos), out.Summary)
		return out, nil
	}
	if best != nil {
		return *best, nil
	}
	return l.Analyze(ctx, defect, nil, "")
}

func (l *localCVAnalyzer) Analyze(_ context.Context, defect model.Defect, photoData []byte, _ string) (model.Analysis, error) {
	metrics := analyzeImageCV(photoData)

	combinedText := strings.ToLower(strings.Join([]string{
		defect.Title,
		defect.Location,
		defect.Description,
	}, " "))

	if !metrics.decoded {
		if hasAny(combinedText, "stain", "moisture", "damp", "seepage", "leak", "water", "efflorescence") {
			metrics.pattern = "Surface Staining / Moisture"
		} else {
			metrics.pattern = "No obvious cracking"
		}
		metrics.severity = "None"
		metrics.confidence = 0.40
		metrics.coveragePct = 0.0
	}

	if metrics.pattern == "Non-construction / Graphic image" {
		suggestedCategory := normalizeCategory(defect.Category, "General")
		suggestedPriority := normalizePriority(defect.Priority, "Low")
		return model.Analysis{
			Engine:            "local-cv",
			CrackDetected:     false,
			Severity:          "None",
			Confidence:        0.15,
			CrackCoveragePct:  0,
			Pattern:           "Non-construction / Graphic image",
			SuggestedCategory: suggestedCategory,
			SuggestedPriority: suggestedPriority,
			SafetyFlag:        false,
			SafetyNote:        "",
			Summary:           buildSummary(defect, metrics, suggestedCategory),
			Recommendations:   buildRecommendations(suggestedCategory, false, "None", metrics.pattern, false),
		}, nil
	}

	suggestedCategory := inferCategory(combinedText, defect.Category, metrics)
	safetyFlag, safetyNote := inferSafety(combinedText, suggestedCategory, metrics)
	suggestedPriority := inferPriority(combinedText, defect.Priority, metrics, safetyFlag)
	summary := buildSummary(defect, metrics, suggestedCategory)
	recommendations := buildRecommendationsWithStain(suggestedCategory, metrics.crackDetected, metrics.severity, metrics.pattern, metrics.stainKind, safetyFlag)

	return model.Analysis{
		Engine:            "local-cv",
		CrackDetected:     metrics.crackDetected,
		Severity:          metrics.severity,
		Confidence:        round2(clamp(metrics.confidence, 0, 1)),
		CrackCoveragePct:  round2(clamp(metrics.coveragePct, 0, 100)),
		Pattern:           metrics.pattern,
		SuggestedCategory: suggestedCategory,
		SuggestedPriority: suggestedPriority,
		SafetyFlag:        safetyFlag,
		SafetyNote:        safetyNote,
		Summary:           summary,
		Recommendations:   recommendations,
	}, nil
}

func analyzeImageCV(photoData []byte) cvMetrics {
	if len(photoData) == 0 {
		return cvMetrics{}
	}
	img, _, err := image.Decode(bytes.NewReader(photoData))
	if err != nil {
		// Gracefully fall back for WebP or unsupported formats.
		return cvMetrics{}
	}

	ds := downsampleForAnalysis(img, maxAnalysisDim)
	w, h := ds.w, ds.h
	gray := ds.gray
	if w < 3 || h < 3 {
		return cvMetrics{
			decoded:    true,
			severity:   "None",
			confidence: 0.55,
			pattern:    "No obvious cracking",
		}
	}

	// Build 2D integral image for fast O(1) local neighborhood mean computation.
	integral := buildIntegralImage(gray, w, h)

	// Compute Sobel gradients (gx, gy, and magnitude) for interior pixels.
	sobelX := make([]float64, w*h)
	sobelY := make([]float64, w*h)
	sobel := make([]float64, w*h)
	for y := 1; y < h-1; y++ {
		row := y * w
		for x := 1; x < w-1; x++ {
			tl := gray[(y-1)*w+(x-1)]
			tc := gray[(y-1)*w+x]
			tr := gray[(y-1)*w+(x+1)]
			ml := gray[row+(x-1)]
			mr := gray[row+(x+1)]
			bl := gray[(y+1)*w+(x-1)]
			bc := gray[(y+1)*w+x]
			br := gray[(y+1)*w+(x+1)]

			gx := -tl + tr - 2*ml + 2*mr - bl + br
			gy := -tl - 2*tc - tr + bl + 2*bc + br
			sobelX[row+x] = gx / 4.0
			sobelY[row+x] = gy / 4.0
			sobel[row+x] = math.Hypot(gx, gy) / 4.0
		}
	}

	if isGraphicOrLogo(gray, integral, sobel, ds.vividPixels, w, h) {
		return cvMetrics{
			decoded:       true,
			crackDetected: false,
			severity:      "None",
			confidence:    0.15,
			coveragePct:   0,
			pattern:       "Non-construction / Graphic image",
		}
	}

	// Multi-scale local window radii: fine (r=4) for hairline fissures,
	// medium (r=9) for wider structural cracks, and large (r=15) for broad dark regions.
	fineRadius := 4
	medRadius := 9
	if minDim := min(w, h); minDim < 24 {
		fineRadius = max(2, minDim/6)
		medRadius = max(fineRadius+2, minDim/3)
	}
	largeRadius := max(medRadius+6, 15)

	// Identify candidate dark-ridge crack pixels using multi-scale local-mean contrast
	// combined with gradient-to-contrast ratio gating to reject smooth shadow ramps.
	candidate := make([]bool, w*h)
	darkRegion := make([]bool, w*h)
	contrastMap := make([]float64, w*h)
	const (
		darkContrastThreshold = 20.0
		edgeEnergyThreshold   = 26.0
		minGradContrastRatio  = 0.45
	)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			idx := y*w + x
			if windowMean(integral, w, h, x, y, largeRadius)-gray[idx] >= darkContrastThreshold {
				darkRegion[idx] = true
			}
			fineContrast := windowMean(integral, w, h, x, y, fineRadius) - gray[idx]
			medContrast := windowMean(integral, w, h, x, y, medRadius) - gray[idx]
			darkContrast := max(fineContrast, medContrast)
			if darkContrast < darkContrastThreshold {
				continue
			}
			// Check max Sobel energy in 3x3 neighborhood so the center pixel of a
			// thin 1px dark line (where symmetric Sobel crosses zero) is preserved.
			maxEdge := sobel[idx]
			for dy := -1; dy <= 1; dy++ {
				nRow := (y + dy) * w
				for dx := -1; dx <= 1; dx++ {
					if v := sobel[nRow+x+dx]; v > maxEdge {
						maxEdge = v
					}
				}
			}
			// Reject smooth low-gradient illumination ramps (shadows) via gradient-to-contrast ratio.
			if maxEdge >= edgeEnergyThreshold && (maxEdge/darkContrast) >= minGradContrastRatio {
				candidate[idx] = true
				contrastMap[idx] = darkContrast
			}
		}
	}

	// Mark deep solid dark interior pixels (entire 5x5 neighborhood is dark).
	// Real 1-4px crack filaments have almost no deep dark interior, whereas thick
	// logo strokes, solid dark shapes, and wall holes have deep interiors.
	deepDark := make([]bool, w*h)
	for y := 2; y < h-2; y++ {
		for x := 2; x < w-2; x++ {
			if !darkRegion[y*w+x] {
				continue
			}
			allDark := true
			for dy := -2; dy <= 2 && allDark; dy++ {
				row := (y + dy) * w
				for dx := -2; dx <= 2; dx++ {
					if !darkRegion[row+x+dx] {
						allDark = false
						break
					}
				}
			}
			if allDark {
				deepDark[y*w+x] = true
			}
		}
	}

	// Precompute horizontal and vertical contiguous candidate run lengths
	// to detect clean straight axis-aligned tile grout, brick joints, and frames.
	hRun, vRun := computeAxisRunLengths(candidate, w, h)

	// 8-connected component analysis to filter out isolated pixel noise,
	// reject clean straight axis-aligned grid/frame lines, and evaluate
	// thin-filament geometry, linear connectivity, and branching.
	visited := make([]bool, w*h)
	minCompPixels := 4
	if min(w, h) < 24 {
		minCompPixels = 3
	}

	type compStats struct {
		count  int
		spanX  int
		spanY  int
		maxSpn int
		aspect float64
	}
	var (
		confirmedPixels  int
		significant      []compStats
		maxSpan          int
		edgeEnergySum    float64
		contrastSum      float64
		boundaryRatioSum float64
	)

	queue := make([]int, 0, 64)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			start := y*w + x
			if !candidate[start] || visited[start] {
				continue
			}
			visited[start] = true
			queue = queue[:0]
			queue = append(queue, start)
			minX, maxX := x, x
			minY, maxY := y, y
			compEdgeSum := 0.0
			compContrastSum := 0.0
			boundaryCount := 0
			deepTouchCount := 0

			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				cx, cy := cur%w, cur/w
				if cx < minX {
					minX = cx
				}
				if cx > maxX {
					maxX = cx
				}
				if cy < minY {
					minY = cy
				}
				if cy > maxY {
					maxY = cy
				}
				compEdgeSum += sobel[cur]
				compContrastSum += contrastMap[cur]

				if !candidate[(cy-1)*w+cx] || !candidate[(cy+1)*w+cx] || !candidate[cy*w+(cx-1)] || !candidate[cy*w+(cx+1)] {
					boundaryCount++
				}

				touchesDeep := false
				for dy := -2; dy <= 2 && !touchesDeep; dy++ {
					ny := cy + dy
					if ny < 0 || ny >= h {
						continue
					}
					nRow := ny * w
					for dx := -2; dx <= 2; dx++ {
						nx := cx + dx
						if nx >= 0 && nx < w && deepDark[nRow+nx] {
							touchesDeep = true
							break
						}
					}
				}
				if touchesDeep {
					deepTouchCount++
				}

				for dy := -1; dy <= 1; dy++ {
					ny := cy + dy
					if ny < 1 || ny >= h-1 {
						continue
					}
					for dx := -1; dx <= 1; dx++ {
						nx := cx + dx
						if nx < 1 || nx >= w-1 || (dx == 0 && dy == 0) {
							continue
						}
						nIdx := ny*w + nx
						if candidate[nIdx] && !visited[nIdx] {
							visited[nIdx] = true
							queue = append(queue, nIdx)
						}
					}
				}
			}

			count := len(queue)
			if count < minCompPixels {
				continue
			}
			spanX := maxX - minX + 1
			spanY := maxY - minY + 1
			span := max(spanX, spanY)
			minSpan := min(spanX, spanY)
			aspect := float64(span) / float64(max(minSpan, 1))
			boundaryRatio := float64(boundaryCount) / float64(count)
			deepTouchRatio := float64(deepTouchCount) / float64(count)

			// Reject rims of thick solid dark blocks/typography and compact non-filament blobs.
			if deepTouchRatio >= 0.35 {
				continue
			}
			if boundaryRatio < 0.45 && aspect < 2.5 {
				continue
			}
			// Reject clean straight axis-aligned tile grout, brick joints, or window/door frames.
			if isStraightAxisAlignedLineOrGrid(queue, w, h, spanX, spanY, hRun, vRun, sobelX, sobelY, sobel) {
				continue
			}

			confirmedPixels += count
			edgeEnergySum += compEdgeSum
			contrastSum += compContrastSum
			boundaryRatioSum += boundaryRatio * float64(count)
			if span > maxSpan {
				maxSpan = span
			}
			significant = append(significant, compStats{
				count:  count,
				spanX:  spanX,
				spanY:  spanY,
				maxSpn: span,
				aspect: aspect,
			})
		}
	}

	totalPixels := w * h
	coveragePct := (float64(confirmedPixels) / float64(totalPixels)) * 100.0
	minSpanForCrack := max(6, min(w, h)/8)
	crackDetected := confirmedPixels >= 6 && (coveragePct >= 0.15 || maxSpan >= minSpanForCrack)

	// Check for wall holes, spalling, or impact cavities on textured construction surfaces.
	holeMetrics, holeDetected := detectWallHoleOrSpalling(gray, darkRegion, deepDark, sobel, w, h)

	if crackDetected {
		severity := "Hairline"
		if coveragePct >= 5.0 || (coveragePct >= 2.8 && maxSpan >= min(w, h)/2) {
			severity = "Severe"
		} else if coveragePct >= 1.2 || (coveragePct >= 0.55 && maxSpan >= min(w, h)/3) {
			severity = "Moderate"
		}

		// If a prominent wall hole/cavity is present and the crack candidates are only minor
		// hairline speckles/debris around the hole, classify as Hole / Spalling / Impact Damage.
		if holeDetected && severity == "Hairline" && holeMetrics.coveragePct >= coveragePct*1.5 {
			return holeMetrics
		}

		// Distinguish linear structural cracks from distributed map/crazing networks.
		pattern := "Linear / Structural"
		if len(significant) >= 4 {
			pattern = "Map / Crazing"
		} else if len(significant) > 0 {
			// Check if the dominant component spreads widely in both axes like crazing.
			sort.Slice(significant, func(i, j int) bool {
				return significant[i].count > significant[j].count
			})
			dom := significant[0]
			if len(significant) >= 3 && dom.aspect < 1.6 && dom.spanX >= w/3 && dom.spanY >= h/3 {
				pattern = "Map / Crazing"
			}
		}

		avgContrast := contrastSum / float64(max(confirmedPixels, 1))
		avgEdge := edgeEnergySum / float64(max(confirmedPixels, 1))
		avgBoundaryRatio := boundaryRatioSum / float64(max(confirmedPixels, 1))
		spanRatio := float64(maxSpan) / float64(max(min(w, h), 1))

		contrastScore := clamp((avgContrast-darkContrastThreshold)/70.0, 0, 1)
		thinnessScore := clamp((avgBoundaryRatio-0.45)/0.45, 0, 1)
		continuityScore := clamp(spanRatio/0.65, 0, 1)
		edgeScore := clamp((avgEdge-20.0)/60.0, 0, 1)

		conf := 0.35 +
			0.22*contrastScore +
			0.16*thinnessScore +
			0.15*continuityScore +
			0.07*edgeScore

		return cvMetrics{
			decoded:       true,
			crackDetected: true,
			severity:      severity,
			confidence:    clamp(conf, 0.35, 0.95),
			coveragePct:   clamp(coveragePct, 0, 100),
			pattern:       pattern,
		}
	}

	if holeDetected {
		return holeMetrics
	}

	// Analyze downsampled RGB pixels in HSV space for rust/corrosion clusters and
	// soft-edged water-stain / dampness / mold patches (excluding global shadow ramps).
	if stainMetrics, ok := detectSurfaceStainingHSV(ds, integral, sobel, coveragePct); ok {
		return stainMetrics
	}

	return cvMetrics{
		decoded:       true,
		crackDetected: false,
		severity:      "None",
		confidence:    0.76,
		coveragePct:   round2(clamp(coveragePct, 0, 100)),
		pattern:       "No obvious cracking",
	}
}

type downsampledImage struct {
	gray        []float64
	r           []float64
	g           []float64
	b           []float64
	vividPixels int
	w           int
	h           int
}

func downsampleForAnalysis(img image.Image, maxDim int) downsampledImage {
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return downsampledImage{}
	}
	dstW, dstH := srcW, srcH
	if srcW > maxDim || srcH > maxDim {
		if srcW >= srcH {
			dstW = maxDim
			dstH = max(1, (srcH*maxDim)/srcW)
		} else {
			dstH = maxDim
			dstW = max(1, (srcW*maxDim)/srcH)
		}
	}
	n := dstW * dstH
	gray := make([]float64, n)
	rs := make([]float64, n)
	gs := make([]float64, n)
	bs := make([]float64, n)
	vividPixels := 0
	for y := 0; y < dstH; y++ {
		sy := b.Min.Y + (y*srcH)/dstH
		row := y * dstW
		for x := 0; x < dstW; x++ {
			sx := b.Min.X + (x*srcW)/dstW
			r16, g16, b16, _ := img.At(sx, sy).RGBA()
			r := float64(r16) / 257.0
			g := float64(g16) / 257.0
			bl := float64(b16) / 257.0
			idx := row + x
			rs[idx] = r
			gs[idx] = g
			bs[idx] = bl
			// Rec. 601 luminance scaled to 0..255.
			gray[idx] = 0.299*r + 0.587*g + 0.114*bl

			maxC := max(r, max(g, bl))
			minC := min(r, min(g, bl))
			chroma := maxC - minC
			if maxC >= 60.0 && chroma >= 65.0 && (chroma/maxC) >= 0.55 {
				vividPixels++
			}
		}
	}
	return downsampledImage{
		gray:        gray,
		r:           rs,
		g:           gs,
		b:           bs,
		vividPixels: vividPixels,
		w:           dstW,
		h:           dstH,
	}
}

func computeAxisRunLengths(mask []bool, w, h int) ([]int, []int) {
	hRun := make([]int, w*h)
	vRun := make([]int, w*h)

	for y := 0; y < h; y++ {
		row := y * w
		x := 0
		for x < w {
			if !mask[row+x] {
				x++
				continue
			}
			start := x
			for x < w {
				if mask[row+x] {
					x++
				} else if x+1 < w && mask[row+x+1] {
					// Allow a 1px JPEG gap inside an otherwise straight horizontal run.
					x += 2
				} else {
					break
				}
			}
			runLen := x - start
			for i := start; i < x; i++ {
				if mask[row+i] {
					hRun[row+i] = runLen
				}
			}
		}
	}

	for x := 0; x < w; x++ {
		y := 0
		for y < h {
			if !mask[y*w+x] {
				y++
				continue
			}
			start := y
			for y < h {
				if mask[y*w+x] {
					y++
				} else if y+1 < h && mask[(y+1)*w+x] {
					// Allow a 1px JPEG gap inside an otherwise straight vertical run.
					y += 2
				} else {
					break
				}
			}
			runLen := y - start
			for i := start; i < y; i++ {
				if mask[i*w+x] {
					vRun[i*w+x] = runLen
				}
			}
		}
	}

	return hRun, vRun
}

// isStraightAxisAlignedLineOrGrid returns true when a thin crack-candidate component
// is a clean straight horizontal/vertical line (e.g. door/window frame, single joint)
// or an intersecting axis-aligned grid (e.g. tile grout lines, brick joints) with
// near-zero perpendicular jitter.
func isStraightAxisAlignedLineOrGrid(queue []int, w, h, spanX, spanY int, hRun, vRun []int, sobelX, sobelY, sobel []float64) bool {
	count := len(queue)
	if count < 10 {
		return false
	}

	// Case 1: Single straight horizontal line with near-zero vertical jitter.
	if spanX >= 12 && spanY <= 5 {
		colSum := make(map[int]float64, spanX)
		colCnt := make(map[int]int, spanX)
		for _, idx := range queue {
			cx, cy := idx%w, idx/w
			colSum[cx] += float64(cy)
			colCnt[cx]++
		}
		if len(colCnt) >= 10 {
			var means []float64
			for cx, c := range colCnt {
				means = append(means, colSum[cx]/float64(c))
			}
			if _, stdY := meanStdDev(means); stdY < 0.45 {
				return true
			}
		}
	}

	// Case 2: Single straight vertical line with near-zero horizontal jitter.
	if spanY >= 12 && spanX <= 5 {
		rowSum := make(map[int]float64, spanY)
		rowCnt := make(map[int]int, spanY)
		for _, idx := range queue {
			cx, cy := idx%w, idx/w
			rowSum[cy] += float64(cx)
			rowCnt[cy]++
		}
		if len(rowCnt) >= 10 {
			var means []float64
			for cy, c := range rowCnt {
				means = append(means, rowSum[cy]/float64(c))
			}
			if _, stdX := meanStdDev(means); stdX < 0.45 {
				return true
			}
		}
	}

	// Case 3: Intersecting axis-aligned straight grid (tile grout / brick joints / mullions).
	// Nearly every pixel belongs to a long strictly horizontal or strictly vertical run
	// AND has predominantly axis-aligned Sobel gradient orientation.
	const minStraightRun = 14
	axisRunPixels := 0
	axisGradPixels := 0
	gradChecked := 0
	for _, idx := range queue {
		if hRun[idx] >= minStraightRun || vRun[idx] >= minStraightRun {
			axisRunPixels++
		}
		if sobel[idx] >= 10.0 {
			gradChecked++
			ax := math.Abs(sobelX[idx])
			ay := math.Abs(sobelY[idx])
			if ax <= 0.25*ay || ay <= 0.25*ax {
				axisGradPixels++
			}
		}
	}
	axisRunRatio := float64(axisRunPixels) / float64(count)
	axisGradRatio := 1.0
	if gradChecked > 0 {
		axisGradRatio = float64(axisGradPixels) / float64(gradChecked)
	}
	return axisRunRatio >= 0.78 && axisGradRatio >= 0.72
}

// detectWallHoleOrSpalling inspects interior dark cavities with deep dark cores and
// rough/broken edge gradients to identify wall holes, spalling, or impact damage while
// ignoring clean painted geometric shapes, smooth shadows, and border-spanning dark rooms.
func detectWallHoleOrSpalling(gray []float64, darkRegion, deepDark []bool, sobel []float64, w, h int) (cvMetrics, bool) {
	totalPixels := w * h
	visited := make([]bool, totalPixels)
	queue := make([]int, 0, 128)

	holePixels := 0
	largestHolePct := 0.0
	holeCount := 0
	edgeSum := 0.0
	edgeCount := 0
	roughnessSum := 0.0

	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			start := y*w + x
			if !darkRegion[start] || visited[start] {
				continue
			}
			visited[start] = true
			queue = queue[:0]
			queue = append(queue, start)
			minX, maxX := x, x
			minY, maxY := y, y
			deepInComp := 0
			borderTouch := false
			var perimGrads []float64
			var interiorLums []float64

			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				cx, cy := cur%w, cur/w
				if cx < minX {
					minX = cx
				}
				if cx > maxX {
					maxX = cx
				}
				if cy < minY {
					minY = cy
				}
				if cy > maxY {
					maxY = cy
				}
				if cx <= 2 || cx >= w-3 || cy <= 2 || cy >= h-3 {
					borderTouch = true
				}
				if deepDark[cur] {
					deepInComp++
					interiorLums = append(interiorLums, gray[cur])
				}
				if !darkRegion[(cy-1)*w+cx] || !darkRegion[(cy+1)*w+cx] || !darkRegion[cy*w+(cx-1)] || !darkRegion[cy*w+(cx+1)] {
					perimGrads = append(perimGrads, sobel[cur])
				}
				for dy := -1; dy <= 1; dy++ {
					ny := cy + dy
					if ny < 1 || ny >= h-1 {
						continue
					}
					for dx := -1; dx <= 1; dx++ {
						nx := cx + dx
						if nx < 1 || nx >= w-1 || (dx == 0 && dy == 0) {
							continue
						}
						nIdx := ny*w + nx
						if darkRegion[nIdx] && !visited[nIdx] {
							visited[nIdx] = true
							queue = append(queue, nIdx)
						}
					}
				}
			}

			count := len(queue)
			if deepInComp < 8 || borderTouch {
				continue
			}
			sizePct := (float64(count) / float64(totalPixels)) * 100.0
			if sizePct < 0.30 || sizePct > 30.0 {
				continue
			}

			spanX := maxX - minX + 1
			spanY := maxY - minY + 1
			fill := float64(count) / float64(max(spanX*spanY, 1))
			deepRatio := float64(deepInComp) / float64(count)
			aspect := float64(max(spanX, spanY)) / float64(max(min(spanX, spanY), 1))

			// Compact cavity check: exclude thin filaments and overly elongated strips.
			if deepRatio < 0.12 || fill < 0.25 || aspect > 4.5 {
				continue
			}

			perimMeanG, perimStdG := meanStdDev(perimGrads)
			intLumMean, intLumStd := meanStdDev(interiorLums)

			// Require a genuinely dark cavity interior (distinguishes wall holes/cavities
			// from mid-tone rust, paint, or surface discoloration patches).
			if intLumMean > 85.0 {
				continue
			}
			// Require broken/sharp perimeter edges (rejects smooth shadows).
			if perimMeanG < 35.0 {
				continue
			}
			// Reject clean painted geometric rectangles (high bounding-box fill + flat interior).
			if fill >= 0.88 && intLumStd < 6.0 {
				continue
			}
			// Require rough/irregular perimeter gradient variation or shaded 3D cavity interior.
			if perimStdG < 14.0 && intLumStd < 6.0 {
				continue
			}

			holePixels += count
			holeCount++
			if sizePct > largestHolePct {
				largestHolePct = sizePct
			}
			edgeSum += perimMeanG * float64(len(perimGrads))
			edgeCount += len(perimGrads)
			roughnessSum += (perimStdG + intLumStd)
		}
	}

	if holeCount == 0 {
		return cvMetrics{}, false
	}
	holeCoveragePct := (float64(holePixels) / float64(totalPixels)) * 100.0
	if holeCoveragePct < 0.35 || holeCoveragePct > 30.0 {
		return cvMetrics{}, false
	}

	severity := "Moderate"
	if holeCoveragePct >= 4.0 || largestHolePct >= 3.0 {
		severity = "Severe"
	}

	avgEdge := edgeSum / float64(max(edgeCount, 1))
	avgRough := roughnessSum / float64(holeCount)
	edgeScore := clamp((avgEdge-35.0)/70.0, 0, 1)
	roughScore := clamp((avgRough-18.0)/40.0, 0, 1)
	sizeScore := clamp(holeCoveragePct/3.5, 0, 1)
	conf := clamp(0.58+0.16*edgeScore+0.10*roughScore+0.08*sizeScore, 0.58, 0.92)

	return cvMetrics{
		decoded:       true,
		crackDetected: true,
		severity:      severity,
		confidence:    conf,
		coveragePct:   clamp(holeCoveragePct, 0, 100),
		pattern:       "Hole / Spalling / Impact Damage",
	}, true
}

// detectSurfaceStainingHSV analyzes downsampled RGB pixels in HSV space on textured
// non-logo surfaces to identify rust/corrosion clusters and soft-edged water-stain /
// dampness / mold patches while rejecting smooth global illumination ramps.
func detectSurfaceStainingHSV(ds downsampledImage, integral, sobel []float64, crackCoveragePct float64) (cvMetrics, bool) {
	w, h := ds.w, ds.h
	total := w * h
	if total == 0 {
		return cvMetrics{}, false
	}

	rustMask := make([]bool, total)
	dampMask := make([]bool, total)
	rustRaw := 0
	dampRaw := 0
	for i := 0; i < total; i++ {
		hue, sat, val := rgbToHSV(ds.r[i], ds.g[i], ds.b[i])
		// Warm reddish/orange-brown rust/corrosion hues (8°..38°), moderate saturation (0.25..0.78).
		if hue >= 8.0 && hue <= 38.0 && sat >= 0.25 && sat <= 0.78 && val >= 0.15 && val <= 0.85 {
			rustMask[i] = true
			rustRaw++
		}
		// Yellowish/greenish-brown water-stain / dampness / mold discoloration.
		if hue >= 38.0 && hue <= 95.0 && sat >= 0.18 && sat <= 0.65 && val >= 0.18 && val <= 0.82 {
			dampMask[i] = true
			dampRaw++
		}
	}

	// 1. Check for textured rust / corrosion clusters (excluding uniform brick/terracotta walls > 60%).
	if rustRaw > 0 && float64(rustRaw)/float64(total) <= 0.60 {
		clusterPixels, largestCluster, textureSum := measureStainClusters(rustMask, ds.gray, integral, sobel, w, h, false)
		clusterRatio := float64(clusterPixels) / float64(total)
		largestRatio := float64(largestCluster) / float64(total)
		avgTexture := textureSum / float64(max(clusterPixels, 1))
		if clusterRatio >= 0.015 && largestRatio >= 0.005 && avgTexture >= 2.0 {
			conf := clamp(0.62+0.24*clamp(clusterRatio/0.12, 0, 1), 0.62, 0.88)
			return cvMetrics{
				decoded:       true,
				crackDetected: false,
				severity:      "None",
				confidence:    conf,
				coveragePct:   round2(clamp(clusterRatio*100.0, 0, 100)),
				pattern:       "Surface Staining / Moisture",
				stainKind:     "rust",
			}, true
		}
	}

	// 2. Check for soft-edged yellowish/greenish-brown dampness / water-stain / mold clusters.
	if dampRaw > 0 && float64(dampRaw)/float64(total) <= 0.60 {
		clusterPixels, largestCluster, _ := measureStainClusters(dampMask, ds.gray, integral, sobel, w, h, true)
		clusterRatio := float64(clusterPixels) / float64(total)
		largestRatio := float64(largestCluster) / float64(total)
		if clusterRatio >= 0.025 && largestRatio >= 0.010 {
			conf := clamp(0.60+0.24*clamp(clusterRatio/0.15, 0, 1), 0.60, 0.85)
			return cvMetrics{
				decoded:       true,
				crackDetected: false,
				severity:      "None",
				confidence:    conf,
				coveragePct:   round2(clamp(clusterRatio*100.0, 0, 100)),
				pattern:       "Surface Staining / Moisture",
				stainKind:     "moisture",
			}, true
		}
	}

	// 3. Check for broad diffuse dark staining / moisture patches, while rejecting
	// smooth global illumination / shadow gradient ramps via planar R^2 fit.
	if planarRampR2(ds.gray, w, h) < 0.65 {
		sortedGray := make([]float64, len(ds.gray))
		copy(sortedGray, ds.gray)
		sort.Float64s(sortedGray)
		p75 := sortedGray[(len(sortedGray)*3)/4]
		stainPixels := 0
		for i, v := range ds.gray {
			if p75-v >= 28.0 && sobel[i] < 24.0 {
				stainPixels++
			}
		}
		stainRatio := float64(stainPixels) / float64(total)
		if stainRatio >= 0.08 && stainRatio <= 0.65 {
			return cvMetrics{
				decoded:       true,
				crackDetected: false,
				severity:      "None",
				confidence:    clamp(0.60+0.25*clamp(stainRatio, 0, 1), 0.60, 0.85),
				coveragePct:   round2(clamp(crackCoveragePct, 0, 100)),
				pattern:       "Surface Staining / Moisture",
				stainKind:     "moisture",
			}, true
		}
	}

	return cvMetrics{}, false
}

func measureStainClusters(mask []bool, gray, integral, sobel []float64, w, h int, requireSoftEdge bool) (int, int, float64) {
	total := w * h
	visited := make([]bool, total)
	queue := make([]int, 0, 64)
	minCluster := max(12, total/500)

	totalClusterPixels := 0
	largestCluster := 0
	textureSum := 0.0

	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			start := y*w + x
			if !mask[start] || visited[start] {
				continue
			}
			visited[start] = true
			queue = queue[:0]
			queue = append(queue, start)
			compTex := 0.0
			perimSobel := 0.0
			perimCnt := 0
			borderTouch := false

			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				cx, cy := cur%w, cur/w
				if cx <= 2 || cx >= w-3 || cy <= 2 || cy >= h-3 {
					borderTouch = true
				}
				compTex += math.Abs(gray[cur] - windowMean(integral, w, h, cx, cy, 2))
				if !mask[(cy-1)*w+cx] || !mask[(cy+1)*w+cx] || !mask[cy*w+(cx-1)] || !mask[cy*w+(cx+1)] {
					perimSobel += sobel[cur]
					perimCnt++
				}
				for dy := -1; dy <= 1; dy++ {
					ny := cy + dy
					if ny < 1 || ny >= h-1 {
						continue
					}
					for dx := -1; dx <= 1; dx++ {
						nx := cx + dx
						if nx < 1 || nx >= w-1 || (dx == 0 && dy == 0) {
							continue
						}
						nIdx := ny*w + nx
						if mask[nIdx] && !visited[nIdx] {
							visited[nIdx] = true
							queue = append(queue, nIdx)
						}
					}
				}
			}

			count := len(queue)
			if count < minCluster {
				continue
			}
			if requireSoftEdge {
				avgPerimEdge := perimSobel / float64(max(perimCnt, 1))
				// Reject sharp-edged painted objects/fixtures touching the border.
				if borderTouch && avgPerimEdge >= 18.0 {
					continue
				}
			}
			totalClusterPixels += count
			textureSum += compTex
			if count > largestCluster {
				largestCluster = count
			}
		}
	}

	return totalClusterPixels, largestCluster, textureSum
}

// planarRampR2 returns the coefficient of determination (R^2) of fitting a 2D linear
// plane a*x + b*y + c to the image luminance. Smooth global shadow gradients have high
// R^2 (>= 0.70), whereas localized stains/defects have low R^2.
func planarRampR2(gray []float64, w, h int) float64 {
	n := float64(w * h)
	if n < 9 {
		return 0
	}
	meanX := float64(w-1) / 2.0
	meanY := float64(h-1) / 2.0
	sumZ := 0.0
	for _, v := range gray {
		sumZ += v
	}
	meanZ := sumZ / n

	var sxx, syy, sxz, syz, szz float64
	for y := 0; y < h; y++ {
		dy := float64(y) - meanY
		row := y * w
		for x := 0; x < w; x++ {
			dx := float64(x) - meanX
			dz := gray[row+x] - meanZ
			sxx += dx * dx
			syy += dy * dy
			sxz += dx * dz
			syz += dy * dz
			szz += dz * dz
		}
	}
	if szz < 1e-6 || sxx < 1e-6 || syy < 1e-6 {
		return 0
	}
	// Because x and y are centered on a full rectangular grid, sum(dx*dy) == 0.
	a := sxz / sxx
	b := syz / syy
	explained := a*sxz + b*syz
	return clamp(explained/szz, 0, 1)
}

func rgbToHSV(r, g, b float64) (float64, float64, float64) {
	rn, gn, bn := r/255.0, g/255.0, b/255.0
	maxC := max(rn, max(gn, bn))
	minC := min(rn, min(gn, bn))
	delta := maxC - minC

	var h float64
	if delta > 1e-6 {
		switch maxC {
		case rn:
			h = 60.0 * math.Mod((gn-bn)/delta, 6)
		case gn:
			h = 60.0 * (((bn - rn) / delta) + 2)
		case bn:
			h = 60.0 * (((rn - gn) / delta) + 4)
		}
		if h < 0 {
			h += 360.0
		}
	}
	s := 0.0
	if maxC > 1e-6 {
		s = delta / maxC
	}
	return h, s, maxC
}

func meanStdDev(xs []float64) (float64, float64) {
	if len(xs) == 0 {
		return 0, 0
	}
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	mean := sum / float64(len(xs))
	varSum := 0.0
	for _, x := range xs {
		d := x - mean
		varSum += d * d
	}
	return mean, math.Sqrt(varSum / float64(len(xs)))
}

func isGraphicOrLogo(gray, integral, sobel []float64, vividPixels, w, h int) bool {
	total := w * h
	if total == 0 {
		return false
	}

	vividRatio := float64(vividPixels) / float64(total)
	if vividRatio >= 0.12 {
		return true
	}

	// Measure JPEG-resilient near-flat neighborhood ratio (|lum - localMean| <= 6),
	// extreme luminance distribution, and 16-bin luminance histogram.
	nearFlatPixels := 0
	nearBlack := 0
	nearWhite := 0
	midTone := 0
	var bins [16]int
	for y := 0; y < h; y++ {
		row := y * w
		for x := 0; x < w; x++ {
			v := gray[row+x]
			if math.Abs(v-windowMean(integral, w, h, x, y, 2)) <= 6.0 {
				nearFlatPixels++
			}
			if v < 40.0 {
				nearBlack++
			} else if v > 215.0 {
				nearWhite++
			} else {
				midTone++
			}
			idx := int(v) / 16
			if idx < 0 {
				idx = 0
			} else if idx > 15 {
				idx = 15
			}
			bins[idx]++
		}
	}

	nearFlatRatio := float64(nearFlatPixels) / float64(total)
	if vividRatio >= 0.05 && nearFlatRatio >= 0.65 {
		return true
	}

	nearBlackRatio := float64(nearBlack) / float64(total)
	nearWhiteRatio := float64(nearWhite) / float64(total)
	extremeRatio := nearBlackRatio + nearWhiteRatio
	midToneRatio := float64(midTone) / float64(total)

	domBin := 0
	for i := 1; i < len(bins); i++ {
		if bins[i] > bins[domBin] {
			domBin = i
		}
	}
	domCenter := float64(domBin)*16.0 + 8.0

	fgMask := make([]bool, total)
	fgCount := 0
	for i, v := range gray {
		if math.Abs(v-domCenter) >= 35.0 {
			fgMask[i] = true
			fgCount++
		}
	}
	contrastRatio := float64(fgCount) / float64(total)

	// Dark/black-background graphic or logo (e.g. monochrome/metallic emblem on black).
	if nearBlackRatio >= 0.55 && nearFlatRatio >= 0.60 && midToneRatio <= 0.45 {
		return true
	}

	// Bimodal extreme-luminance graphic (e.g. high-contrast white/black logos, text,
	// or emblems with low mid-tone textured surface area, resilient to JPEG ringing).
	if extremeRatio >= 0.75 && midToneRatio <= 0.25 && nearFlatRatio >= 0.60 && contrastRatio >= 0.03 {
		return true
	}

	sortedBins := make([]int, len(bins))
	copy(sortedBins, bins[:])
	sort.Slice(sortedBins, func(i, j int) bool {
		return sortedBins[i] > sortedBins[j]
	})
	top2Ratio := float64(sortedBins[0]+sortedBins[1]) / float64(total)
	top3Ratio := float64(sortedBins[0]+sortedBins[1]+sortedBins[2]) / float64(total)

	if contrastRatio > 0.12 && nearFlatRatio >= 0.65 && (top2Ratio >= 0.75 || top3Ratio >= 0.85) {
		return true
	}

	// Thick solid stroke / filled emblem geometry on a near-flat background:
	// unlike thin 1-4px crack filaments, logo letters and wings contain thick solid
	// interiors (all pixels in a 5x5 neighborhood belong to the foreground shape)
	// bounded by sharp graphic edges.
	if fgCount >= 40 && nearFlatRatio >= 0.60 && contrastRatio >= 0.04 && w >= 5 && h >= 5 {
		deepFgCount := 0
		fgBoundary := 0
		fgSharpBoundary := 0
		for y := 2; y < h-2; y++ {
			row := y * w
			for x := 2; x < w-2; x++ {
				idx := row + x
				if !fgMask[idx] {
					continue
				}
				if !fgMask[(y-1)*w+x] || !fgMask[(y+1)*w+x] || !fgMask[row+x-1] || !fgMask[row+x+1] {
					fgBoundary++
					if sobel[idx] >= 22.0 {
						fgSharpBoundary++
					}
					continue
				}
				allFg := true
				for dy := -2; dy <= 2 && allFg; dy++ {
					nRow := (y + dy) * w
					for dx := -2; dx <= 2; dx++ {
						if !fgMask[nRow+x+dx] {
							allFg = false
							break
						}
					}
				}
				if allFg {
					deepFgCount++
				}
			}
		}
		deepFgRatio := float64(deepFgCount) / float64(fgCount)
		sharpBoundaryRatio := float64(fgSharpBoundary) / float64(max(fgBoundary, 1))
		if deepFgRatio >= 0.30 && (top3Ratio >= 0.75 || sharpBoundaryRatio >= 0.40) {
			return true
		}
	}

	return false
}

func buildIntegralImage(gray []float64, w, h int) []float64 {
	stride := w + 1
	integ := make([]float64, (h+1)*stride)
	for y := 0; y < h; y++ {
		rowSum := 0.0
		for x := 0; x < w; x++ {
			rowSum += gray[y*w+x]
			integ[(y+1)*stride+(x+1)] = integ[y*stride+(x+1)] + rowSum
		}
	}
	return integ
}

func windowMean(integ []float64, w, h, cx, cy, r int) float64 {
	x0 := max(0, cx-r)
	y0 := max(0, cy-r)
	x1 := min(w-1, cx+r)
	y1 := min(h-1, cy+r)
	stride := w + 1
	sum := integ[(y1+1)*stride+(x1+1)] - integ[y0*stride+(x1+1)] - integ[(y1+1)*stride+x0] + integ[y0*stride+x0]
	area := float64((x1 - x0 + 1) * (y1 - y0 + 1))
	return sum / area
}

func inferCategory(text, current string, m cvMetrics) string {
	if hasAny(text, "guardrail", "handrail", "fall hazard", "trip hazard", "firestop", "egress", "scaffold", "asbestos", "unsafe", "ppe", "safety") {
		return "Safety"
	}
	if m.pattern == "Hole / Spalling / Impact Damage" {
		if m.severity == "Severe" || m.coveragePct >= 2.0 || hasAny(text, "slab", "column", "beam", "rebar", "concrete", "foundation", "spall", "masonry", "structural") {
			return "Structural"
		}
		return "Finishing"
	}
	if m.crackDetected && (m.pattern == "Linear / Structural" || m.severity == "Moderate" || m.severity == "Severe") {
		return "Structural"
	}
	if hasAny(text, "crack", "slab", "column", "beam", "rebar", "concrete", "foundation", "spall", "masonry", "footing", "settlement", "structural") {
		return "Structural"
	}
	if hasAny(text, "wire", "wiring", "conduit", "panel", "breaker", "outlet", "socket", "voltage", "grounding", "electrical", "cable", "lighting") {
		return "Electrical"
	}
	if hasAny(text, "pipe", "leak", "water", "drain", "valve", "sewer", "plumbing", "moisture", "damp", "seepage", "flood") {
		return "Plumbing"
	}
	if hasAny(text, "duct", "hvac", "vent", "chiller", "ahu", "damper", "airflow", "condensation", "thermostat", "boiler") {
		return "HVAC"
	}
	if hasAny(text, "paint", "drywall", "plaster", "tile", "grout", "caulk", "trim", "flooring", "ceiling", "finish", "scuff", "chip") {
		return "Finishing"
	}
	if m.crackDetected {
		return "Structural"
	}
	if m.pattern == "Surface Staining / Moisture" {
		if m.stainKind == "rust" {
			return "Finishing"
		}
		return "Plumbing"
	}
	return normalizeCategory(current, "General")
}

func inferSafety(text, category string, m cvMetrics) (bool, string) {
	if hasAny(text, "live wire", "exposed wire", "shock", "arc", "energized") {
		return true, "Potential electrical shock hazard; isolate circuit and restrict access immediately."
	}
	if hasAny(text, "fall hazard", "guardrail", "handrail", "open edge", "scaffold", "overhead", "collapse") || category == "Safety" {
		return true, "Site safety hazard identified; barricade affected zone and notify the site safety officer."
	}
	if m.pattern == "Hole / Spalling / Impact Damage" {
		if m.severity == "Severe" || hasAny(text, "rebar", "spall", "delamination", "load-bearing", "overhead") {
			return true, "Severe wall cavity or concrete spalling detected; inspect for loose debris and verify structural integrity."
		}
		return false, ""
	}
	if m.crackDetected && (m.severity == "Severe" || m.severity == "Moderate" || m.pattern == "Linear / Structural") {
		return true, "Potential structural cracking detected; arrange structural engineer inspection before loading or patching."
	}
	if hasAny(text, "rebar", "spall", "delamination", "settlement", "load-bearing") {
		return true, "Structural integrity concern noted; verify load path with a structural engineer."
	}
	return false, ""
}

func inferPriority(text, current string, m cvMetrics, safetyFlag bool) string {
	if safetyFlag || m.severity == "Severe" || m.severity == "Moderate" {
		return "High"
	}
	if hasAny(text, "urgent", "critical", "active leak", "water ingress", "flood", "exposed", "structural", "hazard") {
		return "High"
	}
	if m.severity == "Hairline" || m.pattern == "Surface Staining / Moisture" {
		return "Medium"
	}
	if normalizePriority(current, "") == "High" {
		return "High"
	}
	if normalizePriority(current, "") == "Medium" {
		return "Medium"
	}
	return "Low"
}

func buildSummary(defect model.Defect, m cvMetrics, category string) string {
	loc := strings.TrimSpace(defect.Location)
	if loc == "" {
		loc = "the inspected area"
	}
	if !m.decoded {
		return fmt.Sprintf("Text-only %s assessment for %s (no decodable JPEG/PNG photo analyzed); attach a clear close-up photo to enable visual crack measurement.", strings.ToLower(category), loc)
	}
	if m.pattern == "Non-construction / Graphic image" {
		return fmt.Sprintf("Offline CV detected a high-contrast graphic or logo rather than a construction surface for %s; upload a site photo or configure GEMINI_API_KEY for full vision AI analysis.", loc)
	}
	if m.pattern == "Hole / Spalling / Impact Damage" {
		return fmt.Sprintf("Detected %s wall hole / spalling impact damage (%.2f%% surface coverage) at %s; recommend cavity depth check, loose material removal, and %s patching.",
			strings.ToLower(m.severity), m.coveragePct, loc, strings.ToLower(category))
	}
	if m.crackDetected {
		return fmt.Sprintf("Detected %s %s cracking (%.2f%% surface coverage) at %s; recommend baseline width measurement and %s remediation review.",
			strings.ToLower(m.severity), strings.ToLower(m.pattern), m.coveragePct, loc, strings.ToLower(category))
	}
	if m.pattern == "Surface Staining / Moisture" {
		if m.stainKind == "rust" {
			return fmt.Sprintf("No distinct structural cracks detected at %s, but reddish-brown rust/corrosion staining (%.2f%% coverage) was observed; inspect underlying steel/anchors and apply corrosion treatment.", loc, m.coveragePct)
		}
		return fmt.Sprintf("No distinct structural cracks detected at %s, but broad surface staining/moisture discoloration was observed; investigate potential water ingress or dampness.", loc)
	}
	return fmt.Sprintf("No obvious surface cracking detected in the analyzed photo for %s; proceed with standard %s trade verification.", loc, strings.ToLower(category))
}

func buildRecommendations(category string, crackDetected bool, severity, pattern string, safetyFlag bool) []string {
	return buildRecommendationsWithStain(category, crackDetected, severity, pattern, "", safetyFlag)
}

func buildRecommendationsWithStain(category string, crackDetected bool, severity, pattern, stainKind string, safetyFlag bool) []string {
	recs := make([]string, 0, 5)
	if pattern == "Hole / Spalling / Impact Damage" {
		recs = append(recs, "Measure cavity diameter and depth with a scale reference and check for concealed utilities or exposed reinforcement.")
		recs = append(recs, "Remove loose, friable plaster, drywall, or spalled concrete back to a sound, clean substrate.")
		if severity == "Severe" || category == "Structural" {
			recs = append(recs, "Have a structural engineer verify load-bearing capacity and specify polymer-modified structural repair mortar.")
		} else {
			recs = append(recs, "Backfill or install a rigid backing patch, apply non-shrink patching compound, sand flush, and prime/repaint to match.")
		}
		if safetyFlag {
			recs = append(recs, "Cordon off any overhead spalling or falling-debris risk zone until loose material is stabilized.")
		}
		return recs
	}
	if crackDetected {
		recs = append(recs, "Measure crack width with a crack comparator card and log baseline dimensions with a scale photo.")
		if severity == "Severe" || severity == "Moderate" || pattern == "Linear / Structural" {
			recs = append(recs, "Install tell-tale crack monitors across the fissure to check for active structural movement.")
			recs = append(recs, "Schedule a structural engineer review before specifying epoxy injection or structural repair mortar.")
		} else {
			recs = append(recs, "Clean loose debris from the hairline fissure and monitor across two inspection cycles for propagation.")
			recs = append(recs, "Seal dormant shrinkage cracks with elastomeric crack filler or low-viscosity resin per manufacturer specs.")
		}
		if safetyFlag {
			recs = append(recs, "Restrict heavy point loads and cordon off any overhead spalling risk zone until cleared.")
		}
		return recs
	}

	if pattern == "Non-construction / Graphic image" {
		recs = append(recs,
			"Upload a clear, well-lit close-up photo of the actual construction surface or defect.",
			"Avoid uploading logos, screenshots, diagrams, or synthetic graphics for visual crack inspection.",
			"Configure GEMINI_API_KEY to enable Gemini Vision AI for full scene verification and defect analysis.",
		)
		return recs
	}

	if pattern == "Surface Staining / Moisture" {
		if stainKind == "rust" {
			recs = append(recs, "Wire-brush or mechanically descale loose rust and inspect underlying fasteners, steel, or rebar cover for section loss.")
			recs = append(recs, "Check for moisture ingress driving corrosion and seal nearby joints, anchors, or penetrations.")
			recs = append(recs, "Apply a rust converter or zinc-rich corrosion-inhibiting primer followed by a protective topcoat.")
			return recs
		}
		recs = append(recs, "Check surface and substrate moisture levels using a calibrated pinless moisture meter.")
		recs = append(recs, "Trace upstream piping, joints, flashing, or slab penetrations to locate the moisture source.")
		recs = append(recs, "Dry the affected zone thoroughly and treat any mold/mildew before applying stain-blocking primer or re-finishing.")
		return recs
	}

	switch category {
	case "Structural":
		recs = append(recs,
			"Inspect adjacent load-bearing elements and connections for signs of settlement or deflection.",
			"Verify concrete cover, reinforcement condition, and joint sealants against structural drawings.",
			"Capture close-up reference photos with a measurement scale for ongoing comparison.",
		)
	case "Electrical":
		recs = append(recs,
			"Verify circuit isolation and lock-out/tag-out before performing any physical inspection or rework.",
			"Check conduit termination, grounding continuity, and enclosure IP rating against electrical code.",
			"Have a licensed electrician test and sign off the circuit before re-energizing.",
		)
	case "Plumbing":
		recs = append(recs,
			"Pressure-test affected supply or drainage lines to confirm there is no concealed leakage.",
			"Inspect pipe supports, valve seals, and waterproofing membranes around penetrations.",
			"Document remediation with post-repair pressure and dry-out verification photos.",
		)
	case "HVAC":
		recs = append(recs,
			"Inspect ductwork insulation, vapour barriers, and condensate drains for continuity and slope.",
			"Verify damper operation and airflow balance against mechanical commissioning sheets.",
			"Seal air leaks with UL-181 rated mastic or foil tape and re-check commissioning readings.",
		)
	case "Finishing":
		recs = append(recs,
			"Prepare the substrate by cleaning, feather-sanding, and priming before applying finish coats.",
			"Verify colour batch, sheen, and joint alignment match the approved architectural finish schedule.",
			"Re-inspect under raking light after curing to confirm defect closure.",
		)
	case "Safety":
		recs = append(recs,
			"Establish immediate physical barriers and warning signage around the hazard area.",
			"Assign corrective action to the responsible trade supervisor with a same-day verification check.",
			"Record photographic proof of corrective measures before reopening the work zone.",
		)
	default:
		recs = append(recs,
			"Capture a close-up photo with a scale reference in good lighting to document defect extent.",
			"Assign a responsible trade owner and target completion date in the defect register.",
			"Verify corrective work against project specifications and attach a closure photo.",
		)
	}
	return recs
}

func cleanRecommendations(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		s := strings.TrimSpace(item)
		if s != "" {
			out = append(out, s)
		}
		if len(out) == 5 {
			break
		}
	}
	return out
}

func normalizeSeverity(v string, crackDetected bool) string {
	switch strings.TrimSpace(v) {
	case "None", "Hairline", "Moderate", "Severe":
		if !crackDetected {
			return "None"
		}
		return strings.TrimSpace(v)
	default:
		if crackDetected {
			return "Hairline"
		}
		return "None"
	}
}

func normalizeCategory(v, fallback string) string {
	for _, candidate := range []string{strings.TrimSpace(v), strings.TrimSpace(fallback)} {
		switch candidate {
		case "General", "Structural", "Electrical", "Plumbing", "HVAC", "Finishing", "Safety":
			return candidate
		}
	}
	return "General"
}

func normalizePriority(v, fallback string) string {
	for _, candidate := range []string{strings.TrimSpace(v), strings.TrimSpace(fallback)} {
		switch candidate {
		case "Low", "Medium", "High":
			return candidate
		}
	}
	return "Medium"
}

func hasAny(text string, keywords ...string) bool {
	for _, kw := range keywords {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}

func clamp(v, lo, hi float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
