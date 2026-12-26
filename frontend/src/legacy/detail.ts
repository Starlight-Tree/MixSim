/* 詳細の小窓（材料・配合） */

import "./insulation.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import { DB } from "./data.ts";
import {
  CONDUCTIVITY_UNIT, CONDUCTIVITY_TEMPERATURE, CONDUCTIVITY_HEADING, MATERIALS, MIXES, PROPERTIES, METHODS, SPEC_ITEMS,
  companyName, materialLabel, mixTypeName, curingLabel, recipeOf, usedMixesOf, differenceOf, kgPriceOf, packagesOf,
  priceOptions, chosenPackage, costOf, formatValue, formatYen, formatKgPrice, createSvg, fillTable,
  markSelectedRow, createMixName, formatDensity, byColumnOrder, amountUnitOf, batchAmountOf, formatAmount, packageText,
  priceText, switchView, MEASURES, RESULTS, state, statusLine, tabPanel,
} from "./script.ts";
import { slumpText } from "./wide-table.ts";
import { createCancelButton, createEntryButton, createSavedNotice, takeSaved } from "./measure.ts";
import type { Saved } from "./measure.ts";
import { createElement, find, isInside, required } from "./dom.ts";
import type { Cell, DetailTarget, Grading, Material, MaterialPackage, Mix } from "./types.ts";

const detailDialog = find<HTMLDialogElement>("#detail");
const detailBody = find<HTMLElement>("#detail-body");
const detailTitle = find<HTMLElement>("#detail-title");
const detailToggle = find<HTMLElement>("#detail-toggle");

const GRADING_LABELS = [0.15, 0.3, 0.6, 1.2, 2.5, 5, 10, 20, 40];
const GRADING_HEIGHT = 200;

// 小窓に出す表の列
type DetailColumn = { label: string; className?: string };

function createSection(title: string, ...children: Node[]) {
  const section = createElement("section", "detail-section");
  section.append(createElement("h3", "", title), ...children);
  return section;
}

function createFacts(pairs: [string, Cell][]) {
  const list = createElement("dl", "facts");
  pairs.forEach(([label, value]) => {
    const row = createElement("div");
    const term = createElement("dt", "", label);
    const data = createElement("dd");
    data.append(value);
    row.append(term, data);
    list.append(row);
  });
  return list;
}

function createDetailTable(columns: DetailColumn[], rows: Cell[][]) {
  const wrap = createElement("div", "table-scroll");
  const table = createElement("table", "detail-table");
  fillTable(table, columns, rows);
  wrap.append(table);
  return wrap;
}

const formatDate = (text: string) => {
  const [year, month, day] = text.split("-").map(Number);
  return `${year}年${month}月${day}日`;
};

/* ---------- 材料 ---------- */

// 絶乾比重を別に持つ材料は、比重が表乾の値
function gravityNote(material: Material) {
  const hasDryValue = DB.material_specs.some(
    (row) => row.material_id === material.id && required(SPEC_ITEMS.get(row.spec_item_id), "材料の項目").name === "絶乾比重",
  );
  return hasDryValue ? "表乾の値" : "";
}

