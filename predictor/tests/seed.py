"""backend/seed/seed.sql から、断熱コンクリートの配合と測定結果を読む。"""

from __future__ import annotations

import ast
import re
from dataclasses import dataclass
from functools import cache
from pathlib import Path

from mixsim_predictor.mix import CEMENT_LITRES_PER_KG, Mix

SEED_SQL = Path(__file__).resolve().parents[2] / "backend" / "seed" / "seed.sql"
PROPERTY_KEYS = {"比重": "gravity", "熱伝導率": "conductivity", "圧縮強度": "strength"}


@dataclass(frozen=True)
class SeedValue:
    mix_name: str
    mix: Mix
    curing: str
    age_days: int
    prop: str
    value: float


@cache
def table(name: str) -> list[dict]:
    """INSERT 文の行。id は、並びの順に 1 から付く。"""
    rows = []
    for columns, body in re.findall(rf"INSERT INTO {name}\n    \((.*?)\)\nVALUES\n(.*?);\n", SEED_SQL.read_text(encoding="utf-8"), re.S):
        names = columns.split(", ")
        for line in body.splitlines():
            row = line.strip().rstrip(",").removesuffix(")") + ",)"  # 列が 1 つでも、組として読めるようにする
            values = ast.literal_eval(re.sub(r"\bNULL\b", "None", row))
            assert len(values) == len(names), line
            rows.append({"id": len(rows) + 1, **dict(zip(names, values))})
    assert rows, f"seed.sql に {name} が無い"
    return rows


def by_id(name: str) -> dict[int, dict]:
    return {row["id"]: row for row in table(name)}


def insulating_mixes() -> dict[int, Mix]:
    """断熱コンクリートの配合。容積比と水セメント比は、質量の比率から計算する。"""
    materials = by_id("materials")
    type_id = next(t["id"] for t in table("mix_types") if t["name"] == "断熱コンクリート")
    mixes = {}
    for row in table("mixes"):
        if row["mix_type_id"] != type_id:
            continue
        ratio = {
            materials[m["material_id"]]["category"]: (materials[m["material_id"]], m["ratio"])
            for m in table("mix_materials") if m["mix_id"] == row["id"]
        }
        (aggregate, aggregate_ratio), (cement, cement_ratio) = ratio["軽量骨材"], ratio["セメント"]
        mixes[row["id"]] = Mix(
            aggregate["name"],
            cement["name"],
            (aggregate_ratio / aggregate["bulk_density_kg_per_l"]) / (cement_ratio * CEMENT_LITRES_PER_KG),
            ratio["水"][1] / cement_ratio * 100,
            row["air_content_pct"],
        )
    return mixes


def seed_values() -> list[SeedValue]:
    """予測する 3 つの物性の測定結果を、1 つずつ。"""
    mixes, names = insulating_mixes(), by_id("mixes")
    specimens, batches, curings = by_id("specimens"), by_id("batches"), by_id("curing_conditions")
    methods, properties = by_id("test_methods"), by_id("properties")
    found = []
    for result in table("test_results"):
        specimen = specimens[result["specimen_id"]]
        mix_id = batches[specimen["batch_id"]]["mix_id"]
        prop = PROPERTY_KEYS.get(properties[methods[result["test_method_id"]]["property_id"]]["name"])
        if mix_id in mixes and prop:
            found.append(SeedValue(
                names[mix_id]["name"], mixes[mix_id], curings[specimen["curing_condition_id"]]["name"], result["age_days"], prop, result["value"],
            ))
    return found
