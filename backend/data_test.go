package main

// サンプルデータのつじつまと、スキーマが拒むべき登録。

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSampleDataIsConsistent(t *testing.T) {
	checkDataIsConsistent(t, connect(t, newSeededDB(t)))
}

// checkDataIsConsistent は、配合・練混ぜ・測定のつじつま（画面から登録した記録にも使う。measurements_test.go）。
func checkDataIsConsistent(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	// どれも「違反の行の数」を返す。0 が正しい
	checks := map[string]string{
		"単位量は配合の比率と合う（計量の丸めの分まで）": `
			SELECT count(*) FROM mix_materials mm
			JOIN mix_unit_amounts u USING (mix_id, material_id)
			JOIN LATERAL (
				SELECT mm2.ratio, u2.unit_kg_per_m3 FROM mix_materials mm2
				JOIN mix_unit_amounts u2 USING (mix_id, material_id)
				JOIN materials m2 ON m2.id = mm2.material_id
				WHERE mm2.mix_id = mm.mix_id AND m2.category = 'セメント') c ON true
			WHERE u.unit_kg_per_m3 IS NULL
			   OR abs(u.unit_kg_per_m3 - c.unit_kg_per_m3 * mm.ratio / c.ratio) > 0.05`,
		"練混ぜの材料は配合の材料と同じ": `
			SELECT count(*) FROM (
				SELECT b.id AS batch_id, mm.material_id FROM batches b JOIN mix_materials mm ON mm.mix_id = b.mix_id) a
			FULL JOIN batch_materials bm USING (batch_id, material_id)
			WHERE a.batch_id IS NULL OR bm.batch_id IS NULL`,
		"計量値は kg に換算できる": `SELECT count(*) FROM batch_material_masses WHERE mass_kg IS NULL`,
		"質量の合計 ÷ 単位容積質量が、練り上がりの体積（差 0.05 L 未満）": `
			SELECT count(*) FROM batches b
			JOIN batch_results r ON r.batch_id = b.id
			JOIN test_methods t ON t.id = r.test_method_id JOIN properties p ON p.id = t.property_id AND p.name = '単位容積質量'
			WHERE abs((SELECT sum(mass_kg) FROM batch_material_masses x WHERE x.batch_id = b.id) / r.value - b.fresh_volume_l) >= 0.05`,
		"吸水分は軽量骨材のない配合では 0": `
			SELECT count(*) FROM batches b WHERE b.absorbed_water_kg > 0 AND NOT EXISTS (
				SELECT 1 FROM mix_materials mm JOIN materials m ON m.id = mm.material_id
				WHERE mm.mix_id = b.mix_id AND m.category = '軽量骨材')`,
		"供試体の形は項目に合う（円柱: 圧縮強度・静弾性係数、角柱: 曲げ強度・乾燥収縮、平板: ほか）": `
			SELECT count(*) FROM test_results r
			JOIN specimens s ON s.id = r.specimen_id
			JOIN test_methods t ON t.id = r.test_method_id JOIN properties p ON p.id = t.property_id
			WHERE (p.name IN ('圧縮強度', '静弾性係数')) <> (s.shape LIKE '円柱%')
			   OR (p.name IN ('曲げ強度', '乾燥収縮')) <> (s.shape LIKE '角柱%')
			   OR (p.name IN ('熱伝導率', '比重', '体積比', '含水率')) <> (s.shape LIKE '平板%')
			   OR p.name NOT IN ('圧縮強度', '静弾性係数', '曲げ強度', '乾燥収縮', '熱伝導率', '比重', '体積比', '含水率')`,
		"練った直後の測定の項目": `
			SELECT count(*) FROM batch_results r
			JOIN test_methods t ON t.id = r.test_method_id JOIN properties p ON p.id = t.property_id
			WHERE p.name NOT IN ('スランプ', '空気量', '単位容積質量')`,
		"含水状態は項目と養生に合う": `
			SELECT count(*) FROM test_results r
			JOIN specimens s ON s.id = r.specimen_id
			JOIN test_methods t ON t.id = r.test_method_id JOIN properties p ON p.id = t.property_id
			WHERE r.moisture_state <> CASE
				WHEN p.name = '圧縮強度' THEN CASE s.curing_condition_id WHEN 1 THEN '湿潤' ELSE '気乾' END
				WHEN p.name IN ('曲げ強度', '静弾性係数') THEN '湿潤'
				WHEN p.name IN ('含水率', '乾燥収縮') THEN '気乾'
				ELSE '絶乾' END`,
		"熱伝導率だけに測定の平均温度がある": `
			SELECT count(*) FROM test_results r
			JOIN test_methods t ON t.id = r.test_method_id JOIN properties p ON p.id = t.property_id
			WHERE (p.name = '熱伝導率') <> (r.test_temperature_c IS NOT NULL)`,
		"圧縮の供試体は 1 回だけ": `
			SELECT count(*) FROM (
				SELECT specimen_id FROM test_results r
				JOIN test_methods t ON t.id = r.test_method_id JOIN properties p ON p.id = t.property_id
				WHERE p.name = '圧縮強度' GROUP BY specimen_id HAVING count(*) > 1) x`,
		"どの供試体にも結果がある": `
			SELECT count(*) FROM specimens s WHERE NOT EXISTS (SELECT 1 FROM test_results r WHERE r.specimen_id = s.id)`,
		"通過率はふるいが大きいほど下がらない": `
			SELECT count(*) FROM (
				SELECT passing_pct - lag(passing_pct) OVER (PARTITION BY material_id ORDER BY sieve_mm) AS step
				FROM material_gradings) x WHERE step < 0`,
		"「試験まで」の段階は最後": `
			SELECT count(*) FROM curing_conditions c
			WHERE (SELECT duration_days FROM curing_steps WHERE curing_condition_id = c.id ORDER BY step_no DESC LIMIT 1) IS NOT NULL
			   OR NOT EXISTS (SELECT 1 FROM curing_steps WHERE curing_condition_id = c.id)`,
		"保温材の値の型は項目に合う": `
			SELECT count(*) FROM insulation_values v JOIN insulation_items i ON i.id = v.item_id
			WHERE (i.decimal_places IS NULL) <> (v.value_text IS NOT NULL)`,
		"保温材のグラフの項目は種類ごとに 1 つ": `
			SELECT count(*) FROM insulation_types t
			WHERE (SELECT count(*) FROM insulation_type_items x WHERE x.type_id = t.id AND x.is_chart) <> 1`,
	}
	for name, query := range checks {
		var violations int
		if err := conn.QueryRow(ctx, query).Scan(&violations); err != nil {
			t.Errorf("%s: %v", name, err)
		} else if violations != 0 {
			t.Errorf("%s: 違反 %d 件", name, violations)
		}
	}
}

