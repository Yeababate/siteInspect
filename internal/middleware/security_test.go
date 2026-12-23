package middleware

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHostHeadersAndRecovery(t *testing.T) {
	h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/panic" {
			panic("boom")
		}
		w.Write([]byte("ok"))
	}), "https://example.com")
	for _, tc := range []struct {
		host, path string
		status     int
	}{{"evil.com", "/", 400}, {"example.com", "/", 200}, {"example.com", "/panic", 500}} {
		req := httptest.NewRequest("GET", "https://"+tc.host+tc.path, nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != tc.status {
			t.Fatalf("%+v got %d", tc, rr.Code)
		}
		if rr.Header().Get("Strict-Transport-Security") != "max-age=31536000" {
			t.Fatal("missing HSTS")
		}
		if tc.status == 200 {
			cookies := rr.Result().Cookies()
			if len(cookies) != 1 || !cookies[0].Secure || cookies[0].Name != "__Host-siteinspect_csrf" {
				t.Fatal("HTTPS cookie")
			}
		}
	}
}

func TestForgeryAndRateLimit(t *testing.T) {
	h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), "http://example.com")
	for i := 0; i < 21; i++ {
		form := url.Values{"csrf_token": {"forged"}}
		req := httptest.NewRequest("POST", "http://example.com/defects", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "siteinspect_csrf", Value: "forged"})
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		want := 403
		if i == 20 {
			want = 429
		}
		if rr.Code != want {
			t.Fatalf("request %d got %d want %d", i, rr.Code, want)
		}
	}
}

func TestLogsExcludeQueryAndCredentials(t *testing.T) {
	var buffer bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buffer, nil)))
	h := Security(http.NotFoundHandler(), "http://example.com")
	req := httptest.NewRequest("GET", "http://example.com/missing?password=secret", nil)
	req.SetBasicAuth("user", "secret")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if strings.Contains(buffer.String(), "secret") || !strings.Contains(buffer.String(), `"status":404`) {
		t.Fatal(buffer.String())
	}
}

// Native browser forms derive their Origin from Referrer-Policy. no-referrer
// produces Origin: null, breaking strict origin checks even on our own forms.
func TestFormOriginPolicy(t *testing.T) {
	const origin = "http://example.com"
	h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}), origin)
	page := httptest.NewRecorder()
	h.ServeHTTP(page, httptest.NewRequest("GET", origin+"/defects", nil))
	if got := page.Header().Get("Referrer-Policy"); got != "same-origin" {
		t.Fatalf("native forms need same-origin referrer policy, got %q", got)
	}
	cookie := page.Result().Cookies()[0]
	for _, tc := range []struct {
		origin string
		status int
	}{
		{origin, http.StatusNoContent},
		{"null", http.StatusForbidden},
		{"http://evil.example", http.StatusForbidden},
	} {
		form := url.Values{"csrf_token": {cookie.Value}}
		req := httptest.NewRequest("POST", origin+"/defects", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", tc.origin)
		req.AddCookie(cookie)
		response := httptest.NewRecorder()
		h.ServeHTTP(response, req)
		if response.Code != tc.status {
			t.Fatalf("origin %q: got %d want %d", tc.origin, response.Code, tc.status)
		}
	}
}

func assertMiddlewareJSONError(t *testing.T, rr *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rr.Code != wantStatus {
		t.Fatalf("status = %d, want %d; body = %s", rr.Code, wantStatus, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &env); err != nil {
		t.Fatalf("invalid JSON error body: %v (%s)", err, rr.Body.String())
	}
	if env.Error.Code != wantCode || env.Error.Message == "" {
		t.Fatalf("got error %+v, want code %q with non-empty message", env.Error, wantCode)
	}
}

func TestCSPHeaderIncludesScriptAndConnectSelf(t *testing.T) {
	h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), "http://example.com")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "http://example.com/", nil))
	want := "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' blob:; media-src 'self'; manifest-src 'self'; worker-src 'self'; connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"
	if got := rr.Header().Get("Content-Security-Policy"); got != want {
		t.Fatalf("CSP = %q, want %q", got, want)
	}
}

