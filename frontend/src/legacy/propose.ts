"use strict";

/* ガイドモードの流れ（モック）: 分野 → 性能 → 候補 → 作る量 → 結果。計算は plan.ts */

import "./plan.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import { DB } from "./data.ts";
import {
  CONDUCTIVITY_UNIT, CONDUCTIVITY_TEMPERATURE, CONDUCTIVITY_HEADING, materialLabel, typeNameOf, shortTypeNameOf,
  recipeOf, formatYen, statusLine, isCement, isLightweight, amountUnitOf, amountFromKg,
  formatAmount, lightKindOf, LIGHT_SYMBOLS, volumeRatioOf, formatLightToCement,
} from "./script.ts";
import {
  REPORT, formatFixed, REPORT_METRICS, metricText, reportValuesOf, shortMixName, createReportSection, createNote,
  createReportTable, failedSentenceOf, createSummary, formatSmall, createStrengthSection, createPositionSection,
  differenceCells,
} from "./report.ts";
import {
  PLAN, PLAN_EPSILON, PLAN_TARGETS, emptyDesign, targetOf, parseRequest, mergeFound, quantityM3, plainNumber,
  quantityText, volumeText, batchTotalOf, planAnchors, planEnds, planRangeText, absorbedWaterOf, registeredPlan, planAt,
  pickFrom, pickOf, planKeyOf, planOfPick, allPlansOf, meetsAllTargets, failedTargetsOf, feasibleOf, orderOf,
  INSULATING_MAX, isInsulating, meritOf, bestOf, listPoolOf, representativesOf, rankedOf, relaxationsOf,
} from "./plan.ts";
import type { Design, Found, Plan } from "./plan.ts";
import { offerNewDesign } from "./ask.ts";
import { recordAction, syncHistory } from "./history.ts";
import {
  chatMode, designDone, chatPending, chatRepeat, chatBusy, addChatMessage, revealChat, revealChatEnd,
  createChatButton, askButtons, createOtherOption, createChoicePanel, createPanelOption, showPanel, askChoice,
  chatConditionLabel, chatMaterialsOf, addChatDivider, setMode, completeDesign, chatQuery, showProcessing,
  setChatPending, setChatRepeat, setChatTextHandler,
} from "./simulate.ts";
import type { ChatChoice, ChatPart, ChoiceOption, ChoiceSettings, ProcessingStep } from "./simulate.ts";
import { compact, createElement, find, required } from "./dom.ts";
import type { Material } from "./types.ts";
import type { ReportKey } from "./report.ts";

// 結果: 選んだ配合と、そのときの設計（変わる点の比較用に残す）
type ProposalResult = { plan: Plan; design: Design };
type Order = ReturnType<typeof orderOf>;
type Purchase = NonNullable<Order["rows"][number]["purchase"]>;
type Field = (typeof REPORT.fields)[number];

// 形は plan.ts の emptyDesign
let design: Design = emptyDesign();
// 直前の結果（変わる点の比較用）
let designLast: ProposalResult | null = null;
// 直前の候補と、出し終えた配合
let candidateShown: Plan[] = [];
let candidateSeen = new Set<string>();
// 選べる候補の検索（選んだ後は null）
let candidateKey: string | null = null;
// 処理の表示を出し終えたもの（同じ処理は出し直さない）
let searchedKey: string | null = null;
let computedKey: string | null = null;
let calculatedKey: string | null = null;

const planParagraph = (text: string) => createElement("p", "", text);
const typeIdsOf = (plans: Plan[]) => [...new Set(plans.map((plan) => plan.mix.mix_type_id))].sort((a, b) => a - b);
const planNameOf = (plan: Plan) => (plan.interpolated ? `提案の配合（${plan.label}）` : plan.mix.name);
// 2 配合の間の配合の主材料は、元の配合と同じ
const planMaterialsOf = (plan: Plan) =>
  chatMaterialsOf(plan.interpolated ? required(planAnchors()[0], "提案の配合の下端").mix : plan.mix);

const formatAmountBySize = (value: number) => formatFixed(value >= 100 ? 0 : value >= 1 ? 1 : 2)(value);
function planAmountOf(material: Material, kg: number, unitMixId: number) {
  const unit = amountUnitOf(material, unitMixId);
  return { value: amountFromKg(kg, material, unit), unit };
}
const planAmountText = (material: Material, kg: number, unitMixId: number) => {
  const { value, unit } = planAmountOf(material, kg, unitMixId);
  return `${formatAmountBySize(value)} ${unit}`;
};
const yenText = (value: number | null) => formatYen(Math.round(Number(value)));

/* ---------- まとめの文 ---------- */

// 材料名は短くする（パーライトが 2 種類なら区別する）
function summaryNameOf(material: Material, rows: { material: Material }[]) {
  if (isCement(material)) return "セメント";
  const isPerlite = (item: Material) => item.name.endsWith("パーライト");
  return isPerlite(material) && rows.filter((row) => isPerlite(row.material)).length === 1 ? "パーライト" : materialLabel(material);
}

const usedCostSentenceOf = (order: Order) => `使う分の材料費は約 ${yenText(order.usedYen)} 円です。`;

// 先頭の文は何をどれだけ練るか。目標に届かなければ続け、費用は聞かれたときだけ
function resultSentencesOf(result: ProposalResult, order: Order, total: number): [string, string] {
  const { plan } = result;
  const { mixer, wantsCost } = result.design;
  const subject = /[0-9A-Za-z]$/.test(plan.label) ? `${plan.label} ` : plan.label;
  const headline = `${plan.label} を ${volumeText(total)} 練ります（${mixer} L のミキサーで ${batchCountOf(total, mixer)} 回）。`;
  const failed = failedSentenceOf(subject, plan, targetOf(result.design));
  return [headline, `${failed}${wantsCost ? usedCostSentenceOf(order) : ""}`];
}

/* ---------- 前提条件 ---------- */

// ガイドモードの養生と材齢は固定
const GUIDE_CONDITION_TEXT = "水中養生・4週";

// 前提条件は、回答を出した時点の内容
function createLabelRow(label: string, ...content: Node[]) {
  const row = createElement("div", "report-axes");
  row.append(createElement("span", "report-axes__label", label), ...content);
  return row;
}

const createPremiseRow = (items: string[]) =>
  createLabelRow("前提条件", createElement("span", "report-premise-line", items.join("／")));

function candidatePremiseOf(design: Design) {
  const { conductivity, strength } = targetOf(design);
  const targets = compact([
    conductivity !== null && `熱伝導率 ${conductivity} ${CONDUCTIVITY_UNIT} 以下`,
    strength !== null && `4週強度 ${strength} N/mm² 以上`,
  ]);
  return [...(targets.length ? targets : ["目標は指定なし"]), "水中養生"];
}

