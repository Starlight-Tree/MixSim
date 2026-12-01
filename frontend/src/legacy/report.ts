"use strict";

/* チャットの回答の部品: 数値の書き方・結論の文・グラフ（強度の伸び方と配合の位置）。値はすべて架空 */

import "./detail.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import { DB } from "./data.ts";
import {
  CONDUCTIVITY_UNIT, CONDUCTIVITY_TEMPERATURE, CONDUCTIVITY_HEADING, HIT_RADIUS, CURINGS, mixTypeName, curingLabel,
  RESULTS, unitsOf, airDryMoistureOf, airDryGravityOf, costPerM3Of, createSvg, fillTable, niceStep,
  nearestIndex, bindChartReader,
} from "./script.ts";
import { failedTargetsOf } from "./plan.ts";
import { createChatButton, chatConditionLabel } from "./simulate.ts";
import { createElement, required } from "./dom.ts";
import type { Cell, Column, Mix, ReportMix } from "./types.ts";

const REPORT = DB.chat_settings;
const REPORT_BY_TYPE: Record<number, { axes: string[] }> = REPORT.by_type;
const reportSettingsOf = (typeId: number) => REPORT_BY_TYPE[typeId] ?? REPORT.other_type;

// 回答に出す項目と、その値。cost は材料費
type ReportKey = "strength" | "conductivity" | "gravity" | "airDryGravity" | "cost";
type ReportValues = { mix: ReportMix } & Record<ReportKey, number | null>;
// 目標。強度と熱伝導率だけが目標になる。未回答・条件なしは null
type ReportTarget = { strength: number | null; conductivity: number | null } & Partial<Record<ReportKey, number | null>>;
// 結果を出す養生と材齢
type ReportCondition = { curingId: number; age: number };
type ReportMetric = { label: string; unit: string; heading?: string; spoken?: string; format: (value: number) => string };

const formatFixed = (digits: number) => (value: number) =>
  value.toLocaleString("ja-JP", { minimumFractionDigits: digits, maximumFractionDigits: digits });

// 値の大きさで桁を変える
const formatBySize = (limit: number, small: number, large: number) => (value: number) =>
  formatFixed(value < limit ? small : large)(value);
const REPORT_METRICS: Record<ReportKey, ReportMetric> = {
  strength: { label: "圧縮強度", unit: "N/mm²", format: formatBySize(10, 2, 1) },
  // label は文の呼び名、heading は列と軸の名前、spoken は値を 1 つ答える文の名前
  conductivity: {
    label: "熱伝導率",
    heading: CONDUCTIVITY_HEADING,
    spoken: `熱伝導率（平均温度 ${CONDUCTIVITY_TEMPERATURE}℃）`,
    unit: CONDUCTIVITY_UNIT,
    format: formatBySize(1, 3, 2),
  },
  gravity: { label: "絶乾比重", unit: "水=1", format: formatBySize(1, 3, 2) },
  airDryGravity: { label: "気乾比重", unit: "−", format: formatBySize(1, 3, 2) },
  cost: { label: "材料費", unit: "円/m³", format: formatFixed(0) },
};
const REPORT_KEYS = Object.keys(REPORT_METRICS) as ReportKey[];
// 文字の名前から、回答に出す項目へ（ない名前なら止める）
const reportKeyOf = (key: string) => required(REPORT_KEYS.find((name) => name === key), `回答の項目「${key}」`);
const isReportKey = (key: string): key is ReportKey => REPORT_KEYS.some((name) => name === key);
const metricOf = (key: string) => REPORT_METRICS[reportKeyOf(key)];
const metricText = (key: string, value: number | null) => (value === null ? "—" : metricOf(key).format(value));
const headingOf = (key: string) => metricOf(key).heading ?? metricOf(key).label;

/* ---------- 値 ---------- */

