"use client";

import { useEffect } from "react";

// 画面の JS（public/legacy。ES modules）の入口。import でたどる全部が、決まった順で 1 回だけ実行される（順は main.js を参照）
const ENTRY = "/legacy/main.js";

declare global {
  interface Window {
    mixsimLoading?: boolean;
    mixsimStart?: () => void;
  }
}

const showLoadError = () => {
  const status = document.getElementById("status");
  if (!status) return;
  status.className = "panel";
  status.textContent = "画面の読み込みに失敗しました。再読み込みしてください。";
};

// ページの描画（hydration）の後に読み込む。React が描いた DOM を、JS が書き換える
export function LegacyScripts() {
  useEffect(() => {
    // 開発時の二重実行や再マウントで、入口を 2 回足さない（JS は 1 回しか実行されないが、load のたびに最初の画面を出し直してしまう）
    if (window.mixsimLoading) return;
    window.mixsimLoading = true;
    const script = document.createElement("script");
    script.type = "module";
    script.src = ENTRY;
    // import でたどるファイルが 1 本でも取れなければ error になり、load は出ない
    script.addEventListener("error", showLoadError);
    script.addEventListener("load", () => window.mixsimStart?.());
    document.body.append(script);
  }, []);
  return null;
}
