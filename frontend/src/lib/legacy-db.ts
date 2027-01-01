// API の応答を、画面の JS（src/legacy）が使う形（表ごとの行の一覧）にまとめる。
// 行の並びは API の順（id や主キーの順）のまま。画面は、この順を表示の順と色に使う。
import type { ApiData, Insulation, Mix, TestResult } from "./api-types.ts";
import { CHAT_SETTINGS, INSULATION_CALCULATED, INSULATION_CONDITIONS } from "./screen-settings.ts";

const MOISTURE_PROPERTY = "含水率";
const CONDUCTIVITY_PROPERTY = "熱伝導率";
// 気乾の含水率を測る材齢
const AIR_DRY_AGE_DAYS = 28;

const round3 = (value: number) => Math.round(value * 1000) / 1000;

function required<T>(value: T | null | undefined, what: string): T {
  if (value === null || value === undefined) throw new Error(`画面のデータを作れません: ${what} がありません`);
  return value;
}

// canRegister は、ログイン中の人が測定値を登録できる人か（app/page.tsx）。登録・取り消し・予測モデルのボタンを出すかだけに使う
export function toLegacyDb(data: ApiData, canRegister = false) {
  const { reference, materials, mixes, testResults, insulation } = data;
  const batches = mixes
    .flatMap((mix) => mix.batches.map((batch) => ({ ...batch, mix_id: mix.id })))
    .sort((a, b) => a.id - b.id);
  const specimens = batches
    .flatMap((batch) => batch.specimens.map((specimen) => ({ ...specimen, batch_id: batch.id })))
    .sort((a, b) => a.id - b.id);

  const propertyIdOf = (name: string) => required(reference.properties.find((row) => row.name === name), name).id;
  const methodIdsOf = (propertyId: number) =>
    new Set(reference.test_methods.filter((row) => row.property_id === propertyId).map((row) => row.id));
  const moistureId = propertyIdOf(MOISTURE_PROPERTY);
  const moistureMethods = methodIdsOf(moistureId);
  const conductivityMethods = methodIdsOf(propertyIdOf(CONDUCTIVITY_PROPERTY));
  // 含水率は air_dry_moisture にまとめる。熱伝導率は温度で値が変わるので、平均温度の記録がない結果は画面に出さない
  const screenResults = testResults.filter(
    (row) =>
      !moistureMethods.has(row.test_method_id) &&
      !(conductivityMethods.has(row.test_method_id) && row.test_temperature_c === null),
  );

  return {
    companies: reference.companies,
    materials: materials.map(
      ({ packages: _packages, specs: _specs, gradings: _gradings, grading_summary: _summary, images: _images, ...material }) => material,
    ),
    material_packages: materials
      .flatMap((material) =>
        material.packages.map(({ yen_per_kg: _price, ...row }) => ({ ...row, material_id: material.id })),
      )
      .sort((a, b) => a.id - b.id),
    spec_items: reference.spec_items,
    material_specs: materials.flatMap((material) => material.specs.map((row) => ({ material_id: material.id, ...row }))),
    material_gradings: materials.flatMap((material) => material.gradings.map((row) => ({ material_id: material.id, ...row }))),
    material_images: materials
      .flatMap((material) => material.images.map((row) => ({ ...row, material_id: material.id })))
      .sort((a, b) => a.id - b.id),
    mix_domains: reference.mix_domains,
    mix_types: reference.mix_types,
    mixes: mixes.map(({ materials: _materials, batches: _batches, ...mix }) => mix),
    mix_materials: mixes.flatMap((mix) =>
      mix.materials.map(({ material_id, ratio }) => ({ mix_id: mix.id, material_id, ratio })),
    ),
    batches: batches.map(({ materials: _materials, results: _results, specimens: _specimens, ...batch }) => batch),
    // 画面は計量値を kg（小数 3 桁）で出す。kg に換算できない値は null（画面は「—」）
    batch_materials: batches.flatMap((batch) =>
      batch.materials.map((row) => ({
        batch_id: batch.id,
        material_id: row.material_id,
        weighed_kg: row.mass_kg === null ? null : round3(row.mass_kg),
        // 丸める前の kg（記録を取り消したあとの 1 m³ の量を見るため）
        mass_kg: row.mass_kg,
        moisture_pct: row.moisture_pct,
      })),
    ),
    curing_conditions: reference.curing_conditions.map(({ id, name }) => ({ id, name })),
    curing_steps: reference.curing_conditions.flatMap((condition) =>
      condition.steps.map((step) => ({ curing_condition_id: condition.id, ...step })),
    ),
    specimens,
    // 含水率は air_dry_moisture にまとめるので、物性・測定の一覧には入れない
    properties: reference.properties.filter((row) => row.id !== moistureId),
    domain_properties: reference.domain_properties,
    test_methods: reference.test_methods.filter((row) => !moistureMethods.has(row.id)),
    test_results: screenResults.map(({ test_temperature_c: _temperature, ...row }) => row),
    batch_results: batches.flatMap((batch) => batch.results.map((row) => ({ batch_id: batch.id, ...row }))),
    // 予測は、ここには入れない（予測モデルは、画面が /api/prediction-models から取る）
    prediction_models: [],
    prediction_targets: [],
    predictions: [],
    package_kg_prices: materials
      .flatMap((material) =>
        material.packages.map((row) => ({ package_id: row.id, material_id: material.id, yen_per_kg: row.yen_per_kg })),
      )
      .sort((a, b) => a.package_id - b.package_id),
    mix_unit_amounts: mixes.flatMap((mix) =>
      mix.materials.map(({ material_id, unit_kg_per_m3 }) => ({ mix_id: mix.id, material_id, unit_kg_per_m3 })),
    ),
    material_grading_summary: materials.flatMap((material) =>
      material.grading_summary ? [{ material_id: material.id, ...material.grading_summary }] : [],
    ),
    air_dry_moisture: airDryMoisture(mixes, testResults, moistureMethods),
    conductivity_temperature: conductivityTemperature(screenResults, conductivityMethods),
    insulation: toLegacyInsulation(insulation),
    chat_settings: CHAT_SETTINGS,
    can_register: canRegister,
  };
}

