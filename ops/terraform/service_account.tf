# API v2（Cloud Run mixsim-api-v2）の実行用。名前は、削除した旧 API と同じ mixsim-api。
# プロジェクトの役割は、AlloyDB へ繋ぐ分だけ（project_iam.tf）。Secret は secret.tf と secret_alloydb.tf で読む分だけ。
resource "google_service_account" "api" {
  account_id   = "mixsim-api"
  display_name = "MixSim API runtime"

  lifecycle {
    prevent_destroy = true
  }
}

# 画面（Cloud Run の mixsim）の実行用。名前は mixsim-web のまま（サービス名を mixsim に変えたときも、作り直さなかった）。
resource "google_service_account" "web" {
  account_id   = "mixsim-web"
  display_name = "MixSim web runtime"

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.gcp]
}

# GitHub Actions の DB 作業（.github/workflows/db.yml）用。GitHub から、Workload Identity Federation でなりすます
# （workload_identity.tf）。鍵は作らない。
resource "google_service_account" "db_actions" {
  account_id   = "mixsim-db-actions"
  display_name = "MixSim DB actions (GitHub)"

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.gcp]
}
