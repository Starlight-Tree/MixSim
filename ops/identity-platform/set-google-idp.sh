#!/usr/bin/env bash
# Identity Platform の「Google でログイン」の設定（OAuth クライアントの ID とシークレット）を入れる。
#
#   ops/identity-platform/set-google-idp.sh [--dry-run]
#
# 値の元は、Secret Manager の google-client-id と google-client-secret（どちらも最新の版）。
# 値は、画面・ログ・ファイル・コマンドの引数・環境変数のどこにも出さない（Python のプロセスの中だけを通り、Google へ HTTPS で送る）。
# Terraform に任せないのは、シークレットが Terraform の状態ファイルに入るため。
# 設定が無ければ作り、あれば値を入れ直す（冪等）。先に terraform apply で、Identity Platform の設定（identity_platform.tf）を作っておく。
#
# 本番に書き込む。実行の前に、中身を読むこと。--dry-run は、読み取りだけを行い、何をするかを表示して終わる（値は読まない）。
set -euo pipefail

PROJECT=portfolio-apps-2026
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
    *) die "使い方: ops/identity-platform/set-google-idp.sh [--dry-run]" ;;
  esac
done
DRY_RUN="$dry_run"
export DRY_RUN

command -v gcloud >/dev/null || die "gcloud が見つかりません。"
command -v python3 >/dev/null || die "python3 が見つかりません。"

# 閲覧専用のサービスアカウントになりすます設定（CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT）が環境にあっても、本人の資格情報で流す（Python の中で外す）
python3 -I - <<'PY'
import json
import os
import subprocess
import sys
import urllib.error
import urllib.request

PROJECT = os.environ["PROJECT"]
DRY = os.environ["DRY_RUN"] == "1"
SECRETS = ("google-client-id", "google-client-secret")
BASE = f"https://identitytoolkit.googleapis.com/admin/v2/projects/{PROJECT}/defaultSupportedIdpConfigs"
ENV = {k: v for k, v in os.environ.items() if k not in ("CLOUDSDK_AUTH_IMPERSONATE_SERVICE_ACCOUNT", "CLOUDSDK_AUTH_ACCESS_TOKEN_FILE")}


def die(message):
    print(message, file=sys.stderr)
    sys.exit(1)


def gcloud(*args):
    result = subprocess.run(
        ["gcloud", *args, f"--project={PROJECT}", f"--billing-project={PROJECT}"],
        env=ENV, capture_output=True, text=True, stdin=subprocess.DEVNULL,
    )
    if result.returncode != 0:
        # gcloud のエラーの文は出さない（値は含まないが、確かめられないものを画面に出さない）
        die(f"gcloud {' '.join(args[:3])} が失敗しました（終了コード {result.returncode}）。")
    return result.stdout


def call(method, url, token, body=None):
    data = None if body is None else json.dumps(body).encode()
    request = urllib.request.Request(url, data=data, method=method, headers={
        "Authorization": f"Bearer {token}",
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


print("== Secret の版（値は読まない）")
for name in SECRETS:
    states = [state.upper() for state in gcloud("secrets", "versions", "list", name, "--format=value(state)").split()]
    if "ENABLED" not in states:
        die(f"Secret {name} に、有効な版がありません。")
    print(f"  {name}: 有効な版あり")

token = gcloud("auth", "print-access-token").strip()
print("== Identity Platform の Google の設定")
status, existing = call("GET", f"{BASE}/google.com", token)
if status == 200:
    exists = True
    print("  今の状態: ある（値は表示しない）")
elif status == 404 or (status == 400 and existing.get("error", {}).get("message") == "CONFIGURATION_NOT_FOUND"):
    exists = False
    print("  今の状態: まだ無い")
else:
    die(f"  設定を読めません（HTTP {status}。{short_error(existing)}）。先に terraform apply で Identity Platform の設定を作ってください。")
del existing  # clientSecret を含みうる

if DRY:
    print(f"  --dry-run: {'値を入れ直します（PATCH）' if exists else '作ります（POST）'}。書き込みはしません。")
    sys.exit(0)

client_id = gcloud("secrets", "versions", "access", "latest", f"--secret={SECRETS[0]}").strip()
client_secret = gcloud("secrets", "versions", "access", "latest", f"--secret={SECRETS[1]}").strip()
if not client_id or not client_secret:
    die("Secret の値が空です。")
body = {"name": f"projects/{PROJECT}/defaultSupportedIdpConfigs/google.com", "enabled": True, "clientId": client_id, "clientSecret": client_secret}
if exists:
    status, payload = call("PATCH", f"{BASE}/google.com?updateMask=enabled,clientId,clientSecret", token, body)
else:
    status, payload = call("POST", f"{BASE}?idpId=google.com", token, body)
del body, client_secret
if status != 200:
    die(f"  書き込みに失敗しました（HTTP {status}。{short_error(payload)}）。")

# 読み直して確かめる（値は表示せず、同じかどうかだけ）
status, after = call("GET", f"{BASE}/google.com", token)
if status != 200 or after.get("enabled") is not True or after.get("clientId") != client_id:
    die("  書き込んだ内容を確かめられませんでした。")
print("  設定しました（有効・クライアント ID が Secret と同じ）。")
PY
