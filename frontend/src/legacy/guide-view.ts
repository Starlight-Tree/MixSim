"use strict";

/* ガイドモードの回答の描画。API（Go）の回答（reply・steps・trail）を、画面の部品に並べる。
   数値・結論・表・文は Go が作ったものをそのまま使い、ここでは計算しない（docs/api.md の「ガイドモード」）。
   サーバーからの文字は、必ず textContent（createElement）で入れる。innerHTML には入れない */

import { createElement, find } from "./dom.ts";
import { createIcon, createSvg, statusLine } from "./script.ts";
import { createConductivityChart, createNote, createReportSection, createReportTable, createStrengthChart, createSummary } from "./report.ts";
import { chooseAction, downloadReportPdf } from "./chat-api.ts";
import { numericOpOf } from "./guide-input.ts";
import { alignClassOf, listOf } from "./turn-util.ts";
import {
  addChatDivider, addChatMessage, chatMode, completeDesign, createChatButton, createChoicePanel, createOtherOption,
  createPanelOption, designDone, enterGuideMode, revealChat, revealChatEnd, setChatPending, showFieldEntry, showPanel,
} from "./simulate.ts";
import type { ChatPart } from "./simulate.ts";
import type { TurnAction, TurnBlock, TurnResponse, TurnStep, TurnTrail } from "./chat-types.ts";
import type { Cell } from "./types.ts";

// 直前のガイドの回答（質問に答えたあとや、失敗のあとに、選択肢を出し直すのに使う）と、いま選べるボタン
let lastGuide: TurnResponse | null = null;
let currentActions: TurnAction[] = [];
// 決めた内容の帯と、履歴の題
let trailItems: TurnTrail[] = [];
// レポートまで出したら、決めた内容の帯は隠す（ガイドは終わり。直したいときは、レポートの前の結果のボタン・新しい会話）
let reportShown = false;
let guideTitle: string | null = null;
let guideField: string | null = null;

function resetGuideView() {
  lastGuide = null;
  currentActions = [];
  trailItems = [];
  reportShown = false;
  guideTitle = null;
  guideField = null;
  renderGuideTrail();
}

/* ---------- 部品（blocks） ---------- */

// 表ごとの見た目（既存の CSS のクラス）。id は API が決めた表の名前
const TABLE_CLASSES: Record<string, string> = { weigh: "weigh-table", cost: "chat-table", mix_recipe: "plan-table--narrow" };

function createLabelRow(label: string, ...content: Node[]) {
  const row = createElement("div", "report-axes");
  row.append(createElement("span", "report-axes__label", label), ...content);
  return row;
}

const createPremiseRow = (items: string[]) =>
  items.length ? createLabelRow("前提条件", createElement("span", "report-premise-line", items.join("／"))) : null;

function tableOf(block: TurnBlock) {
  const columns = listOf(block.columns).map(({ label, align }) => ({ label, className: alignClassOf(align) }));
  const rows = listOf(block.rows).map((row) => row.map((cell): Cell => cell.t));
  const table = createReportTable(block.label ?? block.title ?? "表", columns, rows, TABLE_CLASSES[block.id ?? ""] ?? "");
  addCellSubs(table, block);
  return table;
}

// マスの補足（かさ容積・水の扱い・予測の幅など）は、名前や値の下に小さく添える
function addCellSubs(table: Element, block: TurnBlock) {
  const bodyRows = table.querySelectorAll("tbody tr");
  listOf(block.rows).forEach((row, index) => {
    row.forEach(({ sub }, column) => {
      if (sub) bodyRows[index]?.children[column]?.append(createElement("span", "cell-sub", sub));
    });
  });
}

function factsOf(block: TurnBlock) {
  const facts = createElement("dl", "report-facts");
  listOf(block.items).forEach(({ term, text }) => {
    const pair = createElement("div");
    pair.append(createElement("dt", "", term), createElement("dd", "", text));
    facts.append(pair);
  });
  return facts;
}

// 物性（見出しと値）と、目標を満たすかの判定。値の並びの文は Go が作ったもの
function paragraphOf(block: TurnBlock) {
  const text = block.text ?? "";
  if (block.title === undefined) {
    return createElement("p", block.id === "weigh_facts" ? "report-premise-line" : "", text);
  }
  const row = createLabelRow(block.title, createElement("span", "report-premise-line", text));
  if (block.verdict) {
    row.append(createElement("strong", block.verdict.ok ? "report-verdict is-ok" : "report-verdict is-ng", block.verdict.text));
  }
  return row;
}

