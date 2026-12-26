// @vitest-environment jsdom
// チャットの予測（predict_mix）の描画。回答の文と数字は API（Go）が作るので、ここでは並びと、押したボタンの操作がそのまま送られることだけを見る
import { afterEach, describe, expect, it, vi } from "vitest";
import type { TurnResponse } from "./chat-types.ts";
import { buttons, choose, lastBot, mountPage, scriptedApi, textOf, typeText } from "./fixtures/test-page.ts";
import type { Step } from "./fixtures/test-page.ts";

afterEach(() => {
  vi.unstubAllGlobals();
});

const state = {
  mode: "search", done: false, step: null, design: null, recent_mix_ids: [], shown_keys: [], candidates: [], last_result: null,
};
const op = { type: "predict_mix", water_cement_pct: 75, ratio: 8 };

const outside: TurnResponse = {
  understood: [{ label: "P:C", text: "8:1" }, { label: "水セメント比", text: "75%" }],
  reply: {
    kind: "prediction",
    headline: "P:C=8:1、水セメント比 75% は、学習した範囲の外です。",
    detail: "下の予測値は、あてになりません。水中・材齢 28 日の値です。",
    premise: ["真珠岩パーライト", "空気量 24.6%（近い登録配合の P:C=6:1 と同じ値）"],
    blocks: [
      { type: "warning", id: "out_of_range", title: "範囲の外の条件", items: [{ term: "P:C比", text: "8:1（学習した範囲は 3.6:1〜6.7:1）<b>x</b>" }] },
      {
        type: "table", id: "predictions", label: "物性の予測",
        columns: [{ label: "物性" }, { label: "予測値", align: "num" }, { label: "95% の幅", align: "num" }, { label: "モデルの誤差", align: "num" }],
        rows: [[{ t: "圧縮強度 (N/mm²)" }, { v: 0.462737, t: "0.46" }, { t: "0.33〜0.65" }, { v: 0.0918, t: "0.09 (5.8%)" }]],
      },
      { type: "note", id: "prediction_note", text: "モデルの誤差は、架空の学習データで確かめた、ずれの平均です。" },
      {
        type: "section", id: "prediction_recipe", title: "1 m³ の量と材料費",
        children: [
          { type: "table", id: "mix_recipe", label: "1 m³ あたりの量", columns: [{ label: "材料", align: "name" }, { label: "量 (/m³)", align: "num" }], rows: [[{ t: "水" }, { v: 142, t: "142 kg" }]] },
          { type: "paragraph", id: "prediction_cost", title: "材料費（税抜）", text: "28,602 円/m³" },
        ],
      },
    ],
    refs: [{ type: "mix", id: 1, text: "配合マスタ: P:C=6:1" }],
    actions: [],
  },
  steps: [{ title: "物性を予測する", count: 3 }],
  state,
};

const question: TurnResponse = {
  understood: [{ label: "水セメント比", text: "75%" }],
  reply: {
    kind: "clarify",
    headline: "水セメント比だけでは、予測できません。",
    detail: "P:C（パーライトとセメントの容積比）も決めてください。",
    premise: [], blocks: [], refs: [],
    actions: [{ label: "P:C=8:1、水セメント比 75% で予測する", op }],
  },
  steps: [],
  state,
};

describe("チャットの予測", () => {
  it("聞き返しのボタンは、その操作をそのまま送る。予測は、結論 → 警告 → 読み取り → 前提 → 表 → 量の順に出る", async () => {
    const text = "水セメント比 75% なら？";
    const label = "P:C=8:1、水セメント比 75% で予測する";
    const steps: Step[] = [
      { label: null, input: { type: "text", text }, response: question },
      { label, input: { type: "op", op }, response: outside },
    ];
    const api = scriptedApi(steps);
    await mountPage(api.fetchImpl);
    await typeText(text);
    expect(textOf(lastBot())).toContain("P:C（パーライトとセメントの容積比）も決めてください。");
    expect(buttons().map((item) => item.label)).toEqual([label]);
    await choose(label);
    expect(api.mismatches).toEqual([]);
    expect(api.used()).toBe(2);

    const report = lastBot().querySelector(".search-answer")!;
    expect([...report.children].map((element) => element.className)).toEqual([
      "report-summary", "predict-warning", "report-note", "report-axes", "table-scroll", "report-note", "report-section", "search-refs",
    ]);
    const warning = report.querySelector(".predict-warning")!;
    expect([...warning.querySelectorAll("li")].map(textOf)).toEqual(["P:C比 8:1（学習した範囲は 3.6:1〜6.7:1）<b>x</b>"]);
    expect(warning.querySelector("b")).toBeNull();
    expect(textOf(report.querySelector(".report-axes")!)).toBe("前提条件真珠岩パーライト／空気量 24.6%（近い登録配合の P:C=6:1 と同じ値）");
    expect([...report.querySelectorAll('table[aria-label="物性の予測"] tbody tr > *')].map(textOf)).toEqual(["圧縮強度 (N/mm²)", "0.46", "0.33〜0.65", "0.09 (5.8%)"]);
    expect(textOf(report.querySelector(".report-section")!)).toContain("28,602 円/m³");
  });
});
