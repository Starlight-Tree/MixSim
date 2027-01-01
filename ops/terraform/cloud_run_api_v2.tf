# API v2（Go）。GCP 集約後の API。DB へは AlloyDB Auth Proxy のサイドカー経由（127.0.0.1:5432）で繋ぐ。
# 旧 API（Cloud Run の mixsim-api。Prisma Postgres 用）は、2026-12-06 に削除した。実行用のサービスアカウントは、名前が同じ mixsim-api のものを使う。
#
# 作るのは、イメージのタグ（変数 api_v2_image_tag）を渡したときだけ。先に要るもの（順は ops/alloydb/README.md）:
# - イメージ: mixsim/api:<タグ>（Artifact Registry のリポジトリ mixsim）を push しておく。
# - Secret の版: database-url-alloydb（ops/alloydb/bootstrap.sh）。gemini-api-key・anthropic-api-key・material-register-emails は、先に作っておく（版が無いと、作成が失敗する）。
#
# 設定は、ここで変える。配備は、イメージだけ gcloud run deploy mixsim-api-v2 --container=api --image=… で替える。
# コンテナが 2 つあるので、--container=api を付けて、アプリ側だけを指す（プロキシのイメージは Terraform が持つ）。
# --region などコンテナごとでないフラグは、--container より前に書く。
# それ以外の設定のフラグは付けない（付けると、次の apply が戻そうとする）。

resource "google_cloud_run_v2_service" "api_v2" {
  count = var.api_v2_image_tag == null ? 0 : 1

  name     = "mixsim-api-v2"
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

    # アプリ。ポートを持つ（入口になる）のは、このコンテナだけ。
    containers {
      name = "api"
      # 新しく作るときだけ使う（ignore_changes）
      image = "${local.region}-docker.pkg.dev/${local.project_id}/${google_artifact_registry_repository.api.repository_id}/api:${var.api_v2_image_tag}"

      # プロキシの起動の確認が通ってから、アプリを起動する
      depends_on = ["proxy"]

      ports {
        container_port = 8080
      }

      resources {
        limits = {
          cpu    = "1"
          memory = "256Mi"
        }
        cpu_idle          = true
        startup_cpu_boost = true
      }

      # ログインの確認（Identity Platform のセッション Cookie の JWT）。値の意味は backend/internal/auth/config.go
      env {
        name  = "AUTH_ISSUER"
        value = "https://session.firebase.google.com/${local.project_id}"
      }
      env {
        name  = "AUTH_KEYS_URL"
        value = local.session_cookie_keys_url
      }
      env {
        name  = "AUTH_AUDIENCE"
        value = local.project_id
      }
      env {
        name  = "DB_MAX_CONNS"
        value = "2"
      }
      env {
        name = "DATABASE_URL"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.database_url_alloydb.secret_id
            version = "latest"
          }
        }
      }
      # 材料と測定値を登録できる人のメール（カンマ区切り）。value に書くと plan の出力と状態ファイルに値が出るので、Secret から読む
      env {
        name = "MATERIAL_REGISTER_EMAILS"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.material_register_emails.secret_id
            version = "latest"
          }
        }
      }
      # 予測のサービス（cloud_run_predictor.tf）。作るまでは渡さない
      dynamic "env" {
        for_each = google_cloud_run_v2_service.predictor[*].uri
        content {
          name  = "PREDICTOR_URL"
          value = env.value
        }
      }
      # チャットの自由入力（AI）。提供元とモデルは変数（既定は anthropic・claude-haiku-5-5）。上限は既定（1 人 50 回・全体 300 回/日）。
      # 両方のキーを渡しておき、提供元は CHAT_PROVIDER だけで切り替える（使わない側のキーは、読まれない）。
      env {
        name  = "CHAT_PROVIDER"
        value = var.chat_provider
      }
      env {
        name  = "ANTHROPIC_MODEL"
        value = var.anthropic_model
      }
      env {
        name = "ANTHROPIC_API_KEY"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.anthropic_api_key.secret_id
            version = "latest"
          }
        }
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

    # AlloyDB Auth Proxy のサイドカー（値は alloydb_sidecar.tf）
    containers {
      name    = "proxy"
      image   = local.alloydb_proxy_image
      command = ["/alloydb-auth-proxy"]
      args    = local.alloydb_proxy_args

      resources {
        limits = {
          cpu    = "1"
          memory = "128Mi"
        }
        cpu_idle          = true
        startup_cpu_boost = true
      }

      # 5432 が開くまで待つ（2 秒おきに最大 15 回）
      startup_probe {
        period_seconds    = 2
        timeout_seconds   = 1
        failure_threshold = 15

        tcp_socket {
          port = 5432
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
      # 配備のたびに変わるイメージ（アプリ側のコンテナ。プロキシのイメージは無視しない）
      template[0].containers[0].image,
      # gcloud が新しいリビジョンを作るために入れるラベル。ほかのラベルは無視しない
      template[0].labels["client.knative.dev/nonce"],
    ]
  }

  # 作るときに、Secret を読む権限と、AlloyDB へ繋ぐ権限が先に要る
  depends_on = [
    google_project_service.enabled,
    google_project_service.gcp,
    google_project_iam_member.api,
    google_secret_manager_secret_iam_member.database_url_alloydb_api,
    google_secret_manager_secret_iam_member.gemini_api_key_api,
    google_secret_manager_secret_iam_member.anthropic_api_key_api,
    google_secret_manager_secret_iam_member.material_register_emails_api,
  ]
}

# 公開（認証なしで呼べる）。今の API と同じ。読み取りは誰でも使え、登録は API の中で JWT と許可の一覧を確かめる。
resource "google_cloud_run_v2_service_iam_member" "api_v2_public" {
  count = var.api_v2_image_tag == null ? 0 : 1

  location = google_cloud_run_v2_service.api_v2[0].location
  name     = google_cloud_run_v2_service.api_v2[0].name
  role     = "roles/run.invoker"
  member   = "allUsers"

  lifecycle {
    prevent_destroy = true
  }
}
