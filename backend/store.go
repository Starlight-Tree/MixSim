package main

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgStore は Postgres の読み書き（書くのは CreateMaterial・CreateMeasurement・DeleteMeasurement・SavePredictionModel・ActivatePredictionModel と、チャットの回数の ReserveChatCall だけ）。NUMERIC は float8、DATE は 'YYYY-MM-DD' の文字にして返す。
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

// CreateMaterial は材料を 1 件登録して id を返す。
func (s pgStore) CreateMaterial(ctx context.Context, material NewMaterial) (id int, err error) {
	err = s.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadWrite}, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO materials (name, category, name_kana) VALUES ($1, $2, $3) RETURNING id`,
			material.Name, material.Category, material.NameKana).Scan(&id)
	})
	// 同じ名前で、製造会社が空欄の材料がある
	if isUniqueViolation(err) {
		return 0, errDuplicate
	}
	return id, err
}

// newMixLockKey は、新しい配合の登録を 1 つずつにする鍵（同じ配合かの確認と登録の間に、ほかの登録を挟まない）。
const newMixLockKey = 7_204_103

// CreateMeasurement は、1 回の練混ぜと測定値を登録する（新しい配合なら、配合も）。どこかで失敗したら、何も残さない。
// 同じ entry_id がもうあれば errDuplicate（created は、その記録）、同じ配合がもうあれば errSameMix（created.MixID は、その配合）、配合がなければ errNotFound。
func (s pgStore) CreateMeasurement(ctx context.Context, record measurementRecord) (created CreatedMeasurement, err error) {
	err = s.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadWrite}, func(tx pgx.Tx) error {
		// 押し直しの確認と、回の番号を決めるのは、同じ配合への登録を 1 つずつにしてから
		mixID := record.mixID
		var err error
		if record.newMix != nil {
			_, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", int64(newMixLockKey))
		} else {
			err = notFound(tx.QueryRow(ctx, "SELECT id FROM mixes WHERE id = $1 FOR UPDATE", mixID).Scan(&mixID))
		}
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, "SELECT mix_id, id, batch_no FROM batches WHERE entry_id = $1", record.entryID).
			Scan(&created.MixID, &created.BatchID, &created.BatchNo)
		if err == nil {
			return errDuplicate
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if record.newMix != nil {
			if mixID, err = createMix(ctx, tx, record.entryID, *record.newMix); err != nil {
				created.MixID = mixID
				return err
			}
		}
		created.MixID = mixID
		if err := tx.QueryRow(ctx, `
			INSERT INTO batches (mix_id, batch_no, mixed_on, fresh_volume_l, absorbed_water_kg, entry_id)
			SELECT $1::int, coalesce(max(batch_no), 0) + 1, $2::date, $3::numeric, $4::numeric, $5::uuid FROM batches WHERE mix_id = $1
			RETURNING id, batch_no`,
			mixID, record.mixedOn, record.freshVolumeL, record.absorbedWaterKg, record.entryID).Scan(&created.BatchID, &created.BatchNo); err != nil {
			return err
		}
		batch := &pgx.Batch{}
		for _, a := range record.amounts {
			batch.Queue("INSERT INTO batch_materials (batch_id, material_id, amount, unit, moisture_pct) VALUES ($1, $2, $3, $4, $5)",
				created.BatchID, a.materialID, a.amount, a.unit, a.moisturePct)
		}
		for _, r := range record.freshResults {
			batch.Queue("INSERT INTO batch_results (batch_id, test_method_id, value) VALUES ($1, $2, $3)", created.BatchID, r.methodID, r.value)
		}
		for i, s := range record.specimens {
			batch.Queue("INSERT INTO specimens (batch_id, curing_condition_id, specimen_no, shape) VALUES ($1, $2, $3, $4)",
				created.BatchID, s.curingID, i+1, s.shape)
			for _, r := range s.results {
				batch.Queue(`
					INSERT INTO test_results (specimen_id, test_method_id, age_days, moisture_state, value, test_temperature_c)
					VALUES ((SELECT id FROM specimens WHERE batch_id = $1 AND specimen_no = $2), $3, $4, $5, $6, $7)`,
					created.BatchID, i+1, r.methodID, s.ageDays, r.moisture, r.value, r.temperatureC)
			}
		}
		return tx.SendBatch(ctx, batch).Close()
	})
	// 同じ番号が、別の配合の登録と同時に来た
	if isUniqueViolation(err) {
		return CreatedMeasurement{}, errDuplicate
	}
	return created, err
}

// createMix は、新しい配合と材料の比率を入れて id を返す。同じ材料・比・水セメント比・空気量の配合がもうあれば errSameMix と、その id。
// 比（P:C・B:C）は、登録の比率から出した小数 1 桁の値で比べる（chat_data.go の volumeRatio と同じ計算）。
func createMix(ctx context.Context, tx pgx.Tx, entryID string, mix measurementMix) (id int, err error) {
	err = tx.QueryRow(ctx, `
		SELECT m.id FROM mixes AS m
		JOIN mix_materials AS light  ON light.mix_id = m.id AND light.material_id = $1
		JOIN mix_materials AS cement ON cement.mix_id = m.id AND cement.material_id = $2
		JOIN mix_materials AS water  ON water.mix_id = m.id
		JOIN materials AS l ON l.id = light.material_id
		JOIN materials AS w ON w.id = water.material_id AND w.category = '水'
		WHERE m.air_content_pct = $3 AND round(water.ratio * 100 / cement.ratio, 1) = $4
		  AND round(light.ratio / l.bulk_density_kg_per_l / (cement.ratio * $5), 1) = $6
		ORDER BY m.id LIMIT 1`,
		mix.lightID, mix.cementID, mix.airContentPct, mix.waterCementPct, cementLitresPerKg, mix.ratio).Scan(&id)
	if err == nil {
		return id, errSameMix
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	if err := tx.QueryRow(ctx, "INSERT INTO mixes (name, air_content_pct, status, mix_type_id, entry_id) VALUES ($1, $2, '試験済み', $3, $4) RETURNING id",
		mix.name, mix.airContentPct, guideTypeID, entryID).Scan(&id); err != nil {
		return 0, err
	}
	batch := &pgx.Batch{}
	for _, m := range mix.materials {
		batch.Queue("INSERT INTO mix_materials (mix_id, material_id, ratio) VALUES ($1, $2, $3)", id, m.material.ID, m.ratio)
	}
	return id, tx.SendBatch(ctx, batch).Close()
}

// DeleteMeasurement は、画面から登録した記録を消す。なければ errNotFound、サンプルデータなら errSampleData。
// 新しい配合として登録したもので、ほかの練混ぜが残っていなければ、配合も消す。
func (s pgStore) DeleteMeasurement(ctx context.Context, batchID int) error {
	return s.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadWrite}, func(tx pgx.Tx) error {
		var mixID int
		var registered bool
		err := notFound(tx.QueryRow(ctx, `
			SELECT m.id, b.entry_id IS NOT NULL FROM batches AS b JOIN mixes AS m ON m.id = b.mix_id WHERE b.id = $1 FOR UPDATE`, batchID).
			Scan(&mixID, &registered))
		if err != nil {
			return err
		}
		if !registered {
			return errSampleData
		}
		batch := &pgx.Batch{}
		for _, sql := range []string{
			"DELETE FROM test_results WHERE specimen_id IN (SELECT id FROM specimens WHERE batch_id = $1)",
			"DELETE FROM specimens WHERE batch_id = $1",
			"DELETE FROM batch_results WHERE batch_id = $1",
			"DELETE FROM batch_materials WHERE batch_id = $1",
			"DELETE FROM batches WHERE id = $1",
		} {
			batch.Queue(sql, batchID)
		}
		// 最後の記録なら、一緒に登録した配合も消す（その配合の予測も）
		for _, table := range []string{"predictions", "mix_materials"} {
			batch.Queue(`
				DELETE FROM `+table+` AS child USING mixes AS m
				WHERE child.mix_id = $1 AND m.id = child.mix_id AND m.entry_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM batches WHERE mix_id = $1)`, mixID)
		}
		batch.Queue("DELETE FROM mixes WHERE id = $1 AND entry_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM batches WHERE mix_id = $1)", mixID)
		return tx.SendBatch(ctx, batch).Close()
	})
}

// notFound は、行がないときの誤りを errNotFound にする。
func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	return err
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// readAll は、queue が積んだ問い合わせを、まとめて 1 回で送り、同じ時点のデータで読む。
func (s pgStore) readAll(ctx context.Context, queue func(*pgx.Batch)) error {
	return s.read(ctx, func(tx pgx.Tx) error {
		batch := &pgx.Batch{}
		queue(batch)
		// Close が、積んだ順に結果を読む（失敗は、最初の 1 つを返す）
		return tx.SendBatch(ctx, batch).Close()
	})
}

// collect は、まとめて送る問い合わせを 1 つ積む。結果は、列名の合う構造体の一覧にして rows に入れる。0 件は空の一覧（null にしない）。
func collect[T any](batch *pgx.Batch, rows *[]T, sql string, args ...any) {
	batch.Queue(sql, args...).Query(func(found pgx.Rows) error {
		list, err := pgx.CollectRows(found, pgx.RowToStructByName[T])
		*rows = orEmpty(list)
		return err
	})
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
	var steps []CuringStep
	err = s.readAll(ctx, func(batch *pgx.Batch) {
		collect(batch, &data.Companies, `SELECT id, name FROM companies ORDER BY id`)
		collect(batch, &data.SpecItems, `SELECT id, name, unit FROM spec_items ORDER BY id`)
		collect(batch, &data.MixDomains, `SELECT id, name FROM mix_domains ORDER BY id`)
		collect(batch, &data.MixTypes, `SELECT id, name, domain_id FROM mix_types ORDER BY id`)
		collect(batch, &data.CuringConditions, `SELECT id, name FROM curing_conditions ORDER BY id`)
		collect(batch, &steps, `
			SELECT curing_condition_id, step_no, method, temperature_c::float8 AS temperature_c,
			       humidity_pct::float8 AS humidity_pct, duration_days::float8 AS duration_days
			FROM curing_steps ORDER BY curing_condition_id, step_no`)
		collect(batch, &data.Properties, `SELECT id, name, unit FROM properties ORDER BY id`)
		collect(batch, &data.DomainProperties, `
			SELECT domain_id, property_id, display_order FROM domain_properties ORDER BY domain_id, display_order`)
		collect(batch, &data.TestMethods, `SELECT id, property_id, name FROM test_methods ORDER BY id`)
	})
	if err != nil {
		return data, err
	}
	byCondition := groupBy(steps, func(row CuringStep) int { return row.CuringConditionID })
	for i := range data.CuringConditions {
		data.CuringConditions[i].Steps = orEmpty(byCondition[data.CuringConditions[i].ID])
	}
	return data, nil
}

// Materials は材料の一覧。id を渡すと、その 1 件だけ（なければ空の一覧）。
func (s pgStore) Materials(ctx context.Context, id *int) (materials []Material, err error) {
	var (
		packages  []MaterialPackage
		specs     []MaterialSpec
		gradings  []Grading
		summaries []GradingSummary
		images    []MaterialImage
	)
	err = s.readAll(ctx, func(batch *pgx.Batch) {
		collect(batch, &materials, `
			SELECT id, name, category, manufacturer_id, specific_gravity::float8 AS specific_gravity,
			       bulk_density_kg_per_l::float8 AS bulk_density_kg_per_l, description, summary, name_kana
			FROM materials WHERE $1::int IS NULL OR id = $1 ORDER BY id`, id)
		collect(batch, &packages, `
			SELECT p.id, p.material_id, p.supplier_id, p.package_type, p.content_amount::float8 AS content_amount,
			       p.content_unit, p.price_yen, to_char(p.price_date, 'YYYY-MM-DD') AS price_date,
			       round(k.yen_per_kg, 6)::float8 AS yen_per_kg
			FROM material_packages AS p JOIN package_kg_prices AS k ON k.package_id = p.id
			WHERE $1::int IS NULL OR p.material_id = $1 ORDER BY p.id`, id)
		collect(batch, &specs, `
			SELECT material_id, spec_item_id, value::float8 AS value, source_type
			FROM material_specs WHERE $1::int IS NULL OR material_id = $1 ORDER BY material_id, spec_item_id`, id)
		collect(batch, &gradings, `
			SELECT material_id, sieve_mm::float8 AS sieve_mm, passing_pct::float8 AS passing_pct
			FROM material_gradings WHERE $1::int IS NULL OR material_id = $1 ORDER BY material_id, sieve_mm`, id)
		collect(batch, &summaries, `
			SELECT material_id, max_size_mm::float8 AS max_size_mm, round(fineness_modulus, 4)::float8 AS fineness_modulus
			FROM material_grading_summary WHERE $1::int IS NULL OR material_id = $1 ORDER BY material_id`, id)
		collect(batch, &images, `
			SELECT id, material_id, package_id, kind, file_path, caption, credit, is_illustration
			FROM material_images WHERE $1::int IS NULL OR material_id = $1 ORDER BY id`, id)
	})
	if err != nil {
		return nil, err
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
	return materials, nil
}

// Mixes は配合の一覧（材料の比率と、練混ぜの記録を含む）。id を渡すと、その 1 件だけ。
func (s pgStore) Mixes(ctx context.Context, id *int) (mixes []Mix, err error) {
	var (
		materials []MixMaterial
		batches   []Batch
		weighed   []BatchMaterial
		results   []BatchResult
		specimens []Specimen
	)
	err = s.readAll(ctx, func(batch *pgx.Batch) {
		collect(batch, &mixes, `
			SELECT id, name, base_mix_id, description, air_content_pct::float8 AS air_content_pct, status, mix_type_id
			FROM mixes WHERE $1::int IS NULL OR id = $1 ORDER BY id`, id)
		collect(batch, &materials, `
			SELECT mm.mix_id, mm.material_id, mm.ratio::float8 AS ratio,
			       round(u.unit_kg_per_m3, 6)::float8 AS unit_kg_per_m3
			FROM mix_materials AS mm
			JOIN mix_unit_amounts AS u ON u.mix_id = mm.mix_id AND u.material_id = mm.material_id
			WHERE $1::int IS NULL OR mm.mix_id = $1 ORDER BY mm.mix_id, mm.material_id`, id)
		collect(batch, &batches, `
			SELECT id, mix_id, batch_no, to_char(mixed_on, 'YYYY-MM-DD') AS mixed_on,
			       room_temperature_c::float8 AS room_temperature_c, fresh_volume_l::float8 AS fresh_volume_l,
			       absorbed_water_kg::float8 AS absorbed_water_kg, entry_id IS NOT NULL AS registered
			FROM batches WHERE $1::int IS NULL OR mix_id = $1 ORDER BY id`, id)
		collect(batch, &weighed, `
			SELECT bm.batch_id, bm.material_id, bm.amount::float8 AS amount, bm.unit,
			       round(x.mass_kg, 6)::float8 AS mass_kg, bm.moisture_pct::float8 AS moisture_pct
			FROM batch_materials AS bm
			JOIN batch_material_masses AS x ON x.batch_id = bm.batch_id AND x.material_id = bm.material_id
			JOIN batches AS b ON b.id = bm.batch_id
			WHERE $1::int IS NULL OR b.mix_id = $1 ORDER BY bm.batch_id, bm.material_id`, id)
		collect(batch, &results, `
			SELECT r.batch_id, r.test_method_id, r.value::float8 AS value
			FROM batch_results AS r JOIN batches AS b ON b.id = r.batch_id
			WHERE $1::int IS NULL OR b.mix_id = $1 ORDER BY r.batch_id, r.test_method_id`, id)
		collect(batch, &specimens, `
			SELECT s.id, s.batch_id, s.curing_condition_id, s.specimen_no, s.shape
			FROM specimens AS s JOIN batches AS b ON b.id = s.batch_id
			WHERE $1::int IS NULL OR b.mix_id = $1 ORDER BY s.id`, id)
	})
	if err != nil {
		return nil, err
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
	return mixes, nil
}

func (s pgStore) TestResults(ctx context.Context) (rows []TestResult, err error) {
	err = s.readAll(ctx, func(batch *pgx.Batch) {
		collect(batch, &rows, `
			SELECT id, specimen_id, test_method_id, age_days, moisture_state, value::float8 AS value,
			       test_temperature_c::float8 AS test_temperature_c
			FROM test_results ORDER BY id`)
	})
	return rows, err
}

func (s pgStore) Insulation(ctx context.Context) (data Insulation, err error) {
	var (
		typeItems []InsulationTypeItem
		values    []InsulationValue
	)
	err = s.readAll(ctx, func(batch *pgx.Batch) {
		collect(batch, &data.Types, `
			SELECT id, domain_id, code, name, reference FROM insulation_types ORDER BY display_order`)
		collect(batch, &typeItems, `
			SELECT type_id, item_id, display_order, compare_order, is_chart
			FROM insulation_type_items ORDER BY type_id, display_order`)
		collect(batch, &data.Items, `
			SELECT id, code, name, unit, decimal_places::int AS decimal_places FROM insulation_items ORDER BY id`)
		collect(batch, &data.Products, `
			SELECT id, type_id, name, short_name, thickness_mm::float8 AS thickness_mm,
			       mean_temperature_c::float8 AS mean_temperature_c, conductivity_method,
			       max_temperature_c::float8 AS max_temperature_c
			FROM insulation_products ORDER BY id`)
		collect(batch, &values, `
			SELECT product_id, item_id, value::float8 AS value, value_text
			FROM insulation_values ORDER BY product_id, item_id`)
	})
	if err != nil {
		return data, err
	}
	itemsOf := groupBy(typeItems, func(row InsulationTypeItem) int { return row.TypeID })
	for i := range data.Types {
		data.Types[i].Items = orEmpty(itemsOf[data.Types[i].ID])
	}
	valuesOf := groupBy(values, func(row InsulationValue) int { return row.ProductID })
	for i := range data.Products {
		data.Products[i].Values = orEmpty(valuesOf[data.Products[i].ID])
	}
	return data, nil
}

/* ---------- 予測 ---------- */

// activeModelSQL は、使っている版の id（いちばん後に切り替えた版）。
const activeModelSQL = "(SELECT id FROM prediction_models WHERE activated_at IS NOT NULL ORDER BY activated_at DESC, id DESC LIMIT 1)"

// PredictionBasis は、使っている版のモデルと、学習データ（配合 × 養生 × 材齢の行）。
func (s pgStore) PredictionBasis(ctx context.Context) (basis predictionBasis, err error) {
	var (
		models  []PredictionModel
		targets []PredictionTarget
	)
	err = s.readAll(ctx, func(batch *pgx.Batch) {
		collect(batch, &models, `
			SELECT id, name, version, description, model FROM prediction_models WHERE id = `+activeModelSQL)
		collect(batch, &targets, `
			SELECT property_id, mean_error::float8 AS mean_error, mean_error_pct::float8 AS mean_error_pct,
			       in_range_pct::float8 AS in_range_pct
			FROM prediction_targets WHERE model_id = `+activeModelSQL+` ORDER BY property_id`)
		collect(batch, &basis.Rows, `
			SELECT m.id AS mix_no, a.name AS aggregate, k.name AS cement, m.volume_ratio::float8 AS volume_ratio,
			       m.water_cement_pct::float8 AS water_cement_pct, m.air_content_pct::float8 AS air_pct,
			       m.absorbed_water_kg_per_m3::float8 AS absorbed_water_kg_per_m3, c.name AS curing, r.age_days,
			       (max(r.value) FILTER (WHERE p.name = $1))::float8 AS gravity,
			       (max(r.value) FILTER (WHERE p.name = $2))::float8 AS conductivity,
			       (max(r.value) FILTER (WHERE p.name = $3))::float8 AS strength
			FROM training_results AS r
			JOIN training_mixes    AS m ON m.id = r.training_mix_id
			JOIN materials         AS a ON a.id = m.aggregate_id
			JOIN materials         AS k ON k.id = m.cement_id
			JOIN curing_conditions AS c ON c.id = r.curing_condition_id
			JOIN properties        AS p ON p.id = r.property_id
			GROUP BY m.id, a.id, k.id, c.id, r.age_days
			ORDER BY m.id, c.id, r.age_days`,
			measureGravityProperty, measureConductivityProp, measureStrengthProperty)
	})
	if err == nil && len(models) > 0 {
		basis.Model = &models[0]
		basis.Model.Targets = targets
	}
	return basis, err
}

// SavePredictionModel は、学習したモデルと、物性ごとの誤差・登録の配合の予測を保存する。
func (s pgStore) SavePredictionModel(ctx context.Context, model newPredictionModel) error {
	err := s.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadWrite}, func(tx pgx.Tx) error {
		var id int
		if err := tx.QueryRow(ctx, `
			INSERT INTO prediction_models (name, version, description, model, batch_ids, activated_at)
			VALUES ($1, $2, $3, $4, $5, CASE WHEN $6 THEN clock_timestamp() END) RETURNING id`,
			model.Name, model.Version, model.Description, model.Model, orEmpty(model.BatchIDs), model.Activate).Scan(&id); err != nil {
			return err
		}
		batch := &pgx.Batch{}
		for _, target := range model.Targets {
			batch.Queue(`
				INSERT INTO prediction_targets (model_id, mix_type_id, property_id, mean_error, mean_error_pct, in_range_pct)
				VALUES ($1, $2, (SELECT id FROM properties WHERE name = $3), $4, $5, $6)`,
				id, model.MixTypeID, target.Property, target.MeanError, target.MeanErrorPct, target.InRangePct)
		}
		queuePredictions(batch, id, model.Predictions)
		queuePredictions(batch, model.PreviousID, model.PreviousPredictions)
		return tx.SendBatch(ctx, batch).Close()
	})
	if isUniqueViolation(err) {
		return errDuplicate
	}
	return err
}

// queuePredictions は、登録の配合の予測を入れる。もうある行と、途中で取り消された配合は、飛ばす（取り消しの途中なら、FOR KEY SHARE が終わるのを待つ）。
func queuePredictions(batch *pgx.Batch, modelID int, rows []mixPrediction) {
	for _, p := range rows {
		batch.Queue(`
			INSERT INTO predictions (model_id, mix_id, mix_type_id, curing_condition_id, property_id, age_days, moisture_state, value, low, high)
			SELECT $1, id, mix_type_id, $3, $4, $5, $6, $7, $8, $9 FROM mixes WHERE id = $2 FOR KEY SHARE
			ON CONFLICT DO NOTHING`,
			modelID, p.MixID, p.CuringID, p.PropertyID, p.AgeDays, p.Moisture, p.Value, p.Low, p.High)
	}
}

// PredictionVersions は、全部の版（新しい順）と、画面から登録した断熱コンクリートの測定値（配合 × 養生 × 材齢の平均）。
func (s pgStore) PredictionVersions(ctx context.Context) (versions []PredictionVersion, registered registeredValues, err error) {
	type versionTarget struct {
		ModelID int `db:"model_id"`
		PredictionTarget
	}
	type batchID struct {
		ID int `db:"id"`
	}
	var (
		targets []versionTarget
		batches []batchID
	)
	err = s.readAll(ctx, func(batch *pgx.Batch) {
		collect(batch, &versions, `
			SELECT id, version, description, trained_at, batch_ids, id IS NOT DISTINCT FROM `+activeModelSQL+` AS active
			FROM prediction_models ORDER BY id DESC`)
		collect(batch, &targets, `
			SELECT model_id, property_id, mean_error::float8 AS mean_error, mean_error_pct::float8 AS mean_error_pct,
			       in_range_pct::float8 AS in_range_pct
			FROM prediction_targets ORDER BY property_id`)
		collect(batch, &batches, `
			SELECT b.id FROM batches AS b JOIN mixes AS m ON m.id = b.mix_id
			WHERE b.entry_id IS NOT NULL AND m.mix_type_id = $1 ORDER BY b.id`, guideTypeID)
		collect(batch, &registered.Rows, `
			SELECT b.mix_id, c.id AS curing_condition_id, c.name AS curing, r.age_days,
			       (avg(r.value) FILTER (WHERE p.name = $2))::float8 AS gravity,
			       (avg(r.value) FILTER (WHERE p.name = $3))::float8 AS conductivity,
			       (avg(r.value) FILTER (WHERE p.name = $4))::float8 AS strength,
			       avg(b.absorbed_water_kg * 1000 / b.fresh_volume_l)::float8 AS absorbed_water_kg_per_m3
			FROM test_results      AS r
			JOIN specimens         AS s ON s.id = r.specimen_id
			JOIN batches           AS b ON b.id = s.batch_id
			JOIN mixes             AS m ON m.id = b.mix_id
			JOIN curing_conditions AS c ON c.id = s.curing_condition_id
			JOIN test_methods      AS t ON t.id = r.test_method_id
			JOIN properties        AS p ON p.id = t.property_id
			WHERE b.entry_id IS NOT NULL AND m.mix_type_id = $1
			GROUP BY b.mix_id, c.id, r.age_days
			ORDER BY b.mix_id, c.id, r.age_days`,
			guideTypeID, measureGravityProperty, measureConductivityProp, measureStrengthProperty)
	})
	targetsOf := groupBy(targets, func(t versionTarget) int { return t.ModelID })
	for i := range versions {
		v := &versions[i]
		v.BatchCount, v.Targets = len(v.BatchIDs), []PredictionTarget{}
		for _, t := range targetsOf[v.ID] {
			v.Targets = append(v.Targets, t.PredictionTarget)
		}
	}
	for _, b := range batches {
		registered.BatchIDs = append(registered.BatchIDs, b.ID)
	}
	return versions, registered, err
}

// ActivatePredictionModel は、使う版を替える。
func (s pgStore) ActivatePredictionModel(ctx context.Context, id int) error {
	return s.inTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadWrite}, func(tx pgx.Tx) error {
		return notFound(tx.QueryRow(ctx, "UPDATE prediction_models SET activated_at = clock_timestamp() WHERE id = $1 RETURNING id", id).Scan(&id))
	})
}
