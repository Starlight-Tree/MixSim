// DOM と値の型つきの部品

// tag に合った要素の型を返す。文字列は textContent で入れる（HTML として解釈させない）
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

// イベントの target（EventTarget | null）から、selector に合う、いちばん近い祖先（自分を含む）
export const closestOf = (target: EventTarget | null, selector: string) => (target instanceof Element ? target.closest(selector) : null);

// 複製（子も含む）。cloneNode の戻り値は Node なので、元と同じ型に直す
export const cloneOf = <Cloned extends Element>(element: Cloned) => element.cloneNode(true) as Cloned;

// false・null・undefined・空文字を除く（条件つきで足す部品の並びを整える）
export const compact = <Item>(items: (Item | false | null | undefined | "")[]) => items.filter((item): item is Item => Boolean(item));

// 子の要素（HTMLElement だけ）
export const childElements = (parent: Element) => [...parent.children].filter((child) => child instanceof HTMLElement);
