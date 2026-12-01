locals {
  project_id     = var.project_id
  project_number = "927523822591"
  region         = "asia-northeast1"
  web_origin     = "https://mixsim-web.wataru-apps.workers.dev"
}

# 下の 3 つは、リポジトリに書かない（terraform.tfvars か環境変数 TF_VAR_… で渡す。例は terraform.tfvars.example）。

variable "project_id" {
  description = "本番の Google Cloud のプロジェクト ID"
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{4,28}[a-z0-9]$", var.project_id))
    error_message = "プロジェクト ID（小文字・数字・ハイフンの 6〜30 文字）を渡す。"
  }
}

variable "billing_account_id" {
  description = "請求先アカウント ID（billingAccounts/ は付けない）"
  type        = string
  sensitive   = true

  validation {
    condition     = can(regex("^[0-9A-F]{6}-[0-9A-F]{6}-[0-9A-F]{6}$", var.billing_account_id))
    error_message = "XXXXXX-XXXXXX-XXXXXX の形で渡す。"
  }
}

variable "budget_id" {
  description = "予算 mixsim の ID（名前の budgets/ より後ろ）。取り込みにだけ使う"
  type        = string

  validation {
    condition     = can(regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$", var.budget_id))
    error_message = "予算の ID（UUID の形）を渡す。"
  }
}

variable "api_image_tag" {
  description = "Cloud Run を新しく作るときだけ使うイメージのタグ。作った後は gcloud run deploy が替え、Terraform は戻さない"
  type        = string
  default     = "1956f66"
}
