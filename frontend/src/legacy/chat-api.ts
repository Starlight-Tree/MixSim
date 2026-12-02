"use strict";

/* チャットの自由入力: 画面のサーバーの POST /api/chat/turn（API の中継）を呼び、回答を出す。
   AI は「発話 → 操作」の翻訳だけで、計算・結論・表は API（Go）が作る。ここは、送って、返ってきた形を画面の部品に並べるだけ（docs/api.md の「チャット」） */

import { chatRestoring } from "./history.ts";
import { createElement } from "./dom.ts";
import { statusLine, openPropertyList } from "./script.ts";
import { openDetail } from "./detail.ts";
import { createNote, createReportSection, createReportTable, createSummary } from "./report.ts";
import { addChatMessage, askButtons, createChatButton, revealChat, showWaiting } from "./simulate.ts";
import type { ChatChoice } from "./simulate.ts";
import type { DesignTarget, Found } from "./plan.ts";
import type { Cell } from "./types.ts";

// 操作の中身は API が検査する（ここでは作らない。API が返したボタンの操作を、そのまま送り返す）
type TurnOp = { type: string } & Record<string, unknown>;
type TurnInput = { type: "text"; text: string } | { type: "op"; op: TurnOp };
type TurnColumn = { label: string; align: string };
type TurnCell = { t: string };
type TurnBlock = {
  type: string;
  title?: string;
  label?: string;
  columns?: TurnColumn[] | null;
  rows?: TurnCell[][] | null;
  items?: { term: string; text: string }[] | null;
};
type TurnReply = {
  headline: string;
  detail?: string;
  premise?: string[] | null;
  blocks?: TurnBlock[] | null;
  refs?: { type: string; id?: number; text: string }[] | null;
  actions?: { label: string; op: TurnOp }[] | null;
};
type TurnResponse = {
  understood?: { label: string; text: string }[] | null;
  reply: TurnReply;
  steps?: { title: string; count: number }[] | null;
  state: Record<string, unknown>;
  quota?: { used: number; limit: number } | null;
};
type TurnFailure = { status: number; code: string };

// 会話の状態は、API が返したものを次の発話にそのまま付ける（API が毎回検査する。権限や回数は入っていない）
let turnState: Record<string, unknown> | null = null;

function resetTurnState() {
  turnState = null;
}

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null && !Array.isArray(value);
const listOf = <Item>(value: Item[] | null | undefined): Item[] => value ?? [];

/* ---------- 送る ---------- */

async function postTurn(input: TurnInput): Promise<{ data: TurnResponse } | { failure: TurnFailure }> {
  let response: Response;
  try {
    response = await fetch("/api/chat/turn", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(turnState ? { v: 1, input, state: turnState } : { v: 1, input }),
      signal: AbortSignal.timeout(30_000),
    });
  } catch {
    return { failure: { status: 0, code: "network" } };
  }
  let body: unknown = null;
  try {
    body = await response.json();
  } catch {
    // JSON でない応答（途中の機器の応答など）は、状態だけで扱う
  }
  if (response.ok && isRecord(body) && isRecord(body.reply) && typeof body.reply.headline === "string" && isRecord(body.state)) {
    // 形は、自分の API が保証している（docs/api.md）
    return { data: body as unknown as TurnResponse };
  }
  const code = isRecord(body) ? (typeof body.code === "string" ? body.code : typeof body.error === "string" ? body.error : "") : "";
  return { failure: { status: response.status, code } };
}

/* ---------- 出す ---------- */

const alignClassOf = (align: string) => (align === "name" ? "name-cell" : align === "num" ? "num" : undefined);

function blockOf(block: TurnBlock) {
  if (block.type === "table") {
    const columns = listOf(block.columns).map(({ label, align }) => ({ label, className: alignClassOf(align) }));
    const rows = listOf(block.rows).map((row) => row.map((cell): Cell => cell.t));
    return createReportTable(block.label ?? block.title ?? "表", columns, rows);
  }
  // facts は項目と値、notes は名前ごとの説明
  const items = listOf(block.items);
  if (block.type === "facts") {
    const rows = items.map(({ term, text }): Cell[] => [term, text]);
    return createReportSection(block.title ?? "", createReportTable(block.title ?? "項目と値", [{ label: "項目", className: "name-cell" }, { label: "値", className: "num" }], rows));
  }
  if (block.type === "notes") {
    const rows = items.map(({ term, text }): Cell[] => [term, text]);
    return createReportSection(block.title ?? "", createReportTable(block.title ?? "説明", [{ label: "名前", className: "name-cell" }, { label: "説明" }], rows));
  }
  return null;
}

function refsOf(refs: NonNullable<TurnReply["refs"]>) {
  const row = createElement("div", "search-refs");
  row.append(createElement("span", "search-refs__label", "参照"));
  let count = 0;
  refs.forEach(({ type, id, text }) => {
    if ((type === "mix" || type === "material") && typeof id === "number") {
      row.append(createChatButton(text, "chip search-ref", () => openDetail(type, id)));
      count += 1;
    } else if (type === "property_list") {
      row.append(createChatButton(text, "chip search-ref", openPropertyList));
      count += 1;
    }
  });
  return count ? row : null;
}

