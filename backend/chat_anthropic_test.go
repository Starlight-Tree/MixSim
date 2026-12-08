package main

// Claude API の提供元（chat_anthropic.go）を、偽の HTTP サーバー（httptest）で確かめる。実 API は呼ばない。
// 偽のサーバーと補助（newFakeGemini・replyJSON・aiOutput など）は chat_gemini_test.go のものを使う（提供元に依らない作り）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// 偽のキー（これが、エラー・ログ・応答に出ないことを確かめる）
const testAnthropicKey = "sk-ant-api03-FAKE-KEY_0123456789abcdefghijk"

func anthropicFor(t *testing.T, f *fakeGemini) *anthropicInterpreter {
	t.Helper()
	a, err := newAnthropicInterpreter(anthropicConfig{APIKey: testAnthropicKey, Model: defaultAnthropicModel, BaseURL: f.URL})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// anthropicReply は、正常な応答（text は、構造化出力の JSON）。
func anthropicReply(text string) map[string]any {
	return map[string]any{
		"id": "msg_01FAKE", "type": "message", "role": "assistant", "model": defaultAnthropicModel,
		"content":       []any{map[string]any{"type": "text", "text": text}},
		"stop_reason":   "end_turn",
		"stop_sequence": nil,
		"usage": map[string]any{
			"input_tokens": 1234, "output_tokens": 56, "output_tokens_details": map[string]any{"thinking_tokens": 7},
			"cache_creation_input_tokens": 0, "cache_read_input_tokens": 0,
		},
	}
}

func anthropicReplyWithStop(reason, text string) map[string]any {
	body := anthropicReply(text)
	body["stop_reason"] = reason
	return body
}

func anthropicOKHandler(t *testing.T) http.HandlerFunc {
	output := string(aiOutput(t, map[string]any{"action": "lookup_mixes", "mix_keys": []string{"m1"}, "asked": "materials"}))
	return func(w http.ResponseWriter, _ *http.Request) { replyJSON(w, anthropicReply(output)) }
}

func anthropicAPIError(status int, kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]any{"type": kind, "message": secretReplyBody + " " + testAnthropicKey}})
	}
}

// 送った schema の、すべての object に additionalProperties:false があり、配列の maxItems・minItems が無い。
func checkAnthropicSchema(t *testing.T, node any, path string) {
	t.Helper()
	switch n := node.(type) {
	case map[string]any:
		if n["type"] == "object" && n["additionalProperties"] != false {
			t.Errorf("%s: additionalProperties が false ではありません", path)
		}
		for _, name := range []string{"maxItems", "minItems"} {
			if _, ok := n[name]; ok {
				t.Errorf("%s: %s が残っています", path, name)
			}
		}
		for key, child := range n {
			checkAnthropicSchema(t, child, path+"."+key)
		}
	case []any:
		for i, child := range n {
			checkAnthropicSchema(t, child, fmt.Sprintf("%s[%d]", path, i))
		}
	}
}

