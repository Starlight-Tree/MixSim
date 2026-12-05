"use strict";

/* 会話の履歴（localStorage だけに保存）。会話の流れ（自分の吹き出し・API の回答・ガイドモードの切り替え）をそのまま残し、
   開くときは API を呼ばずに、残した回答を出して作り直す（ボタンの操作は AI も回数も使わないが、1 つずつ送り直すと、
   画面のサーバーの回数制限に近づき、作り直しも遅くなるため）。古い形（会話を進めた操作だけを残したもの）は、作り直せるところまで作り直す */

import "./ask.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import { state, statusLine, createIcon, switchView } from "./script.ts";
import { REPORT } from "./report.ts";
import { closestOf, createElement, find, required } from "./dom.ts";
import { planParagraph } from "./propose.ts";
import { showSuggestion } from "./ask.ts";
import { renderResponse } from "./chat-api.ts";
import { currentGuideField, currentGuideTitle, markPickedCandidate } from "./guide-view.ts";
import { chatMode, chatSession, addChatMessage, addUserChoice, setMode, setReplaySentAt, sendChatText, startNewChat } from "./simulate.ts";
import { parseSentAt } from "./sent-at.ts";
import { isRecord } from "./turn-util.ts";
import type { TurnOp, TurnResponse } from "./chat-types.ts";

const HISTORY_KEY = "mixsim-chat-history";
// 超えたら古いものから消す
const HISTORY_LIMIT = 50;
const HISTORY_TYPES: ReadonlySet<unknown> = new Set(["text", "mode", "field", "choice", "other", "button", "candidate", "condition", "redo", "carry"]);

// 古い形: 会話を進めた操作（種類 t と値 v）
type HistoryAction = { t: string; v: string };
// ガイドモードの提案の案内（通常の会話で、作る相談のように読めたとき。引き継ぐ内容と、始める操作）
type Suggestion = { text: string; lines: string[]; op: TurnOp; key: string };
// 会話の流れの 1 つ分。u: 自分の吹き出し（選んだ内容・入力した文。p は選んだ候補の印、at は発言の時刻（ISO 8601））、m: ガイドモードの切り替え、
// r: API の回答、c: ガイドモードの提案の案内
type LogItem =
  | { t: "u"; v: string; p?: string; at?: string }
  | { t: "m"; v: "sim" | "search" }
  | { t: "r"; v: TurnResponse }
  | { t: "c"; v: Suggestion };
type HistoryEntry = {
  id: string;
  title: string;
  decided: string | null;
  start: "search" | "sim";
  actions: HistoryAction[];
  // 新しい形。なければ、古い形（actions）
  log?: LogItem[];
  updatedAt: number;
};

// 保存できないときの置き場
let historyFallback: HistoryEntry[] | null = null;
// 今の会話の記録（最初の操作までは null）
let chatRecord: HistoryEntry | null = null;
// 作り直し中は true
let chatRestoring = false;
// 削除を確認中の会話
let confirmingId: string | null = null;

const isHistoryAction = (action: { t?: unknown; v?: unknown } | undefined): action is HistoryAction =>
  HISTORY_TYPES.has(action?.t) && typeof action?.v === "string";
// 保存した回答は、描く前に、最低限の形だけ確かめる（壊れた保存で画面が止まらないように）
const isLogItem = (item: unknown): item is LogItem => {
  if (!isRecord(item)) return false;
  const { t, v } = item;
  if (t === "u") return typeof v === "string" && (item.p === undefined || typeof item.p === "string") && (item.at === undefined || parseSentAt(item.at) !== undefined);
  if (t === "m") return v === "sim" || v === "search";
  if (t === "r") return isRecord(v) && isRecord(v.reply) && typeof v.reply.headline === "string" && isRecord(v.state);
  if (t === "c") return isRecord(v) && typeof v.text === "string" && Array.isArray(v.lines) && isRecord(v.op) && typeof v.key === "string";
  return false;
};
const isHistoryEntry = (entry: Record<string, unknown> | null | undefined): entry is HistoryEntry =>
  typeof entry?.id === "string" &&
  typeof entry.title === "string" &&
  (entry.start === "search" || entry.start === "sim") &&
  Number.isFinite(entry.updatedAt) &&
  Array.isArray(entry.actions) &&
  entry.actions.every(isHistoryAction) &&
  (entry.log === undefined || (Array.isArray(entry.log) && entry.log.every(isLogItem)));