// 実際に行った処理（API が数えた件数）。開いて読む
function stepsOf(steps: NonNullable<TurnResponse["steps"]>) {
  const run = createElement("details", "chat-run");
  run.append(createElement("summary", "", `処理 ${steps.length} 件が完了`));
  const list = createElement("ol", "chat-steps");
  steps.forEach(({ title, count }) => {
    const item = createElement("li");
    item.append(createElement("span", "chat-step-title", title), createElement("span", "chat-step-result", `✓ ${count} 件`));
    list.append(item);
  });
  run.append(list);
  return run;
}

// ガイドモードへ引き継ぐ内容（API の start_guide の操作から。API はガイドの計算をまだ持たないので、画面のガイドへ渡す）
function foundOf(op: TurnOp): Found | null {
  const mixId = Array.isArray(op.mix_ids) ? op.mix_ids[0] : undefined;
  if (typeof mixId === "number") return { mixId };
  const target: Partial<DesignTarget> = {};
  if (typeof op.conductivity_max === "number") target.conductivity = op.conductivity_max;
  if (typeof op.strength_min === "number") target.strength = op.strength_min;
  return Object.keys(target).length ? { target } : null;
}

function showReply(data: TurnResponse, onStartGuide: (found: Found) => void) {
  const { reply } = data;
  const steps = listOf(data.steps);
  if (steps.length) revealChat(addChatMessage("bot", stepsOf(steps)));

  const report = createElement("div", "report search-answer");
  report.append(createSummary(reply.headline, reply.detail ?? ""));
  const understood = listOf(data.understood);
  if (understood.length) report.append(createNote(`読み取った内容: ${understood.map(({ label, text }) => `${label} ${text}`).join("、")}`));
  listOf(reply.premise).forEach((line) => report.append(createNote(line)));
  listOf(reply.blocks).forEach((block) => {
    const element = blockOf(block);
    if (element) report.append(element);
  });
  const refs = refsOf(listOf(reply.refs));
  if (refs) report.append(refs);
  if (data.quota) report.append(createNote(`今日の自由入力: ${data.quota.used} / ${data.quota.limit} 回`));
  const message = addChatMessage("bot", report);

  const choices: ChatChoice[] = [];
  listOf(reply.actions).forEach(({ label, op }) => {
    if (op.type === "start_guide") {
      const found = foundOf(op);
      if (found) choices.push({ label, className: "chat-follow", onChoose: () => onStartGuide(found) });
    } else {
      choices.push({ label, className: "chat-follow", onChoose: () => void askTurn({ type: "op", op }, onStartGuide) });
    }
  });
  if (choices.length) askButtons(message, choices, "chat-follow-ups");
  revealChat(message, "start");
  statusLine.textContent = "回答を表示しました。";
}

const TEXT_OF_FAILURE: Record<string, string> = {
  quota_user: "今日の自由入力の上限に達しました。ボタンの操作は使えます。明日、また使えます。",
  quota_all: "今日の自由入力は、全体の上限に達しました。ボタンの操作は使えます。明日、また使えます。",
  too_fast: "続けて送りすぎです。少し待ってから、もう一度送ってください。",
  chat_disabled: "自由入力は、今は使えません。ボタンの操作は使えます。",
  llm_limited: "自由入力は、今は混み合っています。少し待ってから、もう一度送ってください。",
  llm_unavailable: "回答を作れませんでした。少し待ってから、もう一度送ってください（今回も回数に数えています）。",
  rate_limited: "アクセスが続いたため、一時的に止めています。1 分ほど待ってから、もう一度送ってください。",
};

function showFailure({ status, code }: TurnFailure) {
  const text = status === 401 ? "自由入力は、ログインした人だけが使えます。" : (TEXT_OF_FAILURE[code] ?? "回答を作れませんでした。もう一度送ってください。");
  const paragraph = createElement("p", "", text);
  const message = addChatMessage("bot", paragraph);
  if (status === 401) {
    const link = createElement("a", "chip chip--primary", "ログインする");
    link.href = "/login";
    message.append(link);
  }
  revealChat(message);
  statusLine.textContent = text;
}

/* ---------- 入口 ---------- */

// 発話（またはボタンの操作）を送り、回答を出す。発話の吹き出しは、呼ぶ前に出しておく
async function askTurn(input: TurnInput, onStartGuide: (found: Found) => void) {
  // 履歴の開き直しは、AI を呼び直さない（回数と費用を使わないため）
  if (chatRestoring) {
    addChatMessage("bot", createElement("p", "", "履歴の開き直しでは、自由入力の回答は呼び直しません。"));
    return;
  }
  const finish = showWaiting();
  const result = await postTurn(input);
  if (!finish()) return;
  if ("failure" in result) {
    showFailure(result.failure);
    return;
  }
  turnState = result.data.state;
  showReply(result.data, onStartGuide);
}

export type { TurnInput };
export { askTurn, resetTurnState };