// その養生と材齢の測定値（なければ null）
function reportValuesOf(mix: Mix, { curingId, age }: ReportCondition): ReportValues | null {
  const measured = RESULTS.find((result) => result.mix.id === mix.id && result.curing.id === curingId && result.age === age);
  if (!measured) return null;
  return {
    mix,
    gravity: measured.gravity,
    // 気乾の含水率は 28 日の値だけ
    airDryGravity: age === 28 ? airDryGravityOf(measured.gravity, airDryMoistureOf(mix.id, curingId)) : null,
    strength: measured.strength,
    conductivity: measured.conductivity,
    cost: costPerM3Of(unitsOf(mix.id)),
  };
}

// かっこの中だけを点の名前にする
const shortMixName = (mix: ReportMix) => mix.name.match(/（([^（）]+)）$/)?.[1] ?? mix.name;

/* ---------- 部品 ---------- */

function createReportSection(title: string, ...content: Node[]) {
  const section = createElement("section", "report-section");
  section.append(createElement("h3", "report-title", title), ...content);
  return section;
}

const createNote = (text: string) => createElement("p", "report-note", text);

function createReportTable(label: string, columns: Column[], rows: Cell[][], className = "") {
  const scroll = createElement("div", "table-scroll");
  const table = createElement("table", `ranking report-table ${className}`.trim());
  table.setAttribute("aria-label", label);
  fillTable(table, columns, rows);
  scroll.append(table);
  return scroll;
}

function createTableView(label: string, columns: Column[], rows: Cell[][]) {
  const details = createElement("details", "table-view");
  details.append(createElement("summary", "", "値を表で見る"), createReportTable(label, columns, rows));
  return details;
}

// mark は見本の形（CSS の report-key--*）
function createKeys(items: { mark: string; text: string }[]) {
  const list = createElement("ul", "report-keys");
  items.forEach(({ mark, text }) => {
    const item = createElement("li");
    const key = createElement("span", `report-key report-key--${mark}`);
    key.setAttribute("aria-hidden", "true");
    item.append(key, text);
    list.append(item);
  });
  return list;
}

/* ---------- 結論の文 ---------- */

const targetLabelOf = (key: string) => (key === "strength" ? "強度" : metricOf(key).label);

// 目標に届かないときの文（届けば空）
function failedSentenceOf(subject: string, plan: ReportValues, target: ReportTarget) {
  const failed = failedTargetsOf(plan, target);
  if (!failed.length) return "";
  const names = failed.map(({ key }) => targetLabelOf(key)).join("と");
  const details = failed.map(
    ({ key, sense }) =>
      `${targetLabelOf(key)}は ${metricText(key, plan[reportKeyOf(key)])}（目標 ${required(target[reportKeyOf(key)], "目標の値").toLocaleString("ja-JP")} ${sense}）`,
  );
  return `${subject}は、目標の${names}に届きません。${details.join("、")}です。`;
}

// 結論を太字にする
function createSummary(headline: string, detail = "") {
  const summary = createElement("p", "report-summary");
  summary.append(createElement("strong", "", headline), detail);
  return summary;
}

const formatSmall = (value: number | null) => (value === null ? "—" : value < 1 ? formatFixed(2)(value) : formatFixed(0)(value));

/* ---------- グラフの共通 ---------- */

const REPORT_CHART_WIDTH = 720;
const REPORT_CHART_HEIGHT = 280;
// 上の余白は、縦軸の見出しと目盛りが重ならない高さ
const REPORT_MARGIN = { top: 34, right: 24, bottom: 44, left: 48 };

// low〜high を含む目盛り
type Scale = { min: number; max: number; ticks: number[]; format: (value: number) => string };
function niceScale(low: number, high: number): Scale {
  const { step, digits } = niceStep(high - low || Math.abs(high) || 1);
  const first = Math.floor(low / step + 1e-9);
  const last = Math.ceil(high / step - 1e-9);
  const ticks = Array.from({ length: last - first + 1 }, (_, index) => (first + index) * step);
  return { min: first * step, max: last * step, ticks, format: formatFixed(digits) };
}

