"""HTTP の入口。POST /train（学習と交差検証）・/predict（予測）・/predict-many（まとめて予測）だけ。

DB にも秘密にもつながらず、何も覚えない。学習データとモデルは、呼ぶ側（Go の API）が毎回渡す。
"""

from __future__ import annotations

import json
import signal
import sys
from dataclasses import asdict
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from .evaluate import cross_validate
from .mix import AGES, CURINGS, Mix
from .model import Model
from .synthetic import row_from

MAX_BODY = 1024 * 1024  # 学習データ 168 行で約 50 KB


class MixError(ValueError):
    """この配合は予測できない（材料を学習していない、値がおかしい）。"""


def train(body: dict) -> dict:
    """{"rows": [data/training.csv と同じ列], "registered": [同じ列。省ける]} → モデルと、物性ごとの誤差。

    registered は、画面から登録した値。養生 × 材齢の組が欠けていてよく、誤差を測るときに隠すのは rows の配合だけ。
    """
    rows = [row_from(r) for r in body["rows"]]
    registered = [row_from(r) for r in body.get("registered", [])]
    return {
        "model": Model.train(rows, registered).to_json(),
        "scores": {prop: asdict(score) for prop, score in cross_validate(rows, registered).items()},
    }


def predict(body: dict) -> dict:
    """{"model": /train のモデル, "mix": 配合} → 養生 × 材齢 × 物性の予測値と 95% の幅、学習した範囲の外にある項目。"""
    model = Model.from_json(body["model"])
    try:
        mix = Mix(**body["mix"])
        out_of_range = model.out_of_range(mix)
    except (TypeError, ValueError) as e:
        raise MixError(str(e)) from e
    return {
        "out_of_range": [asdict(o) for o in out_of_range],
        "predictions": [
            {"curing": curing, "age_days": age, "property": prop, **asdict(p)}
            for curing in CURINGS for age in AGES for prop, p in model.predict(mix, curing, age).items()
        ],
    }


def predict_many(body: dict) -> dict:
    """{"model", "aggregate", "cement", "curing", "age_days", "properties", "mixes": [[容積比, 水セメント比, 空気量], …]}
    → 物性ごとの [[予測値, 95% の幅の下, 上], …]。順は mixes と同じ。値は /predict と同じで、範囲の外かは見ない。
    """
    model = Model.from_json(body["model"])
    aggregate, cement = body["aggregate"], body["cement"]
    if aggregate not in model.ranges:
        raise MixError(f"{aggregate} は学習していない")
    try:
        mixes = [Mix(aggregate, cement, *row) for row in body["mixes"]]
    except (TypeError, ValueError) as e:
        raise MixError(str(e)) from e
    found = model.predict_many(mixes, body["curing"], body["age_days"], body["properties"])
    return {prop: [[p.value, p.low, p.high] for p in predictions] for prop, predictions in found.items()}


ROUTES = {"/train": train, "/predict": predict, "/predict-many": predict_many}


class Handler(BaseHTTPRequestHandler):
    timeout = 10  # 本文を送ってこない接続を切る秒数

    def do_POST(self) -> None:
        route = ROUTES.get(self.path)
        if route is None:
            return self.reply(404, {"detail": "見つからない"})
        length = self.headers.get("Content-Length", "")
        if not length.isdecimal():
            return self.reply(411, {"detail": "Content-Length が無い"})
        if int(length) > MAX_BODY:
            return self.reply(413, {"detail": "本文が大きすぎる"})
        data = self.rfile.read(int(length))
        try:
            result = route(json.loads(data))
        except MixError as e:
            return self.reply(400, {"detail": str(e)})
        except (AttributeError, KeyError, TypeError, ValueError) as e:
            # 学習データかモデルの形が違う（配合を入れた人の誤りではないので、400 と分ける）
            return self.reply(422, {"detail": f"読めない本文（{type(e).__name__}）: {e}"})
        self.reply(200, result)

    def reply(self, status: int, body: dict) -> None:
        data = json.dumps(body, ensure_ascii=False, allow_nan=False).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


def serve(port: int) -> None:
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
    print(f"listening on :{port}", flush=True)
    ThreadingHTTPServer(("", port), Handler).serve_forever()
