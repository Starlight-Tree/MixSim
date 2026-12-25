"use strict";

/* 共通の計算と部品、配合マスタ・材料マスタ・比較・相関グラフ、画面の切り替え */

import "./frame.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import { DB } from "./data.ts";
import { toggleMaximize, renderPropertyList } from "./wide-table.ts";
import { renderInsulationList, renderInsulationCompare, renderInsulationRelation } from "./insulation.ts";
import { openDetail, closeDetail } from "./detail.ts";
import { metricText, shortMixName } from "./report.ts";
import { renderReports, renderSimulate } from "./simulate.ts";
import { childElements, createElement, find, required } from "./dom.ts";
import { clipFitToRange, fitEquation, fitValueAt, linearFit } from "./fit.ts";
import type { LinearFit } from "./fit.ts";
import type {
  Cell, Column, Company, Curing, Material, MaterialPackage, Measure, MeasureKey, Mix, MixType, Property, RecipeItem,
  Result, ScreenState, SpecItem, Specimen, TestMethod,
} from "./types.ts";

const SECTION_TITLES: Record<string, string> = {
  simulate: "チャット",
  mixes: "配合マスタ",
  materials: "材料マスタ",
  properties: "物性データ",
};

const LEADS: Record<string, { heading: string; text: string }> = {
  compare: {
    heading: "配合による性能の違い",
    text: "比重と圧縮強度が大きい配合ほど、熱伝導率も大きくなっています。熱伝導率が小さいほど、断熱性能は高くなります。",
  },
  relation: {
    heading: "比重と、強度・熱伝導率の関係",
    text: "点は、選んだ養生・材齢での配合ごとの値です。熱伝導率が小さい（下にある）ほど、断熱性能は高くなります。",
  },
};

// 材料マスタのタブと、出す材料の種類。タブ名は、ほかの材料にも使える役割の名前
const MATERIAL_TABS: Record<string, (category: string) => boolean> = {
  "materials-binder": (category) => ["結合材", "セメント"].includes(category),
  "materials-filler": (category) => category === "充填材" || category.endsWith("骨材"),
  "materials-liquid": (category) => ["液体", "添加剤", "水", "混和剤"].includes(category),
};

// どのタブにも当てはまらない種類は「その他」
const isOtherCategory = (category: string) => !Object.values(MATERIAL_TABS).some((matches) => matches(category));
const matchesMaterialTab = (tab: string, category: string) =>
  tab === "materials-other" ? isOtherCategory(category) : required(MATERIAL_TABS[tab], `材料のタブ「${tab}」`)(category);

// 材料マスタの 3 タブは同じ画面。物性データは、分野が保温材なら保温材の画面
const PROPERTY_TABS = ["property-list", "compare", "relation"];
const viewOf = (tab: string) => {
  if (tab.startsWith("materials-")) return "materials";
  return PROPERTY_TABS.includes(tab) && state.domain === DB.insulation.domain_id ? `insulation-${tab}` : tab;
};

// 熱伝導率には、測定の平均温度を添える
const CONDUCTIVITY_UNIT = "W/(m·K)";
const CONDUCTIVITY_TEMPERATURE = DB.conductivity_temperature;
const CONDUCTIVITY_HEADING = `熱伝導率 ${CONDUCTIVITY_TEMPERATURE}℃`;

// 表とグラフは、決めた測定方法（と含水状態）の値だけを使う
const MEASURES: Measure[] = [
  { key: "gravity", method: "質量と寸法の測定", property: "比重", moisture: "絶乾", label: "比重", unit: "水=1", digits: 3 },
  { key: "strength", method: "圧縮試験", property: "圧縮強度", moisture: null, label: "圧縮強度", unit: "N/mm²", digits: 1 },
  { key: "conductivity", method: "熱流計法", property: "熱伝導率", moisture: "絶乾", label: CONDUCTIVITY_HEADING, unit: CONDUCTIVITY_UNIT, digits: 3 },
];

// 相関グラフの縦軸。横軸はどちらも比重
type ChartConfig = {
  id: string;
  measure: MeasureKey;
  step: number;
  fromZero: boolean;
  tickDigits: number;
  // 値が below 以下のときは、目盛りを細かくする
  fine?: { below: number; step: number; tickDigits: number };
};
const CHARTS: ChartConfig[] = [
  { id: "chart-strength", measure: "strength", step: 5, fromZero: true, tickDigits: 0, fine: { below: 8, step: 1, tickDigits: 0 } },
  { id: "chart-conductivity", measure: "conductivity", step: 0.1, fromZero: false, tickDigits: 1 },
];

const X_STEP = 0.1;
const CHART_HEIGHT = 280;
const HIT_RADIUS = 24;
const SVG_NS = "http://www.w3.org/2000/svg";
const SCREEN_KEY = "mixsim-screen";

/* ---------- データの結合 ---------- */

const byId = <Row extends { id: number }>(rows: readonly Row[]) => new Map(rows.map((row): [number, Row] => [row.id, row]));
const COMPANIES = byId<Company>(DB.companies);
const MATERIALS = byId<Material>(DB.materials);
const MIXES = byId<Mix>(DB.mixes);
const MIX_TYPES = byId<MixType>(DB.mix_types);
const BATCHES = byId(DB.batches);
const SPECIMENS = byId<Specimen>(DB.specimens);
const CURINGS = byId<Curing>(DB.curing_conditions);
const PROPERTIES = byId<Property>(DB.properties);
const METHODS = byId<TestMethod>(DB.test_methods);
const SPEC_ITEMS = byId<SpecItem>(DB.spec_items);

const companyName = (id: number | null) => (id === null ? "—" : required(COMPANIES.get(id), `会社 ${id}`).name);
// 同名の材料（製造会社違い）は、会社名を添える
const materialLabel = (material: Material) =>
  material.manufacturer_id !== null && DB.materials.filter((item) => item.name === material.name).length > 1
    ? `${material.name}（${companyName(material.manufacturer_id)}）`
    : material.name;

const typeNameOf = (typeId: number) => required(MIX_TYPES.get(typeId), `配合の種類 ${typeId}`).name;
// 「断熱」「普通」「高強度」
const shortTypeNameOf = (typeId: number) => typeNameOf(typeId).replace(/コンクリート$/, "");
const mixTypeName = (mix: { mix_type_id: number }) => typeNameOf(mix.mix_type_id);

// 測定結果に、配合・養生・項目をつなぐ
const MEASUREMENTS = DB.test_results.map((row) => {
  const specimen = required(SPECIMENS.get(row.specimen_id), `供試体 ${row.specimen_id}`);
  return {
    ...row,
    mix_id: required(BATCHES.get(specimen.batch_id), `バッチ ${specimen.batch_id}`).mix_id,
    curing_condition_id: specimen.curing_condition_id,
    property_id: required(METHODS.get(row.test_method_id), `試験方法 ${row.test_method_id}`).property_id,
  };
});
type Measurement = (typeof MEASUREMENTS)[number];

const AGES = [...new Set(MEASUREMENTS.map((row) => row.age_days))].sort((a, b) => a - b);
// 測定結果のある養生
const MEASURED_CURINGS = DB.curing_conditions.filter((curing) =>
  MEASUREMENTS.some((row) => row.curing_condition_id === curing.id),
);

const stepsOf = (curingId: number) => DB.curing_steps.filter((step) => step.curing_condition_id === curingId);
// 養生の短い名前
const curingLabel = (curing: Curing) => stepsOf(curing.id).map((step) => step.method).join("→");

const measureOf = (key: MeasureKey) => required(MEASURES.find((measure) => measure.key === key), `測定の項目「${key}」`);
const round3 = (value: number) => Math.round(value * 1000) / 1000;
const average = (rows: { value: number }[]) => (rows.length ? round3(rows.reduce((sum, row) => sum + row.value, 0) / rows.length) : null);