function strengthOf(block: TurnBlock) {
  const curve = block.strength;
  if (!curve) return null;
  return createStrengthChart({
    name: block.label ?? "",
    known: curve.known.map(({ age, v, t }) => ({ age, value: v, text: t })),
    days: curve.curve,
    band: curve.band,
    limit: curve.limit,
  });
}

function conductivityOf(block: TurnBlock) {
  const chart = block.conductivity;
  if (!chart) return null;
  return createConductivityChart({ name: block.label ?? "", points: chart.points, xTitle: chart.x_title, yTitle: chart.y_title, limit: chart.limit });
}

// 知らない部品は出さない（API が足した部品で画面が止まらないように）
function guideBlockOf(block: TurnBlock): Node | null {
  switch (block.type) {
    case "table":
      return tableOf(block);
    case "facts":
      return factsOf(block);
    case "summary":
      return createSummary(block.title ?? "", block.text ?? "");
    case "paragraph":
      return paragraphOf(block);
    case "note":
      return createNote(block.text ?? "");
    case "section":
      return createReportSection(block.title ?? "", ...blocksOf(block.children));
    case "strength_curve":
      return strengthOf(block);
    case "conductivity_chart":
      return conductivityOf(block);
    default:
      return null;
  }
}

function blocksOf(blocks: TurnBlock[] | null | undefined) {
  return listOf(blocks).flatMap((block) => guideBlockOf(block) ?? []);
}

// 候補の表（配合の名前のマスは、名前と補足）。pickKeys は、配合の名前 → 選ぶ操作の印
function candidatesOf(block: TurnBlock, pickKeys: Map<string, string>) {
  const columns = listOf(block.columns);
  const table = createElement("div", "candidates");
  table.setAttribute("role", "table");
  table.setAttribute("aria-label", block.label ?? "候補の比較");
  const header = createElement("div", "candidate-header");
  header.setAttribute("role", "row");
  columns.forEach(({ label, unit }, index) => {
    if (index === 0) {
      header.append(createElement("span", "", label));
      return;
    }
    const cell = createElement("span", "candidate-column");
    cell.append(label);
    if (unit) cell.append(createElement("br"), `(${unit})`);
    header.append(cell);
  });
  [...header.children].forEach((cell) => cell.setAttribute("role", "columnheader"));
  table.append(header);

  listOf(block.rows).forEach(([first, ...values]) => {
    const row = createElement("div", "candidate");
    row.setAttribute("role", "row");
    const key = pickKeys.get(first?.t ?? "");
    if (key) row.dataset.plan = key;
    const name = createElement("span", "candidate-label");
    name.append(createElement("span", "candidate-name", first?.t ?? ""), createElement("span", "candidate-info", first?.sub ?? ""));
    const cells = values.map((cell) => {
      const element = createElement("span", cell.best ? "candidate-value is-best" : "candidate-value", cell.t);
      if (cell.best) element.append(createElement("span", "visually-hidden", "（一番良い）"));
      return element;
    });
    row.append(name, ...cells);
    [...row.children].forEach((cell) => cell.setAttribute("role", "cell"));
    table.append(row);
  });
  return table;
}

/* ---------- 処理 ---------- */

// かかった時間: 整数の秒（「2s」「13s」）。1 秒未満も 1s。1 分以上は「1m 5s」
function formatElapsed(ms: number) {
  const whole = Math.max(1, Math.round(ms / 1000));
  return whole < 60 ? `${whole}s` : `${Math.floor(whole / 60)}m${whole % 60 ? ` ${whole % 60}s` : ""}`;
}

