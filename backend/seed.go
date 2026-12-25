package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// seedSQL は架空のサンプルデータ。id は 1 からの連番で、行どうしはその番号で指し合う。
//
//go:embed seed/seed.sql
var seedSQL string

// trainingSQL は、予測の学習データ（架空）。材料・養生・物性を名前で引くので、サンプルデータの後に入れる。
//
//go:embed seed/training.sql
var trainingSQL string

// seedParts は、api seed が順に入れる物。表のどれか 1 つでも行があれば、その物は入れない。
// 学習データを分けてあるのは、サンプルデータがもう入っている DB（本番）にも足せるようにするため。
var seedParts = []struct {
	name, sql string
	tables    []string
}{
	{"サンプルデータ", seedSQL, []string{
		"companies", "materials", "material_packages", "spec_items", "material_specs", "material_gradings",
		"mix_domains", "mix_types", "mixes", "mix_materials", "batches", "batch_materials",
		"curing_conditions", "curing_steps", "specimens", "properties", "domain_properties", "test_methods",
		"test_results", "batch_results",
		"insulation_types", "insulation_items", "insulation_type_items", "insulation_products", "insulation_values",
	}},
	{"学習データ", trainingSQL, []string{"training_mixes", "training_results"}},
}

const seedLockKey = 7_204_102

// requireDemoDataAllowed は、サンプルデータを入れてよい環境かの検査。拒否の文を返す（許すなら空）。
func requireDemoDataAllowed() string {
	if os.Getenv("DEMO_DATA") != "allow" {
		return "サンプルデータの投入は、DEMO_DATA=allow を渡した開発・テストの環境だけです。実行しませんでした。"
	}
	if strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV"))) == "production" {
		return "APP_ENV=production では、サンプルデータを入れません。"
	}
	return ""
}

var errAlreadySeeded = errors.New("すでにデータがあります")

// seedDatabase は、まだ行がない物だけを、1 つのトランザクションで入れる。返すのは、入れた物の名前。どれにも行があれば errAlreadySeeded。
func seedDatabase(ctx context.Context, conn *pgx.Conn) (added []string, err error) {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", int64(seedLockKey)); err != nil {
		return nil, err
	}
	for _, part := range seedParts {
		hasRows, err := anyRows(ctx, tx, part.tables)
		if err != nil {
			return nil, err
		}
		if hasRows {
			continue
		}
		// 失敗した投入は、取り消しても連番が進む。表は空なので、1 に戻してから入れる
		if _, err := tx.Exec(ctx, `
			SELECT setval(pg_get_serial_sequence(format('public.%I', table_name), column_name), 1, false)
			FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = ANY($1) AND column_default LIKE 'nextval(%'`, part.tables); err != nil {
			return nil, err
		}
		// 複数の文があるので、simple プロトコルで流す（同じトランザクションの中）
		if _, err := conn.PgConn().Exec(ctx, part.sql).ReadAll(); err != nil {
			return nil, err
		}
		added = append(added, part.name)
	}
	if len(added) == 0 {
		return nil, errAlreadySeeded
	}
	return added, tx.Commit(ctx)
}

// anyRows は、表のどれか 1 つでも行があるか。
func anyRows(ctx context.Context, tx pgx.Tx, tables []string) (bool, error) {
	for _, table := range tables {
		var hasRows bool
		err := tx.QueryRow(ctx, fmt.Sprintf("SELECT EXISTS (SELECT 1 FROM %s)", quoteIdent(table))).Scan(&hasRows)
		if err != nil || hasRows {
			return hasRows, err
		}
	}
	return false, nil
}

func seedMain(args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(os.Stderr, "使い方: api seed")
		return 2
	}
	if msg := requireDemoDataAllowed(); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
		return 1
	}
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		fmt.Println("失敗しました。DATABASE_URL が未設定です")
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		fmt.Printf("失敗しました（%T）。DB への接続でエラーです\n", err)
		return 1
	}
	defer conn.Close(ctx)
	added, err := seedDatabase(ctx, conn)
	switch {
	case errors.Is(err, errAlreadySeeded):
		fmt.Println("すでにデータがあるので、何も入れませんでした。")
		return 0
	case err != nil:
		// 接続の情報を含みうるので、エラーの本文は出さない
		fmt.Printf("失敗しました（%T）。何も入れていません（migrate を先に流したか確かめてください）\n", err)
		return 1
	}
	fmt.Println(strings.Join(added, "と") + "を入れました。")
	return 0
}
