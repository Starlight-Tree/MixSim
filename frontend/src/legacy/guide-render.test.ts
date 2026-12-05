// @vitest-environment jsdom
// 回答の描画だけを確かめる（API は呼ばない）。録った全部の回答が落ちずに描けることと、サーバーからの文字が要素にならないこと（XSS）
import { afterEach, describe, expect, it, vi } from "vitest";
import type { TurnBlock, TurnResponse } from "./chat-types.ts";
import { SCENARIOS, mountPage, scriptedApi, textOf, typeText } from "./fixtures/test-page.ts";

afterEach(() => {
  vi.unstubAllGlobals();
});

const allResponses = () => Object.values(SCENARIOS).flatMap((scenario) => scenario.steps.map((step) => structuredClone(step.response)));

function blockTypes(blocks: TurnBlock[] | null | undefined): string[] {
  return (blocks ?? []).flatMap((block) => [block.type, ...blockTypes(block.children)]);
}

const renderer = async () => (await import("./chat-api.ts")).renderResponse;

describe("全部の回答の描画", () => {
  it("録った回答（reply.kind と blocks の全種類）を、落ちずに描く", async () => {
    await mountPage(scriptedApi([]).fetchImpl);
    const renderResponse = await renderer();
    const responses = allResponses();
    expect(new Set(responses.map((response) => response.reply.kind))).toEqual(
      new Set(["guide_question", "guide_candidates", "guide_result", "guide_report", "guide_notice", "search_result", "mix_lookup", "material_lookup"]),
    );
    // 録った回答が使う部品は、画面が扱う全種類
    expect(new Set(responses.flatMap((response) => blockTypes(response.reply.blocks)))).toEqual(
      new Set(["table", "facts", "notes", "summary", "paragraph", "note", "section", "strength_curve", "conductivity_chart"]),
    );
    expect(new Set(responses.flatMap((response) => (response.reply.actions ?? []).map((action) => action.group ?? "none")))).toEqual(
      new Set(["choice", "follow", "none"]),
    );
    expect(responses.some((response) => (response.reply.notices ?? []).length > 0 || response.reply.prompt)).toBe(true);
    for (const response of responses) {
      expect(() => renderResponse(response)).not.toThrow();
    }
    // 計算の式（steps[].lines）・決めた内容の帯・区切りも出ている
    expect(document.querySelectorAll("#chat-log pre.chat-code--calc").length).toBeGreaterThan(0);
    expect(document.querySelectorAll("#chat-log .chat-divider").length).toBeGreaterThan(0);
    // 決めた内容の帯は、ガイドの設計がある回答に付いてくる（なければ空になる）
    expect(document.querySelector("#chat-trail")?.children.length).toBe(0);
    renderResponse(structuredClone(SCENARIOS.highInsulation!.steps[3]!.response));
    expect([...document.querySelectorAll("#chat-trail button")].map(textOf)).toEqual(["コンクリート", "熱伝導率 0.1 以下", "圧縮強度 0.5 以上"]);
  });

  it("処理の見出しは「完了 2s」。時間は整数の秒（1 秒未満も 1s）、1 分以上は分と秒。測っていない（古い履歴）ときは時間を出さない", async () => {
    await mountPage(scriptedApi([]).fetchImpl);
    const renderResponse = await renderer();
    const base = structuredClone(SCENARIOS.highInsulation!.steps.find((step) => (step.response.steps ?? []).length > 0)!.response);
    const heads = [2300, 13_000, 65_000, 120_000, 0, undefined].map((ms) => {
      document.querySelector("#chat-log")!.replaceChildren();
      renderResponse({ ...structuredClone(base), ...(ms === undefined ? {} : { ms }) });
      const run = document.querySelector("#chat-log details.chat-run")!;
      return run.querySelector(".chat-run__time") ? textOf(run.querySelector(".chat-run__time")!) : null;
    });
    expect(heads).toEqual(["2s", "13s", "1m 5s", "2m", "1s", null]);
  });

  it("処理のない回答（質問など）も、時間があれば「完了 2s」の 1 行を出す（開く矢印はなし）。時間がなければ・最初の画面なら、何も出さない", async () => {
    await mountPage(scriptedApi([]).fetchImpl);
    const renderResponse = await renderer();
    const question = SCENARIOS.highInsulation!.steps.find((step) => step.response.reply.kind === "guide_question" && !(step.response.steps ?? []).length)!.response;
    const shown = (ms: number | undefined, bubbles: boolean) => {
      const log = document.querySelector("#chat-log")!;
      log.replaceChildren();
      // 会話が始まっている（吹き出しがある）か、最初の画面か
      if (bubbles) log.append(Object.assign(document.createElement("div"), { className: "chat-msg chat-msg--user" }));
      renderResponse({ ...structuredClone(question), ...(ms === undefined ? {} : { ms }) });
      return [...log.querySelectorAll(".chat-run")].map((run) => `${run.tagName}:${textOf(run)}`);
    };
    expect(shown(2300, true)).toEqual(["DIV:完了2s"]);
    expect(shown(undefined, true)).toEqual([]);
    expect(shown(2300, false)).toEqual([]);
  });

  it("決めた内容の帯は、レポートを出したら隠れ、そのあとの通常の回答でも戻らない", async () => {
    await mountPage(scriptedApi([]).fetchImpl);
    const renderResponse = await renderer();
    renderResponse(structuredClone(SCENARIOS.highInsulation!.steps[3]!.response));
    const trail = document.querySelector<HTMLElement>("#chat-trail")!;
    expect(trail.hidden).toBe(false);
    renderResponse(structuredClone(SCENARIOS.report!.steps.at(-1)!.response));
    expect(trail.hidden).toBe(true);
    const search = Object.values(SCENARIOS).flatMap((scenario) => scenario.steps).find((step) => step.response.reply.kind === "search_result")!;
    renderResponse({ ...structuredClone(search.response), trail: structuredClone(SCENARIOS.highInsulation!.steps[3]!.response.trail) });
    expect(trail.hidden).toBe(true);
  });

  it("画面の骨組みが動く間に出た回答の数値の文字は、返ってきた t をそのまま使う（画面は計算しない）", async () => {
    await mountPage(scriptedApi([]).fetchImpl);
    const renderResponse = await renderer();
    const result = SCENARIOS.highInsulation!.steps.at(-1)!.response;
    renderResponse(structuredClone(result));
    const weigh = result.reply.blocks![0]!.children!.find((block) => block.type === "table")!;
    const shown = [...document.querySelectorAll("#chat-log table.weigh-table tbody tr")].map((row) => [...row.children].map(textOf));
    // 名前のマスは、名前（t）の下に補足（sub）が続く
    expect(shown).toEqual(weigh.rows!.map((row) => row.map((cell, index) => (index === 0 ? cell.t + (cell.sub ?? "") : cell.t))));
    // レポートの強度の図の点の名前も、返ってきた t
    const report = SCENARIOS.report!.steps.at(-1)!.response;
    renderResponse(structuredClone(report));
    const curve = report.reply.blocks!.find((block) => block.id === "strength")!.children!.find((block) => block.type === "strength_curve")!.strength!;
    const labels = [...document.querySelectorAll("#chat-log svg text.point-label")].map(textOf);
    curve.known.forEach((point) => expect(labels).toContain(point.t));
    // 断熱性の図の点の名前と軸の題も、返ってきた文字
    const chart = report.reply.blocks!.find((block) => block.id === "conductivity")!.children!.find((block) => block.type === "conductivity_chart")!.conductivity!;
    const texts = [...document.querySelectorAll("#chat-log svg text")].map(textOf);
    chart.points.forEach((point) => expect(texts).toContain(point.name));
    expect(texts).toContain(chart.x_title);
    expect(texts).toContain(chart.y_title);
    expect(chart.points.filter((point) => point.selected)).toHaveLength(1);
  });
});