func TestAPISecurityHostOriginCSRFContentType(t *testing.T) {
	const origin = "https://example.com"
	h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}), origin)

	// Host mismatch -> 400 JSON.
	req := httptest.NewRequest(http.MethodGet, "https://evil.com/api/defects", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	assertMiddlewareJSONError(t, rr, http.StatusBadRequest, "bad_request")

	// Valid GET sets CSRF cookie.
	req = httptest.NewRequest(http.MethodGet, origin+"/api/defects", nil)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("valid GET /api/defects: %d", rr.Code)
	}
	cookie := rr.Result().Cookies()[0]

	makeReq := func(method, target, ct, orig, secFetch, csrfHeader string, withCookie bool) *httptest.ResponseRecorder {
		var body io.Reader
		if method != http.MethodDelete {
			body = strings.NewReader(`{"title":"test"}`)
		}
		r := httptest.NewRequest(method, origin+target, body)
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		if orig != "" {
			r.Header.Set("Origin", orig)
		}
		if secFetch != "" {
			r.Header.Set("Sec-Fetch-Site", secFetch)
		}
		if csrfHeader != "" {
			r.Header.Set("X-CSRF-Token", csrfHeader)
		}
		if withCookie {
			r.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	// Bad Origin and Sec-Fetch-Site -> 403 JSON.
	assertMiddlewareJSONError(t, makeReq(http.MethodPost, "/api/defects", "application/json", "https://evil.example", "", cookie.Value, true), http.StatusForbidden, "forbidden")
	assertMiddlewareJSONError(t, makeReq(http.MethodPost, "/api/defects", "application/json", "null", "", cookie.Value, true), http.StatusForbidden, "forbidden")
	assertMiddlewareJSONError(t, makeReq(http.MethodPost, "/api/defects", "application/json", origin, "cross-site", cookie.Value, true), http.StatusForbidden, "forbidden")

	// Missing/wrong Content-Type on POST/PATCH/PUT -> 415 JSON.
	assertMiddlewareJSONError(t, makeReq(http.MethodPost, "/api/defects", "text/plain", origin, "", cookie.Value, true), http.StatusUnsupportedMediaType, "unsupported_media_type")
	assertMiddlewareJSONError(t, makeReq(http.MethodPatch, "/api/defects/1", "application/x-www-form-urlencoded", origin, "", cookie.Value, true), http.StatusUnsupportedMediaType, "unsupported_media_type")
	assertMiddlewareJSONError(t, makeReq(http.MethodPut, "/api/defects/1", "", origin, "", cookie.Value, true), http.StatusUnsupportedMediaType, "unsupported_media_type")

	// Missing/wrong CSRF header or cookie on unsafe methods -> 403 JSON.
	assertMiddlewareJSONError(t, makeReq(http.MethodPost, "/api/defects", "application/json", origin, "", "", true), http.StatusForbidden, "forbidden")
	assertMiddlewareJSONError(t, makeReq(http.MethodPatch, "/api/defects/1", "application/json", origin, "", "forged", true), http.StatusForbidden, "forbidden")
	assertMiddlewareJSONError(t, makeReq(http.MethodDelete, "/api/defects/1", "", origin, "", cookie.Value, false), http.StatusForbidden, "forbidden")
	assertMiddlewareJSONError(t, makeReq(http.MethodDelete, "/api/defects/1", "", origin, "", "", true), http.StatusForbidden, "forbidden")

	// Valid POST/PATCH/PUT with application/json; charset=utf-8 and valid DELETE without Content-Type -> 204.
	for _, method := range []string{http.MethodPost, http.MethodPatch, http.MethodPut} {
		rec := makeReq(method, "/api/defects", "application/json; charset=utf-8", origin, "same-origin", cookie.Value, true)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("valid %s /api/defects got %d (%s)", method, rec.Code, rec.Body.String())
		}
	}
	delRec := makeReq(http.MethodDelete, "/api/defects/1", "", origin, "same-origin", cookie.Value, true)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("valid DELETE /api/defects/1 without Content-Type got %d (%s)", delRec.Code, delRec.Body.String())
	}
}

