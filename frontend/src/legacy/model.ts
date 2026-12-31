/* 予測モデルの学習し直しと、版の切り替え（詳細の小窓の中身を入れ替えて出す）。
   入口は、許可した人（DB.can_register）の、断熱コンクリートの配合だけ（measure.ts）。許すかどうかは API が毎回確かめる。
   版の一覧はページに埋め込まず、小窓を開くたびに API から読む。
   このファイルは、読み込みのときには何も実行しない（関数と定数だけ。実行順（main.ts）に関わらない） */

import {
  CONDUCTIVITY_HEADING, CONDUCTIVITY_UNIT, CURINGS, MEASUREMENTS, MEASURES, MIXES, PROPERTIES, SPECIMENS, curingLabel, fillTable, formatValue, mixTypeName, statusLine,
} from "./script.ts";
import { DB } from "./data.ts";
import { createFacts, createSection, openDetail, showDetail } from "./detail.ts";
import { callApi, createFailure, createFoot } from "./form-parts.ts";
import { createButton, createElement, required } from "./dom.ts";
import { isRecord, listOf } from "./turn-util.ts";
import type { Cell, MeasureKey, Mix } from "./types.ts";

/* ---------- API の応答（backend/retrain.go） ---------- */

type Version = {
  id: number;
  version: string;
  trained_at: string;
  active: boolean;
  batch_count: number;
  targets: { property_id: number; mean_error_pct: number }[];
};
type Span = { value: number; low: number; high: number };
type ComparedRow = { curing_condition_id: number; age_days: number; property_id: number; measured: number; before: Span; after: Span };
type Compared = { mix_id: number; rows: ComparedRow[] };
type Trained = { model: Version; previous: Version; switched: boolean; worse: number[]; mixes: Compared[] };

const isTrained = (body: Record<string, unknown>) => isRecord(body.model) && isRecord(body.previous) && typeof body.switched === "boolean";

/* ---------- 部品 ---------- */

const KEYS: MeasureKey[] = ["strength", "gravity", "conductivity"];
const NAMES: Record<MeasureKey, string> = { strength: "圧縮強度", gravity: "絶乾比重", conductivity: "熱伝導率" };

const keyOf = (propertyId: number) => {
  const { name } = required(PROPERTIES.get(propertyId), `物性 ${propertyId}`);
  return required(MEASURES.find((measure) => measure.property === name), `測定の項目「${name}」`).key;
};
const errorText = (version: Version, key: MeasureKey) => {
  const target = version.targets.find((item) => keyOf(item.property_id) === key);
  return target ? `${target.mean_error_pct.toFixed(1)}%` : "—";
};
const nameOf = (version: Version) => `版 ${version.version}`;
const dayOf = (text: string) => new Date(text).toLocaleDateString("ja-JP", { timeZone: "Asia/Tokyo", month: "numeric", day: "numeric" });

const canPredict = (mix: Mix) => mixTypeName(mix) === "断熱コンクリート";

// 主な文字と、その下の小さい文字
function createStacked(text: string, ...subs: string[]) {
  const holder = createElement("span", "", text);
  const sub = createElement("span", "model-sub");
  subs.forEach((item, index) => sub.append(...(index ? [" "] : []), createElement("span", "", item)));
  holder.append(sub);
  return holder;
}

const createBusy = (text: string) => {
  const busy = createElement("p", "model-busy");
  busy.append(createElement("span", "chat-spinner"), text);
  return busy;
};

// heads の 1 つ目は行の見出し、ほかは数値の列。hidden は、読み上げだけに出す見出しの番号
function createTable(className: string, heads: string[], rows: Cell[][], hidden = -1) {
  const table = createElement("table", `detail-table ${className}`);
  fillTable(table, heads.map((label, index) => (index ? { label, className: "num" } : { label })), rows);
  const head = table.querySelectorAll("thead th")[hidden];
  head?.replaceChildren(createElement("span", "visually-hidden", heads[hidden]));
  return table;
}

type Foot = ReturnType<typeof createFoot>;
// 返事を待つ間に、小窓を閉じたか、別の中身に替えた
const isGone = ({ foot }: Foot) => !foot.isConnected;

const show = (mix: Mix, title: string, parts: HTMLElement[], { foot }: Foot) =>
  showDetail({ type: "mix", id: mix.id }, { title, parts, foot, tall: true });

/* ---------- 版の一覧 ---------- */

const PATH = "/api/prediction-models";