function resultPremiseOf({ design }: ProposalResult) {
  const { spare } = design;
  const quantity = required(design.quantity, "作る量");
  const need =
    quantity.method === "volume" ? quantityText(quantity) : `${quantityText(quantity)}（${volumeText(Number(quantityM3(quantity)))}）`;
  const { conductivity, strength } = targetOf(design);
  const targets = compact([conductivity !== null && `熱伝導率 ${conductivity} 以下`, strength !== null && `4週強度 ${strength} 以上`]);
  return [`${need} ＋ 割増 ${spare}%`, ...(targets.length ? targets : ["目標は指定なし"])];
}

const batchCountOf = (total: number, mixer: number) => Math.max(1, Math.ceil((total * 1000) / mixer - PLAN_EPSILON));

/* ---------- 結果の回答 ---------- */

function createChangeSection(previous: ProposalResult, current: ProposalResult) {
  const totals = [previous, current].map((result) => batchTotalOf(result.design));
  const orders = [previous, current].map((result, index) => orderOf(result.plan, required(totals[index], "練る量")));
  const row = (label: string, values: (number | null)[], format: (value: number) => string) => [
    label,
    // 測定がない値（熱伝導率の測定がない配合など）は「—」
    ...values.map((value) => (value === null ? "—" : format(value))),
    differenceCells(values[0] ?? null, values[1] ?? null, format),
  ];
  // 量と金額は差だけを出す（割合は出さない）
  const plainRow = (label: string, values: number[], format: (value: number) => string) =>
    row(label, values, format).map((cell) => cell.replace(/（[+−]\d+%）$/, ""));
  const same = previous.plan.label === current.plan.label;
  return createReportSection(
    "変わる点",
    createReportTable(
      "前の結果と今の結果の違い",
      [
        { label: "項目", className: "name-cell" },
        { label: "前の結果", className: "num" },
        { label: "今の結果", className: "num" },
        { label: "差", className: "num" },
      ],
      [
        ["配合", previous.plan.label, current.plan.label, same ? "同じ" : "—"],
        row(`${CONDUCTIVITY_HEADING} (${CONDUCTIVITY_UNIT})`, [previous.plan.conductivity, current.plan.conductivity], REPORT_METRICS.conductivity.format),
        row("圧縮強度 (N/mm²)", [previous.plan.strength, current.plan.strength], REPORT_METRICS.strength.format),
        plainRow("練る量 (m³)", totals, formatFixed(3)),
        plainRow("使う分の費用 (円)", orders.map((order) => order.usedYen), yenText),
        plainRow("買う金額 (円)", orders.map((order) => order.yen), yenText),
      ],
    ),
  );
}

// 軽量骨材がなければ light は null
function planFactsOf(plan: Plan) {
  const sumRatio = (matches: (material: Material) => boolean) => plan.ratios.reduce((sum, item) => sum + (matches(item.material) ? item.ratio : 0), 0);
  const first = plan.ratios.find((item) => isLightweight(item.material));
  return {
    light: first
      ? {
          symbol: LIGHT_SYMBOLS[lightKindOf(first.material)] ?? "軽量骨材",
          ratio: formatLightToCement(volumeRatioOf(plan.ratios)),
        }
      : null,
    waterCement: `${formatFixed(0)((sumRatio((m) => m.name === "水") / sumRatio(isCement)) * 100)}%`,
    air: `${formatFixed(1)(plan.air)}%`,
  };
}

const packAmountText = ({ pack, count }: Purchase) =>
  `${plainNumber(pack.content_amount)} ${pack.content_unit} ${pack.package_type} × ${count.toLocaleString("ja-JP")}`;

// 使う材料と量。水は吸水分を足した「量る水」
function createWeighSection(result: ProposalResult, order: Order, total: number) {
  const { plan } = result;
  const batches = batchCountOf(total, result.design.mixer);
  const { absorbed } = plan;
  const split = batches > 1;
  const rows = order.rows.map(({ material, kg, purchase }) => {
    const isWater = material.category === "水";
    const weighed = isWater ? kg + (absorbed ?? 0) * total : kg;
    const amount = (value: number) => planAmountText(material, value, plan.unitMixId);
    let name = materialLabel(material);
    if (isWater) name = absorbed === null ? "水（有効水量）" : "水（量る量）";
    return [name, ...(split ? [amount(weighed / batches)] : []), amount(weighed), purchase ? packAmountText(purchase) : "—"];
  });

  const { light, waterCement, air } = planFactsOf(plan);
  const facts = [light && `${light.symbol}:C（かさ容積）${light.ratio}`, `水セメント比 ${waterCement}（有効水量）`, `目標空気量 ${air}`];
  const lightNames = [...new Set(plan.units.filter(({ material }) => isLightweight(material)).map(({ material }) => lightKindOf(material)))].join("・");
  const hasSand = plan.units.some(({ material }) => material.category === "細骨材" || material.category === "粗骨材");
  const notes = [
    lightNames && `${lightNames}はかさ容積です。`,
    absorbed === null && "水は有効水量です（骨材が吸う水は足していません）。",
    (absorbed ?? 0) > 0 && `水は、乾いた${lightNames}が吸う分を含みます。`,
    absorbed === 0 && lightNames && `${lightNames}が吸う水は足しません。`,
    absorbed === 0 && hasSand && "砂と砕石は、表乾（表面が乾き、中が水で満ちた状態）の質量です。",
  ];

  return createReportSection(
    "使う材料と量",
    createReportTable(
      "使う材料と量",
      [
        { label: "材料", className: "name-cell" },
        ...(split ? [{ label: "1 回の量", className: "num" }] : []),
        { label: split ? `全量（${batches} 回）` : "量", className: "num" },
        { label: "用意する荷姿" },
      ],
      rows,
      "weigh-table",
    ),
    createElement("p", "report-premise-line", facts.filter(Boolean).join("／")),
    createNote(notes.filter(Boolean).join("")),
  );
}

function createPropertyRow(result: ProposalResult) {
  const { plan } = result;
  const target = targetOf(result.design);
  const values = [
    `${CONDUCTIVITY_HEADING} ${metricText("conductivity", plan.conductivity)}`,
    `強度 ${metricText("strength", plan.strength)}`,
    `${REPORT_METRICS.gravity.label} ${metricText("gravity", plan.gravity)}`,
  ];
  const row = createLabelRow(`物性（${GUIDE_CONDITION_TEXT}）`, createElement("span", "report-premise-line", values.join("／")));
  if (PLAN_TARGETS.some(({ key }) => target[key] !== null)) {
    const ok = !failedTargetsOf(plan, target).length;
    row.append(createElement("strong", ok ? "report-verdict is-ok" : "report-verdict is-ng", ok ? "✓ 目標を満たす" : "✕ 目標を満たさない"));
  }
  return row;
}

