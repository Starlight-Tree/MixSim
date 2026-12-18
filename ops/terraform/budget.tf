# 通知だけの予算（超えても利用は止まらない）。月額は変数 budget_amount_jpy で決める（既定は ¥2,000）。
# 対象はプロジェクト全体なので、同じプロジェクトにある StoreChat の費用も入る。
# Cloud Run を止めるスペンドキャップ portfolio-run-cap は、ここでは管理しない（versions.tf）。取り込みもしない。
resource "google_billing_budget" "mixsim" {
  billing_account = var.billing_account_id
  display_name    = "mixsim"

  budget_filter {
    projects               = ["projects/${local.project_number}"]
    calendar_period        = "MONTH"
    credit_types_treatment = "EXCLUDE_ALL_CREDITS"
  }

  amount {
    specified_amount {
      currency_code = "JPY"
      units         = tostring(var.budget_amount_jpy)
    }
  }

  threshold_rules {
    threshold_percent = 0.5
  }
  threshold_rules {
    threshold_percent = 0.9
  }
  threshold_rules {
    threshold_percent = 1.0
  }

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}
