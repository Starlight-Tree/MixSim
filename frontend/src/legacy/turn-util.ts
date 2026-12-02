// チャット API の回答を扱う小さな共通関数（依存なし。chat-api.ts・guide-view.ts・history.ts が使う）

export const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

// API は、空の一覧を null で返すことがある
export const listOf = <Item>(value: Item[] | null | undefined): Item[] => value ?? [];

// 表の列の寄せ（API の align）を、既存の CSS のクラスにする
export const alignClassOf = (align?: string) => (align === "name" ? "name-cell" : align === "num" ? "num" : undefined);
