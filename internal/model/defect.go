package model

// Defect represents an observation recorded during a site inspection.
type Defect struct {
	ID       int
	Title    string
	Location string
	Priority string
	Status   string
}

// Summary counts all records, including those outside the register's display limit.
type Summary struct {
	Total      int
	Open       int
	InProgress int
	Resolved   int
}
