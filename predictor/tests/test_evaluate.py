from mixsim_predictor.evaluate import cross_validate, split_by_mix, table
from mixsim_predictor.mix import AGES, CURINGS, Mix
from mixsim_predictor.synthetic import Row, conductivity_of, gravity_of, strength_of


def test_同じ配合は学習用と確認用に分かれない(rows):
    hidden = []
    for train, test in split_by_mix(rows):
        assert not {r.mix_no for r in train} & {r.mix_no for r in test}
        assert len(train) + len(test) == len(rows)
        hidden += [r.mix_no for r in test]
    # どの配合も、1 回だけ確認用になる（養生 2 × 材齢 2 の 4 行ずつ）
    assert sorted(hidden) == sorted(r.mix_no for r in rows)


def test_隠した配合を直線の式より近く予測し_幅が狭すぎない(rows):
    scores = cross_validate(rows)
    for prop, s in scores.items():
        assert s.count == len(rows), prop
        assert s.error < s.linear_error, prop
        # 乱数を変えた 12 通りのデータでは、平均 約 94%、低いときで 88.7% だった。それより明らかに低ければ、幅が狭すぎる
        assert s.in_range_pct >= 85, prop
    assert len(table(scores).splitlines()) == 2 + len(scores)


def registered(strength: float = 1.0) -> list[Row]:
    """データの元の式どおりの値（強度だけ、strength 倍にする）。"""
    mix = Mix("真珠岩パーライト", "普通ポルトランドセメント", 5, 52, 18.7)
    rows = []
    for curing in CURINGS:
        for age in AGES:
            gravity = gravity_of(mix, curing, age)
            rows.append(Row(1, mix, 0, curing, age, gravity, conductivity_of(gravity, curing, age), strength_of(mix, curing, age) * strength))
    return rows


def test_登録した値は_いつも学習する側に入り_外れた値だけが誤差を悪くする(rows):
    base = cross_validate(rows)
    good, bad = cross_validate(rows, registered()), cross_validate(rows, registered(strength=2))
    for prop, s in base.items():
        # 隠す配合は、登録があっても同じ
        assert good[prop].count == bad[prop].count == s.count
        # 0.2 は、API が切り替えをやめる線（backend/retrain.go の worseErrorPct）
        assert good[prop].error_pct - s.error_pct < 0.1, prop
    assert bad["strength"].error_pct - base["strength"].error_pct > 0.2
    assert abs(bad["gravity"].error_pct - base["gravity"].error_pct) < 0.1
