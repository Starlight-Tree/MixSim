import { describe, expect, it } from "vitest";
import type { ApiData } from "./api-types.ts";
import { toLegacyDb, toScriptJson } from "./legacy-db.ts";

// 小さな架空のデータ（配合 1 件・保温材 1 種類）
const sample = (): ApiData => ({
  reference: {
    companies: [{ id: 1, name: "架空の会社" }],
    spec_items: [],
    mix_domains: [{ id: 1, name: "コンクリート" }],
    mix_types: [{ id: 1, name: "断熱コンクリート", domain_id: 1 }],
    curing_conditions: [
      { id: 1, name: "水中", steps: [{ step_no: 1, method: "水中", temperature_c: 20, humidity_pct: null, duration_days: null }] },
    ],
    properties: [
      { id: 2, name: "熱伝導率", unit: "W/mK" },
      { id: 8, name: "含水率", unit: "%" },
    ],
    domain_properties: [],
    test_methods: [
      { id: 2, property_id: 2, name: "熱流計法" },
      { id: 8, property_id: 8, name: "質量の測定" },
    ],
  },
  materials: [
    {
      id: 1, name: "水", category: "水", manufacturer_id: null, specific_gravity: 1, bulk_density_kg_per_l: null,
      description: null, summary: null, name_kana: "みず",
      packages: [], specs: [], gradings: [], grading_summary: null, images: [],
    },
  ],
  mixes: [
    {
      id: 1, name: "配合", base_mix_id: null, description: null, air_content_pct: 4.5, status: "試験済み", mix_type_id: 1,
      materials: [{ material_id: 1, ratio: 50, unit_kg_per_m3: 124.975 }],
      batches: [
        {
          id: 1, batch_no: 1, mixed_on: "2026-10-05", room_temperature_c: null, fresh_volume_l: 40, absorbed_water_kg: 7.801,
          materials: [{ material_id: 1, amount: 4.806, unit: "ml", mass_kg: 0.004998, moisture_pct: null }],
          results: [],
          specimens: [{ id: 1, curing_condition_id: 1, specimen_no: 7, shape: "平板" }],
        },
      ],
    },
  ],
  testResults: [
    { id: 1, specimen_id: 1, test_method_id: 2, age_days: 28, moisture_state: "絶乾", value: 0.09, test_temperature_c: 23 },
    { id: 2, specimen_id: 1, test_method_id: 8, age_days: 28, moisture_state: "気乾", value: 7.8, test_temperature_c: null },
  ],
  insulation: {
    types: [
      {
        id: 1, domain_id: 2, code: "plastic", name: "発泡プラスチック", reference: "JIS A 9511",
        items: [
          { item_id: 2, display_order: 2, compare_order: 1, is_chart: true },
          { item_id: 1, display_order: 1, compare_order: 2, is_chart: false },
          { item_id: 3, display_order: 3, compare_order: null, is_chart: false },
        ],
      },
    ],
    items: [
      { id: 1, code: "density", name: "密度", unit: "kg/m³", decimal_places: 0 },
      { id: 2, code: "conductivity", name: "熱伝導率", unit: "W/(m·K)", decimal_places: 3 },
      { id: 3, code: "flammability", name: "燃焼性", unit: null, decimal_places: null },
    ],
    products: [
      {
        id: 1, type_id: 1, name: "製品", short_name: "製", thickness_mm: 25, mean_temperature_c: 23,
        conductivity_method: "熱流計法", max_temperature_c: 100,
        values: [
          { item_id: 2, value: 0.023, value_text: null },
          { item_id: 3, value: null, value_text: "合格（架空）" },
        ],
      },
    ],
  },
});

