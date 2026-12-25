// ガイドモードの入力を、API の操作にする（実行時に何も読み込まない。DOM にも触れない）。
//   - numericOpOf: 数値だけの入力（「0.095」「5 m³」「20 m² を厚さ 50 mm」「供試体 6 本」など）を guide_apply の操作にする。
//     読み取るのは、数と単位・項目名だけの決まった書き方。それ以外は null（AI へ渡す）。値の検査と計算は API（Go）がする
//   - startOpOf: 通常の会話で読み取った内容（Found）を、start_guide の操作にする（条件の項目は、画面の Found と同じ。docs/api.md）
import type { Found } from "./request-parser.ts";
import type { TurnOp } from "./chat-types.ts";

const NUMBER = "(\\d+(?:\\.\\d+)?)";
// 数だけの文の終わり（「にして」など）は読み飛ばす
const TAIL = "(?:にして|にする|ください|です)?";
const THICKNESS_UNITS: Record<string, number> = { mm: 1, ミリ: 1, cm: 10, センチ: 10 };

// 全角を半角にし、桁区切りを除く
const normalize = (text: string) => text.normalize("NFKC").replace(/(\d),(?=\d{3}(?!\d))/g, "$1").trim();

const patternOf = (source: string) => new RegExp(`^${source}$`, "i");
// 数だけの入力。付けてよい単位と向き（以下・以上）は、聞いている項目のものだけ（違うものを読み飛ばすと、逆の条件や別の項目の値になる）
const BARE: Record<string, RegExp> = {
  insulation: patternOf(`${NUMBER}\\s*(?:W/m·?K|W/\\(m·K\\))?\\s*(?:以下)?\\s*${TAIL}`),
  strength: patternOf(`${NUMBER}\\s*(?:N/mm2)?\\s*(?:以上)?\\s*${TAIL}`),
  spare: patternOf(`${NUMBER}\\s*%?\\s*${TAIL}`),
  mixer: patternOf(`${NUMBER}\\s*L?\\s*${TAIL}`),
};
const VOLUME = patternOf(`${NUMBER}\\s*(?:m3|立米|立方メートル|立方m)\\s*${TAIL}`);
const AREA = patternOf(
  `${NUMBER}\\s*(?:m2|平米|平方メートル|平方m)\\s*(?:を|で|、|,)?\\s*(?:厚(?:さ|み)?\\s*(?:は|が|を)?\\s*${NUMBER}\\s*(mm|cm|ミリ|センチ))?\\s*${TAIL}`,
);
const THICKNESS = patternOf(`厚(?:さ|み)?\\s*(?:は|が|を)?\\s*${NUMBER}\\s*(mm|cm|ミリ|センチ)\\s*${TAIL}`);
const SPECIMENS = patternOf(
  `(?:供試体\\s*)?(?:[φΦ⌀]\\s*${NUMBER}\\s*[x×*]\\s*${NUMBER}\\s*(?:mm)?\\s*(?:を|で)?\\s*)?(\\d+)\\s*本\\s*${TAIL}`,
);
const CONDUCTIVITY = patternOf(`熱伝導率\\s*(?:は|が)?\\s*${NUMBER}\\s*(?:W/m·?K|W/\\(m·K\\))?\\s*以下\\s*${TAIL}`);
const STRENGTH = patternOf(`(?:圧縮)?強度\\s*(?:は|が)?\\s*${NUMBER}\\s*(?:N/mm2)?\\s*以上\\s*${TAIL}`);
const SPARE = patternOf(`割(?:り)?増(?:し|率)?\\s*(?:は|を)?\\s*${NUMBER}\\s*%\\s*${TAIL}`);
const MIXER_BEFORE = patternOf(`ミキサー(?:は|の容量は?|が)?\\s*${NUMBER}\\s*(?:L|リットル)\\s*${TAIL}`);
const MIXER_AFTER = patternOf(`${NUMBER}\\s*(?:L|リットル)\\s*(?:の)?ミキサー\\s*${TAIL}`);

const numberAt = (match: RegExpMatchArray, index: number) => Number(match[index]);
const positive = (value: number) => (value > 0 ? value : null);

