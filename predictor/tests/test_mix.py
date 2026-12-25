import math

import pytest

from mixsim_predictor.mix import AGGREGATES, CEMENTS, CURINGS, Mix, amounts_per_m3

from . import seed


def test_材料と養生の値は_seed_と同じ():
    materials = {m["name"]: m for m in seed.table("materials")}
    for name, (gravity, bulk_density) in AGGREGATES.items():
        assert (materials[name]["specific_gravity"], materials[name]["bulk_density_kg_per_l"]) == (gravity, bulk_density)
    for name, gravity in CEMENTS.items():
        assert materials[name]["specific_gravity"] == gravity
    assert set(CURINGS) <= {c["name"] for c in seed.table("curing_conditions")}


def test_1立方メートルの量は_seed_の練混ぜの記録と合う():
    materials = seed.by_id("materials")
    checked = 0
    for batch in seed.table("batches"):
        mix = seed.insulating_mixes().get(batch["mix_id"])
        if mix is None:
            continue
        weighed = {materials[m["material_id"]]["category"]: m["amount"] for m in seed.table("batch_materials") if m["batch_id"] == batch["id"]}
        scale = 1000 / batch["fresh_volume_l"]
        amounts = amounts_per_m3(mix)
        assert amounts.cement_kg == pytest.approx(weighed["セメント"] * scale, rel=0.002)
        assert amounts.aggregate_kg == pytest.approx(weighed["軽量骨材"] * scale, rel=0.002)
        assert amounts.water_kg == pytest.approx((weighed["水"] - batch["absorbed_water_kg"]) * scale, rel=0.002)
        checked += 1
    assert checked == 4


@pytest.mark.parametrize("change", [
    {"aggregate": "砂"}, {"cement": "高炉セメント"}, {"volume_ratio": 0}, {"water_cement_pct": -1}, {"air_pct": 100}, {"air_pct": math.nan},
])
def test_使えない配合は断る(change):
    with pytest.raises(ValueError):
        Mix(**{"aggregate": "真珠岩パーライト", "cement": "普通ポルトランドセメント", "volume_ratio": 5, "water_cement_pct": 52, "air_pct": 18, **change})