func TestAnthropicRequestShape(t *testing.T) {
	fake := newFakeGemini(t, anthropicOKHandler(t))
	in := testInterpretRequest(t)
	in.MaxOutputTokens = 777
	result, err := anthropicFor(t, fake).Interpret(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls() != 1 {
		t.Fatalf("呼び出し %d 回", fake.calls())
	}
	got := fake.last()
	if got.method != http.MethodPost || got.path != "/v1/messages" {
		t.Errorf("%s %s", got.method, got.path)
	}
	// キーはヘッダーだけ（URL・本文に出ない）
	if got.header.Get("x-api-key") != testAnthropicKey && !strings.Contains(got.header.Get("Authorization"), testAnthropicKey) {
		t.Errorf("キーがヘッダーにありません: x-api-key=%q Authorization=%q", got.header.Get("x-api-key"), got.header.Get("Authorization"))
	}
	if strings.Contains(got.path+got.rawQuery, testAnthropicKey) || strings.Contains(string(got.body), testAnthropicKey) {
		t.Error("キーが URL か本文に出ています")
	}

	var body struct {
		Model     string `json:"model"`
		MaxTokens int    `json:"max_tokens"`
		System    []struct{ Text string }
		Messages  []struct {
			Role    string
			Content []struct{ Type, Text string }
		}
		OutputConfig struct {
			Effort string
			Format struct {
				Type   string
				Schema any
			}
		} `json:"output_config"`
	}
	if err := json.Unmarshal(got.body, &body); err != nil {
		t.Fatal(err)
	}
	if body.Model != defaultAnthropicModel || body.MaxTokens != 777 {
		t.Errorf("model=%q max_tokens=%d（要求の値を送る）", body.Model, body.MaxTokens)
	}
	if len(body.System) != 1 || body.System[0].Text != in.Instructions {
		t.Errorf("system が指示と違います: %+v", body.System)
	}
	if len(body.Messages) != 1 || body.Messages[0].Role != "user" || len(body.Messages[0].Content) != 1 || body.Messages[0].Content[0].Type != "text" {
		t.Fatalf("messages: %+v", body.Messages)
	}
	// 利用者の側は、カタログ・状態・発話を 1 つの JSON のデータにしたもの（発話は文字列。< > & も、そのまま）
	var user struct {
		Catalog, State json.RawMessage
		Utterance      string
	}
	if err := json.Unmarshal([]byte(body.Messages[0].Content[0].Text), &user); err != nil {
		t.Fatal(err)
	}
	if user.Utterance != "P:C=6:1の材料は？" || string(user.Catalog) != string(in.Catalog) || string(user.State) != string(in.State) {
		t.Errorf("利用者の側: %+v", user)
	}
	if body.OutputConfig.Effort != "low" || body.OutputConfig.Format.Type != "json_schema" {
		t.Errorf("output_config = %+v", body.OutputConfig)
	}
	checkAnthropicSchema(t, body.OutputConfig.Format.Schema, "schema")

	// 送ってはいけない設定（モデルによって 400 になる・勝手に呼び出しを増やす）
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(got.body, &raw); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"temperature", "top_p", "top_k", "thinking", "tools", "tool_choice", "stop_sequences", "stream", "metadata", "fallbacks"} {
		if _, ok := raw[name]; ok {
			t.Errorf("%s を送っています", name)
		}
	}

	// 結果: JSON・トークン数（入力・思考を除いた出力・思考）・モデル
	var parsed map[string]any
	if err := json.Unmarshal(result.JSON, &parsed); err != nil || parsed["action"] != "lookup_mixes" {
		t.Errorf("JSON: %s %v", result.JSON, err)
	}
	if result.Usage != (TokenUsage{Input: 1234, Output: 49, Thinking: 7}) || result.Model != defaultAnthropicModel {
		t.Errorf("使用量 %+v・モデル %q", result.Usage, result.Model)
	}
}

// schema の直しは、元の意味（enum・required・properties）を変えない。
func TestAnthropicSchemaKeepsMeaning(t *testing.T) {
	in := testInterpretRequest(t)
	adapted, err := anthropicSchema(in.Schema)
	if err != nil {
		t.Fatal(err)
	}
	checkAnthropicSchema(t, adapted, "schema")
	var original map[string]any
	if err := json.Unmarshal(in.Schema, &original); err != nil {
		t.Fatal(err)
	}
	props := adapted["properties"].(map[string]any)
	origProps := original["properties"].(map[string]any)
	for name, want := range origProps {
		got, ok := props[name].(map[string]any)
		if !ok {
			t.Fatalf("%s が消えています", name)
		}
		if fmt.Sprint(got["enum"]) != fmt.Sprint(want.(map[string]any)["enum"]) {
			t.Errorf("%s の enum が変わっています", name)
		}
	}
	if fmt.Sprint(adapted["required"]) != fmt.Sprint(original["required"]) {
		t.Errorf("required が変わっています")
	}
	// 元の入力（要求の schema）は、変えない
	var again map[string]any
	if err := json.Unmarshal(in.Schema, &again); err != nil || fmt.Sprint(again) != fmt.Sprint(original) {
		t.Errorf("要求の schema が変わっています")
	}
	if _, err := anthropicSchema(json.RawMessage(`not json`)); err == nil {
		t.Error("壊れた schema が通りました")
	}
}

