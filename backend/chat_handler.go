package main

// POST /api/chat/turn。1 回の発話（または、ボタンの操作）に、1 回答を返す（docs/api.md「チャット」）。
//
// 処理の順（text のとき）: 認証 → 大きさと形の検査 → 頻度・同時数（メモリー）→ データ（cachedStore）→ 回数の予約（DB）→ 提供元 → 出力の検証 → 実行。
// 認証と上限は、画面の Worker ではなく、ここ（Go）に置く（API の URL は直接呼べる）。
// ボタンの操作（op）は、AI も回数も使わない。ログインを求めるかは chatButtonsNeedLogin（本人の決定待ち）。
// 認証は、本文を読む前に行う: Authorization がある要求は、本文を読む前に検証する（無効なら、text でも op でも 401。本文は読まない）。
// Authorization がない要求（未ログイン）も、text・op とも通す。text は、未ログインの人たち全員で 1 つの枠（chatSubjectAnon）と全体の枠で数える。
// 短時間の連打は、ログイン中は sub、未ログインは接続元（画面のサーバーが付ける X-Mixsim-Client）ごとに見る。無効な Authorization は、これまでどおり 401。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"mixsim/api/internal/auth"
)

// chatButtonsNeedLogin は、ボタンの操作にもログインを求めるか。おすすめは false（AI を呼ぶ自由入力だけ。ボタンは AI も DB の書き込みも使わない）。
// true にするときは、画面のサーバー（frontend/app/api/chat/turn/route.ts）も直す（今は、ボタンの操作に Authorization を付けない）。
const chatButtonsNeedLogin = false

// 時間（提供元の呼び出し < Go 全体 < Route Handler 25 秒 < WriteTimeout 30 秒）
const (
	chatCallTimeout  = 15 * time.Second
	chatTotalTimeout = 22 * time.Second
)

// 誤りの code。応答は {"detail":"固定の文","code":"…"}。
const (
	codeInvalidRequest   = "invalid_request"
	codeLoginRequired    = "login_required"
	codeLoginUnavailable = "login_unavailable"
	codeTooFast          = "too_fast"
	codeQuotaUser        = "quota_user"
	codeQuotaAll         = "quota_all"
	codeChatDisabled     = "chat_disabled"
	codeLLMLimited       = "llm_limited"
	codeLLMUnavailable   = "llm_unavailable"
	codeInternal         = "internal_error"
)

// chatService は、チャットの設定。nil は未設定（自由入力は 503 chat_disabled。ボタンの操作は使える）。
type chatService struct {
	// interpreter・usage のどちらかが nil なら、自由入力は使えない
	interpreter Interpreter
	usage       chatUsageStore
	userLimit   int
	anonLimit   int
	allLimit    int
	// 1 回の出力の上限（思考を含む。CHAT_MAX_OUTPUT_TOKENS。費用の天井は、回数の上限 × この値）
	maxOutputTokens int
	limiter         *chatLimiter
	now             func() time.Time
}

func newChatService(interpreter Interpreter, usage chatUsageStore, userLimit, allLimit int) *chatService {
	return &chatService{
		interpreter: interpreter, usage: usage, userLimit: userLimit, anonLimit: defaultDailyLimitAnon, allLimit: allLimit, maxOutputTokens: chatMaxOutputTokens,
		limiter: newChatLimiter(time.Now), now: time.Now,
	}
}

func (c *chatService) ready() bool { return c != nil && c.interpreter != nil && c.usage != nil }

type chatInput struct {
	Type string  `json:"type"`
	Text string  `json:"text,omitempty"`
	Op   *chatOp `json:"op,omitempty"`
}

type chatRequest struct {
	V     int             `json:"v"`
	Input chatInput       `json:"input"`
	State json.RawMessage `json:"state"`
}

type chatQuota struct {
	Used  int `json:"used"`
	Limit int `json:"limit"`
}

type chatResponse struct {
	V          int              `json:"v"`
	Understood []chatUnderstood `json:"understood"`
	Reply      chatReply        `json:"reply"`
	Steps      []chatStep       `json:"steps"`
	State      chatState        `json:"state"`
	Trail      []chatTrail      `json:"trail,omitempty"` // ガイドで決めた内容（ガイドの設計があるときだけ）
	Quota      *chatQuota       `json:"quota,omitempty"` // text のときだけ
}

// writeChatError は、{"detail":"固定の文","code":"…"}。例外の文字列や接続の情報は入れない。
func writeChatError(w http.ResponseWriter, status int, code, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail, "code": code})
}