// 配合・養生・材齢ごとに 1 行
function buildResults() {
  const groups = new Map<string, Measurement[]>();
  MEASUREMENTS.forEach((row) => {
    const key = `${row.mix_id}|${row.curing_condition_id}|${row.age_days}`;
    if (!groups.has(key)) groups.set(key, []);
    required(groups.get(key), "測定の組").push(row);
  });

  return [...groups.values()]
    .map((rows) => {
      const first = required(rows[0], "測定の行");
      // 測定値の項目（gravity など）は、この後で足す
      const result = {
        mix: required(MIXES.get(first.mix_id), `配合 ${first.mix_id}`),
        curing: required(CURINGS.get(first.curing_condition_id), `養生 ${first.curing_condition_id}`),
        age: first.age_days,
        counts: {},
        states: {},
      } as Result;
      MEASURES.forEach((measure) => {
        const used = rows.filter(
          (row) =>
            required(PROPERTIES.get(row.property_id), `物性 ${row.property_id}`).name === measure.property &&
            required(METHODS.get(row.test_method_id), `試験方法 ${row.test_method_id}`).name === measure.method &&
            (measure.moisture === null || row.moisture_state === measure.moisture),
        );
        result[measure.key] = average(used);
        result.counts[measure.key] = used.length;
        result.states[measure.key] = [...new Set(used.map((row) => row.moisture_state))].join("・");
      });
      return result;
    })
    .sort((a, b) => a.mix.id - b.mix.id || a.curing.id - b.curing.id || a.age - b.age);
}

const RESULTS = buildResults();
// 比較の棒の基準は、同じ種類の全条件の最大値
const maximumOf = (typeId: number, key: MeasureKey) =>
  Math.max(...RESULTS.filter((result) => result.mix.mix_type_id === typeId).map((result) => result[key] ?? 0));

const recipeOf = (mixId: number): RecipeItem[] =>
  DB.mix_materials
    .filter((row) => row.mix_id === mixId)
    .sort((a, b) => a.material_id - b.material_id)
    .map((row) => ({ material: required(MATERIALS.get(row.material_id), `材料 ${row.material_id}`), ratio: row.ratio }));

// ビュー mix_unit_amounts の値
const unitAmountOf = (mixId: number, materialId: number) =>
  DB.mix_unit_amounts.find((row) => row.mix_id === mixId && row.material_id === materialId)?.unit_kg_per_m3 ?? null;

// 1 m³ の材料ごとの量（配合表の順）
const unitsOf = (mixId: number) =>
  recipeOf(mixId)
    .sort((a, b) => byColumnOrder(a.material, b.material))
    .map(({ material }) => ({ material, kg: unitAmountOf(mixId, material.id) }));

const usedMixesOf = (material: Material) => DB.mixes.filter((mix) => recipeOf(mix.id).some((item) => item.material.id === material.id));

// 気乾の含水率（材齢 28 日の測定）
const airDryMoistureOf = (mixId: number, curingId: number) =>
  DB.air_dry_moisture.find((item) => item.mix_id === mixId && item.curing_condition_id === curingId)?.moisture_pct ?? null;
// 気乾比重は、絶乾比重と含水率からの計算値
const airDryGravityOf = (dryGravity: number | null, moisture: number | null) =>
  dryGravity === null || moisture === null ? null : dryGravity * (1 + moisture / 100);

// 元の配合と比率が違う材料。片方にしかない側は null
function differenceOf(mix: Mix) {
  if (mix.base_mix_id === null) return [];
  const own = new Map(recipeOf(mix.id).map((item) => [item.material.id, item.ratio]));
  const base = new Map(recipeOf(mix.base_mix_id).map((item) => [item.material.id, item.ratio]));
  return [...new Set([...base.keys(), ...own.keys()])]
    .sort((a, b) => a - b)
    .filter((id) => base.get(id) !== own.get(id))
    .map((id) => ({ material: required(MATERIALS.get(id), `材料 ${id}`), from: base.get(id) ?? null, to: own.get(id) ?? null }));
}

/* ---------- 単価と材料費 ---------- */

// ビュー package_kg_prices の値
const kgPriceOf = (packageId: number) => DB.package_kg_prices.find((row) => row.package_id === packageId)?.yen_per_kg ?? null;

const packagesOf = (materialId: number) => DB.material_packages.filter((row) => row.material_id === materialId);

// 荷姿と仕入先の組（CHAT_SQL.packages の DISTINCT ON と同じ列と順）
const PACKAGE_KEY_COLUMNS = ["material_id", "supplier_id", "package_type", "content_amount", "content_unit"] as const;

// 組ごとに、price_date がいちばん新しい行
function latestPricesOf(rows: MaterialPackage[]) {
  const latest = new Map<string, MaterialPackage>();
  rows.forEach((row) => {
    const key = PACKAGE_KEY_COLUMNS.map((column) => row[column]).join("|");
    const current = latest.get(key);
    if (!current || current.price_date < row.price_date) latest.set(key, row);
  });
  return [...latest.values()];
}

// 荷姿と仕入先の組ごとの最新の単価を、kg 単価の安い順に
function priceOptions(materialId: number) {
  return latestPricesOf(packagesOf(materialId))
    .filter((row) => kgPriceOf(row.id) !== null)
    .sort((a, b) => (kgPriceOf(a.id) ?? 0) - (kgPriceOf(b.id) ?? 0));
}

// 最安の kg 単価（出せなければ null）
const lowestKgPriceOf = (material: Material) => {
  const cheapest = priceOptions(material.id)[0];
  return cheapest ? kgPriceOf(cheapest.id) : null;
};

// 最安の kg 単価で計算した 1 m³ の材料費。単価のない材料は含めない。量に空欄があれば null
const costPerM3Of = (units: { material: Material; kg: number | null }[]) =>
  units.some(({ kg }) => kg === null)
    ? null
    : Math.round(units.reduce((sum, { material, kg }) => sum + (kg ?? 0) * (lowestKgPriceOf(material) ?? 0), 0));

// 材料費に使う荷姿（未選択なら最安）
function chosenPackage(materialId: number) {
  const options = priceOptions(materialId);
  return options.find((row) => row.id === state.packageChoice[materialId]) ?? options[0] ?? null;
}

// 1 m³ の材料費。含められない材料は、理由を添えて missing に返す
function costOf(mixId: number) {
  let total = 0;
  const missing: string[] = [];
  for (const { material } of recipeOf(mixId)) {
    const amount = unitAmountOf(mixId, material.id);
    if (amount === null) return { total: null, missing };
    const chosen = chosenPackage(material.id);
    if (chosen) total += amount * (kgPriceOf(chosen.id) ?? 0);
    else missing.push(`${materialLabel(material)}は${packagesOf(material.id).length ? "kg に換算できない" : "単価がない"}`);
  }
  return { total: Math.round(total), missing };
}

// 色は種類の中の順で固定し、4 つ目からは薄い色
const mixColor = (mix: Mix) => {
  const index = DB.mixes.filter((item) => item.mix_type_id === mix.mix_type_id).findIndex((item) => item.id === mix.id);
  return index < 3 ? `var(--series-${index + 1})` : "var(--muted)";
};
// 圧縮強度は、値の大きさで桁を変える
const formatValue = (value: number | null, key: MeasureKey) => {
  if (value === null) return "—";
  return key === "strength" ? metricText(key, value) : value.toFixed(measureOf(key).digits);
};
const formatYen = (value: number | null) => (value === null ? "—" : value.toLocaleString("ja-JP"));
const formatKgPrice = (value: number | null) =>
  value === null ? "—" : value.toLocaleString("ja-JP", { minimumFractionDigits: 1, maximumFractionDigits: 1 });

/* ---------- 画面の状態 ---------- */

const FIRST_DOMAIN = required(DB.mix_domains[0], "物性データの分野");

