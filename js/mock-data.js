"use strict";

/* 画面用の仮のデータ（値はすべて架空）。data.js の後に読み込んで行を足す。
   単位容積質量・体積比の項目と batches.fresh_volume_l は、schema.sql にない */

(() => {
  DB.materials.push(
    { id: 9, name: "粗骨材（砕石）", category: "粗骨材", manufacturer_id: 2, specific_gravity: 2.65, bulk_density_kg_per_l: 1.55, description: "岩石を砕いて作る粗い骨材。普通コンクリートと高強度コンクリートに使う。", summary: "砕いた岩石の粗い骨材", name_kana: "そこつざいさいせき" },
    { id: 10, name: "高性能AE減水剤", category: "混和剤", manufacturer_id: 4, specific_gravity: 1.05, bulk_density_kg_per_l: null, description: "少ない水でも練りやすくする混和剤。高強度コンクリートのように、水を減らす配合に使う。", summary: "水を減らせる", name_kana: "こうせいのうえーいーげんすいざい" },
    { id: 11, name: "発泡スチロールビーズ（50倍）", category: "軽量骨材", manufacturer_id: 4, specific_gravity: 0.021, bulk_density_kg_per_l: 0.013, description: "ポリスチレンを発泡させた、とても軽い粒。水をほとんど吸わない。軽いので、練混ぜ中に浮いて偏りやすい。増やすと比重と熱伝導率は下がり、強度も下がりやすい。", summary: "とても軽い・吸水しにくい", name_kana: "はっぽうすちろーるびーず" },
    { id: 12, name: "AE減水剤", category: "混和剤", manufacturer_id: 4, specific_gravity: 1.07, bulk_density_kg_per_l: null, description: "水を減らしても練りやすさを保ち、細かい気泡も入れる混和剤。普通コンクリートに使う。", summary: "水を減らし気泡も入れる", name_kana: "えーいーげんすいざい" },
  );
  DB.material_packages.push(
    { id: 9, material_id: 9, supplier_id: 5, package_type: "バラ", content_amount: 1, content_unit: "m³", price_yen: 4800, price_date: "2026-11-01" },
    { id: 10, material_id: 10, supplier_id: 5, package_type: "缶", content_amount: 20, content_unit: "kg", price_yen: 12000, price_date: "2026-11-01" },
    { id: 11, material_id: 11, supplier_id: 5, package_type: "袋", content_amount: 500, content_unit: "L", price_yen: 6000, price_date: "2026-11-01" },
    { id: 12, material_id: 12, supplier_id: 5, package_type: "缶", content_amount: 20, content_unit: "kg", price_yen: 6000, price_date: "2026-11-01" },
  );
  // DB ではビューの値: kg 単価
  DB.package_kg_prices.push(
    { package_id: 9, material_id: 9, yen_per_kg: 3.096774 },
    { package_id: 10, material_id: 10, yen_per_kg: 600 },
    { package_id: 11, material_id: 11, yen_per_kg: 923.076923 },
    { package_id: 12, material_id: 12, yen_per_kg: 300 },
  );
  DB.material_specs.push(
    { material_id: 9, spec_item_id: 1, value: 0.8, source_type: "仮の値" },
    { material_id: 9, spec_item_id: 2, value: 2.63, source_type: "仮の値" },
    { material_id: 10, spec_item_id: 4, value: 25, source_type: "仮の値" },
  );
  [[0.15, 0], [0.3, 0], [0.6, 0], [1.2, 0], [2.5, 0], [5, 4], [10, 35], [15, 72], [20, 96], [25, 100]].forEach(
    ([sieve_mm, passing_pct]) => DB.material_gradings.push({ material_id: 9, sieve_mm, passing_pct }),
  );
  // DB ではビューの値: 最大寸法と粗粒率
  DB.material_grading_summary.push({ material_id: 9, max_size_mm: 20, fineness_modulus: 6.65 });

  DB.mix_types.push({ id: 2, name: "普通コンクリート", domain_id: 1 }, { id: 3, name: "高強度コンクリート", domain_id: 1 });

  // チャットの回答に使う仮の値（測定値でも予測の結果でもない）
  DB.report_mock = {
    // ready でない分野は「準備中」
    fields: [
      { name: "コンクリート", ready: true },
      { name: "ポリウレタンフォーム", ready: false },
      { name: "その他", ready: false },
    ],
    // 種類の id → 散布図の横軸
    by_type: {
      1: { axes: ["conductivity", "cost", "gravity"] },
    },
    other_type: { axes: ["cost"] },
    // 初期の養生と材齢（水中・28 日）
    default_condition: { curingId: 1, age: 28 },
    // 配合の提案。anchors の 2 配合の間は直線で結ぶ（ratio は P:C のかさ容積比）
    // 割増・ミキサー・供試体の寸法は初期値（仮）
    plan: {
      type_id: 1,
      anchors: [
        { mix_id: 2, ratio: 4.5 },
        { mix_id: 1, ratio: 6 },
      ],
      step: 0.1,
      spare_percent: 5,
      mixer_litres: 150,
      specimen: { diameter_mm: 100, height_mm: 200 },
      // 質問の選択肢。conductivity は熱伝導率の上限（null は条件なし）、strength は圧縮強度の下限の候補
      choices: {
        insulation: [
          { label: "高い断熱がほしい", conductivity: 0.1, strength: [0.5, 1, 1.5] },
          { label: "ある程度の断熱がほしい", conductivity: 0.2, strength: [1, 2, 5] },
          { label: "断熱は不要", conductivity: null, strength: [24, 30, 50] },
        ],
        spare: [0, 5, 10],
        mixer: [60, 150, 300],
      },
    },
    // 強度の曲線の幅（割合）
    strength_band: 0.15,
  };

  // [id, 名前, 元の配合の id, 種類の id, [[材料の id, セメントを 100 とした比率]], 目標空気量（%。省くと 4.5）]
  [
    [11, "パーライトコンクリート（P:C=3:1）", 2, 1, [[7, 100], [2, 55], [8, 36], [6, 0.05]], 5.0],
    [10, "ビーズコンクリート（B:C=4.5:1）", null, 1, [[1, 100], [2, 34], [11, 3.87], [6, 0.05]], 17.6],
    [4, "呼び強度 24", null, 2, [[1, 100], [2, 55], [3, 260], [12, 0.7], [9, 320]]],
    [6, "呼び強度 30", 4, 2, [[1, 100], [2, 48], [3, 215], [12, 0.7], [9, 280]]],
    [7, "呼び強度 50", null, 3, [[1, 100], [2, 38], [3, 150], [9, 215], [10, 0.9]]],
  ].forEach(([id, name, base_mix_id, mix_type_id, recipe, air = 4.5]) => {
    DB.mixes.push({ id, name, base_mix_id, description: null, air_content_pct: air, status: "試験済み", mix_type_id });
    // DB ではビューの値: 単位量
    const gravityOf = (materialId) => DB.materials.find((material) => material.id === materialId).specific_gravity;
    const liters = recipe.reduce((sum, [materialId, ratio]) => sum + ratio / gravityOf(materialId), 0);
    recipe.forEach(([material_id, ratio]) => {
      DB.mix_materials.push({ mix_id: id, material_id, ratio });
      DB.mix_unit_amounts.push({ mix_id: id, material_id, unit_kg_per_m3: Number(((ratio * (1000 - air * 10)) / liters).toFixed(6)) });
    });
  });

  /* ---------- 練混ぜと測定の記録（架空） ---------- */

  DB.properties.push({ id: 6, name: "単位容積質量", unit: "kg/L" }, { id: 7, name: "体積比", unit: "%" });
  DB.test_methods.push(
    { id: 6, property_id: 6, name: "容器の質量の測定" },
    { id: 7, property_id: 7, name: "寸法の測定" },
  );

  const nextId = (rows) => Math.max(0, ...rows.map((row) => row.id)) + 1;
  const AGE_DAYS = [7, 28];
  // 1 回に練る量（m³）
  const BATCH_M3 = 0.04;
  // 計量時の含水率（%）。軽量骨材は乾燥、砂と粗骨材は表乾
  const moistureOf = (materialId) => {
    const { category } = DB.materials.find((material) => material.id === materialId);
    if (category === "軽量骨材") return 0;
    if (category !== "細骨材" && category !== "粗骨材") return null;
    return DB.material_specs.find((row) => row.material_id === materialId && row.spec_item_id === 1)?.value ?? null;
  };

  // 画面だけの配合の記録。curings: 養生の id → [7 日, 28 日] の [圧縮強度の並び, 比重, 熱伝導率]
  // absorbedKg は、水の計量値に足す吸水分（kg/m³）
  [
    { mixId: 11, mixedOn: "2026-10-08", slump: 15.0, air: 5.1, absorbedKg: 173, curings: {
      1: [[[4.7], 0.746, 0.183], [[6.2, 5.8], 0.75, 0.19]],
      2: [[[4.3], 0.744, 0.179], [[5.3], 0.748, 0.186]] } },
    { mixId: 10, mixedOn: "2026-10-09", slump: 12.0, air: 17.9, curings: {
      1: [[[0.82], 0.404, 0.081], [[1.23, 1.17], 0.409, 0.085]],
      2: [[[0.76], 0.4, 0.079], [[1.05], 0.405, 0.082]] } },
    { mixId: 4, mixedOn: "2026-10-13", slump: 18.0, air: 4.6, curings: {
      1: [[[21.5], 2.18, 1.38], [[32.4, 31.2], 2.2, 1.4]],
      2: [[[20.4], 2.17, 1.36], [[27.9], 2.18, 1.37]] } },
    { mixId: 6, mixedOn: "2026-10-14", slump: 15.0, air: 4.4, curings: {
      1: [[[27.6], 2.2, 1.43], [[39.0, 37.8], 2.22, 1.45]],
      2: [[[26.1], 2.2, 1.415], [[33.8], 2.21, 1.425]] } },
    { mixId: 7, mixedOn: "2026-10-15", slump: 21.0, air: 4.3, curings: {
      1: [[[49.2], 2.26, 1.58], [[64.3, 62.7], 2.28, 1.6]],
      2: [[[47.0], 2.25, 1.56], [[57.4], 2.26, 1.57]] } },
  ].forEach(({ mixId, mixedOn, slump, air, absorbedKg = 0, curings }) => {
    const batch = { id: nextId(DB.batches), mix_id: mixId, batch_no: 1, mixed_on: mixedOn, room_temperature_c: 20.0 };
    DB.batches.push(batch);
    DB.mix_unit_amounts
      .filter((row) => row.mix_id === mixId)
      .forEach(({ material_id, unit_kg_per_m3 }) =>
        DB.batch_materials.push({
          batch_id: batch.id,
          material_id,
          weighed_kg: Number(
            ((unit_kg_per_m3 + (DB.materials.find((item) => item.id === material_id).category === "水" ? absorbedKg : 0)) * BATCH_M3).toFixed(3),
          ),
          moisture_pct: moistureOf(material_id),
        }),
      );
    DB.batch_results.push(
      { batch_id: batch.id, test_method_id: 4, value: slump },
      { batch_id: batch.id, test_method_id: 5, value: air },
    );

    let specimenNo = 0;
    const addSpecimen = (curingId, shape) => {
      specimenNo += 1;
      const specimen = { id: nextId(DB.specimens), batch_id: batch.id, curing_condition_id: curingId, specimen_no: specimenNo, shape };
      DB.specimens.push(specimen);
      return specimen;
    };
    const addResult = (specimen, test_method_id, age_days, moisture_state, value) =>
      DB.test_results.push({ id: nextId(DB.test_results), specimen_id: specimen.id, test_method_id, age_days, moisture_state, value });
    const eachAge = (use) =>
      Object.entries(curings).forEach(([curingId, ages]) =>
        ages.forEach((values, index) => use(Number(curingId), AGE_DAYS[index], ...values)),
      );
    // 番号は、円柱、平板の順
    eachAge((curingId, age, strengths) =>
      strengths.forEach((value) =>
        addResult(addSpecimen(curingId, "円柱 φ100×200 mm"), 1, age, curingId === 1 ? "湿潤" : "気乾", value),
      ),
    );
    eachAge((curingId, age, strengths, gravity, conductivity) => {
      const plate = addSpecimen(curingId, "平板 300×300×50 mm");
      addResult(plate, 2, age, "絶乾", conductivity);
      addResult(plate, 3, age, "絶乾", gravity);
    });
  });

  // 配合の id → [単位容積質量, 養生の id → [7 日, 28 日] の体積比（練り上がり直後が 100）]
  const volumeRecords = {
    1: [0.68, { 1: [98.8, 98.6], 2: [97.4, 96.6] }],
    2: [0.77, { 1: [98.9, 98.7], 2: [97.6, 96.9] }],
    11: [1.05, { 1: [99.0, 98.8], 2: [97.9, 97.2] }],
    10: [0.453, { 1: [99.4, 99.2], 2: [98.6, 98.0] }],
    4: [2.29, { 1: [99.8, 99.7], 2: [99.4, 99.1] }],
    6: [2.3, { 1: [99.8, 99.7], 2: [99.4, 99.1] }],
    7: [2.31, { 1: [99.7, 99.6], 2: [99.3, 99.0] }],
  };
  DB.batches.forEach((batch) => {
    const [unitWeight, ratios] = volumeRecords[batch.mix_id];
    const weighedKg = DB.batch_materials.filter((row) => row.batch_id === batch.id).reduce((sum, row) => sum + row.weighed_kg, 0);
    // 練り上がりの体積 = 質量の合計 ÷ 単位容積質量
    batch.fresh_volume_l = Number((weighedKg / unitWeight).toFixed(1));
    DB.batch_results.push({ batch_id: batch.id, test_method_id: 6, value: unitWeight });
    // 体積比は、熱伝導率を測る平板の寸法から
    DB.specimens
      .filter((specimen) => specimen.batch_id === batch.id)
      .forEach((specimen) =>
        DB.test_results
          .filter((row) => row.specimen_id === specimen.id && row.test_method_id === 2)
          .forEach(({ age_days }) =>
            DB.test_results.push({
              id: nextId(DB.test_results),
              specimen_id: specimen.id,
              test_method_id: 7,
              age_days,
              moisture_state: "絶乾",
              value: ratios[specimen.curing_condition_id][AGE_DAYS.indexOf(age_days)],
            }),
          ),
      );
  });

  // 気乾の含水率（%。材齢 28 日）。[水中, 気中] の順
  const airDryMoisture = {
    1: [7.8, 7.1],
    2: [7.4, 6.8],
    11: [6.6, 6.1],
    10: [4.7, 4.2],
    4: [3.2, 2.9],
    6: [2.9, 2.6],
    7: [1.1, 0.9],
  };
  DB.air_dry_mock = Object.entries(airDryMoisture).flatMap(([mixId, values]) =>
    values.map((moisture_pct, index) => ({ mix_id: Number(mixId), curing_condition_id: index + 1, moisture_pct })),
  );

  // 熱伝導率の測定の平均温度（℃。架空。DB に列はない）
  DB.conductivity_temperature_mock = 23;

  // 保温材（配合ではないので画面だけの形）。試験項目は JIS を参考。値は架空で、規格値でも製品の値でもない
  // null は値を置かない項目
  DB.mix_domains.push({ id: 2, name: "保温材" });
  DB.insulation_mock = {
    domain_id: 2,
    properties: {
      density: { label: "密度", unit: "kg/m³", digits: 0 },
      conductivity: { label: "熱伝導率", unit: "W/(m·K)", digits: 3 },
      compressive: { label: "圧縮強さ", unit: "N/cm²", digits: 0 },
      bending: { label: "曲げ強さ", unit: "N/cm²", digits: 0 },
      absorption: { label: "吸水量", unit: "g/100cm²", digits: 1 },
      permeance: { label: "透湿係数", unit: "ng/(m²·s·Pa)", digits: 0 },
      shrinkage: { label: "線収縮率", unit: "%", digits: 1 },
      repellency: { label: "はっ水度", unit: "%", digits: 0 },
      shrink_temperature: { label: "熱間収縮温度", unit: "℃", digits: 0 },
      fiber_diameter: { label: "繊維の平均太さ", unit: "µm", digits: 1 },
      particle_content: { label: "粒子の含有率", unit: "%", digits: 1 },
      tensile: { label: "引張強さ", unit: "N/cm²", digits: 0 },
      thickness_shrinkage: { label: "厚さ収縮率", unit: "%", digits: 1 },
      // digits が null は文字の値（架空と分かるように添える）
      flammability: { label: "燃焼性", unit: null, digits: null },
      formaldehyde: { label: "ホルムアルデヒド放散特性", unit: null, digits: null },
      thickness: { label: "厚さ", unit: "mm", digits: 0 },
      mean_temperature: { label: "測定の平均温度", unit: "℃", digits: 0 },
      conductivity_method: { label: "熱伝導率の測定方法", unit: null, digits: null },
      max_temperature: { label: "最高使用温度", unit: "℃", digits: 0 },
      // 画面で計算する
      resistance: { label: "熱抵抗", unit: "m²·K/W", digits: 2 },
    },
    // 「特性」の全種類に出す列
    conditions: ["thickness", "mean_temperature", "conductivity_method", "max_temperature"],
    calculated: ["resistance"],
    // tests は「特性」の列、metrics は「比較」の値、chart は「相関グラフ」の 2 枚目の値
    types: [
      {
        id: "plastic", name: "発泡プラスチック", jis: "JIS A 9511",
        tests: ["density", "conductivity", "compressive", "bending", "tensile", "absorption", "permeance", "thickness_shrinkage", "flammability", "formaldehyde"],
        metrics: ["density", "conductivity", "compressive"], chart: "compressive",
      },
      {
        id: "inorganic", name: "無機多孔質", jis: "JIS A 9510",
        tests: ["density", "conductivity", "compressive", "bending", "shrinkage", "repellency"],
        metrics: ["density", "conductivity", "compressive"], chart: "compressive",
      },
      {
        id: "fibre", name: "人造鉱物繊維", jis: "JIS A 9504",
        tests: ["density", "conductivity", "shrink_temperature", "fiber_diameter", "particle_content", "formaldehyde"],
        metrics: ["density", "conductivity", "shrink_temperature"], chart: "shrink_temperature",
      },
    ],
    // short はグラフに添える名前
    items: [
      { type: "plastic", name: "硬質ウレタンフォーム（ポリウレタンフォーム）", short: "ウレタン", density: 36, conductivity: 0.023, compressive: 17, bending: 29, absorption: 2.1, permeance: 42, tensile: 31, thickness_shrinkage: 1.2, flammability: "合格（架空）", formaldehyde: "F☆☆☆☆（架空）", thickness: 25, mean_temperature: 23, conductivity_method: "熱流計法", max_temperature: 100 },
      { type: "plastic", name: "ビーズ法ポリスチレンフォーム", short: "ビーズ法PS", density: 26, conductivity: 0.035, compressive: 13, bending: 28, absorption: 1.1, permeance: 190, tensile: 24, thickness_shrinkage: 0.9, flammability: "合格（架空）", formaldehyde: "F☆☆☆☆（架空）", thickness: 25, mean_temperature: 23, conductivity_method: "熱流計法", max_temperature: 80 },
      { type: "plastic", name: "押出法ポリスチレンフォーム", short: "押出法PS", density: 31, conductivity: 0.027, compressive: 23, bending: 38, absorption: 0.4, permeance: 120, tensile: 42, thickness_shrinkage: 0.6, flammability: "合格（架空）", formaldehyde: "F☆☆☆☆（架空）", thickness: 25, mean_temperature: 23, conductivity_method: "熱流計法", max_temperature: 80 },
      { type: "plastic", name: "フェノールフォーム", short: "フェノール", density: 42, conductivity: 0.021, compressive: 14, bending: 21, absorption: 3.6, permeance: 95, tensile: 12, thickness_shrinkage: 1.8, flammability: "合格（架空）", formaldehyde: "F☆☆☆☆（架空）", thickness: 25, mean_temperature: 23, conductivity_method: "保護熱板法", max_temperature: 130 },
      { type: "plastic", name: "ポリエチレンフォーム", short: "ポリエチレン", density: 22, conductivity: 0.041, compressive: 4, bending: null, absorption: 0.6, permeance: 18, tensile: 20, thickness_shrinkage: 2.4, flammability: "合格（架空）", formaldehyde: "F☆☆☆☆（架空）", thickness: 25, mean_temperature: 23, conductivity_method: "熱流計法", max_temperature: 70 },
      { type: "inorganic", name: "はっ水性パーライト保温板 A", short: "パーライトA", density: 172, conductivity: 0.059, compressive: 46, bending: 27, shrinkage: 1.3, repellency: 99, thickness: 50, mean_temperature: 70, conductivity_method: "保護熱板法", max_temperature: 900 },
      { type: "inorganic", name: "はっ水性パーライト保温板 B", short: "パーライトB", density: 214, conductivity: 0.068, compressive: 63, bending: 34, shrinkage: 1.1, repellency: 99, thickness: 50, mean_temperature: 70, conductivity_method: "保護熱板法", max_temperature: 900 },
      { type: "inorganic", name: "けい酸カルシウム保温板 A", short: "けいカルA", density: 138, conductivity: 0.053, compressive: 58, bending: 31, shrinkage: 1.6, repellency: null, thickness: 50, mean_temperature: 70, conductivity_method: "保護熱板法", max_temperature: 650 },
      { type: "inorganic", name: "けい酸カルシウム保温板 B", short: "けいカルB", density: 196, conductivity: 0.063, compressive: 91, bending: 45, shrinkage: 1.4, repellency: null, thickness: 50, mean_temperature: 70, conductivity_method: "保護熱板法", max_temperature: 1000 },
      { type: "fibre", name: "グラスウール保温板 32K", short: "GW 32K", density: 32, conductivity: 0.037, shrink_temperature: 340, fiber_diameter: 6.8, particle_content: null, formaldehyde: "F☆☆☆☆（架空）", thickness: 50, mean_temperature: 70, conductivity_method: "保護熱板法", max_temperature: 300 },
      { type: "fibre", name: "グラスウール保温板 64K", short: "GW 64K", density: 64, conductivity: 0.034, shrink_temperature: 390, fiber_diameter: 6.9, particle_content: null, formaldehyde: "F☆☆☆☆（架空）", thickness: 50, mean_temperature: 70, conductivity_method: "保護熱板法", max_temperature: 350 },
      { type: "fibre", name: "ロックウール保温板 80K", short: "RW 80K", density: 80, conductivity: 0.039, shrink_temperature: 620, fiber_diameter: 4.8, particle_content: 2.9, formaldehyde: "F☆☆☆☆（架空）", thickness: 50, mean_temperature: 70, conductivity_method: "保護熱板法", max_temperature: 600 },
      { type: "fibre", name: "ロックウール保温板 150K", short: "RW 150K", density: 150, conductivity: 0.043, shrink_temperature: 660, fiber_diameter: 5.1, particle_content: 3.2, formaldehyde: "F☆☆☆☆（架空）", thickness: 50, mean_temperature: 70, conductivity_method: "保護熱板法", max_temperature: 600 },
    ],
  };
})();