function loadHistory(): HistoryEntry[] {
  if (historyFallback) return historyFallback;
  try {
    const saved = JSON.parse(window.localStorage.getItem(HISTORY_KEY) ?? "[]");
    return Array.isArray(saved) ? saved.filter(isHistoryEntry) : [];
  } catch {
    return [];
  }
}

// 回答ごと残すので、合計の大きさ（文字数）にも上限を置く。超えたら古いものから消す（いまの会話は残す）
const HISTORY_MAX_CHARS = 2_500_000;

function storeHistory(entries: HistoryEntry[]) {
  let kept = entries;
  let text = JSON.stringify(kept);
  while (text.length > HISTORY_MAX_CHARS && kept.length > 1) {
    kept = kept.slice(0, -1);
    text = JSON.stringify(kept);
  }
  try {
    window.localStorage.setItem(HISTORY_KEY, text);
    historyFallback = null;
  } catch {
    historyFallback = kept;
  }
}

/* ---------- 記録 ---------- */

const firstTextOf = () => {
  const message = document.querySelector("#chat-log .chat-msg--user");
  return message ? required(required(message.lastChild, "最初の発言").textContent, "最初の発言").trim() : "";
};

const fieldOfText = (text: string) => REPORT.fields.find((field) => field.name === text);

// 最初の発言の題。準備中の分野は一語にしない
function firstTitleOf() {
  const text = firstTextOf();
  const field = fieldOfText(text);
  if (!field || field.ready) return text;
  return `${text === "その他" ? "ほかの分野" : text}（準備中）`;
}

// 決めた内容の題（なければ null）。ガイドの回答の「決めた内容」から作る（guide-view.ts）
function designTitleOf() {
  const title = currentGuideTitle();
  if (title) return title;
  // 質問から始めて分野を選んだだけなら、質問が題
  const field = currentGuideField();
  return field && fieldOfText(firstTextOf()) ? `${field}の配合` : null;
}

// 操作を実行する前に呼ぶ
function recordAction(t: string, v: string) {
  if (chatRestoring) return;
  const record = (chatRecord ??= {
    id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    title: "",
    decided: null,
    start: chatMode,
    actions: [],
    // この後すぐ、操作の時刻にする
    updatedAt: 0,
  });
  record.actions.push({ t, v });
  record.updatedAt = Date.now();
  storeHistory([record, ...loadHistory().filter((entry) => entry.id !== record.id)].slice(0, HISTORY_LIMIT));
  // 題は、結果が出てから決める
  setTimeout(syncHistory, 0);
}

// 会話の流れの記録（API の回答を受けたあと・選んだあとに呼ぶ）
function recordLog(items: LogItem[]) {
  if (chatRestoring) return;
  const record = (chatRecord ??= {
    id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    title: "",
    decided: null,
    start: "search",
    actions: [],
    log: [],
    updatedAt: 0,
  });
  (record.log ??= []).push(...items);
  record.updatedAt = Date.now();
  storeHistory([record, ...loadHistory().filter((entry) => entry.id !== record.id)].slice(0, HISTORY_LIMIT));
  if (items.some((item) => item.t === "r" && item.v.reply.kind === "guide_report")) notifyReports();
  // 題は、結果が出てから決める
  setTimeout(syncHistory, 0);
}

// 今の会話で出したレポート（新しい順）。「レポート」タブは、会話ごとに分かれる（記録は会話の流れの中の回答）
function reportsOfChat(): TurnResponse[] {
  const reports: TurnResponse[] = [];
  for (const item of chatRecord?.log ?? []) if (item.t === "r" && item.v.reply.kind === "guide_report") reports.unshift(item.v);
  return reports;
}

// 今の会話が変わった・レポートが増えた（report-list.ts が、タブを出し直す。読み込みの順のため、イベントで知らせる）
const notifyReports = () => document.dispatchEvent(new CustomEvent("mixsim:reports-changed"));

// 並び順は変えない
function syncHistory() {
  const record = chatRecord;
  if (!record || chatRestoring) return;
  record.decided = designTitleOf() ?? record.decided;
  record.title = record.decided || firstTitleOf() || record.title || "会話";
  storeHistory(loadHistory().map((entry) => (entry.id === record.id ? record : entry)));
  renderHistory();
}

// 会話を作り直す前に呼ぶ
function leaveHistory() {
  chatRecord = null;
  chatRestoring = false;
  find('[data-view="simulate"]').classList.remove("is-restoring");
  notifyReports();
}

/* ---------- 開き直し ---------- */

