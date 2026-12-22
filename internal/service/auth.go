package service

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"siteinspect/internal/auth"
	"siteinspect/internal/model"
	"siteinspect/internal/repository"
)

const (
	InviteTTL        = 72 * time.Hour
	PasswordResetTTL = 1 * time.Hour
)

var (
	ErrInvalidCredentials      = errors.New("Invalid username or password.")
	ErrSetupCompleted          = errors.New("Initial setup has already been completed.")
	ErrDuplicateUsername       = repository.ErrDuplicateUsername
	ErrDuplicateEmail          = repository.ErrDuplicateEmail
	ErrInvalidToken            = repository.ErrInvalidToken
	ErrInvalidEmail            = errors.New("Enter a valid email address.")
	ErrSelfModification        = errors.New("You cannot deactivate or demote your own account.")
	ErrPasswordChangeForbidden = errors.New("Users can only change their own password.")
	ErrIncorrectPassword       = errors.New("Current password is incorrect.")
	ErrSingleAdmin             = errors.New("Only one admin account is allowed.")
	ErrForbiddenRole           = errors.New("You do not have permission to assign this role.")
	ErrInvalidUser             = errors.New("Enter valid user details: username (2–40 lowercase letters, digits, ., _, -), display name (1–80 chars), valid role, optional trade (up to 80 chars), and password (at least 8 characters).")
)

// AuthService manages user accounts, password verification, and browser sessions.
type AuthService struct {
	repo repository.UserRepository
}

func NewAuthService(repo repository.UserRepository) *AuthService {
	return &AuthService{repo: repo}
}

