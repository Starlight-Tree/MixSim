"use strict";

/* チャットの部品: 吹き出し・選択肢・処理の表示・入力欄・ガイドモードの切り替え。回答は API（chat-api.ts）から来る */

import "./history.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import {
  CURINGS,
  curingLabel,
  state,
  statusLine,
  switchView,
} from "./script.ts";
import type { ReportCondition } from "./report.ts";
import { cloneOf, createElement, find, required } from "./dom.ts";
import type { Cell } from "./types.ts";
import { dismissPending } from "./propose.ts";
import { formatSentAt } from "./sent-at.ts";
import { SEARCH_TITLE, sendSearch, setLastSearchMixes, setDeclinedSuggestion } from "./ask.ts";
import { chatRestoring, recordAction, recordLog, leaveHistory, renderHistory } from "./history.ts";
import { askTurn, chooseAction, resetTurnState, sendGuideText } from "./chat-api.ts";
import { renderGuideTrail, resetGuideView } from "./guide-view.ts";
import { renderReports } from "./report-list.ts";
import type { TurnAction, TurnOp } from "./chat-types.ts";

// search は通常の会話、sim はガイドモード
type ChatMode = "search" | "sim";
const CHAT_MODES: Record<ChatMode, { placeholder: string; divider: string }> = {
  search: {
    placeholder: "質問してみましょう…",
    divider: "ガイドモードを終了しました。自由に聞いてください。",
  },
  sim: {
    placeholder: "ほしい性能や作る量を入力…",
    divider: "ガイドモードを開始しました。",
  },
};
let chatMode: ChatMode = "search";
// 設計が完了した会話は、ガイドモードに切り替えない
let designDone = false;
// 会話が始まったあと（最初の画面ではない）と、設計の完了後の入力欄
const FOLLOW_UP_PLACEHOLDER = "続けて質問する…";

// 返事を待つ部品（followUps は、出し直す質問の前の候補の表。questionMessage は、質問の吹き出し）と、質問を出し直す関数
type ChatPart = HTMLElement & { followUps?: ChatPart; questionMessage?: HTMLElement };
let chatPending: ChatPart | null = null;
let chatRepeat: (() => void) | null = null;
// 入力を読み取る関数（null なら同じ質問に戻る）

// ほかのファイルは、import した名前に代入できない。書き換えは、次の関数で行う
function setChatPending(value: ChatPart | null) {
  chatPending = value;
}
function setChatRepeat(value: (() => void) | null) {
  chatRepeat = value;
}
// 処理中は送れない。番号が変わった会話の処理は止まる
let chatBusy = false;
let chatSession = 0;

// 自分の発言の時刻（ISO 8601）。最後の発言の分と、履歴の作り直しで使う保存した値
let lastSentAt: string | null = null;
let replaySentAt: string | null = null;
const getLastSentAt = () => lastSentAt;
const setReplaySentAt = (iso: string | null) => {
  replaySentAt = iso;
};

// 自分の発言の前に、毎回、時刻を薄く出す（DocuNavi と同じ。保存した時刻がない古い履歴には出さない）
function addSentAt() {
  const at = chatRestoring ? replaySentAt : new Date().toISOString();
  lastSentAt = at;
  const label = at ? formatSentAt(at, new Date()) : null;
  if (!at || !label) return;
  const time = createElement("time", "chat-time", label);
  time.dateTime = at;
  find("#chat-log").append(time);
}

function addChatMessage(from: "bot" | "user", ...content: Cell[]) {
  const message = createElement("div", `chat-msg chat-msg--${from}`);
  message.append(createElement("span", "visually-hidden", from === "bot" ? "MixSim: " : "あなた: "), ...content);
  if (from === "user") addSentAt();
  find("#chat-log").append(message);
  if (from === "user") updatePlaceholder();
  return message;
}

const revealChat = (element: Element, block: ScrollLogicalPosition = "nearest") => {
  if (!chatRestoring) element.scrollIntoView({ block });
};

