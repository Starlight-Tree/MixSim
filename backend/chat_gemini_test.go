package main

// Gemini API の提供元（chat_gemini.go）を、偽の HTTP サーバー（httptest）で確かめる。実 API は呼ばない。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/genai"
)

// 偽のキー・応答の本文（これらが、エラー・ログ・応答に出ないことを確かめる）
const (
	testGeminiKey   = "AIzaSy-FAKE-KEY_0123456789abcdefghijk"
	secretReplyBody = "SECRET-PROVIDER-BODY-5521"
)

// fakeGemini は、Gemini API の偽のサーバー。要求を覚える。
type fakeGemini struct {
	*httptest.Server
	mu       sync.Mutex
	requests []recordedRequest
	handler  http.HandlerFunc
}

type recordedRequest struct {
	method, path, rawQuery string
	header                 http.Header
	body                   []byte
}

func newFakeGemini(t *testing.T, handler http.HandlerFunc) *fakeGemini {
	t.Helper()
	f := &fakeGemini{handler: handler}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.requests = append(f.requests, recordedRequest{method: r.Method, path: r.URL.Path, rawQuery: r.URL.RawQuery, header: r.Header.Clone(), body: body})
		f.mu.Unlock()
		f.handler(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeGemini) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeGemini) last() recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1]
}

