"use strict";

/* 会話の履歴（localStorage だけに保存）。会話を進めた操作を残し、開くときは操作をたどって作り直す */

import "./ask.js"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.js を参照）
import { typeNameOf, state, $, statusLine, createElement, createIcon, switchView } from "./script.js";
import { REPORT } from "./report.js";
import { PLAN, quantityM3, plainNumber, quantityText, planOfPick } from "./plan.js";
import { design, planParagraph, chooseListedCandidate, STEP_NAMES, redo } from "./propose.js";
import {
  chatMode, designDone, chatSession, addChatMessage, setMode, carryIntoChat, sendChatText, startNewChat,
} from "./simulate.js";

const HISTORY_KEY = "mixsim-chat-history";
// 超えたら古いものから消す
const HISTORY_LIMIT = 50;
const HISTORY_TYPES = new Set(["text", "mode", "field", "choice", "other", "button", "candidate", "condition", "redo", "carry"]);

// 保存できないときの置き場
let historyFallback = null;
// 今の会話の記録（最初の操作までは null）
let chatRecord = null;
// 作り直し中は true
let chatRestoring = false;
// 削除を確認中の会話
let confirmingId = null;

const isHistoryAction = (action) => HISTORY_TYPES.has(action?.t) && typeof action.v === "string";
const isHistoryEntry = (entry) =>
  typeof entry?.id === "string" &&
  typeof entry.title === "string" &&
  (entry.start === "search" || entry.start === "sim") &&
  Number.isFinite(entry.updatedAt) &&
  Array.isArray(entry.actions) &&
  entry.actions.every(isHistoryAction);

function loadHistory() {
  if (historyFallback) return historyFallback;
  try {
    const saved = JSON.parse(window.localStorage.getItem(HISTORY_KEY) ?? "[]");
    return Array.isArray(saved) ? saved.filter(isHistoryEntry) : [];
  } catch {
    return [];
  }
}

function storeHistory(entries) {
  try {
    window.localStorage.setItem(HISTORY_KEY, JSON.stringify(entries));
    historyFallback = null;
  } catch {
    historyFallback = entries;
  }
}

/* ---------- 記録 ---------- */

const firstTextOf = () => $("#chat-log .chat-msg--user")?.lastChild.textContent.trim() ?? "";

const fieldOfText = (text) => REPORT.fields.find((field) => field.name === text);

// 最初の発言の題。準備中の分野は一語にしない
function firstTitleOf() {
  const text = firstTextOf();
  const field = fieldOfText(text);
  if (!field || field.ready) return text;
  return `${text === "その他" ? "ほかの分野" : text}（準備中）`;
}

// 供試体は寸法を省く
function titleQuantityOf(quantity) {
  if (quantityM3(quantity) === null) return null;
  return quantity.method === "area" || quantity.method === "volume" ? quantityText(quantity) : `供試体 ${plainNumber(quantity.count)} 本`;
}

// 決めた内容の題（なければ null）
function designTitleOf() {
  const { field, typeId, target, pick, quantity, condition } = design;
  if (!field) return null;
  const plan = pick && planOfPick(pick, condition);
  if (plan) return [field, plan.label, titleQuantityOf(quantity)].filter(Boolean).join("・");
  // 完了後の候補の見直し中は、前の題
  if (designDone) return null;
  // 種類の指定があれば、分野の代わりに種類の名前
  const base = typeId === null ? field : typeNameOf(typeId);
  const level = PLAN.choices.insulation.find((item) => item.conductivity === target.conductivity);
  const chosen = [
    typeof target.conductivity !== "number"
      ? null
      : (level?.label.replace(/がほしい$/, "") ?? `熱伝導率 ${target.conductivity} 以下`),
    typeof target.strength === "number" ? `${target.strength} N/mm² 以上` : null,
  ].filter(Boolean);
  if (chosen.length) return [base, ...chosen].join("・");
  // 質問から始めて分野を選んだだけなら、質問が題
  return fieldOfText(firstTextOf()) ? `${base}の配合` : null;
}

