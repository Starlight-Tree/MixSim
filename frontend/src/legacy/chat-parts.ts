"use strict";

/* チャットの小さな共通部品（段落・選択肢パネルの片付け） */

import "./request-parser.ts"; // 実行順: 1 つ前のファイル。必ず最初の import にする（main.ts を参照）
import { chatPending, setChatPending } from "./simulate.ts";
import { createElement } from "./dom.ts";

const planParagraph = (text: string) => createElement("p", "", text);
function dismissPending() {
  chatPending?.followUps?.remove();
  chatPending?.remove();
  setChatPending(null);
}

export { planParagraph, dismissPending };