func (f *fakeGemini) interpreter(t *testing.T) *geminiInterpreter {
	t.Helper()
	g, err := newGeminiInterpreter(context.Background(), geminiConfig{APIKey: testGeminiKey, Model: defaultGeminiModel, BaseURL: f.URL})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// replyJSON は、状態 200 の応答。
func replyJSON(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

// geminiReply は、正常な応答（text は、構造化出力の JSON）。
func geminiReply(text string) map[string]any {
	return map[string]any{
		"candidates": []any{map[string]any{
			"content":      map[string]any{"role": "model", "parts": []any{map[string]any{"text": text}}},
			"finishReason": "STOP",
		}},
		"usageMetadata": map[string]any{"promptTokenCount": 1234, "candidatesTokenCount": 56, "thoughtsTokenCount": 7, "totalTokenCount": 1297},
		"modelVersion":  "gemini-3.5-flash-lite",
	}
}

func okHandler(t *testing.T) http.HandlerFunc {
	output := string(aiOutput(t, map[string]any{"action": "lookup_mixes", "mix_keys": []string{"m1"}, "asked": "materials"}))
	return func(w http.ResponseWriter, _ *http.Request) { replyJSON(w, geminiReply(output)) }
}

func testInterpretRequest(t *testing.T) InterpretRequest {
	t.Helper()
	req, err := loadChatFixtureData(t).buildInterpretRequest(newChatState(), "P:C=6:1の材料は？")
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestGeminiRequestShape(t *testing.T) {
	fake := newFakeGemini(t, okHandler(t))
	in := testInterpretRequest(t)
	in.MaxOutputTokens = 777
	result, err := fake.interpreter(t).Interpret(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls() != 1 {
		t.Fatalf("呼び出し %d 回", fake.calls())
	}
	got := fake.last()
	if got.method != http.MethodPost || got.path != "/v1/models/"+defaultGeminiModel+":generateContent" {
		t.Errorf("%s %s（版とモデルは、固定して送る）", got.method, got.path)
	}
	// キーはヘッダーだけ（URL・本文に出ない）
	if got.header.Get("x-goog-api-key") != testGeminiKey {
		t.Errorf("x-goog-api-key = %q", got.header.Get("x-goog-api-key"))
	}
	if strings.Contains(got.path+got.rawQuery, testGeminiKey) || strings.Contains(got.rawQuery, "key=") || strings.Contains(string(got.body), testGeminiKey) {
		t.Error("キーが URL か本文に出ています")
	}
	if got.header.Get("Authorization") != "" {
		t.Errorf("Authorization が付いています")
	}

	var body struct {
		SystemInstruction struct {
			Parts []struct{ Text string }
		}
		Contents []struct {
			Role  string
			Parts []struct{ Text string }
		}
		GenerationConfig map[string]any
	}
	if err := json.Unmarshal(got.body, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.SystemInstruction.Parts) != 1 || body.SystemInstruction.Parts[0].Text != in.Instructions {
		t.Errorf("systemInstruction が指示と違います")
	}
	if len(body.Contents) != 1 || body.Contents[0].Role != "user" || len(body.Contents[0].Parts) != 1 {
		t.Fatalf("contents: %+v", body.Contents)
	}
	// 利用者の側は、カタログ・状態・発話を 1 つの JSON のデータにしたもの（発話は文字列。< > & も、そのまま）
	var user struct {
		Catalog, State json.RawMessage
		Utterance      string
	}
	if err := json.Unmarshal([]byte(body.Contents[0].Parts[0].Text), &user); err != nil {
		t.Fatal(err)
	}
	if user.Utterance != "P:C=6:1の材料は？" || string(user.Catalog) != string(in.Catalog) || string(user.State) != string(in.State) {
		t.Errorf("利用者の側: %+v", user)
	}
	config := body.GenerationConfig
	if config["responseMimeType"] != "application/json" {
		t.Errorf("responseMimeType = %v", config["responseMimeType"])
	}
	if config["maxOutputTokens"] != float64(777) {
		t.Errorf("maxOutputTokens = %v（要求の値を送る）", config["maxOutputTokens"])
	}
	if _, ok := config["temperature"]; ok {
		t.Error("temperature を送っています")
	}
	if thinking, _ := config["thinkingConfig"].(map[string]any); thinking["thinkingLevel"] != "MINIMAL" || thinking["includeThoughts"] != nil {
		t.Errorf("thinkingConfig = %v", config["thinkingConfig"])
	}
	// schema は、要求のものをそのまま（指定名は geminiGenerateConfig の 1 か所）
	var want any
	if err := json.Unmarshal(in.Schema, &want); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(config["responseJsonSchema"]) != fmt.Sprint(want) {
		t.Errorf("responseJsonSchema が schema と違います: %v", config["responseJsonSchema"])
	}
	if _, ok := config["responseSchema"]; ok {
		t.Error("responseSchema と responseJsonSchema の両方を送っています")
	}
	for _, name := range []string{"tools", "cachedContent", "stopSequences"} {
		if _, ok := body.GenerationConfig[name]; ok {
			t.Errorf("%s を送っています", name)
		}
	}

	// 結果: JSON・トークン数・モデル
	var parsed map[string]any
	if err := json.Unmarshal(result.JSON, &parsed); err != nil || parsed["action"] != "lookup_mixes" {
		t.Errorf("JSON: %s %v", result.JSON, err)
	}
	if result.Usage != (TokenUsage{Input: 1234, Output: 56, Thinking: 7}) || result.Model != defaultGeminiModel {
		t.Errorf("使用量 %+v・モデル %q", result.Usage, result.Model)
	}
}

func TestGeminiFailures(t *testing.T) {
	apiError := func(status int, code string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": status, "message": secretReplyBody + " " + testGeminiKey, "status": code}})
		}
	}
	finish := func(reason, text string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			body := geminiReply(text)
			body["candidates"].([]any)[0].(map[string]any)["finishReason"] = reason
			replyJSON(w, body)
		}
	}
	valid := string(aiOutput(t, map[string]any{"action": "clarify"}))
	cases := []struct {
		name    string
		handler http.HandlerFunc
		want    error
		reason  string
	}{
		{"429", apiError(429, "RESOURCE_EXHAUSTED"), ErrLimited, "http_429"},
		{"429 で状態の文字がない", apiError(429, ""), ErrLimited, "http_429"},
		{"状態が RESOURCE_EXHAUSTED", apiError(503, "RESOURCE_EXHAUSTED"), ErrLimited, "http_429"},
		{"500", apiError(500, "INTERNAL"), ErrUnavailable, "http_500"},
		{"503", apiError(503, "UNAVAILABLE"), ErrUnavailable, "http_503"},
		{"schema を拒む 400", apiError(400, "INVALID_ARGUMENT"), ErrUnavailable, "http_400"},
		{"キーが違う 403", apiError(403, "PERMISSION_DENIED"), ErrUnavailable, "http_403"},
		{"モデルがない 404", apiError(404, "NOT_FOUND"), ErrUnavailable, "http_404"},
		{"JSON でない本文の 502", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(502)
			_, _ = io.WriteString(w, secretReplyBody+" "+testGeminiKey)
		}, ErrUnavailable, "http_502"},
		{"200 だが JSON でない", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "<html>"+secretReplyBody+"</html>")
		}, ErrBadOutput, "bad_response"},
		{"MAX_TOKENS", finish("MAX_TOKENS", `{"action":`), ErrBadOutput, "max_tokens"},
		{"SAFETY", finish("SAFETY", ""), ErrBlocked, "safety"},
		{"PROHIBITED_CONTENT", finish("PROHIBITED_CONTENT", ""), ErrBlocked, "safety"},
		{"終了理由が OTHER", finish("OTHER", valid), ErrBadOutput, "finish_other"},
		{"終了理由がない", finish("", valid), ErrBadOutput, "finish_other"},
		{"プロンプトの遮断", func(w http.ResponseWriter, _ *http.Request) {
			replyJSON(w, map[string]any{"promptFeedback": map[string]any{"blockReason": "SAFETY"}})
		}, ErrBlocked, "prompt_blocked"},
		{"候補なし", func(w http.ResponseWriter, _ *http.Request) { replyJSON(w, map[string]any{"candidates": []any{}}) }, ErrBadOutput, "no_candidates"},
		{"空の本文", finish("STOP", "  "), ErrBadOutput, "empty"},
		{"壊れた JSON", finish("STOP", `{"action":`+secretReplyBody), ErrBadOutput, "bad_json"},
		{"思考の部分だけ", func(w http.ResponseWriter, _ *http.Request) {
			body := geminiReply(valid)
			parts := body["candidates"].([]any)[0].(map[string]any)["content"].(map[string]any)["parts"].([]any)
			parts[0].(map[string]any)["thought"] = true
			replyJSON(w, body)
		}, ErrBadOutput, "empty"},
		// 続きの自動の呼び出しは止める（SDK の既定は有効）。続きのある応答は、1 回で終えて、使えない応答にする
		{"続きのトークンつき", func(w http.ResponseWriter, _ *http.Request) {
			body := geminiReply(`{"action":`)
			candidate := body["candidates"].([]any)[0].(map[string]any)
			candidate["finishReason"] = "CONTINUATION"
			candidate["continuationToken"] = "dG9rZW4="
			replyJSON(w, body)
		}, ErrBadOutput, "finish_other"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeGemini(t, tc.handler)
			_, err := fake.interpreter(t).Interpret(context.Background(), testInterpretRequest(t))
			if !errors.Is(err, tc.want) || providerReason(err) != tc.reason {
				t.Fatalf("誤り %v（reason=%s）、期待 %v（%s）", err, providerReason(err), tc.want, tc.reason)
			}
			// 失敗でも、呼び出しは 1 回（再試行しない・続きを自動で呼ばない）
			if fake.calls() != 1 {
				t.Errorf("呼び出し %d 回", fake.calls())
			}
			// エラーに、本文・キーが入らない
			text := fmt.Sprintf("%v|%+v|%#v|%s", err, err, err, providerReason(err))
			for _, secret := range []string{secretReplyBody, testGeminiKey, "<html>"} {
				if strings.Contains(text, secret) {
					t.Errorf("誤りに %q が出ています: %s", secret, text)
				}
			}
		})
	}
}

