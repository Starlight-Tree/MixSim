"""配合の形と、1 m³ あたりの量の計算。

材料と養生の名前・比重・単位容積質量は backend/seed/seed.sql と同じ（違えば tests/test_mix.py が落ちる）。
"""

from __future__ import annotations

from dataclasses import dataclass

# 名前: (比重, 単位容積質量 kg/L)
AGGREGATES = {
    "真珠岩パーライト": (0.2, 0.11),
    "黒曜石パーライト": (0.3, 0.18),
    "発泡スチロールビーズ（50倍）": (0.021, 0.013),
}
# 名前: 比重
CEMENTS = {
    "普通ポルトランドセメント": 3.16,
    "早強ポルトランドセメント": 3.14,
}
WATER_CURING = "20℃ 水中"
AIR_CURING = "20℃ 60%RH 気中"
CURINGS = (WATER_CURING, AIR_CURING)
AGES = (7, 28)

# セメント 25 kg = 16.6 L（backend/chat_data.go の cementLitresPerKg と同じ）
CEMENT_LITRES_PER_KG = 16.6 / 25
# AE剤は、どの配合もセメント 100 に対して 0.05（seed.sql の断熱 4 配合と同じ）
AE_RATIO, AE_GRAVITY = 0.05, 1.04


@dataclass(frozen=True)
class Mix:
    aggregate: str
    cement: str
    volume_ratio: float  # P:C・B:C（かさ容積の比。セメントが 1）
    water_cement_pct: float  # 水セメント比（質量の比 %。軽量骨材が吸う水は入れない）
    air_pct: float  # 空気量（%。気泡とすき間の合計）

    def __post_init__(self) -> None:
        if self.aggregate not in AGGREGATES:
            raise ValueError(f"知らない軽量骨材: {self.aggregate}（使えるのは {'・'.join(AGGREGATES)}）")
        if self.cement not in CEMENTS:
            raise ValueError(f"知らないセメント: {self.cement}（使えるのは {'・'.join(CEMENTS)}）")
        # NaN は比較が必ず偽になるので、ここで一緒に断る
        if not (0 < self.volume_ratio < 100 and 0 < self.water_cement_pct < 1000 and 0 <= self.air_pct < 100):
            raise ValueError("容積比と水セメント比は 0 より大きい値、空気量は 0 以上 100 未満で指定する")


@dataclass(frozen=True)
class Amounts:
    """練り上がり 1 m³ あたりの量。"""

    cement_kg: float
    water_kg: float
    aggregate_kg: float
    aggregate_bulk_l: float  # 軽量骨材のかさ容積
    cement_volume: float  # ここから下は、1 m³ に占める体積の割合（0〜1）
    water_volume: float
    aggregate_volume: float
    air_volume: float


def amounts_per_m3(mix: Mix) -> Amounts:
    gravity, bulk_density = AGGREGATES[mix.aggregate]
    # セメント 100 kg を練るときの質量（kg）と体積（L）
    aggregate_kg = mix.volume_ratio * 100 * CEMENT_LITRES_PER_KG * bulk_density
    cement_l = 100 / CEMENTS[mix.cement]
    water_l = mix.water_cement_pct
    aggregate_l = aggregate_kg / gravity
    solid_l = cement_l + water_l + aggregate_l + AE_RATIO / AE_GRAVITY
    # 1 m³ は、その何倍か
    scale = 1000 * (1 - mix.air_pct / 100) / solid_l
    return Amounts(
        cement_kg=100 * scale,
        water_kg=mix.water_cement_pct * scale,
        aggregate_kg=aggregate_kg * scale,
        aggregate_bulk_l=aggregate_kg * scale / bulk_density,
        cement_volume=cement_l * scale / 1000,
        water_volume=water_l * scale / 1000,
        aggregate_volume=aggregate_l * scale / 1000,
        air_volume=mix.air_pct / 100,
    )