// 回答の前の「完了 2s」。処理があれば（API が数えた件数と、計算の式）、開いて 1 件ずつ読める（「完了 2s ›」）。処理がなければ、時間だけの 1 行（最初の画面を除く）
// elapsed: 送ってから回答が来るまで（画面で測った。古い履歴にはない）。処理も時間もなければ、何も出さない
function showSteps(steps: TurnStep[], elapsed?: number) {
  const known = typeof elapsed === "number" && Number.isFinite(elapsed) && elapsed >= 0;
  if (!steps.length && !known) return;
  const parts = [createElement("span", "chat-run__label", "完了"), ...(known ? [createElement("span", "chat-run__time", formatElapsed(elapsed))] : [])];
  if (!steps.length) {
    // 会話の最初の画面（まだ吹き出しがない。選択肢だけの画面）には出さない
    if (!document.querySelector("#chat-log .chat-msg")) return;
    const line = createElement("div", "chat-run chat-run--plain");
    line.append(...parts);
    revealChat(addChatMessage("bot", line));
    return;
  }
  const run = createElement("details", "chat-run");
  const head = createElement("summary");
  head.append(...parts);
  run.append(head);
  const list = createElement("ol", "chat-steps");
  steps.forEach(({ title, count, lines }) => {
    const item = createElement("li");
    item.append(createElement("span", "chat-step-title", title));
    if (listOf(lines).length) {
      // 式は「名前<タブ>式」
      const block = createElement("pre", "chat-code chat-code--calc");
      block.append(createElement("code", "", `${listOf(lines).map(({ term, text }) => `${term}\t${text}`).join("\n")}\n`));
      item.append(block);
    } else {
      item.append(createElement("span", "chat-step-result", `${count} 件`));
    }
    list.append(item);
  });
  run.append(list);
  revealChat(addChatMessage("bot", run));
}

/* ---------- 選択肢 ---------- */

// 回答のあとのボタン（もっと安く・作る量を変える など）。選ぶと、操作をそのまま API に送る
function createFollowUps(message: Element, actions: TurnAction[], listClass = "chat-follow-ups") {
  const list = createElement("div", listClass);
  actions.forEach((action, index) => {
    const className = listClass === "chat-follow-ups" ? "chat-follow" : index === 0 ? "chip chip--primary" : "chip";
    list.append(
      createChatButton(action.label, className, () => {
        list.remove();
        chooseAction(action);
      }),
    );
  });
  message.append(list);
  setChatPending(list);
  return list;
}

const actionLabeled = (text: string) => currentActions.find((action) => action.label === text.trim());

// 選択肢のほかに自由に答える欄。読み取れるのは、ボタンの名前か、数値だけの入力（書き方は prompt.hint）
function createOtherInput(reply: TurnResponse["reply"], step: string | null) {
  const prompt = reply.prompt;
  if (!prompt?.placeholder) return null;
  return createOtherOption(prompt.placeholder, prompt.hint, (text) => {
    const action = actionLabeled(text);
    const op = action?.op ?? numericOpOf(text, step);
    if (!op) return false;
    chooseAction({ label: action?.label ?? text, op });
    return true;
  });
}

// 質問と候補の選択肢は入力欄の上のパネルに、回答のあとのボタンは吹き出しの下に出す
function showChoices(data: TurnResponse, message: HTMLElement) {
  const { reply } = data;
  const kind = reply.kind;
  const actions = listOf(reply.actions);
  const choices = actions.filter((action) => action.group !== "follow");
  const follows = actions.filter((action) => action.group === "follow");
  const inPanel = kind === "guide_question" || kind === "guide_candidates" || (kind === "guide_result" && Boolean(reply.question));
  if (!inPanel) {
    if (choices.length) createFollowUps(message, choices, "chat-actions");
    if (follows.length) createFollowUps(message, follows);
    return;
  }
  const followUps = follows.length ? createFollowUps(message, follows) : null;
  const question = reply.question ?? "";
  const content: Node[] = [];
  if (kind === "guide_question" && reply.detail) content.push(createElement("p", "chat-question-note", reply.detail));
  choices.forEach((action) => {
    const button = createPanelOption(action.label, action.sub, () => chooseAction(action));
    if (typeof action.op.pick_key === "string") button.dataset.plan = action.op.pick_key;
    content.push(button);
  });
  const other = createOtherInput(reply, typeof data.state.step === "string" ? data.state.step : null);
  if (other) content.push(other);
  if (!choices.length && !other) return;
  const panel: ChatPart = createChoicePanel(question, content);
  if (kind === "guide_question") {
    panel.classList.add("chat-options");
    panel.questionMessage = message;
  }
  if (followUps) panel.followUps = followUps;
  setChatPending(panel);
  showPanel(panel);
}