// 1 発話 = 呼び出し 1 回。続きのトークンがあっても、自動で 2 回目を呼ばない。
func TestGeminiNeverContinues(t *testing.T) {
	fake := newFakeGemini(t, func(w http.ResponseWriter, _ *http.Request) {
		body := geminiReply(`{"action":`)
		candidate := body["candidates"].([]any)[0].(map[string]any)
		candidate["finishReason"] = "CONTINUATION"
		candidate["continuationToken"] = "dG9rZW4="
		replyJSON(w, body)
	})
	for i := 0; i < 3; i++ {
		_, _ = fake.interpreter(t).Interpret(context.Background(), testInterpretRequest(t))
	}
	if fake.calls() != 3 {
		t.Errorf("3 回の発話で %d 回呼びました", fake.calls())
	}
}

func TestGeminiTimeouts(t *testing.T) {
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
		_, err := fake.interpreter(t).Interpret(ctx, testInterpretRequest(t))
		if !errors.Is(err, ErrUnavailable) || providerReason(err) != "timeout" {
			t.Fatalf("%v（%s）", err, providerReason(err))
		}
		if fake.calls() != 1 {
			t.Errorf("呼び出し %d 回", fake.calls())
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
		g, err := newGeminiInterpreter(context.Background(), geminiConfig{APIKey: testGeminiKey, Model: defaultGeminiModel, BaseURL: fake.URL, Timeout: 150 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		_, err = g.Interpret(context.Background(), testInterpretRequest(t))
		if !errors.Is(err, ErrUnavailable) || providerReason(err) != "timeout" {
			t.Fatalf("%v（%s）", err, providerReason(err))
		}
	})

	t.Run("呼び出し側がやめた", func(t *testing.T) {
		fake := newFakeGemini(t, okHandler(t))
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := fake.interpreter(t).Interpret(ctx, testInterpretRequest(t))
		if !errors.Is(err, ErrUnavailable) || providerReason(err) != "canceled" {
			t.Fatalf("%v（%s）", err, providerReason(err))
		}
	})

	t.Run("接続できない", func(t *testing.T) {
		fake := newFakeGemini(t, okHandler(t))
		g := fake.interpreter(t)
		fake.Close()
		_, err := g.Interpret(context.Background(), testInterpretRequest(t))
		if !errors.Is(err, ErrUnavailable) || strings.Contains(err.Error(), testGeminiKey) {
			t.Fatalf("%v", err)
		}
	})
}

// リダイレクトを追わない（キーのヘッダーを、別の場所へ送らない）。
func TestGeminiDoesNotFollowRedirects(t *testing.T) {
	target := newFakeGemini(t, okHandler(t))
	for _, status := range []int{301, 302, 307, 308} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			before := target.calls()
			origin := newFakeGemini(t, func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, target.URL+r.URL.Path, status)
			})
			_, err := origin.interpreter(t).Interpret(context.Background(), testInterpretRequest(t))
			if !errors.Is(err, ErrUnavailable) || providerReason(err) != fmt.Sprintf("http_%d", status) {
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
func TestGeminiLimitsResponseSize(t *testing.T) {
	huge := strings.Repeat("a", geminiMaxResponseBytes+1024)
	cases := map[string]http.HandlerFunc{
		"Content-Length が大きい": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", fmt.Sprint(len(huge)+20))
			_, _ = io.WriteString(w, `{"candidates":"`+huge+`"}`)
		},
		"Content-Length がない（分割して送る）": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			flusher := w.(http.Flusher)
			_, _ = io.WriteString(w, `{"candidates":"`)
			flusher.Flush()
			for i := 0; i < 8; i++ {
				_, _ = io.WriteString(w, huge[:geminiMaxResponseBytes/4])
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
			_, err := fake.interpreter(t).Interpret(context.Background(), testInterpretRequest(t))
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
			body := geminiReply(output)
			body["padding"] = strings.Repeat("a", geminiMaxResponseBytes/2)
			replyJSON(w, body)
		})
		if _, err := fake.interpreter(t).Interpret(context.Background(), testInterpretRequest(t)); err != nil {
			t.Fatal(err)
		}
	})
}

