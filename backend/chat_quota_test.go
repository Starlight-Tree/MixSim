package main

// 回数の予約（DB）。使い捨ての Postgres（TEST_DATABASE_URL）に、マイグレーションを流して確かめる。

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func newUsageStore(t *testing.T, conns int32) (pgStore, *pgxpool.Pool) {
	t.Helper()
	pool, err := openPool(context.Background(), newSeededDB(t), conns)
	if err != nil {
		t.Fatalf("接続できません: %T", err)
	}
	t.Cleanup(pool.Close)
	return pgStore{pool: pool}, pool
}

func callsOf(t *testing.T, pool *pgxpool.Pool, day time.Time, subject string) int {
	t.Helper()
	var calls int
	err := pool.QueryRow(context.Background(), `SELECT coalesce(max(calls), 0) FROM chat_usage_daily WHERE usage_date = $1::date AND subject = $2`, day, subject).Scan(&calls)
	if err != nil {
		t.Fatal(err)
	}
	return calls
}

func reserved(r chatReservation) bool { return r.UserCalls != nil && r.AllCalls != nil }

func TestReserveChatCallSequence(t *testing.T) {
	store, pool := newUsageStore(t, 4)
	ctx := context.Background()
	day := chatDay(time.Date(2026, 12, 2, 9, 0, 0, 0, japanTime))

	reserve := func(subject string, userLimit, allLimit int) chatReservation {
		t.Helper()
		r, err := store.ReserveChatCall(ctx, day, subject, userLimit, allLimit)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}

	// 本人 2・全体 3: a が 2 回、b が 1 回で、全体の 3 を使い切る
	for i, want := range []int{1, 2} {
		r := reserve("user-aaaa0001", 2, 3)
		if !reserved(r) || *r.UserCalls != want || *r.AllCalls != i+1 {
			t.Fatalf("a の %d 回目: %+v", i+1, r)
		}
	}
	// 本人の上限: 全体は使わない
	if r := reserve("user-aaaa0001", 2, 3); r.UserCalls != nil || r.AllCalls != nil {
		t.Fatalf("本人の上限を超えました: %+v", r)
	}
	if got := callsOf(t, pool, day, "user-aaaa0001"); got != 2 {
		t.Errorf("本人の行: %d", got)
	}
	if got := callsOf(t, pool, day, chatSubjectAll); got != 2 {
		t.Errorf("本人が断られた分を、全体に数えました: %d", got)
	}
	if r := reserve("user-bbbb0002", 2, 3); !reserved(r) || *r.AllCalls != 3 {
		t.Fatalf("b の 1 回目: %+v", r)
	}
	// 全体の上限: 本人の分は進むが（設計の決め）、全体は超えない
	r := reserve("user-cccc0003", 2, 3)
	if r.UserCalls == nil || r.AllCalls != nil {
		t.Fatalf("全体の上限: %+v", r)
	}
	if got := callsOf(t, pool, day, chatSubjectAll); got != 3 {
		t.Errorf("全体の行が上限を超えました: %d", got)
	}
	if got := callsOf(t, pool, day, "user-cccc0003"); got != 1 {
		t.Errorf("全体が尽きた後の本人の行: %d", got)
	}
	// 次の日は、数え直し
	next := day.AddDate(0, 0, 1)
	if r, err := store.ReserveChatCall(ctx, next, "user-aaaa0001", 2, 3); err != nil || !reserved(r) || *r.UserCalls != 1 {
		t.Errorf("翌日: %+v %v", r, err)
	}
}

func TestReserveChatCallZeroLimit(t *testing.T) {
	store, pool := newUsageStore(t, 2)
	day := chatDay(time.Date(2026, 12, 2, 9, 0, 0, 0, japanTime))
	for name, limits := range map[string][2]int{"本人が 0": {0, 100}, "全体が 0": {100, 0}} {
		r, err := store.ReserveChatCall(context.Background(), day, "user-aaaa0001", limits[0], limits[1])
		if err != nil || reserved(r) {
			t.Errorf("%s: %+v %v", name, r, err)
		}
	}
	if got := callsOf(t, pool, day, chatSubjectAll); got != 0 {
		t.Errorf("全体の行: %d", got)
	}
}

