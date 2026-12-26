"""コマンドの入口。

    python -m mixsim_predictor generate            学習用の架空データを作り直す（data/training.csv と backend/seed/training.sql）
    python -m mixsim_predictor evaluate            交差検証の表を出す
    python -m mixsim_predictor train model.json    学習して、モデルを JSON で保存する
    python -m mixsim_predictor predict model.json --aggregate 真珠岩パーライト --cement 普通ポルトランドセメント \\
        --volume-ratio 5 --water-cement 52 --air 18.7
    python -m mixsim_predictor serve               HTTP で受ける（POST /train・/predict・/predict-many。ポートは PORT。既定 8000）
"""

from __future__ import annotations

import argparse
import json
import os
from pathlib import Path

from . import evaluate, server, synthetic
from .mix import AGES, AGGREGATES, CEMENTS, CURINGS, Mix
from .model import PROPERTIES, RANGE_LABELS, Model


def main() -> None:
    parser = argparse.ArgumentParser(prog="python -m mixsim_predictor", description="断熱コンクリートの物性の予測（学習データは架空）")
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("generate", help="学習用の架空データを作り直す")
    commands.add_parser("evaluate", help="交差検証の表を出す")
    train = commands.add_parser("train", help="学習して、モデルを JSON で保存する")
    train.add_argument("model", type=Path)
    predict = commands.add_parser("predict", help="保存したモデルで予測する")
    predict.add_argument("model", type=Path)
    predict.add_argument("--aggregate", required=True, choices=AGGREGATES)
    predict.add_argument("--cement", required=True, choices=CEMENTS)
    predict.add_argument("--volume-ratio", required=True, type=float, help="P:C・B:C（かさ容積の比）")
    predict.add_argument("--water-cement", required=True, type=float, help="水セメント比（%%）")
    predict.add_argument("--air", required=True, type=float, help="空気量（%%）")
    commands.add_parser("serve", help="HTTP で受ける（ポートは環境変数 PORT。既定 8000）")
    args = parser.parse_args()

    if args.command == "generate":
        rows = synthetic.generate()
        synthetic.save(rows)
        synthetic.save_sql(rows)
        print(f"{synthetic.DATA_PATH} と {synthetic.SQL_PATH} に {len(rows)} 行を書いた")
    elif args.command == "serve":
        server.serve(int(os.environ.get("PORT") or 8000))
    elif args.command == "evaluate":
        print(evaluate.table(evaluate.cross_validate(synthetic.load())))
    elif args.command == "train":
        model = Model.train(synthetic.load())
        args.model.write_text(json.dumps(model.to_json(), ensure_ascii=False), encoding="utf-8")
        print(f"{args.model} に保存した")
    else:
        model = Model.from_json(json.loads(args.model.read_text(encoding="utf-8")))
        try:
            mix = Mix(args.aggregate, args.cement, args.volume_ratio, args.water_cement, args.air)
        except ValueError as e:
            parser.error(str(e))
        show(model, mix)


def show(model: Model, mix: Mix) -> None:
    for o in model.out_of_range(mix):
        print(f"範囲外: {RANGE_LABELS[o.item]} {o.value:g}（学習した範囲は {o.low:g}〜{o.high:g}）")
    for curing in CURINGS:
        for age in AGES:
            values = "  ".join(
                f"{PROPERTIES[prop]} {p.value:.3g}（{p.low:.3g}〜{p.high:.3g}）" for prop, p in model.predict(mix, curing, age).items()
            )
            print(f"{curing} {age} 日: {values}")


if __name__ == "__main__":
    main()