describe("toLegacyDb", () => {
  it("計量値は kg の小数 3 桁にする", () => {
    expect(toLegacyDb(sample()).batch_materials).toEqual([{ batch_id: 1, material_id: 1, weighed_kg: 0.005, mass_kg: 0.004998, moisture_pct: null }]);
  });

  it("含水率は気乾の値にまとめ、物性と測定の一覧には入れない", () => {
    const db = toLegacyDb(sample());
    expect(db.air_dry_moisture).toEqual([{ mix_id: 1, curing_condition_id: 1, moisture_pct: 7.8 }]);
    expect(db.test_results.map((row) => row.id)).toEqual([1]);
    expect(db.test_results[0]).not.toHaveProperty("test_temperature_c");
    expect(db.properties.map((row) => row.name)).toEqual(["熱伝導率"]);
    expect(db.test_methods.map((row) => row.name)).toEqual(["熱流計法"]);
    expect(db.conductivity_temperature).toBe(23);
  });

  it("含水率は 28 日の値だけを使い、複数あれば平均する", () => {
    const data = sample();
    data.testResults.push(
      { id: 3, specimen_id: 1, test_method_id: 8, age_days: 7, moisture_state: "気乾", value: 12, test_temperature_c: null },
      { id: 4, specimen_id: 1, test_method_id: 8, age_days: 28, moisture_state: "絶乾", value: 8.2, test_temperature_c: null },
    );
    expect(toLegacyDb(data).air_dry_moisture).toEqual([{ mix_id: 1, curing_condition_id: 1, moisture_pct: 8 }]);
  });

  it("kg に換算できない計量値は null のまま渡す", () => {
    const data = sample();
    data.mixes[0]!.batches[0]!.materials[0]!.mass_kg = null;
    expect(toLegacyDb(data).batch_materials[0]!.weighed_kg).toBeNull();
  });

  it("画面から登録した記録の印と、登録できる人かを渡す（既定は、登録できない人）", () => {
    const data = sample();
    expect(toLegacyDb(data).batches[0]).not.toHaveProperty("registered");
    expect(toLegacyDb(data).can_register).toBe(false);
    data.mixes[0]!.batches[0]!.registered = true;
    expect(toLegacyDb(data, true)).toMatchObject({ batches: [{ id: 1, registered: true }], can_register: true });
  });

  it("平均温度の記録がない熱伝導率は、画面に出さない", () => {
    const data = sample();
    data.testResults.push({
      id: 3, specimen_id: 1, test_method_id: 2, age_days: 7, moisture_state: "絶乾", value: 0.09, test_temperature_c: null,
    });
    const db = toLegacyDb(data);
    expect(db.test_results.map((row) => row.id)).toEqual([1]);
    expect(db.conductivity_temperature).toBe(23);
  });

  it("熱伝導率の測定の温度が混ざったら、止める", () => {
    const data = sample();
    data.testResults.push({
      id: 3, specimen_id: 1, test_method_id: 2, age_days: 7, moisture_state: "絶乾", value: 0.09, test_temperature_c: 70,
    });
    expect(() => toLegacyDb(data)).toThrow("平均温度が 1 つではありません");
  });

  it("保温材は表示の順に並べ、値のない項目は null にする", () => {
    const { insulation } = toLegacyDb(sample());
    expect(insulation.domain_id).toBe(2);
    expect(insulation.types[0]).toEqual({
      id: "plastic", name: "発泡プラスチック", jis: "JIS A 9511",
      tests: ["density", "conductivity", "flammability"], metrics: ["conductivity", "density"], chart: "conductivity",
    });
    expect(insulation.items[0]).toMatchObject({
      type: "plastic", short: "製", density: null, conductivity: 0.023, flammability: "合格（架空）", thickness: 25,
    });
    expect(Object.keys(insulation.properties).slice(-2)).toEqual(["max_temperature", "resistance"]);
  });
});

describe("toScriptJson", () => {
  it("要素の終わりと読まれる文字を逃がしても、同じ値に戻る", () => {
    const value = { name: "</script><!-- x" };
    const text = toScriptJson(value);
    expect(text).not.toContain("<");
    expect(JSON.parse(text)).toEqual(value);
  });
});
