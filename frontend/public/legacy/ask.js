"use strict";

/* 通常の会話（モック）: 画面のデータから答え、作る相談はガイドモードに案内する。決まった聞き方だけを読み取る */

import "./propose.js"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.js を参照）
import { DB } from "./data.js";
import {
  CONDUCTIVITY_UNIT, CONDUCTIVITY_HEADING, MATERIALS, MIXES, materialLabel, typeNameOf, shortTypeNameOf, usedMixesOf,
  priceOptions, lowestKgPriceOf, formatKgPrice, statusLine, createElement, formatDensity, openPropertyList,
} from "./script.js";
import { openDetail } from "./detail.js";
import {
  REPORT, REPORT_METRICS, metricText, headingOf, shortMixName, createReportTable, createSummary,
} from "./report.js";
import {
  PLAN, namedTypeIdOf, parseRequest, quantityM3, plainNumber, quantityText, registeredPlan, pickFrom, allPlansOf,
  meetsAllTargets, meritOf, bestOf,
} from "./plan.js";
import {
  design, planParagraph, planAmountText, yenText, summaryNameOf, createPlanRecipeSection, dismissPending,
  amountStepsOf, applyFound, startRequest, handleFollowUpText,
} from "./propose.js";
import {
  designDone, chatPending, chatRepeat, addChatMessage, revealChat, createChatButton, askButtons, chatConditionLabel,
  addChatDivider, dismissQuestion, setMode, startDesignChat, chatQuery, showProcessing, sendGuidedText, setChatRepeat,
  setChatTextHandler,
} from "./simulate.js";

const SEARCH_TITLE = "何を調べますか？";

// 直前の回答の配合（「それを作りたい」の対象）と、断られた案内
let lastSearchMixes = [];
let declinedSuggestion = null;

// ほかのファイルは、import した名前に代入できない。書き換えは、次の関数で行う
function setLastSearchMixes(value) {
  lastSearchMixes = value;
}
function setDeclinedSuggestion(value) {
  declinedSuggestion = value;
}

// 材料の呼び方 → id。当てはまった文字は消し、後の呼び方と重ねない
const MATERIAL_WORDS = [
  [/高性能(?:AE)?減水剤/g, [10]],
  [/AE減水剤/g, [12]],
  [/AE剤/g, [6]],
  [/早強(?:ポルトランド)?(?:セメント)?/g, [7]],
  [/普通(?:ポルトランド)?セメント/g, [1]],
  [/水セメント比/g, []],
  [/セメント/g, [1, 7]],
  [/真珠岩(?:パーライト)?/g, [5]],
  [/黒曜石(?:パーライト)?/g, [8]],
  [/パーライト(?!コンクリート)/g, [5, 8]],
  [/(?:発泡(?:スチロール)?)?ビーズ/g, [11]],
  [/軽量粗骨材/g, [4]],
  [/細骨材|砂/g, [3]],
  [/砕石|粗骨材/g, [9]],
  [/水(?=の(?:単価|比重|値段)|って|とは)/g, [2]],
];

/* ---------- 聞かれた内容の読み取り ---------- */

// rest は残りの文
function mixesIn(text) {
  const found = new Set();
  const take = (matches) => {
    const mix = DB.mixes.find(matches);
    if (mix) found.add(mix);
  };
  let rest = text.replace(/ビーズコンクリート|B\s*:\s*C(?:比)?\s*=?\s*(?:\d+(?:\.\d+)?\s*:\s*1)?/g, () => {
    take((mix) => mix.name.includes("ビーズ"));
    return " ";
  });
  rest = rest.replace(/(?:P\s*:\s*C(?:比)?\s*=?\s*)?(\d+(?:\.\d+)?)\s*(?::|対)\s*1(?!\d)/g, (_, ratio) => {
    take((mix) => shortMixName(mix) === `P:C=${plainNumber(Number(ratio))}:1`);
    return " ";
  });
  rest = rest.replace(/呼び強度\s*(\d+)((?:\s*(?:と|、|・)\s*\d+)*)/g, (_, first, others) => {
    [first, ...(others.match(/\d+/g) ?? [])].forEach((number) => take((mix) => mix.name === `呼び強度 ${number}`));
    return " ";
  });
  return { mixes: [...found], rest };
}

