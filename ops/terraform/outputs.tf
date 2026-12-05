# GitHub の変数（Settings の Secrets and variables > Actions > Variables）に入れる値。秘密ではない。
# .github/workflows/db.yml が vars.GCP_WIF_PROVIDER・vars.GCP_SERVICE_ACCOUNT として読む。

output "github_wif_provider" {
  description = "vars.GCP_WIF_PROVIDER に入れる値（Workload Identity プロバイダーの名前）"
  value       = google_iam_workload_identity_pool_provider.github.name
}

output "github_service_account" {
  description = "vars.GCP_SERVICE_ACCOUNT に入れる値（GitHub Actions がなりすますサービスアカウント）"
  value       = google_service_account.db_actions.email
}