function createPlot(label: string, xScale: Scale, yScale: Scale, xTitle: string, yTitle: string) {
  const width = REPORT_CHART_WIDTH;
  const height = REPORT_CHART_HEIGHT;
  const plotWidth = width - REPORT_MARGIN.left - REPORT_MARGIN.right;
  const plotHeight = height - REPORT_MARGIN.top - REPORT_MARGIN.bottom;
  const x = (value: number) => REPORT_MARGIN.left + (plotWidth * (value - xScale.min)) / (xScale.max - xScale.min);
  const y = (value: number) => REPORT_MARGIN.top + plotHeight * (1 - (value - yScale.min) / (yScale.max - yScale.min));
  const svg = createSvg("svg", { viewBox: `0 0 ${width} ${height}`, tabindex: 0, role: "img", "aria-label": label });

  const grid = createSvg("g");
  yScale.ticks.forEach((tick, index) => {
    grid.append(
      createSvg("line", { class: index === 0 ? "axis" : "grid", x1: x(xScale.min), x2: x(xScale.max), y1: y(tick), y2: y(tick) }),
      createSvg("text", { x: x(xScale.min) - 8, y: y(tick) + 4, "text-anchor": "end" }, yScale.format(tick)),
    );
  });
  xScale.ticks.forEach((tick) => {
    grid.append(createSvg("text", { x: x(tick), y: y(yScale.min) + 18, "text-anchor": "middle" }, xScale.format(tick)));
  });
  grid.append(
    createSvg("text", { x: REPORT_MARGIN.left + plotWidth / 2, y: height - 4, "text-anchor": "middle" }, xTitle),
    createSvg("text", { x: 4, y: 12 }, yTitle),
  );
  svg.append(grid);
  return { svg, x, y };
}

// 吹き出し付きのグラフ。byX は横の位置だけで点を選ぶ
type TipPoint = { cx: number; cy: number; lines: string[] };
function withChartTip(svg: SVGSVGElement, points: TipPoint[], byX = false) {
  const container = createElement("div", "chart report-chart");
  const tip = createElement("div", "chart-tip");
  tip.hidden = true;
  tip.setAttribute("aria-hidden", "true");
  const cursor = createSvg("circle", { class: "report-cursor", r: 8, visibility: "hidden" });
  svg.append(cursor);

  bindChartReader(svg, {
    lines: points.map((point) => point.lines),
    indexAt(event) {
      const box = svg.getBoundingClientRect();
      const scale = box.width / REPORT_CHART_WIDTH;
      const px = (event.clientX - box.left) / scale;
      const py = (event.clientY - box.top) / scale;
      return byX
        ? nearestIndex(points, (point) => Math.abs(point.cx - px), Infinity)
        : nearestIndex(points, (point) => Math.hypot(point.cx - px, point.cy - py), HIT_RADIUS);
    },
    show(index) {
      const point = required(points[index], "点");
      cursor.setAttribute("cx", String(point.cx));
      cursor.setAttribute("cy", String(point.cy));
      cursor.setAttribute("visibility", "visible");
      tip.replaceChildren(...point.lines.map((line) => createElement("span", "", line)));
      tip.hidden = false;
      const scale = svg.getBoundingClientRect().width / REPORT_CHART_WIDTH;
      const cx = point.cx * scale;
      const cy = point.cy * scale;
      const left = cx + 14 + tip.offsetWidth > container.clientWidth ? cx - 14 - tip.offsetWidth : cx + 14;
      tip.style.left = `${Math.max(0, left)}px`;
      tip.style.top = `${Math.max(0, cy - tip.offsetHeight - 6)}px`;
    },
    hide() {
      tip.hidden = true;
      cursor.setAttribute("visibility", "hidden");
    },
  });

  container.append(svg, tip);
  return container;
}

/* ---------- 強度の伸び方 ---------- */

// 材齢 7 日と 28 日の 2 点を通る曲線 S(t) = t / (a + b t)。予測モデルではない
type StrengthPoint = { age: number; value: number };
function strengthCurveOf(early: StrengthPoint, late: StrengthPoint) {
  const b = (late.age / late.value - early.age / early.value) / (late.age - early.age);
  const a = early.age / early.value - b * early.age;
  return (age: number) => age / (a + b * age);
}

