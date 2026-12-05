"use strict";

/* 会話の左端の目印。自分の発言ごとに細い線を 1 本、縦に並べる（Perplexity の目次と同じ形）。
   押すと、その発言（時刻の表示があれば、そこ）へ移動する。いま見えている位置の線は、長さを変えず、濃くする。
   発言が 3 つ未満のとき・画面が狭くて列の左に置けないとき・会話の画面でないときは出さない。
   ほかの画面の部品に依存しない（#chat-log の中身だけを見る） */

import { createElement } from "./dom.ts";

const MIN_MESSAGES = 3;
// 線を置くために、画面の左端から会話の列まで要る余白（px）。これより狭いと出さない
const MIN_ROOM = 72;
// 線の置き場: 会話の画面（main）の左端から、この距離だけ右（列には寄せない。Perplexity と同じ）
const EDGE = 16;

const userMessagesOf = (log: Element) =>
  [...log.children].filter((child): child is HTMLElement => child instanceof HTMLElement && child.classList.contains("chat-msg--user"));

// 発言の文（読み上げ用の「あなた: 」は除く）
const textOf = (message: HTMLElement) => (message.textContent ?? "").replace(/^あなた:\s*/, "").trim();

// 移動先: 発言の前に時刻の表示があれば、そこから見せる
function anchorOf(message: HTMLElement): HTMLElement {
  const before = message.previousElementSibling;
  return before instanceof HTMLElement && before.classList.contains("chat-time") ? before : message;
}

function initChatRail(log: HTMLElement) {
  const rail = createElement("nav", "chat-rail");
  rail.setAttribute("aria-label", "会話の発言");
  rail.hidden = true;
  document.body.append(rail);

  let messages: HTMLElement[] = [];
  let frame = 0;

  // 出すか、どこに置くか
  const place = () => {
    const rect = log.getBoundingClientRect();
    const areaLeft = (log.closest("main") ?? document.body).getBoundingClientRect().left;
    // 画面の大きさが取れる（rect.width > 0）のに、左端から列までが狭いときだけ、出さない
    const cramped = rect.width > 0 && rect.left - areaLeft < MIN_ROOM;
    const shown = messages.length >= MIN_MESSAGES && log.closest("[hidden]") === null && !cramped;
    rail.hidden = !shown;
    if (shown) rail.style.left = `${Math.round(areaLeft + EDGE)}px`;
  };

  // いま見えている位置: 画面の上から 35% の線を越えた、最後の発言
  const mark = () => {
    const line = window.innerHeight * 0.35;
    let active = 0;
    messages.forEach((message, index) => {
      if (message.getBoundingClientRect().top <= line) active = index;
    });
    [...rail.children].forEach((tick, index) => {
      tick.classList.toggle("is-active", index === active);
      if (index === active) tick.setAttribute("aria-current", "location");
      else tick.removeAttribute("aria-current");
    });
  };

  const rebuild = () => {
    messages = userMessagesOf(log);
    rail.replaceChildren(
      ...messages.map((message, index) => {
        const tick = createElement("button", "chat-rail__tick");
        const text = textOf(message);
        tick.type = "button";
        tick.title = text;
        tick.setAttribute("aria-label", `${index + 1} 番目の発言へ移動: ${text}`);
        tick.append(createElement("span", "chat-rail__line"));
        tick.addEventListener("click", () => {
          const reduced = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? false;
          anchorOf(message).scrollIntoView({ block: "start", behavior: reduced ? "auto" : "smooth" });
        });
        return tick;
      }),
    );
    place();
    mark();
  };

  // 続けて変わるとき（履歴の作り直しなど）は、1 フレームにまとめる
  const later = (work: () => void) => {
    if (frame) return;
    frame = window.requestAnimationFrame(() => {
      frame = 0;
      work();
    });
  };

  new MutationObserver(() => later(rebuild)).observe(log, { childList: true });
  window.addEventListener("scroll", () => later(mark), { passive: true });
  window.addEventListener("resize", () => later(place));
  // 会話の画面を離れる（#chat-log が隠れる）・戻る
  if (typeof ResizeObserver !== "undefined") new ResizeObserver(() => later(place)).observe(log);
  rebuild();
}

// #chat-log は、画面の骨組みと一緒にある。まだなければ、できるのを待つ
function startChatRail() {
  const found = document.querySelector<HTMLElement>("#chat-log");
  if (found) {
    initChatRail(found);
    return;
  }
  const waiting = new MutationObserver(() => {
    const log = document.querySelector<HTMLElement>("#chat-log");
    if (!log) return;
    waiting.disconnect();
    initChatRail(log);
  });
  waiting.observe(document.body, { childList: true, subtree: true });
}

startChatRail();

export { initChatRail };