// 分野の質問は、最初の画面（アイコンと見出し）の選択肢にする
function showQuestion(data: TurnResponse) {
  const { reply } = data;
  const log = find("#chat-log");
  const choices = listOf(reply.actions).filter((action) => action.group !== "follow");
  if (data.state.step === "field" && !log.children.length && choices.length) {
    showFieldEntry(choices);
    return;
  }
  const message = addChatMessage("bot", ...blocksOf(reply.blocks), createElement("p", "chat-question", reply.question ?? ""));
  showChoices(data, message);
  revealChatEnd();
}

function showCandidates(data: TurnResponse) {
  const { reply } = data;
  const picks = listOf(reply.actions).filter((action) => action.group !== "follow");
  const table = listOf(reply.blocks).find((block) => block.type === "table" && block.id === "candidates");
  let message: HTMLElement;
  if (table) {
    const pickKeys = new Map(picks.flatMap((action) => (typeof action.op.pick_key === "string" ? [[action.label, action.op.pick_key] as const] : [])));
    const answer = createElement("div", "candidate-answer");
    const premise = createPremiseRow(listOf(reply.premise));
    answer.append(createSummary(reply.headline), ...(premise ? [premise] : []));
    listOf(reply.blocks).forEach((block) => {
      const element = block === table ? candidatesOf(block, pickKeys) : guideBlockOf(block);
      if (element) answer.append(element);
    });
    message = addChatMessage("bot", answer);
  } else {
    // 出し直しの案内。もう一度切り替えると、この案内は消える
    message = addChatMessage("bot", createElement("p", "", reply.headline));
    message.classList.add("chat-resume");
  }
  showChoices(data, message);
  revealChat(message, "start");
  statusLine.textContent = table ? `候補を ${listOf(table.rows).length} 件表示しました。` : "候補の続きを表示しました。";
}

function showResult(data: TurnResponse) {
  const { reply } = data;
  const report = createElement("div", "report report--mix");
  const premise = createPremiseRow(listOf(reply.premise));
  report.append(createSummary(reply.headline, reply.detail ?? ""), ...(premise ? [premise] : []), ...blocksOf(reply.blocks));
  const message = addChatMessage("bot", report);
  showChoices(data, message);
  revealChat(message, "start");
  statusLine.textContent = "結果を表示しました。";
}

/* ---------- レポート（A3 横 1 枚） ---------- */

// ドーナツ図の色（紙は、テーマに関わらず白。色の変数は .report-sheet が決める）
const DONUT_COLORS = ["var(--series-1)", "var(--series-2)", "var(--series-3)", "var(--primary)", "var(--axis-zero)"];
const DONUT_RADIUS = 40;

// 1 m³ の質量の内訳。割合（v）と文字（t）は API の値で、画面は足し算も割り算もしない
function compositionOf(block: TurnBlock | undefined) {
  // 割合の文字（表の列の見出しが (%) なので、返ってくるのは数だけ。「0.1 未満」は「0.1% 未満」にする）
  const percentOf = (text: string) => (text.endsWith("未満") ? text.replace(/\s*未満$/, "% 未満") : `${text}%`);
  const parts = listOf(block?.rows).map((row) => ({ name: row[0]?.t ?? "", share: row[2]?.v ?? 0, text: percentOf(row[2]?.t ?? "") }));
  if (!block || !parts.some((part) => part.share > 0)) return null;
  const circumference = 2 * Math.PI * DONUT_RADIUS;
  const svg = createSvg("svg", {
    viewBox: "0 0 120 120",
    class: "donut",
    role: "img",
    "aria-label": `1 m³ の質量の内訳: ${parts.map((part) => `${part.name} ${part.text}`).join("、")}`,
  });
  let offset = 0;
  const legend = createElement("ul", "donut-legend");
  parts.forEach((part, index) => {
    const color = DONUT_COLORS[index % DONUT_COLORS.length] ?? "var(--axis-zero)";
    const length = (circumference * part.share) / 100;
    if (length > 0.5) {
      svg.append(
        createSvg("circle", {
          cx: 60, cy: 60, r: DONUT_RADIUS, fill: "none", stroke: color, "stroke-width": 18,
          "stroke-dasharray": `${length} ${circumference - length}`, "stroke-dashoffset": -offset, transform: "rotate(-90 60 60)",
        }),
      );
    }
    offset += length;
    const item = createElement("li");
    const chip = createElement("span", "donut-legend__chip");
    chip.style.background = color;
    item.append(chip, createElement("span", "donut-legend__name", part.name), createElement("span", "donut-legend__share", part.text));
    legend.append(item);
  });
  svg.append(createSvg("text", { x: 60, y: 64, "text-anchor": "middle", class: "donut__total" }, block.text ?? ""));
  const wrap = createElement("div", "donut-wrap");
  wrap.append(svg, legend);
  return createReportSection("質量の内訳（1 m³）", wrap);
}

