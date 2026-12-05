// @vitest-environment jsdom
// 会話の左端の目印: 自分の発言ごとに 1 本。押すと、その発言（時刻の表示があればそこ）へ移動する
import { afterEach, describe, expect, it, vi } from "vitest";
import { mountPage, scriptedApi, settle, textOf } from "./fixtures/test-page.ts";
import { play, scenario } from "./fixtures/walk.ts";

afterEach(() => {
  vi.unstubAllGlobals();
  document.querySelectorAll(".chat-rail").forEach((rail) => rail.remove());
});

// 目印は、変わったあとの次のフレームでまとまって作り直す
const frame = () => new Promise((resolve) => setTimeout(resolve, 60));
const rail = () => document.querySelector<HTMLElement>(".chat-rail")!;
const ticks = () => [...rail().querySelectorAll<HTMLButtonElement>(".chat-rail__tick")];

describe("会話の左端の目印", () => {
  it("発言が 3 つ未満のうちは出さず、3 つ以上で、発言ごとに 1 本出る（名前と読み上げつき）", async () => {
    const first = scriptedApi(scenario("highInsulation"));
    await mountPage(first.fetchImpl);
    await frame();
    expect(rail().hidden).toBe(true);

    await play("highInsulation", { api: first, to: 5 });
    await settle();
    await frame();
    const bubbles = [...document.querySelectorAll("#chat-log .chat-msg--user")];
    expect(bubbles.length).toBeGreaterThanOrEqual(3);
    expect(rail().hidden).toBe(false);
    expect(ticks()).toHaveLength(bubbles.length);
    ticks().forEach((tick, index) => {
      const text = textOf(bubbles[index]!).replace(/^あなた:\s*/, "");
      expect(tick.title).toBe(text);
      expect(tick.getAttribute("aria-label")).toBe(`${index + 1} 番目の発言へ移動: ${text}`);
    });
    expect(rail().getAttribute("aria-label")).toBe("会話の発言");
  });

  it("押すと、その発言の前の時刻の表示（なければ発言）へ移動する。動きは、OS の設定に従う", async () => {
    const first = scriptedApi(scenario("highInsulation"));
    await mountPage(first.fetchImpl);
    await play("highInsulation", { api: first, to: 4 });
    await settle();
    await frame();
    const scroll = vi.fn();
    const original = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = function (this: Element, options?: boolean | ScrollIntoViewOptions) {
      scroll(this, options);
    };
    try {
      const bubbles = [...document.querySelectorAll<HTMLElement>("#chat-log .chat-msg--user")];
      vi.stubGlobal("matchMedia", () => ({ matches: false }));
      ticks()[1]!.click();
      const target = scroll.mock.calls.at(-1)![0] as HTMLElement;
      const before = bubbles[1]!.previousElementSibling!;
      expect(target).toBe(before.classList.contains("chat-time") ? before : bubbles[1]);
      expect(scroll.mock.calls.at(-1)![1]).toEqual({ block: "start", behavior: "smooth" });

      vi.stubGlobal("matchMedia", () => ({ matches: true }));
      ticks()[2]!.click();
      expect(scroll.mock.calls.at(-1)![1]).toEqual({ block: "start", behavior: "auto" });
    } finally {
      Element.prototype.scrollIntoView = original;
    }
  });

  it("新しい会話にすると、目印は消える（発言が 3 つ未満）", async () => {
    const first = scriptedApi(scenario("highInsulation"));
    await mountPage(first.fetchImpl);
    await play("highInsulation", { api: first, to: 5 });
    await frame();
    expect(rail().hidden).toBe(false);
    document.querySelector<HTMLElement>("#new-chat")!.click();
    await settle();
    await frame();
    expect(rail().hidden).toBe(true);
    expect(ticks()).toHaveLength(0);
  });
});
