package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

const (
	// SessionTTL is the lifetime of a browser session cookie.
	SessionTTL = 7 * 24 * time.Hour

	sessionTokenBytes = 32
)

// CookieName returns the session cookie name appropriate for the scheme.
func CookieName(secure bool) string {
	if secure {
		return "__Host-siteinspect_session"
	}
	return "siteinspect_session"
}

// NewSessionToken generates a cryptographically random 32-byte session token
// and returns the raw hex token alongside its SHA-256 hex digest for storage.
func NewSessionToken() (rawToken string, tokenHash string, err error) {
	buf := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generate session token: %w", err)
	}
	rawToken = hex.EncodeToString(buf)
	return rawToken, HashSessionToken(rawToken), nil
}

// HashSessionToken returns the SHA-256 hex digest of a raw session token.
func HashSessionToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}
