// @vitest-environment jsdom
// 予測モデルの学習し直しと、版の切り替えの画面。API（/api/prediction-models）だけを偽物にして、送る要求・結果の出し方・失敗の文を見る
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { click, loadPage, sampleData, settle, textOf } from "./fixtures/test-page.ts";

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
  // 読み直しは jsdom にないので、出る警告を消す
  vi.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => vi.unstubAllGlobals());

type Answer = { status: number; body?: unknown };
// 決めた応答を返す、偽の API。応答がなければ、つながらない。hold は、放すまで返事を止める
function fakeApi(...answers: (Answer | Promise<Answer>)[]) {
  const sent: string[] = [];
  const fetchImpl = async (url: unknown, init?: RequestInit) => {
    sent.push(`${init?.method ?? "GET"} ${String(url)}`);
    const answer = await answers.shift();
    if (!answer) throw new TypeError("つながらない");
    return new Response(answer.status === 204 ? null : JSON.stringify(answer.body ?? {}), { status: answer.status });
  };
  return { fetchImpl, sent };
}

const PATH = "/api/prediction-models";
const LINK = "予測モデルを開く";
const NAME = "パーライトコンクリート（P:C=6:1）";
const detail = () => document.querySelector<HTMLDialogElement>("#detail")!;
const title = () => textOf(detail().querySelector("#detail-title")!);
const button = (label: string) => [...detail().querySelectorAll("button")].filter((item) => textOf(item) === label).pop();
const buttonNames = () => [...detail().querySelectorAll(".measure-foot button")].map(textOf);
const openMix = (id: number) => click(document.querySelector(`.row-opener[data-detail="mix:${id}"]`));
const text = (selector: string) => [...detail().querySelectorAll(selector)].map(textOf);
const rowsOf = (selector: string) => [...detail().querySelectorAll(`${selector} tr`)].map((row) => [...row.children].map(textOf));
const status = () => document.querySelector("#status")?.textContent;

// 物性の id は、圧縮強度 1・熱伝導率 2・比重 3
const version = (no: number, active: boolean, strength = 5.8) => ({
  id: no, version: String(no), description: "", active, batch_count: no - 1,
  // 日本では、翌日になる時刻
  trained_at: `2026-12-${25 + no}T16:00:00Z`,
  targets: [
    { property_id: 1, mean_error: 0.1, mean_error_pct: strength, in_range_pct: 95 },
    { property_id: 2, mean_error: 0.1, mean_error_pct: 3.5, in_range_pct: 95 },
    { property_id: 3, mean_error: 0.1, mean_error_pct: 1.6, in_range_pct: 95 },
  ],
});
const list = (pending: number, ...models: ReturnType<typeof version>[]): Answer => ({ status: 200, body: { models, pending } });
const span = (value: number, low: number, high: number) => ({ value, low, high });
const compared = (mixId: number, strength = 1.1) => ({
  mix_id: mixId,
  rows: [
    { curing_condition_id: 1, age_days: 28, property_id: 3, measured: 0.434, before: span(0.431, 0.418, 0.444), after: span(0.432, 0.421, 0.443) },
    { curing_condition_id: 1, age_days: 28, property_id: 2, measured: 0.092, before: span(0.09, 0.084, 0.097), after: span(0.091, 0.086, 0.096) },
    { curing_condition_id: 1, age_days: 28, property_id: 1, measured: strength, before: span(0.98, 0.87, 1.11), after: span(1.02, 0.92, 1.13) },
  ],
});
const switched: Answer = { status: 201, body: { model: version(2, true), previous: version(1, false), switched: true, worse: [], mixes: [compared(2), compared(1)] } };
const kept: Answer = { status: 201, body: { model: version(2, false, 7.4), previous: version(1, true), switched: false, worse: [1], mixes: [compared(1, 11)] } };

async function openModels(...answers: (Answer | Promise<Answer>)[]) {
  const api = fakeApi(...answers);
  await loadPage(api.fetchImpl, { canRegister: true });
  openMix(1);
  click(button(LINK));
  await settle();
  return api;
}

