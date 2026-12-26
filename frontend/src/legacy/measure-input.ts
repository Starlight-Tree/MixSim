// 測定値の入力の計算と検査（画面の部品とデータに触れない）。measure.ts が使う。
// 検査の範囲と文は、API（backend/measurements.go）と同じにする。決めるのは API で、ここは、送る前に欄の下へ誤りを出すため

const CURING_IDS = [1, 2]; // 水中・気中
const AGES = [7, 28];
const MAX_TESTS = CURING_IDS.length * AGES.length;
const MAX_STRENGTHS = 3;
const FIRST_DAY = "2020-01-01";
const AMOUNT_SLACK = 0.05; // 水のほかの材料の、配合の比率からのずれ
const AMOUNT_STEP = 0.001; // 量の 1 目盛り。少ない材料は、丸めるだけで比率から 5% を超えることがあるので、この分までは通す
const WATER_SLACK = 0.01; // 水の、丸めの誤差とみなす分
const EPSILON = 1e-9;

// 配合の材料。ratio は質量の比率、unitKg は 1 m³ を練るときに量る kg（水は、軽量骨材が吸う分も含む。分からなければ null）
type RecipeMaterial = { id: number; name: string; category: string; gravity: number | null; ratio: number; unitKg: number | null };

// 欄の数値。null は空欄、NaN は数字でない
type Entered = number | null;

// POST /api/measurements の本文（検査を通ったものだけを送る）
type MeasureTest = { curing_id: number; age_days: number; strengths: Entered[]; dry_gravity: Entered; conductivity: Entered };
type MeasureNewMix = { name: string; aggregate_id: number; cement_id: number; ratio: number; water_cement_pct: number; air_content_pct: number };
type MeasureBody = {
  entry_id: string;
  mix_id?: number;
  new_mix?: MeasureNewMix;
  batch: {
    mixed_on: string;
    fresh_volume_l: Entered;
    amounts: { material_id: number; amount: Entered }[];
    slump_cm?: Entered;
    air_content_pct?: Entered;
  };
  tests: MeasureTest[];
};

// 項目の場所（API の fields と同じ名前。tests[0].dry_gravity など）→ 直し方の文
type Problems = Record<string, string>;

/* ---------- 数値と日付 ---------- */

function parseEntered(text: string): Entered {
  const plain = text.normalize("NFKC").replaceAll(",", "").trim();
  if (!plain) return null;
  return /^-?(\d+\.?\d*|\.\d+)$/.test(plain) ? Number(plain) : Number.NaN;
}

const round3 = (value: number) => Math.round(value * 1000) / 1000;
const fixed3 = (value: number) => round3(value).toFixed(3);
const kgText = (value: number) => `${fixed3(value)} kg`;
const plain = (value: number) => value.toLocaleString("ja-JP", { maximumFractionDigits: 3 });

// 日本時間の今日（YYYY-MM-DD）
const todayInJapan = (now = new Date()) => new Date(now.getTime() + 9 * 3600_000).toISOString().slice(0, 10);

function daysBefore(day: string, days: number) {
  const date = new Date(`${day}T00:00:00Z`);
  date.setUTCDate(date.getUTCDate() - days);
  return date.toISOString().slice(0, 10);
}

const dateText = (day: string) => {
  const [year, month, date] = day.split("-").map(Number);
  return `${year}年${month}月${date}日`;
};

/* ---------- 量 ---------- */

const isWater = (material: RecipeMaterial) => material.category === "水";
const isLight = (material: RecipeMaterial) => material.category === "軽量骨材";

// 量った量の単位。軽量骨材の配合の AE剤は ml、ほかは kg
const weighedUnitOf = (material: RecipeMaterial, recipe: RecipeMaterial[]) =>
  material.name === "AE剤" && material.gravity !== null && recipe.some(isLight) ? "ml" : "kg";
const toKg = (amount: number, material: RecipeMaterial, unit: string) => (unit === "ml" ? (amount * Number(material.gravity)) / 1000 : amount);
const fromKg = (kg: number, material: RecipeMaterial, unit: string) => (unit === "ml" ? (kg / Number(material.gravity)) * 1000 : kg);

