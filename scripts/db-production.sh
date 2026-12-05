#!/usr/bin/env bash
# 本番の DB の道具を、接続先を確かめてから実行する（.github/workflows/db-prisma.yml から呼ぶ。旧構成なので、切り替えまで残す）。
#
#   scripts/db-production.sh <status|migrate|seed> <api のバイナリ>
#
# 環境変数 DIRECT_URL（直接接続の接続文字列）が必要。直接接続の db.prisma.io:5432 でなければ、接続せずに止まる。
# 証明書とホスト名を確かめて接続する（sslmode=verify-full）。接続文字列は表示しない。
set -euo pipefail

die() {
  printf '%s\n' "$1" >&2
  exit 1
}

[[ $# -eq 2 ]] || die "使い方: scripts/db-production.sh <status|migrate|seed> <api のバイナリ>"
action="$1"
bin="$2"
case "$action" in
  status | migrate | seed) ;;
  *) die "不明な操作です（status|migrate|seed）" ;;
esac
[[ -n "${DIRECT_URL:-}" ]] || die "DIRECT_URL がありません。中止します"

# 受け付ける形は 1 つだけ: 接続先のホストは 1 つで、引数は sslmode だけ（host= などで接続先を差し替えられないようにする）
pattern='^postgres(ql)?://[^@/?#[:space:]]+@db\.prisma\.io:5432(/[^@?#[:space:]]*)?(\?sslmode=(require|verify-full))?$'
[[ "$DIRECT_URL" =~ $pattern ]] ||
  die "DIRECT_URL が、db.prisma.io:5432 への直接接続の形ではありません（引数は sslmode だけ）。中止します"
url="${DIRECT_URL%%\?*}?sslmode=verify-full"
unset DIRECT_URL
# 書き換えた後の値には伏せ字の登録がないので、ログに出ても読めないように登録する
if [[ "${GITHUB_ACTIONS:-}" == true ]]; then
  # ランナーは、この行の %25・%0D・%0A を元の文字に戻して登録する。% は %25 にして渡す
  printf '::add-mask::%s\n' "${url//\%/%25}"
fi
# 接続先や TLS の扱いを変えうる、PostgreSQL の環境変数は使わない
for name in $(compgen -e); do
  [[ "$name" != PG* ]] || unset "$name"
done

case "$action" in
  status) DATABASE_URL="$url" exec "$bin" migrate --status ;;
  migrate) DATABASE_URL="$url" exec "$bin" migrate ;;
  seed) DATABASE_URL="$url" DEMO_DATA=allow exec "$bin" seed ;;
esac
