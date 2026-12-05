package main

// api migrate の権限付与。環境変数 MIGRATE_APP_ROLE（任意）があるとき、migrate のあとに、API と画面の実行用のロールへ DML の権限を付ける。
//
//   - 付けるのは、現在のユーザー（migrate を流した人＝表の持ち主）が持ち主の、public の表と連番だけ。名指しで 1 つずつ付ける。
//     `GRANT … ON ALL TABLES IN SCHEMA public` は使わない。AlloyDB の public には、プラットフォームが持ち主の内部の表があり、
//     持ち主でない表への GRANT は permission denied で止まる（DocuNavi で踏んだ）。
//   - 表は SELECT・INSERT・UPDATE・DELETE、ビューは SELECT、連番は USAGE・SELECT。履歴の表 schema_migrations は、migrate の帳簿なので渡さない。
//     ビューは API が読む（計算で出す値。store.go）ので要る。ビューは持ち主の権限で中の表を読むため、app には表の権限は要らない。
//   - 以後に作る表（ビューを含む）と連番にも同じ権限が付くよう、ALTER DEFAULT PRIVILEGES も設定する（現在のユーザーが作るものだけに効く）。
//   - 何度流しても同じ結果になる。スキーマ public の USAGE と、DB への CONNECT は、api bootstrap が付ける。

import (
	"context"
	"fmt"
	"io"

	"github.com/jackc/pgx/v5"
)

// migrationHistoryTable は migrate の帳簿。ロールに渡さない。
const migrationHistoryTable = "schema_migrations"

// ownedRelations は、現在のユーザーが持ち主の public の関係（kinds は pg_class.relkind。r 表・p 分割表・v ビュー・m 実体化ビュー・S 連番）。履歴の表は含めない。
func ownedRelations(ctx context.Context, tx pgx.Tx, kinds []string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relowner = (SELECT oid FROM pg_roles WHERE rolname = current_user)
		  AND c.relkind::text = ANY($1::text[]) AND c.relname <> $2
		ORDER BY c.relname`, kinds, migrationHistoryTable)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// grantAppRole は、現在のユーザーが持ち主の表と連番に、role の権限を付ける（1 つのトランザクション）。
// role が無い・現在のユーザー自身のときは migrationError（メッセージは固定の説明だけ）。
func grantAppRole(ctx context.Context, url, role string, out io.Writer) error {
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	var exists, isSelf bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1::text), $1::text = current_user::text", role).Scan(&exists, &isSelf); err != nil {
		return err
	}
	if !exists {
		return &migrationError{"MIGRATE_APP_ROLE のロールがありません（先に api bootstrap を流してください）"}
	}
	if isSelf {
		return &migrationError{"MIGRATE_APP_ROLE は、migrate を流すユーザー自身にはできません"}
	}
	to := pgx.Identifier{role}.Sanitize()

	tables, err := ownedRelations(ctx, tx, []string{"r", "p"})
	if err != nil {
		return err
	}
	for _, name := range tables {
		if _, err := tx.Exec(ctx, fmt.Sprintf("GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE public.%s TO %s", pgx.Identifier{name}.Sanitize(), to)); err != nil {
			return err
		}
	}
	views, err := ownedRelations(ctx, tx, []string{"v", "m"})
	if err != nil {
		return err
	}
	for _, name := range views {
		if _, err := tx.Exec(ctx, fmt.Sprintf("GRANT SELECT ON TABLE public.%s TO %s", pgx.Identifier{name}.Sanitize(), to)); err != nil {
			return err
		}
	}
	sequences, err := ownedRelations(ctx, tx, []string{"S"})
	if err != nil {
		return err
	}
	for _, name := range sequences {
		if _, err := tx.Exec(ctx, fmt.Sprintf("GRANT USAGE, SELECT ON SEQUENCE public.%s TO %s", pgx.Identifier{name}.Sanitize(), to)); err != nil {
			return err
		}
	}
	for _, stmt := range []string{
		"ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO %s",
		"ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO %s",
	} {
		if _, err := tx.Exec(ctx, fmt.Sprintf(stmt, to)); err != nil {
			return err
		}
	}
	// 履歴の表が、既定の権限の後に作られていても、渡さない
	var history *string
	if err := tx.QueryRow(ctx, "SELECT to_regclass('public.'||$1)::text", migrationHistoryTable).Scan(&history); err != nil {
		return err
	}
	if history != nil {
		if _, err := tx.Exec(ctx, fmt.Sprintf("REVOKE ALL ON TABLE public.%s FROM %s", pgx.Identifier{migrationHistoryTable}.Sanitize(), to)); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Fprintf(out, "権限を付与: %s に、表 %d・ビュー %d・連番 %d（%s は除く）\n", role, len(tables), len(views), len(sequences), migrationHistoryTable)
	return nil
}
