package pdf

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"math"
	"strings"
	"unicode"

	"siteinspect/internal/model"
)

const (
	pageWidth    = 595.0
	pageHeight   = 842.0
	marginX      = 40.0
	rightX       = pageWidth - marginX
	contentWidth = pageWidth - 2*marginX
	bottomLimit  = 58.0
)

type rgb [3]float64

var (
	colorAccent      = rgb{0.380, 0.000, 0.996} // #6100fe
	colorAccentSoft  = rgb{0.949, 0.925, 1.000} // #f2ecff
	colorAccentText  = rgb{0.314, 0.000, 0.839} // #5000d6
	colorInk         = rgb{0.078, 0.090, 0.078} // #141714
	colorBody        = rgb{0.216, 0.239, 0.212} // #373d36
	colorMuted       = rgb{0.333, 0.361, 0.329} // #555c54
	colorBorder      = rgb{0.890, 0.906, 0.886} // #e3e7e2
	colorSurface     = rgb{0.980, 0.984, 0.980} // #fafbfa
	colorWhite       = rgb{1.000, 1.000, 1.000}
	colorRedFill     = rgb{0.992, 0.925, 0.918} // #fdecea
	colorRedText     = rgb{0.706, 0.137, 0.094} // #b42318
	colorAmberFill   = rgb{0.996, 0.957, 0.902} // #fef4e6
	colorAmberText   = rgb{0.604, 0.357, 0.075} // #9a5b13
	colorBlueFill    = rgb{0.933, 0.957, 1.000} // #eef4ff
	colorBlueText    = rgb{0.114, 0.306, 0.847} // #1d4ed8
	colorGreenFill   = rgb{0.933, 0.965, 0.933} // #eef6ee
	colorGreenText   = rgb{0.129, 0.431, 0.224} // #216e39
	colorNeutralFill = rgb{0.953, 0.957, 0.965} // #f3f4f6
)

// Report contains the project, summary, floor plans, and filtered defect data for PDF rendering.
type Report struct {
	ProjectName     string
	ProjectCode     string
	ProjectLocation string
	PreparedBy      string
	GeneratedAt     string
	FilterSummary   string
	Summary         model.Summary
	FloorPlans      []FloorPlanSection
	Defects         []DefectItem
}

// EmbeddedImage holds raw JPEG or PNG bytes for embedding in the PDF report.
type EmbeddedImage struct {
	Caption string
	Data    []byte // raw JPEG or PNG bytes
}

// FloorPlanSection pairs a floor plan image with the defects pinned onto it.
type FloorPlanSection struct {
	Name      string
	Level     string
	ImageData []byte // raw JPEG or PNG bytes
	Pins      []model.Defect
}

// DefectItem pairs a defect record with resolved floor plan, notes count, and photos.
type DefectItem struct {
	Defect        model.Defect
	FloorPlanName string
	NotesCount    int
	Photos        []EmbeddedImage
}

type preparedJPEG struct {
	jpegBytes []byte
	width     int
	height    int
}

type pdfImage struct {
	name      string
	width     int
	height    int
	jpegBytes []byte
}

type pdfPage struct {
	buf      *bytes.Buffer
	images   []string
	imageSet map[string]struct{}
}

type pdfRegistry struct {
	images []pdfImage
	pages  []*pdfPage
	cur    *pdfPage
}

func (reg *pdfRegistry) addImage(p preparedJPEG) string {
	name := fmt.Sprintf("Im%d", len(reg.images)+1)
	reg.images = append(reg.images, pdfImage{
		name:      name,
		width:     p.width,
		height:    p.height,
		jpegBytes: p.jpegBytes,
	})
	if reg.cur != nil {
		if _, exists := reg.cur.imageSet[name]; !exists {
			reg.cur.imageSet[name] = struct{}{}
			reg.cur.images = append(reg.cur.images, name)
		}
	}
	return name
}

// Generate renders a multi-page A4 PDF 1.4 defect report using only the Go standard library.
func Generate(r Report) ([]byte, error) {
	projectName := sanitizeSingleLine(r.ProjectName)
	if projectName == "" {
		projectName = "Main Site"
	}
	projectCode := sanitizeSingleLine(r.ProjectCode)
	projectLocation := sanitizeSingleLine(r.ProjectLocation)
	preparedBy := sanitizeSingleLine(r.PreparedBy)
	generatedAt := sanitizeSingleLine(r.GeneratedAt)
	filterSummary := sanitizeSingleLine(r.FilterSummary)
	if filterSummary == "" {
		filterSummary = "All defects"
	}

	var preparedPlans []preparedFloorPlan
	for _, fp := range r.FloorPlans {
		if pf, ok := prepareFloorPlanCard(fp); ok {
			preparedPlans = append(preparedPlans, pf)
		}
	}

	reg := &pdfRegistry{}
	startPage := func(continuation bool, subtitle string) float64 {
		p := &pdfPage{
			buf:      &bytes.Buffer{},
			imageSet: make(map[string]struct{}),
		}
		reg.pages = append(reg.pages, p)
		reg.cur = p
		// Top accent bar across the full width.
		drawRect(p.buf, 0, pageHeight-4, pageWidth, 4, &colorAccent, nil, 0)
		if !continuation {
			return renderFirstPageHeader(p.buf, projectName, projectCode, projectLocation, preparedBy, generatedAt, filterSummary, r.Summary)
		}
		return renderContinuationHeader(p.buf, projectName, subtitle)
	}

	cursorY := startPage(false, "")

	if len(preparedPlans) > 0 {
		planCountLabel := fmt.Sprintf("%d plans", len(preparedPlans))
		if len(preparedPlans) == 1 {
			planCountLabel = "1 plan"
		}
		cursorY = renderSectionHeading(reg.cur.buf, cursorY, "PINNED FLOOR PLANS", planCountLabel)
		for _, pf := range preparedPlans {
			if cursorY-pf.height < bottomLimit {
				cursorY = startPage(true, "Pinned floor plans (continued)")
			}
			renderFloorPlanCard(reg, cursorY, pf)
			cursorY -= pf.height + 10
		}
		if cursorY-76 < bottomLimit {
			cursorY = startPage(true, "Defect register (continued)")
		} else {
			cursorY -= 6
		}
	}

	countLabel := fmt.Sprintf("%d items", len(r.Defects))
	if len(r.Defects) == 1 {
		countLabel = "1 item"
	}
	cursorY = renderSectionHeading(reg.cur.buf, cursorY, "DEFECT REGISTER", countLabel)

	if len(r.Defects) == 0 {
		boxH := 56.0
		drawRect(reg.cur.buf, marginX, cursorY-boxH, contentWidth, boxH, &colorSurface, &colorBorder, 0.75)
		msg := "No defects match the selected filters."
		w := estimateTextWidth(msg, "F1", 10)
		drawText(reg.cur.buf, "F1", 10, marginX+(contentWidth-w)/2, cursorY-boxH/2-3, colorMuted, msg)
	} else {
		for _, item := range r.Defects {
			card := prepareDefectCard(item)
			if cursorY-card.height < bottomLimit {
				cursorY = startPage(true, "Defect register (continued)")
			}
			renderDefectCard(reg, cursorY, card)
			cursorY -= card.height + 8
		}
	}

	totalPages := len(reg.pages)
	for i, p := range reg.pages {
		renderFooter(p.buf, projectName, i+1, totalPages)
	}

	return assemblePDF(reg.pages, reg.images), nil
}