// setRetryAfter は、待つ秒数（切り上げ。1 以上）を Retry-After に入れる。
func setRetryAfter(w http.ResponseWriter, retry time.Duration) {
	seconds := int((retry + time.Second - 1) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
}

func writeTooFast(w http.ResponseWriter, retry time.Duration, code string, detail string) {
	setRetryAfter(w, retry)
	writeChatError(w, http.StatusTooManyRequests, code, detail)
}

// anonymousKey は、未ログインの人の短時間の連打を見る単位。画面のサーバーが付ける X-Mixsim-Client（接続元の IP。frontend/src/lib/rate-limit.ts の clientKey）。
// API は直接呼べるので偽れるが、日の上限（chatSubjectAnon・全体）は偽れない。偽って得られるのは、連打の余裕だけ。形が違う・無いときは、1 つにまとめる。
func anonymousKey(r *http.Request) string {
	v := strings.TrimSpace(r.Header.Get("X-Mixsim-Client"))
	if len(v) < 2 || len(v) > 48 || strings.Trim(v, "0123456789abcdef:./") != "" {
		v = "unknown"
	}
	return "anon:" + v
}

// requireUser は、ログイン中の人だけを通す（誤りの応答は、チャットの形）。
func (s *server) requireUser(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	return s.verifyLogin(w, r, "チャットの", writeChatError)
}

// readChatRequest は、本文を読む（16 KB まで。application/json だけ。未知の項目と後ろの余りは拒む）。
func readChatRequest(w http.ResponseWriter, r *http.Request) (chatRequest, bool) {
	var req chatRequest
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		writeChatError(w, http.StatusUnsupportedMediaType, codeInvalidRequest, "Content-Type は application/json にしてください")
		return req, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, chatMaxRequestBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeChatError(w, http.StatusRequestEntityTooLarge, codeInvalidRequest, "入力が大きすぎます")
		} else {
			writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "入力が正しくありません")
		}
		return req, false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&req) != nil {
		writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "入力が正しくありません")
		return req, false
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) || req.V != 1 {
		writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "入力が正しくありません")
		return req, false
	}
	return req, true
}

// validUtterance は、発話の形（空でない・200 文字まで・制御文字なし）。前後の空白は除く。
func validUtterance(text string) (string, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > chatMaxUtteranceRunes || !utf8.ValidString(trimmed) {
		return "", false
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return trimmed, true
}

// loadChatData は、読み取りの結果（cachedStore が覚えている）から、チャットの計算に使うデータを作る。DB は、覚えていないときだけ読む。
func (s *server) loadChatData(ctx context.Context) (*chatData, error) {
	ref, err := s.store.ReferenceData(ctx)
	if err != nil {
		return nil, err
	}
	materials, err := s.store.Materials(ctx, nil)
	if err != nil {
		return nil, err
	}
	mixes, err := s.store.Mixes(ctx, nil)
	if err != nil {
		return nil, err
	}
	results, err := s.store.TestResults(ctx)
	if err != nil {
		return nil, err
	}
	data, err := newChatData(ref, materials, mixes, results)
	if err != nil {
		return nil, err
	}
	data.canPredict = s.predictions != nil
	return data, nil
}

func (s *server) chatTurn(w http.ResponseWriter, r *http.Request) {
	// 認証は、本文を読む前に行う（ログインの設定がないときは、確かめずに未ログインとして扱う）
	var identity *auth.Identity
	if s.authn != nil && r.Header.Get("Authorization") != "" {
		verified, ok := s.requireUser(w, r)
		if !ok {
			return
		}
		identity = &verified
	}
	req, ok := readChatRequest(w, r)
	if !ok {
		return
	}
	switch req.Input.Type {
	case "text":
		if req.Input.Op != nil {
			writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "入力が正しくありません")
			return
		}
		s.chatText(w, r, req, identity)
	case "op":
		if req.Input.Text != "" || req.Input.Op == nil {
			writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "入力が正しくありません")
			return
		}
		if chatButtonsNeedLogin && identity == nil {
			if _, ok := s.requireUser(w, r); !ok {
				return
			}
		}
		s.chatOpTurn(w, r, req)
	default:
		writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "入力が正しくありません")
	}
}

func (s *server) chatFail(w http.ResponseWriter, r *http.Request, err error) {
	s.logf("%s %s のチャットの処理に失敗しました (%T)", r.Method, r.URL.Path, err)
	writeChatError(w, http.StatusInternalServerError, codeInternal, "内部でエラーが起きました")
}

// chatOpTurn は、ボタンの操作。AI も回数も使わない。
func (s *server) chatOpTurn(w http.ResponseWriter, r *http.Request, req chatRequest) {
	turn, ok := s.runChatOp(w, r, req)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, responseOf(turn, nil))
}