const state: ScreenState = {
  section: "mixes",
  // 分類ごとに開いているタブ
  tab: { simulate: "simulate", mixes: "mix-list", materials: "materials-binder", properties: "property-list" },
  // 物性データの分野（mix_domains の id）
  domain: FIRST_DOMAIN.id,
  // 保温材の比較とグラフの種類
  insulationType: required(DB.insulation.types[0], "保温材の種類").id,
  // 比較とグラフの種類（mix_types の id）
  propertyType: String(required(RESULTS[0], "測定結果").mix.mix_type_id),
  curing: String(required(MEASURED_CURINGS[0], "測定のある養生").id),
  age: String(required(AGES[AGES.length - 1], "材齢")),
  // 詳細の小窓の対象 { type, id }（閉じていれば null）
  detail: null,
  // 材料の id → 選んだ荷姿の id
  packageChoice: {},
  // 表の id → { key, direction }
  sort: {},
  // 閉じている種類（"画面:種類の id"）
  closedGroups: new Set(),
};

const sectionButtons = document.querySelectorAll<HTMLElement>(".app-rail [data-section]");
const tabLists = document.querySelectorAll<HTMLElement>('[role="tablist"]');
const tabs = document.querySelectorAll<HTMLElement>("[data-tab]");
const views = document.querySelectorAll<HTMLElement>("[data-view]");
const tabPanel = find<HTMLElement>("#tab-panel");
const statusLine = find<HTMLElement>("#status");

const currentTab = () => required(state.tab[state.section], `分類「${state.section}」のタブ`);
// タブの帯（分類ごと）の名前
const groupOf = (tab: HTMLElement) => required(tab.parentElement?.dataset.group, "タブの帯の名前");

/* ---------- 共通の部品 ---------- */

function createSvg<Tag extends keyof SVGElementTagNameMap>(tag: Tag, attributes: Record<string, string | number> = {}, text?: string) {
  const element = document.createElementNS(SVG_NS, tag);
  Object.entries(attributes).forEach(([key, value]) => element.setAttribute(key, String(value)));
  if (text !== undefined) element.textContent = text;
  return element;
}

// 20×20 の座標の線アイコン
function createIcon(size: number, d: string) {
  const icon = createSvg("svg", {
    width: size,
    height: size,
    viewBox: "0 0 20 20",
    fill: "none",
    stroke: "currentColor",
    "stroke-width": 1.6,
    "stroke-linecap": "round",
    "stroke-linejoin": "round",
    "aria-hidden": "true",
  });
  icon.append(createSvg("path", { d }));
  return icon;
}

// columns は { label, className, sortKey, sortValue }、rows はセルの並び。最初の列は行の見出し
function fillTable<Item>(table: HTMLTableElement, columns: Column<Item>[], rows: Cell[][]) {
  table.replaceChildren(createTableHead(table, columns), createTableBody(columns, rows));
}

function createTableHead(table: HTMLTableElement, columns: Column[]) {
  const head = createElement("tr");
  columns.forEach((column) => {
    const cell = createElement("th", column.className);
    cell.scope = "col";
    cell.append(column.sortKey ? createSortButton(cell, table.id, column) : column.label);
    head.append(cell);
  });
  const thead = createElement("thead");
  thead.append(head);
  return thead;
}

function createTableBody(columns: { className?: string }[], rows: Cell[][]) {
  const body = createElement("tbody");
  rows.forEach((cells) => {
    const row = createElement("tr");
    cells.forEach((content, index) => {
      const cell = createElement(index === 0 ? "th" : "td", required(columns[index], `${index + 1} 列目`).className);
      if (index === 0) cell.scope = "row";
      cell.append(content);
      row.append(cell);
    });
    body.append(row);
  });
  return body;
}

function createSortButton(cell: HTMLElement, tableId: string, column: Column) {
  // 押せる範囲は見出しのセル全体（style.css）
  cell.classList.add("is-sortable");
  const button = createElement("button", "sort-button");
  button.type = "button";
  button.dataset.sort = `${tableId}:${column.sortKey}`;
  const label = createElement("span", "sort-label", column.label);
  button.append(label);
  const sorted = state.sort[tableId];
  if (sorted && sorted.key === column.sortKey) {
    cell.setAttribute("aria-sort", sorted.direction);
    const arrow = createElement("span", "sort-arrow", sorted.direction === "ascending" ? "↑" : "↓");
    arrow.setAttribute("aria-hidden", "true");
    label.append(arrow);
  }
  return button;
}

// 値のない行は常に後ろ。同じ値は元の順
function sortItems<Item>(tableId: string, columns: Column<Item>[], items: Item[]) {
  const sorted = state.sort[tableId];
  const sortValue = sorted && columns.find((item) => item.sortKey === sorted.key)?.sortValue;
  if (!sorted || !sortValue) return items;
  const sign = sorted.direction === "ascending" ? 1 : -1;
  return [...items].sort((a, b) => {
    const x = sortValue(a);
    const y = sortValue(b);
    if (x === null || y === null) return Number(x === null) - Number(y === null);
    return sign * (typeof x === "string" ? x.localeCompare(String(y), "ja", { numeric: true }) : x - Number(y));
  });
}

// 昇順 → 降順 → 元の順
function cycleSort(key: string) {
  const [tableId = "", sortKey = ""] = key.split(":");
  const sorted = state.sort[tableId];
  if (sorted?.key !== sortKey) state.sort[tableId] = { key: sortKey, direction: "ascending" };
  else if (sorted.direction === "ascending") state.sort[tableId] = { key: sortKey, direction: "descending" };
  else delete state.sort[tableId];
  drawView(viewOf(currentTab()));
  // 作り直した見出しにフォーカスを戻す
  tabPanel.querySelector<HTMLElement>(`.sort-button[data-sort="${key}"]`)?.focus();
}

// 詳細の小窓を開くボタン（クリックは tabPanel でまとめて受ける）
function createOpener(type: string, id: number, content: Cell) {
  const button = createElement("button", "row-opener");
  button.type = "button";
  button.dataset.detail = `${type}:${id}`;
  button.setAttribute("aria-haspopup", "dialog");
  button.append(content);
  return button;
}

// 末尾の（50倍）などは、途中で折り返さない
function keepNoteTogether(name: string) {
  const match = name.match(/^(.+?)(（[^（）]*）)$/);
  if (!match) return name;
  const wrap = createElement("span");
  wrap.append(match[1] ?? "", createElement("span", "keep-together", match[2]));
  return wrap;
}

function markSelectedRow() {
  const key = state.detail ? `${state.detail.type}:${state.detail.id}` : "";
  tabPanel.querySelectorAll<HTMLElement>(".row-opener").forEach((button) => {
    const row = required(button.closest("tr"), "一覧の行");
    row.classList.add("is-clickable");
    row.classList.toggle("is-selected", button.dataset.detail === key);
  });
}

function createBar(text: string, ratio: number) {
  const wrap = createElement("span", "score");
  wrap.append(createElement("span", "score-value", text));
  const track = createElement("span", "score-track");
  track.setAttribute("aria-hidden", "true");
  const bar = createElement("span", "score-bar");
  bar.style.width = `${Math.max(0, Math.min(1, ratio)) * 100}%`;
  track.append(bar);
  wrap.append(track);
  return wrap;
}

function createDotName(name: Cell, color: string) {
  const wrap = createElement("span", "mix-name");
  const dot = createElement("span", "key-dot");
  dot.style.background = color;
  dot.setAttribute("aria-hidden", "true");
  wrap.append(dot, name);
  return wrap;
}

const createMixName = (mix: Mix) => createDotName(mix.name, mixColor(mix));

// 切り替えのボタンで選ぶ値の名前（state の項目）
const CHOICE_NAMES = ["propertyType", "curing", "age", "insulationType"] as const;
type ChoiceName = (typeof CHOICE_NAMES)[number];
const choiceNameOf = (name: string | undefined) => required(CHOICE_NAMES.find((choice) => choice === name), `切り替えの名前「${name}」`);

// 切り替えのボタンは 1 回だけ作り、後は選択だけを直す（フォーカスを保つ）
function renderChoices(name: ChoiceName, options: { value: string; label: string }[]) {
  document.querySelectorAll<HTMLElement>(`[data-choices="${name}"]`).forEach((container) => {
    if (!container.children.length) {
      options.forEach(({ value, label }) => {
        const button = createElement("button", "period-button", label);
        button.type = "button";
        button.dataset.value = value;
        container.append(button);
      });
    }
    childElements(container).forEach((button) => {
      button.setAttribute("aria-pressed", String(button.dataset.value === state[name]));
    });
  });
}

