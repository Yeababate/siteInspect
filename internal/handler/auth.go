package handler

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"siteinspect/internal/auth"
	"siteinspect/internal/model"
	"siteinspect/internal/service"
)

type setupRequest struct {
	DisplayName string `json:"display_name"`
	Username    string `json:"username"`
	Email       string `json:"email"`
	Password    string `json:"password"`
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type createUserRequest struct {
	DisplayName string `json:"display_name"`
	Username    string `json:"username"`
	Email       string `json:"email"`
	Role        string `json:"role"`
	Trade       string `json:"trade"`
	Password    string `json:"password"`
}

type acceptInviteRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

type forgotPasswordRequest struct {
	Identifier string `json:"identifier"`
}

type resetPasswordRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

type updateUserRequest struct {
	DisplayName *string `json:"display_name"`
	Role        *string `json:"role"`
	Trade       *string `json:"trade"`
	Active      *bool   `json:"active"`
	Password    *string `json:"password"`
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (a *API) setSessionCookie(w http.ResponseWriter, rawToken string) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName(a.secure),
		Value:    rawToken,
		Path:     "/",
		Secure:   a.secure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(auth.SessionTTL.Seconds()),
		Expires:  time.Now().UTC().Add(auth.SessionTTL),
	})
}

func (a *API) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName(a.secure),
		Value:    "",
		Path:     "/",
		Secure:   a.secure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
	})
}

func (a *API) authSetup(w http.ResponseWriter, r *http.Request) {
	var req setupRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	user, token, err := a.auth.SetupFirstInspectorWithEmail(r.Context(), req.DisplayName, req.Username, req.Email, req.Password)
	if errors.Is(err, service.ErrSetupCompleted) {
		writeAPIError(w, http.StatusConflict, "conflict", err.Error())
		return
	}
	if errors.Is(err, service.ErrInvalidUser) || errors.Is(err, service.ErrInvalidEmail) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", err.Error())
		return
	}
	if errors.Is(err, service.ErrDuplicateUsername) {
		writeAPIError(w, http.StatusConflict, "conflict", "Username already exists")
		return
	}
	if errors.Is(err, service.ErrDuplicateEmail) {
		writeAPIError(w, http.StatusConflict, "conflict", "Email already exists")
		return
	}
	if err != nil {
		slog.Error("auth setup failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to complete setup")
		return
	}
	a.setSessionCookie(w, token)
	slog.Info("initial inspector created", "user_id", user.ID, "username", user.Username)
	writeJSON(w, http.StatusCreated, map[string]any{
		"user": user,
	})
}

func (a *API) authLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	user, token, err := a.auth.Login(r.Context(), req.Username, req.Password)
	if errors.Is(err, service.ErrInvalidCredentials) {
		writeAPIError(w, http.StatusUnauthorized, "unauthorized", err.Error())
		return
	}
	if err != nil {
		slog.Error("auth login failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to sign in")
		return
	}
	a.setSessionCookie(w, token)
	slog.Info("user signed in", "user_id", user.ID, "username", user.Username, "role", user.Role)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": user,
	})
}

func (a *API) authLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(auth.CookieName(a.secure)); err == nil && cookie.Value != "" {
		if err := a.auth.Logout(r.Context(), cookie.Value); err != nil {
			slog.Error("auth logout failed", "error", err)
		}
	}
	a.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) authMe(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": user,
	})
}

func (a *API) authChangePassword(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return
	}
	var req changePasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	err := a.auth.ChangeOwnPassword(r.Context(), user, req.CurrentPassword, req.NewPassword)
	if errors.Is(err, service.ErrIncorrectPassword) || errors.Is(err, service.ErrInvalidCredentials) {
		writeAPIError(w, http.StatusUnauthorized, "unauthorized", err.Error())
		return
	}
	if errors.Is(err, service.ErrInvalidUser) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", err.Error())
		return
	}
	if err != nil {
		slog.Error("change password failed", "user_id", user.ID, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to update password")
		return
	}
	slog.Info("user changed own password", "user_id", user.ID)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := a.auth.ListUsers(r.Context())
	if err != nil {
		slog.Error("list users failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to load users")
		return
	}
	if users == nil {
		users = make([]model.User, 0)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"users": users,
	})
}