func renderFirstPageHeader(
	buf *bytes.Buffer,
	projectName, projectCode, projectLocation, preparedBy, generatedAt, filterSummary string,
	summary model.Summary,
) float64 {
	// Left block: eyebrow, project name (+ optional code pill), location.
	drawText(buf, "F2", 8.5, marginX, 818, colorAccent, "SITEINSPECT  DEFECT REPORT")

	nameLines := wrapTextToWidth(projectName, "F2", 16.5, 295, 2)
	y := 796.0
	for idx, line := range nameLines {
		drawText(buf, "F2", 16.5, marginX, y, colorInk, line)
		if idx == 0 && projectCode != "" {
			lineW := estimateTextWidth(line, "F2", 16.5)
			badgeW := estimateTextWidth(projectCode, "F4", 8) + 12
			if marginX+lineW+8+badgeW <= marginX+305 {
				drawBadge(buf, marginX+lineW+8, y-2, badgeW, 14, colorAccentSoft, colorAccentText, "F4", 8, projectCode)
				projectCode = ""
			}
		}
		y -= 19
	}
	if projectCode != "" {
		badgeW := estimateTextWidth(projectCode, "F4", 8) + 12
		drawBadge(buf, marginX, y+2, badgeW, 14, colorAccentSoft, colorAccentText, "F4", 8, projectCode)
		y -= 16
	}
	if projectLocation != "" {
		locLines := wrapTextToWidth(projectLocation, "F1", 9, 295, 1)
		drawText(buf, "F1", 9, marginX, y+2, colorMuted, locLines[0])
		y -= 14
	}
	leftBottom := y

	// Right block: metadata right-aligned.
	ry := 818.0
	if generatedAt != "" {
		drawTextRight(buf, "F1", 8.2, rightX, ry, colorMuted, "Generated: "+generatedAt)
		ry -= 12
	}
	if preparedBy != "" {
		prepLines := wrapTextToWidth("Prepared by: "+preparedBy, "F1", 8.2, 200, 1)
		drawTextRight(buf, "F1", 8.2, rightX, ry, colorMuted, prepLines[0])
		ry -= 12
	}
	scopeLines := wrapTextToWidth("Scope: "+filterSummary, "F1", 8.2, 200, 2)
	for _, sl := range scopeLines {
		drawTextRight(buf, "F1", 8.2, rightX, ry, colorMuted, sl)
		ry -= 11
	}
	rightBottom := ry

	dividerY := leftBottom
	if rightBottom < dividerY {
		dividerY = rightBottom
	}
	dividerY -= 4
	drawLine(buf, marginX, dividerY, rightX, dividerY, colorBorder, 0.75)

	// Summary metrics row (5 boxes).
	boxTop := dividerY - 12
	boxH := 44.0
	boxY := boxTop - boxH
	gap := 8.0
	boxW := (contentWidth - 4*gap) / 5.0

	metrics := []struct {
		label string
		value int
		color rgb
	}{
		{"TOTAL", summary.Total, colorInk},
		{"OPEN", summary.Open, colorAccentText},
		{"IN PROGRESS", summary.InProgress, colorBlueText},
		{"READY FOR REVIEW", summary.ReadyForReview, colorAmberText},
		{"RESOLVED", summary.Resolved, colorGreenText},
	}
	for i, m := range metrics {
		bx := marginX + float64(i)*(boxW+gap)
		drawRect(buf, bx, boxY, boxW, boxH, &colorSurface, &colorBorder, 0.6)
		valStr := fmt.Sprintf("%d", m.value)
		valCol := m.color
		if m.value == 0 && i > 0 {
			valCol = colorMuted
		}
		vw := estimateTextWidth(valStr, "F2", 15)
		drawText(buf, "F2", 15, bx+(boxW-vw)/2, boxY+21, valCol, valStr)

		lw := estimateTextWidth(m.label, "F2", 6.5)
		drawText(buf, "F2", 6.5, bx+(boxW-lw)/2, boxY+8, colorMuted, m.label)
	}

	// Subtitle metrics row.
	subY := boxY - 15
	highText := fmt.Sprintf("High priority open: %d", summary.HighOpen)
	drawText(buf, "F1", 8.5, marginX, subY, colorBody, highText)
	sepX := marginX + estimateTextWidth(highText, "F1", 8.5) + 8
	drawText(buf, "F1", 8.5, sepX, subY, colorMuted, "|")
	overdueText := fmt.Sprintf("Overdue: %d", summary.Overdue)
	overdueFont := "F1"
	overdueCol := colorBody
	if summary.Overdue > 0 {
		overdueFont = "F2"
		overdueCol = colorRedText
	}
	drawText(buf, overdueFont, 8.5, sepX+10, subY, overdueCol, overdueText)

	return subY - 22
}

