// @vitest-environment jsdom
// 相関グラフの点と目盛りの描画（画面の骨組みとデータは本物。jsdom には幅がないので、図の入れ物の幅だけ決める）
import { afterEach, describe, expect, it, vi } from "vitest";
import { click, mountPage, textOf } from "./fixtures/test-page.ts";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("相関グラフ", () => {
  it("値が 1 つだけで目盛りにちょうど乗るとき（高強度の熱伝導率 1.6）も、点・名前・目盛り線が描ける", async () => {
    vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(640);
    await mountPage(async () => new Response("{}", { status: 500 }));
    click(document.querySelector('[data-section="properties"]'));
    click(document.querySelector("#tab-relation"));
    const type = [...document.querySelectorAll('[data-view="relation"] [data-choices="propertyType"] button')].find((button) => textOf(button).includes("高強度"));
    click(type);

    const svg = document.querySelector("#chart-conductivity svg")!;
    const dots = [...svg.querySelectorAll("circle.dot")];
    expect(dots).toHaveLength(1);
    const numbers = [...svg.querySelectorAll("circle, line, text")].flatMap((element) =>
      ["cx", "cy", "x", "y", "x1", "x2", "y1", "y2"].flatMap((name) => element.getAttribute(name) ?? []),
    );
    expect(numbers.filter((value) => !Number.isFinite(Number(value)))).toEqual([]);
    // 点は、値の上下に 1 目盛りずつ足した軸の真ん中
    expect([...svg.querySelectorAll('text[text-anchor="end"]')].map(textOf)).toEqual(["1.5", "1.6", "1.7"]);
  });
});
