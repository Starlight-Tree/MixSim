package main

// チャットの回数の上限。AI を呼ぶ自由入力だけを数える（ボタンの操作は数えない）。
//   - 1 人・全体の 1 日（日本時間）の上限は DB で数える（migrations/0003_chat_usage.sql）。メモリーの数は、再起動と 0 台への縮小で消え、台数分に増えるので、補助にとどめる。
//   - 予約は 1 文。本人 → 全体の順で数え、どちらの上限も超えない。順を逆にすると、本人が断られた分まで全体を使ってしまう（使い切りが早まる）。
//   - 上限に達した本人・全体は、その日の分をメモリーに覚え、DB を呼ばずに断る（上限超えの連打で DB の操作が増えない）。
//   - 同じ人の同時・短時間の連打、全体の同時の数は、メモリーで数える（台数分に増える。補助）。

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// 回数の上限の既定（無料キーの枠は、キーを使うプロジェクト全体で共有。実際の値は AI Studio の rate-limit の画面で確かめる。docs/api.md「回数と上限」。環境変数 CHAT_DAILY_LIMIT_USER・CHAT_DAILY_LIMIT_ALL で変える）
const (
	defaultDailyLimitUser = 50
	defaultDailyLimitAll  = 300
	// 未ログインの人たち全員で分ける 1 日の枠（ログイン中の人の枠・全体の枠とは別。悪用で全体を使い切られても、ログイン中の人は使える）
	defaultDailyLimitAnon = 100
	// 同じ人の 1 分あたりの回数、全体の同時の数（同じ人の同時は 1）
	chatPerUserPerMinute = 6
	chatGlobalConcurrent = 4
	// 予測の計算の、全体の 1 分あたりの回数。予測はログインも日の回数も要らず、同じ人の単位（接続元）は偽れるので、全体でも止める
	predictionAllPerMinute = 20
	// 古い行は、全体の行が新しくできた回に、この日数より前を消す
	chatUsageKeepDays = 90
)

// chatSubjectAll は、全体の行の subject（sub は 8 文字以上なので重ならない）。
const chatSubjectAll = "*"

// chatSubjectAnon は、未ログインの人たち全員で 1 つの枠の subject（"*" で始まるので、ログインの sub とは重ならない）。
const chatSubjectAnon = "*anon"

// japanTime は、1 日の回数の切れ目と、レポートの作成日に使う時刻（日本時間。時差のデータがない実行環境でも動くよう、固定の +9 時間）。
var japanTime = time.FixedZone("JST", 9*60*60)

// chatDay は、日本時間の日付（時刻は 0 時、UTC で持つ）。
func chatDay(now time.Time) time.Time {
	local := now.In(japanTime)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

// chatReservation は、予約の結果。nil は、その上限で入らなかった（本人が nil なら全体は試していない）。
type chatReservation struct {
	UserCalls *int
	AllCalls  *int
}

// chatUsageStore は、回数の予約の置き場所（pgStore）。
type chatUsageStore interface {
	ReserveChatCall(ctx context.Context, day time.Time, subject string, userLimit, allLimit int) (chatReservation, error)
}

// 予約の 1 文。u が空なら本人の上限、g が空なら全体の上限。どちらの行も、上限を超える更新はしない。
const reserveChatCallSQL = `
WITH u AS (INSERT INTO chat_usage_daily AS t (usage_date, subject, calls) SELECT $1::date, $2::text, 1 WHERE $3::int >= 1
             ON CONFLICT (usage_date, subject) DO UPDATE SET calls = t.calls + 1 WHERE t.calls < $3::int RETURNING calls),
     g AS (INSERT INTO chat_usage_daily AS t (usage_date, subject, calls) SELECT $1::date, '*', 1 FROM u WHERE $4::int >= 1
             ON CONFLICT (usage_date, subject) DO UPDATE SET calls = t.calls + 1 WHERE t.calls < $4::int RETURNING calls)
SELECT (SELECT calls FROM u), (SELECT calls FROM g)`

// ReserveChatCall は、1 回分を予約する。書き込みのトランザクション。
// 全体の行が新しくできたとき（その日の最初の予約）に、古い行を消す。
func (s pgStore) ReserveChatCall(ctx context.Context, day time.Time, subject string, userLimit, allLimit int) (reservation chatReservation, err error) {
	err = s.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadWrite}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, reserveChatCallSQL, day, subject, userLimit, allLimit).Scan(&reservation.UserCalls, &reservation.AllCalls); err != nil {
			return err
		}
		if reservation.AllCalls != nil && *reservation.AllCalls == 1 {
			_, err := tx.Exec(ctx, `DELETE FROM chat_usage_daily WHERE usage_date < $1::date - $2::int`, day, chatUsageKeepDays)
			return err
		}
		return nil
	})
	return reservation, err
}

