import { describe, expect, it } from "vitest";
import { secondsToJstMidnight, waitText } from "./turn-util.ts";

describe("waitText（待ち時間の文）", () => {
  it("秒・分・時間にそろえ、切り上げる", () => {
    expect(waitText(8)).toBe("あと約 8 秒");
    expect(waitText(0)).toBe("あと約 1 秒");
    expect(waitText(59.2)).toBe("あと約 1 分");
    expect(waitText(90)).toBe("あと約 2 分");
    expect(waitText(3600)).toBe("あと約 1 時間");
    expect(waitText(19200)).toBe("あと約 5 時間 20 分");
  });
});

describe("secondsToJstMidnight（次の日本時間の 0 時まで）", () => {
  it("日本時間の 23 時なら 1 時間、日本時間の 0 時ちょうどなら 1 日", () => {
    expect(secondsToJstMidnight(Date.UTC(2026, 11, 2, 14, 0, 0))).toBe(3600);
    expect(secondsToJstMidnight(Date.UTC(2026, 11, 2, 15, 0, 0))).toBe(86400);
    expect(secondsToJstMidnight(Date.UTC(2026, 11, 2, 14, 59, 30))).toBe(30);
  });
});
