import { isSameOriginRequest, isSecureContext, sessionClearCookie } from '../../../../src/lib/auth-config.ts';
import { problemResponse } from '../../../../src/lib/problem.ts';

// ログアウト。セッション Cookie を消す。Identity Platform へは通信しない（セッション Cookie は、Google の署名つきで、サーバーに状態を持たない）。
// この画面からの呼び出しだけを受ける。Cookie が無くても成功にする。
export const dynamic = 'force-dynamic';

export async function POST(request: Request): Promise<Response> {
  if (!isSameOriginRequest(request.headers)) return problemResponse(403, { code: 'invalid_request' });
  return Response.json({ ok: true }, { headers: { 'cache-control': 'no-store', 'set-cookie': sessionClearCookie(isSecureContext(process.env)) } });
}
