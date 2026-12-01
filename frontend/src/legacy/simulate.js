"use strict";

/* チャットの部品（モック）: 吹き出し・選択肢・処理の表示・入力欄・ガイドモード。SQL は実行しない */

import "./history.js"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.js を参照）
import { DB } from "./data.ts";
import {
  MEASURES, MATERIALS, MIXES, CURINGS, mixTypeName, curingLabel, RESULTS, recipeOf, unitAmountOf, PACKAGE_KEY_COLUMNS,
  latestPricesOf, state, $, statusLine, createElement, materialsUsedOf, switchView,
} from "./script.js";
import { REPORT } from "./report.js";
import { parseRequest, absorbedWaterOf } from "./plan.js";
import { dismissPending, chooseField, resetPlan, resumeSimulation, renderTrail } from "./propose.js";
import {
  SEARCH_TITLE, carryToSimulation, sendSearch, sendAfterDesign, answerInSimulation, setLastSearchMixes,
  setDeclinedSuggestion,
} from "./ask.js";
import { chatRestoring, recordAction, leaveHistory, renderHistory } from "./history.js";

const CHAT_MODES = {
  search: {
    placeholder: "質問してみましょう…",
    divider: "ガイドモードを終了しました。自由に聞いてください。",
  },
  sim: {
    placeholder: "ほしい性能や作る量を入力…",
    divider: "ガイドモードを開始しました。",
  },
};
// search は通常の会話、sim はガイドモード
let chatMode = "search";
// 設計が完了した会話は、ガイドモードに切り替えない
let designDone = false;
const DONE_PLACEHOLDER = "結果について聞く・直す…";

const CHAT_LINE_MS = 45;
const CHAT_STEP_MS = 450;

// 返事を待つ部品と、質問を出し直す関数
let chatPending = null;
let chatRepeat = null;
// 入力を読み取る関数（null なら同じ質問に戻る）
let chatTextHandler = null;

// ほかのファイルは、import した名前に代入できない。書き換えは、次の関数で行う
function setChatPending(value) {
  chatPending = value;
}
function setChatRepeat(value) {
  chatRepeat = value;
}
function setChatTextHandler(value) {
  chatTextHandler = value;
}

// 処理中は送れない。番号が変わった会話の処理は止まる
let chatBusy = false;
let chatSession = 0;

// 作り直し中は待たない
const chatPause = (ms) =>
  chatRestoring
    ? Promise.resolve()
    : new Promise((resolve) => setTimeout(resolve, window.matchMedia("(prefers-reduced-motion: reduce)").matches ? 0 : ms));

/* ---------- 吹き出し ---------- */

function addChatMessage(from, ...content) {
  const message = createElement("div", `chat-msg chat-msg--${from}`);
  message.append(createElement("span", "visually-hidden", from === "bot" ? "MixSim: " : "あなた: "), ...content);
  $("#chat-log").append(message);
  return message;
}

const revealChat = (element, block = "nearest") => {
  if (!chatRestoring) element.scrollIntoView({ block });
};

// 下の欄が高くなっても、最後の発言を隠さない
const revealChatEnd = () => {
  if (!chatRestoring) window.scrollTo(0, document.documentElement.scrollHeight);
};

function createChatButton(label, className, onClick) {
  const button = createElement("button", className, label);
  button.type = "button";
  button.addEventListener("click", onClick);
  return button;
}

