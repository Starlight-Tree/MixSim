# 開発

## 構成

| 場所 | 中身 |
|---|---|
| `backend/` | Go の REST API。`api migrate`（番号付きのマイグレーション）・`api seed`（架空のサンプルデータ）・`api bootstrap`（本番の DB とロールの初期設定）も同じバイナリ |
| `predictor/` | 物性の予測の Python（学習と予測の計算だけの HTTP サービス。[README](../predictor/README.md)） |
| `frontend/` | Next.js。`app/page.tsx` が API から読み、`src/lib/legacy-db.ts` で画面の形にまとめて渡す |
| `frontend/src/legacy/` | 画面の TypeScript（ES modules） |
| `frontend/public/legacy/` | 画面の CSS |
| `scripts/dev.sh` | 開発の起動。開発コンテナの中で、API と画面を動かす |
| `docker-compose.yml` | `db`・`predictor`（開発コンテナと共用）と、コンテナだけで動かすときの `api`・`frontend`・道具の `migrate`・`seed`（profile `tools`） |
| `scripts/with-test-services.sh` | テスト用の DB を、開発コンテナの中で、コマンドの間だけ動かす |
| `.devcontainer/` | 開発コンテナ（`dev`） |

動かし方は 2 つあります。DB と予測のサービスは、どちらでも同じコンテナを使います。