// runChatOp は、操作を実行して回答を作る（会話と、レポートの PDF で同じ）。失敗したときは、誤りの応答を書いて false を返す。
func (s *server) runChatOp(w http.ResponseWriter, r *http.Request, req chatRequest) (chatTurn, bool) {
	data, err := s.loadChatData(r.Context())
	if err != nil {
		s.chatFail(w, r, err)
		return chatTurn{}, false
	}
	state, err := data.parseState(req.State)
	if err != nil {
		writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "会話の状態が正しくありません")
		return chatTurn{}, false
	}
	turn, err := s.runOp(r.Context(), anonymousKey(r), data, state, *req.Input.Op)
	var fast *chatTooFast
	switch {
	case errors.As(err, &fast):
		writeTooFast(w, fast.retry, codeTooFast, "続けて予測しすぎです。しばらくしてから、もう一度送ってください")
		return chatTurn{}, false
	case errors.Is(err, errGuideData):
		// ガイドに使う配合が登録にない（データの問題。操作の誤りではない）
		s.chatFail(w, r, err)
		return chatTurn{}, false
	case err != nil:
		writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "操作が正しくありません")
		return chatTurn{}, false
	}
	return turn, true
}

// runOp は、操作を実行する。予測と配合の提案だけは、predictor を呼ぶ（client は、予測の連打を数える単位）。
func (s *server) runOp(ctx context.Context, client string, data *chatData, state chatState, op chatOp) (chatTurn, error) {
	answer := s.predictTurn
	switch op.Type {
	case opPredictMix:
	case opSuggestMixes:
		answer = s.suggestTurn
	default:
		return data.execute(state, op)
	}
	if err := data.validateOp(op); err != nil {
		return chatTurn{}, err
	}
	turn, err := answer(ctx, client, data, op)
	if err != nil {
		return chatTurn{}, err
	}
	return data.answered(state, turn), nil
}

func responseOf(turn chatTurn, quota *chatQuota) chatResponse {
	return chatResponse{V: 1, Understood: turn.understood, Reply: turn.reply, Steps: turn.steps, State: turn.state, Trail: turn.trail, Quota: quota}
}

