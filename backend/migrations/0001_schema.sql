-- MixSim: 材料の配合レシピと物性のデータベース（PostgreSQL）
-- この版のスキーマ（番号付きのマイグレーション）。適用した後は書き換えず、番号を足す。
-- サンプルのデータは backend/seed/seed.sql（値はすべて架空）。

-- ============================================================
-- テーブルの作成（参照される側を先に作る）
-- ============================================================

-- ---------- 材料 ----------

-- 会社（製造会社と仕入先）
CREATE TABLE companies (
    id   SERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);

-- 材料。製造会社が違えば別の行
-- specific_gravity: 比重（水=1）。骨材は表乾の値。測定結果の比重とは別
-- bulk_density_kg_per_l: 単位容積質量。L・m³ の単価を kg あたりに換算する
-- 比重と同じ状態の質量で表す（骨材は表乾、パーライトは絶乾）
CREATE TABLE materials (
    id                    SERIAL PRIMARY KEY,
    name                  TEXT NOT NULL,
    category              TEXT NOT NULL,
    manufacturer_id       INTEGER REFERENCES companies (id),
    specific_gravity      NUMERIC(5,3) CHECK (specific_gravity > 0),
    bulk_density_kg_per_l NUMERIC(5,3) CHECK (bulk_density_kg_per_l > 0),
    description           TEXT,
    -- 一覧に出す短い特徴
    summary               TEXT,
    -- 名前順に使う読み（ひらがな）
    name_kana             TEXT NOT NULL,
    -- 製造会社が空欄でも、同じ名前は 1 件
    UNIQUE NULLS NOT DISTINCT (name, manufacturer_id),
    -- 粒の間にすき間があるので、単位容積質量は比重を超えない
    CHECK (bulk_density_kg_per_l <= specific_gravity)
);

-- 荷姿と単価（1 つの材料に複数。ない材料は行なし）
-- price_yen は内容量 1 つ分の税抜の単価。バラ物の内容量は 1 t や 1 m³
CREATE TABLE material_packages (
    id             SERIAL PRIMARY KEY,
    material_id    INTEGER NOT NULL REFERENCES materials (id),
    supplier_id    INTEGER REFERENCES companies (id),
    package_type   TEXT NOT NULL,
    content_amount NUMERIC(8,2) NOT NULL CHECK (content_amount > 0),
    content_unit   TEXT NOT NULL CHECK (content_unit IN ('kg', 't', 'L', 'm³')),
    price_yen      INTEGER NOT NULL CHECK (price_yen > 0),
    price_date     DATE NOT NULL,
    UNIQUE NULLS NOT DISTINCT
        (material_id, supplier_id, package_type, content_amount, content_unit, price_date),
    -- material_images が、同じ材料の荷姿だけを指すための組
    UNIQUE (id, material_id)
);

-- 材料の項目（吸水率など）
CREATE TABLE spec_items (
    id   SERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    unit TEXT NOT NULL
);

-- 材料と項目の多対多
CREATE TABLE material_specs (
    material_id  INTEGER NOT NULL REFERENCES materials (id),
    spec_item_id INTEGER NOT NULL REFERENCES spec_items (id),
    value        NUMERIC(12,3) NOT NULL CHECK (value >= 0),
    source_type  TEXT NOT NULL CHECK (source_type IN ('カタログ値', '試験値', '仮の値')),
    PRIMARY KEY (material_id, spec_item_id)
);

-- 粒度分布（質量の通過率）
CREATE TABLE material_gradings (
    material_id INTEGER NOT NULL REFERENCES materials (id),
    sieve_mm    NUMERIC(6,3) NOT NULL CHECK (sieve_mm > 0),
    passing_pct NUMERIC(4,1) NOT NULL CHECK (passing_pct BETWEEN 0 AND 100),
    PRIMARY KEY (material_id, sieve_mm)
);

