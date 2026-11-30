import type { Metadata, Viewport } from "next";
import type { ReactNode } from "react";

export const metadata: Metadata = {
  title: "MixSim",
  description: "材料の配合レシピと物性データを並べて見て、条件に合う配合を探すアプリです。値は架空の仮の値です。",
};

export const viewport: Viewport = { colorScheme: "light dark" };

// 描画の前にテーマを適用する（ちらつき防止）
const THEME_SCRIPT =
  'try{var t=localStorage.getItem("mixsim-theme");if(t===\'light\'||t===\'dark\')document.documentElement.dataset.theme=t}catch(e){}';

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="ja" suppressHydrationWarning>
      <head>
        <script dangerouslySetInnerHTML={{ __html: THEME_SCRIPT }} />
        <link rel="preconnect" href="https://fonts.googleapis.com" />
        <link rel="preconnect" href="https://fonts.gstatic.com" crossOrigin="" />
        <link
          rel="stylesheet"
          href="https://fonts.googleapis.com/css2?family=Inter:wght@100..900&family=Noto+Sans+JP:wght@100..900&display=swap"
        />
        <link rel="stylesheet" href="/legacy/style.css" />
      </head>
      <body>{children}</body>
    </html>
  );
}
