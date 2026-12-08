package main

// Gemini API（キー認証）の提供元。公式の Go SDK（google.golang.org/genai）の generateContent で、発話 1 件を JSON の操作に翻訳する。
// 検証（chat_validate.go）と実行（chat_ops.go）は外側にあるので、ここは JSON を返すまで。
//
// 守ること:
//   - 1 発話 = 呼び出し 1 回。再試行しない（SDK の再試行は、指定がなければ 1 回だけ）。SDK の自動の続き（AutomaticContinuation。既定は有効）は、
//     同じ要求を続けて送るので、止める。失敗しても、呼び出しは 1 回として数え済み（回数は戻さない）。
//   - キーは x-goog-api-key のヘッダーだけ（URL・本文に出ない）。エラーとログに、キー・本文・提供元のエラー本文を入れない
//     （SDK のエラーの文字列には、提供元の本文や設定の写しが入るので、文字列は使わず、種類と HTTP の状態だけで分類する）。
//   - HTTP クライアントは、リダイレクトを追わない・応答の大きさを制限する・時間切れを持つ。
//   - 接続先・版・背景は、環境変数（GOOGLE_GEMINI_BASE_URL・GOOGLE_GENAI_API_VERSION・GOOGLE_GENAI_USE_VERTEXAI）に左右されないよう、明示する。
//   - 構造化出力の schema の指定名（ResponseJsonSchema）は、geminiGenerateConfig の 1 か所だけ。実 API で通らなければ、ここを直す。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"google.golang.org/genai"
)

const (
	providerGeminiAPI  = "gemini_api"
	defaultGeminiModel = "gemini-3.5-flash-lite"
	geminiBaseURL      = "https://generativelanguage.googleapis.com/"
	geminiAPIVersion   = "v1"
	// 応答の大きさの上限（構造化出力の JSON と使用量だけ。出力は 1024 トークン前後）
	geminiMaxResponseBytes = 256 * 1024
)

// geminiModelProblem は、GEMINI_MODEL の誤り（なければ空）。
func geminiModelProblem(model string) string { return modelProblem("GEMINI_MODEL", model) }

// geminiKeyProblem は、GEMINI_API_KEY の誤り（なければ空）。値は含めない。
func geminiKeyProblem(key string) string { return keyProblem("GEMINI_API_KEY", key) }

type geminiConfig struct {
	APIKey string
	Model  string
	// BaseURL は、空なら Gemini API の公式の URL。偽のサーバーへ向けるテストだけが使う（環境変数からは設定できない）
	BaseURL string
	// Transport は、空なら標準の通信。テストだけが使う
	Transport http.RoundTripper
	// Timeout は、HTTP クライアントの時間切れ。0 なら、1 回の呼び出しの上限（chatCallTimeout）
	Timeout time.Duration
}

type geminiInterpreter struct {
	client *genai.Client
	model  string
}

// newGeminiInterpreter は、Gemini API の提供元を作る。通信はしない。誤りの文字列には、キーを入れない（呼び出し側は、型だけを出す）。
func newGeminiInterpreter(ctx context.Context, cfg geminiConfig) (*geminiInterpreter, error) {
	if problem := geminiKeyProblem(cfg.APIKey); problem != "" {
		return nil, errors.New(problem)
	}
	if problem := geminiModelProblem(cfg.Model); problem != "" {
		return nil, errors.New(problem)
	}
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = geminiBaseURL
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = chatCallTimeout
	}
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:     cfg.APIKey,
		Backend:    genai.BackendGeminiAPI,
		HTTPClient: newProviderHTTPClient(cfg.Transport, timeout, geminiMaxResponseBytes),
		HTTPOptions: genai.HTTPOptions{
			BaseURL:    baseURL,
			APIVersion: geminiAPIVersion,
		},
	})
	if err != nil {
		// SDK の誤りの文字列は、設定の写し（キーを含みうる）を持つので、使わない
		return nil, fmt.Errorf("Gemini API のクライアントを作れません (%T)", err)
	}
	return &geminiInterpreter{client: client, model: cfg.Model}, nil
}

// geminiGenerateConfig は、生成の設定。構造化出力の指定名は、ここだけ（ResponseJsonSchema に JSON Schema をそのまま渡す。
// 実 API で通らなければ、ResponseSchema（OpenAPI の部分集合。type は大文字）へ替える）。
// temperature は送らない。思考は最小。続きの自動の呼び出しは止める（1 発話 = 呼び出し 1 回）。
func geminiGenerateConfig(in InterpretRequest) (*genai.GenerateContentConfig, error) {
	var schema any
	if err := json.Unmarshal(in.Schema, &schema); err != nil {
		return nil, err
	}
	automaticContinuation := false
	return &genai.GenerateContentConfig{
		SystemInstruction:     &genai.Content{Parts: []*genai.Part{{Text: in.Instructions}}},
		ResponseMIMEType:      "application/json",
		ResponseJsonSchema:    schema,
		MaxOutputTokens:       int32(in.MaxOutputTokens),
		ThinkingConfig:        &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevelMinimal},
		AutomaticContinuation: &automaticContinuation,
	}, nil
}

