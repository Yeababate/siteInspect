package middleware

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

const brandedError500HTML = `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <meta name="color-scheme" content="light">
    <meta name="theme-color" content="#6100fe">
    <title>500 Internal server error — SiteInspect</title>
    <link rel="icon" type="image/svg+xml" href="/static/img/logo.svg">
    <link rel="stylesheet" href="/static/css/style.css">
  </head>
  <body>
    <main class="auth-shell">
      <section class="auth-card" aria-labelledby="error-heading">
        <div class="auth-header">
          <a class="brand" href="/" aria-label="SiteInspect home">
            <span class="brand-mark" aria-hidden="true">
              <img src="/static/img/logo.svg" alt="" width="36" height="36">
            </span>
            <span class="brand-name">SiteInspect</span>
          </a>
          <span class="badge" data-priority="High">HTTP 500</span>
        </div>

        <div class="auth-copy">
          <h1 id="error-heading">Something went wrong</h1>
          <p class="intro">An unexpected error occurred while handling your request. Please try again in a moment.</p>
        </div>

        <div class="form-actions">
          <a class="button" href="/overview">Go to overview <span aria-hidden="true">→</span></a>
        </div>

        <p class="auth-footer-link"><a href="/">← Back to SiteInspect</a></p>
      </section>
    </main>
  </body>
</html>
`

func prefersJSON(r *http.Request) bool {
	if isAPIPath(r.URL.Path) {
		return true
	}
	accept := strings.ToLower(r.Header.Get("Accept"))
	return strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html")
}

func writePanicError(w http.ResponseWriter, r *http.Request) {
	if prefersJSON(r) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]string{
				"code":    "internal_error",
				"message": "Internal server error",
			},
		})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = w.Write([]byte(brandedError500HTML))
}

// responseLog captures the actual response status and bytes sent.
type responseLog struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *responseLog) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *responseLog) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *responseLog) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(body)
	w.bytes += n
	return n, err
}

// RequestLog records requests without query strings, bodies, or credentials.
func RequestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		response := &responseLog{ResponseWriter: w}
		defer func() {
			if failure := recover(); failure != nil {
				// net/http uses ErrAbortHandler to abort a connection without a response.
				if failure == http.ErrAbortHandler {
					panic(failure)
				}
				slog.Error("request panic", "method", r.Method, "path", r.URL.Path, "error", failure)
				if response.status == 0 {
					writePanicError(response, r)
				} else {
					panic(http.ErrAbortHandler)
				}
			}
			status := response.status
			if status == 0 {
				status = http.StatusOK
			}
			level := slog.LevelInfo
			if status >= 500 {
				level = slog.LevelError
			} else if status >= 400 {
				level = slog.LevelWarn
			}
			slog.Log(r.Context(), level, "http request", "method", r.Method, "path", r.URL.Path, "status", status, "bytes", response.bytes, "duration_ms", float64(time.Since(start).Microseconds())/1000)
		}()
		next.ServeHTTP(response, r)
	})
}
