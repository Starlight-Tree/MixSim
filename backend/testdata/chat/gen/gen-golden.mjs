// チャットの正解データ（backend/testdata/chat/golden.json）を、今の画面の JS の出力から作る。
//
//   node backend/testdata/chat/gen/gen-golden.mjs [JS の置き場]    （リポジトリの直下で。Node 24 以上。.ts の読み込みに型の除去が要る）
//
// JS の置き場は、引数か環境変数 LEGACY_JS_DIR で渡す。既定は frontend/public/legacy。
// 画面の JS を TS に移した後（frontend/public/legacy が無い）は、移す前のコミットから、作業用の場所へ取り出して渡す
// （リポジトリへは置かない。2026-12-02 の正解データは、8e08578 の JS から作った）:
//   mkdir -p "$W" && git archive 8e08578 frontend/public/legacy | tar -x -C "$W" --strip-components=3
//   LEGACY_JS_DIR="$W" node backend/testdata/chat/gen/gen-golden.mjs
//
// 入力は、サンプルデータの API の応答（backend/testdata/chat/api/*.json。backend の TestChatFixtures が seed と一致を確かめる）。
//   1. frontend/src/lib/legacy-db.ts の toLegacyDb で、画面が使うデータの形にする。
//   2. 画面の JS を、一時フォルダーに写して読み込む（元のファイルは変えない。ask.js・propose.js の末尾に、非公開の関数を外へ出す export の 1 行を足すだけ）。
//      DOM は、最小の部品（dom.mjs）で受ける。回答の表と文は、実際に画面に出る形（要素の木）で作られるので、木の文字をそのまま正解にする。
//   3. 通常の会話の 3 操作（mixAnswer・filterAnswer・materialAnswer）を、格子の入力で動かして、回答の文字と、丸める前の数値を出す。
//
// seed.sql を変えたときは、API の応答を取り直してから、正解データを作り直す（この順。取り直しだけでは、正解データが古いままになる）:
//   1. 使い捨ての DB（開発用の DB には流さない）に、migrate と seed を流して、API を起動する。
//        DATABASE_URL=<使い捨ての DB> api migrate
//        DATABASE_URL=<使い捨ての DB> DEMO_DATA=allow api seed
//        DATABASE_URL=<使い捨ての DB> PORT=8731 api            （go run ./backend でもよい。ログインとチャットの設定は要らない）
//   2. 5 本の GET を保存する（リポジトリの直下で）。
//        for p in reference-data materials mixes test-results insulation-products; do
//          curl -sf "http://127.0.0.1:8731/api/$p" -o "backend/testdata/chat/api/$p.json"; done
//      同じ内容は、DB のテストでも書き出せる: cd backend && CHAT_FIXTURE_WRITE=1 go test -run TestChatFixtures .
//   3. 上の手順で JS を取り出して、このスクリプトを流す。
//   4. 変わった範囲を確かめる（git diff --stat と、想定していない行の差）。想定外の変化は、原因を調べてから信じる。
//   5. cd backend && go test -run 'TestChat' .  （固定と正解データが、Go の計算と合うか）
//
// 旧チャットの JS を消すときは、この正解データを先に固定する（消した後は、このファイルは動かない。golden.json は、そのまま残す）。

import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { installDom, plain } from "./dom.mjs";

const here = path.dirname(fileURLToPath(import.meta.url));
const root = path.resolve(here, "../../../..");
const apiDir = path.join(root, "backend/testdata/chat/api");
const legacyDir = path.resolve(process.argv[2] ?? process.env.LEGACY_JS_DIR ?? path.join(root, "frontend/public/legacy"));
const readApi = (name) => JSON.parse(fs.readFileSync(path.join(apiDir, name), "utf8"));

// 1. 画面のデータ
const { toLegacyDb, toScriptJson } = await import(pathToFileURL(path.join(root, "frontend/src/lib/legacy-db.ts")).href);
const db = toLegacyDb({
  reference: readApi("reference-data.json"),
  materials: readApi("materials.json").materials,
  mixes: readApi("mixes.json").mixes,
  testResults: readApi("test-results.json").test_results,
  insulation: readApi("insulation-products.json"),
});

