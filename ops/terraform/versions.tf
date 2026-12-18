# MixSim の本番の Google Cloud を管理する（プロジェクトの ID は、variables.tf の project_id で渡す）。
# apply は、取り込みも含めてクラウドへの書き込みで、このリポジトリの CI や workflow からは流さない。
#
# 管理するもの: 手順で有効にした API・API の実行用のサービスアカウント・Secret gemini-api-key・anthropic-api-key の入れ物と読む権限・
#               Artifact Registry・通知の予算。（旧 API の Cloud Run mixsim-api と Secret database-url は、2026-12-06 に削除し、ここからも外した）
#               GCP 集約で足した分: 画面（mixsim-web）と GitHub Actions（mixsim-db-actions）のサービスアカウント・
#               AlloyDB へ繋ぐプロジェクトの役割・AlloyDB と画面の Secret の入れ物と読む権限・
#               Cloud Run の mixsim と mixsim-api-v2（イメージのタグを渡したときだけ）・GitHub Actions 用の Workload Identity Federation。
#
# 管理しないもの:
# - Secret の版（DB の接続文字列）: Terraform で作ると、値が状態ファイルに入る。
# - プロジェクト・フォルダー・請求先のひも付け: 誤って消すと全部が止まる。
# - Cloud Run のスペンドキャップ portfolio-run-cap（¥1,000。StoreChat と共用。2026-12-19 に Budget API で作った）:
#   この版の google_billing_budget に spendCap が無い。Budget API か Console で扱う。
# - Google が自動で作ったサービスアカウントと、依存や既定で有効になった API。
# - イメージの中身と、API の配備（docker build → docker push → gcloud run deploy）。
# - Cloudflare: 画面の Worker は wrangler.jsonc と wrangler で配備する。
# - Prisma Postgres: 接続を Terraform で作ると、接続文字列とパスワードが状態ファイルに入る。
# - AlloyDB Express のクラスターとインスタンス: Terraform で作れない。ops/alloydb/create-express.sh で作る。
# - AlloyDB の DB・ロール: api bootstrap（GitHub Actions の DB 作業）で作る。
# - GitHub・Infisical: 資源が少なく、管理用の認証情報が別に要る。

terraform {
  required_version = "1.17.2"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "8.12.0"
    }
  }

  # 状態は GCS に置く。バケット名は backend.hcl で渡す（コミットしない。例は backend.hcl.example）。
  backend "gcs" {
    prefix = "prod"
  }
}