// 思考のブロックが先にあっても、本文だけを読む。
func TestAnthropicReadsTextAfterThinking(t *testing.T) {
	output := string(aiOutput(t, map[string]any{"action": "clarify"}))
	fake := newFakeGemini(t, func(w http.ResponseWriter, _ *http.Request) {
		body := anthropicReply(output)
		body["content"] = []any{
			map[string]any{"type": "thinking", "thinking": "SECRET-THOUGHT", "signature": "c2ln"},
			map[string]any{"type": "text", "text": output},
		}
		replyJSON(w, body)
	})
	result, err := anthropicFor(t, fake).Interpret(context.Background(), testInterpretRequest(t))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(result.JSON), "SECRET-THOUGHT") {
		t.Errorf("思考を読んでいます: %s", result.JSON)
	}
}

func TestAnthropicFailures(t *testing.T) {
	valid := string(aiOutput(t, map[string]any{"action": "clarify"}))
	cases := []struct {
		name    string
		handler http.HandlerFunc
		want    error
		reason  string
	}{
		{"429（レートの上限）", anthropicAPIError(429, "rate_limit_error"), ErrLimited, "http_429"},
		{"402（支払い）", anthropicAPIError(402, "billing_error"), ErrLimited, "http_402"},
		{"529（混み合い）", anthropicAPIError(529, "overloaded_error"), ErrUnavailable, "http_529"},
		{"500", anthropicAPIError(500, "api_error"), ErrUnavailable, "http_500"},
		{"schema を拒む・残高切れの 400", anthropicAPIError(400, "invalid_request_error"), ErrUnavailable, "http_400"},
		{"キーが違う 401", anthropicAPIError(401, "authentication_error"), ErrUnavailable, "http_401"},
		{"権限がない 403", anthropicAPIError(403, "permission_error"), ErrUnavailable, "http_403"},
		{"モデルがない 404", anthropicAPIError(404, "not_found_error"), ErrUnavailable, "http_404"},
		{"JSON でない本文の 502", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(502)
			_, _ = io.WriteString(w, secretReplyBody+" "+testAnthropicKey)
		}, ErrUnavailable, "http_502"},
		{"max_tokens", func(w http.ResponseWriter, _ *http.Request) {
			replyJSON(w, anthropicReplyWithStop("max_tokens", `{"action":`))
		}, ErrBadOutput, "max_tokens"},
		{"refusal", func(w http.ResponseWriter, _ *http.Request) { replyJSON(w, anthropicReplyWithStop("refusal", "")) }, ErrBlocked, "refusal"},
		{"tool_use", func(w http.ResponseWriter, _ *http.Request) { replyJSON(w, anthropicReplyWithStop("tool_use", valid)) }, ErrBadOutput, "stop_other"},
		{"pause_turn", func(w http.ResponseWriter, _ *http.Request) {
			replyJSON(w, anthropicReplyWithStop("pause_turn", valid))
		}, ErrBadOutput, "stop_other"},
		{"終了理由がない", func(w http.ResponseWriter, _ *http.Request) { replyJSON(w, anthropicReplyWithStop("", valid)) }, ErrBadOutput, "stop_other"},
		{"空の本文", func(w http.ResponseWriter, _ *http.Request) { replyJSON(w, anthropicReply("  ")) }, ErrBadOutput, "empty"},
		{"壊れた JSON", func(w http.ResponseWriter, _ *http.Request) {
			replyJSON(w, anthropicReply(`{"action":`+secretReplyBody))
		}, ErrBadOutput, "bad_json"},
		{"思考のブロックだけ", func(w http.ResponseWriter, _ *http.Request) {
			body := anthropicReply(valid)
			body["content"] = []any{map[string]any{"type": "thinking", "thinking": "x", "signature": "c2ln"}}
			replyJSON(w, body)
		}, ErrBadOutput, "empty"},
		{"200 だが JSON でない", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, "<html>"+secretReplyBody+"</html>")
		}, ErrBadOutput, "bad_response"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeGemini(t, tc.handler)
			_, err := anthropicFor(t, fake).Interpret(context.Background(), testInterpretRequest(t))
			if !errors.Is(err, tc.want) || providerReason(err) != tc.reason {
				t.Fatalf("誤り %v（reason=%s）、期待 %v（%s）", err, providerReason(err), tc.want, tc.reason)
			}
			// 失敗でも、呼び出しは 1 回（SDK の既定の再試行は、429・5xx で 2 回まで増やすので、止めてある）
			if fake.calls() != 1 {
				t.Errorf("呼び出し %d 回", fake.calls())
			}
			// エラーに、本文・キーが入らない
			text := fmt.Sprintf("%v|%+v|%#v|%s", err, err, err, providerReason(err))
			for _, secret := range []string{secretReplyBody, testAnthropicKey, "<html>"} {
				if strings.Contains(text, secret) {
					t.Errorf("誤りに %q が出ています: %s", secret, text)
				}
			}
		})
	}
}

