package model

// Project represents a construction site or inspection project.
type Project struct {
	ID             int64  `json:"id"`
	Name           string `json:"name"`
	Code           string `json:"code"`
	Location       string `json:"location"`
	Archived       bool   `json:"archived"`
	DefectCount    int    `json:"defect_count"`
	OpenCount      int    `json:"open_count"`
	FloorPlanCount int    `json:"floor_plan_count"`
	CreatedAt      string `json:"created_at"`
}

// ProjectUpdate holds optional fields for partially updating a project.
type ProjectUpdate struct {
	Name     *string `json:"name"`
	Code     *string `json:"code"`
	Location *string `json:"location"`
	Archived *bool   `json:"archived"`
}
