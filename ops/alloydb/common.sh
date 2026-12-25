# create-express.sh と bootstrap.sh で共通の部分（gcloud の呼び方と表示）。source で読み込む。単独では流さない。
# shellcheck shell=bash

PROJECT=portfolio-apps-2026

die() {
  printf '%s\n' "$1" >&2
  exit 1
}

# 読み取り。環境の gcloud の設定のまま流す（閲覧専用の資格情報でも動く）
g() { gcloud "$@" --project="$PROJECT" --billing-project="$PROJECT"; }
# 書き込み。閲覧専用のサービスアカウントになりすます設定（CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT）が環境にあっても、
# 本人の資格情報で流す。dry-run では呼ばない
gw() { env -u CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT -u CLOUDSDK_AUTH_ACCESS_TOKEN_FILE gcloud "$@" --project="$PROJECT" --billing-project="$PROJECT"; }

say() { printf '%s\n' "$1"; }
step() { printf '== %s\n' "$1"; }

# 一覧に名前があるか。一覧は、先に変数へ取る（パイプで grep -q すると、pipefail で誤って落ちうる）
has_name() {
  local list="$1" name="$2"
  # 大文字小文字は区別しない（gcloud は、版の状態を enabled のように小文字で出す）
  grep -qxi -- "$name" <<<"$list"
}
