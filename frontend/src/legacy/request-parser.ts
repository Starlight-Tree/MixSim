"use strict";

/* 通常の会話の発話から、作る相談（配合・作る量・目標）を読み取る。ガイドモードへの案内（start_guide）に使う。計算は API（Go） */

import "./report.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import { DB } from "./data.ts";
import { REPORT } from "./report.ts";

const PLAN = REPORT.plan;
// 作る量。方法ごとに使う項目が違う（面積と厚さは、片方だけのこともある）
type Quantity = {
  method: "specimens" | "area" | "volume";
  area?: number;
  thickness?: number;
  volume?: number;
  count?: number;
  diameter?: number;
  height?: number;
};
// 決めた配合: { mixId }（登録の配合）か { ratio }（P:C。2 配合の間も含む）
type Pick = { mixId: number } | { ratio: number };
// target は、未回答が undefined、条件なしが null
type DesignTarget = { conductivity: number | null | undefined; strength: number | null | undefined };
// 文から読み取れた項目
type Found = {
  mixer?: number;
  spare?: number;
  quantity?: Quantity;
  target?: Partial<DesignTarget>;
  curingId?: number;
  age?: number;
  beads?: boolean;
  ratio?: number;
  nominal?: number;
  typeId?: number;
  otherField?: string;
  priority?: "cost" | "insulation" | "strength";
  more?: boolean;
  mixId?: number;
};

// 「.5」は 0.5（「5」と読まない）
const NUMBER = "(\\d+(?:\\.\\d+)?|\\.\\d+)";
const readNumber = (text: string, pattern: RegExp) => {
  const match = text.match(pattern);
  return match ? Number(match[1]) : null;
};

// 文の中の種類名の mix_type_id（なければ null）
const namedTypeIdOf = (text: string) => {
  if (text.includes("高強度コンクリート")) return 3;
  if (text.includes("普通コンクリート")) return 2;
  return text.includes("断熱コンクリート") ? PLAN.type_id : null;
};

// 読み取れた項目だけを返す
function parseRequest(source: string) {
  // NFKC で、全角の数字や記号を半角にする
  let text = source.normalize("NFKC").replace(/(\d),(?=\d{3}(?!\d))/g, "$1");
  const found: Found = {};
  // ミキサーの容量は、作る量と区別するために先に読む
  const mixer =
    text.match(new RegExp(`ミキサー(?:は|の容量は?|が)?\\s*${NUMBER}\\s*(?:L|リットル)`, "i")) ??
    text.match(new RegExp(`${NUMBER}\\s*(?:L|リットル)\\s*(?:の)?ミキサー`, "i"));
  if (mixer) {
    found.mixer = Number(mixer[1]);
    text = text.replace(mixer[0], " ");
  }
  const spare = readNumber(text, new RegExp(`(?:割り?増し?|ロス)(?:率)?(?:は|を)?\\s*${NUMBER}\\s*%`));
  if (spare !== null) found.spare = spare;

  const count = readNumber(text, /(\d+)\s*本/);
  const size = text.match(new RegExp(`[φΦ⌀]\\s*${NUMBER}\\s*[x×*]\\s*${NUMBER}`));
  const area = readNumber(text, new RegExp(`${NUMBER}\\s*(?:m2|平米|平方メートル|平方m)`, "i"));
  const thickness = text.match(new RegExp(`厚(?:さ|み)?(?:は|が|を)?\\s*${NUMBER}\\s*(mm|cm|ミリ|センチ)`, "i"));
  const volume = readNumber(text, new RegExp(`${NUMBER}\\s*(?:m3|立米|立方メートル|立方m)`, "i"));
  const litres = readNumber(text, new RegExp(`${NUMBER}\\s*(?:L(?![a-z])|リットル)`, "i"));
  if (count !== null) {
    found.quantity = {
      method: "specimens",
      count,
      diameter: size ? Number(size[1]) : PLAN.specimen.diameter_mm,
      height: size ? Number(size[2]) : PLAN.specimen.height_mm,
    };
  } else if (area !== null || thickness) {
    const quantity: Quantity = { method: "area" };
    if (area !== null) quantity.area = area;
    if (thickness) quantity.thickness = Number(thickness[1]) * (/cm|センチ/i.test(thickness[2] ?? "") ? 10 : 1);
    found.quantity = quantity;
  } else if (volume !== null) {
    found.quantity = { method: "volume", volume };
  } else if (litres !== null) {
    found.quantity = { method: "volume", volume: litres / 1000 };
  }

  const target: Partial<DesignTarget> = {};
  const conductivity = readNumber(text, new RegExp(`熱伝導率(?:は|が|を|:)?\\s*${NUMBER}`));
  const strength = readNumber(text, new RegExp(`(?<!呼び)強度(?:は|が|を|:)?\\s*${NUMBER}`));
  if (conductivity !== null) target.conductivity = conductivity;
  // 「断熱は不要」は、熱伝導率を条件にしない
  else if (/断熱(?:性能?)?(?:は|も)?\s*(?:不要|必要ない|いらない)/.test(text)) target.conductivity = null;
  if (strength !== null) target.strength = strength;
  if (Object.keys(target).length) found.target = target;

  if (text.includes("気中")) found.curingId = 2;
  else if (text.includes("水中")) found.curingId = 1;
  const age = readNumber(text, /(\d+)\s*日/);
  if (age === 7 || age === 28) found.age = age;

  const ratio = readNumber(text, new RegExp(`${NUMBER}\\s*(?::|対)\\s*1(?!\\d)`));
  if (/ビーズ|B\s*:\s*C/i.test(text)) found.beads = true;
  else if (ratio !== null) found.ratio = ratio;

  const nominal = readNumber(text, /呼び強度\s*(\d+)/);
  if (nominal !== null) found.nominal = nominal;

  const typeId = namedTypeIdOf(text);
  if (typeId !== null) found.typeId = typeId;
  if (text.includes("ウレタン")) found.otherField = "ポリウレタンフォーム";

  if (/安く|安い|安価|費用を|コスト/.test(text)) found.priority = "cost";
  else if (/もっと断熱|断熱(?:性能?)?(?:を)?(?:優先|重視|高く|良く|よく|上げ)|熱伝導率を(?:下げ|低く)|軽く/.test(text)) found.priority = "insulation";
  else if (/強く|強度を(?:優先|重視|上げ|高く)/.test(text)) found.priority = "strength";
  if (/(?:ほか|他)の候補/.test(text)) found.more = true;
  return found;
}

