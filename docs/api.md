# REST API

Go の API（`backend/`）。`POST /api/materials`（材料の登録。許可した人のログインが必要）のほかは読み取りだけで、表にない方法は 405 です（`HEAD` は `GET` の経路で使えます）。画面は、Next.js のサーバーがこの API を呼びます（ブラウザーは直接呼びません）。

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