-- 材料の画像（表はパスと説明を持つ）
-- 荷姿の写真だけ、荷姿につなぐ
CREATE TABLE material_images (
    id              SERIAL PRIMARY KEY,
    material_id     INTEGER NOT NULL REFERENCES materials (id),
    package_id      INTEGER,
    kind            TEXT NOT NULL CHECK (kind IN ('粒の拡大', '外観', '荷姿')),
    file_path       TEXT NOT NULL UNIQUE,
    caption         TEXT NOT NULL,
    credit          TEXT NOT NULL,
    is_illustration BOOLEAN NOT NULL,
    FOREIGN KEY (package_id, material_id) REFERENCES material_packages (id, material_id),
    CHECK ((kind = '荷姿') = (package_id IS NOT NULL))
);

-- ---------- 配合・練混ぜ・供試体・養生 ----------

-- 分野
CREATE TABLE mix_domains (
    id   SERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);

-- 配合の種類
CREATE TABLE mix_types (
    id        SERIAL PRIMARY KEY,
    name      TEXT NOT NULL UNIQUE,
    domain_id INTEGER NOT NULL REFERENCES mix_domains (id)
);

-- 配合。base_mix_id は元の配合（空欄は基本配合）
-- air_content_pct は目標空気量（容積 %）。パーライトコンクリートは気泡とすき間の合計
-- 派生の配合は、元の配合と同じ種類
-- name は重複してよい（使う材料で区別する）
CREATE TABLE mixes (
    id              SERIAL PRIMARY KEY,
    name            TEXT NOT NULL,
    base_mix_id     INTEGER REFERENCES mixes (id),
    description     TEXT,
    air_content_pct NUMERIC(4,1) NOT NULL CHECK (air_content_pct >= 0 AND air_content_pct < 100),
    status          TEXT NOT NULL CHECK (status IN ('案', '試験済み')),
    mix_type_id     INTEGER NOT NULL REFERENCES mix_types (id),
    -- 自分自身は元にできない
    CHECK (base_mix_id <> id),
    -- 元の配合は同じ種類だけ（基本配合は調べない）
    UNIQUE (id, mix_type_id),
    FOREIGN KEY (base_mix_id, mix_type_id) REFERENCES mixes (id, mix_type_id)
);

-- 元の配合が循環する登録は、トリガーで拒否する
CREATE FUNCTION reject_mix_cycle() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    ancestor INTEGER := NEW.base_mix_id;
    steps    INTEGER := 0;
BEGIN
    WHILE ancestor IS NOT NULL LOOP
        IF ancestor = NEW.id OR steps >= 1000 THEN
            RAISE EXCEPTION '元の配合をたどると循環します（配合 %）', NEW.name
                USING ERRCODE = 'check_violation';
        END IF;
        EXECUTE format('SELECT base_mix_id FROM %I.mixes WHERE id = $1', TG_TABLE_SCHEMA)
            INTO ancestor USING ancestor;
        steps := steps + 1;
    END LOOP;
    RETURN NEW;
END;
$$;

CREATE TRIGGER mixes_no_cycle
    BEFORE INSERT OR UPDATE OF base_mix_id ON mixes
    FOR EACH ROW EXECUTE FUNCTION reject_mix_cycle();

-- 配合と材料の多対多
-- ratio はセメントを 100 とした質量比。水は水セメント比 %（有効水量）
CREATE TABLE mix_materials (
    mix_id      INTEGER NOT NULL REFERENCES mixes (id),
    material_id INTEGER NOT NULL REFERENCES materials (id),
    ratio       NUMERIC(8,3) NOT NULL CHECK (ratio > 0),
    PRIMARY KEY (mix_id, material_id)
);

-- 練混ぜ（同じ配合を何度も練れる）
CREATE TABLE batches (
    id                 SERIAL PRIMARY KEY,
    mix_id             INTEGER NOT NULL REFERENCES mixes (id),
    batch_no           INTEGER NOT NULL CHECK (batch_no >= 1),
    mixed_on           DATE NOT NULL,
    room_temperature_c NUMERIC(4,1),
    -- 練り上がり直後の体積（L）。1 m³ の量はこの体積から出す（空欄は不明）
    fresh_volume_l     NUMERIC(8,1) CHECK (fresh_volume_l > 0),
    -- 量った水のうち、軽量骨材が吸った分（kg。空欄は不明）。残りが有効水量
    absorbed_water_kg  NUMERIC(10,3) CHECK (absorbed_water_kg >= 0),
    UNIQUE (mix_id, batch_no)
);

