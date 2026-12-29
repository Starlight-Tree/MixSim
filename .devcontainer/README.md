# 開発コンテナの道具と資格情報

開発コンテナに入る道具、資格情報の置き方、守ることの説明です。開き方と検査は [docs/development.md](../docs/development.md) の「開発コンテナ」にあります。
道具の作りは、DocuNavi の開発コンテナにそろえています（違いは末尾の「DocuNavi との違い」）。

## 入るもの

| 道具 | 入れる場所 | 認証 | 資格情報が残る場所 |
|---|---|---|---|
| gcloud | `Dockerfile`（apt） | 閲覧専用のサービスアカウントの短期トークン（約 1 時間。ホストで発行） | コンテナの中（ボリュームの外） |
| gh | `Dockerfile`（apt） | このリポジトリだけの読み取り専用の細粒度トークン（90 日） | ボリューム `gh-config` |
| Infisical CLI と公式 MCP | CLI は `Dockerfile`（版とハッシュを固定）、MCP は `npx`（版を固定） | マシン ID `mixsim-devcontainer`（`mixsim-local` の Viewer だけ） | ボリューム `infisical-config` |
| Playwright MCP と Chromium | ライブラリーは `Dockerfile`、本体は `install-playwright.sh`、MCP は `npx`（版を固定） | なし | ボリューム `playwright-browsers`（Chromium だけ） |
| psql | `Dockerfile`（apt） | 開発用の DB は `DATABASE_URL` | なし |
| PostgreSQL 17 のサーバー（テスト用） | `Dockerfile`（apt）。`scripts/with-test-services.sh` が、テストの間だけ動かす | なし（`127.0.0.1` だけで待ち受ける） | なし（データも、終わると消える） |

ボリュームの実際の名前は `mixsim_` で始まります。ほかのプロジェクトとは共有しません。再ビルドでは消えません。`docker compose down -v` は実行しないでください（アプリの DB のボリュームが消えます。開発コンテナの定義も指定して流すと、この 3 つも消えます）。資格情報を取り消すときは、各節の「やめるとき」の手順を使います。

## 守ること

本番の DB の認証情報が、このコンテナから届かないようにします。認証情報は、GCP の Secret Manager（`database-url-alloydb`・`alloydb-*-password`）にあります。旧構成の Infisical `mixsim-db` と Secret `database-url` は、2026-12-06 に削除しました。

- **コンテナの中で、自分のアカウントでログインしない。** `infisical login`・`gcloud auth login`・ブラウザーでの `gh auth login` は、どれも実行しません。ログインすると、コンテナの中のエージェントも同じ権限を使えます（Infisical は本人が入っているプロジェクトすべて、gcloud は Secret Manager の `database-url-alloydb` などに届きます）。
- マシン ID は `mixsim-local` だけに入れます。ほかのプロジェクトには入れません。組織のロールは、いちばん小さいものにします。ほかのアプリのマシン ID は使い回しません。
- `mixsim-local` に本番の値を置きません。MCP は値を伏せますが、資格情報のファイルはコンテナの中で読めます。つまり、このコンテナからは `mixsim-local` の値をすべて読めます。
- gh のトークンに、書き込みの権限を付けません。
- gcloud のサービスアカウントに、Secret Manager の役割を付けません。サービスアカウントのキーは作りません。
- 書き込み（Infisical の値の登録、GCP と GitHub の変更）は、ホストで本人が行います。Infisical の書き込みは `--projectId` を指定します（`.infisical.json` はコンテナの中からも作れるので、頼りにしません）。
- 資格情報を扱うスクリプトは、コンテナから書き換えられる場所（`scripts/`・`.claude/handoff/` など）に置きません。そこにあるスクリプトをホストで流すときは、先に中身を読みます。
- 利用者の Infisical のログインを再ビルドの後も残すスクリプト（DocuNavi の `persist-infisical-login.sh`）は置きません。

下のコマンドの `<PROJECT_ID>` は GCP のプロジェクト ID です（値は `ops/alloydb/common.sh` の `PROJECT`）。

## 開発環境の Infisical

1. Infisical の画面で、プロジェクト `mixsim-local`（環境 `dev`）を作ります。
2. マシン ID `mixsim-devcontainer` を作り、Universal Auth の Client Secret を発行します（期限は 180 日）。`mixsim-local` に Viewer で足します。
3. 資格情報を置きます。値は、画面・引数・シェルの履歴・チャットに出しません。開発コンテナの端末（VS Code の端末。vscode ユーザー）で次の 1 行を実行し、「Client ID:」の入力欄が出てから、Infisical の画面で値をコピーして貼ります。次の「Client Secret:」の入力欄にも、同じように 1 回貼ります（入力は表示されません）。

   ```bash
   bash -c 'cd /workspaces/MixSim || exit 1; umask 077; read -rsp "Client ID: " i; echo; read -rsp "Client Secret: " s; echo; u="^[0-9a-fA-F-]{36}$"; [[ $i =~ $u && ! $s =~ $u && $s =~ ^[A-Za-z0-9._-]{32,}$ ]] || { echo "NG: 値の形が違います。何も書いていません" >&2; exit 1; }; printf "INFISICAL_UNIVERSAL_AUTH_CLIENT_ID=%s\nINFISICAL_UNIVERSAL_AUTH_CLIENT_SECRET=%s\n" "$i" "$s" > "$HOME/.infisical/identity.new" && mv "$HOME/.infisical/identity.new" "$HOME/.infisical/identity" && echo "OK: 置きました"'
   ```

   入力欄が出ないとき（ホストなど、別の端末で実行したとき）は、何も貼りません。`NG` が出たときは、何も書いていません（前の資格情報は残ります）。貼り終えたら、クリップボードを別の文字で上書きします。

   `~/.infisical/identity`（権限 600）は、上の 2 行の 1 ファイルです。`infisical-mcp.sh` がシェルとして読み込むので、ほかの行は足しません（上の 1 行は、形が違う値を書かないようにしています）。

