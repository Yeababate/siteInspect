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