describe("入口", () => {
  it("許可した人の、断熱コンクリートの配合だけに出す", async () => {
    await loadPage(fakeApi().fetchImpl);
    openMix(1);
    expect(button(LINK)).toBeUndefined();

    await loadPage(fakeApi().fetchImpl, { canRegister: true });
    const { mixes, reference } = sampleData();
    const insulating = reference.mix_types.find((type) => type.name === "断熱コンクリート")!.id;
    for (const mix of mixes) {
      openMix(mix.id);
      expect([mix.name, Boolean(button(LINK)), Boolean(button("測定値を登録"))]).toEqual([mix.name, mix.mix_type_id === insulating, true]);
    }
  });

  it("登録と取り消しの知らせの下に、予測がまだ変わらないことと入口を出す。ほかの種類の配合の知らせには出さない", async () => {
    const other = sampleData().mixes.find((mix) => mix.mix_type_id !== 1)!.id;
    for (const [mixId, next] of [[1, ["予測は、学習し直すまで変わりません。"]], [other, []]] as [number, string[]][]) {
      window.sessionStorage.setItem("mixsim-measure-saved", JSON.stringify({ mixId, text: "記録を取り消しました。", notice: "記録を取り消しました。", before: [] }));
      await loadPage(fakeApi().fetchImpl, { canRegister: true });
      expect(text(".measure-saved .card-main")).toEqual(["記録を取り消しました。"]);
      expect(text(".measure-saved .model-next p")).toEqual(next);
      expect(detail().querySelectorAll(".measure-saved button")).toHaveLength(next.length);
    }
  });
});

describe("版の一覧", () => {
  it("使っている版・まだ入っていない登録の数・版ごとの誤差を出す。「戻る」で配合の詳細に戻る", async () => {
    const api = await openModels(list(1, version(2, true), version(1, false)));
    expect(api.sent).toEqual([`GET ${PATH}`]);
    expect(title()).toBe("予測モデル");
    expect(text(".model-facts dd")).toEqual(["版 2", "1 件"]);
    // 日付は日本の日
    expect(rowsOf(".model-versions")).toEqual([
      ["版", "圧縮強度", "絶乾比重", "熱伝導率", "使う版"],
      ["版 212/28 登録 1 件", "5.8%", "1.6%", "3.5%", "使用中"],
      ["版 112/27 登録 0 件", "5.8%", "1.6%", "3.5%", "使う"],
    ]);
    expect(detail().classList.contains("is-tall")).toBe(true);
    click(button("戻る"));
    expect(title()).toBe(NAME);
    expect(detail().classList.contains("is-tall")).toBe(false);
  });

  it("読めなければ、理由を出す。読む間に別の配合を開いたら、その中身を替えない", async () => {
    await openModels({ status: 503 });
    expect(text(".measure-alert")).toEqual(["いまは、予測を使えません。しばらくしてから、この小窓を開き直してください。"]);
    await openModels({ status: 401 });
    expect(text(".measure-alert")).toEqual(["ログインが切れました。ログイン（別のタブ）"]);

    let answer = (_: Answer) => {};
    await openModels(new Promise<Answer>((resolve) => (answer = resolve)));
    expect(text(".model-busy")).toEqual(["読み込んでいます。"]);
    openMix(2);
    const opened = title();
    answer(list(0, version(1, true)));
    await settle();
    expect(title()).toBe(opened);
    expect(opened).not.toBe("予測モデル");
  });
});

