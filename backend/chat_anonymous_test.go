package main

// 未ログインの自由入力（全員で 1 つの枠・全体の枠・接続元ごとの連打の見張り）。docs/api.md「回数と上限」。

import (
	"net/http"
	"testing"
)

func anonPost(env *chatEnv, client string, body any) *http.Request {
	req := newJSONRequest(body, "")
	if client != "" {
		req.Header.Set("X-Mixsim-Client", client)
	}
	return req
}

func TestChatAnonymous(t *testing.T) {
	good := aiOutput(t, map[string]any{"action": "clarify"})

	t.Run("未ログインの枠が尽きたら 429 quota_user（提供元を呼ばない）。ログイン中の人は使える", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		env.service.anonLimit = 2
		for i := 0; i < 2; i++ {
			if r := serve(env.handler, anonPost(env, "10.0.0.1", textTurn("こんにちは"))); r.Code != 200 {
				t.Fatalf("%d 回目: %d %s", i+1, r.Code, r.Body)
			}
		}
		r := serve(env.handler, anonPost(env, "10.0.0.2", textTurn("こんにちは")))
		if r.Code != 429 || errorCode(t, r) != codeQuotaUser {
			t.Fatalf("尽きた後: %d %s", r.Code, r.Body)
		}
		if env.interpreter.calls() != 2 {
			t.Errorf("提供元 %d 回", env.interpreter.calls())
		}
		if r := env.post(t, "u1", textTurn("こんにちは")); r.Code != 200 {
			t.Errorf("ログイン中: %d %s", r.Code, r.Body)
		}
	})

	t.Run("未ログインは、全体の枠も使う（全体が尽きたら 429 quota_all）", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 1)
		if r := serve(env.handler, anonPost(env, "10.0.0.1", textTurn("こんにちは"))); r.Code != 200 {
			t.Fatalf("1 回目: %d %s", r.Code, r.Body)
		}
		r := serve(env.handler, anonPost(env, "10.0.0.2", textTurn("こんにちは")))
		if r.Code != 429 || errorCode(t, r) != codeQuotaAll {
			t.Errorf("2 回目: %d %s", r.Code, r.Body)
		}
	})

	t.Run("短時間の連打は接続元ごと（同じ接続元は 7 回目で too_fast。別の接続元は通る）", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 1000)
		env.service.anonLimit = 1000
		for i := 0; i < chatPerUserPerMinute; i++ {
			if r := serve(env.handler, anonPost(env, "10.0.0.1", textTurn("こんにちは"))); r.Code != 200 {
				t.Fatalf("%d 回目: %d %s", i+1, r.Code, r.Body)
			}
		}
		r := serve(env.handler, anonPost(env, "10.0.0.1", textTurn("こんにちは")))
		if r.Code != 429 || errorCode(t, r) != codeTooFast {
			t.Errorf("同じ接続元の次: %d %s", r.Code, r.Body)
		}
		if r := serve(env.handler, anonPost(env, "10.0.0.2", textTurn("こんにちは"))); r.Code != 200 {
			t.Errorf("別の接続元: %d %s", r.Code, r.Body)
		}
	})

	t.Run("接続元の値が無い・形が違うときは 1 つにまとめる（通る）", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		for _, client := range []string{"", "bad value!", "ZZZ"} {
			if r := serve(env.handler, anonPost(env, client, textTurn("こんにちは"))); r.Code != 200 && r.Code != 429 {
				t.Errorf("client=%q: %d %s", client, r.Code, r.Body)
			}
		}
		if got := anonymousKey(anonPost(env, "bad value!", textTurn("x"))); got != "anon:unknown" {
			t.Errorf("形が違う値の単位: %q", got)
		}
		if got := anonymousKey(anonPost(env, "2001:db8:0:1::/64", textTurn("x"))); got != "anon:2001:db8:0:1::/64" {
			t.Errorf("IPv6 の単位: %q", got)
		}
	})
}
