/* 画面のデータ。Next.js のサーバーが API から集めて、ページに埋め込んだもの（src/lib/legacy-db.ts） */
import type { LegacyDb } from "../lib/legacy-db.ts";

const element = document.getElementById("mixsim-data");
if (!element?.textContent) throw new Error("画面のデータがページにありません");
const DB: LegacyDb = JSON.parse(element.textContent);

export { DB };
