import type { Metadata } from "next";

export const metadata: Metadata = { title: "プライバシーポリシー｜MixSim" };

const ISSUES_URL = "https://github.com/Starlight-Tree/MixSim/issues";

// 書いてある内容は、実装と合わせる。受け取る情報（src/lib/auth.ts・backend/migrations/0002_better_auth.sql）、
// ブラウザーに保存するもの（public/legacy/ の localStorage・sessionStorage）、使うサービスを変えたら、ここも直して日付を更新する。
// 戻るリンクはふつうのリンク（配合の画面の JS は、読み込みのときに 1 回だけ動くため）
export default function PrivacyPage() {
  return (
    <main className="doc-main">
      <h1>MixSim のプライバシーポリシー</h1>
      <p className="doc-date">制定日: 2026年12月1日</p>
      <p>MixSim は、材料の配合と物性を調べるアプリです。個人が開発しています。ログインしなくても、画面は使えます。</p>

      <h2>Google でログインするときに受け取る情報</h2>
      <p>Google に求めるのは、本人の確認とメールアドレスだけです。名前と写真は求めず、保存しません。次の情報を保存します。</p>
      <ul>
        <li>メールアドレスと、Google で確認済みかどうか</li>
        <li>Google アカウントを区別する ID と、Google が発行するログイン用のトークン</li>
        <li>ログインの記録（日時・期限・接続元の IP アドレス・ブラウザーの種類）</li>
      </ul>

      <h2>使いみち</h2>
      <p>本人の確認、ログインの状態を保つこと、材料を登録してよい人かの確認にだけ使います。広告には使わず、販売もしません。</p>

      <h2>保存先と、ほかの会社への提供</h2>
      <p>アプリを動かすために、次のサービスで情報を処理・保存します。法令で求められる場合を除き、ほかには渡しません。</p>
      <ul>
        <li>Cloudflare（画面のサーバー）</li>
        <li>Google Cloud（API）</li>
        <li>Prisma Postgres（データベース）</li>
      </ul>
      <p>これらのサービスには、接続の記録（IP アドレス・日時・開いたページ）が残ることがあります。また、画面の文字の表示に Google Fonts を使うため、ページを開くとブラウザーが Google に接続します。</p>

      <h2>ブラウザーに保存するもの</h2>
      <ul>
        <li>Cookie: ログインの途中の確認と、ログインの状態の維持に使います。ログインは 14 日で切れます。</li>
        <li>ブラウザーの保存領域: 画面のテーマ、チャットの会話の履歴、開いていた画面。ブラウザーの中だけに置き、サーバーへは送りません。</li>
      </ul>

      <h2>保存する期間と削除</h2>
      <p>ログインで受け取った情報は、削除の依頼があるまで保存します。ログインの記録は、ログアウトすると、そのログインの分を削除します。ログアウトしないで残った記録は、削除の依頼があるまで残ることがあります。削除したいときは、下の問い合わせ先に依頼してください。Google 側の許可は、Google アカウントの<a href="https://myaccount.google.com/connections">サードパーティとの接続</a>で、いつでも取り消せます。</p>

      <h2>問い合わせ先</h2>
      <p><a href={ISSUES_URL}>GitHub の Issues</a> で受け付けます。Issues は誰でも読めるので、メールアドレスなどの個人の情報は書かないでください。</p>

      <h2>変更</h2>
      <p>内容を変えるときは、このページを書き換えて、日付を更新します。</p>

      <a className="auth-back" href="/">← MixSim に戻る</a>
    </main>
  );
}
