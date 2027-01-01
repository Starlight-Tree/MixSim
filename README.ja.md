# MixSim

[![CI](https://github.com/Starlight-Tree/MixSim/actions/workflows/ci.yml/badge.svg)](https://github.com/Starlight-Tree/MixSim/actions/workflows/ci.yml)

[English](README.md) | 日本語

材料の配合と物性を見るアプリです（Next.js・Go の REST API・PostgreSQL）。題材は断熱コンクリート（パーライトコンクリート）です。

**[公開中のアプリ](https://mixsim-475891118498.asia-northeast1.run.app)**（しばらくアクセスがないと、最初の表示に数秒かかります）

ログインなしで、自由入力のチャットまで試せます（ログインしていない人たちで、1 日の回数を分け合います）。

**デモ用アカウント**（メールアドレス / パスワード）

```text
admin@example.com
```

```text
StarlightDemo2026
```

**値はすべて架空です（実測値・推奨の配合・規格値・製品値ではありません）。設計や施工には使わないでください。**

| ガイドモード。選んだ配合を、どれだけ作るか |
|---|
| <a href="docs/images/guide.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/guide-dark.png"><img alt="ガイドモードの結果。選んだ配合を練る量と、使う材料の量と荷姿の表" src="docs/images/guide.png"></picture></a> |

| シミュレーションレポート | 物性データ |
|---|---|
| <a href="docs/images/report.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/report-dark.png"><img alt="A3 横の紙の形で出るシミュレーションレポート。配合・練る量・使う材料と買う金額" src="docs/images/report.png"></picture></a> | <a href="docs/images/properties.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/properties-dark.png"><img alt="物性データの相関グラフ。配合ごとの比重と圧縮強度の関係と、近似直線" src="docs/images/properties.png"></picture></a> |

## 特徴

- **チャット:** 材料や配合について、ログインなしで、文章で質問できます。AI（Claude API）は質問を決まった操作に直すだけで、数値と表は API（Go）が計算します。1 日の回数に上限があります。
- **ガイドモード:** 性能を選ぶと、配合の候補と材料の量が出ます（コンクリートのみ）。最後に、A3 横 1 枚のレポートを作り、PDF で保存できます。計算は API（Go）で、AI もログインも使いません。
- **配合マスタ・材料マスタ:** 一覧と詳細を表示します。
- **物性データ:** コンクリートと保温材を表とグラフで比べます。
- **物性の予測・配合の提案:** チャットで断熱コンクリートの配合を伝えると、絶乾比重・熱伝導率・圧縮強度の予測値と 95% の幅が出ます。目標（熱伝導率の上限・圧縮強度の下限）を伝えると、登録にない配合を 3 つまで提案します。予測値は、予測のサービス（Python）で学習したモデルが計算します。学習データは架空の値で、誤差は現実のコンクリートに対する精度ではありません。
- **測定値の登録・学習し直し:** 許可した人は、練混ぜと測定値を画面から登録できます。登録した値も入れて、予測のモデルを学習し直せます（前の版にも戻せます）。

測定値の登録と学習し直しは、公開中の版では使えません（理由は [docs/development.md](docs/development.md#公開中の構成)）。

## 開発方針

**AI 駆動開発です。決定は ADR に残し、チャットは評価で測っています。**

- **設計の判断:** クラウドの構成、ログイン、インフラの定義を ADR に残しています（[0001](docs/adr-0001-gcp-alloydb-express.md)・[0002](docs/adr-0002-identity-platform.md)・[0003](docs/adr-0003-terraform.md)・[0004](docs/adr-0004-prediction-service.md)）。
- **AI に任せる範囲:** チャットの AI は、質問を操作に直すだけです。数値・表・決まった返事の文は、Go が作ります（[docs/chat-eval.md](docs/chat-eval.md)）。
- **検証:** 開発コンテナで `scripts/verify.sh` を流します（Docker が要る段〔予測のテストなど〕は、ホストで流します）。プッシュのたびに CI でも流れます（[docs/development.md](docs/development.md)）。

## クイックスタート

Docker が必要です。初めての環境では、データベースを作ってから起動します。

```bash
docker compose up -d db
docker compose run --rm --build migrate
docker compose run --rm --build seed
docker compose up -d --build
```

<http://localhost:3610/> を開きます（API は <http://localhost:8610/health>）。データベースは開発専用で、ポートは公開しません。2 回目からは `docker compose up -d` だけです。

コードを変えるときは、開発コンテナの中で `scripts/dev.sh` を流し、<http://localhost:3600/> を開きます（[docs/development.md](docs/development.md#開発コンテナ)）。

## 仕組み

```mermaid
flowchart LR
    Q["質問<br/>（自由な文）"] --> L["AI<br/>（Claude API）<br/>決まった操作を<br/>選ぶ"]
    L --> A["Go の API<br/>数値と表を計算"]
    G["ガイドモード<br/>（AI なし）"] --> A
    A --> D[("PostgreSQL<br/>配合・材料・<br/>物性")]
    A --> R["返事・表・<br/>A3 のレポート（PDF）"]
```

ガイドモードは、AI を使わずに同じ API を呼びます。チャットの測り方は [docs/chat-eval.md](docs/chat-eval.md)。

## アーキテクチャ

### ローカル

```mermaid
flowchart LR
    B[ブラウザー] --> F["Next.js<br/>サーバー<br/>:3610"]
    F -->|REST API で読み取り| A["Go の API<br/>:8610"]
    A --> D[("PostgreSQL 17<br/>ポート非公開")]
    A -->|予測の計算| P["予測のサービス<br/>（Python）<br/>ポート非公開"]
    M["migrate / seed<br/>（単発の<br/>コンテナ）"] -->|表の作成とサンプルデータ| D
```

Docker Compose が、データベース・予測のサービス・API・画面を動かします（手順は「クイックスタート」）。開発のときは、API と画面が開発コンテナの中のプロセスになります（画面 3600・API 8600）。

予測のサービス（[predictor/](predictor/README.md)）は、物性の予測の学習と計算だけをする Python の HTTP サービスです（経路は [docs/api.md](docs/api.md)）。

### 本番（Google Cloud: Cloud Run と AlloyDB Express）

```mermaid
flowchart LR
    B[ブラウザー] --> W
    subgraph CW["Cloud Run: 画面"]
        W["Next.js サーバー<br/>（セッション Cookie）"]
    end
    subgraph CA["Cloud Run: API"]
        A["Go の API"] --> PA["AlloyDB Auth Proxy<br/>（サイドカー）"]
    end
    W -->|REST API で読み取り| A
    A -->|"予測の計算<br/>（ID トークン）"| P["Cloud Run: 予測のサービス<br/>（Python。呼べるのは API だけ）"]
    B -->|"Google ログイン<br/>（ID トークン）"| IP["Identity Platform<br/>（Google）"]
    W -->|"ID トークンを確認し、<br/>セッション Cookie を作る"| IP
    A -.->|"公開鍵を取得"| IP
    PA -->|"読み取り・予測のモデルの保存・<br/>チャットの回数の記録"| D[("AlloyDB Express<br/>PostgreSQL 18")]
    T["api bootstrap / migrate / seed<br/>GitHub Actions（手動）<br/>Workload Identity Federation 経由"] -->|"ロール・表・<br/>サンプルデータ"| D
```

DB に繋ぐのは API だけです。API の Cloud Run は AlloyDB Auth Proxy をサイドカーに持ち、`127.0.0.1` の普通の PostgreSQL として DB に繋ぎます。プロキシは IAM で認可し、公開 DNS 名へ mTLS で繋ぎます（VPC もプライベートのエンドポイントも使いません）。GitHub Actions は OIDC で Google Cloud に入り（鍵のファイルは置きません）、インフラは Terraform（`ops/terraform/`）で定義しています。AlloyDB Express はプレビュー版でバックアップがないので、DB に入れるのは架空のサンプルデータだけです。

画面は、開くたびに Next.js のサーバーが API からデータを読んで作ります。公開中の版で API が DB に書くのは、予測のモデル（最初の予測のときに 1 回だけ学習して保存）と、チャットの回数の記録だけです。

公開中の版は、デモ用アカウントか Google でログインできますが、材料と測定値の登録はだれもできません。

## ドキュメント

文書は日本語です。

### まず読む

| 文書 | 内容 |
|---|---|
| [docs/development.md](docs/development.md) | 開発コンテナ、ログイン、検査、公開（配備）、データの変え方 |

### 設計

| 文書 | 内容 |
|---|---|
| [docs/api.md](docs/api.md) | REST API |
| [backend/migrations/0001_schema.sql](backend/migrations/0001_schema.sql) | テーブルとビュー（サンプルデータは [backend/seed/seed.sql](backend/seed/seed.sql)） |
| [docs/er-diagram.md](docs/er-diagram.md) | ER 図 |
| [predictor/README.md](predictor/README.md) | 物性の予測（学習データ・モデル・交差検証） |
| [ops/terraform/](ops/terraform/README.md) | インフラの定義（Terraform） |
| [design-note.md](design-note.md) | API の設計メモ |
| [docs/adr-0001](docs/adr-0001-gcp-alloydb-express.md)・[0002](docs/adr-0002-identity-platform.md)・[0003](docs/adr-0003-terraform.md)・[0004](docs/adr-0004-prediction-service.md) | 重要な決定（ADR）。Google Cloud と AlloyDB Express、Identity Platform、Terraform、予測のサービス |

### 検証・記録

| 文書 | 内容 |
|---|---|
| [docs/chat-eval.md](docs/chat-eval.md) | チャットの返事を、どう測るかと、その理由 |

## このリポジトリについて

ポートフォリオとして公開している個人開発で、Go の REST API と画面を 1 つの Web アプリにまとめること、接続情報の扱い、書き込みを許可した人に限ること、クラウドでの公開を試すために作りました。秘密情報と本番の資格情報は含みません（`.env` は Git の管理外で、`.env.example` だけを置いています）。配備の仕組みを示すため、設定ファイル（URL などの公開してよい値を含む）は含めています。パターンによる秘密の検査は、完全な保証ではありません。

## ライセンス

[MIT](LICENSE)

レポートの PDF に埋め込む日本語フォント BIZ UDPGothic は、[SIL Open Font License 1.1](backend/internal/reportpdf/fonts/OFL.txt) です。