// 下の欄が高くなっても、最後の発言を隠さない
const revealChatEnd = () => {
  if (!chatRestoring) window.scrollTo(0, document.documentElement.scrollHeight);
};

function createChatButton(label: string, className: string, onClick: () => void) {
  const button = createElement("button", className, label);
  button.type = "button";
  button.addEventListener("click", onClick);
  return button;
}

// 選んだら、内容を自分の吹き出しにする
type ChatChoice = { label: string; className?: string; onChoose: () => void; record?: boolean };
function askButtons(message: Element, choices: ChatChoice[], listClass = "chat-actions") {
  const actions = createElement("div", listClass);
  choices.forEach(({ label, className = "chip", onChoose, record = true }) => {
    actions.append(
      createChatButton(label, className, () => {
        actions.remove();
        find("#chat-panel-slot").replaceChildren();
        chatPending = null;
        if (record) recordAction("button", label);
        addChatMessage("user", label);
        onChoose();
      }),
    );
  });
  message.append(actions);
  chatPending = actions;
  return actions;
}

// 読み取れなければ、書き方を出す
function createOtherOption(placeholder: string, hint: string, submit: (text: string) => boolean) {
  const form = createElement("form", "chat-other");
  const row = createElement("label", "chat-option chat-option--other");
  const input = createElement("input");
  input.type = "text";
  input.autocomplete = "off";
  // 下の入力欄（#chat-input）と同じ上限。長い文字列で、読み取りが重くならないように
  input.maxLength = 200;
  input.placeholder = placeholder;
  row.append(createElement("span", "", "その他"), input);
  const error = createElement("p", "chat-other-error");
  error.setAttribute("role", "alert");
  error.hidden = true;
  form.append(row, error);
  input.addEventListener("keydown", (event) => {
    // 日本語の変換を確定する Enter では送らない
    if (event.key === "Enter" && (event.isComposing || event.keyCode === 229)) event.preventDefault();
  });
  input.addEventListener("input", () => (error.hidden = true));
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    const text = input.value.trim();
    if (!text || submit(text)) return;
    error.textContent = hint;
    error.hidden = false;
  });
  return form;
}

function createPanelHead(question: string, body: HTMLElement) {
  const head = createChatButton(question, "chat-panel__head", () => {
    body.hidden = !body.hidden;
    head.setAttribute("aria-expanded", String(!body.hidden));
    head.title = body.hidden ? "選択肢を開く" : "選択肢を畳む";
  });
  head.setAttribute("aria-expanded", "true");
  head.title = "選択肢を畳む";
  return head;
}

function createChoicePanel(question: string, content: Node[]) {
  const panel = createElement("div", "chat-panel");
  panel.setAttribute("role", "group");
  panel.setAttribute("aria-label", question);
  const body = createElement("div", "chat-panel__body");
  body.append(...content);
  panel.append(createPanelHead(question, body), body);
  return panel;
}

function createPanelOption(label: string, sub: string | null | undefined, onClick: () => void) {
  const button = createChatButton("", "chat-option", onClick);
  const text = createElement("span", "chat-option-text", label);
  if (sub) text.append(createElement("span", "chat-option-sub", sub));
  button.append(text);
  return button;
}

function showPanel(panel: HTMLElement) {
  find("#chat-panel-slot").replaceChildren(panel);
  required(panel.querySelector<HTMLElement>("button.chat-option") ?? panel.querySelector<HTMLElement>("input"), "選択肢").focus({
    preventScroll: true,
  });
}

const chatConditionLabel = ({ curingId, age }: ReportCondition) =>
  `${curingLabel(required(CURINGS.get(curingId), `養生 ${curingId}`))}・材齢 ${age} 日`;
const CHAT_ENTRY_TITLE = "何の配合を考えますか？";

