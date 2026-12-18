#!/usr/bin/env bash
# 本番の DB（AlloyDB Express）の道具を、AlloyDB Auth Proxy 経由で実行する（.github/workflows/db.yml から呼ぶ）。
#
#   scripts/db-alloydb.sh <status|migrate|seed|bootstrap> <api のバイナリ>
#
# 手順: ① AlloyDB Auth Proxy を取得し、SHA-256 を照合する → ② 127.0.0.1 の高いポートで起動する
#       → ③ api を実行する → ④ 終わったら（失敗でも）プロキシを止める。
# プロキシの認証は、環境の ADC（google-github-actions/auth が GOOGLE_APPLICATION_CREDENTIALS に置く）を使う。
#
# 環境変数（呼び出し側が渡す。値は表示しない。接続先は 127.0.0.1 のプロキシのポートで、sslmode=disable の形だけを受け付ける）:
#   status | migrate | seed   DATABASE_URL        postgres://mixsim_migrator:<パスワード>@127.0.0.1:15432/mixsim?sslmode=disable
#   bootstrap                 ADMIN_DATABASE_URL  管理者 postgres の接続（同じ形。DB は postgres）
#                             MIGRATOR_PASSWORD・APP_PASSWORD  api bootstrap が、ロールに設定するパスワード
#   任意                      ALLOYDB_PROXY_PORT  プロキシのポート（既定 15432。URL のポートと同じにする）
#                             MIGRATE_APP_ROLE    migrate のあとに、表と連番の権限を付けるロール（既定 mixsim_app）
#                             ALLOYDB_INSTANCE_URI  接続するインスタンス（既定は mixsim-express-primary）
#
# 接続文字列・パスワードは表示しない（GitHub Actions では、ログの伏せ字にも登録する）。
set -euo pipefail

# AlloyDB Auth Proxy。SHA-256 は、リリースノートの表（gh api repos/GoogleCloudPlatform/alloydb-auth-proxy/releases/tags/<版> --jq .body）の
# alloydb-auth-proxy.linux.amd64 の行。版を上げるときは、ここの 2 つを一緒に直す。
proxy_version="v1.18.0"
proxy_url="https://storage.googleapis.com/alloydb-auth-proxy/${proxy_version}/alloydb-auth-proxy.linux.amd64"
proxy_sha256="2c6f0e36d41929f28c6fda7a78ae3b2ee98b490598b03c0a0bbf7b0ea03bcf75"

die() {
  printf '%s\n' "$1" >&2
  exit 1
}

[[ $# -eq 2 ]] || die "使い方: scripts/db-alloydb.sh <status|migrate|seed|bootstrap> <api のバイナリ>"
action="$1"
bin="$2"
case "$action" in
  status | migrate | seed | bootstrap) ;;
  *) die "不明な操作です（status|migrate|seed|bootstrap）" ;;
esac
[[ -f "$bin" && -x "$bin" ]] || die "api のバイナリが実行できません: $bin"

port="${ALLOYDB_PROXY_PORT:-15432}"
[[ "$port" =~ ^[0-9]{4,5}$ ]] && ((port >= 1024 && port <= 65535)) || die "ALLOYDB_PROXY_PORT は 1024〜65535 の数にしてください"
instance="${ALLOYDB_INSTANCE_URI:-projects/portfolio-apps-2026/locations/asia-northeast1/clusters/mixsim-express/instances/mixsim-express-primary}"
[[ "$instance" =~ ^projects/[a-z][a-z0-9-]+/locations/[a-z0-9-]+/clusters/[a-z][a-z0-9-]+/instances/[a-z][a-z0-9-]+$ ]] ||
  die "ALLOYDB_INSTANCE_URI の形が違います"

# 受け付ける接続の形は 1 つだけ: 127.0.0.1 のプロキシのポートで、引数は sslmode=disable だけ（host= などで接続先を差し替えられないようにする）。
# 127.0.0.1 の中だけの接続で、TLS はプロキシが張る。
url_pattern="^postgres(ql)?://[^@/?#[:space:]]+@127\\.0\\.0\\.1:${port}/[A-Za-z0-9_]+\\?sslmode=disable\$"
require_url() { # $1 = 環境変数の名前
  local value="${!1:-}"
  [[ -n "$value" ]] || die "$1 がありません。中止します"
  [[ "$value" =~ $url_pattern ]] ||
    die "$1 が、127.0.0.1:${port} のプロキシへの接続（?sslmode=disable だけ）の形ではありません。中止します"
}

case "$action" in
  bootstrap)
    require_url ADMIN_DATABASE_URL
    [[ -n "${MIGRATOR_PASSWORD:-}" ]] || die "MIGRATOR_PASSWORD がありません。中止します"
    [[ -n "${APP_PASSWORD:-}" ]] || die "APP_PASSWORD がありません。中止します"
    ;;
  *) require_url DATABASE_URL ;;
