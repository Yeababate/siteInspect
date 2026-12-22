package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	sqlite3 "github.com/mattn/go-sqlite3"
	"siteinspect/internal/model"
)

// ErrDuplicateUsername is returned when creating a user with an already-taken username.
var ErrDuplicateUsername = errors.New("username already exists")

// ErrDuplicateEmail is returned when creating or updating a user with an already-taken email.
var ErrDuplicateEmail = errors.New("email already exists")

// ErrInvalidToken is returned when an invite or password reset token is invalid, expired, or already used.
var ErrInvalidToken = errors.New("invalid or expired token")

// UserRepository manages user accounts, browser sessions, and auth tokens.
type UserRepository interface {
	CountUsers(ctx context.Context) (int, error)
	ListUsers(ctx context.Context) ([]model.User, error)
	GetUserByID(ctx context.Context, id int64) (model.User, error)
	GetUserByUsername(ctx context.Context, username string) (model.User, error)
	GetUserByEmail(ctx context.Context, email string) (model.User, error)
	CreateUser(ctx context.Context, u model.User) (model.User, error)
	UpdateUser(ctx context.Context, id int64, u model.UserUpdate) (model.User, error)

	CreateSession(ctx context.Context, s model.Session) error
	GetSessionWithUser(ctx context.Context, tokenHash string) (model.Session, model.User, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteUserSessions(ctx context.Context, userID int64) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) error

	CreateAuthToken(ctx context.Context, t model.AuthToken) error
	GetAuthTokenWithUser(ctx context.Context, tokenHash, kind string) (model.AuthToken, model.User, error)
	ConsumeAuthToken(ctx context.Context, tokenHash, kind string, now time.Time) (model.User, error)
	DeleteUserAuthTokens(ctx context.Context, userID int64, kind string) error
}

const userColumns = "id, username, email, display_name, role, trade, password_hash, active, created_at"

type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(row rowScanner) (model.User, error) {
	var (
		u      model.User
		active int
	)
	if err := row.Scan(
		&u.ID,
		&u.Username,
		&u.Email,
		&u.DisplayName,
		&u.Role,
		&u.Trade,
		&u.PasswordHash,
		&active,
		&u.CreatedAt,
	); err != nil {
		return model.User{}, err
	}
	u.Active = active != 0
	return u, nil
}

func mapUserConstraintErr(err error) error {
	var sqliteErr sqlite3.Error
	if errors.As(err, &sqliteErr) && (sqliteErr.ExtendedCode == sqlite3.ErrConstraintUnique || sqliteErr.Code == sqlite3.ErrConstraint) {
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "username") {
			return ErrDuplicateUsername
		}
		if strings.Contains(msg, "email") {
			return ErrDuplicateEmail
		}
	}
	return err
}

func (s *SQLite) CountUsers(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count)
	return count, err
}