// 2. 画面の JS
installDom(toScriptJson(db));
const work = fs.mkdtempSync(path.join(os.tmpdir(), "mixsim-legacy-"));
if (!fs.existsSync(path.join(legacyDir, "main.js"))) {
  throw new Error(`画面の JS（main.js）が ${legacyDir} にありません。ファイルの先頭の手順で、移す前のコミットから取り出してください`);
}
for (const file of fs.readdirSync(legacyDir)) {
  if (file.endsWith(".js")) fs.copyFileSync(path.join(legacyDir, file), path.join(work, file));
}
fs.writeFileSync(path.join(work, "package.json"), '{"type":"module"}');
fs.appendFileSync(path.join(work, "ask.js"), "\nexport { mixAnswer, filterAnswer, materialAnswer };\n");
fs.appendFileSync(path.join(work, "propose.js"), "\nexport { planAmountOf };\n");
const load = (name) => import(pathToFileURL(path.join(work, name)).href);
await load("main.js"); // 実行順は、入口（main.js）の最初の import で決まる
const ask = await load("ask.js");
const script = await load("script.js");
const plan = await load("plan.js");
const propose = await load("propose.js");
const simulate = await load("simulate.js");
const report = await load("report.js");
const { DB } = await load("data.js");
fs.rmSync(work, { recursive: true, force: true });

// 3. 回答を、確かめやすい形にする
const text = (node) => (typeof node === "string" ? node : node.children.map(text).join(""));
const alignOf = (cls) => (cls === "name-cell" ? "name" : cls === "num" ? "num" : "");

function tableOf(scroll) {
  const [table] = scroll.children;
  const [thead, tbody] = table.children;
  return {
    kind: "table",
    label: table.label,
    columns: thead.children[0].children.map((th) => ({ label: text(th), align: alignOf(th.class) })),
    rows: tbody.children.map((tr) => tr.children.map(text)),
  };
}

const itemsOf = (dl) => {
  const items = [];
  // dt・dd が並ぶ形（search-notes）と、div の中に dt・dd が入る形（report-facts）
  const flat = dl.children.flatMap((child) => (child.tag === "div" ? child.children : [child]));
  for (let i = 0; i < flat.length; i += 2) items.push({ term: text(flat[i]), text: text(flat[i + 1]) });
  return items;
};

function blocksOf(node) {
  if (node.tag === "div" && node.class === "table-scroll") return [tableOf(node)];
  if (node.tag === "dl") return [{ kind: "notes", items: itemsOf(node) }];
  if (node.tag === "section") {
    // この配合（1 m³）: 見出し・項目と値・表
    const [heading, ...rest] = node.children;
    return rest.flatMap((child) =>
      child.tag === "dl" ? [{ kind: "facts", title: text(heading), items: itemsOf(child) }] : blocksOf(child),
    );
  }
  throw new Error(`知らない部品です: ${node.tag}`);
}

const conditionLabel = (condition) => simulate.chatConditionLabel(condition);
const MIXES = script.MIXES;
const MATERIALS = script.MATERIALS;
const idsOf = (list) => list.map((item) => item.id);

function describe(answer, condition, extra) {
  const refs = answer.refs.map(({ type, id, text: refText }) => ({ type, id, text: refText }));
  if (answer.measured) refs.push({ type: "property_list", text: `測定結果: ${conditionLabel(answer.measured)}` });
  return {
    condition: conditionLabel(condition),
    headline: answer.headline,
    // 説明の文は、null のとき画面には「null」と出る（サンプルデータには null がない）。空にして比べる
    detail: answer.detail ?? "",
    blocks: answer.body.flatMap((node) => blocksOf(plain(node))),
    refs,
    // 回答の下の「次の操作」のボタン（showSearchAnswer）。操作ごとに、下で入れる
    actions: [],
    recent_mix_ids: idsOf(answer.mixes),
    ...extra,
  };
}