describe("学習し直し", () => {
  it("切り替わったら、登録した配合の予測（開いた配合が先）、誤差の順に出す", async () => {
    const api = await openModels(list(1, version(1, true)), switched, list(0, version(2, true), version(1, false)));
    click(button("学習し直す"));
    await settle();
    expect(api.sent.at(-1)).toBe(`POST ${PATH}`);
    expect(title()).toBe("学習の結果");
    expect(status()).toBe("版 2 に切り替えました。");
    expect(text(".model-result p")).toEqual(["版 2 に切り替えました。", "チャットの予測と提案は、版 2 の値です。"]);
    expect(text(".detail-section h3")).toEqual(["登録した配合の予測", "誤差（ずれの平均）"]);
    expect(text(".detail-section > .detail-text")[0]).toBe(NAME);
    expect(rowsOf(".model-mix").slice(0, 4)).toEqual([
      ["水中 28 日", "登録値", "版 1（前）", "版 2（新）"],
      ["圧縮強度(N/mm²)", "1.10", "0.980.87〜1.11", "1.020.92〜1.13"],
      ["絶乾比重(−)", "0.434", "0.4310.418〜0.444", "0.4320.421〜0.443"],
      ["熱伝導率 23℃(W/(m·K))", "0.092", "0.0900.084〜0.097", "0.0910.086〜0.096"],
    ]);
    expect(detail().querySelector(".model-worse")).toBeNull();
    expect(buttonNames()).toEqual(["戻る"]);
    click(button("戻る"));
    await settle();
    expect(text(".model-facts dd")).toEqual(["版 2", "0 件"]);
  });

  it("悪くなったら、切り替えなかった理由と、悪くなった物性の、幅から外れた登録値を出す。見直す記録か、確認をはさんだ切り替えに進める", async () => {
    const api = await openModels(list(1, version(1, true)), kept, { status: 204 }, list(1, version(2, true, 7.4), version(1, false)));
    click(button("学習し直す"));
    await settle();
    expect(text(".model-result p")).toEqual(["版 2 に切り替えませんでした。", "圧縮強度の誤差が大きくなったためです。予測は、版 1 のまま変わりません。"]);
    expect(text(".detail-section h3")).toEqual(["誤差（ずれの平均）", "登録した配合の予測"]);
    expect(rowsOf(".model-compare")[1]).toEqual(["圧縮強度", "5.8%", "7.4%大きくなった"]);
    expect(rowsOf(".model-mix").map((row) => row[0])).toEqual(["水中 28 日", "圧縮強度(N/mm²)"]);
    expect(text(".model-mix .model-worse")).toEqual(["11.0"]);
    expect(text(".model-hint")).toEqual(["登録した圧縮強度 11.0 は、版 1 の幅 0.87〜1.11 から外れています。打ち間違いなら、記録を取り消して登録し直します。"]);
    expect(buttonNames()).toEqual(["戻る", "登録した値を見直す"]);

    click(button("それでも版 2 を使う"));
    expect(api.sent).toHaveLength(2); // まだ切り替えない
    expect(title()).toBe("版の切り替え");
    expect(text(".measure-ask")).toEqual(["使う版を、版 1 から版 2 に切り替えます。チャットの予測と提案は、版 2 の値になります。"]);
    expect(rowsOf(".model-compare")).toEqual([
      ["項目", "版 1（使用中）", "版 2"], ["圧縮強度の誤差", "5.8%", "7.4%"], ["絶乾比重の誤差", "1.6%", "1.6%"], ["熱伝導率の誤差", "3.5%", "3.5%"], ["学習に入れた登録", "0 件", "1 件"],
    ]);
    click(button("版 2 を使う"));
    await settle();
    expect(api.sent.slice(2)).toEqual([`POST ${PATH}/2/activate`, `GET ${PATH}`]);
    expect([title(), status()]).toEqual(["予測モデル", "版 2 に切り替えました。"]);

  });

  it("「登録した値を見直す」は、配合の詳細の、外れた値の記録まで送る（いちばん新しい記録とは限らない）", async () => {
    const data = sampleData();
    const { batches } = data.mixes[0]!;
    // 2 回目が打ち間違い、3 回目が正しい値
    [11, 1.1].forEach((value, index) => {
      const id = 101 + index;
      batches.push({ ...batches[0]!, id, batch_no: index + 2, registered: true, results: [], specimens: [{ id, curing_condition_id: 1, specimen_no: 1, shape: "円柱 φ100×200 mm" }] });
      data.testResults.push({ id: 1000 + id, specimen_id: id, test_method_id: 1, age_days: 28, moisture_state: "湿潤", value, test_temperature_c: null });
    });
    await loadPage(fakeApi(list(2, version(1, true)), kept).fetchImpl, { data, canRegister: true });
    openMix(1);
    click(button(LINK));
    await settle();
    click(button("学習し直す"));
    await settle();
    const reached: Element[] = [];
    Element.prototype.scrollIntoView = function (this: Element) {
      reached.push(this);
    };
    click(button("登録した値を見直す"));
    expect(title()).toBe(NAME);
    expect(reached.map((block) => textOf(block.querySelector(".card-main")!).slice(0, 4))).toEqual(["2 回目"]);
  });

  it("登録を全部取り消したあとは、誤差だけを出す", async () => {
    const none = { ...(kept.body as object), mixes: [] };
    await openModels(list(1, version(1, true)), { status: 201, body: none });
    click(button("学習し直す"));
    await settle();
    expect(text(".detail-section h3")).toEqual(["誤差（ずれの平均）"]);
    expect(buttonNames()).toEqual(["戻る"]);
  });

  it("学習の間は、どのボタンも押せない。小窓を閉じたら、結果で開き直さない", async () => {
    let answer = (_: Answer) => {};
    const api = await openModels(list(1, version(2, true), version(1, false)), new Promise<Answer>((resolve) => (answer = resolve)));
    click(button("学習し直す"));
    click(button("学習し直す"));
    expect(text(".model-busy")).toEqual(["学習しています。数秒かかります。"]);
    expect(["戻る", "学習し直す", "使う"].map((label) => button(label)!.disabled)).toEqual([true, true, true]);
    for (const type of ["pointerdown", "pointerup"]) document.body.dispatchEvent(new MouseEvent(type, { bubbles: true, button: 0 }));
    expect(detail().open).toBe(false);
    answer(switched);
    await settle();
    expect(api.sent).toHaveLength(2);
    expect([detail().open, status()]).toEqual([false, "版 2 に切り替えました。"]);

    // 失敗も、読み上げの行に残す
    let fail = (_: Answer) => {};
    await openModels(list(1, version(1, true)), new Promise<Answer>((resolve) => (fail = resolve)));
    click(button("学習し直す"));
    openMix(2);
    fail({ status: 503 });
    await settle();
    expect(status()).toBe("学習し直しの結果を受け取れませんでした。使っている版は、予測モデルの小窓で確かめてください。");
  });

  it("始まらなかった理由は、読み直した一覧に合わせて出す", async () => {
    const refused = async (code: string, fresh: Answer) => {
      await openModels(list(0, version(1, true)), { status: 409, body: { code } }, fresh);
      click(button("学習し直す"));
      await settle();
      return [text(".model-info")[0], text(".model-facts dd")[0], button("学習し直す")!.disabled];
    };
    expect(await refused("unchanged", list(0, version(2, true), version(1, false)))).toEqual(["登録した測定値は、版 2 を学習したときから変わっていません。", "版 2", false]);
    expect(await refused("unchanged", list(1, version(2, false), version(1, true)))).toEqual([
      "いまの登録は、版 2 で学習済みです。版 2 を使うときは、一覧の「使う」を押してください。", "版 1", false,
    ]);
    expect(await refused("training", list(1, version(1, true)))).toEqual(["ほかの画面で学習しています。数秒待って、この小窓を開き直してください。", "版 1", false]);
  });

  it("失敗したら理由を出し、押し直せる", async () => {
    await openModels(list(1, version(2, true), version(1, false)), { status: 503 }, { status: 502 });
    for (const reason of [
      "いまは、予測を使えません。しばらくしてから、もう一度押してください。",
      "結果を受け取れませんでした。「戻る」を押し、この小窓を開き直して、使っている版を確かめてください。",
    ]) {
      click(button("学習し直す"));
      await settle();
      expect(text(".measure-alert")).toEqual([reason]);
      expect(["戻る", "学習し直す", "使う"].map((label) => button(label)!.disabled)).toEqual([false, false, false]);
    }
  });
});

