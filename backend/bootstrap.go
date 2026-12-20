package main

// api bootstrap: 管理者の接続で、DB とロールを冪等に整える（本番の AlloyDB の最初の 1 回。何度流しても同じ結果になる）。
//
//	環境変数  ADMIN_DATABASE_URL  管理者（postgres）の接続。DB は postgres など、どれでもよい（必須）
//	          MIGRATOR_PASSWORD   mixsim_migrator のパスワード（必須）
//	          APP_PASSWORD        mixsim_app のパスワード（必須）
//	          BOOTSTRAP_DB_NAME・BOOTSTRAP_MIGRATOR_ROLE・BOOTSTRAP_APP_ROLE  名前を変えるとき（既定は mixsim・mixsim_migrator・mixsim_app）
//
//   - ロール 2 つ: LOGIN。なければ作り、あればパスワードだけ更新する（権限の属性は足さない。余計な属性があれば、最後の確認で止まる）
//   - DB: なければ、持ち主を mixsim_migrator にして作る。あって持ち主が違うときは、持ち主を移す
//   - mixsim_app: DB への CONNECT と、スキーマ public の USAGE だけ（表の権限は api migrate の MIGRATE_APP_ROLE が付ける）
//   - mixsim_migrator: DB の持ち主。スキーマ public の持ち主の権限（USAGE・CREATE）を持つ
//   - ほかのロール: DB につなげない（PUBLIC の CONNECT を外す。同じインスタンスに、ほかのアプリのロールがいる）
//   - 管理者が本物の superuser でなくても動く（AlloyDB の postgres は superuser ではない）。そのため、DB の持ち主にする前に、
//     管理者が migrator に SET ROLE できるようにし、DB の中の権限の付与は、持ち主（migrator）として流す
//   - 出力に、パスワード・接続文字列・サーバーのエラーの本文は出さない（手順の名前・エラーの型・SQLSTATE だけ）

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	defaultBootstrapDB       = "mixsim"
	defaultBootstrapMigrator = "mixsim_migrator"
	defaultBootstrapApp      = "mixsim_app"
)

type bootstrapConfig struct {
	adminURL                      string
	database, migrator, app       string
	migratorPassword, appPassword string
}

// bootstrapConfigFromEnv は環境変数から設定を読む。足りないときは、変数の名前だけを挙げる（値は出さない）。
func bootstrapConfigFromEnv(get func(string) string) (bootstrapConfig, error) {
	cfg := bootstrapConfig{
		adminURL:         get("ADMIN_DATABASE_URL"),
		migratorPassword: get("MIGRATOR_PASSWORD"),
		appPassword:      get("APP_PASSWORD"),
		database:         orDefault(get("BOOTSTRAP_DB_NAME"), defaultBootstrapDB),
		migrator:         orDefault(get("BOOTSTRAP_MIGRATOR_ROLE"), defaultBootstrapMigrator),
		app:              orDefault(get("BOOTSTRAP_APP_ROLE"), defaultBootstrapApp),
	}
	var missing []string
	for _, v := range []struct{ name, value string }{
		{"ADMIN_DATABASE_URL", cfg.adminURL}, {"MIGRATOR_PASSWORD", cfg.migratorPassword}, {"APP_PASSWORD", cfg.appPassword},
	} {
		if v.value == "" {
			missing = append(missing, v.name)
		}
	}
	if len(missing) > 0 {
		return cfg, &migrationError{"未設定の環境変数があります: " + strings.Join(missing, ", ")}
	}
	if cfg.migrator == cfg.app {
		return cfg, &migrationError{"migrator と app のロール名は、別にしてください"}
	}
	for _, name := range []string{cfg.database, cfg.migrator, cfg.app} {
		if len(name) > 63 || strings.ContainsRune(name, 0) {
			return cfg, &migrationError{"DB 名・ロール名は 63 バイト以内にしてください"}
		}
	}
	if strings.ContainsRune(cfg.migratorPassword, 0) || strings.ContainsRune(cfg.appPassword, 0) {
		return cfg, &migrationError{"パスワードに NUL は使えません"}
	}
	return cfg, nil
}

func orDefault(v, def string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return def
}

