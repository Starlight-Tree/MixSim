"use strict";

/* 測定値の登録と、登録した記録の取り消し（詳細の小窓の中身を入れ替えて出す）。
   ボタンは、許可した人（DB.can_register）にだけ出す。これは見た目だけの物で、許すかどうかは API が毎回確かめる。
   画面のデータはページに埋め込みなので、成功したらページを読み直し、その配合の詳細を開く（detail.ts の openSavedDetail）。
   このファイルは、読み込みのときには何も実行しない（関数と定数だけ。実行順（main.ts）に関わらない） */

import { DB } from "./data.ts";
import {
  CONDUCTIVITY_HEADING, CONDUCTIVITY_UNIT, CURINGS, LIGHT_SYMBOLS, MATERIALS, MEASUREMENTS, MIXES, RESULTS, SCREEN_KEY, SPECIMENS,
  amountFromKg, amountUnitOf, buildResults, byColumnOrder, curingLabel, fillTable, formatAmount, formatValue, lightKindOf, materialLabel, recipeOf, unitAmountOf,
} from "./script.ts";
import { closeForm, createDetailTable, createFacts, createSection, formatDate, openDetail, returnToForm, showDetail } from "./detail.ts";
import {
  AGES, CURING_IDS, FIRST_DAY, MAX_STRENGTHS, MAX_TESTS, daysBefore, defaultAmount, effectiveWaterOf, freshGravityOf, isLight, isWater, kgText, parseEntered, plain,
  problemsOf, todayInJapan, weighedUnitOf,
} from "./measure-input.ts";
import { canPredict, createModelLink, createModelNext } from "./model.ts";
import { createElement, required } from "./dom.ts";
import { isRecord } from "./turn-util.ts";
import type { MeasureBody, MeasureNewMix, Problems, RecipeMaterial } from "./measure-input.ts";
import type { TurnNewMix } from "./chat-types.ts";
import type { Batch, DetailTarget, Material, MeasureKey, Mix, Result } from "./types.ts";

const DEFAULT_VOLUME = 40;
const STRENGTH_LABEL = "圧縮強度 (N/mm²)";
const GRAVITY_LABEL = "絶乾比重 (−)";
const conductivityLabel = () => `${CONDUCTIVITY_HEADING} (${CONDUCTIVITY_UNIT})`;

/* ---------- 部品 ---------- */

function createButton(label: string, className: string, onClick: () => void) {
  const button = createElement("button", className, label);
  button.type = "button";
  button.addEventListener("click", onClick);
  return button;
}

function createInput(id: string, value = "", label = "") {
  const input = createElement("input");
  input.type = "text";
  input.inputMode = "decimal";
  input.id = id;
  input.value = value;
  input.autocomplete = "off";
  if (label) input.setAttribute("aria-label", label);
  return input;
}

// 名前と欄の 1 行。id があれば、名前を押すと欄に移る
function createRow(name: string, control: Node, { id = "", optional = false } = {}) {
  const row = createElement("div", "measure-row");
  const label = createElement(id ? "label" : "span", "measure-label", name);
  if (label instanceof HTMLLabelElement) label.htmlFor = id;
  if (optional) label.append(" ", createElement("span", "measure-optional", "任意"));
  const holder = createElement("div", "measure-control");
  holder.append(control);
  row.append(label, holder);
  return row;
}

// 選ぶボタンの並び（1 つだけ選ぶ）
function createChoice(name: string, options: { value: number; label: string }[], chosen: number, onChoose: (value: number) => void) {
  const group = createElement("div", "measure-choice");
  group.setAttribute("role", "group");
  group.setAttribute("aria-label", name);
  const buttons = options.map(({ value, label }) => {
    const button = createButton(label, "", () => {
      buttons.forEach((item) => item.setAttribute("aria-pressed", String(item === button)));
      onChoose(value);
    });
    button.setAttribute("aria-pressed", String(value === chosen));
    return button;
  });
  group.append(...buttons);
  return group;
}

