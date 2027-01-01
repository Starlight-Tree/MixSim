package auth

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

func derefOr(p *string, none string) string {
	if p == nil {
		return none
	}
	return *p
}

// identityOf は、sub だけが正しい claims に over を足して、取り出した人を返す。
func identityOf(t *testing.T, over jwt.MapClaims) Identity {
	t.Helper()
	c := jwt.MapClaims{"sub": testSub}
	for k, v := range over {
		c[k] = v
	}
	id, err := identityFrom(c)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestIdentityMissingClaimsBecomeNull(t *testing.T) {
	id := identityOf(t, nil)
	b, err := json.Marshal(id)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"sub":"` + testSub + `","email":null}`; string(b) != want {
		t.Errorf("JSON = %s\n期待 = %s", b, want)
	}
}

func TestIdentityEmailIsTrimmedAndKeepsItsCase(t *testing.T) {
	id := identityOf(t, jwt.MapClaims{"email": " Tanaka@Example.com "})
	if got := derefOr(id.Email, "<nil>"); got != "Tanaka@Example.com" {
		t.Errorf("email=%v", got)
	}
}

func TestIdentityEmail(t *testing.T) {
	at254 := strings.Repeat("a", 254-len("@example.com")) + "@example.com"
	cases := []struct {
		name  string
		email any
		want  string
	}{
		{"ふつう", "tanaka@example.com", "tanaka@example.com"},
		{"@ が無い", "not-an-email", "<nil>"},
		{"254 文字を超える", strings.Repeat("a", 250) + "@example.com", "<nil>"},
		{"255 文字", strings.Repeat("a", 243) + "@example.com", "<nil>"},
		{"ちょうど 254 文字", at254, at254},
		{"空白だけ", "   ", "<nil>"},
		{"数", 123, "<nil>"},
		{"配列", []string{"a@example.com"}, "<nil>"},
		{"null", nil, "<nil>"},
		{"文字数はコードポイント（日本語 254 文字は持つ）", strings.Repeat("あ", 252) + "@a", strings.Repeat("あ", 252) + "@a"},
		{"日本語 255 文字は持たない", strings.Repeat("あ", 253) + "@a", "<nil>"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := derefOr(identityOf(t, jwt.MapClaims{"email": c.email}).Email, "<nil>"); got != c.want {
				t.Errorf("email = %q, 期待 %q", got, c.want)
			}
		})
	}
}

func TestIdentityEmailVerifiedIsNotExposed(t *testing.T) {
	b, _ := json.Marshal(identityOf(t, jwt.MapClaims{"email_verified": true}))
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if len(m) != 2 {
		t.Errorf("キー = %v", m)
	}
	for _, k := range []string{"sub", "email"} {
		if _, ok := m[k]; !ok {
			t.Errorf("%s が無い", k)
		}
	}
}

func TestValidUserID(t *testing.T) {
	for s, want := range map[string]bool{
		"abcdefgh":              true,
		strings.Repeat("a", 64): true,
		"ba_user-0000_0001":     true,
		"ABCDEFGH12345678":      true,
		"abcdefg":               false, // 7 文字
		strings.Repeat("a", 65): false,
		"":                      false,
		"has space in it!":      false,
		"abcdefgh\n":            false, // 末尾の改行
		"abcdefǵ":              false,
		"ａｂｃｄｅｆｇｈ":              false, // 全角の英字
		"abcdefg.h":             false,
		"abcdefg/h":             false,
	} {
		if got := validUserID(s); got != want {
			t.Errorf("validUserID(%q) = %v, 期待 %v", s, got, want)
		}
	}
}

func TestIdentityRejectsASubThatIsNotAString(t *testing.T) {
	for _, sub := range []any{nil, 12345678, []string{"abcdefgh"}, true} {
		if _, err := identityFrom(jwt.MapClaims{"sub": sub}); !isInvalid(err, reasonSubject) {
			t.Errorf("sub=%v: err = %v", sub, err)
		}
	}
	if _, err := identityFrom(jwt.MapClaims{}); !isInvalid(err, reasonSubject) {
		t.Errorf("sub なし: err = %v", err)
	}
}

func isInvalid(err error, reason string) bool { return err != nil && Reason(err) == reason }
