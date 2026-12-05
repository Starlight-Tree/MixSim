import { withAuth } from '../../../../src/lib/auth.ts';
import { isUnauthorized, logAuthError } from '../../../../src/lib/auth-log.ts';

// チャットの 1 回の発話を、API（Go）の POST /api/chat/turn に渡す。ブラウザーは API を直接呼ばない。
//   - ログイン中なら、ここで JWT（15 分）を作って Authorization に付ける。Cookie は API に渡さない。
//     自由入力（text）は API がログインを求める。ボタンの操作（op）はログインなしでも通る。
//   - 経路と誤りの決まりは docs/api.md の「チャット」。応答は、状態・本文・Retry-After だけをそのまま返す。
//   - 別のサイトからの呼び出し（Sec-Fetch-Site が same-origin でない）は、Cookie が付いていても断る（回数と費用を使わせない）。
export const dynamic = 'force-dynamic';

const API_BASE_URL = process.env.API_BASE_URL ?? 'http://localhost:8600';
const TIMEOUT_MS = 25_000; // API 側の全体（22 秒）より長く、web の Cloud Run の時間切れ（60 秒）より短く
const MAX_BODY_BYTES = 16 * 1024; // API の上限と同じ

const json = (status: number, code: string, detail: string, headers: Record<string, string> = {}) =>
  Response.json({ code, detail }, { status, headers: { 'cache-control': 'no-store', ...headers } });

/** ログイン中の人の JWT。ログインしていない・確かめられないときは null（API が、text なら 401 にする）。 */
async function tokenOf(requestHeaders: Headers): Promise<string | null> {
  return withAuth(async (auth) => {
    if (!auth) return null;
    try {
      const result = await auth.api.getToken({ headers: requestHeaders });
      return typeof result?.token === 'string' && result.token !== '' ? result.token : null;
    } catch (error) {
      if (!isUnauthorized(error)) logAuthError('chatToken', error);
      return null;
    }
  });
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
  const token = await tokenOf(request.headers);
  if (token) headers.authorization = `Bearer ${token}`;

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
