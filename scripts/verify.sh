#!/usr/bin/env bash
# 検査の入口。CI（.github/workflows/ci.yml）に近い検査を、1 コマンドで流す（ShopOrder の scripts/verify.sh と同じ形）。
#
#   scripts/verify.sh [backend|predictor|frontend|lint|all]...     （引数なし = all。複数指定できる）
#
# 段（CI のジョブとの対応）:
#   backend   CI の backend ジョブ。gofmt・go vet・`go test -race -count=1 -v ./...` と、スキップが 1 件でもあれば落とす検査
#   predictor CI の predictor ジョブ（同じ物を呼ぶ）。pytest を、predictor/Dockerfile と同じ版の Python のコンテナで流す（部品は毎回 pip で入れる）
#   frontend  CI の frontend ジョブ。npm test → build → typecheck（この順。typecheck は build の後）
#   lint      版の整合（scripts/check-versions.sh）と、docker-compose.yml の構文検査（.env は読まない）
#
# CI と違う点（合格しても「CI と同じ」とは言えない）:
#   - 依存の導入（npm ci）と、backend イメージのビルドはしない。Go（go.mod の版以上）と frontend/node_modules は先に用意する
#     （開発コンテナには両方の道具がある。ホストの node_modules は空のことがある）。
#   - Postgres サーバーの版（CI は 18。手元の使い捨ての DB は 17）は見ない。
#
# 環境変数:
#   TEST_DATABASE_URL  backend が使う、使い捨ての Postgres 17（DROP DATABASE IF EXISTS → CREATE をするので、テスト用のサーバーに向ける）。
#                      開発コンテナでは、渡さなくてよい（scripts/with-test-services.sh を通して流し直し、この検査の間だけ DB を動かす）。
#                      渡すときは、ホストが localhost / 127.0.0.1 / ::1 でなければ流さない。使い捨てのサーバーなら、
#                      VERIFY_ALLOW_REMOTE_DB にそのホスト名を入れる（完全一致。1 などの「全部許す」値は効かない）
#   GO                 go の実行ファイル（既定は PATH の go）
#
# 流せない段は「未実行」と出す。合格とは数えない。失敗しても残りの段は流し、最後にまとめて出す。
# 終了コード: 0 = すべて実行して合格 / 1 = 失敗あり / 2 = 失敗は無いが未実行がある / 64 = 引数の誤り
set -uo pipefail

root="$(git rev-parse --show-toplevel)"
cd "$root"

groups=()
for a in "$@"; do
  case "$a" in
    backend | predictor | frontend | lint | all) groups+=("$a") ;;
    -h | --help) sed -n '2,/^set -uo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) printf '不明な引数: %s（backend|predictor|frontend|lint|all）\n' "$a" >&2; exit 64 ;;
  esac
