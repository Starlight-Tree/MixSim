package main

// POST /api/chat/turn の端から端まで（偽の提供元・固定した API の応答の store・偽の回数の置き場。DB は要らない）。

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const secretUtterance = "熱伝導率0.1以下の配合 SECRET-UTTERANCE-7731"

func TestChatTextEndToEnd(t *testing.T) {
	t.Run("熱伝導率と強度で絞る", func(t *testing.T) {
		output := aiOutput(t, map[string]any{
			"action":  "search_mixes",
			"numbers": []any{aiNumber("conductivity_max", 0.1, "none", "熱伝導率0.1以下"), aiNumber("strength_min", 1, "none", "強度1以上")},
		})
		env := newChatEnv(t, scripted(output), 20, 100)
		response := decodeChat(t, env.post(t, "u1", textTurn("熱伝導率0.1以下で強度1以上の配合は？")))
		if response.V != 1 || response.Reply.Kind != kindSearchResult {
			t.Fatalf("kind = %q", response.Reply.Kind)
		}
		// 熱伝導率 0.1 以下はパーライト 6:1（配合 1）とビーズ（配合 4）。ビーズの圧縮強度は 0.8 で、1 に届かない
		if response.Reply.Headline != "条件を満たす登録の配合は 1 件です。" {
			t.Errorf("結論: %q", response.Reply.Headline)
		}
		if response.Quota == nil || response.Quota.Used != 1 || response.Quota.Limit != 20 {
			t.Errorf("quota = %+v", response.Quota)
		}
		var labels []string
		for _, u := range response.Understood {
			labels = append(labels, u.Label+"="+u.Text)
		}
		want := []string{"熱伝導率=0.1 以下", "圧縮強度=1 以上", "養生・材齢=水中・材齢 28 日"}
		if strings.Join(labels, "|") != strings.Join(want, "|") {
			t.Errorf("読み取った条件: %v、期待 %v", labels, want)
		}
		if got := response.State.RecentMixIDs; len(got) != 1 || got[0] != 1 {
			t.Errorf("直前の配合: %v", got)
		}
		if response.Reply.Premise == nil || response.Reply.Blocks == nil || response.Reply.Refs == nil || response.Reply.Actions == nil {
			t.Error("空の配列が null になっています")
		}
		if len(response.Steps) == 0 {
			t.Error("steps がありません")
		}
	})

	t.Run("断熱の程度を言葉で書いても、熱伝導率で絞り、読み取った条件に出す", func(t *testing.T) {
		output := aiOutput(t, map[string]any{
			"action": "search_mixes", "level": "insulation_high", "numbers": []any{aiNumber("strength_min", 1, "none", "強度 1 以上")},
		})
		env := newChatEnv(t, scripted(output), 20, 100)
		response := decodeChat(t, env.post(t, "u1", textTurn("断熱性が高くて、強度 1 以上の配合は？")))
		if response.Reply.Headline != "条件を満たす登録の配合は 1 件です。" {
			t.Errorf("結論: %q", response.Reply.Headline)
		}
		if got := response.State.RecentMixIDs; len(got) != 1 || got[0] != 1 {
			t.Errorf("直前の配合: %v", got)
		}
		var labels []string
		for _, u := range response.Understood {
			labels = append(labels, u.Label+"="+u.Text)
		}
		if got, want := strings.Join(labels, "|"), "熱伝導率=0.1 以下|圧縮強度=1 以上|養生・材齢=水中・材齢 28 日"; got != want {
			t.Errorf("読み取った条件: %s、期待 %s", got, want)
		}
	})

	t.Run("配合の材料を聞く", func(t *testing.T) {
		output := aiOutput(t, map[string]any{"action": "lookup_mixes", "mix_keys": []string{"m1"}, "asked": "materials"})
		env := newChatEnv(t, scripted(output), 20, 100)
		response := decodeChat(t, env.post(t, "u1", textTurn("P:C=6:1の材料は？")))
		want := "P:C=6:1 の 1 m³ の材料は、パーライト 1,000 L、セメント 250 kg、水 125 kg、AE剤 120 ml です。"
		if response.Reply.Headline != want {
			t.Errorf("結論: %q\n期待: %q", response.Reply.Headline, want)
		}
	})

	t.Run("材料の単価と、聞き返し・範囲外・続きの依頼", func(t *testing.T) {
		env := newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "lookup_materials", "material_keys": []string{"mat1"}, "asked": "price"})), 20, 100)
		got := decodeChat(t, env.post(t, "u1", textTurn("セメントの単価は？")))
		if got.Reply.Kind != kindMaterialLookup || got.Reply.Headline != "普通ポルトランドセメントの単価は、1 kg あたり 18.0 円です。" {
			t.Errorf("材料: %q %q", got.Reply.Kind, got.Reply.Headline)
		}

		env = newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "clarify"})), 20, 100)
		if got := decodeChat(t, env.post(t, "u1", textTurn("あれは？"))); got.Reply.Kind != kindClarify || got.Reply.Headline != textClarify {
			t.Errorf("聞き返し: %+v", got.Reply)
		}
		env = newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "out_of_scope", "has_more": true})), 20, 100)
		got = decodeChat(t, env.post(t, "u1", textTurn("水セメント比とは？")))
		if got.Reply.Kind != kindOutOfScope || got.Reply.Headline != textOutOfScope || !strings.HasSuffix(got.Reply.Detail, textHasMore) {
			t.Errorf("範囲外: %+v", got.Reply)
		}
		// 範囲外・聞き返しの返事には、登録のデータから作った、聞き方の例（ボタン）が付く。ボタンの操作は、そのまま送れる
		labels := map[string]chatOp{}
		for _, a := range got.Reply.Actions {
			labels[a.Label] = a.Op
		}
		for _, want := range []string{"熱伝導率 0.1 以下で、強度が 1 N/mm² 以上の配合は？", "ガイドモードで配合を考える"} {
			if _, ok := labels[want]; !ok {
				t.Errorf("範囲外の例のボタンに %q がありません: %v", want, labels)
			}
		}
		// 例のボタンは 3 つまで（選ぶ手間を増やさない）
		if len(got.Reply.Actions) != 3 {
			t.Errorf("範囲外の例のボタンは 3 つのはず: %d 個 %v", len(got.Reply.Actions), labels)
		}
		env = newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "clarify"})), 20, 100)
		if got := decodeChat(t, env.post(t, "u1", textTurn("あれは？"))); len(got.Reply.Actions) < 3 {
			t.Errorf("聞き返しの例のボタン: %+v", got.Reply.Actions)
		}
	})

	t.Run("あいさつ・お礼・使い方の質問は、固定の文で返し、AI に文を作らせない", func(t *testing.T) {
		cases := []struct {
			action, headline string
			examples         bool
		}{
			{opGreeting, textGreeting, true},
			{opThanks, textThanks, false},
			{opHelp, textHelp, true},
		}
		for _, c := range cases {
			env := newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": c.action})), 20, 100)
			got := decodeChat(t, env.post(t, "u1", textTurn("こんにちは")))
			if got.Reply.Kind != kindSmalltalk || got.Reply.Headline != c.headline || (len(got.Reply.Actions) > 0) != c.examples {
				t.Errorf("%s: %q %q ボタン %d", c.action, got.Reply.Kind, got.Reply.Headline, len(got.Reply.Actions))
			}
		}
	})

	t.Run("あいさつの返事は、発話のあいさつに合わせる（文は Go の固定の文）", func(t *testing.T) {
		for text, want := range map[string]string{
			"おはよう": textGreetingMorning, "おはようございます！": textGreetingMorning, "お早うございます": textGreetingMorning,
			"こんばんは": textGreetingEvening, "こんばんわ": textGreetingEvening,
			"こんにちは": textGreeting, "はじめまして": textGreeting,
		} {
			env := newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "greeting"})), 20, 100)
			got := decodeChat(t, env.post(t, "u1", textTurn(text)))
			if got.Reply.Kind != kindSmalltalk || got.Reply.Headline != want {
				t.Errorf("%s: %q %q", text, got.Reply.Kind, got.Reply.Headline)
			}
		}
	})

	t.Run("状態を引き継ぐ", func(t *testing.T) {
		env := newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "lookup_mixes", "mix_keys": []string{"m2", "m3"}})), 20, 100)
		first := decodeChat(t, env.post(t, "u1", textTurn("4.5:1と3:1を比べて")))
		if len(first.State.RecentMixIDs) != 2 {
			t.Fatalf("直前の配合: %v", first.State.RecentMixIDs)
		}
		body := textTurn("それの材料は？")
		body["state"] = first.State
		decodeChat(t, env.post(t, "u1", body))
		// AI に渡すのは、状態の要約（直前の配合の key。順つき）だけ
		last := env.interpreter.requests[len(env.interpreter.requests)-1]
		if !strings.Contains(string(last.State), `"recent_mix_keys":["m2","m3"]`) {
			t.Errorf("状態の要約: %s", last.State)
		}
	})
}

