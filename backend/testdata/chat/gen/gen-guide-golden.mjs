// ガイドの正解データ（backend/testdata/chat/guide-golden.json）を、今の画面の JS（frontend/src/legacy/*.ts）の出力から作る。
//
//   node backend/testdata/chat/gen/gen-guide-golden.mjs      （リポジトリの直下で。Node 24 以上。型の除去は Node がする）
//
// 今の画面のコードでは動かない（画面の計算は、Go に移したあとに消した）。流すときは、消す前のコミット（b5daaac の親）の作業コピーで流す。
// guide-golden.json は、固定の正解データとしてそのまま使う。
//
// 基準にした JS は、今の frontend/src/legacy/*.ts（型を Node が外す。esbuild は使わない。8e08578 の frontend/public/legacy/*.js ではない）。
// 画面の部品（DOM）と混ざる部分は、一時フォルダーに写した propose.ts の import を、記録するだけの部品に差し替えて取り出す
// （元のファイルは変えない）。回答の表と文は、実際に画面に出る形（要素の木）で作られるので、木の文字をそのまま正解にする。
//
// 入力は、サンプルデータの API の応答（backend/testdata/chat/api/*.json。backend の TestChatFixtures が seed と一致を確かめる）。
// 出すもの:
//   plans / all_plans  登録の配合 7 + 2 配合の間 14 × 養生 2 × 材齢 2 の値（丸める前の数値）と、配合の一覧の並び
//   selection / boundary  目標の組と境目の値 × 種類 × 条件の、届く配合・候補・順位・ゆるめる条件
//   orders / ties  作る量（0.1 m³ の境・割り切れる回数を含む）× 割増 × ミキサーの、荷姿と金額。同額の荷姿（荷姿を足して）
//   fronts / significant  散布図のパレートの線と、式の数値（有効数字 5 桁）の書き方
//   scenarios / results  決めた内容の通し（分野 → … → 結果、直し・緩和・割増・ミキサー。選択肢を乱数でたどる）と、
//                        配合 × 量 × 割増・ミキサーの結果の格子。各操作ごとの回答の文字・表・選択肢・決めた内容
//
// 作り直すときは、先に API の応答を取り直す（gen-golden.mjs の先頭の手順）。想定外の差は、原因を調べてから信じる。

import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { installDom, plain } from "./dom.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, "../../../..");
const apiDir = path.join(root, "backend/testdata/chat/api");
const readApi = (name) => JSON.parse(fs.readFileSync(path.join(apiDir, name), "utf8"));

// 一時フォルダーに、画面の src を写す（propose.ts だけ差し替える）
const work = fs.mkdtempSync(path.join(os.tmpdir(), "mixsim-guide-"));
fs.cpSync(path.join(root, "frontend/src"), path.join(work, "src"), { recursive: true });
fs.writeFileSync(path.join(work, "package.json"), '{"type":"module"}');

const proposePath = path.join(work, "src/legacy/propose.ts");
let propose = fs.readFileSync(proposePath, "utf8");
const replaceOnce = (pattern, replacement) => {
  if (!pattern.test(propose)) throw new Error(`propose.ts が変わっています: ${pattern}`);
  propose = propose.replace(pattern, replacement);
};
replaceOnce(
  /import \{\n  chatMode, designDone[\s\S]*?\} from "\.\/simulate\.ts";/,
  'import { chatMode, chatPending, chatRepeat, chatBusy, createChatButton, chatConditionLabel, chatMaterialsOf, chatQuery, setChatPending } from "./simulate.ts";',
);
replaceOnce(/import \{ offerNewDesign \} from "\.\/ask\.ts";\n/, "");
replaceOnce(/import \{ recordAction, syncHistory \} from "\.\/history\.ts";\n/, "");
propose = propose.replace(/\bdesignDone\b/g, "doneFlag");
propose += `
/* ---------- 正解データ用の差し替え（記録するだけの部品） ---------- */
const __log = globalThis.__guideLog;
let doneFlag = false;
function completeDesign() { if (doneFlag) return false; doneFlag = true; return true; }
function addChatMessage(role, ...nodes) { __log.push({ t: "msg", role, nodes }); return { classList: { add() {} }, append() {}, remove() {}, dataset: {} }; }
function askChoice(question, options, onChoose, settings = {}) { __log.push({ t: "ask", question, options, settings }); }
async function showProcessing(steps) { __log.push({ t: "processing", steps }); return true; }
function askButtons(message, choices, className) { __log.push({ t: "buttons", choices, className }); return { remove() {} }; }
function createPanelOption(label, sub, onChoose) { return { label, sub, dataset: {} }; }
function createOtherOption(placeholder, hint, onText) { return { other: true, placeholder, hint }; }
function createChoicePanel(title, options) { return { title, options, remove() {} }; }
function showPanel(panel) { __log.push({ t: "panel", panel }); }
function addChatDivider(text) { __log.push({ t: "divider", text }); }
function offerNewDesign(arg) { __log.push({ t: "newdesign", arg }); }
function revealChat() {}
function revealChatEnd() {}
function setChatTextHandler() {}
function setChatRepeat() {}
function setMode() {}
function recordAction() {}
function syncHistory() {}
const getDesign = () => design;
const setDesign = (value) => { design = value; };
const getDone = () => doneFlag;
const setDone = (value) => { doneFlag = value; };
const getSeen = () => [...candidateSeen];
const getShown = () => candidateShown.map(planKeyOf);
export {
  getDesign, setDesign, getDone, setDone, getSeen, getShown, advance, showCandidates, showRanked, reask, askFix, askField,
  createProposal, batchCountOf, calcStepOf, fieldNamed,
};
`;
fs.writeFileSync(proposePath, propose);

