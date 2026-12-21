package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDeploymentConfig(t *testing.T) {
	for _, tc := range []struct {
		addr, origin, password string
		valid                  bool
	}{
		{"127.0.0.1:8080", "http://127.0.0.1:8080", "", true},
		{"0.0.0.0:8080", "http://example.com", "", false},
		{"0.0.0.0:8080", "https://example.com", "", false},
		{"127.0.0.1:8080", "https://example.com", "", false},
		{"0.0.0.0:8080", "https://example.com", "a-long-test-password", true},
		{"127.0.0.1:8080", "http://127.0.0.1:8080", "short", false},
		{"127.0.0.1:8080", "http://127.0.0.1:8080/path", "", false},
	} {
		if err := validateConfig(tc.addr, tc.origin, tc.password); (err == nil) != tc.valid {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}

func TestLoadDotEnv(t *testing.T) {
	dir := t.TempDir()
	if err := loadDotEnv(filepath.Join(dir, "missing.env")); err != nil {
		t.Fatalf("missing file should be ignored: %v", err)
	}
	envPath := filepath.Join(dir, ".env")
	content := "# comment\n\nTEST_DOTENV_PLAIN=hello\nexport TEST_DOTENV_QUOTED=\"quoted value\"\nTEST_DOTENV_EXISTING=from-file\n"
	if err := os.WriteFile(envPath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_DOTENV_EXISTING", "from-process")
	t.Cleanup(func() {
		os.Unsetenv("TEST_DOTENV_PLAIN")
		os.Unsetenv("TEST_DOTENV_QUOTED")
	})
	if err := loadDotEnv(envPath); err != nil {
		t.Fatalf("loadDotEnv: %v", err)
	}
	if got := os.Getenv("TEST_DOTENV_PLAIN"); got != "hello" {
		t.Fatalf("plain = %q, want hello", got)
	}
	if got := os.Getenv("TEST_DOTENV_QUOTED"); got != "quoted value" {
		t.Fatalf("quoted = %q, want 'quoted value'", got)
	}
	if got := os.Getenv("TEST_DOTENV_EXISTING"); got != "from-process" {
		t.Fatalf("existing = %q, want from-process", got)
	}
}
