import { describe, expect, it } from "vitest";
import { numericOpOf, startOpOf } from "./guide-input.ts";

const apply = (fields: Record<string, unknown>) => ({ type: "guide_apply", ...fields });

describe("numericOpOf（数値だけの入力 → guide_apply）", () => {
  it("聞いている項目の値になる（断熱性・強度・割増・ミキサー）。単位や「以下」は付いてもよい", () => {
    expect(numericOpOf("0.095", "insulation")).toEqual(apply({ conductivity_max: 0.095 }));
    expect(numericOpOf("0.095 以下", "insulation")).toEqual(apply({ conductivity_max: 0.095 }));
    expect(numericOpOf("０．０９５", "insulation")).toEqual(apply({ conductivity_max: 0.095 }));
    expect(numericOpOf("1.2", "strength")).toEqual(apply({ strength_min: 1.2 }));
    expect(numericOpOf("1.2 N/mm2 以上", "strength")).toEqual(apply({ strength_min: 1.2 }));
    expect(numericOpOf("8", "spare")).toEqual(apply({ spare_pct: 8 }));
    expect(numericOpOf("0", "spare")).toEqual(apply({ spare_pct: 0 }));
    expect(numericOpOf("8%", "spare")).toEqual(apply({ spare_pct: 8 }));
    expect(numericOpOf("100", "mixer")).toEqual(apply({ mixer_l: 100 }));
    expect(numericOpOf("100 L", "mixer")).toEqual(apply({ mixer_l: 100 }));
  });

  it("聞いている項目と、単位か向き（以下・以上）が合わない数は null（逆の条件や、別の項目の値にしない）", () => {
    for (const [text, step] of [
      ["0.05 以上", "insulation"],
      ["1 N/mm2", "insulation"],
      ["10%", "insulation"],
      ["5 以下", "strength"],
      ["0.1 W/(m·K)", "strength"],
      ["30 L", "spare"],
      ["8 以下", "spare"],
      ["10%", "mixer"],
      ["100 L 以上", "mixer"],
    ] as const) {
      expect(numericOpOf(text, step), `${text}（${step}）`).toBeNull();
    }
    expect(numericOpOf("0.095 W/(m·K) 以下", "insulation")).toEqual(apply({ conductivity_max: 0.095 }));
    expect(numericOpOf("5 以上にして", "strength")).toEqual(apply({ strength_min: 5 }));
  });

  it("数だけでは、どの項目か決まらないとき・0 以下の値は null（AI へ渡す）", () => {
    expect(numericOpOf("0.095", "candidates")).toBeNull();
    expect(numericOpOf("5", "quantity")).toBeNull();
    expect(numericOpOf("0.095", null)).toBeNull();
    expect(numericOpOf("0", "insulation")).toBeNull();
    expect(numericOpOf("0", "mixer")).toBeNull();
  });

  it("作る量は、単位つきの書き方なら、どの項目の質問でも読める（m³・面積と厚さ・供試体）", () => {
    expect(numericOpOf("5 m³", "quantity")).toEqual(apply({ quantity: { method: "volume", volume: 5 } }));
    expect(numericOpOf("5m3", "insulation")).toEqual(apply({ quantity: { method: "volume", volume: 5 } }));
    expect(numericOpOf("2.5 立米", "candidates")).toEqual(apply({ quantity: { method: "volume", volume: 2.5 } }));
    expect(numericOpOf("5 m³ にして", "candidates")).toEqual(apply({ quantity: { method: "volume", volume: 5 } }));
    expect(numericOpOf("20 m² を厚さ 50 mm", "quantity")).toEqual(apply({ quantity: { method: "area", area: 20, thickness: 50 } }));
    expect(numericOpOf("20 m2 厚さ 5 cm", "quantity")).toEqual(apply({ quantity: { method: "area", area: 20, thickness: 50 } }));
    // 片方だけでも送る（もう片方は API が聞き返す）
    expect(numericOpOf("20 m²", "quantity")).toEqual(apply({ quantity: { method: "area", area: 20 } }));
    expect(numericOpOf("厚さ 100 mm", "quantity")).toEqual(apply({ quantity: { method: "area", thickness: 100 } }));
    expect(numericOpOf("供試体 6 本", "quantity")).toEqual(apply({ quantity: { method: "specimens", count: 6 } }));
    expect(numericOpOf("6 本", "quantity")).toEqual(apply({ quantity: { method: "specimens", count: 6 } }));
    expect(numericOpOf("供試体 φ100×200 を 6 本", "quantity")).toEqual(
      apply({ quantity: { method: "specimens", count: 6, diameter: 100, height: 200 } }),
    );
  });

  it("項目名つきの書き方（熱伝導率・強度・割増・ミキサー）も、どの質問でも読める", () => {
    expect(numericOpOf("熱伝導率 0.095 以下", "candidates")).toEqual(apply({ conductivity_max: 0.095 }));
    expect(numericOpOf("圧縮強度 1.2 以上", "candidates")).toEqual(apply({ strength_min: 1.2 }));
    expect(numericOpOf("割増 8%", "result")).toEqual(apply({ spare_pct: 8 }));
    expect(numericOpOf("ミキサーは 100 L", "result")).toEqual(apply({ mixer_l: 100 }));
    expect(numericOpOf("100 L のミキサー", "result")).toEqual(apply({ mixer_l: 100 }));
  });

  it("数値だけでない文は null（AI へ渡す）", () => {
    for (const text of ["", "もっと安く", "断熱は高めがいい", "配合 1 の熱伝導率は？", "0.095 くらい", "5 m³ を 3 回", "abc", "1 2"]) {
      expect(numericOpOf(text, "insulation"), text).toBeNull();
    }
  });
});

describe("startOpOf（通常の会話で読み取った内容 → start_guide）", () => {
  it("項目は、画面の Found と同じ（docs/api.md の条件）。決めていない項目は付けない", () => {
    expect(startOpOf({})).toEqual({ type: "start_guide" });
    expect(startOpOf({ mixId: 2 })).toEqual({ type: "start_guide", mix_ids: [2] });
    expect(startOpOf({ typeId: 1, target: { conductivity: 0.1 } })).toEqual({ type: "start_guide", type_id: 1, conductivity_max: 0.1 });
    expect(startOpOf({ target: { conductivity: null, strength: 1.2 } })).toEqual({ type: "start_guide", no_conductivity: true, strength_min: 1.2 });
    expect(startOpOf({ target: { strength: null } })).toEqual({ type: "start_guide", no_strength: true });
    expect(startOpOf({ quantity: { method: "area", area: 30, thickness: 100 }, spare: 8, mixer: 100 })).toEqual({
      type: "start_guide",
      quantity: { method: "area", area: 30, thickness: 100 },
      spare_pct: 8,
      mixer_l: 100,
    });
    expect(startOpOf({ ratio: 5.2, nominal: 24, beads: true, priority: "cost", more: true, otherField: "その他", curingId: 1, age: 28 })).toEqual({
      type: "start_guide",
      curing_id: 1,
      age_days: 28,
      ratio: 5.2,
      nominal: 24,
      beads: true,
      priority: "cost",
      more: true,
      other_field: "その他",
    });
  });
});
