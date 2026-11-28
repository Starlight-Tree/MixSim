-- MixSim: 材料の配合レシピと物性のデータベース（PostgreSQL）
-- サンプルの値はすべて架空の仮の値（実測値でも推奨の配合でもありません）。
--
-- 使い方（空のデータベースに対して実行する）
--   1. CREATE DATABASE mix_simulator;
--   2. psql -d mix_simulator -U postgres -v ON_ERROR_STOP=1 -f schema.sql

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
    UNIQUE (mix_id, batch_no)
);

-- 練混ぜの計量値。moisture_pct は計量時の含水率（%）
CREATE TABLE batch_materials (
    batch_id     INTEGER NOT NULL REFERENCES batches (id),
    material_id  INTEGER NOT NULL REFERENCES materials (id),
    weighed_kg   NUMERIC(10,3) NOT NULL CHECK (weighed_kg > 0),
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

-- 単位量（コンクリート 1 m³ の kg）
-- 容積（質量 ÷ 比重）と目標空気量の合計が 1000 L になるように、比率を拡大する
-- 比重のない材料を含む配合は空欄
CREATE VIEW mix_unit_amounts AS
WITH volumes AS (
    SELECT mm.mix_id,
           CASE WHEN COUNT(*) = COUNT(mat.specific_gravity)
                THEN SUM(mm.ratio / mat.specific_gravity)
           END AS liters_per_ratio
    FROM mix_materials AS mm
    JOIN materials     AS mat ON mat.id = mm.material_id
    GROUP BY mm.mix_id
)
SELECT mm.mix_id,
       mm.material_id,
       mm.ratio * (1000 - m.air_content_pct * 10) / v.liters_per_ratio AS unit_kg_per_m3
FROM mix_materials AS mm
JOIN mixes         AS m ON m.id = mm.mix_id
JOIN volumes       AS v ON v.mix_id = mm.mix_id;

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

-- ============================================================
-- サンプルデータ（架空の仮の値）
-- id は 1 からの連番
-- 画像と予測のサンプルはない
-- ============================================================

-- 会社（架空の名前）
INSERT INTO companies (name) VALUES
    ('アルカ窯業'),    -- 1 セメントの製造
    ('アルカ砕石'),    -- 2 骨材の製造
    ('アルカ軽材'),    -- 3 パーライトの製造
    ('リューネ化成'),  -- 4 混和剤の製造
    ('アルカ商会');    -- 5 仕入先

-- 材料（水は製造会社なし）
-- 比重: 骨材は表乾、パーライトは粒の絶乾
-- 単位容積質量は、L・m³ で売る材料だけ
INSERT INTO materials
    (name, category, manufacturer_id, specific_gravity, bulk_density_kg_per_l, description, summary, name_kana)
VALUES
    -- 1
    ('普通ポルトランドセメント', 'セメント', 1, 3.16, NULL,
     '水と反応して固まり、骨材を結び付ける材料。',
     '水と反応して固まる', 'ふつうぽるとらんどせめんと'),
    -- 2
    ('水', '水', NULL, 1.00, NULL,
     'セメントと反応して固める。水セメント比が大きいほど、一般に強度は低くなる。',
     '多いと強度が下がる', 'みず'),
    -- 3
    ('細骨材（砂）', '細骨材', 2, 2.65, 1.730,
     '粒の小さい骨材。5 mm のふるいを、質量で 85% 以上通るもの。',
     '粒の小さい骨材', 'さいこつざい'),
    -- 4
    ('軽量粗骨材', '粗骨材', 2, 1.65, 1.010,
     '普通の骨材より軽い粗骨材で、コンクリートを軽くする。吸水しやすいものは、使う前に水分を管理する。',
     '軽い・水分の管理が要る', 'けいりょうそこつざい'),
    -- 5
    ('真珠岩パーライト', '軽量骨材', 3, 0.20, 0.110,
     '真珠岩を高温で膨らませた、軽い多孔質の粒。気泡がつながりやすく、水を吸いやすい。増やすと比重と熱伝導率は下がり、強度も下がりやすい。',
     '軽い・吸水しやすい', 'しんじゅがんぱーらいと'),
    -- 6
    ('AE剤', '混和剤', 4, 1.04, NULL,
     '細かい独立した気泡を入れる混和剤。作業のしやすさと、凍結融解への抵抗性を高める。',
     '細かい気泡を入れる', 'えーいーざい'),
    -- 7（未使用）
    ('早強ポルトランドセメント', 'セメント', 1, 3.14, NULL,
     '普通ポルトランドセメントより早く強度が出るセメント。早く型枠を外したいときや、寒い時期の工事に使われる。硬化するときの発熱は大きくなりやすい。',
     '早く強度が出る', 'そうきょうぽるとらんどせめんと'),
    -- 8（未使用）
    ('黒曜石パーライト', '軽量骨材', 3, 0.30, 0.180,
     '黒曜石を高温で膨らませた、多孔質の粒。独立した気泡になりやすく、水を吸いにくい。増やすと比重と熱伝導率は下がり、強度も下がりやすい。',
     '軽い・吸水しにくい', 'こくようせきぱーらいと');

-- 荷姿と単価（架空）。水は荷姿がない
INSERT INTO material_packages
    (material_id, supplier_id, package_type, content_amount, content_unit, price_yen, price_date)
VALUES
    (1, 5, '袋',    25, 'kg',   650, '2026-11-01'),
    (1, 5, 'バラ',   1, 't',  18000, '2026-11-01'),
    (7, 5, '袋',    25, 'kg',   750, '2026-11-01'),
    (3, 5, 'バラ',   1, 'm³',  5000, '2026-11-01'),
    (4, 5, 'バラ',   1, 'm³', 15000, '2026-11-01'),
    (5, 5, '袋',   100, 'L',   2500, '2026-11-01'),
    (6, 5, '缶',    18, 'kg', 18000, '2026-11-01'),
    (8, 5, '袋',   100, 'L',   3000, '2026-11-01');

INSERT INTO spec_items (name, unit) VALUES
    ('吸水率',     '%'),       -- 1
    ('絶乾比重',   '水=1'),    -- 2
    ('比表面積',   'cm²/g'),   -- 3
    ('固形分',     '%');       -- 4

-- パーライトは比重が絶乾の値なので、絶乾比重の行はない
INSERT INTO material_specs (material_id, spec_item_id, value, source_type) VALUES
    (1, 3, 3400,  '仮の値'),
    (7, 3, 4500,  '仮の値'),
    (3, 1,    1.9, '仮の値'),
    (3, 2,    2.60, '仮の値'),
    (4, 1,   28.0, '仮の値'),
    (4, 2,    1.29, '仮の値'),
    (5, 1,  200,  '仮の値'),
    (8, 1,   60,  '仮の値'),
    (6, 4,   15,  '仮の値');

-- 粒度分布（パーライトは 5 mm 以下を想定）
INSERT INTO material_gradings (material_id, sieve_mm, passing_pct) VALUES
    -- 細骨材（砂）
    (3, 10, 100), (3, 5, 97), (3, 2.5, 88), (3, 1.2, 68),
    (3, 0.6, 46), (3, 0.3, 22), (3, 0.15, 6),
    -- 軽量粗骨材
    (4, 25, 100), (4, 20, 100), (4, 15, 95), (4, 10, 44), (4, 5, 3),
    (4, 2.5, 0), (4, 1.2, 0), (4, 0.6, 0), (4, 0.3, 0), (4, 0.15, 0),
    -- 真珠岩パーライト
    (5, 10, 100), (5, 5, 98), (5, 2.5, 80), (5, 1.2, 50),
    (5, 0.6, 28), (5, 0.3, 14), (5, 0.15, 6),
    -- 黒曜石パーライト
    (8, 10, 100), (8, 5, 95), (8, 2.5, 60), (8, 1.2, 25),
    (8, 0.6, 10), (8, 0.3, 5), (8, 0.15, 2);

-- 分野
INSERT INTO mix_domains (name) VALUES
    ('コンクリート');  -- 1

-- 配合の種類
INSERT INTO mix_types (name, domain_id) VALUES
    ('断熱コンクリート', 1);  -- 1

-- 1 番は、2 番（基本配合）を元にした配合
-- P:C は真珠岩パーライトとセメントのかさ容積比（セメントは 25 kg = 16.6 L）
INSERT INTO mixes (name, base_mix_id, air_content_pct, status, mix_type_id) VALUES
    ('パーライトコンクリート（P:C=6:1）',   2,    24.6, '試験済み', 1),  -- 1
    ('パーライトコンクリート（P:C=4.5:1）', NULL, 15.7, '試験済み', 1);  -- 2

INSERT INTO mix_materials (mix_id, material_id, ratio) VALUES
    (1, 1, 100), (1, 2, 50), (1, 5, 44), (1, 6, 0.05),
    (2, 1, 100), (2, 2, 55), (2, 5, 33), (2, 6, 0.05);

INSERT INTO batches (mix_id, batch_no, mixed_on, room_temperature_c) VALUES
    (1, 1, '2026-10-05', 20.0),  -- 1
    (2, 1, '2026-10-06', 20.0);  -- 2

-- 砂と粗骨材は使わない
-- 練混ぜは 1 回 40 L。パーライトは絶乾で計量。水以外の計量値は単位量 × 0.04
-- 水の計量値には、パーライトの吸水分を足す（架空。約 195・140 kg/m³）
-- 配合の単位量の水は有効水量
INSERT INTO batch_materials (batch_id, material_id, weighed_kg, moisture_pct) VALUES
    (1, 1, 9.997, NULL), (1, 2, 12.800, NULL), (1, 5, 4.399, 0.0), (1, 6, 0.005, NULL),
    (2, 1, 13.397, NULL), (2, 2, 12.975, NULL), (2, 5, 4.421, 0.0), (2, 6, 0.007, NULL);

INSERT INTO curing_conditions (name) VALUES
    ('20℃ 水中'),                     -- 1
    ('20℃ 60%RH 気中'),               -- 2
    ('20℃ 水中 7 日の後に気中');      -- 3（未使用）

INSERT INTO curing_steps
    (curing_condition_id, step_no, method, temperature_c, humidity_pct, duration_days)
VALUES
    (1, 1, '水中', 20.0, NULL, NULL),
    (2, 1, '気中', 20.0, 60.0, NULL),
    (3, 1, '水中', 20.0, NULL, 7),
    (3, 2, '気中', 20.0, 60.0, NULL);

INSERT INTO properties (name, unit) VALUES
    ('圧縮強度',   'N/mm²'),    -- 1
    ('熱伝導率',   'W/mK'),     -- 2（断熱性能の指標）
    ('比重',       '水=1'),     -- 3
    ('スランプ',   'cm'),       -- 4
    ('空気量',     '%');        -- 5

-- コンクリートの分野で表示する物性（比重・圧縮強度・熱伝導率の順）
INSERT INTO domain_properties (domain_id, property_id, display_order) VALUES
    (1, 3, 1),
    (1, 1, 2),
    (1, 2, 3);

INSERT INTO test_methods (property_id, name) VALUES
    (1, '圧縮試験'),          -- 1
    (2, '熱流計法'),          -- 2
    (3, '質量と寸法の測定'),  -- 3
    (4, 'スランプ試験'),      -- 4
    (5, '容積方法');          -- 5

-- 供試体は練混ぜごとに 9 個（1〜5 は圧縮の円柱、6〜9 は熱伝導率と比重の平板）
-- id は (練混ぜの id - 1) × 9 + 番号。
INSERT INTO specimens (batch_id, curing_condition_id, specimen_no, shape) VALUES
    (1, 1, 1, '円柱 φ100×200 mm'),
    (1, 1, 2, '円柱 φ100×200 mm'),
    (1, 1, 3, '円柱 φ100×200 mm'),
    (1, 2, 4, '円柱 φ100×200 mm'),
    (1, 2, 5, '円柱 φ100×200 mm'),
    (1, 1, 6, '平板 300×300×50 mm'),
    (1, 1, 7, '平板 300×300×50 mm'),
    (1, 2, 8, '平板 300×300×50 mm'),
    (1, 2, 9, '平板 300×300×50 mm'),
    (2, 1, 1, '円柱 φ100×200 mm'),
    (2, 1, 2, '円柱 φ100×200 mm'),
    (2, 1, 3, '円柱 φ100×200 mm'),
    (2, 2, 4, '円柱 φ100×200 mm'),
    (2, 2, 5, '円柱 φ100×200 mm'),
    (2, 1, 6, '平板 300×300×50 mm'),
    (2, 1, 7, '平板 300×300×50 mm'),
    (2, 2, 8, '平板 300×300×50 mm'),
    (2, 2, 9, '平板 300×300×50 mm');

-- 仮の値は、比重と圧縮強度が大きいほど熱伝導率も大きい
INSERT INTO test_results (specimen_id, test_method_id, age_days, moisture_state, value) VALUES
    -- 圧縮強度（円柱）
    (1, 1,  7, '湿潤', 0.700), (5, 1,  7, '気乾', 0.650), (10, 1,  7, '湿潤', 1.550),
    (14, 1,  7, '気乾', 1.500),
    (2, 1, 28, '湿潤', 1.050), (3, 1, 28, '湿潤', 0.950), (4, 1, 28, '気乾', 0.900),
    (11, 1, 28, '湿潤', 2.360), (12, 1, 28, '湿潤', 2.240), (13, 1, 28, '気乾', 2.010),
    -- 熱伝導率（平板）
    (6, 2,  7, '絶乾', 0.087), (8, 2,  7, '絶乾', 0.086), (15, 2,  7, '絶乾', 0.105),
    (17, 2,  7, '絶乾', 0.104),
    (7, 2, 28, '絶乾', 0.090), (9, 2, 28, '絶乾', 0.087), (16, 2, 28, '絶乾', 0.110),
    (18, 2, 28, '絶乾', 0.107),
    -- 比重（熱伝導率と同じ平板）
    (6, 3,  7, '絶乾', 0.427), (8, 3,  7, '絶乾', 0.426), (15, 3,  7, '絶乾', 0.527),
    (17, 3,  7, '絶乾', 0.526),
    (7, 3, 28, '絶乾', 0.430), (9, 3, 28, '絶乾', 0.428), (16, 3, 28, '絶乾', 0.530),
    (18, 3, 28, '絶乾', 0.528);

-- 練った直後の測定（スランプと空気量）
INSERT INTO batch_results (batch_id, test_method_id, value) VALUES
    (1, 4, 15.5), (1, 5, 24.4),
    (2, 4, 15.0), (2, 5, 15.9);

-- ============================================================
-- 取得の確認（テーブルを結合する）
-- ============================================================

-- 配合レシピ: どの配合に、どの材料を、どの比率で使うか。単位量は 1 m³ あたりの kg。
SELECT mt.name    AS "種類",
       m.name     AS "配合",
       mat.name   AS "材料",
       maker.name AS "製造会社",
       mm.ratio   AS "比率(C=100)",
       ROUND(u.unit_kg_per_m3, 1) AS "単位量(kg/m³)"
FROM mix_materials    AS mm
JOIN mixes            AS m   ON m.id = mm.mix_id
JOIN mix_types        AS mt  ON mt.id = m.mix_type_id
JOIN materials        AS mat ON mat.id = mm.material_id
LEFT JOIN companies   AS maker ON maker.id = mat.manufacturer_id
JOIN mix_unit_amounts AS u   ON u.mix_id = mm.mix_id AND u.material_id = mm.material_id
ORDER BY m.id, mat.id;

-- 基本との差: 元にした配合と比率が違う材料だけを出す（片方にしかない材料も出す）
SELECT child.name AS "配合",
       base.name  AS "元の配合",
       mat.name   AS "材料",
       maker.name AS "製造会社",
       d.base_ratio AS "元の比率",
       d.ratio      AS "比率"
FROM mixes AS child
JOIN mixes AS base ON base.id = child.base_mix_id
CROSS JOIN LATERAL (
    SELECT material_id, b.ratio AS base_ratio, c.ratio
    FROM (SELECT material_id, ratio FROM mix_materials WHERE mix_id = base.id)  AS b
    FULL JOIN
         (SELECT material_id, ratio FROM mix_materials WHERE mix_id = child.id) AS c
         USING (material_id)
) AS d
JOIN materials AS mat ON mat.id = d.material_id
LEFT JOIN companies AS maker ON maker.id = mat.manufacturer_id
WHERE d.base_ratio IS DISTINCT FROM d.ratio
ORDER BY child.id, mat.id;

-- 材料の荷姿と単価: 荷姿のない材料も出す（LEFT JOIN）
SELECT mat.name         AS "材料",
       maker.name       AS "製造会社",
       p.package_type   AS "荷姿",
       p.content_amount AS "内容量",
       p.content_unit   AS "単位",
       p.price_yen      AS "単価(円・税抜)",
       ROUND(k.yen_per_kg, 1) AS "kg単価(円・税抜)",
       seller.name      AS "仕入先",
       p.price_date     AS "基準日"
FROM materials              AS mat
LEFT JOIN companies         AS maker  ON maker.id = mat.manufacturer_id
LEFT JOIN material_packages AS p      ON p.material_id = mat.id
LEFT JOIN package_kg_prices AS k      ON k.package_id = p.id
LEFT JOIN companies         AS seller ON seller.id = p.supplier_id
ORDER BY mat.id, p.id;

-- 材料費: 最新の単価のうち、最安の kg 単価で計算する
-- 費用に含められない材料は、名前を出す
WITH latest AS (
    SELECT DISTINCT ON (material_id, supplier_id, package_type, content_amount, content_unit) id
    FROM material_packages
    ORDER BY material_id, supplier_id, package_type, content_amount, content_unit, price_date DESC
),
cheapest AS (
    SELECT k.material_id, MIN(k.yen_per_kg) AS yen_per_kg
    FROM package_kg_prices AS k
    JOIN latest            AS l ON l.id = k.package_id
    GROUP BY k.material_id
)
SELECT m.name AS "配合",
       ROUND(SUM(u.unit_kg_per_m3 * c.yen_per_kg)) AS "材料費(円/m³・税抜)",
       string_agg(mat.name || COALESCE('（' || maker.name || '）', ''), '、' ORDER BY mat.id)
           FILTER (WHERE c.yen_per_kg IS NULL) AS "含まない材料(単価なし・換算不可)"
FROM mix_unit_amounts AS u
JOIN mixes            AS m   ON m.id = u.mix_id
JOIN materials        AS mat ON mat.id = u.material_id
LEFT JOIN companies   AS maker ON maker.id = mat.manufacturer_id
LEFT JOIN cheapest    AS c   ON c.material_id = u.material_id
GROUP BY m.id
ORDER BY m.id;

-- 材料の項目: 材料ごとに、持っている項目の値を出す
SELECT mat.name       AS "材料",
       maker.name     AS "製造会社",
       i.name         AS "項目",
       s.value        AS "値",
       i.unit         AS "単位",
       s.source_type  AS "出どころ"
FROM material_specs AS s
JOIN materials      AS mat ON mat.id = s.material_id
JOIN spec_items     AS i   ON i.id = s.spec_item_id
LEFT JOIN companies AS maker ON maker.id = mat.manufacturer_id
ORDER BY mat.id, i.id;

-- 粒度分布から出す最大寸法と粗粒率
SELECT mat.name                    AS "材料",
       maker.name                  AS "製造会社",
       g.max_size_mm               AS "最大寸法(mm)",
       ROUND(g.fineness_modulus, 2) AS "粗粒率"
FROM material_grading_summary AS g
JOIN materials                AS mat ON mat.id = g.material_id
LEFT JOIN companies           AS maker ON maker.id = mat.manufacturer_id
ORDER BY mat.id;

-- 性能: 配合・養生・材齢ごとの測定値の平均（含水状態と測定方法が違う値は混ぜない）
SELECT m.name               AS "配合",
       c.name               AS "養生",
       r.age_days           AS "材齢(日)",
       p.name               AS "項目",
       t.name               AS "測定方法",
       r.moisture_state     AS "含水状態",
       ROUND(AVG(r.value), 3) AS "平均値",
       p.unit               AS "単位",
       COUNT(*)             AS "本数"
FROM test_results      AS r
JOIN specimens         AS s ON s.id = r.specimen_id
JOIN batches           AS b ON b.id = s.batch_id
JOIN mixes             AS m ON m.id = b.mix_id
JOIN curing_conditions AS c ON c.id = s.curing_condition_id
JOIN test_methods      AS t ON t.id = r.test_method_id
JOIN properties        AS p ON p.id = t.property_id
GROUP BY m.id, c.id, p.id, t.id, r.age_days, r.moisture_state
ORDER BY p.id, m.id, c.id, r.age_days, t.id, r.moisture_state;

-- 配合・養生・材齢ごとに、比重・圧縮強度・熱伝導率を 1 行にする
-- 熱伝導率（W/mK）は小さいほど高断熱。比重と熱伝導率は絶乾の値
-- 測定方法は、比重が「質量と寸法の測定」、圧縮強度が「圧縮試験」、熱伝導率が「熱流計法」の値だけを使う。
SELECT m.name     AS "配合",
       c.name     AS "養生",
       r.age_days AS "材齢(日)",
       ROUND(AVG(r.value) FILTER (WHERE p.name = '比重' AND t.name = '質量と寸法の測定'
                                    AND r.moisture_state = '絶乾'), 3) AS "比重",
       ROUND(AVG(r.value) FILTER (WHERE p.name = '圧縮強度'
                                    AND t.name = '圧縮試験'), 1)       AS "圧縮強度(N/mm²)",
       string_agg(DISTINCT r.moisture_state, '・')
           FILTER (WHERE p.name = '圧縮強度' AND t.name = '圧縮試験')  AS "圧縮の含水状態",
       ROUND(AVG(r.value) FILTER (WHERE p.name = '熱伝導率' AND t.name = '熱流計法'
                                    AND r.moisture_state = '絶乾'), 3) AS "熱伝導率(W/mK)"
FROM test_results      AS r
JOIN specimens         AS s ON s.id = r.specimen_id
JOIN batches           AS b ON b.id = s.batch_id
JOIN mixes             AS m ON m.id = b.mix_id
JOIN curing_conditions AS c ON c.id = s.curing_condition_id
JOIN test_methods      AS t ON t.id = r.test_method_id
JOIN properties        AS p ON p.id = t.property_id
GROUP BY m.id, c.id, r.age_days
ORDER BY "比重" DESC;