// 401・上限・DB の失敗・形の誤りでは、提供元を呼ばない。
func TestChatDoesNotCallProvider(t *testing.T) {
	good := aiOutput(t, map[string]any{"action": "clarify"})

	t.Run("無効なトークン・鍵が取れない", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		for _, tc := range []struct {
			token string
			want  int
			code  string
		}{{"bad", 401, codeLoginRequired}, {"down", 503, codeLoginUnavailable}} {
			r := env.post(t, tc.token, textTurn("こんにちは"))
			if r.Code != tc.want || errorCode(t, r) != tc.code {
				t.Errorf("token=%q: %d %s", tc.token, r.Code, r.Body)
			}
			if tc.want == 401 && r.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Error("WWW-Authenticate がありません")
			}
		}
		if env.interpreter.calls() != 0 || env.usage.(*memoryUsage).calls != 0 {
			t.Errorf("提供元 %d 回・予約 %d 回", env.interpreter.calls(), env.usage.(*memoryUsage).calls)
		}
	})

	t.Run("ログインの設定がなくても、未ログインとして使える（枠は未ログインの分）", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		handler := newServerWithChat(newFixtureStore(t), nil, testRegistrants, env.logs.logf, env.service)
		env.handler = handler
		if r := env.post(t, "u1", textTurn("こんにちは")); r.Code != 200 {
			t.Errorf("%d %s", r.Code, r.Body)
		}
		if got := env.usage.(*memoryUsage).rows["2026-12-02|"+chatSubjectAnon]; got != 1 {
			t.Errorf("未ログインの枠: %d", got)
		}
	})

	t.Run("提供元が未設定", func(t *testing.T) {
		env := newChatEnv(t, nil, 20, 100)
		if r := env.post(t, "u1", textTurn("こんにちは")); r.Code != 503 || errorCode(t, r) != codeChatDisabled {
			t.Errorf("%d %s", r.Code, r.Body)
		}
		// チャットの設定そのものがない（newServer）
		plain := newServer(newFixtureStore(t), chatFakeAuth{}, testRegistrants, t.Logf)
		req := newJSONRequest(textTurn("こんにちは"), "u1")
		recorder := serve(plain, req)
		if recorder.Code != 503 || errorCode(t, recorder) != codeChatDisabled {
			t.Errorf("%d %s", recorder.Code, recorder.Body)
		}
		// ボタンの操作は、提供元がなくても使える
		op := opTurn(map[string]any{"type": "lookup_mixes", "mix_ids": []int{1}})
		if r := env.post(t, "", op); r.Code != 200 {
			t.Errorf("ボタン: %d %s", r.Code, r.Body)
		}
	})

	t.Run("回数を数えられない（DB の失敗）", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		env.usage.(*memoryUsage).err = errors.New("接続情報 postgres://secret:pw@host/db")
		r := env.post(t, "u1", textTurn("こんにちは"))
		if r.Code != 503 || errorCode(t, r) != codeChatDisabled {
			t.Errorf("%d %s", r.Code, r.Body)
		}
		if env.interpreter.calls() != 0 {
			t.Error("提供元を呼びました")
		}
		if strings.Contains(r.Body.String(), "secret") || strings.Contains(env.logs.text(), "secret") {
			t.Error("接続情報が出ています")
		}
	})

	t.Run("形の誤り", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		long := strings.Repeat("あ", chatMaxUtteranceRunes+1)
		cases := map[string]any{
			"空の発話":      textTurn("   "),
			"長すぎる発話":    textTurn(long),
			"制御文字":      textTurn("熱伝導率\u0000"),
			"版が違う":      map[string]any{"v": 2, "input": map[string]any{"type": "text", "text": "a"}},
			"未知の type":  map[string]any{"v": 1, "input": map[string]any{"type": "voice"}},
			"未知の項目":     map[string]any{"v": 1, "input": map[string]any{"type": "text", "text": "a"}, "extra": 1},
			"text に op": map[string]any{"v": 1, "input": map[string]any{"type": "text", "text": "a", "op": map[string]any{"type": "lookup_mixes"}}},
			"壊れた JSON":  "{",
			"後ろの余り":     `{"v":1,"input":{"type":"text","text":"a"}} {}`,
		}
		for name, body := range cases {
			r := env.post(t, "u1", body)
			if r.Code != 400 || errorCode(t, r) != codeInvalidRequest {
				t.Errorf("%s: %d %s", name, r.Code, r.Body)
			}
		}
		// 状態が正しくない
		bad := textTurn("a")
		bad["state"] = map[string]any{"mode": "guide"}
		if r := env.post(t, "u1", bad); r.Code != 400 {
			t.Errorf("状態: %d %s", r.Code, r.Body)
		}
		bad["state"] = map[string]any{"mode": "search", "recent_mix_ids": []int{99}}
		if r := env.post(t, "u1", bad); r.Code != 400 {
			t.Errorf("状態の配合 id: %d %s", r.Code, r.Body)
		}
		if env.interpreter.calls() != 0 {
			t.Errorf("提供元を %d 回呼びました", env.interpreter.calls())
		}
	})

	t.Run("本文が大きすぎる・Content-Type", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		r := env.post(t, "u1", `{"v":1,"input":{"type":"text","text":"`+strings.Repeat("a", chatMaxRequestBytes)+`"}}`)
		if r.Code != http.StatusRequestEntityTooLarge || errorCode(t, r) != codeInvalidRequest {
			t.Errorf("%d %s", r.Code, r.Body)
		}
		req := newJSONRequest(textTurn("a"), "u1")
		req.Header.Set("Content-Type", "text/plain")
		if r := serve(env.handler, req); r.Code != http.StatusUnsupportedMediaType {
			t.Errorf("%d", r.Code)
		}
		if env.interpreter.calls() != 0 {
			t.Error("提供元を呼びました")
		}
	})

	t.Run("メソッド", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		recorder := serve(env.handler, newRequest(http.MethodGet, "/api/chat/turn"))
		if recorder.Code != http.StatusMethodNotAllowed || recorder.Header().Get("Allow") != "POST" {
			t.Errorf("%d %q", recorder.Code, recorder.Header().Get("Allow"))
		}
	})
}

