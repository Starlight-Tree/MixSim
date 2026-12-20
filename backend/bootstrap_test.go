package main

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var bootstrapCounter atomic.Int32

// userURL は、adminURL と同じサーバーへ、別のユーザー・DB で繋ぐ URL。
func userURL(t *testing.T, adminURL, user, password, database string) string {
	t.Helper()
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal("URL を読めません")
	}
	u.User = url.UserPassword(user, password)
	u.Path = "/" + database
	u.RawPath = ""
	return u.String()
}

// captureStdout は、f が標準出力へ書いた内容を返す。
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	func() {
		defer func() { os.Stdout = original }()
		f()
	}()
	_ = w.Close()
	return <-done
}

// passwordMatches は、ロールに保存されたパスワードの検証値（SCRAM-SHA-256）が、password から作った物と一致するか。
// テスト用の DB は trust 認証（接続の試験ではパスワードを確かめられない）ので、保存された値を、サーバーと同じ計算で確かめる。
// 管理者（pg_authid を読める）の接続を渡す。
func passwordMatches(t *testing.T, super *pgx.Conn, role, password string) bool {
	t.Helper()
	var verifier string
	if err := super.QueryRow(t.Context(), "SELECT rolpassword FROM pg_authid WHERE rolname = $1", role).Scan(&verifier); err != nil {
		t.Fatalf("検証値を読めません: %T", err)
	}
	// SCRAM-SHA-256$<繰り返し>:<salt>$<StoredKey>:<ServerKey>
	parts := strings.Split(verifier, "$")
	if len(parts) != 3 || parts[0] != "SCRAM-SHA-256" {
		t.Fatalf("SCRAM の検証値ではありません（パスワードが平文・未設定の可能性）")
	}
	iterSalt := strings.SplitN(parts[1], ":", 2)
	keys := strings.SplitN(parts[2], ":", 2)
	iterations, err := strconv.Atoi(iterSalt[0])
	if err != nil || len(iterSalt) != 2 || len(keys) != 2 {
		t.Fatal("検証値の形が想定と違います")
	}
	salt, err1 := base64.StdEncoding.DecodeString(iterSalt[1])
	stored, err2 := base64.StdEncoding.DecodeString(keys[0])
	if err1 != nil || err2 != nil {
		t.Fatal("検証値の符号化が想定と違います")
	}
	salted, err := pbkdf2.Key(sha256.New, password, salt, iterations, sha256.Size)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, salted)
	mac.Write([]byte("Client Key"))
	clientKeyHash := sha256.Sum256(mac.Sum(nil))
	return hmac.Equal(clientKeyHash[:], stored)
}

func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// newBootstrapConfig は、テスト専用の名前（DB・ロール 2 つ）の設定を作り、終わりに、その DB とロールを消す。
// 消すのは、この関数が作った名前（mixsim_test_ で始まる）だけ。ロールは、サーバー全体の物なので、名前を毎回変える。
func newBootstrapConfig(t *testing.T, extraRoles ...string) bootstrapConfig {
	t.Helper()
	admin := adminURL(t)
	n := bootstrapCounter.Add(1)
	suffix := fmt.Sprintf("%d_%d", os.Getpid(), n)
	cfg := bootstrapConfig{
		adminURL:         admin,
		database:         "mixsim_test_boot_" + suffix,
		migrator:         "mixsim_test_mig_" + suffix,
		app:              "mixsim_test_app_" + suffix,
		migratorPassword: "migrator-pass-" + suffix,
		appPassword:      "app-pass-" + suffix,
	}
	if err := assertDisposableTarget(admin, cfg.database); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		conn, err := pgx.Connect(ctx, admin)
		if err != nil {
			t.Errorf("後片付けの接続: %T", err)
			return
		}
		defer conn.Close(ctx)
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+quoteIdent(cfg.database)+" WITH (FORCE)"); err != nil {
			t.Errorf("DB を消せません: %T", err)
		}
		for _, role := range append([]string{cfg.app, cfg.migrator}, extraRoles...) {
			if !strings.HasPrefix(role, "mixsim_test_") {
				t.Errorf("テスト用でないロールは消さない: %s", role)
				continue
			}
			if _, err := conn.Exec(ctx, "DROP ROLE IF EXISTS "+quoteIdent(role)); err != nil {
				t.Errorf("ロール %s を消せません: %T", role, err)
			}
		}
	})
	return cfg
}

