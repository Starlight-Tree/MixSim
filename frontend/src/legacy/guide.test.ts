// @vitest-environment jsdom
// ガイドモードを、API（Go）の実際の回答で動かして確かめる。回答は、使い捨ての DB と API を起動して取ったもの（fixtures/record-guide.mjs）。
// 画面の骨組みと JS は本物（jsdom）。チャットの API だけ、録った回答を順に返す偽物にして、
// 画面が送った入力（ボタンの op・数値の入力から作った操作・状態）が、録った入力と同じかを毎回確かめる。
import { afterEach, describe, expect, it, vi } from "vitest";
import type { TurnResponse } from "./chat-types.ts";
import { buttons, choose, click, lastBot, log, mountPage, scriptedApi, settle, textOf, trailTexts, typeText } from "./fixtures/test-page.ts";
import { dividers, expectShown, followUps, panelOptions, play, scenario, titles, trail } from "./fixtures/walk.ts";

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("ガイドモードの開始", () => {
  it("右上のガイドのアイコンで start_guide を送り、分野の質問を最初の画面の選択肢に出す", async () => {
    const api = scriptedApi(scenario("highInsulation"));
    await mountPage(api.fetchImpl);
    expect(api.calls).toHaveLength(0);
    click(document.querySelector("#guide-toggle"));
    await settle();
    expect(api.mismatches).toEqual([]);
    expect(api.calls).toHaveLength(1);
    expect(api.calls[0]?.input).toEqual({ type: "op", op: { type: "start_guide" } });
    expect(api.calls[0]?.state).toBeUndefined();
    expect(buttons().map((item) => item.label)).toEqual(["コンクリート", "ポリウレタンフォーム", "その他"]);
    expect(textOf(log().querySelector(".chat-entry__title")!)).toBe("何の配合を考えますか？");
    expect(document.querySelector("#guide-toggle")?.getAttribute("aria-pressed")).toBe("true");
    await choose("コンクリート");
    expect(lastBot().textContent).toContain("断熱性はどのくらい必要ですか？");
  });

  it("最初の画面の「ガイドモードで配合を考える」も、start_guide を送り、最初の選択肢にフォーカスを置く", async () => {
    const api = scriptedApi(scenario("highInsulation"));
    await mountPage(api.fetchImpl);
    click(document.querySelector("#guide-start"));
    await settle();
    expect(api.calls[0]?.input).toEqual({ type: "op", op: { type: "start_guide" } });
    expect(document.activeElement?.textContent).toBe("コンクリート");
  });

  it("下の欄の注記は、自由入力が AI に送られることと、値が架空であること（ガイドはモックではない）", async () => {
    await mountPage(scriptedApi([]).fetchImpl);
    expect(textOf(document.querySelector("#chat-note")!)).toBe("自由入力は、AI（Gemini）に送って読み取ります。値はすべて架空のサンプルです。");
  });
});