function materialsIn(text) {
  const ids = [];
  MATERIAL_WORDS.reduce((rest, [word, materials]) => {
    if (!rest.match(word)) return rest;
    ids.push(...materials);
    return rest.replace(word, " ");
  }, text);
  return [...new Set(ids)].map((id) => MATERIALS.get(id));
}

// 通常の会話では、「パーライトコンクリート」も断熱の種類と読む
const typeIn = (text) => namedTypeIdOf(text) ?? (text.includes("パーライトコンクリート") ? PLAN.type_id : null);

/* ---------- 答えの部品 ---------- */

const mixRef = (mix) => ({ type: "mix", id: mix.id, text: `配合マスタ: ${shortMixName(mix)}` });
const materialRef = (material) => ({ type: "material", id: material.id, text: `材料マスタ: ${materialLabel(material)}` });

function createRefs(refs, measured) {
  const row = createElement("div", "search-refs");
  row.append(createElement("span", "search-refs__label", "参照"));
  refs.forEach(({ type, id, text }) => row.append(createChatButton(text, "chip search-ref", () => openDetail(type, id))));
  // measured があれば、物性データを開く参照も出す
  if (measured) {
    row.append(createChatButton(`測定結果: ${chatConditionLabel(measured)}`, "chip search-ref", openPropertyList));
  }
  return row;
}

const compareTable = (label, names, rows) =>
  createReportTable(
    label,
    [{ label: "項目", className: "name-cell" }, ...names.map((name) => ({ label: name, className: "num" }))],
    rows,
  );

const mixListTable = (plans) =>
  createReportTable(
    "配合の一覧",
    [
      { label: "配合", className: "name-cell" },
      { label: "種類" },
      { label: `${CONDUCTIVITY_HEADING} (${CONDUCTIVITY_UNIT})`, className: "num" },
      { label: "圧縮強度 (N/mm²)", className: "num" },
      { label: "材料費 (円/m³)", className: "num" },
    ],
    plans.map((plan) => [
      shortMixName(plan.mix),
      shortTypeNameOf(plan.mix.mix_type_id),
      metricText("conductivity", plan.conductivity),
      metricText("strength", plan.strength),
      yenText(plan.cost),
    ]),
  );

const measuredOf = (plans, condition) => (plans.some((plan) => !plan.interpolated) ? condition : null);

const resultStep = (condition, mixIds) => ({ title: "測定結果を調べる", ...chatQuery("candidates", condition, null, mixIds) });

/* ---------- 答え ---------- */

const MIX_QUESTIONS = [
  { key: "materials", words: /材料|何で|配合表|内訳/ },
  { key: "cost", words: /材料費|費用|値段|価格|単価|いくら/ },
  { key: "conductivity", words: /熱伝導|断熱/ },
  { key: "strength", words: /強度/ },
  { key: "gravity", words: /比重/ },
];

const mixValueText = (plan, key) =>
  `${key === "cost" ? yenText(plan.cost) : metricText(key, plan[key])}${key === "gravity" ? "" : ` ${REPORT_METRICS[key].unit}`}`;

function mixHeadlineOf(plan, asked) {
  const name = shortMixName(plan.mix);
  if (asked === "materials") {
    const amounts = plan.units.map(
      ({ material, kg }) => `${summaryNameOf(material, plan.units)} ${planAmountText(material, kg, plan.unitMixId)}`,
    );
    const list = amounts.join("、");
    // 英数字の後は「です」の前を空ける
    return `${name} の 1 m³ の材料は、${list}${/[0-9A-Za-z³²]$/.test(list) ? " " : ""}です。`;
  }
  if (asked) return `${name} の${REPORT_METRICS[asked].spoken ?? REPORT_METRICS[asked].label}は ${mixValueText(plan, asked)} です。`;
  return `${name} は、圧縮強度 ${metricText("strength", plan.strength)}、${REPORT_METRICS.conductivity.spoken} ${metricText("conductivity", plan.conductivity)} の配合です。`;
}