// 紙の上の情報欄（配合・練る量・作る量・作成日・目標）。項目名のマスは薄い背景。項目が奇数なら、最後の値は横いっぱい
function infoOf(block: TurnBlock | undefined) {
  const items = listOf(block?.items);
  if (!items.length) return null;
  const info = createElement("dl", "report-info");
  items.forEach(({ term, text }, index) => {
    const wide = items.length % 2 === 1 && index === items.length - 1;
    info.append(createElement("dt", "", term), createElement("dd", wide ? "report-info__wide" : "", text));
  });
  return [info];
}

// 紙の右上に重ねる道具（紙の外）。アイコンだけ: 全画面で表示／PDF で保存。名前は aria-label
const DOWNLOAD_PATH = "M10 3.5v9M6.5 9.5 10 13l3.5-3.5M4 16.5h12";
const EXPAND_PATH = "M12 3.5h4.5V8M16.5 3.5l-5 5M8 16.5H3.5V12M3.5 16.5l5-5";
const CLOSE_PATH = "M5 5l10 10M15 5 5 15";
function createToolButton(label: string, path: string, className: string) {
  const button = createElement("button", `report-toolbar__button ${className}`);
  button.type = "button";
  button.title = label;
  button.setAttribute("aria-label", label);
  button.append(createIcon(18, path));
  return button;
}

// PDF を作れなかったことを知らせる。会話の紙のボタンは、会話の吹き出しで。「レポート」タブと全画面は、会話が隠れているので、ボタンの横で。
// 待つ間に全画面を閉じたり、ほかのタブに移ったりして、ボタンが見えなくなっていたら、会話に残す
function showSaveFailure(button: HTMLElement, inChat: boolean, text: string) {
  if (inChat || !button.isConnected || button.closest("[hidden]")) {
    revealChat(addChatMessage("bot", createElement("p", "", text)));
    statusLine.textContent = text;
    return;
  }
  const error = createElement("p", "report-toolbar__error", text);
  error.setAttribute("role", "alert");
  button.parentElement?.prepend(error);
}

// 保存のボタン。押すと、このレポートの状態を API に送り、A3 横 1 枚の PDF を保存する
function createSaveButton(state: Record<string, unknown>) {
  const button = createToolButton("PDF で保存", DOWNLOAD_PATH, "report-toolbar__save");
  button.addEventListener("click", async () => {
    // 作っている間は、続けて押せない（API は同時に作れる数を絞っている）
    if (button.disabled) return;
    button.disabled = true;
    button.setAttribute("aria-busy", "true");
    button.parentElement?.querySelector(".report-toolbar__error")?.remove();
    const inChat = button.closest("#chat-log") !== null;
    try {
      const failure = await downloadReportPdf(state);
      if (failure) showSaveFailure(button, inChat, failure);
    } finally {
      button.disabled = false;
      button.removeAttribute("aria-busy");
    }
  });
  return button;
}

