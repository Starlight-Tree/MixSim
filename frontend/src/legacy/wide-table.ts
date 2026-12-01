/* 物性データの「特性」の表（列名と名前の列を固定。全画面あり）。前半は保温材の表（insulation.ts）と共通 */

import "./script.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import { DB } from "./data.ts";
import {
  BATCHES, SPECIMENS, PROPERTIES, METHODS, mixTypeName, MEASUREMENTS, curingLabel, measureOf, airDryMoistureOf,
  airDryGravityOf, createSortButton, sortItems, keepNoteTogether, mixOrderOf, RESULTS, createGroupButton,
  createTableBody, state, average,
} from "./script.ts";
import { metricText } from "./report.ts";
import { createElement, find, required } from "./dom.ts";
import type { Batch, Cell, Curing, MeasureKey, Mix, Result } from "./types.ts";

/* ---------- 表と枠 ---------- */

// 列の見出し。sortKey がある列は、並べ替えのボタンになる
type HeadColumn = { label: string; className?: string; sortKey?: string };

// columns の先頭が名前の列
function createWideTable(id: string, label: string, columns: HeadColumn[]) {
  const table = createElement("table", "ranking data-table");
  table.id = id;
  table.setAttribute("aria-label", label);
  const row = createElement("tr");
  columns.forEach((column) => {
    const cell = createElement("th", column.className);
    cell.scope = "col";
    cell.append(createSortButton(cell, id, column));
    row.append(cell);
  });
  const head = createElement("thead");
  head.append(row);
  table.append(head);
  return table;
}

// tall は枠の中で縦にも送る
function createFrame(table: HTMLElement, tall?: boolean) {
  const frame = createElement("div", tall ? "data-frame data-frame--tall" : "data-frame");
  frame.dataset.frame = table.id;
  frame.append(table);
  return frame;
}

// 作り直しても、枠のスクロール位置を保つ
function replaceKeepingScroll(container: Element, nodes: Node[]) {
  const positions = new Map(
    [...container.querySelectorAll<HTMLElement>(".data-frame")].map((frame): [string | undefined, [number, number]] => [
      frame.dataset.frame,
      [frame.scrollLeft, frame.scrollTop],
    ]),
  );
  container.replaceChildren(...nodes);
  container.querySelectorAll<HTMLElement>(".data-frame").forEach((frame) => {
    const position = positions.get(frame.dataset.frame);
    if (position) [frame.scrollLeft, frame.scrollTop] = position;
  });
}

/* ---------- 全画面 ---------- */

// 表を全画面の dialog へ移し、閉じたら戻す
const tableMax = find<HTMLDialogElement>("#table-max");
let maximized: { body: HTMLElement; home: HTMLElement; button: HTMLElement } | null = null;

function toggleMaximize(button: HTMLElement) {
  if (maximized) {
    tableMax.close();
    return;
  }
  const body = button.closest<HTMLElement>(".data-body");
  const home = body?.parentElement;
  if (!body || !home) return;
  maximized = { body, home, button };
  find(".table-max__slot", tableMax).append(body);
  button.textContent = "元の大きさに戻す";
  tableMax.showModal();
  button.focus();
}

tableMax.addEventListener("close", () => {
  if (!maximized) return;
  const { body, home, button } = maximized;
  maximized = null;
  home.append(body);
  button.textContent = "全画面で表示";
  button.focus({ preventScroll: true });
});

/* ---------- コンクリートの表 ---------- */

// 結果（配合・養生・材齢）の測定の記録と練混ぜ
const recordsOf = (result: Result) =>
  MEASUREMENTS.filter(
    (row) => row.mix_id === result.mix.id && row.curing_condition_id === result.curing.id && row.age_days === result.age,
  );
const batchesOfResult = (result: Result): Batch[] =>
  [...new Set(recordsOf(result).map((row) => required(SPECIMENS.get(row.specimen_id), `供試体 ${row.specimen_id}`).batch_id))].map((id) =>
    required(BATCHES.get(id), `バッチ ${id}`),
  );

