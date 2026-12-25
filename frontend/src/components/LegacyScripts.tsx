"use client";

import { useEffect } from "react";

declare global {
  interface Window {
    mixsimLoading?: boolean;
    mixsimStart?: () => void;
  }
}

const showLoadError = (error: unknown) => {
  console.error(error);
  const status = document.getElementById("status");
  if (!status) return;
  status.className = "panel";
  status.textContent = "画面の読み込みに失敗しました。再読み込みしてください。";
};

// ページの描画（hydration）の後に読み込む。React が描いた DOM を、JS が書き換える
export function LegacyScripts() {
  useEffect(() => {
    // 開発時の二重実行や再マウントで、入口を 2 回足さない（JS は 1 回しか実行されないが、読み込みのたびに最初の画面を出し直してしまう）
    if (window.mixsimLoading) return;
    window.mixsimLoading = true;
    // 画面の JS（src/legacy。ES modules）の入口。import でたどる全部が、決まった順で 1 回だけ実行される（順は main.ts を参照）。
    // Next が束ねた 1 つのまとまりを、ここで取りに行く。取れなかったとき、実行の途中で例外が出たときは、失敗の文を出す。
    // typeof window の分岐は、サーバー側の束ねに画面の JS を入れないため。ブラウザーでは必ず通る
    if (typeof window !== "undefined") import("../legacy/main.ts").then(() => window.mixsimStart?.()).catch(showLoadError);
  }, []);
  return null;
}
