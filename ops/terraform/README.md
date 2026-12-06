# ops/terraform（本番の Google Cloud をコードで管理する）

MixSim の本番の Google Cloud を、Terraform で管理します。Terraform は 1.17.2、Google プロバイダーは 8.12.0 に固定しています（`versions.tf`）。

なぜこの形にしたか（何を管理し、何を管理しないか、なぜ手元でだけ流すか）は、[adr-0003](../../docs/adr-0003-terraform.md) にあります。

## 資源の関係

```mermaid
flowchart LR
    subgraph TF["Terraform が管理"]
        WEB["Cloud Run mixsim-web<br/>（サービスアカウント mixsim-web）"]
        API["Cloud Run mixsim-api-v2<br/>（サービスアカウント mixsim-api）"]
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
    SEC -->|"database-url-alloydb"| WEB
    SEC -->|"database-url-alloydb と gemini-api-key"| API
    WEB -->|"セッション Cookie を作る権限"| IDP
    WEB -->|"roles/alloydb.client（Auth Proxy）"| DB
    API -->|"roles/alloydb.client（Auth Proxy）"| DB
    GHA -->|"OIDC（鍵なし）"| WIF
    WIF -->|"なりすまし"| DBA
    DBA -->|"roles/alloydb.client とパスワードの Secret"| DB
    VER -.->|"値を入れる"| SEC
    DEP -.->|"イメージを替える"| WEB
    DEP -.->|"イメージを替える"| API
```

右の枠は、Terraform の外にあるもの（スクリプトと手作業）です。矢印は、権限・参照・作業の向きを表します。

## 管理しているもの

| ファイル | 内容 |
|---|---|
| `apis.tf` | 有効にする API |
| `service_account.tf`・`project_iam.tf` | 画面（`mixsim-web`）・API・GitHub Actions のサービスアカウントと、プロジェクトの役割 |
| `cloud_run_web.tf`・`cloud_run_api_v2.tf` | Cloud Run の画面と API v2（環境変数・Secret の参照・公開の設定） |
| `identity_platform.tf` | ログインの設定（Google・メールとパスワード）・Web 用の API キー・セッション Cookie を作る権限 |
| `secret.tf`・`secret_alloydb.tf` | Secret の入れ物と、読む権限（値は入れない） |
| `alloydb_sidecar.tf` | AlloyDB へ繋ぐための役割と名前 |
| `workload_identity.tf` | GitHub Actions が、鍵ファイルなしで Google Cloud に入るための設定（OIDC） |
| `artifact_registry.tf`・`budget.tf` | イメージの置き場と、月額の予算の通知 |
| `imports.tf` | 先に手で作った資源を、変えずに管理へ取り込む定義 |

## 管理しないもの

- **Secret の値**（DB の接続文字列など）: Terraform で作ると、値が状態ファイルに入るため。
- **AlloyDB Express のクラスター**: Terraform で作れないため、[../alloydb/](../alloydb/README.md) のスクリプトで作ります。
- **画面のログインの Google 設定と、デモ用の利用者**: [../identity-platform/](../identity-platform/README.md) のスクリプトで入れます。
- **イメージの中身と配備**: `docker build` → `docker push` → `gcloud run deploy`。Cloud Run のイメージのタグは、作るときだけ Terraform が渡し、あとは配備の側に任せます。
- プロジェクトと請求先のひも付け、Cloudflare、GitHub。理由は `versions.tf` の冒頭に書いています。

## 流し方

```sh
cp backend.hcl.example backend.hcl         # 状態を置くバケット名を入れる（コミットしない）
cp terraform.tfvars.example terraform.tfvars  # プロジェクトの ID などを入れる（コミットしない）

export GOOGLE_OAUTH_ACCESS_TOKEN="$(gcloud auth print-access-token)"  # 短時間のトークンを、実行のときだけ渡す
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
terraform state list                                  # 管理中の資源の一覧
terraform state show google_cloud_run_v2_service.web  # 1 つの資源の中身
terraform plan                                        # コードと本番の差分（No changes なら一致）
```

- `state show` は値をそのまま表示します（Web 用の API キー、デモ用のパスワードなど）。画面の共有や貼り付けに気をつけてください。
- `plan` は、予算の月額を `terraform.tfvars` の `budget_amount_jpy` で決めます。省くと既定の 1000 円に戻る差分が出ます。

## 守っていること

- 秘密は、コード・状態・コミットに入れません。入れ物と権限だけを管理します。
- `deletion_policy = "PREVENT"` と `prevent_destroy` で、誤った削除を止めます。
- 取り込みの `plan` に差分が出たときは、`apply` せずに、コードの側を本番に合わせます。
