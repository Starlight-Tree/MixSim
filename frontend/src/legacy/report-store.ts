"use strict";

/* 保存したレポート（localStorage だけに保存。ログインも DB も使わない）。ガイドモードの「OK」で出たレポートの回答（TurnResponse）を、
   そのまま残す。開くときは API を呼ばずに、残した回答から紙を作り直す。PDF は、残した状態を API に送って作る（guide-view.ts）。
   会話の履歴（history.ts）とは別の置き場で、履歴を消してもレポートは残る。ほかのファイルに依存しない（読み込みの順を気にしなくてよい） */

import { isRecord } from "./turn-util.ts";
import type { TurnResponse } from "./chat-types.ts";

const REPORTS_KEY = "mixsim-reports";
// 超えたら古いものから消す
const REPORT_LIMIT = 20;
const REPORTS_MAX_CHARS = 1_500_000;

type SavedReport = { id: string; savedAt: number; data: TurnResponse };

// 保存できないときの置き場
let fallback: SavedReport[] | null = null;

// 保存したものは、描く前に、最低限の形だけ確かめる（壊れた保存で画面が止まらないように）
const isSavedReport = (item: unknown): item is SavedReport =>
  isRecord(item) &&
  typeof item.id === "string" &&
  Number.isFinite(item.savedAt) &&
  isRecord(item.data) &&
  isRecord(item.data.reply) &&
  item.data.reply.kind === "guide_report" &&
  typeof item.data.reply.headline === "string" &&
  Array.isArray(item.data.reply.blocks) &&
  isRecord(item.data.state);

// 新しい順
function loadReports(): SavedReport[] {
  if (fallback) return fallback;
  try {
    const saved: unknown = JSON.parse(window.localStorage.getItem(REPORTS_KEY) ?? "[]");
    return Array.isArray(saved) ? saved.filter(isSavedReport) : [];
  } catch {
    return [];
  }
}

function storeReports(reports: SavedReport[]) {
  let kept = reports.slice(0, REPORT_LIMIT);
  let text = JSON.stringify(kept);
  while (text.length > REPORTS_MAX_CHARS && kept.length > 1) {
    kept = kept.slice(0, -1);
    text = JSON.stringify(kept);
  }
  try {
    window.localStorage.setItem(REPORTS_KEY, text);
    fallback = null;
  } catch {
    fallback = kept;
  }
}

// いま出したレポートを、先頭（新しい順）に足す
function saveReport(data: TurnResponse): SavedReport {
  const saved: SavedReport = { id: `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`, savedAt: Date.now(), data };
  storeReports([saved, ...loadReports()]);
  return saved;
}

function deleteReport(id: string) {
  storeReports(loadReports().filter((item) => item.id !== id));
}

export type { SavedReport };
export { loadReports, saveReport, deleteReport };
