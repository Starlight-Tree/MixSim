"use client";

import { useEffect, useRef, useState } from "react";
import type { Auth } from "@firebase/auth";
import type { WebAuthConfig } from "../lib/auth-config.ts";

type Sdk = { app: typeof import("@firebase/app"); auth: typeof import("@firebase/auth") };

// 「Google でログイン」のボタン。Google の画面を小窓で開き（Identity Platform の Firebase SDK）、受け取った ID トークンを画面のサーバーへ送って、
// セッション Cookie に替えてもらう（POST /api/auth/session）。SDK は、ログインの状態を持たない（メモリーだけ。送ったらすぐ捨てる）。
// 求める範囲は openid と email だけ（名前・写真は求めない）。成功は / へ、失敗はこの画面にメッセージを出す。
export function LoginButton({ initialMessage, config }: { initialMessage: string | null; config: WebAuthConfig }) {
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(initialMessage);
  const [ready, setReady] = useState(false);
  const sdk = useRef<Sdk | null>(null);
  const client = useRef<Auth | null>(null); // initializeAuth は 1 つのアプリに 1 回だけ。やり直しのときは使い回す

  // SDK は、画面を開いたあとに読み込む（ログインしない人の画面の表示を遅らせない）。小窓は、ボタンを押した瞬間に開かないと、Safari などに止められるので、
  // 押す前に読み込んでおき、押したあとは待たずに開く
  useEffect(() => {
    let alive = true;
    Promise.all([import("@firebase/app"), import("@firebase/auth")])
      .then(([app, auth]) => {
        if (!alive) return;
        sdk.current = { app, auth };
        setReady(true);
      })
      .catch(() => alive && setMessage("ログインの部品を読み込めませんでした。画面を開き直してください"));
    return () => {
      alive = false;
    };
  }, []);

  // Google の画面から「戻る」で帰ると、ブラウザーが押した後の状態のまま画面を戻すことがあるので、押せるように戻す
  useEffect(() => {
    const reset = () => setBusy(false);
    window.addEventListener("pageshow", reset);
    return () => window.removeEventListener("pageshow", reset);
  }, []);

  async function logIn() {
    const loaded = sdk.current;
    if (!loaded) return;
    setBusy(true);
    setMessage(null);
    try {
      const { app, auth } = loaded;
      const firebase = app.getApps().length > 0 ? app.getApp() : app.initializeApp(config);
      client.current ??= auth.initializeAuth(firebase, {
        persistence: auth.inMemoryPersistence,
        popupRedirectResolver: auth.browserPopupRedirectResolver,
      });
      const session = client.current;
      const provider = new auth.OAuthProvider("google.com");
      provider.addScope("openid");
      provider.addScope("email");
      const result = await auth.signInWithPopup(session, provider); // ここまでに await を挟まない（小窓を、押した瞬間に開く）
      const idToken = await result.user.getIdToken();
      await auth.signOut(session);
      const response = await fetch("/api/auth/session", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ idToken }),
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
      window.location.assign("/");
    } catch (error) {
      const code = (error as { code?: string } | null)?.code;
      setMessage(
        code === "auth/popup-closed-by-user" || code === "auth/cancelled-popup-request"
          ? "Google でのログインが取り消されました"
          : code === "auth/popup-blocked"
            ? "ログインの小窓が、ブラウザーに止められました。許可してから、もう一度お試しください"
            : "ログインできませんでした。もう一度お試しください",
      );
      setBusy(false);
    }
  }

  return (
    <>
      {message ? <p className="auth-alert" role="alert">{message}</p> : null}
      <button type="button" className="google-button" onClick={logIn} disabled={busy || !ready}>
        <span className="google-button__logo" aria-hidden="true" />
        Google でログイン
      </button>
    </>
  );
}