func TestSchemaRejects(t *testing.T) {
	conn := connect(t, newSeededDB(t))
	ctx := context.Background()
	const (
		unique  = "23505"
		check   = "23514"
		foreign = "23503"
		notNull = "23502"
	)
	for _, c := range []struct{ name, code, sql string }{
		{"同じ名前の材料（製造会社なし）", unique, `INSERT INTO materials (name, category, name_kana) VALUES ('水', '水', 'みず')`},
		{"単位容積質量が比重を超える", check, `UPDATE materials SET bulk_density_kg_per_l = 3 WHERE id = 3`},
		{"荷姿の単位が違う", check, `UPDATE material_packages SET content_unit = 'g' WHERE id = 1`},
		{"配合が自分を元にする", check, `UPDATE mixes SET base_mix_id = id WHERE id = 2`},
		{"元の配合が循環する", check, `UPDATE mixes SET base_mix_id = 1 WHERE id = 2`},
		{"違う種類を元にする", foreign, `UPDATE mixes SET base_mix_id = 2 WHERE id = 5`},
		{"同じ練混ぜの番号", unique, `INSERT INTO batches (mix_id, batch_no, mixed_on) VALUES (1, 1, '2026-10-09')`},
		{"練り上がりの体積が 0", check, `UPDATE batches SET fresh_volume_l = 0 WHERE id = 1`},
		{"吸水分が負", check, `UPDATE batches SET absorbed_water_kg = -1 WHERE id = 1`},
		{"計量の単位が違う", check, `UPDATE batch_materials SET unit = 'g' WHERE batch_id = 1 AND material_id = 1`},
		{"計量の単位がない", notNull, `UPDATE batch_materials SET unit = NULL WHERE batch_id = 1 AND material_id = 1`},
		{"同じ測定", unique, `INSERT INTO test_results (specimen_id, test_method_id, age_days, moisture_state, value) VALUES (1, 1, 7, '湿潤', 1)`},
		{"材齢 0", check, `INSERT INTO test_results (specimen_id, test_method_id, age_days, moisture_state, value) VALUES (1, 1, 0, '湿潤', 1)`},
		{"使っている配合を消す", foreign, `DELETE FROM mixes WHERE id = 2`},
		{"種類にない保温材の項目", foreign, `INSERT INTO insulation_values (product_id, type_id, item_id, value) VALUES (1, 1, (SELECT id FROM insulation_items WHERE code = 'repellency'), 1)`},
		{"種類の違う製品の値", foreign, `INSERT INTO insulation_values (product_id, type_id, item_id, value) VALUES (1, 2, (SELECT id FROM insulation_items WHERE code = 'repellency'), 1)`},
		{"数値と文字の両方", check, `UPDATE insulation_values SET value_text = 'x' WHERE product_id = 1 AND value IS NOT NULL`},
		{"数値も文字もない", check, `UPDATE insulation_values SET value = NULL, value_text = NULL WHERE product_id = 1`},
		{"学習データの値が 0", check, `UPDATE training_results SET value = 0 WHERE training_mix_id = 1`},
		{"モデルの中身がない", notNull, `INSERT INTO prediction_models (name, version, description) VALUES ('x', '1', 'x')`},
		{"予測値が幅の外", check, `
			WITH m AS (INSERT INTO prediction_models (name, version, description, model) VALUES ('x', '1', 'x', '{}') RETURNING id)
			INSERT INTO predictions (model_id, mix_id, mix_type_id, curing_condition_id, property_id, age_days, moisture_state, value, low, high)
			SELECT id, 1, 1, 1, 3, 28, '絶乾', 0.5, 0.51, 0.6 FROM m`},
		{"グラフの項目が 2 つ", unique, `UPDATE insulation_type_items SET is_chart = true WHERE type_id = 1`},
	} {
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, c.sql)
		_ = tx.Rollback(ctx)
		var rejected *pgconn.PgError
		if !errors.As(err, &rejected) || rejected.Code != c.code {
			t.Errorf("%s: %s で拒まれるはず: %v", c.name, c.code, err)
		}
	}
}