function createOrderCostSection(result: ProposalResult, order: Order, total: number) {
  const { plan } = result;
  const unpriced = order.rows.filter((row) => !row.purchase).map((row) => materialLabel(row.material));
  // 半分も使わない材料は、注記する
  const leftovers = order.rows.flatMap((row) =>
    row.purchase && row.purchase.usedYen < row.purchase.yen / 2
      ? [
          `${materialLabel(row.material)}の${row.purchase.pack.package_type}（${yenText(row.purchase.pack.price_yen)} 円）は、今回使うのが ${planAmountText(row.material, row.kg, plan.unitMixId)} です。`,
        ]
      : [],
  );

  return createReportSection(
    `金額（${volumeText(total)}）`,
    createReportTable(
      "買う荷姿と金額",
      [
        { label: "材料", className: "name-cell" },
        { label: "買う荷姿 × 数" },
        { label: "買う金額 (円)", className: "num" },
      ],
      [
        ...order.rows.map((row) => [
          materialLabel(row.material),
          row.purchase ? packAmountText(row.purchase) : "—",
          row.purchase ? yenText(row.purchase.yen) : "—",
        ]),
        ["合計", "", yenText(order.yen)],
      ],
      "chat-table",
    ),
    createNote(
      `金額は税抜で、この量を買うのがいちばん安い荷姿を選んでいます。${unpriced.length ? `${unpriced.join("、")}は単価がないので、含みません。` : ""}`,
    ),
    createNote(`${leftovers.join("")}「使う分の費用」の ${yenText(order.usedYen)} 円は、荷姿のうち使う分だけを数えた金額です。`),
  );
}

function createPlanRecipeSection(plan: Plan) {
  const { light, waterCement, air } = planFactsOf(plan);
  const facts = createElement("dl", "report-facts");
  const pairs: [string, string][] = [
    ...(light ? [[`${light.symbol}:C比（かさ容積）`, light.ratio] as [string, string]] : []),
    ["水セメント比（有効水量）", waterCement],
    [light ? "目標空気量（気泡とすき間の合計）" : "目標空気量", air],
  ];
  pairs.forEach(([term, value]) => {
    const pair = createElement("div");
    pair.append(createElement("dt", "", term), createElement("dd", "", value));
    facts.append(pair);
  });
  return createReportSection(
    "この配合（1 m³）",
    facts,
    createReportTable(
      "1 m³ あたりの量",
      [
        { label: "材料", className: "name-cell" },
        { label: "量 (/m³)", className: "num" },
        { label: "質量 (kg)", className: "num" },
      ],
      // 桁は配合の一覧と同じ
      plan.units.map(({ material, kg }) => {
        const { value, unit } = planAmountOf(material, kg, plan.unitMixId);
        return [materialLabel(material), `${formatAmount(value, material, plan.unitMixId)} ${unit}`, formatSmall(kg)];
      }),
      "plan-table--narrow",
    ),
  );
}

// 根拠は、2 配合の間の配合にだけ出す
function createBasisSection(result: ProposalResult) {
  const { plan } = result;
  if (!plan.interpolated) return null;
  const [low, high] = planAnchors().map((anchor) => registeredPlan(anchor.mix, result.design.condition));
  if (!low || !high) return null;
  return createReportSection(
    "根拠",
    planParagraph(`P:C が ${planRangeText()} の間は、2 つの配合の値を直線で結んで計算します。この範囲の外の P:C は計算しません。`),
    createReportTable(
      "計算の元にした配合",
      [
        { label: "配合", className: "name-cell" },
        { label: `${CONDUCTIVITY_HEADING} (${CONDUCTIVITY_UNIT})`, className: "num" },
        { label: "圧縮強度 (N/mm²)", className: "num" },
      ],
      [low, plan, high].map((item) => [
        item === plan ? `${item.label}（今回）` : item.label,
        metricText("conductivity", item.conductivity),
        metricText("strength", item.strength),
      ]),
    ),
  );
}

// 提案の配合の、7 日と 28 日の強度
function planStrengthOf(plan: Plan, curingId: number) {
  if (!plan.interpolated) return null;
  return [7, 28].map((age) => ({ age, value: Number(required(planAt(plan.ratio, { curingId, age }), `提案の配合の ${age} 日`).strength) }));
}

function createMoreSection(sections: (Node | null | false | undefined)[]) {
  const details = createElement("details", "report-more");
  const body = createElement("div", "report");
  body.append(...compact(sections));
  details.append(createElement("summary", "", "詳しく見る（金額・1 m³ の配合・強度の図・ほかの配合との比較）"), body);
  return details;
}

// 主役は、使う材料と量
function createProposal(result: ProposalResult, previous: ProposalResult | null) {
  const { plan } = result;
  const total = batchTotalOf(result.design);
  const order = orderOf(plan, total);
  const target = targetOf(result.design);
  const { condition } = result.design;
  const report = createElement("div", "report report--mix");
  report.append(
    createSummary(...resultSentencesOf(result, order, total)),
    createPremiseRow(resultPremiseOf(result)),
    createWeighSection(result, order, total),
    createPropertyRow(result),
    createMoreSection([
      previous && createChangeSection(previous, result),
      createOrderCostSection(result, order, total),
      createPlanRecipeSection(plan),
      createStrengthSection(plan.mix, condition, target, planStrengthOf(plan, condition.curingId)),
      createBasisSection(result),
      createPositionSection(plan.mix, condition, target, plan.interpolated ? plan : null),
    ]),
  );
  return report;
}

/* ---------- 候補 ---------- */

// merit の列は、一番良い値を太字にする
type CandidateColumn = { key: ReportKey; label: string; unit: string; merit?: string };
const CANDIDATE_COLUMNS: CandidateColumn[] = [
  { key: "airDryGravity", label: "気乾比重", unit: "−" },
  { key: "strength", label: "4週強度", unit: "N/mm²", merit: "strength" },
  { key: "conductivity", label: CONDUCTIVITY_HEADING, unit: CONDUCTIVITY_UNIT, merit: "insulation" },
  { key: "cost", label: "材料費", unit: "円/m³", merit: "cost" },
];
const candidateTextOf = (plan: Plan, key: ReportKey) => (key === "cost" ? yenText(plan.cost) : metricText(key, plan[key]));

// 表の桁で同じ値はどれも一番（1 件なら太字なし）
const bestTextsOf = (list: Plan[]): Record<string, string> =>
  list.length < 2
    ? {}
    : Object.fromEntries(
        CANDIDATE_COLUMNS.flatMap(({ key, merit }) => (merit ? [[key, candidateTextOf(bestOf(list, meritOf(merit)), key)] as const] : [])),
      );

const CANDIDATE_ORDERS: Record<string, string> = {
  cost: "材料費の安い順",
  insulation: "熱伝導率の低い順",
  strength: "強度の高い順",
};

const searchKeyOf = () => JSON.stringify([targetOf(design), design.typeId, design.condition]);

