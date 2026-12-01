# API のイメージの置き場。古いイメージの自動削除（cleanup policy）は、まだ設定していない。
resource "google_artifact_registry_repository" "api" {
  location      = local.region
  repository_id = "mixsim"
  format        = "DOCKER"

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}