async function openModels(mix: Mix) {
  const waiting = createFoot(createButton("戻る", "chip", () => openDetail("mix", mix.id)));
  waiting.message.append(createBusy("読み込んでいます。"));
  show(mix, "予測モデル", [], waiting);
  await loadModels(mix, waiting);
}

// 版の一覧を読んで出す。infoOf は、下の帯に添える知らせ
async function loadModels(mix: Mix, shown: Foot, infoOf?: (versions: Version[]) => string) {
  const answer = await callApi("GET", PATH);
  if (isGone(shown)) return;
  const versions = answer.status === 200 ? listOf(answer.body.models as Version[] | null) : [];
  if (!versions.length) {
    shown.setBusy(false);
    shown.message.replaceChildren(createFailure(answer, { retry: "いまは、予測を使えません。しばらくしてから、この小窓を開き直してください。" }));
    return;
  }
  showModels(mix, versions, Number(answer.body.pending), infoOf?.(versions));
}

function showModels(mix: Mix, versions: Version[], pending: number, info = "") {
  const active = required(versions.find((version) => version.active), "使っている版");
  const uses: HTMLButtonElement[] = [];
  const createUse = (version: Version) => {
    if (version === active) return "使用中";
    const use = createButton("使う", "model-use", () => openSwitch(mix, active, version));
    use.setAttribute("aria-label", `${nameOf(version)} を使う`);
    uses.push(use);
    return use;
  };
  const facts = createFacts([["使っている版", nameOf(active)], ["まだ予測に入っていない登録・取り消し", `${pending} 件`]]);
  facts.classList.add("model-facts");
  const table = createTable(
    "model-versions",
    ["版", ...KEYS.map((key) => NAMES[key]), "使う版"],
    versions.map((version) => [
      createStacked(nameOf(version), dayOf(version.trained_at), `登録 ${version.batch_count} 件`),
      ...KEYS.map((key) => errorText(version, key)),
      createUse(version),
    ]),
    KEYS.length + 1,
  );
  const shown = createFoot(
    createButton("戻る", "chip", () => openDetail("mix", mix.id)),
    createButton("学習し直す", "chip chip--primary", () => {
      uses.forEach((use) => (use.disabled = true));
      void train(mix, shown).finally(() => uses.forEach((use) => (use.disabled = false)));
    }),
  );
  if (info) shown.message.append(createElement("p", "model-info", info));
  show(
    mix,
    "予測モデル",
    [
      facts,
      createElement("p", "note", "学習し直すと、登録した測定値が予測に入ります。誤差が大きくなった物性があれば、切り替えません。"),
      createSection("版ごとの誤差", table, createElement("p", "note", "誤差は、架空の 42 配合を隠して当てたときの、ずれの平均です。現実のコンクリートの精度ではありません。")),
    ],
    shown,
  );
}

/* ---------- 学習し直し ---------- */

async function train(mix: Mix, shown: Foot) {
  shown.message.replaceChildren(createBusy("学習しています。数秒かかります。"));
  shown.setBusy(true);
  const answer = await callApi("POST", PATH);
  if (answer.status === 201 && isTrained(answer.body)) {
    const result = answer.body as Trained;
    // 待つ間に小窓を閉じていても、結果は読み上げの行に残す
    statusLine.textContent = headlineOf(result);
    if (!isGone(shown)) showResult(mix, result);
    return;
  }
  if (isGone(shown)) {
    statusLine.textContent = "学習し直しの結果を受け取れませんでした。使っている版は、予測モデルの小窓で確かめてください。";
    return;
  }
  if (answer.status === 409) {
    await loadModels(mix, shown, (versions) => refusalText(answer.body.code, versions));
    return;
  }
  shown.setBusy(false);
  shown.message.replaceChildren(
    createFailure(answer, {
      retry:
        answer.status === 503
          ? "いまは、予測を使えません。しばらくしてから、もう一度押してください。"
          : // 応答が届かなくても、API は学習を最後まで続ける
            "結果を受け取れませんでした。「戻る」を押し、この小窓を開き直して、使っている版を確かめてください。",
    }),
  );
}

// 学習が始まらなかった理由。versions は、新しい順
function refusalText(code: unknown, versions: Version[]) {
  if (code !== "unchanged") return "ほかの画面で学習しています。数秒待って、この小窓を開き直してください。";
  const newest = required(versions[0], "いちばん新しい版");
  return newest.active
    ? `登録した測定値は、${nameOf(newest)} を学習したときから変わっていません。`
    : `いまの登録は、${nameOf(newest)} で学習済みです。${nameOf(newest)} を使うときは、一覧の「使う」を押してください。`;
}

/* ---------- 結果 ---------- */