// bootstrapStepError は、どの手順で止まったか。メッセージは手順の名前だけ（サーバーのエラーの本文・接続の情報は持たない）。
type bootstrapStepError struct {
	step string
	err  error
}

func (e *bootstrapStepError) Error() string { return "手順「" + e.step + "」で止まりました" }
func (e *bootstrapStepError) Unwrap() error { return e.err }

// detail は、エラーの型と（あれば）SQLSTATE。本文は含まない。
func (e *bootstrapStepError) detail() string {
	var pgErr *pgconn.PgError
	if errors.As(e.err, &pgErr) {
		return fmt.Sprintf("%T, SQLSTATE %s", e.err, pgErr.Code)
	}
	return fmt.Sprintf("%T", e.err)
}

func atStep(name string, err error) error {
	if err == nil {
		return nil
	}
	return &bootstrapStepError{step: name, err: err}
}

func quoteIdent(name string) string { return pgx.Identifier{name}.Sanitize() }

// formatSQL は、サーバーの format() で、識別子（%I）と文字列（%L）を引用した文を作る。パスワードの引用を自前で書かないため。
func formatSQL(ctx context.Context, conn *pgx.Conn, template string, args ...any) (string, error) {
	// template と args は、format() の引数（可変長）
	params := append([]any{template}, args...)
	holders := make([]string, len(params))
	for i := range params {
		holders[i] = fmt.Sprintf("$%d::text", i+1)
	}
	var stmt string
	err := conn.QueryRow(ctx, "SELECT format("+strings.Join(holders, ", ")+")", params...).Scan(&stmt)
	return stmt, err
}

func execFormatted(ctx context.Context, conn *pgx.Conn, template string, args ...any) error {
	stmt, err := formatSQL(ctx, conn, template, args...)
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, stmt)
	return err
}

// ensureLoginRole は、ロールを LOGIN で作る（あれば、LOGIN とパスワードを更新する）。作ったなら true。
func ensureLoginRole(ctx context.Context, conn *pgx.Conn, name, password string) (bool, error) {
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)", name).Scan(&exists); err != nil {
		return false, err
	}
	if exists {
		return false, execFormatted(ctx, conn, "ALTER ROLE %I WITH LOGIN PASSWORD %L", name, password)
	}
	return true, execFormatted(ctx, conn, "CREATE ROLE %I WITH LOGIN PASSWORD %L", name, password)
}

// ensureCanSetRole は、現在のユーザーが role に SET ROLE できるようにする（DB の持ち主にするのに要る。PostgreSQL 16 以降）。
// superuser は元から出来る。AlloyDB の postgres は、ロールを作ると ADMIN は得るが SET は得ないので、足す。
func ensureCanSetRole(ctx context.Context, conn *pgx.Conn, role string) error {
	var can bool
	if err := conn.QueryRow(ctx, "SELECT pg_has_role(current_user, $1::name, 'SET')", role).Scan(&can); err != nil || can {
		return err
	}
	return execFormatted(ctx, conn, "GRANT %I TO CURRENT_USER WITH SET TRUE", role)
}

// connectDatabase は、adminURL の接続先のまま、DB だけを変えて接続する（URL の文字列を組み替えない。問い合わせ部の database に負けない）。
func connectDatabase(ctx context.Context, adminURL, database string) (*pgx.Conn, error) {
	config, err := pgx.ParseConfig(adminURL)
	if err != nil {
		return nil, err
	}
	if database != "" {
		config.Database = database
	}
	return pgx.ConnectConfig(ctx, config)
}

