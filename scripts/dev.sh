#!/usr/bin/env bash
# 手元で画面と API を動かす。開発コンテナの中で実行する: scripts/dev.sh → http://localhost:3600（API は 8600。止めるときは Ctrl+C）
#
# 起動のたびに、画面の依存（変わったときだけ npm ci）・API のビルド・DB の表の作成（migrate）・サンプルデータの投入（表が空のときだけ）を流す。
# 画面は next dev なので、保存すると反映する。Go（backend/）は、scripts/dev.sh watch なら、保存すると Air がビルドして API を入れ替える。
# 引数なしは、Go を変えたら起動し直す。DB の表とサンプルデータを変えたときは、どちらも起動し直す。
# 予測のサービス（predictor/）は別のコンテナで動く。変えたときは、ホストで docker compose up -d --build predictor を流す。
# 接続先などの値は、開発コンテナの環境変数から読む（.devcontainer/docker-compose.yml）。
set -euo pipefail
cd "$(dirname "$0")/.."
mode="${1:-}"
case "$mode" in
  "" | watch) ;;
  *)
    echo "使い方: scripts/dev.sh [watch]" >&2
    exit 2
    ;;
esac
: "${DATABASE_URL:?開発コンテナの中で実行してください}"

# AI のキーは API にだけ渡す。ほかの手順（npm ci・build・migrate・seed・画面）に引き継がせないよう、先に抜いておく
anthropic_key="${MIXSIM_ANTHROPIC_API_KEY:-}"
gemini_key="${MIXSIM_GEMINI_API_KEY:-}"
unset MIXSIM_ANTHROPIC_API_KEY MIXSIM_GEMINI_API_KEY ANTHROPIC_API_KEY GEMINI_API_KEY

work="$(mktemp -d)"
groups=() # API と画面。子のプロセスも残さないよう、プロセスグループごと止める
cleanup() {
  for pid in "${groups[@]:-}"; do
    [ -n "$pid" ] && kill -- "-$pid" 2>/dev/null || true
  done
  wait 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# watch が使う Air。版を固定する。入っていれば取得しない（取得は、開発コンテナを作り直したあとの 1 回だけ。2 回目からは、回線が無くても起動できる）
air="$(go env GOPATH)/bin/air"
if [ "$mode" = watch ] && ! grep -qF 'github.com/air-verse/air	v1.67.5' <<< "$(go version -m "$air" 2> /dev/null)"; then
  GOBIN="${air%/*}" go install github.com/air-verse/air@v1.67.5
fi

# 画面の依存は、package.json とロックが変わったときだけ入れ直す（docker-compose.yml の frontend と同じ）
(
  cd frontend
  stamp=node_modules/.deps-sha256
  want="$(cat package.json package-lock.json | sha256sum | cut -d' ' -f1)"
  if [ "$(cat "$stamp" 2>/dev/null || true)" != "$want" ]; then
    npm ci --no-audit --no-fund
    echo "$want" > "$stamp"
  fi
)

(cd backend && go build -buildvcs=false -o "$work/api" .)
"$work/api" migrate
DEMO_DATA=allow "$work/api" seed

(
  export PORT=8600 ANTHROPIC_API_KEY="$anthropic_key" ANTHROPIC_MODEL="${MIXSIM_ANTHROPIC_MODEL:-}" GEMINI_API_KEY="$gemini_key"
  if [ "$mode" = watch ]; then
    # Air が backend/ の .go を見張り、ビルドして API を入れ替える（設定は scripts/air.toml）。ビルドには、AI のキーを渡さない
    cd backend
    exec setsid "$air" -c ../scripts/air.toml --tmp_dir "$work/air" \
      --build.cmd "env -u ANTHROPIC_API_KEY -u GEMINI_API_KEY go build -buildvcs=false -ldflags=-w -o $work/api ." --build.entrypoint "$work/api"
  fi
  exec setsid "$work/api"
) &
groups+=("$!")
unset anthropic_key gemini_key
(cd frontend && API_BASE_URL=http://localhost:8600 exec setsid npm run dev -- --hostname 0.0.0.0 --port 3600) &
groups+=("$!")

echo "http://localhost:3600 を開いてください（止めるときは Ctrl+C）。"
[ "$mode" != watch ] || echo "Go と画面は、保存すると入れ替わります。DB の表・サンプルデータを変えたときは、起動し直してください。"
# どちらかが終わったら、残りも止める
wait -n || true
echo "API か画面が終わったので、全部止めます。" >&2
exit 1