// 粒度曲線（横軸は対数）。rows は 1 行以上で、ふるいの寸法の小さい順
function createGradingChart(material: Material, rows: Grading[]) {
  const width = 340;
  const margin = { top: 10, right: 12, bottom: 38, left: 34 };
  const plotWidth = width - margin.left - margin.right;
  const plotHeight = GRADING_HEIGHT - margin.top - margin.bottom;
  const smallest = required(rows[0], "粒度の行").sieve_mm;
  const largest = required(rows.at(-1), "粒度の行").sieve_mm;
  const low = Math.log(smallest);
  const high = Math.log(largest);
  const x = (value: number) => margin.left + (plotWidth * (Math.log(value) - low)) / (high - low);
  const y = (value: number) => margin.top + plotHeight * (1 - value / 100);

  const svg = createSvg("svg", {
    viewBox: `0 0 ${width} ${GRADING_HEIGHT}`,
    role: "img",
    "aria-label": `${material.name}の粒度曲線。値は下の表にもあります。`,
  });
  [0, 25, 50, 75, 100].forEach((tick) => {
    svg.append(
      createSvg("line", { class: tick === 0 ? "axis" : "grid", x1: margin.left, x2: width - margin.right, y1: y(tick), y2: y(tick) }),
      createSvg("text", { x: margin.left - 6, y: y(tick) + 4, "text-anchor": "end" }, String(tick)),
    );
  });
  GRADING_LABELS.filter((size) => size >= smallest && size <= largest).forEach((size) => {
    svg.append(createSvg("text", { x: x(size), y: margin.top + plotHeight + 16, "text-anchor": "middle" }, String(size)));
  });
  svg.append(
    createSvg("text", { x: margin.left + plotWidth / 2, y: GRADING_HEIGHT - 4, "text-anchor": "middle" }, "ふるいの寸法（mm）"),
    createSvg("polyline", {
      class: "grading-line",
      points: rows.map((row) => `${x(row.sieve_mm)},${y(row.passing_pct)}`).join(" "),
    }),
    ...rows.map((row) => createSvg("circle", { class: "grading-dot", cx: x(row.sieve_mm), cy: y(row.passing_pct), r: 3 })),
  );
  const wrap = createElement("div", "grading-chart");
  wrap.append(svg);
  return wrap;
}

function createGradingSection(material: Material) {
  const rows = DB.material_gradings
    .filter((row) => row.material_id === material.id)
    .sort((a, b) => a.sieve_mm - b.sieve_mm);
  if (!rows.length) return null;
  const summary = required(
    DB.material_grading_summary.find((row) => row.material_id === material.id),
    "粒度の概要",
  );
  const table = createElement("details", "table-view");
  table.append(
    createElement("summary", "", "通過率を表で見る"),
    createDetailTable(
      [{ label: "ふるい（mm）" }, { label: "通過率（%）", className: "num" }],
      [...rows].reverse().map((row) => [String(row.sieve_mm), String(row.passing_pct)]),
    ),
  );
  return createSection(
    "粒度（質量の通過率 %）",
    createFacts([
      ["最大寸法", summary.max_size_mm === null ? "—" : `${summary.max_size_mm} mm`],
      ["粗粒率", summary.fineness_modulus === null ? "—" : summary.fineness_modulus.toFixed(2)],
    ]),
    createGradingChart(material, rows),
    table,
  );
}

function createPackageSection(material: Material) {
  const packages = packagesOf(material.id);
  if (!packages.length) return createSection("荷姿と単価", createElement("p", "note", "単価の登録はありません。"));
  const list = createElement("ul", "card-list");
  packages.forEach((row) => {
    const item = createElement("li");
    const kg = kgPriceOf(row.id);
    item.append(
      createElement("span", "card-main", `${packageText(row)}　${priceText(row)}`),
      createElement("span", "card-sub", `${kg === null ? "kg 単価は出せません" : `${formatKgPrice(kg)} 円/kg`}（税抜）`),
      createElement("span", "card-sub", `仕入先 ${companyName(row.supplier_id)}・${formatDate(row.price_date)}時点`),
    );
    list.append(item);
  });
  return createSection("荷姿と単価", list);
}

// 画像のない材料に出す共通のモック
const MOCK_IMAGE = "images/mock.svg";

type Thumbnail = { src: string; alt: string; caption: string };

const imagesOf = (material: Material): Thumbnail[] => {
  const registered = DB.material_images.filter((row) => row.material_id === material.id);
  if (!registered.length) {
    return [{ src: MOCK_IMAGE, alt: `${material.name}の画像（モック）`, caption: "モック画像です。実物の写真ではありません。" }];
  }
  return registered.map((row) => ({
    src: row.file_path,
    alt: row.caption,
    caption: `${row.kind}: ${row.caption}（${row.is_illustration ? "イメージ・" : ""}${row.credit}）`,
  }));
};

