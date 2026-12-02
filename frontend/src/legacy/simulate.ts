"use strict";

/* チャットの部品（モック）: 吹き出し・選択肢・処理の表示・入力欄・ガイドモード。SQL は実行しない */

import "./history.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import { DB } from "./data.ts";
import {
  MEASURES, MATERIALS, MIXES, CURINGS, mixTypeName, curingLabel, RESULTS, recipeOf, unitAmountOf, PACKAGE_KEY_COLUMNS,
  latestPricesOf, state, statusLine, materialsUsedOf, switchView,
} from "./script.ts";
import type { ReportCondition } from "./report.ts";
import { parseRequest, absorbedWaterOf } from "./plan.ts";
import type { Found } from "./plan.ts";
import { cloneOf, createElement, find, required } from "./dom.ts";
import type { Cell, Mix } from "./types.ts";
import { dismissPending } from "./propose.ts";
import { SEARCH_TITLE, carryToSimulation, sendSearch, answerInSimulation, setLastSearchMixes, setDeclinedSuggestion } from "./ask.ts";
import { chatRestoring, recordAction, recordLog, leaveHistory, renderHistory } from "./history.ts";
import { askTurn, chooseAction, resetTurnState, sendGuideText } from "./chat-api.ts";
import { renderGuideTrail, resetGuideView } from "./guide-view.ts";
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
const DONE_PLACEHOLDER = "結果について聞く・直す…";

const CHAT_LINE_MS = 45;
const CHAT_STEP_MS = 450;

// 返事を待つ部品（followUps は、出し直す質問の前の候補の表。questionMessage は、質問の吹き出し）と、質問を出し直す関数
type ChatPart = HTMLElement & { followUps?: ChatPart; questionMessage?: HTMLElement };
let chatPending: ChatPart | null = null;
let chatRepeat: (() => void) | null = null;
// 入力を読み取る関数（null なら同じ質問に戻る）
let chatTextHandler: ((text: string) => void) | null = null;

// ほかのファイルは、import した名前に代入できない。書き換えは、次の関数で行う
function setChatPending(value: ChatPart | null) {
  chatPending = value;
}
function setChatRepeat(value: (() => void) | null) {
  chatRepeat = value;
}
function setChatTextHandler(value: ((text: string) => void) | null) {
  chatTextHandler = value;
}

// 処理中は送れない。番号が変わった会話の処理は止まる
let chatBusy = false;
let chatSession = 0;

// 作り直し中は待たない
const chatPause = (ms: number) =>
  chatRestoring
    ? Promise.resolve()
    : new Promise((resolve) => setTimeout(resolve, window.matchMedia("(prefers-reduced-motion: reduce)").matches ? 0 : ms));

/* ---------- 吹き出し ---------- */