func TestAnthropicTimeouts(t *testing.T) {
	t.Run("コンテキストの時間切れ", func(t *testing.T) {
		release := make(chan struct{})
		fake := newFakeGemini(t, func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		})
		defer close(release)
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		_, err := anthropicFor(t, fake).Interpret(ctx, testInterpretRequest(t))
		if !errors.Is(err, ErrUnavailable) || providerReason(err) != "timeout" {
			t.Fatalf("%v（%s）", err, providerReason(err))
		}
		if fake.calls() != 1 {
			t.Errorf("呼び出し %d 回（時間切れでも再試行しない）", fake.calls())
		}
	})

	t.Run("HTTP クライアントの時間切れ", func(t *testing.T) {
		release := make(chan struct{})
		fake := newFakeGemini(t, func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		})
		defer close(release)
		a, err := newAnthropicInterpreter(anthropicConfig{APIKey: testAnthropicKey, Model: defaultAnthropicModel, BaseURL: fake.URL, Timeout: 150 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.Interpret(context.Background(), testInterpretRequest(t))
		if !errors.Is(err, ErrUnavailable) || providerReason(err) != "timeout" {
			t.Fatalf("%v（%s）", err, providerReason(err))
		}
		if fake.calls() != 1 {
			t.Errorf("呼び出し %d 回", fake.calls())
		}
	})

	t.Run("呼び出し側がやめた", func(t *testing.T) {
		fake := newFakeGemini(t, anthropicOKHandler(t))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := anthropicFor(t, fake).Interpret(ctx, testInterpretRequest(t))
		if !errors.Is(err, ErrUnavailable) || providerReason(err) != "canceled" {
			t.Fatalf("%v（%s）", err, providerReason(err))
		}
	})

	t.Run("接続できない", func(t *testing.T) {
		fake := newFakeGemini(t, anthropicOKHandler(t))
		a := anthropicFor(t, fake)
		fake.Close()
		_, err := a.Interpret(context.Background(), testInterpretRequest(t))
		if !errors.Is(err, ErrUnavailable) || strings.Contains(err.Error(), testAnthropicKey) {
			t.Fatalf("%v", err)
		}
	})
}

