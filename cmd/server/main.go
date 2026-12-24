package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"siteinspect/internal/handler"
	"siteinspect/internal/mailer"
	"siteinspect/internal/middleware"
	"siteinspect/internal/repository"
	"siteinspect/internal/service"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "probe the local /healthz endpoint and exit")
	healthcheckURL := flag.String("healthcheck-url", "http://127.0.0.1:8080/healthz", "URL to probe when -healthcheck is set")
	flag.Parse()
	if *healthcheck {
		if err := runHealthcheck(*healthcheckURL); err != nil {
			fmt.Fprintf(os.Stderr, "healthcheck failed: %v\n", err)
			os.Exit(1)
		}
		return
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	if err := loadDotEnv(".env"); err != nil {
		return fmt.Errorf("load .env: %w", err)
	}
	addr := env("ADDR", "127.0.0.1:8080")
	origin := env("SITE_ORIGIN", "http://"+addr)
	username, password := env("APP_USER", "inspector"), os.Getenv("APP_PASSWORD")
	if err := validateConfig(addr, origin, password); err != nil {
		return err
	}
	repo, err := repository.Open(env("DATABASE_PATH", "data/siteinspect.db"))
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer repo.Close()
	uploadsDir := env("UPLOADS_DIR", "uploads")
	defects := service.NewWithUploads(repo, uploadsDir)
	authSvc := service.NewAuthService(repo)
	if err := authSvc.BootstrapInitialInspector(context.Background(), username, password); err != nil {
		return fmt.Errorf("bootstrap initial inspector: %w", err)
	}
	mailClient := mailer.New(mailer.Config{
		Host:     os.Getenv("SMTP_HOST"),
		Port:     env("SMTP_PORT", "587"),
		Username: os.Getenv("SMTP_USER"),
		Password: os.Getenv("SMTP_PASS"),
		From:     os.Getenv("SMTP_FROM"),
	})
	if !isLoopbackOrigin(origin) && !mailClient.Enabled() {
		slog.Warn("SMTP is not configured; password-reset and invite emails are disabled until SMTP_HOST and SMTP_FROM are set", "origin", origin)
	}
	secure := strings.HasPrefix(origin, "https://")
	pages, err := handler.NewWithSecure(defects, "templates", secure)
	if err != nil {
		return fmt.Errorf("load templates: %w", err)
	}
	errorTmpl, err := template.ParseFiles("templates/error.html")
	if err != nil {
		return fmt.Errorf("load error template: %w", err)
	}
	pages.SetAuthService(authSvc)
	pages.SetMailer(mailClient)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", pages.Landing)
	mux.HandleFunc("GET /overview", pages.Overview)
	mux.HandleFunc("GET /defects", pages.Defects)
	mux.HandleFunc("POST /defects", pages.CreateDefect)
	mux.HandleFunc("GET /floor-plans", pages.FloorPlans)
	mux.HandleFunc("GET /team", pages.Team)
	mux.HandleFunc("GET /reports/print", pages.Report)
	mux.HandleFunc("GET /login", pages.Login)
	mux.HandleFunc("GET /setup", pages.Setup)
	mux.HandleFunc("GET /forgot-password", pages.ForgotPassword)
	mux.HandleFunc("GET /reset-password", pages.ResetPassword)
	mux.HandleFunc("GET /invite", pages.AcceptInvite)
	api := handler.NewAPI(defects, authSvc, secure)
	api.SetMailer(mailClient, origin)
	api.RegisterRoutes(mux)
	registerStaticRoutes(mux, ".")
	mux.HandleFunc("/", notFoundHandler(errorTmpl))
	appHandler := middleware.Security(middleware.RequireAuth(mux, authSvc, secure), origin)
	rootMux := http.NewServeMux()
	rootMux.HandleFunc("GET /healthz", healthzHandler(repo))
	rootMux.Handle("/", appHandler)
	server := &http.Server{
		Addr:              addr,
		Handler:           rootMux,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelError),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	prunerDone := startSessionPruner(ctx, repo, time.Hour)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			slog.Error("graceful shutdown failed", "error", err)
			server.Close()
		}
	}()
	slog.Info("server started", "address", listener.Addr().String(), "origin", origin, "bootstrap_env", password != "")
	err = server.Serve(listener)
	stop()
	<-finished
	<-prunerDone
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	slog.Info("server stopped")
	return nil
}

