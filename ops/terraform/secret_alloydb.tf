# GCP 集約後の構成（AlloyDB・Cloud Run の web と API v2）で使う Secret の入れ物と、読む権限。
# secret.tf と同じく、版（値）は管理しない（状態ファイルに入れない）。
# 版を入れるのは、DB の 3 つ（database-url-alloydb・alloydb-migrator-password・alloydb-app-password）が ops/alloydb/bootstrap.sh、
# 画面のログインの better-auth-secret が利用者（gcloud secrets versions add）。
# google-client-id・google-client-secret は、版つきで作成済み（imports.tf で取り込む）。
# Cloud Run が最新の版を読むには、版が先に要る（cloud_run_web.tf・cloud_run_api_v2.tf は、イメージのタグを渡したときだけ作る）。
#
# Secret alloydb-postgres-password（postgres の管理用のパスワード）は、ops/alloydb/create-express.sh が作る。Terraform の管理外。
# 既存の gemini-api-key（API v2 も同じ）と、その読み取り（mixsim-api）は secret.tf にある。

# postgres://mixsim_app:<パスワード>@127.0.0.1:5432/mixsim?sslmode=disable（web と API v2 が読む）
resource "google_secret_manager_secret" "database_url_alloydb" {
  secret_id = "database-url-alloydb"

  replication {
    auto {}
  }

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}

# mixsim_migrator（migrate と seed を流す DB のユーザー）のパスワード。GitHub Actions の DB 作業が読む。
resource "google_secret_manager_secret" "alloydb_migrator_password" {
  secret_id = "alloydb-migrator-password"

  replication {
    auto {}
  }

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}

# mixsim_app（API と web が使う DB のユーザー）のパスワード。database-url-alloydb を組み立てるとき（bootstrap.sh）と、
# GitHub Actions の bootstrap 操作（ロールにこのパスワードを設定する）が読む。Cloud Run のサービスアカウントは読まない。
resource "google_secret_manager_secret" "alloydb_app_password" {
  secret_id = "alloydb-app-password"

  replication {
    auto {}
  }

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}

# 画面のログイン（Better Auth・Google）。better-auth-secret の値は利用者が入れる。
# google-client-id・google-client-secret は、作成済みの入れ物を取り込む（imports.tf）。
resource "google_secret_manager_secret" "better_auth_secret" {
  secret_id = "better-auth-secret"

  replication {
    auto {}
  }

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}

resource "google_secret_manager_secret" "google_client_id" {
  secret_id = "google-client-id"

  replication {
    auto {}
  }

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}

resource "google_secret_manager_secret" "google_client_secret" {
  secret_id = "google-client-secret"

  replication {
    auto {}
  }

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.enabled]
}

# 読む権限（secretAccessor）。必要なサービスアカウントだけ。

resource "google_secret_manager_secret_iam_member" "database_url_alloydb_web" {
  secret_id = google_secret_manager_secret.database_url_alloydb.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.web.member

  lifecycle {
    prevent_destroy = true
  }
}

# mixsim-api は、今の API と API v2 が使う。
resource "google_secret_manager_secret_iam_member" "database_url_alloydb_api" {
  secret_id = google_secret_manager_secret.database_url_alloydb.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.api.member

  lifecycle {
    prevent_destroy = true
  }
}

resource "google_secret_manager_secret_iam_member" "better_auth_secret_web" {
  secret_id = google_secret_manager_secret.better_auth_secret.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.web.member

  lifecycle {
    prevent_destroy = true
  }
}

resource "google_secret_manager_secret_iam_member" "google_client_id_web" {
  secret_id = google_secret_manager_secret.google_client_id.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.web.member

  lifecycle {
    prevent_destroy = true
  }
}

resource "google_secret_manager_secret_iam_member" "google_client_secret_web" {
  secret_id = google_secret_manager_secret.google_client_secret.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.web.member

  lifecycle {
    prevent_destroy = true
  }
}

# GitHub Actions の DB 作業（mixsim-db-actions）: migrator のパスワード（status・migrate・seed）と、
# bootstrap だけが読む 2 つ（管理用の postgres と mixsim_app のパスワード）。
resource "google_secret_manager_secret_iam_member" "alloydb_migrator_password_db_actions" {
  secret_id = google_secret_manager_secret.alloydb_migrator_password.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.db_actions.member

  lifecycle {
    prevent_destroy = true
  }
}

# alloydb-postgres-password は、先に ops/alloydb/create-express.sh で作っておく（なければ apply が失敗する）。
resource "google_secret_manager_secret_iam_member" "alloydb_postgres_password_db_actions" {
  secret_id = "alloydb-postgres-password"
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.db_actions.member

  lifecycle {
    prevent_destroy = true
  }
}

# bootstrap が、mixsim_app のロールに設定するパスワードとして読む（取り決めの 2 つに足した 1 つ。.github/workflows/db.yml が読む）。
resource "google_secret_manager_secret_iam_member" "alloydb_app_password_db_actions" {
  secret_id = google_secret_manager_secret.alloydb_app_password.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.db_actions.member

  lifecycle {
    prevent_destroy = true
  }
}