function addChatMessage(from: "bot" | "user", ...content: Cell[]) {
  const message = createElement("div", `chat-msg chat-msg--${from}`);
  message.append(createElement("span", "visually-hidden", from === "bot" ? "MixSim: " : "あなた: "), ...content);
  find("#chat-log").append(message);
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

// 選択肢は入力欄の上に一時的に出す。before・after は前後の部品、onText は入力を読んで続きの関数を返す（読めなければ null）、other は自由入力の例
type ChoiceOption<Value> = { label: string; sub?: string | null; value: Value };
type ChoiceSettings = {
  before?: () => Node[];
  after?: () => Node[];
  onText?: ((text: string) => (() => void) | null | undefined) | null;
  other?: string | null;
  hint?: string;
};
function askChoice<Value>(question: string, options: ChoiceOption<Value>[], onChoose: (value: Value) => void, settings: ChoiceSettings = {}) {
  const { before = () => [], after = () => [], onText = null, other = null, hint = "選択肢から選んでください。" } = settings;
  let group: ChatPart;
  const answer = (label: string, run: () => void) => {
    group.remove();
    chatPending = null;
    addChatMessage("user", label);
    run();
  };
  const content = [
    ...after(),
    ...options.map((option) =>
      createPanelOption(option.label, option.sub, () => {
        recordAction("choice", option.label);
        answer(option.label, () => onChoose(option.value));
      }),
    ),
  ];
  if (other) {
    content.push(
      createOtherOption(other, hint, (text) => {
        const run = onText?.(text);
        if (run) {
          recordAction("other", text);
          answer(text, run);
        }
        return Boolean(run);
      }),
    );
  }
  group = createChoicePanel(question, content);
  group.classList.add("chat-options");

  const message = addChatMessage("bot", ...before(), createElement("p", "chat-question", question));
  // ガイドモードの切り替えで、質問の文も消せるようにする
  group.questionMessage = message;
  chatPending = group;
  chatRepeat = () => askChoice(question, options, onChoose, settings);
  // 下の入力欄でも答えられる
  chatTextHandler = (text) => {
    const option = options.find((item) => item.label === text);
    const run = option ? () => onChoose(option.value) : onText?.(text);
    answer(
      text,
      run ??
        (() => {
          addChatMessage("bot", createElement("p", "", `読み取れませんでした。${hint}`));
          chatRepeat?.();
        }),
    );
  };
  showPanel(group);
  revealChatEnd();
}

/* ---------- 最初の画面 ---------- */

const chatConditionLabel = ({ curingId, age }: ReportCondition) =>
  `${curingLabel(required(CURINGS.get(curingId), `養生 ${curingId}`))}・材齢 ${age} 日`;
const chatMaterialsOf = (mix: Mix) => materialsUsedOf(mix).replace("\n", "／");

const CHAT_ENTRY_TITLE = "今日は何を配合しますか？";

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
  chatTextHandler = null;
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
  chatTextHandler = null;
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
  find<HTMLTextAreaElement>("#chat-input").placeholder = designDone ? DONE_PLACEHOLDER : CHAT_MODES[chatMode].placeholder;
  renderGuideTrail();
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
  chatTextHandler = null;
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

// 完了した会話の内容があれば引き継ぐ（旧モックの流れ）
function startDesignChat({ text = null, found = {} }: { text?: string | null; found?: Found } = {}) {
  startNewChat();
  setMode("sim");
  if (!Object.keys(found).length) return;
  const carried = required(text, "引き継ぐ文");
  recordAction("carry", carried);
  carryIntoChat(carried);
}

function carryIntoChat(text: string) {
  dismissPending();
  addChatMessage("user", text);
  carryToSimulation(parseRequest(text));
}

/* ---------- 処理の表示 ---------- */

// 画面に出す SQL の引数（typeId と mixIds は、candidates だけで、指定があるときだけ）
type ChatQueries = {
  unitAmounts: [mixIds: number[]];
  packages: [materialIds: number[]];
  absorbedWater: [mixIds: number[]];
  materials: [materialIds: number[]];
  descriptions: [materialIds: number[]];
  candidates: [condition: ReportCondition, typeId: number | null, mixIds?: number[] | null];
};
// 画面に出す SQL
const CHAT_SQL: { [Name in keyof ChatQueries]: (...args: ChatQueries[Name]) => string } = {
  unitAmounts: (mixIds) => `SELECT m.name, mt.name AS material,
       ROUND(u.unit_kg_per_m3, 3) AS unit_kg_per_m3,
       mt.specific_gravity, mt.bulk_density_kg_per_l
FROM mix_unit_amounts AS u
JOIN mixes     AS m  ON m.id = u.mix_id
JOIN materials AS mt ON mt.id = u.material_id
WHERE u.mix_id IN (${mixIds.join(", ")})
ORDER BY m.id, mt.id;`,

  // 荷姿と仕入先ごとの最新の単価
  packages: (materialIds) => `SELECT DISTINCT ON (mp.material_id, mp.supplier_id, mp.package_type,
                    mp.content_amount, mp.content_unit)
       mt.name, mp.package_type, mp.content_amount,
       mp.content_unit, mp.price_yen, mp.price_date
FROM material_packages AS mp
JOIN materials AS mt ON mt.id = mp.material_id
WHERE mp.material_id IN (${materialIds.join(", ")})
ORDER BY mp.material_id, mp.supplier_id, mp.package_type,
         mp.content_amount, mp.content_unit, mp.price_date DESC;`,

  // 吸水分 = 練混ぜの記録の吸水分 ÷ 練り上がりの体積（両方がある最新の回）
  absorbedWater: (mixIds) => `SELECT DISTINCT ON (m.id) m.name,
       ROUND(b.absorbed_water_kg * 1000 / b.fresh_volume_l, 1)
         AS absorbed_kg_per_m3
FROM batches AS b
JOIN mixes AS m ON m.id = b.mix_id
WHERE m.id IN (${mixIds.join(", ")})
  AND b.fresh_volume_l IS NOT NULL
  AND b.absorbed_water_kg IS NOT NULL
ORDER BY m.id, b.mixed_on DESC, b.batch_no DESC;`,

  materials: (materialIds) => `SELECT id, name, category,
       specific_gravity, bulk_density_kg_per_l
FROM materials
WHERE id IN (${materialIds.join(", ")})
ORDER BY id;`,

  descriptions: (materialIds) => `SELECT name, summary, description
FROM materials
WHERE id IN (${materialIds.join(", ")})
ORDER BY id;`,

  // typeId と mixIds は、指定があるときだけ
  candidates: (condition, typeId, mixIds = null) => `SELECT ty.name AS type, m.name, pr.name AS property,
       ROUND(AVG(r.value), 3) AS value, COUNT(*) AS n
FROM test_results AS r
JOIN specimens    AS s  ON s.id = r.specimen_id
JOIN batches      AS b  ON b.id = s.batch_id
JOIN mixes        AS m  ON m.id = b.mix_id
JOIN mix_types    AS ty ON ty.id = m.mix_type_id
JOIN test_methods AS tm ON tm.id = r.test_method_id
JOIN properties   AS pr ON pr.id = tm.property_id
WHERE s.curing_condition_id = ${condition.curingId}
  AND r.age_days = ${condition.age}${typeId === null ? "" : `\n  AND m.mix_type_id = ${typeId}`}${
    mixIds ? `\n  AND m.id IN (${mixIds.join(", ")})` : ""
  }
  AND (pr.name, tm.name) IN (${MEASURES.map((measure) => `('${measure.property}', '${measure.method}')`).join(",\n      ")})
  AND (${MEASURES.map((measure) =>
    measure.moisture ? `(pr.name = '${measure.property}' AND r.moisture_state = '${measure.moisture}')` : `pr.name = '${measure.property}'`,
  ).join("\n       OR ")})
GROUP BY ty.name, m.id, m.name, pr.name
ORDER BY m.id, pr.name;`,
};

// 実行はせず、同じ列と並びを画面のデータから作る（CHAT_SQL と合わせる）
const sqlNumber = (value: number | null | undefined, digits: number) => value?.toFixed(digits) ?? null;
// 文字は文字コードの順。比べる値は、列ごとに同じ型（文字か数）
const sqlCompare = (a: unknown, b: unknown) => ((a as number) < (b as number) ? -1 : (a as number) > (b as number) ? 1 : 0);
const materialRowsOf = (ids: number[]) => DB.materials.filter((material) => ids.includes(material.id)).sort((a, b) => a.id - b.id);

// 表の 1 行は、列の順の文字（なければ null）
type ChatRecord = (string | null)[];
type ChatResult = { columns: string[]; records: ChatRecord[] };
const CHAT_RESULTS: { [Name in keyof ChatQueries]: (...args: ChatQueries[Name]) => ChatResult } = {
  unitAmounts: (mixIds) => ({
    columns: ["name", "material", "unit_kg_per_m3", "specific_gravity", "bulk_density_kg_per_l"],
    records: [...mixIds]
      .sort((a, b) => a - b)
      .flatMap((mixId) =>
        recipeOf(mixId).map(({ material }) => [
          required(MIXES.get(mixId), `配合 ${mixId}`).name,
          material.name,
          sqlNumber(unitAmountOf(mixId, material.id), 3),
          sqlNumber(material.specific_gravity, 3),
          sqlNumber(material.bulk_density_kg_per_l, 3),
        ]),
      ),
  }),

  packages: (materialIds) => ({
    columns: ["name", "package_type", "content_amount", "content_unit", "price_yen", "price_date"],
    records: latestPricesOf(DB.material_packages.filter((row) => materialIds.includes(row.material_id)))
      .sort((a, b) => PACKAGE_KEY_COLUMNS.reduce((order, column) => order || sqlCompare(a[column], b[column]), 0))
      .map((row) => [
        required(MATERIALS.get(row.material_id), `材料 ${row.material_id}`).name,
        row.package_type,
        sqlNumber(row.content_amount, 2),
        row.content_unit,
        String(row.price_yen),
        row.price_date,
      ]),
  }),

  absorbedWater: (mixIds) => ({
    columns: ["name", "absorbed_kg_per_m3"],
    records: [...mixIds]
      .sort((a, b) => a - b)
      .filter((mixId) => absorbedWaterOf(mixId) !== null)
      .map((mixId) => [required(MIXES.get(mixId), `配合 ${mixId}`).name, sqlNumber(absorbedWaterOf(mixId), 1)]),
  }),

  materials: (materialIds) => ({
    columns: ["id", "name", "category", "specific_gravity", "bulk_density_kg_per_l"],
    records: materialRowsOf(materialIds).map((material) => [
      String(material.id),
      material.name,
      material.category,
      sqlNumber(material.specific_gravity, 3),
      sqlNumber(material.bulk_density_kg_per_l, 3),
    ]),
  }),

  descriptions: (materialIds) => ({
    columns: ["name", "summary", "description"],
    records: materialRowsOf(materialIds).map((material) => [material.name, material.summary, material.description]),
  }),

  candidates: (condition, typeId, mixIds = null) => ({
    columns: ["type", "name", "property", "value", "n"],
    records: RESULTS.filter(
      (result) =>
        result.curing.id === condition.curingId &&
        result.age === condition.age &&
        (typeId === null || result.mix.mix_type_id === typeId) &&
        (!mixIds || mixIds.includes(result.mix.id)),
    ).flatMap((result) =>
      MEASURES.filter((measure) => result[measure.key] !== null)
        .sort((a, b) => sqlCompare(a.property, b.property))
        .map((measure) => [
          mixTypeName(result.mix),
          result.mix.name,
          measure.property,
          sqlNumber(result[measure.key], 3),
          String(result.counts[measure.key]),
        ]),
    ),
  }),
};

const chatQuery = <Name extends keyof ChatQueries>(name: Name, ...args: ChatQueries[Name]) => ({
  sql: CHAT_SQL[name](...args),
  ...CHAT_RESULTS[name](...args),
});

const CHAT_NUMERIC_COLUMNS = new Set([
  "id",
  "value",
  "n",
  "unit_kg_per_m3",
  "absorbed_kg_per_m3",
  "specific_gravity",
  "bulk_density_kg_per_l",
  "content_amount",
  "price_yen",
]);
// 先頭 3 行だけ出す（隠れるのが 1 行なら全部）
const CHAT_PREVIEW_ROWS = 3;

function createResultOf({ title, columns, records }: { title: string } & ChatResult) {
  const shown = records.length > CHAT_PREVIEW_ROWS + 1 ? records.slice(0, CHAT_PREVIEW_ROWS) : records;
  const hidden = records.length - shown.length;
  const label = `✓ ${records.length} 行（モック${hidden ? `・先頭 ${shown.length} 行を表示` : ""}）`;
  const parts = [createElement("span", "chat-step-result", label)];
  if (!records.length) return parts;

  const table = createElement("table");
  table.setAttribute("aria-label", `${title}の結果の例`);
  const headRow = createElement("tr");
  const body = createElement("tbody");
  const alignOf = (index: number) => (CHAT_NUMERIC_COLUMNS.has(columns[index] ?? "") ? "is-number" : "");
  columns.forEach((column, index) => headRow.append(createElement("th", alignOf(index), column)));
  shown.forEach((record) => {
    const row = createElement("tr");
    record.forEach((value, index) => {
      const cell = createElement("td", alignOf(index));
      cell.append(createElement("span", value === null ? "chat-result__value is-null" : "chat-result__value", value ?? "NULL"));
      row.append(cell);
    });
    body.append(row);
  });
  const head = createElement("thead");
  head.append(headRow);
  table.append(head, body);
  const scroll = createElement("div", "table-scroll chat-result");
  scroll.append(table);
  parts.push(scroll);
  if (hidden) parts.push(createElement("span", "chat-step-result", `ほか ${hidden} 行`));
  return parts;
}

// 処理を 1 行ずつ出す。途中で会話が作り直されたら false
// 処理 1 件: SQL を実行する処理（結果の表つき）か、計算の処理
type ProcessingStep = ({ title: string; sql: string; code?: undefined } & ChatResult) | { title: string; code: string; sql?: undefined };
async function showProcessing(steps: ProcessingStep[]) {
  const session = chatSession;
  chatBusy = true;
  chatRepeat = null;
  chatTextHandler = null;
  updateChatSend();
  const run = createElement("details", "chat-run");
  run.open = true;
  const summary = createElement("summary");
  const spinner = createElement("span", "chat-spinner");
  spinner.setAttribute("aria-hidden", "true");
  const status = createElement("span", "", "処理を実行しています…");
  summary.append(spinner, status, createElement("span", "tag", "モック"));
  const list = createElement("ol", "chat-steps");
  run.append(summary, list);
  const message = addChatMessage("bot", run);
  revealChat(message);
  statusLine.textContent = "処理を実行しています。";

  for (const step of steps) {
    const item = createElement("li");
    const code = createElement("code");
    const block = createElement("pre", step.code ? "chat-code chat-code--calc" : "chat-code");
    block.append(code);
    item.append(createElement("span", "chat-step-title", step.title), block);
    list.append(item);
    for (const line of (step.code ?? step.sql).split("\n")) {
      code.textContent += `${line}\n`;
      revealChat(item, "end");
      await chatPause(CHAT_LINE_MS);
      if (session !== chatSession) return false;
    }
    await chatPause(CHAT_STEP_MS);
    if (session !== chatSession) return false;
    if (step.sql) item.append(...createResultOf(step));
    revealChat(item, "end");
  }

  spinner.remove();
  status.textContent = `処理 ${steps.length} 件が完了`;
  run.open = false;
  chatBusy = false;
  updateChatSend();
  return true;
}

// API の返事を待つ間の表示。返ってきたら呼ぶ。会話が作り直されていたら false（結果は出さない）
function showWaiting() {
  const session = chatSession;
  chatBusy = true;
  chatRepeat = null;
  chatTextHandler = null;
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

// 読み取れない場面では、同じ質問に戻る
function sendGuidedText(text: string) {
  if (answerInSimulation(text)) return;
  if (chatTextHandler) {
    chatTextHandler(text);
    return;
  }
  dismissPending();
  addChatMessage("user", text);
  addChatMessage("bot", createElement("p", "", "モックでは、この質問への入力は読み取れません。選択肢から選んでください。"));
  chatRepeat?.();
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
  find("#chat-panel-slot").replaceChildren();
  find<HTMLTextAreaElement>("#chat-input").value = "";
  resizeChatInput();
  updateChatSend();
  if (state.section === "simulate") showChatEntry(!stay);
  else if (!stay) switchView(() => (state.section = "simulate"), "新しい会話を始めます。");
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

export type { ChatChoice, ChatMode, ChatPart, ChoiceOption, ChoiceSettings, ProcessingStep };
export {
  chatMode, designDone, chatPending, chatRepeat, chatBusy, chatSession, addChatMessage, revealChat, revealChatEnd,
  createChatButton, askButtons, createOtherOption, createChoicePanel, createPanelOption, showPanel, askChoice,
  chatConditionLabel, chatMaterialsOf, addChatDivider, dismissQuestion, setMode, completeDesign, startDesignChat,
  carryIntoChat, chatQuery, showProcessing, showWaiting, sendGuidedText, sendChatText, startNewChat, renderSimulate,
  setChatPending, setChatRepeat, setChatTextHandler, enterGuideMode, showFieldEntry, addUserChoice, startGuideChat,
};