const curingOptions = () =>
  MEASURED_CURINGS.map((curing) => ({ value: String(curing.id), label: curingLabel(curing) }));
const ageOptions = () => AGES.map((age) => ({ value: String(age), label: `${age} 日` }));
// 測定の記録がある種類
const typeOptions = () =>
  DB.mix_types
    .filter((type) => RESULTS.some((result) => result.mix.mix_type_id === type.id))
    .map((type) => ({ value: String(type.id), label: shortTypeNameOf(type.id) }));
// 配合マスタの順
const resultsOfType = () =>
  RESULTS.filter((result) => String(result.mix.mix_type_id) === state.propertyType).sort(
    (a, b) => mixOrderOf(a.mix) - mixOrderOf(b.mix) || a.curing.id - b.curing.id || a.age - b.age,
  );

// 選んだ養生・材齢の結果（配合ごとに 1 つ）
const resultsOfCondition = () =>
  resultsOfType().filter((result) => String(result.curing.id) === state.curing && String(result.age) === state.age);

/* ---------- 配合マスタ ---------- */

function createMixCell(mix: Mix) {
  const wrap = createElement("span", "mix-cell");
  const name = createElement("span", "mix-cell-name");
  name.append(createOpener("mix", mix.id, mix.name));
  wrap.append(name);
  if (mix.description) wrap.append(createElement("span", "mix-cell-sub", mix.description));
  return wrap;
}

// 0.1 未満は 3 桁（2 桁では丸まる）
const formatDensity = (value: number) => value.toFixed(value < 0.1 ? 3 : 2);

// 材料の並び（配合表と同じく混和剤が最後）。ここにない種類は混和剤の前
const COLUMN_CATEGORIES = ["軽量骨材", "結合材", "セメント", "水", "液体", "細骨材", "粗骨材", "充填材", "混和剤", "添加剤"];
const categoryRank = (category: string) => {
  const index = COLUMN_CATEGORIES.indexOf(category);
  return index === -1 ? COLUMN_CATEGORIES.indexOf("混和剤") - 0.5 : index;
};
const byColumnOrder = (a: Material, b: Material) => categoryRank(a.category) - categoryRank(b.category) || a.id - b.id;

const materialsOfMixes = (mixes: Mix[]) =>
  [...new Set(mixes.flatMap((mix) => recipeOf(mix.id).map((item) => item.material)))].sort(byColumnOrder);

// 使っていない材料は null
const ratioOf = (mixId: number, materialId: number) => recipeOf(mixId).find((item) => item.material.id === materialId)?.ratio ?? null;

// 一覧では、セメントと軽量骨材（パーライト・ビーズ）は 1 列ずつにまとめる
const isCement = (material: Material) => material.category === "セメント";
const isLightweight = (material: Material) => material.category === "軽量骨材";

// 量の単位: 軽量骨材はかさ容積 L、軽量骨材の配合の AE剤は ml、ほかは kg
const amountUnitOf = (material: Material, mixId: number) => {
  if (isLightweight(material)) return "L";
  return material.name === "AE剤" && recipeOf(mixId).some((item) => isLightweight(item.material)) ? "ml" : "kg";
};
// kg を量の単位の値にする。L は単位容積質量、ml は比重から（値の空欄は、呼ぶ側で確かめる）
const amountFromKg = (kg: number, material: Material, unit: string) => {
  if (unit === "L") return kg / Number(material.bulk_density_kg_per_l);
  return unit === "ml" ? (kg / Number(material.specific_gravity)) * 1000 : kg;
};
const batchAmountOf = (mixId: number, material: Material) => {
  const kg = unitAmountOf(mixId, material.id);
  const unit = amountUnitOf(material, mixId);
  const blank =
    (unit === "L" && material.bulk_density_kg_per_l === null) || (unit === "ml" && material.specific_gravity === null);
  return kg === null || blank ? null : amountFromKg(kg, material, unit);
};
// kg の混和剤と添加剤だけ小数 2 桁
const formatAmount = (value: number | null, material: Material, mixId: number) => {
  if (value === null) return "—";
  const digits = amountUnitOf(material, mixId) === "kg" && ["混和剤", "添加剤"].includes(material.category) ? 2 : 0;
  return value.toLocaleString("ja-JP", { minimumFractionDigits: digits, maximumFractionDigits: digits });
};

// 軽量骨材の名前の末尾の（50倍）などと、それを除いた名前
const lightNoteOf = (material: Material) => material.name.match(/（([^（）]*)）$/)?.[1] ?? "";
const baseNameOf = (material: Material) => material.name.replace(/（[^（）]*）$/, "");

// 「主材料」の列の名前
const shortNameOf = (material: Material) => {
  if (isCement(material)) return material.name.replace(/ポルトランドセメント$/, "セメント");
  // 末尾が発泡倍率なら「50倍発泡ビーズ」
  const note = lightNoteOf(material);
  return note.endsWith("倍") ? `${note}発泡ビーズ` : material.name;
};

// 軽量骨材とセメントを 2 行に分ける
function materialsUsedOf(mix: Mix) {
  const items = [...recipeOf(mix.id)].sort((a, b) => a.material.id - b.material.id);
  const namesOf = (matches: (material: Material) => boolean) =>
    items
      .filter((item) => matches(item.material))
      .map((item) => shortNameOf(item.material))
      .join("・");
  return [namesOf(isLightweight), namesOf(isCement)].filter(Boolean).join("\n");
}

// 軽量骨材の呼び名（真珠岩と黒曜石は「パーライト」）
const LIGHT_KINDS = ["パーライト", "ビーズ"];
const lightKindOf = (material: Material) => LIGHT_KINDS.find((word) => baseNameOf(material).endsWith(word)) ?? materialLabel(material);

// 量の列: セメントと AE の混和剤は 1 列、軽量骨材は呼び名ごと、ほかは材料ごと。細・粗骨材の見出しはかっこの中の名前
type AmountColumn = { key: string; label: string; materials: Material[] };
function amountColumnsOf(materials: Material[]) {
  const columns = new Map<string, AmountColumn>();
  materials.forEach((material) => {
    const [key, label]: [string, string] = isCement(material)
      ? ["cement", "セメント"]
      : isLightweight(material)
        ? [`light-${lightKindOf(material)}`, lightKindOf(material)]
        : material.category === "混和剤" && material.name.includes("AE")
          ? ["ae", "AE剤"]
          : [`material-${material.id}`, materialLabel(material).replace(/^[細粗]骨材（([^（）]*)）/, "$1").replace("（", "\n(").replace("）", ")")];
    if (!columns.has(key)) columns.set(key, { key, label, materials: [] });
    required(columns.get(key), "量の列").materials.push(material);
  });
  return [...columns.values()];
}

// P:C・B:C のかさ容積比（C が 1）。セメントは 25 kg = 16.6 L
const LIGHT_SYMBOLS: Record<string, string> = { パーライト: "P", ビーズ: "B" };
const CEMENT_L_PER_KG = 16.6 / 25;
// items は { material, ratio } の一覧。軽量骨材かセメントがないか、軽量骨材の単位容積質量がなければ null
function volumeRatioOf(items: RecipeItem[]) {
  const lights = items.filter((item) => isLightweight(item.material));
  const cements = items.filter((item) => isCement(item.material));
  if (!lights.length || !cements.length || lights.some((item) => !item.material.bulk_density_kg_per_l)) return null;
  const lightLitres = lights.reduce((sum, item) => sum + item.ratio / Number(item.material.bulk_density_kg_per_l), 0);
  const cementLitres = cements.reduce((sum, item) => sum + item.ratio * CEMENT_L_PER_KG, 0);
  return lightLitres / cementLitres;
}
const lightToCementOf = (mixId: number) => volumeRatioOf(recipeOf(mixId));
const formatLightToCement = (value: number | null) =>
  value === null ? "—" : `${value.toLocaleString("ja-JP", { maximumFractionDigits: 1 })}:1`;

