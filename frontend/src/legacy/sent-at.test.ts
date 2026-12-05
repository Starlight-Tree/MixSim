import { describe, expect, it } from "vitest";
import { formatSentAt, parseSentAt } from "./sent-at.ts";

// 端末のタイムゾーンで出すので、時刻は端末の時計（ローカル）で組む
const local = (y: number, m: number, d: number, h: number, min: number) => new Date(y, m - 1, d, h, min).toISOString();
const NOW = new Date(2026, 11, 5, 16, 46);

describe("formatSentAt（会話の間の時刻。DocuNavi と同じ書式）", () => {
  it("今日・昨日・今年の日付・去年以前の年つき。時は 0 埋めせず、分は 2 桁", () => {
    expect(formatSentAt(local(2026, 12, 5, 4, 6), NOW)).toBe("今日 4:06");
    expect(formatSentAt(local(2026, 12, 5, 21, 2), NOW)).toBe("今日 21:02");
    expect(formatSentAt(local(2026, 12, 4, 20, 41), NOW)).toBe("昨日 20:41");
    expect(formatSentAt(local(2026, 11, 14, 21, 2), NOW)).toBe("11月14日 21:02");
    expect(formatSentAt(local(2025, 11, 14, 21, 2), NOW)).toBe("2025年11月14日 21:02");
  });

  it("月をまたぐ昨日（前の月の末日）も昨日", () => {
    expect(formatSentAt(local(2026, 11, 30, 23, 59), new Date(2026, 11, 1, 0, 5))).toBe("昨日 23:59");
  });

  it("読めない値は null", () => {
    expect(formatSentAt("いつか", NOW)).toBeNull();
  });
});

describe("parseSentAt", () => {
  it("読める ISO 8601 だけを返す", () => {
    expect(parseSentAt("2026-12-05T07:46:00.000Z")).toBe("2026-12-05T07:46:00.000Z");
    expect(parseSentAt("いつか")).toBeUndefined();
    expect(parseSentAt(12345)).toBeUndefined();
    expect(parseSentAt(undefined)).toBeUndefined();
  });
});
