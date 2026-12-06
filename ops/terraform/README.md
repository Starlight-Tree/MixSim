# ops/terraform（本番の Google Cloud をコードで管理する）

MixSim の本番の Google Cloud を、Terraform で管理します。Terraform は 1.17.2、Google プロバイダーは 8.12.0 に固定しています（`versions.tf`）。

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
- 鍵ファイルや長期のトークンは使いません。`TF_LOG` は、ログに利用者のアカウントや通信の内容が出るため、設定しません。

## 守っていること

- 秘密は、コード・状態・コミットに入れません。入れ物と権限だけを管理します。
- `deletion_policy = "PREVENT"` と `prevent_destroy` で、誤った削除を止めます。
- 取り込みの `plan` に差分が出たときは、`apply` せずに、コードの側を本番に合わせます。
