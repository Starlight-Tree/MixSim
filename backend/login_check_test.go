package main

// ログインの確認で断るときの応答とログ。材料の登録（code なし）とチャット（code つき）で、同じ確認を使う（server.go の verifyLogin）。

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginRefusals(t *testing.T) {
	const (
		material = "/api/materials"
		chat     = "/api/chat/turn"
	)
	for _, c := range []struct {
		name, path    string
		authn         authenticator
		authorization string
		status        int
		body, log     string // log が空なら、認証の失敗のログは出ない
	}{
		{"登録: 未設定", material, nil, "Bearer u1", 503, `"detail":"ログインが設定されていません"`, ""},
		{"登録: ヘッダーなし", material, chatFakeAuth{}, "", 401, `"detail":"ログインが必要です"`, ""},
		{"登録: Bearer でない", material, chatFakeAuth{}, "Basic abc", 401, `"detail":"ログインが必要です"`, ""},
		{"登録: 無効", material, chatFakeAuth{}, "Bearer bad", 401, `"detail":"ログインが必要です"`, "\n認証に失敗しました (reason="},
		{"登録: 鍵が取れない", material, chatFakeAuth{}, "Bearer down", 503, `"detail":"ログインを確認できません"`, ""},
		{"チャット: Bearer でない", chat, chatFakeAuth{}, "Basic abc", 401, `"code":"login_required","detail":"ログインが必要です"`, ""},
		{"チャット: 無効", chat, chatFakeAuth{}, "Bearer bad", 401, `"code":"login_required","detail":"ログインが必要です"`, "\nチャットの認証に失敗しました (reason="},
		{"チャット: 鍵が取れない", chat, chatFakeAuth{}, "Bearer down", 503, `"code":"login_unavailable","detail":"ログインを確認できません"`, ""},
	} {
		logs := &logRecorder{}
		r := httptest.NewRequest(http.MethodPost, c.path, strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		if c.authorization != "" {
			r.Header.Set("Authorization", c.authorization)
		}
		response := serve(newServer(newFixtureStore(t), c.authn, testRegistrants, logs.logf), r)
		if response.Code != c.status || response.Body.String() != problemJSON(c.status, c.body) {
			t.Errorf("%s: %d %s", c.name, response.Code, response.Body)
		}
		if got, want := response.Header().Get("WWW-Authenticate"), map[bool]string{true: "Bearer"}[c.status == 401]; got != want {
			t.Errorf("%s: WWW-Authenticate = %q", c.name, got)
		}
		text := "\n" + logs.text()
		if (c.log == "" && strings.Contains(text, "認証に失敗")) || !strings.Contains(text, c.log) {
			t.Errorf("%s のログ: %s", c.name, text)
		}
	}
}
