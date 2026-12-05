# 本番にある資源を、変えずに管理へ入れる。最初の plan は「to import だけで、0 to add, 0 to change, 0 to destroy」になる想定
# （下の「GCP 集約」の節を足してからは、新しい資源が to add に加わる）。
# 違いが出たら apply せず、コードの側を本番に合わせる。
# 状態に入った後は、この定義は何もしない。資源を失って作り直すときは、このファイルを外す
# （存在しない資源は取り込めず、plan が失敗する）。

import {
  for_each = local.enabled_apis
  to       = google_project_service.enabled[each.key]
  id       = "${local.project_id}/${each.key}"
}

import {
  to = google_service_account.api
  id = "projects/${local.project_id}/serviceAccounts/mixsim-api@${local.project_id}.iam.gserviceaccount.com"
}

import {
  to = google_secret_manager_secret.database_url
  id = "projects/${local.project_id}/secrets/database-url"
}

# Gemini のキーの入れ物（gcloud secrets create で作成済みであること。なければ plan が失敗する）
import {
  to = google_secret_manager_secret.gemini_api_key
  id = "projects/${local.project_id}/secrets/gemini-api-key"
}

import {
  to = google_secret_manager_secret_iam_member.database_url_api
  id = "projects/${local.project_id}/secrets/database-url roles/secretmanager.secretAccessor serviceAccount:mixsim-api@${local.project_id}.iam.gserviceaccount.com"
}

import {
  to = google_artifact_registry_repository.api
  id = "projects/${local.project_id}/locations/${local.region}/repositories/mixsim"
}

import {
  to = google_cloud_run_v2_service.api
  id = "projects/${local.project_id}/locations/${local.region}/services/mixsim-api"
}

import {
  to = google_cloud_run_v2_service_iam_member.api_public
  id = "projects/${local.project_id}/locations/${local.region}/services/mixsim-api roles/run.invoker allUsers"
}

import {
  to = google_billing_budget.mixsim
  id = "billingAccounts/${var.billing_account_id}/budgets/${var.budget_id}"
}

# GCP 集約（AlloyDB・Cloud Run の web と API v2）で足した資源のうち、すでに本番にあるもの。ほかの新しい資源（サービスアカウント・
# Workload Identity Federation・Cloud Run など）は無いので取り込まず、plan は add と出る（change と destroy は 0 の想定）。
# 存在しない資源は取り込めないので、plan が失敗したら、その import だけを外す。
locals {
  # 検証と準備で有効にした API。sts.googleapis.com は未有効なので取り込まず、apply が有効にする。
  imported_apis_gcp = toset([
    "alloydb.googleapis.com",
    "cloudresourcemanager.googleapis.com",
    "iam.googleapis.com",
    "iamcredentials.googleapis.com",
  ])
}

import {
  for_each = local.imported_apis_gcp
  to       = google_project_service.gcp[each.key]
  id       = "${local.project_id}/${each.key}"
}

# 画面のログイン（Google）の Secret。先に gcloud secrets create で、版つきで作成済み。
import {
  to = google_secret_manager_secret.google_client_id
  id = "projects/${local.project_id}/secrets/google-client-id"
}

import {
  to = google_secret_manager_secret.google_client_secret
  id = "projects/${local.project_id}/secrets/google-client-secret"
}
