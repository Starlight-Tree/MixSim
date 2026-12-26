// @vitest-environment jsdom
// 測定値の登録と取り消しの画面。API（POST・DELETE /api/measurements）だけを偽物にして、送る本文・誤りの出し方・読み直したあとの表示を見る
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { ApiData } from "../lib/api-types.ts";
import type { TurnResponse } from "./chat-types.ts";
import { choose, click, lastBot, loadPage, mountPage, sampleData, settle, textOf, typeText } from "./fixtures/test-page.ts";

const SAVED_KEY = "mixsim-measure-saved";

beforeEach(() => {
  // jsdom には、dialog の開閉がない
  const dialogs = HTMLDialogElement.prototype as { show: () => void; close: () => void };
  dialogs.show = function (this: HTMLDialogElement) {
    this.setAttribute("open", "");
  };
  dialogs.close = function (this: HTMLDialogElement) {
    this.removeAttribute("open");
  };
  window.localStorage.clear();
  window.sessionStorage.clear();
  // 読み直しは jsdom にないので、出る警告を消す（呼ばれたことは、残した知らせで見る）
  vi.spyOn(console, "error").mockImplementation(() => {});
  vi.useFakeTimers({ toFake: ["Date"], now: new Date("2026-12-26T03:00:00Z") });
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

type Sent = { url: string; method: string; body: Record<string, unknown> | null };
// 決めた応答を返す、偽の API
function fakeApi(...answers: { status: number; body?: unknown }[]) {
  const sent: Sent[] = [];
  const fetchImpl = async (url: unknown, init?: RequestInit) => {
    sent.push({ url: String(url), method: init?.method ?? "GET", body: init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : null });
    const answer = answers.shift();
    if (!answer) throw new TypeError("つながらない");
    return new Response(answer.status === 204 ? null : JSON.stringify(answer.body ?? {}), { status: answer.status });
  };
  return { fetchImpl, sent };
}

const detail = () => document.querySelector<HTMLDialogElement>("#detail")!;
const title = () => textOf(detail().querySelector("#detail-title")!);
const button = (label: string, root: ParentNode = detail()) => [...root.querySelectorAll("button")].filter((item) => textOf(item) === label).pop();
const openMix = (id: number) => click(document.querySelector(`.row-opener[data-detail="mix:${id}"]`));
const input = (id: string) => detail().querySelector<HTMLInputElement>(`#measure-${id}`)!;
function fill(id: string, value: string) {
  input(id).value = value;
  input(id).dispatchEvent(new Event("input", { bubbles: true }));
}
const errors = () => [...detail().querySelectorAll(".measure-error")].map(textOf);
const rowsOf = (table: Element) => [...table.querySelectorAll("tr")].map((row) => [...row.children].map(textOf));
const press = (target: Element, type: string) => target.dispatchEvent(new MouseEvent(type, { bubbles: true, button: 0 }));

function fillSample() {
  ["1.12", "1.08", "1.10"].forEach((value, index) => fill(`strength-${index + 1}-1`, value));
  fill("gravity-1", "0.434");
  fill("conductivity-1", "0.092");
}

// P:C=6:1 に、見本の値を登録したあとの API の応答
function registeredData(mixedOn = "2026-11-28"): ApiData {
  const data = sampleData();
  const mix = data.mixes[0]!;
  const source = mix.batches[0]!;
  const specimens = [1, 2, 3, 4].map((no) => ({ id: 91 + no, curing_condition_id: 1, specimen_no: no, shape: no < 4 ? "円柱 φ100×200 mm" : "平板 300×300×50 mm" }));
  mix.batches.push({
    ...source, id: 8, batch_no: 2, mixed_on: mixedOn, room_temperature_c: null, absorbed_water_kg: 7.802, specimens, registered: true,
    results: [{ test_method_id: 4, value: 15 }, { test_method_id: 5, value: 24.9 }, { test_method_id: 6, value: 0.68 }],
  });
  const row = (specimen: number, method: number, state: string, value: number, temperature: number | null = null) => ({
    id: 1000 + data.testResults.length, specimen_id: specimen, test_method_id: method, age_days: 28, moisture_state: state, value, test_temperature_c: temperature,
  });
  [1.12, 1.08, 1.1].forEach((value, index) => data.testResults.push(row(92 + index, 1, "湿潤", value)));
  data.testResults.push(row(95, 3, "絶乾", 0.434), row(95, 2, "絶乾", 0.092, 23));
  return data;
}

describe("入口", () => {
  it("許可のない人には、登録も取り消しも出さない", async () => {
    await loadPage(fakeApi().fetchImpl, { data: registeredData() });
    openMix(1);
    expect(detail().open).toBe(true);
    expect(detail().querySelectorAll(".batch")).toHaveLength(2);
    expect(button("測定値を登録")).toBeUndefined();
    expect(button("この記録を取り消す")).toBeUndefined();
  });

  it("許可した人には、配合の詳細の、いちばん上の表の下に出す。取り消しは、画面から登録した記録だけに出す。材料の詳細には出さない", async () => {
    await loadPage(fakeApi().fetchImpl, { data: registeredData(), canRegister: true });
    openMix(1);
    expect(detail().querySelector(".facts + .measure-entry button")?.textContent).toBe("測定値を登録");
    expect([...detail().querySelectorAll(".batch")].map((batch) => Boolean(button("この記録を取り消す", batch)))).toEqual([false, true]);
    click(document.querySelector('.app-rail [data-section="materials"]'));
    click(document.querySelector(".row-opener"));
    expect(button("測定値を登録")).toBeUndefined();
  });
});

describe("登録", () => {
  it("配合と前回の記録から、練った日・体積・量が入る。必ず入れるのは 3 つで、任意の空欄は送らない", async () => {
    const api = fakeApi({ status: 201, body: { mix_id: 1, batch_id: 8, batch_no: 2 } });
    await loadPage(api.fetchImpl, { canRegister: true });
    openMix(1);
    click(button("測定値を登録"));
    expect(title()).toBe("測定値を登録");
    expect(textOf(detail())).toContain("架空の値を入れます。実際の測定値は入れません。");
    expect([input("mixed-on").value, input("mixed-on").max, input("volume").value, input("air").placeholder]).toEqual(["2026-11-28", "2026-11-28", "40", "目標 24.6"]);
    expect([0, 1, 2, 3].map((index) => input(`amount-${index}`).value)).toEqual(["4.399", "9.997", "12.800", "4.806"]);
    expect(textOf(detail().querySelector(".measure-fixed")!)).toBe("0.68");

    fillSample();
    click(button("登録する"));
    await settle();
    expect(api.sent).toHaveLength(1);
    const { entry_id: entryId, ...body } = api.sent[0]!.body!;
    expect(entryId).toMatch(/^[0-9a-f-]{36}$/);
    expect(api.sent[0]).toMatchObject({ url: "/api/measurements", method: "POST" });
    expect(body).toEqual({
      mix_id: 1,
      batch: {
        mixed_on: "2026-11-28", fresh_volume_l: 40,
        amounts: [{ material_id: 5, amount: 4.399 }, { material_id: 1, amount: 9.997 }, { material_id: 2, amount: 12.8 }, { material_id: 6, amount: 4.806 }],
      },
      tests: [{ curing_id: 1, age_days: 28, strengths: [1.12, 1.08, 1.1], dry_gravity: 0.434, conductivity: 0.092 }],
    });

    // 読み直したあと: 配合マスタの同じ配合の詳細を開き、平均の前と後を、いちばん上に 1 回だけ出す
    await loadPage(api.fetchImpl, { data: registeredData(), canRegister: true });
    expect(title()).toBe("パーライトコンクリート（P:C=6:1）");
    const notice = detail().querySelector("#detail-body > :first-child")!;
    expect(notice.className).toBe("measure-saved");
    expect(textOf(notice.querySelector("p")!)).toBe("測定値を登録しました。");
    expect(rowsOf(notice.querySelector("table")!)).toEqual([
      ["水中 28 日の平均", "登録の前", "今"], ["圧縮強度 (N/mm²)", "1.00", "1.06"], ["絶乾比重 (−)", "0.430", "0.432"], ["熱伝導率 23℃ (W/(m·K))", "0.090", "0.091"],
    ]);
    expect(document.querySelector("#status")?.textContent).toBe("測定値を登録しました。");
    expect(window.sessionStorage.getItem(SAVED_KEY)).toBeNull();
    openMix(1);
    expect(detail().querySelector(".measure-saved")).toBeNull();
    await loadPage(api.fetchImpl, { data: registeredData(), canRegister: true });
    expect(detail().open).toBe(false);
  });

  it("誤りは欄の下に出し、送らない。直した欄の誤りは消える", async () => {
    const api = fakeApi();
    await loadPage(api.fetchImpl, { canRegister: true });
    openMix(1);
    click(button("測定値を登録"));
    fillSample();
    fill("gravity-1", "4.34");
    fill("conductivity-1", "");
    fill("amount-0", "5");
    click(button("登録する"));
    await settle();
    expect(api.sent).toHaveLength(0);
    expect(errors()).toEqual(["生比重 0.695 より小さい値を入れてください。", "熱伝導率を入れてください。", "配合の比率なら 4.399 kg です。ずれは 5% までにしてください。"]);
    expect(textOf(detail().querySelector(".measure-count")!)).toBe("3 か所を直してください。");
    expect(detail().querySelector<HTMLDetailsElement>("details.table-view")!.open).toBe(true);
    expect(document.activeElement).toBe(input("gravity-1"));
    expect(input("gravity-1").getAttribute("aria-describedby")).toBe(detail().querySelector(".measure-error")!.id);
    fill("gravity-1", "0.434");
    expect(errors()).toEqual(["熱伝導率を入れてください。", "配合の比率なら 4.399 kg です。ずれは 5% までにしてください。"]);
    expect(input("gravity-1").hasAttribute("aria-invalid")).toBe(false);
    // 直すたびに、下の帯の数も減る。全部直せば消える
    const count = () => [...detail().querySelectorAll(".measure-count")].map(textOf);
    expect(count()).toEqual(["2 か所を直してください。"]);
    fill("conductivity-1", "0.092");
    fill("amount-0", "4.4");
    expect(count()).toEqual([]);
  });

  it("API が断った項目も、その欄の下に出す。強度の番号は、空欄を飛ばして数える", async () => {
    const api = fakeApi({ status: 400, body: { detail: "入力が正しくありません", fields: { "tests[0].strengths[1]": "0.01〜150 の値を入れてください。", mix_id: "登録できません。" } } });
    await loadPage(api.fetchImpl, { canRegister: true });
    openMix(1);
    click(button("測定値を登録"));
    fillSample();
    fill("strength-2-1", "");
    click(button("登録する"));
    await settle();
    expect(errors()).toEqual(["0.01〜150 の値を入れてください。"]);
    expect([1, 2, 3].map((order) => input(`strength-${order}-1`).hasAttribute("aria-invalid"))).toEqual([false, false, true]);
    // 欄のない項目は、下の帯に出す
    expect(textOf(detail().querySelector(".measure-count")!)).toBe("登録できません。");
  });

  it("失敗しても入力は残り、押し直しは同じ番号で送る。もう登録されていれば、登録できたとして開き直す", async () => {
    const api = fakeApi(
      { status: 500 }, { status: 401 }, { status: 403 }, { status: 404 }, { status: 409, body: { code: "same_mix", mix_id: 1 } }, { status: 503 },
      { status: 409, body: { code: "already_registered", mix_id: 1 } },
    );
    await loadPage(api.fetchImpl, { canRegister: true });
    openMix(1);
    click(button("測定値を登録"));
    fillSample();
    const retry = "登録できませんでした。入力は残っています。もう一度「登録する」を押してください。";
    for (const text of [
      retry, "ログインが切れました。入力は残っています。ログイン（別のタブ）", "登録する権限がありません。", "見つかりません。画面を読み直してください。",
      "同じ配合がもうあります。配合マスタから登録してください。", retry,
    ]) {
      click(button("登録する"));
      await settle();
      expect(textOf(detail().querySelector(".measure-alert")!)).toBe(text);
      expect(input("gravity-1").value).toBe("0.434");
      const link = detail().querySelector<HTMLAnchorElement>(".measure-alert a");
      if (link) expect([link.getAttribute("href"), link.target]).toEqual(["/login", "_blank"]);
    }
    expect(window.sessionStorage.getItem(SAVED_KEY)).toBeNull();
    click(button("登録する"));
    await settle();
    expect(new Set(api.sent.map(({ body }) => body!.entry_id)).size).toBe(1);
    expect(JSON.parse(window.sessionStorage.getItem(SAVED_KEY)!)).toMatchObject({ mixId: 1, notice: "測定値を登録しました。" });
  });

  it("応答が届かなかったあとに値を直して押し直し、前の値で登録されていたら、そう知らせる", async () => {
    const resend = async (...first: { status: number }[]) => {
      window.sessionStorage.clear();
      const api = fakeApi(...first, { status: 409, body: { code: "already_registered", mix_id: 1 } });
      await loadPage(api.fetchImpl, { canRegister: true });
      openMix(1);
      click(button("測定値を登録"));
      fillSample();
      click(button("登録する"));
      await settle();
      fill("strength-1-1", "2.5");
      click(button("登録する"));
      await settle();
      return (JSON.parse(window.sessionStorage.getItem(SAVED_KEY)!) as { notice: string }).notice;
    };
    const warning = "前に押したときの値で、もう登録されています。直した値と違うときは、この記録を取り消して、登録し直してください。";
    expect(await resend({ status: 504 })).toBe(warning);
    // API が断った分は、登録されていない
    expect(await resend({ status: 400 })).toBe("測定値を登録しました。");
  });

  it("送っている間は、続けて押しても 1 回だけ送る", async () => {
    const api = fakeApi({ status: 500 }, { status: 500 });
    await loadPage(api.fetchImpl, { canRegister: true });
    openMix(1);
    click(button("測定値を登録"));
    fillSample();
    click(button("登録する"));
    click(button("登録する"));
    expect(button("やめる")!.disabled).toBe(true);
    await settle();
    expect(api.sent).toHaveLength(1);
    expect(button("登録する")!.disabled).toBe(false);
  });

  it("体積を変えると、手で直していない量が変わる。材齢を変えると、手で直していない練った日が変わる", async () => {
    await loadPage(fakeApi().fetchImpl, { canRegister: true });
    openMix(1);
    click(button("測定値を登録"));
    fill("amount-2", "6.5");
    fill("volume", "20");
    expect([0, 1, 2, 3].map((index) => input(`amount-${index}`).value)).toEqual(["2.200", "4.999", "6.5", "2.403"]);
    expect(textOf(detail().querySelector("details .note")!)).toBe("この配合の 20 L 分です。体積を変えると、量も変わります。水には、パーライトが吸う分を含みます。");
    fill("volume", "");
    expect(input("amount-0").value).toBe("2.200");
    expect(textOf(detail().querySelector(".measure-fixed")!)).toBe("—");
    click(button("7 日"));
    expect([input("mixed-on").value, input("mixed-on").max]).toEqual(["2026-12-19", "2026-12-19"]);
    fill("mixed-on", "2026-12-01");
    click(button("28 日"));
    expect([input("mixed-on").value, input("mixed-on").max]).toEqual(["2026-12-01", "2026-11-28"]);
  });

  it("養生と材齢の組は 4 つまで足せて、足した組は外せる。同じ組が 2 つあれば、誤りにする", async () => {
    const api = fakeApi({ status: 201, body: { mix_id: 1, batch_id: 8, batch_no: 2 } });
    await loadPage(api.fetchImpl, { canRegister: true });
    openMix(1);
    click(button("測定値を登録"));
    fillSample();
    const more = () => button("別の養生・材齢も入れる")!;
    for (let count = 0; count < 3; count += 1) click(more());
    expect(more().parentElement!.hidden).toBe(true);
    const chosen = () => [...detail().querySelectorAll(".measure-test")].map((test) => [...test.querySelectorAll('[aria-pressed="true"]')].map(textOf).join(" "));
    expect(chosen()).toEqual(["水中 28 日", "水中 7 日", "気中 28 日", "気中 7 日"]);
    click(button("この組を外す"));
    click(button("この組を外す"));
    expect(more().parentElement!.hidden).toBe(false);
    expect(chosen()).toEqual(["水中 28 日", "水中 7 日"]);
    fill("strength-1-2", "0.7");
    fill("gravity-2", "0.43");
    fill("conductivity-2", "0.09");
    const second = detail().querySelectorAll(".measure-test")[1]!;
    click(button("28 日", second));
    click(button("登録する"));
    await settle();
    expect(errors()).toEqual(["同じ養生と材齢の組が、もうあります。"]);
    click(button("気中", second));
    expect(errors()).toEqual([]);
    click(button("登録する"));
    await settle();
    expect((api.sent[0]!.body!.tests as { curing_id: number; age_days: number }[]).map((test) => [test.curing_id, test.age_days])).toEqual([[1, 28], [2, 28]]);
    expect(JSON.parse(window.sessionStorage.getItem(SAVED_KEY)!).before).toHaveLength(2);
  });

  it("入力の途中は、外側・別の行・画面の切り替えで閉じない。「やめる」で詳細に戻る", async () => {
    await loadPage(fakeApi().fetchImpl, { canRegister: true });
    openMix(1);
    click(button("測定値を登録"));
    fill("gravity-1", "0.434");
    press(document.body, "pointerdown");
    press(document.body, "pointerup");
    openMix(2);
    click(document.querySelector('.app-rail [data-section="properties"]'));
    expect(title()).toBe("測定値を登録");
    expect(input("gravity-1").value).toBe("0.434");
    // 畳むと、下の帯も隠れる。別の行を押すと、入力に戻る
    click(document.querySelector("#detail-toggle"));
    expect(detail().querySelector<HTMLElement>(".measure-foot")!.hidden).toBe(true);
    click(document.querySelector('.app-rail [data-section="mixes"]'));
    openMix(2);
    expect(detail().querySelector<HTMLElement>(".measure-foot")!.hidden).toBe(false);
    click(button("やめる"));
    expect(title()).toBe("パーライトコンクリート（P:C=6:1）");
    expect(detail().querySelector(".measure-foot")).toBeNull();
    expect(detail().classList.contains("is-form")).toBe(false);
    press(document.body, "pointerdown");
    press(document.body, "pointerup");
    expect(detail().open).toBe(false);
  });
});

describe("取り消し", () => {
  const openCancel = () => {
    openMix(1);
    click(button("この記録を取り消す"));
  };

  it("何が消えて、平均がどう戻るかを見せてから消す", async () => {
    const api = fakeApi({ status: 401 }, { status: 404 }, { status: 409 }, { status: 204 });
    await loadPage(api.fetchImpl, { data: registeredData(), canRegister: true });
    openCancel();
    expect(title()).toBe("記録の取り消し");
    expect(textOf(detail().querySelector(".measure-ask")!)).toBe("2 回目（2026年11月28日）の記録を消します。元には戻せません。");
    expect(rowsOf(detail().querySelector("table")!)).toEqual([
      ["水中 28 日の平均", "今", "取り消したあと"], ["圧縮強度 (N/mm²)", "1.06", "1.00"], ["絶乾比重 (−)", "0.432", "0.430"], ["熱伝導率 23℃ (W/(m·K))", "0.091", "0.090"],
    ]);
    expect(textOf(detail().querySelector(".note")!)).toBe("ほかの養生・材齢の平均と、1 m³ の量は変わりません。");
    for (const text of ["ログインが切れました。ログイン（別のタブ）", "見つかりません。画面を読み直してください。", "サンプルデータの記録は、取り消せません。"]) {
      click(button("取り消す"));
      await settle();
      expect(textOf(detail().querySelector(".measure-alert")!)).toBe(text);
    }
    click(button("取り消す"));
    await settle();
    expect(api.sent.at(-1)).toEqual({ url: "/api/measurements/8", method: "DELETE", body: null });

    await loadPage(api.fetchImpl, { canRegister: true });
    expect(title()).toBe("パーライトコンクリート（P:C=6:1）");
    expect(textOf(detail().querySelector(".measure-saved .card-main")!)).toBe("記録を取り消しました。");
    expect(detail().querySelector(".measure-saved table")).toBeNull();
    expect(document.querySelector("#status")?.textContent).toBe("記録を取り消しました。");
  });

  it("1 m³ の量が変わるときは、どの記録の値に戻るかを書く。前の記録のほうが新しければ、変わらない", async () => {
    const changed = (mixedOn: string) => {
      const data = registeredData(mixedOn);
      const batch = data.mixes[0]!.batches[1]!;
      batch.materials = batch.materials.map((row) => (row.material_id === 5 ? { ...row, amount: 4.6, mass_kg: 4.6 } : row));
      return data;
    };
    await loadPage(fakeApi().fetchImpl, { data: changed("2026-11-28"), canRegister: true });
    openCancel();
    expect(textOf(detail().querySelector(".note")!)).toBe("1 m³ の量は、1 回目の記録の値に戻ります。");
    await loadPage(fakeApi().fetchImpl, { data: changed("2026-10-01"), canRegister: true });
    openCancel();
    expect(textOf(detail().querySelector(".note")!)).toBe("ほかの養生・材齢の平均と、1 m³ の量は変わりません。");
  });

  it("新しい配合の最後の記録なら、配合も消えることを書く。読み直したあと、消えた配合は開かない", async () => {
    const data = registeredData();
    const [seed, added] = data.mixes[0]!.batches;
    data.mixes[0]!.batches = [seed!];
    data.mixes.push({ ...data.mixes[0]!, id: 8, name: "パーライトコンクリート（P:C=5:1）", base_mix_id: null, batches: [{ ...added!, batch_no: 1 }] });
    const api = fakeApi({ status: 204 });
    await loadPage(api.fetchImpl, { data, canRegister: true });
    openMix(8);
    click(button("この記録を取り消す"));
    expect(textOf(detail().querySelector(".measure-ask")!)).toBe("1 回目（2026年11月28日）の記録を消します。この配合も、一覧から消えます。元には戻せません。");
    expect(rowsOf(detail().querySelector("table")!)[1]).toEqual(["圧縮強度 (N/mm²)", "1.10", "—"]);
    expect(detail().querySelector(".note")).toBeNull();
    click(button("取り消す"));
    await settle();
    await loadPage(api.fetchImpl, { canRegister: true });
    expect(detail().open).toBe(false);
    expect(document.querySelector("#status")?.textContent).toBe("記録と配合を取り消しました。");
  });
});

describe("提案の配合からの登録", () => {
  const state = { mode: "search", done: false, step: null, design: null, recent_mix_ids: [], shown_keys: [], candidates: [], last_result: null };
  // P:C=5:1・水セメント比 61%・空気量 20% の、API の回答（登録の値だけ）
  const answer = (over: Partial<NonNullable<TurnResponse["reply"]["new_mix"]>> = {}): TurnResponse => ({
    understood: [], steps: [], state,
    reply: {
      kind: "prediction", headline: "P:C=5:1 の予測です。", detail: "", premise: [], blocks: [], refs: [{ type: "mix", id: 2, text: "配合マスタ: P:C=4.5:1" }], actions: [],
      new_mix: {
        aggregate_id: 5, cement_id: 1, ratio: 5, water_cement_pct: 61, air_content_pct: 20,
        materials: [
          { material_id: 5, ratio: 36.52, unit_kg_per_m3: 106.128 }, { material_id: 1, ratio: 100, unit_kg_per_m3: 290.602 },
          { material_id: 2, ratio: 61, unit_kg_per_m3: 177.267 }, { material_id: 6, ratio: 0.05, unit_kg_per_m3: 0.145301 },
        ],
        ...over,
      },
    },
  });
  const ask = async (canRegister: boolean, response: TurnResponse, ...answers: { status: number; body?: unknown }[]) => {
    const api = fakeApi({ status: 200, body: response }, ...answers);
    await mountPage(api.fetchImpl, { canRegister });
    await typeText("P:C=5:1 なら？");
    return api;
  };

  it("リンクは、許可した人にだけ、予測の回答のいちばん下に出す。登録の値がない回答には出さない", async () => {
    await ask(false, answer());
    expect(button("この配合で測定値を登録", lastBot())).toBeUndefined();
    const { new_mix: _none, ...reply } = answer().reply;
    await ask(true, { ...answer(), reply });
    expect(button("この配合で測定値を登録", lastBot())).toBeUndefined();
    await ask(true, answer());
    expect(textOf(lastBot().querySelector(".search-answer > :last-child")!)).toBe("この配合で測定値を登録");
    await expect(choose("この配合で測定値を登録")).rejects.toThrow(); // 会話を進めるボタンではない
  });

  it("同じ小窓に、配合の名前が増える。量った水だけを追加で入れて、新しい配合と一緒に送る", async () => {
    const api = await ask(true, answer(), { status: 201, body: { mix_id: 8, batch_id: 8, batch_no: 1 } });
    click(button("この配合で測定値を登録", lastBot()));
    expect(title()).toBe("新しい配合の測定値を登録");
    expect(input("name").value).toBe("パーライトコンクリート（P:C=5:1）");
    expect([...detail().querySelectorAll(".measure-facts dd")].map(textOf)).toEqual(["真珠岩パーライト", "普通ポルトランドセメント", "61%", "20%"]);
    expect([0, 1, 3].map((index) => input(`amount-${index}`).value)).toEqual(["4.245", "11.624", "5.589"]);
    expect(input("water").value).toBe("");
    expect(textOf(detail())).toContain("水セメント比 61% の水は 7.091 kg です。パーライトが吸う分も足した、量った水の量を入れます。");
    expect(textOf(detail().querySelector(".measure-fixed")!)).toBe("—");
    fill("strength-1-1", "1.46");
    fill("gravity-1", "0.482");
    fill("conductivity-1", "0.101");
    click(button("登録する"));
    await settle();
    expect(errors()).toEqual(["量った水を入れてください。"]);
    fill("water", "13.1");
    expect(textOf(detail().querySelector(".measure-fixed")!)).toBe("0.724");
    click(button("登録する"));
    await settle();
    expect(api.sent.at(-1)!.body).toMatchObject({
      new_mix: { name: "パーライトコンクリート（P:C=5:1）", aggregate_id: 5, cement_id: 1, ratio: 5, water_cement_pct: 61, air_content_pct: 20 },
      batch: { amounts: [{ material_id: 5, amount: 4.245 }, { material_id: 1, amount: 11.624 }, { material_id: 2, amount: 13.1 }, { material_id: 6, amount: 5.589 }] },
    });
    expect(api.sent.at(-1)!.body).not.toHaveProperty("mix_id");
    expect(JSON.parse(window.sessionStorage.getItem(SAVED_KEY)!)).toEqual({ mixId: 8, text: "新しい配合と測定値を登録しました。", notice: "新しい配合と測定値を登録しました。", before: [] });
    expect(window.sessionStorage.getItem("mixsim-screen")).toBe("mix-list");
  });

  it("入力の途中でリンクを押しても、入れた値は消えず、入力の小窓に戻る", async () => {
    await ask(true, answer());
    click(button("この配合で測定値を登録", lastBot()));
    fill("gravity-1", "0.482");
    fill("water", "13.1");
    click(document.querySelector("#detail-toggle"));
    click(button("この配合で測定値を登録", lastBot()));
    expect(detail().querySelector<HTMLElement>(".measure-foot")!.hidden).toBe(false);
    expect([input("gravity-1").value, input("water").value]).toEqual(["0.482", "13.1"]);
    click(button("やめる"));
    click(button("この配合で測定値を登録", lastBot()));
    expect(input("gravity-1").value).toBe("");
  });

  it("取り消されて一覧にない配合の参照は、押せない文にする", async () => {
    const gone = answer();
    gone.reply.refs = [{ type: "mix", id: 8, text: "配合マスタ: P:C=5:1" }];
    await ask(true, gone);
    expect(textOf(lastBot().querySelector(".search-refs")!)).toBe("参照配合マスタ: P:C=5:1（今の一覧にありません）");
    expect(lastBot().querySelector(".search-ref")).toBeNull();
  });

  it("同じ名前の配合があれば、名前の初めの値に、水セメント比も入れる。「やめる」は、小窓を閉じる", async () => {
    await ask(true, answer({ ratio: 6, water_cement_pct: 55 }));
    click(button("この配合で測定値を登録", lastBot()));
    expect(input("name").value).toBe("パーライトコンクリート（P:C=6:1・水セメント比 55%）");
    click(button("やめる"));
    expect(detail().open).toBe(false);
  });
});