function mixAnswer(mixes, condition, question) {
  const plans = mixes.map((mix) => registeredPlan(mix, condition)).filter(Boolean);
  const names = mixes.map(shortMixName).join("、");
  const steps = [resultStep(condition, mixes.map((mix) => mix.id)), ...amountStepsOf(mixes.map((mix) => mix.id), "配合の単位量を調べる")];
  if (!plans.length) {
    return {
      steps,
      headline: `${names} には、${chatConditionLabel(condition)}の値がありません。`,
      detail: "",
      body: [],
      refs: mixes.map(mixRef),
      mixes,
    };
  }
  const keys = ["strength", "conductivity", "gravity", "cost"];
  const rows = keys.map((key) => [
    `${headingOf(key)} (${REPORT_METRICS[key].unit})`,
    ...plans.map((plan) => (key === "cost" ? yenText(plan.cost) : metricText(key, plan[key]))),
  ]);
  const table = compareTable("配合の性能", plans.map((plan) => shortMixName(plan.mix)), rows);
  const body = [table];
  let headline;
  let detail = `${chatConditionLabel(condition)}の値です。`;
  if (plans.length === 1) {
    const asked = MIX_QUESTIONS.find(({ words }) => words.test(question))?.key ?? null;
    headline = mixHeadlineOf(plans[0], asked);
    if (asked === "materials") body.unshift(createPlanRecipeSection(plans[0]));
  } else {
    const strongest = bestOf(plans, meritOf("strength"));
    const insulating = bestOf(plans, meritOf("insulation"));
    headline = `${plans.map((plan) => shortMixName(plan.mix)).join("、")} を比べました。`;
    detail = `強度がいちばん高いのは ${shortMixName(strongest.mix)}、熱伝導率がいちばん低いのは ${shortMixName(insulating.mix)} です。${detail}`;
  }
  return {
    steps,
    headline,
    detail,
    body,
    refs: plans.map((plan) => mixRef(plan.mix)),
    measured: measuredOf(plans, condition),
    mixes: plans.map((plan) => plan.mix),
  };
}

const kgPriceTextOf = (material) => formatKgPrice(lowestKgPriceOf(material));
const packTextOf = (material) => {
  const pack = priceOptions(material.id)[0];
  return pack ? `${pack.package_type} ${plainNumber(pack.content_amount)} ${pack.content_unit}・${yenText(pack.price_yen)} 円` : "登録なし";
};

function materialAnswer(materials, asksPrice) {
  const ids = materials.map((material) => material.id);
  const names = materials.map(materialLabel);
  const steps = [
    { title: "材料の登録を調べる", ...chatQuery("materials", ids) },
    { title: "材料の説明文を調べる（実際の RAG では文章検索）", ...chatQuery("descriptions", ids) },
    { title: "材料の荷姿と単価を調べる", ...chatQuery("packages", ids) },
  ];
  const answer = { steps, refs: materials.map(materialRef), mixes: [] };

  if (asksPrice) {
    const one = materials.length === 1 ? materials[0] : null;
    return {
      ...answer,
      headline: one
        ? priceOptions(one.id).length
          ? `${materialLabel(one)}の単価は、1 kg あたり ${kgPriceTextOf(one)} 円です。`
          : `${materialLabel(one)}は、単価の登録がありません。`
        : `1 kg あたりの単価は、${materials
            .map((material) => `${materialLabel(material)}が ${priceOptions(material.id).length ? `${kgPriceTextOf(material)} 円` : "登録なし"}`)
            .join("、")}です。`,
      detail: "税抜で、1 kg あたりがいちばん安い荷姿の値です。",
      body: [
        createReportTable(
          "材料の単価",
          [{ label: "材料", className: "name-cell" }, { label: "荷姿・価格" }, { label: "単価 (円/kg)", className: "num" }],
          materials.map((material) => [materialLabel(material), packTextOf(material), kgPriceTextOf(material)]),
        ),
      ],
    };
  }

  const rows = [
    ["分類", (material) => material.category],
    ["比重（水=1）", (material) => (material.specific_gravity === null ? "—" : formatDensity(material.specific_gravity))],
    [
      "単位容積質量 (kg/L)",
      (material) => (material.bulk_density_kg_per_l === null ? "—" : formatDensity(material.bulk_density_kg_per_l)),
    ],
    ["単価 (円/kg)", kgPriceTextOf],
    ["使っている配合", (material) => `${usedMixesOf(material).length} 件`],
  ].map(([label, valueOf]) => [label, ...materials.map(valueOf)]);
  const descriptions = createElement("dl", "search-notes");
  materials.forEach((material) =>
    descriptions.append(createElement("dt", "", materialLabel(material)), createElement("dd", "", material.description)),
  );
  if (materials.length === 1) {
    const [material] = materials;
    return {
      ...answer,
      headline: material.category === material.name ? `${names[0]}の登録内容です。` : `${names[0]}は、${material.category}です。`,
      detail: material.description,
      body: [compareTable("材料の登録内容", names, rows)],
    };
  }
  return {
    ...answer,
    headline: "違いを比べました。",
    detail: `${materials.map((material) => `${materialLabel(material)}は「${material.summary}」`).join("、")}です。`,
    body: [compareTable("材料の比較", names, rows), descriptions],
  };
}