function strengthPointsOf(mix: ReportMix, curingId: number): StrengthPoint[] {
  return RESULTS.flatMap((result) =>
    result.mix.id === mix.id && result.curing.id === curingId && result.strength !== null
      ? [{ age: result.age, value: result.strength }]
      : [],
  );
}

// override は、提案の配合の材齢ごとの強度
function createStrengthSection(mix: ReportMix, condition: ReportCondition, target: ReportTarget, override: StrengthPoint[] | null = null) {
  const known = override ?? strengthPointsOf(mix, condition.curingId);
  const curing = curingLabel(required(CURINGS.get(condition.curingId), `養生 ${condition.curingId}`));
  const title = `強度の伸び方（${curing}）`;
  if (known.length < 2) return createReportSection(title, createNote("曲線を引くには、2 つの材齢の値が必要です。"));

  const predict = strengthCurveOf(required(known[0], "最初の点"), required(known[known.length - 1], "最後の点"));
  const days = Array.from({ length: 28 }, (_, index) => index + 1);
  const upper = (age: number) => predict(age) * (1 + REPORT.strength_band);
  const lower = (age: number) => predict(age) * (1 - REPORT.strength_band);
  const limit = target.strength;
  const format = REPORT_METRICS.strength.format;
  const xScale: Scale = { min: 0, max: 28, ticks: [1, 3, 7, 14, 21, 28], format: String };
  const yScale = niceScale(0, Math.max(upper(28), ...known.map((point) => point.value), limit ?? 0));
  const { svg, x, y } = createPlot(
    `${mix.name}の圧縮強度の伸び方。左右の矢印キーで材齢ごとの値を読みます。値は下の表にもあります。`,
    xScale,
    yScale,
    "材齢（日）",
    "圧縮強度（N/mm²）",
  );

  const ages = [0, ...days];
  const line = (of: (age: number) => number, list: number[]) => list.map((age) => `${x(age)},${y(age === 0 ? 0 : of(age))}`);
  svg.append(
    createSvg("polygon", { class: "report-band", points: [...line(upper, ages), ...line(lower, [...ages].reverse())].join(" ") }),
    createSvg("polyline", { class: "report-line", points: line(predict, ages).join(" ") }),
  );
  if (limit !== null) {
    svg.append(
      createSvg("line", { class: "report-goal", x1: x(0), x2: x(28), y1: y(limit), y2: y(limit) }),
      createSvg("text", { class: "point-label", x: x(28), y: y(limit) + 16, "text-anchor": "end" }, `目標 ${limit} 以上`),
    );
  }
  known.forEach((point) => {
    svg.append(
      createSvg("circle", { class: "report-dot is-selected", cx: x(point.age), cy: y(point.value), r: 6 }),
      createSvg("text", { class: "point-label", x: x(point.age) - 8, y: y(point.value) - 10, "text-anchor": "end" }, format(point.value)),
    );
  });

  const knownAt = (age: number) => known.find((point) => point.age === age);
  const tips = days.map((age) => {
    const value = knownAt(age);
    return {
      cx: x(age),
      cy: y(predict(age)),
      lines: [
        `材齢 ${age} 日`,
        ...(value ? [`値 ${format(value.value)} N/mm²`] : []),
        `曲線 ${format(predict(age))}（${format(lower(age))}〜${format(upper(age))}）`,
      ],
    };
  });

  const band = `±${Math.round(REPORT.strength_band * 100)}%`;
  return createReportSection(
    title,
    withChartTip(svg, tips, true),
    createKeys([
      { mark: "dot", text: "配合の値" },
      { mark: "dash", text: "曲線" },
      { mark: "band", text: `曲線の ${band}` },
      ...(limit !== null ? [{ mark: "goal", text: "目標" }] : []),
    ]),
    createNote(`曲線は ${known.length} 点を通るように引いた線で、予測モデルではありません。幅の ${band} は固定です。`),
    createTableView(
      "材齢ごとの圧縮強度",
      [
        { label: "材齢（日）" },
        { label: "値 (N/mm²)", className: "num" },
        { label: "曲線", className: "num" },
        { label: "幅", className: "num" },
      ],
      [1, 3, 7, 14, 28].map((age) => {
        const value = knownAt(age);
        return [
          String(age),
          value ? format(value.value) : "—",
          format(predict(age)),
          `${format(lower(age))}〜${format(upper(age))}`,
        ];
      }),
    ),
  );
}