func (c bootstrapConfig) migratorURL(t *testing.T) string {
	return userURL(t, c.adminURL, c.migrator, c.migratorPassword, c.database)
}

func (c bootstrapConfig) appURL(t *testing.T) string {
	return userURL(t, c.adminURL, c.app, c.appPassword, c.database)
}

func mustBootstrap(t *testing.T, cfg bootstrapConfig) string {
	t.Helper()
	var out strings.Builder
	if err := runBootstrap(t.Context(), cfg, &out); err != nil {
		t.Fatalf("bootstrap: %v\n%s", err, out.String())
	}
	return out.String()
}

func TestBootstrapConfigFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	full := map[string]string{"ADMIN_DATABASE_URL": "postgres://postgres:adminpw@127.0.0.1:5432/postgres", "MIGRATOR_PASSWORD": "m-pw", "APP_PASSWORD": "a-pw"}

	cfg, err := bootstrapConfigFromEnv(env(full))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.database != "mixsim" || cfg.migrator != "mixsim_migrator" || cfg.app != "mixsim_app" {
		t.Errorf("既定の名前 = %q %q %q", cfg.database, cfg.migrator, cfg.app)
	}
	if cfg.adminURL != full["ADMIN_DATABASE_URL"] || cfg.migratorPassword != "m-pw" || cfg.appPassword != "a-pw" {
		t.Errorf("値が読めていない: %+v", cfg)
	}

	// 名前は環境変数で変えられる（前後の空白は無視する）
	over := map[string]string{"BOOTSTRAP_DB_NAME": " other_db ", "BOOTSTRAP_MIGRATOR_ROLE": "other_mig", "BOOTSTRAP_APP_ROLE": "other_app"}
	for k, v := range full {
		over[k] = v
	}
	if cfg, err = bootstrapConfigFromEnv(env(over)); err != nil || cfg.database != "other_db" || cfg.migrator != "other_mig" || cfg.app != "other_app" {
		t.Errorf("名前の上書き: %+v, %v", cfg, err)
	}

	// 足りない変数は名前だけを挙げる（値は出さない）
	for _, name := range []string{"ADMIN_DATABASE_URL", "MIGRATOR_PASSWORD", "APP_PASSWORD"} {
		partial := map[string]string{}
		for k, v := range full {
			if k != name {
				partial[k] = v
			}
		}
		_, err := bootstrapConfigFromEnv(env(partial))
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s が無いときは、その名前を挙げて止まるはず: %v", name, err)
			continue
		}
		for _, v := range partial {
			if strings.Contains(err.Error(), v) {
				t.Errorf("エラーに値が出た: %v", err)
			}
		}
	}

	bad := []map[string]string{
		{"BOOTSTRAP_APP_ROLE": "mixsim_migrator"},      // 2 つのロールが同じ
		{"BOOTSTRAP_DB_NAME": strings.Repeat("a", 64)}, // 63 バイトを超える
		{"BOOTSTRAP_MIGRATOR_ROLE": "x\x00y"},          // NUL
		{"MIGRATOR_PASSWORD": "has\x00nul"},            // NUL
		{"APP_PASSWORD": "has\x00nul"},                 // NUL
	}
	for _, extra := range bad {
		m := map[string]string{}
		for k, v := range full {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		if _, err := bootstrapConfigFromEnv(env(m)); err == nil {
			t.Errorf("通してはいけない設定を通した: %v", extra)
		} else if strings.Contains(err.Error(), "has\x00nul") || strings.Contains(err.Error(), "adminpw") {
			t.Errorf("エラーに値が出た: %v", err)
		}
	}
}