// 体積や吸水分のない新しい記録を足しても、配合の単位量は消えず、そろった回の値のまま。
func TestUnitAmountsUseLatestCompleteBatch(t *testing.T) {
	conn := connect(t, newSeededDB(t))
	ctx := context.Background()
	const query = `SELECT string_agg(material_id || '=' || coalesce(round(unit_kg_per_m3, 6)::text, 'null'), ',' ORDER BY material_id)
		FROM mix_unit_amounts WHERE mix_id = 1`
	var before, after string
	if err := conn.QueryRow(ctx, query).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO batches (mix_id, batch_no, mixed_on, fresh_volume_l, absorbed_water_kg)
		VALUES (1, 2, '2027-01-01', NULL, 1), (1, 3, '2027-01-02', 40, NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, query).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Errorf("単位量が変わった: %s → %s", before, after)
	}
}

// 水の材料が 2 つあっても、吸水分を引くのは 1 回だけ。
func TestAbsorbedWaterIsSubtractedOnce(t *testing.T) {
	conn := connect(t, newSeededDB(t))
	ctx := context.Background()
	if _, err := conn.Exec(ctx, `
		WITH added AS (
			INSERT INTO materials (name, category, specific_gravity, name_kana) VALUES ('回収水', '水', 1, 'かいしゅうすい') RETURNING id)
		INSERT INTO batch_materials (batch_id, material_id, amount, unit) SELECT 1, id, 2, 'kg' FROM added`); err != nil {
		t.Fatal(err)
	}
	var diff, absorbedDiff float64
	if err := conn.QueryRow(ctx, `
		SELECT abs(sum(a.unit_kg_per_m3) - (sum(x.mass_kg) - b.absorbed_water_kg) * 1000 / b.fresh_volume_l)::float8,
		       abs(sum(a.absorbed_kg_per_m3) - b.absorbed_water_kg * 1000 / b.fresh_volume_l)::float8
		FROM batch_amounts_per_m3 a
		JOIN batch_material_masses x USING (batch_id, material_id)
		JOIN materials m ON m.id = a.material_id AND m.category = '水'
		JOIN batches b ON b.id = a.batch_id
		WHERE a.batch_id = 1
		GROUP BY b.id`).Scan(&diff, &absorbedDiff); err != nil {
		t.Fatal(err)
	}
	if diff > 1e-9 || absorbedDiff > 1e-9 {
		t.Errorf("水の合計の差 %g、吸水分の合計の差 %g", diff, absorbedDiff)
	}
}

