// 今の画面の JS（frontend/public/legacy）を Node で動かすための、最小の DOM。
// 回答の表と文は、実際に画面に出る形（要素の木）で作られるので、木の文字をそのまま正解にする。
// 木に関係しない部分（イベント・スクロール・描画の計測）は、何もしない部品で受ける。

// 何を呼んでも自分を返す、何もしない部品（イベント登録・計測など）
export function inert() {
  const target = function () {};
  const proxy = new Proxy(target, {
    get(_, key) {
      if (key === Symbol.toPrimitive) return () => "";
      if (key === Symbol.iterator) return function* () {};
      if (key === "then") return undefined;
      return proxy;
    },
    apply: () => proxy,
    construct: () => proxy,
    set: () => true,
  });
  return proxy;
}

class TextNode {
  constructor(text) {
    this.text = String(text);
  }
  get textContent() {
    return this.text;
  }
}

class Element {
  constructor(tag) {
    this.tag = tag;
    this.children = [];
    this.attrs = {};
    this.className = "";
    this.dataset = {};
    this.style = {};
    this.classList = {
      add: (...names) => {
        this.className = [...new Set([...this.className.split(/\s+/).filter(Boolean), ...names])].join(" ");
      },
      remove: () => {},
      toggle: () => {},
      contains: (name) => this.className.split(/\s+/).includes(name),
    };
  }
  get textContent() {
    return this.children.map((child) => child.textContent).join("");
  }
  set textContent(value) {
    this.children = value === "" || value === null || value === undefined ? [] : [new TextNode(value)];
  }
  append(...nodes) {
    nodes.forEach((node) => {
      if (node === null || node === undefined) {
        // 画面の JS は、null をそのまま足すことがある（"null" の文字になる）
        this.children.push(new TextNode(String(node)));
      } else if (typeof node === "object" && "children" in node) {
        this.children.push(node);
      } else if (typeof node === "object" && "text" in node) {
        this.children.push(node);
      } else {
        this.children.push(new TextNode(node));
      }
    });
  }
  appendChild(node) {
    this.append(node);
    return node;
  }
  replaceChildren(...nodes) {
    this.children = [];
    this.append(...nodes);
  }
  setAttribute(name, value) {
    this.attrs[name] = String(value);
  }
  getAttribute(name) {
    return this.attrs[name] ?? null;
  }
}

// 知らない読み取りは、何もしない部品を返す
function lenient(element) {
  return new Proxy(element, {
    get(target, key, receiver) {
      if (key in target || typeof key === "symbol") return Reflect.get(target, key, receiver);
      return inert();
    },
  });
}

export function installDom(dataJson) {
  const create = (tag) => lenient(new Element(tag));
  const documentStub = new Proxy(
    {
      createElement: create,
      createElementNS: (_, tag) => create(tag),
      createTextNode: (text) => new TextNode(text),
      createDocumentFragment: () => create("#fragment"),
      getElementById: (id) => (id === "mixsim-data" ? { textContent: dataJson } : inert()),
      querySelectorAll: () => [],
      body: create("body"),
      documentElement: create("html"),
    },
    {
      get(target, key) {
        return key in target ? target[key] : inert();
      },
    },
  );
  const memory = () => {
    const map = new Map();
    return { getItem: (key) => map.get(key) ?? null, setItem: (key, value) => map.set(key, String(value)), removeItem: (key) => map.delete(key) };
  };
  const define = (name, value) => Object.defineProperty(globalThis, name, { value, configurable: true, writable: true });
  define("document", documentStub);
  define("window", globalThis);
  define("localStorage", memory());
  define("sessionStorage", memory());
  define("matchMedia", () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  define("requestAnimationFrame", () => 0);
  define("cancelAnimationFrame", () => {});
  define("addEventListener", () => {});
  define("getComputedStyle", () => inert());
  ["ResizeObserver", "MutationObserver", "IntersectionObserver"].forEach((name) =>
    define(name, class {
      observe() {}
      disconnect() {}
    }),
  );
}

// 要素の木を、確かめやすい形にする
export function plain(node) {
  if (node === null || node === undefined) return null;
  if (!("children" in node)) return node.text;
  return { tag: node.tag, class: node.className, label: node.attrs["aria-label"] ?? null, children: node.children.map(plain) };
}
