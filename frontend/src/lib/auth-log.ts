// ログイン処理で握りつぶす例外の、ログへの 1 行。依存を持たない（単体で試せる）。
// 画面は「ログアウトに見える」「ログインに失敗しました」としか出さないので、原因（資格情報・プロジェクト ID の書き間違い・Google への接続）は、ここでしか分からない。
// 出すのは、場所と、例外の名前・短くした本文だけ。トークンと Cookie の値は、例外の本文に入れない。

/** `auth: <場所> failed: <名前>: <本文（200 文字まで）>` を console.error に出す。 */
export function logAuthError(where: string, error: unknown): void {
  const name = error instanceof Error ? error.name : 'Error';
  const message = error instanceof Error ? error.message.replace(/\s+/g, ' ').slice(0, 200) : '';
  console.error(`auth: ${where} failed: ${name}${message ? `: ${message}` : ''}`);
}
