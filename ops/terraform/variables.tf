# プロジェクト番号は、ID から読む（プロジェクトを移しても、ここを書き換えない）。
# 新しいプロジェクトでは、最初の apply の前に Cloud Resource Manager API が無効なことがあるので、認証情報の側のプロジェクトで呼ぶ（providers.tf）。
data "google_project" "this" {
  provider   = google.credential_project
  project_id = var.project_id
}

locals {
  project_id     = var.project_id
  project_number = data.google_project.this.number
  region         = "asia-northeast1"
  # 公開 URL（GCP 集約後）。
  # Cloud Run の決まった形（サービス名・プロジェクト番号・リージョン）で、サービスを作る前から分かる。
  # web と API v2 が互いの URL を env に持つので、サービスの属性ではなく、ここで組み立てる（循環を避ける）。
  web_run_origin    = "https://mixsim-${local.project_number}.${local.region}.run.app"
  api_v2_run_origin = "https://mixsim-api-v2-${local.project_number}.${local.region}.run.app"

  # Identity Platform のセッション Cookie の署名の公開鍵（kid → X.509 証明書）を配る、Google の URL。API v2 が検証に使う（backend/internal/auth）。
  session_cookie_keys_url = "https://www.googleapis.com/identitytoolkit/v3/relyingparty/publicKeys"
}

# 下の 2 つは、リポジトリに書かない（terraform.tfvars か環境変数 TF_VAR_… で渡す。例は terraform.tfvars.example）。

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

variable "storechat_web_deployed" {
  description = "StoreChat の画面（Cloud Run storechat-web）が、同じプロジェクトにもうあるか。新しいプロジェクトで最初に作るときだけ false にする（StoreChat は MixSim の後に作るため）。StoreChat を配備したら true に戻して apply し、ログインを許す画面の URL に足す"
  type        = bool
  default     = true
}

variable "budget_amount_jpy" {
  description = "予算 mixsim の月額（円）。プロジェクト全体（StoreChat も同居）が対象。未指定なら 2000（2026-12-19 から。前のプロジェクトと同じ額）"
  type        = number
  default     = 2000

  validation {
    condition     = var.budget_amount_jpy >= 1 && var.budget_amount_jpy == floor(var.budget_amount_jpy)
    error_message = "月額は 1 以上の整数（円）で渡す。"
  }
}

variable "demo_login_email" {
  description = "デモ用の共有アカウントのメールアドレス。公開してよい値。呼び出し側で渡す（TF_VAR_demo_login_email）。null のあいだは、画面にメールの入力欄が出ず、サーバーもメールでのログインを通さない。パスワードは画面のサーバーに持たせない"
  type        = string
  default     = null
}

variable "web_image_tag" {
  description = "Cloud Run mixsim を新しく作るときだけ使うイメージのタグ（mixsim/web:<タグ>。先に build して push しておく）。null のあいだは mixsim を作らない。作った後は gcloud run deploy が替え、Terraform は戻さない"
  type        = string
  default     = null
}

variable "api_v2_image_tag" {
  description = "Cloud Run mixsim-api-v2 を新しく作るときだけ使うイメージのタグ（mixsim/api:<タグ>。先に push しておく）。null のあいだは mixsim-api-v2 を作らない。作った後は gcloud run deploy が替え、Terraform は戻さない"
  type        = string
  default     = null
}

variable "predictor_image_tag" {
  description = "Cloud Run mixsim-predictor を新しく作るときだけ使うイメージのタグ（mixsim/predictor:<タグ>。先に push しておく）。null のあいだは mixsim-predictor を作らず、API に PREDICTOR_URL を渡さない（予測は 503）。作った後は gcloud run deploy が替え、Terraform は戻さない"
  type        = string
  default     = null
}

variable "chat_provider" {
  description = "チャットの自由入力の AI の提供元。anthropic（Claude API。Secret anthropic-api-key）か gemini_api（Gemini API。Secret gemini-api-key）。戻すときは、これを gemini_api にして apply する（API の新しいリビジョンが、環境変数だけ替えて立ち上がる）"
  type        = string
  default     = "anthropic"

  validation {
    condition     = contains(["anthropic", "gemini_api"], var.chat_provider)
    error_message = "chat_provider は anthropic か gemini_api。"
  }
}

variable "anthropic_model" {
  description = "chat_provider が anthropic のときのモデル。形は英小文字・数字・. _ - だけで、-latest の別名は使えない（版が黙って変わるため）。小さいモデルから始め、評価（evals/）が通らなければ claude-sonnet-5-5 に替える"
  type        = string
  default     = "claude-haiku-5-5"

  validation {
    condition     = can(regex("^[a-z0-9][a-z0-9._-]{0,63}$", var.anthropic_model)) && !endswith(var.anthropic_model, "-latest")
    error_message = "anthropic_model は英小文字・数字・. _ - だけ（64 文字まで）で、-latest の別名は使えない。"
  }
}