// 軽量骨材の呼び名ごとに表を分ける（併用は別の表）
function tablesByLightKind(mixes: Mix[]) {
  const groups = new Map<string, { key: string; kinds: string[]; mixes: Mix[] }>();
  mixes.forEach((mix) => {
    const lights = materialsOfMixes([mix]).filter(isLightweight);
    const kinds = [...new Set(lights.map(lightKindOf))];
    const key = kinds.join("・");
    if (!groups.has(key)) groups.set(key, { key, kinds, mixes: [] });
    required(groups.get(key), "表の組").mixes.push(mix);
  });
  // パーライト → ビーズ → 併用の順
  const order = ({ kinds }: { kinds: string[] }) =>
    kinds.length * 100 + (LIGHT_KINDS.includes(kinds[0] ?? "") ? LIGHT_KINDS.indexOf(kinds[0] ?? "") : LIGHT_KINDS.length);
  return [...groups.values()].sort((a, b) => order(a) - order(b));
}

const usedIn = (mixId: number, column: AmountColumn) => column.materials.filter((material) => ratioOf(mixId, material.id) !== null);

// 種類の見出し。note は、開いているときの右端の文
type GroupOptions = { key: string; name: string; count: number; note?: string };
function createGroupButton({ key, name, count, note, open }: GroupOptions & { open: boolean }) {
  const button = createElement("button", "group-toggle");
  button.type = "button";
  button.dataset.group = key;
  button.setAttribute("aria-expanded", String(open));
  button.append(createIcon(16, "m5 7.5 5 5 5-5"), name);
  // 件数は閉じているときだけ
  if (!open) button.append(createElement("span", "group-count", `${count} 件`));
  else if (note) button.append(createElement("span", "group-unit", note));
  return button;
}

function createGroupHead(options: GroupOptions & { open: boolean }) {
  const head = createElement("h3", "mix-group-head");
  head.append(createGroupButton(options));
  return head;
}

// 列と並べ替えは表ごと
function createMixTable(type: MixType, kind: string, mixes: Mix[]) {
  const table = createElement("table", "ranking ranking--mixes");
  table.id = ["mixes-table", type.id, kind].filter(Boolean).join("-");
  table.setAttribute("aria-label", `${type.name}の配合${kind ? `（${kind}）` : ""}`);
  const amountColumns = amountColumnsOf(materialsOfMixes(mixes));
  // 容積比の列は、軽量骨材が 1 種類の表だけ
  const symbol = LIGHT_SYMBOLS[kind];
  const columns: Column<Mix>[] = [
    { label: "種類", className: "name-cell", sortKey: "name", sortValue: (mix) => mix.name },
    { label: "主材料", className: "kind-cell", sortKey: "used", sortValue: materialsUsedOf },
    ...(symbol
      ? [{ label: `${symbol}:C比\n(−)`, className: "num amount-cell", sortKey: "volume-ratio", sortValue: (mix: Mix) => lightToCementOf(mix.id) }]
      : []),
    ...amountColumns.map((column) => ({
      // かっこは半角（全角は右の余白で右寄せがずれる）
      label: `${column.label}\n(${amountUnitOf(required(column.materials[0], "量の列の材料"), required(mixes[0], "表の配合").id)})`,
      className: "num amount-cell",
      sortKey: column.key,
      sortValue: (mix: Mix) => {
        const values = usedIn(mix.id, column).map((material) => batchAmountOf(mix.id, material));
        return values.length && !values.includes(null) ? values.reduce((sum: number, value) => sum + (value ?? 0), 0) : null;
      },
    })),
  ];
  // 表の最小の幅の計算に使う（style.css）
  table.style.setProperty("--amount-columns", String(amountColumns.length + (symbol ? 1 : 0)));
  const items = sortItems(table.id, columns, mixes);
  fillTable(
    table,
    columns,
    items.map((mix) => [
      createMixCell(mix),
      materialsUsedOf(mix),
      ...(symbol ? [formatLightToCement(lightToCementOf(mix.id))] : []),
      ...amountColumns.map(
        (column) =>
          usedIn(mix.id, column)
            .map((material) => formatAmount(batchAmountOf(mix.id, material), material, mix.id))
            .join(" + ") || "—",
      ),
    ]),
  );
  const scroll = createElement("div", "table-scroll");
  scroll.append(table);
  return scroll;
}

// 閉じている種類は、表を作らない
function createGroup(options: GroupOptions, createContent: () => Node[]) {
  const open = !state.closedGroups.has(options.key);
  const group = createElement("section", "mix-group");
  group.append(createGroupHead({ ...options, open }));
  if (open) group.append(...createContent());
  return group;
}

function toggleGroup(key: string) {
  if (!state.closedGroups.delete(key)) state.closedGroups.add(key);
  drawView(viewOf(currentTab()));
  // 作り直した見出しにフォーカスを戻す
  tabPanel.querySelector<HTMLElement>(`.group-toggle[data-group="${key}"]`)?.focus();
}

function renderMixes() {
  find("#mixes-groups").replaceChildren(
    ...DB.mix_types.flatMap((type): HTMLElement[] => {
      const rows = DB.mixes.filter((mix) => mix.mix_type_id === type.id);
      if (!rows.length) return [];
      return [
        createGroup(
          { key: `mix:${type.id}`, name: type.name, count: rows.length, note: "単位量 (/m³)" },
          () => tablesByLightKind(rows).map((part) => createMixTable(type, part.key, part.mixes)),
        ),
      ];
    }),
  );
  find("#mixes-note").textContent =
    "パーライトとビーズの量はかさ容積です。P:C・B:C は、セメントに対する容積比です。";
  markSelectedRow();
}

/* ---------- 材料マスタ ---------- */

const packageText = (row: MaterialPackage) => `${row.package_type} ${row.content_amount.toLocaleString("ja-JP")} ${row.content_unit}`;
const priceText = (row: MaterialPackage) => `${formatYen(row.price_yen)} 円`;

function renderMaterials() {
  const materials = DB.materials.filter((material) => matchesMaterialTab(currentTab(), material.category));
  // 同じ種類の材料を続けて並べる
  const categories = [...new Set(materials.map((material) => material.category))];
  const columns: Column<Material>[] = [
    // 名前順は読み（name_kana）
    { label: "材料名", className: "name-cell", sortKey: "name", sortValue: (material) => material.name_kana },
    { label: "種類", className: "category-cell", sortKey: "category", sortValue: (material) => material.category },
    {
      label: "製造会社",
      className: "maker-cell",
      sortKey: "maker",
      sortValue: (material) => (material.manufacturer_id === null ? null : companyName(material.manufacturer_id)),
    },
    { label: "比重", className: "num", sortKey: "gravity", sortValue: (material) => material.specific_gravity },
    // 単価は最安の荷姿。内訳は小窓
    { label: "単価（円/kg）", className: "kg-cell", sortKey: "price", sortValue: lowestKgPriceOf },
    { label: "特徴", className: "summary-cell" },
  ];
  const grouped = categories.flatMap((category) => materials.filter((material) => material.category === category));
  fillTable(
    find<HTMLTableElement>("#materials-table"),
    columns,
    sortItems("materials-table", columns, grouped).map((material) => [
      createOpener("material", material.id, keepNoteTogether(material.name)),
      material.category,
      companyName(material.manufacturer_id),
      material.specific_gravity === null ? "—" : formatDensity(material.specific_gravity),
      formatKgPrice(lowestKgPriceOf(material)),
      material.summary ?? "—",
    ]),
  );
  markSelectedRow();
}

/* ---------- 性能の比較 ---------- */