// 操作を実行する前に呼ぶ
function recordAction(t, v) {
  if (chatRestoring) return;
  chatRecord ??= {
    id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    title: "",
    decided: null,
    start: chatMode,
    actions: [],
  };
  chatRecord.actions.push({ t, v });
  chatRecord.updatedAt = Date.now();
  storeHistory([chatRecord, ...loadHistory().filter((entry) => entry.id !== chatRecord.id)].slice(0, HISTORY_LIMIT));
  // 題は、結果が出てから決める
  setTimeout(syncHistory, 0);
}

// 並び順は変えない
function syncHistory() {
  if (!chatRecord || chatRestoring) return;
  chatRecord.decided = designTitleOf() ?? chatRecord.decided;
  chatRecord.title = chatRecord.decided || firstTitleOf() || chatRecord.title || "会話";
  storeHistory(loadHistory().map((entry) => (entry.id === chatRecord.id ? chatRecord : entry)));
  renderHistory();
}

// 会話を作り直す前に呼ぶ
function leaveHistory() {
  chatRecord = null;
  chatRestoring = false;
  $('[data-view="simulate"]').classList.remove("is-restoring");
}

/* ---------- 開き直し ---------- */

// 同じ名前の、押せる最後のボタンを押す
const REPLAY_BUTTONS = {
  field: [".chat-entry__choices button", (button) => button.textContent],
  choice: ["#chat-panel-slot button.chat-option", (button) => button.querySelector(".chat-option-text")?.firstChild.textContent],
  button: ["#chat-log .chat-actions button, #chat-log .chat-follow-ups button", (button) => button.textContent],
  candidate: ["#chat-panel-slot button.chat-option", (button) => button.dataset.plan],
};

// 行えなければ false
function replayAction({ t, v }) {
  // 古い記録の養生・材齢の切り替えは読み飛ばす
  if (t === "condition") return true;
  if (t === "text") {
    $("#chat-input").value = v;
    sendChatText();
  } else if (t === "mode") setMode(v === "sim" ? "sim" : "search");
  else if (t === "carry") carryIntoChat(v);
  else if (t === "redo") {
    if (!Object.hasOwn(STEP_NAMES, v)) return false;
    redo(v);
  } else if (t === "other") {
    const form = [...document.querySelectorAll("#chat-panel-slot .chat-other")].pop();
    if (!form) return false;
    form.querySelector("input").value = v;
    form.requestSubmit();
  } else {
    const [selector, valueOf] = REPLAY_BUTTONS[t];
    const button = [...document.querySelectorAll(selector)].filter((item) => !item.disabled && valueOf(item) === v).pop();
    if (!button) return t === "candidate" && chooseListedCandidate(v);
    button.click();
  }
  return true;
}

async function openHistory(id) {
  const saved = loadHistory().find((entry) => entry.id === id);
  if (!saved) {
    renderHistory();
    return;
  }
  if (chatRecord?.id === id) {
    if (state.section !== "simulate") switchView(() => (state.section = "simulate"), `「${saved.title}」に戻ります。`);
    return;
  }
  startNewChat();
  chatRecord = structuredClone(saved);
  const session = chatSession;
  const view = $('[data-view="simulate"]');
  chatRestoring = true;
  view.classList.add("is-restoring");
  let done = 0;
  try {
    if (saved.start === "sim") setMode("sim");
    for (const action of saved.actions) {
      if (!replayAction(action)) break;
      done += 1;
      // 作り直し中の処理は待ち時間がないので、1 回譲る
      await new Promise((resolve) => setTimeout(resolve, 0));
      if (session !== chatSession) return;
    }
  } finally {
    if (session === chatSession) {
      chatRestoring = false;
      view.classList.remove("is-restoring");
    }
  }
  if (done < saved.actions.length) {
    // 作り直せたところまでにする
    chatRecord.actions = chatRecord.actions.slice(0, done);
    addChatMessage("bot", planParagraph("この会話は、ここから先を作り直せませんでした。"));
    // 開いただけでは、保存を短くしない
    renderHistory();
  } else {
    // 古い形の題は直す
    syncHistory();
  }
  window.scrollTo(0, document.documentElement.scrollHeight);
  $("#chat-input").focus({ preventScroll: true });
  statusLine.textContent = `「${saved.title}」を開きました。`;
}