// keep と同じ検索の候補は、選べるまま残す
const closeCandidates = (keep: string | null = null) => {
  if (candidateKey !== keep) candidateKey = null;
};

function dismissPending() {
  chatPending?.followUps?.remove();
  chatPending?.remove();
  setChatPending(null);
}

// 列名は上に 1 回だけ
function createCandidateHeader() {
  const header = createElement("div", "candidate-header");
  header.setAttribute("role", "row");
  header.append(
    createElement("span", "", "配合"),
    ...CANDIDATE_COLUMNS.map(({ label, unit }) => {
      const cell = createElement("span", "candidate-column");
      cell.append(label, createElement("br"), `(${unit})`);
      return cell;
    }),
  );
  [...header.children].forEach((cell) => cell.setAttribute("role", "columnheader"));
  return header;
}

// 候補の表の 1 行（選ぶのは入力欄の上のパネル）。plan は、その行の配合
type CandidateRow = HTMLElement & { plan?: Plan };
function createCandidate(plan: Plan, best: Record<string, string>, withType: boolean) {
  const row: CandidateRow = createElement("div", "candidate");
  row.setAttribute("role", "row");
  row.dataset.search = searchKeyOf();
  row.dataset.plan = planKeyOf(plan);
  row.plan = plan;
  const materials = planMaterialsOf(plan).replaceAll("パーライト", "").replaceAll("／", "・");
  const info = withType ? `${typeNameOf(plan.mix.mix_type_id)}・${materials}` : materials;
  const name = createElement("span", "candidate-label");
  name.append(createElement("span", "candidate-name", plan.label), createElement("span", "candidate-info", info));
  const values = CANDIDATE_COLUMNS.map(({ key }) => {
    const text = candidateTextOf(plan, key);
    // 熱伝導率の太字は、断熱の範囲だけ
    const isBest = text === best[key] && (key !== "conductivity" || isInsulating(plan));
    const cell = createElement("span", isBest ? "candidate-value is-best" : "candidate-value", text);
    if (isBest) cell.append(createElement("span", "visually-hidden", "（一番良い）"));
    return cell;
  });
  row.append(name, ...values);
  [...row.children].forEach((cell) => cell.setAttribute("role", "cell"));
  return row;
}

// 選んだ行に印を付ける
function markChosenCandidate(plan: Plan) {
  if (candidateKey === null) return;
  const key = planKeyOf(plan);
  [...document.querySelectorAll<HTMLElement>("#chat-log .candidate")].filter((row) => row.dataset.plan === key).pop()?.classList.add("is-chosen");
}

// 今の条件で出した表にある候補なら選ぶ（履歴の作り直し用）
function chooseListedCandidate(key: string) {
  const row = [...document.querySelectorAll<CandidateRow>("#chat-log .candidate")]
    .filter((item) => item.dataset.plan === key && item.dataset.search === candidateKey)
    .pop();
  if (!row || !row.plan) return false;
  choosePlan(row.plan);
  return true;
}

const FOLLOW_UP_HINT = "「もっと安く」「5 m³ にして」「熱伝導率 0.095 以下」のように書いてください。";

const namedCandidate = (text: string) => candidateShown.find((plan) => planNameOf(plan) === text || plan.label === text);

function openCandidatePanel(followUps: ChatPart) {
  const options = candidateShown.map((plan) => {
    const button = createPanelOption(plan.label, null, () => choosePlan(plan));
    button.dataset.plan = planKeyOf(plan);
    return button;
  });
  const other = createOtherOption("例: 5 m³ にして", FOLLOW_UP_HINT, (text) => {
    if (!namedCandidate(text) && !Object.keys(parseRequest(text)).length) return false;
    recordAction("other", text);
    handleFollowUpText(text);
    return true;
  });
  const panel: ChatPart = createChoicePanel("どの配合の結果を見ますか？", [...options, other]);
  panel.followUps = followUps;
  setChatPending(panel);
  showPanel(panel);
}

// 先頭の案内は 1 文
function candidateHeadlineOf(list: Plan[], feasible: Plan[], mode: string) {
  if (mode === "more") return "ほかの候補です。";
  if (CANDIDATE_ORDERS[mode]) return `${CANDIDATE_ORDERS[mode]}に ${list.length} 件を並べました。`;
  const types = typeIdsOf(feasible);
  let names = typeNameOf(required(types[0], "候補の種類"));
  if (types.length === 2) names = types.map(typeNameOf).join("と");
  if (types.length > 2) names = `${types.map(shortTypeNameOf).join("・")}のコンクリート`;
  return `${names}の候補は ${list.length} 件です。`;
}

function offerCandidateFollowUps(message: Element, feasible: Plan[]) {
  const follow = (label: string, onChoose: () => void): ChatChoice => ({ label, className: "chat-follow", onChoose });
  const choices: ChatChoice[] = [];
  if (feasible.length > 1) {
    if (feasible.some(isInsulating)) choices.push(follow("もっと断熱", () => showCandidates({ mode: "insulation" })));
    choices.push(
      follow("もっと安く", () => {
        design.wantsCost = true;
        showCandidates({ mode: "cost" });
      }),
      follow("もっと強く", () => showCandidates({ mode: "strength" })),
    );
  }
  if (listPoolOf(feasible).some((plan) => !candidateSeen.has(planKeyOf(plan)))) {
    choices.push(follow("ほかの候補を見る", () => showCandidates({ mode: "more" })));
  }
  choices.push(follow("条件を直す", askFix));
  const followUps = askButtons(message, choices, "chat-follow-ups");
  if (candidateKey === searchKeyOf()) openCandidatePanel(followUps);
  setChatTextHandler(handleFollowUpText);
  setChatRepeat(() => {
    offerCandidateFollowUps(addChatMessage("bot"), feasible);
    revealChatEnd();
  });
}

