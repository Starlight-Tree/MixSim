"use strict";

/* 配合の提案の計算（モック）: 文の読み取り・作る量・候補・荷姿と金額。AI にはつながない */

import "./report.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import { DB } from "./data.ts";
import { MIXES, recipeOf, unitsOf, priceOptions, costPerM3Of, byColumnOrder, ratioOf } from "./script.ts";
import { REPORT, formatFixed, reportValuesOf, shortMixName } from "./report.ts";
import type { ReportCondition, ReportValues } from "./report.ts";
import { required } from "./dom.ts";
import type { Material, Mix, RecipeItem } from "./types.ts";

const PLAN = REPORT.plan;
const PLAN_EPSILON = 1e-9;

// 目標にできる項目。以上は大きいほど、以下は小さいほどよい
type TargetKey = "conductivity" | "strength";
type PlanRule = { key: TargetKey; sense: "以上" | "以下" };
const PLAN_TARGETS: PlanRule[] = [
  { key: "conductivity", sense: "以下" },
  { key: "strength", sense: "以上" },
];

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
type Design = {
  field: string | null;
  typeId: number | null;
  target: DesignTarget;
  condition: ReportCondition;
  pick: Pick | null;
  quantity: Quantity | null;
  spare: number;
  mixer: number;
  wantsCost: boolean;
};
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

// 1 m³ の材料ごとの量
type PlanUnit = { material: Material; kg: number };
// 提案できる配合。登録の配合か、2 配合の間（interpolated）
type PlanBase = ReportValues & {
  label: string;
  ratios: RecipeItem[];
  air: number;
  units: PlanUnit[];
  absorbed: number | null;
  // 量の単位を決める配合
  unitMixId: number;
};
type RegisteredPlan = PlanBase & { interpolated: false; mix: Mix };
type InterpolatedPlan = PlanBase & { interpolated: true; ratio: number };
type Plan = RegisteredPlan | InterpolatedPlan;
type PlanTarget = { conductivity: number | null; strength: number | null };

