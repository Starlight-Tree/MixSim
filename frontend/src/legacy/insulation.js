"use strict";

/* 物性データの「保温材」の画面。データは DB.insulation */

import "./wide-table.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.js を参照）
import { DB } from "./data.ts";
import {
  state, $, createElement, fillTable, createTableBody, sortItems, keepNoteTogether, createBar, createDotName,
  renderChoices, createGroup, niceStep, drawScatter, redrawOnResize,
} from "./script.js";
import { createWideTable, createFrame, replaceKeepingScroll } from "./wide-table.ts";

const INSULATION = DB.insulation;
const insulationTypeOf = () => INSULATION.types.find((type) => type.id === state.insulationType);
const insulationItemsOf = (typeId) => INSULATION.items.filter((item) => item.type === typeId);
// digits が null の項目は文字の値
const insulationText = (key, value) => {
  const { digits } = INSULATION.properties[key];
  if (value === null) return "—";
  return digits === null ? value : value.toFixed(digits);
};
const insulationLabel = (key) => {
  const { label, unit } = INSULATION.properties[key];
  return unit === null ? label : `${label}（${unit}）`;
};
// 比較とグラフの熱伝導率には、測定の平均温度を添える
const insulationTitle = (typeId, key) => {
  if (key !== "conductivity") return insulationLabel(key);
  const temperatures = [...new Set(insulationItemsOf(typeId).map((item) => item.mean_temperature))];
  return `${INSULATION.properties[key].label} ${temperatures.join("・")}℃（${INSULATION.properties[key].unit}）`;
};
// 熱抵抗は厚さ ÷ 熱伝導率の計算値。ない項目は null
const insulationValue = (item, key) =>
  key === "resistance" ? item.thickness / 1000 / item.conductivity : (item[key] ?? null);

// 4 つ目からは薄い色
const insulationColor = (item) => {
  const index = insulationItemsOf(item.type).indexOf(item);
  return index < 3 ? `var(--series-${index + 1})` : "var(--muted)";
};

const renderInsulationChoices = () =>
  renderChoices("insulationType", INSULATION.types.map((type) => ({ value: type.id, label: type.name })));

const insulationColumns = (keys, className, labelOf) => [
  { label: "保温材", className: "name-cell", sortKey: "name", sortValue: (item) => item.name },
  ...keys.map((key) => ({ label: labelOf(key), className, sortKey: key, sortValue: (item) => insulationValue(item, key) })),
];

// 「フォーム」の前で折り返せるように U+200B を入れる（style.css）
const breakableName = (name) => name.replaceAll("フォーム", "\u200Bフォーム");

/* ---------- 特性 ---------- */

// 計算で出す列は、名前に「計算値」と書く
function insulationHeadOf(key) {
  const { label, unit } = INSULATION.properties[key];
  const name = INSULATION.calculated.includes(key) ? `${label}の計算値` : label;
  return unit === null ? name : `${name}\n(${unit})`;
}

// 試験の項目が種類で違うので、表を分ける
const insulationPropertyColumns = (type) => [
  {
    label: "保温材",
    className: "data-name",
    sortKey: "name",
    sortValue: (item) => item.name,
    text: (item) => keepNoteTogether(breakableName(item.name)),
  },
  ...[...type.tests, ...INSULATION.conditions, ...INSULATION.calculated].map((name) => ({
    label: insulationHeadOf(name),
    className: INSULATION.properties[name].digits === null ? "" : "num",
    sortKey: name,
    sortValue: (item) => insulationValue(item, name),
    text: (item) => insulationText(name, insulationValue(item, name)),
  })),
];

function createInsulationTable(type) {
  const columns = insulationPropertyColumns(type);
  const table = createWideTable(`insulation-table-${type.id}`, `${type.name}の特性`, columns);
  table.append(
    createTableBody(
      columns,
      sortItems(table.id, columns, insulationItemsOf(type.id)).map((item) => columns.map((column) => column.text(item))),
    ),
  );
  return createFrame(table, false);
}