// 下に固定する帯。message は、誤りと失敗の文を出す場所
function createFoot(...buttons: HTMLButtonElement[]) {
  const foot = createElement("div", "measure-foot");
  const message = createElement("div");
  message.setAttribute("role", "alert");
  const row = createElement("div", "measure-buttons");
  row.append(...buttons);
  foot.append(message, row);
  const setBusy = (busy: boolean) => {
    foot.setAttribute("aria-busy", String(busy));
    buttons.forEach((button) => (button.disabled = busy));
  };
  return { foot, message, setBusy };
}

/* ---------- API ---------- */

type Answer = { status: number; body: Record<string, unknown> };

async function callApi(method: "GET" | "POST" | "DELETE", path: string, body?: MeasureBody): Promise<Answer> {
  try {
    const response = await fetch(path, {
      method,
      ...(body ? { headers: { "content-type": "application/json" }, body: JSON.stringify(body) } : {}),
      signal: AbortSignal.timeout(30_000),
    });
    const answer: unknown = await response.json().catch(() => null);
    return { status: response.status, body: isRecord(answer) ? answer : {} };
  } catch {
    // つながらない・時間切れ
    return { status: 0, body: {} };
  }
}

// 失敗の文。retry は、もう一度押せばよいときの文、kept は、入力が残っていること
function createFailure({ status, body }: Answer, { retry, kept = "" }: { retry: string; kept?: string }) {
  const alert = createElement("p", "auth-alert measure-alert");
  if (status === 401) {
    const link = createElement("a", "", "ログイン（別のタブ）");
    link.href = "/login";
    link.target = "_blank";
    link.rel = "noopener";
    alert.append(`ログインが切れました。${kept}`, link);
  } else if (status === 403) alert.append("登録する権限がありません。");
  else if (status === 404) alert.append("見つかりません。画面を読み直してください。");
  else if (status === 409) alert.append(body.code === "same_mix" ? "同じ配合がもうあります。配合マスタから登録してください。" : "サンプルデータの記録は、取り消せません。");
  else alert.append(retry);
  return alert;
}

/* ---------- 読み直しのあとの知らせ ---------- */

const SAVED_KEY = "mixsim-measure-saved";

// 養生・材齢ごとの平均
type Averages = { curing: number; age: number; values: Record<MeasureKey, number | null> };
// 読み直したあとに開く配合と、知らせ。text は読み上げの文、notice は詳細のいちばん上に出す文（なければ出さない）、before は登録の前の平均
type Saved = { mixId: number; text: string; notice: string | null; before: Averages[] };

const isAverages = (item: unknown): item is Averages =>
  isRecord(item) && typeof item.curing === "number" && typeof item.age === "number" && isRecord(item.values);

// 残して、配合マスタを開き直す
function reloadWith(saved: Saved) {
  try {
    window.sessionStorage.setItem(SAVED_KEY, JSON.stringify(saved));
    window.sessionStorage.setItem(SCREEN_KEY, "mix-list");
  } catch {
    // 残せなければ、知らせなしで読み直す
  }
  window.location.reload();
}

// 残した知らせを取り出す（1 回だけ）
function takeSaved(): Saved | null {
  try {
    const saved: unknown = JSON.parse(window.sessionStorage.getItem(SAVED_KEY) ?? "null");
    window.sessionStorage.removeItem(SAVED_KEY);
    if (!isRecord(saved) || typeof saved.mixId !== "number" || typeof saved.text !== "string" || !Array.isArray(saved.before)) return null;
    return { mixId: saved.mixId, text: saved.text, notice: typeof saved.notice === "string" ? saved.notice : null, before: saved.before.filter(isAverages) };
  } catch {
    return null;
  }
}

function averagesOf(results: Result[], mixId: number, curing: number, age: number): Averages {
  const found = results.find((result) => result.mix.id === mixId && result.curing.id === curing && result.age === age);
  return { curing, age, values: { strength: found?.strength ?? null, gravity: found?.gravity ?? null, conductivity: found?.conductivity ?? null } };
}