// 練混ぜのない配合の単位量は null（画面は「—」）。
func TestMixWithoutBatchHasNoUnitAmounts(t *testing.T) {
	url := newSeededDB(t)
	conn := connect(t, url)
	ctx := context.Background()
	if _, err := conn.Exec(ctx, `
		WITH added AS (
			INSERT INTO mixes (name, air_content_pct, status, mix_type_id) VALUES ('練る前', 4.5, '案', 2) RETURNING id)
		INSERT INTO mix_materials (mix_id, material_id, ratio) SELECT id, 1, 100 FROM added`); err != nil {
		t.Fatal(err)
	}
	pool, err := openPool(ctx, url, defaultMaxConns)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	id := 8
	mixes, err := pgStore{pool: pool}.Mixes(ctx, &id)
	if err != nil || len(mixes) != 1 {
		t.Fatalf("配合を読めません: %v", err)
	}
	if got := mixes[0]; len(got.Materials) != 1 || got.Materials[0].UnitKgPerM3 != nil || len(got.Batches) != 0 || got.Batches == nil {
		t.Errorf("練混ぜのない配合 = %+v", got)
	}
}

// 読み取りのトランザクションは書き込めず、長い問い合わせは打ち切る。どちらの指定も、接続に残らない（プール接続で使い回すため）。
func TestReadTransactionIsReadOnlyAndBounded(t *testing.T) {
	ctx := context.Background()
	pool, err := openPool(ctx, newSeededDB(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := pgStore{pool: pool}
	var pgErr *pgconn.PgError
	err = store.read(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "DELETE FROM test_results")
		return err
	})
	if !errors.As(err, &pgErr) || pgErr.Code != "25006" {
		t.Errorf("読み取りで書き込めてしまいます: %v", err)
	}
	var within, after string
	if err := store.read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SHOW statement_timeout").Scan(&within)
	}); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SHOW statement_timeout").Scan(&after); err != nil {
		t.Fatal(err)
	}
	if within != statementTimeout || after == statementTimeout {
		t.Errorf("statement_timeout: トランザクションの中 %q、外 %q", within, after)
	}
}

// sentSQL は、DB へ送った回数を数える（1 件ずつの SQL と、まとめ送り）。
type sentSQL struct {
	single  []string
	batches int
}

func (s *sentSQL) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	s.single = append(s.single, data.SQL)
	return ctx
}
func (s *sentSQL) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
func (s *sentSQL) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	s.batches++
	return ctx
}
func (s *sentSQL) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (s *sentSQL) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData)     {}

// 1 つの応答の問い合わせは、まとめて 1 回で送る（トランザクションの始め・打ち切りの設定・終わりのほかは、1 件ずつ往復しない）。
func TestReadsAreSentInOneBatch(t *testing.T) {
	ctx := context.Background()
	pool, err := openPool(ctx, newSeededDB(t), 1)
	if err != nil {
		t.Fatalf("接続できません: %T", err)
	}
	sent := &sentSQL{}
	config := pool.Config()
	pool.Close()
	config.ConnConfig.Tracer = sent
	if pool, err = pgxpool.NewWithConfig(ctx, config); err != nil {
		t.Fatalf("接続できません: %T", err)
	}
	t.Cleanup(pool.Close)
	store := pgStore{pool: pool}
	for name, read := range map[string]func() error{
		"基本のデータ": func() error { _, err := store.ReferenceData(ctx); return err },
		"材料":     func() error { _, err := store.Materials(ctx, nil); return err },
		"配合":     func() error { _, err := store.Mixes(ctx, nil); return err },
		"測定":     func() error { _, err := store.TestResults(ctx); return err },
		"保温材":    func() error { _, err := store.Insulation(ctx); return err },
		"予測":     func() error { _, err := store.PredictionBasis(ctx); return err },
	} {
		*sent = sentSQL{}
		if err := read(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(sent.single) != 3 || sent.batches != 1 {
			t.Errorf("%s: 1 件ずつの送信 %d 回（始め・設定・終わりの 3 回のはず）・まとめ送り %d 回", name, len(sent.single), sent.batches)
		}
	}
}
