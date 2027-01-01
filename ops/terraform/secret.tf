# Secret は入れ物と権限だけを管理する。版（値）は管理しない（状態ファイルに入れない）。
# 値を入れる・替えるのは、利用者が gcloud secrets versions add で行う。

# チャットの自由入力で使う Gemini API のキー（全プロジェクト共通の無料キー）。
# 入れ物は Terraform が作り、値（版）は、Cloud Run を作る前に gcloud secrets versions add で入れる。Cloud Run が最新の版を読むには、版が先に要る。
resource "google_secret_manager_secret" "gemini_api_key" {
  secret_id = "gemini-api-key"

  replication {
    auto {}
  }

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}

resource "google_secret_manager_secret_iam_member" "gemini_api_key_api" {
  secret_id = google_secret_manager_secret.gemini_api_key.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.api.member

  lifecycle {
    prevent_destroy = true
  }
}

# チャットの自由入力で使う Claude API のキー（課題用。Max プランに付く毎月の API クレジットから引かれる。月間支出上限は Console で設定する）。
# 入れ物は Terraform が作り、値（版）は、Cloud Run を作る前に利用者が端末で貼る。Cloud Run が最新の版を読むには、版が先に要る。
resource "google_secret_manager_secret" "anthropic_api_key" {
  secret_id = "anthropic-api-key"

  replication {
    auto {}
  }

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}

resource "google_secret_manager_secret_iam_member" "anthropic_api_key_api" {
  secret_id = google_secret_manager_secret.anthropic_api_key.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.api.member

  lifecycle {
    prevent_destroy = true
  }
}

# 材料と測定値を登録できる人のメール（カンマ区切り）。秘密の値ではないが、個人のメールを plan の出力と状態ファイルに出さないために、Secret に置く。
# 替えたら、API の新しいリビジョンを配備する（動いているインスタンスは、起動したときの版のまま）。
resource "google_secret_manager_secret" "material_register_emails" {
  secret_id = "material-register-emails"

  replication {
    auto {}
  }

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}

resource "google_secret_manager_secret_iam_member" "material_register_emails_api" {
  secret_id = google_secret_manager_secret.material_register_emails.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.api.member

  lifecycle {
    prevent_destroy = true
  }
}

# 入れ物は、版と一緒に gcloud で先に作った（Cloud Run が最新の版を読むには、版が先に要る）。取り込んだら、このブロックは消す。
import {
  to = google_secret_manager_secret.material_register_emails
  id = "projects/${var.project_id}/secrets/material-register-emails"
}