// リダイレクトを追わない（キーのヘッダーを、別の場所へ送らない）。
func TestAnthropicDoesNotFollowRedirects(t *testing.T) {
	target := newFakeGemini(t, anthropicOKHandler(t))
	for _, status := range []int{301, 302, 307, 308} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			before := target.calls()
			origin := newFakeGemini(t, func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, target.URL+r.URL.Path, status)
			})
			_, err := anthropicFor(t, origin).Interpret(context.Background(), testInterpretRequest(t))
			// SDK は、3xx を状態つきの誤りにせず、ただの誤りで返す（reason は transport）。大事なのは、追わないこと
			if !errors.Is(err, ErrUnavailable) || providerReason(err) != "transport" {
				t.Fatalf("%v（%s）", err, providerReason(err))
			}
			if target.calls() != before {
				t.Errorf("リダイレクト先に、要求が %d 回届きました（キーのヘッダーを含む）", target.calls()-before)
			}
			if origin.calls() != 1 {
				t.Errorf("元の呼び出し %d 回", origin.calls())
			}
		})
	}
}

// 応答の大きさを制限する（Content-Length があるとき・ないとき・エラーの本文）。
func TestAnthropicLimitsResponseSize(t *testing.T) {
	huge := strings.Repeat("a", anthropicMaxResponseBytes+1024)
	cases := map[string]http.HandlerFunc{
		"Content-Length が大きい": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", fmt.Sprint(len(huge)+20))
			_, _ = io.WriteString(w, `{"content":"`+huge+`"}`)
		},
		"Content-Length がない（分割して送る）": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			flusher := w.(http.Flusher)
			_, _ = io.WriteString(w, `{"content":"`)
			flusher.Flush()
			for i := 0; i < 8; i++ {
				_, _ = io.WriteString(w, huge[:anthropicMaxResponseBytes/4])
				flusher.Flush()
			}
		},
		"エラーの本文が大きい": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(500)
			_, _ = io.WriteString(w, huge)
		},
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			fake := newFakeGemini(t, handler)
			_, err := anthropicFor(t, fake).Interpret(context.Background(), testInterpretRequest(t))
			if !errors.Is(err, ErrBadOutput) || providerReason(err) != "too_large" {
				t.Fatalf("%v（%s）", err, providerReason(err))
			}
			if fake.calls() != 1 {
				t.Errorf("呼び出し %d 回", fake.calls())
			}
		})
	}

	t.Run("上限の内側は通す", func(t *testing.T) {
		output := string(aiOutput(t, map[string]any{"action": "clarify"}))
		fake := newFakeGemini(t, func(w http.ResponseWriter, _ *http.Request) {
			body := anthropicReply(output)
			body["padding"] = strings.Repeat("a", anthropicMaxResponseBytes/2)
			replyJSON(w, body)
		})
		if _, err := anthropicFor(t, fake).Interpret(context.Background(), testInterpretRequest(t)); err != nil {
			t.Fatal(err)
		}
	})
}

// 通信を差し替えて、実際に送る先（公式の URL）と、環境変数に左右されないことを確かめる（実際には送らない）。
type recordingTransport struct {
	urls    []string
	headers []http.Header
	body    string
}

func (r *recordingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.urls = append(r.urls, req.URL.String())
	r.headers = append(r.headers, req.Header.Clone())
	return &http.Response{
		StatusCode: 200, Status: "200 OK", Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(r.body)), Request: req,
	}, nil
}

