package main

// チャットの設定（環境変数）。値は、どれも空なら既定。
//
//	CHAT_PROVIDER           AI の提供元。anthropic（Claude API）か gemini_api（Gemini API）。空は、自由入力だけ 503（起動は止めない。ボタンの操作は使える）
//	ANTHROPIC_API_KEY       Claude API のキー（CHAT_PROVIDER=anthropic のとき）。空・形が不正（空白・改行・全角を含む）なら、理由を出して自由入力だけ 503
//	ANTHROPIC_MODEL         モデル。既定 claude-haiku-5-5。-latest の別名は使えない
//	GEMINI_API_KEY          Gemini API のキー（CHAT_PROVIDER=gemini_api のとき）。空・形が不正（空白・改行・全角を含む）なら、理由を出して自由入力だけ 503
//	GEMINI_MODEL            モデル。既定 gemini-3.5-flash-lite。-latest の別名は使えない
//	CHAT_DAILY_LIMIT_USER   1 人の 1 日（日本時間）の自由入力の上限。既定 50。0 は、全員が断られる
//	CHAT_DAILY_LIMIT_ANON   未ログインの人たち全員で分ける 1 日の枠。既定 100（全体の上限とは別に数える）
//	CHAT_DAILY_LIMIT_ALL    全体の 1 日の上限。既定 300
//	CHAT_MAX_OUTPUT_TOKENS  1 回の出力の上限（思考を含む）。既定 1024（64〜8192）
//
// 回数の上限・出力の上限の値が正しくないときは、起動を止める。提供元の設定（キー・モデル・提供元の名前）が正しくないときは、
// 理由（キーの値は出さない）をログに出して、自由入力だけを使えない状態にする。

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

const (
	highestDailyLimit  = 100000
	lowestOutputLimit  = 64
	highestOutputLimit = 8192
)

var (
	errChatLimit  = fmt.Errorf("CHAT_DAILY_LIMIT_USER・CHAT_DAILY_LIMIT_ANON・CHAT_DAILY_LIMIT_ALL は 0〜%d の整数にしてください", highestDailyLimit)
	errChatOutput = fmt.Errorf("CHAT_MAX_OUTPUT_TOKENS は %d〜%d の整数にしてください", lowestOutputLimit, highestOutputLimit)
)

func intSetting(get func(string) string, name string, def, low, high int, bad error) (int, error) {
	v := strings.TrimSpace(get(name))
	if v == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || int(n) < low || int(n) > high {
		return 0, bad
	}
	return int(n), nil
}

func dailyLimit(get func(string) string, name string, def int) (int, error) {
	return intSetting(get, name, def, 0, highestDailyLimit, errChatLimit)
}

// newChatFromEnv は、チャットの設定を読む。提供元を作れないとき（未設定・キーや名前が正しくない）は、自由入力だけが使えない
// （ボタンの操作は使える）。回数・出力の上限の値が正しくないときだけ、誤りを返す（起動を止める）。
func newChatFromEnv(get func(string) string, usage chatUsageStore, logf func(string, ...any)) (*chatService, error) {
	userLimit, err := dailyLimit(get, "CHAT_DAILY_LIMIT_USER", defaultDailyLimitUser)
	if err != nil {
		return nil, err
	}
	anonLimit, err := dailyLimit(get, "CHAT_DAILY_LIMIT_ANON", defaultDailyLimitAnon)
	if err != nil {
		return nil, err
	}
	allLimit, err := dailyLimit(get, "CHAT_DAILY_LIMIT_ALL", defaultDailyLimitAll)
	if err != nil {
		return nil, err
	}
	maxOutput, err := intSetting(get, "CHAT_MAX_OUTPUT_TOKENS", chatMaxOutputTokens, lowestOutputLimit, highestOutputLimit, errChatOutput)
	if err != nil {
		return nil, err
	}
	service := newChatService(newInterpreterFromEnv(get, logf), usage, userLimit, allLimit)
	service.anonLimit = anonLimit
	service.maxOutputTokens = maxOutput
	return service, nil
}

// newInterpreterFromEnv は、提供元を作る。作れないときは nil（理由を、キーの値を出さずにログへ）。
func newInterpreterFromEnv(get func(string) string, logf func(string, ...any)) Interpreter {
	switch provider := strings.TrimSpace(get("CHAT_PROVIDER")); provider {
	case "":
		logf("チャットの提供元が未設定です（自由入力は 503）")
		return nil
	case providerAnthropic:
		return anthropicSetup.fromEnv(get, logf)
	case providerGeminiAPI:
		return geminiSetup.fromEnv(get, logf)
	default:
		logf("CHAT_PROVIDER が正しくありません（使えるのは %s・%s だけ）。チャットの自由入力は 503 です", providerAnthropic, providerGeminiAPI)
		return nil
	}
}

// providerSetup は、提供元ごとの設定（環境変数の名前・既定のモデル・作る関数）。
type providerSetup struct {
	provider     string // CHAT_PROVIDER の値
	label        string // ログに出す名前
	keyName      string
	modelName    string
	defaultModel string
	build        func(key, model string) (Interpreter, error)
}

var anthropicSetup = providerSetup{
	provider: providerAnthropic, label: "Claude API",
	keyName: "ANTHROPIC_API_KEY", modelName: "ANTHROPIC_MODEL", defaultModel: defaultAnthropicModel,
	build: func(key, model string) (Interpreter, error) {
		return newAnthropicInterpreter(anthropicConfig{APIKey: key, Model: model})
	},
}

var geminiSetup = providerSetup{
	provider: providerGeminiAPI, label: "Gemini API",
	keyName: "GEMINI_API_KEY", modelName: "GEMINI_MODEL", defaultModel: defaultGeminiModel,
	build: func(key, model string) (Interpreter, error) {
		return newGeminiInterpreter(context.Background(), geminiConfig{APIKey: key, Model: model})
	},
}

func (p providerSetup) fromEnv(get func(string) string, logf func(string, ...any)) Interpreter {
	model := strings.TrimSpace(get(p.modelName))
	if model == "" {
		model = p.defaultModel
	}
	// キーは、前後の空白も含めて見る（空白・改行が混ざったキーは、貼り付けの誤りなので、直させる）
	key := get(p.keyName)
	if problem := keyProblem(p.keyName, key); problem != "" {
		logf("%s。チャットの自由入力は 503 です", problem)
		return nil
	}
	if problem := modelProblem(p.modelName, model); problem != "" {
		logf("%s。チャットの自由入力は 503 です", problem)
		return nil
	}
	interpreter, err := p.build(key, model)
	if err != nil {
		logf("%s の設定を使えません: %v。チャットの自由入力は 503 です", p.label, err)
		return nil
	}
	logf("チャットの提供元: %s（モデル %s）", p.provider, model)
	return interpreter
}
