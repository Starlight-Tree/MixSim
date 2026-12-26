// 測定値の入力の計算と検査。範囲と文は API（backend/measurements_test.go）と同じ
import { describe, expect, it } from "vitest";
import {
  daysBefore, defaultAmount, effectiveWaterOf, freshGravityOf, parseEntered, problemsOf, todayInJapan,
} from "./measure-input.ts";
import type { MeasureBody, RecipeMaterial } from "./measure-input.ts";

// P:C=6:1 の材料（量る水は、有効水量 124.975 と吸水分 195.025）
const recipe: RecipeMaterial[] = [
  { id: 5, name: "真珠岩パーライト", category: "軽量骨材", gravity: 0.2, ratio: 44, unitKg: 109.975 },
  { id: 1, name: "普通ポルトランドセメント", category: "セメント", gravity: 3.16, ratio: 100, unitKg: 249.925 },
  { id: 2, name: "水", category: "水", gravity: 1, ratio: 50, unitKg: 320 },
  { id: 6, name: "AE剤", category: "混和剤", gravity: 1.04, ratio: 0.05, unitKg: 0.124956 },
];
const normal: RecipeMaterial[] = [
  { id: 1, name: "普通ポルトランドセメント", category: "セメント", gravity: 3.16, ratio: 100, unitKg: 311.925 },
  { id: 2, name: "水", category: "水", gravity: 1, ratio: 55, unitKg: 171.55 },
];

const valid = (): MeasureBody => ({
  entry_id: "0b9c0000-0000-4000-8000-000000000001",
  mix_id: 1,
  batch: {
    mixed_on: "2026-11-28", fresh_volume_l: 40, slump_cm: 15, air_content_pct: 24.9,
    amounts: [{ material_id: 5, amount: 4.399 }, { material_id: 1, amount: 9.997 }, { material_id: 2, amount: 12.8 }, { material_id: 6, amount: 4.806 }],
  },
  tests: [{ curing_id: 1, age_days: 28, strengths: [1.12, 1.08, 1.1], dry_gravity: 0.434, conductivity: 0.092 }],
});
const check = (change: (body: MeasureBody) => void, materials = recipe) => {
  const body = valid();
  change(body);
  return problemsOf(body, materials, "2026-12-26");
};

describe("小さい体積", () => {
  it("少ない材料は、小数 3 桁に丸めるだけで 5% を超えるので、1 目盛りまでは通す", () => {
    const materials = [...normal, { id: 7, name: "AE減水剤", category: "混和剤", gravity: 1.05, ratio: 0.695, unitKg: 2.168 }];
    const amount = (value: number) =>
      check((body) => {
        body.batch.fresh_volume_l = 1;
        body.batch.amounts = [{ material_id: 1, amount: 0.312 }, { material_id: 2, amount: 0.172 }, { material_id: 7, amount: value }];
      }, materials);
    expect(defaultAmount(materials[2]!, materials, 1)).toBe("0.002");
    expect([amount(0.002), amount(0.003)]).toEqual([{}, {}]);
    expect(amount(0.004)).toEqual({ "batch.amounts[2].amount": "配合の比率なら 0.002 kg です。ずれは 5% までにしてください。" });
  });
});

describe("量", () => {
  it("初めの値は、1 m³ の量 × 体積。軽量骨材の配合の AE剤は ml。1 m³ の量が分からなければ空", () => {
    expect(recipe.map((material) => defaultAmount(material, recipe, 40))).toEqual(["4.399", "9.997", "12.800", "4.806"]);
    expect(recipe.map((material) => defaultAmount(material, recipe, 20))).toEqual(["2.200", "4.999", "6.400", "2.403"]);
    expect(defaultAmount({ ...recipe[2]!, unitKg: null }, recipe, 40)).toBe("");
  });

  it("生比重は、量った量の合計 ÷ 体積。空欄があれば計算しない", () => {
    expect(freshGravityOf(valid().batch, recipe)).toBe(0.68);
    const { batch } = valid();
    batch.amounts[2]!.amount = null;
    expect(freshGravityOf(batch, recipe)).toBeNull();
    expect(freshGravityOf({ ...valid().batch, fresh_volume_l: Number.NaN }, recipe)).toBeNull();
    expect(effectiveWaterOf(9.997, recipe)).toBeCloseTo(4.9985, 9);
    expect(effectiveWaterOf(null, recipe)).toBeNull();
  });

  it("全角の数字と、けたの区切りも読む。数字でない文は NaN、空欄は null", () => {
    expect(["１．１２", " 1,000 ", ".5", "", "  "].map(parseEntered)).toEqual([1.12, 1000, 0.5, null, null]);
    expect(["1.1.2", "abc", "1e3", "-"].map(parseEntered)).toEqual([Number.NaN, Number.NaN, Number.NaN, Number.NaN]);
  });

  it("今日は日本時間。日数の引き算は、月と年をまたぐ", () => {
    expect(todayInJapan(new Date("2026-12-25T15:00:00Z"))).toBe("2026-12-26");
    expect(todayInJapan(new Date("2026-12-25T14:59:59Z"))).toBe("2026-12-25");
    expect(daysBefore("2027-01-05", 28)).toBe("2026-12-08");
  });
});