// 平均の前と後の表
function createCompare(from: Averages, to: Averages, fromLabel: string, toLabel: string) {
  const table = createElement("table", "detail-table measure-compare");
  const curing = required(CURINGS.get(from.curing), `養生 ${from.curing}`);
  const rowOf = (key: MeasureKey, label: string) => [label, formatValue(from.values[key], key), formatValue(to.values[key], key)];
  fillTable(
    table,
    [{ label: `${curingLabel(curing)} ${from.age} 日の平均` }, { label: fromLabel, className: "num" }, { label: toLabel, className: "num" }],
    [rowOf("strength", STRENGTH_LABEL), rowOf("gravity", GRAVITY_LABEL), rowOf("conductivity", conductivityLabel())],
  );
  return table;
}

// 詳細のいちばん上の知らせ（登録の前と、今の平均。予測に入れる入口）
function createSavedNotice({ mixId, notice, before }: Saved): HTMLElement[] {
  if (!notice) return [];
  const box = createElement("div", "measure-saved");
  box.append(
    createElement("p", "card-main", notice),
    ...before.map((item) => createCompare(item, averagesOf(RESULTS, mixId, item.curing, item.age), "登録の前", "今")),
    ...createModelNext(required(MIXES.get(mixId), `配合 ${mixId}`)),
  );
  return [box];
}

/* ---------- 配合 ---------- */

const toRecipe = (material: Material, ratio: number, unitKg: number | null): RecipeMaterial => ({
  id: material.id, name: material.name, category: material.category, gravity: material.specific_gravity, ratio, unitKg,
});
const materialOf = (id: number) => required(MATERIALS.get(id), `材料 ${id}`);

// 1 m³ の量の元になる記録: 体積と吸水分がそろった、いちばん新しい練混ぜ（DB のビュー mix_unit_amounts と同じ選び方）
const sourceBatchOf = (mixId: number, except?: number) =>
  DB.batches
    .filter((batch) => batch.mix_id === mixId && batch.id !== except && batch.fresh_volume_l !== null && batch.absorbed_water_kg !== null)
    .sort((a, b) => b.mixed_on.localeCompare(a.mixed_on) || b.batch_no - a.batch_no)[0];

const absorbedPerM3 = (batch: Batch | undefined) => (batch ? (Number(batch.absorbed_water_kg) * 1000) / Number(batch.fresh_volume_l) : 0);

// 登録済みの配合の材料。1 m³ の水は、有効水量に、前の記録の吸水分を足した、量る水
function recipeOfMix(mix: Mix) {
  const absorbed = absorbedPerM3(sourceBatchOf(mix.id));
  return [...recipeOf(mix.id)]
    .sort((a, b) => byColumnOrder(a.material, b.material))
    .map(({ material, ratio }) => {
      const unitKg = unitAmountOf(mix.id, material.id);
      return toRecipe(material, ratio, unitKg !== null && material.category === "水" ? unitKg + absorbed : unitKg);
    });
}

// 新しい配合の名前の初めの値。同じ名前の配合があれば、水セメント比も入れて見分けられるようにする
function newMixName(light: Material, { ratio, water_cement_pct: waterCement }: TurnNewMix) {
  const kind = lightKindOf(light);
  const nameOf = (more: string) => `${kind}コンクリート（${LIGHT_SYMBOLS[kind] ?? kind}:C=${ratio}:1${more}）`;
  return [...MIXES.values()].some((mix) => mix.name === nameOf("")) ? nameOf(`・水セメント比 ${waterCement}%`) : nameOf("");
}

/* ---------- 入力 ---------- */

type FormTarget = {
  title: string;
  recipe: RecipeMaterial[];
  volume: number;
  airTarget: number;
  // 登録済みの配合か、新しい配合のどちらか
  mix?: Mix;
  newMix?: MeasureNewMix;
};

// 誤りを出す行（row の終わりに文を足す）と、印を付ける欄
type Control = { row: HTMLElement; inputs: HTMLElement[] };

type TestBlock = {
  root: HTMLElement;
  choices: HTMLElement;
  curing: number;
  age: number;
  strengths: HTMLInputElement[];
  gravity: HTMLInputElement;
  conductivity: HTMLInputElement;
};

