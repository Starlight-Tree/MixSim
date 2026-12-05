package main

import (
	"errors"
	"strings"
	"testing"
)

// bootstrapAndMigrate は、bootstrap のあと、migrator として migrate を流す（MIGRATE_APP_ROLE は role。空なら付けない）。出力を返す。
func bootstrapAndMigrate(t *testing.T, cfg bootstrapConfig, role string, args ...string) (int, string) {
	t.Helper()
	t.Setenv("DATABASE_URL", cfg.migratorURL(t))
	t.Setenv("MIGRATE_APP_ROLE", role)
	var code int
	out := captureStdout(t, func() { code = migrateMain(args) })
	return code, out
}

func TestMigrateGrantsOnlyWhatTheAppRoleNeeds(t *testing.T) {
	cfg := newBootstrapConfig(t)
	ctx := t.Context()
	mustBootstrap(t, cfg)
	migrator := connect(t, cfg.migratorURL(t))
	// migrate より前に migrator が作っておく連番つきの表（serial は連番を別に持つ）
	if _, err := migrator.Exec(ctx, "CREATE TABLE public.serial_before (id serial PRIMARY KEY, v text)"); err != nil {
		t.Fatal(err)
	}

	code, out := bootstrapAndMigrate(t, cfg, cfg.app)
	if code != 0 {
		t.Fatalf("migrate: 終了コード %d\n%s", code, out)
	}
	if !strings.Contains(out, "権限を付与: "+cfg.app) {
		t.Errorf("権限の付与が出力に出るはず:\n%s", out)
	}
	if strings.Contains(out, cfg.migratorPassword) || strings.Contains(out, "postgres://") {
		t.Errorf("出力に接続の情報が出た:\n%s", out)
	}

	// 以後に作る表・連番にも付く（ALTER DEFAULT PRIVILEGES）
	if _, err := migrator.Exec(ctx, "CREATE TABLE public.serial_after (id serial PRIMARY KEY, v text)"); err != nil {
		t.Fatal(err)
	}

	app := connect(t, cfg.appURL(t))
	// 既存の表（0001 の表）と、migrate 前後の連番つきの表を、読み書きできる
	for _, stmt := range []string{
		"SELECT count(*) FROM public.companies",
		"INSERT INTO public.companies (name) VALUES ('権限の試験')",
		"UPDATE public.companies SET name = 'x' WHERE name = '権限の試験'",
		"DELETE FROM public.companies WHERE name = 'x'",
		"INSERT INTO public.serial_before (v) VALUES ('a')", // 連番の USAGE が要る
		"INSERT INTO public.serial_after (v) VALUES ('a')",
		"SELECT last_value FROM public.serial_before_id_seq", // 連番の SELECT
		// ビュー（API が読む計算値）
		"SELECT count(*) FROM public.package_kg_prices",
		"SELECT count(*) FROM public.material_grading_summary",
	} {
		if _, err := app.Exec(ctx, stmt); err != nil {
			t.Errorf("app が %q を流せない: %v", stmt, err)
		}
	}
	// 渡さない物: migrate の履歴・表の作成・表の削除・権限の変更
	for _, stmt := range []string{
		"SELECT 1 FROM public.schema_migrations",
		"DELETE FROM public.schema_migrations",
		"CREATE TABLE public.must_not_exist (id int)",
		"DROP TABLE public.serial_before",
		"TRUNCATE public.companies",
		"ALTER TABLE public.companies ADD COLUMN x int",
	} {
		if _, err := app.Exec(ctx, stmt); sqlState(err) != "42501" {
			t.Errorf("app が %q を流せてしまう（want 42501）: %v", stmt, err)
		}
	}

	// 履歴の表の権限は、以後の既定の権限に流れない（migrate をもう 1 度流しても同じ）
	if code, out := bootstrapAndMigrate(t, cfg, cfg.app); code != 0 {
		t.Fatalf("2 回目の migrate: 終了コード %d\n%s", code, out)
	}
	if _, err := app.Exec(ctx, "SELECT 1 FROM public.schema_migrations"); sqlState(err) != "42501" {
		t.Errorf("2 回目のあとも、履歴の表は読めないはず: %v", err)
	}
}

