"use strict";

/* 測定値の登録（measure.ts）と予測モデル（model.ts）の小窓が共用する部品: 下に固定する帯・API の呼び出し・失敗の文。
   このファイルは、読み込みのときには何も実行しない（関数だけ。実行順（main.ts）に関わらない） */

import { createElement } from "./dom.ts";
import { isRecord } from "./turn-util.ts";
import type { MeasureBody } from "./measure-input.ts";

// 下に固定する帯。message は、誤りと失敗の文を出す場所
export function createFoot(...buttons: HTMLButtonElement[]) {
  const foot = createElement("div", "measure-foot");
  const message = createElement("div");
  message.setAttribute("role", "alert");
  const row = createElement("div", "measure-buttons");
  row.append(...buttons);
  foot.append(message, row);
  const setBusy = (busy: boolean) => {
    foot.setAttribute("aria-busy", String(busy));
    buttons.forEach((button) => (button.disabled = busy));
  };
  return { foot, message, setBusy };
}

/* ---------- API ---------- */

type Answer = { status: number; body: Record<string, unknown> };

export async function callApi(method: "GET" | "POST" | "DELETE", path: string, body?: MeasureBody): Promise<Answer> {
  try {
    const response = await fetch(path, {
      method,
      ...(body ? { headers: { "content-type": "application/json" }, body: JSON.stringify(body) } : {}),
      signal: AbortSignal.timeout(30_000),
    });
    const answer: unknown = await response.json().catch(() => null);
    return { status: response.status, body: isRecord(answer) ? answer : {} };
  } catch {
    // つながらない・時間切れ
    return { status: 0, body: {} };
  }
}

// 失敗の文。retry は、もう一度押せばよいときの文、kept は、入力が残っていること
export function createFailure({ status, body }: Answer, { retry, kept = "" }: { retry: string; kept?: string }) {
  const alert = createElement("p", "auth-alert measure-alert");
  if (status === 401) {
    const link = createElement("a", "", "ログイン（別のタブ）");
    link.href = "/login";
    link.target = "_blank";
    link.rel = "noopener";
    alert.append(`ログインが切れました。${kept}`, link);
  } else if (status === 403) alert.append("登録する権限がありません。");
  else if (status === 404) alert.append("見つかりません。画面を読み直してください。");
  else if (status === 409) alert.append(body.code === "same_mix" ? "同じ配合がもうあります。配合マスタから登録してください。" : "サンプルデータの記録は、取り消せません。");
  else alert.append(retry);
  return alert;
}