// spyBody は、本文を読んだかを覚える。
type spyBody struct {
	io.Reader
	read bool
}

func (b *spyBody) Read(p []byte) (int, error) {
	b.read = true
	return b.Reader.Read(p)
}

func (b *spyBody) Close() error { return nil }

// 認証は、本文を読む前に行う: Authorization がある要求は、本文を読む前に検証する。ない要求は、text か op かを本文で決める。
func TestChatAuthenticatesBeforeReadingBody(t *testing.T) {
	good := aiOutput(t, map[string]any{"action": "clarify"})
	send := func(env *chatEnv, token string, body any) (*httptest.ResponseRecorder, *spyBody) {
		req := newJSONRequest(body, token)
		spy := &spyBody{Reader: req.Body}
		req.Body = spy
		return serve(env.handler, req), spy
	}

	t.Run("text: 無効なトークンは、本文を読まずに 401", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		for _, token := range []string{"bad", "u0"} {
			r, spy := send(env, token, textTurn("こんにちは"))
			if r.Code != 401 || errorCode(t, r) != codeLoginRequired || r.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("%s: %d %s", token, r.Code, r.Body)
			}
			if spy.read {
				t.Errorf("%s: 認証の前に、本文を読みました", token)
			}
		}
		// 大きすぎる本文でも、無効なトークンなら 401（413 で本文の大きさを教えない）
		r, spy := send(env, "bad", `{"v":1,"input":{"type":"text","text":"`+strings.Repeat("a", chatMaxRequestBytes)+`"}}`)
		if r.Code != 401 || spy.read {
			t.Errorf("大きい本文: %d read=%v", r.Code, spy.read)
		}
	})

	t.Run("text: 鍵が取れないときは、本文を読まずに 503", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		r, spy := send(env, "down", textTurn("こんにちは"))
		if r.Code != 503 || errorCode(t, r) != codeLoginUnavailable || spy.read {
			t.Errorf("%d %s read=%v", r.Code, r.Body, spy.read)
		}
	})

	t.Run("text: 正しいトークンは、本文を読んで進む", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		r, spy := send(env, "u1", textTurn("こんにちは"))
		if r.Code != 200 || !spy.read || env.interpreter.calls() != 1 {
			t.Errorf("%d read=%v calls=%d", r.Code, spy.read, env.interpreter.calls())
		}
	})

	t.Run("text: トークンがなくても通る（未ログインの枠と全体の枠に数える。本人の枠は使わない）", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		r, _ := send(env, "", textTurn("こんにちは"))
		if r.Code != 200 || env.interpreter.calls() != 1 {
			t.Errorf("%d %s calls=%d", r.Code, r.Body, env.interpreter.calls())
		}
		rows := env.usage.(*memoryUsage).rows
		if rows["2026-12-02|"+chatSubjectAnon] != 1 || rows["2026-12-02|*"] != 1 || len(rows) != 2 {
			t.Errorf("回数の行: %v", rows)
		}
	})

	t.Run("op: トークンなしは使える。無効なトークンは 401（本文は読まない）", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		op := opTurn(map[string]any{"type": "lookup_mixes", "mix_ids": []int{1}})
		if r, _ := send(env, "", op); r.Code != 200 {
			t.Errorf("トークンなし: %d %s", r.Code, r.Body)
		}
		if r, _ := send(env, "u1", op); r.Code != 200 {
			t.Errorf("正しいトークン: %d %s", r.Code, r.Body)
		}
		r, spy := send(env, "bad", op)
		if r.Code != 401 || spy.read {
			t.Errorf("無効なトークン: %d read=%v", r.Code, spy.read)
		}
		if env.usage.(*memoryUsage).calls != 0 || env.interpreter.calls() != 0 {
			t.Error("op で提供元か DB を使いました")
		}
	})

	t.Run("ログインの設定がない: トークンがあっても、未ログインとして text を通す", func(t *testing.T) {
		env := newChatEnv(t, scripted(good), 20, 100)
		env.handler = newServerWithChat(newFixtureStore(t), nil, testRegistrants, env.logs.logf, env.service)
		r, _ := send(env, "u1", textTurn("こんにちは"))
		if r.Code != 200 {
			t.Errorf("%d %s", r.Code, r.Body)
		}
		// ボタンは、トークンを見ずに使える
		if r, _ := send(env, "u1", opTurn(map[string]any{"type": "lookup_mixes", "mix_ids": []int{1}})); r.Code != 200 {
			t.Errorf("op: %d %s", r.Code, r.Body)
		}
	})
}