func TestBootstrapMainReportsWithoutSecrets(t *testing.T) {
	t.Setenv("ADMIN_DATABASE_URL", "")
	t.Setenv("MIGRATOR_PASSWORD", "")
	t.Setenv("APP_PASSWORD", "")
	if code := bootstrapMain([]string{"--now"}); code != 2 {
		t.Errorf("余計な引数: 終了コード %d, want 2", code)
	}
	var code int
	out := captureStdout(t, func() { code = bootstrapMain(nil) })
	if code != 1 || !strings.Contains(out, "ADMIN_DATABASE_URL") || !strings.Contains(out, "MIGRATOR_PASSWORD") || !strings.Contains(out, "APP_PASSWORD") {
		t.Errorf("未設定: 終了コード %d, 出力 %q", code, out)
	}

	// 繋がらない接続先。出力に、パスワード・接続文字列・ホスト名が出ないこと
	t.Setenv("ADMIN_DATABASE_URL", "postgres://postgres:adminpw-secret@127.0.0.1:1/postgres?sslmode=disable&connect_timeout=1")
	t.Setenv("MIGRATOR_PASSWORD", "migrator-pw-secret")
	t.Setenv("APP_PASSWORD", "app-pw-secret")
	out = captureStdout(t, func() { code = bootstrapMain(nil) })
	if code != 1 || !strings.Contains(out, "失敗しました") {
		t.Errorf("繋がらない接続先: 終了コード %d, 出力 %q", code, out)
	}
	for _, secret := range []string{"adminpw-secret", "migrator-pw-secret", "app-pw-secret", "postgres://", "127.0.0.1"} {
		if strings.Contains(out, secret) {
			t.Errorf("出力に %q が出た: %s", secret, out)
		}
	}
}

func TestBootstrapIsIdempotent(t *testing.T) {
	cfg := newBootstrapConfig(t)
	ctx := t.Context()

	first := mustBootstrap(t, cfg)
	for _, want := range []string{"ロール " + cfg.migrator + ": 作りました", "ロール " + cfg.app + ": 作りました", "DB " + cfg.database + ": 作りました"} {
		if !strings.Contains(first, want) {
			t.Errorf("1 回目の出力に %q が無い:\n%s", want, first)
		}
	}
	second := mustBootstrap(t, cfg)
	for _, want := range []string{"ロール " + cfg.migrator + ": あるので", "ロール " + cfg.app + ": あるので", "DB " + cfg.database + ": あります"} {
		if !strings.Contains(second, want) {
			t.Errorf("2 回目の出力に %q が無い:\n%s", want, second)
		}
	}
	third := mustBootstrap(t, cfg)
	if !strings.Contains(third, "すべて期待どおり") {
		t.Errorf("3 回目も確認が通るはず:\n%s", third)
	}

	// 結果: パスワードは指定のとおり。両方のロールが DB に入れる。持ち主は migrator
	super := connect(t, cfg.adminURL)
	if !passwordMatches(t, super, cfg.migrator, cfg.migratorPassword) || !passwordMatches(t, super, cfg.app, cfg.appPassword) {
		t.Error("パスワードが、指定のとおりに保存されていない")
	}
	migrator := connect(t, cfg.migratorURL(t))
	app := connect(t, cfg.appURL(t))
	var owner string
	if err := migrator.QueryRow(ctx, "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = current_database()").Scan(&owner); err != nil || owner != cfg.migrator {
		t.Errorf("DB の持ち主 = %q, %v", owner, err)
	}
	// migrator は表を作れる。app は作れない（DML だけ）
	if _, err := migrator.Exec(ctx, "CREATE TABLE public.boot_probe (id int)"); err != nil {
		t.Errorf("migrator が表を作れない: %v", err)
	}
	if _, err := app.Exec(ctx, "CREATE TABLE public.app_must_not_create (id int)"); sqlState(err) != "42501" {
		t.Errorf("app が表を作れてしまう（want 42501）: %v", err)
	}
	// 表の権限は bootstrap では付けない（migrate の MIGRATE_APP_ROLE が付ける）
	if _, err := app.Exec(ctx, "SELECT 1 FROM public.boot_probe"); sqlState(err) != "42501" {
		t.Errorf("表の権限は、migrate まで付かないはず: %v", err)
	}
}