// report.ts は、パレートの取り出しのために 1 行足す
const reportPath = path.join(work, "src/legacy/report.ts");
fs.appendFileSync(reportPath, "\nexport { frontOf };\n");

globalThis.__guideLog = [];
const log = globalThis.__guideLog;

const { toLegacyDb, toScriptJson } = await import(pathToFileURL(path.join(work, "src/lib/legacy-db.ts")).href);
const db = toLegacyDb({
  reference: readApi("reference-data.json"),
  materials: readApi("materials.json").materials,
  mixes: readApi("mixes.json").mixes,
  testResults: readApi("test-results.json").test_results,
  insulation: readApi("insulation-products.json"),
});
installDom(toScriptJson(db));
const load = (name) => import(pathToFileURL(path.join(work, "src/legacy", name)).href);
await load("main.ts"); // 実行順は、入口（main.ts）の最初の import で決まる
const planModule = await load("plan.ts");
const proposeModule = await load("propose.ts");
const reportModule = await load("report.ts");
const scriptModule = await load("script.ts");
const {
  PLAN, registeredPlan, planAt, allPlansOf, meetsAllTargets, listPoolOf, representativesOf, rankedOf, relaxationsOf, orderOf,
  quantityM3, batchTotalOf, planKeyOf, pickOf, emptyDesign,
} = planModule;
const { getDesign, setDesign, getDone, setDone, getSeen, getShown, advance, showCandidates, showRanked, reask, askFix, batchCountOf } = proposeModule;
const { MIXES } = scriptModule;
const mixIds = db.mixes.map((mix) => mix.id);
const roundTrip = (value) => JSON.parse(JSON.stringify(value));

/* ---------- 値 ---------- */

const CONDITIONS = [
  { curingId: 1, age: 28 },
  { curingId: 1, age: 7 },
  { curingId: 2, age: 28 },
  { curingId: 2, age: 7 },
];
const DEFAULT_CONDITION = CONDITIONS[0];
const conditionOp = (c) => ({ curing_id: c.curingId, age_days: c.age });

// 登録の配合 7 + 2 配合の間 14（P:C の刻み）
const ratios = [];
{
  const [low, high] = PLAN.anchors;
  const count = Math.round((high.ratio - low.ratio) / PLAN.step);
  for (let i = 0; i <= count; i++) ratios.push(Math.round((low.ratio + i * PLAN.step) * 100) / 100);
}
function planOf(key, condition) {
  if (key.startsWith("m")) return registeredPlan(MIXES.get(Number(key.slice(1))), condition);
  return planAt(Number(key.slice(1)), condition);
}
const planKeys = [...mixIds.map((id) => `m${id}`), ...ratios.filter((r) => r !== 4.5 && r !== 6).map((r) => `r${r}`)];

function planRaw(plan, condition, request) {
  if (!plan) return { request, condition: conditionOp(condition), missing: true };
  return {
    request,
    condition: conditionOp(condition),
    key: planKeyOf(plan),
    label: plan.label,
    interpolated: plan.interpolated,
    strength: plan.strength,
    conductivity: plan.conductivity,
    gravity: plan.gravity,
    air_dry_gravity: plan.airDryGravity,
    cost: plan.cost,
    air: plan.air,
    absorbed: plan.absorbed,
    units: plan.units.map(({ material, kg }) => ({ material_id: material.id, kg })),
    ratios: plan.ratios.map(({ material, ratio }) => ({ material_id: material.id, ratio })),
  };
}