function openForm({ title, recipe, volume: firstVolume, airTarget, mix, newMix }: FormTarget) {
  const back: DetailTarget | null = mix ? { type: "mix", id: mix.id } : null;
  // 押し直しても二重に登録しないための番号。開いたときに 1 回だけ作る
  const entryId = crypto.randomUUID();
  const today = todayInJapan();
  const light = recipe.find(isLight);
  const lightKind = light ? lightKindOf(materialOf(light.id)) : "";
  const tests: TestBlock[] = [];
  let blocks = 0;

  /* 供試体の測定 */

  const testList = createElement("div");
  const moreTests = createElement("p", "measure-more");
  moreTests.append(createButton("別の養生・材齢も入れる", "chat-follow", () => addTest().root.scrollIntoView({ block: "nearest" })));

  // まだ使っていない組（水中 28 日が先）
  function unusedPair() {
    const pairs = CURING_IDS.flatMap((curing) => [...AGES].reverse().map((age) => ({ curing, age })));
    return required(pairs.find(({ curing, age }) => !tests.some((test) => test.curing === curing && test.age === age)), "まだ使っていない養生と材齢");
  }

  function addTest() {
    const order = (blocks += 1);
    const id = (name: string) => `measure-${name}-${order}`;
    const { curing, age } = unusedPair();
    const root = createElement("div", "measure-test");
    const strengths = Array.from({ length: MAX_STRENGTHS }, (_, index) => createInput(id(`strength-${index + 1}`), "", `圧縮強度 ${index + 1} 本目`));
    const three = createElement("div", "measure-three");
    three.append(...strengths);
    const choices = createRow(
      "材齢",
      createChoice("材齢", AGES.map((value) => ({ value, label: `${value} 日` })), age, (value) => {
        test.age = value;
        settleProblem(choices);
        update();
      }),
    );
    const test: TestBlock = { root, choices, curing, age, strengths, gravity: createInput(id("gravity")), conductivity: createInput(id("conductivity")) };
    root.append(
      createRow(
        "養生",
        createChoice("養生", CURING_IDS.map((value) => ({ value, label: curingLabel(required(CURINGS.get(value), `養生 ${value}`)) })), curing, (value) => {
          test.curing = value;
          settleProblem(choices);
        }),
      ),
      choices,
      createRow(STRENGTH_LABEL, three, { id: id("strength-1") }),
      createRow(GRAVITY_LABEL, test.gravity, { id: id("gravity") }),
      createRow(conductivityLabel(), test.conductivity, { id: id("conductivity") }),
    );
    if (tests.length) {
      const remove = createElement("p", "measure-more");
      remove.append(
        createButton("この組を外す", "chat-follow", () => {
          tests.splice(tests.indexOf(test), 1);
          root.remove();
          if (root.querySelector(".measure-error")) showCount();
          update();
          moreTests.querySelector("button")?.focus();
        }),
      );
      root.append(remove);
    }
    tests.push(test);
    testList.append(root);
    update();
    return test;
  }

  /* 練混ぜ */

  const date = createElement("input");
  date.type = "date";
  date.id = "measure-mixed-on";
  date.min = FIRST_DAY;
  const volume = createInput("measure-volume", String(firstVolume));
  const slump = createInput("measure-slump");
  const air = createInput("measure-air");
  air.placeholder = `目標 ${airTarget}`;
  const amounts = recipe.map((material, index) =>
    createInput(`measure-amount-${index}`, defaultAmount(material, recipe, firstVolume), `${materialLabel(materialOf(material.id))}の量`),
  );
  // 手で直した欄は、日付や体積を変えても、そのままにする
  const edited = new Set<HTMLInputElement>();

  const fresh = createElement("div", "measure-control measure-fixed");
  const freshRow = createElement("div", "measure-row");
  freshRow.append(createElement("span", "measure-label", "生比重 (−)"), fresh);

  // 新しい配合は、量った水だけを、練混ぜの欄で入れる（配合からは決まらないため）
  const waterIndex = newMix ? recipe.findIndex(isWater) : -1;
  const water = amounts[waterIndex];
  const waterNote = createElement("p", "note");
  if (water) {
    water.id = "measure-water";
    water.removeAttribute("aria-label");
  }

  const amountNote = createElement("p", "note");
  const amountRows = recipe.flatMap((material, index) => {
    const input = required(amounts[index], "量の欄");
    if (input === water) return [];
    const cell = createElement("span", "measure-amount");
    cell.append(input, createElement("span", "", weighedUnitOf(material, recipe)));
    return [[materialLabel(materialOf(material.id)), cell]];
  });
  const amountTable = createElement("details", "table-view");
  amountTable.append(
    createElement("summary", "", "量った量を見る・直す"),
    createDetailTable([{ label: "材料", className: "wrap-cell" }, { label: "量った量", className: "num" }], amountRows),
    amountNote,
  );

  const mixing = createSection(
    "練混ぜ",
    createRow("練った日", date, { id: date.id }),
    createRow("練り上がりの体積 (L)", volume, { id: volume.id }),
    ...(water ? [createRow("量った水 (kg)", water, { id: water.id }), waterNote] : []),
    createRow("スランプ (cm)", slump, { id: slump.id, optional: true }),
    createRow("空気量 (%)", air, { id: air.id, optional: true }),
    freshRow,
    createElement("p", "note", "生比重は、量った量の合計と体積から計算します。"),
    amountTable,
  );

  /* 新しい配合 */

  const name = createInput("measure-name", newMix?.name ?? "");
  name.inputMode = "text";
  name.maxLength = 100;

  function newMixSection(value: MeasureNewMix) {
    const nameRow = createRow("配合の名前", name, { id: name.id });
    nameRow.classList.add("measure-row--wide");
    const facts = createFacts([
      ["軽量骨材", materialLabel(materialOf(value.aggregate_id))],
      ["セメント", materialLabel(materialOf(value.cement_id))],
      ["水セメント比", `${value.water_cement_pct}%`],
      ["目標空気量", `${value.air_content_pct}%`],
    ]);
    facts.classList.add("measure-facts");
    const section = createSection("新しい配合", nameRow, facts);
    section.classList.add("measure-first");
    return section;
  }

  /* 読み取りと計算 */

  // 本文と、項目の場所ごとの欄
  function read() {
    const controls = new Map<string, Control>();
    const at = (path: string, ...inputs: HTMLElement[]) => {
      const holder = required(inputs[0], "欄");
      controls.set(path, { row: required(holder.closest<HTMLElement>(".measure-row, td"), "欄の行"), inputs });
    };
    const body: MeasureBody = {
      entry_id: entryId,
      ...(mix ? { mix_id: mix.id } : {}),
      ...(newMix ? { new_mix: { ...newMix, name: name.value.trim() } } : {}),
      batch: {
        mixed_on: date.value,
        fresh_volume_l: parseEntered(volume.value),
        amounts: recipe.map((material, index) => ({ material_id: material.id, amount: parseEntered(required(amounts[index], "量の欄").value) })),
        // 空欄の任意の項目は、本文に入れない
        ...(slump.value.trim() ? { slump_cm: parseEntered(slump.value) } : {}),
        ...(air.value.trim() ? { air_content_pct: parseEntered(air.value) } : {}),
      },
      tests: tests.map((test) => ({
        curing_id: test.curing,
        age_days: test.age,
        strengths: test.strengths.filter((input) => input.value.trim()).map((input) => parseEntered(input.value)),
        dry_gravity: parseEntered(test.gravity.value),
        conductivity: parseEntered(test.conductivity.value),
      })),
    };
    if (newMix) at("new_mix.name", name);
    at("batch.mixed_on", date);
    at("batch.fresh_volume_l", volume);
    at("batch.slump_cm", slump);
    at("batch.air_content_pct", air);
    amounts.forEach((input, index) => at(`batch.amounts[${index}].amount`, input));
    tests.forEach((test, index) => {
      const path = `tests[${index}]`;
      controls.set(`${path}.age_days`, { row: test.choices, inputs: [] });
      at(`${path}.strengths`, ...test.strengths);
      test.strengths.filter((input) => input.value.trim()).forEach((input, order) => at(`${path}.strengths[${order}]`, input));
      at(`${path}.dry_gravity`, test.gravity);
      at(`${path}.conductivity`, test.conductivity);
    });
    return { body, controls };
  }

  // 日付と量の初めの値・生比重・注の数字を、いまの入力に合わせる
  function update() {
    moreTests.hidden = tests.length >= MAX_TESTS;
    date.max = daysBefore(today, Math.max(...tests.map((test) => test.age)));
    if (!edited.has(date)) date.value = date.max;
    const litres = parseEntered(volume.value);
    if (litres !== null && litres > 0) {
      recipe.forEach((material, index) => {
        const input = required(amounts[index], "量の欄");
        if (!edited.has(input)) input.value = defaultAmount(material, recipe, litres);
      });
    }
    const { batch } = read().body;
    const value = freshGravityOf(batch, recipe);
    fresh.textContent = value === null ? "—" : plain(value);
    amountNote.textContent =
      `この配合の ${litres !== null && litres > 0 ? plain(litres) : "—"} L 分です。体積を変えると、量も変わります。` +
      (lightKind && !newMix ? `水には、${lightKind}が吸う分を含みます。` : "");
    if (newMix) {
      const cement = recipe.findIndex((material) => material.category === "セメント");
      const effective = effectiveWaterOf(batch.amounts[cement]?.amount ?? null, recipe);
      waterNote.textContent =
        (effective === null ? "" : `水セメント比 ${newMix.water_cement_pct}% の水は ${kgText(effective)} です。`) +
        `${lightKind}が吸う分も足した、量った水の量を入れます。`;
    }
  }

  /* 誤り */

  function clearProblem(row: Element) {
    row.querySelector(".measure-error")?.remove();
    row.querySelectorAll("[aria-invalid]").forEach((input) => {
      input.removeAttribute("aria-invalid");
      input.removeAttribute("aria-describedby");
    });
  }

  // 下の帯に、直す所の数を出す（0 なら消す）
  function showCount() {
    const count = form.querySelectorAll(".measure-error").length;
    message.replaceChildren(...(count ? [createElement("p", "measure-count", `${count} か所を直してください。`)] : []));
  }

  // 直した欄の誤りを消して、下の帯の数も合わせる
  function settleProblem(row: Element) {
    if (!row.querySelector(".measure-error")) return;
    clearProblem(row);
    showCount();
  }

  // 誤りを欄の下に出す。誤りがあれば true。欄のない項目（画面では起きないはずの、API からの誤り）は、下の帯に出す
  function showProblems(problems: Problems) {
    const { controls } = read();
    const paths = Object.keys(problems);
    form.querySelectorAll(".measure-row, td").forEach(clearProblem);
    message.replaceChildren();
    if (!paths.length) return false;
    const others: string[] = [];
    paths.forEach((path) => {
      const text = problems[path] ?? "";
      const control = controls.get(path);
      if (!control) {
        others.push(text);
        return;
      }
      control.inputs.forEach((input) => input.setAttribute("aria-invalid", "true"));
      // 圧縮強度は 3 つの欄で 1 行なので、文は最初の 1 つだけ
      if (control.row.querySelector(".measure-error")) return;
      const error = createElement("p", "measure-error", text);
      error.id = `measure-error-${path.replace(/[^\w]+/g, "-")}`;
      control.inputs.forEach((input) => input.setAttribute("aria-describedby", error.id));
      control.row.append(error);
    });
    if (amountTable.querySelector(".measure-error")) amountTable.open = true;
    if (others.length) message.append(createElement("p", "measure-count", others.join("")));
    else showCount();
    form.querySelector<HTMLElement>("[aria-invalid]")?.focus();
    return true;
  }

  /* 送る */

  // 登録されたか分からないまま失敗した（応答が届かない・サーバーの誤り）ときに、送った本文
  const unsure: string[] = [];

  async function send() {
    const { body } = read();
    if (showProblems(problemsOf(body, recipe, todayInJapan()))) return;
    setBusy(true);
    const answer = await callApi("POST", "/api/measurements", body);
    const { status } = answer;
    // 押し直しで、もう登録されていた分も、登録できたとして開き直す
    const already = status === 409 && answer.body.code === "already_registered";
    // 前に押したときの値で登録されていて、そのあとに直した値は入っていないかもしれない
    const edited = already && unsure.some((sent) => sent !== JSON.stringify(body));
    if (status === 201 || already) {
      const mixId = typeof answer.body.mix_id === "number" ? answer.body.mix_id : (mix?.id ?? 0);
      const text = newMix ? "新しい配合と測定値を登録しました。" : "測定値を登録しました。";
      const before = mix ? body.tests.map((test) => averagesOf(RESULTS, mix.id, test.curing_id, test.age_days)) : [];
      const notice = edited ? "前に押したときの値で、もう登録されています。直した値と違うときは、この記録を取り消して、登録し直してください。" : text;
      reloadWith({ mixId, text: notice, notice, before });
      return;
    }
    if (status === 0 || status >= 500) unsure.push(JSON.stringify(body));
    setBusy(false);
    const { fields } = answer.body;
    if (status === 400 && isRecord(fields) && showProblems(Object.fromEntries(Object.entries(fields).map(([path, text]) => [path, String(text)])))) return;
    message.replaceChildren(
      createFailure(answer, { retry: "登録できませんでした。入力は残っています。もう一度「登録する」を押してください。", kept: "入力は残っています。" }),
    );
  }

  const { foot, message, setBusy } = createFoot(
    createButton("やめる", "chip", () => closeForm(back)),
    createButton("登録する", "chip chip--primary", () => void send()),
  );
  const testSection = createSection("供試体の測定", testList, createElement("p", "note", `圧縮強度は ${MAX_STRENGTHS} 本まで。1 本だけでも登録できます。`), moreTests);
  const fiction = createElement("p", "note measure-fiction", "架空の値を入れます。実際の測定値は入れません。");
  if (!newMix) testSection.classList.add("measure-first");
  const form = createElement("div");
  form.append(newMix ? newMixSection(newMix) : createElement("p", "card-main", mix?.name), fiction, testSection, mixing);
  form.addEventListener("input", (event) => {
    if (!(event.target instanceof HTMLInputElement)) return;
    if (event.target === date || amounts.includes(event.target)) edited.add(event.target);
    const row = event.target.closest(".measure-row, td");
    if (row) settleProblem(row);
    update();
  });
  addTest();
  showDetail(back, { title, parts: [form], foot, form: true });
}