esac

# 書き換えた後の値には伏せ字の登録がないので、ログに出ても読めないように登録する（GitHub Actions のとき）
mask() {
  if [[ "${GITHUB_ACTIONS:-}" == true && -n "${1:-}" ]]; then
    # ランナーは、この行の %25・%0D・%0A を元の文字に戻して登録する。% は %25 にして渡す
    printf '::add-mask::%s\n' "${1//\%/%25}"
  fi
}
mask "${DATABASE_URL:-}"
mask "${ADMIN_DATABASE_URL:-}"
mask "${MIGRATOR_PASSWORD:-}"
mask "${APP_PASSWORD:-}"

# 接続先や TLS の扱いを変えうる、PostgreSQL の環境変数は使わない
for name in $(compgen -e); do
  [[ "$name" != PG* ]] || unset "$name"
done

# 取得できるのは Linux の amd64 だけ（SHA-256 を固定しているのは、この 1 つ）
[[ "$(uname -s)" == Linux && "$(uname -m)" == x86_64 ]] || die "このスクリプトは Linux の amd64 だけで動きます（GitHub Actions の ubuntu-latest）"

tmp="$(mktemp -d)"
proxy_pid=""
cleanup() {
  if [[ -n "$proxy_pid" ]] && kill -0 "$proxy_pid" 2>/dev/null; then
    kill "$proxy_pid" 2>/dev/null || true
    wait "$proxy_pid" 2>/dev/null || true
  fi
  rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

# ① プロキシの取得と照合。一致しなければ、実行せずに止まる
proxy="$tmp/alloydb-auth-proxy"
curl --fail --silent --show-error --location --proto '=https' --proto-redir '=https' --tlsv1.2 --retry 3 \
  --output "$proxy" "$proxy_url" || die "AlloyDB Auth Proxy を取得できません"
actual="$(sha256_of "$proxy")"
[[ "$actual" == "$proxy_sha256" ]] || die "AlloyDB Auth Proxy の SHA-256 が、固定した値と違います。実行せずに中止します"
chmod 0755 "$proxy"

# ② 起動。別のものが同じポートで待ち受けていたら、それに繋がないよう、先に止める
if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
  die "ポート ${port} は、すでに使われています。中止します"
fi
# プロキシには、DB の接続情報を渡さない（--address=127.0.0.1: ランナーの外から繋がらないようにする）
env -u DATABASE_URL -u ADMIN_DATABASE_URL -u MIGRATOR_PASSWORD -u APP_PASSWORD \
  "$proxy" "$instance" --public-ip --lazy-refresh --address=127.0.0.1 --port="$port" >"$tmp/proxy.log" 2>&1 &
proxy_pid=$!

ready=""
for _ in $(seq 1 60); do
  if ! kill -0 "$proxy_pid" 2>/dev/null; then
    printf '%s\n' "AlloyDB Auth Proxy が起動できませんでした。プロキシのログの終わり:" >&2
    tail -n 20 "$tmp/proxy.log" >&2 || true
    exit 1
  fi
  if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
    ready=1
    break
  fi
  sleep 0.5
done
if [[ -z "$ready" ]]; then
  printf '%s\n' "AlloyDB Auth Proxy が、30 秒たっても待ち受けません。プロキシのログの終わり:" >&2
  tail -n 20 "$tmp/proxy.log" >&2 || true
  exit 1
fi

# ③ api の実行。必要な環境変数だけを渡す（ほかの接続情報は、子のプロセスに渡さない）
status=0
case "$action" in
  status)
    env -u ADMIN_DATABASE_URL -u MIGRATOR_PASSWORD -u APP_PASSWORD -u MIGRATE_APP_ROLE \
      "$bin" migrate --status || status=$?
    ;;
  migrate)
    env -u ADMIN_DATABASE_URL -u MIGRATOR_PASSWORD -u APP_PASSWORD MIGRATE_APP_ROLE="${MIGRATE_APP_ROLE:-mixsim_app}" \
      "$bin" migrate || status=$?
    ;;
  seed)
    env -u ADMIN_DATABASE_URL -u MIGRATOR_PASSWORD -u APP_PASSWORD -u MIGRATE_APP_ROLE DEMO_DATA=allow \
      "$bin" seed || status=$?
    ;;
  bootstrap)
    env -u DATABASE_URL -u MIGRATE_APP_ROLE \
      "$bin" bootstrap || status=$?
    ;;
esac

# ④ の後始末は、EXIT の trap（cleanup）が行う
exit "$status"