-- 練混ぜの計量値。量は、はかった単位のまま持つ（kg への換算はビュー batch_material_masses）
-- moisture_pct は計量時の含水率（%）
CREATE TABLE batch_materials (
    batch_id     INTEGER NOT NULL REFERENCES batches (id),
    material_id  INTEGER NOT NULL REFERENCES materials (id),
    amount       NUMERIC(10,3) NOT NULL CHECK (amount > 0),
    unit         TEXT NOT NULL CHECK (unit IN ('kg', 'L', 'ml')),
    moisture_pct NUMERIC(5,1) CHECK (moisture_pct >= 0),
    PRIMARY KEY (batch_id, material_id)
);

-- 養生条件
CREATE TABLE curing_conditions (
    id   SERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);

-- 養生の段階（順番を持つ）
-- 空欄: humidity_pct は水中養生など、duration_days は「試験まで」
CREATE TABLE curing_steps (
    curing_condition_id INTEGER NOT NULL REFERENCES curing_conditions (id),
    step_no             INTEGER NOT NULL CHECK (step_no >= 1),
    method              TEXT NOT NULL,
    temperature_c       NUMERIC(4,1) NOT NULL,
    humidity_pct        NUMERIC(4,1) CHECK (humidity_pct BETWEEN 0 AND 100),
    duration_days       NUMERIC(6,2) CHECK (duration_days > 0),
    PRIMARY KEY (curing_condition_id, step_no)
);

-- 「試験まで」の段階は、1 つの養生条件に 1 つまで
CREATE UNIQUE INDEX curing_steps_one_open_step
    ON curing_steps (curing_condition_id) WHERE duration_days IS NULL;

-- 供試体。specimen_no は練混ぜの中の番号
CREATE TABLE specimens (
    id                  SERIAL PRIMARY KEY,
    batch_id            INTEGER NOT NULL REFERENCES batches (id),
    curing_condition_id INTEGER NOT NULL REFERENCES curing_conditions (id),
    specimen_no         INTEGER NOT NULL CHECK (specimen_no >= 1),
    shape               TEXT NOT NULL,
    UNIQUE (batch_id, specimen_no)
);

-- ---------- 測定 ----------

-- 測定項目と単位
CREATE TABLE properties (
    id   SERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    unit TEXT NOT NULL
);

-- 分野ごとに表示する物性と順番（測定結果の登録は制限しない）
CREATE TABLE domain_properties (
    domain_id     INTEGER NOT NULL REFERENCES mix_domains (id),
    property_id   INTEGER NOT NULL REFERENCES properties (id),
    display_order INTEGER NOT NULL CHECK (display_order >= 1),
    PRIMARY KEY (domain_id, property_id),
    UNIQUE (domain_id, display_order)
);

-- 測定方法（測定項目は方法で決まる）
CREATE TABLE test_methods (
    id          SERIAL PRIMARY KEY,
    property_id INTEGER NOT NULL REFERENCES properties (id),
    name        TEXT NOT NULL,
    UNIQUE (property_id, name)
);

-- 供試体の測定結果（1 回の測定が 1 行）
CREATE TABLE test_results (
    id             SERIAL PRIMARY KEY,
    specimen_id    INTEGER NOT NULL REFERENCES specimens (id),
    test_method_id INTEGER NOT NULL REFERENCES test_methods (id),
    age_days       INTEGER NOT NULL CHECK (age_days >= 1),
    moisture_state TEXT NOT NULL,
    value          NUMERIC(10,3) NOT NULL,
    -- 測定の平均温度（℃）。熱伝導率のように、温度で値が変わる測定で使う
    test_temperature_c NUMERIC(5,1),
    UNIQUE (specimen_id, test_method_id, age_days, moisture_state)
);

