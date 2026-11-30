package main

import (
	"testing"

	"mixsim/api/internal/auth"
)

func TestRegistrants(t *testing.T) {
	allowed := parseRegistrants(" Writer@Example.test , ,k@example.test,")
	if len(allowed) != 2 {
		t.Fatalf("一覧 = %v", allowed)
	}
	identity := func(email string, verified bool) auth.Identity {
		return auth.Identity{Sub: "user-0001", Email: &email, EmailVerified: verified}
	}
	for _, c := range []struct {
		name string
		id   auth.Identity
		want bool
	}{
		{"大文字と小文字は区別しない", identity("WRITER@example.TEST", true), true},
		{"確認していないメール", identity("writer@example.test", false), false},
		{"一覧にない", identity("other@example.test", true), false},
		{"一部が同じだけ", identity("writer@example.test.evil", true), false},
		{"ケルビン記号は k ではない", identity("\u212a@example.test", true), false},
		{"メールがない", auth.Identity{Sub: "user-0001", EmailVerified: true}, false},
	} {
		if got := allowed.allows(c.id); got != c.want {
			t.Errorf("%s = %v", c.name, got)
		}
	}
	for _, list := range []string{"", " ", ",,"} {
		if parseRegistrants(list).allows(identity("writer@example.test", true)) || parseRegistrants(list).allows(identity("", true)) {
			t.Errorf("空の一覧 %q で許可した", list)
		}
	}
}
