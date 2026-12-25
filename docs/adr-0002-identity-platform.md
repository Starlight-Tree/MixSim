# ADR 0002: ログインを Better Auth から Identity Platform にする

状態: 採用（2026-12-06）

## 背景

ログインは、画面のサーバー（Next.js）の中の Better Auth が受け持っていた。

- 利用者・セッション・署名の鍵（`auth_` の表 5 つ）を、自分たちの DB（AlloyDB）に持っていた。
- 署名の鍵の暗号化に `BETTER_AUTH_SECRET` が要り、変えると鍵を読めなくなる（直す手順が要った）。
- API（Go）は、画面が配る JWKS（`/api/auth/jwks`）で JWT を検証していた。JWKS の取得は、画面のサーバーと DB が動いていることが前提だった。
- 画面は Google の OAuth の処理（state・PKCE・コード交換）と、そのためのクライアントのシークレットを、自分で持っていた。

## 決定

ログインを Identity Platform（Google の認証サービス。Firebase Authentication と同じ仕組み）にする。Better Auth とそのための表・Secret は、使わなくなる。

1. ブラウザーが Firebase SDK（`@firebase/auth`）で Google のログインの小窓を開く。Google が ID トークン（1 時間）を発行する。SDK はログインの状態を持たない（メモリーだけ。すぐ捨てる）。
2. ブラウザーが ID トークンを `POST /api/auth/session` で画面のサーバーへ送る。サーバーは `firebase-admin` で ID トークンを確かめ（署名・発行元・対象・期限）、さらに Google でのログインであること・メールがあること・つい先ほどのログインであること（5 分以内）を確かめて、**セッション Cookie**（14 日・HttpOnly・Secure・SameSite=Lax）に替える。
3. 画面の描画（メニューの表示・`/login` の転送）は、セッション Cookie を `verifySessionCookie` で確かめる。
4. チャットの自由入力は、セッション Cookie の値（Google が署名した JWT）を `Authorization: Bearer` で API へ渡す。API は **Google の公開鍵**（`https://www.googleapis.com/identitytoolkit/v3/relyingparty/publicKeys`。X.509 証明書の一覧）で、RS256 の署名・発行元（`https://session.firebase.google.com/<プロジェクト ID>`）・対象（プロジェクト ID）・期限を確かめる。画面のサーバーは、人を保証しない。
5. Google ログインの設定（OAuth クライアントの ID とシークレット）は Identity Platform が持つ。Terraform の状態にシークレットを入れないよう、`ops/identity-platform/set-google-idp.sh` で入れる。

## 理由

- **利用者・セッション・署名の鍵を自分で持たない:** 持つのは、確認する側（公開鍵で検証するだけ）に減る。鍵の入れ替え（ローテーション）は Google が行い、API は公開鍵を取り直すだけで追いつく。
- **API の可用性が、画面と DB に依存しない:** 検証に使う公開鍵は Google が配る。画面のサーバーが止まっていても、DB が止まっていても、API は JWT を確かめられる。
- **Secret が減る:** `BETTER_AUTH_SECRET`（と、変えたときの鍵の作り直しの手順）が要らない。画面のサーバーが Google に認証するのは、Cloud Run のサービスアカウント（鍵のファイルは無い）。
- **セッション Cookie にした理由:** 画面のメニューは、サーバーで描画する（ログインしているかを、HTML の時点で決める）。ID トークンを JS が持つ方式だと、描画の直後までログインの状態が分からず、トークンが JS から読める。セッション Cookie なら、HttpOnly で JS から読めず、14 日続く。
- **最小の範囲:** Google に求めるのは `openid` と `email` だけにする（今までと同じ。SDK の `OAuthProvider('google.com')` に、この 2 つだけを足す。実際の同意画面に、名前・写真が出ないかは、配備後に確かめる）。

## 結果

- **ログアウトしても、取ってあるセッション Cookie は期限（最長 14 日）まで有効。** サーバーに状態を持たないため、Cookie を消すだけでは、盗まれた写しを止められない（Better Auth は、DB のセッションを消せた）。漏れたときは、Identity Platform の利用者のセッションを失効（`revokeRefreshTokens`）させ、画面のサーバーの確認を `verifySessionCookie(…, true)`（失効の確認つき）に替える。API 側は失効を見ない。今は、材料を登録できる人が 0 人で、チャットの自由入力は回数の上限で守っている。この範囲では、許容する。
- **手元ではログインまで確かめにくい:** セッション Cookie を作るには Google Cloud の資格情報が要る。手元の標準の作業（ログインなしの画面と API）には影響しない。
- **Better Auth の表（`auth_user`・`auth_session`・`auth_account`・`auth_verification`・`auth_jwks`）は、DB に残っている（使わない）。** 消す migration は、データの削除なので、別に承認を得てから足す。
- **画面のサーバーは DB を使わなくなった。** DB 接続の Secret・AlloyDB のサイドカーも、画面には不要になった。2026-12-19 に、画面の Cloud Run から、サイドカーと `DATABASE_URL` の参照を外した。同じ日に、画面のサービスアカウント（`mixsim-web`）から、AlloyDB の役割 2 つ（`roles/alloydb.client`・`roles/serviceusage.serviceUsageConsumer`）と、`database-url-alloydb` を読む権限も外した。
- **依存が増えた:** `firebase-admin`（サーバー）と `@firebase/app`・`@firebase/auth`（ブラウザー）。インストールのスクリプトは流さない（`npm ci --ignore-scripts`）。
- **料金:** Identity Platform は、月間の利用者数に応じた従量制で、無料の枠がある（枠の大きさは、公式の料金表で未確認）。このアプリの規模では、ほぼ 0 円の見込み。