// Interpret は、generateContent を 1 回だけ呼ぶ。
func (g *geminiInterpreter) Interpret(ctx context.Context, in InterpretRequest) (InterpretResult, error) {
	message, err := interpretUserMessage(in)
	if err != nil {
		return InterpretResult{}, providerFailure(ErrBadOutput, "request")
	}
	config, err := geminiGenerateConfig(in)
	if err != nil || in.MaxOutputTokens < 1 {
		return InterpretResult{}, providerFailure(ErrBadOutput, "request")
	}
	response, err := g.client.Models.GenerateContent(ctx, g.model,
		[]*genai.Content{{Role: genai.RoleUser, Parts: []*genai.Part{{Text: message}}}}, config)
	if err != nil {
		return InterpretResult{}, classifyGeminiError(err)
	}
	return geminiResult(response, g.model)
}

// classifyGeminiError は、SDK の誤りを分類する。文字列は見ない（本文・設定の写しが入る）。
func classifyGeminiError(err error) error {
	var apiErr genai.APIError
	var netErr net.Error
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.Is(err, errResponseTooLarge):
		return providerFailure(ErrBadOutput, "too_large")
	case errors.As(err, &syntaxErr) || errors.As(err, &typeErr):
		// 200 なのに、応答が JSON ではない
		return providerFailure(ErrBadOutput, "bad_response")
	case errors.As(err, &apiErr):
		if apiErr.Code == http.StatusTooManyRequests || apiErr.Status == "RESOURCE_EXHAUSTED" {
			return providerFailure(ErrLimited, "http_429")
		}
		// 状態の数字だけを残す（400 の schema の拒否・401/403 のキー・404 のモデル・5xx・3xx のリダイレクト）
		return providerFailure(ErrUnavailable, fmt.Sprintf("http_%d", apiErr.Code))
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return providerFailure(ErrUnavailable, "timeout")
	case errors.Is(err, context.Canceled):
		return providerFailure(ErrUnavailable, "canceled")
	}
	return providerFailure(ErrUnavailable, "transport")
}

// geminiResult は、応答から JSON と使用量を取り出す。終了理由が正常終了（STOP）以外・候補なし・空・壊れた JSON は失敗。思考の部分は読まない。
func geminiResult(response *genai.GenerateContentResponse, model string) (InterpretResult, error) {
	if response == nil {
		return InterpretResult{}, providerFailure(ErrBadOutput, "no_response")
	}
	if feedback := response.PromptFeedback; feedback != nil && feedback.BlockReason != "" && feedback.BlockReason != genai.BlockedReasonUnspecified {
		return InterpretResult{}, providerFailure(ErrBlocked, "prompt_blocked")
	}
	if len(response.Candidates) == 0 || response.Candidates[0] == nil {
		return InterpretResult{}, providerFailure(ErrBadOutput, "no_candidates")
	}
	candidate := response.Candidates[0]
	switch candidate.FinishReason {
	case genai.FinishReasonStop:
	case genai.FinishReasonMaxTokens:
		return InterpretResult{}, providerFailure(ErrBadOutput, "max_tokens")
	case genai.FinishReasonSafety, genai.FinishReasonBlocklist, genai.FinishReasonProhibitedContent, genai.FinishReasonSPII,
		genai.FinishReasonRecitation, genai.FinishReasonImageSafety, genai.FinishReasonImageProhibitedContent:
		return InterpretResult{}, providerFailure(ErrBlocked, "safety")
	default:
		return InterpretResult{}, providerFailure(ErrBadOutput, "finish_other")
	}
	var text strings.Builder
	if candidate.Content != nil {
		for _, part := range candidate.Content.Parts {
			if part != nil && !part.Thought {
				text.WriteString(part.Text)
			}
		}
	}
	output := []byte(strings.TrimSpace(text.String()))
	if len(output) == 0 {
		return InterpretResult{}, providerFailure(ErrBadOutput, "empty")
	}
	if !json.Valid(output) {
		return InterpretResult{}, providerFailure(ErrBadOutput, "bad_json")
	}
	result := InterpretResult{JSON: output, Model: model}
	if usage := response.UsageMetadata; usage != nil {
		result.Usage = TokenUsage{Input: int(usage.PromptTokenCount), Output: int(usage.CandidatesTokenCount), Thinking: int(usage.ThoughtsTokenCount)}
	}
	return result, nil
}
