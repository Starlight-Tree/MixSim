"use strict";

/* 自分の発言の時刻（ISO 8601）の検証と、会話の間に出す表示（DocuNavi と同じ書式）。画面にも通信にも依存しない */

// 読める ISO 8601 の文字列だけを返す（保存した値を、使う前に確かめる）
function parseSentAt(value: unknown): string | undefined {
  return typeof value === "string" && !Number.isNaN(Date.parse(value)) ? value : undefined;
}

function sameDay(a: Date, b: Date) {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();
}

// 分は 2 桁、時は桁をそろえない（「4:46」。「04:46」にしない）
function clock(at: Date) {
  return `${at.getHours()}:${String(at.getMinutes()).padStart(2, "0")}`;
}

// 「今日 21:02」「昨日 20:41」「11月14日 21:02」「2025年11月14日 21:02」。端末のタイムゾーン。読めない値は null
function formatSentAt(iso: string, now: Date): string | null {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return null;
  const time = clock(at);
  if (sameDay(at, now)) return `今日 ${time}`;
  if (sameDay(at, new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1))) return `昨日 ${time}`;
  const date = `${at.getMonth() + 1}月${at.getDate()}日`;
  return at.getFullYear() === now.getFullYear() ? `${date} ${time}` : `${at.getFullYear()}年${date} ${time}`;
}

export { parseSentAt, formatSentAt };