// 環境変数で、接続先・版・背景を変えられない（キーを別の場所へ送らない）。
func TestGeminiIgnoresSDKEnvironment(t *testing.T) {
	t.Setenv("GOOGLE_GEMINI_BASE_URL", "http://attacker.invalid/")
	t.Setenv("GOOGLE_VERTEX_BASE_URL", "http://attacker.invalid/")
	t.Setenv("GOOGLE_GENAI_API_VERSION", "v1beta")
	t.Setenv("GOOGLE_GENAI_USE_VERTEXAI", "true")
	t.Setenv("GOOGLE_API_KEY", "ENV-KEY-MUST-NOT-BE-USED")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "some-project")
	g, err := newGeminiInterpreter(context.Background(), geminiConfig{APIKey: testGeminiKey, Model: defaultGeminiModel})
	if err != nil {
		t.Fatal(err)
	}
	config := g.client.ClientConfig()
	if config.HTTPOptions.BaseURL != geminiBaseURL || config.HTTPOptions.APIVersion != geminiAPIVersion || config.APIKey != testGeminiKey ||
		config.Backend != genai.BackendGeminiAPI {
		t.Errorf("接続先 %q・版 %q・背景 %v", config.HTTPOptions.BaseURL, config.HTTPOptions.APIVersion, config.Backend)
	}
}

