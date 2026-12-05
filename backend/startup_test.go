package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// 試験用の短い方針。実際の待ち（startPolicy）は秒単位なので、ミリ秒に縮める。
var fastPolicy = retryPolicy{total: 400 * time.Millisecond, attempt: 100 * time.Millisecond, firstWait: 5 * time.Millisecond, maxWait: 20 * time.Millisecond}

type logRecorder struct{ lines []string }

func (l *logRecorder) logf(format string, args ...any) {
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *logRecorder) text() string { return strings.Join(l.lines, "\n") }

func TestStartPolicyCoversAResumingDatabase(t *testing.T) {
	// 止まっていた DB の再開は 20 秒ほどかかりうる。最長 60 秒まで待ち、1 回の試行はそれより短い
	if startPolicy.total != 60*time.Second {
		t.Errorf("total = %s, want 60s", startPolicy.total)
	}
	if startPolicy.attempt <= 0 || startPolicy.attempt >= startPolicy.total {
		t.Errorf("attempt = %s", startPolicy.attempt)
	}
	if startPolicy.firstWait <= 0 || startPolicy.maxWait < startPolicy.firstWait {
		t.Errorf("wait = %s..%s", startPolicy.firstWait, startPolicy.maxWait)
	}
}

func TestRetryUntilReadySucceedsAtOnce(t *testing.T) {
	var rec logRecorder
	calls := 0
	err := retryUntilReady(t.Context(), fastPolicy, rec.logf, func(context.Context) error { calls++; return nil })
	if err != nil || calls != 1 {
		t.Errorf("err = %v, calls = %d", err, calls)
	}
	if len(rec.lines) != 0 {
		t.Errorf("1 回で繋がったときは、何も出さないはず: %v", rec.lines)
	}
}

func TestRetryUntilReadyWaitsForDatabaseThatComesUpLater(t *testing.T) {
	var rec logRecorder
	calls := 0
	// 接続の情報（パスワードを含む文）を持つエラー。ログに本文が出ないことも確かめる
	secret := errors.New("dial tcp: postgres://user:s3cret-pass@127.0.0.1:5432/mixsim refused")
	err := retryUntilReady(t.Context(), fastPolicy, rec.logf, func(context.Context) error {
		calls++
		if calls < 4 {
			return secret
		}
		return nil
	})
	if err != nil || calls != 4 {
		t.Fatalf("err = %v, calls = %d", err, calls)
	}
	text := rec.text()
	if strings.Contains(text, "s3cret-pass") || strings.Contains(text, "postgres://") {
		t.Errorf("ログに接続の情報が出た: %s", text)
	}
	if !strings.Contains(text, "3 回目") || !strings.Contains(text, "*errors.errorString") || !strings.Contains(text, "4 回目") {
		t.Errorf("何回目かとエラーの型が出るはず: %s", text)
	}
}

func TestRetryUntilReadyGivesUpAfterTotal(t *testing.T) {
	var rec logRecorder
	last := errors.New("still down")
	started := time.Now()
	var calls atomic.Int32
	err := retryUntilReady(t.Context(), fastPolicy, rec.logf, func(context.Context) error { calls.Add(1); return last })
	elapsed := time.Since(started)
	if !errors.Is(err, last) {
		t.Errorf("最後のエラーを返すはず: %v", err)
	}
	if calls.Load() < 3 {
		t.Errorf("間隔をあけて何度も試すはず: %d 回", calls.Load())
	}
	if elapsed > fastPolicy.total+200*time.Millisecond {
		t.Errorf("上限（%s）を超えて待った: %s", fastPolicy.total, elapsed)
	}
}

func TestRetryUntilReadyBacksOffUpToMaxWait(t *testing.T) {
	policy := retryPolicy{total: time.Second, attempt: 50 * time.Millisecond, firstWait: 10 * time.Millisecond, maxWait: 40 * time.Millisecond}
	var stamps []time.Time
	_ = retryUntilReady(t.Context(), policy, func(string, ...any) {}, func(context.Context) error {
		stamps = append(stamps, time.Now())
		if len(stamps) >= 6 {
			return nil
		}
		return errors.New("down")
	})
	if len(stamps) != 6 {
		t.Fatalf("試行 = %d 回", len(stamps))
	}
	// 待ちは 10・20・40・40・40 ms（倍にして、上限で止まる）。ずれを見込んで、下限だけ確かめる
	for i, min := range []time.Duration{10, 20, 40, 40, 40} {
		if gap := stamps[i+1].Sub(stamps[i]); gap < min*time.Millisecond {
			t.Errorf("%d 回目と次の間隔 = %s, want >= %dms", i+1, gap, min)
		}
	}
}

