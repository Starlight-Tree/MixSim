import { isSecureContext, readCookie, sessionCookieName } from '../../../../src/lib/auth-config.ts';
import { clientKey } from '../../../../src/lib/rate-limit.ts';

// チャットの 1 回の発話を、API（Go）の POST /api/chat/turn に渡す。ブラウザーは API を直接呼ばない。
//   - ログイン中なら、セッション Cookie の値（Google が署名した JWT）を Authorization に付ける。Cookie のヘッダーそのものは API に渡さない。
//     この画面のサーバーは値を確かめない（API が Google の公開鍵で検証する）。無効・期限切れなら API が 401。
//   - ログインしていなくても、自由入力（text）・ボタンの操作（op）とも通る。未ログインの自由入力は、API が全員で 1 つの枠（と全体の枠）で数える。
//     短時間の連打を接続元ごとに見るため、接続元（x-forwarded-for の最後の値）を X-Mixsim-Client で渡す。
//   - 経路と誤りの決まりは docs/api.md の「チャット」。応答は、状態・本文・Retry-After だけをそのまま返す。
//   - 別のサイトからの呼び出し（Sec-Fetch-Site が same-origin でない）は、Cookie が付いていても断る（回数と費用を使わせない）。
export const dynamic = 'force-dynamic';

const API_BASE_URL = process.env.API_BASE_URL ?? 'http://localhost:8600';
const TIMEOUT_MS = 25_000; // API 側の全体（22 秒）より長く、web の Cloud Run の時間切れ（60 秒）より短く
const MAX_BODY_BYTES = 16 * 1024; // API の上限と同じ

const json = (status: number, code: string, detail: string, headers: Record<string, string> = {}) =>
  Response.json({ code, detail }, { status, headers: { 'cache-control': 'no-store', ...headers } });

/** ログイン中の人のセッション Cookie の値（JWT）。無ければ null（未ログインとして、API が数える）。 */
function tokenOf(requestHeaders: Headers): string | null {
  const value = readCookie(requestHeaders.get('cookie'), sessionCookieName(isSecureContext(process.env)));
  // JWT の形（base64url の 3 つの部分）でなければ、付けない（ヘッダーに使えない文字を、API への要求に入れない）
  return value !== null && /^[\w-]+\.[\w-]+\.[\w-]+$/.test(value) ? value : null;
}

export async function POST(request: Request): Promise<Response> {
  const site = request.headers.get('sec-fetch-site');
  if (site !== null && site !== 'same-origin') return json(403, 'invalid_request', 'この画面からだけ使えます');
  if (!(request.headers.get('content-type') ?? '').toLowerCase().startsWith('application/json')) {
    return json(415, 'invalid_request', '形式が正しくありません');
  }
  const body = await request.text();
  if (new TextEncoder().encode(body).length > MAX_BODY_BYTES) return json(413, 'invalid_request', '長すぎます');

  const headers: Record<string, string> = { 'content-type': 'application/json' };
  const token = tokenOf(request.headers);
  if (token) headers.authorization = `Bearer ${token}`;
  const client = clientKey(request.headers.get('x-forwarded-for'));
  if (client) headers['x-mixsim-client'] = client.toLowerCase();

  let upstream: Response;
  try {
    upstream = await fetch(`${API_BASE_URL}/api/chat/turn`, {
      method: 'POST',
      headers,
      body,
      cache: 'no-store',
      redirect: 'manual',
      signal: AbortSignal.timeout(TIMEOUT_MS),
    });
  } catch {
    // 接続先などを画面に出さないよう、固定の文にする
    return json(502, 'llm_unavailable', 'サーバーに接続できませんでした');
  }
  const responseHeaders: Record<string, string> = { 'content-type': 'application/json', 'cache-control': 'no-store' };
  const retryAfter = upstream.headers.get('retry-after');
  if (retryAfter) responseHeaders['retry-after'] = retryAfter;
  return new Response(await upstream.text(), { status: upstream.status, headers: responseHeaders });
}
