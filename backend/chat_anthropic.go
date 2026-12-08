package main

// Claude API（キー認証）の提供元。公式の Go SDK（github.com/anthropics/anthropic-sdk-go/v2）の Messages API で、発話 1 件を JSON の操作に翻訳する。
// 検証（chat_validate.go）と実行（chat_ops.go）は外側にあるので、ここは JSON を返すまで。chat_gemini.go と同じ守りを持つ。
//
// 守ること:
//   - 1 発話 = 呼び出し 1 回。再試行しない（SDK の再試行は、既定で 2 回なので、0 にする）。失敗しても、呼び出しは 1 回として数え済み（回数は戻さない）。
//   - キーは SDK が付けるヘッダーだけ（URL・本文に出ない）。エラーとログに、キー・本文・提供元のエラー本文を入れない
//     （SDK のエラーの文字列には、提供元の本文が入るので、文字列は使わず、種類と HTTP の状態だけで分類する）。
//   - HTTP クライアントは、リダイレクトを追わない・応答の大きさを制限する・時間切れを持つ（chat_provider.go）。
//   - 接続先と認証は、環境変数（ANTHROPIC_BASE_URL・ANTHROPIC_API_KEY・ANTHROPIC_AUTH_TOKEN・プロファイルなど）に左右されない
//     （option.WithoutEnvironmentDefaults で、SDK が環境から読むものをすべて切る）。
//   - 出力は構造化出力（output_config.format の json_schema）。schema は、受けられる形に直して送る（anthropicSchema）。
//     実 API で通らなければ、直すのはそこだけ。
//   - 思考は、effort を low にして最小にする。thinking の無効化は送らない（モデルによっては 400 になるため。Haiku 5.5 は通るが、Sonnet 5.5 と
//     Opus 5.5 は通らない）。温度などの設定は送らない（Haiku 5.5 は、既定以外を 400 にする）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const (
	providerAnthropic     = "anthropic"
	defaultAnthropicModel = "claude-haiku-5-5"
	anthropicBaseURL      = "https://api.anthropic.com/"
	// 応答の大きさの上限（構造化出力の JSON と使用量だけ。出力は 1024 トークン前後）
	anthropicMaxResponseBytes = 256 * 1024
)

// anthropicModelProblem は、ANTHROPIC_MODEL の誤り（なければ空）。
func anthropicModelProblem(model string) string { return modelProblem("ANTHROPIC_MODEL", model) }

// anthropicKeyProblem は、ANTHROPIC_API_KEY の誤り（なければ空）。値は含めない。
func anthropicKeyProblem(key string) string { return keyProblem("ANTHROPIC_API_KEY", key) }

type anthropicConfig struct {
	APIKey string
	Model  string
	// BaseURL は、空なら Claude API の公式の URL。偽のサーバーへ向けるテストだけが使う（環境変数からは設定できない）
	BaseURL string
	// Transport は、空なら標準の通信。テストだけが使う
	Transport http.RoundTripper
	// Timeout は、HTTP クライアントの時間切れ。0 なら、1 回の呼び出しの上限（chatCallTimeout）
	Timeout time.Duration
}

type anthropicInterpreter struct {
	client anthropic.Client
	model  string
}

// newAnthropicInterpreter は、Claude API の提供元を作る。通信はしない。誤りの文字列には、キーを入れない（呼び出し側は、型だけを出す）。
func newAnthropicInterpreter(cfg anthropicConfig) (*anthropicInterpreter, error) {
	if problem := anthropicKeyProblem(cfg.APIKey); problem != "" {
		return nil, errors.New(problem)
	}
	if problem := anthropicModelProblem(cfg.Model); problem != "" {
		return nil, errors.New(problem)
	}
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = anthropicBaseURL
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = chatCallTimeout
	}
	client := anthropic.NewClient(
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(cfg.APIKey),
		option.WithBaseURL(baseURL),
		option.WithHTTPClient(newProviderHTTPClient(cfg.Transport, timeout, anthropicMaxResponseBytes)),
		option.WithMaxRetries(0),
	)
	return &anthropicInterpreter{client: client, model: cfg.Model}, nil
}

// anthropicSchema は、要求の schema を、Claude の構造化出力が受ける形にする。
// すべての object に additionalProperties: false を付ける（必須）。配列の maxItems・minItems は外す（0 と 1 の minItems 以外は受けない）。
// 件数の上限は、Go の検証（chat_validate.go）が見るので、守りは変わらない。
func anthropicSchema(raw json.RawMessage) (map[string]any, error) {
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, err
	}
	adaptSchema(schema)
	return schema, nil
}

