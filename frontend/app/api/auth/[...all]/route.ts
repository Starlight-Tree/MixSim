import { toNextJsHandler } from 'better-auth/next-js';
import { withAuth } from '../../../../src/lib/auth.ts';

// ブラウザーからのログインの通信（Google への行き来・Cookie・JWKS）を、Better Auth に渡す。設定が足りないときは 503（画面のメニューは「まだ設定されていません」と出す）。
export const dynamic = 'force-dynamic';

const notConfigured = () => Response.json({ error: 'not_configured' }, { status: 503 });

const handle = (method: 'GET' | 'POST', request: Request): Promise<Response> =>
  withAuth(async (auth) => (auth ? toNextJsHandler(auth)[method](request) : notConfigured()));

export async function GET(request: Request): Promise<Response> {
  return handle('GET', request);
}

export async function POST(request: Request): Promise<Response> {
  return handle('POST', request);
}