公式 MCP（`infisical`）は、`postStartCommand` の `register-infisical-mcp.sh` が user スコープに登録します（結果は `/tmp/register-infisical-mcp.log`）。このイメージには `claude` の CLI を入れていません。登録のスクリプトの案内にある `claude` は、拡張の実体（`~/.vscode-server/extensions/anthropic.claude-code-*/resources/native-binary/claude` の新しい方）に読み替えます。登録に入るのは起動スクリプトの場所だけで、資格情報は起動のときに読みます。使えるツールは `list-secrets` だけで、値は伏せ字になります。伏せ字は境界ではありません（上の「守ること」）。

資格情報が無い間は、MCP は起動に失敗します。理由は、標準エラーの先頭の「[原因: …]」で分かります。やめるときは、Infisical の画面でマシン ID の Client Secret を失効させ、`~/.infisical/identity` を消します。

## 開発環境の gcloud

本人のログインは置きません。本人の権限は Secret Manager の `database-url-alloydb` を読めるからです。代わりに、閲覧専用のサービスアカウント `mixsim-viewer` の短期トークンを、ホストで発行してコンテナに書きます。コンテナの gcloud は、環境変数 `CLOUDSDK_AUTH_ACCESS_TOKEN_FILE` のファイルのトークンだけを使います。

- サービスアカウントの役割は、`roles/run.viewer`・`roles/logging.viewer`・`roles/serviceusage.serviceUsageConsumer` です。本人には、このサービスアカウントへの `roles/iam.serviceAccountTokenCreator` を付けます。
- `logging.viewer` は、プロジェクトのログを広く読めます。`run.viewer` は、サービスの設定を読めます。直接書いた環境変数の値も見えるので、秘密は Secret の参照で渡します。

発行して置く（ホストで。約 1 時間で切れるので、切れたらもう一度）:

```bash
env -u CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT -u CLOUDSDK_AUTH_ACCESS_TOKEN_FILE gcloud auth print-access-token \
  --impersonate-service-account=mixsim-viewer@<PROJECT_ID>.iam.gserviceaccount.com --project=<PROJECT_ID> --billing-project=<PROJECT_ID> --no-log-http --verbosity=error |
  docker exec -i -u vscode mixsim-devcontainer sh -c 'umask 077; f="${CLOUDSDK_AUTH_ACCESS_TOKEN_FILE:?コンテナを再ビルドしてから実行する}"; mkdir -p "$(dirname "$f")" && cat > "$f.new" && [ -s "$f.new" ] && mv "$f.new" "$f" && echo "OK: 置きました" || { rm -f "$f.new"; echo "NG: 置けませんでした（前のトークンは残ります）" >&2; exit 1; }'
```

`--no-log-http` は、ホストの gcloud が通信の記録（`core/log_http`）を有効にしていても、発行したトークンを画面に出さないために付けています（付けないと、記録に出ます）。発行に失敗したときは、`ERROR:` に続けて `NG` が出て、前のトークンは残ります。コンテナの中では、`--project=<PROJECT_ID>` を付けて読みます。トークンの中身は表示しません（`gcloud auth print-access-token` を、コンテナの中で実行しません）。書き込みは、ホストで本人が行います。やめるときは、コンテナの端末で `rm -f "$CLOUDSDK_AUTH_ACCESS_TOKEN_FILE"` を実行します（トークンは約 1 時間で切れます）。

## 開発環境の GitHub CLI（gh）

1. 細粒度トークンを作ります（<https://github.com/settings/personal-access-tokens/new>）。Repository access は、このリポジトリだけです。Repository permissions は `Actions` を Read-only にします（`Metadata` は自動で Read-only）。期限は 90 日です。ほかの権限は付けません。
2. 開発コンテナの端末（VS Code の端末。vscode ユーザー）で、次の 1 行を実行します。「GitHub token:」の入力欄が出てから、GitHub の画面でトークンをコピーして 1 回貼り、Enter を押します（入力は表示されません）。トークンはチャットに貼りません。

   ```bash
   bash -c 'cd /workspaces/MixSim || exit 1; read -rsp "GitHub token: " t; echo; [[ $t =~ ^github_pat_[A-Za-z0-9_]{20,}$ ]] || { echo "NG: github_pat_ で始まる細粒度トークンではありません。登録していません" >&2; exit 1; }; printf "%s\n" "$t" | gh auth login --with-token && gh auth status'
   ```

   `gh auth status` に「Logged in」が出れば登録できています。これは、トークンが有効なことだけを示します。Repository access と権限は、発行の画面で確かめます（公開リポジトリの読み取りは、権限が足りなくても通るので、`gh run list` が読めても確認になりません）。入力欄が出ないとき（ホストなど、別の端末で実行したとき）は、何も貼りません。貼り終えたら、クリップボードを別の文字で上書きします。

   **`gh auth login --with-token` だけを実行しないでください。** 端末は貼った文字を画面に出すので、トークンがそのまま表示されます（上の 1 行は、入力を表示しない欄で受け、gh の標準入力に渡します）。