// chatText は、自由入力。AI で操作に翻訳して、計算は Go がする。verified は、本文を読む前に確かめた人（Authorization がなければ nil＝未ログイン）。
func (s *server) chatText(w http.ResponseWriter, r *http.Request, req chatRequest, verified *auth.Identity) {
	text, ok := validUtterance(req.Input.Text)
	if !ok {
		writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "入力が正しくありません")
		return
	}
	chat := s.chat
	if !chat.ready() {
		writeChatError(w, http.StatusServiceUnavailable, codeChatDisabled, "チャットは使えません")
		return
	}

	// 数える単位。ログイン中は本人の sub と本人の枠。未ログインは、全員で 1 つの枠と、接続元ごとの連打の見張り
	subject, limit, limiterKey := chatSubjectAnon, chat.anonLimit, anonymousKey(r)
	if verified != nil {
		subject, limit, limiterKey = verified.Sub, chat.userLimit, verified.Sub
	}

	// 頻度・同時数（メモリー）。断られた回は、DB も提供元も使わない
	release, err := chat.limiter.acquire(limiterKey)
	if err != nil {
		var fast *chatTooFast
		if errors.As(err, &fast) {
			writeTooFast(w, fast.retry, codeTooFast, "続けて送りすぎです。しばらくしてから、もう一度送ってください")
			return
		}
		s.chatFail(w, r, err)
		return
	}
	defer release()

	now := chat.now()
	day := chatDay(now)
	// その日に上限へ達した分は、DB を呼ばずに断る
	if chat.limiter.isExhausted(day, chatSubjectAll) {
		writeTooFast(w, untilReset(now), codeQuotaAll, "今日の自由入力の上限に達しました")
		return
	}
	if chat.limiter.isExhausted(day, subject) {
		writeTooFast(w, untilReset(now), codeQuotaUser, "今日の自由入力の上限に達しました")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), chatTotalTimeout)
	defer cancel()
	data, err := s.loadChatData(ctx)
	if err != nil {
		s.chatFail(w, r, err)
		return
	}
	state, err := data.parseState(req.State)
	if err != nil {
		writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "会話の状態が正しくありません")
		return
	}
	interpretRequest, err := data.buildInterpretRequest(state, text)
	if err != nil {
		// 材料が増えて大きくなったとき。提供元は呼ばず、回数も使わない
		s.logf("チャットを止めました: AI に送る内容が上限を超えています")
		writeChatError(w, http.StatusServiceUnavailable, codeChatDisabled, "チャットは使えません")
		return
	}

	interpretRequest.MaxOutputTokens = chat.maxOutputTokens

	// 回数の予約。数えられないとき（DB の失敗）は、提供元を呼ばない
	reservation, err := chat.usage.ReserveChatCall(ctx, day, subject, limit, chat.allLimit)
	if err != nil {
		s.logf("チャットの回数を数えられません (%T)", err)
		writeChatError(w, http.StatusServiceUnavailable, codeChatDisabled, "チャットは使えません")
		return
	}
	if reservation.UserCalls == nil {
		chat.limiter.markExhausted(day, subject)
		writeTooFast(w, untilReset(now), codeQuotaUser, "今日の自由入力の上限に達しました")
		return
	}
	if reservation.AllCalls == nil {
		chat.limiter.markExhausted(day, chatSubjectAll)
		writeTooFast(w, untilReset(now), codeQuotaAll, "今日の自由入力の上限に達しました")
		return
	}
	quota := &chatQuota{Used: *reservation.UserCalls, Limit: limit}
	// 残り回数の表示は、全体が先に尽きそうなら全体を優先する
	if chat.allLimit-*reservation.AllCalls < limit-*reservation.UserCalls {
		quota = &chatQuota{Used: *reservation.AllCalls, Limit: chat.allLimit}
	}

	// ここからは、回数を戻さない（失敗の繰り返しで、呼び放題にしないため）
	callCtx, cancelCall := context.WithTimeout(ctx, chatCallTimeout)
	defer cancelCall()
	started := time.Now()
	result, err := chat.interpreter.Interpret(callCtx, interpretRequest)
	elapsed := time.Since(started).Round(time.Millisecond)
	if err != nil {
		if r.Context().Err() != nil {
			s.logf("チャットの要求が途中で切れました")
			return
		}
		switch {
		case errors.Is(err, ErrLimited):
			s.logf("チャット 提供元の上限 reason=%s ms=%d", providerReason(err), elapsed.Milliseconds())
			writeChatError(w, http.StatusServiceUnavailable, codeLLMLimited, "いま AI を使えません")
		case errors.Is(err, ErrBadOutput):
			s.logf("チャット 使えない応答 reason=%s ms=%d", providerReason(err), elapsed.Milliseconds())
			writeJSON(w, http.StatusOK, responseOf(data.fixedTurn(state, kindUnreadable, textUnreadable), quota))
		default:
			// ErrUnavailable・ErrBlocked・時間切れ・その他
			s.logf("チャット 提供元の失敗 reason=%s ms=%d", providerReason(err), elapsed.Milliseconds())
			writeChatError(w, http.StatusBadGateway, codeLLMUnavailable, "いま AI を使えません")
		}
		return
	}

	read, err := data.interpret(result.JSON, text, state)
	logTail := "model=" + result.Model + " ms=" + strconv.FormatInt(elapsed.Milliseconds(), 10) +
		" tokens=" + strconv.Itoa(result.Usage.Input) + "/" + strconv.Itoa(result.Usage.Output) + "/" + strconv.Itoa(result.Usage.Thinking)
	if err != nil {
		s.logf("チャット 検証で落としました %s", logTail)
		writeJSON(w, http.StatusOK, responseOf(data.fixedTurn(state, kindUnreadable, textUnreadable), quota))
		return
	}

	var turn chatTurn
	switch {
	case read.op != nil:
		turn, err = s.runOp(ctx, anonymousKey(r), data, state, *read.op)
		var fast *chatTooFast
		if errors.As(err, &fast) {
			// AI の回数は使ったので、断らずに、読み取った内容と、押し直すボタンを返す
			turn, err = data.answered(state, data.predictionDownTurn(*read.op, textPredictionTooFast)), nil
		}
		if err != nil {
			s.logf("チャット 操作を実行できません %s", logTail)
			writeJSON(w, http.StatusOK, responseOf(data.fixedTurn(state, kindUnreadable, textUnreadable), quota))
			return
		}
		s.logf("チャット op=%s %s", read.op.Type, logTail)
	case read.kind == opOutOfScope:
		turn = data.withExamples(data.fixedTurn(state, kindOutOfScope, textOutOfScope))
		s.logf("チャット op=%s %s", opOutOfScope, logTail)
	case read.kind == opGreeting || read.kind == opThanks || read.kind == opHelp:
		turn = data.talkTurn(state, read.kind, text)
		s.logf("チャット op=%s %s", read.kind, logTail)
	default:
		turn = data.withExamples(data.fixedTurn(state, kindClarify, textClarify))
		s.logf("チャット op=%s %s", opClarify, logTail)
	}
	if read.hasMore {
		turn.reply.Detail = joinSentences(turn.reply.Detail, textHasMore)
	}
	writeJSON(w, http.StatusOK, responseOf(turn, quota))
}

func joinSentences(a, b string) string {
	if a == "" {
		return b
	}
	return a + b
}