describe("検査", () => {
  it("見本の値と、範囲の端は通る", () => {
    expect(check(() => {})).toEqual({});
    expect(check((body) => {
      Object.assign(body.batch, { fresh_volume_l: 1000, slump_cm: 0, air_content_pct: 50 });
      body.tests = [
        { curing_id: 1, age_days: 7, strengths: [0.01, 150], dry_gravity: 0.02, conductivity: 0.02 },
        { curing_id: 2, age_days: 28, strengths: [1], dry_gravity: 0.02, conductivity: 3 },
      ];
    })).toEqual({});
    expect(check((body) => {
      delete body.batch.slump_cm;
      delete body.batch.air_content_pct;
      body.batch.amounts[0]!.amount = 4.618;
      body.batch.amounts[2]!.amount = 4.949;
      body.tests[0]!.dry_gravity = 0.4;
    })).toEqual({});
  });

  it.each<[string, string, string, (body: MeasureBody) => void]>([
    ["空欄の強度", "tests[0].strengths", "圧縮強度を入れてください。", (body) => (body.tests[0]!.strengths = [])],
    ["大きい強度", "tests[0].strengths[1]", "0.01〜150 の値を入れてください。", (body) => (body.tests[0]!.strengths = [1, 151])],
    ["数字でない強度", "tests[0].strengths[0]", "数字を入れてください。", (body) => (body.tests[0]!.strengths = [Number.NaN])],
    ["強度の桁", "tests[0].strengths[0]", "小数は 3 桁までにしてください。", (body) => (body.tests[0]!.strengths = [1.2345])],
    ["空欄の比重", "tests[0].dry_gravity", "絶乾比重を入れてください。", (body) => (body.tests[0]!.dry_gravity = null)],
    ["比重の桁の打ち間違い", "tests[0].dry_gravity", "生比重 0.68 より小さい値を入れてください。", (body) => (body.tests[0]!.dry_gravity = 4.34)],
    ["生比重と同じ比重", "tests[0].dry_gravity", "生比重 0.68 より小さい値を入れてください。", (body) => (body.tests[0]!.dry_gravity = 0.68)],
    ["空欄の熱伝導率", "tests[0].conductivity", "熱伝導率を入れてください。", (body) => (body.tests[0]!.conductivity = null)],
    ["小さい熱伝導率", "tests[0].conductivity", "0.02〜3 の値を入れてください。", (body) => (body.tests[0]!.conductivity = 0.019)],
    ["同じ組が 2 つ", "tests[1].age_days", "同じ養生と材齢の組が、もうあります。", (body) => body.tests.push(structuredClone(body.tests[0]!))],
    ["空欄の日付", "batch.mixed_on", "練った日を入れてください。", (body) => (body.batch.mixed_on = "")],
    ["古い日付", "batch.mixed_on", "2020年1月1日以後の日付を入れてください。", (body) => (body.batch.mixed_on = "2019-12-31")],
    ["材齢に届かない日付", "batch.mixed_on", "材齢 28 日に届く日付（2026年11月28日以前）を入れてください。", (body) => (body.batch.mixed_on = "2026-11-29")],
    ["体積の桁", "batch.fresh_volume_l", "小数は 1 桁までにしてください。", (body) => (body.batch.fresh_volume_l = 40.05)],
    ["大きい体積", "batch.fresh_volume_l", "1〜1,000 の値を入れてください。", (body) => (body.batch.fresh_volume_l = 1001)],
    ["大きいスランプ", "batch.slump_cm", "0〜30 の値を入れてください。", (body) => (body.batch.slump_cm = 31)],
    ["数字でない空気量", "batch.air_content_pct", "数字を入れてください。", (body) => (body.batch.air_content_pct = Number.NaN)],
    ["空欄の量", "batch.amounts[1].amount", "量を入れてください。", (body) => (body.batch.amounts[1]!.amount = null)],
    ["空欄の水", "batch.amounts[2].amount", "量った水を入れてください。", (body) => (body.batch.amounts[2]!.amount = null)],
    ["比率から 5% を超える", "batch.amounts[0].amount", "配合の比率なら 4.399 kg です。ずれは 5% までにしてください。", (body) => (body.batch.amounts[0]!.amount = 4.619)],
    ["AE剤の比率", "batch.amounts[3].amount", "配合の比率なら 4.806 ml です。ずれは 5% までにしてください。", (body) => (body.batch.amounts[3]!.amount = 4.5)],
    ["足りない水", "batch.amounts[2].amount", "水セメント比 50% の水 4.999 kg 以上を入れてください。", (body) => {
      body.batch.amounts[2]!.amount = 4.94;
      body.tests[0]!.dry_gravity = 0.4;
    }],
    ["空欄の名前", "new_mix.name", "名前を入れてください。", (body) => {
      body.new_mix = { name: " ", aggregate_id: 5, cement_id: 1, ratio: 5, water_cement_pct: 61, air_content_pct: 20 };
    }],
  ])("%s", (_name, path, text, change) => {
    expect(check(change)).toEqual({ [path]: text });
  });

  it("軽量骨材のない配合では、水が水セメント比の分から 1% を超えてずれたら断る", () => {
    const amounts = (water: number) => (body: MeasureBody) => {
      body.batch.amounts = [{ material_id: 1, amount: 12.477 }, { material_id: 2, amount: water }];
      body.tests[0]!.dry_gravity = 0.4;
    };
    expect(check(amounts(6.862), normal)).toEqual({});
    expect(check(amounts(7.2), normal)).toEqual({ "batch.amounts[1].amount": "水セメント比 55% の水は 6.862 kg です。ずれは 1% までにしてください。" });
  });
});
