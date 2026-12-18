# GitHub Actions（.github/workflows/db.yml）が、鍵なしで Google Cloud に入るための Workload Identity Federation。
# GitHub の OIDC トークンを Google のトークンに替え、サービスアカウント mixsim-db-actions になりすます。
# 入れるのは、リポジトリ Starlight-Tree/MixSim の environment production-db のジョブだけ。
# environment の承認者と「main だけ」の設定は GitHub 側にある（ここでは守れない。db.yml のコメント）。
#
# Actions には、次の 2 つを変数（vars.GCP_WIF_PROVIDER・vars.GCP_SERVICE_ACCOUNT）で渡す。値は outputs.tf で読める。
locals {
  github_repository  = "Starlight-Tree/MixSim"
  github_environment = "production-db"
  # GitHub の OIDC トークンの sub は、持ち主とリポジトリの ID を含む、変わらない形（use_immutable_subject）。
  # `gh api repos/Starlight-Tree/MixSim/actions/oidc/customization/sub` の sub_claim_prefix に合わせる（2026-12-19 に確かめた）。
  github_subject = "repo:Starlight-Tree@154563471/MixSim@1477830710:environment:${local.github_environment}"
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

# 上の db_actions_github は、名前の形の sub（repo:Starlight-Tree/MixSim:…）で付けていたため、今のトークンには当たらない
# （2026-12-19 に、Database の実行が iam.serviceAccounts.getAccessToken の拒否で失敗して分かった）。
# prevent_destroy を外さずに直すため、変わらない形の sub の許可を足す。古い許可を消すかは、別に決める。
resource "google_service_account_iam_member" "db_actions_github_immutable" {
  service_account_id = google_service_account.db_actions.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "principal://iam.googleapis.com/${google_iam_workload_identity_pool.github.name}/subject/${local.github_subject}"

  lifecycle {
    prevent_destroy = true
  }
}
