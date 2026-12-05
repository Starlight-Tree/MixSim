# プロジェクトの役割。AlloyDB へ繋ぐ分だけ付ける。
# - roles/alloydb.client: Auth Proxy（Cloud Run のサイドカー・GitHub Actions のプロキシ）が AlloyDB に接続する。
# - roles/serviceusage.serviceUsageConsumer: Auth Proxy が、プロジェクトの AlloyDB の API を呼ぶ。
# 付ける先は、画面（mixsim-web）・API（mixsim-api。今の API と API v2 が使う）・DB 作業（mixsim-db-actions）。
# Secret を読む権限は、ここではなく Secret ごとに付ける（secret.tf・secret_alloydb.tf）。
locals {
  alloydb_client_roles = toset([
    "roles/alloydb.client",
    "roles/serviceusage.serviceUsageConsumer",
  ])
}

# _iam_member は、1 つの組だけを管理する型（プロジェクトのほかの付与は消さない）。
resource "google_project_iam_member" "web" {
  for_each = local.alloydb_client_roles

  project = local.project_id
  role    = each.key
  member  = google_service_account.web.member

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.gcp]
}

resource "google_project_iam_member" "api" {
  for_each = local.alloydb_client_roles

  project = local.project_id
  role    = each.key
  member  = google_service_account.api.member

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.gcp]
}

resource "google_project_iam_member" "db_actions" {
  for_each = local.alloydb_client_roles

  project = local.project_id
  role    = each.key
  member  = google_service_account.db_actions.member

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.gcp]
}
