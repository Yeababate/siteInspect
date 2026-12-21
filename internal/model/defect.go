package model

// Defect represents an observation recorded during a site inspection.
type Defect struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	Location    string `json:"location"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Priority    string `json:"priority"`
	Status      string `json:"status"`
	Assignee    string `json:"assignee"`
	DueDate     string `json:"due_date"`
	PhotoCount  int    `json:"photo_count"`
	Overdue     bool   `json:"overdue"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// Summary counts all records, including those outside the register's display limit.
type Summary struct {
	Total      int `json:"total"`
	Open       int `json:"open"`
	InProgress int `json:"in_progress"`
	Resolved   int `json:"resolved"`
	HighOpen   int `json:"high_open"`
	Overdue    int `json:"overdue"`
}

// DefectFilter specifies optional criteria for listing defects.
type DefectFilter struct {
	Status   string
	Priority string
	Category string
	Overdue  bool
	Query    string
}

// DefectUpdate holds optional fields for partially updating a defect.
type DefectUpdate struct {
	Title       *string `json:"title"`
	Location    *string `json:"location"`
	Description *string `json:"description"`
	Category    *string `json:"category"`
	Priority    *string `json:"priority"`
	Status      *string `json:"status"`
	Assignee    *string `json:"assignee"`
	DueDate     *string `json:"due_date"`
}

// Photo represents a validated image attachment belonging to a defect.
type Photo struct {
	ID          int    `json:"id"`
	DefectID    int    `json:"defect_id"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
	CreatedAt   string `json:"created_at"`
	URL         string `json:"url"`
	StorageName string `json:"-"`
}

// Note represents a comment or automatic status-change entry in a defect's activity log.
type Note struct {
	ID        int    `json:"id"`
	DefectID  int    `json:"defect_id"`
	Kind      string `json:"kind"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
}

// Analysis represents an AI/CV crack detection and defect remediation analysis.
type Analysis struct {
	ID                int      `json:"id"`
	DefectID          int      `json:"defect_id"`
	PhotoID           int      `json:"photo_id"`
	Engine            string   `json:"engine"`
	CrackDetected     bool     `json:"crack_detected"`
	Severity          string   `json:"severity"`
	Confidence        float64  `json:"confidence"`
	CrackCoveragePct  float64  `json:"crack_coverage_pct"`
	Pattern           string   `json:"pattern"`
	SuggestedCategory string   `json:"suggested_category"`
	SuggestedPriority string   `json:"suggested_priority"`
	SafetyFlag        bool     `json:"safety_flag"`
	SafetyNote        string   `json:"safety_note"`
	Summary           string   `json:"summary"`
	Recommendations   []string `json:"recommendations"`
	CreatedAt         string   `json:"created_at"`
}
