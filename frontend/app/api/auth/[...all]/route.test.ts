import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const authRef = vi.hoisted(() => ({ current: null as object | null, uses: 0 }));
vi.mock('../../../../src/lib/auth.ts', () => ({
  withAuth: (use: (auth: object | null) => unknown) => {
    authRef.uses++;
    return use(authRef.current);
  },
}));
const handler = vi.hoisted(() => ({ GET: vi.fn(), POST: vi.fn() }));
vi.mock('better-auth/next-js', () => ({ toNextJsHandler: () => handler }));

const request = (method: string, path: string) => new Request(`http://localhost:3600${path}`, { method });

// JWKS の覚えは、モジュールが持つので、テストごとに読み直す
let route: typeof import('./route');
beforeEach(async () => {
  authRef.current = null;
  authRef.uses = 0;
  handler.GET.mockReset().mockImplementation(async () => new Response('get-ok'));
  handler.POST.mockReset().mockImplementation(async () => new Response('post-ok'));
  vi.resetModules();
  route = await import('./route');
});
afterEach(() => vi.useRealTimers());

describe('/api/auth/[...all]', () => {
  it('設定が足りないときは、503 と固定の本文（画面は「まだ設定されていません」と出す）', async () => {
    for (const res of [
      await route.GET(request('GET', '/api/auth/token')),
      await route.GET(request('GET', '/api/auth/jwks')),
      await route.POST(request('POST', '/api/auth/sign-in/social')),
    ]) {
      expect(res.status).toBe(503);
      expect(await res.json()).toEqual({ error: 'not_configured' });
    }
    expect(handler.GET).not.toHaveBeenCalled();
  });

  it('使う経路は、Better Auth のハンドラーへ渡す', async () => {
    authRef.current = {};
    for (const path of ['/api/auth/callback/google?state=a&code=b', '/api/auth/token']) {
      expect(await (await route.GET(request('GET', path))).text()).toBe('get-ok');
    }
    for (const path of ['/api/auth/sign-in/social', '/api/auth/sign-out']) {
      expect(await (await route.POST(request('POST', path))).text()).toBe('post-ok');
    }
  });

  it('ほかの経路と、方法の違う呼び出しは、Better Auth を使わずに 404', async () => {
    authRef.current = {};
    const responses = [
      ...(await Promise.all(
        [
          '/api/auth/callback/zzz?state=a',
          '/api/auth/callback/google/x',
          '/api/auth/get-session',
          '/api/auth/error',
          '/api/auth/sign-in/social',
          '/api/auth/%6A%77%6B%73',
          '/api/auth/jwks/',
        ].map((path) => route.GET(request('GET', path))),
      )),
      ...(await Promise.all(
        ['/api/auth/jwks', '/api/auth/token', '/api/auth/callback/google', '/api/auth/sign-in/email'].map((path) =>
          route.POST(request('POST', path)),
        ),
      )),
    ];
    for (const res of responses) expect(res.status).toBe(404);
    expect(authRef.uses).toBe(0);
  });

  it('JWKS は 5 分覚えて、その間は Better Auth を使わない', async () => {
    vi.useFakeTimers({ now: 0 });
    authRef.current = {};
    let version = 0;
    handler.GET.mockImplementation(async () => Response.json({ version: ++version }));
    const read = async () => (await route.GET(request('GET', '/api/auth/jwks'))).json();
    expect(await read()).toEqual({ version: 1 });
    vi.setSystemTime(5 * 60 * 1000 - 1);
    expect(await read()).toEqual({ version: 1 });
    expect(authRef.uses).toBe(1);
    vi.setSystemTime(5 * 60 * 1000);
    expect(await read()).toEqual({ version: 2 });
  });

  it('JWKS の失敗の応答は覚えない', async () => {
    authRef.current = {};
    handler.GET.mockImplementationOnce(async () => new Response('broken', { status: 500 }));
    expect((await route.GET(request('GET', '/api/auth/jwks'))).status).toBe(500);
    expect(await (await route.GET(request('GET', '/api/auth/jwks'))).text()).toBe('get-ok');
    expect(authRef.uses).toBe(2);
  });
});
