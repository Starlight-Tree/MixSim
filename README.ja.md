# MixSim

[English](README.md) | 日本語

材料の配合と物性を扱う PostgreSQL のデータベースと、画面の見本です。題材は断熱コンクリート（パーライトコンクリート）です。

**値はすべて架空です（実測値・推奨の配合・規格値・製品値ではありません）。設計や施工には使わないでください。** 画面はデータベースに接続しません。

| ガイドモード | 配合マスタ |
|---|---|
| <a href="docs/images/guide.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/guide-dark.png"><img alt="ガイドモードの結果。選んだ配合を練る量と、使う材料の量と荷姿の表" src="docs/images/guide.png"></picture></a> | <a href="docs/images/mixes.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/mixes-dark.png"><img alt="配合マスタの画面。種類ごとの配合と、1 m³ あたりの材料の量の一覧" src="docs/images/mixes.png"></picture></a> |

## 特徴

- **チャット（モック）:** 決まった聞き方で質問できます。AI と SQL は動きません。
- **ガイドモード（モック）:** 性能を選ぶと、配合の候補と材料の量が出ます（コンクリートのみ）。
- **配合マスタ・材料マスタ:** 一覧と詳細を表示します。
- **物性データ:** コンクリートと保温材を表とグラフで比べます（保温材はデータベースにありません）。

## アーキテクチャ

```mermaid
flowchart LR
    S[schema.sql] -->|psql で実行| D[(PostgreSQL)]
    D -.->|写し。自動では同期しない| J[js/data.js]
    J --> B[ブラウザーの画面]
    M[js/mock-data.js] -->|画面用の仮のデータ| B
```

サーバーと API はありません。

## クイックスタート

開発コンテナ（`.devcontainer/`）で、データベースを作ります。

```bash
psql -U postgres -c 'CREATE DATABASE mix_simulator;'
psql -d mix_simulator -U postgres -v ON_ERROR_STOP=1 -f schema.sql
```

PostgreSQL 15 以降の、空のデータベースで実行します。開発コンテナのデータベースは開発専用です（パスワードなし・ポート非公開）。

画面だけなら、データベースは不要です。

```bash
python3 -m http.server 8000 --bind 127.0.0.1
```

<http://localhost:8000/> を開きます。

## ドキュメント

文書は日本語です。

| 文書 | 内容 |
|---|---|
| [schema.sql](schema.sql) | テーブル、ビュー、サンプルデータ、SQL |
| [docs/er-diagram.md](docs/er-diagram.md) | ER 図 |
| [design-note.md](design-note.md) | データベースの設計メモ |

## ライセンス

[MIT](LICENSE)