// 紙。会話に出すとき・レポートの一覧で開くとき・一覧の縮小表示で同じ
function createReportSheet(data: TurnResponse) {
  const { reply } = data;
  const blocks = listOf(reply.blocks);
  const block = (id: string) => blocks.find((item) => item.id === id);
  const node = (id: string) => {
    const found = block(id);
    return found ? guideBlockOf(found) : null;
  };
  // 紙の配置は 3 列（左: 結果／中: 配合／右: 図。PDF の配置と同じ）。1 列ぶんの入れ物
  const column = (...items: (Node | null)[]) => {
    const holder = createElement("div", "report-sheet__col");
    holder.append(...items.flatMap((item) => item ?? []));
    return holder;
  };
  const sheet = createElement("article", "report-sheet");
  sheet.setAttribute("aria-label", reply.headline);
  const head = createElement("header", "report-sheet__head");
  head.append(createElement("h2", "report-sheet__title", reply.headline));
  const body = createElement("div", "report-sheet__grid");
  body.append(
    column(node("weigh"), node("properties")),
    column(node("recipe"), compositionOf(block("composition"))),
    column(node("conductivity"), node("strength")),
  );
  // 紙の下端: 値が架空である注記と、アプリ名
  const foot = createElement("footer", "report-sheet__foot");
  foot.append(createElement("span", "", block("report_note")?.text ?? ""), createElement("span", "report-sheet__brand", "MixSim"));
  // 紙の周囲の枠（余白の内側に細い線。印刷にも出る）
  const frame = createElement("div", "report-sheet__frame");
  frame.append(head, ...(infoOf(block("report_info")) ?? []), body, foot);
  sheet.append(frame);
  return sheet;
}

// 紙は、決まった幅（CSS の .report-sheet の width）で組み、入れ物の幅に合わせて拡縮する（狭い画面でも、A3 横の配置のまま）
const SHEET_WIDTH = 1280;
const SHEET_HEIGHT = (SHEET_WIDTH * 297) / 420; // CSS の aspect-ratio（A3 横）と同じ

// 全画面の表示。画面いっぱいの dialog に、紙を同じ組みのまま、画面に収まる大きさで出す（背景・✕・Esc で閉じる）
function openReportViewer(data: TurnResponse, opener: HTMLElement) {
  const dialog = createElement("dialog", "report-viewer");
  dialog.setAttribute("aria-label", "レポートの全画面表示");
  const sheet = createReportSheet(data);
  const close = createToolButton("閉じる", CLOSE_PATH, "report-toolbar__close");
  // 開いたとき、紙の中の図ではなく、閉じるに合わせる
  close.autofocus = true;
  const bar = createElement("div", "report-toolbar");
  bar.append(createSaveButton(data.state), close);
  dialog.append(sheet, bar);
  const fit = () => {
    const scale = Math.min((window.innerWidth - 48) / SHEET_WIDTH, (window.innerHeight - 48) / SHEET_HEIGHT);
    sheet.style.setProperty("zoom", String(Math.min(Math.max(scale, 0.3), 2)));
  };
  close.addEventListener("click", () => dialog.close());
  // 紙の外（暗い背景）を押したら閉じる
  dialog.addEventListener("click", (event) => {
    if (event.target === dialog) dialog.close();
  });
  dialog.addEventListener("close", () => {
    window.removeEventListener("resize", fit);
    dialog.remove();
    opener.focus({ preventScroll: true });
  });
  document.body.append(dialog);
  fit();
  window.addEventListener("resize", fit);
  dialog.showModal();
}

// 紙と、その右上に重ねる道具（全画面・保存）。紙をクリックしても、全画面で見られる
function createReportStage(data: TurnResponse) {
  const stage = createElement("div", "report-stage");
  const sheet = createReportSheet(data);
  const expand = createToolButton("全画面で表示", EXPAND_PATH, "report-toolbar__expand");
  const open = () => openReportViewer(data, expand);
  expand.addEventListener("click", open);
  sheet.addEventListener("click", () => {
    // 文字を選んでいる最中のクリックでは、開かない
    if (!window.getSelection()?.toString()) open();
  });
  const bar = createElement("div", "report-toolbar");
  bar.append(expand, createSaveButton(data.state));
  stage.append(bar, sheet);
  if (typeof ResizeObserver !== "undefined") {
    new ResizeObserver(() => {
      if (stage.clientWidth > 0) sheet.style.setProperty("zoom", String(stage.clientWidth / SHEET_WIDTH));
    }).observe(stage);
  }
  return stage;
}

function showReport(data: TurnResponse) {
  const { reply } = data;
  const message = addChatMessage("bot", createReportStage(data));
  showChoices(data, message);
  // 前に出した一言（notices）から見せる
  revealChat((listOf(reply.notices).length ? message.previousElementSibling : null) ?? message, "start");
  statusLine.textContent = "レポートを表示しました。";
}

