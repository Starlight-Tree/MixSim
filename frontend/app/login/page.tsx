import type { Metadata } from "next";
import { redirect } from "next/navigation";
import { LoginButton } from "../../src/components/LoginButton.tsx";
import { authConfigured } from "../../src/lib/auth.ts";
import { currentUser } from "../../src/lib/session.ts";

export const dynamic = "force-dynamic";
export const metadata: Metadata = { title: "ログイン｜MixSim" };

// ログインは Google アカウントだけ（初めての人は、ログインするとそのまま登録される）。形は TownScan のログイン画面と同じ:
// 中央のカードに、アプリの絵と名前・ログインでできること 1 行・Google のボタンだけを置き、カードの下に戻るリンクを出す。
// 戻るリンクとメニューからの入口は、ふつうのリンク（ページを読み直す）。配合の画面の JS（public/legacy/）は、読み込みのときに 1 回だけ動くため
export default async function LoginPage({ searchParams }: { searchParams: Promise<{ error?: string | string[] }> }) {
  if (await currentUser()) redirect("/");
  const configured = await authConfigured();
  const { error } = await searchParams;
  // Google から失敗で戻ったときは ?error= が付く。URL の文字は画面に出さず、決まった文を出す
  const message =
    error === undefined
      ? null
      : error === "access_denied"
        ? "Google でのログインが取り消されました"
        : "Google でのログインに失敗しました。もう一度お試しください";
  return (
    <main className="auth-main">
      <div className="auth-box">
        <img className="auth-logo" src="/icon.svg" alt="" width={72} height={72} />
        <h1>MixSim</h1>
        <p className="auth-lead">{configured ? "許可された人は、材料を登録できます" : "ログインは、いまは使えません"}</p>
        {configured ? (
          <LoginButton initialMessage={message} />
        ) : (
          <p className="auth-alert" role="alert">Google でのログインは、まだ設定されていません</p>
        )}
      </div>
      <a className="auth-back" href="/">← MixSim に戻る</a>
    </main>
  );
}
