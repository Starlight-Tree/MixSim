"use client";

import { useEffect, useState } from "react";

// 「Google でログイン」のボタン。Better Auth に Google の行き先を聞いて、移る。成功は / へ、失敗は /login へ戻る
export function LoginButton({ initialMessage }: { initialMessage: string | null }) {
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(initialMessage);

  // Google の画面から「戻る」で帰ると、ブラウザーが押した後の状態のまま画面を戻すことがあるので、押せるように戻す
  useEffect(() => {
    const reset = () => setBusy(false);
    window.addEventListener("pageshow", reset);
    return () => window.removeEventListener("pageshow", reset);
  }, []);

  async function logIn() {
    setBusy(true);
    setMessage(null);
    try {
      const response = await fetch("/api/auth/sign-in/social", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ provider: "google", callbackURL: "/", errorCallbackURL: "/login" }),
      });
      if (!response.ok) {
        setMessage(
          response.status === 503
            ? "Google でのログインは、まだ設定されていません"
            : "ログインできませんでした。もう一度お試しください",
        );
        setBusy(false);
        return;
      }
      const { url } = (await response.json()) as { url: string };
      window.location.assign(url);
    } catch {
      setMessage("ログインできませんでした。もう一度お試しください");
      setBusy(false);
    }
  }

  return (
    <>
      {message ? <p className="auth-alert" role="alert">{message}</p> : null}
      <button type="button" className="google-button" onClick={logIn} disabled={busy}>
        <span className="google-button__logo" aria-hidden="true" />
        Google でログイン
      </button>
    </>
  );
}