// 対話で決める内容。target は未回答が undefined、条件なしが null。pick は { mixId } か { ratio }
const emptyDesign = (): Design => ({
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

const targetOf = (design: Design): PlanTarget => ({ conductivity: design.target.conductivity ?? null, strength: design.target.strength ?? null });

/* ---------- 文の読み取り ---------- */

const NUMBER = "(\\d+(?:\\.\\d+)?)";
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

// 読み取った内容を重ねる
function mergeFound(design: Design, found: Found) {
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

// 0.1 m³ 未満は L
const volumeText = (m3: number) => (m3 >= 0.1 ? `${formatFixed(2)(m3)} m³` : `${formatFixed(1)(m3 * 1000)} L`);

// 割増を足した量
const batchTotalOf = (design: Design) => Number(quantityM3(design.quantity)) * (1 + design.spare / 100);

/* ---------- 配合 ---------- */

const planAnchors = () =>
  PLAN.anchors.map((anchor) => ({ ...anchor, mix: required(MIXES.get(anchor.mix_id), `配合 ${anchor.mix_id}`) }));
// 実測の 2 配合（P:C の小さい方と大きい方）
const planEnds = () => {
  const [low, high] = planAnchors();
  return [required(low, "提案の配合の下端"), required(high, "提案の配合の上端")] as const;
};
const planRangeText = () => planAnchors().map((anchor) => `${plainNumber(anchor.ratio)}:1`).join("〜");

// 1 m³ の量に使う練混ぜ（ビュー mix_unit_amounts と同じ選び方）: 体積と吸水分がそろった、いちばん新しい回
const amountBatchOf = (mixId: number) =>
  DB.batches
    .filter((item) => item.mix_id === mixId && item.fresh_volume_l !== null && item.absorbed_water_kg !== null)
    .sort((a, b) => b.mixed_on.localeCompare(a.mixed_on) || b.batch_no - a.batch_no)[0] ?? null;

// 軽量骨材の吸水分（kg/m³）= 記録の吸水分 ÷ 練り上がりの体積。記録がなければ null
function absorbedWaterOf(mixId: number) {
  const batch = amountBatchOf(mixId);
  return batch ? Math.round((Number(batch.absorbed_water_kg) * 10000) / Number(batch.fresh_volume_l)) / 10 : null;
}

// 測定値がないか、1 m³ の量に空欄があれば null（量を 0 として計算しない）
function registeredPlan(mix: Mix, condition: ReportCondition): RegisteredPlan | null {
  const values = reportValuesOf(mix, condition);
  const all = unitsOf(mix.id);
  const units = all.flatMap(({ material, kg }) => (kg === null ? [] : [{ material, kg }]));
  if (!values || units.length < all.length) return null;
  return {
    ...values,
    mix,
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
function planAt(ratio: number, condition: ReportCondition): Plan | null {
  const [low, high] = planEnds();
  const edge = [low, high].find((anchor) => Math.abs(anchor.ratio - ratio) < PLAN_EPSILON);
  if (edge) return registeredPlan(edge.mix, condition);

  const t = (ratio - low.ratio) / (high.ratio - low.ratio);
  const lerp = (from: number | null, to: number | null) => Number(from) + (Number(to) - Number(from)) * t;
  const materials = [...new Set([...recipeOf(low.mix.id), ...recipeOf(high.mix.id)].map((item) => item.material))].sort(byColumnOrder);
  const ratios = materials.map((material) => ({
    material,
    ratio: lerp(ratioOf(low.mix.id, material.id) ?? 0, ratioOf(high.mix.id, material.id) ?? 0),
  }));
  const air = lerp(low.mix.air_content_pct, high.mix.air_content_pct);
  // 容積の合計が 1 m³ になる量
  const litres = ratios.reduce((sum, item) => sum + item.ratio / Number(item.material.specific_gravity), 0);
  const units = ratios.map(({ material, ratio: part }) => ({ material, kg: (part * (1000 - air * 10)) / litres }));
  const from = required(reportValuesOf(low.mix, condition), "下端の配合の値");
  const to = required(reportValuesOf(high.mix, condition), "上端の配合の値");
  const wetFrom = absorbedWaterOf(low.mix.id);
  const wetTo = absorbedWaterOf(high.mix.id);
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

const pickOf = (plan: Plan): Pick => (plan.interpolated ? { ratio: plan.ratio } : { mixId: plan.mix.id });
const planKeyOf = (plan: Plan) => (plan.interpolated ? `r${plan.ratio}` : `m${plan.mix.id}`);

// 値がないか、範囲外なら null
function planOfPick(pick: Pick, condition: ReportCondition) {
  if ("mixId" in pick) return registeredPlan(required(MIXES.get(pick.mixId), `配合 ${pick.mixId}`), condition);
  const registered = DB.mixes.find((mix) => mix.mix_type_id === PLAN.type_id && shortMixName(mix) === `P:C=${plainNumber(pick.ratio)}:1`);
  if (registered) return registeredPlan(registered, condition);
  const [low, high] = planEnds();
  return pick.ratio >= low.ratio && pick.ratio <= high.ratio ? planAt(pick.ratio, condition) : null;
}

function candidatesOf(condition: ReportCondition) {
  const [low, high] = planEnds();
  const count = Math.round((high.ratio - low.ratio) / PLAN.step);
  return Array.from({ length: count + 1 }, (_, index) => planAt(Math.round((low.ratio + index * PLAN.step) * 100) / 100, condition)).flatMap(
    (plan) => plan ?? [],
  );
}

// 登録の配合と、2 配合の間の配合
function allPlansOf(condition: ReportCondition, typeId: number | null = null): Plan[] {
  const registered = DB.mixes
    .filter((mix) => typeId === null || mix.mix_type_id === typeId)
    .flatMap((mix) => registeredPlan(mix, condition) ?? []);
  const between =
    typeId === null || typeId === PLAN.type_id ? candidatesOf(condition).filter((plan) => plan.interpolated) : [];
  return [...registered, ...between];
}

const meetsPlanTarget = (plan: ReportValues, target: PlanTarget, { key, sense }: PlanRule) => {
  const limit = target[key];
  return limit === null || (sense === "以上" ? Number(plan[key]) >= limit - PLAN_EPSILON : Number(plan[key]) <= limit + PLAN_EPSILON);
};
const meetsAllTargets = (plan: ReportValues, target: PlanTarget) => PLAN_TARGETS.every((rule) => meetsPlanTarget(plan, target, rule));
// 届かない目標（強度が先）
const failedTargetsOf = (plan: ReportValues, target: PlanTarget) =>
  PLAN_TARGETS.filter(
    (rule) => target[rule.key] !== null && (plan[rule.key] === null || !meetsPlanTarget(plan, target, rule)),
  ).reverse();
const feasibleOf = (design: Design) =>
  allPlansOf(design.condition, design.typeId).filter((plan) => meetsAllTargets(plan, targetOf(design)));

/* ---------- 荷姿と金額 ---------- */

// 荷姿の単位に直す（直せなければ null）
function amountInPackageUnit(material: Material, kg: number, unit: string) {
  const bulk = material.bulk_density_kg_per_l;
  if (unit === "kg") return kg;
  if (unit === "t") return kg / 1000;
  if (!bulk) return null;
  if (unit === "L") return kg / bulk;
  return unit === "m³" ? kg / bulk / 1000 : null;
}

// 買う金額が最も安い荷姿。usedYen は使う分の金額
function purchaseOf(material: Material, kg: number) {
  return (
    priceOptions(material.id)
      .flatMap((pack) => {
        const need = amountInPackageUnit(material, kg, pack.content_unit);
        if (need === null) return [];
        const count = Math.ceil(need / pack.content_amount - PLAN_EPSILON);
        return [{ pack, count, yen: count * pack.price_yen, usedYen: (need / pack.content_amount) * pack.price_yen }];
      })
      .sort((a, b) => a.yen - b.yen || a.usedYen - b.usedYen)[0] ?? null
  );
}

function orderOf(plan: Plan, totalM3: number) {
  const rows = plan.units.map(({ material, kg }) => ({ material, kg: kg * totalM3, purchase: purchaseOf(material, kg * totalM3) }));
  const sumOf = (key: "yen" | "usedYen") => rows.reduce((sum, row) => sum + (row.purchase?.[key] ?? 0), 0);
  return { rows, yen: sumOf("yen"), usedYen: sumOf("usedYen") };
}

/* ---------- 候補の選び方 ---------- */

// score は小さいほどよい
type PlanMerit = { key: string; score: (plan: Plan) => number };
const PLAN_MERITS: PlanMerit[] = [
  { key: "insulation", score: (plan) => Number(plan.conductivity) },
  { key: "strength", score: (plan) => -Number(plan.strength) },
  { key: "cost", score: (plan) => Number(plan.cost) },
];
// 断熱を求める配合の、熱伝導率の上限
const INSULATING_MAX = Math.max(...PLAN.choices.insulation.map((item) => item.conductivity ?? 0));
const isInsulating = (plan: Plan) => Number(plan.conductivity) <= INSULATING_MAX + PLAN_EPSILON;
const meritOf = (key: string) => required(PLAN_MERITS.find((merit) => merit.key === key), `提案の選び方「${key}」`);
const bestOf = (plans: Plan[], { score }: PlanMerit) => plans.reduce((found, plan) => (score(plan) < score(found) ? plan : found));
// 熱伝導率の低い順
const byConductivity = (a: Plan, b: Plan) => Number(a.conductivity) - Number(b.conductivity);

// 2 配合の間は、特徴が一番のものと P:C が 0.5 刻みのものに絞る
function listPoolOf(feasible: Plan[]) {
  if (!feasible.length) return [];
  const best = new Set(PLAN_MERITS.map((merit) => bestOf(feasible, merit)));
  return feasible.filter((plan) => !plan.interpolated || best.has(plan) || Number.isInteger(plan.ratio * 2)).sort(byConductivity);
}

// 断熱・強度・材料費がそれぞれ一番の配合。足りなければ中ほどを足す
function representativesOf(feasible: Plan[]) {
  const pool = listPoolOf(feasible);
  if (pool.length <= 3) return pool;
  const picks = new Set(["insulation", "strength", "cost"].map((key) => bestOf(pool, meritOf(key))));
  while (picks.size < 3) {
    const rest = pool.filter((plan) => !picks.has(plan));
    picks.add(required(rest[Math.floor((rest.length - 1) / 2)], "中ほどの配合"));
  }
  return [...picks].sort(byConductivity);
}

const rankedOf = (feasible: Plan[], key: string) => listPoolOf(feasible).sort((a, b) => meritOf(key).score(a) - meritOf(key).score(b)).slice(0, 3);

// 条件を 1 つだけゆるめれば作れる値
function relaxationsOf(candidates: Plan[], target: PlanTarget) {
  return PLAN_TARGETS.flatMap((rule) => {
    if (target[rule.key] === null) return [];
    const others = candidates.filter((plan) =>
      PLAN_TARGETS.every((other) => other.key === rule.key || meetsPlanTarget(plan, target, other)),
    );
    if (!others.length) return [];
    const upper = rule.sense === "以下";
    const reachable = (upper ? Math.min : Math.max)(...others.map((plan) => Number(plan[rule.key])));
    // ゆるくなる側へ丸める
    const scale = rule.key === "conductivity" ? 1000 : 100;
    const value = (upper ? Math.ceil(reachable * scale - 1e-6) : Math.floor(reachable * scale + 1e-6)) / scale;
    return [{ key: rule.key, value }];
  });
}

export type { Design, DesignTarget, Found, Pick, Plan, PlanRule, PlanTarget, Quantity, RegisteredPlan };
export {
  PLAN, PLAN_EPSILON, PLAN_TARGETS, emptyDesign, targetOf, namedTypeIdOf, parseRequest, mergeFound, quantityM3,
  plainNumber, quantityText, volumeText, batchTotalOf, planAnchors, planEnds, planRangeText, absorbedWaterOf, registeredPlan,
  planAt, pickFrom, pickOf, planKeyOf, planOfPick, allPlansOf, meetsAllTargets, failedTargetsOf, feasibleOf, orderOf,
  INSULATING_MAX, isInsulating, meritOf, bestOf, listPoolOf, representativesOf, rankedOf, relaxationsOf,
};
