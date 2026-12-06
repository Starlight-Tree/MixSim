# ADR 0003: 本番の Google Cloud を Terraform で管理し、書き込みは手元でだけ流す

状態: 採用（2026-12-02 に始め、2026-12-06 に現在の形）

## 背景

本番の Google Cloud は、最初は gcloud のコマンドと Console の操作で作った。

- 何がどう設定されているかが、操作の履歴にしか残らない。見る人（自分も含む）が、本番の姿をコードから読めない。
- 画面・API・DB・ログイン・GitHub Actions の入口（Workload Identity Federation）と、資源が増えた（[adr-0001](adr-0001-gcp-alloydb-express.md)・[adr-0002](adr-0002-identity-platform.md)）。作り直すときの手順を、頭で覚えておくことはできない。

## 決定

- 本番の資源は、`ops/terraform/` の Terraform で定義する。Terraform は 1.17.2、Google プロバイダーは 8.12.0 に固定する。
- 先に手で作った資源は、`import` ブロックで、変えずに管理へ取り込む。取り込みの `plan` に既存の資源の差分が出たときは、`apply` せず、コードの側を本番に合わせる。
- 状態（state）は、GCS のバケットに置く。バケット名はコミットしない（`backend.hcl`）。
- `apply` は、手元でだけ流す。CI や GitHub Actions からは流さない。認証情報は、短時間のトークンを実行のときだけ環境変数で渡し、鍵ファイルは作らない。
- 削除は止める。プロバイダーの `deletion_policy = "PREVENT"` と、資源の `prevent_destroy` を併せて付ける。
- Cloud Run のイメージのタグは、作るときだけ Terraform が渡す。配備は `docker build` → `docker push` → `gcloud run deploy` で行い、配備のたびに変わる項目は `ignore_changes` で戻さない。
- 次のものは、Terraform で管理しない（理由は下）。
  - Secret の値（版）
  - AlloyDB Express のクラスターとインスタンス
  - Google ログインの OAuth クライアントの設定と、デモ用の利用者
  - プロジェクトと請求先のひも付け
  - Cloud Run のスペンドキャップ
  - Cloudflare、Prisma Postgres、GitHub、Infisical

## 理由

- **コードが本番の説明になる:** `.tf` を読めば、どの資源に、どのサービスアカウントが、どの権限で付いているかが分かる。`plan` が「No changes」なら、コードと本番が一致している。
- **差分を読んでから書き込む:** `apply` は本番への書き込みで、元に戻せないものもある。手元で `plan` の差分を読み、承認してから流す。CI から流すと、この確認が抜ける。それに、CI に本番の広い書き込み権限を持たせることになる。GitHub Actions に渡している権限は、DB の作業用に絞った 1 つのサービスアカウントだけにしている。
- **秘密を状態に入れない:** Secret の値を Terraform で作ると、値が状態ファイルに入る。入れ物と読む権限だけを管理し、値は `ops/alloydb/bootstrap.sh` など、画面にもログにも出さない手順で入れる。
- **取り込みで、事故を起こさない:** 既にある資源を、コードの側から作り直すと、止まる。本番に合わせてコードを書き、差分が 0 件であることを確かめてから取り込む。
- **削除を二重に止める:** `prevent_destroy` を外す・定義を消すといった操作が単独で起きても、`deletion_policy` が削除で止める。

## 管理しない理由

| 管理しないもの | 理由 |
|---|---|
| Secret の値 | 状態に入るため |
| AlloyDB Express のクラスターとインスタンス | 公式の概要が、Express の操作手段に Terraform を挙げていない（確かめた日: 2026-12-05）。`ops/alloydb/create-express.sh` で作る |
| Google ログインの OAuth クライアントの ID とシークレット | シークレットが状態に入るため。`ops/identity-platform/set-google-idp.sh` で入れる |
| プロジェクト・フォルダー・請求先のひも付け | 誤って消すと、全部が止まる |
| Cloud Run のスペンドキャップ | 使っているプロバイダーの版の `google_billing_budget` に、`spendCap` が無い。Console で扱う |
| Cloudflare・Prisma Postgres・GitHub・Infisical | 資源が少ない、または、接続情報が状態に入る、または、管理用の認証情報が別に要る |

## 結果

- **状態には、公開してよい値が平文で入る。** デモ用アカウントのメール（README にも載せる値）は、Cloud Run の環境変数と状態に残る（パスワードは持たない）。Web 用の API キーも、状態にある（API とサイトで絞ってある）。状態のバケットは非公開にする。
- **手作業が残る。** Secret の値、AlloyDB のクラスター、ログインの Google 設定は、スクリプトの手順で、Terraform の外にある。`ops/terraform/README.md` の図で、その境目を示している。
- **`plan` の差分に、予算の月額が出ることがある。** `budget_amount_jpy` を呼び出し側（`terraform.tfvars`）で決めないと、既定の 1000 円に戻る差分が出る。
- **使われなくなった資源が残りうる。** 例: Secret `better-auth-secret`。削除は、`prevent_destroy` を外すところから、承認を得て別に行う。

## 見送った案

- **gcloud のスクリプトだけにする:** 「今の本番とコードの一致」を確かめる `plan` に当たるものが無く、権限と設定の全体像も読みにくい。Express のクラスターなど、Terraform で作れないものだけに使う。
- **GitHub Actions から `apply` を流す:** 上の理由（承認なしの本番への書き込み・権限の広がり）で、採らない。DB の作業（`bootstrap`・`migrate`・`seed`）は、environment の承認者つきの手動実行にしている。
- **Secret の版まで Terraform で管理する:** 値が状態に入る。採らない。