// 古い形の記録の作り直し。会話を進めた操作を、順にたどる。ガイドモードの質問・候補・決めた内容の操作は、画面の部品が変わったので、作り直せない
const REPLAY_BUTTON = "#chat-log .chat-actions button, #chat-log .chat-follow-ups button";
const GUIDE_ACTIONS: ReadonlySet<string> = new Set(["field", "choice", "other", "candidate", "redo", "carry"]);

// 行えなければ false
function replayAction({ t, v }: HistoryAction) {
  // 古い記録の養生・材齢の切り替えは読み飛ばす
  if (t === "condition") return true;
  if (GUIDE_ACTIONS.has(t)) return false;
  if (t === "text") {
    find<HTMLTextAreaElement>("#chat-input").value = v;
    sendChatText();
  } else if (t === "mode") setMode(v === "sim" ? "sim" : "search", { resume: false });
  else {
    const button = [...document.querySelectorAll<HTMLButtonElement>(REPLAY_BUTTON)].filter((item) => !item.disabled && item.textContent === v).pop();
    if (!button) return false;
    button.click();
  }
  return true;
}

// 新しい形の記録の作り直し。API は呼ばない（保存した回答を、そのまま出す）。出せたところまでの数を返す
function replayLog(log: LogItem[]) {
  let done = 0;
  try {
    for (const item of log) {
      if (item.t === "u") {
        // 保存した時刻で出す（古い履歴は、時刻なし）
        setReplaySentAt(item.at ?? null);
        addUserChoice(item.v);
        if (item.p) markPickedCandidate(item.p);
      } else if (item.t === "m") setMode(item.v, { resume: false });
      else if (item.t === "r") renderResponse(item.v);
      else showSuggestion(item.v);
      done += 1;
    }
  } catch {
    // 出せなかったところから先は、作り直せなかったことにする
  }
  return done;
}

async function openHistory(id: string) {
  const saved = loadHistory().find((entry) => entry.id === id);
  if (!saved) {
    renderHistory();
    return;
  }
  if (chatRecord?.id === id) {
    if (state.section !== "simulate" || state.tab.simulate !== "simulate") {
      switchView(() => {
        state.section = "simulate";
        state.tab.simulate = "simulate";
      }, `「${saved.title}」に戻ります。`);
    }
    return;
  }
  startNewChat();
  chatRecord = structuredClone(saved);
  const session = chatSession;
  const view = find('[data-view="simulate"]');
  chatRestoring = true;
  view.classList.add("is-restoring");
  let done = 0;
  const steps = saved.log ?? saved.actions;
  try {
    if (saved.log) done = replayLog(saved.log);
    else {
      if (saved.start === "sim") setMode("sim", { resume: false });
      for (const action of saved.actions) {
        if (!replayAction(action)) break;
        done += 1;
        // 作り直し中の処理は待ち時間がないので、1 回譲る
        await new Promise((resolve) => setTimeout(resolve, 0));
        if (session !== chatSession) return;
      }
    }
  } finally {
    if (session === chatSession) {
      chatRestoring = false;
      view.classList.remove("is-restoring");
    }
  }
  if (done < steps.length) {
    // 作り直せたところまでにする
    if (chatRecord.log) chatRecord.log = chatRecord.log.slice(0, done);
    else chatRecord.actions = chatRecord.actions.slice(0, done);
    addChatMessage("bot", planParagraph("この会話は、ここから先を作り直せませんでした。"));
    // 開いただけでは、保存を短くしない
    renderHistory();
  } else {
    // 古い形の題は直す
    syncHistory();
  }
  notifyReports();
  window.scrollTo(0, document.documentElement.scrollHeight);
  find<HTMLTextAreaElement>("#chat-input").focus({ preventScroll: true });
  statusLine.textContent = `「${saved.title}」を開きました。`;
}

/* ---------- 一覧 ---------- */

const TRASH_PATH =
  "M3.5 5.5h13M8 5.5V3.8c0-.7.5-1.3 1.2-1.3h1.6c.7 0 1.2.6 1.2 1.3v1.7M5.2 5.5l.7 10.2c0 .6.5 1.1 1.1 1.1h6c.6 0 1.1-.5 1.1-1.1l.7-10.2M8.3 9v4.5M11.7 9v4.5";

const historyTimeOf = (time: number) =>
  new Date(time).toLocaleString("ja-JP", { month: "numeric", day: "numeric", hour: "numeric", minute: "2-digit" });

function createHistoryButton(className: string, label: string | undefined, action: string, id: string) {
  const button = createElement("button", className, label);
  button.type = "button";
  button.dataset.historyAction = action;
  button.dataset.historyId = id;
  return button;
}