## 追記（2026-12-06）: クイックログイン（デモ用の共有アカウント）

ポートフォリオとして、見る人がログインの手間なく使えるよう、`/login` に「クイックログイン（デモ用）」を足した。Identity Platform のメール・パスワードのログインを有効にし、**サーバー（`createSession`）は、設定した 1 つのメール（`DEMO_LOGIN_EMAIL`）のメール・パスワードのログインだけを通す**。それ以外のメール・パスワードのログイン（API キーを知っていれば、だれでも作れる）は、これまでどおり断る。Go の API は、ログインの方法を見ない（変更なし）。共有アカウントなので、材料の登録は許可しない。チャットの 1 日の上限（1 人 50 回）は、共有アカウントの全員で分け合う。

## 追記（2026-12-07）: クイックログインを外した

上の「クイックログイン（デモ用）」のボタンは外した。Google ログインとメールの入力欄があり、メールとパスワードは README・職務経歴書からコピーできるので、ボタンは重複だった。ボタンを外したことで、**デモのパスワードを画面のサーバーに持たせなくなった**（`DEMO_LOGIN_PASSWORD` を廃止。Cloud Run の環境変数・Terraform の変数と状態に、パスワードは残らない）。サーバー（`createSession`）が通すのは、これまでどおり `DEMO_LOGIN_EMAIL` の 1 つのメールだけで、メールの入力欄も、このメールがあるときだけ出す。

## 追記（2026-12-07）: 自由入力を、ログインなしでも使えるようにした

自由入力（AI を呼ぶ入力）は、ログインした人だけに限っていたが、ログインなしでも使えるようにした（ユーザー決定）。Gemini のキーは課金のない無料枠で、費用の心配がなく、ポートフォリオで見る人が、ログインの手前で止まらないほうがよいため。無料のキーは他のアプリと共有しているので、使い切りだけを防ぐ。**上限は、ログイン中の人（1 人 1 日 50 回）・未ログインの全員（1 日 100 回を分け合う）・全体（1 日 300 回）の 3 つ**にし、未ログインの悪用でログイン中の人が使えなくならないようにした。短時間の連打は、未ログインは接続元ごと（画面のサーバーが `X-Mixsim-Client` で渡す。メモリーだけで、保存しない）に見る。無効・期限切れの `Authorization` は、これまでどおり 401。ログインは、材料の登録（許可したメールだけ）のためだけに残る。

**追記（2026-12-08）:** AI の提供元を、課題の合格基準（Claude API を使うこと）に合わせて、Gemini から Claude API（Haiku 5.5）に替えた。Claude API は有料なので、上の 3 つの回数の上限は、使い切りの防止から、費用の上限に変わった。Anthropic の Console の組織の月間支出上限を、その外側の守りにする。Gemini の提供元は残してあり、`CHAT_PROVIDER` を戻せば、無料のキーに戻せる。

## 追記（2026-12-25）: 公開のデモアカウントを、消せないようにした

パスワードを README で公開しているので、ログインした人は、API キーを使ってそのアカウントを消したり、パスワードを変えたりできた。データは漏れないが、ほかの人がデモに入れなくなる。**消すことは、Identity Platform の設定（`disabled_user_deletion`）で止める。** 同じ基盤を使う StoreChat のアカウントにも効く。Google で入った人も、自分ではアカウントを消せなくなる（アプリに消す機能はない。削除の受け付けは、これまでどおりプライバシーポリシーのとおり）。

パスワードの変更は、設定では止められない。StoreChat の毎日の実行（4:00）が、`demo@example.com` のパスワードを元の値に戻す。登録を止める設定は、初めての人が Google で入れなくなるので使わない。

## 見送った案

- **Better Auth を続ける:** 動いていた。ただし上の理由の、利用者・鍵・Secret を自分で持つ点が残る。
- **ブラウザーが ID トークンを API に直接送る（セッション Cookie を使わない）:** 実装は最も軽い（`firebase-admin` も、権限も要らない）。ただし、サーバーで描画するメニューが一瞬ログアウトに見え、トークンが JS から読める。採らない。
- **Google Identity Services（ボタン）で ID トークンを取り、`signInWithIdp` で交換する:** Firebase の小窓の画面（`firebaseapp.com`）が要らない。ただし、Google に求める範囲を `openid`・`email` だけに絞れず、nonce の確認を自分で書く必要がある。