func TestBootstrapUpdatesPasswordsOfExistingRoles(t *testing.T) {
	cfg := newBootstrapConfig(t)
	super := connect(t, cfg.adminURL)
	mustBootstrap(t, cfg)
	oldMigrator, oldApp := cfg.migratorPassword, cfg.appPassword
	if !passwordMatches(t, super, cfg.migrator, oldMigrator) || !passwordMatches(t, super, cfg.app, oldApp) {
		t.Fatal("作ったときのパスワードが、保存された値と合わない")
	}

	cfg.appPassword = "new-app-pass-é日本'\"\\$;--"
	cfg.migratorPassword = "new-mig-pass"
	mustBootstrap(t, cfg)

	// 新しいパスワードに変わっている。古いパスワードでは、もう合わない
	if !passwordMatches(t, super, cfg.migrator, cfg.migratorPassword) || !passwordMatches(t, super, cfg.app, cfg.appPassword) {
		t.Error("更新したパスワードが、保存された値と合わない")
	}
	if passwordMatches(t, super, cfg.migrator, oldMigrator) || passwordMatches(t, super, cfg.app, oldApp) {
		t.Error("古いパスワードが、まだ合ってしまう")
	}
	connect(t, cfg.appURL(t))
	connect(t, cfg.migratorURL(t))
}

func TestBootstrapQuotesAwkwardPasswords(t *testing.T) {
	cfg := newBootstrapConfig(t)
	cfg.migratorPassword = `a'b"c\d$e;--f%s%I`
	cfg.appPassword = `'; DROP ROLE postgres; --`
	super := connect(t, cfg.adminURL)
	mustBootstrap(t, cfg)
	// 引用符・バックスラッシュ・format() の指定子を含んでも、書いたとおりのパスワードになる
	if !passwordMatches(t, super, cfg.migrator, cfg.migratorPassword) || !passwordMatches(t, super, cfg.app, cfg.appPassword) {
		t.Error("パスワードが、書いたとおりに保存されていない")
	}
	connect(t, cfg.migratorURL(t))
	connect(t, cfg.appURL(t))
}

func TestBootstrapMovesDatabaseOwnerToMigrator(t *testing.T) {
	cfg := newBootstrapConfig(t)
	ctx := t.Context()
	// 先に別の持ち主（管理者）で DB だけがあるとき
	admin := connect(t, cfg.adminURL)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+quoteIdent(cfg.database)); err != nil {
		t.Fatalf("DB を作れません: %v", err)
	}
	out := mustBootstrap(t, cfg)
	if !strings.Contains(out, "持ち主を "+cfg.migrator+" に移しました") {
		t.Errorf("持ち主を移すはず:\n%s", out)
	}
	var owner string
	if err := admin.QueryRow(ctx, "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = $1", cfg.database).Scan(&owner); err != nil || owner != cfg.migrator {
		t.Errorf("持ち主 = %q, %v", owner, err)
	}
}

// AlloyDB の postgres は superuser ではない（CREATEROLE・CREATEDB だけ）。同じ立場の管理者でも、流せること。
func TestBootstrapAsNonSuperuserAdmin(t *testing.T) {
	adminRole := fmt.Sprintf("mixsim_test_adm_%d_%d", os.Getpid(), bootstrapCounter.Add(1))
	cfg := newBootstrapConfig(t, adminRole)
	ctx := t.Context()
	super := connect(t, cfg.adminURL)
	const adminPassword = "admin-pass-for-test"
	if _, err := super.Exec(ctx, "CREATE ROLE "+quoteIdent(adminRole)+" WITH LOGIN CREATEROLE CREATEDB PASSWORD '"+adminPassword+"'"); err != nil {
		t.Fatalf("管理者のロールを作れません: %v", err)
	}
	cfg.adminURL = userURL(t, cfg.adminURL, adminRole, adminPassword, "postgres")
	var isSuper bool
	if err := connect(t, cfg.adminURL).QueryRow(ctx, "SELECT rolsuper FROM pg_roles WHERE rolname = current_user").Scan(&isSuper); err != nil || isSuper {
		t.Fatalf("試験の管理者が superuser になっている: %v, %v", isSuper, err)
	}

	mustBootstrap(t, cfg)
	out := mustBootstrap(t, cfg) // 2 回目
	if !strings.Contains(out, "すべて期待どおり") {
		t.Errorf("確認が通るはず:\n%s", out)
	}
	connect(t, cfg.migratorURL(t))
	connect(t, cfg.appURL(t))
}

