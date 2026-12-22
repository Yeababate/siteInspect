package auth

import (
	"context"
	"strings"
	"testing"

	"siteinspect/internal/model"
)

func TestHashAndVerifyPassword(t *testing.T) {
	hash1, err := HashPassword("CorrectHorseBatteryStaple!")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(hash1, "pbkdf2_sha256$210000$") {
		t.Fatalf("unexpected hash format: %q", hash1)
	}
	hash2, err := HashPassword("CorrectHorseBatteryStaple!")
	if err != nil {
		t.Fatalf("HashPassword second call: %v", err)
	}
	if hash1 == hash2 {
		t.Fatal("expected distinct random salts for identical passwords")
	}

	if !VerifyPassword("CorrectHorseBatteryStaple!", hash1) {
		t.Fatal("expected valid password to verify")
	}
	if VerifyPassword("WrongPassword123!", hash1) {
		t.Fatal("expected wrong password to fail verification")
	}
	if VerifyPassword("", hash1) || VerifyPassword("abc", "") || VerifyPassword("abc", "malformed") {
		t.Fatal("expected empty/malformed inputs to fail verification")
	}
	if _, err := HashPassword(""); err == nil {
		t.Fatal("expected empty password to return error")
	}
}

func TestSessionTokenAndContext(t *testing.T) {
	raw1, hash1, err := NewSessionToken()
	if err != nil {
		t.Fatalf("NewSessionToken: %v", err)
	}
	raw2, hash2, err := NewSessionToken()
	if err != nil {
		t.Fatalf("NewSessionToken second: %v", err)
	}
	if len(raw1) != 64 || len(hash1) != 64 {
		t.Fatalf("unexpected token lengths: raw=%d hash=%d", len(raw1), len(hash1))
	}
	if raw1 == raw2 || hash1 == hash2 {
		t.Fatal("expected unique session tokens")
	}
	if HashSessionToken(raw1) != hash1 {
		t.Fatal("HashSessionToken mismatch")
	}

	if CookieName(false) != "siteinspect_session" {
		t.Fatalf("http cookie name = %q", CookieName(false))
	}
	if CookieName(true) != "__Host-siteinspect_session" {
		t.Fatalf("https cookie name = %q", CookieName(true))
	}

	if _, ok := UserFromContext(context.Background()); ok {
		t.Fatal("expected no user in empty context")
	}
	want := model.User{ID: 7, Username: "alice", DisplayName: "Alice Inspector", Role: model.RoleInspector, Active: true}
	ctx := WithUser(context.Background(), want)
	got, ok := UserFromContext(ctx)
	if !ok || got.ID != want.ID || got.Username != want.Username || got.Role != want.Role {
		t.Fatalf("UserFromContext = %+v, %v; want %+v", got, ok, want)
	}
}