func renderSectionHeading(buf *bytes.Buffer, secY float64, title, rightLabel string) float64 {
	drawText(buf, "F2", 9, marginX, secY, colorMuted, title)
	if rightLabel != "" {
		drawTextRight(buf, "F1", 8.5, rightX, secY, colorMuted, rightLabel)
	}
	drawLine(buf, marginX, secY-6, rightX, secY-6, colorBorder, 0.75)
	return secY - 16
}

func renderContinuationHeader(buf *bytes.Buffer, projectName, subtitle string) float64 {
	if subtitle == "" {
		subtitle = "Defect register (continued)"
	}
	drawText(buf, "F2", 8, marginX, 818, colorAccent, "SITEINSPECT")
	titleLines := wrapTextToWidth(projectName, "F2", 10, 280, 1)
	drawText(buf, "F2", 10, marginX+66, 818, colorInk, titleLines[0])
	drawTextRight(buf, "F1", 8.5, rightX, 818, colorMuted, subtitle)
	drawLine(buf, marginX, 808, rightX, 808, colorBorder, 0.75)
	return 794
}

func renderFooter(buf *bytes.Buffer, projectName string, pageNum, totalPages int) {
	drawLine(buf, marginX, 46, rightX, 46, colorBorder, 0.6)
	left := "SiteInspect -- " + projectName
	leftLines := wrapTextToWidth(left, "F1", 8, 380, 1)
	drawText(buf, "F1", 8, marginX, 32, colorMuted, leftLines[0])
	drawTextRight(buf, "F1", 8, rightX, 32, colorMuted, fmt.Sprintf("Page %d of %d", pageNum, totalPages))
}

type defectBadge struct {
	text string
	fill rgb
	fg   rgb
	w    float64
}

type preparedCard struct {
	idLabel    string
	idW        float64
	titleLines []string
	metaLines  []string
	descLines  []string
	badges     []defectBadge
	photos     []preparedJPEG
	accentCol  rgb
	height     float64
}

type preparedFloorPlan struct {
	name        string
	level       string
	image       preparedJPEG
	pins        []model.Defect
	drawW       float64
	drawH       float64
	viewportH   float64
	legendLines []string
	height      float64
}

const (
	maxFloorPlanImgWidth  = 1100
	maxFloorPlanImgHeight = 1100
	floorPlanJPEGQuality  = 84

	maxDefectPhotoWidth  = 480
	maxDefectPhotoHeight = 480
	defectPhotoQuality   = 80
	maxDefectPhotosShown = 4
)

func prepareFloorPlanCard(fp FloorPlanSection) (preparedFloorPlan, bool) {
	if len(fp.Pins) == 0 || len(fp.ImageData) == 0 {
		return preparedFloorPlan{}, false
	}
	imgBytes, w, h, ok := prepareJPEG(fp.ImageData, maxFloorPlanImgWidth, maxFloorPlanImgHeight, floorPlanJPEGQuality)
	if !ok {
		return preparedFloorPlan{}, false
	}

	const viewportW = contentWidth - 20.0
	const maxImgH = 260.0
	scale := math.Min(viewportW/float64(w), maxImgH/float64(h))
	drawW := float64(w) * scale
	drawH := float64(h) * scale
	viewportH := math.Max(drawH, 120.0)

	legendEntries := make([]string, 0, len(fp.Pins))
	for _, d := range fp.Pins {
		title := sanitizeSingleLine(d.Title)
		if title == "" {
			title = "(Untitled)"
		}
		st := sanitizeSingleLine(d.Status)
		if st != "" {
			legendEntries = append(legendEntries, fmt.Sprintf("#%03d %s (%s)", d.ID, title, st))
		} else {
			legendEntries = append(legendEntries, fmt.Sprintf("#%03d %s", d.ID, title))
		}
	}
	legendLines := wrapTextToWidth(strings.Join(legendEntries, "  |  "), "F1", 8.0, viewportW, 6)

	cardH := 30.0 + viewportH + 10.0
	if len(legendLines) > 0 {
		cardH = 41.0 + viewportH + float64(len(legendLines))*11.0
	}

	name := sanitizeSingleLine(fp.Name)
	if name == "" {
		name = "Floor Plan"
	}

	return preparedFloorPlan{
		name:        name,
		level:       sanitizeSingleLine(fp.Level),
		image:       preparedJPEG{jpegBytes: imgBytes, width: w, height: h},
		pins:        fp.Pins,
		drawW:       drawW,
		drawH:       drawH,
		viewportH:   viewportH,
		legendLines: legendLines,
		height:      cardH,
	}, true
}