func TestReserveChatCallPrunesOldRows(t *testing.T) {
	store, pool := newUsageStore(t, 2)
	ctx := context.Background()
	today := chatDay(time.Date(2026, 12, 2, 9, 0, 0, 0, japanTime))
	old, recent := today.AddDate(0, 0, -91), today.AddDate(0, 0, -89)
	for _, day := range []time.Time{old, recent} {
		if _, err := pool.Exec(ctx, `INSERT INTO chat_usage_daily (usage_date, subject, calls) VALUES ($1::date, '*', 5), ($1::date, 'user-aaaa0001', 5)`, day); err != nil {
			t.Fatal(err)
		}
	}
	// その日の最初の予約（全体の行が新しくできた回）で、90 日より前を消す
	if _, err := store.ReserveChatCall(ctx, today, "user-aaaa0001", 20, 100); err != nil {
		t.Fatal(err)
	}
	if got := callsOf(t, pool, old, chatSubjectAll) + callsOf(t, pool, old, "user-aaaa0001"); got != 0 {
		t.Errorf("古い行が残っています: %d", got)
	}
	if got := callsOf(t, pool, recent, chatSubjectAll); got != 5 {
		t.Errorf("90 日以内の行を消しました: %d", got)
	}
	// 2 回目以降は、消さない（古い行を足し直して確かめる）
	if _, err := pool.Exec(ctx, `INSERT INTO chat_usage_daily (usage_date, subject, calls) VALUES ($1::date, '*', 1)`, old); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ReserveChatCall(ctx, today, "user-aaaa0001", 20, 100); err != nil {
		t.Fatal(err)
	}
	if got := callsOf(t, pool, old, chatSubjectAll); got != 1 {
		t.Errorf("2 回目の予約で古い行を消しました: %d", got)
	}
}

// 同時に予約しても、上限を超えない。
func TestReserveChatCallConcurrent(t *testing.T) {
	store, pool := newUsageStore(t, 16)
	cases := []struct {
		name                string
		userLimit, allLimit int
		wantSuccess         int
	}{
		{"本人 5・全体 12", 5, 12, 12},
		{"本人 5・全体 100（本人超えは全体を使わない）", 5, 100, 20},
		{"本人が 0", 0, 100, 0},
		{"全体が 0", 100, 0, 0},
	}
	start := time.Date(2026, 12, 2, 9, 0, 0, 0, japanTime)
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			day := chatDay(start.AddDate(0, 0, i))
			var success atomic.Int64
			var wg sync.WaitGroup
			for worker := 0; worker < 16; worker++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					subject := []string{"user-aaaa0001", "user-bbbb0002", "user-cccc0003", "user-dddd0004"}[worker%4]
					for n := 0; n < 40; n++ {
						r, err := store.ReserveChatCall(context.Background(), day, subject, tc.userLimit, tc.allLimit)
						if err != nil {
							t.Error(err)
							return
						}
						if reserved(r) {
							success.Add(1)
						}
					}
				}()
			}
			wg.Wait()
			if int(success.Load()) != tc.wantSuccess {
				t.Errorf("成功 %d、期待 %d", success.Load(), tc.wantSuccess)
			}
			if got := callsOf(t, pool, day, chatSubjectAll); got > tc.allLimit {
				t.Errorf("全体の行が上限 %d を超えました: %d", tc.allLimit, got)
			}
			for _, subject := range []string{"user-aaaa0001", "user-bbbb0002", "user-cccc0003", "user-dddd0004"} {
				if got := callsOf(t, pool, day, subject); got > tc.userLimit && tc.userLimit > 0 {
					t.Errorf("%s の行が上限 %d を超えました: %d", subject, tc.userLimit, got)
				}
			}
		})
	}
}

// 実際の DB を回数の置き場にして、端から端まで。
func TestChatQuotaThroughDatabase(t *testing.T) {
	store, pool := newUsageStore(t, 4)
	output := aiOutput(t, map[string]any{"action": "lookup_mixes", "mix_keys": []string{"m1"}})
	env := buildChatEnv(t, newFixtureStore(t), scripted(output), store, 2, 100)
	for i := 1; i <= 2; i++ {
		env.clock.advance(11 * time.Second)
		if got := decodeChat(t, env.post(t, "u1", textTurn("a"))); got.Quota.Used != i {
			t.Errorf("%d 回目: %+v", i, got.Quota)
		}
	}
	if r := env.post(t, "u1", textTurn("a")); r.Code != 429 || errorCode(t, r) != codeQuotaUser {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	day := chatDay(env.clock.Now())
	if got := callsOf(t, pool, day, "user-0001"); got != 2 {
		t.Errorf("本人の行: %d", got)
	}
	if got := callsOf(t, pool, day, chatSubjectAll); got != 2 {
		t.Errorf("全体の行: %d", got)
	}
	if env.interpreter.calls() != 2 {
		t.Errorf("提供元の呼び出し: %d", env.interpreter.calls())
	}
	// ボタンの操作は、DB の行を増やさない
	for i := 0; i < 3; i++ {
		if r := env.post(t, "", opTurn(map[string]any{"type": "lookup_materials", "material_ids": []int{1}})); r.Code != 200 {
			t.Fatalf("%d %s", r.Code, r.Body)
		}
	}
	if got := callsOf(t, pool, day, chatSubjectAll); got != 2 {
		t.Errorf("ボタンの操作で全体の行が増えました: %d", got)
	}
}
