# 認証情報は書かない。短時間のトークンを、実行のときだけ環境変数 GOOGLE_OAUTH_ACCESS_TOKEN で渡す。
# TF_LOG は設定しない（詳しいログに、利用者のアカウントや通信の内容が出る）。

# deletion_policy = "PREVENT": 対応する資源は、状態に PREVENT が入る。定義のブロックを消して
# lifecycle の prevent_destroy が効かなくなっても、削除で止まる。
# 資源ごとに書くと取り込みの plan に change が出るので、provider の既定にする。

provider "google" {
  project = local.project_id
  region  = local.region

  # gcloud の利用者のトークンでは、呼び出しを数えるプロジェクトを指定する（gcloud の --billing-project と同じ）。
  # 予算の API は、指定が無いと使えない。
  user_project_override = true
  billing_project       = local.project_id

  add_terraform_attribution_label = false
  deletion_policy                 = "PREVENT"

  # 同じプロジェクトに StoreChat も同居するので、どのアプリの部品かを示す（StoreChat の ADR-0043）。
  # 共用の AlloyDB（gcloud で作った）には、gcloud で app=shared を付けた（2026-12-19）。
  default_labels = {
    app = "mixsim"
  }
}

# google_project_service の読み取りは、Cloud Resource Manager API も呼ぶ。この API は本番のプロジェクトで無効だった
# （GCP 集約の検証で有効にし、今は apis.tf が管理する）。無効のままでも読めるよう、この資源だけは指定を付けず、
# 認証情報の側のプロジェクトで呼ぶ。
# 利用者のトークンが前提。サービスアカウントのトークンに替えるときは、先にその API を有効にする。
provider "google" {
  alias   = "credential_project"
  project = local.project_id

  user_project_override = false

  add_terraform_attribution_label = false
  deletion_policy                 = "PREVENT"
}