function filterAnswer(target, condition, typeId) {
  const limits = { conductivity: target.conductivity ?? null, strength: target.strength ?? null };
  const plans = allPlansOf(condition, typeId).filter((plan) => !plan.interpolated && meetsAllTargets(plan, limits));
  const conditions = [
    limits.conductivity !== null && `熱伝導率 ${limits.conductivity} 以下`,
    limits.strength !== null && `圧縮強度 ${limits.strength} 以上`,
  ]
    .filter(Boolean)
    .join("、");
  return {
    steps: [resultStep(condition, null)],
    headline: plans.length ? `条件を満たす登録の配合は ${plans.length} 件です。` : "条件を満たす登録の配合はありません。",
    detail: `${conditions}（${chatConditionLabel(condition)}の値）で調べました。`,
    body: plans.length ? [mixListTable(plans)] : [],
    refs: plans.map((plan) => mixRef(plan.mix)),
    measured: measuredOf(plans, condition),
    mixes: plans.map((plan) => plan.mix),
    target,
  };
}

function listAnswer(typeId, condition) {
  const plans = allPlansOf(condition, typeId).filter((plan) => !plan.interpolated);
  return {
    steps: [resultStep(condition, null)],
    headline: `${typeId === null ? "" : `${typeNameOf(typeId)}の`}登録の配合は ${plans.length} 件です。`,
    detail: `${chatConditionLabel(condition)}の値です。`,
    body: [mixListTable(plans)],
    refs: plans.map((plan) => mixRef(plan.mix)),
    measured: measuredOf(plans, condition),
    mixes: plans.map((plan) => plan.mix),
  };
}

// 読み取れなければ null。infoOnly は配合・材料・種類の質問だけに答える
function searchAnswerOf(source, { infoOnly = false } = {}) {
  const text = source.normalize("NFKC");
  const found = parseRequest(text);
  const condition = {
    curingId: found.curingId ?? REPORT.default_condition.curingId,
    age: found.age ?? REPORT.default_condition.age,
  };
  const { mixes, rest } = mixesIn(text);
  if (mixes.length) return mixAnswer(mixes, condition, rest);
  const typeId = typeIn(rest);
  const target = found.target ?? {};
  const limited = typeof target.conductivity === "number" || typeof target.strength === "number";
  if (limited && !infoOnly) return filterAnswer(target, condition, typeId);
  const materials = materialsIn(rest);
  if (materials.length) return materialAnswer(materials, /単価|値段|価格|いくら|費用/.test(rest));
  if (typeId !== null) return listAnswer(typeId, condition);
  if (!infoOnly && /(?:どんな|どの|何の)配合|配合(?:の一覧|は何|には何)|配合.*一覧/.test(rest)) return listAnswer(null, condition);
  return null;
}

/* ---------- ガイドモードへの案内 ---------- */

const MAKE_INTENT =
  /(?:作り|つくり|打ち|打設し|施工し|断熱し|使い)たい|(?:作る|打つ)(?:には|場合|なら|予定)|(?:作ります|打ちます|施工します)|配合を(?:決め|考え|作り|提案して)|シミュレーション(?:し|を|で)|ガイドモード(?:で|に|を)/;