func adaptSchema(node any) {
	switch n := node.(type) {
	case map[string]any:
		if n["type"] == "object" {
			n["additionalProperties"] = false
		}
		if n["type"] == "array" {
			delete(n, "maxItems")
			delete(n, "minItems")
		}
		for _, child := range n {
			adaptSchema(child)
		}
	case []any:
		for _, child := range n {
			adaptSchema(child)
		}
	}
}

// Interpret は、Messages API を 1 回だけ呼ぶ。
func (a *anthropicInterpreter) Interpret(ctx context.Context, in InterpretRequest) (InterpretResult, error) {
	message, err := interpretUserMessage(in)
	if err != nil {
		return InterpretResult{}, providerFailure(ErrBadOutput, "request")
	}
	schema, err := anthropicSchema(in.Schema)
	if err != nil || in.MaxOutputTokens < 1 {
		return InterpretResult{}, providerFailure(ErrBadOutput, "request")
	}
	response, err := a.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     a.model,
		MaxTokens: int64(in.MaxOutputTokens),
		System:    []anthropic.TextBlockParam{{Text: in.Instructions}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(message))},
		OutputConfig: anthropic.OutputConfigParam{
			Effort: anthropic.OutputConfigEffortLow,
			Format: anthropic.JSONOutputFormatParam{Schema: schema},
		},
	})
	if err != nil {
		return InterpretResult{}, classifyAnthropicError(err)
	}
	return anthropicResult(response, a.model)
}

// classifyAnthropicError は、SDK の誤りを分類する。文字列は見ない（本文が入る）。
// 429（レート・層の上限）と 402（支払い）は ErrLimited。ほかの 4xx・5xx・529 は ErrUnavailable で、状態の数字だけを残す
// （400 は、schema の拒否のほか、残高切れ・自分で決めた支出上限の停止でも返る。区別は Console で見る）。
func classifyAnthropicError(err error) error {
	var apiErr *anthropic.Error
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
		if apiErr.StatusCode == http.StatusTooManyRequests || apiErr.StatusCode == http.StatusPaymentRequired {
			return providerFailure(ErrLimited, fmt.Sprintf("http_%d", apiErr.StatusCode))
		}
		return providerFailure(ErrUnavailable, fmt.Sprintf("http_%d", apiErr.StatusCode))
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return providerFailure(ErrUnavailable, "timeout")
	case errors.Is(err, context.Canceled):
		return providerFailure(ErrUnavailable, "canceled")
	}
	return providerFailure(ErrUnavailable, "transport")
}

// anthropicResult は、応答から JSON と使用量を取り出す。終了理由が正常終了（end_turn）以外・空・壊れた JSON は失敗。思考の部分は読まない。
func anthropicResult(response *anthropic.Message, model string) (InterpretResult, error) {
	if response == nil {
		return InterpretResult{}, providerFailure(ErrBadOutput, "no_response")
	}
	switch response.StopReason {
	case anthropic.StopReasonEndTurn:
	case anthropic.StopReasonMaxTokens:
		return InterpretResult{}, providerFailure(ErrBadOutput, "max_tokens")
	case anthropic.StopReasonRefusal:
		return InterpretResult{}, providerFailure(ErrBlocked, "refusal")
	default:
		return InterpretResult{}, providerFailure(ErrBadOutput, "stop_other")
	}
	var text strings.Builder
	for _, block := range response.Content {
		if part, ok := block.AsAny().(anthropic.TextBlock); ok {
			text.WriteString(part.Text)
		}
	}
	output := []byte(strings.TrimSpace(text.String()))
	if len(output) == 0 {
		return InterpretResult{}, providerFailure(ErrBadOutput, "empty")
	}
	if !json.Valid(output) {
		return InterpretResult{}, providerFailure(ErrBadOutput, "bad_json")
	}
	usage := response.Usage
	thinking := int(usage.OutputTokensDetails.ThinkingTokens)
	return InterpretResult{
		JSON:  output,
		Model: model,
		// 入力は、キャッシュの分も含める。出力は、思考を除いた分（思考は別に出す）
		Usage: TokenUsage{
			Input:    int(usage.InputTokens + usage.CacheCreationInputTokens + usage.CacheReadInputTokens),
			Output:   int(usage.OutputTokens) - thinking,
			Thinking: thinking,
		},
	}, nil
}
