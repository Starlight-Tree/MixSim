# 手順で明示的に有効にした API だけを管理する。依存や Google の既定で有効になった API は含めない。
locals {
  enabled_apis = toset([
    "artifactregistry.googleapis.com",
    "billingbudgets.googleapis.com",
    "cloudbuild.googleapis.com",
    "run.googleapis.com",
    "secretmanager.googleapis.com",
  ])
}

resource "google_project_service" "enabled" {
  provider = google.credential_project
  for_each = local.enabled_apis

  service = each.key

  # disable_on_destroy は書かない。既定（未設定）では、Terraform から消しても API は有効のまま。
  # 取り込みの前から false と書くと、plan に change が出る。

  lifecycle {
    prevent_destroy = true
  }
}

# GCP 集約（AlloyDB Express・Cloud Run の web と API v2・GitHub Actions の Workload Identity Federation）で足す API。
# 上の enabled とは分ける。すでに有効な 4 つ（alloydb・cloudresourcemanager・iam・iamcredentials）は、imports.tf で取り込む。
# sts だけが未有効で、apply が有効にする（plan は add と出る）。
locals {
  enabled_apis_gcp = toset([
    "alloydb.googleapis.com",
    # プロジェクトの役割（google_project_iam_member）の読み書きに要る
    "cloudresourcemanager.googleapis.com",
    "iam.googleapis.com",
    # サービスアカウントのトークンを作る（GitHub Actions がなりすます）
    "iamcredentials.googleapis.com",
    # Workload Identity Federation のトークン交換
    "sts.googleapis.com",
    # 画面のログイン（Identity Platform）。Google のログインの設定・ID トークンの発行・セッション Cookie の作成
    "identitytoolkit.googleapis.com",
    # ログインの Web 用の API キーの作成と制限
    "apikeys.googleapis.com",
  ])
}

resource "google_project_service" "gcp" {
  provider = google.credential_project
  for_each = local.enabled_apis_gcp

  service = each.key

  # disable_on_destroy は書かない（上の enabled と同じ）。

  lifecycle {
    prevent_destroy = true
  }
}