const plans = [];
for (const condition of CONDITIONS) {
  for (const key of planKeys) plans.push(planRaw(planOf(key, condition), condition, key));
  // 値のない組（測定のない養生）
  for (const key of ["m1", "m5", "r4.7"]) {
    let plan = null;
    try {
      plan = planOf(key, { curingId: 3, age: condition.age });
    } catch {
      plan = null;
    }
    plans.push(planRaw(plan, { curingId: 3, age: condition.age }, key));
  }
}

/* ---------- 目標・候補 ---------- */

const keyOf = (list) => list.map(planKeyOf);
const conductivityTargets = [null, 0.05, 0.09, 0.095, 0.1, 0.15, 0.2, 0.5];
const strengthTargets = [null, 0.5, 0.8, 1.2, 1.5, 2, 5, 24, 30, 100];
const selection = [];
const allPlans = [];
for (const condition of CONDITIONS) {
  for (const typeId of [null, 1, 2, 3]) {
    allPlans.push({ condition: conditionOp(condition), type_id: typeId, all: keyOf(allPlansOf(condition, typeId)) });
    for (const conductivity of conductivityTargets) {
      for (const strength of strengthTargets) {
        const target = { conductivity, strength };
        const all = allPlansOf(condition, typeId);
        const feasible = all.filter((plan) => meetsAllTargets(plan, target));
        selection.push({
          condition: conditionOp(condition),
          type_id: typeId,
          conductivity,
          strength,
          feasible: keyOf(feasible),
          pool: keyOf(listPoolOf(feasible)),
          representatives: keyOf(representativesOf(feasible)),
          ranked: Object.fromEntries(["insulation", "strength", "cost"].map((key) => [key, feasible.length ? keyOf(rankedOf(feasible, key)) : []])),
          relaxations: relaxationsOf(all, target),
        });
      }
    }
  }
}
// 境目: 測定値ちょうど・許容（1e-9）の内側と外側
const boundary = [];
for (const key of planKeys) {
  const plan = planOf(key, DEFAULT_CONDITION);
  for (const delta of [0, -5e-10, 5e-10, -2e-9, 2e-9]) {
    const target = { conductivity: plan.conductivity + delta, strength: null };
    const target2 = { conductivity: null, strength: plan.strength + delta };
    for (const t of [target, target2]) {
      const all = allPlansOf(DEFAULT_CONDITION, null);
      boundary.push({ ...t, feasible: keyOf(all.filter((p) => meetsAllTargets(p, t))), relaxations: relaxationsOf(all, t) });
    }
  }
}

/* ---------- 作る量・荷姿と金額 ---------- */

const volumes = [0.0005, 0.0999, 0.1, 0.1001, 0.15, 0.3, 1.05, 5, 12.34, 100];
const quantities = [
  ...volumes.map((volume) => ({ method: "volume", volume })),
  { method: "area", area: 30, thickness: 100 },
  { method: "area", area: 0.5, thickness: 20 },
  { method: "area", area: 12.5, thickness: 33.3 },
  { method: "specimens", count: 6, diameter: 100, height: 200 },
  { method: "specimens", count: 1, diameter: 50, height: 100 },
  { method: "specimens", count: 36, diameter: 150, height: 300 },
];
const orders = [];
for (const quantity of quantities) {
  for (const spare of [0, 5, 12.5]) {
    for (const mixer of [60, 150, 1000]) {
      const design = { ...emptyDesign(), quantity, spare, mixer };
      const total = batchTotalOf(design);
      const m3 = quantityM3(quantity);
      const entry = { quantity, spare, mixer, m3, total, batches: batchCountOf(total, mixer), plans: [] };
      // 配合は、一部だけ（全部は、results の格子で比べる）
      for (const key of ["m1", "m4", "r4.7", "r5.3"]) {
        const plan = planOf(key, DEFAULT_CONDITION);
        const order = orderOf(plan, total);
        entry.plans.push({
          key,
          yen: order.yen,
          used_yen: order.usedYen,
          rows: order.rows.map(({ material, kg, purchase }) => ({
            material_id: material.id,
            kg,
            pack_id: purchase ? purchase.pack.id : null,
            count: purchase ? purchase.count : null,
            purchase_yen: purchase ? purchase.yen : null,
            purchase_used_yen: purchase ? purchase.usedYen : null,
          })),
        });
      }
      orders.push(entry);
    }
  }
}

/* ---------- 回答の文字 ---------- */

const hasClass = (node, name) => typeof node !== "string" && (node.class ?? "").split(/\s+/).includes(name);
const text = (node) => (typeof node === "string" ? node : node.children.map(text).join(""));