-- 練った直後の測定結果（スランプ・空気量など）
CREATE TABLE batch_results (
    batch_id       INTEGER NOT NULL REFERENCES batches (id),
    test_method_id INTEGER NOT NULL REFERENCES test_methods (id),
    value          NUMERIC(10,3) NOT NULL,
    PRIMARY KEY (batch_id, test_method_id)
);

-- ---------- 予測 ----------

-- 予測の方法
CREATE TABLE prediction_models (
    id          SERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    version     TEXT NOT NULL,
    description TEXT NOT NULL,
    UNIQUE (name, version)
);

-- 予測の方法ごとの、予測できる種類と物性の組（ほかは登録できない）
CREATE TABLE prediction_targets (
    model_id    INTEGER NOT NULL REFERENCES prediction_models (id),
    mix_type_id INTEGER NOT NULL REFERENCES mix_types (id),
    property_id INTEGER NOT NULL REFERENCES properties (id),
    PRIMARY KEY (model_id, mix_type_id, property_id)
);

-- 予測値（実測値とは別の表）
-- 1 つ目の外部キーで、配合と種類の食い違いを防ぐ
CREATE TABLE predictions (
    id                  SERIAL PRIMARY KEY,
    model_id            INTEGER NOT NULL,
    mix_id              INTEGER NOT NULL,
    mix_type_id         INTEGER NOT NULL,
    curing_condition_id INTEGER NOT NULL REFERENCES curing_conditions (id),
    property_id         INTEGER NOT NULL,
    age_days            INTEGER NOT NULL CHECK (age_days >= 1),
    moisture_state      TEXT NOT NULL,
    value               NUMERIC(10,3) NOT NULL,
    predicted_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (model_id, mix_id, curing_condition_id, property_id, age_days, moisture_state),
    FOREIGN KEY (mix_id, mix_type_id) REFERENCES mixes (id, mix_type_id),
    FOREIGN KEY (model_id, mix_type_id, property_id)
        REFERENCES prediction_targets (model_id, mix_type_id, property_id)
);

-- ============================================================
-- 保温材（配合ではない製品）
-- ============================================================

-- 種類。reference は、試験項目の参考にした規格（値は規格値ではない）
CREATE TABLE insulation_types (
    id            SERIAL PRIMARY KEY,
    domain_id     INTEGER NOT NULL REFERENCES mix_domains (id),
    code          TEXT NOT NULL UNIQUE,
    name          TEXT NOT NULL UNIQUE,
    reference     TEXT NOT NULL,
    display_order INTEGER NOT NULL UNIQUE CHECK (display_order >= 1)
);

-- 試験項目。decimal_places が空欄の項目は、文字の値
CREATE TABLE insulation_items (
    id             SERIAL PRIMARY KEY,
    code           TEXT NOT NULL UNIQUE,
    name           TEXT NOT NULL UNIQUE,
    unit           TEXT,
    decimal_places SMALLINT CHECK (decimal_places >= 0)
);

-- 種類ごとの試験項目。compare_order は比較に出す項目の順、is_chart はグラフに使う項目
CREATE TABLE insulation_type_items (
    type_id       INTEGER NOT NULL REFERENCES insulation_types (id),
    item_id       INTEGER NOT NULL REFERENCES insulation_items (id),
    display_order INTEGER NOT NULL CHECK (display_order >= 1),
    compare_order INTEGER CHECK (compare_order >= 1),
    is_chart      BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (type_id, item_id),
    UNIQUE (type_id, display_order),
    UNIQUE (type_id, compare_order)
);

-- グラフに使う項目は、種類ごとに 1 つまで
CREATE UNIQUE INDEX insulation_one_chart_item
    ON insulation_type_items (type_id) WHERE is_chart;

-- 製品。short_name はグラフに添える名前
CREATE TABLE insulation_products (
    id                  SERIAL PRIMARY KEY,
    type_id             INTEGER NOT NULL REFERENCES insulation_types (id),
    name                TEXT NOT NULL UNIQUE,
    short_name          TEXT NOT NULL,
    thickness_mm        NUMERIC(6,1) NOT NULL CHECK (thickness_mm > 0),
    mean_temperature_c  NUMERIC(5,1) NOT NULL,
    conductivity_method TEXT NOT NULL,
    max_temperature_c   NUMERIC(6,1) NOT NULL,
    UNIQUE (id, type_id)
);

