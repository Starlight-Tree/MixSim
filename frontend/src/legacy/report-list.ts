"use strict";

/* 「レポート」タブ: 今の会話で出したレポートの一覧と、開いた紙。レポートは会話の記録（history.ts の reportsOfChat）に残り、
   タブは会話ごとに分かれる（会話を消すと、レポートも消える）。紙は guide-view.ts の createReportStage（会話に出す紙と同じ）。
   一覧は新しい順で、1 件ずつ開く。開いた紙の「↓」は、残した状態を API に送って PDF を作る */

import "./history.ts"; // 読み込みの順（main.ts を参照。simulate.ts が、1 つ前のファイルの次に読み込む）
import { createIcon } from "./script.ts";
import { createElement, find } from "./dom.ts";
import { createReportSheet, createReportStage } from "./guide-view.ts";
import { reportsOfChat } from "./history.ts";
import type { TurnBlock, TurnResponse } from "./chat-types.ts";
import { formatSentAt } from "./sent-at.ts";
import { listOf } from "./turn-util.ts";

// 開いている紙（会話の記録の回答。会話を開き直すと別の物になり、一覧に戻る）
let opened: TurnResponse | null = null;

const BACK_PATH = "M12 4.5 6.5 10l5.5 5.5";

// 今の会話にレポートがあるときだけ、「レポート」タブを出す（CSS: data-has-reports）
function refreshReportTab() {
  find("#tab-reports").parentElement?.toggleAttribute("data-has-reports", reportsOfChat().length > 0);
}

const titleOf = (data: TurnResponse) => data.reply.detail || data.reply.headline;

// 一覧の見出し: 何のシミュレーションかが分かるよう、いちばん新しいレポートの題を出す（複数なら「ほか N 件」）
const captionOf = (reports: TurnResponse[]) => `シミュレーション: ${titleOf(reports[0]!)}${reports.length > 1 ? ` ほか ${reports.length - 1} 件` : ""}`;

// 数と単位の間などで折り返さない
const wrapSafe = (text: string) => text.replace(/(\d) (?=m|N|L)|(\S) (?=以[上下])/g, "$1$2\u00a0");

// 一覧の説明文: 物性（目標があれば、その判定つき）と、買う金額の合計。値は、残した回答の表の文字をそのまま使う
function summaryOf(data: TurnResponse) {
  const blocks = listOf(data.reply.blocks);
  const tableOf = (id: string) => listOf(blocks.find((block) => block.id === id)?.children).find((child: TurnBlock) => child.type === "table");
  const parts = listOf(tableOf("properties")?.rows).flatMap((row) => {
    const [label, value, goal, mark] = row.map((cell) => cell.t);
    if (!label || !value || value === "—") return [];
    const name = label.replace(/\s*\(.*$/, "");
    return [goal && goal !== "—" ? `${name} ${value}（目標 ${goal}${mark ? ` ${mark}` : ""}）` : `${name} ${value}`];
  });
  const total = listOf(tableOf("weigh")?.rows).at(-1)?.at(-1)?.t;
  if (total && total !== "—") parts.push(`買う金額 ${total} 円`);
  return parts.join("　");
}

const DOCUMENT_PATH = "M6 3.5h5.5L15 7v9.5H6zM11.5 3.5V7H15M8.5 10.5h4M8.5 13h4";

// 紙の縮小表示（会話に出す紙と同じものを、小さく写す。触れない）
function createThumb(data: TurnResponse) {
  const thumb = createElement("span", "report-list__thumb");
  thumb.setAttribute("aria-hidden", "true");
  thumb.setAttribute("inert", "");
  thumb.append(createReportSheet(data));
  return thumb;
}

function createRow(data: TurnResponse) {
  const item = createElement("li", "report-list__item");
  const body = createElement("div", "report-list__body");
  const icon = createElement("span", "report-list__icon");
  icon.append(createIcon(16, DOCUMENT_PATH));
  const source = createElement("span", "report-list__source");
  const at = (data.at && formatSentAt(data.at, new Date())) || "";
  source.append(icon, createElement("span", "", "シミュレーションレポート"), createElement("span", "report-list__time", at));
  const premise = createElement("p", "report-list__premise", wrapSafe(listOf(data.reply.premise).join("／")));
  // 題を押すと開く（行全体を、題のボタンの ::after で押せるようにする）
  const title = createElement("h3", "report-list__title");
  const open = createElement("button", "report-list__open", wrapSafe(titleOf(data)));
  open.type = "button";
  open.addEventListener("click", () => {
    opened = data;
    renderReports();
    window.scrollTo(0, 0);
  });
  title.append(open);
  body.append(source, premise, title, createElement("p", "report-list__summary", summaryOf(data)));
  item.append(body, createThumb(data));
  return item;
}

function renderReports() {
  const root = find<HTMLElement>("#report-list");
  const reports = reportsOfChat();
  refreshReportTab();
  // 開いた紙が、今の会話のレポートでなくなったら（会話を開き直した）、一覧に戻る
  if (opened && !reports.includes(opened)) opened = null;
  if (opened) {
    const back = createElement("button", "report-list__back");
    back.type = "button";
    back.append(createIcon(18, BACK_PATH), "レポートの一覧");
    back.addEventListener("click", () => {
      opened = null;
      renderReports();
    });
    root.replaceChildren(back, createReportStage(opened));
    return;
  }
  if (reports.length === 0) {
    root.replaceChildren(createElement("p", "report-list__empty", "この会話には、まだレポートがありません。ガイドモードで配合を決めて「OK」を選ぶと、ここに残ります。"));
    return;
  }
  const list = createElement("ul", "report-list__items");
  list.append(...reports.map(createRow));
  root.replaceChildren(createElement("p", "report-list__caption", captionOf(reports)), list);
}

// 会話が変わった・レポートが増えたとき（history.ts）。タブを出し直し、「レポート」のタブを見ているなら一覧も描き直す
document.addEventListener("mixsim:reports-changed", () => {
  refreshReportTab();
  if (!find<HTMLElement>('[data-view="reports"]').hidden) renderReports();
});
// 読み込み時には、history.ts の状態（会話の記録）を読まない: この読み込みは、history.ts の本体より先に走る（循環。タブは、会話が始まってから出す）

export { renderReports, refreshReportTab };
