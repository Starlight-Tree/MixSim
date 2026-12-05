# 設定（環境変数・Secret の参照・台数・CPU とメモリ・時間切れ・実行用のアカウント）は、ここで変える。
# イメージの配備は、今までどおり docker build → docker push → gcloud run deploy mixsim-api --image=… で行う。
# gcloud run deploy には、環境変数・Secret・台数などのフラグを付けない（付けると、次の apply が戻そうとする）。
#
# MATERIAL_REGISTER_EMAILS（材料を登録できる人のメールアドレス）は、env の value に書かず、
# gcloud の --update-env-vars でも入れない。値で入れると、plan の出力と状態ファイルにそのまま出る。
# 足すときは Secret にして、ここには secret_key_ref だけを書く。版（値）は Terraform で作らない。

resource "google_cloud_run_v2_service" "api" {
  name     = "mixsim-api"
  location = local.region
  ingress  = "INGRESS_TRAFFIC_ALL"

  deletion_protection = true

  template {
    service_account                  = google_service_account.api.email
    timeout                          = "30s"
    max_instance_request_concurrency = 40

    # 最小は 0（書かない）
    scaling {
      max_instance_count = 1
    }

    containers {
      # 新しく作るときだけ使う（ignore_changes）
      image = "${local.region}-docker.pkg.dev/${local.project_id}/${google_artifact_registry_repository.api.repository_id}/api:${var.api_image_tag}"

      resources {
        limits = {
          cpu    = "1"
          memory = "256Mi"
        }
        cpu_idle          = true
        startup_cpu_boost = true
      }

      # 旧 API（Better Auth の JWKS を使う旧イメージ）の値。新しいコードは AUTH_KEYS_URL・AUTH_AUDIENCE を読む（cloud_run_api_v2.tf）。削除待ち
      env {
        name  = "AUTH_ISSUER"
        value = local.web_origin
      }
      env {
        name  = "AUTH_JWKS_URL"
        value = "${local.web_origin}/api/auth/jwks"
      }
      env {
        name  = "AUTH_AUDIENCE"
        value = "mixsim"
      }
      env {
        name  = "DB_MAX_CONNS"
        value = "2"
      }
      env {
        name = "DATABASE_URL"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.database_url.secret_id
            version = "latest"
          }
        }
      }
      # チャットの自由入力（AI）。モデルと上限は既定（gemini-3.5-flash-lite・1 人 50 回・全体 300 回/日）
      env {
        name  = "CHAT_PROVIDER"
        value = "gemini_api"
      }
      env {
        name = "GEMINI_API_KEY"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.gemini_api_key.secret_id
            version = "latest"
          }
        }
      }
    }
  }

  lifecycle {
    prevent_destroy = true

    # gcloud run deploy が配備のたびに書き換える項目だけ。ほかの違いは plan に出す。
    ignore_changes = [
      # 配備に使った道具の名前と版（gcloud が入れる。gcloud を更新すると版が変わる）
      client,
      client_version,
      # 配備のたびに変わるイメージ
      template[0].containers[0].image,
      # gcloud が新しいリビジョンを作るために入れるラベル。ほかのラベルは無視しない
      template[0].labels["client.knative.dev/nonce"],
    ]
  }

  # 作るときに、Secret を読む権限が先に要る
  depends_on = [
    google_project_service.enabled,
    google_secret_manager_secret_iam_member.database_url_api,
    google_secret_manager_secret_iam_member.gemini_api_key_api,
  ]
}

# 公開（認証なしで呼べる）。読み取りは誰でも使え、登録は API の中で JWT と許可の一覧を確かめる。
resource "google_cloud_run_v2_service_iam_member" "api_public" {
  location = google_cloud_run_v2_service.api.location
  name     = google_cloud_run_v2_service.api.name
  role     = "roles/run.invoker"
  member   = "allUsers"

  lifecycle {
    prevent_destroy = true
  }
}
