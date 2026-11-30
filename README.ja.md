# MixSim

[English](README.md) | 日本語

材料の配合と物性を見るアプリです（Next.js・Go の REST API・PostgreSQL）。題材は断熱コンクリート（パーライトコンクリート）です。

**値はすべて架空です（実測値・推奨の配合・規格値・製品値ではありません）。設計や施工には使わないでください。**

| ガイドモード | 配合マスタ |
|---|---|
| <a href="docs/images/guide.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/guide-dark.png"><img alt="ガイドモードの結果。選んだ配合を練る量と、使う材料の量と荷姿の表" src="docs/images/guide.png"></picture></a> | <a href="docs/images/mixes.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/mixes-dark.png"><img alt="配合マスタの画面。種類ごとの配合と、1 m³ あたりの材料の量の一覧" src="docs/images/mixes.png"></picture></a> |

## 特徴

- **チャット（モック）:** 決まった聞き方で質問できます。AI と SQL は動きません。
- **ガイドモード（モック）:** 性能を選ぶと、配合の候補と材料の量が出ます（コンクリートのみ）。
- **配合マスタ・材料マスタ:** 一覧と詳細を表示します。
- **物性データ:** コンクリートと保温材を表とグラフで比べます。

## アーキテクチャ

```mermaid
flowchart LR
    B[ブラウザー] --> W[Next.js のサーバー]
    W -->|REST API| A[Go の API]
    A -->|読み取りだけ| D[(PostgreSQL)]
    T[api migrate / api seed] -->|表の作成とサンプルデータ| D
```

画面は、開くたびに Next.js のサーバーが API からデータを読んで作ります。

## クイックスタート

Docker が必要です。初めての環境では、データベースを作ってから起動します。

```bash
docker compose up -d db
docker compose run --rm --build migrate
docker compose run --rm --build seed
docker compose up -d --build
```

<http://localhost:3600/> を開きます（API は <http://localhost:8600/health>）。データベースは開発専用で、ポートは公開しません。2 回目からは `docker compose up -d` だけです。

## ドキュメント

文書は日本語です。

| 文書 | 内容 |
|---|---|
| [docs/development.md](docs/development.md) | 開発コンテナ、検査、データの変え方 |
| [docs/api.md](docs/api.md) | REST API |
| [backend/migrations/0001_schema.sql](backend/migrations/0001_schema.sql) | テーブルとビュー（サンプルデータは [backend/seed/seed.sql](backend/seed/seed.sql)） |
| [docs/er-diagram.md](docs/er-diagram.md) | ER 図 |
| [design-note.md](design-note.md) | データベースの設計メモ |

## ライセンス

[MIT](LICENSE)
