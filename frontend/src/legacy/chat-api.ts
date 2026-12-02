"use strict";

/* チャット: 画面のサーバーの POST /api/chat/turn（API の中継）を呼び、回答を出す。
   自由入力（text）は、AI が「発話 → 操作」の翻訳だけをして、計算・結論・表は API（Go）が作る。ガイドモードの操作（ボタンと数値の入力）は、
   AI も回数も使わずに、そのまま API に送る（docs/api.md の「チャット」「ガイドモード」）。ここは、送って、返ってきた形を画面の部品に並べるだけ */

import { chatRestoring, recordLog } from "./history.ts";
import { createElement } from "./dom.ts";
import { statusLine, openPropertyList } from "./script.ts";
import { openDetail } from "./detail.ts";
import { createNote, createReportSection, createReportTable, createSummary } from "./report.ts";
import { dismissPending } from "./propose.ts";
import {
  addChatDivider, addChatMessage, addUserChoice, chatBusy, createChatButton, revealChat, setMode, showWaiting, startGuideChat,
} from "./simulate.ts";
import {
  actionLabeled, createFollowUps, guideBlockOf, guideStep, markPickedCandidate, reshowChoices, setGuideState, showGuideReply,
  showSteps,
} from "./guide-view.ts";
import { numericOpOf } from "./guide-input.ts";
import type { LogItem } from "./history.ts";
import type { TurnAction, TurnBlock, TurnInput, TurnOp, TurnReply, TurnResponse } from "./chat-types.ts";
import type { Cell } from "./types.ts";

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

/* ---------- 出す（通常の会話） ---------- */

const alignClassOf = (align: string | undefined) => (align === "name" ? "name-cell" : align === "num" ? "num" : undefined);

// 通常の会話の部品。表・項目と値・名前ごとの説明。ガイドの部品は、guide-view.ts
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
  return guideBlockOf(block);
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

function showSearchReply(data: TurnResponse) {
  const { reply } = data;
  const steps = listOf(data.steps);
  if (steps.length) showSteps(steps);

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

  const actions = listOf(reply.actions);
  if (actions.length) createFollowUps(message, actions);
  revealChat(message, "start");
  // ガイドの途中や完了後の質問への回答は、続きに戻るボタンと区切りが付く
  if (reply.divider) addChatDivider(reply.divider);
  statusLine.textContent = "回答を表示しました。";
  // 続きに戻るボタンがない回答（読み取れなかった・範囲外）は、押せるものが消えているので、直前の質問を出し直す
  if (data.state.design && !actions.some(({ op }) => op.type === "guide_resume")) reshowChoices();
}

/* ---------- 出す（失敗） ---------- */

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

/* ---------- 回答を出す（入口） ---------- */

// 回答を出して、会話の状態を進める。履歴の作り直しも、保存した回答を、これで出す（API は呼ばない）
function renderResponse(data: TurnResponse) {
  turnState = data.state;
  if (data.reply.kind?.startsWith("guide_")) {
    showGuideReply(data);
    return;
  }
  showSearchReply(data);
  // 決めた内容の帯は、通常の会話の回答でも、ガイドの設計があれば付いてくる
  setGuideState(data);
}

type AskOptions = {
  // 自分の吹き出しに出した文（履歴に残す）。ボタンは、ボタンの名前
  user?: string;
  // 選んだ候補の印（候補の表の行に印を付けて、履歴にも残す）
  pick?: string;
  // ガイドモードに切り替えて始めたとき
  mode?: "sim";
};

// 発話（またはボタンの操作）を送り、回答を出す。発話の吹き出しは、呼ぶ前に出しておく。出せたら true
async function askTurn(input: TurnInput, options: AskOptions = {}) {
  // 履歴の作り直しは、AI を呼び直さない（回数と費用を使わないため）。古い形の履歴の自由入力が、ここに来る
  if (chatRestoring) {
    addChatMessage("bot", createElement("p", "", "履歴の開き直しでは、自由入力の回答は呼び直しません。"));
    return false;
  }
  const finish = showWaiting();
  const result = await postTurn(input);
  if (!finish()) return false;
  if ("failure" in result) {
    showFailure(result.failure);
    reshowChoices();
    return false;
  }
  const items: LogItem[] = [];
  if (options.user !== undefined) items.push({ t: "u", v: options.user, ...(options.pick ? { p: options.pick } : {}) });
  if (options.mode) items.push({ t: "m", v: options.mode });
  items.push({ t: "r", v: result.data });
  recordLog(items);
  renderResponse(result.data);
  return true;
}

/* ---------- ボタンと入力欄 ---------- */

// ボタン（選択肢・決めた内容の帯）を選んだ。選択肢を畳み、内容を自分の吹き出しにして、操作をそのまま API に送る
function chooseAction({ label, op }: Pick<TurnAction, "label" | "op">) {
  if (chatBusy) return;
  addUserChoice(label);
  const pick = op.type === "guide_pick" && typeof op.pick_key === "string" ? op.pick_key : undefined;
  if (pick) markPickedCandidate(pick);
  // 完了した設計のあと、新しい会話で始める。今の会話の記録には残さない（開き直しで、新しい会話を作らないため）
  if (op.type === "new_design") {
    startGuideChat(op);
    return;
  }
  const start = op.type === "start_guide";
  if (start) setMode("sim", { resume: false });
  void askTurn({ type: "op", op }, { user: label, pick, mode: start ? "sim" : undefined });
}

// ガイドモードで始める。通常の会話で読み取った内容を引き継ぐときも、これ（label の吹き出しは、呼ぶ側が出している）
function startGuide(op: TurnOp, label: string) {
  setMode("sim", { resume: false });
  void askTurn({ type: "op", op }, { user: label, mode: "sim" });
}

// 下の入力欄の文。ガイドモード・完了後は、ボタンの名前と数値だけの入力を、そのまま操作にして送る（AI も回数も使わない）。それ以外は AI へ
function sendGuideText(text: string) {
  const action = actionLabeled(text);
  if (action) {
    chooseAction(action);
    return;
  }
  const op = numericOpOf(text, guideStep(turnState));
  dismissPending();
  addUserChoice(text);
  if (op) void askTurn({ type: "op", op }, { user: text });
  else void askTurn({ type: "text", text }, { user: text });
}

const getTurnState = () => turnState;

export type { TurnInput, AskOptions };
export { askTurn, resetTurnState, renderResponse, chooseAction, startGuide, sendGuideText, getTurnState };