func TestAPIBodyLimitRateLimitAndPanicRecovery(t *testing.T) {
	const origin = "http://example.com"

	t.Run("8 KiB MaxBytesReader without ParseForm", func(t *testing.T) {
		var sawMaxBytes bool
		h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, err := io.ReadAll(r.Body)
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				sawMaxBytes = true
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}), origin)

		get := httptest.NewRecorder()
		h.ServeHTTP(get, httptest.NewRequest(http.MethodGet, origin+"/api/summary", nil))
		cookie := get.Result().Cookies()[0]

		req := httptest.NewRequest(http.MethodPost, origin+"/api/defects", strings.NewReader(`{"data":"`+strings.Repeat("a", 9000)+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Token", cookie.Value)
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if !sawMaxBytes || rr.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("expected MaxBytesError on >8 KiB API body, sawMaxBytes=%v status=%d", sawMaxBytes, rr.Code)
		}
	})

	t.Run("rate limit returns 429 JSON", func(t *testing.T) {
		h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}), origin)

		for i := 0; i < 21; i++ {
			req := httptest.NewRequest(http.MethodPost, origin+"/api/defects", strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CSRF-Token", "forged")
			req.AddCookie(&http.Cookie{Name: "siteinspect_csrf", Value: "forged"})
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if i == 20 {
				assertMiddlewareJSONError(t, rr, http.StatusTooManyRequests, "rate_limited")
				if rr.Header().Get("Retry-After") != "1" {
					t.Fatalf("Retry-After = %q, want 1", rr.Header().Get("Retry-After"))
				}
			} else if rr.Code != http.StatusForbidden {
				t.Fatalf("request %d: got %d want 403", i, rr.Code)
			}
		}
	})

	t.Run("panic recovery returns 500 JSON on /api/", func(t *testing.T) {
		h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			panic("api boom")
		}), origin)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, origin+"/api/panic", nil))
		assertMiddlewareJSONError(t, rr, http.StatusInternalServerError, "internal_error")
	})
}