done
[[ ${#groups[@]} -gt 0 ]] || groups=(all)
wants() { local g; for g in "${groups[@]}"; do [[ "$g" == all || "$g" == "$1" ]] && return 0; done; return 1; }

# DB を使う段は、テスト用の DB をこの検査の間だけ動かす入口（scripts/with-test-services.sh）を通して、流し直す。
# 接続先が渡されているときと、Postgres のサーバーが無いところ（ホスト）では、流し直さない。
if wants backend && [[ -z "${TEST_DATABASE_URL:-}" && -x /usr/lib/postgresql/17/bin/initdb ]]; then
  exec scripts/with-test-services.sh scripts/verify.sh "$@"
fi

# 空の配列で初期化する（`declare -a` だけだと、bash 5.2 で `${#failed[@]}` が set -u に引っかかる）
passed=() failed=() skipped=()
log="$(mktemp -t mixsim-verify.XXXXXX)"
trap 'rm -f "$log"' EXIT

record() { # 段の名前, 終了コード
  if [[ "$2" -eq 0 ]]; then passed+=("$1"); else failed+=("$1"); printf -- '--- %s の出力の末尾 ---\n' "$1"; tail -n 25 "$log"; fi
}

if wants backend; then
  go_bin="${GO:-go}"
  url="${TEST_DATABASE_URL:-}"
  host="$(printf '%s' "$url" | sed -E 's#^[a-z+]+://([^@/]*@)?(\[[^]]*\]|[^:/?]*).*#\2#')"
  if [[ -z "$url" ]]; then
    skipped+=("backend: TEST_DATABASE_URL が未設定")
  elif ! command -v "$go_bin" >/dev/null 2>&1; then
    skipped+=("backend: $go_bin が無い（開発コンテナで流す。版は backend/go.mod）")
  elif [[ "$host" != localhost && "$host" != 127.0.0.1 && "$host" != "[::1]" && ( -z "$host" || "${VERIFY_ALLOW_REMOTE_DB:-}" != "$host" ) ]]; then
    skipped+=("backend: TEST_DATABASE_URL のホストが localhost ではない（テスト用のサーバー以外へは流さない。使い捨てなら VERIFY_ALLOW_REMOTE_DB にそのホスト名を入れる）")
  else
    (
      cd backend
      unformatted="$(gofmt -l .)"
      if [[ -n "$unformatted" ]]; then printf 'gofmt で整えていないファイル:\n%s\n' "$unformatted"; exit 1; fi
      "$go_bin" vet ./... && "$go_bin" test -race -count=1 -v ./...
    ) >"$log" 2>&1
    code=$?
    if [[ $code -eq 0 ]] && grep -qE '^[[:space:]]*--- SKIP' "$log"; then
      printf 'スキップされたテストがある（DB の設定などを確かめる）\n' >>"$log"; code=1
    fi
    record backend "$code"
  fi
fi

if wants predictor; then
  if ! command -v docker >/dev/null 2>&1; then
    skipped+=("predictor: docker が無い（ホストで流す。開発コンテナには Docker が無い）")
  else
    # backend/seed は、サンプルデータの値と、学習データの SQL を照合するのに使う
    docker run --rm -e PYTHONDONTWRITEBYTECODE=1 \
      -v "$root/predictor:/work/predictor:ro" -v "$root/backend/seed:/work/backend/seed:ro" -w /work/predictor \
      "$(awk '/^FROM python:/ {print $2; exit}' predictor/Dockerfile)" \
      sh -c 'pip install -q --root-user-action=ignore --disable-pip-version-check -r requirements-dev.txt && python -m pytest -q -p no:cacheprovider' >"$log" 2>&1
    record predictor $?
  fi
fi

if wants frontend; then
  # Compose の frontend は node_modules を空のフォルダーとしてホストに作る。中身（vitest）があるかで見る
  if [[ ! -x frontend/node_modules/.bin/vitest ]]; then
    skipped+=("frontend: frontend/node_modules に依存が入っていない（開発コンテナで npm ci をする）")
  else
    ( cd frontend && CI=true npm test && npm run build && npm run typecheck ) >"$log" 2>&1
    record frontend $?
  fi
fi

if wants lint; then
  if ! command -v docker >/dev/null 2>&1; then
    ( scripts/check-versions.sh ) >"$log" 2>&1
    record "lint（版の整合）" $?
    skipped+=("lint: docker が無いので、docker-compose.yml の構文は未確認（開発コンテナには Docker が無い）")
  else
    ( scripts/check-versions.sh && docker compose --env-file /dev/null -f docker-compose.yml config --quiet ) >"$log" 2>&1
    record lint $?
  fi
fi

printf '\n== 結果 ==\n'
for x in "${passed[@]:-}"; do [[ -n "$x" ]] && printf '合格    %s\n' "$x"; done
for x in "${failed[@]:-}"; do [[ -n "$x" ]] && printf '失敗    %s\n' "$x"; done
for x in "${skipped[@]:-}"; do [[ -n "$x" ]] && printf '未実行  %s\n' "$x"; done
[[ ${#failed[@]} -eq 0 ]] || exit 1
[[ ${#skipped[@]} -eq 0 ]] || exit 2
exit 0
