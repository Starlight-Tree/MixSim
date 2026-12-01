"use strict";

/* 配合の提案の計算（モック）: 文の読み取り・作る量・候補・荷姿と金額。AI にはつながない */

import "./report.js"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.js を参照）
import { DB } from "./data.ts";
import { MIXES, recipeOf, unitsOf, priceOptions, costPerM3Of, byColumnOrder, ratioOf } from "./script.js";
import { REPORT, formatFixed, reportValuesOf, shortMixName } from "./report.js";

const PLAN = REPORT.plan;
const PLAN_EPSILON = 1e-9;

// 以上は大きいほど、以下は小さいほどよい
const PLAN_TARGETS = [
  { key: "conductivity", sense: "以下" },
  { key: "strength", sense: "以上" },
];

// 対話で決める内容。target は未回答が undefined、条件なしが null。pick は { mixId } か { ratio }
const emptyDesign = () => ({
  field: null,
  typeId: null,
  target: { conductivity: undefined, strength: undefined },
  condition: { ...REPORT.default_condition },
  pick: null,
  quantity: null,
  spare: PLAN.spare_percent,
  mixer: PLAN.mixer_litres,
  wantsCost: false,
});

const targetOf = (design) => ({ conductivity: design.target.conductivity ?? null, strength: design.target.strength ?? null });

/* ---------- 文の読み取り ---------- */

const NUMBER = "(\\d+(?:\\.\\d+)?)";
const readNumber = (text, pattern) => {
  const match = text.match(pattern);
  return match ? Number(match[1]) : null;
};

// 文の中の種類名の mix_type_id（なければ null）
const namedTypeIdOf = (text) => {
  if (text.includes("高強度コンクリート")) return 3;
  if (text.includes("普通コンクリート")) return 2;
  return text.includes("断熱コンクリート") ? PLAN.type_id : null;
};

// 読み取れた項目だけを返す
function parseRequest(source) {
  // NFKC で、全角の数字や記号を半角にする
  let text = source.normalize("NFKC").replace(/(\d),(?=\d{3}(?!\d))/g, "$1");
  const found = {};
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
    found.quantity = { method: "area" };
    if (area !== null) found.quantity.area = area;
    if (thickness) found.quantity.thickness = Number(thickness[1]) * (/cm|センチ/i.test(thickness[2]) ? 10 : 1);
  } else if (volume !== null) {
    found.quantity = { method: "volume", volume };
  } else if (litres !== null) {
    found.quantity = { method: "volume", volume: litres / 1000 };
  }

  const target = {};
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

// 読み取った内容を重ねる
function mergeFound(design, found) {
  const next = { ...design, target: { ...design.target }, condition: { ...design.condition } };
  if (found.quantity) {
    // 面積と厚さは、片方だけを直せる
    next.quantity =
      found.quantity.method === "area" && design.quantity?.method === "area"
        ? { ...design.quantity, ...found.quantity }
        : { ...found.quantity };
  }
  if (found.spare !== undefined) next.spare = found.spare;
  if (found.mixer !== undefined) next.mixer = found.mixer;
  Object.assign(next.target, found.target ?? {});
  if (found.typeId !== undefined) next.typeId = found.typeId;
  if (found.priority === "cost") next.wantsCost = true;
  return next;
}

/* ---------- 作る量 ---------- */

// 練る前の量（m³。足りなければ null）
function quantityM3(quantity) {
  if (!quantity) return null;
  const positive = (...values) => values.every((value) => Number.isFinite(value) && value > 0);
  const { method, area, thickness, volume, count, diameter, height } = quantity;
  if (method === "area") return positive(area, thickness) ? (area * thickness) / 1000 : null;
  if (method === "volume") return positive(volume) ? volume : null;
  return positive(count, diameter, height) ? (count * Math.PI * (diameter / 2) ** 2 * height) / 1e9 : null;
}

const plainNumber = (value) => value.toLocaleString("ja-JP", { maximumFractionDigits: 3 });