const roundTrip = (value) => JSON.parse(JSON.stringify(value));
const shortName = report.shortMixName;

// 丸める前の値
function planRaw(planValue, withUnits = true) {
  return {
    mix_id: planValue.mix.id,
    strength: planValue.strength,
    conductivity: planValue.conductivity,
    gravity: planValue.gravity,
    cost: planValue.cost,
    units: !withUnits ? [] : planValue.units.map(({ material, kg }) => {
      const { value } = propose.planAmountOf(material, kg, planValue.unitMixId);
      return { material_id: material.id, kg, amount: value };
    }),
  };
}

const CONDITIONS = [
  { curingId: 1, age: 28 },
  { curingId: 1, age: 7 },
  { curingId: 2, age: 28 },
  { curingId: 2, age: 7 },
];
const conditionOp = (c) => ({ curing_id: c.curingId, age_days: c.age });
const mixIds = DB.mixes.map((mix) => mix.id);

/* ---------- 登録の配合を答える・比べる ---------- */

const QUESTION = { "": "", materials: "材料", cost: "費用", conductivity: "熱伝導", strength: "強度", gravity: "比重" };
const mixCases = [];
function addMixCase(ids, condition, asked) {
  const mixes = ids.map((id) => MIXES.get(id));
  const answer = ask.mixAnswer(mixes, condition, QUESTION[asked]);
  const plans = mixes.map((mix) => plan.registeredPlan(mix, condition)).filter(Boolean);
  const expected = describe(answer, condition, { plans: plans.map(planRaw) });
  // ボタンの文は、画面の shortMixName で作る
  expected.actions = answer.mixes.length && answer.mixes.length <= 3 ? answer.mixes.map((mix) => `${shortName(mix)} を作る（ガイドモードへ）`) : [];
  mixCases.push({ op: { type: "lookup_mixes", mix_ids: ids, ...conditionOp(condition), ...(asked ? { asked } : {}) }, expected });
}
for (const condition of CONDITIONS) {
  for (const id of mixIds) for (const asked of Object.keys(QUESTION)) addMixCase([id], condition, asked);
  for (let i = 0; i < mixIds.length; i++) for (let j = i + 1; j < mixIds.length; j++) addMixCase([mixIds[i], mixIds[j]], condition, "");
  for (const ids of [[1, 2, 3], [1, 4, 5], [5, 6, 7], [2, 3, 4], [1, 6, 7], [3, 2, 1], [1, 2, 3, 4], [4, 5, 6, 7]]) addMixCase(ids, condition, "");
}
// 測定結果のない養生（水中 7 日の後に気中）: 値がない回答
for (const ids of [[1], [5], [1, 2], [4, 7]]) addMixCase(ids, { curingId: 3, age: 28 }, "");
addMixCase([2], { curingId: 3, age: 7 }, "materials");

/* ---------- 熱伝導率・強度で絞る ---------- */

const searchCases = [];
function addSearchCase(target, condition, typeId) {
  const answer = ask.filterAnswer(target, condition, typeId);
  const expected = describe(answer, condition, { plans: answer.mixes.map((mix) => planRaw(plan.registeredPlan(mix, condition), false)) });
  expected.actions = ["この条件で配合を決める（ガイドモードへ）"];
  const op = { type: "search_mixes", ...conditionOp(condition) };
  if (typeId !== null) op.type_id = typeId;
  if (target.conductivity !== undefined) op.conductivity_max = target.conductivity;
  if (target.strength !== undefined) op.strength_min = target.strength;
  searchCases.push({ op, expected });
}
const conductivityLimits = [undefined, 0.09, 0.1, 0.2];
const strengthLimits = [undefined, 1, 2, 24];
for (const condition of CONDITIONS) {
  for (const typeId of [null, 1, 2, 3]) {
    for (const conductivity of conductivityLimits) {
      for (const strength of strengthLimits) {
        if (conductivity === undefined && strength === undefined) continue;
        addSearchCase({ ...(conductivity === undefined ? {} : { conductivity }), ...(strength === undefined ? {} : { strength }) }, condition, typeId);
      }
    }
  }
  // 境目: 測定値ちょうど・許容（1e-9）の内側と外側
  for (const id of mixIds) {
    const value = plan.registeredPlan(MIXES.get(id), condition);
    for (const delta of [0, -5e-10, -2e-9]) addSearchCase({ conductivity: value.conductivity + delta }, condition, null);
    for (const delta of [0, 5e-10, 2e-9]) addSearchCase({ strength: value.strength + delta }, condition, null);
  }
}