// 数と単位の間などで折り返さない
const wrapSafeTitleOf = (title: string) =>
  title.replace(/(\d) (?=m|N|L)|(\S) (?=以[上下])/g, "$1$2 ").replace("（準備中）", "（準⁠備⁠中）");

function createHistoryItem(entry: HistoryEntry) {
  const item = createElement("li", "side-history__item");
  const open = createHistoryButton("side-history__open", undefined, "open", entry.id);
  open.title = entry.title;
  open.append(
    createElement("span", "side-history__name", wrapSafeTitleOf(entry.title)),
    createElement("span", "side-history__time", historyTimeOf(entry.updatedAt)),
  );
  if (chatRecord?.id === entry.id) {
    item.toggleAttribute("data-current", true);
    open.setAttribute("aria-current", "true");
  }
  item.append(open);
  // 削除は 2 段階
  if (confirmingId === entry.id) {
    const confirm = createElement("span", "side-history__confirm");
    confirm.append(
      createHistoryButton("side-history__small side-history__small--danger", "削除する", "delete", entry.id),
      createHistoryButton("side-history__small", "やめる", "cancel", entry.id),
    );
    item.append(confirm);
  } else {
    const trash = createHistoryButton("side-history__delete", undefined, "confirm", entry.id);
    trash.title = "削除";
    trash.setAttribute("aria-label", `「${entry.title}」を削除`);
    trash.append(createIcon(18, TRASH_PATH));
    item.append(trash);
  }
  return item;
}

function renderHistory() {
  const list = find<HTMLElement>("#side-history-list");
  const entries = loadHistory();
  // 同じなら作り直さない（フォーカスを保つ）
  const key = JSON.stringify([entries.map((entry) => [entry.id, entry.title, historyTimeOf(entry.updatedAt)]), confirmingId, chatRecord?.id]);
  if (list.dataset.key !== key) {
    list.replaceChildren(...entries.map(createHistoryItem));
    list.dataset.key = key;
  }
  find<HTMLElement>("#side-history-empty").hidden = entries.length > 0;
}

// 作り直した後にフォーカスを戻す
function focusHistory(id: string, action: string) {
  find("#side-history-list").querySelector<HTMLElement>(`[data-history-action="${action}"][data-history-id="${CSS.escape(id)}"]`)?.focus();
}

function setConfirming(id: string | null) {
  confirmingId = id;
  renderHistory();
}

function cancelDelete() {
  const id = confirmingId;
  setConfirming(null);
  if (id) focusHistory(id, "confirm");
}

function deleteHistory(id: string) {
  const entries = loadHistory();
  const index = entries.findIndex((entry) => entry.id === id);
  if (index < 0) return;
  const rest = entries.filter((entry) => entry.id !== id);
  storeHistory(rest);
  confirmingId = null;
  // 開いている会話を消したら、新しい会話にする
  if (chatRecord?.id === id) startNewChat({ stay: true });
  renderHistory();
  const next = rest[Math.min(index, rest.length - 1)];
  if (next) focusHistory(next.id, "open");
  else find<HTMLElement>("#side-history").focus();
  statusLine.textContent = `「${required(entries[index], "削除する会話").title}」を削除しました。`;
}

find<HTMLElement>("#side-history-list").addEventListener("click", (event) => {
  const button = event.target instanceof Element ? event.target.closest<HTMLElement>("[data-history-action]") : null;
  if (!button) return;
  const { historyAction: action } = button.dataset;
  const id = required(button.dataset.historyId, "会話の id");
  if (action === "open") {
    setConfirming(null);
    openHistory(id);
  } else if (action === "confirm") {
    setConfirming(id);
    focusHistory(id, "cancel");
  } else if (action === "delete") deleteHistory(id);
  else cancelDelete();
});

find<HTMLElement>("#side-history-list").addEventListener("keydown", (event) => {
  if (event.key !== "Escape" || !confirmingId) return;
  // 重ねたサイドパネルは閉じない
  event.preventDefault();
  event.stopPropagation();
  cancelDelete();
});

document.addEventListener("mousedown", (event) => {
  if (confirmingId && !closestOf(event.target, "#side-history-list")) setConfirming(null);
});

// 別のタブの変更を反映する
window.addEventListener("storage", (event) => {
  if (event.key === HISTORY_KEY) renderHistory();
});

renderHistory();

export type { LogItem, Suggestion };
export { chatRestoring, recordAction, recordLog, syncHistory, leaveHistory, renderHistory, reportsOfChat, TRASH_PATH };