function renderCompare() {
  renderChoices("propertyType", typeOptions());
  renderChoices("curing", curingOptions());
  renderChoices("age", ageOptions());
  const rows = resultsOfCondition();
  const curing = required(CURINGS.get(Number(state.curing)), `養生 ${state.curing}`);
  find("#compare-title").textContent = `${curing.name}・材齢 ${state.age} 日`;

  const columns: Column<Result>[] = [
    { label: "配合", className: "name-cell", sortKey: "name", sortValue: (result) => result.mix.name },
    ...MEASURES.map(({ key, label, unit }) => ({
      label: `${label}（${unit}）`,
      className: "metric-cell",
      sortKey: key,
      sortValue: (result: Result) => result[key],
    })),
  ];
  fillTable(
    find<HTMLTableElement>("#compare-table"),
    columns,
    sortItems("compare-table", columns, rows).map((result) => [
      createMixName(result.mix),
      ...MEASURES.map(({ key }) => createBar(formatValue(result[key], key), (result[key] ?? 0) / maximumOf(result.mix.mix_type_id, key))),
    ]),
  );

  const states = [...new Set(rows.map((result) => result.states.strength).filter(Boolean))].join("・");
  const count = Math.max(0, ...rows.map((result) => result.counts.strength));
  find("#compare-note").textContent =
    `圧縮強度は${states}の状態の値${count > 1 ? `（供試体 ${count} 本の平均）` : ""}、比重と熱伝導率は絶乾の値です（熱伝導率は平均温度 ${CONDUCTIVITY_TEMPERATURE}℃）。` +
    "棒の長さは、この種類のすべての条件の最大値を基準にしています。";
}

/* ---------- 相関グラフ ---------- */

function getAxis(values: number[], step: number, fromZero: boolean) {
  const low = fromZero ? 0 : Math.floor(Math.min(...values) / step + 1e-9);
  const high = Math.ceil(Math.max(...values) / step - 1e-9);
  const ticks = [];
  for (let index = low; index <= high; index += 1) ticks.push(index * step);
  return { min: low * step, max: high * step, ticks };
}

// 区間が count くらいになる切りのよい間隔（1・2・5 の 10 の累乗倍）と小数の桁
function niceStep(span: number, count = 5) {
  const rough = span / count;
  const power = 10 ** Math.floor(Math.log10(rough));
  const step = required([1, 2, 5, 10].map((times) => times * power).find((candidate) => candidate >= rough), "目盛りの間隔");
  return { step, digits: Math.max(0, -Math.floor(Math.log10(step) + 1e-9)) };
}

// limit 以内で最も近い点の番号（なければ -1）
function nearestIndex<Item>(items: Item[], distanceOf: (item: Item) => number, limit: number) {
  let nearest = -1;
  let best = limit;
  items.forEach((item, index) => {
    const distance = distanceOf(item);
    if (distance <= best) {
      nearest = index;
      best = distance;
    }
  });
  return nearest;
}

// グラフの点の読み取り。ポインターは indexAt の点、キーボードは左右の矢印と Escape
type ChartReader = {
  lines: string[][];
  indexAt: (event: PointerEvent) => number;
  show: (index: number) => void;
  hide: () => void;
};
function bindChartReader(svg: SVGSVGElement, { lines, indexAt, show, hide }: ChartReader) {
  let active = -1;
  const showAt = (index: number) => {
    if (index === active) return;
    active = index;
    show(index);
  };
  const clear = () => {
    active = -1;
    hide();
  };
  const showNearest = (event: PointerEvent) => {
    const index = indexAt(event);
    if (index < 0) clear();
    else showAt(index);
  };

  svg.addEventListener("pointermove", showNearest);
  svg.addEventListener("pointerdown", showNearest);
  svg.addEventListener("pointerleave", clear);
  svg.addEventListener("blur", clear);
  svg.addEventListener("keydown", (event) => {
    if (event.key === "Escape") return clear();
    if (event.key !== "ArrowRight" && event.key !== "ArrowLeft") return undefined;
    event.preventDefault();
    const step = event.key === "ArrowRight" ? 1 : -1;
    const start = active < 0 ? (step > 0 ? -1 : 0) : active;
    showAt((start + step + lines.length) % lines.length);
    statusLine.textContent = required(lines[active], "点の説明").join("、");
    return undefined;
  });
}

const describePoint = (result: Result) => [
  `${result.mix.name}（${curingLabel(result.curing)}・材齢 ${result.age} 日）`,
  ...MEASURES.map(({ key, label, unit }) =>
    key === "gravity" ? `${label} ${formatValue(result[key], key)}` : `${label} ${formatValue(result[key], key)} ${unit}`,
  ),
];

// points は x の順の { x, y, color, group, label, lines }。label は group ごとに 1 回
type ScatterPoint = { x: number; y: number; color: string; group: number | string; label: string; lines: string[] };
type ScatterAxis = { step: number; digits: number };
type Scatter = {
  points: ScatterPoint[];
  ariaLabel: string;
  xTitle: string;
  xSpec: ScatterAxis;
  ySpec: ScatterAxis & { fromZero: boolean };
  // 近似直線（fit.ts）。点の x の範囲の内側だけに引く
  fit?: LinearFit | null;
};
function drawScatter(container: HTMLElement, { points, ariaLabel, xTitle, xSpec, ySpec, fit }: Scatter) {
  const width = container.clientWidth;
  if (width === 0) return;
  // 点がなければ描かない（軸が決まらない）
  if (!points.length) {
    container.replaceChildren();
    return;
  }

  // 一番上の点の名前が切れない余白
  const margin = { top: 24, right: 40, bottom: 40, left: 40 };
  const plotWidth = width - margin.left - margin.right;
  const plotHeight = CHART_HEIGHT - margin.top - margin.bottom;
  const xAxis = getAxis(points.map((point) => point.x), xSpec.step, false);
  const yAxis = getAxis(points.map((point) => point.y), ySpec.step, ySpec.fromZero);
  const x = (value: number) => margin.left + (plotWidth * (value - xAxis.min)) / (xAxis.max - xAxis.min);
  const y = (value: number) => margin.top + plotHeight * (1 - (value - yAxis.min) / (yAxis.max - yAxis.min));

  const svg = createSvg("svg", {
    width,
    height: CHART_HEIGHT,
    viewBox: `0 0 ${width} ${CHART_HEIGHT}`,
    tabindex: 0,
    role: "img",
    "aria-label": ariaLabel,
  });

  yAxis.ticks.forEach((tick, index) => {
    svg.append(
      createSvg("line", {
        class: index === 0 ? "axis" : "grid",
        x1: margin.left,
        x2: width - margin.right,
        y1: y(tick),
        y2: y(tick),
      }),
      createSvg("text", { x: margin.left - 8, y: y(tick) + 4, "text-anchor": "end" }, tick.toFixed(ySpec.digits)),
    );
  });
  xAxis.ticks.forEach((tick) => {
    svg.append(createSvg("text", { x: x(tick), y: margin.top + plotHeight + 18, "text-anchor": "middle" }, tick.toFixed(xSpec.digits)));
  });
  svg.append(createSvg("text", { x: margin.left + plotWidth / 2, y: CHART_HEIGHT - 4, "text-anchor": "middle" }, xTitle));

  // 線は点の下。縦軸の範囲を出る部分は切る
  const fitted = fit ? clipFitToRange(fit, yAxis.min, yAxis.max) : null;
  if (fit && fitted) {
    svg.append(
      createSvg("line", {
        class: "fit-line",
        x1: x(fitted.x1),
        x2: x(fitted.x2),
        y1: y(fitValueAt(fit, fitted.x1)),
        y2: y(fitValueAt(fit, fitted.x2)),
      }),
    );
  }

  const dots = points.map((point) => {
    const dot = createSvg("circle", { class: "dot", cx: x(point.x), cy: y(point.y), r: 5 });
    dot.style.fill = point.color;
    svg.append(dot);
    return dot;
  });

  // 点の名前が重なるときは、後の名前を上へずらす
  const placed: { x: number; y: number; half: number }[] = [];
  new Set(points.map((point) => point.group)).forEach((group) => {
    const own = points.filter((point) => point.group === group);
    const first = required(own[0], "点");
    const center = (Math.min(...own.map((point) => x(point.x))) + Math.max(...own.map((point) => x(point.x)))) / 2;
    // 名前の幅の半分の目安
    const half = [...first.label].reduce((sum, letter) => sum + (letter.charCodeAt(0) < 128 ? 3.5 : 6), 0);
    // 左端の名前は、縦軸の目盛りに重ねない
    const labelX = Math.max(center, margin.left + half);
    let labelY = Math.min(...own.map((point) => y(point.y))) - 11;
    while (placed.some((other) => Math.abs(other.x - labelX) < other.half + half && Math.abs(other.y - labelY) < 13)) labelY -= 13;
    placed.push({ x: labelX, y: labelY, half });
    svg.append(createSvg("text", { class: "point-label", x: labelX, y: labelY, "text-anchor": "middle" }, first.label));
  });

  const tip = createElement("div", "chart-tip");
  tip.hidden = true;
  tip.setAttribute("aria-hidden", "true");
  const enlarge = (index: number) => dots.forEach((dot, other) => dot.setAttribute("r", String(other === index ? 7 : 5)));

  bindChartReader(svg, {
    lines: points.map((point) => point.lines),
    indexAt(event) {
      const box = svg.getBoundingClientRect();
      const px = event.clientX - box.left;
      const py = event.clientY - box.top;
      return nearestIndex(points, (point) => Math.hypot(x(point.x) - px, y(point.y) - py), HIT_RADIUS);
    },
    show(index) {
      const point = required(points[index], "点");
      enlarge(index);
      tip.replaceChildren(...point.lines.map((line) => createElement("span", "", line)));
      tip.hidden = false;
      const cx = x(point.x);
      const cy = y(point.y);
      const left = cx + 12 + tip.offsetWidth > width ? cx - 12 - tip.offsetWidth : cx + 12;
      tip.style.left = `${Math.max(0, left)}px`;
      tip.style.top = `${Math.max(0, Math.min(cy - tip.offsetHeight / 2, CHART_HEIGHT - tip.offsetHeight))}px`;
    },
    hide() {
      enlarge(-1);
      tip.hidden = true;
    },
  });

  container.replaceChildren(svg, tip);
}

