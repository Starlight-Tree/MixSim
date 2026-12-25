// @vitest-environment jsdom
// 発話から作る相談を読み取る部分。画面のデータを読むので、画面を作ってから読み込む
import { afterEach, describe, expect, it, vi } from "vitest";
import { mountPage } from "./fixtures/test-page.ts";

afterEach(() => vi.unstubAllGlobals());

describe("parseRequest（発話 → 配合・作る量・目標）", () => {
  it("小数点から始まる数（.5）を、5 と読まない", async () => {
    await mountPage(async () => new Response("{}", { status: 500 }));
    const { parseRequest } = await import("./request-parser.ts");
    expect(parseRequest(".5 m3 作りたい").quantity).toEqual({ method: "volume", volume: 0.5 });
    expect(parseRequest("20 m2 を厚さ .5 cm で").quantity).toEqual({ method: "area", area: 20, thickness: 5 });
    expect(parseRequest("強度 .5 で作りたい").target).toEqual({ strength: 0.5 });
    // ふつうの小数は、そのまま
    expect(parseRequest("0.5 m3 作りたい").quantity).toEqual({ method: "volume", volume: 0.5 });
    expect(parseRequest("10.5 m3 作りたい").quantity).toEqual({ method: "volume", volume: 10.5 });
  });
});
