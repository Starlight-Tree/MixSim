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
		{"発行元だけ", map[string]string{"AUTH_ISSUER": "http://localhost:3600"}, nil, ""},
		{"そろっている（末尾の / は外し、対象は既定）",
			map[string]string{"AUTH_ISSUER": " http://localhost:3600/ ", "AUTH_JWKS_URL": "http://frontend:3000/api/auth/jwks"},
			&auth.Config{Issuer: "http://localhost:3600", JWKSURL: "http://frontend:3000/api/auth/jwks", Audience: "mixsim"}, ""},
		{"対象の指定", map[string]string{"AUTH_ISSUER": "http://a", "AUTH_JWKS_URL": "http://b/jwks", "AUTH_AUDIENCE": "x"},
			&auth.Config{Issuer: "http://a", JWKSURL: "http://b/jwks", Audience: "x"}, ""},
		{"形が不正（値はログに出さない）", map[string]string{"AUTH_ISSUER": "localhost:3600", "AUTH_JWKS_URL": "http://u:pw@b/jwks"},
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
