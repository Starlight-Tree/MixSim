// 録った通しの道を、画面から順にたどる道具（ガイドモードのテストが共有する）。画面（jsdom）に出た文・表の行・ボタンの数を、録った回答と照らす
import { expect } from "vitest";
import type { TurnResponse } from "../chat-types.ts";
import { SCENARIOS, buttons, choose, click, clickTrail, lastBot, log, mountPage, scriptedApi, settle, textOf, trailTexts, typeText } from "./test-page.ts";
import type { Step } from "./test-page.ts";

const scenario = (name: string) => {
  const found = SCENARIOS[name];
  if (!found) throw new Error(`録った通しの道がありません: ${name}`);
  return found.steps;
};

const trail = () => document.querySelector<HTMLElement>("#chat-trail")!;
const labelsOf = (response: TurnResponse, group: string) => (response.reply.actions ?? []).filter((action) => (action.group ?? "follow") === group).map((action) => action.label);
const panelOptions = () => [...document.querySelectorAll<HTMLElement>("#chat-panel-slot button.chat-option")].map((button) => textOf(button.querySelector(".chat-option-text")?.firstChild ?? button));
const followUps = () => [...document.querySelectorAll<HTMLElement>("#chat-log .chat-follow-ups button")].map(textOf);
const userBubbles = () => [...document.querySelectorAll("#chat-log .chat-msg--user")].map((message) => textOf(message).replace(/^あなた:\s*/, ""));
const dividers = () => [...document.querySelectorAll("#chat-log .chat-divider")].map(textOf);
const titles = (root: ParentNode) => [...root.querySelectorAll("h3.report-title")].map(textOf);