function quantityText(quantity) {
  if (quantityM3(quantity) === null) return "未入力";
  if (quantity.method === "area") return `${plainNumber(quantity.area)} m² × 厚さ ${plainNumber(quantity.thickness)} mm`;
  if (quantity.method === "volume") return `${plainNumber(quantity.volume)} m³`;
  return `供試体 φ${plainNumber(quantity.diameter)}×${plainNumber(quantity.height)} mm を ${plainNumber(quantity.count)} 本`;
}

// 0.1 m³ 未満は L
const volumeText = (m3) => (m3 >= 0.1 ? `${formatFixed(2)(m3)} m³` : `${formatFixed(1)(m3 * 1000)} L`);

// 割増を足した量
const batchTotalOf = (design) => quantityM3(design.quantity) * (1 + design.spare / 100);

/* ---------- 配合 ---------- */

const planAnchors = () => PLAN.anchors.map((anchor) => ({ ...anchor, mix: MIXES.get(anchor.mix_id) }));
const planRangeText = () => planAnchors().map((anchor) => `${plainNumber(anchor.ratio)}:1`).join("〜");

// 1 m³ の量に使う練混ぜ（ビュー mix_unit_amounts と同じ選び方）: 体積と吸水分がそろった、いちばん新しい回
const amountBatchOf = (mixId) =>
  DB.batches
    .filter((item) => item.mix_id === mixId && item.fresh_volume_l !== null && item.absorbed_water_kg !== null)
    .sort((a, b) => b.mixed_on.localeCompare(a.mixed_on) || b.batch_no - a.batch_no)[0] ?? null;

// 軽量骨材の吸水分（kg/m³）= 記録の吸水分 ÷ 練り上がりの体積。記録がなければ null
function absorbedWaterOf(mixId) {
  const batch = amountBatchOf(mixId);
  return batch ? Math.round((batch.absorbed_water_kg * 10000) / batch.fresh_volume_l) / 10 : null;
}

// 測定値がないか、1 m³ の量に空欄があれば null（量を 0 として計算しない）
function registeredPlan(mix, condition) {
  const values = reportValuesOf(mix, condition);
  const units = unitsOf(mix.id);
  if (!values || units.some(({ kg }) => kg === null)) return null;
  return {
    ...values,
    label: shortMixName(mix),
    interpolated: false,
    ratios: recipeOf(mix.id).sort((a, b) => byColumnOrder(a.material, b.material)),
    air: mix.air_content_pct,
    units,
    absorbed: absorbedWaterOf(mix.id),
    // 量の単位を決める配合
    unitMixId: mix.id,
  };
}

// 実測の 2 配合の間を直線で結ぶ
function planAt(ratio, condition) {
  const [low, high] = planAnchors();
  const edge = [low, high].find((anchor) => Math.abs(anchor.ratio - ratio) < PLAN_EPSILON);
  if (edge) return registeredPlan(edge.mix, condition);

  const t = (ratio - low.ratio) / (high.ratio - low.ratio);
  const lerp = (from, to) => from + (to - from) * t;
  const materials = [...new Set([...recipeOf(low.mix.id), ...recipeOf(high.mix.id)].map((item) => item.material))].sort(byColumnOrder);
  const ratios = materials.map((material) => ({
    material,
    ratio: lerp(ratioOf(low.mix.id, material.id) ?? 0, ratioOf(high.mix.id, material.id) ?? 0),
  }));
  const air = lerp(low.mix.air_content_pct, high.mix.air_content_pct);
  // 容積の合計が 1 m³ になる量
  const litres = ratios.reduce((sum, item) => sum + item.ratio / item.material.specific_gravity, 0);
  const units = ratios.map(({ material, ratio: part }) => ({ material, kg: (part * (1000 - air * 10)) / litres }));
  const [from, to] = [low, high].map((anchor) => reportValuesOf(anchor.mix, condition));
  const [wetFrom, wetTo] = [low, high].map((anchor) => absorbedWaterOf(anchor.mix.id));
  const label = `P:C=${plainNumber(ratio)}:1`;
  return {
    mix: { id: "plan", name: `提案の配合（${label}）`, mix_type_id: PLAN.type_id, base_mix_id: null },
    label,
    interpolated: true,
    ratio,
    gravity: lerp(from.gravity, to.gravity),
    airDryGravity: from.airDryGravity === null || to.airDryGravity === null ? null : lerp(from.airDryGravity, to.airDryGravity),
    strength: lerp(from.strength, to.strength),
    conductivity: lerp(from.conductivity, to.conductivity),
    cost: costPerM3Of(units),
    ratios,
    air,
    units,
    absorbed: wetFrom === null || wetTo === null ? null : lerp(wetFrom, wetTo),
    unitMixId: low.mix.id,
  };
}

