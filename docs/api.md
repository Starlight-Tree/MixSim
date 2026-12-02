# REST API

Go の API（`backend/`）。`POST /api/materials`（材料の登録。許可した人のログインが必要）と `POST /api/chat/turn`（チャット。使った回数の記録だけを書く）のほかは読み取りだけで、表にない方法は 405 です（`HEAD` は `GET` の経路で使えます）。画面は、Next.js のサーバーがこの API を呼びます（ブラウザーは直接呼びません）。

ローカルの URL は `http://localhost:8600` です。応答は JSON です。公開中の API（Cloud Run）も、`GET` はログインなしで呼べます（[公開中の構成](development.md#公開中の構成)）。

| 経路 | 返すもの |
|---|---|
| `GET /health` | `{"status":"ok"}`。API が応答できるかだけを返し、DB は読まない（DB への接続は起動のときに確かめる） |
| `GET /api/reference-data` | 会社（`companies`）、材料の項目（`spec_items`）、分野（`mix_domains`）、配合の種類（`mix_types`）、養生と段階（`curing_conditions[].steps`）、測定の項目（`properties`）、分野ごとに表示する物性（`domain_properties`）、測定方法（`test_methods`） |
| `GET /api/materials` | `{"materials":[…]}`。荷姿と kg 単価（`packages`）、項目の値（`specs`）、粒度（`gradings`・`grading_summary`）、画像（`images`）を含む |
| `GET /api/materials/{id}` | 材料 1 件（一覧の要素と同じ形） |
| `POST /api/materials` | 許可した人が材料を 1 件登録し、201 で `{"id":…}` と `Location` を返す（下の「材料の登録」） |
| `GET /api/mixes` | `{"mixes":[…]}`。材料の比率と 1 m³ の量（`materials`）、練混ぜの記録（`batches[]`。計量値・練った直後の測定・供試体）を含む |
| `GET /api/mixes/{id}` | 配合 1 件（一覧の要素と同じ形） |
| `GET /api/test-results` | `{"test_results":[…]}`。供試体の測定結果。供試体と配合は `/api/mixes` の `batches[].specimens[]` でつなぐ |
| `GET /api/insulation-products` | 保温材の種類と試験項目（`types`・`items`）、製品と値（`products[].values`） |
| `POST /api/chat/turn` | チャットの 1 回の発話（またはボタンの操作）に、1 つの回答を返す（下の「チャット」） |

## 読み取りのキャッシュ

DB への問い合わせを減らすため、`GET` の結果は API のプロセスが 1 時間覚えます。

- id を指定する経路は、覚えた一覧から返します。
- 同じ種類の読み直しは同時に 1 回で、待っていた要求は同じ結果を受け取ります。失敗は覚えません。
- `POST /api/materials` の後は、材料を読み直します。
- DB を直接変えた分（`api seed`・`psql`）と、ほかの API のプロセスでの登録は、最大 1 時間反映されません。すぐ反映するには、API を再起動します（`docker compose restart api`）。

## 材料の登録

登録できるのは、ログインした人（`Authorization: Bearer <JWT>`）のうち、`MATERIAL_REGISTER_EMAILS` にメールアドレスがある人だけです。ほかの経路は、ログインなしで使えます。更新と削除の経路はないので、登録した行は API からは消せません。

会員登録とログインは画面側（Better Auth）が受け持ちます（設定は [development.md](development.md#ログインgoogle)）。公開中の版はログインできますが、API に `MATERIAL_REGISTER_EMAILS` を設定していないので、だれも登録できません。手元で試すときの JWT は、次の順で取ります。

1. `http://localhost:3600/login` で、Google でログインします。
2. 同じブラウザーで `http://localhost:3600/api/auth/token` を開くと、`{"token":"…"}` が出ます。15 分で期限が切れます。期限内は誰でもこの JWT で登録できるので、人に見せません。

次の 1 行目を実行してから `token` の値を貼って Enter を押すと、画面にもコマンドの履歴にも残さずに渡せます。

```bash
read -rs TOKEN
curl -i http://localhost:8600/api/materials \
  -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"高炉セメントB種","category":"セメント","name_kana":"こうろせめんと"}'
```

- 本文は `name`（材料名）・`category`（分類）・`name_kana`（読み）の 3 項目で、どれも空でない 100 文字までの 1 行です。本文は 4 KB までです。
- ほかの項目（製造会社・比重など）は空欄になります。
- API は、画面の公開鍵（`/api/auth/jwks`）で JWT の署名（ES256 だけ）を確かめ、期限・発行元・対象も見ます。そのうえで、JWT のメールアドレスが Google で確認済み（`email_verified`）で、`MATERIAL_REGISTER_EMAILS`（カンマ区切り。英字の大小は区別しない）にある人だけを通します。一覧が空なら、だれも登録できません。ログイン（会員登録）は、だれでもできます。
- ログアウトしても、取ってある JWT は期限（最長 15 分）まで使えます。

## チャット

`POST /api/chat/turn`。発話（自由入力）を AI で操作に翻訳し、計算・結論・表は Go が作ります。AI は「発話 → 操作」の翻訳を 1 回するだけで、結論を書く欄がありません。ボタンの操作は、AI も回数も使いません。今は通常の会話の 3 操作（登録の配合を答える・比べる／熱伝導率・強度で絞る／材料を答える・比べる）だけです。ガイドの操作（`start_guide` など）は、ガイドの計算を Go に移すときに足します（今は 400）。

AI の提供元は、Gemini API（キー認証）だけ実装しています（`CHAT_PROVIDER=gemini_api`。Agent Platform は未実装）。`CHAT_PROVIDER` が空、または `GEMINI_API_KEY`・`GEMINI_MODEL` の形が正しくないと、自由入力は 503 `chat_disabled` で、ボタンの操作だけ使えます（起動は止まらず、理由がログに出ます。キーの値は出ません）。

```jsonc
// 要求（Content-Type: application/json。16 KB まで）
{ "v": 1,
  "input": { "type": "text", "text": "熱伝導率0.1以下で一番安いのは？" },   // 200 文字まで。ログインが要る（Authorization: Bearer <JWT>）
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
  "quota": { "used": 3, "limit": 20 } }                       // text のときだけ
```

- `reply.kind` は `mix_lookup`・`search_result`・`material_lookup`・`clarify`（条件を読み取れない）・`out_of_scope`（範囲外。固定の文）・`unreadable`（AI の応答が検証を通らない。回数は戻さない）。
- 表のマスは、数値のマスだけ `v`（数値）を持ち、`t` は表示の文字列です。書式は Go だけが持ちます（`toLocaleString` と同じ桁区切り・四捨五入。最短の 10 進表現を文字のまま四捨五入）。
- `understood` は、AI が読み取った内容を、検証済みの値から Go が書いたものです（AI の文字列は出しません）。以上と以下・否定・別の配合の取り違えは検査できないので、毎回出します。
- `state` は信用しません。モード・配合の id・配列の長さを毎回検査します（今は `mode` が `search` で、`design`・`last_result` が null のものだけ）。権限や回数は入れません。
- 操作（`op.type`）は `lookup_mixes`（`mix_ids`・`curing_id`・`age_days`・`asked`）、`search_mixes`（`conductivity_max`・`conductivity_min`・`strength_min`・`strength_max`・`type_id`・`sort_by`・`order`）、`lookup_materials`（`material_ids`・`asked`）。値は、W/(m·K)・N/mm²・日です。

処理の順は、認証 → 大きさと形の検査 → 頻度・同時数（メモリー）→ データ（読み取りのキャッシュ）→ 回数の予約（DB）→ AI → 出力の検証 → 実行です。

認証は、本文を読む前に行います。`Authorization` がある要求は、本文を読む前に JWT を検証し、無効なら（`text` でも `op` でも）本文を読まずに 401 にします。`Authorization` がない要求は、`text` か `op` かを本文で決めるので、本文を読みます（16 KB まで）。`text` なら、ここで 401 にして終わります。

### AI の出力の検証

AI の出力は schema を信用せず、Go が検証します（未知の項目・後ろの余り・全項目の有無・enum・件数・key の有無・今の状態で許す操作）。数値は、発話（NFKC で全角を半角にし、桁区切りを除く）の中の抜き出し（`quote`）と照合します。`quote` が発話の部分文字列で、数の途中で切れていないこと（「0.15」の「0.1」・「0.1」の「1」・「12」の「1」・「16:1」の「6:1」は通しません）、中の数字が `value` と一致すること（数字は 1 つ）、役割ごとの単位と範囲に入ること。単位（`none` 以外）は、発話の数の直後に書かれた単位の語（`日`・`週間`・`m3`・`立米`・`L`・`リットル`・`m2`・`平米`・`mm`・`cm`・`m`・`センチ`・`%` など。長い語を優先し、`mm` を `m` と読みません）と一致すること。「1 週」を `days` と読んだり、単位の語がない数に単位を付けたりしたものは通しません。換算（1 週 = 7 日など）は Go がします。漢数字は照合できないので、読み取れなかったことにします。その操作で使わない役割の数値があれば、黙って捨てずに `unreadable` にします。AI に渡すのは、固定の指示・配合と材料と種類の key・名前・分類・状態の要約・今の発話だけで、利用者の ID・メール・JWT・測定値・単価・過去の発話は渡しません。

### 回数と上限

AI を呼ぶ自由入力だけを数えます。値は仮で、環境変数で変えます（`CHAT_DAILY_LIMIT_USER`・`CHAT_DAILY_LIMIT_ALL`・`CHAT_MAX_OUTPUT_TOKENS`。下の「AI の提供元」の表）。

| 上限 | 値 | 数える場所 |
|---|---|---|
| 発話 / 要求の本文 | 200 文字 / 16 KB | Go |
| AI に送る全体（指示・カタログ・schema・状態・発話） | 12 KB（超えたら呼ばない。503 `chat_disabled`） | Go（バイト数） |
| 出力 `maxOutputTokens`（思考を含む） | 1024（`CHAT_MAX_OUTPUT_TOKENS` で変える） | 提供元の設定 |
| 同じ人の同時 / 1 分、全体の同時 | 1 / 6、4 | Go のメモリー（補助） |
| 1 人 / 全体の 1 日（日本時間） | 20 / 100 | DB（`chat_usage_daily`。マイグレーション 0003） |

予約は 1 文で、本人 → 全体の順に数え、どちらの上限も超えません（順を逆にすると、本人が断られた分まで全体を使います）。全体が尽きた後は、本人の数だけが増えます。上限に達した本人・全体は、その日の分をメモリーに覚え、DB を呼ばずに 429 にします。全体の行が新しくできた回（その日の最初）に、90 日より前の行を消します。本文は保存しません（DB にあるのは、利用者の ID・日付・回数だけです）。AI が失敗しても、回数は戻しません。

### 誤り

本文は `{"detail":"固定の文","code":"…"}` です（チャットだけ `code` が付きます）。

| 状況 | 状態 | code | 回数 |
|---|---|---|---|
| 形が違う・長すぎる・知らない操作・まだ使えない操作 / 本文が 16 KB 超 / Content-Type | 400 / 413 / 415 | `invalid_request` | 使わない |
| 未ログイン・期限切れ・無効な JWT（`Authorization` を付けた `op` も。本文を読む前に断る）/ 鍵が取れない・未設定 | 401（`WWW-Authenticate: Bearer`）/ 503 | `login_required` / `login_unavailable` | 使わない |
| 同じ人が処理中・短時間の連打 / 全体の同時 | 429（`Retry-After`） | `too_fast` | 使わない |
| 1 人・全体の 1 日の上限（`Retry-After` は日本時間の 0 時まで） | 429 | `quota_user` / `quota_all` | 使わない |
| チャット未設定 / 回数を数えられない（DB の失敗）/ AI に送る内容が大きすぎる | 503 | `chat_disabled`（AI は呼ばない） | 使わない |
| AI の提供元の 429・残高切れ・支出上限の停止 | 503 | `llm_limited` | 戻さない |
| AI の提供元の 5xx・時間切れ・遮断 | 502 | `llm_unavailable` | 戻さない |
| 応答は来たが検証を通らない | 200（`reply.kind` が `unreadable`） | — | 戻さない |
| 読み取りに失敗した | 500 | `internal_error` | 使わない |

ログに残すのは、種類・操作・モデル・ミリ秒・トークン数（入力・出力・思考）・落とした理由の固定語だけです（本文・キー・提供元のエラー本文は出しません）。時間は、AI の呼び出し 15 秒・Go 全体 22 秒で、画面の Route Handler（25 秒）と `WriteTimeout`（30 秒）より短くしています。

### AI の提供元（Gemini API）

公式の Go SDK（`google.golang.org/genai` v1.79.1。版は固定）の `generateContent` を、1 発話につき 1 回だけ呼びます。

- 構造化出力（`responseMimeType: application/json` と `responseJsonSchema`）で、操作の JSON を 1 回返させます。`temperature` は送らず、思考は最小（`thinkingLevel: MINIMAL`）です。出力の上限（`maxOutputTokens`）は `CHAT_MAX_OUTPUT_TOKENS`（既定 1024）です。
- 再試行はしません。SDK の「続きの自動の呼び出し」（`AutomaticContinuation`。SDK の既定は有効）も止めています。失敗しても、回数は予約済みで戻しません。
- キーは `x-goog-api-key` のヘッダーだけで送ります（URL・本文に出ません）。接続先（`https://generativelanguage.googleapis.com/`）・版（`v1`）・背景（Gemini API）は、SDK が読む環境変数（`GOOGLE_GEMINI_BASE_URL`・`GOOGLE_GENAI_API_VERSION`・`GOOGLE_GENAI_USE_VERTEXAI` など）に左右されないよう、コードで固定しています。
- HTTP クライアントは、リダイレクトを追わず、応答の大きさを 256 KB に制限し、1 回 15 秒で切ります。
- 失敗は 4 つに分けます。HTTP 429・`RESOURCE_EXHAUSTED` は `ErrLimited`（503 `llm_limited`）、それ以外の HTTP の誤り（400・401・403・404・5xx・3xx）・時間切れ・接続の失敗は `ErrUnavailable`（502 `llm_unavailable`）、安全のための遮断（`SAFETY` など・プロンプトの遮断）は `ErrBlocked`（502 `llm_unavailable`）、`MAX_TOKENS`・候補なし・本文が空・JSON が壊れている・応答が大きすぎるは `ErrBadOutput`（200 `unreadable`）です。終了理由が `STOP` 以外は、本文があっても使いません。思考の部分は読みません。
- ログに出るのは、種類・操作・モデル・ミリ秒・トークン数に加えて、失敗の理由の固定語（`reason=http_429`・`timeout`・`max_tokens`・`safety` など）です。本文・キー・提供元のエラー本文は出しません。
- モデルは `GEMINI_MODEL`（既定 `gemini-3.5-flash-lite`）。形は英小文字・数字・`.`・`_`・`-` だけで、`-latest` の別名は使えません（版が黙って変わるため）。

環境変数:

| 名前 | 既定 | 意味 |
|---|---|---|
| `CHAT_PROVIDER` | 空 | `gemini_api` だけ。空は、自由入力だけ 503（起動は止めない） |
| `GEMINI_API_KEY` | 空 | Gemini API のキー。空・空白・改行・全角を含むときは、理由をログに出して自由入力だけ 503 |
| `GEMINI_MODEL` | `gemini-3.5-flash-lite` | モデル |
| `CHAT_DAILY_LIMIT_USER` | 20 | 1 人の 1 日（日本時間）の上限。0 は全員が断られる |
| `CHAT_DAILY_LIMIT_ALL` | 100 | 全体の 1 日の上限 |
| `CHAT_MAX_OUTPUT_TOKENS` | 1024 | 1 回の出力の上限（思考を含む。64〜8192） |

回数・出力の上限の値が正しくないときは、API は起動しません。キー・モデル・提供元の名前が正しくないときは、起動したままチャットの自由入力だけを使えなくします。

## 応答の決まり

- 列の名前は DB と同じです。値のない列は `null` で返し、省略しません。0 件の一覧は `[]` です。
- 数値は JSON の数値、日付は `"YYYY-MM-DD"` の文字です。
- 一覧は id（または主キー）の順です。保温材の種類、種類ごとの試験項目、分野ごとに表示する物性は、`display_order` の順です。画面は、返った順を表示の順と色に使います。
- `unit_kg_per_m3` は、練り上がりの体積と吸水分がそろった、いちばん新しい練混ぜの記録から出した、練り上がり直後の 1 m³ の kg です（水は有効水量）。そういう記録のない配合は `null` です。
- 計量値は、はかった量と単位（`amount`・`unit`）と、kg に換算した値（`mass_kg`）の両方を返します。

## エラー

本文は `{"detail":"固定の文"}` で、例外の文や接続の情報は入れません。

| 状態 | とき |
|---|---|
| 400 | 登録の本文が JSON でない、項目の不足・知らない項目、値が決まりに合わない、大きすぎる |
| 401 | 登録で、JWT がない・受け付けられない（期限切れ、署名・発行元・対象の違いなど）。`WWW-Authenticate: Bearer` が付く |
| 403 | 登録で、ログインはできているが、許可した人でない（一覧にない・メールが未確認） |
| 404 | 経路がない、id がない・整数でない |
| 405 | その経路で使えない方法 |
| 409 | 同じ名前で、製造会社が空欄の材料がもうある |
| 415 | 登録の `Content-Type` が `application/json` でない |
| 500 | 読み書きに失敗した（詳しい理由は出さない。ログはエラーの型だけ） |
| 503 | 登録で、ログインが未設定・公開鍵を取れない |
