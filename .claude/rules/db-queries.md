---
paths:
  - "backend/**/*.go"
---

# DB の読み取り（Go の API）

本番の DB（Prisma Postgres）は、操作の回数に上限がある。API の URL は公開なので、呼ばれる回数で DB への問い合わせが増えないようにする。

- GET の読み取りは `cachedStore`（`backend/cache.go`）を通す。`store` に読み取りを足したら、`cachedStore` で結果を覚え、`backend/cache_test.go` で呼び出しの回数を確かめる。
- id を指定する読み取りは、覚えた一覧から返す。
- `/health` は DB を読まない。
- ループの中で DB を呼ばない（まとめて読んで、`groupBy` で分ける）。
- 書き込みを足したら、結果が変わる読み取りの `forget` を呼ぶ。
