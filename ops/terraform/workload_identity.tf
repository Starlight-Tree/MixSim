# GitHub Actions（.github/workflows/db.yml）が、鍵なしで Google Cloud に入るための Workload Identity Federation。
# GitHub の OIDC トークンを Google のトークンに替え、サービスアカウント mixsim-db-actions になりすます。
# 入れるのは、リポジトリ Starlight-Tree/MixSim の environment production-db のジョブだけ。
# environment の承認者と「main だけ」の設定は GitHub 側にある（ここでは守れない。db.yml のコメント）。
#
# Actions には、次の 2 つを変数（vars.GCP_WIF_PROVIDER・vars.GCP_SERVICE_ACCOUNT）で渡す。値は outputs.tf で読める。
locals {
  github_repository  = "Starlight-Tree/MixSim"
  github_environment = "production-db"
}

resource "google_iam_workload_identity_pool" "github" {
  workload_identity_pool_id = "github"
  display_name              = "GitHub Actions"
  description               = "GitHub Actions の OIDC トークンを受ける"

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.gcp]
}

resource "google_iam_workload_identity_pool_provider" "github" {
  workload_identity_pool_id          = google_iam_workload_identity_pool.github.workload_identity_pool_id
  workload_identity_pool_provider_id = "mixsim-github"
  display_name                       = "MixSim (GitHub)"

  # 条件に合わないトークンは、プールに入れない（トークンの交換が拒否される）。
  attribute_condition = "assertion.repository == '${local.github_repository}' && assertion.environment == '${local.github_environment}'"

  attribute_mapping = {
    # sub は repo:<リポジトリ>:environment:<environment>（environment を指定したジョブのとき）
    "google.subject"        = "assertion.sub"
    "attribute.repository"  = "assertion.repository"
    "attribute.environment" = "assertion.environment"
  }

  oidc {
    issuer_uri = "https://token.actions.githubusercontent.com"
  }

  lifecycle {
    prevent_destroy = true
  }
}

# mixsim-db-actions になりすませるのは、その主体（リポジトリと environment が決まった 1 つの sub）だけ。
resource "google_service_account_iam_member" "db_actions_github" {
  service_account_id = google_service_account.db_actions.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "principal://iam.googleapis.com/${google_iam_workload_identity_pool.github.name}/subject/repo:${local.github_repository}:environment:${local.github_environment}"

  lifecycle {
    prevent_destroy = true
  }
}