/* ---------- 材料を答える・比べる ---------- */

const materialCases = [];
function addMaterialCase(ids, asksPrice) {
  const materials = ids.map((id) => MATERIALS.get(id));
  const answer = ask.materialAnswer(materials, asksPrice);
  const expected = describe(answer, CONDITIONS[0], {
    materials: materials.map((material) => ({
      id: material.id,
      specific_gravity: material.specific_gravity,
      bulk_density: material.bulk_density_kg_per_l,
      kg_price: script.lowestKgPriceOf(material),
      used_mixes: script.usedMixesOf(material).length,
    })),
  });
  delete expected.condition;
  expected.actions = [];
  materialCases.push({ op: { type: "lookup_materials", material_ids: ids, ...(asksPrice ? { asked: "price" } : {}) }, expected });
}
const materialIds = DB.materials.map((material) => material.id);
for (const asksPrice of [false, true]) {
  for (const id of materialIds) addMaterialCase([id], asksPrice);
  for (let i = 0; i < materialIds.length; i++) for (let j = i + 1; j < materialIds.length; j++) addMaterialCase([materialIds[i], materialIds[j]], asksPrice);
  for (const ids of [[1, 7, 12], [5, 8, 11], [2, 3, 9], [6, 10, 12], [11, 5, 1], [2, 4, 6, 10]]) addMaterialCase(ids, asksPrice);
}

/* ---------- 数値の書き方 ---------- */

const formatCases = [];
const digitsList = [0, 1, 2, 3];
const probes = new Set([0, 0.0005, 0.125, 0.375, 1.005, 2.675, 8.345, 9.995, 99.5, 100.45, 999.5, 1234.5, 12345.678, 1e6 + 0.5, 0.045, 0.0995, 0.9995, 0.1, 0.2, 0.3, 24.6, 15.7]);
// 4 桁目の 5 の境目（k/1000 + 0.0005）と、画面の値の範囲の疑似乱数
for (let k = 0; k < 120; k++) probes.add(k / 1000 + 0.0005);
let seed = 12345;
const random = () => (seed = (Math.imul(seed, 1103515245) + 12345) >>> 0) / 4294967296;
for (let i = 0; i < 120; i++) probes.add(random() * 10 ** Math.floor(random() * 7 - 2));
for (const value of probes) {
  for (const digits of digitsList) {
    formatCases.push({
      value,
      digits,
      fixed: value.toLocaleString("ja-JP", { minimumFractionDigits: digits, maximumFractionDigits: digits }),
      to_fixed: value.toFixed(digits),
    });
  }
  formatCases.push({ value, digits: -1, plain: value.toLocaleString("ja-JP", { maximumFractionDigits: 3 }), round: Math.round(value) });
}

/* ---------- 書き出し ---------- */

// 1 件を 1 行にして、差分を見やすくする
const lines = (items) => `[\n${items.map((item) => JSON.stringify(roundTrip(item))).join(",\n")}\n]`;
const golden =
  `{\n"conductivity_temperature": ${JSON.stringify(db.conductivity_temperature)},\n` +
  `"mixes": ${lines(mixCases)},\n"search": ${lines(searchCases)},\n"materials": ${lines(materialCases)},\n"format": ${lines(formatCases)}\n}\n`;
const out = path.join(root, "backend/testdata/chat/golden.json");
fs.writeFileSync(out, golden);
console.log(`${path.relative(root, out)}: mixes ${mixCases.length}・search ${searchCases.length}・materials ${materialCases.length}・format ${formatCases.length}`);
