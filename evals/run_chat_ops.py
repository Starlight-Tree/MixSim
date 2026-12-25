#!/usr/bin/env python3
"""自由入力が、質問ごとに期待した種類の返事になるかを測る。

手元で動いている API（既定 http://127.0.0.1:8600）に、1 問ずつ `POST /api/chat/turn` で送る。
判定するのは、返事の種類（`reply.kind`）・読み取った条件の見出し（`understood`）・例のボタンの数（3 つまで）だけ。
返事の本文は判定しない（固定の文は `backend/chat_copy_test.go` が規則で点検する。人が読むときは --show-replies）。

何も付けないと、送らずに件数だけを出す。送るのは --run。API は実際の AI（CHAT_PROVIDER の提供元）を呼ぶので、
質問文が提供元へ送られる（Claude API は有料。送るのは架空のデータと試しの発話だけ）。標準ライブラリだけで動く。
"""

from __future__ import annotations

import argparse
import json
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

CASES = Path(__file__).with_name("chat_op_cases.json")
LOCAL_HOSTS = {"127.0.0.1", "localhost", "::1"}
MAX_EXAMPLE_BUTTONS = 3
# 1 問で、AI の呼び出しは 1 回（発話 → 操作の翻訳）。短時間の連打は 1 分 6 回までなので、既定の間隔は 11 秒
CALLS_PER_QUESTION = 1
DEFAULT_INTERVAL = 11.0


def judge(case: dict, reply: dict) -> list[str]:
    """期待と違う点の一覧（空なら合格）。"""
    problems = []
    body = reply.get("reply") or {}
    kind = body.get("kind")
    if kind != case["kind"]:
        problems.append(f"種類: 期待 {case['kind']} / 実際 {kind}")
    labels = "".join(u.get("label", "") for u in reply.get("understood") or [])
    for want in case.get("understood", []):
        if want not in labels:
            problems.append(f"読み取った条件に「{want}」が無い（実際: {labels or 'なし'}）")
    labels = [a.get("label") for a in body.get("actions") or []]
    if kind in ("smalltalk", "out_of_scope", "clarify") and len(labels) > MAX_EXAMPLE_BUTTONS:
        problems.append(f"例のボタンが {len(labels)} 個（{MAX_EXAMPLE_BUTTONS} 個まで）")
    if "actions" in case and labels != case["actions"]:
        problems.append(f"ボタン: 期待 {case['actions']} / 実際 {labels}")
    if case.get("after") and body.get("question"):
        problems.append(f"確認の質問が付いている（{body.get('question')}）")
    return problems


def reach_guide_done(base: str, interval: float) -> dict:
    """ボタンの操作だけ（AI も回数も使わない）で、ガイドを結果まで進めて、その状態を返す。"""
    url = f"{base}/api/chat/turn"
    status, data = post(url, {"v": 1, "input": {"type": "op", "op": {"type": "start_guide"}}})
    for label in ("コンクリート", "高い断熱がほしい", "1 N/mm² 以上", None, "1 m³"):
        time.sleep(interval)
        actions = (data.get("reply") or {}).get("actions") or []
        action = next((a for a in actions if (a.get("group") == "choice" if label is None else a.get("label") == label)), None)
        if status != 200 or action is None:
            raise RuntimeError(f"ガイドを進められません（HTTP {status}、探したボタン: {label or '候補'}）")
        status, data = post(url, {"v": 1, "input": {"type": "op", "op": action["op"]}, "state": data["state"]})
    if status != 200 or (data.get("reply") or {}).get("kind") != "guide_result":
        raise RuntimeError("ガイドが結果まで進みませんでした")
    return data["state"]


def post(url: str, body: dict) -> tuple[int, dict]:
    data = json.dumps(body).encode()
    request = urllib.request.Request(url, data=data, headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(request, timeout=90) as res:
            return res.status, json.load(res)
    except urllib.error.HTTPError as e:
        try:
            return e.code, json.load(e)
        except ValueError:
            return e.code, {}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--run", action="store_true", help="API へ質問を送る（実際の AI を呼ぶ）")
    parser.add_argument("--base", default="http://127.0.0.1:8600", help="手元の API の URL")
    parser.add_argument("--interval", type=float, default=DEFAULT_INTERVAL, help="質問の間隔（秒）")
    parser.add_argument("--only", nargs="+", metavar="ID", help="この id の質問だけ")
    parser.add_argument("--show-replies", action="store_true", help="返事の見出しも出す（判定には使わない）")
    args = parser.parse_args()

    cases = json.loads(CASES.read_text(encoding="utf-8"))
    if args.only:
        unknown = set(args.only) - {c["id"] for c in cases}
        if unknown:
            parser.error(f"知らない id: {', '.join(sorted(unknown))}")
        cases = [c for c in cases if c["id"] in args.only]
    if urllib.parse.urlsplit(args.base).hostname not in LOCAL_HOSTS:
        parser.error("--base は手元の API（127.0.0.1・localhost）だけ")

    seconds = int(len(cases) * (args.interval + 3))
    print(f"質問 {len(cases)} 件（AI の呼び出しは約 {len(cases) * CALLS_PER_QUESTION} 回。所要は約 {seconds // 60} 分 {seconds % 60} 秒）")
    if not args.run:
        print("何も送っていません。送るには --run を付けます。")
        return 0

    passed = 0
    done_state: dict | None = None
    for i, case in enumerate(cases):
        if i:
            time.sleep(args.interval)
        headline = None
        try:
            body = {"v": 1, "input": {"type": "text", "text": case["question"]}}
            if case.get("after") == "guide_done":
                if done_state is None:
                    done_state = reach_guide_done(args.base, args.interval)
                body["state"] = done_state
            status, data = post(f"{args.base}/api/chat/turn", body)
            if status == 503 and data.get("code") == "chat_disabled":
                print("API の自由入力が無効です（CHAT_PROVIDER と、その提供元のキーを確かめてください）。", file=sys.stderr)
                return 2
            if status == 200:
                problems = judge(case, data)
                headline = (data.get("reply") or {}).get("headline")
            else:
                problems = [f"HTTP {status} {data.get('code', '')}".rstrip()]
        except (urllib.error.URLError, OSError, ValueError, RuntimeError) as e:
            problems = [f"通信の失敗: {e}"]
        passed += not problems
        print(f"{'合格  ' if not problems else '不合格'} {case['id']}" + (f"  {' / '.join(problems)}" if problems else ""), flush=True)
        if args.show_replies and headline is not None:
            print(f"       問: {case['question']}\n       答: {headline}", flush=True)

    print(f"結果: {passed}／{len(cases)} 件が合格")
    return 0 if passed == len(cases) else 1


if __name__ == "__main__":
    sys.exit(main())
