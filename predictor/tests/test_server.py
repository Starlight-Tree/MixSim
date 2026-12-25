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