function thicknessMm(match: RegExpMatchArray, valueIndex: number) {
  const unit = match[valueIndex + 1]?.toLowerCase() ?? "mm";
  const scale = THICKNESS_UNITS[unit] ?? THICKNESS_UNITS[match[valueIndex + 1] ?? ""] ?? 1;
  return numberAt(match, valueIndex) * scale;
}

const apply = (fields: Record<string, unknown>): TurnOp => ({ type: "guide_apply", ...fields });

// step は、いま聞いている項目（state.step）。数だけの入力は、その項目の値にする
function numericOpOf(source: string, step: string | null): TurnOp | null {
  const text = normalize(source);
  if (!text) return null;

  const volume = text.match(VOLUME);
  if (volume) return apply({ quantity: { method: "volume", volume: numberAt(volume, 1) } });
  const area = text.match(AREA);
  if (area) {
    const quantity: Record<string, unknown> = { method: "area", area: numberAt(area, 1) };
    if (area[2] !== undefined) quantity.thickness = thicknessMm(area, 2);
    return apply({ quantity });
  }
  const thickness = text.match(THICKNESS);
  if (thickness) return apply({ quantity: { method: "area", thickness: thicknessMm(thickness, 1) } });
  const specimens = text.match(SPECIMENS);
  if (specimens) {
    const quantity: Record<string, unknown> = { method: "specimens", count: Number(specimens[3]) };
    if (specimens[1] !== undefined && specimens[2] !== undefined) {
      quantity.diameter = numberAt(specimens, 1);
      quantity.height = numberAt(specimens, 2);
    }
    return apply({ quantity });
  }

  const labelled: [RegExp, string, (value: number) => number | null][] = [
    [CONDUCTIVITY, "conductivity_max", positive],
    [STRENGTH, "strength_min", positive],
    [SPARE, "spare_pct", (value) => value],
    [MIXER_BEFORE, "mixer_l", positive],
    [MIXER_AFTER, "mixer_l", positive],
  ];
  for (const [pattern, field, check] of labelled) {
    const match = text.match(pattern);
    const value = match ? check(numberAt(match, 1)) : null;
    if (value !== null) return apply({ [field]: value });
  }

  const pattern = step === null ? undefined : BARE[step];
  const bare = pattern && text.match(pattern);
  if (!bare) return null;
  const value = numberAt(bare, 1);
  if (step === "insulation") return positive(value) === null ? null : apply({ conductivity_max: value });
  if (step === "strength") return positive(value) === null ? null : apply({ strength_min: value });
  if (step === "spare") return apply({ spare_pct: value });
  if (step === "mixer") return positive(value) === null ? null : apply({ mixer_l: value });
  return null;
}

// 通常の会話で読み取った内容から、ガイドを始める操作にする。項目は Found と同じ（docs/api.md の「条件」）
function startOpOf(found: Found): TurnOp {
  const op: TurnOp = { type: "start_guide" };
  if (found.mixId !== undefined) op.mix_ids = [found.mixId];
  if (found.typeId !== undefined) op.type_id = found.typeId;
  if (found.curingId !== undefined) op.curing_id = found.curingId;
  if (found.age !== undefined) op.age_days = found.age;
  const { target } = found;
  if (target?.conductivity === null) op.no_conductivity = true;
  else if (typeof target?.conductivity === "number") op.conductivity_max = target.conductivity;
  if (target?.strength === null) op.no_strength = true;
  else if (typeof target?.strength === "number") op.strength_min = target.strength;
  if (found.quantity) {
    const { method, area, thickness, volume, count, diameter, height } = found.quantity;
    op.quantity = Object.fromEntries(
      Object.entries({ method, area, thickness, volume, count, diameter, height }).filter(([, value]) => value !== undefined),
    );
  }
  if (found.spare !== undefined) op.spare_pct = found.spare;
  if (found.mixer !== undefined) op.mixer_l = found.mixer;
  if (found.ratio !== undefined) op.ratio = found.ratio;
  if (found.nominal !== undefined) op.nominal = found.nominal;
  if (found.beads) op.beads = true;
  if (found.priority !== undefined) op.priority = found.priority;
  if (found.more) op.more = true;
  if (found.otherField !== undefined) op.other_field = found.otherField;
  return op;
}

export { numericOpOf, startOpOf };