func (s *AuthService) HasUsers(ctx context.Context) (bool, error) {
	count, err := s.repo.CountUsers(ctx)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// BootstrapInitialInspector seeds an initial inspector account when the users
// table is empty and APP_PASSWORD is provided.
func (s *AuthService) BootstrapInitialInspector(ctx context.Context, username, password string) error {
	if strings.TrimSpace(password) == "" {
		return nil
	}
	count, err := s.repo.CountUsers(ctx)
	if err != nil || count > 0 {
		return err
	}
	username = normalizeUsername(username)
	if !validUsername(username) {
		username = "inspector"
	}
	if !validPassword(password) {
		return ErrInvalidUser
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	_, err = s.repo.CreateUser(ctx, model.User{
		Username:     username,
		DisplayName:  "Workspace Admin",
		Role:         model.RoleAdmin,
		Trade:        "",
		PasswordHash: hash,
		Active:       true,
	})
	if errors.Is(err, repository.ErrDuplicateUsername) {
		return nil
	}
	return err
}

// SetupFirstInspector creates the initial admin account when 0 users exist
// and returns the created user along with a new session token.
func (s *AuthService) SetupFirstInspector(ctx context.Context, displayName, username, password string) (model.User, string, error) {
	return s.SetupFirstInspectorWithEmail(ctx, displayName, username, "", password)
}

// SetupFirstInspectorWithEmail creates the initial admin account with an optional email
// when 0 users exist and returns the created user along with a new session token.
func (s *AuthService) SetupFirstInspectorWithEmail(ctx context.Context, displayName, username, email, password string) (model.User, string, error) {
	count, err := s.repo.CountUsers(ctx)
	if err != nil {
		return model.User{}, "", err
	}
	if count > 0 {
		return model.User{}, "", ErrSetupCompleted
	}
	user, err := s.createUserWithEmail(ctx, displayName, username, email, model.RoleAdmin, "", password)
	if err != nil {
		return model.User{}, "", err
	}
	token, err := s.createSessionForUser(ctx, user.ID)
	if err != nil {
		return model.User{}, "", err
	}
	return user, token, nil
}

// Login verifies username and password for an active account and creates a new
// browser session.
func (s *AuthService) Login(ctx context.Context, username, password string) (model.User, string, error) {
	username = normalizeUsername(username)
	if username == "" || password == "" {
		return model.User{}, "", ErrInvalidCredentials
	}
	user, err := s.repo.GetUserByUsername(ctx, username)
	if errors.Is(err, repository.ErrNotFound) {
		return model.User{}, "", ErrInvalidCredentials
	}
	if err != nil {
		return model.User{}, "", err
	}
	if !user.Active || !auth.VerifyPassword(password, user.PasswordHash) {
		return model.User{}, "", ErrInvalidCredentials
	}
	token, err := s.createSessionForUser(ctx, user.ID)
	if err != nil {
		return model.User{}, "", err
	}
	return user, token, nil
}

// Logout invalidates the session associated with rawToken.
func (s *AuthService) Logout(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return nil
	}
	return s.repo.DeleteSession(ctx, auth.HashSessionToken(rawToken))
}

// Authenticate validates a raw session token and returns its active user.
func (s *AuthService) Authenticate(ctx context.Context, rawToken string) (model.User, error) {
	if rawToken == "" {
		return model.User{}, ErrInvalidCredentials
	}
	tokenHash := auth.HashSessionToken(rawToken)
	sess, user, err := s.repo.GetSessionWithUser(ctx, tokenHash)
	if errors.Is(err, repository.ErrNotFound) {
		return model.User{}, ErrInvalidCredentials
	}
	if err != nil {
		return model.User{}, err
	}
	if !user.Active || !sess.ExpiresAt.After(time.Now().UTC()) {
		_ = s.repo.DeleteSession(ctx, tokenHash)
		return model.User{}, ErrInvalidCredentials
	}
	return user, nil
}

func (s *AuthService) ListUsers(ctx context.Context) ([]model.User, error) {
	return s.repo.ListUsers(ctx)
}

func (s *AuthService) CreateUser(ctx context.Context, displayName, username, role, trade, password string) (model.User, error) {
	return s.createUserWithEmail(ctx, displayName, username, "", role, trade, password)
}

func (s *AuthService) createUserWithEmail(ctx context.Context, displayName, username, email, role, trade, password string) (model.User, error) {
	displayName = strings.TrimSpace(displayName)
	username = normalizeUsername(username)
	email = normalizeEmail(email)
	role = strings.TrimSpace(strings.ToLower(role))
	trade = strings.TrimSpace(trade)

	if !validEmail(email, false) {
		return model.User{}, ErrInvalidEmail
	}
	if !validDisplayName(displayName) || !validUsername(username) || !validRole(role) || !validTrade(trade) || !validPassword(password) {
		return model.User{}, ErrInvalidUser
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return model.User{}, err
	}
	return s.repo.CreateUser(ctx, model.User{
		Username:     username,
		Email:        email,
		DisplayName:  displayName,
		Role:         role,
		Trade:        trade,
		PasswordHash: hash,
		Active:       true,
	})
}

func authorizeRoleAssignment(actor model.User, role string) error {
	if role == model.RoleAdmin {
		return ErrSingleAdmin
	}
	switch actor.Role {
	case model.RoleAdmin:
		return nil
	case model.RoleInspector:
		if role != model.RoleContractor {
			if validRole(role) {
				return ErrForbiddenRole
			}
			return ErrInvalidUser
		}
		return nil
	default:
		return ErrForbiddenRole
	}
}

// CreateUserByActor enforces single-admin and actor-scoped role assignment rules
// before creating a new user account.
func (s *AuthService) CreateUserByActor(ctx context.Context, actor model.User, displayName, username, role, trade, password string) (model.User, error) {
	return s.CreateUserWithEmailByActor(ctx, actor, displayName, username, "", role, trade, password)
}

// CreateUserWithEmailByActor enforces single-admin and actor-scoped role assignment rules
// before creating a new user account with an optional email address.
func (s *AuthService) CreateUserWithEmailByActor(ctx context.Context, actor model.User, displayName, username, email, role, trade, password string) (model.User, error) {
	role = strings.TrimSpace(strings.ToLower(role))
	if err := authorizeRoleAssignment(actor, role); err != nil {
		return model.User{}, err
	}
	return s.createUserWithEmail(ctx, displayName, username, email, role, trade, password)
}

// InviteUserByActor creates an active account with a random unguessable password and
// issues a 72-hour single-use invite token for the invited user to set their password.
func (s *AuthService) InviteUserByActor(ctx context.Context, actor model.User, displayName, username, email, role string) (model.User, string, error) {
	role = strings.TrimSpace(strings.ToLower(role))
	if err := authorizeRoleAssignment(actor, role); err != nil {
		return model.User{}, "", err
	}
	displayName = strings.TrimSpace(displayName)
	username = normalizeUsername(username)
	email = normalizeEmail(email)

	if !validDisplayName(displayName) || !validUsername(username) || !validRole(role) {
		return model.User{}, "", ErrInvalidUser
	}
	if !validEmail(email, true) {
		return model.User{}, "", ErrInvalidEmail
	}

	placeholderSecret, _, err := auth.NewSessionToken()
	if err != nil {
		return model.User{}, "", err
	}
	hash, err := auth.HashPassword(placeholderSecret)
	if err != nil {
		return model.User{}, "", err
	}
	user, err := s.repo.CreateUser(ctx, model.User{
		Username:     username,
		Email:        email,
		DisplayName:  displayName,
		Role:         role,
		Trade:        "",
		PasswordHash: hash,
		Active:       true,
	})
	if err != nil {
		return model.User{}, "", err
	}

	rawToken, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		return model.User{}, "", err
	}
	if err := s.repo.CreateAuthToken(ctx, model.AuthToken{
		TokenHash: tokenHash,
		UserID:    user.ID,
		Kind:      model.AuthTokenKindInvite,
		ExpiresAt: time.Now().UTC().Add(InviteTTL),
	}); err != nil {
		return model.User{}, "", err
	}
	return user, rawToken, nil
}