// 押すと拡大し、もう一度押すと戻る
function createThumbnail({ src, alt, caption }: Thumbnail) {
  const figure = createElement("figure", "thumb");
  const button = createElement("button", "thumb__button");
  button.type = "button";
  button.setAttribute("aria-expanded", "false");
  button.title = "拡大";
  const image = createElement("img");
  image.alt = alt;
  image.width = 72;
  image.height = 72;
  image.addEventListener("error", () => figure.remove());
  image.src = src;
  button.append(image);
  button.addEventListener("click", () => {
    const large = figure.classList.toggle("is-large");
    button.setAttribute("aria-expanded", String(large));
    button.title = large ? "元に戻す" : "拡大";
    if (large) detailBody.scrollTop = 0;
  });
  figure.append(button, createElement("figcaption", "", caption));
  return figure;
}

function createMaterialTop(material: Material, facts: HTMLElement) {
  const top = createElement("div", "detail-top");
  const list = createElement("div", "thumb-list");
  list.append(...imagesOf(material).map(createThumbnail));
  top.append(facts, list);
  return top;
}

function createUsageSection(material: Material) {
  const used = usedMixesOf(material);
  if (!used.length) return createSection("使っている配合", createElement("p", "note", "まだありません。"));
  const list = createElement("div", "chips");
  used.forEach((mix) => {
    const button = createElement("button", "chip");
    button.type = "button";
    button.append(createMixName(mix));
    // 配合マスタへ移って詳細を開く
    button.addEventListener("click", () => {
      switchView(() => (state.section = "mixes"), "配合マスタを表示しています。");
      openDetail("mix", mix.id);
    });
    list.append(button);
  });
  return createSection("使っている配合", list);
}

// 小窓の中身。parts は上から順に並べる。foot は、下に固定する帯。form は測定値の入力（外側を押しても、別の行を押しても、閉じない）。tall は、画面の下まで伸ばす
type DetailContent = { title: string; parts: HTMLElement[]; foot?: HTMLElement; form?: boolean; tall?: boolean };

function buildMaterialDetail(id: number): DetailContent {
  const material: Material = required(MATERIALS.get(id), `材料 ${id}`);
  const note = gravityNote(material);
  const specs = DB.material_specs
    .filter((row) => row.material_id === id)
    .sort((a, b) => a.spec_item_id - b.spec_item_id);
  const facts = createFacts([
    ["種類", material.category],
    ["製造会社", companyName(material.manufacturer_id)],
    ["比重（水=1）", material.specific_gravity === null ? "—" : `${formatDensity(material.specific_gravity)}${note ? `（${note}）` : ""}`],
    ["単位容積質量", material.bulk_density_kg_per_l === null ? "—" : `${formatDensity(material.bulk_density_kg_per_l)} kg/L`],
  ]);
  const parts = [
    createMaterialTop(material, facts),
    material.description ? createSection("特徴", createElement("p", "detail-text", material.description)) : null,
    specs.length
      ? createSection(
          "材料の項目",
          createDetailTable(
            [{ label: "項目" }, { label: "値", className: "num" }],
            specs.map((row) => {
              const item = required(SPEC_ITEMS.get(row.spec_item_id), "材料の項目");
              // 比重は材料の比重と同じ桁
              const value =
                item.unit === "水=1" ? row.value.toFixed(2) : `${row.value.toLocaleString("ja-JP")} ${item.unit}`;
              return [item.name, value];
            }),
          ),
        )
      : null,
    createGradingSection(material),
    createPackageSection(material),
    createUsageSection(material),
  ];
  return { title: material.name, parts: parts.filter((part) => part !== null) };
}

/* ---------- 配合 ---------- */

// 元の配合と比率が違う材料（script.ts の differenceOf）。片方にしかない側は null
type Difference = { material: Material; from: number | null; to: number | null };
type RecipeRow = { material: Material; ratio: number | null };