// 配合どおりに volume（L）を練るときの量（小数 3 桁の文字。1 m³ の量がなければ空）
function defaultAmount(material: RecipeMaterial, recipe: RecipeMaterial[], volume: number) {
  if (material.unitKg === null) return "";
  return fixed3(fromKg((material.unitKg * volume) / 1000, material, weighedUnitOf(material, recipe)));
}

type Weighed = { material: RecipeMaterial; kg: number };

// 全部の材料の kg。空欄や数字でない量があれば null
function weighedOf(amounts: MeasureBody["batch"]["amounts"], recipe: RecipeMaterial[]): Weighed[] | null {
  const rows: Weighed[] = [];
  for (const material of recipe) {
    const amount = amounts.find((row) => row.material_id === material.id)?.amount;
    if (amount === null || amount === undefined || !(amount > 0)) return null;
    rows.push({ material, kg: toKg(amount, material, weighedUnitOf(material, recipe)) });
  }
  return rows;
}

const sumOf = (rows: Weighed[], value: (row: Weighed) => number) => rows.reduce((sum, row) => sum + value(row), 0);

// 生比重（単位容積質量。量った量の合計 ÷ 体積）。計算できなければ null
function freshGravityOf({ amounts, fresh_volume_l: volume }: MeasureBody["batch"], recipe: RecipeMaterial[]) {
  const rows = weighedOf(amounts, recipe);
  if (!rows || volume === null || !(volume > 0)) return null;
  return round3(sumOf(rows, ({ kg }) => kg) / volume);
}

// 水セメント比の分の水（kg）。セメントの量がなければ null
function effectiveWaterOf(cementKg: Entered, recipe: RecipeMaterial[]) {
  const ratioOf = (category: string) => recipe.filter((material) => material.category === category).reduce((sum, material) => sum + material.ratio, 0);
  if (cementKg === null || !(cementKg > 0) || !ratioOf("セメント")) return null;
  return (cementKg * ratioOf("水")) / ratioOf("セメント");
}

/* ---------- 検査 ---------- */

// today は、日本時間の今日
function problemsOf(body: MeasureBody, recipe: RecipeMaterial[], today: string): Problems {
  const problems: Problems = {};
  const add = (path: string, text: string) => {
    problems[path] ??= text;
  };
  const number = (path: string, name: string, value: Entered, low: number, high: number, digits: number) => {
    if (value === null) add(path, `${name}を入れてください。`);
    else if (Number.isNaN(value)) add(path, "数字を入れてください。");
    else if (value < low || value > high) add(path, `${plain(low)}〜${plain(high)} の値を入れてください。`);
    else if (Math.abs(value * 10 ** digits - Math.round(value * 10 ** digits)) > 1e-6) add(path, `小数は ${digits} 桁までにしてください。`);
    else return true;
    return false;
  };
  const { batch, tests } = body;

  if (body.new_mix) {
    const { name } = body.new_mix;
    if (!name.trim()) add("new_mix.name", "名前を入れてください。");
    else if ([...name.trim()].length > 100) add("new_mix.name", "100 文字までの名前を、1 行で入れてください。");
  }

  tests.forEach((test, index) => {
    const at = `tests[${index}]`;
    if (tests.slice(0, index).some((other) => other.curing_id === test.curing_id && other.age_days === test.age_days)) {
      add(`${at}.age_days`, "同じ養生と材齢の組が、もうあります。");
    }
    if (!test.strengths.length) add(`${at}.strengths`, "圧縮強度を入れてください。");
    test.strengths.forEach((value, order) => number(`${at}.strengths[${order}]`, "圧縮強度", value, 0.01, 150, 3));
    number(`${at}.conductivity`, "熱伝導率", test.conductivity, 0.02, 3, 3);
  });

  const oldest = Math.max(0, ...tests.map((test) => test.age_days));
  if (!batch.mixed_on) add("batch.mixed_on", "練った日を入れてください。");
  else if (batch.mixed_on < FIRST_DAY) add("batch.mixed_on", "2020年1月1日以後の日付を入れてください。");
  else if (batch.mixed_on > daysBefore(today, oldest)) {
    add("batch.mixed_on", `材齢 ${oldest} 日に届く日付（${dateText(daysBefore(today, oldest))}以前）を入れてください。`);
  }
  const volumeOk = number("batch.fresh_volume_l", "体積", batch.fresh_volume_l, 1, 1000, 1);
  if (batch.slump_cm !== undefined) number("batch.slump_cm", "スランプ", batch.slump_cm, 0, 30, 3);
  if (batch.air_content_pct !== undefined) number("batch.air_content_pct", "空気量", batch.air_content_pct, 0, 50, 3);

  const pathOf = (material: RecipeMaterial) => `batch.amounts[${batch.amounts.findIndex((row) => row.material_id === material.id)}].amount`;
  const amountsOk = recipe
    .map((material) => {
      const amount = batch.amounts.find((row) => row.material_id === material.id)?.amount ?? null;
      return number(pathOf(material), isWater(material) ? "量った水" : "量", amount, 0.001, 10_000, 3);
    })
    .every(Boolean);
  const rows = amountsOk ? weighedOf(batch.amounts, recipe) : null;
  if (rows) checkRatios(rows, recipe, (material, text) => add(pathOf(material), text));

  const fresh = volumeOk && rows ? freshGravityOf(batch, recipe) : null;
  tests.forEach((test, index) => {
    const path = `tests[${index}].dry_gravity`;
    if (number(path, "絶乾比重", test.dry_gravity, 0.001, 100, 3) && fresh !== null && Number(test.dry_gravity) >= fresh) {
      add(path, `生比重 ${plain(fresh)} より小さい値を入れてください。`);
    }
  });
  return problems;
}