// mode は default・insulation・cost・strength・more
function showCandidates({ mode = "default" }: { mode?: string } = {}) {
  dismissPending();
  closeCandidates(searchKeyOf());
  renderTrail();
  const feasible = feasibleOf(design);
  if (!feasible.length) {
    showRelaxations();
    return;
  }
  let list: Plan[];
  if (mode === "more") {
    list = listPoolOf(feasible)
      .filter((plan) => !candidateSeen.has(planKeyOf(plan)))
      .slice(0, 3);
    if (!list.length) {
      const message = addChatMessage("bot", planParagraph("条件に合う候補は、これで全部です。条件を直すと、別の候補が出ます。"));
      offerCandidateFollowUps(message, feasible);
      revealChat(message);
      return;
    }
  } else {
    candidateSeen = new Set();
    list = mode === "default" ? representativesOf(feasible) : rankedOf(feasible, mode);
  }
  candidateShown = list;
  candidateKey = searchKeyOf();
  list.forEach((plan) => candidateSeen.add(planKeyOf(plan)));

  const rows = createElement("div", "candidates");
  rows.setAttribute("role", "table");
  rows.setAttribute("aria-label", "候補の比較");
  const best = bestTextsOf(list);
  const withType = typeIdsOf(list).length > 1;
  rows.append(createCandidateHeader(), ...list.map((plan) => createCandidate(plan, best, withType)));
  const without = DB.mixes.filter(
    (mix) => (design.typeId === null || mix.mix_type_id === design.typeId) && !reportValuesOf(mix, design.condition),
  );
  const answer = createElement("div", "candidate-answer");
  answer.append(
    ...compact([
      createSummary(candidateHeadlineOf(list, feasible, mode)),
      createPremiseRow(candidatePremiseOf(design)),
      rows,
      without.length > 0 &&
        createNote(`4週の値がない配合（${without.map(shortMixName).join("、")}）は、候補にありません。`),
      createNote(`熱伝導率は絶乾、平均温度 ${CONDUCTIVITY_TEMPERATURE}℃ の値です。材料費は税抜です。`),
    ]),
  );
  const message = addChatMessage("bot", answer);
  offerCandidateFollowUps(message, feasible);
  revealChat(message, "start");
  statusLine.textContent = `候補を ${list.length} 件表示しました。`;
}

function choosePlan(plan: Plan) {
  if (chatBusy) return;
  recordAction("candidate", planKeyOf(plan));
  setMode("sim", { resume: false });
  dismissPending();
  markChosenCandidate(plan);
  closeCandidates();
  addChatMessage("user", planNameOf(plan));
  design.pick = pickOf(plan);
  advance();
}

/* ---------- 画面に出す処理（SQL は実行しない） ---------- */

const materialIdsOf = (mixIds: number[]) =>
  [...new Set(mixIds.flatMap((id) => recipeOf(id).map((item) => item.material.id)))].sort((a, b) => a - b);

function amountStepsOf(mixIds: number[], title: string): [ProcessingStep, ProcessingStep] {
  const materialIds = materialIdsOf(mixIds);
  return [
    { title, ...chatQuery("unitAmounts", mixIds) },
    { title: "材料の荷姿と単価を調べる", ...chatQuery("packages", materialIds) },
  ];
}

function resultStepsOf(mixIds: number[]) {
  const [amounts, packages] = amountStepsOf(mixIds, "選んだ配合の単位量を調べる");
  return [amounts, { title: "練混ぜの記録から吸水分を調べる", ...chatQuery("absorbedWater", mixIds) }, packages];
}

// 式を計算し直すと表の量になる桁（有効数字 5 桁）
const calcNumber = (value: number) => value.toLocaleString("ja-JP", { maximumSignificantDigits: 5 });
const calcVolume = (m3: number) => `${calcNumber(m3)} m³`;

// 式は「名前<タブ>式」
function calcStepOf({ plan, design }: ProposalResult): ProcessingStep {
  const { spare, mixer } = design;
  const quantity = required(design.quantity, "作る量");
  const volume = required(quantityM3(quantity), "作る量（m³）");
  const total = batchTotalOf(design);
  const batches = batchCountOf(total, mixer);
  const times = calcNumber(total);
  const lines: [string, string][] = [];
  if (quantity.method === "area") {
    lines.push(["作る量", `${plainNumber(Number(quantity.area))} m² × ${plainNumber(Number(quantity.thickness) / 1000)} m = ${calcVolume(volume)}`]);
  }
  if (quantity.method === "specimens") {
    lines.push(["作る量", `${quantityText(quantity)} = ${calcVolume(volume)}`]);
  }
  lines.push(["練る量", `${calcVolume(volume)} × ${calcNumber(1 + spare / 100)}（割増 ${spare}%） = ${calcVolume(total)}`]);
  const exact = Math.abs((total * 1000) / mixer - batches) < PLAN_EPSILON;
  lines.push(["回数", `${(total * 1000).toLocaleString("ja-JP", { maximumFractionDigits: 1 })} L ÷ ${mixer} L → ${batches} 回${exact ? "" : "（切り上げ）"}`]);

  if (plan.interpolated) {
    const [low, high] = planEnds();
    const from = absorbedWaterOf(low.mix.id);
    const to = absorbedWaterOf(high.mix.id);
    lines.push(["1 m³ の量", `${shortMixName(low.mix)} と ${shortMixName(high.mix)} の比率を直線で結び、空気量と比重から求める`]);
    if (plan.absorbed !== null) {
      const share = (plan.ratio - low.ratio) / (high.ratio - low.ratio);
      lines.push(["吸水分", `${calcNumber(Number(from))} + (${calcNumber(Number(to))} − ${calcNumber(Number(from))}) × ${calcNumber(share)} = ${calcNumber(plan.absorbed)} kg/m³`]);
    }
  }

  const rows = orderOf(plan, total).rows;
  plan.units.forEach(({ material, kg }) => {
    const isWater = material.category === "水";
    const weighed = (isWater ? kg + (plan.absorbed ?? 0) : kg) * total;
    const result = planAmountText(material, weighed, plan.unitMixId);
    const unit = amountUnitOf(material, plan.unitMixId);
    let name = summaryNameOf(material, rows);
    if (isLightweight(material) && lightKindOf(material) === "ビーズ") name = "ビーズ";
    let formula = `${calcNumber(kg)} kg/m³ × ${times}`;
    if (isWater && (plan.absorbed ?? 0) > 0) formula = `(有効 ${calcNumber(kg)} + 吸水 ${calcNumber(Number(plan.absorbed))}) kg/m³ × ${times}`;
    if (unit === "L") formula += ` ÷ ${calcNumber(Number(material.bulk_density_kg_per_l))} kg/L`;
    if (unit === "ml") formula += ` ÷ 比重 ${calcNumber(Number(material.specific_gravity))} × 1,000`;
    lines.push([name, `${formula} = ${result}${isWater && plan.absorbed === null ? "（有効水量）" : ""}`]);
  });
  if (batches > 1) lines.push(["1 回の量", `全量 ÷ ${batches}`]);
  return { title: "量を計算する", code: lines.map((line) => line.join("\t")).join("\n") };
}

const anchorIds = () => PLAN.anchors.map((anchor) => anchor.mix_id);
// 2 配合の間の配合は、元の 2 配合から
const sourceIdsOf = (plans: Plan[]) =>
  [...new Set(plans.flatMap((plan) => (plan.interpolated ? anchorIds() : [plan.mix.id])))].sort((a, b) => a - b);

function candidateStepsOf(): ProcessingStep[] {
  const plans = listPoolOf(feasibleOf(design));
  return [
    { title: "4週の測定結果を調べる", ...chatQuery("candidates", design.condition, design.typeId) },
    ...amountStepsOf(plans.length ? sourceIdsOf(plans) : anchorIds(), "候補にする配合の単位量を調べる"),
  ];
}

