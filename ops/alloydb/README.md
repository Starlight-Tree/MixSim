# ops/alloydb（AlloyDB Express の作成と準備）

本番の DB（AlloyDB Express）を作り、準備する手順。API v2（Cloud Run `mixsim-api-v2`）は、
AlloyDB Auth Proxy のサイドカー経由で、`127.0.0.1:5432` に普通の PostgreSQL として繋ぐ。画面（Cloud Run `mixsim`）は DB を使わない（`docs/adr-0002-identity-platform.md`）。

| ファイル | 役割 |
|---|---|
| `create-express.sh` | Express のクラスター `mixsim-express` とインスタンス `mixsim-express-primary` を作り、DB のフラグと許可 IP をそろえる（冪等） |
| `bootstrap.sh` | DB のユーザー 2 つのパスワードを生成して Secret に入れ、接続文字列 `database-url-alloydb` の版を組み立てる（冪等） |
| `common.sh` | 上の 2 つで共通の部分（`gcloud` の呼び方と表示）。単独では流さない |
| `../terraform/` | サービスアカウント・Secret の入れ物と権限・Cloud Run・Workload Identity Federation（Express 以外の全部） |

2 つのスクリプトは、どちらも `--dry-run`（読み取りだけで、何をするかを表示する）を持つ。実行の前に、中身を読むこと。
どちらも本番に書き込む。パスワードと接続文字列は、画面・ログ・ファイルに出さない。

## Express を Terraform で作らない理由