func renderFloorPlanCard(reg *pdfRegistry, topY float64, pf preparedFloorPlan) {
	buf := reg.cur.buf
	bottomY := topY - pf.height
	drawRect(buf, marginX, bottomY, contentWidth, pf.height, &colorWhite, &colorBorder, 0.6)

	headerY := topY - 20.0
	titleText := pf.name
	titleLines := wrapTextToWidth(titleText, "F2", 10.0, 310, 1)
	drawText(buf, "F2", 10.0, marginX+10, headerY, colorInk, titleLines[0])
	if pf.level != "" {
		titleW := estimateTextWidth(titleLines[0], "F2", 10.0)
		badgeW := estimateTextWidth(pf.level, "F4", 7.5) + 10
		if marginX+10+titleW+8+badgeW <= rightX-130 {
			drawBadge(buf, marginX+10+titleW+8, headerY-2.5, badgeW, 13, colorAccentSoft, colorAccentText, "F4", 7.5, pf.level)
		}
	}

	pinLabel := fmt.Sprintf("%d pinned defects", len(pf.pins))
	if len(pf.pins) == 1 {
		pinLabel = "1 pinned defect"
	}
	drawTextRight(buf, "F1", 8.2, rightX-10, headerY, colorMuted, pinLabel)

	viewportX := marginX + 10.0
	viewportW := contentWidth - 20.0
	viewportTop := topY - 30.0
	viewportY := viewportTop - pf.viewportH
	drawRect(buf, viewportX, viewportY, viewportW, pf.viewportH, &colorSurface, &colorBorder, 0.6)

	imgName := reg.addImage(pf.image)
	imgX := viewportX + (viewportW-pf.drawW)/2
	imgY := viewportY + (pf.viewportH-pf.drawH)/2
	drawImage(buf, imgName, imgX, imgY, pf.drawW, pf.drawH)

	for _, d := range pf.pins {
		px := imgX + clamp01(d.PinX)*pf.drawW
		py := imgY + (1.0-clamp01(d.PinY))*pf.drawH
		fill := pinStatusColor(d.Status)
		drawCircle(buf, px, py, 8.5, &fill, &colorWhite, 1.4)

		idText := fmt.Sprintf("%d", d.ID)
		fontSize := 7.5
		if d.ID >= 1000 {
			fontSize = 6.0
		} else if d.ID >= 100 {
			fontSize = 6.8
		}
		tw := estimateTextWidth(idText, "F2", fontSize)
		drawText(buf, "F2", fontSize, px-tw/2, py-fontSize*0.35, colorWhite, idText)
	}

	if len(pf.legendLines) > 0 {
		ly := viewportY - 14.0
		for _, ll := range pf.legendLines {
			drawText(buf, "F1", 8.0, viewportX, ly, colorMuted, ll)
			ly -= 11.0
		}
	}
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func pinStatusColor(status string) rgb {
	switch status {
	case "In progress":
		return rgb{0.851, 0.467, 0.024} // #d97706
	case "Ready for review":
		return colorBlueText // #1d4ed8
	case "Resolved":
		return colorGreenText // #216e39
	default:
		return colorAccent // #6100fe
	}
}

func prepareDefectCard(item DefectItem) preparedCard {
	d := item.Defect
	idLabel := fmt.Sprintf("#%03d", d.ID)
	idW := estimateTextWidth(idLabel, "F4", 9.5) + 8

	var badges []defectBadge
	if d.Overdue {
		text := "OVERDUE"
		badges = append(badges, defectBadge{
			text: text,
			fill: colorRedFill,
			fg:   colorRedText,
			w:    estimateTextWidth(text, "F2", 7.2) + 10,
		})
	}
	if p := sanitizeSingleLine(d.Priority); p != "" {
		fill, fg := priorityStyle(p)
		badges = append(badges, defectBadge{
			text: p,
			fill: fill,
			fg:   fg,
			w:    estimateTextWidth(p, "F2", 7.5) + 10,
		})
	}
	if st := sanitizeSingleLine(d.Status); st != "" {
		fill, fg := statusStyle(st)
		badges = append(badges, defectBadge{
			text: st,
			fill: fill,
			fg:   fg,
			w:    estimateTextWidth(st, "F2", 7.5) + 10,
		})
	}

	var badgesTotalW float64
	for i, b := range badges {
		if i > 0 {
			badgesTotalW += 5
		}
		badgesTotalW += b.w
	}

	const padLeft = 14.0
	const padRight = 12.0
	textStartX := marginX + padLeft
	cardRightText := rightX - padRight
	titleStartX := textStartX + idW
	firstLineTitleMaxW := cardRightText - titleStartX - badgesTotalW - 10
	if firstLineTitleMaxW < 150 {
		firstLineTitleMaxW = 150
	}

	title := sanitizeSingleLine(d.Title)
	if title == "" {
		title = "(Untitled defect)"
	}
	titleLines := wrapTextToWidth(title, "F2", 10.5, firstLineTitleMaxW, 3)

	var photos []preparedJPEG
	for _, ph := range item.Photos {
		if len(photos) >= maxDefectPhotosShown {
			break
		}
		if jb, w, h, ok := prepareJPEG(ph.Data, maxDefectPhotoWidth, maxDefectPhotoHeight, defectPhotoQuality); ok {
			photos = append(photos, preparedJPEG{jpegBytes: jb, width: w, height: h})
		}
	}

	totalPhotos := d.PhotoCount
	if len(item.Photos) > totalPhotos {
		totalPhotos = len(item.Photos)
	}
	extraPhotos := 0
	if totalPhotos > maxDefectPhotosShown {
		extraPhotos = totalPhotos - maxDefectPhotosShown
	}

	var metaParts []string
	if loc := sanitizeSingleLine(d.Location); loc != "" {
		metaParts = append(metaParts, "Location: "+loc)
	}
	if cat := sanitizeSingleLine(d.Category); cat != "" {
		metaParts = append(metaParts, "Category: "+cat)
	}
	if asg := sanitizeSingleLine(d.Assignee); asg != "" {
		metaParts = append(metaParts, "Assignee: "+asg)
	}
	if due := sanitizeSingleLine(d.DueDate); due != "" {
		metaParts = append(metaParts, "Due: "+due)
	}
	if fp := sanitizeSingleLine(item.FloorPlanName); fp != "" {
		metaParts = append(metaParts, "Floor plan: "+fp)
	}
	if totalPhotos > 0 {
		if extraPhotos > 0 {
			metaParts = append(metaParts, fmt.Sprintf("Photos: %d (+%d more)", totalPhotos, extraPhotos))
		} else {
			metaParts = append(metaParts, fmt.Sprintf("Photos: %d", totalPhotos))
		}
	}
	if item.NotesCount > 0 {
		metaParts = append(metaParts, fmt.Sprintf("Notes: %d", item.NotesCount))
	}

	metaMaxW := cardRightText - textStartX
	var metaLines []string
	if len(metaParts) > 0 {
		metaLines = wrapTextToWidth(strings.Join(metaParts, "  |  "), "F1", 8.4, metaMaxW, 3)
	}

	descLines := wrapMultilineToWidth(d.Description, "F1", 8.8, metaMaxW, 6)

	h := 11.0 + float64(len(titleLines))*13.5
	if len(metaLines) > 0 {
		h += 3.0 + float64(len(metaLines))*11.5
	}
	if len(descLines) > 0 {
		h += 4.0 + float64(len(descLines))*11.5
	}
	if len(photos) > 0 {
		h += 8.0 + 82.0 + 2.0
	}
	h += 8.0

	return preparedCard{
		idLabel:    idLabel,
		idW:        idW,
		titleLines: titleLines,
		metaLines:  metaLines,
		descLines:  descLines,
		badges:     badges,
		photos:     photos,
		accentCol:  cardAccentColor(d),
		height:     h,
	}
}

func renderDefectCard(reg *pdfRegistry, topY float64, c preparedCard) {
	buf := reg.cur.buf
	bottomY := topY - c.height
	drawRect(buf, marginX, bottomY, contentWidth, c.height, &colorWhite, &colorBorder, 0.6)
	drawRect(buf, marginX, bottomY, 3, c.height, &c.accentCol, nil, 0)

	const padLeft = 14.0
	const padRight = 12.0
	textX := marginX + padLeft
	cardRightText := rightX - padRight

	lineY := topY - 17.5
	drawText(buf, "F4", 9.5, textX, lineY, colorAccentText, c.idLabel)

	// Right-aligned badges on top line.
	bx := cardRightText
	for i := len(c.badges) - 1; i >= 0; i-- {
		b := c.badges[i]
		bx -= b.w
		font := "F2"
		size := 7.5
		if b.text == "OVERDUE" {
			size = 7.2
		}
		drawBadge(buf, bx, lineY-3.5, b.w, 13.5, b.fill, b.fg, font, size, b.text)
		bx -= 5
	}

	titleX := textX + c.idW
	for _, tl := range c.titleLines {
		drawText(buf, "F2", 10.5, titleX, lineY, colorInk, tl)
		lineY -= 13.5
	}

	if len(c.metaLines) > 0 {
		lineY -= 3.0
		for _, ml := range c.metaLines {
			drawText(buf, "F1", 8.4, textX, lineY, colorMuted, ml)
			lineY -= 11.5
		}
	}

	if len(c.descLines) > 0 {
		lineY -= 4.0
		for _, dl := range c.descLines {
			drawText(buf, "F1", 8.8, textX, lineY, colorBody, dl)
			lineY -= 11.5
		}
	}

	if len(c.photos) > 0 {
		const slotGap = 8.0
		const slotH = 82.0
		slotW := (cardRightText - textX - 3*slotGap) / 4.0
		sy := bottomY + 10.0
		for i, p := range c.photos {
			sx := textX + float64(i)*(slotW+slotGap)
			drawRect(buf, sx, sy, slotW, slotH, &colorSurface, &colorBorder, 0.5)

			innerW := slotW - 4.0
			innerH := slotH - 4.0
			scale := math.Min(innerW/float64(p.width), innerH/float64(p.height))
			dw := float64(p.width) * scale
			dh := float64(p.height) * scale
			dx := sx + (slotW-dw)/2
			dy := sy + (slotH-dh)/2

			imgName := reg.addImage(p)
			drawImage(buf, imgName, dx, dy, dw, dh)
		}
	}
}

func priorityStyle(priority string) (rgb, rgb) {
	switch priority {
	case "High":
		return colorRedFill, colorRedText
	case "Medium":
		return colorAmberFill, colorAmberText
	case "Low":
		return colorGreenFill, colorGreenText
	default:
		return colorNeutralFill, colorBody
	}
}

func statusStyle(status string) (rgb, rgb) {
	switch status {
	case "Open":
		return colorAccentSoft, colorAccentText
	case "In progress":
		return colorBlueFill, colorBlueText
	case "Ready for review":
		return colorAmberFill, colorAmberText
	case "Resolved":
		return colorGreenFill, colorGreenText
	default:
		return colorNeutralFill, colorBody
	}
}

func cardAccentColor(d model.Defect) rgb {
	if d.Overdue {
		return colorRedText
	}
	switch d.Status {
	case "Resolved":
		return colorGreenText
	case "Ready for review":
		return colorAmberText
	case "In progress":
		return colorBlueText
	default:
		return colorAccent
	}
}

func drawBadge(buf *bytes.Buffer, x, y, w, h float64, fill, fg rgb, font string, size float64, text string) {
	drawRect(buf, x, y, w, h, &fill, nil, 0)
	tw := estimateTextWidth(text, font, size)
	tx := x + (w-tw)/2
	ty := y + (h-size)/2 + 1.5
	drawText(buf, font, size, tx, ty, fg, text)
}

func drawRect(buf *bytes.Buffer, x, y, w, h float64, fill *rgb, stroke *rgb, lineWidth float64) {
	if fill == nil && stroke == nil {
		return
	}
	buf.WriteString("q\n")
	if fill != nil {
		fmt.Fprintf(buf, "%.3f %.3f %.3f rg\n", fill[0], fill[1], fill[2])
	}
	if stroke != nil {
		if lineWidth <= 0 {
			lineWidth = 0.5
		}
		fmt.Fprintf(buf, "%.2f w %.3f %.3f %.3f RG\n", lineWidth, stroke[0], stroke[1], stroke[2])
	}
	fmt.Fprintf(buf, "%.2f %.2f %.2f %.2f re ", x, y, w, h)
	switch {
	case fill != nil && stroke != nil:
		buf.WriteString("B\n")
	case fill != nil:
		buf.WriteString("f\n")
	default:
		buf.WriteString("S\n")
	}
	buf.WriteString("Q\n")
}

func drawLine(buf *bytes.Buffer, x1, y1, x2, y2 float64, stroke rgb, lineWidth float64) {
	if lineWidth <= 0 {
		lineWidth = 0.5
	}
	fmt.Fprintf(buf, "q %.2f w %.3f %.3f %.3f RG %.2f %.2f m %.2f %.2f l S Q\n",
		lineWidth, stroke[0], stroke[1], stroke[2], x1, y1, x2, y2)
}

func drawText(buf *bytes.Buffer, font string, size, x, y float64, color rgb, text string) {
	if text == "" {
		return
	}
	fmt.Fprintf(buf, "BT /%s %.2f Tf %.3f %.3f %.3f rg 1 0 0 1 %.2f %.2f Tm %s Tj ET\n",
		font, size, color[0], color[1], color[2], x, y, pdfLiteral(text))
}

func drawTextRight(buf *bytes.Buffer, font string, size, rx, y float64, color rgb, text string) {
	w := estimateTextWidth(text, font, size)
	drawText(buf, font, size, rx-w, y, color, text)
}

// sanitizeSingleLine normalizes punctuation and strips control characters/newlines for single-line text.
func sanitizeSingleLine(s string) string {
	cleaned := sanitizePreservingNewlines(s)
	cleaned = strings.ReplaceAll(cleaned, "\n", " ")
	return strings.TrimSpace(cleaned)
}

// sanitizePreservingNewlines transliterates common Unicode punctuation to clean ASCII,
// normalizes CRLF to LF, and strips control characters.
func sanitizePreservingNewlines(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '\r':
			continue
		case '\n':
			b.WriteByte('\n')
		case '\t', '\u00A0':
			b.WriteByte(' ')
		case '\u2014': // em-dash
			b.WriteString("--")
		case '\u2013', '\u2212': // en-dash, minus
			b.WriteByte('-')
		case '\u00B7': // middot
			b.WriteByte('|')
		case '\u2022': // bullet
			b.WriteByte('*')
		case '\u2018', '\u2019', '\u201A':
			b.WriteByte('\'')
		case '\u201C', '\u201D', '\u201E':
			b.WriteByte('"')
		case '\u2026':
			b.WriteString("...")
		default:
			if unicode.IsControl(r) {
				continue
			}
			if r >= 0x20 && r <= 0x7E {
				b.WriteRune(r)
			} else if r >= 0xA0 && r <= 0xFF {
				// Valid single-byte WinAnsi character matching ISO-8859-1 code points.
				b.WriteByte(byte(r))
			} else {
				b.WriteByte('?')
			}
		}
	}
	return b.String()
}