func registerStaticRoutes(mux *http.ServeMux, rootDir string) {
	serveStatic := func(route, relPath string) {
		filePath := filepath.Join(rootDir, filepath.FromSlash(relPath))
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filePath)
		})
	}
	// Explicit assets avoid directory listings and unintended file exposure.
	serveStatic("/static/css/style.css", "static/css/style.css")
	serveStatic("/static/js/common.js", "static/js/common.js")
	serveStatic("/static/js/app.js", "static/js/app.js")
	serveStatic("/static/js/floor_plans.js", "static/js/floor_plans.js")
	serveStatic("/static/js/auth.js", "static/js/auth.js")
	serveStatic("/static/js/team.js", "static/js/team.js")
	serveStatic("/static/js/report.js", "static/js/report.js")
	serveStatic("/static/js/landing.js", "static/js/landing.js")
	serveStatic("/static/img/logo.svg", "static/img/logo.svg")
	serveStatic("/static/img/icon-192.png", "static/img/icon-192.png")
	serveStatic("/static/img/icon-512.png", "static/img/icon-512.png")
	serveStatic("/static/img/apple-touch-icon.png", "static/img/apple-touch-icon.png")
	serveStatic("/static/video/hero.mp4", "static/video/hero.mp4")
	serveStatic("/static/img/hero-poster.avif", "static/img/hero-poster.avif")
	serveStatic("/static/offline.html", "static/offline.html")
	mux.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
		http.ServeFile(w, r, filepath.Join(rootDir, "static", "manifest.json"))
	})
	mux.HandleFunc("GET /sw.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Service-Worker-Allowed", "/")
		http.ServeFile(w, r, filepath.Join(rootDir, "static", "sw.js"))
	})
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// loadDotEnv reads KEY=VALUE pairs from path if it exists without overwriting
// variables already present in the process environment.
func loadDotEnv(path string) error {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" {
			continue
		}
		if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'')) {
			value = value[1 : len(value)-1]
		}
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, value); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

func validateConfig(addr, origin, password string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid ADDR: %w", err)
	}
	ip := net.ParseIP(host)
	loopback := host == "localhost" || (ip != nil && ip.IsLoopback())
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || strings.HasSuffix(origin, "/") {
		return errors.New("SITE_ORIGIN must be an http(s) origin without credentials, path, or trailing slash")
	}
	if password != "" && len(password) < 8 {
		return errors.New("APP_PASSWORD must contain at least 8 characters")
	}
	if !loopback && u.Scheme != "https" {
		return errors.New("remote access requires an https SITE_ORIGIN behind a TLS reverse proxy")
	}
	if u.Scheme == "http" && u.Host != addr {
		return errors.New("HTTP development SITE_ORIGIN must match ADDR")
	}
	return nil
}

type pinger interface {
	PingContext(ctx context.Context) error
}

func healthzHandler(db pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			slog.Warn("healthz database ping failed", "error", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"error"}` + "\n"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}` + "\n"))
	}
}

func runHealthcheck(target string) error {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(target)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return nil
}

type sessionPruner interface {
	DeleteExpiredSessions(ctx context.Context, now time.Time) error
}

func startSessionPruner(ctx context.Context, pruner sessionPruner, interval time.Duration) <-chan struct{} {
	done := make(chan struct{})
	prune := func() {
		pruneCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := pruner.DeleteExpiredSessions(pruneCtx, time.Now().UTC()); err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("prune expired sessions failed", "error", err)
		}
	}
	go func() {
		defer close(done)
		prune()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				prune()
			}
		}
	}()
	return done
}

func isLoopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

type errorPageData struct {
	Status      int
	Title       string
	Message     string
	ActionURL   string
	ActionLabel string
}

func notFoundHandler(tmpl *template.Template) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]string{
					"code":    "not_found",
					"message": "Not found",
				},
			})
			return
		}
		var buf bytes.Buffer
		data := errorPageData{
			Status:      http.StatusNotFound,
			Title:       "Page not found",
			Message:     "The page you requested does not exist or may have been moved.",
			ActionURL:   "/overview",
			ActionLabel: "Go to overview",
		}
		if tmpl == nil || tmpl.Execute(&buf, data) != nil {
			http.Error(w, "404 page not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(buf.Bytes())
	}
}