// 近似直線の説明の 1 行（式・データ数・決定係数・x の範囲）
const fitTextOf = (fit: LinearFit, label: string) =>
  `近似直線 ${fitEquation(fit)}（x は比重、y は${label}）。データ数 n = ${fit.n}、R² = ${fit.r2.toFixed(2)}、` +
  `x の範囲 ${formatValue(fit.xMin, "gravity")}〜${formatValue(fit.xMax, "gravity")}。`;

function renderChart(config: ChartConfig) {
  const measure = measureOf(config.measure);
  // 描く結果は、比重と縦軸の値が両方ある行だけ
  const data = resultsOfCondition()
    .flatMap((result) => {
      const gravity = result.gravity;
      const value = result[config.measure];
      return gravity !== null && value !== null ? [{ result, gravity, value }] : [];
    })
    .sort((a, b) => a.gravity - b.gravity);
  // 値が小さいときは目盛りを細かくする
  const fine = config.fine && Math.max(...data.map((item) => item.value)) <= config.fine.below ? config.fine : config;
  // 近似直線は、点が 3 つ以上あるときだけ。ないときは説明の行も出さない
  const fit = linearFit(data.map(({ gravity, value }) => ({ x: gravity, y: value })));
  const fitNote = find<HTMLElement>(`#${config.id}-fit`);
  fitNote.textContent = fit ? fitTextOf(fit, measure.label) : "";
  fitNote.hidden = !fit;
  drawScatter(find(`#${config.id}`), {
    points: data.map(({ result, gravity, value }) => ({
      x: gravity,
      y: value,
      color: mixColor(result.mix),
      group: result.mix.id,
      label: shortMixName(result.mix),
      lines: describePoint(result),
    })),
    ariaLabel: `比重と${measure.label}の散布図。${fit ? "近似直線を引いています。" : ""}左右の矢印キーで点を順に読みます。値は下の表にもあります。`,
    xTitle: "比重（水=1）",
    xSpec: { step: X_STEP, digits: 1 },
    ySpec: { step: fine.step, fromZero: config.fromZero, digits: fine.tickDigits },
    fit,
  });
}

function renderRelation() {
  renderChoices("propertyType", typeOptions());
  renderChoices("curing", curingOptions());
  renderChoices("age", ageOptions());
  const results = resultsOfCondition();
  find("#legend").replaceChildren(
    ...DB.mixes
      .filter((mix) => results.some((result) => result.mix.id === mix.id))
      .map((mix) => {
        const item = createElement("li");
        item.append(createMixName(mix));
        return item;
      }),
  );
  fillTable(
    find<HTMLTableElement>("#relation-table"),
    [
      { label: "配合", className: "name-cell" },
      { label: "養生" },
      { label: "材齢（日）", className: "num" },
      ...MEASURES.map((measure) => ({ label: `${measure.label}\n（${measure.unit}）`, className: "num" })),
    ],
    results.map((result) => [
      result.mix.name,
      curingLabel(result.curing),
      String(result.age),
      ...MEASURES.map(({ key }) => formatValue(result[key], key)),
    ]),
  );
  CHARTS.forEach(renderChart);
}

/* ---------- 物性データの一覧 ---------- */

// 配合マスタの順
const mixOrderOf = (mix: Mix) => DB.mixes.indexOf(mix);

// チャットの参照から開く
function openPropertyList() {
  switchView(() => {
    state.section = "properties";
    state.domain = FIRST_DOMAIN.id;
    state.tab.properties = "property-list";
  }, "物性データを表示しています。");
}

const RENDERERS: Record<string, () => void> = {
  "mix-list": renderMixes,
  materials: renderMaterials,
  compare: renderCompare,
  relation: renderRelation,
  // ここから下の描画の関数は、後で読み込むファイルにある
  "property-list": () => renderPropertyList(),
  "insulation-property-list": () => renderInsulationList(),
  "insulation-compare": () => renderInsulationCompare(),
  "insulation-relation": () => renderInsulationRelation(),
  simulate: () => renderSimulate(),
  reports: () => renderReports(),
};
const drawView = (view: string) => required(RENDERERS[view], `画面「${view}」の描画`)();

/* ---------- 画面の切り替え ---------- */

// 開いていたタブは、再読み込みしても保つ
function restoreScreen() {
  try {
    const saved = window.sessionStorage.getItem(SCREEN_KEY);
    if (saved === null) return;
    const tab = [...tabs].find((item) => item.dataset.tab === saved && !item.hidden);
    if (!tab) return;
    state.section = groupOf(tab);
    state.tab[state.section] = saved;
  } catch {
    // 保存できなければ最初の画面
  }
}

function saveScreen() {
  try {
    window.sessionStorage.setItem(SCREEN_KEY, currentTab());
  } catch {
    // 保存できなければ覚えない
  }
}

// 選んでいる分類のタブの帯だけを出す
function renderTabs() {
  tabLists.forEach((list) => {
    list.hidden = list.dataset.group !== state.section;
  });
  tabs.forEach((tab) => {
    const selected = tab.dataset.tab === state.tab[groupOf(tab)];
    tab.setAttribute("aria-selected", String(selected));
    tab.tabIndex = selected ? 0 : -1;
  });
  tabPanel.setAttribute("aria-labelledby", `tab-${currentTab()}`);
}

// ボタンを作るのは 1 回だけ
function renderDomainSwitch() {
  const container = find<HTMLElement>("#domain-switch");
  container.hidden = state.section !== "properties";
  if (!container.children.length) {
    DB.mix_domains.forEach(({ id, name }) => {
      const button = createElement("button", "domain-switch__button", name);
      button.type = "button";
      button.dataset.domain = String(id);
      container.append(button);
    });
  }
  childElements(container).forEach((button) => {
    button.setAttribute("aria-pressed", String(Number(button.dataset.domain) === state.domain));
  });
}

// 選んだタブの下線の位置（list は、その帯）
type Indicator = { list?: HTMLElement; x?: number; y?: number; width?: number };
let indicator: Indicator = {};