func TestPhotoUploadMiddlewareRulesAndSegmentMatching(t *testing.T) {
	const origin = "http://example.com"

	newHandler := func(onRead func(r *http.Request) int) (http.Handler, *http.Cookie) {
		h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if onRead != nil {
				w.WriteHeader(onRead(r))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		}), origin)
		get := httptest.NewRecorder()
		h.ServeHTTP(get, httptest.NewRequest(http.MethodGet, origin+"/api/summary", nil))
		return h, get.Result().Cookies()[0]
	}

	t.Run("photo upload enforces CSRF, Origin, Sec-Fetch-Site, and multipart Content-Type", func(t *testing.T) {
		h, cookie := newHandler(nil)

		send := func(method, path, ct, orig, secFetch, csrf string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(method, origin+path, strings.NewReader("body"))
			if ct != "" {
				req.Header.Set("Content-Type", ct)
			}
			if orig != "" {
				req.Header.Set("Origin", orig)
			}
			if secFetch != "" {
				req.Header.Set("Sec-Fetch-Site", secFetch)
			}
			if csrf != "" {
				req.Header.Set("X-CSRF-Token", csrf)
			}
			req.AddCookie(cookie)
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			return rr
		}

		// Missing CSRF, bad Origin, cross-site Sec-Fetch-Site -> 403 JSON.
		assertMiddlewareJSONError(t, send(http.MethodPost, "/api/defects/1/photos", "multipart/form-data; boundary=abc", origin, "", ""), http.StatusForbidden, "forbidden")
		assertMiddlewareJSONError(t, send(http.MethodPost, "/api/defects/1/photos", "multipart/form-data; boundary=abc", "http://evil.example", "", cookie.Value), http.StatusForbidden, "forbidden")
		assertMiddlewareJSONError(t, send(http.MethodPost, "/api/defects/1/photos", "multipart/form-data; boundary=abc", origin, "cross-site", cookie.Value), http.StatusForbidden, "forbidden")

		// Wrong Content-Type on photo upload -> 415 JSON.
		assertMiddlewareJSONError(t, send(http.MethodPost, "/api/defects/1/photos", "application/json", origin, "", cookie.Value), http.StatusUnsupportedMediaType, "unsupported_media_type")
		assertMiddlewareJSONError(t, send(http.MethodPost, "/api/defects/1/photos", "", origin, "", cookie.Value), http.StatusUnsupportedMediaType, "unsupported_media_type")

		// Non-exact-4-segment paths and non-POST methods must NOT get multipart exception.
		for _, tc := range []struct {
			method, path string
		}{
			{http.MethodPost, "/api/defects/1/extra/photos"},
			{http.MethodPost, "/api/defects/photos"},
			{http.MethodPost, "/api/defects//photos"},
			{http.MethodPatch, "/api/defects/1/photos"},
		} {
			assertMiddlewareJSONError(t, send(tc.method, tc.path, "multipart/form-data; boundary=abc", origin, "", cookie.Value), http.StatusUnsupportedMediaType, "unsupported_media_type")
		}

		// Valid POST /api/defects/1/photos with multipart/form-data passes middleware.
		okRR := send(http.MethodPost, "/api/defects/1/photos", "multipart/form-data; boundary=abc", origin, "same-origin", cookie.Value)
		if okRR.Code != http.StatusNoContent {
			t.Fatalf("valid photo upload middleware status = %d (%s), want 204", okRR.Code, okRR.Body.String())
		}
	})

	t.Run("photo upload body limit allows >8 KiB and caps at 20 MiB + 64 KiB", func(t *testing.T) {
		var lastMaxBytes bool
		h, cookie := newHandler(func(r *http.Request) int {
			_, err := io.ReadAll(r.Body)
			var tooLarge *http.MaxBytesError
			lastMaxBytes = errors.As(err, &tooLarge)
			if lastMaxBytes {
				return http.StatusRequestEntityTooLarge
			}
			return http.StatusNoContent
		})

		// 16 KiB body succeeds on photo upload route (exceeds 8 KiB JSON limit).
		req16 := httptest.NewRequest(http.MethodPost, origin+"/api/defects/1/photos", bytes.NewReader(make([]byte, 16*1024)))
		req16.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
		req16.Header.Set("Origin", origin)
		req16.Header.Set("X-CSRF-Token", cookie.Value)
		req16.AddCookie(cookie)
		rr16 := httptest.NewRecorder()
		h.ServeHTTP(rr16, req16)
		if rr16.Code != http.StatusNoContent || lastMaxBytes {
			t.Fatalf("16 KiB photo upload got status=%d maxBytes=%v, want 204/false", rr16.Code, lastMaxBytes)
		}

		// 20 MiB + 64 KiB + 1 byte triggers MaxBytesError.
		over := make([]byte, 20*1024*1024+64*1024+1)
		reqOver := httptest.NewRequest(http.MethodPost, origin+"/api/defects/1/photos", bytes.NewReader(over))
		reqOver.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
		reqOver.Header.Set("Origin", origin)
		reqOver.Header.Set("X-CSRF-Token", cookie.Value)
		reqOver.AddCookie(cookie)
		rrOver := httptest.NewRecorder()
		h.ServeHTTP(rrOver, reqOver)
		if rrOver.Code != http.StatusRequestEntityTooLarge || !lastMaxBytes {
			t.Fatalf("oversized photo upload got status=%d maxBytes=%v, want 413/true", rrOver.Code, lastMaxBytes)
		}
	})

	t.Run("floor plan upload enforces CSRF, multipart Content-Type, and 25 MiB limit", func(t *testing.T) {
		var lastMaxBytes bool
		h, cookie := newHandler(func(r *http.Request) int {
			_, err := io.ReadAll(r.Body)
			var tooLarge *http.MaxBytesError
			lastMaxBytes = errors.As(err, &tooLarge)
			if lastMaxBytes {
				return http.StatusRequestEntityTooLarge
			}
			return http.StatusNoContent
		})

		// Missing CSRF -> 403.
		reqNoCSRF := httptest.NewRequest(http.MethodPost, origin+"/api/floor-plans", strings.NewReader("body"))
		reqNoCSRF.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
		reqNoCSRF.Header.Set("Origin", origin)
		reqNoCSRF.AddCookie(cookie)
		rrNoCSRF := httptest.NewRecorder()
		h.ServeHTTP(rrNoCSRF, reqNoCSRF)
		assertMiddlewareJSONError(t, rrNoCSRF, http.StatusForbidden, "forbidden")

		// Wrong Content-Type -> 415.
		reqWrongCT := httptest.NewRequest(http.MethodPost, origin+"/api/floor-plans", strings.NewReader("{}"))
		reqWrongCT.Header.Set("Content-Type", "application/json")
		reqWrongCT.Header.Set("Origin", origin)
		reqWrongCT.Header.Set("X-CSRF-Token", cookie.Value)
		reqWrongCT.AddCookie(cookie)
		rrWrongCT := httptest.NewRecorder()
		h.ServeHTTP(rrWrongCT, reqWrongCT)
		assertMiddlewareJSONError(t, rrWrongCT, http.StatusUnsupportedMediaType, "unsupported_media_type")

		// 16 KiB multipart upload passes.
		reqOK := httptest.NewRequest(http.MethodPost, origin+"/api/floor-plans", bytes.NewReader(make([]byte, 16*1024)))
		reqOK.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
		reqOK.Header.Set("Origin", origin)
		reqOK.Header.Set("X-CSRF-Token", cookie.Value)
		reqOK.AddCookie(cookie)
		rrOK := httptest.NewRecorder()
		h.ServeHTTP(rrOK, reqOK)
		if rrOK.Code != http.StatusNoContent || lastMaxBytes {
			t.Fatalf("valid floor plan upload got status=%d maxBytes=%v, want 204/false", rrOK.Code, lastMaxBytes)
		}

		// 25 MiB + 64 KiB + 1 byte triggers MaxBytesError.
		reqOver := httptest.NewRequest(http.MethodPost, origin+"/api/floor-plans", bytes.NewReader(make([]byte, 25*1024*1024+64*1024+1)))
		reqOver.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
		reqOver.Header.Set("Origin", origin)
		reqOver.Header.Set("X-CSRF-Token", cookie.Value)
		reqOver.AddCookie(cookie)
		rrOver := httptest.NewRecorder()
		h.ServeHTTP(rrOver, reqOver)
		if rrOver.Code != http.StatusRequestEntityTooLarge || !lastMaxBytes {
			t.Fatalf("oversized floor plan upload got status=%d maxBytes=%v, want 413/true", rrOver.Code, lastMaxBytes)
		}
	})
}

