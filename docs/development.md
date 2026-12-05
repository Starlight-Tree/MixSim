# 開発

## 構成

| 場所 | 中身 |
|---|---|
| `backend/` | Go の REST API。`api migrate`（番号付きのマイグレーション）・`api seed`（架空のサンプルデータ）・`api bootstrap`（本番の DB とロールの初期設定）も同じバイナリ |
| `frontend/` | Next.js。`app/page.tsx` が API から読み、`src/lib/legacy-db.ts` で画面の形にまとめて渡す |
| `frontend/src/legacy/` | 画面の TypeScript（ES modules） |
| `frontend/public/legacy/` | 画面の CSS |
| `docker-compose.yml` | `db`・`api`・`frontend`。道具の `migrate`・`seed`（profile `tools`） |
| `.devcontainer/` | 開発コンテナ（`dev` とテスト用の `test-db`） |

起動の手順は [README](../README.ja.md#クイックスタート) を見てください。ポートは画面 3600、API 8600 で、どちらも `127.0.0.1` だけに公開します。DB は公開しません。DB を見るときは、ホストで `docker compose exec db psql -U mixsim mixsim` を使います。

API が同時に張る DB の接続は、既定で 5 本までです。API のプロセスの環境変数 `DB_MAX_CONNS` で変えられます（手元の Compose はこの値を API に渡さないので、5 本のままです）。読み取りの結果は、API が 1 時間覚えます（[api.md](api.md#読み取りのキャッシュ)）。 API の環境変数の一覧と、起動のときの DB 待ち（最長 60 秒の再試行）は、[api.md](api.md#環境変数と起動) にあります。

`frontend` の依存は、コンテナの起動のときだけ入れ直します。依存を足すときは、`package.json` とロックを変えて `docker compose restart frontend` をしてから、読み込むコードを書きます（先に書くと、起動中の画面が「Module not found」になります）。

## 開発コンテナ

VS Code の「Reopen in Container」で開きます。Node と Go が入ります。Docker は操作できません（`docker compose` はホストで流します）。開発用の DB には届かず、テストは使い捨ての `test-db` を使います。`docker-compose.yml`、`.devcontainer/`、`.claude/`（`.claude/handoff/` を除く）、`.git/hooks`、`.git/config` は、コンテナの中からは読み取り専用です（変えるときはホストで）。そのため、コンテナの中では、上流ブランチの設定など git の設定を書く操作と、Claude Code の「常に許可」のプロジェクトへの保存はできません。コミットはできます。

開発コンテナでは、最初に `cd frontend && npm ci` を流します。

## ログイン（Google）

会員登録とログインは、Identity Platform（Google の認証サービス）と画面（Next.js）が受け持ちます。ログインの画面は `/login` で、左下の「ログイン」のメニューにある「Google でログイン」から開きます。流れは次のとおりです（理由は [adr-0002](adr-0002-identity-platform.md)）。

1. ブラウザーの Firebase SDK が、Google のログインの小窓を開きます。ログインすると、Google が発行した ID トークン（1 時間）が届きます。
2. ブラウザーは、その ID トークンを `POST /api/auth/session` で画面のサーバーへ送ります。サーバーは、ID トークンを確かめ（Google の署名・Google でのログイン・メールがあること・つい先ほどのログイン）、セッション Cookie（14 日・HttpOnly）に替えます。
3. 画面の描画は、その Cookie を確かめます。チャットの自由入力は、同じ Cookie の値（Google が署名した JWT）を API へ渡し、API が Google の公開鍵で検証します（[api.md](api.md#材料の登録)）。

利用者の表・署名の鍵・Secret は、このアプリでは持ちません（利用者は Identity Platform にいます）。パスワードは預かりません。会員登録は誰でもできますが、API で材料を登録できるのは `MATERIAL_REGISTER_EMAILS` の人だけです。ログインは 14 日で切れます。値が足りない間は、ログインだけが使えません。

Google に求めるのは、本人の確認（`openid`）とメールアドレス（`email`）だけです。名前と写真は求めません。

### 公開中の版の設定

Google Cloud のプロジェクトを `ops/terraform/` で作ります（`identity_platform.tf`）。Identity Platform の設定・Web 用の API キー・セッション Cookie を作る権限（画面のサービスアカウントだけ）・画面と API の環境変数が入ります。Google のログインの設定（OAuth クライアントの ID とシークレット）だけは、シークレットを Terraform の状態に入れないため、別の手順です（[ops/identity-platform/README.md](../ops/identity-platform/README.md)）。

### 手元の開発

手元で `/login` からログインまで確かめるには、Google Cloud のプロジェクト（Identity Platform を設定したもの）と、そのプロジェクトでセッション Cookie を作れる資格情報（`GOOGLE_APPLICATION_CREDENTIALS`）が要ります。`.env.example` を `.env` にコピーして、`IDENTITY_PLATFORM_PROJECT_ID`・`IDENTITY_PLATFORM_API_KEY` と、材料を登録できる人の `MATERIAL_REGISTER_EMAILS` を入れます。資格情報は、`docker-compose.yml` のとおり、コンテナに渡しません（渡すなら、自分で `frontend` に足します）。ログインしなくても、画面と読み取りの API は動きます。ログインは、公開中の画面で確かめます。

値やコードを変えたときの反映は、次のとおりです。

| 変えたもの | 反映 |
|---|---|
| `MATERIAL_REGISTER_EMAILS`・`IDENTITY_PLATFORM_PROJECT_ID` | `docker compose up -d api frontend` |
| `IDENTITY_PLATFORM_API_KEY`・`IDENTITY_PLATFORM_AUTH_DOMAIN` | `docker compose up -d --no-deps frontend` |
| `frontend/app/` に新しいページを足した（再起動するまで 404 になる） | `docker compose restart frontend` |

注意:

- セッション Cookie は、サーバーに状態を持たず、ログアウトで Google 側の記録を消しません。Cookie を消すだけです。漏れたときの対処は [adr-0002](adr-0002-identity-platform.md#結果) にあります。
- `/api/auth/` にあるのは、`session`（ログイン）と `sign-out`（ログアウト）の 2 つの経路だけです（`frontend/app/api/auth/`）。どちらも、この画面からの呼び出し（`Sec-Fetch-Site: same-origin`）だけを受けます。
- ログインの小窓は、Google が `<プロジェクト ID>.firebaseapp.com` に置く画面を開きます。公開の画面の URL は、Identity Platform の「承認済みドメイン」に入れてあります（`identity_platform.tf`）。
- 開発コンテナからはリポジトリがそのまま見えるので、`.env` の値も読めます。

## チャットの AI（Gemini API）

チャットの自由入力は、API（Go）が Gemini API を呼んで、発話を操作に翻訳します（経路と誤りは [api.md](api.md#チャット)）。ボタンの操作は AI を使わないので、設定がなくても動きます。設定が足りない間は、自由入力だけが 503 `chat_disabled` です（API は起動します。理由はログに出ます。キーの値は出ません）。

環境変数は `api` のコンテナに渡ります（`docker-compose.yml` は名前だけを書き、値は持ちません）。値は `.env` か、シェルの環境変数に書きます（見本は `.env.example`。**値をリポジトリ・チャット・Issue に書かない**）。

| 名前 | 意味 |
|---|---|
| `CHAT_PROVIDER` | `gemini_api`（今はこれだけ）。空なら使わない |
| `GEMINI_API_KEY` | Gemini API のキー。空白・改行・全角が混ざっていると使えない |
| `GEMINI_MODEL` | 空なら `gemini-3.5-flash-lite`。`-latest` の別名は使えない |
| `CHAT_DAILY_LIMIT_USER` / `CHAT_DAILY_LIMIT_ALL` | 1 日（日本時間）の自由入力の上限。1 人 50・全体 300 が既定 |
| `CHAT_MAX_OUTPUT_TOKENS` | 1 回の出力の上限（思考を含む）。既定 1024 |

キーは、請求を付けていない、このアプリ専用の Google のプロジェクトで作ります（請求を付けると有料の扱いになり、無料の枠の保証がなくなります）。無料のキーに送った入力は、製品の改善に使われ、人が読むことがあります。送るのは架空のデータと試しの発話だけにします。

反映は `docker compose up -d api`（`CHAT_PROVIDER` などを変えたとき）です。DB に `chat_usage_daily` の表が要るので、初めては `docker compose run --rm --build migrate`（0003）も流します。テストは偽の HTTP サーバーだけを使い、実際の Gemini は呼びません。

## ガイドモードの画面

ガイドモードと、完了後の会話は、API（`POST /api/chat/turn`。[api.md](api.md#ガイドモード)）で動きます。画面（`frontend/src/legacy/guide-view.ts`・`chat-api.ts`）は、返事の数値（`v`）と表示の文字（`t`）をそのまま描き、計算しません。ボタンの操作（`actions[].op`・`trail[].op`）は、そのまま送り返します（AI も回数もログインも使いません）。画面が自分で作る操作は、`start_guide`（最初の 1 回）と、数値だけの入力から作る `guide_apply`（`guide-input.ts`）だけで、それ以外の自由入力は AI（`type:"text"`。ログインが要る）に送ります。会話の履歴は、API の回答をブラウザーの `localStorage` に保存し、開き直すときは API を呼ばずに、保存した回答を出します（古い形の履歴は、作り直せるところまで）。旧モックの計算は、2026-12-02 に消しました（`propose.ts`・`plan.ts`・`ask.ts` に残るのは、通常の会話の入口と、発話から作る相談を読み取る部分だけです）。テストは、使い捨ての DB と API から録った実際の回答（`frontend/src/legacy/fixtures/`。録り直す手順は「検査」の「ガイドモードの回答の録り直し」）を、jsdom の画面に流します（`cd frontend && npm test`）。

## 検査

```bash
scripts/verify.sh            # backend・frontend・lint（流せない段は「未実行」）
scripts/verify.sh backend    # gofmt・go vet・go test（TEST_DATABASE_URL が必要。開発コンテナでは設定済み）
scripts/check-versions.sh    # Go と Node の版の整合
```

DB のテストは、`mixsim_test_*` のデータベースを作っては消します。接続先のホストが `test-db`・`localhost`・`127.0.0.1`・`::1` のどれでもなければ、テストは止まります（`backend/guards_test.go`）。

### ガイドモードの回答の録り直し

画面のテスト（`cd frontend && npm test`）は、API の実際の回答（`frontend/src/legacy/fixtures/guide-*.json`）を使います。API の回答の形や文を変えたら、録り直します。実際の AI（Gemini）は呼びません。ホストで、使い捨ての DB と API を別のポート（18600）に起動して流します（開発用の DB と API は使いません。Go は、イメージの中で動くので、ホストに要りません）。リポジトリの直下で:

```bash
docker network create mixsim-rec
docker run -d --rm --name mixsim-rec-db --network mixsim-rec -e POSTGRES_USER=mixsim -e POSTGRES_PASSWORD=rec -e POSTGRES_DB=mixsim postgres:17
docker build -t mixsim-rec-api backend
until docker exec mixsim-rec-db pg_isready -h 127.0.0.1 -U mixsim -d mixsim; do sleep 1; done
DB=postgresql://mixsim:rec@mixsim-rec-db:5432/mixsim
docker run --rm --network mixsim-rec -e DATABASE_URL=$DB mixsim-rec-api migrate
docker run --rm --network mixsim-rec -e DATABASE_URL=$DB -e DEMO_DATA=allow mixsim-rec-api seed
docker run -d --rm --name mixsim-rec-api --network mixsim-rec -e DATABASE_URL=$DB -p 127.0.0.1:18600:8000 mixsim-rec-api
curl -fsS http://127.0.0.1:18600/health        # {"status":"ok"} になるまで、数秒待つ
API=http://127.0.0.1:18600 node frontend/src/legacy/fixtures/record-guide.mjs     # Node 24 以上
docker stop mixsim-rec-api mixsim-rec-db && docker network rm mixsim-rec && docker rmi mixsim-rec-api
```

API を変えていなければ、`git status frontend/src/legacy/fixtures` に差分は出ません（そのまま同じ内容が録れます）。差分が出たら、回答の変更が意図どおりかを確かめてから、`cd frontend && npm test` を流します。

## 公開中の構成

画面はログインなしで使えます。配備はどれも手動で、CI（`ci.yml`）は配備しません。

| 部分 | 動かす場所 | 配備と操作 |
|---|---|---|
| 画面（Next.js） | Cloudflare Workers の `mixsim` | 手元の端末から配備する（[手順](#cloudflare-workers-向けのビルドと配備)） |
| API（Go） | Cloud Run の `mixsim-api`（`asia-northeast1`） | 手元で `backend/` の Docker イメージ（linux/amd64）を作り、Artifact Registry に送って配備する |
| DB | Prisma Postgres | 表の作成とサンプルデータは、GitHub Actions で流す（[本番の DB](#本番の-db)） |

- API の接続文字列（プール接続）は Git に入れず、Secret Manager から Cloud Run に渡します。
- ログインはできますが、API の `MATERIAL_REGISTER_EMAILS` を設定していないので、材料はだれも登録できません。
- 回数の制限は、画面の Worker にだけ入れています（同じ接続元から 60 秒に 60 回まで。数は Cloudflare の拠点ごとの、おおよその値）。API（Cloud Run）を直接呼ぶ分の制限と、DB の定期バックアップは、まだ入れていません。

## Cloudflare Workers 向けのビルドと配備

> **旧構成（切り替えまでの記録）。** Google Cloud への切り替えで、Worker のコード（`wrangler.jsonc`・`worker.ts`・`open-next.config.ts`・`build:cf`）は削除しました。旧 Worker を作り直すときは、切り替えの前のコミット `6561d3d` を取り出して、この手順を流します。稼働中の Worker を前の版へ戻すだけなら、Cloudflare の版の一覧から戻せます（コードは要りません）。

画面は、OpenNext で Cloudflare Workers に載せます（`frontend/wrangler.jsonc`・`frontend/open-next.config.ts`）。次の 2 つは手元で完結し、Cloudflare には何も送りません。

```bash
cd frontend && npm run build:cf                                                 # .open-next/ を作る
npx wrangler deploy --config wrangler.jsonc --dry-run --outdir /tmp/mixsim-dry  # Worker の大きさを見る
```

- 配備は、Cloudflare にログインした手元の端末で行います（公開中の画面が変わります）。手元だけのファイルが混ざらないように、Git で追跡しているファイルだけを別のフォルダーに写し、そこの `frontend` で `npm ci --ignore-scripts` → `npm run build:cf` → `npx wrangler deploy --config wrangler.jsonc` の順に流します。
- `--config` は外しません。外して配備すると、wrangler（4.158.0）は `opennextjs-cloudflare deploy` を呼びます。`--dry-run` では呼ばないので、この違いは dry-run では分かりません。
- `wrangler.jsonc` の `vars`（`BETTER_AUTH_URL`・`API_BASE_URL`）は公開の値です。ログインには、ログインの表の DB への Hyperdrive の binding（名前 `HYPERDRIVE`。クエリのキャッシュは無効。`wrangler.jsonc` にあります）と、Worker の Secret（`BETTER_AUTH_SECRET`・`GOOGLE_CLIENT_ID`・`GOOGLE_CLIENT_SECRET`）が要ります。Secret は Git に入れず、Cloudflare に直接登録します（配備しても残ります）。
- Workers では、ログインの DB 接続を要求ごとに作って閉じます（接続は 1 本。接続先は Hyperdrive で、`DATABASE_URL` は使いません）。手元の Node は、1 つの接続プールを使い回します（`frontend/src/lib/auth.ts`）。
- GitHub Actions の `Deploy`（`.github/workflows/deploy.yml`）は、まだ使いません。GitHub の environment `production` などの準備が済んでいないので、実行しないでください。
- プライバシーポリシー（`/privacy`）は、受け取る情報・ブラウザーに保存するもの・使うサービスを変えたら直します。

## データを変える

- **表の変更:** `backend/migrations/` に次の番号の SQL を足します。適用済みのファイルは書き換えません（チェックサムが変わると止まります）。`DROP` と `TRUNCATE` は使えません。
- **サンプルデータ:** `backend/seed/seed.sql`。`api seed` は、空の DB にだけ入れます（`DEMO_DATA=allow` が必要で、`APP_ENV=production` では入れません）。行どうしは 1 からの連番の id で指し合うので、行を足すときは末尾に足します。
- 入れ直すには、DB を空にしてから `migrate` と `seed` を流します。DB のボリュームを消すと、中のデータは戻りません。
- DB を直接変えた後（`seed` や `psql`）は、`docker compose restart api` で、API が覚えている内容を捨てます。
- 熱伝導率の結果には、平均温度（`test_temperature_c`）を入れます。ない結果は画面に出ず、違う温度が混ざると画面は読み込みエラーになります。
- `seed.sql` を変えたら、チャットの計算の照合に使うデータも作り直します（`backend/testdata/chat/`。API の応答の固定と、画面の JS の出力の正解データ。手順は `backend/testdata/chat/gen/gen-golden.mjs` の先頭）。直さないと `TestChatFixtures` が失敗します。

## 本番の DB

本番の DB は、切り替えが終わるまで 2 つあります。**今の本番は旧構成（Prisma Postgres）**で、新しい構成（AlloyDB Express）は、切り替えまで本番に繋がっていません。どちらも、手元からは流さず、GitHub Actions を手動で実行します。流れるのは `main` にコミット済みのコードです。

| | 旧構成（切り替えまで） | 新しい構成 |
|---|---|---|
| DB | Prisma Postgres | AlloyDB Express（クラスター `mixsim-express`・インスタンス `mixsim-express-primary`。PostgreSQL 18） |
| workflow | `db-prisma.yml`（Database (Prisma)） | `db.yml`（Database） |
| 道具 | `scripts/db-production.sh` | `scripts/db-alloydb.sh` |
| 認証 | GitHub OIDC で Infisical に入り、`DIRECT_URL` を取る | GitHub OIDC で GCP の Workload Identity Federation に入り（サービスアカウント `mixsim-db-actions`）、パスワードを Secret Manager から読む |
| 接続 | 直接接続の `db.prisma.io:5432`（TLS で証明書を確かめる） | AlloyDB Auth Proxy を、ランナーの 127.0.0.1 で起動して繋ぐ |

### 旧構成（Prisma Postgres。切り替えまで）

公開の準備で `migrate` と `seed` を実行し、表と架空のサンプルデータは入っています（データがあると、`seed` は何も入れずに失敗します）。

| action | すること | DB の書き換え |
|---|---|---|
| `status` | 適用済みと未適用のマイグレーションの一覧 | しない |
| `migrate` | 未適用のマイグレーションを順に適用 | する |
| `seed` | 架空のサンプルデータを、空の DB に入れる | する |

```bash
gh workflow run db-prisma.yml --ref main -f action=status
```

- GitHub の environment `production-db` は `main` だけに限り、承認者を設定します（新しい構成の `db.yml` と同じ environment です）。承認するまで、ジョブは始まりません。
- 接続文字列（直接接続）は GitHub に置かず、Infisical のプロジェクト `mixsim-db`（環境 `prod`）の `DIRECT_URL` から、OIDC で実行のたびに取ります。このプロジェクトには、ほかの値を置きません。
- 直接接続の `db.prisma.io:5432` でなければ、`scripts/db-production.sh` が接続せずに止まります。
- 公開リポジトリなので、実行のログはだれでも読めます。
- 表の変更は、手元の開発用の DB とテストで確かめてから `main` に入れます。

### 新しい構成（AlloyDB Express）

DB は `mixsim`、ユーザーは 3 つです。web（Next.js）と API v2 の Cloud Run は、どちらも AlloyDB Auth Proxy をサイドカー（同じサービスの 2 つ目のコンテナ）にして、`127.0.0.1:5432` に普通の Postgres として繋ぎます（`sslmode=disable`。127.0.0.1 の中だけ）。

| ユーザー | 使うもの | 権限 |
|---|---|---|
| `postgres` | `bootstrap` だけ。初期パスワードは Secret `alloydb-postgres-password` | 管理者（superuser ではない） |
| `mixsim_migrator` | `migrate`・`seed`。パスワードは Secret `alloydb-migrator-password` | DB と表の持ち主 |
| `mixsim_app` | API v2 と web の実行（Secret `database-url-alloydb`）。パスワードは Secret `alloydb-app-password` | `SELECT`・`INSERT`・`UPDATE`・`DELETE` だけ（表の作成・削除はできない） |

**順番（最初の 1 回）:** ① Express の作成と Secret の用意（手元で、`ops/alloydb/` の手順）→ ② `bootstrap` → ③ `migrate` →（④ `seed`。架空のサンプルデータを入れるとき）。② と ③ は、どちらも何度流しても同じ結果になります。

| action | すること | DB の書き換え | 読む Secret |
|---|---|---|---|
| `status` | 適用済みと未適用のマイグレーションの一覧 | しない | `alloydb-migrator-password` |
| `migrate` | 未適用のマイグレーションを順に適用し、`mixsim_app` に権限を付ける | する | `alloydb-migrator-password` |
| `seed` | 架空のサンプルデータを、空の DB に入れる | する | `alloydb-migrator-password` |
| `bootstrap` | DB とロールの初期設定（下の `api bootstrap`） | する | `alloydb-postgres-password`・`alloydb-migrator-password`・`alloydb-app-password` |

```bash
gh workflow run db.yml --ref main -f action=status
```

- 止まっていた DB の再開には 20 秒ほどかかります。最初の実行が接続のエラーで失敗したときは、もう 1 度流します（API の起動は、自分で最長 60 秒まで待ちます）。
- GitHub の environment `production-db`（`main` だけ・承認者あり）と、リポジトリの変数 `GCP_WIF_PROVIDER`（`projects/927523822591/locations/global/workloadIdentityPools/github/providers/mixsim-github`）・`GCP_SERVICE_ACCOUNT`（`mixsim-db-actions@mixsim-app.iam.gserviceaccount.com`）が要ります。WIF の条件（リポジトリと environment）は Terraform（`ops/terraform/workload_identity.tf`）にあります。プールとプロバイダーの名前は、仮の値です（Terraform の出力で確かめます）。
- アクションは、コミット SHA で固定しています（`db.yml` のコメントが、対応するタグ）。
- プロキシ（AlloyDB Auth Proxy v1.18.0。Linux の amd64）は、`scripts/db-alloydb.sh` が実行のたびに取得し、スクリプトに固定した SHA-256 と合わなければ、実行せずに止まります。SHA-256 は、リリースノートの表（`gh api repos/GoogleCloudPlatform/alloydb-auth-proxy/releases/tags/<版> --jq .body` の `alloydb-auth-proxy.linux.amd64` の行）で確かめます。版を上げるときは、スクリプトの版と SHA-256 を一緒に直します。
- プロキシは `127.0.0.1:15432` で受け、接続先の形は `?sslmode=disable` の 127.0.0.1 だけを受け付けます。接続文字列・パスワードは表示せず、ログの伏せ字にも登録します（公開リポジトリなので、実行のログはだれでも読めます）。
- 表の変更は、手元の開発用の DB とテストで確かめてから `main` に入れます。

#### `api bootstrap`（DB とロールの初期設定）

管理者（`postgres`）の接続で、次を冪等に行います。出力に、パスワード・接続文字列・サーバーのエラーの本文は出しません（手順の名前・エラーの型・SQLSTATE だけ）。

- ロール `mixsim_migrator`・`mixsim_app`: なければ `LOGIN` で作り、あればパスワードだけ更新します（流すたびに、環境変数のパスワードに揃います）。
- DB `mixsim`: なければ、持ち主を `mixsim_migrator` にして作ります。あって持ち主が違えば、移します。
- `mixsim_app` に、DB への `CONNECT` と、スキーマ `public` の `USAGE` だけを付けます。`mixsim_migrator` は、スキーマ `public` の持ち主の権限を持ちます。表の権限は、`api migrate` が付けます。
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

- `src/legacy/` の TypeScript は ES modules で、Next が 1 つのまとまりに束ねます。ページの描画の後に、`src/components/LegacyScripts.tsx` が入口の `main.ts` を `import()` で読み込みます（取れなかったとき、実行の途中で例外が出たときは、「画面の読み込みに失敗しました」を出します）。`import()` は `typeof window` の分岐の中に置いています。外すと、画面の JS がサーバー側（Worker）の束ねにも入り、Worker が大きくなります。ファイルは互いに import していて、実行順は各ファイルの最初の import（1 つ前のファイル）で決まります。この行は、並べ替えたり消したりしないでください。最後まで読めたら `window.mixsimStart()` で最初の画面を出します。
- 全部のファイルを TypeScript にしてあり、`npm run typecheck` が strict で見ます。`.ts` を import するときは、拡張子まで書きます（`./data.ts`）。`types.ts` は共通の型、`dom.ts` は型つきの小さな部品（`find`・`required` など。あるはずの要素や値がなければ、原因が分かる文で止めます）です。
- ほかのファイルの名前は、`export` と `import` で使います。`import` した名前には代入できないので、ほかのファイルの変数は `setChatRepeat()` などの関数で書き換えます。
- チャットが画面に出す SQL（`simulate.js` の `CHAT_SQL`）は実行しません。直すときは、画面の表を作る `CHAT_RESULTS` も合わせます。
- `src/components/Markup.tsx` は画面の骨組みです。JS が中身を書き換えるので、状態を持たせず、再描画しないようにします。
- チャットの設定値（目標の選択肢、割増など）は `src/lib/screen-settings.ts` にあります。サンプルデータの id は、ここ（配合・配合の種類・養生）のほか、`src/legacy/ask.js`（材料・配合の種類）と `src/legacy/plan.js`（配合の種類・養生）にも直接書いてあります。サンプルデータの id が変わったら、3 つとも合わせます。
- 確認は PC 幅の Chrome で行います（スマホ・Safari・Firefox は要件外）。