const headlineOf = ({ model, switched }: Trained) => `${nameOf(model)} に${switched ? "切り替えました" : "切り替えませんでした"}。`;
const spanText = ({ low, high }: Span, key: MeasureKey) => `${formatValue(low, key)}〜${formatValue(high, key)}`;
// 登録した値が、使っている版の 95% の幅から外れている
const isOutside = ({ measured, before }: ComparedRow) => measured < before.low || measured > before.high;

// 登録した配合の、養生・材齢ごとの表。rows は、出す物性の行だけ
function createPredictions({ mix_id: mixId, rows }: Compared, heads: [string, string], marksOutside: boolean) {
  const pairs = [...new Map(rows.map((row) => [`${row.curing_condition_id}:${row.age_days}`, row])).values()];
  const unitOf = { strength: "(N/mm²)", gravity: "(−)", conductivity: `(${CONDUCTIVITY_UNIT})` };
  return [
    createElement("p", "detail-text", MIXES.get(mixId)?.name ?? `配合 ${mixId}（画面を読み直すと、名前が出ます）`),
    ...pairs.map((pair) =>
      createTable(
        "model-compare model-mix",
        [`${curingLabel(required(CURINGS.get(pair.curing_condition_id), `養生 ${pair.curing_condition_id}`))} ${pair.age_days} 日`, "登録値", ...heads],
        rows
          .filter((row) => row.curing_condition_id === pair.curing_condition_id && row.age_days === pair.age_days)
          .map((row) => ({ row, key: keyOf(row.property_id) }))
          .sort((a, b) => KEYS.indexOf(a.key) - KEYS.indexOf(b.key))
          .map(({ row, key }) => [
            createStacked(key === "conductivity" ? CONDUCTIVITY_HEADING : NAMES[key], unitOf[key]),
            createElement("span", marksOutside && isOutside(row) ? "model-worse" : "", formatValue(row.measured, key)),
            createStacked(formatValue(row.before.value, key), spanText(row.before, key)),
            createStacked(formatValue(row.after.value, key), spanText(row.after, key)),
          ]),
      ),
    ),
  ];
}

function showResult(mix: Mix, result: Trained) {
  const { model, previous, switched } = result;
  const worse = listOf(result.worse).map(keyOf);
  const heads: [string, string] = [`${nameOf(previous)}（${switched ? "前" : "使用中"}）`, `${nameOf(model)}（新）`];
  // 開いた配合を先に出す。切り替えなかったときは、悪くなった物性だけを出す
  const mixes = listOf(result.mixes)
    .map((item) => ({ ...item, rows: item.rows.filter((row) => switched || worse.includes(keyOf(row.property_id))) }))
    .filter((item) => item.rows.length)
    .sort((a, b) => Number(b.mix_id === mix.id) - Number(a.mix_id === mix.id));
  const outside = switched ? [] : mixes.flatMap(({ mix_id: mixId, rows }) => rows.filter(isOutside).map((row) => ({ mixId, row })));

  const box = createElement("div", `measure-saved model-result${switched ? "" : " model-result--kept"}`);
  box.append(
    createElement("p", "card-main", headlineOf(result)),
    createElement(
      "p",
      "detail-text",
      switched
        ? `チャットの予測と提案は、${nameOf(model)} の値です。`
        : `${KEYS.filter((key) => worse.includes(key)).map((key) => NAMES[key]).join("・")}の誤差が大きくなったためです。予測は、${nameOf(previous)} のまま変わりません。`,
    ),
  );

  const errors = createSection(
    "誤差（ずれの平均）",
    createTable(
      "model-compare",
      ["物性", ...heads],
      KEYS.map((key) => {
        const after = worse.includes(key) ? createStacked(errorText(model, key), "大きくなった") : createElement("span", "", errorText(model, key));
        if (worse.includes(key)) after.className = "model-worse";
        return [NAMES[key], errorText(previous, key), after];
      }),
    ),
  );
  const predictions = mixes.length
    ? [
        createSection(
          "登録した配合の予測",
          ...mixes.flatMap((item) => createPredictions(item, heads, !switched)),
          createElement("p", "note", "予測の下は、95% の幅です。登録値は、画面から登録した分だけの平均です。"),
          ...(outside.length ? [createElement("p", "detail-text model-hint", outsideText(outside.map(({ row }) => row), previous))] : []),
        ),
      ]
    : [];

  // 見直す配合: 幅から外れた値がある配合。なければ、開いた配合か、登録のある配合
  const review = MIXES.get(outside[0]?.mixId ?? mixes[0]?.mix_id ?? 0);
  const back = createButton("戻る", "chip", () => void openModels(mix));
  const parts = switched ? [box, ...predictions, errors] : [box, errors, ...predictions];
  if (!switched) {
    const force = createElement("p", "measure-more");
    force.append(createButton(`それでも${nameOf(model)} を使う`, "chat-follow", () => openSwitch(mix, previous, model)));
    parts.push(force);
  }
  show(mix, "学習の結果", parts, createFoot(back, ...(!switched && review ? [createButton("登録した値を見直す", "chip chip--primary", () => openRegistered(review, outside[0]?.row))] : [])));
}

