// @vitest-environment jsdom
// 結果のあとの「この配合でよいですか？」と、OK で出る A4 のレポートの描画と印刷（API は録った回答。画面の骨組みは本物の jsdom）
import { afterEach, describe, expect, it, vi } from "vitest";
import { choose, lastBot, textOf } from "./fixtures/test-page.ts";
import { dividers, panelOptions, play, scenario } from "./fixtures/walk.ts";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("レポート", () => {
  it("結果のあとに確認のパネルが出て、OK を選ぶと、A4 のレポートが出る", async () => {
    const steps = scenario("report");
    const api = await play("report", { to: steps.length - 1 });
    // 結果のあと: 入力欄の上のパネル「この配合でよいですか？」（OK・条件を変える）。回答のあとのボタンは、そのまま残る
    expect(textOf(document.querySelector("#chat-panel-slot .chat-panel__head")!)).toContain("この配合でよいですか？");
    expect(panelOptions()).toEqual(["OK", "条件を変える"]);

    await choose("OK");
    expect(api.mismatches).toEqual([]);
    expect(api.used()).toBe(steps.length);
    const sheet = lastBot().querySelector<HTMLElement>(".report-sheet")!;
    // シートの前に、会話の返事として一言が出る（シートとは別の吹き出し）
    const lead = lastBot().previousElementSibling!;
    expect(lead.classList.contains("chat-msg--bot")).toBe(true);
    expect(textOf(lead)).toContain("シミュレーションレポートを作りました。紙の上の「PDF で保存」から、A4 1 枚の PDF にできます。");
    expect(lead.querySelector(".report-sheet")).toBeNull();
    // レポートのあとに、ガイドモードの終わりの区切り
    expect(dividers().pop()).toBe("ガイドモードを終了しました。自由に聞いてください。");
    expect(textOf(sheet.querySelector(".report-sheet__title")!)).toBe("シミュレーションレポート");
    // 紙の上の情報欄（項目名のマスと値のマス）と、周囲の枠・下端の行
    const info = [...sheet.querySelectorAll(".report-info dt")].map((term) => [textOf(term), textOf(term.nextElementSibling!)]);
    expect(info.map(([term]) => term)).toEqual(["配合", "練る量", "作る量", "作成日", "目標"]);
    expect(info.find(([term]) => term === "作成日")![1]).toMatch(/^\d{4}年\d{1,2}月\d{1,2}日$/);
    expect(sheet.querySelector(".report-sheet__frame > .report-sheet__foot")).not.toBeNull();
    expect(textOf(sheet.querySelector(".report-sheet__foot")!)).toContain("MixSim");
    // 金額の列と合計、物性と目標の表、強度の図、質量の内訳（ドーナツ図と凡例）
    expect(textOf(sheet.querySelector("table.weigh-table thead")!)).toContain("買う金額 (円)");
    expect(textOf(sheet.querySelector("table.weigh-table tbody tr:last-child")!)).toContain("合計");
    expect(sheet.querySelector("table[aria-label='物性と目標']")).not.toBeNull();
    expect(sheet.querySelectorAll("svg").length).toBeGreaterThanOrEqual(2);
    // 強度の図: 曲線・幅・実測の点
    const curve = sheet.querySelector("polyline.report-line")!.closest("svg")!;
    expect(curve.querySelectorAll("polygon.report-band")).toHaveLength(1);
    expect(curve.querySelectorAll("circle.report-dot").length).toBeGreaterThanOrEqual(2);
    const legend = [...sheet.querySelectorAll(".donut-legend li")].map(textOf);
    expect(legend.length).toBeGreaterThanOrEqual(3);
    expect(legend.every((item) => /%( 未満)?$/.test(item))).toBe(true);
    expect(sheet.querySelector(".donut")?.getAttribute("aria-label")).toContain("1 m³ の質量の内訳");
    // 「値を表で見る」は、紙には要らない。注記は、値が架空であること
    expect(sheet.querySelector("details")).toBeNull();
    expect(textOf(sheet)).toContain("値はすべて架空です");
    // サーバーからの文字は、要素にならない
    expect(sheet.querySelectorAll("script").length).toBe(0);
  });

  it("「PDF で保存」は、複製を印刷用の領域に置いて window.print を呼び（保存先を PDF にする）、終わったら片付ける", async () => {
    const steps = scenario("report");
    await play("report");
    expect(steps.length).toBeGreaterThan(0);
    const print = vi.fn();
    vi.stubGlobal("print", print);
    // 「PDF で保存」は、紙の外（紙の上の道具の行）。紙の複製には入らない
    const button = [...document.querySelectorAll<HTMLButtonElement>(".report-toolbar__save")].pop()!;
    expect(button.closest(".report-sheet")).toBeNull();
    expect(button.closest(".report-stage")).not.toBeNull();
    // アイコンだけ（文字なし）。名前は aria-label
    expect(textOf(button)).toBe("");
    expect(button.getAttribute("aria-label")).toBe("PDF で保存");
    expect(button.querySelector("svg")).not.toBeNull();
    button.click();
    expect(print).toHaveBeenCalledTimes(1);
    const root = document.querySelector("#print-root")!;
    expect(root.querySelector(".report-sheet")).not.toBeNull();
    expect(root.querySelector(".report-toolbar")).toBeNull();
    expect(document.body.dataset.printing).toBe("report");
    window.dispatchEvent(new Event("afterprint"));
    expect(document.querySelector("#print-root")).toBeNull();
    expect(document.body.dataset.printing).toBeUndefined();
  });
});
