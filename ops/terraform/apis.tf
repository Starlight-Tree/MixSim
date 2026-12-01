# 手順で明示的に有効にした API だけを管理する。依存や Google の既定で有効になった API は含めない。
locals {
  enabled_apis = toset([
    "artifactregistry.googleapis.com",
    "billingbudgets.googleapis.com",
    "cloudbuild.googleapis.com",
    "run.googleapis.com",
    "secretmanager.googleapis.com",
  ])
}

resource "google_project_service" "enabled" {
  provider = google.credential_project
  for_each = local.enabled_apis

  service = each.key

  # disable_on_destroy は書かない。既定（未設定）では、Terraform から消しても API は有効のまま。
  # 取り込みの前から false と書くと、plan に change が出る。

  lifecycle {
    prevent_destroy = true
  }
}