// 回答の部品の文字を、並べた列にする（描画の部品は除く）
function tokensOf(node, out) {
  if (typeof node === "string" || node === null) return;
  if (node.tag === "svg") return;
  if (hasClass(node, "report-summary")) return void out.push(`S:${text(node)}`);
  if (hasClass(node, "report-axes")) return void out.push(`A:${text(node)}`);
  if (hasClass(node, "report-note")) return void out.push(`N:${text(node)}`);
  if (hasClass(node, "report-premise-line")) return void out.push(`P:${text(node)}`);
  if (hasClass(node, "report-title")) return void out.push(`H:${text(node)}`);
  if (hasClass(node, "report-keys")) return;
  if (node.tag === "summary") return void out.push(`H:${text(node)}`);
  if (node.tag === "dl") {
    const flat = node.children.flatMap((child) => (child.tag === "div" ? child.children : [child]));
    const pairs = [];
    for (let i = 0; i < flat.length; i += 2) pairs.push(`${text(flat[i])}=${text(flat[i + 1])}`);
    return void out.push(`D:${pairs.join("|")}`);
  }
  if (node.tag === "table") {
    const [thead, tbody] = node.children;
    out.push(`T:${node.label}`);
    out.push(`TH:${thead.children[0].children.map(text).join("|")}`);
    tbody.children.forEach((tr) => out.push(`TR:${tr.children.map(text).join("|")}`));
    return;
  }
  if (hasClass(node, "candidates")) {
    out.push(`T:${node.label}`);
    const [header, ...rows] = node.children;
    out.push(`TH:${header.children.map(text).join("|")}`);
    rows.forEach((row) => out.push(`TR:${row.children.map(text).join("|")}`));
    return;
  }
  if (node.tag === "p") return void out.push(`PARA:${text(node)}`);
  node.children.forEach((child) => tokensOf(child, out));
}

const tokensOfNodes = (nodes) => {
  const out = [];
  nodes.forEach((node) => tokensOf(plain(node), out));
  return out;
};

function normalizeStep(step) {
  const item = { title: step.title, count: step.records ? step.records.length : 0 };
  if (step.code) {
    const lines = step.code.split("\n").map((line) => line.split("\t"));
    item.count = lines.length;
    item.lines = lines.map(([name, formula]) => ({ term: name, text: formula }));
  }
  return item;
}

function normalizeLog(entries) {
  return entries.map((entry) => {
    switch (entry.t) {
      case "msg":
        return { t: "msg", tokens: tokensOfNodes(entry.nodes) };
      case "ask":
        return {
          t: "ask",
          question: entry.question,
          options: entry.options.map((option) => ({ label: option.label, sub: option.sub ?? "" })),
          before: entry.settings.before ? tokensOfNodes(entry.settings.before()) : [],
          after: entry.settings.after ? tokensOfNodes(entry.settings.after()) : [],
          other: entry.settings.other ?? "",
          hint: entry.settings.hint ?? "",
        };
      case "processing":
        return { t: "processing", steps: entry.steps.map(normalizeStep) };
      case "buttons":
        return { t: "buttons", labels: entry.choices.map((choice) => choice.label) };
      case "panel": {
        const options = entry.panel.options.filter((option) => !option.other);
        const other = entry.panel.options.find((option) => option.other);
        return {
          t: "panel",
          title: entry.panel.title,
          labels: options.map((option) => option.label),
          other: other ? other.placeholder : "",
          hint: other ? other.hint : "",
        };
      }
      case "divider":
        return { t: "divider", text: entry.text };
      case "newdesign":
        return { t: "newdesign", has_change: Object.keys(entry.arg?.found ?? {}).length > 0 && !entry.arg?.found?.otherField };
      default:
        throw new Error(`知らない記録です: ${entry.t}`);
    }
  });
}

/* ---------- 決めた内容 ---------- */

const normalizeQuantity = (q) => {
  if (!q) return null;
  const out = { method: q.method };
  for (const key of ["area", "thickness", "volume", "count", "diameter", "height"]) if (q[key] !== undefined) out[key] = q[key];
  return out;
};
const normalizeTarget = (v) => ({ answered: v !== undefined, value: v === undefined ? null : v });

function snapshot() {
  const design = getDesign();
  return {
    field: design.field ?? "",
    type_id: design.typeId,
    conductivity: normalizeTarget(design.target.conductivity),
    strength: normalizeTarget(design.target.strength),
    pick: design.pick ? ("mixId" in design.pick ? { mix_id: design.pick.mixId } : { ratio: design.pick.ratio }) : null,
    quantity: normalizeQuantity(design.quantity),
    spare_pct: design.spare,
    mixer_l: design.mixer,
    wants_cost: design.wantsCost,
  };
}

/* ---------- 操作と、画面の条件（Found）の変換 ---------- */