// 出力の上限は、設定（CHAT_MAX_OUTPUT_TOKENS）の値を提供元に渡す。
func TestChatPassesMaxOutputTokens(t *testing.T) {
	env := newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "clarify"})), 20, 100)
	decodeChat(t, env.post(t, "u1", textTurn("a")))
	if got := env.interpreter.requests[0].MaxOutputTokens; got != chatMaxOutputTokens {
		t.Errorf("既定: %d", got)
	}
	env.service.maxOutputTokens = 300
	env.clock.advance(11 * time.Second)
	decodeChat(t, env.post(t, "u1", textTurn("a")))
	if got := env.interpreter.requests[1].MaxOutputTokens; got != 300 {
		t.Errorf("設定: %d", got)
	}
}

func TestChatQuota(t *testing.T) {
	output := aiOutput(t, map[string]any{"action": "lookup_mixes", "mix_keys": []string{"m1"}})

	t.Run("本人の上限", func(t *testing.T) {
		env := newChatEnv(t, scripted(output), 2, 100)
		for i := 1; i <= 2; i++ {
			env.clock.advance(11 * time.Second)
			if got := decodeChat(t, env.post(t, "u1", textTurn("a"))); got.Quota.Used != i || got.Quota.Limit != 2 {
				t.Errorf("%d 回目: %+v", i, got.Quota)
			}
		}
		r := env.post(t, "u1", textTurn("a"))
		if r.Code != 429 || errorCode(t, r) != codeQuotaUser || r.Header().Get("Retry-After") == "" {
			t.Fatalf("%d %s %q", r.Code, r.Body, r.Header().Get("Retry-After"))
		}
		if env.interpreter.calls() != 2 {
			t.Errorf("提供元の呼び出し: %d", env.interpreter.calls())
		}
		// 上限に達した本人は、その日は DB を呼ばずに断る
		reserved := env.usage.(*memoryUsage).calls
		for i := 0; i < 3; i++ {
			if r := env.post(t, "u1", textTurn("a")); r.Code != 429 {
				t.Fatalf("%d", r.Code)
			}
		}
		if got := env.usage.(*memoryUsage).calls; got != reserved {
			t.Errorf("上限の後に DB の予約を %d 回呼びました", got-reserved)
		}
		// 別の人は使える
		if r := env.post(t, "u2", textTurn("a")); r.Code != 200 {
			t.Errorf("別の人: %d %s", r.Code, r.Body)
		}
		// 日本時間の 0 時を過ぎると戻る
		env.clock.advance(untilReset(env.clock.Now()) + time.Second)
		if r := env.post(t, "u1", textTurn("a")); r.Code != 200 {
			t.Errorf("翌日: %d %s", r.Code, r.Body)
		}
	})

	t.Run("全体の上限", func(t *testing.T) {
		env := newChatEnv(t, scripted(output), 20, 2)
		for _, token := range []string{"u1", "u2"} {
			if r := env.post(t, token, textTurn("a")); r.Code != 200 {
				t.Fatalf("%s: %d %s", token, r.Code, r.Body)
			}
		}
		r := env.post(t, "u3", textTurn("a"))
		if r.Code != 429 || errorCode(t, r) != codeQuotaAll {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
		reserved := env.usage.(*memoryUsage).calls
		if r := env.post(t, "u4", textTurn("a")); r.Code != 429 || env.usage.(*memoryUsage).calls != reserved {
			t.Errorf("全体の上限の後は、DB を呼ばずに断る: %d、予約 %d → %d", r.Code, reserved, env.usage.(*memoryUsage).calls)
		}
		if env.interpreter.calls() != 2 {
			t.Errorf("提供元の呼び出し: %d", env.interpreter.calls())
		}
	})

	t.Run("ボタンの操作は、回数を使わない", func(t *testing.T) {
		env := newChatEnv(t, scripted(output), 1, 1)
		for i := 0; i < 5; i++ {
			if r := env.post(t, "", opTurn(map[string]any{"type": "search_mixes", "strength_min": 1})); r.Code != 200 {
				t.Fatalf("%d %s", r.Code, r.Body)
			}
		}
		if env.usage.(*memoryUsage).calls != 0 || env.interpreter.calls() != 0 {
			t.Errorf("予約 %d 回・提供元 %d 回", env.usage.(*memoryUsage).calls, env.interpreter.calls())
		}
	})

	t.Run("同じ人の連打と同時", func(t *testing.T) {
		env := newChatEnv(t, scripted(output), 100, 1000)
		for i := 0; i < chatPerUserPerMinute; i++ {
			if r := env.post(t, "u1", textTurn("a")); r.Code != 200 {
				t.Fatalf("%d 回目: %d %s", i+1, r.Code, r.Body)
			}
		}
		r := env.post(t, "u1", textTurn("a"))
		if r.Code != 429 || errorCode(t, r) != codeTooFast || r.Header().Get("Retry-After") == "" {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
		if env.usage.(*memoryUsage).calls != chatPerUserPerMinute {
			t.Errorf("連打で DB を呼びました: %d", env.usage.(*memoryUsage).calls)
		}
		env.clock.advance(61 * time.Second)
		if r := env.post(t, "u1", textTurn("a")); r.Code != 200 {
			t.Errorf("1 分後: %d %s", r.Code, r.Body)
		}
	})

	t.Run("処理中の同じ人", func(t *testing.T) {
		started, release := make(chan struct{}), make(chan struct{})
		slow := &fakeInterpreter{reply: func(InterpretRequest) (InterpretResult, error) {
			close(started)
			<-release
			return InterpretResult{JSON: output}, nil
		}}
		env := newChatEnv(t, slow, 20, 100)
		done := make(chan int)
		go func() { done <- env.post(t, "u1", textTurn("a")).Code }()
		<-started
		if r := env.post(t, "u1", textTurn("a")); r.Code != 429 || errorCode(t, r) != codeTooFast {
			t.Errorf("処理中: %d %s", r.Code, r.Body)
		}
		close(release)
		if code := <-done; code != 200 {
			t.Errorf("1 件目: %d", code)
		}
	})
}

func TestChatProviderErrors(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"提供元の上限", ErrLimited, 503, codeLLMLimited},
		{"提供元の失敗", ErrUnavailable, 502, codeLLMUnavailable},
		{"遮断", ErrBlocked, 502, codeLLMUnavailable},
		{"時間切れ", context.DeadlineExceeded, 502, codeLLMUnavailable},
		{"知らない誤り", errors.New("接続情報 postgres://secret"), 502, codeLLMUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newChatEnv(t, failing(tc.err), 20, 100)
			r := env.post(t, "u1", textTurn("熱伝導率0.1以下"))
			if r.Code != tc.status || errorCode(t, r) != tc.code {
				t.Fatalf("%d %s", r.Code, r.Body)
			}
			if strings.Contains(r.Body.String(), "secret") || strings.Contains(env.logs.text(), "secret") {
				t.Error("提供元の誤りの本文が出ています")
			}
			// 失敗でも回数は戻さない（失敗の繰り返しで、呼び放題にしない）
			if got := env.usage.(*memoryUsage).rows["2026-12-02|user-0001"]; got != 1 {
				t.Errorf("使った回数: %d", got)
			}
		})
	}

	t.Run("使えない応答は、読み取れなかった回答（200）", func(t *testing.T) {
		for name, interpreter := range map[string]*fakeInterpreter{
			"途中で切れた":   failing(ErrBadOutput),
			"壊れた JSON": scripted([]byte(`{"action":`)),
			"空":        scripted(nil),
			"知らない key": scripted(aiOutput(t, map[string]any{"action": "lookup_mixes", "mix_keys": []string{"m999"}})),
		} {
			env := newChatEnv(t, interpreter, 20, 100)
			got := decodeChat(t, env.post(t, "u1", textTurn("熱伝導率0.1以下")))
			if got.Reply.Kind != kindUnreadable || got.Reply.Headline != textUnreadable || got.Quota == nil || got.Quota.Used != 1 {
				t.Errorf("%s: %+v quota=%+v", name, got.Reply, got.Quota)
			}
		}
	})

	t.Run("発話にない数値は通さない", func(t *testing.T) {
		output := aiOutput(t, map[string]any{
			"action":  "search_mixes",
			"numbers": []any{aiNumber("conductivity_max", 0.05, "none", "熱伝導率0.05以下")},
		})
		env := newChatEnv(t, scripted(output), 20, 100)
		got := decodeChat(t, env.post(t, "u1", textTurn("熱伝導率0.1以下の配合は？")))
		if got.Reply.Kind != kindUnreadable {
			t.Errorf("kind = %q", got.Reply.Kind)
		}
	})
}