| 動かし方 | 起動 | 画面 | API |
|---|---|---|---|
| 開発（ふだん） | 開発コンテナの中で `scripts/dev.sh` | 3600 | 8600 |
| コンテナだけ（[README のクイックスタート](../README.ja.md#クイックスタート)） | ホストで `docker compose up -d --build` | 3610 | 8610 |

ポートは、どれも `127.0.0.1` だけに公開します。DB は公開しません。DB を見るときは、開発コンテナの中で `psql "$DATABASE_URL"`、ホストで `docker compose exec db psql -U mixsim mixsim` を使います。

API が同時に張る DB の接続は、既定で 5 本までです。API のプロセスの環境変数 `DB_MAX_CONNS` で変えられます（手元では、この値を API に渡さないので、5 本のままです）。読み取りの結果は、API が 1 時間覚えます（[api.md](api.md#読み取りのキャッシュ)）。 API の環境変数の一覧と、起動のときの DB 待ち（最長 60 秒の再試行）は、[api.md](api.md#環境変数と起動) にあります。

## 開発コンテナ

VS Code の「Reopen in Container」で開きます。道具と資格情報の置き方は [.devcontainer/README.md](../.devcontainer/README.md) にあります。

- **一緒に起動するもの:** DB（`db`）と予測のサービス（`predictor`）。
- **入る道具:** Node と Go。Docker は操作できません（`docker compose` はホストで流します）。
- **届くもの:** 開発用の DB と `.env` の値。テストは、開発用の DB ではなく、テストの間だけ動く使い捨ての DB を使います（[検査](#検査)）。
- **読み取り専用:** `docker-compose.yml`、`.devcontainer/`、`.claude/`（`.claude/handoff/` を除く）、`.git/hooks`、`.git/config`（変えるときはホストで）。そのため、コンテナの中では、上流ブランチの設定など git の設定を書く操作と、Claude Code の「常に許可」のプロジェクトへの保存はできません。コミットはできます。

### 起動（`scripts/dev.sh`）

```bash
scripts/dev.sh watch    # http://localhost:3600（API は http://localhost:8600/health）。止めるときは Ctrl+C
```

起動のたびに、画面の依存の導入（`package.json` かロックが変わったときだけ `npm ci`）・API のビルド・`migrate`・`seed`（表が空のときだけ入る）を流してから、API と画面（`next dev`）を起動します。どちらかが終わると、残りも止まります。最初の 1 回は、依存の取得で数分かかります。

| 変えたもの | 反映 |
|---|---|
| `frontend/` のコード | 保存すると反映する |
| `frontend/app/` に新しいページを足した | `scripts/dev.sh` を起動し直す（起動し直すまで 404 になる） |
| `backend/` のコード | `watch` を付けて起動していれば、保存すると API が入れ替わる（Air。設定は `scripts/air.toml`）。ビルドに失敗したら、前の版で動く。付けていなければ、起動し直す |
| マイグレーション・画面の依存 | `scripts/dev.sh` を起動し直す |
| サンプルデータ・学習データ（`backend/seed/`） | 表が空のときだけ入る。入れ直すときは、DB を空にしてから起動し直す（[データを変える](#データを変える)） |
| `predictor/` のコード | ホストで `docker compose up -d --build predictor`（開発コンテナから Docker は操作できない） |
| `.env` の値 | ホストで開発コンテナを作り直し（VS Code の「Rebuild Container」）、`scripts/dev.sh` を起動する |

画面の依存を足すときは、`package.json` とロックを変えて `scripts/dev.sh` を起動し直してから、読み込むコードを書きます（先に書くと、起動中の画面が「Module not found」になります）。

## ログイン（Google）

会員登録とログインは、Identity Platform（Google の認証サービス）と画面（Next.js）が受け持ちます。ログインの画面は `/login` で、左下の「ログイン」から開きます（「Google でログイン」のボタンは、この画面にあります）。流れは次のとおりです（理由は [adr-0002](adr-0002-identity-platform.md)）。

1. ブラウザーの Firebase SDK が、Google のログインの小窓を開きます。ログインすると、Google が発行した ID トークン（1 時間）が届きます。
2. ブラウザーは、その ID トークンを `POST /api/auth/session` で画面のサーバーへ送ります。サーバーは、ID トークンを確かめ（Google の署名・Google でのログイン・メールがあること・つい先ほどのログイン）、セッション Cookie（14 日・HttpOnly）に替えます。
3. 画面の描画は、その Cookie を確かめます。画面を開いたとき（登録できる人かの確認。`GET /api/me`）・測定値の登録と取り消し・チャットの自由入力は、同じ Cookie の値（Google が署名した JWT）を API へ渡し、API が Google の公開鍵で検証します（[api.md](api.md#材料の登録)）。

利用者の表・署名の鍵・Secret は、このアプリでは持ちません（利用者は Identity Platform にいます）。パスワードは預かりません。会員登録は誰でもできますが、API で材料と測定値を登録できるのは `MATERIAL_REGISTER_EMAILS` の人だけです。ログインは 14 日で切れます。値が足りない間は、ログインだけが使えません。

Google に求めるのは、本人の確認（`openid`）とメールアドレス（`email`）だけです。名前と写真は求めません。

### 公開中の版の設定

Google Cloud のプロジェクトを `ops/terraform/` で作ります（`identity_platform.tf`）。Identity Platform の設定・Web 用の API キー・セッション Cookie を作る権限（画面のサービスアカウントだけ）・画面と API の環境変数が入ります。Google のログインの設定（OAuth クライアントの ID とシークレット）だけは、シークレットを Terraform の状態に入れないため、別の手順です（[ops/identity-platform/README.md](../ops/identity-platform/README.md)）。

### 手元の開発

手元で `/login` からログインまで確かめるには、Google Cloud のプロジェクト（Identity Platform を設定したもの）と、そのプロジェクトでセッション Cookie を作れる資格情報（`GOOGLE_APPLICATION_CREDENTIALS`）が要ります。`.env.example` を `.env` にコピーして、`IDENTITY_PLATFORM_PROJECT_ID`・`IDENTITY_PLATFORM_API_KEY` と、材料と測定値を登録できる人の `MATERIAL_REGISTER_EMAILS` を入れます。資格情報は、コンテナに渡していません（渡すなら、自分で `.devcontainer/docker-compose.yml` の `dev` に足します）。ログインしなくても、画面と読み取りの API は動きます。ログインは、公開中の画面で確かめます。

`.env` の値を変えたときの反映は、[起動](#起動scriptsdevsh) の表にあります。

注意:

- **デモ用の共有アカウント:** `DEMO_LOGIN_EMAIL` があると、`/login` にメールとパスワードの入力欄が出ます。入れた値で Identity Platform にログインし、ID トークンを Google と同じ道でセッション Cookie に替えます。サーバーが通すメール・パスワードのログインは、このメール 1 つだけです（それ以外のメールは断ります）。パスワードは画面のサーバーに持たせません（README の値を入れます）。値は公開してよい前提で、登録は許可しません（`MATERIAL_REGISTER_EMAILS` に入れない）。
- セッション Cookie は、サーバーに状態を持たず、ログアウトで Google 側の記録を消しません。Cookie を消すだけです。漏れたときの対処は [adr-0002](adr-0002-identity-platform.md#結果) にあります。
- `/api/auth/` にあるのは、`session`（ログイン）と `sign-out`（ログアウト）の 2 つの経路だけです（`frontend/app/api/auth/`）。どちらも、この画面からの呼び出し（`Sec-Fetch-Site: same-origin`）だけを受けます。
- ログインの小窓は、Google が `<プロジェクト ID>.firebaseapp.com` に置く画面を開きます。公開の画面の URL は、Identity Platform の「承認済みドメイン」に入れてあります（`identity_platform.tf`）。
- 開発コンテナからはリポジトリがそのまま見えるので、`.env` の値も読めます。

## チャットの AI（Claude API・Gemini API）

チャットの自由入力は、API（Go）が Claude API（本番）か Gemini API を呼んで、発話を操作に翻訳します（経路と誤りは [api.md](api.md#チャット)）。ボタンの操作は AI を使わないので、設定がなくても動きます。設定が足りない間は、自由入力だけが使えません（[api.md](api.md#環境変数)）。

値は `.env` か、シェルの環境変数に書きます（見本は `.env.example`。**値をリポジトリ・チャット・Issue に書かない**）。Compose の定義は名前だけを書き、値は持ちません。`.env` には、見本と同じ元の名前（`ANTHROPIC_API_KEY` など）で書きます。開発コンテナの定義（`.devcontainer/docker-compose.yml`）が、AI のキーとモデルを別の名前（`MIXSIM_ANTHROPIC_API_KEY`・`MIXSIM_GEMINI_API_KEY`・`MIXSIM_ANTHROPIC_MODEL`）に付け替えて入れ、`scripts/dev.sh` が API のプロセスにだけ、元の名前で渡します（元の名前のまま置くと、Claude Code など、開発コンテナの中のほかの道具がキーとモデルを使うため）。

変数の一覧と既定は [api.md](api.md#環境変数) にあります。

Claude API は有料です（使ったトークンの分だけ。無料枠はありません）。Anthropic の Console で、このアプリ専用のワークスペースを作ってキーを作り、組織の月間支出上限（Spend limits）を小さい額に決めてから使います。Claude の Max プランには、毎月の API クレジットが付きます（Console の組織を紐づけて使う。Claude Code には使えない）。

Gemini のキーは、請求を付けていない、このアプリ専用の Google のプロジェクトで作ります（請求を付けると有料の扱いになり、無料の枠の保証がなくなります）。無料のキーに送った入力は、製品の改善に使われ、人が読むことがあります。どちらの提供元でも、送るのは架空のデータと試しの発話だけにします。

`CHAT_PROVIDER` などを変えたときの反映は、[起動](#起動scriptsdevsh) の表の「`.env` の値」です。テストは偽の HTTP サーバーだけを使い、実際の Claude・Gemini は呼びません。評価の流し方は [evals/README.md](../evals/README.md)、測り方の理由は [chat-eval.md](chat-eval.md) にあります。

## ガイドモードの画面

ガイドモードと、完了後の会話は、API（`POST /api/chat/turn`。[api.md](api.md#ガイドモード)）で動きます。

- **描くファイル:** `frontend/src/legacy/guide-view.ts`・`chat-api.ts`。返事の数値（`v`）と表示の文字（`t`）をそのまま描き、計算しません。通常の会話の入口は `search-chat.ts`、発話から作る相談を読み取るのは `request-parser.ts` です。
- **操作:** 画面が送る操作の決まりは [api.md](api.md#操作) にあります。数値だけの入力は `guide-input.ts` が `guide_apply` にし、それ以外の自由入力は AI（`type:"text"`）に送ります。
- **会話の履歴:** API の回答をブラウザーの `localStorage` に保存し、開き直すときは API を呼ばずに、保存した回答を出します（古い形の履歴は、作り直せるところまで）。
- **テスト:** 使い捨ての DB と API から録った実際の回答（`frontend/src/legacy/fixtures/`。録り直す手順は「検査」の「ガイドモードの回答の録り直し」）を、jsdom の画面に流します（`cd frontend && npm test`）。

## 測定値の登録の画面

配合マスタの詳細の小窓から、測定値を登録・取り消しします（経路と範囲は [api.md](api.md#測定値の登録)）。

- **ファイル:** 画面は `frontend/src/legacy/measure.ts`、計算と送る前の検査は `measure-input.ts`、予測モデルの小窓と共用する部品（下の帯・API の呼び出し・失敗の文）は `form-parts.ts`、小窓の開閉は `detail.ts` です。検査の範囲と文は、API の `backend/measurements.go` と同じにします。変えたら両方を直します。
- **ボタンを出す人:** ログイン中の人だけ、画面のサーバーが `GET /api/me` に聞きます（`frontend/app/page.tsx`）。聞けないとき・許可のない人には、ボタンを出しません。これは見た目だけで、許すかどうかは API が毎回確かめます。
- **登録のあと:** 画面のデータはページに埋め込みなので、ページを読み直して、同じ配合の詳細を開きます。平均の前と後の知らせは `sessionStorage` で渡し、1 回だけ出します。
- **配備の順:** `0006_measurements.sql` の `migrate` → API → 画面。API は `entry_id` の列を読むので、`migrate` の前に API を替えると、配合の一覧が 500 になります。

## 予測モデルの学習し直しの画面

断熱コンクリートの配合の詳細から、小窓「予測モデル」を開き、登録した測定値で学習し直したり、使う版を切り替えたりします（決まりと経路は [api.md](api.md#学習し直し)）。

- **ファイル:** 画面は `frontend/src/legacy/model.ts`、中継は `frontend/app/api/prediction-models/` です。入口は `measure.ts` が置きます（配合の詳細の「測定値を登録」の右と、登録・取り消しの知らせ）。ボタンを出す人と確かめ方は、測定値の登録と同じです。
- **読み込み:** 版の一覧はページに埋め込まず、小窓を開くたびに API から読みます。登録や学習し直しのあとに、ページを読み直さなくても、いまの版が出ます。
- **応答が届かないとき:** API は、画面が待つのをやめても、学習を最後まで続けて保存します。画面は、開き直して使っている版を確かめるように案内します。
- **配備の順:** `0007_prediction_versions.sql` の `migrate` → 予測のサービス → API → 画面。API は `activated_at` の列を読むので、`migrate` の前に API を替えると、予測が使えません。

## 検査

```bash
scripts/verify.sh            # backend・predictor・frontend・lint（流せない段は「未実行」）
scripts/verify.sh backend    # gofmt・go vet・go test（開発コンテナで流す）
scripts/verify.sh predictor  # pytest（Docker が必要。ホストで流す）
scripts/check-versions.sh    # Go・Node・Python の版の整合
```

テスト用の DB（PostgreSQL 17）は、常には動かしません。`scripts/verify.sh backend` が `scripts/with-test-services.sh` を通して、検査の間だけ開発コンテナの中で動かします。Go のテストを直接流すときも、これを通します（通さないと、DB のテストは飛ばされます）。

```bash
cd backend && ../scripts/with-test-services.sh go test -run <名前> .
```

DB のテストは、`mixsim_test_*` のデータベースを作っては消します。接続先のホストが `localhost`・`127.0.0.1`・`::1` のどれでもなければ、テストは止まります（`backend/guards_test.go`）。開発コンテナからは開発用の DB（ホスト名 `db`）にも届くので、この検査が、開発用の DB を消さない守りです。

### ガイドモードの回答の録り直し

画面のテスト（`cd frontend && npm test`）は、API の実際の回答（`frontend/src/legacy/fixtures/guide-*.json`）を使います。API の回答の形や文を変えたら、録り直します。実際の AI（Claude・Gemini）は呼びません。ホストで、使い捨ての DB と API を別のポート（18600）に起動して流します（開発用の DB と API は使いません。Go は、イメージの中で動くので、ホストに要りません）。リポジトリの直下で:

```bash
docker network create mixsim-rec
docker run -d --rm --name mixsim-rec-db --network mixsim-rec -e POSTGRES_USER=mixsim -e POSTGRES_PASSWORD=rec -e POSTGRES_DB=mixsim postgres:17
docker build -t mixsim-rec-api backend
until docker exec mixsim-rec-db pg_isready -h 127.0.0.1 -U mixsim -d mixsim; do sleep 1; done
DB=postgresql://mixsim:rec@mixsim-rec-db:5432/mixsim
docker run --rm --network mixsim-rec -e DATABASE_URL=$DB mixsim-rec-api migrate
docker run --rm --network mixsim-rec -e DATABASE_URL=$DB -e DEMO_DATA=allow mixsim-rec-api seed
docker run -d --rm --name mixsim-rec-api --network mixsim-rec -e DATABASE_URL=$DB -e PREDICTOR_URL=http://127.0.0.1:1 -p 127.0.0.1:18600:8000 mixsim-rec-api   # 予測は呼ばない。URL があると、提案の選択肢が付く
curl -fsS http://127.0.0.1:18600/health        # {"status":"ok"} になるまで、数秒待つ
API=http://127.0.0.1:18600 node frontend/src/legacy/fixtures/record-guide.mjs     # Node 24 以上
docker stop mixsim-rec-api mixsim-rec-db && docker network rm mixsim-rec && docker rmi mixsim-rec-api
```

API を変えていなければ、`git status frontend/src/legacy/fixtures` に差分は出ません（そのまま同じ内容が録れます）。差分が出たら、回答の変更が意図どおりかを確かめてから、`cd frontend && npm test` を流します。

## 公開中の構成

画面はログインなしで使えます。配備はどれも手動で、CI（`ci.yml`）は配備しません。この構成にした理由は [adr-0001](adr-0001-gcp-alloydb-express.md)・[adr-0003](adr-0003-terraform.md)・[adr-0004](adr-0004-prediction-service.md) にあります。

| 部分 | 動かす場所 | 配備と操作 |
|---|---|---|
| 画面（Next.js） | Cloud Run の `mixsim`（`asia-northeast1`） | 手元で `frontend/` の Docker イメージ（linux/amd64）を作り、Artifact Registry に送って、`gcloud run deploy` でイメージだけを替える（コマンドは [ops/alloydb/](../ops/alloydb/README.md#7-確かめる)） |
| API（Go） | Cloud Run の `mixsim-api-v2`（`asia-northeast1`。AlloyDB Auth Proxy のサイドカーつき） | `backend/` のイメージで、画面と同じ |
| 予測のサービス（Python） | Cloud Run の `mixsim-predictor`（`asia-northeast1`。呼べるのは API だけ） | `predictor/` のイメージで、画面と同じ |
| DB | AlloyDB Express | 表の作成とサンプルデータは、GitHub Actions で流す（[本番の DB](#本番の-db)） |

- Cloud Run の設定（環境変数・台数・メモリーなど）は、Terraform で変えます（[ops/terraform/](../ops/terraform/README.md)）。
- 表の変更を含む版は、`migrate` を先に流します。順は、[測定値の登録の画面](#測定値の登録の画面)と[予測モデルの学習し直しの画面](#予測モデルの学習し直しの画面)の「配備の順」にあります。
- API の接続文字列は Git に入れず、Secret Manager から Cloud Run に渡します。
- 材料と測定値の登録・予測モデルの学習し直しは、だれも使えません（API に `MATERIAL_REGISTER_EMAILS` を渡しません）。登録した文字と値は見に来た人全員の画面に出て、登録の件数に上限がなく、材料は API から消せないためです。試すときは、手元で動かします（[ログイン](#ログインgoogle)）。
- 回数の制限は、画面のサーバーの入口（`frontend/proxy.ts`）で、同じ接続元から 60 秒に 60 回までにしています（数は Cloud Run の 1 台ごとの、おおよその値）。API（Cloud Run）を直接呼ぶ分の制限と、DB の定期バックアップは、まだ入れていません。
- プライバシーポリシー（`/privacy`）は、受け取る情報・ブラウザーに保存するもの・使うサービスを変えたら直します。
- 旧構成（Cloudflare Workers）のコードは、切り替えの前のコミット `6561d3d` にあります。

## データを変える

- **表の変更:** `backend/migrations/` に次の番号の SQL を足します。適用済みのファイルは書き換えません（チェックサムが変わると止まります）。`DROP` と `TRUNCATE` は使えません。
- **サンプルデータ:** `backend/seed/seed.sql`。`api seed` は、サンプルデータの表が空のときだけ入れます（`DEMO_DATA=allow` が必要で、`APP_ENV=production` では入れません）。行どうしは 1 からの連番の id で指し合うので、行を足すときは末尾に足します。
- **予測の学習データ:** `backend/seed/training.sql`。`predictor/` の `python -m mixsim_predictor generate` が書き出すので、手で直しません。`api seed` は、学習データの表が空なら、サンプルデータがもう入っている DB にも入れます。
- 入れ直すには、DB を空にしてから `migrate` と `seed` を流します。DB のボリュームを消すと、中のデータは戻りません。
- DB を直接変えた後（`psql` など）は、`scripts/dev.sh` を起動し直して、API が覚えている内容を捨てます。
- 熱伝導率の結果には、平均温度（`test_temperature_c`）を入れます。ない結果は画面に出ず、違う温度が混ざると画面は読み込みエラーになります。
- `seed.sql` を変えたら、チャットの計算の照合に使うデータも作り直します（`backend/testdata/chat/`。API の応答の固定と、画面の JS の出力の正解データ。手順は `backend/testdata/chat/gen/gen-golden.mjs` の先頭）。直さないと `TestChatFixtures` が失敗します。

## 本番の DB

本番の DB は AlloyDB Express です。手元からは流さず、GitHub Actions（`db.yml`）を手動で実行します。流れるのは `main` にコミット済みのコードです。旧構成（Prisma Postgres）と、その workflow（`db-prisma.yml`）・道具（`scripts/db-production.sh`）は、切り替えのあとの 2026-12-06 に削除しました。

### AlloyDB Express

DB は `mixsim`、ユーザーは 3 つです。DB に繋ぐのは API v2 だけです（web〔Next.js〕は DB を使いません）。API v2 の Cloud Run は、AlloyDB Auth Proxy をサイドカー（同じサービスの 2 つ目のコンテナ）にして、`127.0.0.1:5432` に普通の Postgres として繋ぎます（`sslmode=disable`。127.0.0.1 の中だけ）。

| ユーザー | 使うもの | 権限 |
|---|---|---|
| `postgres` | `bootstrap` だけ。初期パスワードは Secret `alloydb-postgres-password` | 管理者（superuser ではない） |
| `mixsim_migrator` | `migrate`・`seed`。パスワードは Secret `alloydb-migrator-password` | DB と表の持ち主 |
| `mixsim_app` | API v2 の実行（Secret `database-url-alloydb`）。パスワードは Secret `alloydb-app-password` | `SELECT`・`INSERT`・`UPDATE`・`DELETE` だけ（表の作成・削除はできない） |

**順番（最初の 1 回）:** ① Express の作成と Secret の用意（手元で、`ops/alloydb/` の手順）→ ② `bootstrap` → ③ `migrate` →（④ `seed`。架空のサンプルデータを入れるとき）。② と ③ は、どちらも何度流しても同じ結果になります。

| action | すること | DB の書き換え | 読む Secret |
|---|---|---|---|
| `status` | 適用済みと未適用のマイグレーションの一覧 | しない | `alloydb-migrator-password` |
| `migrate` | 未適用のマイグレーションを順に適用し、`mixsim_app` に権限を付ける | する | `alloydb-migrator-password` |
| `seed` | 架空のサンプルデータと予測の学習データのうち、表が空のほうを入れる | する | `alloydb-migrator-password` |
| `bootstrap` | DB とロールの初期設定（下の `api bootstrap`） | する | `alloydb-postgres-password`・`alloydb-migrator-password`・`alloydb-app-password` |

```bash
gh workflow run db.yml --ref main -f action=status
```

- 止まっていた DB の再開には 20 秒ほどかかります。最初の実行が接続のエラーで失敗したときは、もう 1 度流します（API の起動は、自分で最長 60 秒まで待ちます）。
- GitHub の environment `production-db`（`main` だけ・承認者あり）と、リポジトリの変数 `GCP_WIF_PROVIDER`（`projects/475891118498/locations/global/workloadIdentityPools/github/providers/mixsim-github`）・`GCP_SERVICE_ACCOUNT`（`mixsim-db-actions@portfolio-apps-2026.iam.gserviceaccount.com`）が要ります。WIF の条件（リポジトリと environment）と、プールとプロバイダーの名前は、Terraform（`ops/terraform/workload_identity.tf`）にあります（変数の値は、Terraform の出力で確かめます）。
- アクションは、コミット SHA で固定しています（`db.yml` のコメントが、対応するタグ）。
- プロキシ（AlloyDB Auth Proxy v1.18.0。Linux の amd64）は、`scripts/db-alloydb.sh` が実行のたびに取得し、スクリプトに固定した SHA-256 と合わなければ、実行せずに止まります。SHA-256 は、リリースノートの表（`gh api repos/GoogleCloudPlatform/alloydb-auth-proxy/releases/tags/<版> --jq .body` の `alloydb-auth-proxy.linux.amd64` の行）で確かめます。版を上げるときは、スクリプトの版と SHA-256 を一緒に直します。
- プロキシは `127.0.0.1:15432` で受け、接続先の形は `?sslmode=disable` の 127.0.0.1 だけを受け付けます。接続文字列・パスワードは表示せず、ログの伏せ字にも登録します（公開リポジトリなので、実行のログはだれでも読めます）。
- 表の変更は、手元の開発用の DB とテストで確かめてから `main` に入れます。

#### `api bootstrap`（DB とロールの初期設定）

管理者（`postgres`）の接続で、次を冪等に行います。出力に、パスワード・接続文字列・サーバーのエラーの本文は出しません（手順の名前・エラーの型・SQLSTATE だけ）。

- ロール `mixsim_migrator`・`mixsim_app`: なければ `LOGIN` で作り、あればパスワードだけ更新します（流すたびに、環境変数のパスワードに揃います）。
- DB `mixsim`: なければ、持ち主を `mixsim_migrator` にして作ります。あって持ち主が違えば、移します。
- `mixsim_app` に、DB への `CONNECT` と、スキーマ `public` の `USAGE` だけを付けます。`PUBLIC` の `CONNECT` は外します（ほかのロールは、この DB につなげません）。`mixsim_migrator` は、スキーマ `public` の持ち主の権限を持ちます。表の権限は、`api migrate` が付けます。
- 最後に、ロールの属性（余計な `SUPERUSER`・`CREATEROLE` などがない）・持ち主・権限が期待どおりかを確かめ、違えば失敗にします。

| 環境変数 | 意味 |
|---|---|
| `ADMIN_DATABASE_URL` | 管理者の接続（必須。DB は `postgres` など、どれでもよい） |
| `MIGRATOR_PASSWORD`・`APP_PASSWORD` | `mixsim_migrator`・`mixsim_app` のパスワード（必須） |
| `BOOTSTRAP_DB_NAME`・`BOOTSTRAP_MIGRATOR_ROLE`・`BOOTSTRAP_APP_ROLE` | 名前を変えるとき（既定は `mixsim`・`mixsim_migrator`・`mixsim_app`） |

#### `api migrate` の権限付与（`MIGRATE_APP_ROLE`）

環境変数 `MIGRATE_APP_ROLE`（任意。`db.yml` の `migrate` は `mixsim_app` を渡します）があるとき、`api migrate` は、マイグレーションのあとに、**流したユーザーが持ち主の** `public` の表・ビュー・連番だけを 1 つずつ名指しして、そのロールに権限を付けます（表は `SELECT`・`INSERT`・`UPDATE`・`DELETE`、ビューは `SELECT`、連番は `USAGE`・`SELECT`）。履歴の表 `schema_migrations` は渡しません。以後に作る表にも同じ権限が付くよう、`ALTER DEFAULT PRIVILEGES` も設定します。`--status`・`--dry-run` では付けません。

`GRANT … ON ALL TABLES IN SCHEMA public` は使いません。AlloyDB の `public` には、プラットフォームが持ち主の内部の表があり、持ち主でない表への `GRANT` は permission denied になるためです。

## 画面の JS

- `src/legacy/` の TypeScript は ES modules で、Next が 1 つのまとまりに束ねます。ページの描画の後に、`src/components/LegacyScripts.tsx` が入口の `main.ts` を `import()` で読み込みます（取れなかったとき、実行の途中で例外が出たときは、「画面の読み込みに失敗しました」を出します）。`import()` は `typeof window` の分岐の中に置いています。外すと、画面の JS がサーバー側の束ねにも入ります。ファイルは互いに import していて、実行順は各ファイルの最初の import（1 つ前のファイル）で決まります。この行は、並べ替えたり消したりしないでください。最後まで読めたら `window.mixsimStart()` で最初の画面を出します。
- 全部のファイルを TypeScript にしてあり、`npm run typecheck` が strict で見ます。`.ts` を import するときは、拡張子まで書きます（`./data.ts`）。`types.ts` は共通の型、`dom.ts` は型つきの小さな部品（`find`・`required`、SVG の `createSvg` など。あるはずの要素や値がなければ、原因が分かる文で止めます）です。
- ほかのファイルの名前は、`export` と `import` で使います。`import` した名前には代入できないので、ほかのファイルの変数は `setChatPending()` などの関数で書き換えます。
- `src/components/Markup.tsx` は画面の骨組みです。JS が中身を書き換えるので、状態を持たせず、再描画しないようにします。
- チャットの計算の前提と質問の選択肢（目標、割増など）は、API の `backend/guide_state.go` が正本です。画面だけの設定値は `src/lib/screen-settings.ts` にあります。サンプルデータの id は、この 2 つのほか、`src/legacy/request-parser.ts`（配合の種類・養生）にも直接書いてあります。サンプルデータの id が変わったら、全部合わせます。
- 確認は PC 幅の Chrome で行います（スマホ・Safari・Firefox は要件外）。
