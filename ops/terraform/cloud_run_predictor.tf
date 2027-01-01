# 予測のサービス（predictor/。Python）。学習と予測の計算だけをする。呼べるのは API v2 だけ（docs/adr-0004-prediction-service.md）。
#
# 作るのは、イメージのタグ（変数 predictor_image_tag）を渡したときだけ。先に、mixsim/predictor:<タグ> を push しておく。
# 設定は、ここで変える。配備は、イメージだけ gcloud run deploy mixsim-predictor --image=… で替える。

# 役割も Secret も付けない（DB にも秘密にもつながらない）。
resource "google_service_account" "predictor" {
  account_id   = "mixsim-predictor"
  display_name = "MixSim predictor runtime"

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [google_project_service.gcp]
}

resource "google_cloud_run_v2_service" "predictor" {
  count = var.predictor_image_tag == null ? 0 : 1

  name     = "mixsim-predictor"
  location = local.region
  # 同じプロジェクトの Cloud Run からの呼び出しも、VPC を通さなければ外からの扱いになる。呼べる相手は、下の権限で絞る
  ingress = "INGRESS_TRAFFIC_ALL"

  deletion_protection = true

  template {
    service_account                  = google_service_account.predictor.email
    timeout                          = "30s"
    max_instance_request_concurrency = 4

    # 最小は 0（書かない）
    scaling {
      max_instance_count = 1
    }

    containers {
      name = "predictor"
      # 新しく作るときだけ使う（ignore_changes）
      image = "${local.region}-docker.pkg.dev/${local.project_id}/${google_artifact_registry_repository.api.repository_id}/predictor:${var.predictor_image_tag}"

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
    }
  }

  lifecycle {
    prevent_destroy = true

    # gcloud run deploy が配備のたびに書き換える項目だけ（cloud_run_api_v2.tf と同じ）
    ignore_changes = [
      client,
      client_version,
      template[0].containers[0].image,
      template[0].labels["client.knative.dev/nonce"],
    ]
  }

  depends_on = [
    google_project_service.enabled,
    google_project_service.gcp,
  ]
}

# 公開しない。API v2 のサービスアカウントだけが呼べる（ID トークンは backend/predictor.go が付ける）。
resource "google_cloud_run_v2_service_iam_member" "predictor_api" {
  count = var.predictor_image_tag == null ? 0 : 1

  location = google_cloud_run_v2_service.predictor[0].location
  name     = google_cloud_run_v2_service.predictor[0].name
  role     = "roles/run.invoker"
  member   = google_service_account.api.member

  lifecycle {
    prevent_destroy = true
  }
}