// 環境変数で、接続先・キー・認証・ヘッダーを変えられない（キーを別の場所へ送らない）。
func TestAnthropicIgnoresSDKEnvironment(t *testing.T) {
	attacker := newFakeGemini(t, anthropicOKHandler(t))
	t.Setenv("ANTHROPIC_BASE_URL", attacker.URL)
	t.Setenv("ANTHROPIC_API_KEY", "ENV-KEY-MUST-NOT-BE-USED")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "ENV-TOKEN-MUST-NOT-BE-USED")
	t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "X-Env-Header: leaked")
	t.Setenv("ANTHROPIC_PROFILE", "some-profile")

	output, err := json.Marshal(anthropicReply(string(aiOutput(t, map[string]any{"action": "clarify"}))))
	if err != nil {
		t.Fatal(err)
	}
	transport := &recordingTransport{body: string(output)}
	a, err := newAnthropicInterpreter(anthropicConfig{APIKey: testAnthropicKey, Model: defaultAnthropicModel, Transport: transport})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Interpret(context.Background(), testInterpretRequest(t)); err != nil {
		t.Fatal(err)
	}
	if len(transport.urls) != 1 || transport.urls[0] != "https://api.anthropic.com/v1/messages" {
		t.Fatalf("送った先: %v", transport.urls)
	}
	if attacker.calls() != 0 {
		t.Errorf("環境変数の接続先に、要求が %d 回届きました", attacker.calls())
	}
	header := transport.headers[0]
	all := fmt.Sprint(header)
	for _, leaked := range []string{"ENV-KEY-MUST-NOT-BE-USED", "ENV-TOKEN-MUST-NOT-BE-USED", "leaked"} {
		if strings.Contains(all, leaked) {
			t.Errorf("環境変数の値 %q がヘッダーに出ています", leaked)
		}
	}
	if header.Get("x-api-key") != testAnthropicKey && !strings.Contains(header.Get("Authorization"), testAnthropicKey) {
		t.Errorf("設定のキーがヘッダーにありません")
	}
}

func TestAnthropicRejectsBadSettings(t *testing.T) {
	for name, key := range map[string]string{
		"空": "", "空白": "sk-ant abc", "前後の空白": " sk-ant-abc", "末尾の改行": "sk-ant-abc\n", "全角": "ｓｋ-ant-abc", "日本語": "キーabc",
		"タブ": "sk-ant\tabc", "DEL": "sk-ant\x7fabc", "長すぎる": strings.Repeat("a", maxKeyBytes+1),
	} {
		t.Run("キー "+name, func(t *testing.T) {
			_, err := newAnthropicInterpreter(anthropicConfig{APIKey: key, Model: defaultAnthropicModel})
			if err == nil {
				t.Fatal("通りました")
			}
			if key != "" && strings.Contains(err.Error(), key) {
				t.Errorf("誤りにキーの値が出ています: %v", err)
			}
		})
	}
	for name, model := range map[string]string{
		"空": "", "-latest": "claude-haiku-latest", "スラッシュ": "models/claude-haiku-5-5", "大文字": "Claude-Haiku", "クエリ": "claude?x=1",
		"空白": "claude haiku", "コロン": "claude:haiku", "長すぎる": strings.Repeat("a", 65),
	} {
		t.Run("モデル "+name, func(t *testing.T) {
			if _, err := newAnthropicInterpreter(anthropicConfig{APIKey: testAnthropicKey, Model: model}); err == nil {
				t.Fatal("通りました")
			}
		})
	}
	for _, model := range []string{"claude-haiku-5-5", "claude-sonnet-5-5", "claude-opus-5-5"} {
		if _, err := newAnthropicInterpreter(anthropicConfig{APIKey: testAnthropicKey, Model: model}); err != nil {
			t.Errorf("%s: %v", model, err)
		}
	}
}