// 選んだら、内容を自分の吹き出しにする
function askButtons(message, choices, listClass = "chat-actions") {
  const actions = createElement("div", listClass);
  choices.forEach(({ label, className = "chip", onChoose, record = true }) => {
    actions.append(
      createChatButton(label, className, () => {
        actions.remove();
        $("#chat-panel-slot").replaceChildren();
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
function createOtherOption(placeholder, hint, submit) {
  const form = createElement("form", "chat-other");
  const row = createElement("label", "chat-option chat-option--other");
  const input = createElement("input");
  input.type = "text";
  input.autocomplete = "off";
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

function createPanelHead(question, body) {
  const head = createChatButton(question, "chat-panel__head", () => {
    body.hidden = !body.hidden;
    head.setAttribute("aria-expanded", String(!body.hidden));
    head.title = body.hidden ? "選択肢を開く" : "選択肢を畳む";
  });
  head.setAttribute("aria-expanded", "true");
  head.title = "選択肢を畳む";
  return head;
}

function createChoicePanel(question, content) {
  const panel = createElement("div", "chat-panel");
  panel.setAttribute("role", "group");
  panel.setAttribute("aria-label", question);
  const body = createElement("div", "chat-panel__body");
  body.append(...content);
  panel.append(createPanelHead(question, body), body);
  return panel;
}

function createPanelOption(label, sub, onClick) {
  const button = createChatButton("", "chat-option", onClick);
  const text = createElement("span", "chat-option-text", label);
  if (sub) text.append(createElement("span", "chat-option-sub", sub));
  button.append(text);
  return button;
}

function showPanel(panel) {
  $("#chat-panel-slot").replaceChildren(panel);
  (panel.querySelector("button.chat-option") ?? panel.querySelector("input")).focus({ preventScroll: true });
}

// 選択肢は入力欄の上に一時的に出す。before・after は前後の部品、onText は入力を読んで続きの関数を返す（読めなければ null）、other は自由入力の例
function askChoice(question, options, onChoose, settings = {}) {
  const { before = () => [], after = () => [], onText = null, other = null, hint = "選択肢から選んでください。" } = settings;
  let group = null;
  const answer = (label, run) => {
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
        const run = onText(text);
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
          chatRepeat();
        }),
    );
  };
  showPanel(group);
  revealChatEnd();
}

/* ---------- 最初の画面 ---------- */

const chatConditionLabel = ({ curingId, age }) => `${curingLabel(CURINGS.get(curingId))}・材齢 ${age} 日`;
const chatMaterialsOf = (mix) => materialsUsedOf(mix).replace("\n", "／");

const CHAT_ENTRY_TITLE = "今日は何を配合しますか？";

function showChatEntry(focus) {
  const search = chatMode === "search";
  const entry = createElement("div", search ? "chat-entry" : "chat-entry chat-entry--choose");
  const icon = $(".app-brand-icon").cloneNode(true);
  icon.setAttribute("class", "chat-entry__icon");
  icon.setAttribute("width", "32");
  icon.setAttribute("height", "32");
  const title = createElement("h2", "chat-entry__title", search ? SEARCH_TITLE : CHAT_ENTRY_TITLE);
  title.id = "chat-entry-title";
  entry.append(icon, title);

  let choices = null;
  if (!search) {
    choices = createElement("div", "chat-entry__choices");
    choices.setAttribute("role", "group");
    choices.setAttribute("aria-labelledby", title.id);
    REPORT.fields.forEach((field) => {
      choices.append(
        createChatButton(field.name, "chip", () => {
          recordAction("field", field.name);
          entry.remove();
          chatPending = null;
          addChatMessage("bot", createElement("p", "", CHAT_ENTRY_TITLE));
          addChatMessage("user", field.name);
          chooseField(field);
        }),
      );
    });
    entry.append(choices);
  }
  $("#chat-log").append(entry);
  chatPending = entry;
  chatRepeat = null;
  chatTextHandler = null;
  if (focus) (choices?.firstElementChild ?? $("#chat-input")).focus({ preventScroll: true });
}

/* ---------- ガイドモードの開始と終了 ---------- */

function renderMode() {
  const toggle = $("#guide-toggle");
  toggle.hidden = designDone;
  toggle.setAttribute("aria-pressed", String(chatMode === "sim"));
  toggle.dataset.tip = chatMode === "sim" ? "ガイドモードを終了" : "ガイドモードを開始";
  $("#chat-input").placeholder = designDone ? DONE_PLACEHOLDER : CHAT_MODES[chatMode].placeholder;
  renderTrail();
}

// 続けて切り替えたら、前の区切りを置き換える
function addChatDivider(text) {
  const log = $("#chat-log");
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

// resume は、ガイドモードに戻したとき続きの質問を出すか
function setMode(mode, { resume = true } = {}) {
  if (chatBusy || designDone || mode === chatMode) return;
  chatMode = mode;
  renderMode();
  const log = $("#chat-log");
  if (log.querySelector(".chat-entry")) {
    log.replaceChildren();
    chatPending = null;
    showChatEntry(false);
    return;
  }
  if (!log.children.length) return;
  dismissQuestion();
  chatRepeat = null;
  chatTextHandler = null;
  addChatDivider(CHAT_MODES[mode].divider);
  if (mode === "sim" && resume) resumeSimulation();
  else revealChat(log.lastElementChild);
  statusLine.textContent = CHAT_MODES[mode].divider;
}

// 初めての完了なら true
function completeDesign() {
  if (designDone) return false;
  designDone = true;
  chatMode = "search";
  renderMode();
  return true;
}

// 完了した会話の内容があれば引き継ぐ
function startDesignChat({ text = null, found = {} } = {}) {
  startNewChat();
  setMode("sim");
  if (!Object.keys(found).length) return;
  recordAction("carry", text);
  carryIntoChat(text);
}

function carryIntoChat(text) {
  dismissPending();
  addChatMessage("user", text);
  carryToSimulation(parseRequest(text));
}

/* ---------- 処理の表示 ---------- */

// 画面に出す SQL
const CHAT_SQL = {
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
const sqlNumber = (value, digits) => value?.toFixed(digits) ?? null;
// 文字は文字コードの順
const sqlCompare = (a, b) => (a < b ? -1 : a > b ? 1 : 0);
const materialRowsOf = (ids) => DB.materials.filter((material) => ids.includes(material.id)).sort((a, b) => a.id - b.id);

const CHAT_RESULTS = {
  unitAmounts: (mixIds) => ({
    columns: ["name", "material", "unit_kg_per_m3", "specific_gravity", "bulk_density_kg_per_l"],
    records: [...mixIds]
      .sort((a, b) => a - b)
      .flatMap((mixId) =>
        recipeOf(mixId).map(({ material }) => [
          MIXES.get(mixId).name,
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
        MATERIALS.get(row.material_id).name,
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
      .map((mixId) => [MIXES.get(mixId).name, sqlNumber(absorbedWaterOf(mixId), 1)]),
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

const chatQuery = (name, ...args) => ({ sql: CHAT_SQL[name](...args), ...CHAT_RESULTS[name](...args) });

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

function createResultOf({ title, columns, records }) {
  const shown = records.length > CHAT_PREVIEW_ROWS + 1 ? records.slice(0, CHAT_PREVIEW_ROWS) : records;
  const hidden = records.length - shown.length;
  const label = `✓ ${records.length} 行（モック${hidden ? `・先頭 ${shown.length} 行を表示` : ""}）`;
  const parts = [createElement("span", "chat-step-result", label)];
  if (!records.length) return parts;

  const table = createElement("table");
  table.setAttribute("aria-label", `${title}の結果の例`);
  const headRow = createElement("tr");
  const body = createElement("tbody");
  const alignOf = (index) => (CHAT_NUMERIC_COLUMNS.has(columns[index]) ? "is-number" : "");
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
async function showProcessing(steps) {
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

/* ---------- 入力欄と新しい会話 ---------- */

function updateChatSend() {
  $("#chat-send").disabled = chatBusy || $("#chat-input").value.trim() === "";
  document.querySelectorAll(".chat-trail__item, .guide-toggle").forEach((button) => (button.disabled = chatBusy));
}

function resizeChatInput() {
  const input = $("#chat-input");
  input.style.height = "auto";
  if (input.scrollHeight > 0) input.style.height = `${input.scrollHeight}px`;
}

// 読み取れない場面では、同じ質問に戻る
function sendGuidedText(text) {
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
  const input = $("#chat-input");
  const text = input.value.trim();
  if (chatBusy || !text) return;
  recordAction("text", text);
  input.value = "";
  resizeChatInput();
  updateChatSend();
  if (designDone) sendAfterDesign(text);
  else if (chatMode === "search") sendSearch(text);
  else sendGuidedText(text);
  input.focus({ preventScroll: true });
}

// stay は画面を変えない
function startNewChat({ stay = false } = {}) {
  leaveHistory();
  chatSession += 1;
  chatBusy = false;
  chatPending = null;
  chatMode = "search";
  designDone = false;
  setLastSearchMixes([]);
  setDeclinedSuggestion(null);
  resetPlan();
  renderMode();
  $("#chat-log").replaceChildren();
  $("#chat-panel-slot").replaceChildren();
  $("#chat-input").value = "";
  resizeChatInput();
  updateChatSend();
  if (state.section === "simulate") showChatEntry(!stay);
  else if (!stay) switchView(() => (state.section = "simulate"), "新しい会話を始めます。");
  renderHistory();
  if (!stay) window.scrollTo(0, 0);
}

// 会話の途中の切り替えは、履歴に残す
function switchModeByUser(mode) {
  const talking = $("#chat-log").children.length && !$("#chat-log .chat-entry");
  if (talking && !chatBusy && !designDone && mode !== chatMode) recordAction("mode", mode);
  setMode(mode);
}

$("#chat-composer").addEventListener("submit", (event) => {
  event.preventDefault();
  sendChatText();
});

$("#chat-input").addEventListener("input", () => {
  resizeChatInput();
  updateChatSend();
});

// Enter で送信、Shift+Enter で改行（変換の確定は除く）
$("#chat-input").addEventListener("keydown", (event) => {
  if (event.key !== "Enter" || event.shiftKey || event.isComposing || event.keyCode === 229) return;
  event.preventDefault();
  sendChatText();
});

$("#new-chat").addEventListener("click", () => startNewChat());

$("#guide-toggle").addEventListener("click", () => switchModeByUser(chatMode === "sim" ? "search" : "sim"));

$("#guide-start").addEventListener("click", () => {
  switchModeByUser("sim");
  $(".chat-entry__choices button")?.focus({ preventScroll: true });
});

renderMode();

// 会話は、画面を切り替えても残る
function renderSimulate() {
  if (!$("#chat-log").children.length) showChatEntry(false);
}

export {
  chatMode, designDone, chatPending, chatRepeat, chatBusy, chatSession, addChatMessage, revealChat, revealChatEnd,
  createChatButton, askButtons, createOtherOption, createChoicePanel, createPanelOption, showPanel, askChoice,
  chatConditionLabel, chatMaterialsOf, addChatDivider, dismissQuestion, setMode, completeDesign, startDesignChat,
  carryIntoChat, chatQuery, showProcessing, sendGuidedText, sendChatText, startNewChat, renderSimulate,
  setChatPending, setChatRepeat, setChatTextHandler,
};
