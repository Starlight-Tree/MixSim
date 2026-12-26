// ガイドモードのテストの土台（jsdom）。実際の画面の骨組み（Markup）と、API の実際のデータ（guide-api-data.json）から、
// 画面の JS（main.ts）を読み込み、チャットの API（POST /api/chat/turn）だけを、録った回答で返す偽物に差し替える。
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { vi } from "vitest";
import { Markup } from "../../components/Markup.tsx";
import type { ApiData } from "../../lib/api-types.ts";
import { toLegacyDb, toScriptJson } from "../../lib/legacy-db.ts";
import type { TurnResponse } from "../chat-types.ts";
import apiData from "./guide-api-data.json";
import highInsulation from "./guide-high-insulation.json";
import relax from "./guide-relax.json";
import fix from "./guide-fix.json";
import searchCarry from "./guide-search-carry.json";
import suggest from "./guide-suggest.json";
import toggle from "./guide-toggle.json";
import materials from "./guide-materials.json";
import report from "./guide-report.json";

type Step = { label: string | null; input: { type: string; op?: Record<string, unknown>; text?: string }; response: TurnResponse };
type Scenario = { name: string; steps: Step[] };

// 録った通しの道（src/legacy/fixtures/record-guide.mjs が、使い捨ての API から取ったもの）
const SCENARIOS = { highInsulation, relax, fix, searchCarry, suggest, toggle, report, materials } as unknown as Record<string, Scenario>;

type Call = { input: Step["input"]; state: unknown };

// 録った回答を、順に返す偽の API。送られた入力と状態が、録ったものと違えば、mismatches に残す（偽の中で投げると、画面の通信の失敗になるため）
function scriptedApi(steps: Step[], start = 0) {
  const calls: Call[] = [];
  const mismatches: string[] = [];
  let index = start;
  const fetchImpl = async (_url: unknown, init?: RequestInit) => {
    const body = JSON.parse(String(init?.body ?? "{}")) as { input: Step["input"]; state?: unknown };
    calls.push({ input: body.input, state: body.state });
    const expected = steps[index];
    const previous = steps[index - 1];
    if (!expected) {
      mismatches.push(`録った回答がありません（${index} 番目）`);
      return new Response(JSON.stringify({ detail: "録った回答がありません", code: "invalid_request" }), { status: 400 });
    }
    if (JSON.stringify(body.input) !== JSON.stringify(expected.input)) {
      mismatches.push(`${index} 番目の入力が違います: ${JSON.stringify(body.input)} / 録った入力 ${JSON.stringify(expected.input)}`);
    }
    // 状態は、直前の回答のものを、そのまま付ける（新しい設計は新しい会話なので、付けない）
    const expectedState = expected.input.op?.type === "new_design" ? undefined : previous?.response.state;
    if (JSON.stringify(body.state) !== JSON.stringify(expectedState)) {
      mismatches.push(`${index} 番目の状態が、直前の回答の状態と違います`);
    }
    index += 1;
    return new Response(JSON.stringify(expected.response), { status: 200, headers: { "content-type": "application/json" } });
  };
  return { fetchImpl, calls, mismatches, used: () => index };
}

// 画面の JS が使うブラウザーの機能のうち、jsdom にないもの
function stubBrowser() {
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    value: (query: string) => ({ matches: false, media: query, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }),
  });
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
  Element.prototype.scrollIntoView = () => {};
  window.scrollTo = () => {};
}

// 画面を作り直して、チャットの画面を開く（新しい会話）。fetchImpl は、チャットの API の偽物
async function mountPage(fetchImpl: FetchImpl, options: PageOptions = {}) {
  window.localStorage.clear();
  window.sessionStorage.clear();
  await loadPage(fetchImpl, options);
  click(document.querySelector("#new-chat"));
  await settle();
}

type FetchImpl = (url: unknown, init?: RequestInit) => Promise<Response>;
// data は、API の応答（既定は録ったサンプルデータ）。canRegister は、測定値を登録できる人か
type PageOptions = { data?: ApiData; canRegister?: boolean };
const sampleData = () => structuredClone(apiData) as unknown as ApiData;

// ページを開く（読み直す）。ブラウザーに残した物は、消さない
async function loadPage(fetchImpl: FetchImpl, { data = sampleData(), canRegister = false }: PageOptions = {}) {
  vi.resetModules();
  document.body.innerHTML = "";
  const db = toLegacyDb(data, canRegister);
  document.body.innerHTML = `${renderToStaticMarkup(createElement(Markup, { user: null, conductivityTemperature: db.conductivity_temperature }))}<script id="mixsim-data" type="application/json">${toScriptJson(db)}</script>`;
  stubBrowser();
  vi.stubGlobal("fetch", fetchImpl);
  await import("../main.ts");
  window.mixsimStart?.();
}

const click = (element: Element | null | undefined) => {
  if (!(element instanceof HTMLElement)) throw new Error("押せる要素がありません");
  element.click();
};

// 非同期の処理（偽の API の応答・画面の描画）が終わるまで待つ
async function settle() {
  for (let round = 0; round < 6; round += 1) await new Promise((resolve) => setTimeout(resolve, 0));
  await vi.waitFor(() => {
    if (document.querySelector(".chat-waiting")) throw new Error("回答を待っています");
  });
}

const textOf = (element: Node) => (element.textContent ?? "").trim();

// いま押せるボタン（名前と要素）。選択肢のパネル・回答のあとのボタン・最初の画面の選択肢・案内のボタン
function buttons() {
  const selector = [
    "#chat-panel-slot button.chat-option",
    "#chat-log .chat-follow-ups button",
    "#chat-log .chat-actions button",
    "#chat-log .chat-entry__choices button",
  ].join(", ");
  return [...document.querySelectorAll<HTMLButtonElement>(selector)].map((button) => ({
    label: textOf(button.querySelector(".chat-option-text")?.firstChild ?? button),
    button,
  }));
}

async function choose(label: string) {
  const found = buttons().filter((item) => item.label === label).pop();
  if (!found) throw new Error(`「${label}」のボタンがありません: ${buttons().map((item) => item.label).join(" | ")}`);
  click(found.button);
  await settle();
}

async function typeText(text: string) {
  const input = document.querySelector<HTMLTextAreaElement>("#chat-input");
  if (!input) throw new Error("入力欄がありません");
  input.value = text;
  input.dispatchEvent(new Event("input", { bubbles: true }));
  document.querySelector<HTMLFormElement>("#chat-composer")?.requestSubmit();
  await settle();
}

async function clickTrail(name: string) {
  const button = [...document.querySelectorAll<HTMLButtonElement>("#chat-trail button")].find((item) => item.title === `${name}を直す`);
  click(button);
  await settle();
}

const log = () => document.querySelector("#chat-log") as HTMLElement;
const lastBot = () => [...document.querySelectorAll("#chat-log .chat-msg--bot")].pop() as HTMLElement;
const trailTexts = () => [...document.querySelectorAll("#chat-trail button")].map(textOf);

export type { Step, Scenario };
export { SCENARIOS, scriptedApi, mountPage, loadPage, sampleData, settle, click, choose, typeText, clickTrail, buttons, log, lastBot, textOf, trailTexts };
