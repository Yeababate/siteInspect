package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestAuthenticationHostHeadersAndRecovery(t *testing.T) {
	h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/panic" {
			panic("boom")
		}
		w.Write([]byte("ok"))
	}), "https://example.com", "inspector", "long-development-password")
	for _, tc := range []struct {
		host, path, password string
		status               int
	}{{"example.com", "/", "", 401}, {"evil.com", "/", "long-development-password", 400}, {"example.com", "/", "wrong", 401}, {"example.com", "/", "long-development-password", 200}, {"example.com", "/panic", "long-development-password", 500}} {
		req := httptest.NewRequest("GET", "https://"+tc.host+tc.path, nil)
		req.SetBasicAuth("inspector", tc.password)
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
	h := Security(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), "http://example.com", "", "")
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
	h := Security(http.NotFoundHandler(), "http://example.com", "", "")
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
	}), origin, "", "")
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
