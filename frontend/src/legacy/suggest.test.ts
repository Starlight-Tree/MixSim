// @vitest-environment jsdom
// チャットの配合の提案（suggest_mixes）の描画と、自由入力の送り先。回答の文と数字は API（Go）が作るので、ここでは並びと、押したボタンの操作がそのまま送られることだけを見る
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
const op = { type: "predict_mix", material_ids: [5, 1], curing_id: 1, age_days: 28, water_cement_pct: 61, air_content_pct: 20, ratio: 5 };
const label = "P:C=5:1（真珠岩パーライト）の量と材料費を見る";

const suggested: TurnResponse = {
  understood: [{ label: "熱伝導率", text: "0.1 以下" }, { label: "圧縮強度", text: "1.5 以上" }],
  reply: {
    kind: "mix_suggestions",
    headline: "目標に合う配合を 1 つ提案します。",
    detail: "",
    premise: ["水中・材齢 28 日", "学習した範囲の中だけで探しました"],
    blocks: [
      {
        type: "table", id: "suggestions", label: "配合の提案",
        columns: [
          { label: "配合", align: "name" }, { label: "圧縮強度の予測 (N/mm²)", align: "num" },
          { label: "熱伝導率 23℃ の予測 (W/(m·K))", align: "num" }, { label: "材料費 (円/m³)", align: "num" },
        ],
        rows: [[
          { t: "P:C=5:1（真珠岩パーライト）", sub: "水セメント比 61%・空気量 20%" }, { v: 1.503, t: "1.50", sub: "1.34〜1.69" },
          { v: 0.0986, t: "0.099", sub: "0.092〜0.106" }, { v: 29496, t: "29,496" },
        ]],
      },
      { type: "note", id: "suggestions_edge", text: "この配合は、幅の端では目標に届かないことがあります。" },
    ],
    refs: [],
    actions: [{ label, op }],
  },
  steps: [{ title: "学習した範囲の配合を作って、物性を予測する", count: 11902 }],
  state,
};
const predicted: TurnResponse = {
  understood: [], steps: [], state,
  reply: { kind: "prediction", headline: "P:C=5:1、水セメント比 61%、空気量 20% の予測は、圧縮強度 1.50 です。", detail: "", premise: [], blocks: [], refs: [], actions: [] },
};

describe("チャットの配合の提案", () => {
  it("数値の目標がある「提案して」は、ガイドモードの案内を出さずに送る。幅と条件は、値の下に出る。ボタンは、その操作をそのまま送る", async () => {
    const text = "熱伝導率 0.1 以下、強度 1.5 以上の配合を提案して";
    const steps: Step[] = [
      { label: null, input: { type: "text", text }, response: suggested },
      { label, input: { type: "op", op }, response: predicted },
    ];
    const api = scriptedApi(steps);
    await mountPage(api.fetchImpl);
    await typeText(text);
    const report = lastBot().querySelector(".search-answer")!;
    expect([...report.querySelectorAll('table[aria-label="配合の提案"] tbody tr > *')].map((cell) => [cell.firstChild?.textContent, cell.querySelector(".cell-sub")?.textContent])).toEqual([
      ["P:C=5:1（真珠岩パーライト）", "水セメント比 61%・空気量 20%"], ["1.50", "1.34〜1.69"], ["0.099", "0.092〜0.106"], ["29,496", undefined],
    ]);
    expect(textOf(report)).toContain("この配合は、幅の端では目標に届かないことがあります。");
    expect(buttons().map((item) => item.label)).toEqual([label]);
    await choose(label);
    expect(api.mismatches).toEqual([]);
    expect(api.used()).toBe(2);
  });

  it("断熱コンクリートと言えば、強度の目標だけでも、案内を出さずに送る", async () => {
    const text = "断熱コンクリートで、強度 1.5 以上の配合を提案して";
    const api = scriptedApi([{ label: null, input: { type: "text", text }, response: suggested }]);
    await mountPage(api.fetchImpl);
    await typeText(text);
    expect(api.mismatches).toEqual([]);
    expect(api.used()).toBe(1);
  });

  // 提案できるのは断熱コンクリートだけなので、ほかの種類かもしれない文と、ガイドを名指しした文は、案内のまま
  it.each([
    "強度 30 以上の配合を提案して",
    "ガイドモードで、熱伝導率 0.1 以下の配合を考えて",
    "熱伝導率 0.1 以下の配合を、シミュレーションで考えて",
    "普通コンクリートで、熱伝導率 1.5 以下、強度 30 以上の配合を提案して",
    "高強度コンクリートで、熱伝導率 1.5 以下、強度 80 以上の配合を考えて",
  ])("「%s」は、数値の目標があっても、ガイドモードの案内を出す", async (text) => {
    const api = scriptedApi([]);
    await mountPage(api.fetchImpl);
    await typeText(text);
    expect(api.calls).toHaveLength(0);
    expect(textOf(lastBot())).toContain("配合を作る相談のようです。");
  });

  it("数値の目標がない「提案して」は、これまでどおり、ガイドモードの案内を出す", async () => {
    const api = scriptedApi([]);
    await mountPage(api.fetchImpl);
    await typeText("断熱コンクリートの配合を提案して");
    expect(api.calls).toHaveLength(0);
    expect(textOf(lastBot())).toContain("配合を作る相談のようです。");
  });
});