/* ---------- 配合の位置 ---------- */

// パレート: 横の値がより低く、強度もより高い配合がほかにない点
// 横の値と強度の両方がある点
type Shown<Key extends ReportKey> = ReportValues & Record<Key | "strength", number>;
const frontOf = <Key extends ReportKey>(points: Shown<Key>[], key: Key) =>
  points
    .filter(
      (point) =>
        !points.some(
          (other) =>
            other !== point &&
            other[key] <= point[key] &&
            other.strength >= point.strength &&
            (other[key] < point[key] || other.strength > point.strength),
        ),
    )
    .sort((a, b) => a[key] - b[key]);

// 文字が占める範囲の目安
type Anchor = "start" | "middle" | "end";
type Box = { left: number; right: number; top: number; bottom: number };
function textBoxOf(x: number, baseline: number, text: string, anchor: Anchor = "start"): Box {
  const width = [...text].reduce((sum, letter) => sum + (letter.charCodeAt(0) < 128 ? 7 : 12), 0);
  const left = x - width * { start: 0, middle: 0.5, end: 1 }[anchor];
  return { left, right: left + width, top: baseline - 12, bottom: baseline + 4 };
}

const boxesOverlap = (a: Box, b: Box) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;
const boxCoversDot = (box: Box, { cx, cy, r }: { cx: number; cy: number; r: number }) => cx + r > box.left && cx - r < box.right && cy + r > box.top && cy - r < box.bottom;

// 点の名前は、ほかの名前・点・目盛りに重ならない最初の候補に置く（選んだ配合は上を先に試す）
type Mark = { point: ReportValues; chosen: boolean; cx: number; cy: number; r: number; text: string };
type LabelPlace = { attributes: { x: number; y: number; "text-anchor": Anchor }; box: Box };
function placePointLabels(marks: Mark[], taken: Box[], plotBottom: number) {
  const placed = [...taken];
  const labels = new Map<Mark, LabelPlace["attributes"]>();
  [...marks]
    .sort((a, b) => Number(a.chosen) - Number(b.chosen) || a.cx - b.cx)
    .forEach((mark) => {
      const offsets = mark.chosen ? [-11, 18, -25, 32, -39] : [18, -11, 32, -25, -39];
      // 左右に加え、近い上下は真上・真下も試す
      const candidates = offsets.flatMap((offset): LabelPlace[] => {
        const sides: [Anchor, number, number][] = [["start", 10, offset], ["end", -10, offset]];
        if (offset === -11) sides.push(["middle", 0, -14]);
        if (offset === 18) sides.push(["middle", 0, 22]);
        return sides.map(([anchor, dx, dy]) => {
          const x = mark.cx + dx;
          const y = mark.cy + dy;
          return { attributes: { x, y, "text-anchor": anchor }, box: textBoxOf(x, y, mark.text, anchor) };
        });
      });
      // 左は目盛りとのすき間まで使う
      const inside = ({ box }: LabelPlace) =>
        box.left >= REPORT_MARGIN.left - 6 && box.right <= REPORT_CHART_WIDTH && box.top >= 0 && box.bottom <= plotBottom + 4;
      const clear = ({ box }: LabelPlace) => !placed.some((other) => boxesOverlap(box, other));
      const chosenPlace =
        candidates.find((item) => inside(item) && clear(item) && !marks.some((other) => boxCoversDot(item.box, other))) ??
        candidates.find((item) => inside(item) && clear(item)) ??
        required(candidates[0], "名前の置き場");
      placed.push(chosenPlace.box);
      labels.set(mark, chosenPlace.attributes);
    });
  return labels;
}

