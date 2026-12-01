package main

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgStore は Postgres の読み書き（書くのは CreateMaterial だけ）。NUMERIC は float8、DATE は 'YYYY-MM-DD' の文字にして返す。
// 並びは id（や主キー）の順。画面は、この順を表示の順と色に使う。
type pgStore struct{ pool *pgxpool.Pool }

// statementTimeout を超える問い合わせは、DB が打ち切る。
const statementTimeout = "5s"

// inTx は、1 つのトランザクションで fn を動かす。DB の問い合わせは、必ずここを通す。
// 打ち切りは SET LOCAL で指定する（このトランザクションだけに効き、使い回す接続には残らない）。
func (s pgStore) inTx(ctx context.Context, options pgx.TxOptions, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, options, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '"+statementTimeout+"'"); err != nil {
			return err
		}
		return fn(tx)
	})
}

// read は、1 つの応答の中の問い合わせを、同じ時点のデータで行う。DB が書き込みを拒否する。
func (s pgStore) read(ctx context.Context, fn func(pgx.Tx) error) error {
	return s.inTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, fn)
}

// CreateMaterial は材料を 1 件登録して id を返す。書き込むトランザクションは、これだけ。
func (s pgStore) CreateMaterial(ctx context.Context, material NewMaterial) (id int, err error) {
	err = s.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadWrite}, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO materials (name, category, name_kana) VALUES ($1, $2, $3) RETURNING id`,
			material.Name, material.Category, material.NameKana).Scan(&id)
	})
	// 23505: 一意制約の違反（同じ名前で、製造会社が空欄の材料がある）
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return 0, errDuplicate
	}
	return id, err
}

// collect は、問い合わせの結果を、列名の合う構造体の一覧にする。0 件は空の一覧（null にしない）。
func collect[T any](ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]T, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByName[T])
	if err != nil {
		return nil, err
	}
	if found == nil {
		found = []T{}
	}
	return found, nil
}

// groupBy は、子の行を親の id ごとに分ける。順は保つ。
func groupBy[T any](rows []T, key func(T) int) map[int][]T {
	groups := map[int][]T{}
	for _, row := range rows {
		groups[key(row)] = append(groups[key(row)], row)
	}
	return groups
}

func orEmpty[T any](rows []T) []T {
	if rows == nil {
		return []T{}
	}
	return rows
}

func (s pgStore) ReferenceData(ctx context.Context) (data ReferenceData, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		if data.Companies, err = collect[Company](ctx, tx, `SELECT id, name FROM companies ORDER BY id`); err != nil {
			return err
		}
		if data.SpecItems, err = collect[SpecItem](ctx, tx, `SELECT id, name, unit FROM spec_items ORDER BY id`); err != nil {
			return err
		}
		if data.MixDomains, err = collect[MixDomain](ctx, tx, `SELECT id, name FROM mix_domains ORDER BY id`); err != nil {
			return err
		}
		if data.MixTypes, err = collect[MixType](ctx, tx, `SELECT id, name, domain_id FROM mix_types ORDER BY id`); err != nil {
			return err
		}
		if data.CuringConditions, err = collect[CuringCondition](ctx, tx, `SELECT id, name FROM curing_conditions ORDER BY id`); err != nil {
			return err
		}
		steps, err := collect[CuringStep](ctx, tx, `
			SELECT curing_condition_id, step_no, method, temperature_c::float8 AS temperature_c,
			       humidity_pct::float8 AS humidity_pct, duration_days::float8 AS duration_days
			FROM curing_steps ORDER BY curing_condition_id, step_no`)
		if err != nil {
			return err
		}
		byCondition := groupBy(steps, func(row CuringStep) int { return row.CuringConditionID })
		for i := range data.CuringConditions {
			data.CuringConditions[i].Steps = orEmpty(byCondition[data.CuringConditions[i].ID])
		}
		if data.Properties, err = collect[Property](ctx, tx, `SELECT id, name, unit FROM properties ORDER BY id`); err != nil {
			return err
		}
		if data.DomainProperties, err = collect[DomainProperty](ctx, tx, `
			SELECT domain_id, property_id, display_order FROM domain_properties ORDER BY domain_id, display_order`); err != nil {
			return err
		}
		data.TestMethods, err = collect[TestMethod](ctx, tx, `SELECT id, property_id, name FROM test_methods ORDER BY id`)
		return err
	})
	return data, err
}

// Materials は材料の一覧。id を渡すと、その 1 件だけ（なければ空の一覧）。
func (s pgStore) Materials(ctx context.Context, id *int) (materials []Material, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		materials, err = collect[Material](ctx, tx, `
			SELECT id, name, category, manufacturer_id, specific_gravity::float8 AS specific_gravity,
			       bulk_density_kg_per_l::float8 AS bulk_density_kg_per_l, description, summary, name_kana
			FROM materials WHERE $1::int IS NULL OR id = $1 ORDER BY id`, id)
		if err != nil || len(materials) == 0 {
			return err
		}
		packages, err := collect[MaterialPackage](ctx, tx, `
			SELECT p.id, p.material_id, p.supplier_id, p.package_type, p.content_amount::float8 AS content_amount,
			       p.content_unit, p.price_yen, to_char(p.price_date, 'YYYY-MM-DD') AS price_date,
			       round(k.yen_per_kg, 6)::float8 AS yen_per_kg
			FROM material_packages AS p JOIN package_kg_prices AS k ON k.package_id = p.id
			WHERE $1::int IS NULL OR p.material_id = $1 ORDER BY p.id`, id)
		if err != nil {
			return err
		}
		specs, err := collect[MaterialSpec](ctx, tx, `
			SELECT material_id, spec_item_id, value::float8 AS value, source_type
			FROM material_specs WHERE $1::int IS NULL OR material_id = $1 ORDER BY material_id, spec_item_id`, id)
		if err != nil {
			return err
		}
		gradings, err := collect[Grading](ctx, tx, `
			SELECT material_id, sieve_mm::float8 AS sieve_mm, passing_pct::float8 AS passing_pct
			FROM material_gradings WHERE $1::int IS NULL OR material_id = $1 ORDER BY material_id, sieve_mm`, id)
		if err != nil {
			return err
		}
		summaries, err := collect[GradingSummary](ctx, tx, `
			SELECT material_id, max_size_mm::float8 AS max_size_mm, round(fineness_modulus, 4)::float8 AS fineness_modulus
			FROM material_grading_summary WHERE $1::int IS NULL OR material_id = $1 ORDER BY material_id`, id)
		if err != nil {
			return err
		}
		images, err := collect[MaterialImage](ctx, tx, `
			SELECT id, material_id, package_id, kind, file_path, caption, credit, is_illustration
			FROM material_images WHERE $1::int IS NULL OR material_id = $1 ORDER BY id`, id)
		if err != nil {
			return err
		}
		packagesOf := groupBy(packages, func(row MaterialPackage) int { return row.MaterialID })
		specsOf := groupBy(specs, func(row MaterialSpec) int { return row.MaterialID })
		gradingsOf := groupBy(gradings, func(row Grading) int { return row.MaterialID })
		summaryOf := groupBy(summaries, func(row GradingSummary) int { return row.MaterialID })
		imagesOf := groupBy(images, func(row MaterialImage) int { return row.MaterialID })
		for i := range materials {
			m := &materials[i]
			m.Packages = orEmpty(packagesOf[m.ID])
			m.Specs = orEmpty(specsOf[m.ID])
			m.Gradings = orEmpty(gradingsOf[m.ID])
			m.Images = orEmpty(imagesOf[m.ID])
			if found := summaryOf[m.ID]; len(found) > 0 {
				m.GradingSummary = &found[0]
			}
		}
		return nil
	})
	return materials, err
}

// Mixes は配合の一覧（材料の比率と、練混ぜの記録を含む）。id を渡すと、その 1 件だけ。
func (s pgStore) Mixes(ctx context.Context, id *int) (mixes []Mix, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		mixes, err = collect[Mix](ctx, tx, `
			SELECT id, name, base_mix_id, description, air_content_pct::float8 AS air_content_pct, status, mix_type_id
			FROM mixes WHERE $1::int IS NULL OR id = $1 ORDER BY id`, id)
		if err != nil || len(mixes) == 0 {
			return err
		}
		materials, err := collect[MixMaterial](ctx, tx, `
			SELECT mm.mix_id, mm.material_id, mm.ratio::float8 AS ratio,
			       round(u.unit_kg_per_m3, 6)::float8 AS unit_kg_per_m3
			FROM mix_materials AS mm
			JOIN mix_unit_amounts AS u ON u.mix_id = mm.mix_id AND u.material_id = mm.material_id
			WHERE $1::int IS NULL OR mm.mix_id = $1 ORDER BY mm.mix_id, mm.material_id`, id)
		if err != nil {
			return err
		}
		batches, err := collect[Batch](ctx, tx, `
			SELECT id, mix_id, batch_no, to_char(mixed_on, 'YYYY-MM-DD') AS mixed_on,
			       room_temperature_c::float8 AS room_temperature_c, fresh_volume_l::float8 AS fresh_volume_l,
			       absorbed_water_kg::float8 AS absorbed_water_kg
			FROM batches WHERE $1::int IS NULL OR mix_id = $1 ORDER BY id`, id)
		if err != nil {
			return err
		}
		weighed, err := collect[BatchMaterial](ctx, tx, `
			SELECT bm.batch_id, bm.material_id, bm.amount::float8 AS amount, bm.unit,
			       round(x.mass_kg, 6)::float8 AS mass_kg, bm.moisture_pct::float8 AS moisture_pct
			FROM batch_materials AS bm
			JOIN batch_material_masses AS x ON x.batch_id = bm.batch_id AND x.material_id = bm.material_id
			JOIN batches AS b ON b.id = bm.batch_id
			WHERE $1::int IS NULL OR b.mix_id = $1 ORDER BY bm.batch_id, bm.material_id`, id)
		if err != nil {
			return err
		}
		results, err := collect[BatchResult](ctx, tx, `
			SELECT r.batch_id, r.test_method_id, r.value::float8 AS value
			FROM batch_results AS r JOIN batches AS b ON b.id = r.batch_id
			WHERE $1::int IS NULL OR b.mix_id = $1 ORDER BY r.batch_id, r.test_method_id`, id)
		if err != nil {
			return err
		}
		specimens, err := collect[Specimen](ctx, tx, `
			SELECT s.id, s.batch_id, s.curing_condition_id, s.specimen_no, s.shape
			FROM specimens AS s JOIN batches AS b ON b.id = s.batch_id
			WHERE $1::int IS NULL OR b.mix_id = $1 ORDER BY s.id`, id)
		if err != nil {
			return err
		}
		weighedOf := groupBy(weighed, func(row BatchMaterial) int { return row.BatchID })
		resultsOf := groupBy(results, func(row BatchResult) int { return row.BatchID })
		specimensOf := groupBy(specimens, func(row Specimen) int { return row.BatchID })
		for i := range batches {
			b := &batches[i]
			b.Materials = orEmpty(weighedOf[b.ID])
			b.Results = orEmpty(resultsOf[b.ID])
			b.Specimens = orEmpty(specimensOf[b.ID])
		}
		materialsOf := groupBy(materials, func(row MixMaterial) int { return row.MixID })
		batchesOf := groupBy(batches, func(row Batch) int { return row.MixID })
		for i := range mixes {
			m := &mixes[i]
			m.Materials = orEmpty(materialsOf[m.ID])
			m.Batches = orEmpty(batchesOf[m.ID])
		}
		return nil
	})
	return mixes, err
}

func (s pgStore) TestResults(ctx context.Context) (rows []TestResult, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		rows, err = collect[TestResult](ctx, tx, `
			SELECT id, specimen_id, test_method_id, age_days, moisture_state, value::float8 AS value,
			       test_temperature_c::float8 AS test_temperature_c
			FROM test_results ORDER BY id`)
		return err
	})
	return rows, err
}

func (s pgStore) Insulation(ctx context.Context) (data Insulation, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		if data.Types, err = collect[InsulationType](ctx, tx, `
			SELECT id, domain_id, code, name, reference FROM insulation_types ORDER BY display_order`); err != nil {
			return err
		}
		typeItems, err := collect[InsulationTypeItem](ctx, tx, `
			SELECT type_id, item_id, display_order, compare_order, is_chart
			FROM insulation_type_items ORDER BY type_id, display_order`)
		if err != nil {
			return err
		}
		if data.Items, err = collect[InsulationItem](ctx, tx, `
			SELECT id, code, name, unit, decimal_places::int AS decimal_places FROM insulation_items ORDER BY id`); err != nil {
			return err
		}
		if data.Products, err = collect[InsulationProduct](ctx, tx, `
			SELECT id, type_id, name, short_name, thickness_mm::float8 AS thickness_mm,
			       mean_temperature_c::float8 AS mean_temperature_c, conductivity_method,
			       max_temperature_c::float8 AS max_temperature_c
			FROM insulation_products ORDER BY id`); err != nil {
			return err
		}
		values, err := collect[InsulationValue](ctx, tx, `
			SELECT product_id, item_id, value::float8 AS value, value_text
			FROM insulation_values ORDER BY product_id, item_id`)
		if err != nil {
			return err
		}
		itemsOf := groupBy(typeItems, func(row InsulationTypeItem) int { return row.TypeID })
		for i := range data.Types {
			data.Types[i].Items = orEmpty(itemsOf[data.Types[i].ID])
		}
		valuesOf := groupBy(values, func(row InsulationValue) int { return row.ProductID })
		for i := range data.Products {
			data.Products[i].Values = orEmpty(valuesOf[data.Products[i].ID])
		}
		return nil
	})
	return data, err
}