func (a *API) buildAuthLink(path, rawToken string) string {
	rel := path + "?token=" + url.QueryEscape(rawToken)
	if a.origin != "" {
		return a.origin + rel
	}
	return rel
}

func (a *API) createUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := requireRole(w, r, model.RoleAdmin, model.RoleInspector)
	if !ok {
		return
	}
	var req createUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}

	if req.Password == "" && strings.TrimSpace(req.Email) != "" {
		user, rawToken, err := a.auth.InviteUserByActor(r.Context(), actor, req.DisplayName, req.Username, req.Email, req.Role)
		if errors.Is(err, service.ErrSingleAdmin) || errors.Is(err, service.ErrForbiddenRole) {
			writeAPIError(w, http.StatusForbidden, "forbidden", err.Error())
			return
		}
		if errors.Is(err, service.ErrInvalidUser) || errors.Is(err, service.ErrInvalidEmail) {
			writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", err.Error())
			return
		}
		if errors.Is(err, service.ErrDuplicateUsername) {
			writeAPIError(w, http.StatusConflict, "conflict", "Username already exists")
			return
		}
		if errors.Is(err, service.ErrDuplicateEmail) {
			writeAPIError(w, http.StatusConflict, "conflict", "Email already exists")
			return
		}
		if err != nil {
			slog.Error("invite user failed", "error", err)
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to invite user")
			return
		}

		inviteURL := a.buildAuthLink("/invite", rawToken)
		emailSent := false
		if a.mailer != nil && a.mailer.Enabled() {
			body := fmt.Sprintf(
				"Hello %s,\n\nYou have been invited to join SiteInspect as a %s (username: %s).\n\nAccept your invite and set your password using this link (expires in 72 hours):\n%s\n",
				user.DisplayName, user.Role, user.Username, inviteURL,
			)
			if err := a.mailer.Send(user.Email, "You're invited to SiteInspect", body); err != nil {
				slog.Warn("send invite email failed", "user_id", user.ID, "error", err)
			} else {
				emailSent = true
			}
		}

		slog.Info("user invited", "user_id", user.ID, "username", user.Username, "role", user.Role, "email_sent", emailSent)
		writeJSON(w, http.StatusCreated, map[string]any{
			"user":       user,
			"invite_url": inviteURL,
			"email_sent": emailSent,
		})
		return
	}

	user, err := a.auth.CreateUserWithEmailByActor(r.Context(), actor, req.DisplayName, req.Username, req.Email, req.Role, req.Trade, req.Password)
	if errors.Is(err, service.ErrSingleAdmin) || errors.Is(err, service.ErrForbiddenRole) {
		writeAPIError(w, http.StatusForbidden, "forbidden", err.Error())
		return
	}
	if errors.Is(err, service.ErrInvalidUser) || errors.Is(err, service.ErrInvalidEmail) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", err.Error())
		return
	}
	if errors.Is(err, service.ErrDuplicateUsername) {
		writeAPIError(w, http.StatusConflict, "conflict", "Username already exists")
		return
	}
	if errors.Is(err, service.ErrDuplicateEmail) {
		writeAPIError(w, http.StatusConflict, "conflict", "Email already exists")
		return
	}
	if err != nil {
		slog.Error("create user failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to create user")
		return
	}
	slog.Info("user created", "user_id", user.ID, "username", user.Username, "role", user.Role)
	writeJSON(w, http.StatusCreated, map[string]any{
		"user": user,
	})
}

