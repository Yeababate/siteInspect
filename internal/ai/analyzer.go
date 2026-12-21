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
	recommendations := buildRecommendations(suggestedCategory, metrics.crackDetected, metrics.severity, metrics.pattern, safetyFlag)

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

	gray, vividPixels, w, h := downsampleForAnalysis(img, maxAnalysisDim)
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

	// Compute Sobel gradient magnitude for interior pixels.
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
			sobel[row+x] = math.Hypot(gx, gy) / 4.0
		}
	}

	if isGraphicOrLogo(gray, integral, sobel, vividPixels, w, h) {
		return cvMetrics{
			decoded:       true,
			crackDetected: false,
			severity:      "None",
			confidence:    0.15,
			coveragePct:   0,
			pattern:       "Non-construction / Graphic image",
		}
	}

	// Adaptive local window radius (~5px on typical images, smaller on tiny images).
	radius := 5
	if minDim := min(w, h); minDim < 24 {
		radius = max(2, minDim/5)
	}
	largeRadius := max(radius*3, 15)

	// Identify candidate dark-ridge crack pixels: significantly darker than local
	// neighborhood AND accompanied by strong Sobel edge energy on or adjacent to the pixel.
	// Also track broader dark regions so we can identify thick solid dark interiors
	// (e.g. logo letters, shadows, or solid blocks) and distinguish them from thin filaments.
	candidate := make([]bool, w*h)
	darkRegion := make([]bool, w*h)
	const (
		darkContrastThreshold = 20.0
		edgeEnergyThreshold   = 26.0
	)
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			idx := y*w + x
			if windowMean(integral, w, h, x, y, largeRadius)-gray[idx] >= darkContrastThreshold {
				darkRegion[idx] = true
			}
			localMean := windowMean(integral, w, h, x, y, radius)
			darkContrast := localMean - gray[idx]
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
			if maxEdge >= edgeEnergyThreshold {
				candidate[idx] = true
			}
		}
	}

	// Mark deep solid dark interior pixels (entire 5x5 neighborhood is dark).
	// Real 1-4px crack filaments have almost no deep dark interior, whereas thick
	// logo strokes and solid dark shapes have large deep interiors right beside their edges.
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

	// 8-connected component analysis to filter out isolated pixel noise and
	// evaluate thin-filament geometry, linear connectivity, and branching.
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
				compContrastSum += math.Max(0, windowMean(integral, w, h, cx, cy, radius)-gray[cur])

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

	if crackDetected {
		severity := "Hairline"
		if coveragePct >= 5.0 || (coveragePct >= 2.8 && maxSpan >= min(w, h)/2) {
			severity = "Severe"
		} else if coveragePct >= 1.2 || (coveragePct >= 0.55 && maxSpan >= min(w, h)/3) {
			severity = "Moderate"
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

	// Check for broad dark staining / moisture patches (pixels noticeably darker
	// than the 75th-percentile surface brightness, without sharp crack ridges).
	sortedGray := make([]float64, len(gray))
	copy(sortedGray, gray)
	sort.Float64s(sortedGray)
	p75 := sortedGray[(len(sortedGray)*3)/4]
	stainPixels := 0
	for _, v := range gray {
		if p75-v >= 28.0 {
			stainPixels++
		}
	}
	stainRatio := float64(stainPixels) / float64(totalPixels)
	if stainRatio >= 0.08 {
		return cvMetrics{
			decoded:       true,
			crackDetected: false,
			severity:      "None",
			confidence:    clamp(0.60+0.25*clamp(stainRatio, 0, 1), 0.60, 0.85),
			coveragePct:   round2(clamp(coveragePct, 0, 100)),
			pattern:       "Surface Staining / Moisture",
		}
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

func downsampleForAnalysis(img image.Image, maxDim int) ([]float64, int, int, int) {
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, 0, 0, 0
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
	gray := make([]float64, dstW*dstH)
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
			// Rec. 601 luminance scaled to 0..255.
			gray[row+x] = 0.299*r + 0.587*g + 0.114*bl

			maxC := max(r, max(g, bl))
			minC := min(r, min(g, bl))
			chroma := maxC - minC
			if maxC >= 60.0 && chroma >= 65.0 && (chroma/maxC) >= 0.55 {
				vividPixels++
			}
		}
	}
	return gray, vividPixels, dstW, dstH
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
	if m.crackDetected {
		return fmt.Sprintf("Detected %s %s cracking (%.2f%% surface coverage) at %s; recommend baseline width measurement and %s remediation review.",
			strings.ToLower(m.severity), strings.ToLower(m.pattern), m.coveragePct, loc, strings.ToLower(category))
	}
	if m.pattern == "Surface Staining / Moisture" {
		return fmt.Sprintf("No distinct structural cracks detected at %s, but broad surface staining/moisture contrast was observed; investigate potential water ingress.", loc)
	}
	return fmt.Sprintf("No obvious surface cracking detected in the analyzed photo for %s; proceed with standard %s trade verification.", loc, strings.ToLower(category))
}

func buildRecommendations(category string, crackDetected bool, severity, pattern string, safetyFlag bool) []string {
	recs := make([]string, 0, 5)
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
		recs = append(recs, "Check surface and substrate moisture levels using a calibrated pinless moisture meter.")
		recs = append(recs, "Trace upstream piping, joints, flashing, or slab penetrations to locate the moisture source.")
		recs = append(recs, "Dry the affected zone thoroughly before applying stain-blocking primer or re-finishing.")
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