func TestPerIPRateLimitIsolationAndProxyExtraction(t *testing.T) {
	const origin = "http://example.com"
	h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}), origin)

	get := httptest.NewRecorder()
	h.ServeHTTP(get, httptest.NewRequest(http.MethodGet, origin+"/api/summary", nil))
	cookie := get.Result().Cookies()[0]

	sendPost := func(remoteAddr, xRealIP, xff string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, origin+"/api/defects", strings.NewReader(`{}`))
		req.RemoteAddr = remoteAddr
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Token", cookie.Value)
		if xRealIP != "" {
			req.Header.Set("X-Real-IP", xRealIP)
		}
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// Exhaust IP A's burst of 20 writes.
	for i := 0; i < 20; i++ {
		rr := sendPost("203.0.113.10:12345", "", "")
		if rr.Code != http.StatusNoContent {
			t.Fatalf("IP A request %d: got %d want 204", i, rr.Code)
		}
	}
	// 21st request from IP A is rate limited.
	rrLimited := sendPost("203.0.113.10:54321", "", "")
	assertMiddlewareJSONError(t, rrLimited, http.StatusTooManyRequests, "rate_limited")

	// Spoofing X-Real-IP / X-Forwarded-For from a non-loopback peer does NOT bypass IP A's limit.
	rrSpoofed := sendPost("203.0.113.10:54322", "198.51.100.99", "198.51.100.99")
	assertMiddlewareJSONError(t, rrSpoofed, http.StatusTooManyRequests, "rate_limited")

	// A different IP (IP B) is completely unaffected by IP A exhausting its bucket.
	rrB := sendPost("203.0.113.11:22222", "", "")
	if rrB.Code != http.StatusNoContent {
		t.Fatalf("IP B request: got %d want 204", rrB.Code)
	}

	// Requests arriving from loopback reverse proxy use X-Real-IP or rightmost non-loopback X-Forwarded-For.
	rrProxyA := sendPost("127.0.0.1:40000", "203.0.113.10", "")
	assertMiddlewareJSONError(t, rrProxyA, http.StatusTooManyRequests, "rate_limited")

	rrProxyXFF := sendPost("[::1]:40001", "", "198.51.100.1, 203.0.113.10, 127.0.0.1")
	assertMiddlewareJSONError(t, rrProxyXFF, http.StatusTooManyRequests, "rate_limited")

	rrProxyFresh := sendPost("127.0.0.1:40002", "", "203.0.113.10, 198.51.100.55")
	if rrProxyFresh.Code != http.StatusNoContent {
		t.Fatalf("loopback proxy with fresh client IP: got %d want 204", rrProxyFresh.Code)
	}
}

