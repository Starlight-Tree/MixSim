// @vitest-environment jsdom
// 結果のあとの「この配合でよいですか？」と、OK で出る A3 横のレポートの描画と PDF の保存（API は録った回答。画面の骨組みは本物の jsdom）
import { afterEach, describe, expect, it, vi } from "vitest";
import { choose, click, lastBot, log, settle, textOf } from "./fixtures/test-page.ts";
import { dividers, panelOptions, play, scenario } from "./fixtures/walk.ts";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("レポート", () => {
  it("結果のあとに確認のパネルが出て、OK を選ぶと、A3 横のレポートが出る", async () => {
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
    expect(textOf(lead)).toContain("選んだ内容を A3 横 1 枚のレポートにまとめました。紙の右上の「↓」を押すと PDF で保存でき、「レポート」タブにも残ります。");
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

  it("「全画面で表示」か紙のクリックで、画面に収まる紙を全画面に出し、✕・暗い背景で閉じる（閉じたら、押したボタンへ戻る）", async () => {
    await play("report");
    // jsdom には、dialog の開閉がない（本物のブラウザーは showModal・close・Esc を持つ）
    const dialogs = HTMLDialogElement.prototype as { showModal: () => void; close: () => void };
    dialogs.showModal = function (this: HTMLDialogElement) {
      this.setAttribute("open", "");
    };
    dialogs.close = function (this: HTMLDialogElement) {
      this.removeAttribute("open");
      this.dispatchEvent(new Event("close"));
    };
    const viewer = () => document.querySelector<HTMLDialogElement>("dialog.report-viewer");
    const expand = [...document.querySelectorAll<HTMLButtonElement>(".report-toolbar__expand")].pop()!;

    // 道具は、紙の外・右上。左が「全画面で表示」、右が「PDF で保存」。文字はなく、名前は aria-label
    expect(expand.closest(".report-sheet")).toBeNull();
    expect(expand.getAttribute("aria-label")).toBe("全画面で表示");
    expect(textOf(expand)).toBe("");
    expect(expand.nextElementSibling).toBe(reportButton());
    expect(viewer()).toBeNull();

    // ボタン: 紙（同じ内容）を、画面に収まる大きさで出す。保存と、閉じるが付く
    expand.click();
    expect(viewer()?.hasAttribute("open")).toBe(true);
    expect(textOf(viewer()!.querySelector(".report-sheet__title")!)).toBe("シミュレーションレポート");
    const fitted = Math.min((window.innerWidth - 48) / 1280, (window.innerHeight - 48) / ((1280 * 297) / 420));
    expect(Number(viewer()!.querySelector<HTMLElement>(".report-sheet")!.style.getPropertyValue("zoom"))).toBeCloseTo(fitted, 4);
    expect(viewer()!.querySelector(".report-toolbar__save")).not.toBeNull();
    // 紙の中を押しても、閉じない。✕ で閉じて、押したボタンに戻る
    viewer()!.querySelector<HTMLElement>(".report-sheet__title")!.click();
    expect(viewer()).not.toBeNull();
    viewer()!.querySelector<HTMLButtonElement>(".report-toolbar__close")!.click();
    expect(viewer()).toBeNull();
    expect(document.activeElement).toBe(expand);

    // 紙のクリック: 開く。暗い背景（dialog 自身）を押すと閉じる
    [...document.querySelectorAll<HTMLElement>(".report-stage .report-sheet")].pop()!.click();
    expect(viewer()).not.toBeNull();
    viewer()!.click();
    expect(viewer()).toBeNull();
    // 全画面の中の紙は、会話の紙とは別（開くたびに作り、閉じたら残さない）
    expect(document.querySelectorAll(".report-viewer")).toHaveLength(0);
  });

  it("出したレポートは、その会話の「レポート」タブに残り、一覧から開いて、PDF を保存できる（API は呼ばない）。会話ごとに分かれる", async () => {
    const steps = scenario("report");
    const tabBar = () => document.querySelector("#tab-reports")!.parentElement!;
    await play("report");
    // レポートは、会話の履歴に残る（別の保存はしない）
    const entries = JSON.parse(window.localStorage.getItem("mixsim-chat-history") ?? "[]") as { id: string; log: { t: string; v: { reply?: { kind: string }; at?: string } }[] }[];
    const reports = entries[0]!.log.filter((item) => item.t === "r" && item.v.reply?.kind === "guide_report");
    expect(reports).toHaveLength(1);
    expect(reports[0]!.v.at).toMatch(/^\d{4}-\d{2}-\d{2}T/);
    expect(window.localStorage.getItem("mixsim-reports")).toBeNull();
    // この会話にレポートがあるので、タブを出す
    expect(tabBar().hasAttribute("data-has-reports")).toBe(true);

    // タブを押すと一覧。1 行は、時刻・前提条件・題・説明文・縮小表示
    (document.querySelector("#tab-reports") as HTMLElement).click();
    expect(document.querySelector<HTMLElement>("[data-view='reports']")!.hidden).toBe(false);
    expect(document.querySelector<HTMLElement>("[data-view='simulate']")!.hidden).toBe(true);
    const rows = [...document.querySelectorAll(".report-list__item")];
    expect(rows).toHaveLength(1);
    expect(textOf(rows[0]!.querySelector(".report-list__title")!)).toMatch(/^断熱コンクリート（P:C=[\d.]+:1）を .*\u00a0m³ 練る$/);
    expect(textOf(rows[0]!.querySelector(".report-list__time")!)).toMatch(/^今日 \d{1,2}:\d{2}$/);
    expect(textOf(rows[0]!.querySelector(".report-list__premise")!)).toContain("割増");
    // 説明文: 物性（目標つき）と買う金額の合計。右に、紙の縮小表示（触れない）
    expect(textOf(rows[0]!.querySelector(".report-list__summary")!)).toMatch(/熱伝導率 23℃ [\d.]+（目標 .* ✓）.*買う金額 [\d,]+ 円/);
    const thumb = rows[0]!.querySelector(".report-list__thumb")!;
    expect(thumb.querySelector(".report-sheet")).not.toBeNull();
    expect(thumb.hasAttribute("inert")).toBe(true);
    // 会話ごとなので、削除の部品はない（会話を消すと、レポートも消える）
    expect(document.querySelector(".report-list__delete")).toBeNull();
    expect(textOf(document.querySelector(".report-list__caption")!)).toBe(`シミュレーション: ${textOf(rows[0]!.querySelector(".report-list__title")!).replaceAll("\u00a0", " ")}`);

    // 開くと紙（会話に出した紙と同じ）。「↓」は、残した状態を API に送る
    (rows[0]!.querySelector(".report-list__open") as HTMLElement).click();
    expect(document.querySelector("#report-list .report-stage .report-sheet")).not.toBeNull();
    URL.createObjectURL = vi.fn(() => "blob:report");
    URL.revokeObjectURL = vi.fn();
    const saved: string[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      saved.push(this.download);
    });
    const calls = withPdfApi(() => new Response(new Blob(["%PDF-1.7 見本"]), { status: 200, headers: { "content-type": "application/pdf" } }));
    (document.querySelector("#report-list .report-toolbar__save") as HTMLButtonElement).click();
    await settle();
    expect(calls).toHaveLength(1);
    expect(calls[0]!.body).toEqual({ v: 1, input: { type: "op", op: { type: "guide_report" } }, state: steps.at(-1)!.response.state });
    expect(saved).toHaveLength(1);

    // 一覧へ戻る
    (document.querySelector(".report-list__back") as HTMLElement).click();
    expect(document.querySelectorAll(".report-list__item")).toHaveLength(1);

    // 新しい会話では、タブを出さず、「回答」に戻る。履歴から前の会話を開くと、タブもレポートも戻る
    click(document.querySelector("#new-chat"));
    await settle();
    expect(log().querySelectorAll(".chat-msg")).toHaveLength(0);
    expect(tabBar().hasAttribute("data-has-reports")).toBe(false);
    expect(document.querySelector<HTMLElement>("[data-view='simulate']")!.hidden).toBe(false);
    click(document.querySelector(`#side-history-list [data-history-action="open"][data-history-id="${entries[0]!.id}"]`));
    await settle();
    expect(tabBar().hasAttribute("data-has-reports")).toBe(true);
    (document.querySelector("#tab-reports") as HTMLElement).click();
    expect(document.querySelectorAll(".report-list__item")).toHaveLength(1);
    expect(textOf(document.querySelector(".report-list__time")!)).toMatch(/^今日 \d{1,2}:\d{2}$/);

    // 「回答」のタブに戻ると、会話はそのまま
    (document.querySelector("#tab-simulate") as HTMLElement).click();
    expect(document.querySelector<HTMLElement>("[data-view='simulate']")!.hidden).toBe(false);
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

  it("「レポート」タブと全画面で PDF を作れなかったときは、押したボタンの横に知らせる（隠れている会話には足さない）。次に押すと消える", async () => {
    await play("report");
    const dialogs = HTMLDialogElement.prototype as { showModal: () => void };
    dialogs.showModal = function (this: HTMLDialogElement) {
      this.setAttribute("open", "");
    };
    const messages = () => log().querySelectorAll(".chat-msg").length;
    const before = messages();
    (document.querySelector("#tab-reports") as HTMLElement).click();
    (document.querySelector(".report-list__open") as HTMLElement).click();
    const stage = document.querySelector<HTMLElement>("#report-list .report-stage")!;
    stage.querySelector<HTMLButtonElement>(".report-toolbar__expand")!.click();
    const viewer = document.querySelector<HTMLDialogElement>("dialog.report-viewer")!;

    const saved = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    URL.createObjectURL = vi.fn(() => "blob:report");
    URL.revokeObjectURL = vi.fn();
    for (const place of [stage, viewer]) {
      const save = place.querySelector<HTMLButtonElement>(".report-toolbar__save")!;
      const alerts = () => [...place.querySelectorAll(".report-toolbar [role='alert']")].map(textOf);
      saved.mockClear();
      for (const [status, text] of [
        [429, "PDF を作る人が重なっています。少し待ってから、もう一度押してください。"],
        [500, "PDF を作れませんでした。もう一度押してください。"],
      ] as const) {
        withPdfApi(() => Response.json({ code: "x", detail: "y" }, { status }));
        save.click();
        // 押し直したら、前の文は消える
        expect(alerts()).toEqual([]);
        await settle();
        expect(alerts()).toEqual([text]);
        expect(save.disabled).toBe(false);
      }
      expect(saved).not.toHaveBeenCalled();
      withPdfApi(() => new Response(new Blob(["%PDF-1.7 見本"]), { status: 200, headers: { "content-type": "application/pdf" } }));
      save.click();
      await settle();
      expect(alerts()).toEqual([]);
      expect(saved).toHaveBeenCalledTimes(1);
    }
    expect(messages()).toBe(before);
  });

  it("待つ間に全画面を閉じた・ほかのタブに移ったときは、失敗を会話に知らせる（押したボタンが、もう見えていない）", async () => {
    await play("report");
    const dialogs = HTMLDialogElement.prototype as { showModal: () => void };
    dialogs.showModal = function (this: HTMLDialogElement) {
      this.setAttribute("open", "");
    };
    [...document.querySelectorAll<HTMLButtonElement>(".report-toolbar__expand")].pop()!.click();
    const viewer = document.querySelector<HTMLDialogElement>("dialog.report-viewer")!;
    withPdfApi(() => Response.json({ code: "x", detail: "y" }, { status: 500 }));
    viewer.querySelector<HTMLButtonElement>(".report-toolbar__save")!.click();
    viewer.remove();
    await settle();
    expect(textOf(lastBot())).toBe("MixSim: PDF を作れませんでした。もう一度押してください。");

    const messages = log().querySelectorAll(".chat-msg").length;
    (document.querySelector("#tab-reports") as HTMLElement).click();
    (document.querySelector(".report-list__open") as HTMLElement).click();
    document.querySelector<HTMLButtonElement>("#report-list .report-toolbar__save")!.click();
    (document.querySelector("#tab-simulate") as HTMLElement).click();
    await settle();
    expect(log().querySelectorAll(".chat-msg")).toHaveLength(messages + 1);
  });
});
