import { isSecureContext, readCookie, sessionCookieName } from '../../../../src/lib/auth-config.ts';
import { postToApi, readChatBody, relayJson } from '../../../../src/lib/chat-proxy.ts';
import { clientKey } from '../../../../src/lib/rate-limit.ts';

// チャットの 1 回の発話を、API（Go）の POST /api/chat/turn に渡す。ブラウザーは API を直接呼ばない。
//   - ログイン中なら、セッション Cookie の値（Google が署名した JWT）を Authorization に付ける。Cookie のヘッダーそのものは API に渡さない。
//     この画面のサーバーは値を確かめない（API が Google の公開鍵で検証する）。無効・期限切れなら API が 401。
//     付けるのは自由入力（text）だけ。ボタンの操作（op）はログインを使わないので付けない（付けると、Cookie が無効・期限切れのときに、ボタンまで 401 になる）。
//   - ログインしていなくても、自由入力（text）・ボタンの操作（op）とも通る。未ログインの自由入力は、API が全員で 1 つの枠（と全体の枠）で数える。
//     短時間の連打を接続元ごとに見るため、接続元（x-forwarded-for の最後の値）を X-Mixsim-Client で渡す。
//   - 経路と誤りの決まりは docs/api.md の「チャット」。応答は、状態・本文・Retry-After だけをそのまま返す。
//   - 別のサイトからの呼び出し（Sec-Fetch-Site が same-origin でない）は、Cookie が付いていても断る（回数と費用を使わせない）。
export const dynamic = 'force-dynamic';

/** ログイン中の人のセッション Cookie の値（JWT）。無ければ null（未ログインとして、API が数える）。 */
function tokenOf(requestHeaders: Headers): string | null {
  const value = readCookie(requestHeaders.get('cookie'), sessionCookieName(isSecureContext(process.env)));
  // JWT の形（base64url の 3 つの部分）でなければ、付けない（ヘッダーに使えない文字を、API への要求に入れない）
  return value !== null && /^[\w-]+\.[\w-]+\.[\w-]+$/.test(value) ? value : null;
}

/** ボタンの操作（op）か。読めない本文は false（断るのは API）。 */
function isButton(body: string): boolean {
  try {
    return (JSON.parse(body) as { input?: { type?: unknown } } | null)?.input?.type === 'op';
  } catch {
    return false;
  }
}

export async function POST(request: Request): Promise<Response> {
  const body = await readChatBody(request);
  if (body instanceof Response) return body;

  const headers: Record<string, string> = {};
  const token = isButton(body) ? null : tokenOf(request.headers);
  if (token) headers.authorization = `Bearer ${token}`;
  const client = clientKey(request.headers.get('x-forwarded-for'));
  if (client) headers['x-mixsim-client'] = client.toLowerCase();

  const sent = await postToApi('/api/chat/turn', body, headers);
  return 'failure' in sent ? sent.failure : relayJson(sent.upstream);
}