export type LegacyDb = ReturnType<typeof toLegacyDb>;

// 含水率の測定（材齢 28 日の平板）を、配合と養生ごとの 1 つの値にする（複数あれば平均。小数 3 桁）
function airDryMoisture(mixes: Mix[], testResults: TestResult[], methods: Set<number>) {
  const specimenKeys = new Map(
    mixes.flatMap((mix) =>
      mix.batches.flatMap((batch) =>
        batch.specimens.map((specimen) => [specimen.id, { mix_id: mix.id, curing_condition_id: specimen.curing_condition_id }] as const),
      ),
    ),
  );
  const groups = new Map<string, { mix_id: number; curing_condition_id: number; values: number[] }>();
  for (const row of testResults) {
    if (!methods.has(row.test_method_id) || row.age_days !== AIR_DRY_AGE_DAYS) continue;
    const specimen = required(specimenKeys.get(row.specimen_id), `供試体 ${row.specimen_id}`);
    const key = `${specimen.mix_id}|${specimen.curing_condition_id}`;
    const group = groups.get(key) ?? { ...specimen, values: [] };
    group.values.push(row.value);
    groups.set(key, group);
  }
  return [...groups.values()]
    .map(({ values, ...group }) => ({
      ...group,
      moisture_pct: round3(values.reduce((sum, value) => sum + value, 0) / values.length),
    }))
    .sort((a, b) => a.mix_id - b.mix_id || a.curing_condition_id - b.curing_condition_id);
}

// 画面は、熱伝導率の測定の平均温度を 1 つだけ見出しに添える。違う温度が混ざったら、黙って片方にしない
function conductivityTemperature(testResults: TestResult[], methods: Set<number>) {
  const temperatures = new Set(
    testResults.filter((row) => methods.has(row.test_method_id)).map((row) => row.test_temperature_c),
  );
  const [temperature] = temperatures;
  if (temperatures.size !== 1) throw new Error("画面のデータを作れません: 熱伝導率の測定の平均温度が 1 つではありません");
  return required(temperature, "熱伝導率の測定の平均温度");
}

function toLegacyInsulation({ types, items, products }: Insulation) {
  const itemById = new Map(items.map((item) => [item.id, item]));
  const codeOf = (itemId: number) => required(itemById.get(itemId), `保温材の項目 ${itemId}`).code;
  const typeById = new Map(types.map((type) => [type.id, type]));
  return {
    domain_id: required(types[0], "保温材の種類").domain_id,
    properties: {
      ...Object.fromEntries(
        items.map((item) => [item.code, { label: item.name, unit: item.unit, digits: item.decimal_places }]),
      ),
      ...INSULATION_CONDITIONS,
      ...INSULATION_CALCULATED,
    },
    conditions: Object.keys(INSULATION_CONDITIONS),
    calculated: Object.keys(INSULATION_CALCULATED),
    types: types.map((type) => ({
      id: type.code,
      name: type.name,
      jis: type.reference,
      tests: [...type.items].sort((a, b) => a.display_order - b.display_order).map((row) => codeOf(row.item_id)),
      metrics: type.items
        .filter((row) => row.compare_order !== null)
        .sort((a, b) => (a.compare_order ?? 0) - (b.compare_order ?? 0))
        .map((row) => codeOf(row.item_id)),
      chart: codeOf(required(type.items.find((row) => row.is_chart), `${type.name} のグラフの項目`).item_id),
    })),
    items: products.map((product) => {
      const type = required(typeById.get(product.type_id), `保温材の種類 ${product.type_id}`);
      const values = new Map(product.values.map((row) => [row.item_id, row.value ?? row.value_text]));
      return {
        type: type.code,
        name: product.name,
        short: product.short_name,
        // 値を置かない項目は null
        ...Object.fromEntries(
          [...type.items]
            .sort((a, b) => a.display_order - b.display_order)
            .map((row) => [codeOf(row.item_id), values.get(row.item_id) ?? null]),
        ),
        thickness: product.thickness_mm,
        mean_temperature: product.mean_temperature_c,
        conductivity_method: product.conductivity_method,
        max_temperature: product.max_temperature_c,
      };
    }),
  };
}

// <script type="application/json"> に入れる文字列。「<」を逃がして、要素の終わりと読まれないようにする
export const toScriptJson = (value: unknown) => JSON.stringify(value).replaceAll("<", "\\u003c");