const openMixForm = (mix: Mix) =>
  openForm({ title: "測定値を登録", recipe: recipeOfMix(mix), volume: sourceBatchOf(mix.id)?.fresh_volume_l ?? DEFAULT_VOLUME, airTarget: mix.air_content_pct, mix });

function openNewMixForm(value: TurnNewMix) {
  const { aggregate_id, cement_id, ratio, water_cement_pct, air_content_pct } = value;
  openForm({
    title: "新しい配合の測定値を登録",
    // 量った水は、配合からは決まらない（軽量骨材が吸う分が分からない）ので、初めの値を入れない
    recipe: value.materials.map((row) => {
      const material = materialOf(row.material_id);
      return toRecipe(material, row.ratio, material.category === "水" ? null : row.unit_kg_per_m3);
    }),
    volume: DEFAULT_VOLUME,
    airTarget: air_content_pct,
    newMix: { name: newMixName(materialOf(aggregate_id), value), aggregate_id, cement_id, ratio, water_cement_pct, air_content_pct },
  });
}

/* ---------- 取り消し ---------- */

// 記録から出した、1 m³ の量の表示（水は有効水量）
function shownAmounts(batch: Batch) {
  return DB.batch_materials
    .filter((row) => row.batch_id === batch.id)
    .map((row) => {
      const material = materialOf(row.material_id);
      const perM3 = (Number(row.mass_kg) * 1000) / Number(batch.fresh_volume_l) - (material.category === "水" ? absorbedPerM3(batch) : 0);
      return `${material.id}:${formatAmount(amountFromKg(perM3, material, amountUnitOf(material, batch.mix_id)), material, batch.mix_id)}`;
    })
    .sort()
    .join();
}

