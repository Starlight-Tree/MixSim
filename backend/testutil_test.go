package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	testDBTemplate = "mixsim_test_template"
	testDBPrefix   = "mixsim_test_"
)

var (
	templateOnce sync.Once
	templateErr  error
	dbCounter    int
	dbCounterMu  sync.Mutex
)

func adminURL(t *testing.T) string {
	t.Helper()
	u := os.Getenv("TEST_DATABASE_URL")
	if u == "" {
		t.Skip("TEST_DATABASE_URL が未設定です")
	}
	return u
}

// recreateDB は、使い捨てのサーバーのテスト用の DB だけを作り直す（guards_test.go）。
func recreateDB(ctx context.Context, admin *pgx.Conn, adminURL, name, template string) error {
	if err := assertDisposableTarget(adminURL, name); err != nil {
		return err
	}
	if _, err := admin.Exec(ctx, fmt.Sprintf(`DROP DATABASE IF EXISTS "%s" WITH (FORCE)`, name)); err != nil {
		return err
	}
	sql := fmt.Sprintf(`CREATE DATABASE "%s"`, name)
	if template != "" {
		sql += fmt.Sprintf(` TEMPLATE "%s"`, template)
	}
	_, err := admin.Exec(ctx, sql)
	return err
}

// buildTemplate は、マイグレーションと seed を流した雛形の DB を作る。
func buildTemplate(ctx context.Context, admin string) error {
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	if err := recreateDB(ctx, conn, admin, testDBTemplate, ""); err != nil {
		return err
	}
	url, err := urlWithDatabase(admin, testDBTemplate)
	if err != nil {
		return err
	}
	if code, err := applyMigrations(ctx, url, false, io.Discard); err != nil || code != 0 {
		return fmt.Errorf("マイグレーションに失敗しました（code %d）: %w", code, err)
	}
	seeded, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer seeded.Close(ctx)
	_, err = seedDatabase(ctx, seeded)
	return err
}

// newEmptyDB はテストごとの空の DB を作り、接続の URL を返す。終わりに消す。
func newEmptyDB(t *testing.T) string {
	t.Helper()
	return newDB(t, "")
}

// newSeededDB は、雛形を複製した DB を作る。
func newSeededDB(t *testing.T) string {
	t.Helper()
	admin := adminURL(t)
	templateOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		templateErr = buildTemplate(ctx, admin)
	})
	if templateErr != nil {
		t.Fatalf("雛形の DB を作れません: %v", templateErr)
	}
	return newDB(t, testDBTemplate)
}

func newDB(t *testing.T, template string) string {
	t.Helper()
	admin := adminURL(t)
	dbCounterMu.Lock()
	dbCounter++
	name := fmt.Sprintf("%s%d_%d", testDBPrefix, os.Getpid(), dbCounter)
	dbCounterMu.Unlock()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatalf("テスト用の DB サーバーに接続できません: %T", err)
	}
	if err := recreateDB(ctx, conn, admin, name, template); err != nil {
		conn.Close(ctx)
		t.Fatalf("テスト用の DB を作れません: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(ctx, fmt.Sprintf(`DROP DATABASE IF EXISTS "%s" WITH (FORCE)`, name))
		conn.Close(ctx)
	})
	url, err := urlWithDatabase(admin, name)
	if err != nil {
		t.Fatal(err)
	}
	return url
}

func connect(t *testing.T, url string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), url)
	if err != nil {
		t.Fatalf("接続できません: %T", err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}
