# MixSim

[![CI](https://github.com/Starlight-Tree/MixSim/actions/workflows/ci.yml/badge.svg)](https://github.com/Starlight-Tree/MixSim/actions/workflows/ci.yml)

[English](README.md) | 日本語

材料の配合と物性を見るアプリです（Next.js・Go の REST API・PostgreSQL）。題材は断熱コンクリート（パーライトコンクリート）です。

**[Live demo](https://mixsim.starlight-tree.workers.dev)**（画面は Cloudflare Workers、Go の API は Cloud Run、データは Prisma Postgres で動いています）。ログインなしで試せます。自由入力のチャットだけ、Google でのログインが必要です。

**値はすべて架空です（実測値・推奨の配合・規格値・製品値ではありません）。設計や施工には使わないでください。**

| ガイドモード | シミュレーションレポート |
|---|---|
| <a href="docs/images/guide.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/guide-dark.png"><img alt="ガイドモードの結果。選んだ配合を練る量と、使う材料の量と荷姿の表" src="docs/images/guide.png"></picture></a> | <a href="docs/images/report.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/report-dark.png"><img alt="A3 横の紙の形で出るシミュレーションレポート。配合・練る量・使う材料と買う金額" src="docs/images/report.png"></picture></a> |

| 配合マスタ | 物性データ |
|---|---|
| <a href="docs/images/mixes.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/mixes-dark.png"><img alt="配合マスタの画面。種類ごとの配合と、1 m³ あたりの材料の量の一覧" src="docs/images/mixes.png"></picture></a> | <a href="docs/images/properties.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/properties-dark.png"><img alt="物性データの相関グラフ。配合ごとの比重と圧縮強度の関係と、近似直線" src="docs/images/properties.png"></picture></a> |

## 特徴

- **チャット:** 材料や配合について、文章で質問できます（Google ログインが必要）。AI（Gemini）は質問を決まった操作に直すだけで、数値と表は API（Go）が計算します。1 日の回数に上限があります。
- **ガイドモード:** 性能を選ぶと、配合の候補と材料の量が出ます（コンクリートのみ）。最後に、A3 横 1 枚のシミュレーションレポート（金額・1 m³ の配合・熱伝導率と強度の図）を作り、PDF で保存できます。「レポート」タブから開き直せます（ブラウザーにだけ残ります）。計算は API（Go）で、AI もログインも使いません。
- **配合マスタ・材料マスタ:** 一覧と詳細を表示します。
- **物性データ:** コンクリートと保温材を表とグラフで比べます。

## クイックスタート

Docker が必要です。初めての環境では、データベースを作ってから起動します。

```bash
docker compose up -d db
docker compose run --rm --build migrate
docker compose run --rm --build seed
docker compose up -d --build
```

<http://localhost:3600/> を開きます（API は <http://localhost:8600/health>）。データベースは開発専用で、ポートは公開しません。2 回目からは `docker compose up -d` だけです。

テストは開発コンテナ（`.devcontainer/`）で `scripts/verify.sh` を流します（[docs/development.md](docs/development.md) 参照）。

## アーキテクチャ

### ローカル

```mermaid
flowchart LR
    B[ブラウザー] --> F["Next.js<br/>サーバー<br/>:3600"]
    F -->|REST API で読み取り| A["Go の API<br/>:8600"]
    A --> D[("PostgreSQL 17<br/>ポート非公開")]
    M["migrate / seed<br/>（単発のコンテナ）"] -->|表の作成とサンプルデータ| D
```

Docker Compose が、データベース・API・画面を動かします（手順は「クイックスタート」）。

### 本番（Cloudflare Workers と Cloud Run）

```mermaid
flowchart LR
    B[ブラウザー] --> W["Next.js<br/>サーバー<br/>Cloudflare Workers"]
    W -->|REST API で読み取り| A["Go の API<br/>Cloud Run"]
    A -->|読み取りと材料の登録| D[("PostgreSQL<br/>Prisma Postgres")]
    T["api migrate / api seed<br/>GitHub Actions（手動）"] -->|表の作成とサンプルデータ| D
    W -->|ログイン| G[Google]
    W -->|"ログインの表<br/>Hyperdrive 経由"| D
    A -.->|"JWT の検証の<br/>鍵を取得"| W
```

画面は、開くたびに Next.js のサーバーが API からデータを読んで作ります。API の書き込みは材料の登録だけで、許可した人が JWT を付けて API を直接呼びます（画面に入力欄はありません）。

公開中の版は Google でログインできますが、登録を許可する人を設定していないので、材料は登録できません。

## ドキュメント

文書は日本語です。

| 文書 | 内容 |
|---|---|
| [docs/development.md](docs/development.md) | 開発コンテナ、ログイン、検査、公開（配備）、データの変え方 |
| [docs/api.md](docs/api.md) | REST API |
| [backend/migrations/0001_schema.sql](backend/migrations/0001_schema.sql) | テーブルとビュー（サンプルデータは [backend/seed/seed.sql](backend/seed/seed.sql)） |
| [docs/er-diagram.md](docs/er-diagram.md) | ER 図 |
| [design-note.md](design-note.md) | API の設計メモ |

## このリポジトリについて

ポートフォリオとして公開している個人開発で、Go の REST API と画面を 1 つの Web アプリにまとめること、接続情報の扱い、書き込みを許可した人に限ること、クラウドでの公開を試すために作りました。秘密情報と本番の資格情報は含みません（`.env` は Git の管理外で、`.env.example` だけを置いています）。配備の仕組みを示すため、設定ファイル（URL などの公開してよい値を含む）は含めています。パターンによる秘密の検査は、完全な保証ではありません。

## ライセンス

[MIT](LICENSE)

レポートの PDF に埋め込む日本語フォント BIZ UDPGothic は、[SIL Open Font License 1.1](backend/internal/reportpdf/fonts/OFL.txt) です。