// 選択肢のない短い案内（新しい設計を始めるかの確認、結果のあとのボタンの出し直し）
function showNotice(data: TurnResponse) {
  const { reply } = data;
  const text = reply.headline ? (reply.detail ? createSummary(reply.headline, reply.detail) : createElement("p", "", reply.headline)) : null;
  const message = addChatMessage("bot", ...(text ? [text] : []));
  showChoices(data, message);
  revealChat(message);
  statusLine.textContent = reply.headline || "ボタンを出し直しました。";
}

/* ---------- 決めた内容 ---------- */

function renderGuideTrail() {
  const trail = find<HTMLElement>("#chat-trail");
  trail.hidden = reportShown || (chatMode !== "sim" && !designDone) || !trailItems.length;
  trail.replaceChildren(
    ...trailItems.map(({ name, text, op }) => {
      const item = createElement("li");
      const button = createChatButton(text, "chat-trail__item", () => chooseAction({ label: `${name}を直す`, op }));
      button.title = `${name}を直す`;
      item.append(button);
      return item;
    }),
  );
}

// 履歴の題: 決めた内容（分野・配合・作る量。配合がなければ、断熱性と強度）。分野だけなら null
function titleOf({ trail }: TurnResponse) {
  const text = (step: string) => listOf(trail).find((item) => item.step === step)?.text;
  const field = text("field");
  if (!field) return null;
  const pick = text("pick")?.replace(/（[^（）]*）$/, "");
  const parts = (pick ? [pick, text("quantity")] : [text("insulation"), text("strength")]).filter(Boolean);
  return parts.length ? [field, ...parts].join("・") : null;
}

/* ---------- 入口 ---------- */

// ガイドの回答を出す。処理（完了 2s）→ notices（回答の前の短い文）→ 本体 → 区切りの順
function showGuideReply(data: TurnResponse) {
  const { reply } = data;
  showSteps(listOf(data.steps), data.ms);
  listOf(reply.notices).forEach((text) => addChatMessage("bot", createElement("p", "", text)));
  lastGuide = data;
  reportShown = reply.kind === "guide_report";
  currentActions = listOf(reply.actions);
  // ガイドの回答が来たら、ガイドモード（完了していなければ）
  if (!designDone && data.state.done !== true) enterGuideMode();
  if (reply.kind === "guide_question") showQuestion(data);
  else if (reply.kind === "guide_candidates") showCandidates(data);
  else if (reply.kind === "guide_result") showResult(data);
  else if (reply.kind === "guide_report") showReport(data);
  else showNotice(data);
  if (reply.divider) addChatDivider(reply.divider);
  if (data.state.done === true) completeDesign();
  setGuideState(data);
}

// 決めた内容の帯と、履歴の題を、回答に合わせる（通常の会話の回答も、ガイドの設計があれば trail を持つ）
function setGuideState(data: TurnResponse) {
  trailItems = listOf(data.trail);
  guideTitle = titleOf(data) ?? guideTitle;
  guideField = trailItems.find((item) => item.step === "field")?.text ?? guideField;
  renderGuideTrail();
}

// 失敗のあと・質問に答えたあとなど、押せるものが消えたとき、直前の質問（または結果のボタン）を出し直す
function reshowChoices() {
  const data = lastGuide;
  if (!data || (chatMode !== "sim" && !designDone)) return;
  const kind = data.reply.kind;
  if (kind === "guide_question") {
    showQuestion(data);
    return;
  }
  const message = addChatMessage("bot");
  showChoices(data, message);
  revealChat(message);
}

// 選んだ候補の行に印を付ける
function markPickedCandidate(pickKey: string) {
  [...document.querySelectorAll<HTMLElement>("#chat-log .candidate")].filter((row) => row.dataset.plan === pickKey).pop()?.classList.add("is-chosen");
}

// いまの質問の書き方（prompt.hint）。入力が受け付けられなかったとき（範囲外の数値など）に添える
const currentPromptHint = () => lastGuide?.reply.prompt?.hint ?? "";
const currentGuideTitle = () => guideTitle;
const currentGuideField = () => guideField;
const guideStep = (state: Record<string, unknown> | null) => (typeof state?.step === "string" ? state.step : null);

export {
  showGuideReply, setGuideState, reshowChoices, resetGuideView, renderGuideTrail, markPickedCandidate, guideBlockOf, addCellSubs, createPremiseRow,
  createFollowUps, createReportSheet, createReportStage, showSteps, currentGuideTitle, currentGuideField, currentPromptHint, guideStep, actionLabeled,
};