function openCancel(mix: Mix, batch: Batch) {
  const own = MEASUREMENTS.filter((row) => SPECIMENS.get(row.specimen_id)?.batch_id === batch.id);
  const pairs = buildResults(own).map((result) => ({ curing: result.curing.id, age: result.age }));
  const rest = buildResults(MEASUREMENTS.filter((row) => !own.includes(row)));
  // 最後の記録なら、配合も消える（画面から登録した記録だけが残るのは、画面から登録した配合）
  const isLast = !DB.batches.some((item) => item.mix_id === mix.id && item.id !== batch.id);
  const before = sourceBatchOf(mix.id);
  const after = sourceBatchOf(mix.id, batch.id);
  const unitsChange = before && after && before.id === batch.id && shownAmounts(before) !== shownAmounts(after);

  const { foot, message, setBusy } = createFoot(
    createButton("やめる", "chip", () => openDetail("mix", mix.id)),
    createButton("取り消す", "chip measure-danger", async () => {
      message.replaceChildren();
      setBusy(true);
      const answer = await callApi("DELETE", `/api/measurements/${batch.id}`);
      if (answer.status === 204) {
        const text = isLast ? "記録と配合を取り消しました。" : "記録を取り消しました。";
        reloadWith({ mixId: mix.id, text, notice: text, before: [] });
        return;
      }
      setBusy(false);
      message.replaceChildren(createFailure(answer, { retry: "取り消せませんでした。もう一度「取り消す」を押してください。" }));
    }),
  );
  showDetail(
    { type: "mix", id: mix.id },
    {
      title: "記録の取り消し",
      parts: [
        createElement("p", "card-main", mix.name),
        createElement(
          "p",
          "detail-text measure-ask",
          `${batch.batch_no} 回目（${formatDate(batch.mixed_on)}）の記録を消します。${isLast ? "この配合も、一覧から消えます。" : ""}元には戻せません。`,
        ),
        ...pairs.map(({ curing, age }) =>
          createCompare(averagesOf(RESULTS, mix.id, curing, age), averagesOf(rest, mix.id, curing, age), "今", "取り消したあと"),
        ),
        ...(isLast
          ? []
          : [
              createElement(
                "p",
                "note",
                unitsChange ? `1 m³ の量は、${after.batch_no} 回目の記録の値に戻ります。` : "ほかの養生・材齢の平均と、1 m³ の量は変わりません。",
              ),
            ]),
      ],
      foot,
    },
  );
}

