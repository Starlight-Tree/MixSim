"""交差検証。配合を 7 組に分け、1 組を隠して学習し、隠した配合を予測して比べる。

ここで出る誤差は、synthetic.py の式から作った値に対する物。現実のコンクリートに対する精度ではない。
"""

from __future__ import annotations

from collections.abc import Iterator
from dataclasses import dataclass

import numpy as np
from sklearn.linear_model import LinearRegression
from sklearn.model_selection import KFold

from .mix import AGES, CURINGS
from .model import PROPERTIES, Model, features
from .synthetic import Row

FOLDS = 7


@dataclass(frozen=True)
class Score:
    count: int
    error: float  # 予測とのずれ（絶対値）の平均
    error_pct: float  # ずれ ÷ 値 の平均（%）
    in_range_pct: float  # 95% の幅に入った割合（%）
    linear_error: float  # 単純な直線の式の、ずれの平均


def split_by_mix(rows: list[Row]) -> Iterator[tuple[list[Row], list[Row]]]:
    """（学習用, 確認用）の組。同じ配合の行は、必ず同じ側に入る。"""
    numbers = np.array(sorted({r.mix_no for r in rows}))
    for _, held_out in KFold(FOLDS, shuffle=True, random_state=0).split(numbers):
        hidden = set(numbers[held_out].tolist())
        yield [r for r in rows if r.mix_no not in hidden], [r for r in rows if r.mix_no in hidden]


def cross_validate(rows: list[Row], registered: list[Row] | None = None) -> dict[str, Score]:
    """隠して当てるのは、いつも rows の配合だけ。registered（画面から登録した値）は、いつも学習する側に入れる。

    隠す配合と組の分け方が変わらないので、登録した値が違うモデルの誤差どうしを、そのまま比べられる。
    """
    found: dict[str, list[tuple[float, float, bool, float]]] = {prop: [] for prop in PROPERTIES}
    for train, test in split_by_mix(rows):
        model = Model.train(train, registered or [])
        train = train + (registered or [])
        for curing in CURINGS:
            for age in AGES:
                known = [r for r in train if (r.curing, r.age_days) == (curing, age)]
                hidden = [r for r in test if (r.curing, r.age_days) == (curing, age)]
                predicted = [model.predict(r.mix, curing, age) for r in hidden]
                for prop in PROPERTIES:
                    line = LinearRegression().fit([features(r.mix) for r in known], [getattr(r, prop) for r in known])
                    by_line = line.predict([features(r.mix) for r in hidden])
                    for r, p, from_line in zip(hidden, predicted, by_line, strict=True):
                        actual = getattr(r, prop)
                        error = abs(p[prop].value - actual)
                        found[prop].append((error, error / actual, p[prop].low <= actual <= p[prop].high, abs(from_line - actual)))
    scores = {}
    for prop, items in found.items():
        error, error_ratio, in_range, linear_error = np.mean(items, axis=0)
        scores[prop] = Score(len(items), float(error), float(error_ratio * 100), float(in_range * 100), float(linear_error))
    return scores


def table(scores: dict[str, Score]) -> str:
    units = {"gravity": ("水=1", 4), "conductivity": ("W/mK", 4), "strength": ("N/mm²", 3)}
    lines = [
        "| 物性 | 値の数 | ずれの平均 | ずれの割合 | 95% の幅に入った割合 | 単純な直線の式のずれ | 直線の式との差 |",
        "|---|---:|---:|---:|---:|---:|---:|",
    ]
    for prop, s in scores.items():
        unit, digits = units[prop]
        change = (s.error / s.linear_error - 1) * 100
        lines.append(
            f"| {PROPERTIES[prop]}（{unit}） | {s.count} | {s.error:.{digits}f} | {s.error_pct:.1f}% | {s.in_range_pct:.1f}% "
            f"| {s.linear_error:.{digits}f} | {change:+.0f}% |"
        )
    return "\n".join(lines)