// 同じインスタンスにいる、ほかのアプリのユーザーは、DB につなげない。
func TestBootstrapClosesDatabaseToOtherRoles(t *testing.T) {
	other := fmt.Sprintf("mixsim_test_other_%d_%d", os.Getpid(), bootstrapCounter.Add(1))
	cfg := newBootstrapConfig(t, other)
	ctx := t.Context()
	super := connect(t, cfg.adminURL)
	if _, err := super.Exec(ctx, "CREATE ROLE "+quoteIdent(other)+" WITH LOGIN PASSWORD 'x'"); err != nil {
		t.Fatal(err)
	}

	mustBootstrap(t, cfg)

	conn, err := pgx.Connect(ctx, userURL(t, cfg.adminURL, other, "x", cfg.database))
	if err == nil {
		conn.Close(ctx)
	}
	if sqlState(err) != "42501" {
		t.Errorf("ほかのロールが DB につなげる（want 42501）: %v", err)
	}
	connect(t, cfg.migratorURL(t))
	connect(t, cfg.appURL(t))
}

func TestBootstrapStopsOnExtraRoleAttributes(t *testing.T) {
	cfg := newBootstrapConfig(t)
	ctx := t.Context()
	// 余計な属性（CREATEROLE）のある app が先にいるとき。bootstrap は属性を足しも消しもせず、確認で止まる
	admin := connect(t, cfg.adminURL)
	if _, err := admin.Exec(ctx, "CREATE ROLE "+quoteIdent(cfg.app)+" WITH LOGIN CREATEROLE PASSWORD 'x'"); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err := runBootstrap(ctx, cfg, &out)
	var refused *migrationError
	if !errors.As(err, &refused) {
		t.Fatalf("確認で止まるはず: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "確認で不一致: ロール "+cfg.app+" に、余計な属性") {
		t.Errorf("不一致の説明が出るはず:\n%s", out.String())
	}
}

func TestBootstrapOutputHasNoSecrets(t *testing.T) {
	cfg := newBootstrapConfig(t)
	for range 2 {
		out := mustBootstrap(t, cfg)
		for _, secret := range []string{cfg.migratorPassword, cfg.appPassword, "postgres://", "postgresql://", "@test-db"} {
			if strings.Contains(out, secret) {
				t.Errorf("出力に %q が出た:\n%s", secret, out)
			}
		}
	}

	// 途中で止まるときも、型と SQLSTATE だけ（サーバーのエラーの本文・パスワードは出さない）
	failing := bootstrapConfig{
		adminURL: userURL(t, cfg.adminURL, "no_such_user", "wrong-secret", "postgres"),
		database: cfg.database, migrator: cfg.migrator, app: cfg.app,
		migratorPassword: "m-secret", appPassword: "a-secret",
	}
	err := runBootstrap(t.Context(), failing, io.Discard)
	var se *bootstrapStepError
	if !errors.As(err, &se) {
		t.Fatalf("手順のエラーで止まるはず: %v", err)
	}
	shown := se.Error() + " " + se.detail()
	for _, secret := range []string{"wrong-secret", "m-secret", "a-secret", "no_such_user", "postgres://"} {
		if strings.Contains(shown, secret) {
			t.Errorf("手順のエラーに %q が出た: %s", secret, shown)
		}
	}
	if !strings.Contains(se.detail(), "SQLSTATE 28") {
		t.Errorf("認証の失敗の SQLSTATE が出るはず: %s", se.detail())
	}
}