/* ---------- 一覧 ---------- */

const TRASH_PATH =
  "M3.5 5.5h13M8 5.5V3.8c0-.7.5-1.3 1.2-1.3h1.6c.7 0 1.2.6 1.2 1.3v1.7M5.2 5.5l.7 10.2c0 .6.5 1.1 1.1 1.1h6c.6 0 1.1-.5 1.1-1.1l.7-10.2M8.3 9v4.5M11.7 9v4.5";

const historyTimeOf = (time) =>
  new Date(time).toLocaleString("ja-JP", { month: "numeric", day: "numeric", hour: "numeric", minute: "2-digit" });

function createHistoryButton(className, label, action, id) {
  const button = createElement("button", className, label);
  button.type = "button";
  button.dataset.historyAction = action;
  button.dataset.historyId = id;
  return button;
}

// 数と単位の間などで折り返さない
const wrapSafeTitleOf = (title) =>
  title.replace(/(\d) (?=m|N|L)|(\S) (?=以[上下])/g, "$1$2 ").replace("（準備中）", "（準⁠備⁠中）");

function createHistoryItem(entry) {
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
  const list = $("#side-history-list");
  const entries = loadHistory();
  // 同じなら作り直さない（フォーカスを保つ）
  const key = JSON.stringify([entries.map((entry) => [entry.id, entry.title, historyTimeOf(entry.updatedAt)]), confirmingId, chatRecord?.id]);
  if (list.dataset.key !== key) {
    list.replaceChildren(...entries.map(createHistoryItem));
    list.dataset.key = key;
  }
  $("#side-history-empty").hidden = entries.length > 0;
}

// 作り直した後にフォーカスを戻す
function focusHistory(id, action) {
  $("#side-history-list").querySelector(`[data-history-action="${action}"][data-history-id="${CSS.escape(id)}"]`)?.focus();
}

function setConfirming(id) {
  confirmingId = id;
  renderHistory();
}

function cancelDelete() {
  const id = confirmingId;
  setConfirming(null);
  if (id) focusHistory(id, "confirm");
}

function deleteHistory(id) {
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
  else $("#side-history").focus();
  statusLine.textContent = `「${entries[index].title}」を削除しました。`;
}

$("#side-history-list").addEventListener("click", (event) => {
  const button = event.target.closest("[data-history-action]");
  if (!button) return;
  const { historyAction: action, historyId: id } = button.dataset;
  if (action === "open") {
    setConfirming(null);
    openHistory(id);
  } else if (action === "confirm") {
    setConfirming(id);
    focusHistory(id, "cancel");
  } else if (action === "delete") deleteHistory(id);
  else cancelDelete();
});

$("#side-history-list").addEventListener("keydown", (event) => {
  if (event.key !== "Escape" || !confirmingId) return;
  // 重ねたサイドパネルは閉じない
  event.preventDefault();
  event.stopPropagation();
  cancelDelete();
});

document.addEventListener("mousedown", (event) => {
  if (confirmingId && !event.target.closest("#side-history-list")) setConfirming(null);
});

// 別のタブの変更を反映する
window.addEventListener("storage", (event) => {
  if (event.key === HISTORY_KEY) renderHistory();
});

renderHistory();

export { chatRestoring, recordAction, syncHistory, leaveHistory, renderHistory };