const outsideText = (rows: ComparedRow[], previous: Version) =>
  `登録した${rows
    .map((row) => {
      const key = keyOf(row.property_id);
      return `${NAMES[key]} ${formatValue(row.measured, key)} は、${nameOf(previous)} の幅 ${spanText(row.before, key)} から`;
    })
    .join("、")}外れています。打ち間違いなら、記録を取り消して登録し直します。`;

// 配合の詳細を開き、見直す記録まで送る。outside（幅から外れた平均）があれば、その値が使っている版の予測からいちばん離れた記録、なければ、いちばん新しい記録。
// API の応答は平均だけなので、記録はページのデータから探す
function openRegistered(mix: Mix, outside?: ComparedRow) {
  openDetail("mix", mix.id);
  const batches = DB.batches.filter((batch) => batch.mix_id === mix.id);
  const distanceOf = (batchId: number) =>
    Math.max(
      0,
      ...MEASUREMENTS.filter(
        (row) =>
          outside &&
          SPECIMENS.get(row.specimen_id)?.batch_id === batchId &&
          row.curing_condition_id === outside.curing_condition_id &&
          row.age_days === outside.age_days &&
          row.property_id === outside.property_id,
      ).map((row) => Math.abs(Math.log(row.value / (outside?.before.value ?? row.value)))),
    );
  const [target] = batches.filter((batch) => batch.registered).reverse().sort((a, b) => distanceOf(b.id) - distanceOf(a.id));
  if (target) document.querySelectorAll("#detail-body .batch")[batches.indexOf(target)]?.scrollIntoView({ block: "start" });
}

/* ---------- 版の切り替え ---------- */

function openSwitch(mix: Mix, from: Version, to: Version) {
  const apply = `${nameOf(to)} を使う`;
  const shown = createFoot(
    createButton("やめる", "chip", () => void openModels(mix)),
    createButton(apply, "chip chip--primary", async () => {
      shown.message.replaceChildren();
      shown.setBusy(true);
      const answer = await callApi("POST", `${PATH}/${to.id}/activate`);
      if (answer.status === 204) {
        statusLine.textContent = `${nameOf(to)} に切り替えました。`;
        if (!isGone(shown)) await openModels(mix);
        return;
      }
      shown.setBusy(false);
      shown.message.replaceChildren(
        answer.status === 409
          ? createElement("p", "model-info", `いま学習しています。数秒待って、もう一度「${apply}」を押してください。`)
          : createFailure(answer, { retry: `切り替えられませんでした。もう一度「${apply}」を押してください。` }),
      );
    }),
  );
  show(
    mix,
    "版の切り替え",
    [
      createElement(
        "p",
        "detail-text measure-ask",
        `使う版を、${nameOf(from)} から${nameOf(to)} に${Number(to.version) < Number(from.version) ? "戻します" : "切り替えます"}。チャットの予測と提案は、${nameOf(to)} の値になります。`,
      ),
      createTable(
        "model-compare",
        ["項目", `${nameOf(from)}（使用中）`, nameOf(to)],
        [...KEYS.map((key) => [`${NAMES[key]}の誤差`, errorText(from, key), errorText(to, key)]), ["学習に入れた登録", `${from.batch_count} 件`, `${to.batch_count} 件`]],
        0,
      ),
      createElement("p", "note", `登録は消えません。あとで${nameOf(from)} にも戻せます。`),
    ],
    shown,
  );
}

/* ---------- 入口（許可した人だけ。measure.ts が置く） ---------- */

const createModelLink = (mix: Mix) => createButton("予測モデルを開く", "chat-follow", () => void openModels(mix));

// 登録と取り消しの知らせの下。予測がまだ変わっていないことと、入口
function createModelNext(mix: Mix): HTMLElement[] {
  if (!canPredict(mix)) return [];
  const next = createElement("div", "model-next");
  next.append(createElement("p", "detail-text", "予測は、学習し直すまで変わりません。"), createModelLink(mix));
  return [next];
}

export { canPredict, createModelLink, createModelNext };