function opToFound(op) {
  const found = {};
  if (op.mix_ids?.length) found.mixId = op.mix_ids[0];
  if (op.conductivity_max !== undefined || op.no_conductivity) (found.target ??= {}).conductivity = op.no_conductivity ? null : op.conductivity_max;
  if (op.strength_min !== undefined || op.no_strength) (found.target ??= {}).strength = op.no_strength ? null : op.strength_min;
  if (op.spare_pct !== undefined) found.spare = op.spare_pct;
  if (op.mixer_l !== undefined) found.mixer = op.mixer_l;
  if (op.quantity) {
    const q = { ...op.quantity };
    if (q.method === "specimens") {
      q.diameter ??= PLAN.specimen.diameter_mm;
      q.height ??= PLAN.specimen.height_mm;
    }
    found.quantity = q;
  }
  if (op.ratio !== undefined) found.ratio = op.ratio;
  if (op.nominal !== undefined) found.nominal = op.nominal;
  if (op.beads) found.beads = true;
  if (op.type_id !== undefined) found.typeId = op.type_id;
  if (op.other_field) found.otherField = op.other_field;
  if (op.priority) found.priority = op.priority;
  if (op.more) found.more = true;
  if (op.curing_id !== undefined) found.curingId = op.curing_id;
  if (op.age_days !== undefined) found.age = op.age_days;
  return found;
}

function foundToOp(found, type = "guide_apply") {
  const op = { type };
  if (found.mixId !== undefined) op.mix_ids = [found.mixId];
  if (found.target) {
    if ("conductivity" in found.target) found.target.conductivity === null ? (op.no_conductivity = true) : (op.conductivity_max = found.target.conductivity);
    if ("strength" in found.target) found.target.strength === null ? (op.no_strength = true) : (op.strength_min = found.target.strength);
  }
  if (found.spare !== undefined) op.spare_pct = found.spare;
  if (found.mixer !== undefined) op.mixer_l = found.mixer;
  if (found.quantity) op.quantity = normalizeQuantity(found.quantity);
  if (found.ratio !== undefined) op.ratio = found.ratio;
  if (found.nominal !== undefined) op.nominal = found.nominal;
  if (found.beads) op.beads = true;
  if (found.typeId !== undefined) op.type_id = found.typeId;
  if (found.otherField) op.other_field = found.otherField;
  if (found.priority) op.priority = found.priority;
  if (found.more) op.more = true;
  if (found.curingId !== undefined) op.curing_id = found.curingId;
  if (found.age !== undefined) op.age_days = found.age;
  return op;
}

const flush = () => new Promise((resolve) => setTimeout(resolve, 0));
const { fieldNamed, applyFound, startRequest, chooseField, resetPlan } = proposeModule;
const planParagraphOnly = (found) => Object.keys(found).every((key) => key === "priority" || key === "more");

// 操作を、画面の JS の関数に直して流す（ガイドの操作の定義と同じ意味）。raw は、次の操作を選ぶための、記録の元の形（選択肢の値つき）
async function runRaw(op) {
  log.length = 0;
  const found = opToFound(op);
  switch (op.type) {
    case "start_guide":
    case "new_design":
      resetPlan();
      setDone(false);
      if (Object.keys(found).length === 0) proposeModule.askField();
      else startRequest(found);
      break;
    case "guide_field":
      chooseField(fieldNamed(op.field));
      break;
    case "guide_apply":
      if (planParagraphOnly(found)) showRanked(found);
      else applyFound(found);
      break;
    case "guide_pick": {
      const design = getDesign();
      design.pick = op.pick_key.startsWith("m") ? { mixId: Number(op.pick_key.slice(1)) } : { ratio: Number(op.pick_key.slice(1)) };
      advance();
      break;
    }
    case "guide_rank": {
      const design = getDesign();
      design.pick = null;
      design.target = planModule.targetOf(design);
      if (op.mode === "cost") design.wantsCost = true;
      showCandidates({ mode: op.mode });
      break;
    }
    case "guide_redo":
      reask(op.step);
      break;
    case "guide_fix":
      askFix();
      break;
    default:
      throw new Error(`知らない操作です: ${op.type}`);
  }
  await flush();
  await flush();
  const raw = [...log];
  return {
    raw,
    result: {
      op: roundTrip(op),
      design: snapshot(),
      done: getDone(),
      seen: getSeen(),
      shown: getShown(),
      entries: normalizeLog(raw),
    },
  };
}
const run = async (op) => (await runRaw(op)).result;

/* ---------- 通し（乱数で、選択肢をたどる） ---------- */

function mulberry32(seed) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const FOLLOW_OPS = {
  もっと断熱: { type: "guide_rank", mode: "insulation" },
  もっと安く: { type: "guide_rank", mode: "cost" },
  もっと強く: { type: "guide_rank", mode: "strength" },
  条件を直す: { type: "guide_fix" },
  作る量を変える: { type: "guide_redo", step: "quantity" },
  割増を変える: { type: "guide_redo", step: "spare" },
  ミキサーを変える: { type: "guide_redo", step: "mixer" },
  別の配合を考える: { type: "guide_redo", step: "field" },
};