AlloyDB Express の公式の概要（[Express の概要](https://docs.cloud.google.com/alloydb/docs/express-overview)）にある、標準版との比較表が、
Express の操作手段を Google Cloud Console・gcloud・REST API とし、標準版にある Terraform と Config Connector を挙げていない
（作り方は [Express のクラスターの作成と管理](https://docs.cloud.google.com/alloydb/docs/create-manage-express-clusters)。確かめた日: 2026-12-05）。
そのため、クラスターとインスタンスは gcloud のスクリプトで作り、Terraform は名前だけを持つ（`../terraform/alloydb_sidecar.tf`）。

Express の制限（同じ概要より）: PostgreSQL 18 だけ／ストレージは 20 GB まで（満杯で書き込み不可）／バックアップとリージョン間レプリケーションが無い／
単一ゾーンのプライマリ 1 つ／公開 IP は無く、公開 DNS で繋ぐ／`max_connections` の変更は効かない。

## 手順

順番どおりに進める。1 から 3 までは、Cloud Run を作らない（イメージと Secret の版が要るため）。

### 0. 前提

- gcloud に、本人の資格情報でログイン済み。書き込みは本人の資格情報で行う（スクリプトは、閲覧専用のサービスアカウントになりすます設定が環境にあっても、書き込みのときだけ外す）。
- `../terraform/terraform.tfvars` と `backend.hcl` がある（例は `*.example`）。Terraform の認証は、`providers.tf` の先頭のコメントのとおり。
- デモ用のメールは、`TF_VAR_demo_login_email` で渡す（[../terraform/README.md](../terraform/README.md#流し方) の「流し方」）。渡さないと、手順 6 で作る画面の `/login` に、メールの入力欄が出ない。

### 1. Express を作る

```sh
ops/alloydb/create-express.sh --dry-run   # 何をするかを見る
ops/alloydb/create-express.sh             # 数分かかる
```

API の有効化・postgres のパスワードの Secret（`alloydb-postgres-password`。Terraform の管理外）・クラスター・インスタンスを、無いものだけ作る。

### 2. Terraform で、入れ物と権限を作る

```sh
cd ops/terraform
terraform init -backend-config=backend.hcl
terraform fmt -check -recursive   # 整形
terraform validate                # 構文と参照
terraform plan                    # 下の「想定」と見比べる
terraform apply                   # 承認を得てから
```

想定（空のプロジェクト。2026-12-19 に `portfolio-apps-2026` で実測）: `45 to add, 0 to change, 0 to destroy`。違ったら、apply せずに原因を読む。
StoreChat の画面がまだ同じプロジェクトに無いときは、`storechat_web_deployed = false` で流し、StoreChat を配備したあとで `true` に戻してもう一度 apply する（ログインを許す画面に、StoreChat の URL が足される）。

- 取り込みの定義（`imports.tf`）は、2026-12-19 に `portfolio-apps-2026` へ移したときに外した。新しいプロジェクトでは、apply が API と入れ物を作る。
- Cloud Run（`mixsim`・`mixsim-api-v2`）は、`web_image_tag`・`api_v2_image_tag` が `null` のあいだは作らない（手順 6 で作る）。
- `plan` では、`google_service_account_iam_member.db_actions_github_immutable` の `member` が、`principal://…/subject/repo:Starlight-Tree@154563471/MixSim@1477830710:environment:production-db` になっていることを確かめる（名前の形の `db_actions_github` は、今のトークンに当たらないので 2026-12-19 に外した）。
- もうある資源に `plan` を流すときは、Cloud Run（`google_cloud_run_v2_service.web`・`google_cloud_run_v2_service.api_v2`）と公開の呼び出し権限・予算 `google_billing_budget.mixsim` に意図しない change が無いこと、destroy が無いことを確かめる。

apply のあと、GitHub の Settings の Variables に、次の 2 つを入れる（秘密ではない）。`terraform output` で読める。

| 変数 | 値 |
|---|---|
| `GCP_WIF_PROVIDER` | `terraform output -raw github_wif_provider` |
| `GCP_SERVICE_ACCOUNT` | `terraform output -raw github_service_account` |

### 3. DB を整える

```sh
ops/alloydb/bootstrap.sh --dry-run
ops/alloydb/bootstrap.sh     # mixsim_app・mixsim_migrator のパスワードと、database-url-alloydb の版を作る
```

続けて、GitHub Actions の `Database` workflow（environment `production-db`）で、次の順に流す。

1. `bootstrap`（`api bootstrap`）: DB `mixsim` と、ロール `mixsim_migrator`・`mixsim_app` を作り、パスワードを `bootstrap.sh` の版に合わせる。同じインスタンスのほかのロールは、`mixsim` につなげないようにする（`PUBLIC` の `CONNECT` を外す）。
2. `migrate`: 表を作り、`mixsim_app` に表と連番の権限を付ける。
3. `seed`: 空の DB に、架空のサンプルデータを入れる。

`bootstrap.sh --rotate` は、3 つの Secret を新しい版に替える。DB のパスワードは、そのあとに `bootstrap`（Actions）を流すと合う。
流すまでは、Secret と DB のパスワードが食い違う。流したあとも、古い版を読み込んだままの Cloud Run のインスタンスは、新しいインスタンスに替わるまで接続できない。

### 4. ログインの値

ログインは Identity Platform です（2026-12-06 に Better Auth から替えた。[adr-0002](../../docs/adr-0002-identity-platform.md)）。設定は [ops/identity-platform/README.md](../identity-platform/README.md) の手順で行う。
`better-auth-secret` は、もう使わない（版を入れない）。`google-client-id`・`google-client-secret` は、その手順のスクリプトが読む。

### 5. イメージを push する

Cloud Run は `linux/amd64` で動く。Apple シリコンでは `--platform linux/amd64` を付ける。置き場は、Artifact Registry の `mixsim`。

- 画面: `asia-northeast1-docker.pkg.dev/portfolio-apps-2026/mixsim/web:<タグ>`（`frontend/Dockerfile`）
- API v2: `asia-northeast1-docker.pkg.dev/portfolio-apps-2026/mixsim/api:<タグ>`（`backend/Dockerfile`）
- 予測のサービス: `asia-northeast1-docker.pkg.dev/portfolio-apps-2026/mixsim/predictor:<タグ>`（`predictor/Dockerfile`）

サイドカーのイメージ `alloydb-auth-proxy:1.18.0` は、取り込み済み。消えたときだけ、取り込み直す。

```sh
docker pull --platform linux/amd64 gcr.io/alloydb-connectors/alloydb-auth-proxy:1.18.0
docker tag gcr.io/alloydb-connectors/alloydb-auth-proxy:1.18.0 asia-northeast1-docker.pkg.dev/portfolio-apps-2026/mixsim/alloydb-auth-proxy:1.18.0
docker push asia-northeast1-docker.pkg.dev/portfolio-apps-2026/mixsim/alloydb-auth-proxy:1.18.0
```

### 6. Cloud Run を作る

`terraform.tfvars` に、push したタグを入れる。

```hcl
web_image_tag       = "<web のタグ>"
api_v2_image_tag    = "<api のタグ>"
predictor_image_tag = "<predictor のタグ>"
```

`terraform plan` が `6 to add`（Cloud Run 3・呼び出しの権限 3。予測のサービスを呼べるのは API だけ）になることと、サイドカーの設定（`startup_probe`・`depends_on`・`args`）が、検証済みの定義（コンテナ 2 つ・`--address=0.0.0.0`・TCP 5432 の起動確認）と同じであることを確かめてから、承認を得て apply する。
Secret の版（`database-url-alloydb`・`gemini-api-key`・`anthropic-api-key`・`material-register-emails`）が無いと、作成が失敗する。

### 7. 確かめる

- 画面: `https://mixsim-475891118498.asia-northeast1.run.app/login`・`/privacy` が 200。
- API v2: `https://mixsim-api-v2-475891118498.asia-northeast1.run.app/health` が 200。
- 予測のサービス: URL を直接呼ぶと 403（`curl -s -o /dev/null -w '%{http_code}\n' -X POST "$(gcloud run services describe mixsim-predictor --region=asia-northeast1 --format='value(status.url)')/predict"`）。画面のチャットの予測は返る。
- 止まっていた DB の再開は約 20 秒かかりうる。最初の 1 回だけ遅いのは、想定のうち。

以後の配備は、イメージだけを替える。コンテナが 2 つあるので、`--container` で、アプリ側を指す
（コンテナごとでないフラグ（`--region` など）は、`--container` より前に書く）。設定のフラグは付けない（次の apply が戻そうとする）。

```sh
gcloud run deploy mixsim --region=asia-northeast1 --container=web --image=asia-northeast1-docker.pkg.dev/portfolio-apps-2026/mixsim/web:<タグ>
gcloud run deploy mixsim-api-v2 --region=asia-northeast1 --container=api --image=asia-northeast1-docker.pkg.dev/portfolio-apps-2026/mixsim/api:<タグ>
gcloud run deploy mixsim-predictor --region=asia-northeast1 --image=asia-northeast1-docker.pkg.dev/portfolio-apps-2026/mixsim/predictor:<タグ>
```

## StoreChat の変更の写し（Datastream）の設定

StoreChat は、同じクラスターの DB `storechat_source` の変更を、Datastream で BigQuery に写す（StoreChat の ADR-0047）。インスタンスに要る次の 2 つは、`create-express.sh` が、足りないときだけ足す（今ある値は残す）。承認を得てから、先に `--dry-run` で見る。

| 設定 | 値 |
|---|---|
| DB のフラグ | `alloydb.logical_decoding=on`・`idle_replication_slot_timeout=172800`（2 日） |
| 公開 DNS で直接つなげる IP | Datastream の東京の 5 つ |

- `alloydb.logical_decoding` が変わると DB が再起動する（その間は MixSim も使えない）。
- `idle_replication_slot_timeout` は、読まれないスロットを無効にする。無いと、変更の記録がたまり続けてディスクが埋まり、MixSim も書けなくなる。
- この IP は Datastream の利用者で共通で、許可すると、そこからパスワードでつなげるようになる。DB の利用者のパスワードは、生成した長い値のままにする。

## 戻し方

- **配備を 1 つ前に戻す**: `gcloud run services update-traffic mixsim --to-revisions=<前のリビジョン>=100 --region=asia-northeast1`（`mixsim-api-v2` も同じ）。
- **Cloud Run を消す**: Terraform の `prevent_destroy` と `deletion_protection` が止める。承認を得て、その 2 つを外す差分を作ってから消す。
- **Express を消す**（Express にはバックアップが無い。消すとデータは戻らない。今は架空のサンプルデータだけ）:
  ```sh
  gcloud beta alloydb instances delete mixsim-express-primary --cluster=mixsim-express --region=asia-northeast1
  gcloud beta alloydb clusters delete mixsim-express --region=asia-northeast1
  ```
  消したあとに作り直すなら、`create-express.sh` から。Secret `alloydb-postgres-password` は残る（作り直しでは、その値を使う）。

## パスワードを失ったとき（postgres）

クラスターがあるのに Secret `alloydb-postgres-password` に版が無いと、`create-express.sh` は止まる。新しいパスワードを、DB と Secret の両方に入れる。

```sh
PW="$(openssl rand -base64 24 | tr -d '/+=\n')Aa1-"
gcloud beta alloydb users set-password postgres --cluster=mixsim-express --region=asia-northeast1 --password="$PW"
printf '%s' "$PW" | gcloud secrets versions add alloydb-postgres-password --data-file=-
unset PW
```

`--password` は引数で渡すので、同じ端末の他の利用者に、流している間は見える。
