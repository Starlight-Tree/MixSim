// ガイドモードのテストに使う、API（Go）の実際の回答を取る。実 Gemini は呼ばない（ボタンの操作だけを送る）。
//
//   使い捨ての DB と API を起動してから（手順は docs/development.md の「検査」の「ガイドモードの回答の録り直し」）:
//   API=http://127.0.0.1:18600 node frontend/src/legacy/fixtures/record-guide.mjs      （リポジトリの直下で。Node 24 以上）
//
// 出すもの（このフォルダー）:
//   guide-api-data.json         画面のデータ（GET /api/* の応答。画面の組み立て src/lib/legacy-db.ts の入力）
//   guide-<name>.json           通しの道ごとの、送った入力と返ってきた回答（{ name, steps: [{ label, input, response }] }）
// 画面が自分で作る操作（数値の入力）は、画面と同じ関数（guide-input.ts の numericOpOf）で作る。
// 自由入力（text）のステップは、AI が翻訳した後の操作を送って取った回答を、text の入力として残す（実際の AI は使わない）。
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { numericOpOf } from "../guide-input.ts";

const base = process.env.API ?? "http://127.0.0.1:18600";
const here = path.dirname(fileURLToPath(import.meta.url));
const write = (name, value) => fs.writeFileSync(path.join(here, name), `${JSON.stringify(value)}\n`);

async function get(route) {
  const response = await fetch(`${base}${route}`);
  if (!response.ok) throw new Error(`${route}: ${response.status}`);
  return response.json();
}

async function post(op, state) {
  const response = await fetch(`${base}/api/chat/turn`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ v: 1, input: { type: "op", op }, ...(state ? { state } : {}) }),
  });
  const body = await response.json();
  if (!response.ok) throw new Error(`${response.status} ${JSON.stringify(body)} ${JSON.stringify(op)}`);
  return body;
}

// 通しの道を 1 本記録する。画面と同じ順に、ボタンを選び、数値を入力する
function scenario(name) {
  const steps = [];
  let current = null;
  const brief = () => {
    const { reply, state } = current;
    const actions = (reply.actions ?? []).map((a) => a.label).join(" | ");
    console.log(`  [${name}] ${reply.kind} step=${state.step} done=${state.done} "${reply.question || reply.headline}" -> ${actions}`);
  };
  const send = async (label, input, op) => {
    // 新しい設計は、新しい会話。画面は、前の状態を付けずに送る
    current = await post(op, op.type === "new_design" ? undefined : current?.state);
    steps.push({ label, input, response: current });
    brief();
    return current;
  };
  const find = (match) => {
    const actions = current?.reply.actions ?? [];
    const found = actions.find((a) => (typeof match === "function" ? match(a) : a.label === match));
    if (!found) throw new Error(`[${name}] 選択肢がありません: ${String(match)} / ${actions.map((a) => a.label).join(" | ")}`);
    return found;
  };
  return {
    steps,
    get current() {
      return current;
    },
    // 最初の操作（ガイドのアイコン）
    start: (op = { type: "start_guide" }, label = null) => send(label, { type: "op", op }, op),
    // ボタンを選ぶ。画面は、返ってきた op をそのまま送る
    choose: (match) => {
      const action = find(match);
      return send(action.label, { type: "op", op: action.op }, action.op);
    },
    // 決めた内容の帯を押す
    redo: (step) => {
      const item = (current?.trail ?? []).find((t) => t.step === step);
      if (!item) throw new Error(`[${name}] 帯がありません: ${step}`);
      return send(`${item.name}を直す`, { type: "op", op: item.op }, item.op);
    },
    // 数値の入力（画面と同じ関数で、guide_apply にする）
    type: (text) => {
      const op = numericOpOf(text, current?.state.step ?? null);
      if (!op) throw new Error(`[${name}] 数値の入力として読めません: ${text}`);
      return send(text, { type: "op", op }, op);
    },
    // 自由入力（AI）。AI が選ぶ操作を送って、回答を取る
    text: (text, op) => send(text, { type: "text", text }, op),
    save: () => write(`guide-${name}.json`, { name, steps }),
  };
}

const data = {
  reference: await get("/api/reference-data"),
  materials: (await get("/api/materials")).materials,
  mixes: (await get("/api/mixes")).mixes,
  testResults: (await get("/api/test-results")).test_results,
  insulation: await get("/api/insulation-products"),
};
write("guide-api-data.json", data);