// pdfLiteral encodes an already-sanitized WinAnsi/ASCII string as a PDF literal string.
func pdfLiteral(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 4)
	b.WriteByte('(')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\', '(', ')':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			if c >= 0x20 || c >= 0xA0 {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte(')')
	return b.String()
}

func estimateCharWidth(b byte, font string, size float64) float64 {
	if font == "F3" || font == "F4" {
		return 0.60 * size
	}
	var factor float64
	switch b {
	case ' ', 'i', 'l', 't', 'f', 'j', 'r', 'I', '.', ',', ':', ';', '\'', '|', '!', '(', ')':
		factor = 0.28
	case 'm', 'w', 'M', 'W', 'G', 'Q', 'O', 'D', '@', '%', '&':
		factor = 0.78
	default:
		if b >= 'A' && b <= 'Z' {
			factor = 0.66
		} else {
			factor = 0.50
		}
	}
	if font == "F2" {
		factor *= 1.05
	}
	return factor * size
}

func estimateTextWidth(text, font string, size float64) float64 {
	var total float64
	for i := 0; i < len(text); i++ {
		total += estimateCharWidth(text[i], font, size)
	}
	return total
}

func wrapTextToWidth(text, font string, size, maxWidth float64, maxLines int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	var cur strings.Builder

	flush := func() {
		if cur.Len() > 0 {
			lines = append(lines, cur.String())
			cur.Reset()
		}
	}

	for idx, w := range words {
		if estimateTextWidth(w, font, size) > maxWidth {
			if cur.Len() > 0 {
				flush()
				if maxLines > 0 && len(lines) >= maxLines {
					lines[maxLines-1] = truncateToWidth(lines[maxLines-1], font, size, maxWidth)
					return lines
				}
			}
			chunks := breakLongWord(w, font, size, maxWidth)
			for ci, ch := range chunks {
				if maxLines > 0 && len(lines) >= maxLines {
					lines[maxLines-1] = truncateToWidth(lines[maxLines-1], font, size, maxWidth)
					return lines
				}
				if ci < len(chunks)-1 {
					lines = append(lines, ch)
				} else {
					cur.WriteString(ch)
				}
			}
			if idx == len(words)-1 {
				flush()
			}
			continue
		}

		candidate := w
		if cur.Len() > 0 {
			candidate = cur.String() + " " + w
		}
		if estimateTextWidth(candidate, font, size) <= maxWidth {
			if cur.Len() > 0 {
				cur.WriteByte(' ')
			}
			cur.WriteString(w)
		} else {
			flush()
			if maxLines > 0 && len(lines) >= maxLines {
				lines[maxLines-1] = truncateToWidth(lines[maxLines-1], font, size, maxWidth)
				return lines
			}
			cur.WriteString(w)
		}
	}
	flush()
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = truncateToWidth(lines[maxLines-1], font, size, maxWidth)
	}
	return lines
}

