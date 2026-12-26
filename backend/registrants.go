package main

import (
	"strings"

	"mixsim/api/internal/auth"
)

// registrants は、材料と測定値を登録してよい人のメールアドレス（環境変数 MATERIAL_REGISTER_EMAILS。カンマ区切り）。
// 空なら、だれも登録できない。
type registrants map[string]bool

func parseRegistrants(list string) registrants {
	allowed := registrants{}
	for _, email := range strings.Split(list, ",") {
		if email = strings.TrimSpace(email); email != "" {
			allowed[asciiLower(email)] = true
		}
	}
	return allowed
}

// allows は、確認済みのメールアドレスが一覧にあるときだけ true。
func (r registrants) allows(id auth.Identity) bool {
	return id.EmailVerified && id.Email != nil && r[asciiLower(*id.Email)]
}

// asciiLower は、英字（ASCII）だけを小文字にする。strings.ToLower は、見た目の似た別の文字（ケルビン記号など）も英字にするので使わない。
func asciiLower(s string) string {
	return strings.Map(func(c rune) rune {
		if c >= 'A' && c <= 'Z' {
			return c + ('a' - 'A')
		}
		return c
	}, s)
}
