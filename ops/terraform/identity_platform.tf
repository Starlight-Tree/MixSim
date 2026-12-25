# 画面のログイン（Identity Platform。Google と、デモ用の共有アカウント 1 つのメール・パスワード）。
# 流れ: ブラウザーの Firebase SDK が Google でログインする → 画面のサーバー（mixsim）が ID トークンを確かめて、セッション Cookie（14 日）に替える →
# API v2（mixsim-api-v2）が、セッション Cookie の JWT を Google の公開鍵で検証する。詳しくは docs/adr-0002-identity-platform.md。
#
# ここで作る: Identity Platform の設定（ログインを許す画面の URL）・Web 用の API キー・セッション Cookie を作る権限（画面のサービスアカウントだけ）。
# ここで作らない: Google のログインの設定（OAuth クライアントの ID とシークレット）。シークレットを状態ファイルに入れないよう、ops/identity-platform/set-google-idp.sh で本人が入れる。

# StoreChat（同じ GCP プロジェクトの、別の repo・別の Terraform の状態）の画面。StoreChat も Identity Platform の
# ログインを使う（StoreChat の docs/adr/0029-identity-platform-login.md）。StoreChat 側からは変えられないので、ここで読む。
# 新しいプロジェクトで最初に作るときは、StoreChat の画面がまだ無いので読まない（var.storechat_web_deployed = false）。
data "google_cloud_run_v2_service" "storechat_web" {
  count    = var.storechat_web_deployed ? 1 : 0
  name     = "storechat-web"
  location = local.region
}

# ログインを許す画面の URL（authorized domains）。ここに無い画面からは、Google のログインの小窓が開いても、結果を受け取れない。
# localhost は手元の開発用。*.firebaseapp.com は、Google がログインの途中の画面を置く場所。
resource "google_identity_platform_config" "default" {
  authorized_domains = concat(
    [
      "localhost",
      "${local.project_id}.firebaseapp.com",
      "${local.project_id}.web.app",
      trimprefix(local.web_run_origin, "https://"),
    ],
    [for service in data.google_cloud_run_v2_service.storechat_web : trimprefix(service.uri, "https://")],
  )

  # 電話・匿名のログインは使わない（既定で無効。書いておいて、足されたら plan に出す）。
  # メール・パスワードは、デモ用の共有アカウントのために有効にする（docs/adr-0002-identity-platform.md の追記）。
  # 有効にすると、API キーを知っていればだれでもメールのアカウントを作れるが、画面のサーバーは DEMO_LOGIN_EMAIL のメール以外のメール・パスワードのログインを断る
  # （frontend/src/lib/auth.ts の createSession）。作られた利用者は、アプリのデータには何も触れない。
  sign_in {
    allow_duplicate_emails = false

    anonymous {
      enabled = false
    }
    email {
      enabled           = true
      password_required = true
    }
    phone_number {
      enabled = false
    }
  }

  # README で公開しているデモのアカウントを、ログインした人が消せないようにする（StoreChat のデモ・店長も同じ）。
  # 登録は止めない。止めると、初めての人が Google で入れなくなる。
  client {
    permissions {
      disabled_user_deletion = true
      disabled_user_signup   = false
    }
  }

  depends_on = [google_project_service.gcp]
}

# Web 用の API キー。ブラウザーの SDK が Google のログインの API を呼ぶときに付ける（画面の HTML に入る＝秘密ではない）。
# 盗まれても使いみちを狭くするため、呼べる API を Identity Platform の 2 つに、呼べるサイトを画面と Google のログインの画面に絞る。
resource "google_apikeys_key" "web" {
  name         = "mixsim-web-login"
  display_name = "MixSim web login (Identity Platform)"

  restrictions {
    api_targets {
      service = "identitytoolkit.googleapis.com"
    }
    api_targets {
      service = "securetoken.googleapis.com"
    }
    browser_key_restrictions {
      allowed_referrers = [
        "${local.web_run_origin}/*",
        "https://${local.project_id}.firebaseapp.com/*",
      ]
    }
  }

  depends_on = [google_project_service.gcp]
}

# セッション Cookie を作る権限（firebaseauth.users.createSession）だけを持つ役割。画面のサービスアカウントにだけ付ける。
# 組み込みの roles/firebaseauth.admin は、利用者の作成・削除も含むので使わない。
# ID トークンの確認とセッション Cookie の確認は、Google の公開鍵だけで行うので、権限は要らない。
resource "google_project_iam_custom_role" "session_cookie_creator" {
  role_id     = "mixsimSessionCookieCreator"
  title       = "MixSim session cookie creator"
  description = "Create Identity Platform session cookies (login of mixsim-web)"
  permissions = ["firebaseauth.users.createSession"]

  depends_on = [google_project_service.gcp]
}

resource "google_project_iam_member" "web_session_cookie" {
  project = local.project_id
  role    = google_project_iam_custom_role.session_cookie_creator.name
  member  = google_service_account.web.member

  lifecycle {
    prevent_destroy = true
  }
}