使うのは `gh run list` や `gh run view` などの読み取りです。期限が切れると 401 になります。PR の作成、ワークフローの起動、設定の変更は、ホストの gh かブラウザーで行います。やめるとき、または漏れたかもしれないときは、GitHub の画面でトークンを削除します（失効はこれだけです。`gh auth logout` は、コンテナの中の保存を消すだけです）。

VS Code の Dev Containers は、ホストの Git の認証情報ヘルパーと SSH エージェントをコンテナから使えるようにします（[公式の説明](https://code.visualstudio.com/remote/advancedcontainers/sharing-git-credentials)）。そのときは、このトークンの権限とは別に、ホストの認証情報で書き込める経路が残ります。この環境で実際に受け渡されるかは未確認です。

## 開発環境のブラウザー確認（Playwright MCP）

`postStartCommand` の `register-playwright-mcp.sh` が、user スコープに `playwright`（`@playwright/mcp@0.0.83 --headless --browser chromium --isolated`）を登録します（結果は `/tmp/register-playwright-mcp.log`）。Chromium は、`postCreateCommand` の `install-playwright.sh` が取得して起動を確かめます。

- 画面は、`scripts/dev.sh` を起動して `http://localhost:3600` で開きます。
- 開くのは手元の画面だけにします（運用で守ります）。コンテナのブラウザーは外にも、ホストの `127.0.0.1` のサーバーにも届きます。画面の内容は、エージェントにとって信頼できない入力です。
- スクリーンショットは `.playwright-mcp/` に出ます（Git の管理外）。
- 版を上げるときは、`register-playwright-mcp.sh` の MCP の版、`install-playwright.sh` の `PLAYWRIGHT_VERSION`（MCP が依存する版）、`Dockerfile` のライブラリーの一覧をそろえます。登録は残るので（スクリプトは、同じ名前が登録済みなら何もしません）、古い登録を消してから登録し直します。リポジトリのルートで次を実行します。

  ```bash
  c="$(ls -d "$HOME"/.vscode-server/extensions/anthropic.claude-code-*/resources/native-binary/claude | sort -V | tail -n 1)" && "$c" mcp remove playwright -s user && bash .devcontainer/register-playwright-mcp.sh
  ```

## 限界

- このリポジトリには、gcloud・gh・infisical の呼び出しを検査するフックや権限ルールがありません（`.claude/settings.json` は空）。制御は、渡す資格情報の権限だけです。
- コンテナの中のプロセス（拡張機能や、`npx` で取る MCP を含む）は、置いた資格情報を読めます。ボリュームは、ホストで Docker を使える人からも読めます。
- MCP は版を固定していますが、その依存までは固定していません。gcloud・gh・psql は、ビルドした時点の apt の版です。
- Infisical CLI は arm64 のハッシュだけを固定しているので、ほかのアーキテクチャではビルドが失敗します。
- ワークスペースは書き込めます。`.env` は読めます。開発用の DB にも届きます。AI のキーなどの `.env` の値は、環境変数にも入ります（`docker-compose.yml` の `dev`）。読み取り専用にしている範囲と残る経路は、`docker-compose.yml` のコメントにあります。

## DocuNavi との違い

| 項目 | MixSim | 理由 |
|---|---|---|
| gcloud の認証 | 本人のログインを置かず、閲覧専用の短期トークン（DocuNavi の「ログインを持たせない方式」） | 本人の権限で、本番の DB の接続文字列（`database-url-alloydb`）を読めるため |
| 利用者の Infisical ログイン | 置かない。再ビルドで残すスクリプトも無い | ログインが、本人の Infisical のプロジェクトすべてに届くため |
| Docker | CLI もソケットもプロキシも無い | プロキシは OrbStack の全コンテナの一覧とログが見え、権限が広がるため |
| GitHub MCP（Actions の起動） | 無い | 本番の DB を扱うワークフローを起動できるため |
| Go・Node | `devcontainer.json` の features（版を固定） | 版を `scripts/check-versions.sh` で確かめるため。Python は、この構成では使わない |
| Claude Code の CLI と root のガード | 無い | VS Code の拡張を使う |
| MCP の登録 | `playwright` もスクリプトで登録する | DocuNavi は登録済みで、登録のスクリプトが無いため |
| ウィンドウを閉じたとき・拡張機能 | これまでのまま | この変更の対象外 |
