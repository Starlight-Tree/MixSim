// DOM と値の型つきの部品（script.js が .ts になったら、createElement はそちらへ寄せる）

// script.js の createElement と同じ動きで、tag に合った要素の型を返す。文字列は textContent で入れる（HTML として解釈させない）
export function createElement<Tag extends keyof HTMLElementTagNameMap>(
  tag: Tag,
  className?: string,
  text?: string,
): HTMLElementTagNameMap[Tag] {
  const element = document.createElement(tag);
  if (className) element.className = className;
  if (text !== undefined) element.textContent = text;
  return element;
}

// 値がなければ止める（null や undefined のまま先へ進むより、原因が分かる）。あるはずの値に使う
export function required<Value>(value: Value | null | undefined, what: string): Value {
  if (value === null || value === undefined) throw new Error(`画面の${what}がありません`);
  return value;
}

// イベントの target（EventTarget | null）が、root の中の要素か
export const isInside = (root: Node, target: EventTarget | null) => target instanceof Node && root.contains(target);

// 画面の骨組みにあるはずの要素
export const find = <Found extends Element = Element>(selector: string, root: ParentNode = document): Found =>
  required(root.querySelector<Found>(selector), `要素「${selector}」`);
