import { toNextJsHandler } from 'better-auth/next-js';
import { withAuth } from '../../../../src/lib/auth.ts';

// ブラウザーからのログインの通信（Google への行き来・Cookie・JWKS）を、Better Auth に渡す。設定が足りないときは 503（画面のメニューは「まだ設定されていません」と出す）。
// 公開の URL はだれでも呼べて、本番の DB は操作の回数に上限があるので、次の 2 つで DB の操作が増えないようにする。
//   - 通すのは、画面・Google・API が使う経路だけ。ほかは、Better Auth を作らずに（DB に接続せずに）404 にする。経路を使うようになったら、ここに足す。
//   - JWKS（公開鍵の一覧）は、呼ぶたびに DB を読むので、5 分覚える（Cloudflare Workers では、動いている isolate ごと）。
export const dynamic = 'force-dynamic';

type Method = 'GET' | 'POST';

const JWKS_PATH = '/api/auth/jwks';
const JWKS_CACHE_MS = 5 * 60 * 1000;
const ALLOWED: Record<Method, ReadonlySet<string>> = {
  GET: new Set(['/api/auth/callback/google', '/api/auth/token', JWKS_PATH]),
  POST: new Set(['/api/auth/sign-in/social', '/api/auth/sign-out']),
};

let jwksCache: { body: string; expires: number } | null = null;

const notConfigured = () => Response.json({ error: 'not_configured' }, { status: 503 });
const notFound = () => Response.json({ error: 'not_found' }, { status: 404 });
const jwksResponse = (body: string) => new Response(body, { headers: { 'content-type': 'application/json' } });

async function handle(method: Method, request: Request): Promise<Response> {
  const { pathname } = new URL(request.url);
  if (!ALLOWED[method].has(pathname)) return notFound();
  const jwks = pathname === JWKS_PATH;
  if (jwks && jwksCache && Date.now() < jwksCache.expires) return jwksResponse(jwksCache.body);
  return withAuth(async (auth) => {
    if (!auth) return notConfigured();
    const response = await toNextJsHandler(auth)[method](request);
    if (!jwks || !response.ok) return response;
    const body = await response.text();
    jwksCache = { body, expires: Date.now() + JWKS_CACHE_MS };
    return jwksResponse(body);
  });
}

export async function GET(request: Request): Promise<Response> {
  return handle('GET', request);
}

export async function POST(request: Request): Promise<Response> {
  return handle('POST', request);
}