async function searchCandidates(options?: { mode?: string }) {
  dismissPending();
  closeCandidates(searchKeyOf());
  const key = searchKeyOf();
  if (key !== searchedKey) {
    if (!(await showProcessing(candidateStepsOf()))) return;
    searchedKey = key;
  }
  showCandidates(options);
}

/* ---------- 結果 ---------- */

function offerResultFollowUps(message: Element) {
  const follow = (label: string, step: string): ChatChoice => ({ label, className: "chat-follow", onChoose: () => reask(step) });
  askButtons(
    message,
    [
      follow("作る量を変える", "quantity"),
      follow("ほかの候補を見る", "pick"),
      follow("割増を変える", "spare"),
      follow("ミキサーを変える", "mixer"),
      follow("別の配合を考える", "field"),
    ],
    "chat-follow-ups",
  );
  setChatTextHandler(handleFollowUpText);
  setChatRepeat(() => {
    const next = addChatMessage("bot");
    offerResultFollowUps(next);
    revealChat(next);
  });
}

// 配合・量・条件が変わったときだけ、変わる点を出す
const resultFactsOf = (result: ProposalResult) => JSON.stringify([planKeyOf(result.plan), batchTotalOf(result.design), result.design.condition]);

async function showResult(plan: Plan) {
  dismissPending();
  closeCandidates();
  const result: ProposalResult = { plan, design: structuredClone(design) };
  // 配合が同じならデータは調べ直さず、計算だけ出し直す
  const dataKey = JSON.stringify([design.pick, design.condition]);
  const calcKey = JSON.stringify([dataKey, design.quantity, design.spare, design.mixer]);
  const steps = [
    ...(dataKey === computedKey ? [] : resultStepsOf(sourceIdsOf([plan]))),
    ...(calcKey === calculatedKey ? [] : [calcStepOf(result)]),
  ];
  if (steps.length) {
    if (!(await showProcessing(steps))) return;
    computedKey = dataKey;
    calculatedKey = calcKey;
  }
  // 種類が違う配合は比べない
  const last = designLast;
  const comparable = last !== null && last.plan.mix.mix_type_id === plan.mix.mix_type_id;
  const previous = last && comparable && resultFactsOf(last) !== resultFactsOf(result) ? last : null;
  designLast = result;
  const message = addChatMessage("bot", createProposal(result, previous));
  offerResultFollowUps(message);
  if (completeDesign()) addChatDivider("設計が完了しました。このまま、結果について聞いたり直したりできます。");
  revealChat(message, "start");
  statusLine.textContent = "結果を表示しました。";
}

/* ---------- 質問 ---------- */

const QUANTITY_CHOICES: { label: string; sub?: string }[] = [
  { label: "供試体 φ100×200 を 6 本", sub: "試し練り" },
  { label: "1 m³" },
  { label: "30 m² を厚さ 100 mm", sub: "壁・床" },
];

const STEP_HINTS: Record<string, string> = {
  insulation: "「0.095」のように熱伝導率の数値を書くか、選んでください。",
  strength: "「1.2」のように圧縮強度の数値を書くか、選んでください。",
  quantity: "「5 m³」「20 m² を厚さ 50 mm」「供試体 6 本」のように書いてください。面積は、厚さも要ります。",
  spare: "「8」のように数値を書いてください。",
  mixer: "「100」のように数値を書いてください。",
};

// 上限は表示の桁で切り捨てる
const floorStrength = (value: number) => Math.floor(value * 100 + 1e-6) / 100;
const strengthLimitOf = (plans: Plan[]) => metricText("strength", floorStrength(Math.max(...plans.map((plan) => Number(plan.strength)))));
const conductivityWithin = (plans: Plan[], limit: number | null | undefined) =>
  plans.filter((plan) => limit === null || Number(plan.conductivity) <= Number(limit) + PLAN_EPSILON);

// 数値だけなら、聞いている項目の値
function readStepText(text: string, step: string | null): Found {
  const bare = text.normalize("NFKC").match(/^\s*(\d+(?:\.\d+)?)\s*(?:W\/mK|N\/mm2|%|L)?\s*(?:以下|以上)?\s*$/i);
  if (bare) {
    const value = Number(bare[1]);
    if (step === "insulation") return value > 0 ? { target: { conductivity: value } } : {};
    if (step === "strength") return value > 0 ? { target: { strength: value } } : {};
    if (step === "spare" || step === "mixer") return step === "spare" ? { spare: value } : { mixer: value };
  }
  return parseRequest(text);
}

// 読み取れたら続きの関数、読み取れなければ null
function stepTextAnswer(text: string, step: string | null) {
  const found = readStepText(text, step);
  if (!Object.keys(found).length || (found.mixer !== undefined && !(found.mixer > 0))) return null;
  // 量がそろわない書き方は受け付けない
  if (step === "quantity" && found.quantity && quantityM3(mergeFound(design, found).quantity) === null) return null;
  return () => applyFound(found);
}

const stepSettings = (step: string, other: string, note: string | null = null): ChoiceSettings => ({
  after: () => (note ? [createElement("p", "chat-question-note", note)] : []),
  onText: (text) => stepTextAnswer(text, step),
  other,
  hint: STEP_HINTS[step],
});

const fieldNamed = (name: string) => REPORT.fields.find((field) => field.name === name);

function chooseField(field: Field) {
  if (!field.ready) {
    resetPlan();
    const name = field.name === "その他" ? "ほかの分野" : field.name;
    addChatMessage("bot", planParagraph(`${name}は準備中です。今は、コンクリートだけ試せます。`));
    askField();
    return;
  }
  design.field = field.name;
  advance();
}

function askField() {
  askChoice<Field>(
    "どの分野の配合ですか？",
    REPORT.fields.map((field) => ({ label: field.name, sub: field.ready ? null : "準備中", value: field })),
    chooseField,
    {
      onText: (text) => {
        const found = parseRequest(text);
        return Object.keys(found).length ? () => startRequest(found) : null;
      },
      hint: "分野を選んでください。",
    },
  );
}

function askInsulation() {
  closeCandidates();
  const all = allPlansOf(design.condition, design.typeId);
  const options: ChoiceOption<Found>[] = PLAN.choices.insulation.map(({ label, conductivity }) => {
    const within = conductivityWithin(all, conductivity);
    const range = conductivity === null ? "熱伝導率は条件にしない" : `熱伝導率 ${conductivity} ${CONDUCTIVITY_UNIT} 以下`;
    const limit = within.length ? `圧縮強度は ${strengthLimitOf(within)} まで` : "合う配合がありません";
    return { label, sub: `${range}・${limit}`, value: { target: { conductivity } } };
  });
  const note = `熱伝導率は、平均温度 ${CONDUCTIVITY_TEMPERATURE}℃ の値です。`;
  askChoice("断熱性はどのくらい必要ですか？", options, applyFound, stepSettings("insulation", "熱伝導率の上限（例: 0.095）", note));
}

