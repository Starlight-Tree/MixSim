#!/usr/bin/env bash
# api bootstrap を流す前の準備: DB のユーザー 2 つのパスワードを生成して Secret に入れ、接続文字列の Secret も組み立てる。
#
#   ops/alloydb/bootstrap.sh [--rotate] [--dry-run]
#
# 入れる Secret（Terraform は入れ物と権限だけを作る。先に terraform apply で入れ物を作っておく。ops/alloydb/README.md の 2）:
#   alloydb-app-password       mixsim_app のパスワード
#   alloydb-migrator-password  mixsim_migrator のパスワード（GitHub Actions の DB 作業が読む）
#   database-url-alloydb       postgres://mixsim_app:<パスワード>@127.0.0.1:5432/mixsim?sslmode=disable（web と API v2 が読む）
#
# 3 つともに有効な版があるときは、何もしない（冪等）。--rotate は、3 つとも新しい版に替える。
# 1 つでも欠けているときは、3 つとも新しく生成する（欠けるのは、前回が途中で止まったときだけ）。
# Secret に版を足すだけで、DB のロールには触れない。ロールのパスワードは、次の api bootstrap が、この版に合わせる。
# そのため --rotate のあと、api bootstrap を流すまでは、Secret と DB のパスワードが食い違う。
#
# パスワードと接続文字列は、画面・ログ・ファイルに出さない（gcloud へは標準入力で渡す。引数には出ない）。
# 本番に書き込む。実行の前に、中身を読むこと。--dry-run は、読み取りだけを行い、何をするかを表示して終わる。
set -euo pipefail

PROJECT=portfolio-apps-2026
APP_PASSWORD_SECRET=alloydb-app-password
MIGRATOR_PASSWORD_SECRET=alloydb-migrator-password
URL_SECRET=database-url-alloydb
# api bootstrap と同じ環境変数で、名前を変えられる（既定は mixsim・mixsim_app）
DB_NAME="${BOOTSTRAP_DB_NAME:-mixsim}"
APP_ROLE="${BOOTSTRAP_APP_ROLE:-mixsim_app}"

die() {
  printf '%s\n' "$1" >&2
  exit 1
}

usage="使い方: ops/alloydb/bootstrap.sh [--rotate] [--dry-run]"
dry_run=0
rotate=0
for a in "$@"; do
  case "$a" in
    --dry-run) dry_run=1 ;;
    --rotate) rotate=1 ;;
    -h | --help)
      sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    *) die "$usage" ;;
  esac
done

# 接続文字列に、そのまま入れられる名前だけを受け付ける（記号があると、接続文字列が壊れる）
name_pattern='^[A-Za-z_][A-Za-z0-9_]{0,62}$'
[[ "$DB_NAME" =~ $name_pattern ]] || die "BOOTSTRAP_DB_NAME は、英数字と _ だけにしてください。"
[[ "$APP_ROLE" =~ $name_pattern ]] || die "BOOTSTRAP_APP_ROLE は、英数字と _ だけにしてください。"

# 読み取り。環境の gcloud の設定のまま流す（閲覧専用の資格情報でも動く）
g() { gcloud "$@" --project="$PROJECT" --billing-project="$PROJECT"; }
# 書き込み。閲覧専用のサービスアカウントになりすます設定（CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT）が環境にあっても、
# 本人の資格情報で流す。dry-run では呼ばない
gw() { env -u CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT -u CLOUDSDK_AUTH_ACCESS_TOKEN_FILE gcloud "$@" --project="$PROJECT" --billing-project="$PROJECT"; }

say() { printf '%s\n' "$1"; }
step() { printf '== %s\n' "$1"; }

# 一覧に名前があるか。一覧は先に変数へ取る（パイプで grep -q すると、pipefail で誤って落ちうる）。大文字小文字は区別しない
has_name() {
  local list="$1" name="$2"
  grep -qxi -- "$name" <<<"$list"
}

# 有効な版があるか（値は読まない。状態だけを見る）。if の条件で呼ぶので、set -e が効かない。
# 一覧を取れなかったときに、「版が無い」と誤って判断しない（版を足して、パスワードを替えてしまう）よう、自分で止める
has_enabled_version() {
  local states
  states="$(g secrets versions list "$1" --format='value(state)')" || die "Secret $1 の版の一覧を取れませんでした。"
  has_name "$states" ENABLED
}

# パスワードの生成。英数字と - _ だけ（接続文字列にも SQL にも、そのまま入れられる）。48 バイトの乱数から取る。
# AlloyDB は、パスワードに複雑さを求める（英数字だけだと、CREATE ROLE が "Password does not satisfy the complexity requirement"
# で失敗する。2026-12-05 に実測）。大文字・小文字・数字・記号（- か _）を、それぞれ 1 字以上含むものだけを使う。
generate_password() {
  local pw i
  for i in 1 2 3 4 5 6 7 8; do
    pw="$(openssl rand -base64 48 | tr -d '=\n' | tr '+/' '-_')"
    if ((${#pw} >= 40)) && [[ "$pw" =~ [A-Z] && "$pw" =~ [a-z] && "$pw" =~ [0-9] && "$pw" =~ [-_] ]]; then
      printf '%s' "$pw"
      return 0
    fi
  done
  die "条件を満たすパスワードを生成できませんでした。"
}

PW_APP=""
PW_MIGRATOR=""
trap 'unset PW_APP PW_MIGRATOR' EXIT

step "1. Secret の入れ物と、今の版"
secrets="$(g secrets list --format='value(name.basename())')"
have_all=1
for s in "$APP_PASSWORD_SECRET" "$MIGRATOR_PASSWORD_SECRET" "$URL_SECRET"; do
  has_name "$secrets" "$s" || die "Secret ${s} がありません。先に terraform apply で入れ物を作ってください（ops/alloydb/README.md の 2）。"
  if has_enabled_version "$s"; then
    say "${s}: 有効な版があります。"
  else
    say "${s}: 有効な版がありません。"
    have_all=0
  fi
done

if ((have_all)) && ((!rotate)); then
  say "3 つとも版があるので、何もしません（パスワードを替えるときは --rotate）。"
  exit 0
fi

step "2. パスワードを生成して、Secret に版を足す（値は表示しません）"
if ((dry_run)); then
  say "（dry-run）${APP_PASSWORD_SECRET}・${MIGRATOR_PASSWORD_SECRET}・${URL_SECRET} に、新しい版を足します。"
  exit 0
fi
PW_APP="$(generate_password)"
PW_MIGRATOR="$(generate_password)"
# 接続文字列は、アプリのパスワードの版を足してから。途中で止まっても、次の実行は 3 つとも作り直す
printf '%s' "$PW_APP" | gw secrets versions add "$APP_PASSWORD_SECRET" --data-file=-
printf '%s' "$PW_MIGRATOR" | gw secrets versions add "$MIGRATOR_PASSWORD_SECRET" --data-file=-
printf 'postgres://%s:%s@127.0.0.1:5432/%s?sslmode=disable' "$APP_ROLE" "$PW_APP" "$DB_NAME" |
  gw secrets versions add "$URL_SECRET" --data-file=-
unset PW_APP PW_MIGRATOR

step "3. 次の手順"
say "api bootstrap を流して、DB のロールのパスワードを、この版に合わせます（ops/alloydb/README.md の 3）。"
say "  環境変数: ADMIN_DATABASE_URL（postgres の接続。Secret alloydb-postgres-password）・MIGRATOR_PASSWORD・APP_PASSWORD"
