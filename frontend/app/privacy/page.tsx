import type { Metadata } from "next";

export const metadata: Metadata = { title: "プライバシーポリシー｜MixSim" };

const ISSUES_URL = "https://github.com/Starlight-Tree/MixSim/issues";

// 書いてある内容は、実装と合わせる。受け取る情報（src/lib/auth.ts・src/components/LoginButton.tsx）、
// ブラウザーに保存するもの（src/legacy/ の localStorage・sessionStorage）、使うサービスを変えたら、ここも直して日付を更新する。
// 戻るリンクはふつうのリンク（配合の画面の JS は、読み込みのときに 1 回だけ動くため）
export default function PrivacyPage() {
  return (
    <main className="doc-main">
      <h1>MixSim のプライバシーポリシー</h1>
      <p className="doc-date">制定日: 2026年12月1日　改定日: 2026年12月6日</p>
      <p>MixSim は、材料の配合と物性を調べるアプリです。個人が開発しています。ログインしなくても、画面は使えます。チャットの自由入力（文を打って質問する機能）だけは、ログインが要ります。</p>

      <h2>Google でログインするときに受け取る情報</h2>
      <p>ログインは、Google の認証サービス（Identity Platform）で行います。Google に求めるのは、本人の確認とメールアドレスだけです。名前と写真は求めません。次の情報を、Google の認証サービスが保存します（MixSim のデータベースには保存しません）。</p>
      <ul>
        <li>メールアドレスと、Google で確認済みかどうか</li>
        <li>Google アカウントを区別する ID と、ログインの日時</li>
      </ul>
      <p>MixSim のサーバーは、ログインのときに届くトークンを確かめて、ログインの状態を保つための Cookie に替えます。Cookie の中身（Google が署名した、ID・メールアドレス・期限）は、チャットの自由入力のときに API に渡します。</p>

      <h2>チャットの自由入力（AI）</h2>
      <p>ログインした人が打った文は、質問の内容を読み取るために、Google の Gemini API に送ります。ボタンの操作だけなら、送りません。</p>
      <ul>
        <li>無料の利用枠を使っています。無料枠では、送った文と回答を Google が製品の改善に使うことがあり、人が読む場合もあります。個人の情報や秘密の内容は、入力しないでください。</li>
        <li>回数に上限があります（1 人 1 日 50 回・全体 1 日 300 回。日本時間）。数えるために、アカウントの識別子・日付・回数をデータベースに保存します。</li>
        <li>打った文そのものは、MixSim のサーバーに保存しません。</li>
      </ul>

      <h2>使いみち</h2>
      <p>本人の確認、ログインの状態を保つこと、材料を登録してよい人かの確認、チャットの回答と回数の制限にだけ使います。広告には使わず、販売もしません。</p>

      <h2>保存先と、ほかの会社への提供</h2>
      <p>アプリを動かすために、次のサービスで情報を処理・保存します。法令で求められる場合を除き、ほかには渡しません。</p>
      <ul>
        <li>Google Cloud（画面のサーバーと API）</li>
        <li>Google Cloud の AlloyDB（データベース。サンプルの配合データと、チャットの回数の記録だけを置きます）</li>
        <li>Google の Identity Platform（ログイン）</li>
        <li>Google の Gemini API（チャットの自由入力の読み取り）</li>
      </ul>
      <p>これらのサービスには、接続の記録（IP アドレス・日時・開いたページ）が残ることがあります。また、画面の文字の表示に Google Fonts を使うため、ページを開くとブラウザーが Google に接続します。</p>

      <h2>ブラウザーに保存するもの</h2>
      <ul>
        <li>Cookie: ログインの状態の維持に使います。ログインは 14 日で切れます。ログアウトすると、このブラウザーの Cookie を消します。</li>
        <li>ブラウザーの保存領域: 画面のテーマ、チャットの会話の履歴、開いていた画面。ブラウザーの中だけに置きます。ただし、自由入力で打った文は、上のとおり回答を作るために送ります。</li>
      </ul>

      <h2>保存する期間と削除</h2>
      <p>ログインで受け取った情報（メールアドレスなど）は、Google の認証サービスに、削除の依頼があるまで保存します。削除したいときは、下の問い合わせ先に依頼してください。Google 側の許可は、Google アカウントの<a href="https://myaccount.google.com/connections">サードパーティとの接続</a>で、いつでも取り消せます。</p>

      <h2>問い合わせ先</h2>
      <p><a href={ISSUES_URL}>GitHub の Issues</a> で受け付けます。Issues は誰でも読めるので、メールアドレスなどの個人の情報は書かないでください。</p>

      <h2>変更</h2>
      <p>内容を変えるときは、このページを書き換えて、日付を更新します。</p>

      <a className="auth-back" href="/">← MixSim に戻る</a>
    </main>
  );
}