// 強度の選択肢は、断熱性で作れる範囲
function askStrength() {
  closeCandidates();
  const limit = design.target.conductivity;
  const within = conductivityWithin(allPlansOf(design.condition, design.typeId), limit);
  if (!within.length) {
    design.target.strength = null;
    searchCandidates();
    return;
  }
  const levels = PLAN.choices.insulation;
  const level =
    levels.find((item) => (limit === null ? item.conductivity === null : item.conductivity !== null && Number(limit) <= item.conductivity)) ??
    required(levels[levels.length - 1], "断熱の選択肢");
  const high = Math.max(...within.map((plan) => Number(plan.strength)));
  let values = level.strength.filter((value) => value <= high + PLAN_EPSILON);
  if (!values.length) values = [floorStrength(high)];
  const options: ChoiceOption<Found>[] = [
    ...values.map((value) => ({
      label: `${value} N/mm² 以上`,
      sub: `合う種類: ${typeIdsOf(within.filter((plan) => Number(plan.strength) >= value - PLAN_EPSILON))
        .map(shortTypeNameOf)
        .join("・")}`,
      value: { target: { strength: value } },
    })),
    { label: "指定しない", value: { target: { strength: null } } },
  ];
  const range = limit === null ? "断熱の条件がなければ" : `熱伝導率 ${limit} 以下なら`;
  askChoice(
    "圧縮強度はどのくらい必要ですか？",
    options,
    applyFound,
    stepSettings("strength", "圧縮強度の下限（例: 1.2）", `${range}、圧縮強度は ${strengthLimitOf(within)} N/mm² まで作れます。`),
  );
}

function askQuantity() {
  const areaQuantity = design.quantity?.method === "area" ? design.quantity : null;
  const area = areaQuantity?.area;
  const thickness = areaQuantity?.thickness;
  let note: string | null = null;
  if (area && !thickness) note = `面積は ${plainNumber(area)} m² と読み取りました。厚さも書いてください（例: 厚さ 100 mm）。`;
  if (thickness && !area) note = `厚さは ${plainNumber(thickness)} mm と読み取りました。面積も書いてください（例: 30 m²）。`;
  askChoice(
    "どのくらい作りますか？",
    QUANTITY_CHOICES.map(({ label, sub }) => ({ label, sub, value: parseRequest(label) })),
    applyFound,
    stepSettings("quantity", "例: 5 m³、20 m² を厚さ 50 mm", note),
  );
}

// 割増とミキサーは、結果の後に直す
function askAmount(step: "spare" | "mixer") {
  const spare = step === "spare";
  askChoice(
    spare ? "割増は何 % にしますか？" : "ミキサーは、1 回に何 L 練りますか？",
    PLAN.choices[step].map((value) => ({ label: spare ? `${value}%` : `${value} L`, value: spare ? { spare: value } : { mixer: value } })),
    applyFound,
    stepSettings(step, spare ? "数値（%）" : "数値（L）"),
  );
}

// 全部は満たせないときは、ゆるめる条件を選ぶ
function showRelaxations() {
  closeCandidates();
  const target = targetOf(design);
  const all = allPlansOf(design.condition, design.typeId);
  const options: ChoiceOption<Found | null>[] = relaxationsOf(all, target).map(({ key, value }) => {
    // 断熱の範囲を超えてゆるめるのは、断熱不要と同じ
    const noInsulation = key === "conductivity" && value > INSULATING_MAX;
    const relaxed = { ...target, [key]: noInsulation ? null : value };
    const fits = all.filter((plan) => meetsAllTargets(plan, relaxed));
    let label = `圧縮強度を ${metricText(key, value)} 以上に下げる`;
    if (key === "conductivity") label = noInsulation ? "断熱は不要にする" : `熱伝導率を ${metricText(key, value)} 以下にゆるめる`;
    const names = representativesOf(fits)
      .map((plan) => plan.label)
      .join("、");
    return { label, sub: `${typeIdsOf(fits).map(shortTypeNameOf).join("・")}: ${names}`, value: { target: relaxed } };
  });
  const relaxable = options.length > 0;
  options.push({ label: "条件を直す", value: null });
  const both = target.conductivity !== null && target.strength !== null;
  const reason = both ? `熱伝導率 ${target.conductivity} 以下と圧縮強度 ${target.strength} 以上は、両立しません。` : "";
  askChoice(relaxable ? "どれをゆるめますか？" : "条件を直しますか？", options, (value) => (value ? applyFound(value) : askFix()), {
    before: () => [createSummary("この条件を満たす配合は、今のデータにありません。", `${reason}${chatConditionLabel(design.condition)}の値で調べました。`)],
    onText: (text) => stepTextAnswer(text, null),
    hint: "「熱伝導率 0.10 以下」のように書くか、選んでください。",
  });
  statusLine.textContent = "条件を満たす配合はありません。";
}

/* ---------- 会話の流れ ---------- */

function resetPlan() {
  design = emptyDesign();
  designLast = null;
  candidateShown = [];
  candidateSeen = new Set();
  candidateKey = null;
  searchedKey = null;
  computedKey = null;
  calculatedKey = null;
  renderTrail();
}

// もう一度切り替えると、この案内は消える
function showResumeNote(text: string, offer: (message: Element) => void) {
  const message = addChatMessage("bot", planParagraph(text));
  message.classList.add("chat-resume");
  offer(message);
  revealChatEnd();
}

// 出し終えた候補は出し直さない
function resumeSimulation() {
  if (!design.field) {
    askField();
    return;
  }
  if (!design.pick && searchedKey === searchKeyOf() && candidateKey === searchKeyOf()) {
    const feasible = feasibleOf(design);
    showResumeNote("候補の続きです。配合を選ぶか、直したいところを書いてください。", (message) =>
      offerCandidateFollowUps(message, feasible),
    );
    return;
  }
  advance();
}

// 決まっていない最初の項目へ
function advance() {
  renderTrail();
  if (!design.field) {
    askField();
    return;
  }
  if (design.pick) {
    const plan = planOfPick(design.pick, design.condition);
    if (!plan) {
      design.pick = null;
      addChatMessage(
        "bot",
        planParagraph(`指定の配合は、この養生と材齢の値がないか、計算できる範囲（${planRangeText()}）の外で、登録もありません。`),
      );
      advance();
      return;
    }
    if (quantityM3(design.quantity) === null) askQuantity();
    else showResult(plan);
    return;
  }
  // 普通・高強度を指定したら、断熱性は聞かない
  if (design.target.conductivity === undefined && design.typeId !== null && design.typeId !== PLAN.type_id) {
    design.target.conductivity = null;
    renderTrail();
  }
  if (design.target.conductivity === undefined) askInsulation();
  else if (design.target.strength === undefined) askStrength();
  else searchCandidates();
}

