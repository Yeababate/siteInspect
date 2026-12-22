package model

import "time"

const (
	RoleAdmin      = "admin"
	RoleInspector  = "inspector"
	RoleContractor = "contractor"
	RoleViewer     = "viewer"

	AuthTokenKindInvite        = "invite"
	AuthTokenKindPasswordReset = "password_reset"
)

// User represents an application account with a role-based permission level.
type User struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	Email        string `json:"email"`
	DisplayName  string `json:"display_name"`
	Role         string `json:"role"`
	Trade        string `json:"trade"`
	PasswordHash string `json:"-"`
	Active       bool   `json:"active"`
	CreatedAt    string `json:"created_at"`
}

// IsAdmin reports whether the user holds the workspace admin role.
func (u User) IsAdmin() bool {
	return u.Role == RoleAdmin
}

// CanInspect reports whether the user can perform inspection and defect-management actions.
func (u User) CanInspect() bool {
	return u.Role == RoleAdmin || u.Role == RoleInspector
}

// UserUpdate holds optional fields for updating a user account.
type UserUpdate struct {
	Email        *string
	DisplayName  *string
	Role         *string
	Trade        *string
	Active       *bool
	PasswordHash *string
}

// Session represents a server-side browser session bound to a user.
type Session struct {
	TokenHash string
	UserID    int64
	ExpiresAt time.Time
	CreatedAt string
}

// AuthToken represents a single-use, expiring token for invites or password resets.
type AuthToken struct {
	TokenHash string
	UserID    int64
	Kind      string
	ExpiresAt time.Time
	UsedAt    string
	CreatedAt string
}