describe("通しの道（分野 → 断熱性 → 強度 → 候補の表 → 配合の選択 → 作る量 → 結果）", () => {
  it("高い断熱 → 結果。選んだ候補の行に印が付き、結果のあとは設計の完了になる", async () => {
    const api = await play("highInsulation");
    expect(api.used()).toBe(scenario("highInsulation").length);

    // 候補の表: 選んだ行に印（is-chosen）。選択肢と、回答のあとのボタンは畳まれる
    const rows = [...document.querySelectorAll<HTMLElement>("#chat-log .candidate")];
    expect(rows.filter((row) => row.classList.contains("is-chosen")).map((row) => row.dataset.plan)).toEqual(["m4"]);
    // 結果: 使う材料と量・物性（目標つきの表）・詳しく見る（金額・1 m³ の配合・強度の図・位置）
    const report = lastBot().querySelector(".report--mix")!;
    expect(titles(report)).toEqual(["使う材料と量", "物性（水中養生・4週）", "金額（9.9 L）", "この配合（1 m³）", "強度の伸び方（水中）", "同じ種類の中の位置（断熱コンクリート・水中・材齢 28 日）"]);
    expect(textOf(report.querySelector("table.weigh-table")!)).toContain("500 L 袋 × 1");
    expect(report.querySelectorAll("dl.report-facts dt")).toHaveLength(3);
    expect(report.querySelectorAll("table.plan-table--narrow tbody tr")).toHaveLength(4);
    // 強度の図: 曲線・幅・目標の線・実測の点、位置の図: 横軸の切り替え 3 つ・同じ種類の配合の点
    const strength = report.querySelector("svg")!;
    expect(strength.querySelectorAll("polyline.report-line, polygon.report-band, line.report-goal")).toHaveLength(3);
    expect(strength.querySelectorAll("circle.report-dot")).toHaveLength(2);
    expect(report.querySelectorAll("button.report-axis")).toHaveLength(3);
    expect([...report.querySelectorAll("button.report-axis")].map(textOf)).toEqual(["熱伝導率", "材料費", "絶乾比重"]);
    const position = [...report.querySelectorAll("svg")].pop()!;
    const points = scenario("highInsulation").at(-1)!.response.reply.blocks![2]!.children!.find((block) => block.id === "position")!.children!.find((block) => block.type === "position")!.position!.points;
    expect(position.querySelectorAll("circle.report-dot")).toHaveLength(points.length);
    expect(position.querySelectorAll("circle.report-dot.is-selected")).toHaveLength(1);
    expect(position.querySelectorAll("polyline.report-front")).toHaveLength(1);
    // 横軸を切り替えると、図と凡例が描き直される
    click(report.querySelectorAll<HTMLElement>("button.report-axis")[1]!);
    expect(report.querySelector<HTMLElement>("button.report-axis[aria-pressed='true']")?.textContent).toBe("材料費");
    // 完了: ガイドのアイコンは隠れ、入力欄は結果への質問用になり、区切りが出る
    expect(document.querySelector<HTMLElement>("#guide-toggle")?.hidden).toBe(true);
    expect(document.querySelector<HTMLTextAreaElement>("#chat-input")?.placeholder).toBe("続けて質問する…");
    expect(dividers()).toContain("設計が完了しました。このまま、結果について聞いたり直したりできます。");
    expect(followUps()).toEqual(["作る量を変える", "ほかの候補を見る", "割増を変える", "ミキサーを変える", "別の配合を考える"]);
  });

  it("緩和案を通る（熱伝導率と強度は数値の入力。条件を満たす配合がないときは、ゆるめる条件を選ぶ。作る量は m³ の入力）", async () => {
    const steps = scenario("relax");
    const api = await play("relax", { to: 3 });
    // 断熱性の質問は、下の入力欄に数値だけを入れて答える（AI を通らない guide_apply）
    expect(api.calls[2]?.input).toEqual({ type: "op", op: { type: "guide_apply", conductivity_max: 0.085 } });
    // 強度の質問は、パネルの「その他」の欄に数値だけを入れて答える
    const form = document.querySelector<HTMLFormElement>("#chat-panel-slot .chat-other")!;
    expect(form.querySelector("input")?.placeholder).toBe("圧縮強度の下限（例: 1.2）");
    form.querySelector("input")!.value = "10";
    form.requestSubmit();
    await settle();
    expect(api.calls[3]?.input).toEqual({ type: "op", op: { type: "guide_apply", strength_min: 10 } });
    expect(api.mismatches).toEqual([]);
    expectShown(steps[3]!);
    // 緩和案: 理由の文（summary）と、ゆるめる条件の選択肢
    expect(textOf(lastBot())).toContain("この条件を満たす配合は、今のデータにありません。");
    expect(textOf(lastBot().querySelector(".report-summary")!)).toContain("両立しません");
    expect(panelOptions()).toEqual(["断熱は不要にする", "圧縮強度を 0.80 以上に下げる", "条件を直す"]);
    expect(document.querySelector("#chat-panel-slot .chat-option--other")).toBeNull();

    await play("relax", { api, from: 4 });
    expect(api.used()).toBe(steps.length);
    // 作る量を「5 m³」と入力すると、ミキサーの回数が 2 回以上なので、1 回の量の列が付く
    expect(api.calls.at(-1)?.input).toEqual({ type: "op", op: { type: "guide_apply", quantity: { method: "volume", volume: 5 } } });
    const weigh = lastBot().querySelector("table.weigh-table")!;
    expect([...weigh.querySelectorAll("thead th")].map(textOf)).toEqual(["材料", "1 回の量", "全量（35 回）", "用意する荷姿"]);
  });

  it("直し: 2 配合の間の配合・面積と厚さ・割増・ミキサー・決めた内容の帯・別の配合・新しい会話", async () => {
    const steps = scenario("fix");
    const api = await play("fix", { to: 6 });
    // 2 配合の間の配合は、根拠の表が付く。強度の図は 2 点（材齢 7 日と 28 日）
    const first = lastBot().querySelector(".report--mix")!;
    expect(titles(first)).toContain("根拠");
    expect(textOf(first)).toContain("2 つの配合の値を直線で結んで計算します");
    expect(titles(first)).not.toContain("変わる点");

    // 作る量を直す: 面積と厚さを数値で入力する → 変わる点の表（前の結果と今の結果の違い）
    await play("fix", { api, from: 6, to: 8 });
    expect(api.calls.at(-1)?.input).toEqual({
      type: "op",
      op: { type: "guide_apply", quantity: { method: "area", area: 20, thickness: 50 } },
    });
    const changed = lastBot().querySelector(".report--mix")!;
    expect(titles(changed)[0]).toBe("使う材料と量");
    expect(titles(changed)).toContain("変わる点");
    const changeTable = [...changed.querySelectorAll("table")].find((table) => table.getAttribute("aria-label") === "前の結果と今の結果の違い")!;
    expect([...changeTable.querySelectorAll("thead th")].map(textOf)).toEqual(["項目", "前の結果", "今の結果", "差"]);
    expect([...changeTable.querySelectorAll("tbody th")].map(textOf)).toEqual(["配合", "熱伝導率 23℃ (W/(m·K))", "圧縮強度 (N/mm²)", "練る量 (m³)", "使う分の費用 (円)", "買う金額 (円)"]);

    // 割増・ミキサー（60 L だと、回数が増えて、1 回の量の列が付く）
    await play("fix", { api, from: 8, to: 12 });
    expect([...lastBot().querySelectorAll("table.weigh-table thead th")].map(textOf)).toContain("1 回の量");
    // 決めた内容の帯から、強度を直す
    expect(trailTexts().slice(0, 4)).toEqual(["コンクリート", "熱伝導率 0.2 以下", "圧縮強度 2 以上", "P:C=4.8:1（断熱）"]);
    expect(trailTexts().at(-1)).toContain("20 m²");
    await play("fix", { api, from: 12, to: 14 });
    expect(api.calls.at(-2)?.input).toEqual({ type: "op", op: { type: "guide_redo", step: "strength" } });
    expect(api.calls.at(-1)?.input).toEqual({ type: "op", op: { type: "guide_apply", no_strength: true } });
    // 完了後の「別の配合を考える」は、新しい設計かを聞く。「このまま会話する」で結果のボタンに戻る
    await play("fix", { api, from: 14, to: 16 });
    expect(followUps()).toEqual(["作る量を変える", "ほかの候補を見る", "割増を変える", "ミキサーを変える", "別の配合を考える"]);

    // もう一度聞いて、「新しい会話で始める」: 新しい会話（空の画面）で、分野の質問から。今の会話は履歴に残る
    await play("fix", { api, from: 16, to: 17 });
    expect([...document.querySelectorAll("#chat-log .chat-actions button")].map(textOf)).toEqual(["新しい会話で始める", "このまま会話する"]);
    const historyBefore = document.querySelectorAll("#side-history-list .side-history__item").length;
    await play("fix", { api, from: 17 });
    expect(api.used()).toBe(steps.length);
    expect(api.calls.at(-1)?.input).toEqual({ type: "op", op: { type: "new_design" } });
    // 新しい会話の最初の呼びだけ、状態を付けない（古い設計を持ち越さない）
    expect(api.calls.at(-1)?.state).toBeUndefined();
    expect(log().querySelectorAll(".chat-msg")).toHaveLength(0);
    expect(buttons().map((item) => item.label)).toEqual(["コンクリート", "ポリウレタンフォーム", "その他"]);
    expect(document.querySelector<HTMLElement>("#guide-toggle")?.hidden).toBe(false);
    expect(document.querySelectorAll("#side-history-list .side-history__item").length).toBeGreaterThanOrEqual(historyBefore);
    expect(trail().hidden).toBe(true);
  });

  it("ガイドモードを切って、また入れると、いまの質問が出し直される（切るときは API を呼ばない）", async () => {
    const steps = scenario("toggle");
    const api = await play("toggle", { to: 3 });
    expect(textOf(lastBot())).toContain("圧縮強度はどのくらい必要ですか？");
    // ガイドモードを切る: 質問とパネルは消え、区切りが出る。API は呼ばない
    click(document.querySelector("#guide-toggle"));
    await settle();
    expect(api.calls).toHaveLength(3);
    expect(panelOptions()).toEqual([]);
    expect(dividers().pop()).toBe("ガイドモードを終了しました。自由に聞いてください。");
    expect(trail().hidden).toBe(true);
    expect(document.querySelector("#guide-toggle")?.getAttribute("aria-pressed")).toBe("false");
    // 入れ直す: 条件なしの start_guide（状態つき）を送り、同じ質問が出る
    await play("toggle", { api, from: 3 });
    expect(api.calls[3]?.input).toEqual({ type: "op", op: { type: "start_guide" } });
    expect(api.calls[3]?.state).toEqual(steps[2]!.response.state);
    expect(dividers()).toContain("ガイドモードを開始しました。");
  });
});

