-- 物性の予測（predictor/）に使う表と列。架空の学習データ、学習したモデル、その誤差、予測の幅。
-- 予測の表（0001 の prediction_models・prediction_targets・predictions）は、まだ空なので、必須の列をそのまま足す。

-- 学習データの配合（断熱コンクリートだけ）。登録の配合（mixes）とは別で、画面の一覧・ガイド・チャットには出ない
-- id は predictor/data/training.csv の mix_no
CREATE TABLE training_mixes (
    id                       INTEGER PRIMARY KEY,
    aggregate_id             INTEGER NOT NULL REFERENCES materials (id),
    cement_id                INTEGER NOT NULL REFERENCES materials (id),
    -- P:C・B:C（かさ容積の比。セメントが 1）
    volume_ratio             NUMERIC(4,1) NOT NULL CHECK (volume_ratio > 0),
    -- 有効水量の比（軽量骨材が吸う水は入れない）
    water_cement_pct         NUMERIC(4,1) NOT NULL CHECK (water_cement_pct > 0),
    air_content_pct          NUMERIC(4,1) NOT NULL CHECK (air_content_pct >= 0 AND air_content_pct < 100),
    absorbed_water_kg_per_m3 NUMERIC(6,1) NOT NULL CHECK (absorbed_water_kg_per_m3 >= 0)
);

-- 学習データの物性の値。比重と熱伝導率（平均温度 23℃）は絶乾、圧縮強度は水中養生が湿潤・気中養生が気乾
CREATE TABLE training_results (
    training_mix_id     INTEGER NOT NULL REFERENCES training_mixes (id),
    curing_condition_id INTEGER NOT NULL REFERENCES curing_conditions (id),
    property_id         INTEGER NOT NULL REFERENCES properties (id),
    age_days            INTEGER NOT NULL CHECK (age_days >= 1),
    value               NUMERIC(10,3) NOT NULL CHECK (value > 0),
    PRIMARY KEY (training_mix_id, curing_condition_id, property_id, age_days)
);

-- 学習したモデル（predictor の /train が返す JSON）。予測のたびに、そのまま predictor に渡す
ALTER TABLE prediction_models
    ADD COLUMN model      JSONB NOT NULL,
    ADD COLUMN trained_at TIMESTAMPTZ NOT NULL DEFAULT now();

-- モデルの誤差。配合ごとに分けた交差検証で、隠した配合を予測して比べた値
-- 学習データが架空なので、現実のコンクリートに対する精度ではない
-- mean_error はずれの平均（物性の単位）、mean_error_pct はずれの割合の平均、in_range_pct は 95% の幅に入った割合
ALTER TABLE prediction_targets
    ADD COLUMN mean_error     NUMERIC(10,4) NOT NULL CHECK (mean_error >= 0),
    ADD COLUMN mean_error_pct NUMERIC(6,1) NOT NULL CHECK (mean_error_pct >= 0),
    ADD COLUMN in_range_pct   NUMERIC(4,1) NOT NULL CHECK (in_range_pct BETWEEN 0 AND 100);

-- 予測の 95% の幅
ALTER TABLE predictions
    ADD COLUMN low  NUMERIC(10,3) NOT NULL,
    ADD COLUMN high NUMERIC(10,3) NOT NULL,
    ADD CHECK (low <= value AND value <= high);