func TestAuthEndpointStricterRateLimit(t *testing.T) {
	const origin = "http://example.com"
	h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}), origin)

	get := httptest.NewRecorder()
	h.ServeHTTP(get, httptest.NewRequest(http.MethodGet, origin+"/api/summary", nil))
	cookie := get.Result().Cookies()[0]

	send := func(path, remoteAddr string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, origin+path, strings.NewReader(`{}`))
		req.RemoteAddr = remoteAddr
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Token", cookie.Value)
		req.AddCookie(cookie)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// First 10 requests to /api/auth/login from IP A succeed.
	for i := 0; i < 10; i++ {
		rr := send("/api/auth/login", "198.51.100.10:1111")
		if rr.Code != http.StatusNoContent {
			t.Fatalf("login request %d: got %d want 204", i, rr.Code)
		}
	}

	// 11th request to /api/auth/login from IP A is rate limited with Retry-After: 5.
	rr11 := send("/api/auth/login", "198.51.100.10:1112")
	assertMiddlewareJSONError(t, rr11, http.StatusTooManyRequests, "rate_limited")
	if rr11.Header().Get("Retry-After") != "5" {
		t.Fatalf("Retry-After = %q, want 5", rr11.Header().Get("Retry-After"))
	}

	// /api/auth/forgot-password shares the stricter auth limiter for the same IP.
	rrForgot := send("/api/auth/forgot-password", "198.51.100.10:1113")
	assertMiddlewareJSONError(t, rrForgot, http.StatusTooManyRequests, "rate_limited")

	// Another IP is still allowed to call /api/auth/login.
	rrOtherIP := send("/api/auth/login", "198.51.100.11:2222")
	if rrOtherIP.Code != http.StatusNoContent {
		t.Fatalf("other IP login request: got %d want 204", rrOtherIP.Code)
	}

	// IP A can still make normal API writes since its general bucket still has tokens.
	rrNormal := send("/api/defects", "198.51.100.10:1114")
	if rrNormal.Code != http.StatusNoContent {
		t.Fatalf("normal API write after auth rate limit: got %d want 204", rrNormal.Code)
	}
}

func TestIPRateLimiterBoundedEviction(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := newIPRateLimiter(1, 2, 5*time.Minute, time.Minute, 3)

	// Insert 3 distinct IPs at staggered times.
	if !l.allow("10.0.0.1", base) {
		t.Fatal("expected 10.0.0.1 allowed")
	}
	if !l.allow("10.0.0.2", base.Add(time.Second)) {
		t.Fatal("expected 10.0.0.2 allowed")
	}
	if !l.allow("10.0.0.3", base.Add(2*time.Second)) {
		t.Fatal("expected 10.0.0.3 allowed")
	}
	if len(l.buckets) != 3 {
		t.Fatalf("buckets len = %d, want 3", len(l.buckets))
	}

	// Inserting a 4th IP must evict the oldest (10.0.0.1) so map stays bounded at maxEntries.
	if !l.allow("10.0.0.4", base.Add(3*time.Second)) {
		t.Fatal("expected 10.0.0.4 allowed")
	}
	if len(l.buckets) != 3 {
		t.Fatalf("buckets len after eviction = %d, want 3", len(l.buckets))
	}
	if _, exists := l.buckets["10.0.0.1"]; exists {
		t.Fatal("expected oldest IP 10.0.0.1 to be evicted")
	}

	// Advancing past staleAfter cleans up all stale buckets on the next call.
	if !l.allow("10.0.0.5", base.Add(10*time.Minute)) {
		t.Fatal("expected 10.0.0.5 allowed")
	}
	if len(l.buckets) != 1 {
		t.Fatalf("buckets len after stale cleanup = %d, want 1", len(l.buckets))
	}
}

