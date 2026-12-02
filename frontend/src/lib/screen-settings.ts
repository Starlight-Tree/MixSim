// 画面の側で決める値（DB には持たない）。ここの値は、画面の見た目のためのもので、測定値でも予測の結果でもない。

export const CHAT_SETTINGS = {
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
  // 配合の提案。anchors の 2 配合の間は直線で結ぶ（ratio は P:C のかさ容積比）。
  // 配合・種類の id は、サンプルのデータ（backend/seed/seed.sql）の番号。割増・ミキサー・供試体の寸法は初期値（仮）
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

// 保温材の「特性」の全種類に出す列と、画面で計算する列の名前（値の定義は DB の insulation_products の列）
export const INSULATION_CONDITIONS = {
  thickness: { label: "厚さ", unit: "mm", digits: 0 },
  mean_temperature: { label: "測定の平均温度", unit: "℃", digits: 0 },
  conductivity_method: { label: "熱伝導率の測定方法", unit: null, digits: null },
  max_temperature: { label: "最高使用温度", unit: "℃", digits: 0 },
} as const;
export const INSULATION_CALCULATED = {
  resistance: { label: "熱抵抗", unit: "m²·K/W", digits: 2 },
} as const;