func TestRetryUntilReadyStopsAtOnceOnPermanentErrors(t *testing.T) {
	for _, code := range []string{"28P01", "28000", "3D000"} {
		calls := 0
		started := time.Now()
		err := retryUntilReady(t.Context(), fastPolicy, func(string, ...any) {}, func(context.Context) error {
			calls++
			return &pgconn.PgError{Code: code}
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != code || calls != 1 {
			t.Errorf("%s: err = %v, calls = %d。待っても直らない失敗は、再試行しないはず", code, err, calls)
		}
		if time.Since(started) > fastPolicy.firstWait+50*time.Millisecond {
			t.Errorf("%s: 待たずに返すはず", code)
		}
	}
	// 接続を受け付けない（57P03: DB が起動中）は、待てば直る
	calls := 0
	err := retryUntilReady(t.Context(), fastPolicy, func(string, ...any) {}, func(context.Context) error {
		calls++
		if calls < 3 {
			return &pgconn.PgError{Code: "57P03"}
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Errorf("57P03 は再試行するはず: err = %v, calls = %d", err, calls)
	}
}

func TestIsPermanentDBError(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{nil, false},
		{errors.New("connection refused"), false},
		{context.DeadlineExceeded, false},
		{&pgconn.PgError{Code: "28P01"}, true},
		{&pgconn.PgError{Code: "28000"}, true},
		{&pgconn.PgError{Code: "3D000"}, true},
		{&pgconn.PgError{Code: "57P03"}, false},
		{&pgconn.PgError{Code: "53300"}, false},
		{fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "28P01"}), true},
	} {
		if got := isPermanentDBError(c.err); got != c.want {
			t.Errorf("isPermanentDBError(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

func TestRetryUntilReadyLimitsEachAttempt(t *testing.T) {
	// 返ってこない接続の試行も、attempt で打ち切って、次を試す
	policy := retryPolicy{total: 500 * time.Millisecond, attempt: 40 * time.Millisecond, firstWait: 5 * time.Millisecond, maxWait: 10 * time.Millisecond}
	calls := 0
	err := retryUntilReady(t.Context(), policy, func(string, ...any) {}, func(ctx context.Context) error {
		calls++
		if calls == 3 {
			return nil
		}
		<-ctx.Done()
		return ctx.Err()
	})
	if err != nil || calls != 3 {
		t.Errorf("err = %v, calls = %d", err, calls)
	}
}

func TestRetryUntilReadyStopsWhenContextIsDone(t *testing.T) {
	// SIGTERM（ctx の終わり）では、残りの時間を待たずに止まる
	ctx, cancel := context.WithCancel(t.Context())
	policy := retryPolicy{total: time.Minute, attempt: time.Minute, firstWait: 30 * time.Second, maxWait: 30 * time.Second}
	calls := 0
	started := time.Now()
	err := retryUntilReady(ctx, policy, func(string, ...any) {}, func(context.Context) error {
		calls++
		time.AfterFunc(20*time.Millisecond, cancel)
		return errors.New("down")
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Errorf("err = %v, calls = %d", err, calls)
	}
	if time.Since(started) > 2*time.Second {
		t.Errorf("止まるのが遅い: %s", time.Since(started))
	}

	// 待ちのあいだに終わったときも、すぐ止まる
	ctx, cancel = context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	started = time.Now()
	err = retryUntilReady(ctx, policy, func(string, ...any) {}, func(context.Context) error { return errors.New("down") })
	if !errors.Is(err, context.Canceled) || time.Since(started) > 2*time.Second {
		t.Errorf("待ちの途中: err = %v, %s", err, time.Since(started))
	}
}

func TestWaitForDBGivesUpOnUnreachableDatabaseWithoutLeakingTheURL(t *testing.T) {
	// 何も待ち受けていないポート。プールは作れるが、最初の接続で失敗し続ける
	const password = "never-print-this"
	pool, err := openPool(t.Context(), "postgres://mixsim_app:"+password+"@127.0.0.1:1/mixsim?sslmode=disable&connect_timeout=1", 2)
	if err != nil {
		t.Fatalf("openPool: %T", err)
	}
	defer pool.Close()
	var rec logRecorder
	err = waitForDB(t.Context(), pool, fastPolicy, rec.logf)
	if err == nil {
		t.Fatal("繋がらない接続先で成功した")
	}
	if strings.Contains(rec.text(), password) || strings.Contains(rec.text(), "127.0.0.1") {
		t.Errorf("ログに接続の情報が出た: %s", rec.text())
	}
	if len(rec.lines) == 0 {
		t.Error("再試行の様子がログに出るはず")
	}
}

func TestWaitForDBSucceedsOnLiveDatabase(t *testing.T) {
	url := newEmptyDB(t)
	pool, err := openPool(t.Context(), url, 2)
	if err != nil {
		t.Fatalf("openPool: %T", err)
	}
	defer pool.Close()
	var rec logRecorder
	if err := waitForDB(t.Context(), pool, fastPolicy, rec.logf); err != nil {
		t.Errorf("waitForDB: %T", err)
	}
	if len(rec.lines) != 0 {
		t.Errorf("1 回で繋がったときは何も出さない: %v", rec.lines)
	}
}
