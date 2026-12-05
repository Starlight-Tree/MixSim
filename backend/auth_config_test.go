package main

import (
	"fmt"
	"strings"
	"testing"

	"mixsim/api/internal/auth"
)

func TestAuthFromEnv(t *testing.T) {
	for _, c := range []struct {
		name string
		env  map[string]string
		want *auth.Config
		log  string
	}{
		{"未設定", map[string]string{}, nil, ""},
		{"発行元だけ", map[string]string{"AUTH_ISSUER": "https://session.firebase.google.com/p"}, nil, ""},
		{"対象が無い（既定は持たない）",
			map[string]string{"AUTH_ISSUER": "https://session.firebase.google.com/p", "AUTH_KEYS_URL": "https://keys.example/publicKeys"}, nil, ""},
		{"そろっている（末尾の / は外す）",
			map[string]string{"AUTH_ISSUER": " https://session.firebase.google.com/p/ ", "AUTH_KEYS_URL": "https://keys.example/publicKeys", "AUTH_AUDIENCE": " p "},
			&auth.Config{Issuer: "https://session.firebase.google.com/p", KeysURL: "https://keys.example/publicKeys", Audience: "p"}, ""},
		{"形が不正（値はログに出さない）", map[string]string{"AUTH_ISSUER": "localhost:3600", "AUTH_KEYS_URL": "http://u:pw@b/keys", "AUTH_AUDIENCE": "p"},
			nil, "AUTH_ISSUER"},
	} {
		var logged strings.Builder
		got := authFromEnv(func(name string) string { return c.env[name] }, func(format string, args ...any) {
			fmt.Fprintf(&logged, format, args...)
		})
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("%s: %+v", c.name, got)
		}
		if !strings.Contains(logged.String(), c.log) || (c.log == "" && logged.Len() > 0) ||
			strings.Contains(logged.String(), "pw") || strings.Contains(logged.String(), "localhost") {
			t.Errorf("%s: ログ = %q", c.name, logged.String())
		}
	}
}
