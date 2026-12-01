#!/usr/bin/env bash
# Playwright の公式 MCP（playwright）を、user スコープ（~/.claude/.claude.json）に入れる。作りは register-infisical-mcp.sh と同じ。
# DocuNavi は同じ名前・引数の登録を持つが、登録のスクリプトは無い。MixSim は登録の無い状態から始めるので、起動のたびに postStartCommand が呼ぶ。
#
# ・版は install-playwright.sh の PLAYWRIGHT_VERSION と組で上げる（MCP が依存する playwright と同じ版でないと、Chromium のリビジョンが合わない）。
# ・--isolated: ブラウザーのプロフィール（Cookie など）をディスクに残さない。
# ・.mcp.json（コミットされる共有の定義）には入れない。
# ・claude の実体が出てくるまで 5 秒おきに待つ（REGISTER_PLAYWRIGHT_MCP_WAIT_TRIES。既定 60 回）。見つからなくても失敗にしない。
# ・何度実行しても同じ（同じ名前が登録済みなら何もしない。版を上げたときは、先に登録を消す。手順は README.md の「開発環境のブラウザー確認」）。
# ・このイメージに claude の CLI は無い。拡張の実体（find_claude の結果）を使う。

NAME=playwright
PACKAGE=@playwright/mcp@0.0.83

find_claude() {
  ls -d "$HOME"/.vscode-server/extensions/anthropic.claude-code-*/resources/native-binary/claude 2>/dev/null | sort -V | tail -1
}

claude_bin=""
tries="${REGISTER_PLAYWRIGHT_MCP_WAIT_TRIES:-60}"
case "$tries" in ''|*[!0-9]*) tries=60 ;; esac
for _ in $(seq 1 "$tries"); do
  claude_bin=$(find_claude)
  [ -n "$claude_bin" ] && break
  sleep 5
done

if [ -z "$claude_bin" ]; then
  echo "register-playwright-mcp: claude の実体が見つかりません。拡張が入ってから bash .devcontainer/register-playwright-mcp.sh を実行してください。"
  exit 0
fi

if "$claude_bin" mcp get "$NAME" >/dev/null 2>&1; then
  echo "register-playwright-mcp: $NAME は登録済みです。"
  exit 0
fi

if "$claude_bin" mcp add --scope user "$NAME" -- npx -y "$PACKAGE" --headless --browser chromium --isolated; then
  echo "register-playwright-mcp: $NAME を登録しました。新しいセッションから使えます。"
else
  echo "register-playwright-mcp: 登録に失敗しました。手で実行してください: $claude_bin mcp add --scope user $NAME -- npx -y $PACKAGE --headless --browser chromium --isolated"
fi
exit 0
