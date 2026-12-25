import { demoEmail, isSameOriginRequest, isSecureContext, sessionSetCookie } from '../../../../src/lib/auth-config.ts';
import { createSession, LoginRefused, withAuth } from '../../../../src/lib/auth.ts';
import { logAuthError } from '../../../../src/lib/auth-log.ts';
import { readBody } from '../../../../src/lib/read-body.ts';

// ログインの最後の 1 回。ブラウザーが Google でログインして受け取った ID トークンを受け取り、確かめて、セッション Cookie に替える（src/lib/auth.ts）。
//   - この画面からの呼び出しだけを受ける（Sec-Fetch-Site が same-origin でない呼び出し・それが無くて Origin が違う呼び出しは、別のサイトが本人に代わってログインさせる試みなので断る）。
//   - 本文は {"idToken": "..."} だけ。ID トークンは 1〜2 KB で、大きすぎるものは読まずに断る。
//   - 断る理由は、ブラウザーへは返さない（ログに、固定の語だけ残す）。トークンは、どこにも出さない。
export const dynamic = 'force-dynamic';

const MAX_BODY_BYTES = 8 * 1024;

const json = (status: number, body: Record<string, unknown>, headers: Record<string, string> = {}) =>
  Response.json(body, { status, headers: { 'cache-control': 'no-store', ...headers } });

export async function POST(request: Request): Promise<Response> {
  if (!isSameOriginRequest(request.headers)) return json(403, { error: 'invalid_request' });
  if (!(request.headers.get('content-type') ?? '').toLowerCase().startsWith('application/json')) return json(415, { error: 'invalid_request' });
  const body = await readBody(request, MAX_BODY_BYTES);
  if (body === null) return json(413, { error: 'invalid_request' });

  let idToken: unknown;
  try {
    idToken = (JSON.parse(body) as { idToken?: unknown }).idToken;
  } catch {
    return json(400, { error: 'invalid_request' });
  }
  if (typeof idToken !== 'string' || idToken === '' || idToken.length > MAX_BODY_BYTES) return json(400, { error: 'invalid_request' });

  try {
    const cookie = await withAuth((auth) => createSession(auth, idToken, undefined, demoEmail(process.env)));
    if (cookie === null) return json(503, { error: 'not_configured' });
    return json(200, { ok: true }, { 'set-cookie': sessionSetCookie(cookie, isSecureContext(process.env)) });
  } catch (error) {
    if (error instanceof LoginRefused) {
      console.warn(`auth: login refused (${error.reason})`);
      return json(401, { error: 'login_refused' });
    }
    logAuthError('createSession', error);
    return json(502, { error: 'login_unavailable' });
  }
}