// 文で指定した配合。なければ null、未登録は { missing }
function pickFrom(found) {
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

const pickOf = (plan) => (plan.interpolated ? { ratio: plan.ratio } : { mixId: plan.mix.id });
const planKeyOf = (plan) => (plan.interpolated ? `r${plan.ratio}` : `m${plan.mix.id}`);

// 値がないか、範囲外なら null
function planOfPick(pick, condition) {
  if (pick.mixId !== undefined) return registeredPlan(MIXES.get(pick.mixId), condition);
  const registered = DB.mixes.find((mix) => mix.mix_type_id === PLAN.type_id && shortMixName(mix) === `P:C=${plainNumber(pick.ratio)}:1`);
  if (registered) return registeredPlan(registered, condition);
  const [low, high] = planAnchors();
  return pick.ratio >= low.ratio && pick.ratio <= high.ratio ? planAt(pick.ratio, condition) : null;
}

function candidatesOf(condition) {
  const [low, high] = planAnchors();
  const count = Math.round((high.ratio - low.ratio) / PLAN.step);
  return Array.from({ length: count + 1 }, (_, index) => planAt(Math.round((low.ratio + index * PLAN.step) * 100) / 100, condition)).filter(
    Boolean,
  );
}

// 登録の配合と、2 配合の間の配合
function allPlansOf(condition, typeId = null) {
  const registered = DB.mixes
    .filter((mix) => typeId === null || mix.mix_type_id === typeId)
    .map((mix) => registeredPlan(mix, condition))
    .filter(Boolean);
  const between =
    typeId === null || typeId === PLAN.type_id ? candidatesOf(condition).filter((plan) => plan.interpolated) : [];
  return [...registered, ...between];
}

const meetsPlanTarget = (plan, target, { key, sense }) =>
  target[key] === null || (sense === "以上" ? plan[key] >= target[key] - PLAN_EPSILON : plan[key] <= target[key] + PLAN_EPSILON);
const meetsAllTargets = (plan, target) => PLAN_TARGETS.every((rule) => meetsPlanTarget(plan, target, rule));
// 届かない目標（強度が先）
const failedTargetsOf = (plan, target) =>
  PLAN_TARGETS.filter(
    (rule) => target[rule.key] !== null && (plan[rule.key] === null || !meetsPlanTarget(plan, target, rule)),
  ).reverse();
const feasibleOf = (design) =>
  allPlansOf(design.condition, design.typeId).filter((plan) => meetsAllTargets(plan, targetOf(design)));

/* ---------- 荷姿と金額 ---------- */

// 荷姿の単位に直す（直せなければ null）
function amountInPackageUnit(material, kg, unit) {
  const bulk = material.bulk_density_kg_per_l;
  if (unit === "kg") return kg;
  if (unit === "t") return kg / 1000;
  if (!bulk) return null;
  if (unit === "L") return kg / bulk;
  return unit === "m³" ? kg / bulk / 1000 : null;
}

// 買う金額が最も安い荷姿。usedYen は使う分の金額
function purchaseOf(material, kg) {
  return (
    priceOptions(material.id)
      .map((pack) => {
        const need = amountInPackageUnit(material, kg, pack.content_unit);
        if (need === null) return null;
        const count = Math.ceil(need / pack.content_amount - PLAN_EPSILON);
        return { pack, count, yen: count * pack.price_yen, usedYen: (need / pack.content_amount) * pack.price_yen };
      })
      .filter(Boolean)
      .sort((a, b) => a.yen - b.yen || a.usedYen - b.usedYen)[0] ?? null
  );
}

function orderOf(plan, totalM3) {
  const rows = plan.units.map(({ material, kg }) => ({ material, kg: kg * totalM3, purchase: purchaseOf(material, kg * totalM3) }));
  const sumOf = (key) => rows.reduce((sum, row) => sum + (row.purchase?.[key] ?? 0), 0);
  return { rows, yen: sumOf("yen"), usedYen: sumOf("usedYen") };
}

/* ---------- 候補の選び方 ---------- */

// score は小さいほどよい
const PLAN_MERITS = [
  { key: "insulation", score: (plan) => plan.conductivity },
  { key: "strength", score: (plan) => -plan.strength },
  { key: "cost", score: (plan) => plan.cost },
];
// 断熱を求める配合の、熱伝導率の上限
const INSULATING_MAX = Math.max(...PLAN.choices.insulation.map((item) => item.conductivity ?? 0));
const isInsulating = (plan) => plan.conductivity <= INSULATING_MAX + PLAN_EPSILON;
const meritOf = (key) => PLAN_MERITS.find((merit) => merit.key === key);
const bestOf = (plans, { score }) => plans.reduce((found, plan) => (score(plan) < score(found) ? plan : found));
// 熱伝導率の低い順
const byConductivity = (a, b) => a.conductivity - b.conductivity;

// 2 配合の間は、特徴が一番のものと P:C が 0.5 刻みのものに絞る
function listPoolOf(feasible) {
  if (!feasible.length) return [];
  const best = new Set(PLAN_MERITS.map((merit) => bestOf(feasible, merit)));
  return feasible.filter((plan) => !plan.interpolated || best.has(plan) || Number.isInteger(plan.ratio * 2)).sort(byConductivity);
}

// 断熱・強度・材料費がそれぞれ一番の配合。足りなければ中ほどを足す
function representativesOf(feasible) {
  const pool = listPoolOf(feasible);
  if (pool.length <= 3) return pool;
  const picks = new Set(["insulation", "strength", "cost"].map((key) => bestOf(pool, meritOf(key))));
  while (picks.size < 3) {
    const rest = pool.filter((plan) => !picks.has(plan));
    picks.add(rest[Math.floor((rest.length - 1) / 2)]);
  }
  return [...picks].sort(byConductivity);
}

const rankedOf = (feasible, key) => listPoolOf(feasible).sort((a, b) => meritOf(key).score(a) - meritOf(key).score(b)).slice(0, 3);

// 条件を 1 つだけゆるめれば作れる値
function relaxationsOf(candidates, target) {
  return PLAN_TARGETS.flatMap((rule) => {
    if (target[rule.key] === null) return [];
    const others = candidates.filter((plan) =>
      PLAN_TARGETS.every((other) => other.key === rule.key || meetsPlanTarget(plan, target, other)),
    );
    if (!others.length) return [];
    const upper = rule.sense === "以下";
    const reachable = (upper ? Math.min : Math.max)(...others.map((plan) => plan[rule.key]));
    // ゆるくなる側へ丸める
    const scale = rule.key === "conductivity" ? 1000 : 100;
    const value = (upper ? Math.ceil(reachable * scale - 1e-6) : Math.floor(reachable * scale + 1e-6)) / scale;
    return [{ key: rule.key, value }];
  });
}

export {
  PLAN, PLAN_EPSILON, PLAN_TARGETS, emptyDesign, targetOf, namedTypeIdOf, parseRequest, mergeFound, quantityM3,
  plainNumber, quantityText, volumeText, batchTotalOf, planAnchors, planRangeText, absorbedWaterOf, registeredPlan,
  planAt, pickFrom, pickOf, planKeyOf, planOfPick, allPlansOf, meetsAllTargets, failedTargetsOf, feasibleOf, orderOf,
  INSULATING_MAX, isInsulating, meritOf, bestOf, listPoolOf, representativesOf, rankedOf, relaxationsOf,
};