// PreviewInvite validates an invite token without consuming it and returns the invited user.
func (s *AuthService) PreviewInvite(ctx context.Context, rawToken string) (model.User, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return model.User{}, ErrInvalidToken
	}
	tok, user, err := s.repo.GetAuthTokenWithUser(ctx, auth.HashSessionToken(rawToken), model.AuthTokenKindInvite)
	if errors.Is(err, repository.ErrNotFound) {
		return model.User{}, ErrInvalidToken
	}
	if err != nil {
		return model.User{}, err
	}
	if tok.UsedAt != "" || !tok.ExpiresAt.After(time.Now().UTC()) || !user.Active {
		return model.User{}, ErrInvalidToken
	}
	return user, nil
}

// AcceptInvite consumes a valid invite token, sets the user's password, and starts a session.
func (s *AuthService) AcceptInvite(ctx context.Context, rawToken, newPassword string) (model.User, string, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return model.User{}, "", ErrInvalidToken
	}
	if !validPassword(newPassword) {
		return model.User{}, "", ErrInvalidUser
	}
	user, err := s.repo.ConsumeAuthToken(ctx, auth.HashSessionToken(rawToken), model.AuthTokenKindInvite, time.Now().UTC())
	if err != nil {
		return model.User{}, "", err
	}
	if !user.Active {
		return model.User{}, "", ErrInvalidToken
	}
	hash, err := auth.HashPassword(newPassword)
	if err != nil {
		return model.User{}, "", err
	}
	updated, err := s.repo.UpdateUser(ctx, user.ID, model.UserUpdate{PasswordHash: &hash})
	if err != nil {
		return model.User{}, "", err
	}
	_ = s.repo.DeleteUserAuthTokens(ctx, updated.ID, model.AuthTokenKindInvite)
	sessionToken, err := s.createSessionForUser(ctx, updated.ID)
	if err != nil {
		return model.User{}, "", err
	}
	return updated, sessionToken, nil
}

