package auth

import (
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

func TestEmailVerifiedNeedsBooleanTrue(t *testing.T) {
	for _, c := range []struct {
		name  string
		value any
		want  bool
	}{
		{"true", true, true}, {"false", false, false}, {"文字の true", "true", false}, {"数の 1", 1.0, false}, {"なし", nil, false},
	} {
		claims := jwt.MapClaims{"sub": "user-0001", "email": "a@example.test"}
		if c.value != nil {
			claims["email_verified"] = c.value
		}
		id, err := identityFrom(claims)
		if err != nil || id.EmailVerified != c.want {
			t.Errorf("%s: %v, %v", c.name, id.EmailVerified, err)
		}
	}
}
