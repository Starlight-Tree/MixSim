"use strict";

/* 通常の会話（検索）の入口: 自由入力は API（Go）が AI で操作に翻訳して答える。「作りたい」という発話は、ガイドモードへの案内を先に出す */

import "./propose.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import { MIXES, typeNameOf, statusLine } from "./script.ts";
import { shortMixName, createSummary } from "./report.ts";
import {
  parseRequest,
  quantityM3,
  plainNumber,
  quantityText,
  pickFrom,
} from "./plan.ts";
import type { Found } from "./plan.ts";
import { dismissPending } from "./propose.ts";
import { addChatMessage, getLastSentAt, revealChat, askButtons, setChatRepeat } from "./simulate.ts";
import { createElement, required } from "./dom.ts";
import { askTurn, startGuide } from "./chat-api.ts";
import { startOpOf } from "./guide-input.ts";
import { recordLog } from "./history.ts";
import type { Suggestion } from "./history.ts";
import type { Mix } from "./types.ts";

const SEARCH_TITLE = "何を知りたいですか？";

// 直前の回答の配合（「それを作りたい」の対象）と、断られた案内
let lastSearchMixes: Mix[] = [];
let declinedSuggestion: string | null = null;

// ほかのファイルは、import した名前に代入できない。書き換えは、次の関数で行う
function setLastSearchMixes(value: Mix[]) {
  lastSearchMixes = value;
}
function setDeclinedSuggestion(value: string | null) {
  declinedSuggestion = value;
}

const MAKE_INTENT =
  /(?:作り|つくり|打ち|打設し|施工し|断熱し|使い)たい|(?:作る|打つ)(?:には|場合|なら|予定)|(?:作ります|打ちます|施工します)|配合を(?:決め|考え|作り|提案して)|シミュレーション(?:し|を|で)|ガイドモード(?:で|に|を)/;

const isMakeIntent = (text: string, found: Found) => MAKE_INTENT.test(text) || Boolean(found.quantity);

// 「それ」は、直前の回答の配合が 1 件のときだけ
function carriedOf(text: string, found: Found): Found {
  const only = lastSearchMixes[0];
  if (!pickFrom(found) && /それ|これ|この配合|さっきの/.test(text) && lastSearchMixes.length === 1 && only) {
    return { ...found, mixId: only.id };
  }
  return found;
}

function carriedLinesOf(text: string, found: Found) {
  const lines: string[] = [];
  const pick = pickFrom(found);
  if (pick && "mixId" in pick) lines.push(`配合: ${shortMixName(required(MIXES.get(pick.mixId), `配合 ${pick.mixId}`))}`);
  else if (pick && "ratio" in pick) lines.push(`配合: P:C=${plainNumber(pick.ratio)}:1`);
  if (found.typeId !== undefined) lines.push(`種類: ${typeNameOf(found.typeId)}`);
  const { quantity, target = {} } = found;
  if (quantity) {
    if (quantityM3(quantity) !== null) lines.push(`作る量: ${quantityText(quantity)}`);
    else if (quantity.area) lines.push(`面積: ${plainNumber(quantity.area)} m²（厚さは、これから聞きます）`);
    else if (quantity.thickness) lines.push(`厚さ: ${plainNumber(quantity.thickness)} mm（面積は、これから聞きます）`);
  }
  if (target.conductivity === null) lines.push("断熱は不要");
  else if (target.conductivity !== undefined) lines.push(`熱伝導率: ${target.conductivity} 以下`);
  else if (!pick && text.includes("断熱")) lines.push("断熱が必要（どのくらいかは、これから聞きます）");
  if (target.strength !== undefined && target.strength !== null) lines.push(`圧縮強度: ${target.strength} 以上`);
  return lines;
}

const SUGGEST_LABEL = "ガイドモードで進める";

// 通常の会話で、作る相談のように読めたとき。引き継ぐ内容（読み取った分）を見せて、ガイドモードにするかを聞く
function suggestSimulation(text: string, found: Found) {
  const lines = carriedLinesOf(text, found);
  const suggestion: Suggestion = { text, lines, op: startOpOf(found), key: JSON.stringify(found) };
  // 自分の吹き出しと案内は、API の回答ではないので、ここで履歴に残す
  const at = getLastSentAt();
  recordLog([
    { t: "u", v: text, ...(at ? { at } : {}) },
    { t: "c", v: suggestion },
  ]);
  showSuggestion(suggestion);
}

function showSuggestion({ text, lines, op, key }: Suggestion) {
  const card = createElement("div", "mode-suggest");
  const list = createElement("ul");
  (lines.length ? lines : ["まだありません。最初から順に聞きます。"]).forEach((line) => list.append(createElement("li", "", line)));
  card.append(createElement("p", "mode-suggest__label", "引き継ぐ内容"), list);
  const message = addChatMessage(
    "bot",
    createSummary("配合を作る相談のようです。", "ガイドモードにすると、選択肢で順に決めて、練る材料の量まで出せます。"),
    card,
  );
  // 履歴には、選んだあとの回答と一緒に残す（askTurn）。ここでは記録しない
  askButtons(message, [
    { label: SUGGEST_LABEL, className: "chip chip--primary", record: false, onChoose: () => startGuide(op, SUGGEST_LABEL) },
    {
      label: "このまま会話する",
      record: false,
      onChoose: () => {
        declinedSuggestion = key;
        askAi(text, "このまま会話する");
      },
    },
  ]);
  setChatRepeat(null);
  revealChat(message);
  statusLine.textContent = "ガイドモードにするかを聞きました。";
}

/* ---------- 会話の流れ ---------- */

// 同じ内容を一度断られたら、案内しない
function sendSearch(text: string) {
  dismissPending();
  addChatMessage("user", text);
  const found = carriedOf(text, parseRequest(text));
  if (isMakeIntent(text, found) && JSON.stringify(found) !== declinedSuggestion) suggestSimulation(text, found);
  else askAi(text);
}

// 通常の会話の自由入力は、API（Go）が AI で操作に翻訳し、計算と表も作る。ガイドモードへの引き継ぎも、API の start_guide で行う
function askAi(text: string, user = text) {
  void askTurn({ type: "text", text }, { user });
}

/* ---------- 設計が完了した後の会話 ---------- */

export {
  SEARCH_TITLE,
  sendSearch,
  setLastSearchMixes,
  setDeclinedSuggestion,
  showSuggestion,
};
