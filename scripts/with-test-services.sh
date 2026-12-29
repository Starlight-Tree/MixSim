#!/usr/bin/env bash
# テスト用の DB（PostgreSQL 17）を、コマンドの間だけ動かす。開発コンテナの中で実行する: scripts/with-test-services.sh <コマンド...>
#   例: cd backend && ../scripts/with-test-services.sh go test -race -count=1 ./...
# 一時の PostgreSQL を起動し、接続先（TEST_DATABASE_URL）を、コマンドにだけ渡す。コマンドが終わるか、止められる（Ctrl+C など）と、
# DB を止めて、置き場を消す。終了コードは、コマンドのもの。実行ごとに別の DB なので、前のテストの中身は残らない。
# scripts/verify.sh は、自分でここを通る。CI は通らない（ワークフローが用意する）。形は StoreChat の同じ名前のスクリプトと同じ。
set -euo pipefail

if [ "$#" = 0 ]; then
  echo "使い方: scripts/with-test-services.sh <コマンド...>" >&2
  exit 2
fi

pg=/usr/lib/postgresql/17/bin
if [ ! -x "$pg/initdb" ]; then
  echo "PostgreSQL 17 のサーバーがありません。開発コンテナの中で実行してください（.devcontainer/Dockerfile が入れる。古いコンテナは作り直す）。" >&2
  exit 1
fi

work="$(mktemp -d "${TMPDIR:-/tmp}/test-services.XXXXXX")"
command_pid=""

# running は、子のプロセスが動いているかを返す。終わった子は、wait するまで Z（ゾンビ）で残るので、状態を見る。
running() {
  case "$(ps -o stat= -p "$1" 2> /dev/null)" in "" | Z*) return 1 ;; esac
}

# stop_group は、プロセスグループを止める。5 秒待っても先頭のプロセスが終わらなければ、強制終了する。
stop_group() {
  local pid="$1"
  kill -TERM -- "-$pid" 2> /dev/null || true
  for _ in $(seq 50); do
    running "$pid" || break
    sleep 0.1
  done
  kill -KILL -- "-$pid" 2> /dev/null || true
  wait "$pid" 2> /dev/null || true
}

cleanup() {
  trap '' HUP INT TERM # 片付けの途中では、止めさせない
  [ -z "$command_pid" ] || stop_group "$command_pid"
  if [ -f "$work/db/postmaster.pid" ]; then
    "$pg/pg_ctl" -D "$work/db" -m immediate -w -t 10 stop > /dev/null 2>&1 || true
  fi
  rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

# free_port は、使われていない番号を、決まった番号から順に探す。
# ふだんは同じ番号になるので、接続先が変わらず、go test は前の結果を使い回せる。
free_port() {
  local port="$1"
  while (exec 3<> "/dev/tcp/127.0.0.1/$port") 2> /dev/null; do
    port=$((port + 1))
  done
  echo "$port"
}

# 番号を選んでから待ち受けが始まるまでは、ほかの実行を待たせる（同じ番号を選ばせない）
exec 9> /tmp/test-services.lock
flock 9
db_port="$(free_port 15432)"

# 一時の PostgreSQL。中身は使い捨てなので、ディスクへの書き出しを待たない。
# 時刻（UTC）と文字の並び（en_US.UTF-8）は、CI の postgres のイメージと同じにする。認証は無いが、待ち受けるのは 127.0.0.1 だけ
"$pg/initdb" -D "$work/db" -U postgres -A trust --no-sync --no-instructions --locale=en_US.UTF-8 -E UTF8 > "$work/db.log" 2>&1 || {
  cat "$work/db.log" >&2
  exit 1
}
cat >> "$work/db/postgresql.conf" << CONF
listen_addresses = '127.0.0.1'
port = $db_port
unix_socket_directories = '$work'
timezone = 'UTC'
fsync = off
synchronous_commit = off
full_page_writes = off
CONF
"$pg/pg_ctl" -D "$work/db" -l "$work/db.log" -w -t 30 start > /dev/null 9>&- || {
  cat "$work/db.log" >&2
  exit 1
}
exec 9>&- # ここからは、ほかの実行も番号を選べる

# コマンドは、別のプロセスグループで動かす（止められたときに、その子のプロセスごと止めるため）。
# 背景で動かすと、bash が SIGINT を無視させ、標準入力を閉じるので、どちらも元に戻す
(
  trap - INT QUIT
  TEST_DATABASE_URL="postgresql://postgres@127.0.0.1:$db_port/postgres" WITH_TEST_SERVICES=1 exec setsid "$@"
) <&0 &
command_pid=$!
status=0
wait "$command_pid" || status=$?
command_pid=""
exit "$status"