// runBootstrap は、整える本体。out には、手順の結果だけを書く。
func runBootstrap(ctx context.Context, cfg bootstrapConfig, out io.Writer) error {
	admin, err := connectDatabase(ctx, cfg.adminURL, "")
	if err != nil {
		return atStep("管理者として接続", err)
	}
	defer admin.Close(context.WithoutCancel(ctx))

	// 1. ロール（クラスター全体の物）
	for _, r := range []struct{ name, password string }{{cfg.migrator, cfg.migratorPassword}, {cfg.app, cfg.appPassword}} {
		created, err := ensureLoginRole(ctx, admin, r.name, r.password)
		if err != nil {
			return atStep("ロール "+r.name, err)
		}
		if created {
			fmt.Fprintf(out, "ロール %s: 作りました（LOGIN・パスワードを設定）\n", r.name)
		} else {
			fmt.Fprintf(out, "ロール %s: あるので、パスワードを更新しました\n", r.name)
		}
	}

	// 2. DB（持ち主は migrator）
	if err := atStep("migrator への SET ROLE の権限", ensureCanSetRole(ctx, admin, cfg.migrator)); err != nil {
		return err
	}
	var owner *string
	if err := admin.QueryRow(ctx, "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = $1", cfg.database).Scan(&owner); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return atStep("DB "+cfg.database+" の確認", err)
	}
	switch {
	case owner == nil:
		if err := atStep("DB "+cfg.database+" の作成", execFormatted(ctx, admin, "CREATE DATABASE %I OWNER %I", cfg.database, cfg.migrator)); err != nil {
			return err
		}
		fmt.Fprintf(out, "DB %s: 作りました（持ち主 %s）\n", cfg.database, cfg.migrator)
	case *owner != cfg.migrator:
		if err := atStep("DB "+cfg.database+" の持ち主の変更", execFormatted(ctx, admin, "ALTER DATABASE %I OWNER TO %I", cfg.database, cfg.migrator)); err != nil {
			return err
		}
		fmt.Fprintf(out, "DB %s: あるので、持ち主を %s に移しました\n", cfg.database, cfg.migrator)
	default:
		fmt.Fprintf(out, "DB %s: あります（持ち主 %s）\n", cfg.database, cfg.migrator)
	}

	// 3. DB の中の権限。DB の持ち主（migrator）として流す
	target, err := connectDatabase(ctx, cfg.adminURL, cfg.database)
	if err != nil {
		return atStep("DB "+cfg.database+" への接続", err)
	}
	defer target.Close(context.WithoutCancel(ctx))
	if err := atStep("スキーマ public の持ち主", ensurePublicSchemaOwner(ctx, target, cfg.migrator)); err != nil {
		return err
	}
	if err := atStep("権限の付与", grantInDatabase(ctx, target, cfg)); err != nil {
		return err
	}
	fmt.Fprintf(out, "権限: %s に CONNECT（DB）と USAGE（スキーマ public）。%s にスキーマ public の持ち主の権限。ほかのロールは DB につなげない\n", cfg.app, cfg.migrator)

	// 4. 結果の確認（付けた権限が、本当に効いているか）
	problems, err := checkBootstrap(ctx, target, cfg)
	if err != nil {
		return atStep("結果の確認", err)
	}
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintln(out, "確認で不一致: "+p)
		}
		return &migrationError{"結果の確認で、期待と違う点があります（上の「確認で不一致」を直してから、もう 1 度流してください）"}
	}
	fmt.Fprintln(out, "確認: ロールの属性・持ち主・権限は、すべて期待どおりです")
	return nil
}

// ensurePublicSchemaOwner は、スキーマ public の持ち主を、migrator（または、DB の持ち主を指す pg_database_owner）にする。
// PostgreSQL 15 以降の新しい DB は、pg_database_owner のままなので、何もしない。
func ensurePublicSchemaOwner(ctx context.Context, conn *pgx.Conn, migrator string) error {
	var owner string
	if err := conn.QueryRow(ctx, "SELECT pg_get_userbyid(nspowner) FROM pg_namespace WHERE nspname = 'public'").Scan(&owner); err != nil {
		return err
	}
	if owner == migrator || owner == "pg_database_owner" {
		return nil
	}
	return execFormatted(ctx, conn, "ALTER SCHEMA public OWNER TO %I", migrator)
}