describe("版の切り替え", () => {
  it("前の版に戻すときも、確認してから送る。失敗したら、確認の小窓に残る", async () => {
    const api = await openModels(
      list(0, version(2, true), version(1, false)), { status: 409, body: { code: "training" } }, { status: 500 }, { status: 204 }, list(1, version(2, false), version(1, true)),
    );
    click(button("使う"));
    expect(text(".measure-ask")).toEqual(["使う版を、版 2 から版 1 に戻します。チャットの予測と提案は、版 1 の値になります。"]);
    expect(text(".note")).toEqual(["登録は消えません。あとで版 2 にも戻せます。"]);
    expect(api.sent).toHaveLength(1);
    click(button("版 1 を使う"));
    await settle();
    expect(text(".measure-foot p")).toEqual(["いま学習しています。数秒待って、もう一度「版 1 を使う」を押してください。"]);
    click(button("版 1 を使う"));
    await settle();
    expect([title(), text(".measure-alert")[0]]).toEqual(["版の切り替え", "切り替えられませんでした。もう一度「版 1 を使う」を押してください。"]);
    click(button("版 1 を使う"));
    await settle();
    expect(api.sent.slice(1)).toEqual([...Array(3).fill(`POST ${PATH}/1/activate`), `GET ${PATH}`]);
    expect([title(), text(".model-facts dd")]).toEqual(["予測モデル", ["版 1", "1 件"]]);
  });
});
