"use strict";

/* 「レポート」タブ: 保存したレポートの一覧と、開いた紙。保存は report-store.ts、紙は guide-view.ts の createReportStage（会話に出す紙と同じ）。
   一覧は新しい順で、1 件ずつ開く・削除（2 段階）。開いた紙の「↓」は、残した状態を API に送って PDF を作る */

import "./history.ts"; // 読み込みの順（main.ts を参照。simulate.ts が、1 つ前のファイルの次に読み込む）
import { createIcon } from "./script.ts";
import { createElement, find } from "./dom.ts";
import { createReportStage } from "./guide-view.ts";
import { TRASH_PATH } from "./history.ts";
import { deleteReport, loadReports } from "./report-store.ts";
import type { SavedReport } from "./report-store.ts";
import { formatSentAt } from "./sent-at.ts";
import { listOf } from "./turn-util.ts";

// 開いている紙・削除を確かめている行
let openedId: string | null = null;
let confirmingId: string | null = null;

const BACK_PATH = "M12 4.5 6.5 10l5.5 5.5";

// 保存したレポートがあれば、会話を始める前の画面でも、「レポート」タブを出す（CSS: data-has-reports）
function refreshReportTab() {
  find("#tab-reports").parentElement?.toggleAttribute("data-has-reports", loadReports().length > 0);
}

const titleOf = (saved: SavedReport) => saved.data.reply.detail || saved.data.reply.headline;

// 数と単位の間などで折り返さない
const wrapSafe = (text: string) => text.replace(/(\d) (?=m|N|L)|(\S) (?=以[上下])/g, "$1$2 ");

function createRow(saved: SavedReport) {
  const item = createElement("li", "report-list__item");
  const open = createElement("button", "report-list__open");
  open.type = "button";
  const at = formatSentAt(new Date(saved.savedAt).toISOString(), new Date()) ?? "";
  open.append(
    createElement("span", "report-list__name", wrapSafe(titleOf(saved))),
    createElement("span", "report-list__meta", `${at}　${wrapSafe(listOf(saved.data.reply.premise).join("／"))}`),
  );
  open.addEventListener("click", () => {
    openedId = saved.id;
    renderReports();
    window.scrollTo(0, 0);
  });
  item.append(open);
  if (confirmingId === saved.id) {
    const confirm = createElement("span", "report-list__confirm");
    const remove = createElement("button", "report-list__small report-list__small--danger", "削除する");
    remove.type = "button";
    remove.addEventListener("click", () => {
      deleteReport(saved.id);
      confirmingId = null;
      renderReports();
    });
    const cancel = createElement("button", "report-list__small", "やめる");
    cancel.type = "button";
    cancel.addEventListener("click", () => {
      confirmingId = null;
      renderReports();
    });
    confirm.append(remove, cancel);
    item.append(confirm);
  } else {
    const trash = createElement("button", "report-list__delete");
    trash.type = "button";
    trash.title = "削除";
    trash.setAttribute("aria-label", `「${titleOf(saved)}」を削除`);
    trash.append(createIcon(18, TRASH_PATH));
    trash.addEventListener("click", () => {
      confirmingId = saved.id;
      renderReports();
    });
    item.append(trash);
  }
  return item;
}

function renderReports() {
  const root = find<HTMLElement>("#report-list");
  const reports = loadReports();
  refreshReportTab();
  const opened = reports.find((item) => item.id === openedId);
  if (!opened) openedId = null;
  if (opened) {
    const back = createElement("button", "report-list__back");
    back.type = "button";
    back.append(createIcon(18, BACK_PATH), "レポートの一覧");
    back.addEventListener("click", () => {
      openedId = null;
      renderReports();
    });
    root.replaceChildren(back, createReportStage(opened.data));
    return;
  }
  if (reports.length === 0) {
    root.replaceChildren(createElement("p", "report-list__empty", "レポートはまだありません。ガイドモードで配合を決めて「OK」を選ぶと、ここに残ります。"));
    return;
  }
  const list = createElement("ul", "report-list__items");
  list.append(...reports.map(createRow));
  root.replaceChildren(list);
}

// 回答のレポートを保存したとき（chat-api.ts）
document.addEventListener("mixsim:report-saved", refreshReportTab);
refreshReportTab();

export { renderReports, refreshReportTab };
