locals {
  project_id     = var.project_id
  project_number = "927523822591"
  region         = "asia-northeast1"
  # 公開 URL（GCP 集約後）。
  # Cloud Run の決まった形（サービス名・プロジェクト番号・リージョン）で、サービスを作る前から分かる。
  # web と API v2 が互いの URL を env に持つので、サービスの属性ではなく、ここで組み立てる（循環を避ける）。
  web_run_origin    = "https://mixsim-web-${local.project_number}.${local.region}.run.app"
  api_v2_run_origin = "https://mixsim-api-v2-${local.project_number}.${local.region}.run.app"

  # Identity Platform のセッション Cookie の署名の公開鍵（kid → X.509 証明書）を配る、Google の URL。API v2 が検証に使う（backend/internal/auth）。
  session_cookie_keys_url = "https://www.googleapis.com/identitytoolkit/v3/relyingparty/publicKeys"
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

variable "budget_amount_jpy" {
  description = "予算 mixsim の月額（円）。値は呼び出し側（terraform.tfvars）で決める。未指定なら、今までの 1000"
  type        = number
  default     = 1000

  validation {
    condition     = var.budget_amount_jpy >= 1 && var.budget_amount_jpy == floor(var.budget_amount_jpy)
    error_message = "月額は 1 以上の整数（円）で渡す。"
  }
}

variable "demo_login_email" {
  description = "クイックログイン（デモ用の共有アカウント）のメールアドレス。公開してよい値。呼び出し側で渡す（TF_VAR_demo_login_email）。null のあいだは、画面にボタンが出ず、サーバーもメールでのログインを通さない"
  type        = string
  default     = null
}

variable "demo_login_password" {
  description = "クイックログインのパスワード。公開してよい値（職務経歴書・README にも載せる）。呼び出し側で渡す（TF_VAR_demo_login_password）。メールとそろって初めて有効になる。Cloud Run の環境変数に平文で入り、Terraform の状態にも残る"
  type        = string
  default     = null
  sensitive   = true
}

variable "web_image_tag" {
  description = "Cloud Run mixsim-web を新しく作るときだけ使うイメージのタグ（mixsim/web:<タグ>。先に build して push しておく）。null のあいだは mixsim-web を作らない。作った後は gcloud run deploy が替え、Terraform は戻さない"
  type        = string
  default     = null
}

variable "api_v2_image_tag" {
  description = "Cloud Run mixsim-api-v2 を新しく作るときだけ使うイメージのタグ（mixsim/api:<タグ>。先に push しておく）。null のあいだは mixsim-api-v2 を作らない。作った後は gcloud run deploy が替え、Terraform は戻さない"
  type        = string
  default     = null
}