// grantInDatabase は、migrator として、app に CONNECT と USAGE を付け、PUBLIC の CONNECT を外す（DB とスキーマの持ち主だけができる）。
func grantInDatabase(ctx context.Context, conn *pgx.Conn, cfg bootstrapConfig) (err error) {
	if _, err := conn.Exec(ctx, "SET ROLE "+quoteIdent(cfg.migrator)); err != nil {
		return err
	}
	defer func() {
		if _, resetErr := conn.Exec(context.WithoutCancel(ctx), "RESET ROLE"); err == nil {
			err = resetErr
		}
	}()
	if _, err := conn.Exec(ctx, "GRANT CONNECT ON DATABASE "+quoteIdent(cfg.database)+" TO "+quoteIdent(cfg.app)); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, "REVOKE CONNECT ON DATABASE "+quoteIdent(cfg.database)+" FROM PUBLIC"); err != nil {
		return err
	}
	_, err = conn.Exec(ctx, "GRANT USAGE ON SCHEMA public TO "+quoteIdent(cfg.app))
	return err
}

// checkBootstrap は、整えた結果の確認。期待と違う点の説明（固定の文）を返す。
func checkBootstrap(ctx context.Context, conn *pgx.Conn, cfg bootstrapConfig) ([]string, error) {
	var problems []string
	for _, name := range []string{cfg.migrator, cfg.app} {
		var login, privileged bool
		if err := conn.QueryRow(ctx, `
			SELECT rolcanlogin, rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls
			FROM pg_roles WHERE rolname = $1`, name).Scan(&login, &privileged); err != nil {
			return nil, err
		}
		if !login {
			problems = append(problems, "ロール "+name+" が LOGIN できません")
		}
		if privileged {
			problems = append(problems, "ロール "+name+" に、余計な属性（SUPERUSER・CREATEROLE・CREATEDB・REPLICATION・BYPASSRLS のどれか）があります")
		}
	}
	checks := []struct {
		problem string
		query   string
		args    []any
	}{
		{"DB " + cfg.database + " の持ち主が " + cfg.migrator + " ではありません",
			"SELECT pg_get_userbyid(datdba) = $1 FROM pg_database WHERE datname = current_database()", []any{cfg.migrator}},
		{cfg.migrator + " がスキーマ public に CREATE できません",
			"SELECT has_schema_privilege($1::name, 'public', 'CREATE')", []any{cfg.migrator}},
		{cfg.app + " が DB に CONNECT できません",
			"SELECT has_database_privilege($1::name, current_database(), 'CONNECT')", []any{cfg.app}},
		{"DB " + cfg.database + " に、どのロールもつなげてしまいます（PUBLIC の CONNECT を外してください）",
			"SELECT NOT EXISTS (SELECT 1 FROM pg_database d, aclexplode(coalesce(d.datacl, acldefault('d', d.datdba))) a " +
				"WHERE d.datname = current_database() AND a.grantee = 0 AND a.privilege_type = 'CONNECT')", nil},
		{cfg.app + " がスキーマ public を使えません（USAGE がありません）",
			"SELECT has_schema_privilege($1::name, 'public', 'USAGE')", []any{cfg.app}},
		{cfg.app + " がスキーマ public に表を作れてしまいます（CREATE を外してください）",
			"SELECT NOT has_schema_privilege($1::name, 'public', 'CREATE')", []any{cfg.app}},
	}
	for _, c := range checks {
		var ok bool
		if err := conn.QueryRow(ctx, c.query, c.args...).Scan(&ok); err != nil {
			return nil, err
		}
		if !ok {
			problems = append(problems, c.problem)
		}
	}
	return problems, nil
}

func bootstrapMain(args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "使い方: api bootstrap（設定はすべて環境変数: ADMIN_DATABASE_URL・MIGRATOR_PASSWORD・APP_PASSWORD）")
		return 2
	}
	cfg, err := bootstrapConfigFromEnv(os.Getenv)
	if err != nil {
		fmt.Printf("失敗しました。%s\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := runBootstrap(ctx, cfg, os.Stdout); err != nil {
		var me *migrationError
		var se *bootstrapStepError
		switch {
		case errors.As(err, &me):
			fmt.Printf("失敗しました。%s\n", me.msg)
		case errors.As(err, &se):
			// 接続情報・パスワードを含みうるので、エラーの本文は出さず、型と SQLSTATE だけ出す
			fmt.Printf("失敗しました。%s（%s）\n", se, se.detail())
		default:
			fmt.Printf("失敗しました（%T）\n", err)
		}
		return 1
	}
	return 0
}