-- 製品の値。数値か文字のどちらか一方。値を置かない項目は行を作らない
-- 2 つの外部キーで、その種類にない項目の登録を防ぐ
CREATE TABLE insulation_values (
    product_id INTEGER NOT NULL,
    type_id    INTEGER NOT NULL,
    item_id    INTEGER NOT NULL,
    value      NUMERIC(12,3),
    value_text TEXT,
    PRIMARY KEY (product_id, item_id),
    FOREIGN KEY (product_id, type_id) REFERENCES insulation_products (id, type_id),
    FOREIGN KEY (type_id, item_id) REFERENCES insulation_type_items (type_id, item_id),
    CHECK (num_nonnulls(value, value_text) = 1)
);

-- ============================================================
-- 計算で出す値（列に持たず、ビューで計算する）
-- ============================================================

-- 荷姿ごとの kg あたりの単価（税抜）
-- L・m³ の荷姿は単位容積質量で換算する（なければ空欄）
CREATE VIEW package_kg_prices AS
SELECT p.id AS package_id,
       p.material_id,
       p.price_yen / CASE p.content_unit
           WHEN 'kg' THEN p.content_amount
           WHEN 't'  THEN p.content_amount * 1000
           WHEN 'L'  THEN p.content_amount * mat.bulk_density_kg_per_l
           WHEN 'm³' THEN p.content_amount * 1000 * mat.bulk_density_kg_per_l
       END AS yen_per_kg
FROM material_packages AS p
JOIN materials         AS mat ON mat.id = p.material_id;

-- 練混ぜの計量値を kg にそろえる
-- L は単位容積質量、ml は比重で換算する（値がなければ空欄）
CREATE VIEW batch_material_masses AS
SELECT bm.batch_id,
       bm.material_id,
       CASE bm.unit
           WHEN 'kg' THEN bm.amount
           WHEN 'L'  THEN bm.amount * mat.bulk_density_kg_per_l
           WHEN 'ml' THEN bm.amount * mat.specific_gravity / 1000
       END AS mass_kg
FROM batch_materials AS bm
JOIN materials       AS mat ON mat.id = bm.material_id;

-- 練り上がり直後の 1 m³ あたりの量（kg）
-- 水は、軽量骨材が吸った分を引いた有効水量。吸った分は別の列に出す
-- 吸った分を引くのは、1 回の練混ぜで 1 回だけ。水の材料が 2 つ以上あれば、質量の比で分ける
-- （kg にできない水があれば、どの水も空欄）
CREATE VIEW batch_amounts_per_m3 AS
WITH weighed AS (
    SELECT x.batch_id,
           x.material_id,
           x.mass_kg,
           mat.category = '水' AS is_water,
           CASE WHEN COUNT(*) OVER same_kind = COUNT(x.mass_kg) OVER same_kind
                THEN SUM(x.mass_kg) OVER same_kind
           END AS kind_total_kg
    FROM batch_material_masses AS x
    JOIN materials AS mat ON mat.id = x.material_id
    WINDOW same_kind AS (PARTITION BY x.batch_id, mat.category = '水')
)
SELECT w.batch_id,
       w.material_id,
       CASE WHEN w.is_water
            THEN w.mass_kg - b.absorbed_water_kg * w.mass_kg / w.kind_total_kg
            ELSE w.mass_kg
       END * 1000 / b.fresh_volume_l AS unit_kg_per_m3,
       CASE WHEN w.is_water
            THEN b.absorbed_water_kg * w.mass_kg / w.kind_total_kg * 1000 / b.fresh_volume_l
       END AS absorbed_kg_per_m3
FROM weighed AS w
JOIN batches AS b ON b.id = w.batch_id;