// 練る前の量（m³。足りなければ null）
function quantityM3(quantity: Quantity | null) {
  if (!quantity) return null;
  const positive = (...values: (number | undefined)[]) =>
    values.every((value) => value !== undefined && Number.isFinite(value) && value > 0);
  const { method, area, thickness, volume, count, diameter, height } = quantity;
  if (method === "area") return positive(area, thickness) ? (Number(area) * Number(thickness)) / 1000 : null;
  if (method === "volume") return positive(volume) ? Number(volume) : null;
  return positive(count, diameter, height) ? (Number(count) * Math.PI * (Number(diameter) / 2) ** 2 * Number(height)) / 1e9 : null;
}

const plainNumber = (value: number) => value.toLocaleString("ja-JP", { maximumFractionDigits: 3 });

function quantityText(quantity: Quantity | null) {
  if (!quantity || quantityM3(quantity) === null) return "未入力";
  if (quantity.method === "area") return `${plainNumber(Number(quantity.area))} m² × 厚さ ${plainNumber(Number(quantity.thickness))} mm`;
  if (quantity.method === "volume") return `${plainNumber(Number(quantity.volume))} m³`;
  return `供試体 φ${plainNumber(Number(quantity.diameter))}×${plainNumber(Number(quantity.height))} mm を ${plainNumber(Number(quantity.count))} 本`;
}

// 文で指定した配合。なければ null、未登録は { missing }
function pickFrom(found: Found): Pick | { missing: string } | null {
  // 回答の配合を引き継ぐとき
  if (found.mixId !== undefined) return { mixId: found.mixId };
  if (found.beads) {
    const beads = DB.mixes.find((mix) => mix.name.includes("ビーズ"));
    return beads ? { mixId: beads.id } : { missing: "ビーズコンクリート" };
  }
  if (found.nominal !== undefined) {
    const name = `呼び強度 ${found.nominal}`;
    const mix = DB.mixes.find((item) => item.name === name);
    return mix ? { mixId: mix.id } : { missing: name };
  }
  return found.ratio === undefined ? null : { ratio: found.ratio };
}

export type { DesignTarget, Found, Pick, Quantity };
export {
  PLAN,
  namedTypeIdOf,
  parseRequest,
  quantityM3,
  plainNumber,
  quantityText,
  pickFrom,
};