function createRecipeSection(mix: Mix) {
  const base: Mix | null = mix.base_mix_id === null ? null : required(MIXES.get(mix.base_mix_id), `元の配合 ${mix.base_mix_id}`);
  const differences: Difference[] = differenceOf(mix);
  const changed = new Map(differences.map((item): [number, Difference] => [item.material.id, item]));
  // 元の配合にだけある材料の行も残す
  const rows: RecipeRow[] = [
    ...recipeOf(mix.id),
    ...[...changed.values()].filter((item) => item.to === null).map((item) => ({ material: item.material, ratio: null })),
  ].sort((a, b) => byColumnOrder(a.material, b.material));
  const columns = [
    { label: "材料", className: "wrap-cell" },
    ...(base ? [{ label: "元の配合", className: "num nowrap" }] : []),
    { label: base ? "この配合" : "比率", className: "num nowrap" },
    { label: "1 m³ の量", className: "num nowrap" },
  ];
  const wrap = createDetailTable(
    columns,
    rows.map(({ material, ratio }) => {
      const amount = batchAmountOf(mix.id, material);
      const difference = changed.get(material.id);
      const baseRatio = base ? (difference ? difference.from : ratio) : null;
      const own = createElement("span", difference ? "is-changed" : "", ratio === null ? "—" : String(ratio));
      return [
        materialLabel(material),
        ...(base ? [baseRatio === null ? "—" : String(baseRatio)] : []),
        own,
        amount === null ? "—" : `${formatAmount(amount, material, mix.id)} ${amountUnitOf(material, mix.id)}`,
      ];
    }),
  );
  const note = createElement(
    "p",
    "note",
    `比率は、セメントを 100 とした質量比です。1 m³ の量は、最新の練混ぜの記録から出した値で、水は有効水量、パーライトとビーズはかさ容積（L）です。断熱コンクリートの AE剤は容積（ml）です。` +
      (base ? `太字は「${base.name}」と違う値です。` : ""),
  );
  return createSection("材料と比率", wrap, note);
}

function createCostSection(mix: Mix) {
  const total = createElement("p", "cost-total");
  const note = createElement("p", "note");
  const update = () => {
    const cost = costOf(mix.id);
    total.textContent = cost.total === null ? "—" : `${formatYen(cost.total)} 円/m³（税抜）`;
    note.textContent =
      `単位量 × kg 単価の合計です。${cost.missing.length ? `次の材料は含みません: ${cost.missing.join("、")}。` : ""}`;
  };
  // 荷姿が複数の材料は、単価を選べる
  const choices = recipeOf(mix.id)
    .filter(({ material }) => priceOptions(material.id).length > 1)
    .map(({ material }) => {
      const label = createElement("label", "choice-field");
      const select = createElement("select");
      priceOptions(material.id).forEach((row: MaterialPackage) => {
        const option = createElement(
          "option",
          "",
          `${packageText(row)}・${companyName(row.supplier_id)}（${formatKgPrice(kgPriceOf(row.id))} 円/kg）`,
        );
        option.value = String(row.id);
        select.append(option);
      });
      select.value = String(required(chosenPackage(material.id), "荷姿").id);
      select.addEventListener("change", () => {
        state.packageChoice[material.id] = Number(select.value);
        update();
      });
      label.append(createElement("span", "", `${materialLabel(material)}の荷姿`), select);
      return label;
    });
  update();
  return createSection("m³単価", total, ...choices, note);
}