describe("検索の回答からの引き継ぎ・質問のあとの続き", () => {
  it("検索の回答の「ガイドモードへ」で start_guide（探した条件つき）を送り、ガイド中・完了後の質問のあと、guide_resume で続きに戻る", async () => {
    const steps = scenario("searchCarry");
    const api = await play("searchCarry", { to: 2 });
    // 検索の回答（自由入力は type:"text"）と、その回答のボタン
    expect(api.calls[0]?.input).toEqual({ type: "text", text: "熱伝導率 0.1 以下の配合は？" });
    expect(api.calls[1]?.input).toEqual({ type: "op", op: { type: "start_guide", conductivity_max: 0.1 } });
    expect(dividers()).toContain("ガイドモードを開始しました。");
    expect(document.querySelector("#guide-toggle")?.getAttribute("aria-pressed")).toBe("true");

    // ガイド中の質問（検索の回答）: 続きに戻るボタンと区切りが付く。選択肢のパネルは畳まれる
    await play("searchCarry", { api, from: 2, to: 3 });
    expect(followUps()).toEqual(["ガイドの続き"]);
    expect(dividers().pop()).toBe("ガイドの続きです。");
    expect(panelOptions()).toEqual([]);
    // 続きに戻る: 候補の続き（選択肢とボタンが出し直される）
    await play("searchCarry", { api, from: 3, to: 4 });
    expect(api.calls[3]?.input).toEqual({ type: "op", op: { type: "guide_resume" } });
    expect(textOf(lastBot())).toContain("候補の続きです。");
    expect(lastBot().classList.contains("chat-resume")).toBe(true);
    await play("searchCarry", { api, from: 4, to: 6 });
    expect(document.querySelector<HTMLElement>("#guide-toggle")?.hidden).toBe(true);

    // 完了後の質問: 「直しの続き」と区切り → 結果のボタンが出し直される
    await play("searchCarry", { api, from: 6 });
    expect(api.used()).toBe(steps.length);
    expect(dividers()).toContain("直しの続きです。");
    expect(followUps()).toEqual(["作る量を変える", "ほかの候補を見る", "割増を変える", "ミキサーを変える", "別の配合を考える"]);
  });

  it("通常の会話で「作る相談」に読めた文は、案内を出し、「ガイドモードで進める」で、読み取った内容つきの start_guide を送る", async () => {
    const steps = scenario("suggest");
    const api = scriptedApi(steps);
    await mountPage(api.fetchImpl);
    await typeText("熱伝導率 0.1 以下の断熱コンクリートを作りたい");
    expect(api.calls).toHaveLength(0);
    expect(textOf(lastBot())).toContain("配合を作る相談のようです。");
    expect(textOf(lastBot().querySelector(".mode-suggest")!)).toContain("熱伝導率: 0.1 以下");
    await choose("ガイドモードで進める");
    expect(api.mismatches).toEqual([]);
    expect(api.calls[0]?.input).toEqual({ type: "op", op: { type: "start_guide", type_id: 1, conductivity_max: 0.1 } });
    expectShown({ ...steps[0]!, label: "ガイドモードで進める" });
  });

  it("入力欄の文言は、最初の画面では「質問してみましょう…」、会話が始まったあとは、通常の会話もガイドの途中も「続けて質問する…」", async () => {
    const placeholder = () => document.querySelector<HTMLTextAreaElement>("#chat-input")?.placeholder;
    await mountPage(scriptedApi(scenario("materials")).fetchImpl);
    expect(placeholder()).toBe("質問してみましょう…");
    await typeText("セメントと水の違いは？");
    expect(placeholder()).toBe("続けて質問する…");

    await mountPage(scriptedApi(scenario("highInsulation")).fetchImpl);
    expect(placeholder()).toBe("質問してみましょう…");
    click(document.querySelector("#guide-toggle"));
    await settle();
    await choose("コンクリート");
    expect(placeholder()).toBe("続けて質問する…");
    await choose("高い断熱がほしい");
    expect(placeholder()).toBe("続けて質問する…");
  });

  it("通常の会話の回答（材料の比較）の項目と値・名前ごとの説明も出る", async () => {
    const steps = scenario("materials");
    const api = scriptedApi(steps);
    await mountPage(api.fetchImpl);
    await typeText("セメントと水の違いは？");
    expect(api.calls[0]?.input).toEqual({ type: "text", text: "セメントと水の違いは？" });
    expectShown(steps[0]!);
    expect(lastBot().querySelectorAll("table")).toHaveLength(2);
  });
});

