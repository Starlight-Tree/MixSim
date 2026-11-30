"use client";

import { useEffect } from "react";

// 画面の JS（public/legacy）。全部が同じグローバルを使うので、この順で 1 回だけ実行する
const SCRIPTS = [
  "data", "frame", "script", "wide-table", "insulation", "detail", "report", "plan", "propose", "ask", "history", "simulate",
];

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
    // 開発時の二重実行や再マウントで、同じ JS を 2 回流さない（const の再宣言で止まる）
    if (window.mixsimLoading) return;
    window.mixsimLoading = true;
    let failed = false;
    SCRIPTS.forEach((name, index) => {
      const script = document.createElement("script");
      script.src = `/legacy/${name}.js`;
      // 並べて取りに行き、実行は追加した順
      script.async = false;
      script.addEventListener("error", () => {
        failed = true;
        showLoadError();
      });
      if (index === SCRIPTS.length - 1) {
        script.addEventListener("load", () => {
          if (!failed) window.mixsimStart?.();
        });
      }
      document.body.append(script);
    });
  }, []);
  return null;
}
