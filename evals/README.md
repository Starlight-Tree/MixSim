# チャットの評価の流し方

自由入力が、質問ごとに期待した種類の返事になるかを測ります。質問と期待は [chat_op_cases.json](chat_op_cases.json)、実行するのは [run_chat_ops.py](run_chat_ops.py) です。なぜこう測るか、限界は何かは [docs/chat-eval.md](../docs/chat-eval.md) にあります。

- 判定するのは、返事の種類（`reply.kind`）、読み取った条件の見出し（`understood`）、例のボタンの数（3 つまで）です。**返事の本文は測りません。** 固定の文は、API のテスト `backend/chat_copy_test.go` が規則で点検します。
- `"after": "guide_done"` の質問は、ガイドを結果まで進めた状態で送ります（進めるのはボタンの操作だけで、AI も回数も使いません）。この質問は、確認の質問が付かないことも見ます。`"actions"` があれば、返事のボタンの見出しがそれと一致するかも見ます。
- 手元の API（既定 `http://127.0.0.1:8600`）だけに送ります。ログインは要りません（未ログインの枠を使います）。会話は保存されません。
- AI の呼び出しは 1 問につき 1 回です。短時間の連打は 1 分 6 回までなので、質問の間隔は既定で 11 秒です。

## 実行

```bash
python3 evals/run_chat_ops.py              # 何も送らず、件数と所要時間だけを出す
python3 evals/run_chat_ops.py --run        # 実際の AI に送る（Claude API は有料。送るのは架空のデータと試しの発話だけ）
python3 evals/run_chat_ops.py --run --only oos-report --show-replies   # 1 問だけ、返事の見出しも出す
```

指示（`backend/chat_interpreter.go`）を変えたら、流し直します。期待は、結果を見てから緩めません。
