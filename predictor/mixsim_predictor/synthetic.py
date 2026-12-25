"""学習用の架空データを作る。

式は、seed.sql の断熱 4 配合（値はすべて架空）の近くを通るように自分で決めた物。
現実のコンクリートの性質を表す式ではない。
"""

from __future__ import annotations

import csv
import math
from dataclasses import dataclass
from pathlib import Path

import numpy as np
from scipy.stats import qmc

from .mix import AGES, CEMENTS, CURINGS, WATER_CURING, Mix, amounts_per_m3

DATA_PATH = Path(__file__).resolve().parent.parent / "data" / "training.csv"
SQL_PATH = Path(__file__).resolve().parents[2] / "backend" / "seed" / "training.sql"
SEED = 20261226
MIXES_PER_AGGREGATE = 14

PERLITE_A, PERLITE_B, BEADS = "真珠岩パーライト", "黒曜石パーライト", "発泡スチロールビーズ（50倍）"
NORMAL, EARLY = CEMENTS

# 軽量骨材ごとの、配合を作る範囲: 容積比、水セメント比（%）、空気量（%）、1 m³ のかさ容積（L）
# かさ容積で絞るのは、軽量骨材が入りきらない配合や、すき間だらけの配合を除くため
DESIGN = {
    PERLITE_A: ((3.5, 7.0), (45, 65), (5, 32), (850, 1100)),
    PERLITE_B: ((2.5, 5.5), (40, 60), (3, 25), (800, 1100)),
    BEADS: ((3.0, 6.0), (28, 45), (5, 28), (850, 1100)),
}

# 強度の係数（骨材による違い）と、材齢 7 日 ÷ 28 日の比（セメントによる違い）
STRENGTH_FACTOR = {PERLITE_A: 126.0, PERLITE_B: 129.0, BEADS: 35.0}
STRENGTH_CEMENT = {NORMAL: 1.0, EARLY: 1.05}
STRENGTH_7_DAYS = {NORMAL: 0.69, EARLY: 0.78}

# ばらつき（対数の標準偏差。ほぼ割合）。配合ごとに 1 回と、測定ごとに 1 回かける
MIX_SCATTER = {"gravity": 0.012, "conductivity": 0.025, "strength": 0.06, "absorbed": 0.05}
TEST_SCATTER = {"gravity": 0.003, "conductivity": 0.012, "strength": 0.03}

FIELDS = (
    "mix_no", "aggregate", "cement", "volume_ratio", "water_cement_pct", "air_pct", "absorbed_water_kg_per_m3",
    "curing", "age_days", "gravity", "conductivity", "strength",
)


@dataclass(frozen=True)
class Row:
    """1 行 = 配合 × 養生 × 材齢。"""

    mix_no: int
    mix: Mix
    absorbed_water_kg_per_m3: float  # 軽量骨材が吸う水（予測にはまだ使わない）
    curing: str
    age_days: int
    gravity: float  # 絶乾比重（水=1）
    conductivity: float  # 熱伝導率（W/mK。平均温度 23℃・絶乾）
    strength: float  # 圧縮強度（N/mm²。水中養生は湿潤、気中養生は気乾）


def gravity_of(mix: Mix, curing: str, age: int) -> float:
    """絶乾比重。セメントと、セメントが取り込んだ水と、軽量骨材の質量の合計。"""
    a = amounts_per_m3(mix)
    bound_water = min(0.27, 0.006 * mix.water_cement_pct)  # セメント 1 に対する質量
    value = (a.cement_kg * (1 + bound_water) + a.aggregate_kg) / 1000
    if age == 7:
        value *= 0.993
    if curing != WATER_CURING:
        value *= 0.995
    return value


def conductivity_of(gravity: float, curing: str, age: int) -> float:
    """熱伝導率。絶乾比重の 3 乗で大きくなる。"""
    value = 0.066 + 0.292 * gravity**3
    if age == 7:
        value *= 0.967
    if curing != WATER_CURING:
        value *= 0.985 if age == 7 else 0.975
    return value


def strength_of(mix: Mix, curing: str, age: int) -> float:
    """圧縮強度。セメントの体積 ÷（セメント＋水＋空気）が大きいほど強く、軽量骨材が多いほど弱い。"""
    a = amounts_per_m3(mix)
    dense = a.cement_volume / (a.cement_volume + a.water_volume + a.air_volume)
    value = STRENGTH_FACTOR[mix.aggregate] * STRENGTH_CEMENT[mix.cement] * dense**2.78
    value *= math.exp(-2 * (a.aggregate_volume - 0.55))
    if age == 7:
        value *= STRENGTH_7_DAYS[mix.cement]
    if curing != WATER_CURING:
        value *= 0.935 if age == 7 else 0.88
    return value


def absorbed_water_of(mix: Mix) -> float:
    """1 m³ の軽量骨材が吸う水（kg）。ビーズは吸わない。"""
    per_kg = {
        PERLITE_A: 1.27 + 0.33 * (mix.volume_ratio - 4.5),
        PERLITE_B: 1.05 + 0.1 * (mix.volume_ratio - 3),
        BEADS: 0.0,
    }[mix.aggregate]
    return amounts_per_m3(mix).aggregate_kg * per_kg


