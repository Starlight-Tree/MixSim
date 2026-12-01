/* 相関グラフの近似直線。点の並びから最小二乗の直線を求める（DOM に触れない純関数）。傾向を見るための線で、予測のモデルではない */

type FitPoint = { x: number; y: number };

// 直線 y = slope × x + intercept。n は使った点の数、xMin と xMax は x の範囲、r2 は決定係数
export type LinearFit = { slope: number; intercept: number; r2: number; n: number; xMin: number; xMax: number };

// 近似に要る点の数の下限
export const MIN_FIT_POINTS = 3;

// 点が 3 つ未満、x が全部同じ、y が全部同じ（決定係数が決まらない）ときは null。数でない値の点は使わない
export function linearFit(points: readonly FitPoint[]): LinearFit | null {
  const used = points.filter((point) => Number.isFinite(point.x) && Number.isFinite(point.y));
  const n = used.length;
  if (n < MIN_FIT_POINTS) return null;
  const xs = used.map((point) => point.x);
  const ys = used.map((point) => point.y);
  const xMin = Math.min(...xs);
  const xMax = Math.max(...xs);
  if (xMin === xMax || Math.min(...ys) === Math.max(...ys)) return null;

  // 平均からの差で計算する（大きな値どうしの引き算で桁が落ちない）
  const meanX = xs.reduce((sum, value) => sum + value, 0) / n;
  const meanY = ys.reduce((sum, value) => sum + value, 0) / n;
  let sxx = 0;
  let sxy = 0;
  let syy = 0;
  used.forEach(({ x, y }) => {
    sxx += (x - meanX) ** 2;
    sxy += (x - meanX) * (y - meanY);
    syy += (y - meanY) ** 2;
  });
  if (sxx === 0 || syy === 0) return null;
  const slope = sxy / sxx;
  return { slope, intercept: meanY - slope * meanX, r2: (sxy * sxy) / (sxx * syy), n, xMin, xMax };
}

export const fitValueAt = (fit: LinearFit, x: number) => fit.slope * x + fit.intercept;

// 有効数字 digits 桁の文字（指数は使わない）
export function formatSignificant(value: number, digits = 3) {
  if (value === 0) return "0";
  const rounded = Number(value.toPrecision(digits));
  const decimals = Math.max(0, digits - 1 - Math.floor(Math.log10(Math.abs(rounded))));
  return rounded.toFixed(decimals);
}

// 「y = a x + b」の式（a・b は有効数字 3 桁。b が負なら「−」でつなぐ）
export function fitEquation(fit: LinearFit) {
  const intercept = formatSignificant(fit.intercept);
  const sign = intercept.startsWith("-") ? "−" : "+";
  return `y = ${formatSignificant(fit.slope)} x ${sign} ${intercept.replace(/^-/, "")}`;
}

// 直線のうち、縦軸の範囲 [yMin, yMax] の内側にある部分（x の範囲の内側だけ）。内側になければ null
export function clipFitToRange(fit: LinearFit, yMin: number, yMax: number) {
  let from = fit.xMin;
  let to = fit.xMax;
  if (fit.slope === 0) {
    return fit.intercept >= yMin && fit.intercept <= yMax ? { x1: from, x2: to } : null;
  }
  // y が yMin と yMax になる x の間が、範囲の内側
  const atMin = (yMin - fit.intercept) / fit.slope;
  const atMax = (yMax - fit.intercept) / fit.slope;
  from = Math.max(from, Math.min(atMin, atMax));
  to = Math.min(to, Math.max(atMin, atMax));
  return from < to ? { x1: from, x2: to } : null;
}
