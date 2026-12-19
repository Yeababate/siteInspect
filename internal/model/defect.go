package model

// Defect represents an observation recorded during a site inspection.
type Defect struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	Location    string `json:"location"`
	Description string `json:"description"`
	Priority    string `json:"priority"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// Summary counts all records, including those outside the register's display limit.
type Summary struct {
	Total      int `json:"total"`
	Open       int `json:"open"`
	InProgress int `json:"in_progress"`
	Resolved   int `json:"resolved"`
}

// DefectFilter specifies optional criteria for listing defects.
type DefectFilter struct {
	Status   string
	Priority string
	Query    string
}

// DefectUpdate holds optional fields for partially updating a defect.
type DefectUpdate struct {
	Title       *string `json:"title"`
	Location    *string `json:"location"`
	Description *string `json:"description"`
	Priority    *string `json:"priority"`
	Status      *string `json:"status"`
}
