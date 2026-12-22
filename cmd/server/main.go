package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"siteinspect/internal/handler"
	"siteinspect/internal/mailer"
	"siteinspect/internal/middleware"
	"siteinspect/internal/repository"
	"siteinspect/internal/service"
)

func main() {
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
	secure := strings.HasPrefix(origin, "https://")
	pages, err := handler.NewWithSecure(defects, "templates", secure)
	if err != nil {
		return fmt.Errorf("load templates: %w", err)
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
	// Explicit assets avoid directory listings and unintended file exposure.
	mux.HandleFunc("GET /static/css/style.css", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/css/style.css")
	})
	mux.HandleFunc("GET /static/js/app.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/js/app.js")
	})
	mux.HandleFunc("GET /static/js/floor_plans.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/js/floor_plans.js")
	})
	mux.HandleFunc("GET /static/js/auth.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/js/auth.js")
	})
	mux.HandleFunc("GET /static/js/team.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/js/team.js")
	})
	mux.HandleFunc("GET /static/js/report.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/js/report.js")
	})
	mux.HandleFunc("GET /static/js/landing.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/js/landing.js")
	})
	mux.HandleFunc("GET /static/img/logo.svg", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/img/logo.svg")
	})
	mux.HandleFunc("GET /static/video/hero.mp4", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/video/hero.mp4")
	})
	mux.HandleFunc("GET /static/img/hero-poster.avif", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/img/hero-poster.avif")
	})
	mux.HandleFunc("GET /manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
		http.ServeFile(w, r, "static/manifest.json")
	})
	mux.HandleFunc("GET /sw.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Service-Worker-Allowed", "/")
		http.ServeFile(w, r, "static/sw.js")
	})
	server := &http.Server{
		Addr:              addr,
		Handler:           middleware.Security(middleware.RequireAuth(mux, authSvc, secure), origin),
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
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	slog.Info("server stopped")
	return nil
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