const CHOSEN_NOTE = "選んだ配合";

function createPositionChart<Key extends ReportKey>(points: ReportValues[], selected: ReportMix, key: Key, target: ReportTarget) {
  const shown = points.filter((point): point is Shown<Key> => point[key] !== null && point.strength !== null);
  const { unit } = REPORT_METRICS[key];
  const label = headingOf(key);
  // 材料費と比重は目標にできない
  const goalX = target[key] ?? null;
  const goalY = target.strength;
  const xs = [...shown.map((point) => point[key]), ...(goalX === null ? [] : [goalX])];
  const pad = (Math.max(...xs) - Math.min(...xs)) * 0.12 || Math.max(...xs) * 0.1;
  const xScale = niceScale(Math.max(0, Math.min(...xs) - pad), Math.max(...xs) + pad);
  const yScale = niceScale(0, Math.max(...shown.map((point) => point.strength), goalY ?? 0) * 1.12);
  const { svg, x, y } = createPlot(
    `${label}と圧縮強度の散布図。左右の矢印キーで点を順に読みます。値は下の表にもあります。`,
    xScale,
    yScale,
    `${label}（${unit}）　← 低いほどよい`,
    "圧縮強度（N/mm²）　↑ 高いほどよい",
  );

  if (goalX !== null || goalY !== null) {
    const right = goalX === null ? x(xScale.max) : x(goalX);
    const bottom = goalY === null ? y(yScale.min) : y(goalY);
    svg.append(
      createSvg("rect", { class: "report-area", x: x(xScale.min), y: y(yScale.max), width: right - x(xScale.min), height: bottom - y(yScale.max) }),
      createSvg("text", { x: x(xScale.min) + 8, y: y(yScale.max) + 16 }, "目標の範囲"),
    );
  }

  const front = frontOf(shown, key);
  // 階段の形
  const steps = front.flatMap((point, index) =>
    index === 0 ? [`${x(point[key])},${y(point.strength)}`] : [`${x(point[key])},${y(required(front[index - 1], "前の点").strength)}`, `${x(point[key])},${y(point.strength)}`],
  );
  svg.append(createSvg("polyline", { class: "report-front", points: steps.join(" ") }));

  const marks: Mark[] = shown.map((point) => {
    const chosen = point.mix.id === selected.id;
    return {
      point,
      chosen,
      cx: x(point[key]),
      cy: y(point.strength),
      r: chosen ? 8 : 6,
      text: `${shortMixName(point.mix)}${chosen ? `（${CHOSEN_NOTE}）` : ""}`,
    };
  });
  const area = goalX === null && goalY === null ? [] : [textBoxOf(x(xScale.min) + 8, y(yScale.max) + 16, "目標の範囲")];
  const labels = placePointLabels(marks, area, y(yScale.min));

  // 選んだ配合は最後（上）に描く
  [...marks].sort((a, b) => Number(a.chosen) - Number(b.chosen)).forEach((mark) => {
    const { chosen, cx, cy, r, text } = mark;
    svg.append(createSvg("circle", { class: chosen ? "report-dot is-selected" : "report-dot", cx, cy, r }));
    svg.append(createSvg("text", { class: chosen ? "point-label" : "", ...labels.get(mark) }, text));
  });

  const tips = [...shown]
    .sort((a, b) => a[key] - b[key])
    .map((point) => ({
      cx: x(point[key]),
      cy: y(point.strength),
      lines: [
        point.mix.name,
        `圧縮強度 ${metricText("strength", point.strength)} N/mm²`,
        `${label} ${metricText(key, point[key])} ${unit}`,
      ],
    }));
  return withChartTip(svg, tips);
}

