"use client";

import { useEffect, useRef, useState } from "react";
import type { Auth } from "@firebase/auth";
import type { DemoLogin, WebAuthConfig } from "../lib/auth-config.ts";

type Sdk = { app: typeof import("@firebase/app"); auth: typeof import("@firebase/auth") };

// 「Google でログイン」のボタンと、demo があるときの「クイックログイン（デモ用）」のボタン・メールアドレスとパスワードの入力欄。
// 前者は、Google の画面を小窓で開き（Identity Platform の Firebase SDK）、受け取った ID トークンを画面のサーバーへ送って、
// セッション Cookie に替えてもらう（POST /api/auth/session）。SDK は、ログインの状態を持たない（メモリーだけ。送ったらすぐ捨てる）。
// 求める範囲は openid と email だけ（名前・写真は求めない）。成功は / へ、失敗はこの画面にメッセージを出す。
// 後ろの 2 つは、メールとパスワードのログインをして、同じ道（ID トークン → セッション Cookie）に乗せる。クイックログインは共有のデモ用アカウント（demo。メールとパスワードは公開してよい値）で
// ボタン 1 つ、入力欄は同じアカウントを手で入れる形。サーバーが通すメールは demo のメール 1 つだけなので、ほかのメールは断られる。
export function LoginButton({ initialMessage, config, demo }: { initialMessage: string | null; config: WebAuthConfig; demo: DemoLogin | null }) {
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(initialMessage);
  const [ready, setReady] = useState(false);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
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

  // SDK のログインの入れ物（1 回だけ作る）。メモリーだけで持ち、ログインの状態を残さない
  function session(loaded: Sdk): Auth {
    const { app, auth } = loaded;
    const firebase = app.getApps().length > 0 ? app.getApp() : app.initializeApp(config);
    client.current ??= auth.initializeAuth(firebase, {
      persistence: auth.inMemoryPersistence,
      popupRedirectResolver: auth.browserPopupRedirectResolver,
    });
    return client.current;
  }

  // ID トークンを画面のサーバーへ送って、セッション Cookie に替えてもらう。成功したら / へ。失敗はメッセージを出して、押せる状態に戻す
  async function finish(idToken: string, notConfigured: string) {
    const response = await fetch("/api/auth/session", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ idToken }),
    });
    if (!response.ok) {
      setMessage(response.status === 503 ? notConfigured : "ログインできませんでした。もう一度お試しください");
      setBusy(false);
      return;
    }
    window.location.assign("/");
  }

  async function logIn() {
    const loaded = sdk.current;
    if (!loaded) return;
    setBusy(true);
    setMessage(null);
    try {
      const { auth } = loaded;
      const client = session(loaded);
      const provider = new auth.OAuthProvider("google.com");
      provider.addScope("openid");
      provider.addScope("email");
      const result = await auth.signInWithPopup(client, provider); // ここまでに await を挟まない（小窓を、押した瞬間に開く）
      const idToken = await result.user.getIdToken();
      await auth.signOut(client);
      await finish(idToken, "Google でのログインは、まだ設定されていません");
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

  // メールとパスワードのログイン。クイックログイン（demo の値）も、入力欄（入れた値）も、これを通る
  async function emailLogIn(address: string, secret: string) {
    const loaded = sdk.current;
    if (!loaded) return;
    setBusy(true);
    setMessage(null);
    try {
      const { auth } = loaded;
      const client = session(loaded);
      const result = await auth.signInWithEmailAndPassword(client, address, secret);
      const idToken = await result.user.getIdToken();
      await auth.signOut(client);
      await finish(idToken, "メールでのログインは、まだ設定されていません");
    } catch (error) {
      const code = (error as { code?: string } | null)?.code;
      setMessage(
        code === "auth/operation-not-allowed"
          ? "メールでのログインは、まだ設定されていません"
          : code === "auth/invalid-credential" || code === "auth/invalid-email" || code === "auth/user-not-found" || code === "auth/wrong-password"
            ? "メールアドレスかパスワードが違います"
            : code === "auth/too-many-requests"
              ? "試行が多すぎます。しばらくしてから、もう一度お試しください"
              : "ログインできませんでした。もう一度お試しください",
      );
      setBusy(false);
    }
  }

  // 並びは、メールとパスワードの入力欄 → 区切り → Google → クイックログイン。demo が無ければ、Google のボタンだけ
  return (
    <>
      {message ? <p className="auth-alert" role="alert">{message}</p> : null}
      {demo ? (
        <>
          <form
            className="auth-form"
            onSubmit={(event) => {
              event.preventDefault();
              void emailLogIn(email.trim(), password);
            }}
          >
            <input type="email" name="email" autoComplete="username" placeholder="メールアドレス" aria-label="メールアドレス" required value={email} onChange={(event) => setEmail(event.target.value)} />
            <input type="password" name="password" autoComplete="current-password" placeholder="パスワード" aria-label="パスワード" required value={password} onChange={(event) => setPassword(event.target.value)} />
            <button type="submit" className="auth-submit" disabled={busy || !ready}>
              ログイン
            </button>
          </form>
          <p className="auth-or">または</p>
        </>
      ) : null}
      <button type="button" className="google-button" onClick={logIn} disabled={busy || !ready}>
        <span className="google-button__logo" aria-hidden="true" />
        Google でログイン
      </button>
      {demo ? (
        <button type="button" className="quick-button" onClick={() => emailLogIn(demo.email, demo.password)} disabled={busy || !ready}>
          クイックログイン（デモ用）
        </button>
      ) : null}
    </>
  );
}
