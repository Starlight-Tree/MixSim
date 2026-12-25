from collections import Counter

import pytest

from mixsim_predictor import synthetic
from mixsim_predictor.mix import AGES, AGGREGATES, CURINGS

from . import seed


def test_作り直しても同じデータになる(rows):
    assert synthetic.generate() == rows


def test_api_seed_が入れる_SQL_は学習データと同じ(rows):
    assert synthetic.SQL_PATH.read_text(encoding="utf-8") == synthetic.to_sql(rows)


def test_配合は_42_件で_養生と材齢がそろっている(rows):
    mixes = {r.mix_no: r.mix for r in rows}
    assert Counter(m.aggregate for m in mixes.values()) == dict.fromkeys(AGGREGATES, 14)
    assert len(set(mixes.values())) == 42
    assert sorted((r.mix_no, r.curing, r.age_days) for r in rows) == sorted((n, c, a) for n in mixes for c in CURINGS for a in AGES)
    assert all(min(r.gravity, r.conductivity, r.strength) > 0 for r in rows)


def test_式は_seed_の_4_配合の近くを通る():
    for v in seed.seed_values():
        gravity = synthetic.gravity_of(v.mix, v.curing, v.age_days)
        by_formula = {
            "gravity": gravity,
            "conductivity": synthetic.conductivity_of(gravity, v.curing, v.age_days),
            "strength": synthetic.strength_of(v.mix, v.curing, v.age_days),
        }[v.prop]
        assert by_formula == pytest.approx(v.value, rel=0.1), v


def test_seed_の_4_配合は学習データに入れていない(rows):
    known = {(m.aggregate, m.cement, round(m.volume_ratio, 1), round(m.water_cement_pct), m.air_pct) for m in (r.mix for r in rows)}
    for m in seed.insulating_mixes().values():
        assert (m.aggregate, m.cement, round(m.volume_ratio, 1), round(m.water_cement_pct), m.air_pct) not in known