// 1 つの回答が、画面に出ているか（種類ごとの、主な文・表の行・ボタンの数）
function expectShown(step: Step) {
  const { response, label } = step;
  const { reply } = response;
  const kind = reply.kind ?? "";
  // 「新しい会話で始める」は、新しい会話（空の画面）から始まるので、吹き出しは残らない
  if (label !== null && step.input.op?.type !== "new_design") expect(userBubbles().pop()).toBe(label);
  const text = textOf(lastBot() ?? log());

  // 処理（実際に行った件数）は、回答の前の吹き出し
  const steps = response.steps ?? [];
  if (steps.length) {
    const runs = [...document.querySelectorAll<HTMLElement>("#chat-log details.chat-run")];
    const run = runs[runs.length - 1]!;
    // 「完了 0.1 秒 · 3 件の処理」。時間は、画面で測った値（古い履歴の回答にはない）
    expect(textOf(run.querySelector(".chat-run__label")!)).toBe("完了");
    expect(textOf(run.querySelector(".chat-run__count")!)).toBe(`${steps.length} 件の処理`);
    expect(textOf(run.querySelector(".chat-run__time")!)).toMatch(/^\d+(\.\d)? 秒$/);
    expect([...run.querySelectorAll(".chat-step-title")].map(textOf)).toEqual(steps.map((item) => item.title));
    steps.forEach((item, index) => {
      const code = run.querySelectorAll("li")[index]!.querySelector("pre.chat-code--calc");
      expect(Boolean(code)).toBe(Boolean(item.lines?.length));
      (item.lines ?? []).forEach(({ term, text: formula }) => expect(code!.textContent).toContain(`${term}\t${formula}`));
    });
  }
  (reply.notices ?? []).forEach((notice) => expect(textOf(log())).toContain(notice));

  if (kind === "guide_question") {
    if (response.state.step === "field" && !log().querySelector(".chat-msg")) {
      expect(buttons().map((item) => item.label)).toEqual(labelsOf(response, "choice"));
    } else {
      expect(text).toContain(reply.question);
      expect(panelOptions()).toEqual(labelsOf(response, "choice"));
      (reply.actions ?? []).filter((action) => action.sub).forEach((action) => expect(textOf(document.querySelector("#chat-panel-slot")!)).toContain(action.sub!));
      if (reply.detail) expect(textOf(document.querySelector("#chat-panel-slot .chat-question-note")!)).toBe(reply.detail);
      const other = document.querySelector<HTMLInputElement>("#chat-panel-slot .chat-option--other input");
      expect(other?.placeholder ?? null).toBe(reply.prompt?.placeholder ? reply.prompt.placeholder : null);
    }
  } else if (kind === "guide_candidates") {
    const table = (reply.blocks ?? []).find((block) => block.id === "candidates");
    expect(text).toContain(reply.headline);
    if (table) {
      const rows = [...lastBot().querySelectorAll(".candidate")];
      expect(rows).toHaveLength(table.rows!.length);
      expect(rows.map((row) => textOf(row.querySelector(".candidate-name")!))).toEqual(table.rows!.map((row) => row[0]!.t));
      expect(lastBot().querySelectorAll(".candidate-value.is-best")).toHaveLength(table.rows!.flat().filter((cell) => cell.best).length);
      expect(lastBot().querySelectorAll(".candidate-column")).toHaveLength(table.columns!.length - 1);
      (reply.premise ?? []).forEach((line) => expect(text).toContain(line));
    }
    expect(panelOptions()).toEqual(labelsOf(response, "choice"));
    expect(followUps()).toEqual(labelsOf(response, "follow"));
  } else if (kind === "guide_result") {
    const report = lastBot().querySelector(".report--mix")!;
    expect(textOf(report.querySelector(".report-summary")!)).toContain(reply.headline);
    const weigh = reply.blocks![0]!.children!.find((block) => block.type === "table")!;
    expect(report.querySelectorAll("table.weigh-table tbody tr")).toHaveLength(weigh.rows!.length);
    expect(report.querySelectorAll("table.weigh-table thead th")).toHaveLength(weigh.columns!.length);
    // 物性は、結果と目標を同じ行に並べた表（目標のある項目は ✓・✕）。名前のマスの補足は、名前の下に出る
    const properties = reply.blocks![1]!.children!.find((block) => block.type === "table")!;
    expect([...report.querySelectorAll("table[aria-label='物性と目標'] tbody tr")].map((row) => [...row.children].map(textOf))).toEqual(
      properties.rows!.map((row) => row.map((cell) => cell.t)),
    );
    weigh.rows!.forEach((row, index) => {
      const sub = row[0]!.sub;
      const cell = report.querySelectorAll("table.weigh-table tbody tr")[index]!.children[0]!;
      if (sub) expect(textOf(cell.querySelector(".cell-sub")!)).toBe(sub);
      else expect(cell.querySelector(".cell-sub")).toBeNull();
    });
    if (reply.question) {
      expect(textOf(document.querySelector("#chat-panel-slot .chat-panel__head")!)).toContain(reply.question);
      expect(panelOptions()).toEqual(labelsOf(response, "choice"));
    }
    // 続く節（直したあとの変わる点・2 配合の間の根拠）は、畳まずに並ぶ
    expect(titles(report)).toEqual(reply.blocks!.map((block) => block.title));
    expect(report.querySelector("details.report-more")).toBeNull();
    expect(followUps()).toEqual(labelsOf(response, "follow"));
  } else if (kind === "guide_notice") {
    if (reply.headline) expect(text).toContain(reply.headline);
    expect([...document.querySelectorAll("#chat-log .chat-actions button, #chat-log .chat-follow-ups button")].map(textOf)).toEqual(
      (reply.actions ?? []).map((action) => action.label),
    );
  } else {
    // 通常の会話の回答
    expect(text).toContain(reply.headline);
    expect(followUps()).toEqual((reply.actions ?? []).map((action) => action.label));
  }
  if (reply.divider) expect(dividers().pop()).toBe(reply.divider);
  if (kind.startsWith("guide_")) {
    expect(trailTexts()).toEqual((response.trail ?? []).map((item) => item.text));
    // 決めた内容の帯は、レポートを出したら隠れる
    expect(trail().hidden).toBe(kind === "guide_report" || !(response.trail ?? []).length);
  }
}

// 録った通しの道を、画面から順にたどる（ボタンを押す・数値を入力する）。from から（0 はガイドのアイコンから）
async function play(name: string, options: { from?: number; to?: number; api?: ReturnType<typeof scriptedApi> } = {}) {
  const steps = scenario(name);
  const api = options.api ?? scriptedApi(steps);
  if (!options.api) await mountPage(api.fetchImpl);
  for (let index = options.from ?? 0; index < (options.to ?? steps.length); index += 1) {
    const step = steps[index]!;
    const before = api.calls.length;
    const { input } = step;
    if (input.type === "text") await typeText(input.text!);
    else if (step.label === null) {
      click(document.querySelector("#guide-toggle"));
      await settle();
    } else if (buttons().some((item) => item.label === step.label)) await choose(step.label);
    else if ([...document.querySelectorAll<HTMLButtonElement>("#chat-trail button")].some((button) => button.title === step.label)) {
      await clickTrail(step.label.replace(/を直す$/, ""));
    } else await typeText(step.label);
    expect(api.calls.length, `${name} の ${index} 番目で、API が 1 回呼ばれる`).toBe(before + 1);
    expect(api.mismatches, `${name} の ${index} 番目`).toEqual([]);
    expectShown(step);
  }
  return api;
}

export { scenario, trail, labelsOf, panelOptions, followUps, userBubbles, dividers, titles, expectShown, play };
