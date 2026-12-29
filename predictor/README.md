# 断熱コンクリートの物性の予測

配合から、絶乾比重・熱伝導率（平均温度 23℃）・圧縮強度を予測します。値と一緒に、95% の幅と、学習した範囲の外かどうかを出します。

**学習データは、すべて自分で作った式から出した架空の値です。ここに出てくる「ずれ」は、その式に対する数字で、現実のコンクリートに対する精度ではありません。実際の配合の判断には使えません。**

API の `POST /api/predictions`（[docs/api.md](../docs/api.md#予測)）と、チャットの予測・配合の提案（[docs/api.md](../docs/api.md#チャットの予測)）が、HTTP で呼びます。

## 使い方

Python は 3.14.11、部品の版は [requirements.txt](requirements.txt) に固定しています。別のコンテナで動きます（開発コンテナを開くか、`docker compose up` で起動します）。コードを変えたら、ホストで `docker compose up -d --build predictor` を流します。テストは、repo の一番上で流します（Docker のコンテナの中で動くので、Python は要りません）。

```bash
scripts/verify.sh predictor
```

ほかのコマンドは、`pip install -r requirements.txt` のあと、`predictor/` の中で流します。

```bash
python -m mixsim_predictor generate            # 学習データ（data/training.csv と、DB に入れる backend/seed/training.sql）を作り直す
python -m mixsim_predictor evaluate            # 下の表を出す
python -m mixsim_predictor train model.json    # 学習して、モデルを JSON で保存する
python -m mixsim_predictor predict model.json --aggregate 真珠岩パーライト --cement 普通ポルトランドセメント \
  --volume-ratio 5 --water-cement 52 --air 18.7
python -m mixsim_predictor serve               # HTTP で受ける（ポートは PORT。既定 8000）
```

## HTTP

DB にも秘密にもつながらず、何も覚えません。学習データとモデルは、呼ぶ側（API）が毎回渡します。

| 経路 | 本文 | 返すもの |
|---|---|---|
| `POST /train` | `{"rows":[…],"registered":[…]}`（1 行は `data/training.csv` と同じ列。`registered` は、画面から登録した値で、省ける） | `model`（学習したモデル）と `scores`（交差検証の、物性ごとの誤差） |
| `POST /predict` | `{"model":…,"mix":{"aggregate","cement","volume_ratio","water_cement_pct","air_pct"}}` | `predictions`（養生 × 材齢 × 物性の値と 95% の幅）と `out_of_range`（範囲外の項目） |
| `POST /predict-many` | `{"model":…,"aggregate","cement","curing","age_days","properties":["strength","conductivity"],"mixes":[[容積比, 水セメント比, 空気量],…]}` | 物性ごとの `[[予測値, 95% の幅の下, 上],…]`（順は `mixes` と同じ） |

`/predict-many` は、材料・養生・材齢が同じ配合を、1 回でまとめて予測します（API が、目標に合う配合を探すときに使います）。値は `/predict` と同じです。学習した範囲の外かどうかは返しません（呼ぶ側が、範囲の中の配合だけを渡します）。本文の上限は、どの経路も 1 MB です。

予測できない配合（学習していない材料、おかしい値）は 400、学習データやモデルを読めないときは 422 です。

## 学習データ

軽量骨材 3 種類 × 14 の 42 配合を、養生 2 つ（20℃ 水中・20℃ 60%RH 気中）と材齢 2 つ（7 日・28 日）で 168 行にしています。

- 式は、`backend/seed/seed.sql` にある断熱の 4 配合（これも架空の値）の近くを通るように決めました。式とばらつきの大きさは [synthetic.py](mixsim_predictor/synthetic.py) にあります。
- 乱数を固定しているので、作り直しても同じデータになります。
- 4 配合そのものは、学習に入れていません。4 配合の測定結果 52 個が予測の幅に入ることを、テストで確かめています。
- 軽量骨材が吸う水の量（`absorbed_water_kg_per_m3`）も入れていますが、予測にはまだ使っていません。

## モデル

ガウス過程（scikit-learn）です。養生・材齢・物性ごとに分けて、12 個を学習します。入力は、軽量骨材とセメントの種類、容積比（P:C・B:C）、水セメント比、空気量です。

学習した範囲は、軽量骨材ごとに、容積比・水セメント比・空気量・1 m³ のかさ容積の最小と最大で持ちます。1 つでも外れると、範囲外の印が付きます。学習していない材料・養生・材齢は、予測せずにエラーにします。

## 交差検証

42 配合を 7 組に分け、1 組を隠して学習し、隠した配合を予測して比べました。同じ配合の行は、必ず同じ組に入ります。画面から登録した値（`registered`）があるときも、隠すのは 42 配合だけで、登録した値はいつも学習する側に入れます。

| 物性 | 値の数 | ずれの平均 | ずれの割合 | 95% の幅に入った割合 | 単純な直線の式のずれ | 直線の式との差 |
|---|---:|---:|---:|---:|---:|---:|
| 絶乾比重（水=1） | 168 | 0.0087 | 1.6% | 94.0% | 0.0140 | -38% |
| 熱伝導率（W/mK） | 168 | 0.0041 | 3.5% | 89.9% | 0.0079 | -48% |
| 圧縮強度（N/mm²） | 168 | 0.092 | 5.8% | 93.5% | 0.400 | -77% |

- 「単純な直線の式」は、同じ入力の重回帰です。ガウス過程のほうは値を対数にして学習するので、差にはその効果も入っています。
- 1 配合の 4 行は似た方向にずれるので、幅に入る割合は、データの作り方でふれます。乱数を変えた 12 通りの平均は、3 つの物性とも約 94% でした。
