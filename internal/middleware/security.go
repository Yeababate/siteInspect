package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"
)

type tokenKey struct{}

func Token(r *http.Request) string { token, _ := r.Context().Value(tokenKey{}).(string); return token }

func isAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}

func isAuthRateLimitedPath(path string) bool {
	return path == "/api/auth/login" || path == "/api/auth/forgot-password"
}

func cacheControlHeader(method, path string) string {
	if method == http.MethodGet || method == http.MethodHead {
		if strings.HasPrefix(path, "/static/img/") || strings.HasPrefix(path, "/static/video/") {
			return "public, max-age=86400"
		}
		if strings.HasPrefix(path, "/static/") {
			return "public, max-age=3600"
		}
	}
	return "no-store"
}

func clientIP(r *http.Request) string {
	raw := strings.TrimSpace(r.RemoteAddr)
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		if raw == "" {
			return "unknown"
		}
		return raw
	}
	addr = addr.Unmap()
	if addr.IsLoopback() {
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if parsed, err := netip.ParseAddr(xri); err == nil {
				return parsed.Unmap().String()
			}
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				candidate := strings.TrimSpace(parts[i])
				if parsed, err := netip.ParseAddr(candidate); err == nil {
					parsed = parsed.Unmap()
					if !parsed.IsLoopback() {
						return parsed.String()
					}
				}
			}
		}
	}
	return addr.String()
}

type tokenBucket struct {
	tokens float64
	last   time.Time
}

type ipRateLimiter struct {
	mu              sync.Mutex
	rate            float64
	burst           float64
	staleAfter      time.Duration
	cleanupInterval time.Duration
	maxEntries      int
	lastCleanup     time.Time
	buckets         map[string]*tokenBucket
}

func newIPRateLimiter(rate, burst float64, staleAfter, cleanupInterval time.Duration, maxEntries int) *ipRateLimiter {
	return &ipRateLimiter{
		rate:            rate,
		burst:           burst,
		staleAfter:      staleAfter,
		cleanupInterval: cleanupInterval,
		maxEntries:      maxEntries,
		lastCleanup:     time.Now(),
		buckets:         make(map[string]*tokenBucket),
	}
}

func (l *ipRateLimiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if now.Sub(l.lastCleanup) >= l.cleanupInterval || len(l.buckets) >= l.maxEntries {
		for k, b := range l.buckets {
			if now.Sub(b.last) > l.staleAfter {
				delete(l.buckets, k)
			}
		}
		l.lastCleanup = now
	}

	b, ok := l.buckets[ip]
	if !ok {
		if len(l.buckets) >= l.maxEntries {
			var oldestKey string
			var oldestTime time.Time
			first := true
			for k, existing := range l.buckets {
				if first || existing.last.Before(oldestTime) {
					oldestKey = k
					oldestTime = existing.last
					first = false
				}
			}
			if !first {
				delete(l.buckets, oldestKey)
			}
		}
		b = &tokenBucket{tokens: l.burst, last: now}
		l.buckets[ip] = b
	}

	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens += elapsed * l.rate
		if b.tokens > l.burst {
			b.tokens = l.burst
		}
		b.last = now
	}

	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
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

// Security is constructed once; its CSRF signing key rotates on server restart
// unless CSRF_SECRET is set in the environment.
// All requests pass host checks, browser security headers and logging.
// Unsafe methods also pass origin, size, rate and CSRF checks.
func Security(next http.Handler, origin string) http.Handler {
	var key []byte
	if secret := strings.TrimSpace(os.Getenv("CSRF_SECRET")); secret != "" {
		if len(secret) < 16 {
			slog.Warn("CSRF_SECRET is shorter than 16 characters; use a 32+ character secret in production")
		}
		sum := sha256.Sum256([]byte(secret))
		key = sum[:]
	} else {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			panic("unable to initialize CSRF signing key")
		}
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
	writeLimiter := newIPRateLimiter(2, 20, 10*time.Minute, time.Minute, 10000)
	authLimiter := newIPRateLimiter(0.2, 10, 15*time.Minute, time.Minute, 10000)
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
			ip := clientIP(r)
			now := time.Now()
			if isAuthRateLimitedPath(r.URL.Path) {
				if !authLimiter.allow(ip, now) {
					w.Header().Set("Retry-After", "5")
					writeError(w, r, http.StatusTooManyRequests, "rate_limited", "Too many requests")
					return
				}
			}
			if !writeLimiter.allow(ip, now) {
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
		} else if token == "" && cacheControlHeader(r.Method, r.URL.Path) == "no-store" {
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
		w.Header().Set("Cache-Control", cacheControlHeader(r.Method, r.URL.Path))
		if secure {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		protected.ServeHTTP(w, r)
	})
	return RequestLog(headers)
}