function createBatchSection(mix: Mix) {
  const batches = DB.batches.filter((batch) => batch.mix_id === mix.id);
  if (!batches.length) return createSection("練混ぜの記録", createElement("p", "note", "まだありません。"));
  const blocks = batches.map((batch) => {
    const block = createElement("div", "batch");
    const results = DB.batch_results
      .filter((row) => row.batch_id === batch.id)
      .map((row): [string, string] => {
        const property = required(
          PROPERTIES.get(required(METHODS.get(row.test_method_id), "試験方法").property_id),
          "物性",
        );
        const target = property.name === "空気量" ? `（目標 ${mix.air_content_pct}%）` : "";
        const value = property.name === "スランプ" ? slumpText(row.value) : row.value;
        return [property.name, `${value} ${property.unit}${target}`];
      });
    const specimens = DB.specimens.filter((row) => row.batch_id === batch.id);
    const shapes = [...new Set(specimens.map((row) => row.shape))].map(
      (shape) => `${shape} × ${specimens.filter((row) => row.shape === shape).length}`,
    );
    const freshVolume: [string, string][] =
      batch.fresh_volume_l === null ? [] : [["練り上がりの体積", `${batch.fresh_volume_l.toFixed(1)} L`]];
    const weighed = createElement("details", "table-view");
    weighed.append(
      createElement("summary", "", "計量した値を見る"),
      createDetailTable(
        [{ label: "材料", className: "wrap-cell" }, { label: "計量（kg）", className: "num" }, { label: "含水率（%）", className: "num" }],
        DB.batch_materials
          .filter((row) => row.batch_id === batch.id)
          .map((row) => [
            materialLabel(required(MATERIALS.get(row.material_id), `材料 ${row.material_id}`)),
            row.weighed_kg === null ? "—" : row.weighed_kg.toFixed(3),
            row.moisture_pct === null ? "—" : String(row.moisture_pct),
          ]),
      ),
    );
    block.append(
      createElement(
        "p",
        "card-main",
        `${batch.batch_no} 回目・${formatDate(batch.mixed_on)}${batch.room_temperature_c === null ? "" : `・室温 ${batch.room_temperature_c}℃`}`,
      ),
      createFacts([...results, ...freshVolume, ["供試体", shapes.join("、")]]),
      weighed,
      ...createCancelButton(mix, batch),
    );
    return block;
  });
  return createSection("練混ぜの記録", ...blocks);
}

function createPerformanceSection(mix: Mix) {
  const results = RESULTS.filter((result) => result.mix.id === mix.id);
  if (!results.length) return createSection("性能", createElement("p", "note", "測定結果はまだありません。"));
  return createSection(
    "性能（測定値の平均）",
    createDetailTable(
      [
        { label: "養生・材齢" },
        { label: "比重", className: "num" },
        { label: "圧縮（N/mm²）", className: "num" },
        { label: `${CONDUCTIVITY_HEADING}（${CONDUCTIVITY_UNIT}）`, className: "num" },
      ],
      results.map((result) => [
        `${curingLabel(result.curing)} ${result.age} 日`,
        ...MEASURES.map(({ key }) => formatValue(result[key], key)),
      ]),
    ),
    createElement("p", "note", `比重と熱伝導率は絶乾の値です。熱伝導率は平均温度 ${CONDUCTIVITY_TEMPERATURE}℃ の値です。`),
  );
}

function buildMixDetail(id: number): DetailContent {
  const mix: Mix = required(MIXES.get(id), `配合 ${id}`);
  const description: [string, string][] = mix.description ? [["説明", mix.description]] : [];
  return {
    title: mix.name,
    parts: [
      createFacts([
        ["種類", mixTypeName(mix)],
        ["区分", mix.base_mix_id === null ? "基本配合" : `「${required(MIXES.get(mix.base_mix_id), `元の配合 ${mix.base_mix_id}`).name}」を元にした配合`],
        ["状態", mix.status],
        ...description,
      ]),
      ...createEntryButton(mix),
      createRecipeSection(mix),
      createCostSection(mix),
      createBatchSection(mix),
      createPerformanceSection(mix),
    ],
  };
}

/* ---------- 開閉 ---------- */

const DETAIL_BUILDERS = { material: buildMaterialDetail, mix: buildMixDetail };

/* 畳むと見出しの帯だけが残る */
let foldedScrollTop = 0;

const isFolded = () => detailBody.hidden;

// 下に固定する帯（測定値の入力と、取り消しの確認）
let foot: HTMLElement | null = null;
// 測定値の入力中
let isForm = false;

function setFolded(folded: boolean) {
  if (folded === isFolded()) return;
  if (folded) foldedScrollTop = detailBody.scrollTop;
  detailBody.hidden = folded;
  if (foot) foot.hidden = folded;
  detailDialog.classList.toggle("is-folded", folded);
  detailToggle.setAttribute("aria-expanded", String(!folded));
  detailToggle.title = folded ? "開く" : "畳む";
  // 開き直したら、前の位置から
  if (!folded) detailBody.scrollTop = foldedScrollTop;
}

