// DOM・SVG と値の型つきの部品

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

export function createButton(label: string, className: string, onClick: () => void) {
  const button = createElement("button", className, label);
  button.type = "button";
  button.addEventListener("click", onClick);
  return button;
}

const SVG_NS = "http://www.w3.org/2000/svg";

export function createSvg<Tag extends keyof SVGElementTagNameMap>(tag: Tag, attributes: Record<string, string | number> = {}, text?: string) {
  const element = document.createElementNS(SVG_NS, tag);
  Object.entries(attributes).forEach(([key, value]) => element.setAttribute(key, String(value)));
  if (text !== undefined) element.textContent = text;
  return element;
}

// 20×20 の座標の線アイコン
export function createIcon(size: number, d: string) {
  const icon = createSvg("svg", {
    width: size,
    height: size,
    viewBox: "0 0 20 20",
    fill: "none",
    stroke: "currentColor",
    "stroke-width": 1.6,
    "stroke-linecap": "round",
    "stroke-linejoin": "round",
    "aria-hidden": "true",
  });
  icon.append(createSvg("path", { d }));
  return icon;
}

// 値がなければ止める（null や undefined のまま先へ進むより、原因が分かる）。あるはずの値に使う
export function required<Value>(value: Value | null | undefined, what: string): Value {
  if (value === null || value === undefined) throw new Error(`画面の${what}がありません`);
  return value;
}

export const isInside = (root: Node, target: EventTarget | null) => target instanceof Node && root.contains(target);

// 画面の骨組みにあるはずの要素
export const find = <Found extends Element = Element>(selector: string, root: ParentNode = document): Found =>
  required(root.querySelector<Found>(selector), `要素「${selector}」`);

export const closestOf = (target: EventTarget | null, selector: string) => (target instanceof Element ? target.closest(selector) : null);

// cloneNode の戻り値は Node なので、元と同じ型に直す
export const cloneOf = <Cloned extends Element>(element: Cloned) => element.cloneNode(true) as Cloned;

export const childElements = (parent: Element) => [...parent.children].filter((child) => child instanceof HTMLElement);
