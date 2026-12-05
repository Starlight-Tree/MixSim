# 画面（Next.js ＋ Better Auth）。GCP 集約後の公開の入口。DB へは、AlloyDB Auth Proxy のサイドカー経由（127.0.0.1:5432）で繋ぐ。
# 今の画面（Cloudflare Worker mixsim）は、切り替えまで変えない。
#
# 作るのは、イメージのタグ（変数 web_image_tag）を渡したときだけ。先に要るもの（順は ops/alloydb/README.md）:
# - イメージ: mixsim/web:<タグ> を build して push しておく。
# - Secret の版: database-url-alloydb（ops/alloydb/bootstrap.sh）と、better-auth-secret・google-client-id・google-client-secret（利用者）。
#   版が無いと、Cloud Run の作成が失敗する。
#
# 設定（環境変数・Secret の参照・台数・CPU とメモリ・時間切れ・サイドカー）は、ここで変える。
# 配備は、イメージだけ gcloud run deploy mixsim-web --container=web --image=… で替える。
# コンテナが 2 つあるので、--container=web を付けて、アプリ側だけを指す（プロキシのイメージは Terraform が持つ）。
# --region などコンテナごとでないフラグは、--container より前に書く。
# それ以外の設定のフラグは付けない（付けると、次の apply が戻そうとする）。

resource "google_cloud_run_v2_service" "web" {
  count = var.web_image_tag == null ? 0 : 1

  name     = "mixsim-web"
  location = local.region
  ingress  = "INGRESS_TRAFFIC_ALL"

  deletion_protection = true

  template {
    service_account                  = google_service_account.web.email
    timeout                          = "60s"
    max_instance_request_concurrency = 80

    # 最小は 0（書かない）
    scaling {
      max_instance_count = 2
    }

    # アプリ。ポートを持つ（入口になる）のは、このコンテナだけ。
    containers {
      name = "web"
      # 新しく作るときだけ使う（ignore_changes）
      image = "${local.region}-docker.pkg.dev/${local.project_id}/${google_artifact_registry_repository.api.repository_id}/web:${var.web_image_tag}"

      # プロキシの起動の確認が通ってから、アプリを起動する
      depends_on = ["proxy"]

      ports {
        container_port = 8080
      }

      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
        cpu_idle          = true
        startup_cpu_boost = true
      }

      # PORT は書かない。Cloud Run が container_port の値を入れる（env に書くと、予約された名前として拒否される）。
      env {
        name  = "NODE_ENV"
        value = "production"
      }
      env {
        name  = "HOSTNAME"
        value = "0.0.0.0"
      }
      env {
        name  = "BETTER_AUTH_URL"
        value = local.web_run_origin
      }
      env {
        name  = "API_BASE_URL"
        value = local.api_v2_run_origin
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
      env {
        name = "BETTER_AUTH_SECRET"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.better_auth_secret.secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "GOOGLE_CLIENT_ID"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.google_client_id.secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "GOOGLE_CLIENT_SECRET"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.google_client_secret.secret_id
            version = "latest"
          }
        }
      }
    }

    # AlloyDB Auth Proxy のサイドカー（値は alloydb_sidecar.tf。cloud_run_api_v2.tf と同じにする）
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

    # gcloud run deploy が配備のたびに書き換える項目だけ（cloud_run.tf の mixsim-api と同じ）。ほかの違いは plan に出す。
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
    google_project_iam_member.web,
    google_secret_manager_secret_iam_member.database_url_alloydb_web,
    google_secret_manager_secret_iam_member.better_auth_secret_web,
    google_secret_manager_secret_iam_member.google_client_id_web,
    google_secret_manager_secret_iam_member.google_client_secret_web,
  ]
}

# 公開（認証なしで呼べる）。今の API と同じ。非公開にするのは、後の段。
resource "google_cloud_run_v2_service_iam_member" "web_public" {
  count = var.web_image_tag == null ? 0 : 1

  location = google_cloud_run_v2_service.web[0].location
  name     = google_cloud_run_v2_service.web[0].name
  role     = "roles/run.invoker"
  member   = "allUsers"

  lifecycle {
    prevent_destroy = true
  }
}
