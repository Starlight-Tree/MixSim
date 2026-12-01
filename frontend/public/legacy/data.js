"use strict";

/* 画面のデータ。Next.js のサーバーが API から集めて、ページに埋め込んだもの（src/lib/legacy-db.ts） */
const DB = JSON.parse(document.getElementById("mixsim-data").textContent);

export { DB };