// 最初の画面（通常の会話）。ガイドモードの最初の画面は、API が返した分野の選択肢で出す（showFieldEntry）
function showChatEntry(focus: boolean) {
  const entry = createElement("div", "chat-entry");
  const icon = cloneOf(find<SVGElement>(".app-brand-icon"));
  icon.setAttribute("class", "chat-entry__icon");
  icon.setAttribute("width", "32");
  icon.setAttribute("height", "32");
  const title = createElement("h2", "chat-entry__title", SEARCH_TITLE);
  title.id = "chat-entry-title";
  entry.append(icon, title);
  find("#chat-log").append(entry);
  chatPending = entry;
  chatRepeat = null;
  if (focus) find<HTMLElement>("#chat-input").focus({ preventScroll: true });
}

// ガイドモードの最初の画面の「ガイドモードで配合を考える」から来たとき、最初の選択肢にフォーカスを置く
let entryFocus = false;

// ガイドモードの最初の画面（アイコンと見出しと、分野の選択肢）。選択肢は API の回答の actions（選ぶと、その操作をそのまま送る）
function showFieldEntry(actions: TurnAction[]) {
  const entry = createElement("div", "chat-entry chat-entry--choose");
  const icon = cloneOf(find<SVGElement>(".app-brand-icon"));
  icon.setAttribute("class", "chat-entry__icon");
  icon.setAttribute("width", "32");
  icon.setAttribute("height", "32");
  const title = createElement("h2", "chat-entry__title", CHAT_ENTRY_TITLE);
  title.id = "chat-entry-title";
  const list = createElement("div", "chat-entry__choices");
  list.setAttribute("role", "group");
  list.setAttribute("aria-labelledby", title.id);
  actions.forEach((action) => list.append(createChatButton(action.label, "chip", () => chooseAction(action))));
  entry.append(icon, title, list);
  find("#chat-log").append(entry);
  chatPending = entry;
  chatRepeat = null;
  if (entryFocus && !chatRestoring) {
    const first = list.firstElementChild;
    if (first instanceof HTMLElement) first.focus({ preventScroll: true });
  }
  entryFocus = false;
}

// 選んだ内容を、自分の吹き出しにする。選択肢（入力欄の上のパネル・吹き出しの下のボタン）は畳む。最初の画面の選択肢なら、見出しも吹き出しにする
function addUserChoice(label: string) {
  const entry = document.querySelector("#chat-log .chat-entry--choose");
  dismissPending();
  find("#chat-panel-slot").replaceChildren();
  if (entry) {
    entry.remove();
    addChatMessage("bot", createElement("p", "", CHAT_ENTRY_TITLE));
  }
  addChatMessage("user", label);
}

/* ---------- ガイドモードの開始と終了 ---------- */

function renderMode() {
  const toggle = find<HTMLElement>("#guide-toggle");
  toggle.hidden = designDone;
  toggle.setAttribute("aria-pressed", String(chatMode === "sim"));
  toggle.dataset.tip = chatMode === "sim" ? "ガイドモードを終了" : "ガイドモードを開始";
  updatePlaceholder();
  renderGuideTrail();
}

// 会話が始まっている（最初の画面ではない）
const isTalking = () => find("#chat-log").children.length > 0 && !document.querySelector("#chat-log .chat-entry");

// 会話が始まったあとは、検索もガイドも「続けて」。最初の画面だけ、モードごとの文
function updatePlaceholder() {
  const follow = designDone || isTalking();
  find<HTMLTextAreaElement>("#chat-input").placeholder = follow ? FOLLOW_UP_PLACEHOLDER : CHAT_MODES[chatMode].placeholder;
}

// 続けて切り替えたら、前の区切りを置き換える
function addChatDivider(text: string) {
  const log = find("#chat-log");
  if (log.lastElementChild?.classList.contains("chat-divider")) log.lastElementChild.remove();
  log.append(createElement("p", "chat-divider", text));
}

