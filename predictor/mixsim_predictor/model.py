"""学習と予測。ガウス過程（値と一緒に、値の幅も出る回帰）を使う。

養生 2 つ × 材齢 2 つ × 物性 3 つの 12 個のモデルを、別々に学習する。1 つの配合は、どのモデルにも 1 回だけ出る。
（1 つのモデルにまとめると、同じ配合の 4 行を別々の配合のように数えてしまい、幅が狭くなりすぎる）
"""

from __future__ import annotations

import math
from collections.abc import Iterable
from dataclasses import dataclass

import numpy as np
from scipy.stats import t
from sklearn.gaussian_process import GaussianProcessRegressor
from sklearn.gaussian_process.kernels import RBF, ConstantKernel, WhiteKernel
from threadpoolctl import threadpool_limits

from .mix import AGES, AGGREGATES, CEMENTS, CURINGS, Mix, amounts_per_m3
from .synthetic import Row

PROPERTIES = {"gravity": "絶乾比重", "conductivity": "熱伝導率", "strength": "圧縮強度"}
FORMAT = 1  # JSON の形の版

RANGE_LABELS = {
    "volume_ratio": "容積比", "water_cement_pct": "水セメント比", "air_pct": "空気量", "aggregate_bulk_l": "軽量骨材のかさ容積",
}


@dataclass(frozen=True)
class Prediction:
    value: float
    low: float  # 95% の幅
    high: float


@dataclass(frozen=True)
class OutOfRange:
    """学習した範囲の外にある項目。"""

    item: str
    value: float
    low: float  # 学習した範囲
    high: float


def features(mix: Mix) -> list[float]:
    """モデルに渡す数。3 つの量は、大きさをそろえるために割る。材料は 0 か 1。"""
    base_aggregate, *other_aggregates = AGGREGATES
    base_cement, *other_cements = CEMENTS
    return [
        mix.volume_ratio, mix.water_cement_pct / 10, mix.air_pct / 10,
        *(float(mix.aggregate == name) for name in other_aggregates),
        *(float(mix.cement == name) for name in other_cements),
    ]


def range_values(mix: Mix) -> dict[str, float]:
    return {
        "volume_ratio": mix.volume_ratio,
        "water_cement_pct": mix.water_cement_pct,
        "air_pct": mix.air_pct,
        "aggregate_bulk_l": amounts_per_m3(mix).aggregate_bulk_l,
    }


def _fit(x: np.ndarray, y: np.ndarray, kernel) -> GaussianProcessRegressor:
    gp = GaussianProcessRegressor(kernel, normalize_y=True, n_restarts_optimizer=2, random_state=0)
    # データが小さいので、計算のスレッドは 1 本にする（8 本だと、取り合いで約 40 倍遅かった）
    with threadpool_limits(1):
        return gp.fit(x, y)


def _by_mix(rows: Iterable[Row]) -> dict[int, dict[tuple[str, int], Row]]:
    groups: dict[int, dict[tuple[str, int], Row]] = {}
    for r in rows:
        groups.setdefault(r.mix_no, {})[r.curing, r.age_days] = r
    return groups


