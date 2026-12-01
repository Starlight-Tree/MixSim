"use strict";

/* 物性データの「特性」の表（列名と名前の列を固定。全画面あり）。前半は保温材の表（insulation.js）と共通 */

import "./script.js"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.js を参照）
import { DB } from "./data.js";
import {
  BATCHES, SPECIMENS, PROPERTIES, METHODS, mixTypeName, MEASUREMENTS, curingLabel, measureOf, RESULTS,
  airDryMoistureOf, airDryGravityOf, state, $, createElement, createTableBody, createSortButton, sortItems,
  keepNoteTogether, createGroupButton, mixOrderOf,
} from "./script.js";
import { metricText } from "./report.js";

/* ---------- 表と枠 ---------- */

// columns の先頭が名前の列
function createWideTable(id, label, columns) {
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
function createFrame(table, tall) {
  const frame = createElement("div", tall ? "data-frame data-frame--tall" : "data-frame");
  frame.dataset.frame = table.id;
  frame.append(table);
  return frame;
}

// 作り直しても、枠のスクロール位置を保つ
function replaceKeepingScroll(container, nodes) {
  const positions = new Map(
    [...container.querySelectorAll(".data-frame")].map((frame) => [frame.dataset.frame, [frame.scrollLeft, frame.scrollTop]]),
  );
  container.replaceChildren(...nodes);
  container.querySelectorAll(".data-frame").forEach((frame) => {
    const position = positions.get(frame.dataset.frame);
    if (position) [frame.scrollLeft, frame.scrollTop] = position;
  });
}

/* ---------- 全画面 ---------- */

// 表を全画面の dialog へ移し、閉じたら戻す
const tableMax = $("#table-max");
let maximized = null;

function toggleMaximize(button) {
  if (maximized) {
    tableMax.close();
    return;
  }
  const body = button.closest(".data-body");
  maximized = { body, home: body.parentElement, button };
  tableMax.querySelector(".table-max__slot").append(body);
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
const recordsOf = (result) =>
  MEASUREMENTS.filter(
    (row) => row.mix_id === result.mix.id && row.curing_condition_id === result.curing.id && row.age_days === result.age,
  );
const batchesOfResult = (result) =>
  [...new Set(recordsOf(result).map((row) => SPECIMENS.get(row.specimen_id).batch_id))].map((id) => BATCHES.get(id));

// 1 行は配合×養生。比重・含水率・熱伝導率は 4週の値
const WEEKS = [
  { label: "1週", age: 7 },
  { label: "4週", age: 28 },
];
function propertyRows() {
  const rows = new Map();
  RESULTS.forEach((result) => {
    const key = `${result.mix.id}|${result.curing.id}`;
    if (!rows.has(key)) rows.set(key, { mix: result.mix, curing: result.curing, results: new Map() });
    rows.get(key).results.set(result.age, result);
  });
  return [...rows.values()];
}
const fourWeekOf = (row) => row.results.get(28);
const batchesOfRow = (row) => [...new Set([...row.results.values()].flatMap(batchesOfResult))];
const dryGravityOf = (row) => fourWeekOf(row)?.gravity ?? null;
const rowMoistureOf = (row) => airDryMoistureOf(row.mix.id, row.curing.id);
const rowAirDryGravityOf = (row) => airDryGravityOf(dryGravityOf(row), rowMoistureOf(row));

// 練った直後の測定値
const freshValuesOf = (row, property) => {
  const ids = new Set(batchesOfRow(row).map((batch) => batch.id));
  return DB.batch_results
    .filter((result) => ids.has(result.batch_id) && PROPERTIES.get(METHODS.get(result.test_method_id).property_id).name === property)
    .map((result) => result.value);
};

// スランプは整数で出す
const slumpText = (value) => value.toFixed(0);

// 違う値は並べ、なければ「—」
const joinedText = (values) => [...new Set(values)].join("・") || "—";
const firstOf = (values) => values[0] ?? null;

const numberColumn = (key, label, valueOf, textOf) => ({
  label,
  className: "num",
  sortKey: key,
  sortValue: valueOf,
  text: (result) => (valueOf(result) === null ? "—" : textOf(valueOf(result), result)),
});

// 練った直後の項目の列。isListed が false の行は「—」
const freshColumn = (key, label, property, format = String, isListed = () => true) =>
  numberColumn(
    key,
    label,
    (row) => (isListed(row) ? firstOf(freshValuesOf(row, property)) : null),
    (value, row) => joinedText(freshValuesOf(row, property).map(format)),
  );

// merge の列は、同じ配合の行で 1 セルにまとめる
function concreteColumns() {
  // 桁はチャットの回答と同じ
  const metricColumn = (key, label, metric, valueOf) =>
    numberColumn(key, label, valueOf, (value) => metricText(metric, value));
  const mergedColumn = (column) => ({ ...column, merge: true });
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
    metricColumn(
      "conductivity",
      `${measureOf("conductivity").label}\n(${measureOf("conductivity").unit})`,
      "conductivity",
      (row) => fourWeekOf(row)?.conductivity ?? null,
    ),
  ];
}

// 同じ配合の続く行は、merge の列を 1 セルにまとめる（値が違う列は除く）。cellRows は rows と同じ順
function mergeMixCells(columns, rows, cellRows) {
  let start = 0;
  while (start < rows.length) {
    let end = start + 1;
    while (end < rows.length && rows[end].mix.id === rows[start].mix.id) end += 1;
    const span = cellRows.slice(start, end);
    [...span.at(-1).cells].forEach((cell) => cell.classList.add("data-mix-end"));
    // 左の列の位置が変わらないように、右から処理する
    for (let index = columns.length - 1; index >= 0 && span.length > 1; index -= 1) {
      if (!columns[index].merge) continue;
      const [first, ...others] = span.map((row) => row.cells[index]);
      if (others.some((cell) => cell.textContent !== first.textContent)) continue;
      first.rowSpan = span.length;
      first.classList.add("data-mix-end");
      if (index === 0) first.scope = "rowgroup";
      others.forEach((cell) => cell.remove());
    }
    start = end;
  }
}

// 種類の見出しの行（表の中に置く）
function createGroupRow(options, columnCount) {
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
    const shown = open ? sortItems(table.id, columns, rows) : [];
    const body = createTableBody(
      columns,
      shown.map((row) => columns.map((column) => column.text(row))),
    );
    if (!state.sort[table.id]) mergeMixCells(columns, shown, [...body.rows]);
    body.prepend(createGroupRow({ key, name: type.name, count: rows.length, open }, columns.length));
    table.append(body);
  });
  replaceKeepingScroll($("#property-groups"), [createFrame(table, true)]);
}

export { createWideTable, createFrame, replaceKeepingScroll, toggleMaximize, slumpText, renderPropertyList };