-- 硬化後の 1 m³ あたりの量。体積比（練り上がり直後が 100）の平均で割る
CREATE VIEW batch_hardened_amounts_per_m3 AS
WITH ratios AS (
    SELECT s.batch_id, s.curing_condition_id, r.age_days, r.moisture_state,
           AVG(r.value) AS ratio_pct
    FROM test_results AS r
    JOIN specimens    AS s ON s.id = r.specimen_id
    JOIN test_methods AS t ON t.id = r.test_method_id
    JOIN properties   AS p ON p.id = t.property_id
    WHERE p.name = '体積比'
    GROUP BY s.batch_id, s.curing_condition_id, r.age_days, r.moisture_state
)
SELECT v.batch_id, v.curing_condition_id, v.age_days, v.moisture_state, a.material_id,
       a.unit_kg_per_m3 * 100 / NULLIF(v.ratio_pct, 0) AS unit_kg_per_m3
FROM ratios AS v
JOIN batch_amounts_per_m3 AS a ON a.batch_id = v.batch_id;

-- 配合の単位量（練り上がり直後の 1 m³ の kg）。
-- 体積と吸水分がそろった、いちばん新しい練混ぜの記録から出す。そういう記録のない配合は空欄
CREATE VIEW mix_unit_amounts AS
WITH latest AS (
    SELECT DISTINCT ON (mix_id) id, mix_id
    FROM batches
    WHERE fresh_volume_l IS NOT NULL AND absorbed_water_kg IS NOT NULL
    ORDER BY mix_id, mixed_on DESC, batch_no DESC
)
SELECT mm.mix_id,
       mm.material_id,
       a.unit_kg_per_m3
FROM mix_materials AS mm
LEFT JOIN latest               AS l ON l.mix_id = mm.mix_id
LEFT JOIN batch_amounts_per_m3 AS a ON a.batch_id = l.id AND a.material_id = mm.material_id;

-- 粒度分布から出す最大寸法と粗粒率。
-- 最大寸法: 90% 以上が通る最小のふるい
-- 粗粒率は、80・40・20・10・5・2.5・1.2・0.6・0.3・0.15 mm の各ふるいに残る割合（%）の合計 ÷ 100。
-- 全部通る（100%）ふるいより大きいふるいは 100% とみなす。ほかに欠けがあれば空欄にする。
-- 通過率が逆転している材料は、両方とも空欄
CREATE VIEW material_grading_summary AS
WITH steps AS (
    SELECT material_id, sieve_mm, passing_pct,
           passing_pct - LAG(passing_pct) OVER (PARTITION BY material_id ORDER BY sieve_mm) AS rise
    FROM material_gradings
),
bounds AS (
    SELECT material_id,
           MIN(sieve_mm) FILTER (WHERE passing_pct >= 90) AS max_size_mm,
           MIN(sieve_mm) FILTER (WHERE passing_pct = 100) AS all_pass_mm,
           COALESCE(BOOL_AND(rise >= 0), TRUE) AS is_valid
    FROM steps
    GROUP BY material_id
),
standard AS (
    SELECT b.material_id,
           COALESCE(g.passing_pct,
                    CASE WHEN s.sieve_mm > b.all_pass_mm THEN 100 END) AS passing_pct
    FROM bounds AS b
    CROSS JOIN (VALUES (80), (40), (20), (10), (5), (2.5), (1.2), (0.6), (0.3), (0.15))
               AS s (sieve_mm)
    LEFT JOIN material_gradings AS g
           ON g.material_id = b.material_id AND g.sieve_mm = s.sieve_mm
),
modulus AS (
    SELECT material_id,
           CASE WHEN COUNT(*) = COUNT(passing_pct)
                THEN SUM(100 - passing_pct) / 100
           END AS fineness_modulus
    FROM standard
    GROUP BY material_id
)
SELECT b.material_id,
       CASE WHEN b.is_valid THEN b.max_size_mm END      AS max_size_mm,
       CASE WHEN b.is_valid THEN f.fineness_modulus END AS fineness_modulus
FROM bounds  AS b
JOIN modulus AS f ON f.material_id = b.material_id;