// RequestPasswordReset looks up an active user with a configured email by email or username,
// replaces any prior reset tokens with a fresh 1-hour token, and returns it.
func (s *AuthService) RequestPasswordReset(ctx context.Context, identifier string) (model.User, string, bool, error) {
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return model.User{}, "", false, nil
	}
	var (
		user model.User
		err  error
	)
	if strings.Contains(identifier, "@") {
		user, err = s.repo.GetUserByEmail(ctx, normalizeEmail(identifier))
	} else {
		user, err = s.repo.GetUserByUsername(ctx, normalizeUsername(identifier))
	}
	if errors.Is(err, repository.ErrNotFound) {
		return model.User{}, "", false, nil
	}
	if err != nil {
		return model.User{}, "", false, err
	}
	if !user.Active || strings.TrimSpace(user.Email) == "" {
		return model.User{}, "", false, nil
	}
	if err := s.repo.DeleteUserAuthTokens(ctx, user.ID, model.AuthTokenKindPasswordReset); err != nil {
		return model.User{}, "", false, err
	}
	rawToken, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		return model.User{}, "", false, err
	}
	if err := s.repo.CreateAuthToken(ctx, model.AuthToken{
		TokenHash: tokenHash,
		UserID:    user.ID,
		Kind:      model.AuthTokenKindPasswordReset,
		ExpiresAt: time.Now().UTC().Add(PasswordResetTTL),
	}); err != nil {
		return model.User{}, "", false, err
	}
	return user, rawToken, true, nil
}

// ResetPassword consumes a valid password reset token, updates the password,
// revokes all prior browser sessions, and creates a fresh session.
func (s *AuthService) ResetPassword(ctx context.Context, rawToken, newPassword string) (model.User, string, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return model.User{}, "", ErrInvalidToken
	}
	if !validPassword(newPassword) {
		return model.User{}, "", ErrInvalidUser
	}
	user, err := s.repo.ConsumeAuthToken(ctx, auth.HashSessionToken(rawToken), model.AuthTokenKindPasswordReset, time.Now().UTC())
	if err != nil {
		return model.User{}, "", err
	}
	if !user.Active {
		return model.User{}, "", ErrInvalidToken
	}
	hash, err := auth.HashPassword(newPassword)
	if err != nil {
		return model.User{}, "", err
	}
	updated, err := s.repo.UpdateUser(ctx, user.ID, model.UserUpdate{PasswordHash: &hash})
	if err != nil {
		return model.User{}, "", err
	}
	if err := s.repo.DeleteUserSessions(ctx, updated.ID); err != nil {
		return model.User{}, "", err
	}
	_ = s.repo.DeleteUserAuthTokens(ctx, updated.ID, model.AuthTokenKindPasswordReset)
	sessionToken, err := s.createSessionForUser(ctx, updated.ID)
	if err != nil {
		return model.User{}, "", err
	}
	return updated, sessionToken, nil
}