/* ---------- メモリーの補助 ---------- */

// chatLimiter は、同時と短時間の連打の数え方（メモリー）と、その日に上限へ達した人・全体の記憶。
type chatLimiter struct {
	mu           sync.Mutex
	now          func() time.Time
	inflight     map[string]bool
	recent       map[string][]time.Time
	global       int
	allPerMinute int             // 全体の 1 分あたりの回数（0 は数えない）
	exhausted    map[string]bool // 日付|subject
}

func newChatLimiter(now func() time.Time) *chatLimiter {
	return &chatLimiter{now: now, inflight: map[string]bool{}, recent: map[string][]time.Time{}, exhausted: map[string]bool{}}
}

// newPredictionLimiter は、予測の計算の連打の見張り（predictions.go）。チャットと同じ数え方に、全体の 1 分あたりの上限を足す。
func newPredictionLimiter(now func() time.Time) *chatLimiter {
	l := newChatLimiter(now)
	l.allPerMinute = predictionAllPerMinute
	return l
}

// chatTooFast は、同時・短時間の連打で断るとき。retry は、待つ秒数（切り上げ）。
type chatTooFast struct{ retry time.Duration }

func (e *chatTooFast) Error() string { return "チャットの要求が速すぎます" }

// acquire は、同時と短時間の連打を数えて、通すなら release を返す（処理が終わったら呼ぶ）。断るときは *chatTooFast。
func (l *chatLimiter) acquire(subject string) (release func(), err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if l.inflight[subject] {
		return nil, &chatTooFast{retry: time.Second}
	}
	if l.global >= chatGlobalConcurrent {
		return nil, &chatTooFast{retry: time.Second}
	}
	recent := l.lastMinute(subject, now)
	if len(recent) >= chatPerUserPerMinute {
		return nil, &chatTooFast{retry: time.Minute - now.Sub(recent[0])}
	}
	if l.allPerMinute > 0 {
		all := l.lastMinute(chatSubjectAll, now)
		if len(all) >= l.allPerMinute {
			return nil, &chatTooFast{retry: time.Minute - now.Sub(all[0])}
		}
		l.recent[chatSubjectAll] = append(all, now)
	}
	l.recent[subject] = append(recent, now)
	l.sweep(now)
	l.inflight[subject] = true
	l.global++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.inflight, subject)
		l.global--
	}, nil
}

// lastMinute は、その人（全体は chatSubjectAll）の、1 分以内の記録。
func (l *chatLimiter) lastMinute(subject string, now time.Time) []time.Time {
	recent := l.recent[subject][:0:0]
	for _, at := range l.recent[subject] {
		if now.Sub(at) < time.Minute {
			recent = append(recent, at)
		}
	}
	return recent
}

// sweep は、1 分より前の記録だけの人を忘れる（人数分の記憶が増え続けないように。多いときだけ流す）。
func (l *chatLimiter) sweep(now time.Time) {
	if len(l.recent) < 1024 {
		return
	}
	for subject, times := range l.recent {
		if len(times) == 0 || now.Sub(times[len(times)-1]) >= time.Minute {
			delete(l.recent, subject)
		}
	}
}

func exhaustedKey(day time.Time, subject string) string {
	return day.Format("2006-01-02") + "|" + subject
}

// markExhausted は、その日に上限へ達したことを覚える（前の日の分は捨てる）。
func (l *chatLimiter) markExhausted(day time.Time, subject string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	prefix := day.Format("2006-01-02") + "|"
	for key := range l.exhausted {
		if len(key) < len(prefix) || key[:len(prefix)] != prefix {
			delete(l.exhausted, key)
		}
	}
	l.exhausted[exhaustedKey(day, subject)] = true
}

func (l *chatLimiter) isExhausted(day time.Time, subject string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.exhausted[exhaustedKey(day, subject)]
}

// untilReset は、次の日本時間 0 時までの時間（429 の Retry-After）。
func untilReset(now time.Time) time.Duration {
	local := now.In(japanTime)
	next := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, japanTime)
	return next.Sub(now)
}
