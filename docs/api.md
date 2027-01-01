# REST API

Go の API（`backend/`）。`GET` でない経路は次の表のとおりで、ほかは読み取りだけです。画面は、Next.js のサーバーがこの API を呼びます（ブラウザーは直接呼びません）。

| 経路 | ログイン | DB に書くもの |
|---|---|---|
| `POST /api/materials` | 許可した人 | 材料の登録 |
| `POST /api/measurements`・`DELETE /api/measurements/{batch_id}` | 許可した人 | 測定値の登録と、その取り消し |
| `POST /api/prediction-models`・`POST /api/prediction-models/{id}/activate` | 許可した人 | 予測の学習し直しと、版の切り替え |
| `POST /api/chat/turn` | 要らない | 使った回数の記録と、最初の予測のときに学習したモデルだけ |
| `POST /api/chat/report-pdf` | 要らない | 何も書かない |
| `POST /api/predictions` | 要らない | 最初の予測のときに学習したモデルだけ |

例外は、予測の最初のモデルです。DB にまだなければ、`GET /api/prediction-models`（許可した人）と、新しい配合での測定値の登録でも、学習して保存します（[予測](#予測)）。

ローカルの URL は `http://localhost:8600` です（開発コンテナの `scripts/dev.sh`。README のクイックスタートでコンテナだけを動かしたときは `http://localhost:8610`）。応答は JSON です。公開中の API（Cloud Run）も、`GET` はログインなしで呼べます（[公開中の構成](development.md#公開中の構成)）。経路は次の一覧のとおりで、一覧にない方法は 405 です（`HEAD` は `GET` の経路で使えます）。

| 経路 | 返すもの |
|---|---|
| `GET /health` | `{"status":"ok"}`。API が応答できるかだけを返し、DB は読まない（DB への接続は起動のときに確かめる。[環境変数と起動](#環境変数と起動)） |
| `GET /api/reference-data` | 会社（`companies`）、材料の項目（`spec_items`）、分野（`mix_domains`）、配合の種類（`mix_types`）、養生と段階（`curing_conditions[].steps`）、測定の項目（`properties`）、分野ごとに表示する物性（`domain_properties`）、測定方法（`test_methods`） |
| `GET /api/materials` | `{"materials":[…]}`。荷姿と kg 単価（`packages`）、項目の値（`specs`）、粒度（`gradings`・`grading_summary`）、画像（`images`）を含む |
| `GET /api/materials/{id}` | 材料 1 件（一覧の要素と同じ形） |
| `POST /api/materials` | 許可した人が材料を 1 件登録し、201 で `{"id":…}` と `Location` を返す（下の「材料の登録」） |
| `GET /api/me` | ログイン中の人が、登録できる人か（`{"can_register":true}`。許可のない人は `false`、ログインしていなければ 401）。画面がボタンを出すかを決めるためだけの物。登録の経路は、この答えに頼らず、要求のたびに JWT と許可を確かめる |
| `GET /api/mixes` | `{"mixes":[…]}`。材料の比率と 1 m³ の量（`materials`）、練混ぜの記録（`batches[]`。計量値・練った直後の測定・供試体。画面から登録した記録だけ `registered: true`）を含む |
| `GET /api/mixes/{id}` | 配合 1 件（一覧の要素と同じ形） |
| `GET /api/test-results` | `{"test_results":[…]}`。供試体の測定結果。供試体と配合は `/api/mixes` の `batches[].specimens[]` でつなぐ |
| `GET /api/insulation-products` | 保温材の種類と試験項目（`types`・`items`）、製品と値（`products[].values`） |
| `POST /api/measurements` | 許可した人が、1 回の練混ぜと測定値を登録し、201 で `{"mix_id":…,"batch_id":…,"batch_no":…}` と `Location` を返す（下の「[測定値の登録](#測定値の登録)」） |
| `DELETE /api/measurements/{batch_id}` | 許可した人が、登録した記録を取り消す。204（本文なし） |
| `POST /api/chat/turn` | チャットの 1 回の発話（またはボタンの操作）に、1 つの回答を返す（下の「チャット」） |
| `POST /api/chat/report-pdf` | ガイドのレポートを、A3 横 1 枚の PDF にして返す（下の「レポートの PDF」） |
| `POST /api/predictions` | 断熱コンクリートの配合から、物性の予測値・95% の幅・モデルの誤差・範囲外の項目を返す（下の「[予測](#予測)」） |
| `GET /api/prediction-models`・`POST /api/prediction-models`・`POST /api/prediction-models/{id}/activate` | 許可した人が、予測のモデルの版を見る・学習し直す・切り替える（下の「[学習し直し](#学習し直し)」） |

## 読み取りのキャッシュ

DB への問い合わせを減らすため、`GET` の結果は API のプロセスが 1 時間覚えます。

- id を指定する経路は、覚えた一覧から返します。
- 同じ種類の読み直しは同時に 1 回で、待っていた要求は同じ結果を受け取ります。失敗は覚えません。
- 読み直しは、最長 24 秒待ちます（止まっていた DB の再開に 20 秒ほどかかるため。画面のデータの読み取りの 30 秒より短くしています）。
- `POST /api/materials` の後は、材料を読み直します。測定値の登録と取り消しの後は（失敗でも）、配合と測定結果を読み直します。
- `GET /api/prediction-models` は、許可した人だけが使うので覚えず、毎回 DB を読みます。
- DB を直接変えた分（`api seed`・`psql`）と、ほかの API のプロセスでの登録は、最大 1 時間反映されません。すぐ反映するには、API を起動し直します（開発コンテナの `scripts/dev.sh`）。

## 環境変数と起動

API のプロセス（`api`）が読む環境変数です。値はリポジトリに書きません（Cloud Run では Secret Manager から渡します）。チャットの変数は、[下の表](#環境変数)にあります。

| 名前 | 既定 | 意味 |
|---|---|---|
| `DATABASE_URL` | なし（必須） | DB の接続文字列。ない・空のときは、起動しません |
| `PORT` | 8000 | 待ち受けるポート（Cloud Run は 8080） |
| `DB_MAX_CONNS` | 5 | 同時に張る DB の接続の上限（1〜100） |
| `AUTH_ISSUER`・`AUTH_KEYS_URL`・`AUTH_AUDIENCE` | なし | ログインの確認（Identity Platform のセッション Cookie の JWT）の設定。発行元（`iss`）・Google の公開鍵の URL・対象（`aud`）。3 つともそろわないと、登録は 503 で、チャットの自由入力は全員を未ログインとして数えます（起動は止めません）。値は下の表 |
| `MATERIAL_REGISTER_EMAILS` | 空 | 材料と測定値を登録できる人（[材料の登録](#材料の登録)・[測定値の登録](#測定値の登録)） |
| `PREDICTOR_URL` | 空 | 予測のサービス（`predictor/`）の URL。Cloud Run の上では、呼ぶたびに Google の ID トークンを付けます（[adr-0004](adr-0004-prediction-service.md)）。空・http(s) の URL でないときは、予測・学習し直し・新しい配合での測定値の登録が 503 で、チャットに配合の提案のボタンが付きません（起動は止めません） |

本番の API は、Cloud Run `mixsim-api-v2`（AlloyDB Express）です。旧 API `mixsim-api`（Prisma Postgres）は、2026-12-06 に削除しました。`mixsim-api-v2` の値は、次のとおりです。

| 名前 | `mixsim-api-v2` の値 |
|---|---|
| `DATABASE_URL` | Secret `database-url-alloydb`（`postgres://mixsim_app:…@127.0.0.1:5432/mixsim?sslmode=disable`）。同じ Cloud Run サービスのサイドカー（AlloyDB Auth Proxy）が、127.0.0.1 で受ける |
| `DB_MAX_CONNS` | 2 |
| `AUTH_ISSUER` | `https://session.firebase.google.com/<プロジェクト ID>`（セッション Cookie の発行元） |
| `AUTH_KEYS_URL` | `https://www.googleapis.com/identitytoolkit/v3/relyingparty/publicKeys`（Google が配る、署名の公開鍵（X.509 証明書）の一覧） |
| `AUTH_AUDIENCE` | `<プロジェクト ID>` |
| `CHAT_PROVIDER`・`ANTHROPIC_MODEL`・`ANTHROPIC_API_KEY` | `anthropic`・`claude-haiku-5-5`・Secret `anthropic-api-key`（`GEMINI_API_KEY`〔Secret `gemini-api-key`〕も渡してあり、`CHAT_PROVIDER` を `gemini_api` にすると Gemini に戻る） |
| `MATERIAL_REGISTER_EMAILS` | Secret `material-register-emails` |
| `PREDICTOR_URL` | Cloud Run `mixsim-predictor` の URL |

予測・配合の提案・測定値の登録・学習し直しは、公開中の版には、まだ出していません（`PREDICTOR_URL` も渡していません。[公開中の構成](development.md#公開中の構成)）。

**起動のときの DB 待ち:** 本番の DB（AlloyDB Express）は、使わないあいだ止まり、再開に 20 秒ほどかかることがあります。API は、起動のときの接続を 1 回で諦めず、最長 60 秒まで、間隔をあけて（1 秒から倍にして、5 秒まで）再試行します。待っているあいだは、まだ待ち受けません（Cloud Run の起動の確認は、待ち受けが始まるまで通りません）。ログに出すのは、何回目かとエラーの型だけです（接続文字列・パスワードは出しません）。認証の失敗（パスワードの誤り）と、DB がないときは、待っても直らないので、すぐに止まります。60 秒でも繋がらなければ、API は終了します。`GET /health` は DB を読まないので、死活確認が止まった DB を起こし続けることはありません。

DB の道具（`api migrate`・`api seed`・`api bootstrap`）の環境変数と手順は、[development.md](development.md#本番の-db) にあります。

## 材料の登録

登録できるのは、ログインした人（`Authorization: Bearer <JWT>`）のうち、`MATERIAL_REGISTER_EMAILS` にメールアドレスがある人だけです。読み取り・チャット・予測は、ログインなしで使えます。材料の更新と削除の経路はないので、登録した材料は API からは消せません。

会員登録とログインは Identity Platform と画面側が受け持ちます（設定は [development.md](development.md#ログインgoogle)）。公開中の版はログインできますが、API に `MATERIAL_REGISTER_EMAILS` を設定していないので、だれも登録できません。API が受け取る JWT は、ログインで画面のサーバーが置くセッション Cookie（Google が署名したもの）の値です。試すときは、次の順で取ります。

1. 画面の `/login` で、Google でログインします。
2. 同じブラウザーの開発者ツール（Application → Cookies）で、Cookie `mixsim.session`（https の本番では `__Secure-mixsim.session`）の値を写します。期限（14 日）内は誰でもこの JWT で登録できるので、人に見せません。

次の 1 行目を実行してから値を貼って Enter を押すと、画面にもコマンドの履歴にも残さずに渡せます。

```bash
read -rs TOKEN
curl -i http://localhost:8600/api/materials \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"高炉セメントB種","category":"セメント","name_kana":"こうろせめんと"}'
```

- 本文は `name`（材料名）・`category`（分類）・`name_kana`（読み）の 3 項目で、どれも空でない 100 文字までの 1 行です。本文は 4 KB までです。
- ほかの項目（製造会社・比重など）は空欄になります。
- API は、Google の公開鍵（`AUTH_KEYS_URL`）で JWT の署名（RS256 だけ）を確かめ、期限・発行元・対象も見ます。そのうえで、JWT のメールアドレスが Google で確認済み（`email_verified`）で、`MATERIAL_REGISTER_EMAILS`（カンマ区切り。英字の大小は区別しない）にある人だけを通します。一覧が空なら、だれも登録できません。ログイン（会員登録）は、だれでもできます。
- ログアウトは、ブラウザーの Cookie を消すだけです。取ってある JWT は、期限（最長 14 日）まで使えます（セッション Cookie は、サーバーに状態を持たないため。漏れたときの対処は [adr-0002](adr-0002-identity-platform.md#結果)）。

## 測定値の登録

1 回の練混ぜと、その供試体の測定値を登録します。登録できるのは、[材料の登録](#材料の登録)と同じ `MATERIAL_REGISTER_EMAILS` の人だけです（JWT の確かめ方も同じ）。**値はすべて架空です。実際の測定値は入れません。**

```jsonc
{
  "entry_id": "0b9c…（UUID。画面が入力ごとに作る。押し直しても同じ値）",
  "mix_id": 1,                       // mix_id か new_mix の、どちらか 1 つ
  "new_mix": { "name": "パーライトコンクリート（P:C=5:1）", "aggregate_id": 5, "cement_id": 1,
               "ratio": 5, "water_cement_pct": 61, "air_content_pct": 20 },
  "batch": { "mixed_on": "2026-11-28", "fresh_volume_l": 40,
             "amounts": [ { "material_id": 1, "amount": 9.997 }, … ],   // 配合の材料を全部
             "slump_cm": 15, "air_content_pct": 24.9 },                 // この 2 つだけ省ける
  "tests": [ { "curing_id": 1, "age_days": 28, "strengths": [1.12, 1.08, 1.10], "dry_gravity": 0.434, "conductivity": 0.092 } ]
}
```

| 項目 | 範囲 |
|---|---|
| `mixed_on` | 2020-01-01 以後。`mixed_on` に、いちばん長い材齢を足した日が、日本時間の今日以前 |
| `curing_id`・`age_days` | 1（水中）か 2（気中）・7 か 28。同じ組は 1 回。`tests` は 1〜4 個 |
| `fresh_volume_l` | 1〜1,000。小数 1 桁 |
| `amounts` | 0.001〜10,000。小数 3 桁。配合の材料と過不足なし。単位は API が決める（軽量骨材の配合の AE剤は ml、ほかは kg） |
| 水 | 水セメント比の分（有効水量）以上。不足が 1% までなら、丸めの誤差とみなす。軽量骨材のない配合では、超える側も 1% まで |
| `strengths` | 圧縮強度（N/mm²）を 1〜3 本。0.01〜150。小数 3 桁 |
| `dry_gravity` | 絶乾比重。0.001 以上で、生比重（計算）より小さい。小数 3 桁 |
| `conductivity` | 熱伝導率（W/(m·K)）。0.02〜3。小数 3 桁。平均温度は受け取らず、23℃ を書く（違う温度が混ざると、画面はデータを作れない） |
| `batch.slump_cm`・`batch.air_content_pct` | 0〜30・0〜50（練った直後の測定。省ける） |
| `new_mix` | 断熱コンクリートだけ。モデルが学習した骨材・セメントで、比・水セメント比・空気量が、[学習した範囲](#予測)の中の小数 1 桁の値。空気量の範囲は、比と水セメント比で変わる |
| `new_mix.name` | 空でない 100 文字までの 1 行 |

- 本文は 16 KB までです。知らない項目は 400 です。
- **配合の比率とのずれ:** 水のほかの材料は、セメントを基準に、配合の比率から ±5% までです。±0.001 までのずれは、5% を超えても通します（少ない材料は、3 桁に丸めるだけで 5% を超えるため）。
- **計算して書く値:** 吸水分（量った水 − 水セメント比の分）と、生比重（量った量の合計 ÷ 体積。測定項目の「単位容積質量」）。圧縮強度は 1 本につき円柱を 1 つ、絶乾比重と熱伝導率は組ごとに平板を 1 つ、供試体として書きます。
- **1 つのトランザクション**で書きます。途中で失敗したら、どの表にも残りません。
- **新しい配合**は、`mixes` と `mix_materials` も書きます（状態は「試験済み」、元の配合はなし）。比率は、予測の回答の量と同じ計算です。材料費は、量を 1 g に丸める分だけ、予測の回答と数円ずれることがあります。`new_mix` に入れる値は、チャットの予測の回答の `reply.new_mix` にあります（[チャットの予測](#チャットの予測)）。
- **平均:** 同じ配合・養生・材齢の測定値は、前の記録と合わせて、1 本ずつ同じ重みで平均します。1 m³ の量は、`mixed_on` がいちばん新しい記録から出します。
- 登録した値は、[学習し直す](#学習し直し)まで、予測のモデルには使いません。

**取り消し**（`DELETE /api/measurements/{batch_id}`）は、画面から登録した記録（`registered: true`）だけにできます。許可した人なら、だれの登録でも取り消せます。新しい配合として登録したもので、ほかの練混ぜが残っていなければ、配合も消えます。

誤りの項目は、`fields` に場所と直し方が入ります。画面（`frontend/src/legacy/measure-input.ts`）も、送る前に同じ検査をします。

```jsonc
// 400
{ "title": "Bad Request", "status": 400, "detail": "入力が正しくありません", "fields": { "tests[0].dry_gravity": "生比重 0.68 より小さい値を入れてください。" } }
// 409。code は already_registered（同じ entry_id がもうある）か same_mix（同じ材料・比・水セメント比・空気量の配合がもうある）。mix_id は、もうある配合
{ "title": "Conflict", "status": 409, "detail": "もう登録されています", "code": "already_registered", "mix_id": 1 }
```

画面のサーバーの中継（`frontend/app/api/measurements/`）は、`Sec-Fetch-Site` が `same-origin` の要求だけを通します（付いていない要求も断ります）。

## チャット

`POST /api/chat/turn`。発話（自由入力）を AI で操作に翻訳し、計算・結論・表は Go が作ります。AI は「発話 → 操作」の翻訳を 1 回するだけで、結論を書く欄がありません。ボタンの操作は、AI も回数も使いません。操作は、通常の会話の 5 操作（登録の配合を答える・比べる／熱伝導率・強度で絞る／材料を答える・比べる／配合の条件から物性を予測する／目標の物性から配合を提案する）と、ガイドの操作（ボタン専用の 10 と、AI も選ぶ `show_result`。下の「[ガイドモード](#ガイドモード)」）です。ガイドの数値・結論・表・文も Go が作ります（AI は、ガイドの流れに関わりません）。

AI の提供元は、Claude API（`CHAT_PROVIDER=anthropic`。本番）と Gemini API（`CHAT_PROVIDER=gemini_api`。キー認証。Agent Platform は未実装）を実装しています。設定が足りない間は、ボタンの操作だけ使えます（[環境変数](#環境変数)）。

```jsonc
// 要求（Content-Type: application/json。16 KB まで）
{ "v": 1,
  "input": { "type": "text", "text": "熱伝導率0.1以下で一番安いのは？" },   // 200 文字まで。ログインは要らない（ログイン中なら Authorization: Bearer <JWT> を付ける。本人の枠で数える）
  // ボタン: { "type": "op", "op": { "type": "search_mixes", "strength_min": 1 } }   ログインも回数も要らない（Authorization を付けるなら、有効な JWT）
  "state": { "mode": "search", "done": false, "step": null, "design": null,
             "recent_mix_ids": [], "shown_keys": [], "last_result": null } }   // 省くと最初の状態
```

```jsonc
// 200
{ "v": 1,
  "understood": [ { "label": "熱伝導率", "text": "0.1 以下" }, { "label": "並び", "text": "材料費の安い順" } ],
  "reply": { "kind": "search_result", "headline": "…", "detail": "…", "premise": [],
    "blocks": [ { "type": "table", "id": "mix_list", "label": "配合の一覧",
                  "columns": [ { "key": "mix", "label": "配合", "align": "name" } ],
                  "rows": [ [ { "t": "P:C=6:1" }, { "v": 0.09, "t": "0.090" } ] ] } ],
    "refs": [ { "type": "mix", "id": 1, "text": "配合マスタ: P:C=6:1" } ],
    "actions": [ { "label": "この条件で配合を決める（ガイドモードへ）", "op": { "type": "start_guide", "conductivity_max": 0.1 } } ] },
  "steps": [ { "title": "測定結果を調べる", "count": 7 } ],   // 実際に行った処理と件数
  "state": { "mode": "search", "recent_mix_ids": [1, 4], … },
  "quota": { "used": 3, "limit": 50 } }                       // text のときだけ
```

- `clarify`・`out_of_scope`・`smalltalk`（お礼を除く）の返事には、`actions` に、聞き方の例のボタン（3 つまで。登録のデータから作った `search_mixes`・`lookup_mixes` の操作と、`start_guide`）が付きます。ボタンは操作をそのまま送るので、AI も回数も使いません。AI が選ぶのは、`greeting`・`thanks`・`help` の種類だけで、文は AI に作らせません。
- `reply.kind` は `mix_lookup`・`search_result`・`material_lookup`・`prediction`（物性の予測）・`mix_suggestions`（配合の提案）・`prediction_unavailable`（いま予測できない）・`clarify`（条件を読み取れない・予測の比か空気量がない・提案の目標がない）・`out_of_scope`（範囲外。固定の文）・`smalltalk`（あいさつ・お礼・使い方の質問への固定の文。あいさつは、発話の「おはよう」「こんばんは」に出だしを合わせる）・`unreadable`（AI の応答が検証を通らない。回数は戻さない）。
- 表のマスは、数値のマスだけ `v`（数値）を持ち、`t` は表示の文字列です。書式は Go だけが持ちます（`toLocaleString` と同じ桁区切り・四捨五入。最短の 10 進表現を文字のまま四捨五入）。
- `understood` は、AI が読み取った内容を、検証済みの値から Go が書いたものです（AI の文字列は出しません）。以上と以下・否定・別の配合の取り違えは検査できないので、毎回出します。
- `state` は信用しません。モード・決めた内容・配合の id・配列の長さを毎回検査します。権限や回数は入れません。ガイドの項目は、下の「[ガイドモード](#ガイドモード)」の「状態」です。
- 操作（`op.type`）は `lookup_mixes`（`mix_ids`・`curing_id`・`age_days`・`asked`）、`search_mixes`（`conductivity_max`・`conductivity_min`・`strength_min`・`strength_max`・`type_id`・`sort_by`・`order`）、`lookup_materials`（`material_ids`・`asked`）、`predict_mix`（`ratio`・`water_cement_pct`・`air_content_pct`・`material_ids`・`curing_id`・`age_days`・`type_id`。下の「[チャットの予測](#チャットの予測)」）、`suggest_mixes`（`conductivity_max`・`strength_min`・`material_ids`・`curing_id`・`age_days`・`type_id`。下の「[配合の提案](#配合の提案)」）。値は、W/(m·K)・N/mm²・日・% です。ガイドの操作は、下の「ガイドモード」です（`start_guide` は、探した条件を引き継ぎます）。ガイドの操作のうち AI も選ぶのは `show_result`（完了したガイドの結果をもう一度まとめて出す。引数なし）だけで、`state` に結果（`done` と `last_result`）があるときに限ります。回答は `guide_result` で、確認の質問は付けず、続きのボタン 3 つだけです。
- ガイドの設計がある（途中・完了後）状態の `clarify`・`out_of_scope`・`smalltalk` の返事には、聞き方の例のボタンの代わりに、`guide_resume`（「ガイドの続き」「直しの続き」）の 1 つだけが付きます（例と、画面が出し直す前の選択肢が重なって、次の質問の候補が 6 つになるのを防ぐため）。

処理の順は、認証 → 大きさと形の検査 → 頻度・同時数（メモリー）→ データ（読み取りのキャッシュ）→ 回数の予約（DB）→ AI → 出力の検証 → 実行です。

認証は、本文を読む前に行います。`Authorization` がある要求は、本文を読む前に JWT を検証し、無効なら（`text` でも `op` でも）本文を読まずに 401 にします。`Authorization` がない要求（未ログイン）は、`text`・`op` とも通します。画面のサーバーは、ログイン中でも `op` には `Authorization` を付けません（セッションが無効・期限切れでも、ボタンは使えます）。`text` は、未ログインの人たち全員で 1 つの枠（`CHAT_DAILY_LIMIT_ANON`。既定 100。DB の subject は `*anon`）と全体の枠で数え、短時間の連打は、画面のサーバーが付ける `X-Mixsim-Client`（接続元の IP）ごとに見ます。API は直接呼べるので、この値は偽れますが、日の枠は偽れません（偽って得られるのは連打の余裕だけです）。

### AI の出力の検証

AI の出力は schema を信用せず、Go が検証します。

- **形の検証:** 未知の項目・後ろの余り・全項目の有無・enum・件数・key の有無・今の状態で許す操作を見ます。
- **数値の照合:** 発話（NFKC で全角を半角にし、桁区切りを除く）の中の抜き出し（`quote`）と照合します。`quote` が発話の部分文字列で、数の途中で切れていないこと（通さない例は下の表）、中の数字が `value` と一致すること（数字は 1 つ。比だけは「5:1」「5：1」「5対1」の形で、右が 1 のもの）、役割ごとの単位と範囲に入ることを確かめます。漢数字は照合できないので、読み取れなかったことにします。その操作で使わない役割の数値があれば、黙って捨てずに `unreadable` にします。
- **予測の数（`predict_mix`）の取り違え:** 比の中の数を、ほかの数（水セメント比・強度など）に使ったもの、直前に「水セメント比」「W/C」「空気量」とある数を、別の役割に入れたものは通しません。発話に比があるのに読んでいない出力、逆の比（C:P）、比の呼び名と違う骨材（B:C なのにパーライト）も通しません。
- **単位:** 単位（`none` 以外）は、発話の数の直後に書かれた単位の語（`日`・`週間`・`m3`・`立米`・`L`・`リットル`・`m2`・`平米`・`mm`・`cm`・`m`・`センチ`・`%` など。長い語を優先し、`mm` を `m` と読みません）と一致することを確かめます。「1 週」を `days` と読んだり、単位の語がない数に単位を付けたりしたものは通しません。換算（1 週 = 7 日など）は Go がします。
- **言葉だけの断熱の程度:** `search_mixes`・`suggest_mixes` で `level` が `insulation_high`・`insulation_some` のときは、ガイドの選択肢（`guideInsulationChoices`）と同じ熱伝導率の上限にして絞り、`understood` にも出します（熱伝導率の上限の数値もあるときは、数値を使います）。
- **AI に渡す物:** 固定の指示・配合と材料と種類の key・名前・分類・状態の要約・今の発話だけです。利用者の ID・メール・JWT・測定値・単価・過去の発話は渡しません。

| 発話 | 通さない抜き出し |
|---|---|
| 「0.15」 | 「0.1」 |
| 「0.1」 | 「1」 |
| 「12」 | 「1」 |
| 「16:1」 | 「6:1」 |
| 「P:C=5:1」（水セメント比として） | 「5」「1」 |
| 「水セメント比 0.52%」（単位なしとして） | 「0.52」 |
| 「.5」 | 「5」（「.5」は 0.5 と読みます） |

### 回数と上限

AI を呼ぶ自由入力だけを数えます。値は仮で、環境変数で変えます（`CHAT_DAILY_LIMIT_USER`・`CHAT_DAILY_LIMIT_ANON`・`CHAT_DAILY_LIMIT_ALL`・`CHAT_MAX_OUTPUT_TOKENS`。下の「[環境変数](#環境変数)」の表）。

| 上限 | 値 | 数える場所 |
|---|---|---|
| 発話 / 要求の本文 | 200 文字 / 16 KB | Go |
| AI に送る全体（指示・カタログ・schema・状態・発話） | 12 KB（超えたら呼ばない。503 `chat_disabled`） | Go（バイト数） |
| 出力（思考を含む） | 1024（`CHAT_MAX_OUTPUT_TOKENS` で変える） | 提供元の設定 |
| 同じ人の同時 / 1 分、全体の同時 | 1 / 6、4 | Go のメモリー（補助） |
| 1 人 / 未ログインの全員 / 全体の 1 日（日本時間） | 50 / 100 / 300 | DB（`chat_usage_daily`。マイグレーション 0003） |

予約は 1 文で、本人 → 全体の順に数え、どちらの上限も超えません（順を逆にすると、本人が断られた分まで全体を使います）。全体が尽きた後は、本人の数だけが増えます。上限に達した本人・全体は、その日の分をメモリーに覚え、DB を呼ばずに 429 にします。全体の行が新しくできた回（その日の最初）に、90 日より前の行を消します。本文は保存しません（DB にあるのは、利用者の ID・日付・回数だけです）。AI が失敗しても、回数は戻しません。

### チャットのエラー

形は、ほかの経路と同じ（[エラー](#エラー)）で、`code` が必ず付きます。

| 状況 | 状態 | code | 回数 |
|---|---|---|---|
| 形が違う・長すぎる・知らない操作・値が範囲外の操作・つじつまの合わない状態 / 本文が 16 KB 超 / Content-Type | 400 / 413 / 415 | `invalid_request` | 使わない |
| 期限切れ・無効な JWT（`Authorization` を付けた `text`・`op` とも。本文を読む前に断る）/ 鍵が取れない（`Authorization` を付けたとき） | 401（`WWW-Authenticate: Bearer`）/ 503 | `login_required` / `login_unavailable` | 使わない |
| 同じ人が処理中・短時間の連打 / 全体の同時（ボタンの操作では、`predict_mix`・`suggest_mixes` の計算だけ。下の「[予測](#予測)」） | 429（`Retry-After`） | `too_fast` | 使わない |
| 1 人（未ログインは全員で 1 つ）・全体の 1 日の上限（`Retry-After` は日本時間の 0 時まで） | 429 | `quota_user` / `quota_all` | 使わない |
| チャット未設定 / 回数を数えられない（DB の失敗）/ AI に送る内容が大きすぎる | 503 | `chat_disabled`（AI は呼ばない） | 使わない |
| AI の提供元の 429、Claude API の 402（支払い） | 503 | `llm_limited` | 戻さない |
| AI の提供元の 5xx・時間切れ・遮断、Claude API が 400 で返す残高切れ・支出上限の停止 | 502 | `llm_unavailable` | 戻さない |
| 応答は来たが検証を通らない | 200（`reply.kind` が `unreadable`） | — | 戻さない |
| 読み取りに失敗した | 500 | `internal_error` | 使わない |

時間は、AI の呼び出し 15 秒・Go 全体 22 秒で、画面の Route Handler（25 秒）と `WriteTimeout`（30 秒）より短くしています。

### AI の提供元

`CHAT_PROVIDER` で、Claude API と Gemini API から選びます。次の決まりは、どちらも同じです。

- 1 発話につき 1 回だけ呼び、再試行はしません。失敗しても、回数は予約済みで戻しません。
- 構造化出力で、操作の JSON を 1 回返させます。出力の上限は `CHAT_MAX_OUTPUT_TOKENS`（既定 1024）です。
- キーは、ヘッダーだけで送ります（URL・本文に出ません）。接続先は、SDK が読む環境変数に左右されないよう、コードで固定しています。
- HTTP クライアントは、リダイレクトを追わず、応答の大きさを 256 KB に制限し、1 回 15 秒で切ります（同じ部品。`backend/chat_provider.go`）。
- モデルの名前の形は英小文字・数字・`.`・`_`・`-` だけで、`-latest` の別名は使えません（版が黙って変わるため）。
- ログに出すのは、種類・操作・モデル・ミリ秒・トークン数（入力・出力・思考。Claude API の出力は、思考を除いた数）と、失敗の理由の固定語（`reason=http_429`・`timeout`・`max_tokens`、Claude API の `refusal`、Gemini API の `safety` など）だけです。本文・キー・提供元のエラー本文は出しません。
- 終了の理由が正常（Claude API の `stop_reason` は `end_turn`、Gemini API は `STOP`）以外は、本文があっても使いません。思考の部分は読みません。
- 失敗は 4 つに分けます。

| 分類 | 返し方 | Claude API | Gemini API |
|---|---|---|---|
| `ErrLimited` | 503 `llm_limited` | HTTP 429（レート・層の上限）・402（支払い） | HTTP 429・`RESOURCE_EXHAUSTED` |
| `ErrUnavailable` | 502 `llm_unavailable` | それ以外の HTTP の誤り（400・401・403・404・5xx・529）・時間切れ・接続の失敗 | それ以外の HTTP の誤り（400・401・403・404・5xx・3xx）・時間切れ・接続の失敗 |
| `ErrBlocked` | 502 `llm_unavailable` | `stop_reason` が `refusal` | 安全のための遮断（`SAFETY` など・プロンプトの遮断） |
| `ErrBadOutput` | 200 `unreadable` | `max_tokens`・本文が空・JSON が壊れている・応答が大きすぎる | `MAX_TOKENS`・候補なし・本文が空・JSON が壊れている・応答が大きすぎる |

#### Claude API

公式の Go SDK（`github.com/anthropics/anthropic-sdk-go/v2` v2.19.0。版は固定）の Messages API（`POST /v1/messages`）を使います（`backend/chat_anthropic.go`）。

- 構造化出力は、`output_config.format` の `json_schema` です。schema は、Claude が受けられる形に直して送ります（すべての object に `additionalProperties: false` を付け、配列の `maxItems`・`minItems` を外す。件数の上限は Go の検証が見るので、守りは変わりません）。システムの指示は `system`、カタログ・状態・発話は 1 つの JSON のデータとして `user` に入れます。
- 思考は、`output_config.effort` を `low` にして最小にします。`thinking` の無効化は送りません（Claude Sonnet 5.5 と Claude Opus 5.5 は 400 にするため、モデルを替えても同じ要求で通ります）。`temperature` など、モデルによって 400 になる設定も送りません。出力の上限の項目は `max_tokens` です。
- SDK の再試行は既定で 2 回なので、0 にしています。
- キーは、SDK が付けるヘッダーで送ります。SDK が読む環境変数（`ANTHROPIC_BASE_URL`・`ANTHROPIC_API_KEY`・`ANTHROPIC_AUTH_TOKEN`・プロファイルなど）は、接続先も認証も `WithoutEnvironmentDefaults` で切り、接続先は `https://api.anthropic.com/` です。
- 残高切れと、自分で決めた月間支出上限の停止は、400 で返ることがあり、ログの `reason=http_400` で区別はつきません（Console の請求ページで見ます）。
- 費用は、使った分のトークンで決まります（Haiku 5.5 は、入力 100 万トークンあたり $0.10・出力 $0.50）。上の 3 つの回数の上限が、使いすぎを止めます。Anthropic の Console では、組織の月間支出上限（Spend limits）を設定します。

#### Gemini API

公式の Go SDK（`google.golang.org/genai` v1.79.1。版は固定）の `generateContent` を使います。

- 構造化出力は、`responseMimeType: application/json` と `responseJsonSchema` です。
- `temperature` は送らず、思考は最小（`thinkingLevel: MINIMAL`）です。出力の上限の項目は `maxOutputTokens` です。
- SDK の「続きの自動の呼び出し」（`AutomaticContinuation`。SDK の既定は有効）も止めています。
- キーは、`x-goog-api-key` のヘッダーで送ります。接続先（`https://generativelanguage.googleapis.com/`）・版（`v1`）・背景（Gemini API）は、SDK が読む環境変数（`GOOGLE_GEMINI_BASE_URL`・`GOOGLE_GENAI_API_VERSION`・`GOOGLE_GENAI_USE_VERTEXAI` など）でなく、コードで決めています。

#### 環境変数

| 名前 | 既定 | 意味 |
|---|---|---|
| `CHAT_PROVIDER` | 空 | `anthropic`（Claude API）か `gemini_api`（Gemini API） |
| `ANTHROPIC_API_KEY` | 空 | Claude API のキー（`CHAT_PROVIDER=anthropic` のとき）。空白・改行・全角を含む値は使えない |
| `ANTHROPIC_MODEL` | `claude-haiku-5-5` | モデル（`CHAT_PROVIDER=anthropic` のとき） |
| `GEMINI_API_KEY` | 空 | Gemini API のキー（`CHAT_PROVIDER=gemini_api` のとき）。空白・改行・全角を含む値は使えない |
| `GEMINI_MODEL` | `gemini-3.5-flash-lite` | モデル（`CHAT_PROVIDER=gemini_api` のとき） |
| `CHAT_DAILY_LIMIT_USER` | 50 | 1 人の 1 日（日本時間）の上限。0 は全員が断られる |
| `CHAT_DAILY_LIMIT_ANON` | 100 | 未ログインの人たち全員で分ける 1 日の枠（全体の上限とは別に数える） |
| `CHAT_DAILY_LIMIT_ALL` | 300 | 全体の 1 日の上限 |
| `CHAT_MAX_OUTPUT_TOKENS` | 1024 | 1 回の出力の上限（思考を含む。64〜8192） |

- 回数・出力の上限の値が正しくないときは、API は起動しません。
- 提供元の名前・キーが空か、提供元の名前・キー・モデルが正しくないときは、API は起動し、チャットの自由入力だけが 503 `chat_disabled` になります（ボタンの操作は使えます）。理由はログに出ます（キーの値は出ません）。

## ガイドモード

配合を作る相談を、選択肢で順に決めていき、練る材料の量まで出す流れです。分野 → 断熱性 → 強度（届く範囲）→ 候補の表 →（もっと断熱・安く・強く・ほかの候補）→ 全部は満たせないときの緩和案 → 作る量（供試体・面積と厚さ・体積）→ 結果（練る量・使う材料と量・物性と目標。直したあとは変わる点、2 配合の間の配合は根拠も付く）→「この配合でよいですか？」→「OK」で、一言（`notices`）のあとに A3 横 1 枚のシミュレーションレポート（金額・1 m³ の配合・質量の内訳・強度の曲線）。割増・ミキサー・決めた内容は、結果のあとも直せます（「条件を変える」）。

- 数値・結論・表・文は、すべて Go が作ります。AI は通りません（ログインも回数も要りません。認証の決まりは、上の `op` と同じです）。
- 画面は、返事（`reply`・`steps`・`trail`）から描くだけです。計算の前提の値（2 配合の間の補間の両端・刻み・割増・ミキサー・選択肢）と、計算は、Go（`backend/guide_*.go`）が正本です。
- 養生と材齢は、水中養生・4 週（材齢 28 日）に固定です。引き継ぐ条件が違うと、`notices` に「ガイドモードは、水中養生・4 週の値で比べます。」と出し、固定の値で比べます。
- 提案できる配合は、登録の配合と、実測の 2 配合（P:C=4.5:1 と 6:1）の間を P:C 0.1 刻みで直線で結んだ配合（P:C=4.7:1 など。値は、予測モデルではありません）です。

### 操作

画面は、返事の `actions[].op`（と `trail[].op`）を、そのまま `input.op` に入れて送り返します。画面が自分で作る操作は、`start_guide`（最初の 1 回）と、数値の入力欄から作る `guide_apply` だけです。

| `op.type` | 入力 | 動き |
|---|---|---|
| `start_guide` | 条件（下）。省くと分野から聞く | ガイドを始める。search の回答のボタンが持つ（探した条件・回答した配合を引き継ぐ）。ガイドの途中なら、条件を重ねる（条件が空なら、いまの質問を出し直す）。完了後は、新しい設計として始める |
| `new_design` | 条件（同上） | 新しい設計を始める（状態を作り直す）。完了後に「別の配合を考える」を選んだときの「新しい会話で始める」 |
| `guide_field` | `field`（`コンクリート`・`ポリウレタンフォーム`・`その他`） | 分野を選ぶ。準備中の分野は、`notices` に出して、分野を聞き直す |
| `guide_apply` | 条件（1 つ以上） | 答えを重ね、影響する後の項目だけ聞き直す。選択肢（断熱性・強度・作る量・割増・ミキサー・ゆるめる条件）も、数値の入力欄も、この操作。`priority`・`more` だけなら、候補を出し直す |
| `guide_pick` | `pick_key`（`m<配合の id>`・`r<P:C>`。候補の `actions` が持つ） | 候補から配合を選ぶ。作る量が決まっていれば結果、なければ作る量を聞く |
| `guide_rank` | `mode`（`insulation`・`cost`・`strength`・`more`） | 候補を出し直す（もっと断熱・安く・強く・ほかの候補） |
| `guide_redo` | `step`（`field`・`type`・`insulation`・`strength`・`pick`・`quantity`・`spare`・`mixer`） | 決めた内容を直す。完了後に `field` を選ぶと、新しい会話で始めるかを聞く |
| `guide_fix` | なし | どこを直すかを聞く（決めた内容の一覧から選ぶ。作る量を決めたあとは、割増・ミキサーも並ぶ） |
| `guide_resume` | なし | いまの質問（`state.step`）を出し直す。質問に答えたあと、ガイドに戻る |
| `guide_report` | なし | 結果のあとの「この配合でよいですか？」の「OK」。いまの結果（`state.last_result`）から、A3 横のシミュレーションレポート（`kind` が `guide_report`）を作る。結果がまだなら、いまの質問を出し直す |

条件（`start_guide`・`new_design`・`guide_apply`）は、次の項目です（画面の JS の `Found` と同じ）。

| 項目 | 意味 |
|---|---|
| `mix_ids` | 配合（1 件）。回答した配合を引き継ぐ |
| `type_id` | 種類の指定（断熱 1・普通 2・高強度 3）。普通・高強度は、断熱性を聞かない |
| `conductivity_max`・`no_conductivity` | 熱伝導率の上限（W/(m·K)）・断熱は条件にしない |
| `strength_min`・`no_strength` | 圧縮強度の下限（N/mm²）・強度は指定しない |
| `quantity` | 作る量。`{"method":"volume","volume":5}`（m³）・`{"method":"area","area":30,"thickness":100}`（m²・mm。片方だけも可。もう片方を聞く）・`{"method":"specimens","count":6,"diameter":100,"height":200}`（本・mm。寸法を省くと φ100×200） |
| `spare_pct`・`mixer_l` | 割増（0〜100 %）・ミキサーの容量（L） |
| `ratio`・`nominal`・`beads` | 配合を P:C・呼び強度・ビーズコンクリートで指定する（なければ「登録がありません」） |
| `priority`・`more` | `cost`・`insulation`・`strength` の優先、ほかの候補 |
| `other_field` | 別の分野（準備中なら断る。完了後は、新しい会話を勧める） |
| `curing_id`・`age_days` | 水中・28 日と違えば、`notices` で知らせる（値は固定のまま） |

### 回答の形

回答の形は、上の「チャット」と同じです（`understood`・`reply`・`steps`・`state`）。ガイドの `understood` は空です。足したのは次の項目だけです（どれも、なければ省かれます）。

```jsonc
{ "v": 1, "understood": [],
  "reply": {
    "kind": "guide_question",       // guide_question・guide_candidates・guide_result・guide_report・guide_notice
    "headline": "", "detail": "", "premise": [], "blocks": [], "refs": [],
    "notices": ["…"],               // 回答の前に出す短い文（読み取った内容の注意）
    "question": "断熱性はどのくらい必要ですか？",   // 選択肢への問い（guide_question・guide_candidates）
    "prompt": { "placeholder": "熱伝導率の上限（例: 0.095）", "hint": "「0.095」のように…" },   // 選択肢のほかに自由に答える欄
    "actions": [ { "label": "高い断熱がほしい", "sub": "熱伝導率 0.1 W/(m·K) 以下・圧縮強度は 1.60 N/mm² まで",
                   "group": "choice", "op": { "type": "guide_apply", "conductivity_max": 0.1 } } ],
    "divider": "シミュレーションが完了しました。ガイドモードを終了します。" },   // 区切りの文（レポートを出したとき・質問に答えて戻るとき）
  "steps": [ { "title": "量を計算する", "count": 7, "lines": [ { "term": "回数", "text": "99.9 L ÷ 60 L → 2 回（切り上げ）" } ] } ],
  "trail": [ { "step": "insulation", "name": "断熱性", "text": "熱伝導率 0.1 以下", "op": { "type": "guide_redo", "step": "insulation" } } ],
  "state": { "mode": "guide", "done": false, "step": "strength", "design": { … }, "recent_mix_ids": [], "shown_keys": [], "candidates": [], "last_result": null } }
```

| `reply.kind` | 何の回答か |
|---|---|
| `guide_question` | 選択肢で聞く質問 |
| `guide_candidates` | 候補の表 |
| `guide_result` | 結果（練る量・使う材料・目標との判定） |
| `guide_report` | A3 横 1 枚のシミュレーションレポート（「OK」のあと） |
| `guide_notice` | 選択肢のない短い案内 |

下の「選択肢」は `group` が `choice` の `actions`、「続きのボタン」は `group` が `follow` の `actions` です。

**`guide_question`**

- `question`: 問い。選択肢の `sub` は補足
- `detail`: 問いの下の注記
- `prompt`: 自由に答える欄の案内
- `blocks`: 緩和案では、先頭（`summary`）が「この条件を満たす配合は、今のデータにありません。」とその理由。断熱コンクリートの目標で、予測が設定されていれば、選択肢に「この目標で、新しい配合を提案する」（`suggest_mixes`。下の「[配合の提案](#配合の提案)」）も付きます

**`guide_candidates`**

- `headline`: 結論
- `premise`: 前提条件
- `blocks`: 表（`candidates`）と注記。値のマスは `v` と `t`、いちばん良い値は `best`、配合の名前のマスの `sub` は種類と主材料
- `question`: 「どの配合の結果を見ますか？」。選択肢が候補（`guide_pick`）
- 続きのボタン: 「もっと断熱」「もっと安く」「もっと強く」「ほかの候補を見る」「条件を直す」

**`guide_result`**

- `headline`: 何をどれだけ練るかと回数（例: 断熱コンクリート（P:C=4.8:1）を 1.05 m³ 練る計画ができました。150 L のミキサーで 7 回に分けて練ります。）
- `detail`: 目標に届かないときの文（と、聞かれたときの費用）
- `premise`: 前提条件
- `blocks`: 下の「結果の `blocks`」
- `question`: 「この配合でよいですか？」。選択肢は「OK」（`guide_report`）と「条件を変える」（`guide_fix`）
- 続きのボタン: 「作る量を変える」「ほかの候補を見る」「別の配合を考える」の 3 つ
- `state.done` が true になります（`divider` は付けません）

**`guide_report`**

- `headline`: 「シミュレーションレポート」
- `detail`: 「〈種類〉（〈配合〉）を 〈量〉 練る」（例: 断熱コンクリート（P:C=4.8:1）を 1.05 m³ 練る）
- `premise`: 前提条件
- `blocks`: 下の「レポートの `blocks`」。ほかの配合との比較と根拠は入れません
- 続きのボタン: 結果と同じ
- `notices`: 一言（「選んだ内容を A3 横 1 枚のレポートにまとめました。…」）。画面は、このレポートを「レポート」タブにも残します
- `divider`: 「シミュレーションが完了しました。ガイドモードを終了します。」
- PDF は、下の「レポートの PDF」

**`guide_notice`**

- 新しい設計を始めるかの確認（`actions`: 「新しい会話で始める」`new_design`、「今の結果を直す」`guide_apply` か「このまま会話する」`guide_resume`）
- 結果のあとのボタンの出し直し

`blocks` の部品（`type`）は、チャットと同じ `table`・`facts`・`notes` と、ガイドの `summary`（`title` が太字の結論、`text` が続き）・`paragraph`・`note`（`text`）・`section`（`title` の見出しと `children`）・`strength_curve`・`conductivity_chart` です。数値のマスは、丸める前の値（`v`）と表示の文字（`t`）の両方を返します。

結果の `blocks`（この順。金額・1 m³ の配合・強度の伸び方は、レポートに出します）:

| `id` | `type` | 中身 |
|---|---|---|
| `weigh` | `section` | 使う材料と量。量る水は、軽量骨材の吸水分を足した値。ミキサーの回数が 2 回以上なら、1 回の量の列が付く。材料名のマスの `sub` が、かさ容積・吸水分・表乾の注記 |
| `properties` | `section` | 物性（水中養生・4週）。表は 項目・結果・目標・判定で、目標があれば判定が ✓ か ✕ |
| `change` | `section` | 変わる点（直したあとだけ） |
| `basis` | `section` | 根拠（2 配合の間の配合だけ） |

レポートの `blocks`（この順）:

| `id` | `type` | 中身 |
|---|---|---|
| `report_info` | `facts` | 紙の上の情報欄。配合・練る量・作る量・作成日（日本時間）・目標 |
| `weigh` | `section` | 使う材料と量。結果と同じ表に「買う金額 (円)」の列と「合計」の行、買う荷姿の金額の注記が付く |
| `recipe` | `section` | 1 m³ の配合 |
| `composition` | `table` | 質量の内訳。列は 材料・質量 (kg/m³)・割合 (%)（数値は `v`）。水は骨材の吸水分を足した量、かさ容積の材料も質量で出す。`text` が合計の質量。画面がドーナツ図にする |
| `properties` | `section` | 物性と目標 |
| `conductivity` | `section` | 断熱性の図。点が 2 つに満たないときは出ません |
| `strength` | `section` | 強度の伸び方 |
| `report_note` | `note` | 値がすべて架空である注記 |

図の部品と `steps` の中身:

- `conductivity_chart`: `points`（登録の配合の点と、選んだ配合の点。`name`・`x`＝絶乾比重・`y`＝熱伝導率・`xt`・`yt`＝表示の文字・`selected`。絶乾比重の小さい順。断熱性のある配合だけ）、`x_title`・`y_title`（軸の題）、`limit`（目標の熱伝導率〔以下〕。なければ null）。
- `strength_curve`: `known`（実測の点。材齢・`v`・`t`）、`curve`（材齢 1〜28 日の曲線と幅 `lower`・`upper`）、`band`（0.15）、`limit`（目標の強度。なければ null）。曲線は、材齢 7 日と 28 日の 2 点を通る S(t) = t / (a + b t) で、予測モデルではありません。
- `steps`: 実際に行った処理です。候補を出したとき（4 週の測定結果・単位量・荷姿と単価の件数）、結果を出したとき（単位量・吸水分・荷姿と単価の件数と、量を計算した式 `lines`。式は「名前」と「式」）に付きます。同じ処理を出し直すかの記憶は持たないので、毎回付きます。

### 状態

`state` は、毎回、返ったものをそのまま次の要求に付けます（Go が毎回検査し直します）。ガイドが使う項目は次のとおりです。

| 項目 | 中身 |
|---|---|
| `mode` | `search`（通常の会話）・`guide`。設計が完了すると `search` に戻ります（`done` が true）。完了後も、ガイドの操作は使えます |
| `done` | 設計を完了した（結果を出した） |
| `step` | いま聞いている項目: `field`・`insulation`・`strength`・`candidates`・`quantity`・`spare`・`mixer`・`relax`・`fix`・`new_design`・`result`（なければ null）。`guide_resume` が使う |
| `design` | 決めた内容。`field`（空は未選択）・`type_id`・`conductivity`・`strength`（`{"answered":bool,"value":number\|null}`。未回答と「条件なし」を分ける）・`pick`（`{"mix_id":2}` か `{"ratio":4.7}`）・`quantity`・`spare_pct`・`mixer_l`・`wants_cost`。なければ null |
| `shown_keys` | 出した候補の印（`m<id>`・`r<P:C>`。出した順）。「ほかの候補」が、出していない候補を選ぶのに使う |
| `candidates` | 直前に出した候補の印。質問に答えたあと、選択肢を出し直すのに使う |
| `last_result` | 結果を出したときの `design`（変わる点の比較用。配合と作る量がそろった形） |
| `recent_mix_ids` | 直前の回答の配合（search の回答。ガイドの操作は変えません） |

つじつまの合わない状態（設計がないのに `mode` が `guide`・完了・`step`・`last_result` がある、知らない項目・分野・種類・`step`・範囲外の数値・配合と P:C の両方）は 400 です。

もう登録にない配合（画面から登録したあとに取り消した物）を指す分は、断らずに外します（`recent_mix_ids`・`candidates`・`last_result`）。`design.pick` がその配合なら、選ぶ前に戻し、ガイドの続きで「選んだ配合は、もう登録がありません。選び直してください。」と知らせます。候補のボタン（`guide_pick`）も同じです。

### 質問に答えて戻る・結果の直し

- ガイドの途中・完了後に、自由入力（AI）やボタンで検索の 3 操作を送ると、`state` のガイドの進み（`mode`・`step`・`design` など）は変えずに答えます。予測（`predict_mix`）と提案（`suggest_mixes`）も同じです（提案は、配合を開くボタンも残します）。回答には、ガイドの開始の案内（`start_guide`）は付かず、代わりに「ガイドの続き」（完了後は「直しの続き」）の `guide_resume` と、`divider`（「ガイドの続きです。」「直しの続きです。」）が付きます。画面は、答えを出したあと、`guide_resume` を送って、質問を出し直します。
- AI が選ぶガイドの操作は、`show_result` だけです（ほかは `lookup_mixes`・`search_mixes`・`lookup_materials` など）。数値だけの入力（「0.095」「5 m³」など）は、画面が `guide_apply` の操作にして送ります（`prompt.hint` が、その書き方の案内です）。
- 結果の直し（作る量・配合・割増・ミキサー・断熱性・強度）は、結果の `actions` と `trail` の操作です。直した結果には、前の結果との違い（変わる点の表）が付きます（配合・量が同じなら付きません）。

### レポートの PDF

`POST /api/chat/report-pdf`。本文は `/api/chat/turn` と同じ形（`v`・`input`・`state`）で、`input` は `{"type":"op","op":{"type":"guide_report"}}` だけを受けます（自由入力・ほかの操作は 400）。`state` は、レポートを出した回答（または結果の回答）のものです。

- API が、その状態から、レポートの回答（`guide_report`）と同じ計算で部品を作り、A3 横 1 枚の PDF に描いて返します（`backend/report_pdf.go`・`backend/internal/reportpdf/`）。画面が持つ値は使いません。結果を出していない状態は 400 `invalid_request` です。
- 成功は 200 で、`Content-Type: application/pdf`・`Content-Disposition: attachment; filename="mixsim-report.pdf"`・`Cache-Control: no-store`。失敗は、ほかの経路と同じ形（[エラー](#エラー)）です。
- ログイン・AI・回数は使いません。DB は、チャットと同じ読み取り（覚えた結果）だけです。
- 公開の URL なので、同時に作る数を 2 に絞り、いっぱいのときは 429 `too_fast`（`Retry-After` つき）を返します。画面は、作っている間はボタンを押せなくします。
- 内容が 1 枚に収まらないときは、文字と余白を 1.5 倍から 0.7 倍の間で縮めて収めます。
- 日本語のフォントは BIZ UDPGothic（Regular・Bold。SIL Open Font License 1.1。`backend/internal/reportpdf/fonts/`。ライセンスの全文は同じフォルダーの `OFL.txt`）を、実行ファイルに埋め込んでいます。PDF には、使った文字だけが入ります。

### ガイドのエラー

形が違う操作（知らない項目・範囲外の値・操作に合わない項目・条件が空の `guide_apply`・知らない配合や分野）と、つじつまの合わない状態は、400 `invalid_request` です（上の「チャットのエラー」）。ガイドに使う配合（P:C=4.5:1 と 6:1）が登録にないデータでは、500 `internal_error` です。回数は使いません。

### 正しさの確かめ方

Go に移す前の画面の JS の出力から作った正解データ（`backend/testdata/chat/guide-golden.json`。作り方は `backend/testdata/chat/gen/gen-guide-golden.mjs`）と、数値は相対誤差 1e-9、文字列は完全一致で照合します（`backend/chat_guide_golden_test.go`）。登録の配合 7 と 2 配合の間 14 × 養生 2 × 材齢 2 の値、目標の組と境目の値、作る量の 3 方式（割り切れる回数・0.1 m³ の境）× 割増 × ミキサーの金額と荷姿、緩和、通しの操作（選択肢を乱数でたどった 124 通りと、結果の格子）を比べています。結果の回答の形を整理した（2026-12-05）あとの結果の記録は、生成スクリプトでなく、正解データを直接直してあります（`gen-guide-golden.mjs` は整理前の形。次に記録を作り直すなら、先にそれを直します）。緩和案に提案のボタンを足した分（2026-12-26）も、同じです。同点は「先のもの」が勝ちます（`slices.SortStableFunc`。map の順に頼りません）。丸めは、最短の 10 進表現を文字のまま四捨五入します（`toLocaleString` と同じ文字）。

## 予測

`POST /api/predictions`。断熱コンクリートの配合から、絶乾比重・熱伝導率（平均温度 23℃）・圧縮強度を予測します。ログインは要りません。チャットの自由入力のような、1 日の回数の上限もありません（連打の制限は、下にあります）。画面では、チャットの `predict_mix`（下の「[チャットの予測](#チャットの予測)」）と `suggest_mixes`（下の「[配合の提案](#配合の提案)」）が、同じモデルを使います。

**学習データは、すべて自分で作った式から出した架空の値です。誤差（`targets`）は、その式に対する数字で、現実のコンクリートに対する精度ではありません**（[predictor/README.md](../predictor/README.md)）。

```bash
curl -s http://localhost:8600/api/predictions -H 'Content-Type: application/json' \
  -d '{"aggregate_id":5,"cement_id":1,"volume_ratio":6,"water_cement_pct":50,"air_content_pct":24.6}'
```

| 本文の項目（すべて必須） | 意味 |
|---|---|
| `aggregate_id` | 軽量骨材（`/api/materials` の id） |
| `cement_id` | セメント（同上） |
| `volume_ratio` | P:C・B:C（かさ容積の比。セメントが 1）。0 より大きく 100 未満 |
| `water_cement_pct` | 水セメント比（%。有効水量）。0 より大きく 1000 未満 |
| `air_content_pct` | 空気量（%。気泡とすき間の合計）。0 以上 100 未満 |

```jsonc
// 200（養生 2 × 材齢 2 × 物性 3 の 12 個。id は /api/reference-data のもの）
{ "model": { "id": 1, "name": "ガウス過程", "version": "1", "description": "断熱コンクリートの架空の学習データ 42 配合で学習",
             "targets": [ { "property_id": 1, "mean_error": 0.0918, "mean_error_pct": 5.8, "in_range_pct": 93.5 } ] },
  "out_of_range": [],   // 範囲の外なら [ { "item": "volume_ratio", "value": 9, "low": 3.6, "high": 6.7 } ]
  "predictions": [ { "curing_condition_id": 1, "property_id": 3, "age_days": 28, "value": 0.423, "low": 0.408, "high": 0.439 } ] }
```

- `low`・`high` は、95% の幅です。値と幅は、小数 3 桁に丸めます。比重と熱伝導率は絶乾、圧縮強度は、水中養生が湿潤・気中養生が気乾の値です。
- `targets` は、物性ごとの誤差です。配合ごとに分けた交差検証で、隠した配合を予測して比べた、ずれの平均（`mean_error`。物性の単位）・ずれの割合の平均（`mean_error_pct`）・95% の幅に入った割合（`in_range_pct`）です。
- `out_of_range` は、学習した範囲（`low`〜`high`。軽量骨材ごと）の外にある項目です。予測値は返しますが、あてになりません。`item` は、本文の 3 つの数値の項目か、`aggregate_bulk_l`（1 m³ に入る軽量骨材のかさ容積 L。3 つの数値から計算）です。
- 計算は、`predictor/`（Python）の HTTP サービスがします。呼ぶのは API だけで、学習データとモデルを毎回渡します。DB の読み書きは API だけがします。
- 学習したモデルが DB にないときは、最初の予測のとき（チャットの予測・配合の提案、版の一覧、新しい配合の登録でも同じ）に、API が学習データで 1 回学習し、`prediction_models`・`prediction_targets` に保存します。モデルは、ほかの読み取りと同じく 1 時間覚えます。画面から登録した値も入れた学習は、下の「[学習し直し](#学習し直し)」です。
- `predictor` が止まっているときと、22 秒で終わらないときは 503 です。ほかの経路は、そのまま使えます。学習に失敗しても、次の要求でやり直します。時間切れになった計算は続けて結果を覚えるので、もう一度試すと、すぐ返ることがあります。
- 同じ条件の結果は、モデルごとに 1 時間覚えます（256 条件まで）。モデルが替わったら、計算し直します。
- 新しい条件の計算は、次の数までで、超えると 429（`Retry-After`）です。チャットの予測・配合の提案と合わせて数え、覚えている結果は数えません。

| 数える単位 | 同時 | 1 分 |
|---|---|---|
| 同じ接続元（`X-Mixsim-Client`） | 1 | 6 回 |
| 全体 | 4 | 20 回 |

### 学習し直し

画面から登録した測定値も入れて、予測のモデルを学習し直します。学習するたびに版が 1 つ増え、前の版にも戻せます。使えるのは、[測定値の登録](#測定値の登録)ができる人だけです。どの経路も、本文はありません。

| 経路 | 成功 | 失敗（下の「エラー」のほか） |
|---|---|---|
| `GET /api/prediction-models` | 200。`{"models":[…],"pending":1}`。`models` は版の一覧（新しい順。1 つの形は、下の `model` と同じ）、`pending` は、使っている版の学習と、いまの登録で、違っている記録の数（取り消した分も数える） | |
| `POST /api/prediction-models` | 201。学習して、新しい版として保存する | 409 `training`（ほかの学習が動いている）・409 `unchanged`（登録が、いちばん新しい版の学習から変わっていない） |
| `POST /api/prediction-models/{id}/activate` | 204。その版に切り替える | 404（版がない）・409 `training`（学習が動いている。切り替えても、学習の完了で上書きされるため） |

```jsonc
// POST の 201
{ "model": { "id": 2, "version": "2", "description": "断熱コンクリートの架空の学習データ 42 配合と、登録した 1 配合で学習", "trained_at": "2026-12-27T01:23:45Z",
             "active": true, "batch_count": 1, "targets": [ { "property_id": 1, "mean_error": 0.0921, "mean_error_pct": 5.8, "in_range_pct": 93.5 } ] },
  "previous": { "id": 1, … },   // 学習の前に使っていた版。形は model と同じ
  "switched": true,             // 新しい版に切り替えたか
  "worse": [],                  // 誤差が悪くなった物性の id。1 つでもあれば switched は false
  "mixes": [ { "mix_id": 1, "rows": [ { "curing_condition_id": 1, "age_days": 28, "property_id": 1, "measured": 1.1,
                                        "before": { "value": 0.98, "low": 0.87, "high": 1.11 }, "after": { … } } ] } ] }
```

- **学習に入れる値:** 架空の学習データと、画面から登録した断熱コンクリートの測定値です。登録した値は、配合・養生・材齢ごとに平均して（1 本ずつ同じ重み）1 点にします。サンプルデータの測定値と、ほかの種類への登録は入れません。`measured` もこの平均なので、サンプルデータも入った画面の平均とは違うことがあります。
- **誤差:** どの版も、同じ架空の配合を隠して当て、登録した値はいつも学習する側に入れて測ります。隠す配合が同じなので、版どうしで比べられます。
- **切り替え:** 誤差（`mean_error_pct`。小数 1 桁）が、使っている版より 0.2 ポイント以上増えた物性があれば（例: 5.8 → 6.0）、保存だけして切り替えません。打ち間違いで予測が崩れるのを防ぐためで、`activate` なら、どの版にも切り替えられます。
- 登録の断熱コンクリート全部の予測（養生 2 × 材齢 2 × 物性 3）を、版ごとに `predictions` に残します。
- 学習は、同時に 1 つだけです。途中で画面が閉じても、最後まで続けて保存します。失敗したら、版は残りません。

### チャットの予測

操作は `predict_mix` です。「P:C=5:1、水セメント比 52% なら？」のような発話か、聞き返しのボタンで動きます。

```jsonc
{ "type": "predict_mix", "ratio": 5, "water_cement_pct": 52 }
// 省けるもの: air_content_pct、material_ids（軽量骨材とセメントを 1 つずつまで）、curing_id（1 水中・2 気中）、age_days（7・28）
```

- **比（`ratio`。P:C・B:C）がないときは、予測せずに聞き返します**（`clarify`。比を足したボタンが付く）。断熱でない種類（`type_id`）と、学習していない材料も、予測しません。
- 言われない条件は、比がいちばん近い登録の断熱コンクリートから補います。骨材の指定がなければ、パーライトの配合だけから選びます。混和剤の割合も、その配合と同じです。補った値は、`reply.premise` に出します。
- 言われない空気量は、P:C=4.5:1 と 6:1 の間なら、ガイドと同じ 2 配合の間の直線の値です（5:1 なら 18.7%）。直線は外へ延ばさず、範囲の外は、近い登録の配合と同じ値です。**直線がない骨材（黒曜石・ビーズ。登録の配合が 1 つずつ）で、登録の配合と比が違うときは、空気量を補わずに聞き返します**（`clarify`。比が違う配合の値で補うと、強度が大きくずれるため）。その比と水セメント比で学習した範囲に入る空気量と、登録の配合の値を示し、範囲の中で登録の配合にいちばん近い値のボタンを付けます。範囲に入る空気量がなければ、ボタンは付けません。
- 回答（`prediction`）は、予測値・95% の幅・モデルの誤差の表と、1 m³ の量と材料費です。量と材料費は、比率と空気量から、容積の合計が 1 m³ になるように Go が計算します。
- その配合を新しい配合として登録できるとき（学習した範囲の中の小数 1 桁の値で、同じ配合の登録がない）は、`reply.new_mix` に、[測定値の登録](#測定値の登録)に使う値と、1 m³ の量（`materials`。水は有効水量）が付きます。画面は、登録できる人にだけ、「この配合で測定値を登録」のリンクを出します。
- 学習した範囲の外なら、先頭の部品が `warning`（外れた項目と、学習した範囲）になり、結論の文も「範囲の外」に変わります。
- 予測できないときは、`prediction_unavailable` の案内と、同じ操作を送り直すボタンを返します（200）。ボタンの連打は 429 `too_fast` です。自由入力は、AI の回数を使ったあとなので、連打でも案内を返します。

### 配合の提案

操作は `suggest_mixes` です。目標（熱伝導率の上限・圧縮強度の下限）から、登録にない断熱コンクリートの配合を、学習した範囲の中から 3 つまで提案します。

```jsonc
{ "type": "suggest_mixes", "conductivity_max": 0.1, "strength_min": 1.5 }
// 目標は、どちらか 1 つは要る。省けるもの: material_ids（軽量骨材とセメントを 1 つずつまで）、curing_id（1 水中・2 気中）、age_days（7・28）、type_id
```

- 入口は 3 つです。どれも、数字は Go と `predictor` が作り、AI は作りません。
  - 「〜の配合を提案して」「新しい配合を考えて」のような発話（登録から探す「〜の配合はある？」は `search_mixes`）。作る相談とも読める文（「配合を提案して」など）は、画面が次のように分けます。
    - ガイドモードの案内を出さずに送る: 熱伝導率の数値の目標がある文。「断熱コンクリート」と数値の目標がある文。
    - 作る相談と読めれば、案内を出す: 「ガイドモード」「シミュレーション」の語がある文。作る量がある文。普通・高強度コンクリートの名前がある文。目標が強度だけで、種類を言わない文。
  - `search_mixes` が 0 件のときのボタン「この目標で、新しい配合を提案する」。熱伝導率の上限と強度の下限だけで絞り、種類が断熱コンクリートのとき（種類の指定がなければ、熱伝導率の上限があるとき）に付きます。
  - ガイドモードの緩和案の、同じ名前の選択肢。
- ボタンと選択肢は、予測が設定されているとき（`PREDICTOR_URL`）だけ付きます。`predictor` が止まっているだけなら付き、押すと `prediction_unavailable` の案内になります。
- **格子:** 軽量骨材ごとに、モデルが学習した範囲の中で、比 0.1・水セメント比 2%・空気量 1% 刻みの組を作ります（1 m³ のかさ容積も、範囲に入る物だけ）。水セメント比を 2% 刻みにしたのは、1% 刻みだと、`predictor` の応答が骨材 1 つで 1 MB の上限に届くためです。骨材の指定がなければ、3 種類で 11,902 通りです。セメント（指定がなければ）と混和剤の割合は、その骨材の登録の配合と同じで、`reply.premise` に出します。
- **予測:** `predictor` の `POST /predict-many` に、骨材ごとに 1 回で頼みます。値は `predict_mix` と同じです。結果は、モデル・骨材・セメント・養生・材齢の組ごとに 1 時間覚え、目標での絞り込みは Go がします。連打の制限は、予測と合わせて数えます（骨材がいくつでも 1 回。覚えている格子は数えません）。
- **選び方:** 95% の幅の悪い側（強度は下、熱伝導率は上）でも目標に届く配合が先、予測値だけが届く配合が後で、それぞれ 1 m³ の材料費が安い順です。同じ骨材で比の差が 0.5 未満の配合は、1 つだけにします。
- **回答（`mix_suggestions`）:** 表（`suggestions`）は、配合・圧縮強度・熱伝導率・材料費です。マスの `sub` に、水セメント比と空気量・95% の幅が入ります。幅の端では届かないことがある配合は、注記（`suggestions_edge`）で示します。配合ごとのボタンは、条件を全部入れた `predict_mix` で、開いた回答の値は表と同じです。
- **1 つも届かないとき:** もう片方の目標を守って届く値と、目標をその値に直すボタンを返します（表示の桁へ、ゆるい側に丸めるので、押せば必ず 1 つ以上出ます）。どちらの目標も、もう片方を守っては届かないときは、片方ずつの届く値と、その目標だけで提案するボタンです。
- 目標が 1 つもないときは聞き返し（`clarify`）、断熱でない種類と学習していない材料は、予測と同じ断りです。予測できないときは `prediction_unavailable` で、「もう一度提案する」のボタンが付きます。

## 応答の決まり

- 列の名前は DB と同じです。値のない列は `null` で返し、省略しません。0 件の一覧は `[]` です。
- 数値は JSON の数値、日付は `"YYYY-MM-DD"` の文字です。
- 一覧は id（または主キー）の順です。保温材の種類、種類ごとの試験項目、分野ごとに表示する物性は、`display_order` の順です。画面は、返った順を表示の順と色に使います。
- `unit_kg_per_m3` は、練り上がりの体積と吸水分がそろった、いちばん新しい練混ぜの記録から出した、練り上がり直後の 1 m³ の kg です（水は有効水量）。そういう記録のない配合は `null` です。
- 計量値は、はかった量と単位（`amount`・`unit`）と、kg に換算した値（`mass_kg`）の両方を返します。

## エラー

形は [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html)（誤りの応答の標準）で、`Content-Type` は `application/problem+json` です。画面のサーバー（`/api/*`）が自分で返す誤りも、同じ形です。

```json
{ "title": "Conflict", "status": 409, "detail": "いま学習しています", "code": "training" }
```

| 項目 | 内容 |
|---|---|
| `title`・`status` | 状態の名前と番号。`type` は省く（標準では `about:blank` の意味） |
| `detail` | 人が読む固定の文。例外の文や接続の情報は入れない。画面のサーバーの回数制限とログインの誤りには付かない |
| `code` | 画面が見分けるための語。チャット、測定値の登録と学習し直しの 409、画面のサーバーの誤り（番号の形が違う 404 を除く）に付く |
| `fields`・`mix_id` | [測定値の登録](#測定値の登録)だけ |

| 状態 | とき |
|---|---|
| 400 | 登録・予測の本文が JSON でない、項目の不足・知らない項目、値が決まりに合わない（測定値の登録は `fields` に項目ごとの文）、大きすぎる。予測で、材料が軽量骨材・セメントでない、学習していない |
| 401 | 登録・取り消し・学習し直し（版の一覧・切り替えを含む）・`GET /api/me` で、JWT がない・受け付けられない（期限切れ、署名・発行元・対象の違いなど）。`WWW-Authenticate: Bearer` が付く |
| 403 | 登録・取り消し・学習し直し（版の一覧・切り替えを含む）で、ログインはできているが、許可した人でない（一覧にない・メールが未確認） |
| 404 | 経路がない、id がない・整数でない。測定値の登録で、配合がない。版の切り替えで、版がない |
| 405 | その経路で使えない方法 |
| 409 | 同じ名前で、製造会社が空欄の材料がもうある。測定値の登録で、同じ `entry_id`・同じ配合がもうある（`code`）。サンプルデータの記録を取り消そうとした。予測の学習が動いている・登録が変わっていない（`code`） |
| 415 | 登録・予測の `Content-Type` が `application/json` でない |
| 429 | 予測の計算が続きすぎ（`Retry-After`） |
| 500 | 読み書きに失敗した（詳しい理由は出さない。ログはエラーの型だけ） |
| 503 | 登録・取り消し・学習し直し（版の一覧・切り替えを含む）・`GET /api/me` で、ログインが未設定・公開鍵を取れない。新しい配合の登録で、学習した範囲を読めない（予測が未設定・使えない）。予測と学習し直しで、予測のサービスが未設定・使えない、学習データがない |