// proposed は提案の配合の点
function createPositionSection(mix: ReportMix, condition: ReportCondition, target: ReportTarget, proposed: ReportValues | null = null) {
  const points = [
    ...DB.mixes
      .filter((item) => item.mix_type_id === mix.mix_type_id)
      .flatMap((item) => reportValuesOf(item, condition) ?? []),
    ...(proposed ? [proposed] : []),
  ];
  const holder = createElement("div");
  const axes = reportSettingsOf(mix.mix_type_id).axes.filter(isReportKey);
  const choices = createElement("div", "report-axes");
  choices.setAttribute("role", "group");
  choices.setAttribute("aria-label", "横軸");
  choices.append(createElement("span", "report-axes__label", "横軸"));
  const draw = (key: ReportKey) => {
    holder.replaceChildren(createPositionChart(points, mix, key, target));
    choices.querySelectorAll<HTMLElement>("button").forEach((button) => button.setAttribute("aria-pressed", String(button.dataset.key === key)));
  };
  axes.forEach((key) => {
    const button = createChatButton(REPORT_METRICS[key].label, "chip report-axis", () => draw(key));
    button.dataset.key = key;
    choices.append(button);
  });
  // 目標の範囲は、目標があるときだけ
  const legend = createElement("div");
  const drawLegend = (key: ReportKey) => {
    const hasArea = target.strength !== null || (target[key] ?? null) !== null;
    legend.replaceChildren(
      createKeys([
        { mark: "selected", text: CHOSEN_NOTE },
        ...(points.some((point) => point.mix.id !== mix.id) ? [{ mark: "filled", text: "ほかの配合" }] : []),
        ...(points.length > 1 ? [{ mark: "front", text: "より良い配合がない線" }] : []),
        ...(hasArea ? [{ mark: "area", text: "目標の範囲" }] : []),
      ]),
    );
  };
  const drawAll = (key: ReportKey) => {
    draw(key);
    drawLegend(key);
  };
  choices.querySelectorAll<HTMLElement>("button").forEach((button) =>
    button.addEventListener("click", () => drawLegend(reportKeyOf(required(button.dataset.key, "横軸の名前")))),
  );
  drawAll(required(axes[0], "横軸"));

  // 表は全部の値を出す
  const columns: ReportKey[] = ["strength", "conductivity", "cost", "gravity"];
  return createReportSection(
    `同じ種類の中の位置（${mixTypeName(mix)}・${chatConditionLabel(condition)}）`,
    // 横軸が 1 つなら切り替えを出さない
    ...(axes.length > 1 ? [choices] : []),
    holder,
    legend,
    createNote(
      points.length > 1
        ? "線は、横の値がもっと低く、強度ももっと高い配合がほかにない点を結びます（パレート）。"
        : "同じ種類の配合が 1 件だけなので、比べる相手はありません。",
    ),
    createTableView(
      "同じ種類の配合の値",
      [
        { label: "配合", className: "name-cell" },
        ...columns.map((key) => ({ label: headingOf(key), className: "num" })),
      ],
      points.map((point) => [shortMixName(point.mix), ...columns.map((key) => metricText(key, point[key]))]),
    ),
  );
}

/* ---------- 前の結果との差 ---------- */

// 表の桁で丸めてから引く
function differenceCells(from: number | null, to: number | null, format: (value: number) => string) {
  if (from === null || to === null) return "—";
  const rounded = (value: number) => Number(format(value).replaceAll(",", ""));
  const diff = rounded(to) - rounded(from);
  if (Math.abs(diff) < 1e-9) return "±0";
  // 1% 未満は割合を出さない
  const ratio = rounded(from) === 0 ? 0 : Math.abs(Math.round((diff / rounded(from)) * 100));
  const percent = ratio ? `（${diff > 0 ? "+" : "−"}${ratio}%）` : "";
  return `${diff > 0 ? "+" : "−"}${format(Math.abs(diff))}${percent}`;
}

export type { ReportCondition, ReportKey, ReportTarget, ReportValues };
export {
  REPORT, formatFixed, REPORT_METRICS, metricText, headingOf, reportValuesOf, shortMixName, createReportSection,
  createNote, createReportTable, failedSentenceOf, createSummary, formatSmall, createStrengthSection,
  createPositionSection, differenceCells,
};
