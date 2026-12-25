// 画面の側で決める値（DB には持たない）。ここの値は、画面の見た目のためのもので、測定値でも予測の結果でもない。

export const CHAT_SETTINGS = {
  // ready でない分野は「準備中」
  fields: [
    { name: "コンクリート", ready: true },
    { name: "ポリウレタンフォーム", ready: false },
    { name: "その他", ready: false },
  ],
  // 配合の提案。計算の前提と質問の選択肢の正本は Go（backend/guide_state.go）。
  // 種類の id は、サンプルのデータ（backend/seed/seed.sql）の番号。供試体の寸法は仮
  plan: {
    type_id: 1,
    specimen: { diameter_mm: 100, height_mm: 200 },
  },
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