func TestGeminiRejectsBadSettings(t *testing.T) {
	for name, key := range map[string]string{
		"空": "", "空白": "AIza abc", "前後の空白": " AIzaabc", "末尾の改行": "AIzaabc\n", "全角": "ＡＩｚａabc", "日本語": "キーabc",
		"タブ": "AIza\tabc", "DEL": "AIza\x7fabc", "長すぎる": strings.Repeat("a", geminiMaxKeyBytes+1),
	} {
		t.Run("キー "+name, func(t *testing.T) {
			_, err := newGeminiInterpreter(context.Background(), geminiConfig{APIKey: key, Model: defaultGeminiModel})
			if err == nil {
				t.Fatal("通りました")
			}
			if key != "" && strings.Contains(err.Error(), key) {
				t.Errorf("誤りにキーの値が出ています: %v", err)
			}
		})
	}
	for name, model := range map[string]string{
		"空": "", "-latest": "gemini-flash-latest", "スラッシュ": "models/gemini-3.5-flash-lite", "大文字": "Gemini-3", "クエリ": "gemini?x=1",
		"空白": "gemini 3", "コロン": "gemini:generateContent", "長すぎる": strings.Repeat("a", 65),
	} {
		t.Run("モデル "+name, func(t *testing.T) {
			if _, err := newGeminiInterpreter(context.Background(), geminiConfig{APIKey: testGeminiKey, Model: model}); err == nil {
				t.Fatal("通りました")
			}
		})
	}
	for _, model := range []string{"gemini-3.5-flash-lite", "gemini-3.8-flash", "gemini-4-hydrogen", "gemini-2.5-flash_001"} {
		if _, err := newGeminiInterpreter(context.Background(), geminiConfig{APIKey: testGeminiKey, Model: model}); err != nil {
			t.Errorf("%s: %v", model, err)
		}
	}
}

// 実際の SDK の経路まで通した、端から端まで: 提供元の失敗でも、回数は 1 回・本文とキーはログと応答に出ない。
func TestChatWithGeminiProvider(t *testing.T) {
	newHandler := func(t *testing.T, fake *fakeGemini) (http.Handler, *logBuffer, *memoryUsage) {
		usage, logs := newMemoryUsage(), &logBuffer{}
		// 日付つきの回数の行（"2026-12-02|user-0001"）を実行日に左右されないよう、時計を固定する（buildChatEnv と同じ）
		clock := &fakeClock{now: time.Date(2026, 12, 2, 12, 0, 0, 0, japanTime)}
		service := newChatService(fake.interpreter(t), usage, 20, 100)
		service.now = clock.Now
		service.limiter = newChatLimiter(clock.Now)
		service.maxOutputTokens = 512
		return newServerWithChat(newFixtureStore(t), chatFakeAuth{}, testRegistrants, logs.logf, service), logs, usage
	}

	t.Run("成功", func(t *testing.T) {
		fake := newFakeGemini(t, okHandler(t))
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
		var sent struct{ GenerationConfig struct{ MaxOutputTokens int } }
		if err := json.Unmarshal(fake.last().body, &sent); err != nil || sent.GenerationConfig.MaxOutputTokens != 512 {
			t.Errorf("maxOutputTokens = %d %v", sent.GenerationConfig.MaxOutputTokens, err)
		}
		for _, text := range []string{logs.text(), recorder.Body.String()} {
			if strings.Contains(text, testGeminiKey) || strings.Contains(text, "SECRET-UTTERANCE") {
				t.Errorf("キーか発話の本文が出ています: %s", text)
			}
		}
		if !strings.Contains(logs.text(), "model="+defaultGeminiModel) || !strings.Contains(logs.text(), "tokens=1234/56/7") {
			t.Errorf("ログ: %q", logs.text())
		}
	})

	for name, tc := range map[string]struct {
		status int
		code   string
		reply  http.HandlerFunc
	}{
		"429":    {503, codeLLMLimited, func(w http.ResponseWriter, _ *http.Request) { writeSecretError(w, 429) }},
		"500":    {502, codeLLMUnavailable, func(w http.ResponseWriter, _ *http.Request) { writeSecretError(w, 500) }},
		"SAFETY": {502, codeLLMUnavailable, func(w http.ResponseWriter, _ *http.Request) { replyWithFinish(w, "SAFETY", "") }},
		"MAX_TOKENS": {200, "", func(w http.ResponseWriter, _ *http.Request) {
			replyWithFinish(w, "MAX_TOKENS", `{"action":`+secretReplyBody)
		}},
		"壊れた JSON": {200, "", func(w http.ResponseWriter, _ *http.Request) { replyWithFinish(w, "STOP", `{"action":`+secretReplyBody) }},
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
				for _, secret := range []string{testGeminiKey, secretReplyBody, "SECRET-UTTERANCE"} {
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

func writeSecretError(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": status, "message": secretReplyBody + " " + testGeminiKey, "status": "X"}})
}

func replyWithFinish(w http.ResponseWriter, reason, text string) {
	body := geminiReply(text)
	body["candidates"].([]any)[0].(map[string]any)["finishReason"] = reason
	replyJSON(w, body)
}
