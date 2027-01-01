// MixSim の API。REST API（利用者が書き込めるのは、許可した人の、材料の登録・測定値の登録と取り消し・予測モデルの学習と切り替えだけ）と、DB の道具（マイグレーション・サンプルデータの投入）。
//
//	api               API を起動する（PORT。既定 8000。DB の接続の上限は DB_MAX_CONNS。既定 5）
//	api migrate       未適用のマイグレーションを流す（--status / --dry-run は DB を変えない）。MIGRATE_APP_ROLE があれば、流したあとに、そのロールへ表と連番の権限を付ける
//	api bootstrap     管理者の接続（ADMIN_DATABASE_URL）で、DB とロール（migrator・app）を冪等に整える。パスワードは MIGRATOR_PASSWORD・APP_PASSWORD
//	api seed          架空のサンプルデータと、予測の学習データを入れる。もう行があるほうは入れない（DEMO_DATA=allow が必要）
//	api healthcheck   自分の /health に 1 回問い合わせる（コンテナの死活確認）
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"mixsim/api/internal/auth"
)

func main() {
	if len(os.Args) < 2 {
		os.Exit(serveMain())
	}
	switch os.Args[1] {
	case "migrate":
		os.Exit(migrateMain(os.Args[2:]))
	case "seed":
		os.Exit(seedMain(os.Args[2:]))
	case "bootstrap":
		os.Exit(bootstrapMain(os.Args[2:]))
	case "healthcheck":
		os.Exit(healthcheckMain())
	default:
		fmt.Fprintln(os.Stderr, "使い方: api [migrate [--status|--dry-run] | seed | bootstrap | healthcheck]")
		os.Exit(2)
	}
}

func serveMain() int {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Print("設定エラー: DATABASE_URL が未設定です")
		return 1
	}
	limit, err := maxConns(os.Getenv)
	if err != nil {
		log.Printf("設定エラー: %v", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 接続は、止まっていた DB の再開（20 秒ほど）を待てるよう、最長 60 秒まで再試行する（startup.go）
	pool, err := openPool(ctx, databaseURL, limit)
	if err == nil {
		err = waitForDB(ctx, pool, startPolicy, log.Printf)
	}
	if err != nil {
		// 接続の情報を含みうるので、エラーの本文は出さない
		log.Printf("DB に接続できません (%T)", err)
		if pool != nil {
			pool.Close()
		}
		return 1
	}
	defer pool.Close()

	chat, err := newChatFromEnv(os.Getenv, pgStore{pool: pool}, log.Printf)
	if err != nil {
		log.Printf("設定エラー: %v", err)
		return 1
	}
	predictions := newPredictionsFromEnv(os.Getenv, pgStore{pool: pool}, log.Printf)
	srv := &http.Server{
		Addr:              ":" + port(),
		Handler:           newFullServer(newCachedStore(pgStore{pool: pool}), newAuthenticator(os.Getenv, log.Printf), newRegistrants(os.Getenv, log.Printf), log.Printf, chat, predictions),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdown, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		_ = srv.Shutdown(shutdown)
	}()
	log.Printf("listening on %s", srv.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("サーバーが止まりました (%T)", err)
		return 1
	}
	<-stopped
	return 0
}

// newAuthenticator は、ログインの確認。未設定なら nil（インターフェースの nil を返す）。
// 公開鍵はここでは取りに行かない（最初のログインを確かめる要求まで取らないので、Google への接続がなくても起動できる）。
func newAuthenticator(get func(string) string, logf func(string, ...any)) authenticator {
	config := authFromEnv(get, logf)
	if config == nil {
		logf("ログインは未設定です（登録は 503）")
		return nil
	}
	verifier, err := auth.NewVerifier(*config, logf)
	if err != nil {
		logf("ログインの検証を無効にしました (%T)", err)
		return nil
	}
	return verifier
}

// newRegistrants は、材料と測定値を登録してよい人の一覧。ログに出すのは人数だけ。
func newRegistrants(get func(string) string, logf func(string, ...any)) registrants {
	allowed := parseRegistrants(get("MATERIAL_REGISTER_EMAILS"))
	if len(allowed) == 0 {
		logf("MATERIAL_REGISTER_EMAILS が未設定です（だれも登録できません）")
	} else {
		logf("登録できる人: %d 人", len(allowed))
	}
	return allowed
}

// healthcheckMain は、シェルも curl も無いイメージで使う死活確認。200 なら 0。
func healthcheckMain() int {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port() + "/health")
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
