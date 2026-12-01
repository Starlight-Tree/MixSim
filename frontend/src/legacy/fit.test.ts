import { describe, expect, it } from 'vitest';
import { clipFitToRange, fitEquation, fitValueAt, formatSignificant, linearFit, type LinearFit } from './fit.ts';

const line = (slope: number, intercept: number, xs: number[]) => xs.map((x) => ({ x, y: slope * x + intercept }));

describe('linearFit', () => {
  it('ちょうど直線の上の点は、その直線と決定係数 1 になる', () => {
    const fit = linearFit(line(2, 1, [1, 2, 3, 4]));
    expect(fit).not.toBeNull();
    expect(fit?.slope).toBeCloseTo(2, 10);
    expect(fit?.intercept).toBeCloseTo(1, 10);
    expect(fit?.r2).toBeCloseTo(1, 10);
    expect(fit).toMatchObject({ n: 4, xMin: 1, xMax: 4 });
  });

  it('右下がりの直線も求まる。点の順は関係しない', () => {
    const fit = linearFit(line(-3, 10, [4, 1, 3, 2]));
    expect(fit?.slope).toBeCloseTo(-3, 10);
    expect(fit?.intercept).toBeCloseTo(10, 10);
    expect(fit?.r2).toBeCloseTo(1, 10);
    expect(fit).toMatchObject({ xMin: 1, xMax: 4 });
  });

  it('ばらつきのある点は、最小二乗の値になる（手計算: 傾き 0.9・切片 1.3・R² 0.81）', () => {
    const fit = linearFit([
      { x: 1, y: 2 },
      { x: 2, y: 3 },
      { x: 3, y: 5 },
      { x: 4, y: 4 },
      { x: 5, y: 6 },
    ]);
    expect(fit?.slope).toBeCloseTo(0.9, 10);
    expect(fit?.intercept).toBeCloseTo(1.3, 10);
    expect(fit?.r2).toBeCloseTo(0.81, 10);
    expect(fit?.n).toBe(5);
  });

  it('決定係数は 1 − 残差の二乗和 ÷ 全体の二乗和と同じ', () => {
    const points = [
      { x: 0.43, y: 1.1 },
      { x: 0.53, y: 2.4 },
      { x: 0.41, y: 0.9 },
      { x: 0.75, y: 4.2 },
    ];
    const fit = linearFit(points) as LinearFit;
    const mean = points.reduce((sum, point) => sum + point.y, 0) / points.length;
    const residual = points.reduce((sum, point) => sum + (point.y - fitValueAt(fit, point.x)) ** 2, 0);
    const total = points.reduce((sum, point) => sum + (point.y - mean) ** 2, 0);
    expect(fit.r2).toBeCloseTo(1 - residual / total, 10);
  });

  it('点が 3 つ未満なら null、3 つなら求まる', () => {
    expect(linearFit([])).toBeNull();
    expect(linearFit(line(2, 1, [1]))).toBeNull();
    expect(linearFit(line(2, 1, [1, 2]))).toBeNull();
    expect(linearFit(line(2, 1, [1, 2, 3]))?.n).toBe(3);
  });

  it('x が全部同じ、または y が全部同じなら null（分散 0）', () => {
    expect(
      linearFit([
        { x: 1, y: 1 },
        { x: 1, y: 2 },
        { x: 1, y: 3 },
      ]),
    ).toBeNull();
    expect(linearFit(line(0, 5, [1, 2, 3]))).toBeNull();
    // 丸め誤差で平均がずれる値（0.1 を 3 つ）でも、y が全部同じなら null
    expect(linearFit(line(0, 0.1, [1, 2, 3]))).toBeNull();
  });

  it('数でない値の点は使わない。残りが 3 つ未満なら null', () => {
    const withBad = [...line(2, 1, [1, 2, 3]), { x: Number.NaN, y: 1 }, { x: 4, y: Number.POSITIVE_INFINITY }];
    expect(linearFit(withBad)?.n).toBe(3);
    expect(linearFit([...line(2, 1, [1, 2]), { x: Number.NaN, y: 1 }])).toBeNull();
  });

  it('値の大きさが違っても同じ直線になる（平均からの差で計算する）', () => {
    const fit = linearFit(line(1e-3, 5, [1e6, 1e6 + 1, 1e6 + 2, 1e6 + 3]));
    expect(fit?.slope).toBeCloseTo(1e-3, 8);
    expect(fit?.r2).toBeCloseTo(1, 6);
  });
});

describe('formatSignificant', () => {
  it('有効数字 3 桁にする。指数は使わない', () => {
    expect(formatSignificant(14.234)).toBe('14.2');
    expect(formatSignificant(-3.2149)).toBe('-3.21');
    expect(formatSignificant(0.012345)).toBe('0.0123');
    expect(formatSignificant(1234.5)).toBe('1230');
    expect(formatSignificant(0.0000123)).toBe('0.0000123');
    expect(formatSignificant(2)).toBe('2.00');
  });

  it('繰り上がっても 3 桁を保つ。0 は 0', () => {
    expect(formatSignificant(9.996)).toBe('10.0');
    expect(formatSignificant(0.99996)).toBe('1.00');
    expect(formatSignificant(0)).toBe('0');
    expect(formatSignificant(-0)).toBe('0');
  });
});

describe('fitEquation', () => {
  const make = (slope: number, intercept: number): LinearFit => ({ slope, intercept, r2: 1, n: 3, xMin: 0, xMax: 1 });

  it('y = a x + b の形。切片が負なら「−」でつなぐ', () => {
    expect(fitEquation(make(14.234, -3.2149))).toBe('y = 14.2 x − 3.21');
    expect(fitEquation(make(2, 1))).toBe('y = 2.00 x + 1.00');
    expect(fitEquation(make(-0.456, 0.789))).toBe('y = -0.456 x + 0.789');
  });
});

describe('clipFitToRange', () => {
  const fit: LinearFit = { slope: 2, intercept: 1, r2: 1, n: 4, xMin: 1, xMax: 4 };

  it('縦軸の範囲の内側なら、x の範囲いっぱい（外へ延ばさない）', () => {
    expect(clipFitToRange(fit, 0, 100)).toEqual({ x1: 1, x2: 4 });
  });

  it('縦軸の範囲を出る部分は切る', () => {
    const clipped = clipFitToRange(fit, 4, 6);
    expect(clipped?.x1).toBeCloseTo(1.5, 10);
    expect(clipped?.x2).toBeCloseTo(2.5, 10);
    const above = clipFitToRange(fit, 0, 6);
    expect(above?.x1).toBe(1);
    expect(above?.x2).toBeCloseTo(2.5, 10);
  });

  it('傾きが負でも切れる。範囲に入らなければ null', () => {
    const down: LinearFit = { ...fit, slope: -2, intercept: 10 };
    const clipped = clipFitToRange(down, 4, 6);
    expect(clipped?.x1).toBeCloseTo(2, 10);
    expect(clipped?.x2).toBeCloseTo(3, 10);
    expect(clipFitToRange(fit, 100, 200)).toBeNull();
    expect(clipFitToRange(fit, -10, 0)).toBeNull();
  });

  it('傾き 0 の線は、範囲の内側なら全体、外なら null', () => {
    const flat: LinearFit = { ...fit, slope: 0, intercept: 3 };
    expect(clipFitToRange(flat, 0, 5)).toEqual({ x1: 1, x2: 4 });
    expect(clipFitToRange(flat, 4, 5)).toBeNull();
  });
});
