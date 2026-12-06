#!/usr/bin/env bash
# クイックログイン（デモ用の共有アカウント）の利用者を、Identity Platform に作る（あれば、パスワードと表示名を入れ直す。冪等）。
#
#   ops/identity-platform/create-demo-user.sh [--dry-run]
#
# メールアドレスとパスワードは、端末で聞く（パスワードは画面に出さず、2 回入れる）。コマンドの引数・ファイル・ログには残さない。
# 呼び出し側（端末の対話の手順）が、環境変数 DEMO_LOGIN_EMAIL・DEMO_LOGIN_PASSWORD を、この 1 回の実行にだけ渡したときは、聞かずにその値を使う（公開してよい値。親のシェルには残さない）。
# ここで入れた値を、画面のサーバーの環境変数 DEMO_LOGIN_EMAIL・DEMO_LOGIN_PASSWORD にも同じに入れる（ops/identity-platform/README.md）。
# 表示名は「デモ用アカウント」。ログイン中の画面の左下に、メールの代わりに出る。
# 先に terraform apply で、メール・パスワードのログインを有効にしておく（identity_platform.tf）。
#
# 本番に書き込む。実行の前に、中身を読むこと。--dry-run は、読み取りだけを行い、何をするかを表示して終わる（値は聞かない）。
set -euo pipefail

PROJECT=mixsim-app
export PROJECT

die() {
  printf '%s\n' "$1" >&2
  exit 1
}

dry_run=0
for a in "$@"; do
  case "$a" in
    --dry-run) dry_run=1 ;;
    -h | --help)
      sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    *) die "使い方: ops/identity-platform/create-demo-user.sh [--dry-run]" ;;
  esac
done
DRY_RUN="$dry_run"
export DRY_RUN

command -v gcloud >/dev/null || die "gcloud が見つかりません。"
command -v python3 >/dev/null || die "python3 が見つかりません。"

# 閲覧専用のサービスアカウントになりすます設定が環境にあっても、本人の資格情報で流す（Python の中で外す）。
# 入力は /dev/tty から読む（パスワードは getpass で、画面に出さない）
python3 -I - <<'PY'
import getpass
import json
import os
import subprocess
import sys
import urllib.error
import urllib.request

PROJECT = os.environ["PROJECT"]
DRY = os.environ["DRY_RUN"] == "1"
DISPLAY_NAME = "デモ用アカウント"
BASE = f"https://identitytoolkit.googleapis.com/v1/projects/{PROJECT}"
ENV = {k: v for k, v in os.environ.items() if k not in ("CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT", "CLOUDSDK_AUTH_ACCESS_TOKEN_FILE")}


def die(message):
    print(message, file=sys.stderr)
    sys.exit(1)


def token():
    result = subprocess.run(
        ["gcloud", "auth", "print-access-token", f"--project={PROJECT}", f"--billing-project={PROJECT}"],
        env=ENV, capture_output=True, text=True, stdin=subprocess.DEVNULL,
    )
    if result.returncode != 0 or not result.stdout.strip():
        die("アクセストークンを取れませんでした（gcloud auth login を確かめる）。")
    return result.stdout.strip()


def call(path, access, body):
    request = urllib.request.Request(f"{BASE}/{path}", data=json.dumps(body).encode(), method="POST", headers={
        "Authorization": f"Bearer {access}",
        "x-goog-user-project": PROJECT,
        "Content-Type": "application/json",
    })
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return response.status, json.loads(response.read() or b"{}")
    except urllib.error.HTTPError as error:
        try:
            payload = json.loads(error.read() or b"{}")
        except ValueError:
            payload = {}
        return error.code, payload


def short_error(payload):
    err = payload.get("error", {}) if isinstance(payload, dict) else {}
    return f"{err.get('status', '?')}: {str(err.get('message', ''))[:200]}"


access = token()

# メール・パスワードのログインが有効か（読み取り）
request = urllib.request.Request(f"https://identitytoolkit.googleapis.com/admin/v2/projects/{PROJECT}/config", headers={
    "Authorization": f"Bearer {access}", "x-goog-user-project": PROJECT,
})
try:
    with urllib.request.urlopen(request, timeout=30) as response:
        config = json.loads(response.read() or b"{}")
except urllib.error.HTTPError as error:
    die(f"Identity Platform の設定を読めません（HTTP {error.code}）。")
enabled = bool(config.get("signIn", {}).get("email", {}).get("enabled"))
print(f"== メール・パスワードのログイン: {'有効' if enabled else '無効（先に terraform apply）'}")
if not enabled:
    die("メール・パスワードのログインが無効です。先に terraform apply を行ってください。")

if DRY:
    print("  --dry-run: 実行すると、メールアドレスとパスワードを端末で聞き、利用者を作ります（あれば、パスワードと表示名を入れ直します）。書き込みはしません。")
    sys.exit(0)

email = os.environ.get("DEMO_LOGIN_EMAIL", "").strip().lower()
password = os.environ.get("DEMO_LOGIN_PASSWORD", "")
if email and password:
    print("  値は、呼び出し側から受け取りました（聞きません）")
else:
    try:
        tty = open("/dev/tty", "r+")
    except OSError:
        die("端末（/dev/tty）が無いので、値を聞けません。端末から流してください。")
    tty.write("デモ用アカウントのメールアドレス: ")
    tty.flush()
    email = tty.readline().strip().lower()
    password = getpass.getpass("パスワード（6 文字以上。画面には出ません）: ")
    again = getpass.getpass("もう一度: ")
    if password != again:
        die("パスワードが一致しません。")
    del again
if "@" not in email or " " in email or len(email) > 254:
    die("メールアドレスの形が正しくありません。")
if len(password) < 6:
    die("パスワードが 6 文字未満です。")

status, found = call("accounts:lookup", access, {"email": [email]})
users = found.get("users", []) if status == 200 else []
if status != 200:
    die(f"利用者を調べられません（HTTP {status}。{short_error(found)}）。")
if users:
    print("  今の状態: 利用者がある。パスワードと表示名を入れ直します")
    status, payload = call("accounts:update", access, {"localId": users[0]["localId"], "password": password, "displayName": DISPLAY_NAME})
else:
    print("  今の状態: 利用者がまだ無い。作ります")
    status, payload = call("accounts", access, {"email": email, "password": password, "displayName": DISPLAY_NAME})
del password
if status != 200:
    die(f"  書き込みに失敗しました（HTTP {status}。{short_error(payload)}）。")

# 読み直して確かめる（パスワードは見えない。ログインの方法と表示名だけ）
status, after = call("accounts:lookup", access, {"email": [email]})
user = (after.get("users") or [{}])[0] if status == 200 else {}
providers = [p.get("providerId") for p in user.get("providerUserInfo", [])]
if user.get("displayName") != DISPLAY_NAME or "password" not in providers:
    die("  書き込んだ内容を確かめられませんでした。")
print(f"  できました（ログインの方法: {', '.join(providers)}。表示名: {DISPLAY_NAME}）。")
PY
