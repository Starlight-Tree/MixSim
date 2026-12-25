// @vitest-environment jsdom
// 会話の履歴: ガイドモードの会話（API の回答）を保存し、開き直すと、API を呼ばずに、保存した回答で同じ画面を作り直す。
import { afterEach, describe, expect, it, vi } from "vitest";
import { choose, click, log, mountPage, scriptedApi, settle, textOf, trailTexts, typeText } from "./fixtures/test-page.ts";
import { dividers, followUps, panelOptions, play, scenario, userBubbles } from "./fixtures/walk.ts";

afterEach(() => {
  vi.unstubAllGlobals();
});

const HISTORY_KEY = "mixsim-chat-history";
const saved = () => JSON.parse(window.localStorage.getItem(HISTORY_KEY) ?? "[]") as { id: string; title: string; actions: unknown[]; log?: { t: string; v: unknown; at?: string }[] }[];

// 新しい会話にして、履歴の先頭の会話を開く
async function reopen() {
  click(document.querySelector("#new-chat"));
  await settle();
  expect(log().querySelectorAll(".chat-msg")).toHaveLength(0);
  const id = saved()[0]!.id;
  click(document.querySelector(`#side-history-list [data-history-action="open"][data-history-id="${id}"]`));
  await settle();
}

describe("ガイドモードの会話の履歴", () => {
  it("結果まで進めた会話を、API を呼ばずに作り直す（文・表・ボタン・帯・完了の表示が同じ）", async () => {
    const api = await (async () => {
      const first = scriptedApi(scenario("highInsulation"));
      await mountPage(first.fetchImpl);
      return play("highInsulation", { api: first });
    })();
    const calls = api.calls.length;
    const times = () => [...log().querySelectorAll("time.chat-time")].map(textOf);
    const before = { text: textOf(log()), trail: trailTexts(), follow: followUps(), dividers: dividers(), html: log().innerHTML, times: times() };
    // 自分の発言の時刻: 発言のたびに出る（「今日 4:46」の形）
    expect(before.times).toHaveLength(log().querySelectorAll(".chat-msg--user").length);
    expect(before.times.length).toBeGreaterThan(0);
    expect(before.times.every((text) => /^今日 \d{1,2}:\d{2}$/.test(text))).toBe(true);

    // 保存: 会話の流れ（自分の吹き出し・API の回答・切り替え）。題は決めた内容
    const [entry] = saved();
    expect(saved()).toHaveLength(1);
    expect(entry!.actions).toEqual([]);
    expect(entry!.log!.filter((item) => item.t === "r")).toHaveLength(scenario("highInsulation").length);
    expect(entry!.log!.map((item) => item.t)).toEqual(["m", "r", "u", "r", "u", "r", "u", "r", "u", "r", "u", "r"]);
    expect(entry!.title).toBe("コンクリート・B:C=4.5:1・供試体 φ100×200 mm を 6 本");
    // 自分の発言には、時刻（ISO 8601）を保存する
    const bubbles = entry!.log!.filter((item) => item.t === "u");
    expect(bubbles.length).toBeGreaterThan(0);
    expect(bubbles.every((item) => typeof item.at === "string" && !Number.isNaN(Date.parse(item.at)))).toBe(true);

    await reopen();
    expect(api.calls).toHaveLength(calls);
    expect(api.mismatches).toEqual([]);
    expect(textOf(log())).toBe(before.text);
    expect(times()).toEqual(before.times);
    expect(trailTexts()).toEqual(before.trail);
    expect(followUps()).toEqual(before.follow);
    expect(dividers()).toEqual(before.dividers);
    expect(log().querySelector(".candidate.is-chosen")?.getAttribute("data-plan")).toBe("m4");
    expect(log().querySelectorAll(".report--mix table.weigh-table")).toHaveLength(1);
    expect(document.querySelector<HTMLElement>("#guide-toggle")?.hidden).toBe(true);
    expect(document.querySelector<HTMLTextAreaElement>("#chat-input")?.placeholder).toBe("続けて質問する…");
    expect(document.querySelector('[data-view="simulate"]')?.classList.contains("is-restoring")).toBe(false);
    // 開いただけでは、保存は増えない
    expect(saved()).toHaveLength(1);
    expect(saved()[0]!.log).toHaveLength(entry!.log!.length);
  });

  it("時刻を保存していない古い履歴は、時刻なしで開き直す", async () => {
    const first = scriptedApi(scenario("highInsulation"));
    await mountPage(first.fetchImpl);
    await play("highInsulation", { api: first });
    const history = saved();
    history[0]!.log!.forEach((item) => {
      if (item.t === "u") delete item.at;
    });
    window.localStorage.setItem(HISTORY_KEY, JSON.stringify(history));
    await reopen();
    expect(log().querySelectorAll("time.chat-time")).toHaveLength(0);
    expect(log().querySelectorAll(".chat-msg--user").length).toBeGreaterThan(0);
  });

  it("途中の会話（候補を選ぶ前）を開き直すと、選択肢が出て、続きから進められる（状態は保存した回答のもの）", async () => {
    const steps = scenario("fix");
    const api = scriptedApi(steps);
    await mountPage(api.fetchImpl);
    await play("fix", { api, to: 4 });
    const panel = panelOptions();
    const follow = followUps();
    expect(panel).toEqual(["P:C=4.8:1", "P:C=4.5:1", "P:C=3:1"]);

    await reopen();
    expect(api.calls).toHaveLength(4);
    expect(panelOptions()).toEqual(panel);
    expect(followUps()).toEqual(follow);
    expect(document.querySelector("#guide-toggle")?.getAttribute("aria-pressed")).toBe("true");
    expect(log().querySelectorAll(".candidate")).toHaveLength(3);
    // 続き: 候補を選ぶ → 作る量 → 結果。送る状態は、保存した直前の回答の状態（偽の API が確かめる）
    await play("fix", { api, from: 4, to: 6 });
    expect(api.mismatches).toEqual([]);
    expect(saved()).toHaveLength(1);
    expect(saved()[0]!.log!.filter((item) => item.t === "r")).toHaveLength(6);
  });

  it("ガイドモードを切った記録も作り直し、切っている間は、結果の続きに使う入力欄の案内が出ない", async () => {
    const steps = scenario("toggle");
    const api = scriptedApi(steps);
    await mountPage(api.fetchImpl);
    await play("toggle", { api, to: 3 });
    click(document.querySelector("#guide-toggle"));
    await settle();
    expect(saved()[0]!.log!.at(-1)).toEqual({ t: "m", v: "search" });

    await reopen();
    expect(api.calls).toHaveLength(3);
    // 切った状態のまま: ガイドモードではなく、質問のパネルもない。区切りが出ている
    expect(document.querySelector("#guide-toggle")?.getAttribute("aria-pressed")).toBe("false");
    expect(panelOptions()).toEqual([]);
    expect(dividers().pop()).toBe("ガイドモードを終了しました。自由に聞いてください。");
    // また入れると、保存した状態で start_guide を送る
    await play("toggle", { api, from: 3, to: 4 });
    expect(api.mismatches).toEqual([]);
    expect(panelOptions()).toEqual(["0.5 N/mm² 以上", "1 N/mm² 以上", "1.5 N/mm² 以上", "指定しない"]);
  });

  it("自由入力（AI）の回答も、保存した回答を出す（AI は呼び直さない）。続きに戻るボタンも出る", async () => {
    const steps = scenario("searchCarry");
    const api = scriptedApi(steps);
    await mountPage(api.fetchImpl);
    await play("searchCarry", { api, to: 3 });
    expect(saved()[0]!.log!.filter((item) => item.t === "r")).toHaveLength(3);

    await reopen();
    expect(api.calls).toHaveLength(3);
    expect(textOf(log())).not.toContain("呼び直しません");
    expect(textOf(log())).toContain("熱伝導率 0.1 以下の配合は？");
    expect(textOf(log())).toContain(steps[2]!.response.reply.headline);
    expect(followUps()).toEqual(["ガイドの続き"]);
    expect(dividers().pop()).toBe("ガイドの続きです。");
    await play("searchCarry", { api, from: 3, to: 4 });
    expect(api.mismatches).toEqual([]);
  });

  it("「作る相談」の案内からの会話も、案内を作り直す", async () => {
    const steps = scenario("suggest");
    const api = scriptedApi(steps);
    await mountPage(api.fetchImpl);
    await typeText("熱伝導率 0.1 以下の断熱コンクリートを作りたい");
    await choose("ガイドモードで進める");
    expect(api.mismatches).toEqual([]);
    expect(saved()[0]!.log!.map((item) => item.t)).toEqual(["u", "c", "u", "m", "r"]);

    await reopen();
    expect(api.calls).toHaveLength(1);
    expect(textOf(log())).toContain("配合を作る相談のようです。");
    expect(userBubbles()).toEqual(["熱伝導率 0.1 以下の断熱コンクリートを作りたい", "ガイドモードで進める"]);
    expect(panelOptions()).toEqual(["B:C=4.5:1", "P:C=6:1", "P:C=5.3:1"]);
  });

  it("古い形（操作だけを残した）の会話は、作り直せるところまで作り、API を呼ばない", async () => {
    const api = scriptedApi([]);
    await mountPage(api.fetchImpl);
    window.localStorage.setItem(
      HISTORY_KEY,
      JSON.stringify([
        {
          id: "old-1",
          title: "コンクリートの配合",
          decided: null,
          start: "sim",
          actions: [{ t: "mode", v: "sim" }, { t: "field", v: "コンクリート" }, { t: "choice", v: "高い断熱がほしい" }],
          updatedAt: 1,
        },
      ]),
    );
    window.dispatchEvent(new StorageEvent("storage", { key: HISTORY_KEY }));
    click(document.querySelector('#side-history-list [data-history-action="open"][data-history-id="old-1"]'));
    await settle();
    expect(api.calls).toHaveLength(0);
    expect(textOf(log())).toContain("この会話は、ここから先を作り直せませんでした。");
    expect(document.querySelector('[data-view="simulate"]')?.classList.contains("is-restoring")).toBe(false);
  });

  it("壊れた保存（回答の形が違う）は、一覧に出さない", async () => {
    await mountPage(scriptedApi([]).fetchImpl);
    window.localStorage.setItem(
      HISTORY_KEY,
      JSON.stringify([{ id: "bad", title: "壊れた会話", decided: null, start: "search", actions: [], log: [{ t: "r", v: { broken: true } }], updatedAt: 1 }]),
    );
    window.dispatchEvent(new StorageEvent("storage", { key: HISTORY_KEY }));
    expect(document.querySelectorAll("#side-history-list .side-history__item")).toHaveLength(0);
  });

  it("保存の合計が大きくなったら、古い会話から消す（いまの会話は残る）", async () => {
    const steps = scenario("highInsulation");
    const api = scriptedApi(steps);
    await mountPage(api.fetchImpl);
    const big = "あ".repeat(200_000);
    window.localStorage.setItem(
      HISTORY_KEY,
      JSON.stringify(
        Array.from({ length: 20 }, (_, index) => ({
          id: `old-${index}`,
          title: `古い会話 ${index}`,
          decided: null,
          start: "search",
          actions: [],
          log: [{ t: "u", v: big }],
          updatedAt: 100 - index,
        })),
      ),
    );
    click(document.querySelector("#guide-toggle"));
    await settle();
    const list = saved();
    expect(JSON.stringify(list).length).toBeLessThanOrEqual(2_500_000);
    expect(list.length).toBeLessThan(21);
    // いまの会話（先頭）は残り、消えたのは、古い順
    expect(list[0]!.log!.some((item) => item.t === "r")).toBe(true);
    expect(list.at(-1)!.title).toMatch(/^古い会話 /);
    expect(list.map((item) => item.title)).not.toContain("古い会話 19");
  });

  it("最初の画面でボタンを押さずに文を打っても、分野の問いが会話に残り、開き直しても同じに見える", async () => {
    const [start] = scenario("highInsulation");
    const answer = { ...start!.response, reply: { kind: "chat", headline: "断熱コンクリートは、軽い骨材を使うコンクリートです。" }, steps: [], trail: [] };
    let calls = 0;
    await mountPage(async () => {
      calls += 1;
      return new Response(JSON.stringify(calls === 1 ? start!.response : answer), { status: 200, headers: { "content-type": "application/json" } });
    });
    click(document.querySelector("#guide-start"));
    await settle();
    await typeText("断熱コンクリートの特徴は？");
    const messages = () => [...log().querySelectorAll(".chat-msg")].map(textOf);
    const before = messages();
    expect(before.slice(0, 2)).toEqual(["MixSim: 何の配合を考えますか？", "あなた: 断熱コンクリートの特徴は？"]);

    await reopen();
    expect(messages()).toEqual(before);
  });

  it("題が変わらなければ、保存は 1 回の回答につき 1 回だけで、開き直しただけでは書き込まない", async () => {
    const steps = [...scenario("materials"), ...scenario("materials")];
    await mountPage(scriptedApi(steps).fetchImpl);
    const setItem = vi.spyOn(Storage.prototype, "setItem");
    const writes = () => setItem.mock.calls.filter(([key]) => key === HISTORY_KEY).length;
    const text = steps[0]!.input.text!;
    await typeText(text);
    // 最初の回答は、回答と題で 2 回
    expect(writes()).toBe(2);
    expect(saved()[0]!.title).toBe(text);

    setItem.mockClear();
    await typeText(text);
    expect(writes()).toBe(1);
    expect(saved()[0]!.log!.filter((item) => item.t === "r")).toHaveLength(2);

    setItem.mockClear();
    await reopen();
    expect(writes()).toBe(0);
    expect(userBubbles()).toEqual([text, text]);
    setItem.mockRestore();
  });
});