// サーバーからの文字に混ぜる、HTML と見える文字列
const POISON = "<img src=x onerror=alert(1)><b>x</b><script>alert(2)</script>";
const POISONED_KEYS = new Set(["headline", "detail", "question", "divider", "placeholder", "hint", "label", "sub", "title", "text", "t", "term", "name", "heading", "unit", "front", "premise", "notices", "x_title", "y_title", "xt", "yt"]);

// 表示される文字（キー: POISONED_KEYS）に、POISON を足す。op・kind・state・id・key などの、API が決めた符号は変えない
function poison(value: unknown, key = ""): unknown {
  if (typeof value === "string") return POISONED_KEYS.has(key) ? `${value}${POISON}` : value;
  if (Array.isArray(value)) return value.map((item) => poison(item, key));
  if (value && typeof value === "object") {
    return Object.fromEntries(
      Object.entries(value).map(([name, item]) => [name, name === "op" || name === "state" ? item : poison(item, name)]),
    );
  }
  return value;
}

describe("XSS（サーバーからの文字は、要素にならない）", () => {
  it("返事の全部の文字（文・表・ボタン・帯・処理・図の名前）に < を含めても、要素にならず、そのまま文字で出る", async () => {
    const alert = vi.fn();
    vi.stubGlobal("alert", alert);
    await mountPage(scriptedApi([]).fetchImpl);
    const renderResponse = await renderer();
    for (const response of allResponses()) {
      renderResponse(poison(response) as TurnResponse);
    }
    // 最後に、選択肢のパネルと決めた内容の帯がある回答（候補の表）を出す
    renderResponse(poison(structuredClone(SCENARIOS.highInsulation!.steps[3]!.response)) as TurnResponse);
    const injected = "#chat-log img, #chat-log b, #chat-log script, #chat-log iframe, #chat-panel-slot img, #chat-panel-slot b, #chat-panel-slot script, #chat-trail img, #chat-trail b, #chat-trail script, [onerror]";
    expect(document.querySelectorAll(injected)).toHaveLength(0);
    expect(alert).not.toHaveBeenCalled();
    // 文字として出ている（見出し・ボタン・表のマス・帯）
    expect(textOf(document.querySelector("#chat-log")!)).toContain("<img src=x onerror=alert(1)>");
    expect(textOf(document.querySelector("#chat-trail")!)).toContain("<b>x</b>");
    expect(textOf(document.querySelector("#chat-panel-slot")!)).toContain("<script>alert(2)</script>");
    expect(document.querySelectorAll("#chat-log td, #chat-log th").length).toBeGreaterThan(0);
  });

  it("入力欄に書いた < も、自分の吹き出しで文字のまま出る", async () => {
    await mountPage(
      async () => new Response(JSON.stringify({ detail: "x", code: "invalid_request" }), { status: 400 }),
    );
    await typeText("<img src=x onerror=alert(1)>");
    expect(document.querySelector("#chat-log img")).toBeNull();
    expect(textOf(document.querySelector("#chat-log .chat-msg--user")!)).toContain("<img src=x onerror=alert(1)>");
  });
});