// 出し直す部品（質問と「続きです」）は、吹き出しごと消す
function dismissQuestion() {
  if (!chatPending) return;
  // 候補の表は残す
  if (chatPending.followUps) {
    chatPending.remove();
    chatPending = chatPending.followUps;
  }
  const message = chatPending.questionMessage ?? chatPending.closest(".chat-msg");
  const repeated = chatPending.classList.contains("chat-options") || message?.classList.contains("chat-resume");
  if (repeated && message) message.remove();
  chatPending.remove();
  chatPending = null;
}

// ガイドモードを始める操作（条件なし）。いまの質問を出し直す（ガイドの途中なら）か、分野から聞く
const START_GUIDE: TurnOp = { type: "start_guide" };

// resume は、ガイドモードにしたとき API に始める操作を送って、最初の質問（途中なら、いまの質問）を出すか。
// 履歴の作り直しでは送らない（保存した回答を出す）。resume がないときは、呼ぶ側が操作を送る
function setMode(mode: ChatMode, { resume = true }: { resume?: boolean } = {}) {
  if (chatBusy || designDone || mode === chatMode) return;
  chatMode = mode;
  renderMode();
  const send = mode === "sim" && resume && !chatRestoring;
  const log = find("#chat-log");
  if (log.querySelector(".chat-entry")) {
    log.replaceChildren();
    chatPending = null;
    if (mode === "search") showChatEntry(false);
    else if (send) void askTurn({ type: "op", op: START_GUIDE }, { mode: "sim" });
    return;
  }
  if (!log.children.length) return;
  dismissQuestion();
  chatRepeat = null;
  addChatDivider(CHAT_MODES[mode].divider);
  if (send) void askTurn({ type: "op", op: START_GUIDE }, { mode: "sim" });
  else revealChat(required(log.lastElementChild, "最後の発言"));
  statusLine.textContent = CHAT_MODES[mode].divider;
}

// ガイドの回答が来たら、ガイドモードにする（区切りも質問も出さない。回答が出す）
function enterGuideMode() {
  if (designDone || chatMode === "sim") return;
  chatMode = "sim";
  renderMode();
}

// 初めての完了なら true
function completeDesign() {
  if (designDone) return false;
  designDone = true;
  chatMode = "search";
  renderMode();
  return true;
}

// 新しい会話を始めて、ガイドモードの最初から（または、引き継ぐ内容から）始める。完了した設計のあとの「新しい会話で始める」
function startGuideChat(op: TurnOp) {
  startNewChat();
  setMode("sim", { resume: false });
  void askTurn({ type: "op", op }, { mode: "sim" });
}

// API の返事を待つ間の表示。返ってきたら呼ぶ。会話が作り直されていたら false（結果は出さない）
function showWaiting() {
  const session = chatSession;
  chatBusy = true;
  chatRepeat = null;
  updateChatSend();
  const spinner = createElement("span", "chat-spinner");
  spinner.setAttribute("aria-hidden", "true");
  const line = createElement("p", "chat-waiting");
  line.append(spinner, "回答を作っています…");
  const message = addChatMessage("bot", line);
  revealChat(message);
  statusLine.textContent = "回答を作っています。";
  return () => {
    message.remove();
    if (session !== chatSession) return false;
    chatBusy = false;
    updateChatSend();
    return true;
  };
}

/* ---------- 入力欄と新しい会話 ---------- */

function updateChatSend() {
  find<HTMLButtonElement>("#chat-send").disabled = chatBusy || find<HTMLTextAreaElement>("#chat-input").value.trim() === "";
  document.querySelectorAll<HTMLButtonElement>(".chat-trail__item, .guide-toggle").forEach((button) => (button.disabled = chatBusy));
}

function resizeChatInput() {
  const input = find<HTMLTextAreaElement>("#chat-input");
  input.style.height = "auto";
  if (input.scrollHeight > 0) input.style.height = `${input.scrollHeight}px`;
}

