# 開発

## 構成

| 場所 | 中身 |
|---|---|
| `backend/` | Go の REST API。`api migrate`（番号付きのマイグレーション）と `api seed`（架空のサンプルデータ）も同じバイナリ |
| `frontend/` | Next.js。`app/page.tsx` が API から読み、`src/lib/legacy-db.ts` で画面の形にまとめて渡す |
| `frontend/public/legacy/` | 画面の JS と CSS（素の JavaScript。全部が同じグローバル） |
| `docker-compose.yml` | `db`・`api`・`frontend`。道具の `migrate`・`seed`（profile `tools`） |
| `.devcontainer/` | 開発コンテナ（`dev` とテスト用の `test-db`） |

起動の手順は [README](../README.ja.md#クイックスタート) を見てください。ポートは画面 3600、API 8600 で、どちらも `127.0.0.1` だけに公開します。DB は公開しません。DB を見るときは、ホストで `docker compose exec db psql -U mixsim mixsim` を使います。

API が同時に張る DB の接続は、5 本までです。API のプロセスの環境変数 `DB_MAX_CONNS` で変えられます（手元の Compose はこの値を API に渡さないので、5 本のままです）。読み取りの結果は、API が 1 時間覚えます（[api.md](api.md#読み取りのキャッシュ)）。

`frontend` の依存は、コンテナの起動のときだけ入れ直します。依存を足すときは、`package.json` とロックを変えて `docker compose restart frontend` をしてから、読み込むコードを書きます（先に書くと、起動中の画面が「Module not found」になります）。

## 開発コンテナ

VS Code の「Reopen in Container」で開きます。Node と Go が入ります。Docker は操作できません（`docker compose` はホストで流します）。開発用の DB には届かず、テストは使い捨ての `test-db` を使います。`docker-compose.yml`、`.devcontainer/`、`.claude/`（`.claude/handoff/` を除く）、`.git/hooks`、`.git/config` は、コンテナの中からは読み取り専用です（変えるときはホストで）。そのため、コンテナの中では、上流ブランチの設定など git の設定を書く操作と、Claude Code の「常に許可」のプロジェクトへの保存はできません。コミットはできます。

開発コンテナでは、最初に `cd frontend && npm ci` を流します。

## ログイン（Google）

会員登録とログインは、画面（Next.js の中の Better Auth）が受け持ちます。ログインの画面は `/login` で、左下の「ログイン」のメニューにある「Google でログイン」から開きます。Google で初めてログインしたときに、利用者の行（`auth_user`）ができます。パスワードは預かりません。会員登録は誰でもできますが、API で材料を登録できるのは `MATERIAL_REGISTER_EMAILS` の人だけで、ログインで取る JWT が要ります（[api.md](api.md#材料の登録)）。ログインは 14 日で切れます。値が足りない間は、ログインだけが使えません。

Google に求めるのは、本人の確認（`openid`）とメールアドレス（`email`）だけです。名前の列にはメールアドレスを入れ、写真は保存しません。

Google の設定は、このアプリ専用にします。同意画面はクライアントではなく Google Cloud のプロジェクトごとに 1 つなので、ほかのアプリと共用すると、ログインに別のアプリの名前が出ます。公開するときは、開発用とは別に本番用のプロジェクトを作ります。

1. Google Cloud Console で、このアプリ専用のプロジェクトを作り、同意画面を設定します（アプリ名は `MixSim`、対象は外部）。テスト中の状態で使い、ログインするアカウントをテストユーザーに足します。
2. 同じプロジェクトで、OAuth クライアント（ウェブ アプリケーション）を作り、承認済みのリダイレクト URI に `http://localhost:3600/api/auth/callback/google` を入れます。
3. `.env.example` を `.env` にコピーして、`BETTER_AUTH_SECRET`・`GOOGLE_CLIENT_ID`・`GOOGLE_CLIENT_SECRET` と、材料を登録できる人の `MATERIAL_REGISTER_EMAILS` を入れます。
4. `docker compose run --rm --build migrate` でログインの表を足してから、`docker compose up -d --build api frontend` で作り直します。

値やコードを変えたときの反映は、次のとおりです。

| 変えたもの | 反映 |
|---|---|
| `MATERIAL_REGISTER_EMAILS` | `docker compose up -d api` |
| `GOOGLE_CLIENT_ID`・`GOOGLE_CLIENT_SECRET` | `docker compose up -d --no-deps frontend` |
| `frontend/src/lib/auth.ts`（ログインの設定は、起動後の最初の 1 回だけ作る） | `docker compose restart frontend` |
| `frontend/app/` に新しいページを足した（再起動するまで 404 になる） | `docker compose restart frontend` |

注意:

- `BETTER_AUTH_SECRET` を変えると、DB の署名鍵（`auth_jwks`）を読めなくなり、ログインし直してもログインできません。漏えいなどで変えるときは、次の順で直します。古い鍵の行は消えて戻せませんが、次のログインで新しい鍵ができます。全員、ログインし直しになります。
  1. `.env` の値を変えて、`docker compose up -d frontend` で作り直します。
  2. `docker compose exec db psql -U mixsim mixsim -c 'DELETE FROM auth_jwks'` で、古い鍵を消します。
  3. `docker compose restart frontend api` で、画面と API が覚えている古い公開鍵を捨てます。
- `/api/auth/` で通すのは、画面・Google・API が使う 5 つの経路だけです（`frontend/app/api/auth/[...all]/route.ts`。ほかは 404）。公開鍵の一覧（`/api/auth/jwks`）は 5 分覚えます。ログインしていない人の呼び出しで DB の操作が増えないように、ログインの途中の状態は Cookie に置きます。
- 画面は `http://localhost:3600` で開きます。`127.0.0.1` で開くと、ログインできません。
- 開発コンテナからはリポジトリがそのまま見えるので、`.env` の値も読めます。
- 画面のサーバーは、ログインの表を読み書きするために DB に接続します。接続の権限は `api` と同じで、表ごとには分けていません。

## 検査

```bash
scripts/verify.sh            # backend・frontend・lint（流せない段は「未実行」）
scripts/verify.sh backend    # gofmt・go vet・go test（TEST_DATABASE_URL が必要。開発コンテナでは設定済み）
scripts/check-versions.sh    # Go と Node の版の整合
```

DB のテストは、`mixsim_test_*` のデータベースを作っては消します。接続先のホストが `test-db` か `localhost` でなければ、テストは止まります（`backend/guards_test.go`）。

## Cloudflare Workers 向けのビルド

画面は、OpenNext で Cloudflare Workers に載せます（`frontend/wrangler.jsonc`・`frontend/open-next.config.ts`）。まだ配備していません。次の 2 つは手元で完結し、Cloudflare には何も送りません。

```bash
cd frontend && npm run build:cf                        # .open-next/ を作る
npx wrangler deploy --dry-run --outdir /tmp/mixsim-dry  # Worker の大きさを見る
```

- `wrangler.jsonc` の Hyperdrive の id は仮の値で、`API_BASE_URL` はまだありません。配備の前に入れます。
- Workers では、ログインの DB 接続を要求ごとに作って閉じます（接続は 1 本。接続先は Hyperdrive で、`DATABASE_URL` は使いません）。手元の Node は、1 つの接続プールを使い回します（`frontend/src/lib/auth.ts`）。
- プライバシーポリシー（`/privacy`）は、受け取る情報・ブラウザーに保存するもの・使うサービスを変えたら直します。

## データを変える

- **表の変更:** `backend/migrations/` に次の番号の SQL を足します。適用済みのファイルは書き換えません（チェックサムが変わると止まります）。`DROP` と `TRUNCATE` は使えません。
- **サンプルデータ:** `backend/seed/seed.sql`。`api seed` は、空の DB にだけ入れます（`DEMO_DATA=allow` が必要で、`APP_ENV=production` では入れません）。行どうしは 1 からの連番の id で指し合うので、行を足すときは末尾に足します。
- 入れ直すには、DB を空にしてから `migrate` と `seed` を流します。DB のボリュームを消すと、中のデータは戻りません。
- DB を直接変えた後（`seed` や `psql`）は、`docker compose restart api` で、API が覚えている内容を捨てます。
- 熱伝導率の結果には、平均温度（`test_temperature_c`）を入れます。ない結果は画面に出ず、違う温度が混ざると画面は読み込みエラーになります。

## 画面の JS

- `public/legacy/` の JS は、`src/components/LegacyScripts.tsx` の順に、ページの描画の後に読み込みます。最後まで読めたら `window.mixsimStart()` で最初の画面を出します。
- 全部が同じグローバルを使います。**同じ名前の関数は、後から読むファイルが黙って勝ちます。** 名前を足すときは、ほかのファイルにないことを確かめます。
- チャットが画面に出す SQL（`simulate.js` の `CHAT_SQL`）は実行しません。直すときは、画面の表を作る `CHAT_RESULTS` も合わせます。
- `src/components/Markup.tsx` は画面の骨組みです。JS が中身を書き換えるので、状態を持たせず、再描画しないようにします。
- チャットの設定値（目標の選択肢、割増など）は `src/lib/screen-settings.ts` にあります。配合の id を持つので、サンプルデータを変えたら合わせます。
- 確認は PC 幅の Chrome で行います（スマホ・Safari・Firefox は要件外）。