function renderInsulationList() {
  replaceKeepingScroll(
    $("#insulation-tables"),
    INSULATION.types.map((type) =>
      createGroup(
        {
          key: `insulation:${type.id}`,
          name: type.name,
          count: insulationItemsOf(type.id).length,
          note: `項目は ${type.jis} を参考`,
        },
        () => [createInsulationTable(type)],
      ),
    ),
  );
}

/* ---------- 比較 ---------- */

function renderInsulationCompare() {
  renderInsulationChoices();
  const type = insulationTypeOf();
  const items = insulationItemsOf(type.id);
  const maximum = (key) => Math.max(...items.map((item) => insulationValue(item, key) ?? 0));
  $("#insulation-compare-title").textContent = type.name;
  const columns = insulationColumns(type.metrics, "metric-cell", (key) => insulationTitle(type.id, key));
  fillTable(
    $("#insulation-compare-table"),
    columns,
    sortItems("insulation-compare-table", columns, items).map((item) => [
      createDotName(item.name, insulationColor(item)),
      ...type.metrics.map((key) => {
        const value = insulationValue(item, key);
        return createBar(insulationText(key, value), (value ?? 0) / maximum(key));
      }),
    ]),
  );
}

/* ---------- 相関グラフ ---------- */

// 横軸は密度
const INSULATION_CHARTS = [
  { id: "insulation-chart-conductivity", keyOf: () => "conductivity" },
  { id: "insulation-chart-main", keyOf: (type) => type.chart },
];

// 値の広がりに合う目盛りの間隔
const niceSpec = (values) => niceStep(Math.max(...values) - Math.min(...values) || Math.max(...values) || 1);

function renderInsulationChart(config) {
  const type = insulationTypeOf();
  const key = config.keyOf(type);
  $(`#${config.id}-title`).textContent = `密度と${insulationTitle(type.id, key)}`;
  const items = insulationItemsOf(type.id)
    .filter((item) => insulationValue(item, key) !== null)
    .sort((a, b) => a.density - b.density);
  drawScatter($(`#${config.id}`), {
    points: items.map((item) => ({
      x: item.density,
      y: item[key],
      color: insulationColor(item),
      group: item.name,
      label: item.short,
      lines: [
        item.name,
        ...["density", key].map((name) => `${INSULATION.properties[name].label} ${insulationText(name, item[name])} ${INSULATION.properties[name].unit}`),
      ],
    })),
    ariaLabel: `密度と${INSULATION.properties[key].label}の散布図。左右の矢印キーで点を順に読みます。値は下の表にもあります。`,
    xTitle: insulationLabel("density"),
    xSpec: niceSpec(items.map((item) => item.density)),
    // 強さは 0 から。ほかは差が分かる範囲
    ySpec: { ...niceSpec(items.map((item) => item[key])), fromZero: key === "compressive" },
  });
}

function renderInsulationRelation() {
  renderInsulationChoices();
  const type = insulationTypeOf();
  const items = insulationItemsOf(type.id);
  $("#insulation-legend").replaceChildren(
    ...items.map((item) => {
      const entry = createElement("li");
      entry.append(createDotName(item.name, insulationColor(item)));
      return entry;
    }),
  );
  const keys = ["density", "conductivity", type.chart];
  fillTable(
    $("#insulation-relation-table"),
    [
      { label: "保温材", className: "name-cell" },
      ...keys.map((key) => ({ label: insulationTitle(type.id, key).replace("（", "\n（"), className: "num" })),
    ],
    items.map((item) => [item.name, ...keys.map((key) => insulationText(key, insulationValue(item, key)))]),
  );
  INSULATION_CHARTS.forEach(renderInsulationChart);
}

INSULATION_CHARTS.forEach((config) => redrawOnResize(`#${config.id}`, () => renderInsulationChart(config)));

export { renderInsulationList, renderInsulationCompare, renderInsulationRelation };
