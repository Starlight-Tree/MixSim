// チャット API の回答を扱う小さな共通関数（依存なし。chat-api.ts・guide-view.ts・history.ts が使う）

export const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);

// API は、空の一覧を null で返すことがある
export const listOf = <Item>(value: Item[] | null | undefined): Item[] => value ?? [];

// 表の列の寄せ（API の align）を、既存の CSS のクラスにする
export const alignClassOf = (align?: string) => (align === "name" ? "name-cell" : align === "num" ? "num" : undefined);

// 待ち時間の文（「あと約 5 時間 20 分」）。秒は切り上げて、分にそろえる
export function waitText(seconds: number) {
  const whole = Math.max(1, Math.ceil(seconds));
  if (whole < 60) return `あと約 ${whole} 秒`;
  const minutes = Math.ceil(whole / 60);
  if (minutes < 60) return `あと約 ${minutes} 分`;
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return rest ? `あと約 ${hours} 時間 ${rest} 分` : `あと約 ${hours} 時間`;
}

// 次の日本時間の 0 時までの秒。1 日の上限が戻る時刻（API の Retry-After が無いときに使う）
export const secondsToJstMidnight = (nowMs: number) => 86400 - Math.floor(((nowMs + 9 * 3600_000) / 1000) % 86400);
