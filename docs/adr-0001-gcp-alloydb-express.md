# ADR 0001: 画面・API・DB を Google Cloud にまとめ、DB は AlloyDB Express にする

状態: 採用（2026-12-05）。ログインは [adr-0002](adr-0002-identity-platform.md) で Identity Platform に替え、画面は DB に繋がなくなった。

## 背景

はじめの構成は、画面を Cloudflare Workers、API を Cloud Run、DB を Prisma Postgres に置いていた。

- 3 つのサービスに、認証・課金・ログが分かれる。
- Workers では、要求ごとに DB 接続を作り、Hyperdrive を挟む。接続元の取り方も Cloudflare 固有だった。
- Prisma Postgres には、操作の回数に上限がある。API の URL は公開なので、呼ばれる回数で上限に近づく。

## 決定

- 画面（Next.js ＋ Better Auth）と API（Go）は、どちらも Cloud Run で動かす。
- DB は AlloyDB Express（PostgreSQL 18）にする。
- DB へは、AlloyDB Auth Proxy をサイドカーにして、公開 DNS 名へ繋ぐ（PSC のエンドポイントは使わない）。
- インフラは Terraform で定義する（`ops/terraform/`）。ただし Express のクラスターとインスタンスは、Terraform で作れないので `ops/alloydb/create-express.sh` で作る。
- DB の初期設定・マイグレーション・サンプルデータは、`api bootstrap` / `migrate` / `seed` を GitHub Actions（OIDC で Workload Identity Federation）から流す。

## 理由

- **AlloyDB Express:** ポートフォリオの用途で、止まっている間の費用が小さい（使わないときは 0 台まで止まる）。最初の 12 か月は無料枠がある（請求先アカウントで共有）。
- **公開 DNS と Auth Proxy:** PSC のエンドポイントは、置くだけで月に約 1,100 円かかる見込みで（公式の価格表で未確認）、ポートフォリオには重い。Auth Proxy は IAM で認可し、mTLS で繋ぐので、公開 DNS でも通信は暗号化される。
- **サイドカー:** アプリは `127.0.0.1:5432` の普通の PostgreSQL に繋ぐだけで済み、接続の作り方を変えなくてよい。

## 影響・リスク

AlloyDB Express は、2026-12-05 の時点で次の制限がある（公式の概要より）。

- プレビュー版で、SLA がない。
- バックアップ・PITR・HA がない。ストレージは 20 GB まで。
- Terraform で管理できない。
- 止まっていた DB の再開に、約 20 秒かかると書かれている（本番では、まだ止まった状態からの再開を測っていない）。

対策:

- DB に入れるのは、架空のサンプルデータだけ。`migrate` と `seed` で、いつでも作り直せる。
- 実データを入れる前に、`pg_dump` による定期バックアップを入れる。
- 健康確認（`/health`）は DB に触れない。起動時の DB 接続は、最長 60 秒まで再試行する。
- AlloyDB は、パスワードに複雑さを求める（英数字だけだと拒否される）。`ops/alloydb/bootstrap.sh` は、記号（`-` か `_`）を含むパスワードを作る。

## Cloud SQL へ戻す条件

次のどれかが起きたら、Cloud SQL for PostgreSQL への移行を検討する（アプリ側は、接続先の URL を替えるだけで済む）。

- 実データを扱い、SLA やバックアップ・PITR が必要になった。
- Express の仕様が変わり（GA での制限の変更を含む）、今の使い方ができなくなった。
- 無料枠が終わり、費用が Cloud SQL の最小構成より高くなった。
- Terraform で DB まで管理する必要が出た。
