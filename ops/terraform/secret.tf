# Secret は入れ物と権限だけを管理する。版（値）は管理しない（状態ファイルに入れない）。
# 値を入れる・替えるのは、利用者が gcloud secrets versions add で行う。

resource "google_secret_manager_secret" "database_url" {
  secret_id = "database-url"

  replication {
    auto {}
  }

  # この版の deletion_protection は取り込みの直後が false で、true と書くと plan に change が出る。
  # 削除は prevent_destroy と provider の deletion_policy で止める。
  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}

resource "google_secret_manager_secret_iam_member" "database_url_api" {
  secret_id = google_secret_manager_secret.database_url.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.api.member

  lifecycle {
    prevent_destroy = true
  }
}
