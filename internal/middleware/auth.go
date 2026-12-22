package middleware

import (
	"log/slog"
	"net/http"
	"strings"

	"siteinspect/internal/auth"
	"siteinspect/internal/service"
)

func isPublicRoute(method, path string) bool {
	if method == http.MethodGet || method == http.MethodHead {
		if path == "/" || path == "/login" || path == "/setup" || path == "/invite" || path == "/forgot-password" || path == "/reset-password" || path == "/manifest.webmanifest" || path == "/sw.js" || strings.HasPrefix(path, "/static/") {
			return true
		}
	}
	if method == http.MethodPost {
		if path == "/api/auth/login" || path == "/api/auth/setup" || path == "/api/auth/accept-invite" || path == "/api/auth/forgot-password" || path == "/api/auth/reset-password" {
			return true
		}
	}
	return false
}

// RequireAuth enforces session authentication on all non-public routes,
// attaching the authenticated user to the request context.
func RequireAuth(next http.Handler, authSvc *service.AuthService, secure bool) http.Handler {
	cookieName := auth.CookieName(secure)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(cookieName); err == nil && cookie.Value != "" {
			if user, err := authSvc.Authenticate(r.Context(), cookie.Value); err == nil {
				r = r.WithContext(auth.WithUser(r.Context(), user))
			}
		}

		if isPublicRoute(r.Method, r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		if _, ok := auth.UserFromContext(r.Context()); ok {
			next.ServeHTTP(w, r)
			return
		}

		hasUsers, err := authSvc.HasUsers(r.Context())
		if err != nil {
			slog.Error("check user count failed", "error", err)
			writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to verify authentication state")
			return
		}

		if isAPIPath(r.URL.Path) {
			if !hasUsers {
				writeError(w, r, http.StatusUnauthorized, "setup_required", "Initial inspector setup is required")
				return
			}
			writeError(w, r, http.StatusUnauthorized, "unauthorized", "Authentication required")
			return
		}

		if !hasUsers {
			http.Redirect(w, r, "/setup", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})
}
