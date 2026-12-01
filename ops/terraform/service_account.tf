# API の実行用。プロジェクトの役割は付けない（読めるのは Secret database-url だけ。secret.tf）。
resource "google_service_account" "api" {
  account_id   = "mixsim-api"
  display_name = "MixSim API runtime"

  lifecycle {
    prevent_destroy = true
  }
}