const isMakeIntent = (text, found) => MAKE_INTENT.test(text) || Boolean(found.quantity);

// 「それ」は、直前の回答の配合が 1 件のときだけ
function carriedOf(text, found) {
  if (!pickFrom(found) && /それ|これ|この配合|さっきの/.test(text) && lastSearchMixes.length === 1) {
    return { ...found, mixId: lastSearchMixes[0].id };
  }
  return found;
}

function carriedLinesOf(text, found) {
  const lines = [];
  const pick = pickFrom(found);
  if (pick?.mixId !== undefined) lines.push(`配合: ${shortMixName(MIXES.get(pick.mixId))}`);
  else if (pick?.ratio !== undefined) lines.push(`配合: P:C=${plainNumber(pick.ratio)}:1`);
  if (found.typeId !== undefined) lines.push(`種類: ${typeNameOf(found.typeId)}`);
  const { quantity, target = {} } = found;
  if (quantity) {
    if (quantityM3(quantity) !== null) lines.push(`作る量: ${quantityText(quantity)}`);
    else if (quantity.area) lines.push(`面積: ${plainNumber(quantity.area)} m²（厚さは、これから聞きます）`);
    else if (quantity.thickness) lines.push(`厚さ: ${plainNumber(quantity.thickness)} mm（面積は、これから聞きます）`);
  }
  if (target.conductivity === null) lines.push("断熱は不要");
  else if (target.conductivity !== undefined) lines.push(`熱伝導率: ${target.conductivity} 以下`);
  else if (!pick && text.includes("断熱")) lines.push("断熱が必要（どのくらいかは、これから聞きます）");
  if (target.strength !== undefined && target.strength !== null) lines.push(`圧縮強度: ${target.strength} 以上`);
  return lines;
}

// 内容を引き継いでガイドモードへ
function carryToSimulation(found) {
  setMode("sim", { resume: false });
  if (!design.field) {
    startRequest(found);
    return;
  }
  // 配合を名指ししたら、前の目標で判定しない
  if (pickFrom(found) && !found.target) {
    design.target = { conductivity: undefined, strength: undefined };
    design.typeId = null;
  }
  applyFound(found);
}

function suggestSimulation(text, found) {
  const card = createElement("div", "mode-suggest");
  const lines = carriedLinesOf(text, found);
  const list = createElement("ul");
  (lines.length ? lines : ["まだありません。最初から順に聞きます。"]).forEach((line) => list.append(createElement("li", "", line)));
  card.append(createElement("p", "mode-suggest__label", "引き継ぐ内容"), list);
  const message = addChatMessage(
    "bot",
    createSummary("配合を作る相談のようです。", "ガイドモードにすると、選択肢で順に決めて、練る材料の量まで出せます。"),
    card,
  );
  askButtons(message, [
    { label: "ガイドモードで進める", className: "chip chip--primary", onChoose: () => carryToSimulation(found) },
    {
      label: "このまま会話する",
      onChoose: () => {
        declinedSuggestion = JSON.stringify(found);
        runSearch(text);
      },
    },
  ]);
  setChatRepeat(null);
  revealChat(message);
  statusLine.textContent = "ガイドモードにするかを聞きました。";
}

/* ---------- 会話の流れ ---------- */

function showSearchAnswer(answer, { followUps = true } = {}) {
  const report = createElement("div", "report search-answer");
  report.append(createSummary(answer.headline, answer.detail), ...answer.body);
  if (answer.refs.length) report.append(createRefs(answer.refs, answer.measured));
  const message = addChatMessage("bot", report);
  if (followUps) {
    lastSearchMixes = answer.mixes;
    const choices = [];
    if (answer.target) {
      choices.push({ label: "この条件で配合を決める（ガイドモードへ）", className: "chat-follow", onChoose: () => carryToSimulation({ target: answer.target }) });
    } else if (answer.mixes.length && answer.mixes.length <= 3) {
      answer.mixes.forEach((mix) =>
        choices.push({
          label: `${shortMixName(mix)} を作る（ガイドモードへ）`,
          className: "chat-follow",
          onChoose: () => carryToSimulation({ mixId: mix.id }),
        }),
      );
    }
    if (choices.length) askButtons(message, choices, "chat-follow-ups");
  }
  revealChat(message, "start");
  statusLine.textContent = "回答を表示しました。";
}