// 選んだタブの下線の位置。slide なら滑らせる
function placeTabIndicator(slide: boolean) {
  const list = required([...tabLists].find((item) => !item.hidden), "表示中のタブの帯");
  const tab = required(list.querySelector<HTMLElement>('[aria-selected="true"]'), "選んだタブ");
  const next = { list, x: tab.offsetLeft, y: tab.offsetTop + tab.offsetHeight - 2, width: tab.offsetWidth };
  // 同じ位置なら触らない（動いている下線を止めない）
  if ((["list", "x", "y", "width"] as const).every((name) => next[name] === indicator[name])) return;
  // 滑らせるのは、同じ帯の同じ段だけ
  list.classList.toggle("is-sliding", slide && list === indicator.list && next.y === indicator.y);
  list.style.setProperty("--tab-x", `${next.x}px`);
  list.style.setProperty("--tab-y", `${next.y}px`);
  list.style.setProperty("--tab-width", `${next.width}px`);
  indicator = next;
}

function render() {
  const key = currentTab();
  saveScreen();

  sectionButtons.forEach((button) => {
    if (button.dataset.section === state.section) button.setAttribute("aria-current", "page");
    else button.removeAttribute("aria-current");
  });
  find("#page-title").textContent = SECTION_TITLES[state.section] ?? "";
  const shown = viewOf(key);
  // 解説は比較と相関グラフだけ
  const lead = LEADS[shown];
  find<HTMLElement>(".page-lead").hidden = !lead;
  find("#lead-heading").textContent = lead?.heading ?? "";
  find("#lead-text").textContent = lead?.text ?? "";

  renderTabs();
  renderDomainSwitch();
  views.forEach((view) => {
    view.hidden = view.dataset.view !== shown;
  });
  // 表示した後の幅で描く
  drawView(shown);
  placeTabIndicator(true);
}

function switchView(update: () => unknown, announcement: string) {
  // 詳細の小窓は閉じる（detail.ts）
  closeDetail();
  update();
  statusLine.textContent = "";
  render();
  window.scrollTo(0, 0);
  statusLine.textContent = announcement;
}

// 配合マスタの分野はコンクリートだけ
document.querySelectorAll("[data-domain-name]").forEach((tab) => {
  tab.textContent = FIRST_DOMAIN.name;
});

/* ---------- イベント ---------- */

sectionButtons.forEach((button) => {
  button.addEventListener("click", () => {
    const section = required(button.dataset.section, "分類の名前");
    if (section === state.section) return;
    switchView(() => (state.section = section), `${button.textContent.trim()}を表示しています。`);
  });
});

function selectTab(tab: HTMLElement) {
  const name = required(tab.dataset.tab, "タブの名前");
  if (currentTab() === name) return;
  switchView(() => (state.tab[state.section] = name), `${tab.textContent}を表示しています。`);
}

// 矢印キー・Home・End は、移ると同時に切り替える
tabs.forEach((tab) => {
  tab.addEventListener("click", () => selectTab(tab));
  tab.addEventListener("keydown", (event) => {
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    const siblings = [...required(tab.parentElement, "タブの帯").querySelectorAll<HTMLElement>("[data-tab]:not([hidden])")];
    const index = siblings.indexOf(tab);
    const targets: Record<string, number> = {
      ArrowRight: (index + 1) % siblings.length,
      ArrowLeft: (index - 1 + siblings.length) % siblings.length,
      Home: 0,
      End: siblings.length - 1,
    };
    if (!Object.hasOwn(targets, event.key)) return;
    event.preventDefault();
    const next = required(siblings[required(targets[event.key], "移る先の番号")], "移る先のタブ");
    next.focus();
    selectTab(next);
  });
});

tabPanel.addEventListener("click", (event) => {
  const target = event.target;
  if (!(target instanceof Element)) return;
  const sortButton = target.closest<HTMLElement>(".sort-button");
  if (sortButton) {
    cycleSort(required(sortButton.dataset.sort, "並べ替えの名前"));
    return;
  }
  // 「特性」の全画面（wide-table.ts）
  const maximizeButton = target.closest<HTMLElement>(".data-maximize");
  if (maximizeButton) {
    toggleMaximize(maximizeButton);
    return;
  }
  const button = target.closest<HTMLElement>(".period-button");
  if (button) {
    state[choiceNameOf(button.parentElement?.dataset.choices)] = required(button.dataset.value, "選んだ値");
    drawView(viewOf(currentTab()));
    return;
  }
  // 見出しの行は全体で開閉（文字の選択中は除く）
  const groupHead = target.closest<HTMLElement>(".mix-group-head");
  if (groupHead) {
    if (!target.closest(".group-toggle") && String(window.getSelection())) return;
    toggleGroup(required(groupHead.querySelector<HTMLElement>(".group-toggle")?.dataset.group, "種類の名前"));
    return;
  }
  // 一覧の行は全体で詳細を開く（文字の選択中は除く）
  const opener = target.closest("tr.is-clickable")?.querySelector<HTMLElement>(".row-opener");
  if (!opener || (!target.closest(".row-opener") && String(window.getSelection()))) return;
  const [type, id] = required(opener.dataset.detail, "詳細の対象").split(":");
  if (type === "material" || type === "mix") openDetail(type, Number(id));
});

find("#domain-switch").addEventListener("click", (event) => {
  const button = event.target instanceof Element ? event.target.closest("button") : null;
  if (!button || Number(button.dataset.domain) === state.domain) return;
  switchView(() => (state.domain = Number(button.dataset.domain)), `${button.textContent}を表示しています。`);
});

// 幅が変わったらグラフを描き直す
function redrawOnResize(selector: string, draw: () => void) {
  let drawnWidth = 0;
  new ResizeObserver(([entry]) => {
    const width = Math.round(required(entry, "大きさの変化").contentRect.width);
    if (width === drawnWidth) return;
    drawnWidth = width;
    draw();
  }).observe(find(selector));
}

CHARTS.forEach((config) => redrawOnResize(`#${config.id}`, () => renderChart(config)));

// タブの大きさが変わったら下線を合わせ直す
const tabSizes = new ResizeObserver(() => placeTabIndicator(false));
[...tabLists, ...tabs].forEach((node) => tabSizes.observe(node));

find<HTMLElement>("#tab-materials-other").hidden = !DB.materials.some((material) => isOtherCategory(material.category));
// 全部の JS を読み込んだ後に、読み込み側（src/components/LegacyScripts.tsx）が呼ぶ
window.mixsimStart = () => {
  restoreScreen();
  render();
};

export {
  CONDUCTIVITY_UNIT, CONDUCTIVITY_TEMPERATURE, CONDUCTIVITY_HEADING, MEASURES, HIT_RADIUS, MATERIALS, MIXES, BATCHES,
  SPECIMENS, CURINGS, PROPERTIES, METHODS, SPEC_ITEMS, companyName, materialLabel, typeNameOf, shortTypeNameOf,
  mixTypeName, MEASUREMENTS, curingLabel, measureOf, RESULTS, recipeOf, unitAmountOf, unitsOf, usedMixesOf,
  airDryMoistureOf, airDryGravityOf, average, differenceOf, kgPriceOf, packagesOf, PACKAGE_KEY_COLUMNS, latestPricesOf,
  priceOptions, lowestKgPriceOf, costPerM3Of, chosenPackage, costOf, formatValue, formatYen, formatKgPrice, state,
  tabPanel, statusLine, createSvg, createIcon, fillTable, createTableHead, createTableBody, createSortButton, sortItems,
  keepNoteTogether, markSelectedRow, createBar, createDotName, createMixName, renderChoices, formatDensity,
  byColumnOrder, ratioOf, isCement, isLightweight, amountUnitOf, amountFromKg, batchAmountOf, formatAmount,
  materialsUsedOf, lightKindOf, LIGHT_SYMBOLS, volumeRatioOf, formatLightToCement, createGroupButton, createGroup,
  packageText, priceText, niceStep, nearestIndex, bindChartReader, drawScatter, mixOrderOf, openPropertyList,
  switchView, redrawOnResize,
};
