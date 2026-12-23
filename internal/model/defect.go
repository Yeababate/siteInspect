package model

// Defect represents an observation recorded during a site inspection.
type Defect struct {
	ID          int     `json:"id"`
	ProjectID   int64   `json:"project_id"`
	Title       string  `json:"title"`
	Location    string  `json:"location"`
	Description string  `json:"description"`
	Category    string  `json:"category"`
	Priority    string  `json:"priority"`
	Status      string  `json:"status"`
	Assignee    string  `json:"assignee"`
	DueDate     string  `json:"due_date"`
	PhotoCount  int     `json:"photo_count"`
	Overdue     bool    `json:"overdue"`
	FloorPlanID int64   `json:"floor_plan_id,omitempty"`
	PinX        float64 `json:"pin_x,omitempty"`
	PinY        float64 `json:"pin_y,omitempty"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
}

// Summary counts all records, including those outside the register's display limit.
type Summary struct {
	Total          int `json:"total"`
	Open           int `json:"open"`
	InProgress     int `json:"in_progress"`
	ReadyForReview int `json:"ready_for_review"`
	Resolved       int `json:"resolved"`
	HighOpen       int `json:"high_open"`
	Overdue        int `json:"overdue"`
}

// DefectFilter specifies optional criteria for listing defects.
type DefectFilter struct {
	ProjectID int64
	Status    string
	Priority  string
	Category  string
	Location  string
	Assignee  string
	Overdue   bool
	Query     string
	Sort      string
	Limit     int
	Offset    int
}

// CategoryBreakdown holds open and total defect counts for a single category.
type CategoryBreakdown struct {
	Category   string `json:"category"`
	OpenCount  int    `json:"open_count"`
	TotalCount int    `json:"total_count"`
}

// DefectUpdate holds optional fields for partially updating a defect.
type DefectUpdate struct {
	Title       *string  `json:"title"`
	Location    *string  `json:"location"`
	Description *string  `json:"description"`
	Category    *string  `json:"category"`
	Priority    *string  `json:"priority"`
	Status      *string  `json:"status"`
	Assignee    *string  `json:"assignee"`
	DueDate     *string  `json:"due_date"`
	FloorPlanID *int64   `json:"floor_plan_id"`
	PinX        *float64 `json:"pin_x"`
	PinY        *float64 `json:"pin_y"`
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

// FloorPlan represents an uploaded architectural drawing or floor plan image.
type FloorPlan struct {
	ID           int64  `json:"id"`
	ProjectID    int64  `json:"project_id"`
	Name         string `json:"name"`
	Level        string `json:"level"`
	OriginalName string `json:"original_name"`
	ContentType  string `json:"content_type"`
	SourceType   string `json:"source_type"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	SizeBytes    int64  `json:"size_bytes"`
	ImageURL     string `json:"image_url"`
	CreatedAt    string `json:"created_at"`
	StorageName  string `json:"-"`
}