func (s *SQLite) ListUsers(ctx context.Context) ([]model.User, error) {
	rows, err := s.db.QueryContext(
		ctx,
		"SELECT "+userColumns+" FROM users ORDER BY id ASC",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := make([]model.User, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *SQLite) GetUserByID(ctx context.Context, id int64) (model.User, error) {
	u, err := scanUser(s.db.QueryRowContext(
		ctx,
		"SELECT "+userColumns+" FROM users WHERE id = ?",
		id,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, ErrNotFound
	}
	if err != nil {
		return model.User{}, err
	}
	return u, nil
}

func (s *SQLite) GetUserByUsername(ctx context.Context, username string) (model.User, error) {
	u, err := scanUser(s.db.QueryRowContext(
		ctx,
		"SELECT "+userColumns+" FROM users WHERE LOWER(username) = LOWER(?)",
		strings.TrimSpace(username),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, ErrNotFound
	}
	if err != nil {
		return model.User{}, err
	}
	return u, nil
}

func (s *SQLite) GetUserByEmail(ctx context.Context, email string) (model.User, error) {
	trimmed := strings.TrimSpace(email)
	if trimmed == "" {
		return model.User{}, ErrNotFound
	}
	u, err := scanUser(s.db.QueryRowContext(
		ctx,
		"SELECT "+userColumns+" FROM users WHERE email != '' AND LOWER(email) = LOWER(?)",
		trimmed,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, ErrNotFound
	}
	if err != nil {
		return model.User{}, err
	}
	return u, nil
}

func (s *SQLite) CreateUser(ctx context.Context, u model.User) (model.User, error) {
	active := 0
	if u.Active {
		active = 1
	}
	result, err := s.db.ExecContext(
		ctx,
		`INSERT INTO users (username, email, display_name, role, trade, password_hash, active, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		u.Username, strings.ToLower(strings.TrimSpace(u.Email)), u.DisplayName, u.Role, u.Trade, u.PasswordHash, active,
	)
	if err != nil {
		return model.User{}, mapUserConstraintErr(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return model.User{}, err
	}
	return s.GetUserByID(ctx, id)
}

func (s *SQLite) UpdateUser(ctx context.Context, id int64, u model.UserUpdate) (model.User, error) {
	var (
		sets []string
		args []any
	)
	if u.Email != nil {
		sets = append(sets, "email = ?")
		args = append(args, strings.ToLower(strings.TrimSpace(*u.Email)))
	}
	if u.DisplayName != nil {
		sets = append(sets, "display_name = ?")
		args = append(args, *u.DisplayName)
	}
	if u.Role != nil {
		sets = append(sets, "role = ?")
		args = append(args, *u.Role)
	}
	if u.Trade != nil {
		sets = append(sets, "trade = ?")
		args = append(args, *u.Trade)
	}
	if u.Active != nil {
		v := 0
		if *u.Active {
			v = 1
		}
		sets = append(sets, "active = ?")
		args = append(args, v)
	}
	if u.PasswordHash != nil {
		sets = append(sets, "password_hash = ?")
		args = append(args, *u.PasswordHash)
	}
	if len(sets) == 0 {
		return s.GetUserByID(ctx, id)
	}
	args = append(args, id)
	result, err := s.db.ExecContext(ctx, "UPDATE users SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...)
	if err != nil {
		return model.User{}, mapUserConstraintErr(err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return model.User{}, err
	}
	if affected == 0 {
		return model.User{}, ErrNotFound
	}
	return s.GetUserByID(ctx, id)
}

func (s *SQLite) CreateSession(ctx context.Context, sess model.Session) error {
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO sessions (token_hash, user_id, expires_at, created_at)
		 VALUES (?, ?, ?, CURRENT_TIMESTAMP)`,
		sess.TokenHash, sess.UserID, sess.ExpiresAt.UTC().Format(time.RFC3339),
	)
	return err
}

func (s *SQLite) GetSessionWithUser(ctx context.Context, tokenHash string) (model.Session, model.User, error) {
	var (
		sess      model.Session
		u         model.User
		expiresAt string
		active    int
	)
	err := s.db.QueryRowContext(
		ctx,
		`SELECT s.token_hash, s.user_id, s.expires_at, s.created_at,
		        u.id, u.username, u.email, u.display_name, u.role, u.trade, u.password_hash, u.active, u.created_at
		 FROM sessions s
		 JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ?`,
		tokenHash,
	).Scan(
		&sess.TokenHash,
		&sess.UserID,
		&expiresAt,
		&sess.CreatedAt,
		&u.ID,
		&u.Username,
		&u.Email,
		&u.DisplayName,
		&u.Role,
		&u.Trade,
		&u.PasswordHash,
		&active,
		&u.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Session{}, model.User{}, ErrNotFound
	}
	if err != nil {
		return model.Session{}, model.User{}, err
	}
	parsed, err := time.Parse(time.RFC3339, expiresAt)
	if err != nil {
		return model.Session{}, model.User{}, err
	}
	sess.ExpiresAt = parsed
	u.Active = active != 0
	return sess, u, nil
}

func (s *SQLite) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", tokenHash)
	return err
}

func (s *SQLite) DeleteUserSessions(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ?", userID)
	return err
}

func (s *SQLite) DeleteExpiredSessions(ctx context.Context, now time.Time) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", now.UTC().Format(time.RFC3339))
	return err
}

func (s *SQLite) CreateAuthToken(ctx context.Context, t model.AuthToken) error {
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO auth_tokens (token_hash, user_id, kind, expires_at, used_at, created_at)
		 VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		t.TokenHash, t.UserID, t.Kind, t.ExpiresAt.UTC().Format(time.RFC3339), t.UsedAt,
	)
	return err
}

func (s *SQLite) GetAuthTokenWithUser(ctx context.Context, tokenHash, kind string) (model.AuthToken, model.User, error) {
	var (
		tok       model.AuthToken
		u         model.User
		expiresAt string
		active    int
	)
	err := s.db.QueryRowContext(
		ctx,
		`SELECT t.token_hash, t.user_id, t.kind, t.expires_at, t.used_at, t.created_at,
		        u.id, u.username, u.email, u.display_name, u.role, u.trade, u.password_hash, u.active, u.created_at
		 FROM auth_tokens t
		 JOIN users u ON u.id = t.user_id
		 WHERE t.token_hash = ? AND t.kind = ?`,
		tokenHash, kind,
	).Scan(
		&tok.TokenHash,
		&tok.UserID,
		&tok.Kind,
		&expiresAt,
		&tok.UsedAt,
		&tok.CreatedAt,
		&u.ID,
		&u.Username,
		&u.Email,
		&u.DisplayName,
		&u.Role,
		&u.Trade,
		&u.PasswordHash,
		&active,
		&u.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.AuthToken{}, model.User{}, ErrNotFound
	}
	if err != nil {
		return model.AuthToken{}, model.User{}, err
	}
	parsed, err := time.Parse(time.RFC3339, expiresAt)
	if err != nil {
		return model.AuthToken{}, model.User{}, err
	}
	tok.ExpiresAt = parsed
	u.Active = active != 0
	return tok, u, nil
}

func (s *SQLite) ConsumeAuthToken(ctx context.Context, tokenHash, kind string, now time.Time) (model.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.User{}, err
	}
	defer tx.Rollback()

	nowStr := now.UTC().Format(time.RFC3339)
	res, err := tx.ExecContext(
		ctx,
		`UPDATE auth_tokens
		 SET used_at = ?
		 WHERE token_hash = ? AND kind = ? AND used_at = '' AND expires_at > ?`,
		nowStr, tokenHash, kind, nowStr,
	)
	if err != nil {
		return model.User{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return model.User{}, err
	}
	if affected == 0 {
		return model.User{}, ErrInvalidToken
	}

	u, err := scanUser(tx.QueryRowContext(
		ctx,
		`SELECT u.id, u.username, u.email, u.display_name, u.role, u.trade, u.password_hash, u.active, u.created_at
		 FROM auth_tokens t
		 JOIN users u ON u.id = t.user_id
		 WHERE t.token_hash = ?`,
		tokenHash,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, ErrInvalidToken
	}
	if err != nil {
		return model.User{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.User{}, err
	}
	return u, nil
}

func (s *SQLite) DeleteUserAuthTokens(ctx context.Context, userID int64, kind string) error {
	if kind == "" {
		_, err := s.db.ExecContext(ctx, "DELETE FROM auth_tokens WHERE user_id = ?", userID)
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM auth_tokens WHERE user_id = ? AND kind = ?", userID, kind)
	return err
}
