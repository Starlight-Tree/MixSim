package main

// 起動のときの DB 待ち。
//
// 本番の DB（AlloyDB Express）は、使わないあいだ止まる。止まっていた DB の再開には 20 秒ほどかかりうるので、
// 起動時の接続は 1 回で諦めず、最長 dbStartTotal まで、間隔をあけて再試行する（Cloud Run の起動の時間切れの範囲内）。
// 再試行のあいだ、API はまだ待ち受けない。ログに出すのは、何回目かとエラーの型だけ（接続の情報を含みうるので、本文は出さない）。
// /health は DB に触れない（server.go の health）。死活確認が、止まった DB を起こし続けないため。

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// retryPolicy は、再試行の長さと間隔。
type retryPolicy struct {
	total     time.Duration // 全体の上限（最初の試行から数える）
	attempt   time.Duration // 1 回の試行の上限
	firstWait time.Duration // 最初の待ち。失敗するたびに倍にする
	maxWait   time.Duration // 待ちの上限
}

var startPolicy = retryPolicy{total: 60 * time.Second, attempt: 10 * time.Second, firstWait: time.Second, maxWait: 5 * time.Second}

// isPermanentDBError は、待っても直らない失敗（認証の失敗・DB がない）。すぐに止めて、設定の誤りを早く知らせる。
func isPermanentDBError(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	return strings.HasPrefix(pgErr.Code, "28") || pgErr.Code == "3D000"
}

// retryUntilReady は、ping が成功するまで、policy の範囲で繰り返す。ctx が終わった（SIGTERM など）ときは、すぐに止める。
// 全体の時間切れのときは、最後のエラーを返す。
func retryUntilReady(ctx context.Context, policy retryPolicy, logf func(string, ...any), ping func(context.Context) error) error {
	deadline := time.Now().Add(policy.total)
	wait := policy.firstWait
	for attempt := 1; ; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, min(policy.attempt, time.Until(deadline)))
		err := ping(attemptCtx)
		cancel()
		if err == nil {
			if attempt > 1 {
				logf("DB に接続しました（%d 回目）", attempt)
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if isPermanentDBError(err) || time.Until(deadline) <= wait {
			return err
		}
		logf("DB にまだ接続できません（%d 回目, %T）。%s 後に再試行します", attempt, err, wait)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		wait = min(wait*2, policy.maxWait)
	}
}

// waitForDB は、プールの最初の接続を待つ。プールは作り直さない（待っているあいだに張りかけた接続を、そのまま使う）。
func waitForDB(ctx context.Context, pool *pgxpool.Pool, policy retryPolicy, logf func(string, ...any)) error {
	return retryUntilReady(ctx, policy, logf, pool.Ping)
}