// AlloyDB の public には、プラットフォームが持ち主の内部の表がある。持ち主でない表への GRANT で止まらないこと。
func TestMigrateGrantSkipsTablesOwnedByOthers(t *testing.T) {
	cfg := newBootstrapConfig(t)
	ctx := t.Context()
	mustBootstrap(t, cfg)

	// 内部の表の代わり: 管理者（superuser）が持ち主の表・ビュー・連番を、public に置く
	platformURL, err := urlWithDatabase(cfg.adminURL, cfg.database)
	if err != nil {
		t.Fatal(err)
	}
	platform := connect(t, platformURL)
	for _, stmt := range []string{
		"CREATE TABLE public.platform_internal (id serial PRIMARY KEY)",
		"CREATE VIEW public.platform_view AS SELECT 1 AS one",
	} {
		if _, err := platform.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	code, out := bootstrapAndMigrate(t, cfg, cfg.app)
	if code != 0 {
		t.Fatalf("持ち主でない表があっても、migrate は成功するはず: 終了コード %d\n%s", code, out)
	}
	app := connect(t, cfg.appURL(t))
	if _, err := app.Exec(ctx, "SELECT count(*) FROM public.companies"); err != nil {
		t.Errorf("自分の表は読めるはず: %v", err)
	}
	for _, stmt := range []string{"SELECT 1 FROM public.platform_internal", "SELECT 1 FROM public.platform_view"} {
		if _, err := app.Exec(ctx, stmt); sqlState(err) != "42501" {
			t.Errorf("持ち主でない物には権限を付けないはず: %q: %v", stmt, err)
		}
	}
}

func TestMigrateWithoutAppRoleGrantsNothing(t *testing.T) {
	cfg := newBootstrapConfig(t)
	mustBootstrap(t, cfg)
	if code, out := bootstrapAndMigrate(t, cfg, ""); code != 0 || strings.Contains(out, "権限を付与") {
		t.Fatalf("MIGRATE_APP_ROLE が無いときは付けない: 終了コード %d\n%s", code, out)
	}
	app := connect(t, cfg.appURL(t))
	if _, err := app.Exec(t.Context(), "SELECT count(*) FROM public.companies"); sqlState(err) != "42501" {
		t.Errorf("権限は付かないはず: %v", err)
	}
	// 空白だけも「無い」と同じ
	if code, out := bootstrapAndMigrate(t, cfg, "  "); code != 0 || strings.Contains(out, "権限を付与") {
		t.Errorf("空白だけのときも付けない: 終了コード %d\n%s", code, out)
	}
}

func TestMigrateDryRunAndStatusDoNotGrant(t *testing.T) {
	cfg := newBootstrapConfig(t)
	mustBootstrap(t, cfg)
	for _, flag := range []string{"--dry-run", "--status"} {
		if code, out := bootstrapAndMigrate(t, cfg, cfg.app, flag); code != 0 || strings.Contains(out, "権限を付与") {
			t.Fatalf("migrate %s は権限を付けないはず: 終了コード %d\n%s", flag, code, out)
		}
	}
	conn := connect(t, cfg.migratorURL(t))
	var defaults int
	if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM pg_default_acl").Scan(&defaults); err != nil || defaults != 0 {
		t.Errorf("既定の権限が設定されている: %d, %v", defaults, err)
	}
}

func TestMigrateGrantRefusesBadRoles(t *testing.T) {
	cfg := newBootstrapConfig(t)
	mustBootstrap(t, cfg)
	conn := connect(t, cfg.migratorURL(t))
	for name, c := range map[string]struct{ role, want string }{
		"ロールが無い":   {"mixsim_test_no_such_role", "ロールがありません"},
		"自分自身":     {cfg.migrator, "自身にはできません"},
		"引用符を含む名前": {`x"; DROP TABLE companies; --`, "ロールがありません"},
	} {
		var out strings.Builder
		err := grantAppRole(t.Context(), cfg.migratorURL(t), c.role, &out)
		var refused *migrationError
		if !errors.As(err, &refused) || !strings.Contains(refused.msg, c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if strings.Contains(err.Error(), cfg.migratorPassword) {
			t.Errorf("%s: エラーにパスワードが出た", name)
		}
	}
	// 止まったあとも、表は無事
	var n int
	if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM information_schema.tables WHERE table_name = 'schema_migrations'").Scan(&n); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateReportsMissingAppRoleWithoutSecrets(t *testing.T) {
	cfg := newBootstrapConfig(t)
	mustBootstrap(t, cfg)
	code, out := bootstrapAndMigrate(t, cfg, "mixsim_test_no_such_role")
	if code != 1 || !strings.Contains(out, "MIGRATE_APP_ROLE のロールがありません") {
		t.Errorf("終了コード %d\n%s", code, out)
	}
	if strings.Contains(out, cfg.migratorPassword) || strings.Contains(out, "postgres://") {
		t.Errorf("出力に接続の情報が出た:\n%s", out)
	}
}
