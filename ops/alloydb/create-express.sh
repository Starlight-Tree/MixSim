#!/usr/bin/env bash
# AlloyDB Express のクラスター mixsim-express とインスタンス mixsim-express-primary を作る（冪等。あるものは作らない）。
#
#   ops/alloydb/create-express.sh [--dry-run]
#
# Express は Terraform で作れない（理由と手順は ops/alloydb/README.md）。このスクリプトは gcloud で、本番に書き込む。
# 実行の前に、中身を読むこと。--dry-run は、読み取りだけを行い、何を作るかを表示して終わる。
#
# 書き込むもの（すでにあるものは、何もしない）:
#   - API alloydb.googleapis.com の有効化（Terraform の apis.tf も、同じ API を管理する。有効なら変わらない）
#   - Secret alloydb-postgres-password（postgres の管理用のパスワード。Terraform の管理外）
#   - クラスター mixsim-express・インスタンス mixsim-express-primary
#
# postgres のパスワードは、生成して Secret に入れるだけ。画面・ログ・ファイルには出さない。
# ただし、クラスターを作る gcloud の --password は、引数で渡すしかない（標準入力で渡せない）。
# 流している数分のあいだ、同じ端末の他の利用者には、プロセス一覧で見える。ほかの利用者がいない端末で流すこと。
set -euo pipefail

PROJECT=portfolio-apps-2026
REGION=asia-northeast1
CLUSTER=mixsim-express
INSTANCE=mixsim-express-primary
PASSWORD_SECRET=alloydb-postgres-password
INSTANCE_URI="projects/${PROJECT}/locations/${REGION}/clusters/${CLUSTER}/instances/${INSTANCE}"

die() {
  printf '%s\n' "$1" >&2
  exit 1
}

dry_run=0
case "${1:-}" in
  "") ;;
  --dry-run) dry_run=1 ;;
  -h | --help)
    sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'
    exit 0
    ;;
  *) die "使い方: ops/alloydb/create-express.sh [--dry-run]" ;;
esac
[[ $# -le 1 ]] || die "使い方: ops/alloydb/create-express.sh [--dry-run]"

# 読み取り。環境の gcloud の設定のまま流す（閲覧専用の資格情報でも動く）
g() { gcloud "$@" --project="$PROJECT" --billing-project="$PROJECT"; }
# 書き込み。閲覧専用のサービスアカウントになりすます設定（CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT）が環境にあっても、
# 本人の資格情報で流す。dry-run では呼ばない
gw() { env -u CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT -u CLOUDSDK_AUTH_ACCESS_TOKEN_FILE gcloud "$@" --project="$PROJECT" --billing-project="$PROJECT"; }

say() { printf '%s\n' "$1"; }
step() { printf '== %s\n' "$1"; }

# 一覧に名前があるか。名前の一覧は、先に変数へ取る（パイプで grep -q すると、pipefail で誤って落ちうる）
has_name() {
  local list="$1" name="$2"
  # 大文字小文字は区別しない（gcloud は、版の状態を enabled のように小文字で出す）
  grep -qxi -- "$name" <<<"$list"
}

PW=""
trap 'unset PW' EXIT

step "1. API alloydb.googleapis.com"
apis="$(g services list --enabled --format='value(config.name)')"
if has_name "$apis" alloydb.googleapis.com; then
  say "有効です。何もしません。"
elif ((dry_run)); then
  say "（dry-run）有効にします。"
else
  gw services enable alloydb.googleapis.com
fi

step "2. クラスター ${CLUSTER}"
# 一覧は、if の条件の中で取らない（取れなかったときに、「無い」と誤って判断しないため）
clusters="$(g beta alloydb clusters list --region="$REGION" --format='value(name.basename())')"
if has_name "$clusters" "$CLUSTER"; then
  say "あります。作りません（パスワードにも触れません）。"
  cluster_exists=1
else
  cluster_exists=0
fi

step "3. Secret ${PASSWORD_SECRET}（postgres のパスワード）"
secrets="$(g secrets list --format='value(name.basename())')"
secret_exists=0
secret_has_version=0
if has_name "$secrets" "$PASSWORD_SECRET"; then
  secret_exists=1
  # 値は見ない。有効な版があるかだけを、状態で確かめる
  states="$(g secrets versions list "$PASSWORD_SECRET" --format='value(state)')"
  if has_name "$states" ENABLED; then secret_has_version=1; fi
fi
if ((cluster_exists)); then
  if ((secret_has_version)); then
    say "あります。何もしません。"
  else
    die "クラスターはあるのに、Secret ${PASSWORD_SECRET} に有効な版がありません。README の「パスワードを失ったとき」の手順で、postgres のパスワードを設定し直し、Secret に版を入れてください。"
  fi
elif ((secret_has_version)); then
  say "あります。クラスターを作るときに、この値を使います。"
elif ((dry_run)); then
  say "（dry-run）パスワードを生成して、Secret に入れます（値は表示しません）。"
else
  # AlloyDB のパスワードの条件を満たすよう、英字の大小・数字・記号を 1 つずつ足す
  PW="$(openssl rand -base64 24 | tr -d '/+=\n')Aa1-"
  if ((secret_exists)); then
    printf '%s' "$PW" | gw secrets versions add "$PASSWORD_SECRET" --data-file=-
  else
    printf '%s' "$PW" | gw secrets create "$PASSWORD_SECRET" --replication-policy=automatic --data-file=-
  fi
fi

step "4. クラスターを作る（数分かかる）"
if ((cluster_exists)); then
  say "あるので、作りません。"
elif ((dry_run)); then
  say "（dry-run）クラスター ${CLUSTER} を、Express（--enable-express）で作ります。"
else
  # 上で生成していない（Secret に、すでに有効な版があった）ときは、その値を読む
  if [[ -z "$PW" ]]; then
    PW="$(gw secrets versions access latest --secret="$PASSWORD_SECRET")"
  fi
  gw beta alloydb clusters create "$CLUSTER" --region="$REGION" --password="$PW" --enable-express
  unset PW
fi

step "5. インスタンス ${INSTANCE}"
instance_exists=0
# クラスターが無いままの dry-run では、一覧を取れない（クラスターが無いと、一覧がエラーになる）
if ((cluster_exists)) || ((!dry_run)); then
  instances="$(g beta alloydb instances list --cluster="$CLUSTER" --region="$REGION" --format='value(name.basename())')"
  if has_name "$instances" "$INSTANCE"; then
    instance_exists=1
  fi
fi
if ((instance_exists)); then
  say "あります。作りません。"
elif ((dry_run)); then
  say "（dry-run）インスタンス ${INSTANCE} を作ります（PRIMARY・CPU 1・公開 DNS）。"
else
  gw beta alloydb instances create "$INSTANCE" --cluster="$CLUSTER" --region="$REGION" \
    --instance-type=PRIMARY --cpu-count=1 --enable-public-dns
fi

step "6. 確認"
if ((instance_exists)) || ((!dry_run)); then
  state="$(g beta alloydb instances describe "$INSTANCE" --cluster="$CLUSTER" --region="$REGION" --format='value(state)')"
  say "インスタンスの状態: ${state}"
else
  say "（dry-run）まだ無いので、状態は見ません。"
fi
say "インスタンスの URI（Auth Proxy の引数）: ${INSTANCE_URI}"
say "次は、terraform apply（ops/alloydb/README.md の 2）。"
