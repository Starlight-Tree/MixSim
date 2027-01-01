import { beforeEach, describe, expect, it, vi } from 'vitest';

const state = vi.hoisted(() => ({ result: 'cookie.value.jwt' as string | null | Error, calls: [] as string[] }));
vi.mock('../../../../src/lib/auth.ts', async () => {
  class LoginRefused extends Error {
    constructor(readonly reason: string) {
      super(`login refused (${reason})`);
    }
  }
  return {
    LoginRefused,
    createSession: async (_auth: unknown, idToken: string) => {
      state.calls.push(idToken);
      if (state.result instanceof Error) throw state.result;
      return state.result;
    },
    withAuth: async (use: (auth: object) => Promise<unknown>) => (state.result === null ? null : use({})),
  };
});

import { POST } from './route';

const post = (body: unknown, headers: Record<string, string> = {}) =>
  new Request('https://mixsim.example.test/api/auth/session', {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'sec-fetch-site': 'same-origin', ...headers },
    body: typeof body === 'string' ? body : JSON.stringify(body),
  });

beforeEach(() => {
  state.result = 'cookie.value.jwt';
  state.calls = [];
  vi.spyOn(console, 'warn').mockImplementation(() => {});
  vi.spyOn(console, 'error').mockImplementation(() => {});
});

describe('POST /api/auth/session', () => {
  it('ID トークンを渡して、セッション Cookie を置く（HttpOnly・SameSite=Lax）。本文にトークンは返さない', async () => {
    const response = await POST(post({ idToken: 'id-token' }));
    expect(response.status).toBe(200);
    expect(await response.json()).toEqual({ ok: true });
    expect(state.calls).toEqual(['id-token']);
    const cookie = response.headers.get('set-cookie') ?? '';
    expect(cookie).toMatch(/^mixsim\.session=cookie\.value\.jwt; Max-Age=1209600; Path=\/; HttpOnly; SameSite=Lax/);
    expect(response.headers.get('cache-control')).toBe('no-store');
  });

  it('別のサイトからの呼び出し（same-origin でない）は、トークンを見ずに 403', async () => {
    for (const site of ['cross-site', 'same-site', 'none']) {
      const response = await POST(post({ idToken: 'x' }, { 'sec-fetch-site': site }));
      expect(response.status, site).toBe(403);
      expect(response.headers.get('set-cookie')).toBeNull();
    }
    expect(state.calls).toEqual([]);
  });

  it('Sec-Fetch-Site が無い呼び出しは、Origin が Host と同じときだけ通す', async () => {
    const without = (headers: Record<string, string>) => {
      const request = post({ idToken: 'x' }, headers);
      request.headers.delete('sec-fetch-site');
      return request;
    };
    expect((await POST(without({}))).status).toBe(403);
    expect((await POST(without({ origin: 'https://evil.test', host: 'mixsim.example.test' }))).status).toBe(403);
    expect((await POST(without({ origin: 'https://mixsim.example.test', host: 'mixsim.example.test' }))).status).toBe(200);
  });

  it('JSON でない・大きすぎる・形が違う本文は、トークンを確かめずに断る', async () => {
    expect((await POST(post({ idToken: 'x' }, { 'content-type': 'text/plain' }))).status).toBe(415);
    expect((await POST(post({ idToken: 'x'.repeat(9000) }))).status).toBe(413);
    for (const body of ['not json', '[]', '{}', '{"idToken": 5}', '{"idToken": ""}', 'null']) {
      expect((await POST(post(body))).status, body).toBe(400);
    }
    expect(state.calls).toEqual([]);
  });

  it('大きすぎる本文は、最後まで読まずに断る（Content-Length で分かれば、まったく読まない）', async () => {
    let pulled = 0;
    const big = (headers: Record<string, string>) =>
      new Request('https://mixsim.example.test/api/auth/session', {
        method: 'POST',
        headers: { 'content-type': 'application/json', 'sec-fetch-site': 'same-origin', ...headers },
        body: new ReadableStream<Uint8Array>(
          {
            pull(controller) {
              pulled += 1;
              controller.enqueue(new Uint8Array(1024).fill(97));
              if (pulled === 1024) controller.close();
            },
          },
          { highWaterMark: 0 },
        ),
        duplex: 'half',
      } as RequestInit);
    expect((await POST(big({ 'content-length': String(1024 * 1024) }))).status).toBe(413);
    expect(pulled).toBe(0);
    expect((await POST(big({}))).status).toBe(413);
    expect(pulled).toBeLessThanOrEqual(10);
    expect(state.calls).toEqual([]);
  });

  it('設定が足りないときは 503、確かめられないトークンは 401（理由は返さず、Cookie も置かない）', async () => {
    state.result = null;
    const notConfigured = await POST(post({ idToken: 'x' }));
    expect(notConfigured.status).toBe(503);
    expect(await notConfigured.json()).toEqual({ title: 'Service Unavailable', status: 503, code: 'not_configured' });

    const { LoginRefused } = await import('../../../../src/lib/auth.ts');
    state.result = new LoginRefused('stale' as never);
    const refused = await POST(post({ idToken: 'x' }));
    expect(refused.status).toBe(401);
    expect(await refused.json()).toEqual({ title: 'Unauthorized', status: 401, code: 'login_refused' });
    expect(refused.headers.get('set-cookie')).toBeNull();
  });

  it('Google への接続・資格情報の失敗は 502。ログにはトークンを出さない', async () => {
    state.result = new Error('permission denied');
    const response = await POST(post({ idToken: 'secret-token-value' }));
    expect(response.status).toBe(502);
    expect(await response.json()).toEqual({ title: 'Bad Gateway', status: 502, code: 'login_unavailable' });
    expect(response.headers.get('set-cookie')).toBeNull();
    const logged = JSON.stringify([...vi.mocked(console.error).mock.calls, ...vi.mocked(console.warn).mock.calls]);
    expect(logged).not.toContain('secret-token-value');
  });
});
