import json
import threading
import urllib.error
import urllib.request
from dataclasses import asdict
from http.server import ThreadingHTTPServer

import pytest

from mixsim_predictor import server
from mixsim_predictor.mix import AGES, CURINGS, Mix
from mixsim_predictor.model import PROPERTIES

MIX = {"aggregate": "真珠岩パーライト", "cement": "普通ポルトランドセメント", "volume_ratio": 5, "water_cement_pct": 52, "air_pct": 18.7}


@pytest.fixture(scope="module")
def url():
    httpd = ThreadingHTTPServer(("127.0.0.1", 0), server.Handler)
    threading.Thread(target=httpd.serve_forever, daemon=True).start()
    yield f"http://127.0.0.1:{httpd.server_port}"
    httpd.shutdown()
    httpd.server_close()


def post(url: str, body) -> tuple[int, dict]:
    data = body if isinstance(body, bytes) else json.dumps(body).encode()
    try:
        with urllib.request.urlopen(urllib.request.Request(url, data)) as r:
            return r.status, json.load(r)
    except urllib.error.HTTPError as e:
        return e.code, json.load(e)


def as_json(row) -> dict:
    """Go の API が送る 1 行（data/training.csv と同じ列）。"""
    values = asdict(row)
    return {**values.pop("mix"), **values}


def test_学習したモデルを渡すと予測が返る(url, rows, model):
    status, trained = post(f"{url}/train", {"rows": [as_json(r) for r in rows]})
    assert status == 200
    assert list(trained["scores"]) == list(PROPERTIES)
    assert all(s["count"] == len(rows) and s["error"] > 0 for s in trained["scores"].values())

    status, got = post(f"{url}/predict", {"model": trained["model"], "mix": MIX})
    assert (status, got["out_of_range"]) == (200, [])
    assert [(p["curing"], p["age_days"], p["property"]) for p in got["predictions"]] == [(c, a, p) for c in CURINGS for a in AGES for p in PROPERTIES]
    for p in got["predictions"]:
        want = model.predict(Mix(**MIX), p["curing"], p["age_days"])[p["property"]]
        assert (p["value"], p["low"], p["high"]) == pytest.approx((want.value, want.low, want.high), rel=1e-6)


def test_登録した値も入れて学習する(url, rows):
    good = [as_json(r) for r in rows]
    added = {**good[0], "mix_no": 1, "volume_ratio": 5.0, "water_cement_pct": 52.0, "air_pct": 18.7}
    status, trained = post(f"{url}/train", {"rows": good, "registered": [added]})
    assert status == 200
    assert len(trained["model"]["mixes"]) == len({r.mix_no for r in rows}) + 1
    assert all(s["count"] == len(rows) for s in trained["scores"].values())
    assert post(f"{url}/train", {"rows": good, "registered": [{**added, "strength": 0}]})[0] == 422


def many(model, change: dict) -> dict:
    """/predict-many の本文（材料は MIX と同じ）。"""
    return {
        "model": model.to_json(), "aggregate": MIX["aggregate"], "cement": MIX["cement"], "curing": CURINGS[0], "age_days": 28,
        "properties": ["strength", "conductivity"], "mixes": [[5, 52, 18.7]], **change,
    }


@pytest.mark.parametrize(("aggregate", "cement"), [("真珠岩パーライト", "普通ポルトランドセメント"), ("黒曜石パーライト", "早強ポルトランドセメント")])
def test_まとめた予測は_1_件ずつの予測と同じ(url, model, aggregate, cement):
    grid = [[ratio, water, air] for ratio in (3.6, 4.7, 6.7) for water in (45, 53, 64) for air in (11, 20, 31)]
    singles = [
        server.predict({"model": model.to_json(), "mix": {"aggregate": aggregate, "cement": cement, "volume_ratio": r, "water_cement_pct": w, "air_pct": a}})
        for r, w, a in grid
    ]
    for curing in CURINGS:
        for age in AGES:
            status, got = post(f"{url}/predict-many", many(model, {"aggregate": aggregate, "cement": cement, "curing": curing, "age_days": age, "mixes": grid}))
            assert (status, list(got)) == (200, ["strength", "conductivity"])
            for prop, values in got.items():
                want = [p for s in singles for p in s["predictions"] if (p["curing"], p["age_days"], p["property"]) == (curing, age, prop)]
                assert len(values) == len(want) == len(grid)
                for row, p in zip(values, want):
                    assert row == pytest.approx([p["value"], p["low"], p["high"]], rel=1e-9)


@pytest.mark.parametrize(("change", "status"), [
    ({"aggregate": "砂"}, 400), ({"cement": "砂"}, 400), ({"mixes": [[5, 52, 18.7], [-1, 52, 18.7]]}, 400), ({"mixes": [[5, 52]]}, 400),
    ({"curing": "蒸気養生"}, 422), ({"age_days": 14}, 422), ({"properties": ["曲げ強度"]}, 422), ({"mixes": []}, 422), ({"model": {"format": 0}}, 422),
])
def test_まとめて予測できない本文を断る(url, model, change, status):
    assert post(f"{url}/predict-many", many(model, change))[0] == status


def test_範囲外の項目を返す(url, model):
    status, got = post(f"{url}/predict", {"model": model.to_json(), "mix": {**MIX, "water_cement_pct": 80}})
    assert status == 200
    assert [o["item"] for o in got["out_of_range"]] == ["water_cement_pct"]


@pytest.mark.parametrize("change", [{"aggregate": "砂"}, {"volume_ratio": -1}, {"volume_ratio": "5"}, {"知らない項目": 1}])
def test_予測できない配合は_400(url, model, change):
    assert post(f"{url}/predict", {"model": model.to_json(), "mix": {**MIX, **change}})[0] == 400


def test_読めない本文は_422(url, rows, model):
    good = [as_json(r) for r in rows]
    for path, body in (
        ("/predict", {"model": {"format": 0}, "mix": MIX}),
        ("/predict", {"mix": MIX}),
        ("/predict", b"{"),
        ("/predict", []),
        ("/train", {"rows": []}),
        ("/train", {"rows": good[1:]}),  # 1 つ目の配合に、水中 7 日の値が無い
        ("/train", {"rows": [{**good[0], "strength": 0}, *good[1:]]}),
        ("/train", {"rows": [{**good[0], "strength": float("nan")}, *good[1:]]}),
    ):
        assert post(url + path, body)[0] == 422, path


def test_ほかの経路と大きすぎる本文は断る(url, monkeypatch):
    assert post(f"{url}/", {})[0] == 404
    monkeypatch.setattr(server, "MAX_BODY", 10)
    assert post(f"{url}/predict", {"model": None})[0] == 413