const pickLabel = (action) => action.group === "choice" && action.op.type === "guide_pick";

// 1. 高い断熱 → 結果（作る量は、供試体）
{
  const s = scenario("high-insulation");
  await s.start();
  await s.choose("コンクリート");
  await s.choose((a) => a.label.startsWith("高い断熱"));
  await s.choose((a) => a.label === "0.5 N/mm² 以上");
  await s.choose(pickLabel);
  await s.choose((a) => a.label.startsWith("供試体"));
  s.save();
}

// 2. 緩和案を通る（数値の入力・もっと安く・作る量は m³ の入力）
{
  const s = scenario("relax");
  await s.start();
  await s.choose("コンクリート");
  await s.type("0.085");
  await s.type("10");
  await s.choose("断熱は不要にする");
  await s.choose("もっと安く");
  await s.choose(pickLabel);
  await s.type("5 m³");
  s.save();
}

// 3. 直し（2 配合の間の配合・面積と厚さ・割増・ミキサー・帯・別の配合・新しい会話）
{
  const s = scenario("fix");
  await s.start();
  await s.choose("コンクリート");
  await s.choose((a) => a.label.startsWith("ある程度の断熱"));
  await s.choose((a) => a.label === "2 N/mm² 以上");
  await s.choose((a) => a.group === "choice" && a.op.type === "guide_pick" && String(a.op.pick_key).startsWith("r"));
  await s.choose((a) => a.label.startsWith("30 m²"));
  await s.choose("作る量を変える");
  await s.type("20 m² を厚さ 50 mm");
  await s.choose("条件を変える");
  await s.choose("割増");
  await s.choose("10%");
  await s.choose("条件を変える");
  await s.choose("ミキサー");
  await s.choose("60 L");
  await s.redo("strength");
  await s.choose("指定しない");
  await s.choose("別の配合を考える");
  await s.choose("このまま会話する");
  await s.choose("別の配合を考える");
  await s.choose("新しい会話で始める");
  s.save();
}

// 4. 検索の回答からの引き継ぎ（ガイド中・完了後の質問のあと、続きに戻る）
{
  const s = scenario("search-carry");
  await s.text("熱伝導率 0.1 以下の配合は？", { type: "search_mixes", conductivity_max: 0.1 });
  await s.choose((a) => a.op.type === "start_guide");
  await s.text("配合 1 の熱伝導率は？", { type: "lookup_mixes", mix_ids: [1], asked: "conductivity" });
  await s.choose("ガイドの続き");
  await s.choose(pickLabel);
  await s.choose("1 m³");
  await s.text("配合 2 の材料は？", { type: "lookup_mixes", mix_ids: [2], asked: "materials" });
  await s.choose("直しの続き");
  s.save();
}

// 5. 通常の会話の「作る相談」の案内から始める（画面が、読み取った内容から start_guide を作る）
{
  const s = scenario("suggest");
  await s.start({ type: "start_guide", type_id: 1, conductivity_max: 0.1 }, "ガイドモードで進める");
  s.save();
}

// 6. ガイドモードを切って、また入れる（切るときは API を呼ばない。入れ直すと、条件なしの start_guide で、いまの質問が出し直される）
{
  const s = scenario("toggle");
  await s.start();
  await s.choose("コンクリート");
  await s.choose((a) => a.label.startsWith("高い断熱"));
  await s.start();
  await s.choose("0.5 N/mm² 以上");
  s.save();
}

// 7. 通常の会話の材料の比較（項目と値・名前ごとの説明の部品。ガイドの外）
{
  const s = scenario("materials");
  await s.text("セメントと水の違いは？", { type: "lookup_materials", material_ids: [1, 2] });
  s.save();
}

// 8. 結果のあと、「この配合でよいですか？」に OK → A3 横のレポート
{
  const s = scenario("report");
  await s.start();
  await s.choose("コンクリート");
  await s.choose((a) => a.label.startsWith("ある程度の断熱"));
  await s.choose((a) => a.label === "2 N/mm² 以上");
  await s.choose(pickLabel);
  await s.choose("1 m³");
  await s.choose("OK");
  s.save();
}

console.log("保存しました");
