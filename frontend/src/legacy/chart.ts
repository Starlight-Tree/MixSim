"use strict";

/* グラフの部品: 目盛り・点の読み取り（ポインターと矢印キー）・散布図。相関グラフ（script.ts）・保温材の画面（insulation.ts）・レポートの図（report.ts）が使う。
   このファイルは、読み込みのときには何も実行しない（関数と数値の定数だけ。script.ts より先に読み込まれるので、一番外側で script.ts の値を読まない） */

import { statusLine } from "./script.ts";
import { createElement, createSvg, required } from "./dom.ts";
import { clipFitToRange, fitValueAt } from "./fit.ts";
import type { LinearFit } from "./fit.ts";

const CHART_HEIGHT = 280;
export const HIT_RADIUS = 24;

function getAxis(values: number[], step: number, fromZero: boolean) {
  let low = fromZero ? 0 : Math.floor(Math.min(...values) / step + 1e-9);
  let high = Math.ceil(Math.max(...values) / step - 1e-9);
  // 値が 1 つの目盛りにちょうど乗ると幅が 0 になり、位置を計算できない。1 目盛りずつ広げる
  if (low === high) {
    high += 1;
    if (!fromZero) low -= 1;
  }
  const ticks = [];
  for (let index = low; index <= high; index += 1) ticks.push(index * step);
  return { min: low * step, max: high * step, ticks };
}

// 区間が count くらいになる切りのよい間隔（1・2・5 の 10 の累乗倍）と小数の桁
export function niceStep(span: number, count = 5) {
  const rough = span / count;
  const power = 10 ** Math.floor(Math.log10(rough));
  const step = required([1, 2, 5, 10].map((times) => times * power).find((candidate) => candidate >= rough), "目盛りの間隔");
  return { step, digits: Math.max(0, -Math.floor(Math.log10(step) + 1e-9)) };
}

// limit 以内で最も近い点の番号（なければ -1）
export function nearestIndex<Item>(items: Item[], distanceOf: (item: Item) => number, limit: number) {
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
export function bindChartReader(svg: SVGSVGElement, { lines, indexAt, show, hide }: ChartReader) {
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
export function drawScatter(container: HTMLElement, { points, ariaLabel, xTitle, xSpec, ySpec, fit }: Scatter) {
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
