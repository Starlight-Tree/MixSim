// @vitest-environment jsdom
// 結果のあとの「この配合でよいですか？」と、OK で出る A4 のレポートの描画と PDF の保存（API は録った回答。画面の骨組みは本物の jsdom）
import { afterEach, describe, expect, it, vi } from "vitest";
import { choose, lastBot, settle, textOf } from "./fixtures/test-page.ts";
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
    expect(textOf(lead)).toContain("選んだ内容を A4 1 枚のレポートにまとめました。紙の右上の「↓」を押すと、PDF で保存できます。");
    expect(lead.querySelector(".report-sheet")).toBeNull();
    // レポートのあとに、ガイドモードの終わりの区切り
    expect(dividers().pop()).toBe("シミュレーションが完了しました。ガイドモードを終了します。");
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

  // レポートのボタン（紙の外の道具の行。アイコンだけ）と、API の PDF の応答を差し込んだ fetch
  const reportButton = () => [...document.querySelectorAll<HTMLButtonElement>(".report-toolbar__save")].pop()!;
  const withPdfApi = (respond: () => Response) => {
    const scripted = globalThis.fetch;
    const calls: { body: unknown }[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url !== "/api/chat/report-pdf") return scripted(url, init);
        calls.push({ body: JSON.parse(String(init?.body)) });
        return respond();
      }),
    );
    return calls;
  };

  it("「↓」は、そのレポートの状態を API に送って PDF を受け取り、ダウンロードする（印刷の画面は開かない）", async () => {
    const steps = scenario("report");
    await play("report");
    const print = vi.fn();
    vi.stubGlobal("print", print);
    const calls = withPdfApi(() => new Response(new Blob(["%PDF-1.7 見本"]), { status: 200, headers: { "content-type": "application/pdf" } }));
    URL.createObjectURL = vi.fn(() => "blob:report");
    URL.revokeObjectURL = vi.fn();
    const saved: { href: string; download: string }[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      saved.push({ href: this.href, download: this.download });
    });

    // 「↓」は、紙の外（紙の上の道具の行）。紙の中には入らない。文字はなく、名前は aria-label
    const button = reportButton();
    expect(button.closest(".report-sheet")).toBeNull();
    expect(button.closest(".report-stage")).not.toBeNull();
    expect(textOf(button)).toBe("");
    expect(button.getAttribute("aria-label")).toBe("PDF で保存");
    expect(button.querySelector("svg")).not.toBeNull();

    button.click();
    expect(button.disabled).toBe(true);
    await settle();
    // このレポートを出した回答の状態を、guide_report の操作と一緒に送る（値は API が作る）
    expect(calls).toHaveLength(1);
    expect(calls[0]!.body).toEqual({ v: 1, input: { type: "op", op: { type: "guide_report" } }, state: steps.at(-1)!.response.state });
    expect(saved).toHaveLength(1);
    expect(saved[0]!.href).toBe("blob:report");
    expect(saved[0]!.download).toMatch(/^mixsim-report-\d{8}\.pdf$/);
    expect(button.disabled).toBe(false);
    expect(print).not.toHaveBeenCalled();
    expect(document.querySelector("#print-root")).toBeNull();
  });

  it("PDF を作れなかったときは、会話に短く知らせ、保存はしない（混み合っているときは、待つように）", async () => {
    await play("report");
    const saved = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    for (const [status, text] of [
      [500, "PDF を作れませんでした。もう一度押してください。"],
      [429, "PDF を作る人が重なっています。少し待ってから、もう一度押してください。"],
    ] as const) {
      withPdfApi(() => Response.json({ code: "x", detail: "y" }, { status }));
      reportButton().click();
      await settle();
      expect(textOf(lastBot())).toBe(`MixSim: ${text}`);
      expect(reportButton().disabled).toBe(false);
    }
    // 通信が切れたときも同じ
    withPdfApi(() => {
      throw new TypeError("network");
    });
    reportButton().click();
    await settle();
    expect(textOf(lastBot())).toContain("PDF を作れませんでした");
    expect(saved).not.toHaveBeenCalled();
  });
});