// 答えを重ね、影響する後の項目だけ選び直す
function applyFound(found: Found) {
  if (found.otherField) {
    // 完了した設計は残し、別の分野は新しい会話で
    if (designDone) offerNewDesign({ text: found.otherField, found: { otherField: found.otherField } });
    else chooseField(required(fieldNamed(found.otherField), `分野「${found.otherField}」`));
    return;
  }
  const before = design.pick && planOfPick(design.pick, design.condition);
  const pick = pickFrom(found);
  design = mergeFound(design, found);
  design.field ??= required(REPORT.fields[0], "分野").name;
  const { curingId, age } = REPORT.default_condition;
  if ((found.curingId ?? curingId) !== curingId || (found.age ?? age) !== age) {
    addChatMessage("bot", planParagraph(`ガイドモードは、${GUIDE_CONDITION_TEXT}の値で比べます。`));
  }
  if (pick && "missing" in pick) addChatMessage("bot", planParagraph(`${pick.missing} は登録がありません。`));
  else if (pick) design.pick = pick;

  // 断熱性だけを直して合う配合がなくなったら、強度を聞き直す
  const onlyInsulation = found.target && Object.keys(found.target).join() === "conductivity";
  if (onlyInsulation && !pick && typeof design.target.strength === "number" && !feasibleOf(design).length) {
    design.target.strength = undefined;
  }
  // 選んだ配合が新しい条件に合えば使い続ける
  const changed = Boolean(found.target) || found.typeId !== undefined;
  if (changed && design.pick && !pick) {
    const plan = planOfPick(design.pick, design.condition);
    const fits =
      plan && meetsAllTargets(plan, targetOf(design)) && (design.typeId === null || plan.mix.mix_type_id === design.typeId);
    if (!fits) {
      design.pick = null;
      if (before) addChatMessage("bot", planParagraph(`選んでいた ${before.label} は、新しい条件に合いません。選び直してください。`));
    }
  }
  advance();
}

// 優先や「ほかの候補」だけなら、候補を出し直す
function showRanked(found: Found) {
  design.pick = null;
  design.target = targetOf(design);
  if (found.priority === "cost") design.wantsCost = true;
  renderTrail();
  searchCandidates({ mode: found.more ? "more" : found.priority });
}

// 分野を選ぶ前の一文。書いていない性能は条件にしない
function startRequest(found: Found) {
  resetPlan();
  if (found.otherField) {
    chooseField(required(fieldNamed(found.otherField), `分野「${found.otherField}」`));
    return;
  }
  design.field = required(REPORT.fields[0], "分野").name;
  if (found.target) design.target = { conductivity: null, strength: null };
  if (found.priority && !found.target && !pickFrom(found)) {
    design = mergeFound(design, found);
    showRanked(found);
    return;
  }
  applyFound(found);
}

function handleFollowUpText(text: string) {
  const repeat = chatRepeat;
  dismissPending();
  addChatMessage("user", text);
  const named = namedCandidate(text);
  if (named) {
    markChosenCandidate(named);
    closeCandidates();
    design.pick = pickOf(named);
    advance();
    return;
  }
  const found = parseRequest(text);
  const keys = Object.keys(found);
  if (!keys.length) {
    addChatMessage("bot", planParagraph(`読み取れませんでした。${FOLLOW_UP_HINT}`));
    repeat?.();
    return;
  }
  if (keys.every((key) => key === "priority" || key === "more")) showRanked(found);
  else applyFound(found);
}

/* ---------- 決めた内容（入力欄の上） ---------- */

const STEP_NAMES: Record<string, string> = {
  field: "分野",
  type: "種類の指定",
  insulation: "断熱性",
  strength: "圧縮強度",
  pick: "配合",
  quantity: "作る量",
};

function trailItemsOf() {
  const { field, typeId, target, pick, quantity, condition } = design;
  const items: [string, string][] = [];
  if (field) items.push(["field", field]);
  if (typeId !== null) items.push(["type", `${typeNameOf(typeId)}を指定`]);
  if (target.conductivity !== undefined) {
    items.push(["insulation", target.conductivity === null ? "断熱は条件なし" : `熱伝導率 ${target.conductivity} 以下`]);
  }
  if (target.strength !== undefined) {
    items.push(["strength", target.strength === null ? "強度は指定なし" : `圧縮強度 ${target.strength} 以上`]);
  }
  const plan = pick && planOfPick(pick, condition);
  if (plan) items.push(["pick", `${plan.label}（${shortTypeNameOf(plan.mix.mix_type_id)}）`]);
  if (quantityM3(quantity) !== null) items.push(["quantity", quantityText(quantity)]);
  return items;
}

function renderTrail() {
  const trail = find<HTMLElement>("#chat-trail");
  const items = trailItemsOf();
  trail.hidden = (chatMode !== "sim" && !designDone) || !items.length;
  trail.replaceChildren(
    ...items.map(([step, text]) => {
      const item = createElement("li");
      const button = createChatButton(text, "chat-trail__item", () => redo(step));
      button.title = `${STEP_NAMES[step]}を直す`;
      button.disabled = chatBusy;
      item.append(button);
      return item;
    }),
  );
  // 履歴の題は、決めた内容に合わせる
  syncHistory();
}

function reask(step: string) {
  // 分野を変えるのは、別の設計
  if (step === "field" && designDone) {
    offerNewDesign();
    return;
  }
  dismissPending();
  closeCandidates();
  if (step === "field") {
    resetPlan();
    askField();
  } else if (step === "type" || step === "pick") {
    if (step === "type") design.typeId = null;
    design.pick = null;
    advance();
  } else if (step === "insulation") askInsulation();
  else if (step === "strength") {
    if (design.target.conductivity === undefined) design.target.conductivity = null;
    askStrength();
  } else if (step === "quantity") askQuantity();
  else askAmount(step === "spare" ? "spare" : "mixer");
}

function redo(step: string) {
  if (chatBusy) return;
  recordAction("redo", step);
  dismissPending();
  addChatMessage("user", `${STEP_NAMES[step]}を直す`);
  reask(step);
}

function askFix() {
  const items = trailItemsOf().filter(([step]) => step !== "pick");
  ["insulation", "strength"].forEach((step) => {
    if (!items.some((item) => item[0] === step)) items.push([step, "未入力"]);
  });
  askChoice(
    "どこを直しますか？",
    items.map(([step, current]) => ({ value: step, label: required(STEP_NAMES[step], `直す項目「${step}」`), sub: `今は ${current}` })),
    reask,
    { onText: (text) => stepTextAnswer(text, null), hint: "直す項目を選んでください。" },
  );
}

export {
  design, planParagraph, planAmountText, yenText, summaryNameOf, createPlanRecipeSection, dismissPending,
  chooseListedCandidate, amountStepsOf, chooseField, resetPlan, resumeSimulation, applyFound, startRequest,
  handleFollowUpText, STEP_NAMES, renderTrail, redo,
};