def design_mixes(rng: np.random.Generator) -> list[Mix]:
    """範囲の中へ、偏りの少ない並び（ハルトン列）で配合を置く。"""
    mixes = []
    for aggregate, (*box, (bulk_min, bulk_max)) in DESIGN.items():
        cements = rng.permutation([NORMAL, EARLY] * (MIXES_PER_AGGREGATE // 2))
        points = qmc.Halton(d=3, rng=rng)
        low, high = zip(*box)
        accepted = 0
        while accepted < MIXES_PER_AGGREGATE:
            ratio, water, air = qmc.scale(points.random(1), low, high)[0]
            mix = Mix(aggregate, str(cements[accepted]), round(float(ratio), 1), round(float(water)), round(float(air), 1))
            if bulk_min <= amounts_per_m3(mix).aggregate_bulk_l <= bulk_max:
                mixes.append(mix)
                accepted += 1
    return mixes


def generate(seed: int = SEED) -> list[Row]:
    rng = np.random.default_rng(seed)
    rows = []
    for mix_no, mix in enumerate(design_mixes(rng), start=1):
        by_mix = {name: math.exp(rng.normal(0, sd)) for name, sd in MIX_SCATTER.items()}
        absorbed = round(absorbed_water_of(mix) * by_mix["absorbed"], 1)
        for curing in CURINGS:
            for age in AGES:
                by_test = {name: math.exp(rng.normal(0, sd)) for name, sd in TEST_SCATTER.items()}
                gravity = gravity_of(mix, curing, age) * by_mix["gravity"]
                conductivity = conductivity_of(gravity, curing, age) * by_mix["conductivity"]
                strength = strength_of(mix, curing, age) * by_mix["strength"]
                rows.append(Row(
                    mix_no, mix, absorbed, curing, age,
                    gravity=round(gravity * by_test["gravity"], 3),
                    conductivity=round(conductivity * by_test["conductivity"], 3),
                    strength=round(strength * by_test["strength"], 2),
                ))
    return rows


def save(rows: list[Row], path: Path = DATA_PATH) -> None:
    with path.open("w", encoding="utf-8", newline="") as f:
        out = csv.writer(f, lineterminator="\n")
        out.writerow(FIELDS)
        for r in rows:
            m = r.mix
            out.writerow((
                r.mix_no, m.aggregate, m.cement, m.volume_ratio, m.water_cement_pct, m.air_pct, r.absorbed_water_kg_per_m3,
                r.curing, r.age_days, r.gravity, r.conductivity, r.strength,
            ))


def load(path: Path = DATA_PATH) -> list[Row]:
    with path.open(encoding="utf-8", newline="") as f:
        return [row_from(r) for r in csv.DictReader(f)]


def row_from(r: dict) -> Row:
    """FIELDS の名前で引ける 1 行（CSV か、/train の JSON）から作る。"""
    row = Row(
        int(r["mix_no"]),
        Mix(r["aggregate"], r["cement"], float(r["volume_ratio"]), float(r["water_cement_pct"]), float(r["air_pct"])),
        float(r["absorbed_water_kg_per_m3"]), r["curing"], int(r["age_days"]),
        float(r["gravity"]), float(r["conductivity"]), float(r["strength"]),
    )
    # 対数にして学習するので、正の数だけ（NaN は比較が必ず偽になる）
    if not all(0 < value < math.inf for value in (row.gravity, row.conductivity, row.strength)):
        raise ValueError(f"配合 {row.mix_no} の測定値が、正の数ではない")
    return row


def to_sql(rows: list[Row]) -> str:
    """`api seed` が入れる SQL。材料・養生・物性は名前で引く（無ければ NOT NULL の違反で止まる）。"""
    mixes = {r.mix_no: r for r in rows}
    mix_lines = ",\n".join(
        f"    ({no}, '{r.mix.aggregate}', '{r.mix.cement}', {r.mix.volume_ratio:g}, {r.mix.water_cement_pct:g}, {r.mix.air_pct:g}, "
        f"{r.absorbed_water_kg_per_m3:g})"
        for no, r in mixes.items()
    )
    result_lines = ",\n".join(
        f"    ({r.mix_no}, '{r.curing}', {r.age_days}, {r.gravity:g}, {r.conductivity:g}, {r.strength:g})" for r in rows
    )
    return f"""\
-- 予測（predictor/）の学習データ。断熱コンクリートの {len(mixes)} 配合。値は、自分で決めた式から出した架空の値。
-- predictor/ の `python -m mixsim_predictor generate` が書き出す。手で直さない。
-- `api seed` が、学習データの表が空のときに入れる。

INSERT INTO training_mixes
    (id, aggregate_id, cement_id, volume_ratio, water_cement_pct, air_content_pct, absorbed_water_kg_per_m3)
SELECT v.id,
       (SELECT id FROM materials WHERE name = v.aggregate),
       (SELECT id FROM materials WHERE name = v.cement),
       v.volume_ratio, v.water_cement_pct, v.air_content_pct, v.absorbed_water_kg_per_m3
FROM (VALUES
{mix_lines}
) AS v (id, aggregate, cement, volume_ratio, water_cement_pct, air_content_pct, absorbed_water_kg_per_m3);

INSERT INTO training_results
    (training_mix_id, curing_condition_id, property_id, age_days, value)
SELECT v.training_mix_id,
       (SELECT id FROM curing_conditions WHERE name = v.curing),
       (SELECT id FROM properties WHERE name = x.property),
       v.age_days, x.value
FROM (VALUES
{result_lines}
) AS v (training_mix_id, curing, age_days, gravity, conductivity, strength)
CROSS JOIN LATERAL (VALUES ('比重', v.gravity), ('熱伝導率', v.conductivity), ('圧縮強度', v.strength)) AS x (property, value);
"""


def save_sql(rows: list[Row], path: Path = SQL_PATH) -> None:
    path.write_text(to_sql(rows), encoding="utf-8")
