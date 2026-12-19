package main

import "testing"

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
