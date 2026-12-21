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

	"siteinspect/internal/ai"
	"siteinspect/internal/handler"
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
	ollamaURL := strings.TrimSpace(os.Getenv("OLLAMA_URL"))
	ollamaModel := strings.TrimSpace(os.Getenv("OLLAMA_MODEL"))
	effectiveOllamaModel := ollamaModel
	if ollamaURL != "" && effectiveOllamaModel == "" {
		effectiveOllamaModel = "gemma3:4b"
	}
	analyzer := ai.NewWithConfig(ai.Config{
		GeminiAPIKey: os.Getenv("GEMINI_API_KEY"),
		GeminiModel:  env("GEMINI_MODEL", "gemini-2.5-pro"),
		OllamaURL:    ollamaURL,
		OllamaModel:  ollamaModel,
	})
	defects := service.NewWithDeps(repo, uploadsDir, analyzer)
	pages, err := handler.New(defects, "templates")
	if err != nil {
		return fmt.Errorf("load templates: %w", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", pages.Home)
	mux.HandleFunc("GET /defects", pages.Defects)
	mux.HandleFunc("POST /defects", pages.CreateDefect)
	handler.NewAPI(defects).RegisterRoutes(mux)
	// Explicit assets avoid directory listings and unintended file exposure.
	mux.HandleFunc("GET /static/css/style.css", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/css/style.css")
	})
	mux.HandleFunc("GET /static/js/theme.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/js/theme.js")
	})
	mux.HandleFunc("GET /static/js/app.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "static/js/app.js")
	})
	server := &http.Server{
		Addr:              addr,
		Handler:           middleware.Security(mux, origin, username, password),
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelError),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      135 * time.Second,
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
	slog.Info("server started", "address", listener.Addr().String(), "origin", origin, "authentication", password != "", "ai_vision", os.Getenv("GEMINI_API_KEY") != "" || effectiveOllamaModel != "", "ollama_model", effectiveOllamaModel)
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
	if password != "" && len(password) < 16 {
		return errors.New("APP_PASSWORD must contain at least 16 characters")
	}
	if (!loopback || u.Scheme == "https") && (password == "" || u.Scheme != "https") {
		return errors.New("remote access requires APP_PASSWORD and an https SITE_ORIGIN behind a TLS reverse proxy")
	}
	if u.Scheme == "http" && u.Host != addr {
		return errors.New("HTTP development SITE_ORIGIN must match ADDR")
	}
	return nil
}