func wrapMultilineToWidth(raw, font string, size, maxWidth float64, maxLines int) []string {
	clean := strings.TrimSpace(sanitizePreservingNewlines(raw))
	if clean == "" {
		return nil
	}
	paragraphs := strings.Split(clean, "\n")
	var out []string
	for pi, para := range paragraphs {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		remaining := 0
		if maxLines > 0 {
			remaining = maxLines - len(out)
			if remaining <= 0 {
				out[maxLines-1] = truncateToWidth(out[maxLines-1], font, size, maxWidth)
				return out
			}
		}
		wrapped := wrapTextToWidth(para, font, size, maxWidth, remaining)
		out = append(out, wrapped...)
		if maxLines > 0 && len(out) >= maxLines && pi < len(paragraphs)-1 {
			// Check whether any remaining non-empty paragraphs exist.
			for j := pi + 1; j < len(paragraphs); j++ {
				if strings.TrimSpace(paragraphs[j]) != "" {
					out[maxLines-1] = truncateToWidth(out[maxLines-1], font, size, maxWidth)
					return out[:maxLines]
				}
			}
		}
	}
	return out
}

func breakLongWord(word, font string, size, maxWidth float64) []string {
	var parts []string
	var cur strings.Builder
	for i := 0; i < len(word); i++ {
		c := word[i]
		if cur.Len() > 0 && estimateTextWidth(cur.String()+string(c), font, size) > maxWidth {
			parts = append(parts, cur.String())
			cur.Reset()
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	return parts
}

func truncateToWidth(line, font string, size, maxWidth float64) string {
	const ellipsis = "..."
	if strings.HasSuffix(line, ellipsis) && estimateTextWidth(line, font, size) <= maxWidth {
		return line
	}
	line = strings.TrimRight(line, " .")
	for len(line) > 0 && estimateTextWidth(line+ellipsis, font, size) > maxWidth {
		line = line[:len(line)-1]
	}
	return strings.TrimRight(line, " ") + ellipsis
}

func assemblePDF(pages []*pdfPage, images []pdfImage) []byte {
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")

	totalObjs := 1 + 6 + len(pages)*2 + len(images) // 0 + 1..6 fixed + 2 per page + 1 per image
	offsets := make([]int, totalObjs)
	imgBaseObjID := 7 + len(pages)*2
	imgObjIDByName := make(map[string]int, len(images))
	for i, img := range images {
		imgObjIDByName[img.name] = imgBaseObjID + i
	}

	// 1: Catalog
	offsets[1] = out.Len()
	out.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")

	// 2: Pages
	var kids strings.Builder
	for i := range pages {
		if i > 0 {
			kids.WriteByte(' ')
		}
		fmt.Fprintf(&kids, "%d 0 R", 7+2*i)
	}
	offsets[2] = out.Len()
	fmt.Fprintf(&out, "2 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", kids.String(), len(pages))

	// 3..6: Built-in Type1 Fonts (WinAnsiEncoding)
	offsets[3] = out.Len()
	out.WriteString("3 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>\nendobj\n")

	offsets[4] = out.Len()
	out.WriteString("4 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>\nendobj\n")

	offsets[5] = out.Len()
	out.WriteString("5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>\nendobj\n")

	offsets[6] = out.Len()
	out.WriteString("6 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Courier-Bold /Encoding /WinAnsiEncoding >>\nendobj\n")

	for i, p := range pages {
		pageObjID := 7 + 2*i
		contentObjID := pageObjID + 1

		var xobjDict strings.Builder
		if len(p.images) > 0 {
			xobjDict.WriteString(" /XObject <<")
			for _, name := range p.images {
				fmt.Fprintf(&xobjDict, " /%s %d 0 R", name, imgObjIDByName[name])
			}
			xobjDict.WriteString(" >>")
		}

		offsets[pageObjID] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R /F2 4 0 R /F3 5 0 R /F4 6 0 R >>%s >> /Contents %d 0 R >>\nendobj\n",
			pageObjID, xobjDict.String(), contentObjID)

		offsets[contentObjID] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n<< /Length %d >>\nstream\n", contentObjID, p.buf.Len())
		out.Write(p.buf.Bytes())
		out.WriteString("endstream\nendobj\n")
	}

	for i, img := range images {
		imgObjID := imgBaseObjID + i
		offsets[imgObjID] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n",
			imgObjID, img.width, img.height, len(img.jpegBytes))
		out.Write(img.jpegBytes)
		out.WriteString("\nendstream\nendobj\n")
	}

	xrefOffset := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n", totalObjs)
	out.WriteString("0000000000 65535 f \n")
	for id := 1; id < totalObjs; id++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[id])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", totalObjs, xrefOffset)

	return out.Bytes()
}