// 配合の比率とのずれ。水のほかは、セメントを基準に 5% まで。水は、水セメント比の分より多い量が、軽量骨材の吸った分
function checkRatios(rows: Weighed[], recipe: RecipeMaterial[], add: (material: RecipeMaterial, text: string) => void) {
  const cements = rows.filter(({ material }) => material.category === "セメント");
  const cementKg = sumOf(cements, ({ kg }) => kg);
  const cementRatio = sumOf(cements, ({ material }) => material.ratio);
  if (!cementRatio) return;
  rows.forEach(({ material, kg }) => {
    if (isWater(material)) return;
    const expected = (cementKg * material.ratio) / cementRatio;
    const unit = weighedUnitOf(material, recipe);
    if (Math.abs(kg - expected) <= Math.max(expected * AMOUNT_SLACK, toKg(AMOUNT_STEP, material, unit)) + EPSILON) return;
    add(material, `配合の比率なら ${fixed3(fromKg(expected, material, unit))} ${unit} です。ずれは 5% までにしてください。`);
  });
  const effective = effectiveWaterOf(cementKg, recipe) ?? 0;
  const waters = rows.filter(({ material }) => isWater(material));
  const absorbed = sumOf(waters, ({ kg }) => kg) - effective;
  const water = waters[0]?.material;
  if (!water) return;
  const percent = plain((sumOf(waters, ({ material }) => material.ratio) / cementRatio) * 100);
  if (absorbed < -effective * WATER_SLACK - EPSILON) add(water, `水セメント比 ${percent}% の水 ${kgText(effective)} 以上を入れてください。`);
  else if (!recipe.some(isLight) && absorbed > effective * WATER_SLACK + EPSILON) {
    add(water, `水セメント比 ${percent}% の水は ${kgText(effective)} です。ずれは 1% までにしてください。`);
  }
}

export type { RecipeMaterial, MeasureTest, MeasureNewMix, MeasureBody, Problems };
export {
  AGES, CURING_IDS, FIRST_DAY, MAX_STRENGTHS, MAX_TESTS, parseEntered, plain, kgText, todayInJapan, daysBefore, isWater, isLight, weighedUnitOf,
  defaultAmount, freshGravityOf, effectiveWaterOf, problemsOf,
};