func TestCacheControlHeaders(t *testing.T) {
	const origin = "http://example.com"
	h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), origin)

	for _, tc := range []struct {
		method string
		path   string
		want   string
	}{
		{http.MethodGet, "/static/app.js", "public, max-age=3600"},
		{http.MethodHead, "/static/styles.css", "public, max-age=3600"},
		{http.MethodGet, "/static/img/logo.png", "public, max-age=86400"},
		{http.MethodHead, "/static/video/hero.mp4", "public, max-age=86400"},
		{http.MethodPost, "/static/app.js", "no-store"},
		{http.MethodGet, "/", "no-store"},
		{http.MethodGet, "/defects", "no-store"},
		{http.MethodGet, "/api/defects", "no-store"},
		{http.MethodPost, "/api/defects", "no-store"},
	} {
		req := httptest.NewRequest(tc.method, origin+tc.path, nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if got := rr.Header().Get("Cache-Control"); got != tc.want {
			t.Fatalf("%s %s: Cache-Control = %q, want %q", tc.method, tc.path, got, tc.want)
		}
		if tc.want != "no-store" && len(rr.Result().Cookies()) != 0 {
			t.Fatalf("%s %s: cacheable static response must not emit Set-Cookie, got %v", tc.method, tc.path, rr.Result().Cookies())
		}
	}
}

func TestCSRFSecretPersistsAcrossRestarts(t *testing.T) {
	const origin = "http://example.com"
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	t.Run("shared CSRF_SECRET accepts tokens across restarts", func(t *testing.T) {
		t.Setenv("CSRF_SECRET", "stable-test-csrf-secret-at-least-32-chars")

		h1 := Security(okHandler, origin)
		h2 := Security(okHandler, origin)

		getRR := httptest.NewRecorder()
		h1.ServeHTTP(getRR, httptest.NewRequest(http.MethodGet, origin+"/api/defects", nil))
		cookies := getRR.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("expected 1 CSRF cookie, got %d", len(cookies))
		}
		cookie := cookies[0]

		postReq := httptest.NewRequest(http.MethodPost, origin+"/api/defects", strings.NewReader(`{}`))
		postReq.Header.Set("Content-Type", "application/json")
		postReq.Header.Set("Origin", origin)
		postReq.Header.Set("X-CSRF-Token", cookie.Value)
		postReq.AddCookie(cookie)

		postRR := httptest.NewRecorder()
		h2.ServeHTTP(postRR, postReq)
		if postRR.Code != http.StatusNoContent {
			t.Fatalf("second Security instance rejected token from first: status=%d body=%s", postRR.Code, postRR.Body.String())
		}
	})

	t.Run("unset CSRF_SECRET generates independent random keys", func(t *testing.T) {
		t.Setenv("CSRF_SECRET", "")

		h1 := Security(okHandler, origin)
		h2 := Security(okHandler, origin)

		getRR := httptest.NewRecorder()
		h1.ServeHTTP(getRR, httptest.NewRequest(http.MethodGet, origin+"/api/defects", nil))
		cookie := getRR.Result().Cookies()[0]

		postReq := httptest.NewRequest(http.MethodPost, origin+"/api/defects", strings.NewReader(`{}`))
		postReq.Header.Set("Content-Type", "application/json")
		postReq.Header.Set("Origin", origin)
		postReq.Header.Set("X-CSRF-Token", cookie.Value)
		postReq.AddCookie(cookie)

		postRR := httptest.NewRecorder()
		h2.ServeHTTP(postRR, postReq)
		assertMiddlewareJSONError(t, postRR, http.StatusForbidden, "forbidden")
	})
}
