# ops/identity-platform（画面のログインの設定）

画面のログインは、Identity Platform（Google の認証サービス）を使います。仕組みは [adr-0002](../../docs/adr-0002-identity-platform.md)、日々の操作は [development.md](../../docs/development.md#ログインgoogle) にあります。
ここには、Terraform で作らない部分だけを置きます。

| ファイル | 役割 |
|---|---|
| `set-google-idp.sh` | Identity Platform の「Google でログイン」に、OAuth クライアントの ID とシークレットを入れる（冪等）。値は Secret Manager の `google-client-id`・`google-client-secret` から、画面にも環境変数にも出さずに渡す |
| `create-demo-user.sh` | デモ用の共有アカウントの利用者を作る（冪等）。メールアドレスとパスワードは端末で聞く（パスワードは非表示・2 回）。表示名は「デモ用アカウント」 |
| `../terraform/identity_platform.tf` | Identity Platform の設定（承認済みドメイン・メール・パスワードのログインを有効にし、電話・匿名は無効に固定）・Web 用の API キー（API とサイトを絞る）・セッション Cookie を作る権限 |

`set-google-idp.sh`・`create-demo-user.sh` は本番に書き込みます。実行の前に中身を読み、`--dry-run`（読み取りだけ）を先に流します。

## 手順

順番どおりに進めます。

1. **Terraform を apply する**（Identity Platform の API を有効にし、設定・API キー・権限を作る）。Cloud Run の環境変数は、同じ apply で替わります。
   **手順 1 と 4（イメージの配備）は、続けて行います。** 間は、旧い画面が `BETTER_AUTH_*` を失ってログインできず、API は新しい発行元しか受け付けません（ログインとチャットの自由入力だけが止まる。画面の表示は止まらない）。
   小窓の画面（`<プロジェクト ID>.firebaseapp.com/__/auth/handler`）は、Google が `*.firebaseapp.com` の全ホストに配っている（2026-12-06 に、存在しない名前でも 200 を返すのを確認）ので、作る手順は要りません。
2. **Google の OAuth クライアントに、戻り先を足す**（Google Cloud Console の Google Auth Platform → クライアント → `MixSim`。本人の操作）。
   承認済みのリダイレクト URI に `https://<プロジェクト ID>.firebaseapp.com/__/auth/handler` を足します。今ある `…/api/auth/callback/google`（旧ログインの戻り先）は、新しい画面が動いたあとで消せます。
3. **Google の設定を入れる**:
   ```sh
   ops/identity-platform/set-google-idp.sh --dry-run   # 読み取りだけ
   ops/identity-platform/set-google-idp.sh             # 書き込む
   ```
4. **画面とAPIの新しいイメージを配備する**（手順は [development.md](../../docs/development.md)・[ops/alloydb/README.md](../alloydb/README.md)）。
5. `/login` で、Google でログインする（本人の操作）。

## デモ用の共有アカウントを足すとき

1. **Terraform を apply する**（メール・パスワードのログインを有効にする。`identity_platform.tf` の `sign_in.email`）。
2. **利用者を作る**: `ops/identity-platform/create-demo-user.sh --dry-run` のあと、`ops/identity-platform/create-demo-user.sh`（メールアドレスとパスワードを端末で入れる）。
3. **画面のサーバーにメールを渡す**: 環境変数 `DEMO_LOGIN_EMAIL`（公開してよい値。パスワードは渡さない）。あると `/login` にメールとパスワードの入力欄が出て、サーバーがそのメールのメールログインだけを通す。
4. `/login` の入力欄に、メールとパスワード（README の値）を入れてログインする（本人の操作でも、ブラウザーの確認でもよい）。

## 戻し方

Cloud Run の画面と API を前のリビジョン（Better Auth の版）へ戻せば、旧ログインに戻ります（`BETTER_AUTH_SECRET` などの環境変数は、リビジョンごとに残っています）。
ただし Terraform で外した Secret の権限（`better-auth-secret`・`google-client-*` を画面が読む権限）は戻らないので、戻すなら先に、その権限を足し直します。
