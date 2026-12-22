package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
)

type tokenKey struct{}

func Token(r *http.Request) string { token, _ := r.Context().Value(tokenKey{}).(string); return token }

func isAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}

func multipartUploadLimit(method, path string) (int64, bool) {
	if method != http.MethodPost || !strings.HasPrefix(path, "/") {
		return 0, false
	}
	if path == "/api/floor-plans" {
		return 25*1024*1024 + 64*1024, true
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) == 4 && parts[0] == "api" && parts[1] == "defects" && parts[2] != "" && parts[3] == "photos" {
		return 20*1024*1024 + 64*1024, true
	}
	return 0, false
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	if isAPIPath(r.URL.Path) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]string{
				"code":    code,
				"message": message,
			},
		})
		return
	}
	http.Error(w, message, status)
}

// Security is constructed once; its CSRF signing key rotates on server restart.
// All requests pass host checks, browser security headers and logging.
// Unsafe methods also pass origin, size, rate and CSRF checks.
func Security(next http.Handler, origin string) http.Handler {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic("unable to initialize CSRF signing key")
	}
	secure := strings.HasPrefix(origin, "https://")
	host := strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
	cookieName := "siteinspect_csrf"
	if secure {
		cookieName = "__Host-siteinspect_csrf"
	}
	sign := func(value string) string {
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(value))
		return hex.EncodeToString(mac.Sum(nil))
	}
	valid := func(token string) bool {
		parts := strings.Split(token, ".")
		if len(parts) != 2 || len(parts[0]) != 64 {
			return false
		}
		if _, err := hex.DecodeString(parts[0]); err != nil {
			return false
		}
		return hmac.Equal([]byte(parts[1]), []byte(sign(parts[0])))
	}
	var mu sync.Mutex
	tokens, last := float64(20), time.Now()
	allowWrite := func() bool {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		tokens += now.Sub(last).Seconds() // One write per second, burst of 20.
		if tokens > 20 {
			tokens = 20
		}
		last = now
		if tokens < 1 {
			return false
		}
		tokens--
		return true
	}
	protected := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			writeError(w, r, http.StatusBadRequest, "bad_request", "Invalid host")
			return
		}
		token := ""
		if cookie, err := r.Cookie(cookieName); err == nil && valid(cookie.Value) {
			token = cookie.Value
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if !allowWrite() {
				w.Header().Set("Retry-After", "1")
				writeError(w, r, http.StatusTooManyRequests, "rate_limited", "Too many requests")
				return
			}
			// Reject origins that differ even by scheme or port, and browsers reporting cross-site requests.
			if value := r.Header.Get("Origin"); value != "" && value != origin {
				writeError(w, r, http.StatusForbidden, "forbidden", "Invalid origin")
				return
			}
			if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				writeError(w, r, http.StatusForbidden, "forbidden", "Cross-site request rejected")
				return
			}
			if isAPIPath(r.URL.Path) {
				if token == "" || !hmac.Equal([]byte(token), []byte(r.Header.Get("X-CSRF-Token"))) {
					writeError(w, r, http.StatusForbidden, "forbidden", "Invalid or missing CSRF token")
					return
				}
				if limit, ok := multipartUploadLimit(r.Method, r.URL.Path); ok {
					contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
					if err != nil || contentType != "multipart/form-data" {
						writeError(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be multipart/form-data")
						return
					}
					r.Body = http.MaxBytesReader(w, r.Body, limit)
				} else {
					if r.Method == http.MethodPost || r.Method == http.MethodPatch || r.Method == http.MethodPut {
						rawCT := strings.TrimSpace(r.Header.Get("Content-Type"))
						allowEmptyBody := r.Method == http.MethodPost && r.URL.Path == "/api/auth/logout" && rawCT == ""
						if !allowEmptyBody {
							contentType, _, err := mime.ParseMediaType(rawCT)
							if err != nil || contentType != "application/json" {
								writeError(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json")
								return
							}
						}
					}
					r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
				}
			} else {
				contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
				if err != nil || contentType != "application/x-www-form-urlencoded" {
					http.Error(w, "Unsupported content type", http.StatusUnsupportedMediaType)
					return
				}
				r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
				if err := r.ParseForm(); err != nil {
					var tooLarge *http.MaxBytesError
					if errors.As(err, &tooLarge) {
						http.Error(w, "Form is too large", http.StatusRequestEntityTooLarge)
					} else {
						http.Error(w, "Invalid form", http.StatusBadRequest)
					}
					return
				}
				if token == "" || !hmac.Equal([]byte(token), []byte(r.PostForm.Get("csrf_token"))) {
					http.Error(w, "Form expired. Reload the page and try again.", http.StatusForbidden)
					return
				}
			}
		} else if token == "" {
			random := make([]byte, 32)
			if _, err := rand.Read(random); err != nil {
				writeError(w, r, http.StatusInternalServerError, "internal_error", "Unable to initialize form")
				return
			}
			value := hex.EncodeToString(random)
			token = value + "." + sign(value)
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", Secure: secure, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tokenKey{}, token)))
	})
	headers := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:; media-src 'self'; manifest-src 'self'; worker-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		// Keep same-origin form POSTs from acquiring an opaque (null) Origin.
		// Referrers are still omitted entirely for cross-origin destinations.
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Cache-Control", "no-store")
		if secure {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		protected.ServeHTTP(w, r)
	})
	return RequestLog(headers)
}