// 1 行は配合×養生。比重・含水率・熱伝導率は 4週の値
const WEEKS = [
  { label: "1週", age: 7 },
  { label: "4週", age: 28 },
];
type PropertyRow = { mix: Mix; curing: Curing; results: Map<number, Result> };
function propertyRows() {
  const rows = new Map<string, PropertyRow>();
  RESULTS.forEach((result) => {
    const key = `${result.mix.id}|${result.curing.id}`;
    let row = rows.get(key);
    if (!row) {
      row = { mix: result.mix, curing: result.curing, results: new Map() };
      rows.set(key, row);
    }
    row.results.set(result.age, result);
  });
  return [...rows.values()];
}
const fourWeekOf = (row: PropertyRow) => row.results.get(28);
const batchesOfRow = (row: PropertyRow) => [...new Set([...row.results.values()].flatMap(batchesOfResult))];
const dryGravityOf = (row: PropertyRow) => fourWeekOf(row)?.gravity ?? null;
const rowMoistureOf = (row: PropertyRow): number | null => airDryMoistureOf(row.mix.id, row.curing.id);
const rowAirDryGravityOf = (row: PropertyRow): number | null => airDryGravityOf(dryGravityOf(row), rowMoistureOf(row));

// 4週の列だけに出す測定。比較・相関グラフの測定（script.ts の MEASURES）には入れない。
// 養生ごとに測る項目が違うので、測っていない行は「—」。桁は、強度は圧縮強度と同じ（metricText）、乾燥収縮は整数
const FOUR_WEEK_TESTS = [
  { key: "bending", property: "曲げ強度", method: "曲げ試験", format: (value: number) => metricText("strength", value) },
  { key: "elastic-modulus", property: "静弾性係数", method: "静弾性係数試験", format: (value: number) => metricText("strength", value) },
  { key: "shrinkage", property: "乾燥収縮", method: "長さ変化試験", format: (value: number) => value.toFixed(0) },
];

const propertyOfName = (name: string) => DB.properties.find((property) => property.name === name);

// 行の 4週（材齢 28 日）の測定の平均（測定がなければ null）
function fourWeekTestOf(row: PropertyRow, test: { property: string; method: string }) {
  const result = fourWeekOf(row);
  if (!result) return null;
  return average(
    recordsOf(result).filter(
      (record) =>
        required(PROPERTIES.get(record.property_id), `物性 ${record.property_id}`).name === test.property &&
        required(METHODS.get(record.test_method_id), `試験方法 ${record.test_method_id}`).name === test.method,
    ),
  );
}

// 練った直後の測定値
const freshValuesOf = (row: PropertyRow, property: string) => {
  const ids = new Set(batchesOfRow(row).map((batch) => batch.id));
  return DB.batch_results
    .filter((result) => ids.has(result.batch_id) && required(PROPERTIES.get(required(METHODS.get(result.test_method_id), "試験方法").property_id), "物性").name === property)
    .map((result) => result.value);
};

// スランプは整数で出す
const slumpText = (value: number) => value.toFixed(0);

// 違う値は並べ、なければ「—」
const joinedText = (values: string[]) => [...new Set(values)].join("・") || "—";
const firstOf = (values: number[]) => values[0] ?? null;

// 列。sortValue が null の行は、並べ替えで常に後ろ
type Column = {
  label: string;
  className?: string;
  sortKey: string;
  sortValue: (row: PropertyRow) => number | string | null;
  text: (row: PropertyRow) => Cell;
  merge?: boolean;
};

const numberColumn = (
  key: string,
  label: string,
  valueOf: (row: PropertyRow) => number | null,
  textOf: (value: number, row: PropertyRow) => string,
): Column => ({
  label,
  className: "num",
  sortKey: key,
  sortValue: valueOf,
  text: (row) => {
    const value = valueOf(row);
    return value === null ? "—" : textOf(value, row);
  },
});

// 練った直後の項目の列。isListed が false の行は「—」
const freshColumn = (
  key: string,
  label: string,
  property: string,
  format: (value: number) => string = String,
  isListed: (row: PropertyRow) => boolean = () => true,
) =>
  numberColumn(
    key,
    label,
    (row) => (isListed(row) ? firstOf(freshValuesOf(row, property)) : null),
    (_value, row) => joinedText(freshValuesOf(row, property).map(format)),
  );