class Model:
    def __init__(self, mixes: list[Mix], values: dict[tuple[str, int, str], list[float | None]], thetas: dict | None = None):
        """values は mixes と同じ順で、測っていない組は None。thetas（学習済みの係数）があれば、探し直さずにそのまま使う。"""
        self.mixes, self.values = mixes, values
        self._gps, self._spreads = {}, {}
        for key, measured in values.items():
            x = np.array([features(m) for m, v in zip(mixes, measured, strict=True) if v is not None])
            y = [v for v in measured if v is not None]
            # 係数は 3 つだけ（変化の大きさ・なめらかさ・ばらつき）。項目ごとになめらかさを変えると係数が 8 つになり、
            # 42 配合では合わせすぎて、95% の幅に約 90% しか入らなかった
            kernel = ConstantKernel(1.0, (1e-2, 1e3)) * RBF(3.0, (1e-1, 1e3)) + WhiteKernel(1e-2, (1e-5, 1.0))
            # 値は必ず正なので、対数にして学習する（幅の下の端も負にならない）
            if thetas is None:
                self._gps[key] = _fit(x, np.log(y), kernel)
            else:
                fixed = kernel.clone_with_theta(np.array(thetas[key]))
                self._gps[key] = GaussianProcessRegressor(fixed, normalize_y=True, optimizer=None).fit(x, np.log(y))
            # 95% の幅 = 平均 ± この値 × 標準偏差。配合が少ない分だけ、正規分布の 1.96 より少し広くする
            self._spreads[key] = float(t.ppf(0.975, len(y) - 1))
        self.ranges = {}
        for aggregate in AGGREGATES:
            used = [range_values(m) for m in mixes if m.aggregate == aggregate]
            if used:
                self.ranges[aggregate] = {k: (min(u[k] for u in used), max(u[k] for u in used)) for k in RANGE_LABELS}

    @classmethod
    def train(cls, rows: list[Row], registered: Iterable[Row] = ()) -> Model:
        """rows は、どの配合にも養生 × 材齢の 4 組が要る。registered（画面から登録した値）は、欠けた組があってよい。"""
        needed = {(curing, age) for curing in CURINGS for age in AGES}
        for mix_no, group in _by_mix(rows).items():
            if missing := needed - group.keys():
                raise ValueError(f"配合 {mix_no} に、{'・'.join(f'{c} {a} 日' for c, a in sorted(missing))} の値が無い")
        # 番号は、rows と registered で別々に付いている
        groups = [*_by_mix(rows).values(), *_by_mix(registered).values()]
        if unknown := {key for group in groups for key in group} - needed:
            raise ValueError(f"学習できない養生と材齢: {sorted(unknown)}")
        mixes = [next(iter(group.values())).mix for group in groups]
        values = {
            (curing, age, prop): [getattr(group[curing, age], prop) if (curing, age) in group else None for group in groups]
            for curing in CURINGS for age in AGES for prop in PROPERTIES
        }
        return cls(mixes, values)

    def predict(self, mix: Mix, curing: str, age: int) -> dict[str, Prediction]:
        return {prop: found[0] for prop, found in self.predict_many([mix], curing, age, PROPERTIES).items()}

    def predict_many(self, mixes: list[Mix], curing: str, age: int, properties: Iterable[str]) -> dict[str, list[Prediction]]:
        """物性ごとの予測。順は mixes と同じ。"""
        if curing not in CURINGS:
            raise ValueError(f"知らない養生: {curing}（使えるのは {'・'.join(CURINGS)}）")
        if age not in AGES:
            raise ValueError(f"材齢 {age} 日は予測できない（使えるのは {'・'.join(map(str, AGES))} 日）")
        x = np.array([features(m) for m in mixes])
        out = {}
        for prop in properties:
            mean, std = self._gps[curing, age, prop].predict(x, return_std=True)
            out[prop] = [
                Prediction(math.exp(m), math.exp(m - half), math.exp(m + half))
                for m, half in zip(mean.tolist(), (self._spreads[curing, age, prop] * std).tolist())
            ]
        return out

    def out_of_range(self, mix: Mix) -> list[OutOfRange]:
        """学習した範囲の外にある項目（空なら範囲の中）。範囲は軽量骨材ごと。"""
        if mix.aggregate not in self.ranges:
            raise ValueError(f"{mix.aggregate} は学習していない")
        found = []
        for key, value in range_values(mix).items():
            low, high = self.ranges[mix.aggregate][key]
            if not low <= value <= high:
                found.append(OutOfRange(key, value, low, high))
        return found

    def to_json(self) -> dict:
        """学習データと係数。読み戻すと、同じ予測になる。"""
        return {
            "format": FORMAT,
            "mixes": [[m.aggregate, m.cement, m.volume_ratio, m.water_cement_pct, m.air_pct] for m in self.mixes],
            "models": [
                {"curing": curing, "age_days": age, "property": prop, "values": self.values[curing, age, prop], "theta": gp.kernel_.theta.tolist()}
                for (curing, age, prop), gp in self._gps.items()
            ],
            "ranges": self.ranges,
        }

    @classmethod
    def from_json(cls, data: dict) -> Model:
        if data.get("format") != FORMAT:
            raise ValueError(f"読めないモデルの形: {data.get('format')}（この版が読めるのは {FORMAT}）")
        entries = {(m["curing"], m["age_days"], m["property"]): m for m in data["models"]}
        return cls(
            [Mix(*m) for m in data["mixes"]],
            {key: m["values"] for key, m in entries.items()},
            {key: m["theta"] for key, m in entries.items()},
        )
