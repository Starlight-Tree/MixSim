from mixsim_predictor.evaluate import cross_validate, split_by_mix, table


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
