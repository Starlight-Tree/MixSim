# 本番にある資源を、変えずに管理へ入れる。最初の plan は「12 to import, 0 to add, 0 to change, 0 to destroy」になる想定。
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