// 一覧は操作できるまま。別の行を押すと中身を入れ替える。入力中は入れ替えず、入力の小窓を見せる
function openDetail(type: DetailTarget["type"], id: number) {
  if (returnToForm()) return;
  showDetail({ type, id }, DETAIL_BUILDERS[type](id));
}

// 測定値の入力中なら、その小窓を見せて true（入れた値を消さないため、ほかの中身に替えない）
function returnToForm() {
  if (!isForm) return false;
  setFolded(false);
  detailTitle.focus({ preventScroll: true });
  return true;
}

// target は、一覧で印を付ける行（新しい配合の入力では null）
function showDetail(target: DetailTarget | null, content: DetailContent) {
  state.detail = target;
  detailTitle.textContent = content.title;
  detailBody.replaceChildren(...content.parts);
  foot?.remove();
  foot = content.foot ?? null;
  if (foot) detailDialog.append(foot);
  isForm = content.form ?? false;
  detailDialog.classList.toggle("is-form", isForm);
  detailDialog.classList.toggle("is-tall", content.tall ?? false);
  if (!detailDialog.open) detailDialog.show();
  setFolded(false);
  detailBody.scrollTop = 0;
  markSelectedRow();
  // 一覧を動かさずに、題へフォーカス
  detailTitle.focus({ preventScroll: true });
}

// 測定値の入力を終える。登録済みの配合なら、その詳細に戻る
function closeForm(target: DetailTarget | null) {
  isForm = false;
  if (target) openDetail(target.type, target.id);
  else closeDetail();
}

// 帯ごと閉じる。入力中は閉じない（画面を切り替えても、入力は残る）
function closeDetail() {
  if (!detailDialog.open || isForm) return;
  state.detail = null;
  detailDialog.close();
  detailBody.replaceChildren();
  foot?.remove();
  foot = null;
  markSelectedRow();
}

// 測定値を登録した（取り消した）あとの読み直しで、その配合の詳細を、知らせつきで開く。知らせは 1 回だけ
function openSavedDetail() {
  const saved: Saved | null = takeSaved();
  if (!saved) return;
  if (MIXES.has(saved.mixId)) {
    openDetail("mix", saved.mixId);
    detailBody.prepend(...createSavedNotice(saved));
  }
  statusLine.textContent = saved.text;
}

// 見出しの行は全体で開閉（文字の選択中は除く）
find(".detail-head", detailDialog).addEventListener("click", (event) => {
  const onToggle = event.target instanceof Element && event.target.closest("#detail-toggle");
  if (!onToggle && String(window.getSelection())) return;
  setFolded(!isFolded());
});

// 外側を押したら閉じる（中で押し始めた操作と、畳んだ帯は除く）。行を押すと、閉じた直後の click で開き直す
let pressedOutside = false;
document.addEventListener("pointerdown", (event) => {
  pressedOutside = event.button === 0 && !isInside(detailDialog, event.target);
});
document.addEventListener("pointerup", (event) => {
  if (pressedOutside && !isFolded() && !isInside(detailDialog, event.target)) closeDetail();
  pressedOutside = false;
});

document.addEventListener("keydown", (event) => {
  // サイドパネルとメニューの Escape は除く
  if (event.key !== "Escape" || event.defaultPrevented || !detailDialog.open || isFolded()) return;
  event.preventDefault();
  const hadFocus = detailDialog.contains(document.activeElement);
  setFolded(true);
  // 小窓の中にいたら、開いた行（なければ帯のボタン）へ戻す
  if (!hadFocus) return;
  const key = state.detail ? `${state.detail.type}:${state.detail.id}` : "";
  const opener = required(tabPanel, "要素「#tab-panel」").querySelector<HTMLElement>(`.row-opener[data-detail="${key}"]`);
  (opener ?? detailToggle).focus({ preventScroll: true });
});

export { openDetail, closeDetail, closeForm, returnToForm, showDetail, openSavedDetail, formatDate, createFacts, createDetailTable, createSection };