// ask の選択肢の値は、記録（log）にある（normalizeLog は文字だけ）。操作に直す
function optionOps(rawEntries) {
  const ops = [];
  const typed = [];
  for (const entry of rawEntries) {
    if (entry.t === "ask") {
      for (const option of entry.options) {
        if (option.value === null) ops.push({ type: "guide_fix" });
        else if (typeof option.value === "string") ops.push({ type: "guide_redo", step: option.value });
        else if ("ready" in option.value) ops.push({ type: "guide_field", field: option.value.name });
        else ops.push(foundToOp(option.value));
      }
      const q = entry.question;
      if (q.startsWith("断熱性")) typed.push(...[0.05, 0.095, 0.12, 0.15, 0.3].map((v) => ({ type: "guide_apply", conductivity_max: v })));
      if (q.startsWith("圧縮強度")) typed.push(...[0.3, 0.8, 1.2, 2.5, 10, 40].map((v) => ({ type: "guide_apply", strength_min: v })));
      if (q.startsWith("どのくらい作ります")) {
        typed.push(
          { type: "guide_apply", quantity: { method: "volume", volume: 5 } },
          { type: "guide_apply", quantity: { method: "volume", volume: 0.0999 } },
          { type: "guide_apply", quantity: { method: "area", area: 20, thickness: 50 } },
          { type: "guide_apply", quantity: { method: "area", area: 12 } },
          { type: "guide_apply", quantity: { method: "area", thickness: 30 } },
          { type: "guide_apply", quantity: { method: "specimens", count: 12 } },
        );
      }
      if (q.startsWith("割増")) typed.push(...[3, 8, 12.5].map((v) => ({ type: "guide_apply", spare_pct: v })));
      if (q.startsWith("ミキサー")) typed.push(...[50, 100, 200, 500].map((v) => ({ type: "guide_apply", mixer_l: v })));
    }
    if (entry.t === "panel") {
      for (const option of entry.panel.options) if (!option.other) ops.push({ type: "guide_pick", pick_key: option.dataset.plan });
    }
    if (entry.t === "buttons") {
      const isResult = entry.choices.some((choice) => choice.label === "作る量を変える");
      for (const choice of entry.choices) {
        if (choice.label === "ほかの候補を見る") ops.push(isResult ? { type: "guide_redo", step: "pick" } : { type: "guide_rank", mode: "more" });
        else if (FOLLOW_OPS[choice.label]) ops.push({ ...FOLLOW_OPS[choice.label] });
      }
    }
  }
  return { ops, typed };
}

const STARTS = [
  {},
  { target: { conductivity: 0.1 } },
  { target: { conductivity: 0.2, strength: 1 } },
  { target: { strength: 2 } },
  { target: { conductivity: 0.05 } },
  { target: { conductivity: 0.1, strength: 50 } },
  { target: { conductivity: null, strength: 24 } },
  { priority: "cost" },
  { priority: "insulation" },
  { priority: "strength" },
  { mixId: 1 },
  { mixId: 4 },
  { mixId: 6 },
  { ratio: 4.7 },
  { ratio: 5.5 },
  { ratio: 4.5 },
  { ratio: 7 },
  { beads: true },
  { nominal: 24 },
  { nominal: 99 },
  { typeId: 2 },
  { typeId: 3, target: { strength: 30 } },
  { typeId: 1, target: { conductivity: 0.1 } },
  { quantity: { method: "volume", volume: 5 } },
  { quantity: { method: "area", area: 30 } },
  { otherField: "ポリウレタンフォーム" },
  { otherField: "その他" },
  { mixId: 2, quantity: { method: "volume", volume: 2 } },
  { ratio: 5.3, quantity: { method: "specimens", count: 6, diameter: 100, height: 200 }, spare: 8, mixer: 100 },
  { target: { conductivity: 0.1 }, curingId: 2, age: 7 },
];

async function walk(start, rand, maxSteps) {
  resetPlan();
  setDone(false);
  const steps = [];
  let op = foundToOp(start, "start_guide");
  for (let i = 0; i < maxSteps && op; i++) {
    const { raw, result } = await runRaw(op);
    steps.push(result);
    if (result.entries.some((entry) => entry.t === "newdesign")) break;
    const { ops, typed } = optionOps(raw);
    // 選択肢を多めに、数値の直接の入力を少なめに
    const pool = [...ops, ...ops, ...ops, ...typed];
    op = pool.length ? pool[Math.floor(rand() * pool.length)] : null;
  }
  return steps;
}