func drawImage(buf *bytes.Buffer, name string, x, y, w, h float64) {
	fmt.Fprintf(buf, "q\n%.2f 0 0 %.2f %.2f %.2f cm\n/%s Do\nQ\n", w, h, x, y, name)
}

func drawCircle(buf *bytes.Buffer, cx, cy, r float64, fill, stroke *rgb, lineWidth float64) {
	if fill == nil && stroke == nil {
		return
	}
	buf.WriteString("q\n")
	if fill != nil {
		fmt.Fprintf(buf, "%.3f %.3f %.3f rg\n", fill[0], fill[1], fill[2])
	}
	if stroke != nil {
		if lineWidth <= 0 {
			lineWidth = 0.5
		}
		fmt.Fprintf(buf, "%.2f w %.3f %.3f %.3f RG\n", lineWidth, stroke[0], stroke[1], stroke[2])
	}
	k := 0.5522847498 * r
	fmt.Fprintf(buf, "%.2f %.2f m\n", cx+r, cy)
	fmt.Fprintf(buf, "%.2f %.2f %.2f %.2f %.2f %.2f c\n", cx+r, cy+k, cx+k, cy+r, cx, cy+r)
	fmt.Fprintf(buf, "%.2f %.2f %.2f %.2f %.2f %.2f c\n", cx-k, cy+r, cx-r, cy+k, cx-r, cy)
	fmt.Fprintf(buf, "%.2f %.2f %.2f %.2f %.2f %.2f c\n", cx-r, cy-k, cx-k, cy-r, cx, cy-r)
	fmt.Fprintf(buf, "%.2f %.2f %.2f %.2f %.2f %.2f c\n", cx+k, cy-r, cx+r, cy-k, cx+r, cy)
	switch {
	case fill != nil && stroke != nil:
		buf.WriteString("B\n")
	case fill != nil:
		buf.WriteString("f\n")
	default:
		buf.WriteString("S\n")
	}
	buf.WriteString("Q\n")
}