// 発話の本文・提供元の返した文字列が、ログと応答（読み取った条件）に出ない。
func TestChatLogsAndEchoes(t *testing.T) {
	output := aiOutput(t, map[string]any{
		"action":  "search_mixes",
		"numbers": []any{aiNumber("conductivity_max", 0.1, "none", "熱伝導率0.1以下")},
	})
	env := newChatEnv(t, scripted(output), 20, 100)
	r := env.post(t, "u1", textTurn(secretUtterance))
	if r.Code != 200 {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	for _, text := range []string{env.logs.text(), r.Body.String()} {
		if strings.Contains(text, "SECRET-UTTERANCE") {
			t.Errorf("発話の本文が出ています: %s", text)
		}
	}
	logs := env.logs.text()
	if !strings.Contains(logs, "op=search_mixes") || !strings.Contains(logs, "model=fake-model") || !strings.Contains(logs, "tokens=1200/80/0") {
		t.Errorf("ログに、操作・モデル・トークン数がありません: %q", logs)
	}
	// 提供元に渡したのは、発話・カタログ・状態の要約だけ（利用者の ID・測定値・単価は含めない）
	request := env.interpreter.requests[0]
	all := request.Instructions + string(request.Catalog) + string(request.State) + request.Utterance + string(request.Schema)
	for _, forbidden := range []string{"user-0001", "Bearer", "unit_kg_per_m3", "yen_per_kg", "18000", "29618"} {
		if strings.Contains(all, forbidden) {
			t.Errorf("提供元に渡した内容に %q が含まれています", forbidden)
		}
	}
}

// readCounter は、store の読み取りの回数を数える。
type readCounter struct {
	*fixtureStore
	mu    sync.Mutex
	reads map[string]int
}

func (r *readCounter) count(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads[name]++
}

func (r *readCounter) ReferenceData(ctx context.Context) (ReferenceData, error) {
	r.count("reference")
	return r.fixtureStore.ReferenceData(ctx)
}

func (r *readCounter) Materials(ctx context.Context, id *int) ([]Material, error) {
	r.count("materials")
	return r.fixtureStore.Materials(ctx, id)
}

func (r *readCounter) Mixes(ctx context.Context, id *int) ([]Mix, error) {
	r.count("mixes")
	return r.fixtureStore.Mixes(ctx, id)
}

func (r *readCounter) TestResults(ctx context.Context) ([]TestResult, error) {
	r.count("test_results")
	return r.fixtureStore.TestResults(ctx)
}

// チャットが読む 4 種類のデータは、読み取りのキャッシュを通る（呼ばれる回数で、DB の問い合わせが増えない）。
func TestChatReadsThroughCache(t *testing.T) {
	counter := &readCounter{fixtureStore: newFixtureStore(t), reads: map[string]int{}}
	output := aiOutput(t, map[string]any{"action": "lookup_mixes", "mix_keys": []string{"m1"}})
	env := buildChatEnv(t, newCachedStore(counter), scripted(output), newMemoryUsage(), 100, 1000)
	for i := 0; i < 3; i++ {
		decodeChat(t, env.post(t, "", opTurn(map[string]any{"type": "lookup_materials", "material_ids": []int{1}})))
		env.clock.advance(11 * time.Second)
		decodeChat(t, env.post(t, "u1", textTurn("a")))
	}
	for _, name := range []string{"reference", "materials", "mixes", "test_results"} {
		if counter.reads[name] != 1 {
			t.Errorf("%s の読み取り: %d 回（6 回の要求で 1 回のはず）", name, counter.reads[name])
		}
	}
}
