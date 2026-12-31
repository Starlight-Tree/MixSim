package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/fstest"
)

func TestGuardAllowsOnlyDisposableDatabases(t *testing.T) {
	ok := "postgresql://postgres@localhost:5432/postgres"
	if err := assertDisposableTarget(ok, "mixsim_test_1"); err != nil {
		t.Errorf("使い捨ての DB を拒んだ: %v", err)
	}
	for _, c := range []struct{ url, name string }{
		{"", "mixsim_test_1"},
		{"postgresql://mixsim:x@db:5432/mixsim", "mixsim_test_1"},
		{ok, "mixsim"},
		{ok, "postgres"},
		{ok, "mixsim_test_1; DROP DATABASE mixsim"},
		{ok + "?host=db", "mixsim_test_1"},
		{ok + "?database=mixsim", "mixsim_test_1"},
		{"host=localhost dbname=postgres", "mixsim_test_1"},
	} {
		if err := assertDisposableTarget(c.url, c.name); err == nil {
			t.Errorf("通してはいけない対象を通した: %q %q", c.url, c.name)
		} else if strings.Contains(err.Error(), ":x@") {
			t.Errorf("エラーにパスワードが出た: %v", err)
		}
	}
}

// 確認用のつもりの引数を打ち間違えても、適用しない。
func TestMigrateRejectsUnknownArguments(t *testing.T) {
	// 引数を調べる前に接続しないことも確かめるため、つながらない接続先にする
	t.Setenv("DATABASE_URL", "postgresql://nobody@127.0.0.1:1/none")
	for _, args := range [][]string{{"--dryrun"}, {"--help"}, {"--dry-run", "x"}} {
		if code := migrateMain(args); code != 2 {
			t.Errorf("migrate %v: 終了コード %d, want 2", args, code)
		}
	}
}

func TestSeedNeedsExplicitPermission(t *testing.T) {
	for _, c := range []struct {
		allow, env string
		ok         bool
	}{
		{"", "", false}, {"yes", "", false}, {"allow", "", true}, {"allow", "development", true},
		{"allow", "production", false}, {"allow", " Production ", false},
	} {
		t.Setenv("DEMO_DATA", c.allow)
		t.Setenv("APP_ENV", c.env)
		if got := requireDemoDataAllowed() == ""; got != c.ok {
			t.Errorf("DEMO_DATA=%q APP_ENV=%q: 許可 %v, want %v", c.allow, c.env, got, c.ok)
		}
	}
}

func TestMigrationFilesAreNumberedAndSafe(t *testing.T) {
	files, err := migrationFiles()
	if err != nil || len(files) == 0 || files[0].version != "0001" {
		t.Fatalf("マイグレーション = %v, %v", files, err)
	}
	original := migrationSource
	t.Cleanup(func() { migrationSource = original })
	for name, source := range map[string]fstest.MapFS{
		"欠番":     {"migrations/0002_x.sql": {Data: []byte("SELECT 1;")}},
		"同じ番号":   {"migrations/0001_a.sql": {Data: []byte("SELECT 1;")}, "migrations/0001_b.sql": {Data: []byte("SELECT 1;")}},
		"名前の規則外": {"migrations/first.sql": {Data: []byte("SELECT 1;")}},
	} {
		migrationSource = source
		var refused *migrationError
		if _, err := migrationFiles(); !errors.As(err, &refused) {
			t.Errorf("%s: 止まるはず: %v", name, err)
		}
	}
}

func TestMigrateTwiceAndDetectEdits(t *testing.T) {
	url := newEmptyDB(t)
	ctx := context.Background()
	for range 2 {
		if code, err := applyMigrations(ctx, url, false, io.Discard); err != nil || code != 0 {
			t.Fatalf("マイグレーション: code %d, %v", code, err)
		}
	}
	original := migrationSource
	t.Cleanup(func() { migrationSource = original })
	files, err := migrationFiles()
	if err != nil {
		t.Fatal(err)
	}
	edited := fstest.MapFS{}
	for _, f := range files {
		edited["migrations/"+f.name+".sql"] = &fstest.MapFile{Data: append([]byte("-- 書き換え\n"), f.sql...)}
	}
	migrationSource = edited
	var out strings.Builder
	if code, _ := applyMigrations(ctx, url, false, &out); code == 0 || !strings.Contains(out.String(), "書き換えられています") {
		t.Errorf("書き換えを見つけるはず: %s", out.String())
	}
}

// サンプルデータと学習データは、それぞれの表が空のときだけ入る。
func TestSeedFillsOnlyEmptyParts(t *testing.T) {
	url := newEmptyDB(t)
	ctx := context.Background()
	if code, err := applyMigrations(ctx, url, false, io.Discard); err != nil || code != 0 {
		t.Fatalf("マイグレーション: code %d, %v", code, err)
	}
	conn := connect(t, url)
	// 取り消した投入で連番が進んでいても、1 から入る
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO companies (name) VALUES ('x')"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if added, err := seedDatabase(ctx, conn); err != nil || strings.Join(added, "と") != "サンプルデータと学習データ" {
		t.Fatalf("seed: %v, %v", added, err)
	}
	var first, mixes int
	if err := conn.QueryRow(ctx, "SELECT min(id) FROM companies").Scan(&first); err != nil || first != 1 {
		t.Errorf("会社の最初の id = %d, %v", first, err)
	}
	if _, err := seedDatabase(ctx, conn); !errors.Is(err, errAlreadySeeded) {
		t.Errorf("2 回目は入れないはず: %v", err)
	}
	// 本番と同じ形（サンプルデータはあり、学習データの表だけが空）でも、学習データが入る
	if _, err := conn.Exec(ctx, "DELETE FROM training_results; DELETE FROM training_mixes"); err != nil {
		t.Fatal(err)
	}
	if added, err := seedDatabase(ctx, conn); err != nil || strings.Join(added, "と") != "学習データ" {
		t.Errorf("学習データだけの投入: %v, %v", added, err)
	}
	var trainingMixes, trainingResults int
	if err := conn.QueryRow(ctx, "SELECT (SELECT count(*) FROM training_mixes), (SELECT count(*) FROM training_results)").Scan(&trainingMixes, &trainingResults); err != nil ||
		trainingMixes != 42 || trainingResults != 42*2*2*3 {
		t.Errorf("学習データ = %d 配合・%d 個, %v", trainingMixes, trainingResults, err)
	}
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM mixes").Scan(&mixes); err != nil || mixes != 7 {
		t.Errorf("配合 = %d, %v", mixes, err)
	}
}