func (a *API) authAcceptInvite(w http.ResponseWriter, r *http.Request) {
	var req acceptInviteRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	user, sessionToken, err := a.auth.AcceptInvite(r.Context(), req.Token, req.Password)
	if errors.Is(err, service.ErrInvalidToken) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "This invite link is invalid or has expired.")
		return
	}
	if errors.Is(err, service.ErrInvalidUser) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", "Password must be 8–128 characters.")
		return
	}
	if err != nil {
		slog.Error("accept invite failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to accept invite")
		return
	}
	a.setSessionCookie(w, sessionToken)
	slog.Info("user accepted invite", "user_id", user.ID, "username", user.Username)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": user,
	})
}

func (a *API) authForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req forgotPasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	const genericMessage = "If an active account with that email exists, a password reset link has been sent."
	user, rawToken, found, err := a.auth.RequestPasswordReset(r.Context(), req.Identifier)
	if err != nil {
		slog.Error("forgot password lookup failed", "error", err)
		writeJSON(w, http.StatusOK, map[string]any{
			"message": genericMessage,
		})
		return
	}
	if found {
		if a.mailer != nil && a.mailer.Enabled() {
			resetURL := a.buildAuthLink("/reset-password", rawToken)
			body := fmt.Sprintf(
				"Hello %s,\n\nWe received a request to reset your SiteInspect password.\n\nReset your password using this link (expires in 1 hour):\n%s\n\nIf you did not request this, you can safely ignore this email.\n",
				user.DisplayName, resetURL,
			)
			if err := a.mailer.Send(user.Email, "Reset your SiteInspect password", body); err != nil {
				slog.Warn("send password reset email failed", "user_id", user.ID, "error", err)
			}
		} else {
			slog.Info("password reset requested but SMTP is not configured", "user_id", user.ID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": genericMessage,
	})
}

func (a *API) authResetPassword(w http.ResponseWriter, r *http.Request) {
	var req resetPasswordRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	user, sessionToken, err := a.auth.ResetPassword(r.Context(), req.Token, req.Password)
	if errors.Is(err, service.ErrInvalidToken) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "This password reset link is invalid or has expired.")
		return
	}
	if errors.Is(err, service.ErrInvalidUser) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", "Password must be 8–128 characters.")
		return
	}
	if err != nil {
		slog.Error("reset password failed", "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to reset password")
		return
	}
	a.setSessionCookie(w, sessionToken)
	slog.Info("user completed password reset", "user_id", user.ID, "username", user.Username)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": user,
	})
}

func (a *API) updateUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := requireRole(w, r, model.RoleAdmin)
	if !ok {
		return
	}
	id, ok := parseID(r)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, "bad_request", "Invalid user ID")
		return
	}
	var req updateUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeDecodeError(w, err)
		return
	}
	user, err := a.auth.UpdateUser(r.Context(), actor, int64(id), req.DisplayName, req.Role, req.Trade, req.Active, req.Password)
	if errors.Is(err, service.ErrPasswordChangeForbidden) || errors.Is(err, service.ErrSingleAdmin) || errors.Is(err, service.ErrForbiddenRole) {
		writeAPIError(w, http.StatusForbidden, "forbidden", err.Error())
		return
	}
	if errors.Is(err, service.ErrEmptyUpdate) || errors.Is(err, service.ErrSelfModification) {
		writeAPIError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if errors.Is(err, service.ErrInvalidUser) {
		writeAPIError(w, http.StatusUnprocessableEntity, "validation_error", err.Error())
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeAPIError(w, http.StatusNotFound, "not_found", "User not found")
		return
	}
	if err != nil {
		slog.Error("update user failed", "user_id", id, "error", err)
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Unable to update user")
		return
	}
	slog.Info("user updated", "user_id", user.ID, "active", user.Active, "role", user.Role)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": user,
	})
}

func requireRole(w http.ResponseWriter, r *http.Request, allowed ...string) (model.User, bool) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
		return model.User{}, false
	}
	for _, role := range allowed {
		if user.Role == role {
			return user, true
		}
	}
	writeAPIError(w, http.StatusForbidden, "forbidden", "You do not have permission to perform this action")
	return model.User{}, false
}
