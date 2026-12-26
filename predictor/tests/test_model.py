import json
from dataclasses import replace

import pytest

from mixsim_predictor.mix import AGES, CURINGS, WATER_CURING, Mix
from mixsim_predictor.model import PROPERTIES, Model
from mixsim_predictor.synthetic import Row

from . import seed

INSIDE = Mix("真珠岩パーライト", "普通ポルトランドセメント", 5, 52, 18.7)


def test_seed_の_4_配合の値が幅に入る(model):
    values = seed.seed_values()
    # 1 配合に、比重 4・熱伝導率 4・強度 5（水中 28 日は 2 本）
    assert len(values) == 4 * 13
    outside = []
    for v in values:
        assert model.out_of_range(v.mix) == [], v
        p = model.predict(v.mix, v.curing, v.age_days)[v.prop]
        if not p.low <= v.value <= p.high:
            outside.append((v.mix_name, v.curing, v.age_days, v.prop, v.value, p))
    assert outside == []


@pytest.mark.parametrize(("change", "items"), [
    ({}, []),
    ({"volume_ratio": 5.9, "air_pct": 24}, []),
    ({"water_cement_pct": 80}, ["water_cement_pct"]),
    ({"volume_ratio": 9, "air_pct": 20}, ["volume_ratio", "aggregate_bulk_l"]),
    # どの値も 1 つずつなら範囲の中でも、軽量骨材が 1 m³ に入りきらない組み合わせ
    ({"volume_ratio": 6.5, "air_pct": 11}, ["aggregate_bulk_l"]),
    # 同じ量でも、範囲は軽量骨材ごとに違う
    ({"aggregate": "発泡スチロールビーズ（50倍）"}, ["water_cement_pct"]),
])
def test_範囲外の項目に印が付く(model, change, items):
    found = model.out_of_range(replace(INSIDE, **change))
    assert [o.item for o in found] == items
    assert all(not o.low <= o.value <= o.high for o in found)


def test_範囲から離れると幅が広がる(model):
    near = model.predict(INSIDE, WATER_CURING, 28)
    far = model.predict(replace(INSIDE, volume_ratio=12, water_cement_pct=80, air_pct=2), WATER_CURING, 28)
    for prop in PROPERTIES:
        assert near[prop].low < near[prop].value < near[prop].high
        assert far[prop].high / far[prop].low > 1.5 * near[prop].high / near[prop].low


def test_学習していない材齢と養生は断る(model):
    with pytest.raises(ValueError, match="材齢 14 日"):
        model.predict(INSIDE, WATER_CURING, 14)
    with pytest.raises(ValueError, match="知らない養生"):
        model.predict(INSIDE, "蒸気養生", 28)


def test_JSON_で保存して読み戻しても同じ予測になる(model):
    restored = Model.from_json(json.loads(json.dumps(model.to_json(), ensure_ascii=False)))
    assert restored.ranges == model.ranges
    for curing in CURINGS:
        for age in AGES:
            before, after = model.predict(INSIDE, curing, age), restored.predict(INSIDE, curing, age)
            for prop in PROPERTIES:
                for part in ("value", "low", "high"):
                    assert getattr(after[prop], part) == pytest.approx(getattr(before[prop], part), rel=1e-9)
    with pytest.raises(ValueError, match="読めないモデルの形"):
        Model.from_json({"format": 0})


def test_登録した値で予測と幅が変わり_欠けた組は元のまま(rows, model):
    # 予測より 15% 強い値を、水中 28 日の 1 組だけ登録する
    before = model.predict(INSIDE, WATER_CURING, 28)
    values = {prop: before[prop].value for prop in PROPERTIES} | {"strength": before["strength"].value * 1.15}
    learned = Model.train(rows, [Row(1, INSIDE, 0, WATER_CURING, 28, **values)])
    after = learned.predict(INSIDE, WATER_CURING, 28)
    assert before["strength"].value < after["strength"].value < values["strength"]
    # 予測どおりの値なら、その配合の幅が狭くなる（離れた値では、ばらつきも大きく見積もるので、広がることがある）
    same = Model.train(rows, [Row(1, INSIDE, 0, WATER_CURING, 28, **{prop: before[prop].value for prop in PROPERTIES})]).predict(INSIDE, WATER_CURING, 28)
    for prop in PROPERTIES:
        assert same[prop].high / same[prop].low < before[prop].high / before[prop].low
    # 登録していない組は、値も幅も変わらない
    assert learned.predict(INSIDE, WATER_CURING, 7) == model.predict(INSIDE, WATER_CURING, 7)
    # 番号が学習データの配合と同じでも、混ざらない。欠けた組があっても、保存して読み戻せる
    assert len(learned.mixes) == len(model.mixes) + 1
    restored = Model.from_json(json.loads(json.dumps(learned.to_json(), ensure_ascii=False, allow_nan=False)))
    assert restored.predict(INSIDE, WATER_CURING, 28)["strength"].value == pytest.approx(after["strength"].value, rel=1e-9)
    assert restored.ranges == learned.ranges


def test_登録した値がなければ_モデルは変わらない(rows, model):
    assert Model.train(rows, []).to_json() == model.to_json()


def test_学習できない材齢の登録は断る(rows):
    with pytest.raises(ValueError, match="学習できない養生と材齢"):
        Model.train(rows, [replace(rows[0], age_days=14)])
