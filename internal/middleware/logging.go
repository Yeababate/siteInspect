package middleware

import (
	"log/slog"
	"net/http"
	"time"
)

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
					writeError(response, r, http.StatusInternalServerError, "internal_error", "Internal server error")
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