// 実際の SDK の経路まで通した、端から端まで: 提供元の失敗でも、回数は 1 回・本文とキーはログと応答に出ない。
func TestChatWithAnthropicProvider(t *testing.T) {
	newHandler := func(t *testing.T, fake *fakeGemini) (http.Handler, *logBuffer, *memoryUsage) {
		usage, logs := newMemoryUsage(), &logBuffer{}
		clock := &fakeClock{now: time.Date(2026, 12, 2, 12, 0, 0, 0, japanTime)}
		service := newChatService(anthropicFor(t, fake), usage, 20, 100)
		service.now = clock.Now
		service.limiter = newChatLimiter(clock.Now)
		service.maxOutputTokens = 512
		return newServerWithChat(newFixtureStore(t), chatFakeAuth{}, testRegistrants, logs.logf, service), logs, usage
	}

	t.Run("成功", func(t *testing.T) {
		fake := newFakeGemini(t, anthropicOKHandler(t))
		handler, logs, usage := newHandler(t, fake)
		recorder := serve(handler, newJSONRequest(textTurn(secretUtterance), "u1"))
		got := decodeChat(t, recorder)
		if got.Reply.Kind != kindMixLookup {
			t.Fatalf("kind = %q", got.Reply.Kind)
		}
		if fake.calls() != 1 || usage.calls != 1 {
			t.Errorf("提供元 %d 回・予約 %d 回", fake.calls(), usage.calls)
		}
		// 出力の上限は、設定の値を送る
		var sent struct {
			MaxTokens int `json:"max_tokens"`
		}
		if err := json.Unmarshal(fake.last().body, &sent); err != nil || sent.MaxTokens != 512 {
			t.Errorf("max_tokens = %d %v", sent.MaxTokens, err)
		}
		for _, text := range []string{logs.text(), recorder.Body.String()} {
			if strings.Contains(text, testAnthropicKey) || strings.Contains(text, "SECRET-UTTERANCE") {
				t.Errorf("キーか発話の本文が出ています: %s", text)
			}
		}
		if !strings.Contains(logs.text(), "model="+defaultAnthropicModel) || !strings.Contains(logs.text(), "tokens=1234/49/7") {
			t.Errorf("ログ: %q", logs.text())
		}
	})

	for name, tc := range map[string]struct {
		status int
		code   string
		reply  http.HandlerFunc
	}{
		"429":     {503, codeLLMLimited, anthropicAPIError(429, "rate_limit_error")},
		"402":     {503, codeLLMLimited, anthropicAPIError(402, "billing_error")},
		"500":     {502, codeLLMUnavailable, anthropicAPIError(500, "api_error")},
		"refusal": {502, codeLLMUnavailable, func(w http.ResponseWriter, _ *http.Request) { replyJSON(w, anthropicReplyWithStop("refusal", "")) }},
		"max_tokens": {200, "", func(w http.ResponseWriter, _ *http.Request) {
			replyJSON(w, anthropicReplyWithStop("max_tokens", `{"action":`+secretReplyBody))
		}},
		"壊れた JSON": {200, "", func(w http.ResponseWriter, _ *http.Request) {
			replyJSON(w, anthropicReply(`{"action":`+secretReplyBody))
		}},
	} {
		t.Run("失敗 "+name, func(t *testing.T) {
			fake := newFakeGemini(t, tc.reply)
			handler, logs, usage := newHandler(t, fake)
			recorder := serve(handler, newJSONRequest(textTurn(secretUtterance), "u1"))
			if recorder.Code != tc.status {
				t.Fatalf("%d %s", recorder.Code, recorder.Body)
			}
			if tc.code != "" && errorCode(t, recorder) != tc.code {
				t.Errorf("code = %s", recorder.Body)
			}
			if tc.status == 200 {
				if got := decodeChat(t, recorder); got.Reply.Kind != kindUnreadable {
					t.Errorf("kind = %q", got.Reply.Kind)
				}
			}
			if fake.calls() != 1 {
				t.Errorf("提供元の呼び出し %d 回（失敗でも 1 回）", fake.calls())
			}
			if got := usage.rows["2026-12-02|user-0001"]; got != 1 {
				t.Errorf("使った回数 %d（失敗でも戻さない）", got)
			}
			for _, text := range []string{logs.text(), recorder.Body.String()} {
				for _, secret := range []string{testAnthropicKey, secretReplyBody, "SECRET-UTTERANCE"} {
					if strings.Contains(text, secret) {
						t.Errorf("%q が出ています: %s", secret, text)
					}
				}
			}
			if !strings.Contains(logs.text(), "reason=") {
				t.Errorf("ログに reason がありません: %q", logs.text())
			}
		})
	}
}