describe("失敗と入力", () => {
  it("API が失敗しても、選んでいた質問が出し直され、ボタンの操作は続けられる", async () => {
    const steps = scenario("highInsulation");
    const api = scriptedApi(steps);
    let failNext = false;
    await mountPage(async (url, init) => {
      if (failNext) {
        failNext = false;
        return new Response(JSON.stringify({ error: "rate_limited" }), { status: 429 });
      }
      return api.fetchImpl(url, init);
    });
    click(document.querySelector("#guide-toggle"));
    await settle();
    await choose("コンクリート");
    failNext = true;
    await choose("高い断熱がほしい");
    expect(textOf(log())).toContain("1 分ほど待ってから");
    // 失敗しても、同じ質問の選択肢が戻る（選び直せる）
    expect(panelOptions()).toEqual(["高い断熱がほしい", "ある程度の断熱がほしい", "断熱は不要"]);
    await choose("高い断熱がほしい");
    expect(api.mismatches).toEqual([]);
    expect(textOf(lastBot())).toContain("圧縮強度はどのくらい必要ですか？");
  });

  it("1 日の上限（429）は、Retry-After から、いつ戻るかを案内する（日本時間の 0 時）。続けて送りすぎも、待つ時間を添える", async () => {
    const api = scriptedApi(scenario("highInsulation"));
    let next: Response | null = null;
    await mountPage(async (url, init) => {
      if (next) {
        const response = next;
        next = null;
        return response;
      }
      return api.fetchImpl(url, init);
    });
    click(document.querySelector("#guide-toggle"));
    await settle();
    await choose("コンクリート");
    next = new Response(JSON.stringify({ detail: "x", code: "quota_user" }), { status: 429, headers: { "retry-after": "19200" } });
    await choose("高い断熱がほしい");
    expect(textOf(log())).toContain("今日の自由入力は、上限に達しました。日本時間の 0 時（あと約 5 時間 20 分）に、また使えます。ボタンの操作は、そのまま使えます。");
    next = new Response(JSON.stringify({ detail: "x", code: "quota_all" }), { status: 429, headers: { "retry-after": "600" } });
    await choose("高い断熱がほしい");
    expect(textOf(log())).toContain("今日の自由入力は、全体の上限に達しました。日本時間の 0 時（あと約 10 分）に");
    next = new Response(JSON.stringify({ detail: "x", code: "too_fast" }), { status: 429, headers: { "retry-after": "8" } });
    await choose("高い断熱がほしい");
    expect(textOf(log())).toContain("続けて送りすぎです。あと約 8 秒たってから、もう一度送ってください。");
    // Retry-After が無いときは、固定の文
    next = new Response(JSON.stringify({ detail: "x", code: "too_fast" }), { status: 429 });
    await choose("高い断熱がほしい");
    expect(textOf(log())).toContain("続けて送りすぎです。少し待ってから、もう一度送ってください。");
  });

  it("範囲外の数値で API が 400 を返したら、書き方（prompt.hint）を添えて案内し、質問を出し直す。「その他」の欄は 200 文字まで", async () => {
    const api = scriptedApi(scenario("highInsulation"));
    let failNext = false;
    await mountPage(async (url, init) => {
      if (failNext) {
        failNext = false;
        return new Response(JSON.stringify({ detail: "操作が正しくありません", code: "invalid_request" }), { status: 400 });
      }
      return api.fetchImpl(url, init);
    });
    click(document.querySelector("#guide-toggle"));
    await settle();
    await choose("コンクリート");
    expect(document.querySelector<HTMLInputElement>(".chat-other input")?.maxLength).toBe(200);
    failNext = true;
    await typeText("熱伝導率 50 以下");
    expect(textOf(log())).toContain("その入力は受け付けられませんでした");
    expect(textOf(log())).toContain("「0.095」のように熱伝導率の数値を書くか、選んでください。");
    expect(panelOptions()).toEqual(["高い断熱がほしい", "ある程度の断熱がほしい", "断熱は不要"]);
    // 続けて、ボタンで進められる（失敗した入力は、録った道に入らない）
    await choose("高い断熱がほしい");
    expect(api.mismatches).toEqual([]);
    expect(textOf(lastBot())).toContain("圧縮強度はどのくらい必要ですか？");
  });

  it("読み取れなかった自由入力（AI の回答）のあとは、直前の質問が出し直される", async () => {
    const steps = scenario("highInsulation");
    const api = scriptedApi(steps);
    let unreadable: TurnResponse | null = null;
    await mountPage(async (url, init) => {
      if (unreadable) {
        const response = unreadable;
        unreadable = null;
        return new Response(JSON.stringify(response), { status: 200 });
      }
      return api.fetchImpl(url, init);
    });
    click(document.querySelector("#guide-toggle"));
    await settle();
    await choose("コンクリート");
    // サーバーの固定の回答（unreadable）。状態は変わらず、ボタンはない
    unreadable = {
      understood: [],
      reply: { kind: "unreadable", headline: "読み取れませんでした。言い換えるか、選択肢を使ってください。", detail: "", premise: [], blocks: [], refs: [], actions: [] },
      steps: [],
      trail: steps[1]!.response.trail,
      state: steps[1]!.response.state,
    };
    await typeText("もっと断熱がいいかな");
    expect(textOf(lastBot())).toContain("断熱性はどのくらい必要ですか？");
    expect(textOf(log())).toContain("読み取れませんでした");
    expect(panelOptions()).toEqual(["高い断熱がほしい", "ある程度の断熱がほしい", "断熱は不要"]);
    // 状態は、直前の回答のものを、そのまま付けて続けられる
    await choose("高い断熱がほしい");
    expect(api.mismatches).toEqual([]);
  });

  it("ボタンの名前を入力欄に書いても、そのボタンの操作を送る", async () => {
    const steps = scenario("highInsulation");
    const api = scriptedApi(steps);
    await mountPage(api.fetchImpl);
    click(document.querySelector("#guide-toggle"));
    await settle();
    await choose("コンクリート");
    await typeText("高い断熱がほしい");
    expect(api.calls[2]?.input).toEqual(steps[2]!.input);
    expect(api.mismatches).toEqual([]);
  });

  it("数値だけでない入力は、type:text（AI）で送る", async () => {
    const steps = scenario("highInsulation");
    const api = scriptedApi(steps);
    await mountPage(api.fetchImpl);
    click(document.querySelector("#guide-toggle"));
    await settle();
    await choose("コンクリート");
    await typeText("断熱は高めがいい");
    expect(api.calls[2]?.input).toEqual({ type: "text", text: "断熱は高めがいい" });
  });
});