function sendChatText() {
  const input = find<HTMLTextAreaElement>("#chat-input");
  const text = input.value.trim();
  if (chatBusy || !text) return;
  input.value = "";
  resizeChatInput();
  updateChatSend();
  // ガイドモード・完了後は、ボタンの名前と数値だけの入力を操作にして送り、それ以外は AI へ。通常の会話は、AI へ
  if (designDone || chatMode === "sim") sendGuideText(text);
  else sendSearch(text);
  input.focus({ preventScroll: true });
}

// stay は画面を変えない
function startNewChat({ stay = false }: { stay?: boolean } = {}) {
  leaveHistory();
  chatSession += 1;
  chatBusy = false;
  chatPending = null;
  chatMode = "search";
  designDone = false;
  setLastSearchMixes([]);
  setDeclinedSuggestion(null);
  resetTurnState();
  resetGuideView();
  entryFocus = false;
  renderMode();
  find("#chat-log").replaceChildren();
  lastSentAt = replaySentAt = null;
  find("#chat-panel-slot").replaceChildren();
  find<HTMLTextAreaElement>("#chat-input").value = "";
  resizeChatInput();
  updateChatSend();
  // 「レポート」タブを開いていても、新しい会話は「回答」のタブで始める
  const toChat = () => {
    state.section = "simulate";
    state.tab.simulate = "simulate";
  };
  // 画面を切り替えるときは、描画（renderSimulate）が、空の会話に入口を出す
  if (state.section === "simulate") {
    if (!stay && state.tab.simulate !== "simulate") switchView(toChat, "新しい会話を始めます。");
    else showChatEntry(!stay);
  } else if (!stay) switchView(toChat, "新しい会話を始めます。");
  renderHistory();
  if (!stay) window.scrollTo(0, 0);
}

// 会話の途中の切り替えは、履歴に残す
function switchModeByUser(mode: ChatMode) {
  const talking = find("#chat-log").children.length && !document.querySelector("#chat-log .chat-entry");
  // ガイドモードにするときは、API の回答と一緒に記録する（askTurn）。やめるときは、ここで記録する
  if (talking && !chatBusy && !designDone && mode === "search" && mode !== chatMode) recordLog([{ t: "m", v: "search" }]);
  setMode(mode);
}

find<HTMLFormElement>("#chat-composer").addEventListener("submit", (event) => {
  event.preventDefault();
  sendChatText();
});

find<HTMLTextAreaElement>("#chat-input").addEventListener("input", () => {
  resizeChatInput();
  updateChatSend();
});

// Enter で送信、Shift+Enter で改行（変換の確定は除く）
find<HTMLTextAreaElement>("#chat-input").addEventListener("keydown", (event) => {
  if (event.key !== "Enter" || event.shiftKey || event.isComposing || event.keyCode === 229) return;
  event.preventDefault();
  sendChatText();
});

find<HTMLElement>("#new-chat").addEventListener("click", () => startNewChat());

find<HTMLElement>("#guide-toggle").addEventListener("click", () => switchModeByUser(chatMode === "sim" ? "search" : "sim"));

find<HTMLElement>("#guide-start").addEventListener("click", () => {
  entryFocus = true;
  switchModeByUser("sim");
});

renderMode();

// 会話は、画面を切り替えても残る
function renderSimulate() {
  if (!find("#chat-log").children.length) showChatEntry(false);
}

export type { ChatChoice, ChatMode, ChatPart };
export {
  chatMode,
  designDone,
  chatPending,
  chatRepeat,
  chatBusy,
  chatSession,
  addChatMessage,
  revealChat,
  revealChatEnd,
  createChatButton,
  askButtons,
  createOtherOption,
  createChoicePanel,
  createPanelOption,
  showPanel,
  chatConditionLabel,
  addChatDivider,
  dismissQuestion,
  setMode,
  completeDesign,
  showWaiting,
  sendChatText,
  startNewChat,
  renderSimulate,
  renderReports,
  setChatPending,
  setChatRepeat,
  enterGuideMode,
  showFieldEntry,
  addUserChoice,
  startGuideChat,
  getLastSentAt,
  setReplaySentAt,
};