async function runSearch(text, options) {
  const answer = searchAnswerOf(text);
  if (answer) {
    if (await showProcessing(answer.steps)) showSearchAnswer(answer, options);
    return;
  }
  const message = addChatMessage(
    "bot",
    createElement("p", "", "登録データから、答えを見つけられませんでした。モックは、配合・材料・測定結果を、決まった聞き方で聞いたときにだけ答えます。"),
  );
  revealChat(message);
}

// 同じ内容を一度断られたら、案内しない
function sendSearch(text) {
  dismissPending();
  addChatMessage("user", text);
  const found = carriedOf(text, parseRequest(text));
  if (isMakeIntent(text, found) && JSON.stringify(found) !== declinedSuggestion) suggestSimulation(text, found);
  else runSearch(text);
}

/* ---------- 設計が完了した後の会話 ---------- */

const ANOTHER_DESIGN = /(?:別|べつ)の(?:配合|設計|分野)|もう\s*(?:1|一)\s*(?:件|つ)|新しい(?:配合|設計)/;

// 次の設計は新しい会話。直しがあれば、今の結果にも反映できる
function offerNewDesign({ text = null, found = {} } = {}) {
  dismissPending();
  const hasChange = Object.keys(found).length > 0 && !found.otherField;
  const message = addChatMessage(
    "bot",
    createSummary("新しい設計は、新しい会話で始めます。", "今の会話は、履歴に残ります。"),
  );
  askButtons(message, [
    // 開き直しで新しい会話を作らないように、記録しない
    { label: "新しい会話で始める", className: "chip chip--primary", record: false, onChoose: () => startDesignChat({ text, found }) },
    {
      label: hasChange ? "今の結果を直す" : "このまま会話する",
      onChoose: () => {
        if (hasChange) applyFound(found);
        else addChatMessage("bot", planParagraph("このまま続けます。結果について聞くか、直したいところを書いてください。"));
      },
    },
  ]);
  setChatRepeat(null);
  setChatTextHandler(null);
  revealChat(message);
  statusLine.textContent = "新しい会話で始めるかを聞きました。";
}

// 質問の答え → 直し → 通常の会話の順に読む
function sendAfterDesign(text) {
  if (chatPending?.classList.contains("chat-options")) {
    sendGuidedText(text);
    return;
  }
  const found = parseRequest(text);
  if (ANOTHER_DESIGN.test(text) || MAKE_INTENT.test(text) || found.otherField) {
    dismissPending();
    addChatMessage("user", text);
    offerNewDesign({ text, found });
    return;
  }
  const asking = INFO_QUESTION.test(text) && !CHANGE_WORDS.test(text);
  if (Object.keys(found).length && !asking) {
    handleFollowUpText(text);
    return;
  }
  dismissPending();
  addChatMessage("user", text);
  runSearch(text, { followUps: false });
}

/* ---------- ガイドモード中の質問 ---------- */

const INFO_QUESTION = /[?？]\s*$|って(?:何|なに)|とは|違い|教えて|について/;
// 条件を直す言い方は、質問の形でも直しにする
const CHANGE_WORDS = /もっと|にして|にする|に変え|できる|(?:ほか|他)の|安く|強く/;

// 答えたら元の質問に戻る（答えないときは false）
function answerInSimulation(text) {
  if (!INFO_QUESTION.test(text) || CHANGE_WORDS.test(text) || isMakeIntent(text, parseRequest(text))) return false;
  const answer = searchAnswerOf(text, { infoOnly: true });
  if (!answer) return false;
  const repeat = chatRepeat;
  dismissQuestion();
  addChatMessage("user", text);
  showProcessing(answer.steps).then((finished) => {
    if (!finished) return;
    showSearchAnswer(answer, { followUps: false });
    addChatDivider(designDone ? "直しの続きです。" : "ガイドの続きです。");
    repeat?.();
  });
  return true;
}

export {
  SEARCH_TITLE, carryToSimulation, sendSearch, offerNewDesign, sendAfterDesign, answerInSimulation,
  setLastSearchMixes, setDeclinedSuggestion,
};
