# 通知だけの予算（月 ¥1,000。超えても利用は止まらない）。
# Cloud Run を止めるスペンドキャップ mixsim-run-cap は、ここでは管理しない（versions.tf）。取り込みもしない。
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
      units         = "1000"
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