// merge の列は、同じ配合の行で 1 セルにまとめる
function concreteColumns(): Column[] {
  // 桁はチャットの回答と同じ
  const metricColumn = (key: string, label: string, metric: MeasureKey, valueOf: (row: PropertyRow) => number | null) =>
    numberColumn(key, label, valueOf, (value) => metricText(metric, value));
  const mergedColumn = (column: Column): Column => ({ ...column, merge: true });
  const conductivity = required(measureOf("conductivity"), "熱伝導率の項目");
  return [
    mergedColumn({
      label: "配合",
      className: "data-name",
      sortKey: "name",
      sortValue: (row) => row.mix.name,
      text: (row) => keepNoteTogether(row.mix.name),
    }),
    mergedColumn(freshColumn("slump", "スランプ\n(cm)", "スランプ", (value) => slumpText(value))),
    // 断熱コンクリートの空気量は出さない
    mergedColumn(freshColumn("air", "空気量\n(%)", "空気量", String, (row) => mixTypeName(row.mix) !== "断熱コンクリート")),
    // 生比重は、練った直後の単位容積質量
    mergedColumn(freshColumn("fresh-gravity", "生比重\n(−)", "単位容積質量", (value) => value.toFixed(2))),
    { label: "養生", sortKey: "curing", sortValue: (row) => row.curing.id, text: (row) => curingLabel(row.curing) },
    metricColumn("air-dry-gravity", "気乾比重\n(−)", "gravity", rowAirDryGravityOf),
    metricColumn("gravity", "絶乾比重\n(−)", "gravity", dryGravityOf),
    numberColumn("moisture-content", "含水率\n(%)", rowMoistureOf, (value) => value.toFixed(1)),
    ...WEEKS.map(({ label, age }) =>
      metricColumn(`strength-${age}`, `${label}強度\n(N/mm²)`, "strength", (row) => row.results.get(age)?.strength ?? null),
    ),
    // 項目が DB になければ（登録の前のデータなど）、列も出さない
    ...FOUR_WEEK_TESTS.flatMap((test) => {
      const property = propertyOfName(test.property);
      return property
        ? [numberColumn(test.key, `${test.property}\n(${property.unit})`, (row) => fourWeekTestOf(row, test), test.format)]
        : [];
    }),
    metricColumn(
      "conductivity",
      `${conductivity.label}\n(${conductivity.unit})`,
      "conductivity",
      (row) => fourWeekOf(row)?.conductivity ?? null,
    ),
  ];
}

// 同じ配合の続く行は、merge の列を 1 セルにまとめる（値が違う列は除く）。cellRows は rows と同じ順
function mergeMixCells(columns: Column[], rows: PropertyRow[], cellRows: HTMLTableRowElement[]) {
  let start = 0;
  while (start < rows.length) {
    const mixId = rows[start]?.mix.id;
    let end = start + 1;
    while (end < rows.length && rows[end]?.mix.id === mixId) end += 1;
    const span = cellRows.slice(start, end);
    [...required(span.at(-1), "表の行").cells].forEach((cell) => cell.classList.add("data-mix-end"));
    // 左の列の位置が変わらないように、右から処理する
    for (let index = columns.length - 1; index >= 0 && span.length > 1; index -= 1) {
      if (!columns[index]?.merge) continue;
      const [first, ...others] = span.map((row) => required(row.cells[index], "表のセル"));
      if (!first || others.some((cell) => cell.textContent !== first.textContent)) continue;
      first.rowSpan = span.length;
      first.classList.add("data-mix-end");
      if (index === 0) first.scope = "rowgroup";
      others.forEach((cell) => cell.remove());
    }
    start = end;
  }
}

// 種類の見出しの行（表の中に置く）
function createGroupRow(options: { key: string; name: string; count: number; open: boolean }, columnCount: number) {
  const row = createElement("tr", "data-group-row");
  const cell = createElement("th", "mix-group-head");
  cell.scope = "colgroup";
  cell.colSpan = columnCount;
  cell.append(createGroupButton(options));
  row.append(cell);
  return row;
}

// 表は 1 つで、並べ替えは種類の中。並べ替え中はセルをまとめない
function renderPropertyList() {
  const columns = concreteColumns();
  const table = createWideTable("property-table", "コンクリートの特性", columns);
  const allRows = propertyRows();
  DB.mix_types.forEach((type) => {
    const rows = allRows
      .filter((row) => row.mix.mix_type_id === type.id)
      .sort((a, b) => mixOrderOf(a.mix) - mixOrderOf(b.mix) || a.curing.id - b.curing.id);
    if (!rows.length) return;
    const key = `property:${type.id}`;
    const open = !state.closedGroups.has(key);
    const shown: PropertyRow[] = open ? sortItems(table.id, columns, rows) : [];
    const body = createTableBody(
      columns,
      shown.map((row) => columns.map((column) => column.text(row))),
    );
    if (!state.sort[table.id]) mergeMixCells(columns, shown, [...body.rows]);
    body.prepend(createGroupRow({ key, name: type.name, count: rows.length, open }, columns.length));
    table.append(body);
  });
  replaceKeepingScroll(find("#property-groups"), [createFrame(table, true)]);
}

export { createWideTable, createFrame, replaceKeepingScroll, toggleMaximize, slumpText, renderPropertyList };