func (s *AuthService) UpdateUser(ctx context.Context, actor model.User, targetID int64, displayName, role, trade *string, active *bool, password *string) (model.User, error) {
	if actor.Role != model.RoleAdmin {
		return model.User{}, ErrForbiddenRole
	}
	if targetID <= 0 {
		return model.User{}, ErrNotFound
	}
	if displayName == nil && role == nil && trade == nil && active == nil && password == nil {
		return model.User{}, ErrEmptyUpdate
	}
	if password != nil && actor.ID != targetID {
		return model.User{}, ErrPasswordChangeForbidden
	}
	if actor.ID == targetID {
		if active != nil && !*active {
			return model.User{}, ErrSelfModification
		}
		if role != nil && strings.TrimSpace(strings.ToLower(*role)) != model.RoleAdmin {
			return model.User{}, ErrSelfModification
		}
	}

	var update model.UserUpdate
	if displayName != nil {
		v := strings.TrimSpace(*displayName)
		if !validDisplayName(v) {
			return model.User{}, ErrInvalidUser
		}
		update.DisplayName = &v
	}
	if role != nil {
		v := strings.TrimSpace(strings.ToLower(*role))
		if v == model.RoleAdmin && actor.ID != targetID {
			return model.User{}, ErrSingleAdmin
		}
		if !validRole(v) {
			return model.User{}, ErrInvalidUser
		}
		update.Role = &v
	}
	if trade != nil {
		v := strings.TrimSpace(*trade)
		if !validTrade(v) {
			return model.User{}, ErrInvalidUser
		}
		update.Trade = &v
	}
	if active != nil {
		v := *active
		update.Active = &v
	}
	if password != nil {
		if !validPassword(*password) {
			return model.User{}, ErrInvalidUser
		}
		hash, err := auth.HashPassword(*password)
		if err != nil {
			return model.User{}, err
		}
		update.PasswordHash = &hash
	}

	updated, err := s.repo.UpdateUser(ctx, targetID, update)
	if err != nil {
		return model.User{}, err
	}
	if active != nil && !*active {
		_ = s.repo.DeleteUserSessions(ctx, targetID)
	}
	return updated, nil
}

// ChangeOwnPassword verifies the actor's current password and updates their password.
func (s *AuthService) ChangeOwnPassword(ctx context.Context, actor model.User, currentPassword, newPassword string) error {
	if actor.ID <= 0 || strings.TrimSpace(actor.Username) == "" {
		return ErrInvalidCredentials
	}
	user, err := s.repo.GetUserByUsername(ctx, normalizeUsername(actor.Username))
	if errors.Is(err, repository.ErrNotFound) {
		return ErrInvalidCredentials
	}
	if err != nil {
		return err
	}
	if !user.Active || !auth.VerifyPassword(currentPassword, user.PasswordHash) {
		return ErrIncorrectPassword
	}
	if !validPassword(newPassword) {
		return ErrInvalidUser
	}
	hash, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}
	_, err = s.repo.UpdateUser(ctx, user.ID, model.UserUpdate{PasswordHash: &hash})
	return err
}

func (s *AuthService) createSessionForUser(ctx context.Context, userID int64) (string, error) {
	rawToken, tokenHash, err := auth.NewSessionToken()
	if err != nil {
		return "", err
	}
	sess := model.Session{
		TokenHash: tokenHash,
		UserID:    userID,
		ExpiresAt: time.Now().UTC().Add(auth.SessionTTL),
	}
	if err := s.repo.CreateSession(ctx, sess); err != nil {
		return "", err
	}
	return rawToken, nil
}

func normalizeUsername(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func normalizeEmail(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func validEmail(value string, required bool) bool {
	if value == "" {
		return !required
	}
	if !utf8.ValidString(value) || len(value) > 120 {
		return false
	}
	if strings.ContainsAny(value, " \t\r\n") || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return false
	}
	parsed, err := mail.ParseAddress(value)
	if err != nil || parsed.Address != value {
		return false
	}
	local, domain, ok := strings.Cut(parsed.Address, "@")
	if !ok || local == "" || domain == "" {
		return false
	}
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return false
	}
	return true
}

func validUsername(value string) bool {
	if len(value) < 2 || len(value) > 40 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func validDisplayName(value string) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) < 1 || utf8.RuneCountInString(value) > 80 {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}

func validTrade(value string) bool {
	if value == "" {
		return true
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > 80 {
		return false
	}
	return strings.IndexFunc(value, unicode.IsControl) < 0
}

func validRole(value string) bool {
	switch value {
	case model.RoleAdmin, model.RoleInspector, model.RoleContractor, model.RoleViewer:
		return true
	default:
		return false
	}
}

func validPassword(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	n := utf8.RuneCountInString(value)
	return n >= 8 && n <= 128
}
