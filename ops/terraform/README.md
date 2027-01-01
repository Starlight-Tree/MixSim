# ops/terraform（本番の Google Cloud をコードで管理する）

MixSim の本番の Google Cloud を、Terraform で管理します。Terraform は 1.17.2、Google プロバイダーは 8.12.0 に固定しています（`versions.tf`）。

なぜこの形にしたか（何を管理し、何を管理しないか、なぜ手元でだけ流すか）は、[adr-0003](../../docs/adr-0003-terraform.md) にあります。

## 資源の関係

```mermaid
flowchart LR
    subgraph TF["Terraform が管理"]
        WEB["Cloud Run mixsim<br/>（サービスアカウント mixsim-web）"]
        API["Cloud Run mixsim-api-v2<br/>（サービスアカウント mixsim-api）"]
        PRE["Cloud Run mixsim-predictor<br/>（サービスアカウント mixsim-predictor。権限なし）"]
        AR[("Artifact Registry<br/>イメージの置き場")]
        SEC["Secret Manager<br/>入れ物と読む権限"]
        IDP["Identity Platform<br/>と Web 用の API キー"]
        WIF["Workload Identity Federation"]
        DBA["サービスアカウント<br/>mixsim-db-actions"]
        BUD["予算の通知"]
    end
    subgraph OUT["Terraform の外"]
        DB[("AlloyDB Express<br/>ops/alloydb/create-express.sh")]
        VER["Secret の値（版）<br/>ops/alloydb/bootstrap.sh"]
        DEP["gcloud run deploy<br/>イメージの配備"]
        GHA["GitHub Actions<br/>environment production-db"]
    end
    AR -->|"イメージ"| WEB
    AR -->|"イメージ"| API
    AR -->|"イメージ"| PRE
    API -->|"roles/run.invoker（ID トークン）"| PRE
    SEC -->|"database-url-alloydb・anthropic-api-key・gemini-api-key・material-register-emails"| API
    WEB -->|"セッション Cookie を作る権限"| IDP
    API -->|"roles/alloydb.client（Auth Proxy）"| DB
    GHA -->|"OIDC（鍵なし）"| WIF
    WIF -->|"なりすまし"| DBA
    DBA -->|"roles/alloydb.client とパスワードの Secret"| DB
    VER -.->|"値を入れる"| SEC
    DEP -.->|"イメージを替える"| WEB
    DEP -.->|"イメージを替える"| API
    DEP -.->|"イメージを替える"| PRE
```

右の枠は、Terraform の外にあるもの（スクリプトと手作業）です。矢印は、権限・参照・作業の向きを表します。

## 管理しているもの

| ファイル | 内容 |
|---|---|
| `apis.tf` | 有効にする API |
| `service_account.tf`・`project_iam.tf` | 画面（`mixsim-web`。Cloud Run のサービス名は `mixsim`）・API・GitHub Actions のサービスアカウントと、プロジェクトの役割 |
| `cloud_run_web.tf`・`cloud_run_api_v2.tf` | Cloud Run の画面と API v2（環境変数・Secret の参照・公開の設定） |
| `cloud_run_predictor.tf` | Cloud Run の予測のサービスと、そのサービスアカウント・呼び出しの権限（[adr-0004](../../docs/adr-0004-prediction-service.md)） |
| `identity_platform.tf` | ログインの設定（Google・メールとパスワード）・Web 用の API キー・セッション Cookie を作る権限 |
| `secret.tf`・`secret_alloydb.tf` | Secret の入れ物と、読む権限（値は入れない） |
| `alloydb_sidecar.tf` | AlloyDB へ繋ぐための役割と名前 |
| `workload_identity.tf` | GitHub Actions が、鍵ファイルなしで Google Cloud に入るための設定（OIDC） |
| `artifact_registry.tf`・`budget.tf` | イメージの置き場と、月額の予算の通知 |

## 管理しないもの

Secret の値、AlloyDB のクラスター（[../alloydb/](../alloydb/README.md)）、ログインの Google 設定とデモ用の利用者（[../identity-platform/](../identity-platform/README.md)）、イメージの配備（`gcloud run deploy`）、請求先のひも付けと Cloudflare。理由は [adr-0003](../../docs/adr-0003-terraform.md) にあります。

## 流し方

```sh
cp backend.hcl.example backend.hcl         # 状態を置くバケット名を入れる（コミットしない）
cp terraform.tfvars.example terraform.tfvars  # プロジェクトの ID などを入れる（コミットしない）

export GOOGLE_OAUTH_ACCESS_TOKEN="$(gcloud auth print-access-token)"  # 短時間のトークンを、実行のときだけ渡す
export TF_VAR_demo_login_email="admin@example.com"  # デモ用のメール（公開の値）。渡さないと、/login にメールの入力欄が出ない
terraform init -backend-config=backend.hcl
terraform plan
terraform apply
```

- 状態は GCS のバケットに置きます（`prefix = "prod"`）。
- `apply` は本番への書き込みです。CI からは流さず、手元で `plan` の差分を読んでから行います。
- `terraform output` は、GitHub Actions の変数（`GCP_WIF_PROVIDER`・`GCP_SERVICE_ACCOUNT`）に入れる値を出します。
- 鍵ファイルや長期のトークンは使いません。`TF_LOG` は、ログに利用者のアカウントや通信の内容が出るため、設定しません。

## 今の状態を見る

認証なしで見る人は、このディレクトリの `.tf` を読んでください（本番の設定そのものです）。権限のある人は、次のコマンドで本番との一致を確かめられます（読み取りだけ）。

```sh
terraform state list                                       # 管理中の資源の一覧
terraform state show 'google_cloud_run_v2_service.web[0]'  # 1 つの資源の中身
terraform plan                                             # コードと本番の差分（No changes なら一致）
```

- `state show` は値をそのまま表示します（Web 用の API キー、デモ用のメールなど）。画面の共有や貼り付けに気をつけてください。
- `plan` は、予算の月額を `terraform.tfvars` の `budget_amount_jpy` で決めます。省くと既定の 2000 円になり、今の額が違えば差分が出ます。
