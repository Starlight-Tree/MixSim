package main

// AI の提供元（Gemini API・Claude API）に共通の部品。誤りの分類（providerError）、応答の大きさの制限（limitedTransport）、
// 利用者の側の 1 件の作り方（interpretUserMessage）、キーとモデルの名前の検査（keyProblem・modelProblem）。
// 提供元ごとの通信は chat_gemini.go・chat_anthropic.go にある。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const maxKeyBytes = 256

var modelPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// keyProblem は、環境変数 name のキーの誤り（なければ空）。値は含めない。空白・改行・全角など、ヘッダーに載せられない文字を拒む。
func keyProblem(name, key string) string {
	if key == "" {
		return name + " が空です"
	}
	if len(key) > maxKeyBytes {
		return name + " が長すぎます"
	}
	for i := 0; i < len(key); i++ {
		if c := key[i]; c <= 0x20 || c >= 0x7f {
			return name + " に、空白・改行・全角などの使えない文字が含まれています"
		}
	}
	return ""
}

// modelProblem は、環境変数 name のモデルの誤り（なければ空）。URL・本文の一部になるので、形を絞る。-latest の別名は使わない（版が黙って変わる）。
func modelProblem(name, model string) string {
	switch {
	case !modelPattern.MatchString(model):
		return name + " の形が正しくありません（英小文字・数字・. _ - だけ。64 文字まで）"
	case strings.HasSuffix(model, "-latest"):
		return name + " に -latest の別名は使えません（版を固定してください）"
	}
	return ""
}

var errResponseTooLarge = errors.New("提供元の応答が大きすぎます")

// providerError は、分類（ErrLimited など）に、ログ用の固定語（reason）を添える。reason に、本文・キー・提供元のエラー本文は入れない。
type providerError struct {
	kind   error
	reason string
}

func (e *providerError) Error() string { return e.kind.Error() }
func (e *providerError) Unwrap() error { return e.kind }

func providerFailure(kind error, reason string) error {
	return &providerError{kind: kind, reason: reason}
}

// providerReason は、ログ用の固定語（分類できなかったときは other）。
func providerReason(err error) string {
	var pe *providerError
	if errors.As(err, &pe) {
		return pe.reason
	}
	return "other"
}

// classifyProviderError は、呼び出しの誤りを分類する。文字列は見ない（提供元の本文が入る）。
// apiFailure は、SDK が返す HTTP の誤りの分類（HTTP の誤りでなければ nil）。
func classifyProviderError(err error, apiFailure func(error) error) error {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.Is(err, errResponseTooLarge):
		return providerFailure(ErrBadOutput, "too_large")
	case errors.As(err, &syntaxErr) || errors.As(err, &typeErr):
		// 200 なのに、応答が JSON ではない
		return providerFailure(ErrBadOutput, "bad_response")
	}
	if failure := apiFailure(err); failure != nil {
		return failure
	}
	var netErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return providerFailure(ErrUnavailable, "timeout")
	case errors.Is(err, context.Canceled):
		return providerFailure(ErrUnavailable, "canceled")
	}
	return providerFailure(ErrUnavailable, "transport")
}

// providerOutput は、応答の文字を JSON として返す。空・壊れた JSON は失敗。
func providerOutput(text string) ([]byte, error) {
	output := []byte(strings.TrimSpace(text))
	if len(output) == 0 {
		return nil, providerFailure(ErrBadOutput, "empty")
	}
	if !json.Valid(output) {
		return nil, providerFailure(ErrBadOutput, "bad_json")
	}
	return output, nil
}

// newProviderHTTPClient は、リダイレクトを追わず（キーのヘッダーを別の場所へ送らない）、応答の大きさを制限し、時間切れを持つ。
func newProviderHTTPClient(base http.RoundTripper, timeout time.Duration, maxResponseBytes int64) *http.Client {
	if base == nil {
		base = http.DefaultTransport
	}
	return &http.Client{
		Transport:     &limitedTransport{base: base, max: maxResponseBytes},
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// limitedTransport は、応答の本文を max バイトまでにする（超えたら errResponseTooLarge）。
type limitedTransport struct {
	base http.RoundTripper
	max  int64
}

func (t *limitedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if resp.ContentLength > t.max {
		_ = resp.Body.Close()
		return nil, errResponseTooLarge
	}
	resp.Body = &limitedBody{rc: resp.Body, left: t.max}
	return resp, nil
}

type limitedBody struct {
	rc   io.ReadCloser
	left int64
	err  error
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	if len(p) == 0 {
		return 0, nil
	}
	// 1 バイト余分に読んで、上限を超えたことを知る（http.MaxBytesReader と同じ）
	if int64(len(p))-1 > b.left {
		p = p[:b.left+1]
	}
	n, err := b.rc.Read(p)
	if int64(n) <= b.left {
		b.left -= int64(n)
		b.err = err
		return n, err
	}
	n = int(b.left)
	b.left = 0
	b.err = errResponseTooLarge
	return n, b.err
}

func (b *limitedBody) Close() error { return b.rc.Close() }

// interpretUserMessage は、利用者の側の 1 件（どの提供元にも同じ）。カタログ・状態・発話を、1 つの JSON のデータとして渡す（発話は、文字列として引用符で囲まれ、指示の文に混ざらない）。
func interpretUserMessage(in InterpretRequest) (string, error) {
	orNull := func(raw json.RawMessage) json.RawMessage {
		if len(bytes.TrimSpace(raw)) == 0 {
			return json.RawMessage("null")
		}
		return raw
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false) // 発話の < > & を、そのまま渡す（quote の照合は、発話の文字のまま行う）
	err := encoder.Encode(struct {
		Catalog   json.RawMessage `json:"catalog"`
		State     json.RawMessage `json:"state"`
		Utterance string          `json:"utterance"`
	}{orNull(in.Catalog), orNull(in.State), in.Utterance})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out.String()), nil
}