/* ---------- 入口（許可した人だけ） ---------- */

// 配合の詳細の、いちばん上の表の下
function createEntryButton(mix: Mix): HTMLElement[] {
  if (!DB.can_register) return [];
  const entry = createElement("p", "measure-entry");
  entry.append(createButton("測定値を登録", "chip", () => openMixForm(mix)));
  if (canPredict(mix)) {
    entry.classList.add("model-entry");
    entry.append(createModelLink(mix));
  }
  return [entry];
}

// 練混ぜの記録の下。取り消せるのは、画面から登録した記録だけ
function createCancelButton(mix: Mix, batch: Batch): HTMLElement[] {
  if (!DB.can_register || !batch.registered) return [];
  const cancel = createElement("p", "measure-more");
  cancel.append(createButton("この記録を取り消す", "chat-follow", () => openCancel(mix, batch)));
  return [cancel];
}

// 予測の回答の下。古い履歴の回答には、登録の値（new_mix）がない
function createNewMixLink(value: TurnNewMix | null | undefined): HTMLElement[] {
  if (!DB.can_register || !value || !value.materials.every((row) => MATERIALS.has(row.material_id))) return [];
  const link = createElement("div", "measure-follow");
  link.append(
    createButton("この配合で測定値を登録", "chat-follow", () => {
      if (!returnToForm()) openNewMixForm(value);
    }),
  );
  return [link];
}

export type { Saved };
export { callApi, createButton, createFailure, createFoot, createEntryButton, createCancelButton, createNewMixLink, createSavedNotice, takeSaved };
