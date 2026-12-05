# ops/alloydb（AlloyDB Express の作成と準備）

本番の DB を、Prisma Postgres から AlloyDB Express に移すための手順。画面（Cloud Run `mixsim-web`）と API v2（Cloud Run `mixsim-api-v2`）は、
AlloyDB Auth Proxy のサイドカー経由で、`127.0.0.1:5432` に普通の PostgreSQL として繋ぐ。
今の本番（Worker `mixsim`・Cloud Run `mixsim-api`・Prisma）は、切り替えまで一切変えない。ここの手順は、別の名前の資源を足すだけ。

| ファイル | 役割 |
|---|---|
| `create-express.sh` | Express のクラスター `mixsim-express` とインスタンス `mixsim-express-primary` を作る（冪等） |
| `bootstrap.sh` | DB のユーザー 2 つのパスワードを生成して Secret に入れ、接続文字列 `database-url-alloydb` の版を組み立てる（冪等） |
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

### 1. Express を作る

```sh
ops/alloydb/create-express.sh --dry-run   # 何をするかを見る
ops/alloydb/create-express.sh             # 数分かかる
```

API の有効化・postgres のパスワードの Secret（`alloydb-postgres-password`。Terraform の管理外）・クラスター・インスタンスを、無いものだけ作る。
2026-12-05 の時点では、検証で 4 つとも作成済みで、`--dry-run` は「何も作らない」と出る。

### 2. Terraform で、入れ物と権限を作る

```sh
cd ops/terraform
terraform init -backend-config=backend.hcl
terraform validate
terraform plan      # 下の「想定」と見比べる
terraform apply     # 承認を得てから
```

想定: `6 to import, 24 to add, 0 to change, 0 to destroy`（terraform が無い環境で、定義から数えた値。違ったら、apply せずに原因を読む）。

- import の 6: すでに有効な API 4 つ（`alloydb`・`cloudresourcemanager`・`iam`・`iamcredentials`）と、作成済みの Secret `google-client-id`・`google-client-secret`（`imports.tf`）。
- add の 24: API `sts` ・サービスアカウント 2（`mixsim-web`・`mixsim-db-actions`）・プロジェクトの役割 6・Secret の入れ物 4・Secret の読む権限 8・Workload Identity Federation 3。
- Cloud Run（`mixsim-web`・`mixsim-api-v2`）は、`web_image_tag`・`api_v2_image_tag` が `null` のあいだは作らない（手順 6 で作る）。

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

1. `bootstrap`（`api bootstrap`）: DB `mixsim` と、ロール `mixsim_migrator`・`mixsim_app` を作り、パスワードを `bootstrap.sh` の版に合わせる。
2. `migrate`: 表を作り、`mixsim_app` に表と連番の権限を付ける。
3. `seed`: 空の DB に、架空のサンプルデータを入れる。

`bootstrap.sh --rotate` は、3 つの Secret を新しい版に替える。DB のパスワードは、そのあとに `bootstrap`（Actions）を流すと合う。
流すまでは、Secret と DB のパスワードが食い違う。流したあとも、古い版を読み込んだままの Cloud Run のインスタンスは、新しいインスタンスに替わるまで接続できない。

### 4. ログインの値

- `better-auth-secret`: 版が無いので、入れる（値は表示されない）。
  ```sh
  openssl rand -base64 32 | gcloud secrets versions add better-auth-secret --data-file=-
  ```
- `google-client-id`・`google-client-secret`: 版は作成済み。
- Google の OAuth クライアントに、承認済みのリダイレクト URI を足す（Console の操作）:
  `https://mixsim-web-927523822591.asia-northeast1.run.app/api/auth/callback/google`

### 5. イメージを push する

Cloud Run は `linux/amd64` で動く。Apple シリコンでは `--platform linux/amd64` を付ける。置き場は、今の API と同じ `mixsim`。

- 画面: `asia-northeast1-docker.pkg.dev/mixsim-app/mixsim/web:<タグ>`（`frontend/Dockerfile`）
- API v2: `asia-northeast1-docker.pkg.dev/mixsim-app/mixsim/api:<タグ>`（`backend/Dockerfile`）

サイドカーのイメージ `alloydb-auth-proxy:1.18.0` は、取り込み済み。消えたときだけ、取り込み直す。

```sh
docker pull --platform linux/amd64 gcr.io/alloydb-connectors/alloydb-auth-proxy:1.18.0
docker tag gcr.io/alloydb-connectors/alloydb-auth-proxy:1.18.0 asia-northeast1-docker.pkg.dev/mixsim-app/mixsim/alloydb-auth-proxy:1.18.0
docker push asia-northeast1-docker.pkg.dev/mixsim-app/mixsim/alloydb-auth-proxy:1.18.0
```

### 6. Cloud Run を作る

`terraform.tfvars` に、push したタグを入れる。

```hcl
web_image_tag    = "<web のタグ>"
api_v2_image_tag = "<api のタグ>"
```

`terraform plan` が `4 to add`（Cloud Run 2・公開の呼び出し権限 2）になることを確かめてから、承認を得て apply する。
Secret の版（`database-url-alloydb`・`better-auth-secret`・`google-client-id`・`google-client-secret`・`gemini-api-key`）が無いと、作成が失敗する。

### 7. 確かめる

- 画面: `https://mixsim-web-927523822591.asia-northeast1.run.app/login`・`/privacy` が 200。
- API v2: `https://mixsim-api-v2-927523822591.asia-northeast1.run.app/health` が 200。
- 止まっていた DB の再開は約 20 秒かかりうる。最初の 1 回だけ遅いのは、想定のうち。

以後の配備は、イメージだけを替える。コンテナが 2 つあるので、`--container` で、アプリ側を指す
（コンテナごとでないフラグ（`--region` など）は、`--container` より前に書く）。設定のフラグは付けない（次の apply が戻そうとする）。

```sh
gcloud run deploy mixsim-web --region=asia-northeast1 --container=web --image=asia-northeast1-docker.pkg.dev/mixsim-app/mixsim/web:<タグ>
gcloud run deploy mixsim-api-v2 --region=asia-northeast1 --container=api --image=asia-northeast1-docker.pkg.dev/mixsim-app/mixsim/api:<タグ>
```

## 戻し方

- **切り替えの前**: 今の本番は変えていないので、戻す操作は要らない。新しい資源を使わないだけ。
- **配備を 1 つ前に戻す**: `gcloud run services update-traffic mixsim-web --to-revisions=<前のリビジョン>=100 --region=asia-northeast1`（`mixsim-api-v2` も同じ）。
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

## Terraform の変更を確かめる（apply の前）

`../terraform/` の変更は、`terraform validate` と `plan` を流していない（流せない環境で書いた）。apply の前に、次を流す。

1. `terraform fmt -check -recursive`（整形）。
2. `terraform init -backend-config=backend.hcl` → `terraform validate`（構文と参照）。
3. `terraform plan`: 想定は上の 2 のとおり。次を確かめる。
   - `google_cloud_run_v2_service.api`（今の API）・`google_cloud_run_v2_service_iam_member.api_public`・予算 `google_billing_budget.mixsim` に、change が無い。
   - 古い資源に destroy が無い。
   - `google_service_account_iam_member.db_actions_github` の `member` が、`principal://…/subject/repo:Starlight-Tree/MixSim:environment:production-db` になっている。
4. Cloud Run を作る plan（手順 6）では、サイドカーの設定（`startup_probe`・`depends_on`・`args`）が、検証済みの定義
   （コンテナ 2 つ・`--address=0.0.0.0`・TCP 5432 の起動確認）と同じであることを見る。