const scenarios = [];
{
  const rand = mulberry32(20261202);
  let n = 0;
  for (const start of STARTS) {
    const walks = Object.keys(start).length === 0 ? 8 : 4;
    for (let w = 0; w < walks; w++) {
      const steps = await walk(start, rand, 8);
      scenarios.push({ name: `${n++}: ${JSON.stringify(start)}`, steps });
    }
  }
}

/* ---------- 結果の格子（配合 × 量 × 割増 × ミキサー） ---------- */

const resultQuantities = [
  { method: "volume", volume: 0.1 },
  { method: "volume", volume: 0.0999 },
  { method: "volume", volume: 0.15 },
  { method: "volume", volume: 5 },
  { method: "area", area: 30, thickness: 100 },
  { method: "area", area: 0.4, thickness: 25 },
  { method: "specimens", count: 6, diameter: 100, height: 200 },
  { method: "specimens", count: 36, diameter: 150, height: 300 },
];
const resultCombos = [
  { spare: 5, mixer: 150 },
  { spare: 0, mixer: 60 },
  { spare: 10, mixer: 300 },
  { spare: 0, mixer: 150 },
];
const results = [];
for (const key of planKeys) {
  const pick = key.startsWith("m") ? { mixId: Number(key.slice(1)) } : { ratio: Number(key.slice(1)) };
  // 配合は全部、量と割増・ミキサーは、3 配合（登録 2・2 配合の間 1）だけ全部の組。ほかは 3 つの量
  const full = ["m1", "m4", "r4.7"].includes(key);
  const quantities = full ? resultQuantities : [resultQuantities[0], resultQuantities[4], resultQuantities[6]];
  for (const quantity of quantities) {
    for (const combo of full ? resultCombos : resultCombos.slice(0, 2)) {
      // 量・割増・ミキサーの組を、決めた内容に近い形で全部入れた 1 回の操作
      const start = { ...pick, quantity, spare: combo.spare, mixer: combo.mixer };
      const steps = [await run(foundToOp(start, "start_guide"))];
      results.push({ name: `${key} ${JSON.stringify(quantity)} ${JSON.stringify(combo)}`, steps });
    }
  }
}
// 前の結果との差: 量・割増・配合を変えて、続けて結果を出す
const apply = (fields) => ({ type: "guide_apply", ...fields });
const volumeOf = (volume) => ({ method: "volume", volume });
const changeSequences = [
  [foundToOp({ mixId: 2, quantity: volumeOf(5) }, "start_guide"), apply({ spare_pct: 10 }), apply({ mixer_l: 60 }), apply({ quantity: volumeOf(5) }), apply({ quantity: volumeOf(0.5) }), apply({ ratio: 5.1 }), apply({ mix_ids: [5] }), apply({ mix_ids: [5], spare_pct: 0 })],
  [foundToOp({ ratio: 4.7, quantity: { method: "area", area: 30, thickness: 100 } }, "start_guide"), apply({ ratio: 5.3 }), apply({ mix_ids: [1] }), apply({ mix_ids: [4] }), apply({ spare_pct: 0 }), apply({ type_id: 2 })],
  [foundToOp({ mixId: 1, quantity: { method: "specimens", count: 6 } }, "start_guide"), apply({ quantity: { method: "specimens", count: 12 } }), apply({ mix_ids: [3] }), apply({ conductivity_max: 0.1 }), apply({ strength_min: 24 })],
  [foundToOp({ mixId: 6, quantity: volumeOf(1) }, "start_guide"), apply({ mix_ids: [1] }), apply({ mix_ids: [6] }), apply({ mix_ids: [7] }), apply({ ratio: 4.9 })],
];
for (const sequence of changeSequences) {
  resetPlan();
  setDone(false);
  const steps = [];
  for (const op of sequence) steps.push(await run(op));
  results.push({ name: `変わる点 ${JSON.stringify(sequence[0])}`, steps });
}

/* ---------- パレート（散布図の線） ---------- */

const fronts = [];
{
  const { frontOf } = reportModule;
  for (const condition of CONDITIONS) {
    for (const typeId of [1, 2, 3]) {
      for (const key of [null, ...planKeys.filter((k) => k.startsWith("r"))]) {
        const base = db.mixes.filter((mix) => mix.mix_type_id === typeId).flatMap((mix) => reportModule.reportValuesOf(mix, condition) ?? []);
        const extra = key && typeId === 1 ? [planOf(key, condition)].filter(Boolean) : [];
        const points = [...base, ...extra];
        const axes = typeId === 1 ? ["conductivity", "cost", "gravity"] : ["cost"];
        for (const axis of axes) {
          const shown = points.filter((point) => point[axis] !== null && point.strength !== null);
          fronts.push({
            condition: conditionOp(condition),
            type_id: typeId,
            extra: key,
            axis,
            front: frontOf(shown, axis).map((point) => (point.mix.id === "plan" ? point.label : point.mix.id)),
          });
        }
      }
    }
  }
}