// prepareJPEG decodes JPEG/PNG bytes, optionally downscales onto an opaque white
// background using progressive 2x box halving + bilinear interpolation, and encodes baseline JPEG.
func prepareJPEG(raw []byte, maxWidth, maxHeight, quality int) (jpegBytes []byte, width, height int, ok bool) {
	if len(raw) == 0 {
		return nil, 0, 0, false
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, false
	}
	bounds := src.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, 0, 0, false
	}

	scale := 1.0
	if maxWidth > 0 && float64(srcW)*scale > float64(maxWidth) {
		scale = float64(maxWidth) / float64(srcW)
	}
	if maxHeight > 0 && float64(srcH)*scale > float64(maxHeight) {
		scale = math.Min(scale, float64(maxHeight)/float64(srcH))
	}
	dstW := max(1, int(math.Round(float64(srcW)*scale)))
	dstH := max(1, int(math.Round(float64(srcH)*scale)))

	// Materialize into premultiplied RGBA composited on white for fast sampling.
	cur := compositeOnWhiteRGBA(src)
	curW, curH := srcW, srcH

	// Box-halve progressively while source is more than 2x larger than target
	// so thin CAD/floor-plan lines do not alias away.
	for curW > dstW*2 && curH > dstH*2 {
		cur = halveRGBA(cur)
		curW = cur.Bounds().Dx()
		curH = cur.Bounds().Dy()
	}

	var dst *image.RGBA
	if curW == dstW && curH == dstH {
		dst = cur
	} else {
		dst = bilinearScaleRGBA(cur, dstW, dstH)
	}

	if quality <= 0 || quality > 100 {
		quality = 80
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, 0, 0, false
	}
	return buf.Bytes(), dstW, dstH, true
}

func compositeOnWhiteRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		off := y * dst.Stride
		for x := 0; x < w; x++ {
			r, g, bl, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			invA := 0xffff - a
			dst.Pix[off+0] = uint8((r + invA) >> 8)
			dst.Pix[off+1] = uint8((g + invA) >> 8)
			dst.Pix[off+2] = uint8((bl + invA) >> 8)
			dst.Pix[off+3] = 255
			off += 4
		}
	}
	return dst
}

func halveRGBA(src *image.RGBA) *image.RGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	dw := max(1, sw/2)
	dh := max(1, sh/2)
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy0 := y * 2
		sy1 := min(sy0+1, sh-1)
		row0 := sy0 * src.Stride
		row1 := sy1 * src.Stride
		doff := y * dst.Stride
		for x := 0; x < dw; x++ {
			sx0 := x * 2
			sx1 := min(sx0+1, sw-1)
			i00 := row0 + sx0*4
			i10 := row0 + sx1*4
			i01 := row1 + sx0*4
			i11 := row1 + sx1*4
			for c := 0; c < 3; c++ {
				sum := uint32(src.Pix[i00+c]) + uint32(src.Pix[i10+c]) + uint32(src.Pix[i01+c]) + uint32(src.Pix[i11+c])
				dst.Pix[doff+c] = uint8((sum + 2) >> 2)
			}
			dst.Pix[doff+3] = 255
			doff += 4
		}
	}
	return dst
}

func bilinearScaleRGBA(src *image.RGBA, dstW, dstH int) *image.RGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	xRatio := float64(sw) / float64(dstW)
	yRatio := float64(sh) / float64(dstH)

	for y := 0; y < dstH; y++ {
		fy := (float64(y)+0.5)*yRatio - 0.5
		if fy < 0 {
			fy = 0
		}
		y0 := int(fy)
		y1 := min(y0+1, sh-1)
		wy1 := fy - float64(y0)
		wy0 := 1.0 - wy1
		row0 := y0 * src.Stride
		row1 := y1 * src.Stride
		doff := y * dst.Stride

		for x := 0; x < dstW; x++ {
			fx := (float64(x)+0.5)*xRatio - 0.5
			if fx < 0 {
				fx = 0
			}
			x0 := int(fx)
			x1 := min(x0+1, sw-1)
			wx1 := fx - float64(x0)
			wx0 := 1.0 - wx1

			w00 := wx0 * wy0
			w10 := wx1 * wy0
			w01 := wx0 * wy1
			w11 := wx1 * wy1

			i00 := row0 + x0*4
			i10 := row0 + x1*4
			i01 := row1 + x0*4
			i11 := row1 + x1*4

			for c := 0; c < 3; c++ {
				v := float64(src.Pix[i00+c])*w00 +
					float64(src.Pix[i10+c])*w10 +
					float64(src.Pix[i01+c])*w01 +
					float64(src.Pix[i11+c])*w11
				dst.Pix[doff+c] = uint8(math.Round(v))
			}
			dst.Pix[doff+3] = 255
			doff += 4
		}
	}
	return dst
}