/* ---------- 式の数値の書き方（有効数字 5 桁） ---------- */

const significant = [];
{
  const probes = new Set([0.0999, 99.9, 31151, 109.98, 1234567, 0.000123456, 9.99999, 99999.5, 12345.5, 0.1, 0.2, 0.3, 1.05, 1.1, 24.6, 0.00005, 100, 1000, 0.12345678, 1e6, 123456.5, 0.99999, 0.999995]);
  let seed = 424242;
  const random = () => (seed = (Math.imul(seed, 1103515245) + 12345) >>> 0) / 4294967296;
  for (let i = 0; i < 300; i++) probes.add(random() * 10 ** Math.floor(random() * 9 - 3));
  for (const value of probes) significant.push({ value, text: value.toLocaleString("ja-JP", { maximumSignificantDigits: 5 }) });
}

/* ---------- 同額の荷姿 ---------- */

// サンプルデータには、同額になる荷姿がない。材料 1（セメント）に荷姿を足して（足した行は、golden に残す）、選び方を比べる。
//   101: 25 kg 袋の別の仕入先（同じ値段。先のものが勝つ）、102: 50 kg 袋（25 kg 袋 2 袋と同額。使う分の金額は、浮動小数で 1 ulp 違うことがある）、
//   103: 10 kg 袋（kg 単価が高い）、104: 1 t（kg 単価が安い。少ない量では高い）
const tiePackages = [
  { id: 101, supplier_id: null, package_type: "袋（別の仕入先）", content_amount: 25, content_unit: "kg", price_yen: 650, price_date: "2026-01-01", yen_per_kg: 26 },
  { id: 102, supplier_id: null, package_type: "大袋", content_amount: 50, content_unit: "kg", price_yen: 1300, price_date: "2026-01-01", yen_per_kg: 26 },
  { id: 103, supplier_id: null, package_type: "小袋", content_amount: 10, content_unit: "kg", price_yen: 270, price_date: "2026-01-01", yen_per_kg: 27 },
];
const ties = [];
{
  const { DB } = await load("data.ts");
  for (const pack of tiePackages) {
    const { yen_per_kg: yenPerKg, ...row } = pack;
    DB.material_packages.push({ ...row, material_id: 1 });
    DB.package_kg_prices.push({ package_id: pack.id, material_id: 1, yen_per_kg: yenPerKg });
  }
  const cement = MIXES && scriptModule.MATERIALS.get(1);
  for (const kg of [0.5, 1, 10, 11, 24.99, 25, 25 + 1e-10, 25 + 1e-8, 26, 30, 37.5, 49.9, 50, 50.5, 60, 75, 99.99, 100, 125, 150, 600, 1000, 1234.5]) {
    const order = orderOf({ units: [{ material: cement, kg: 1 }] }, kg);
    const purchase = order.rows[0].purchase;
    ties.push({ kg, pack_id: purchase.pack.id, count: purchase.count, yen: purchase.yen, used_yen: purchase.usedYen });
  }
}

/* ---------- 書き出し ---------- */

// 1 件を 1 行にして、差分を見やすくする
const lines = (items) => `[\n${items.map((item) => JSON.stringify(roundTrip(item))).join(",\n")}\n]`;
const golden =
  `{\n"conductivity_temperature": ${JSON.stringify(db.conductivity_temperature)},\n` +
  `"plans": ${lines(plans)},\n"all_plans": ${lines(allPlans)},\n"selection": ${lines(selection)},\n"boundary": ${lines(boundary)},\n"orders": ${lines(orders)},\n` +
  `"tie_packages": ${JSON.stringify(tiePackages)},\n"ties": ${lines(ties)},\n"significant": ${lines(significant)},\n"fronts": ${lines(fronts)},\n"scenarios": ${lines(scenarios)},\n"results": ${lines(results)}\n}\n`;
const out = path.join(root, "backend/testdata/chat/guide-golden.json");
fs.writeFileSync(out, golden);
fs.rmSync(work, { recursive: true, force: true });
const stepCount = (list) => list.reduce((sum, item) => sum + item.steps.length, 0);
console.log(
  `${path.relative(root, out)}: plans ${plans.length}・selection ${selection.length}・boundary ${boundary.length}・orders ${orders.length}・fronts ${fronts.length}・` +
    `scenarios ${scenarios.length}（${stepCount(scenarios)} 操作）・results ${results.length}（${stepCount(results)} 操作）`,
);
