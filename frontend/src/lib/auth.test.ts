// Google に求める範囲と、受け取った情報の扱い、ログインしていない人の呼び出し。DB には接続しない（Pool は作るだけで、問い合わせない）。
import { google } from 'better-auth/social-providers';
import pg from 'pg';
import { describe, expect, it, vi } from 'vitest';
import { createAuth } from './auth.ts';

const env = {
  BETTER_AUTH_URL: 'http://localhost:3600',
  BETTER_AUTH_SECRET: 'test-secret-0123456789-0123456789-0123456789',
  GOOGLE_CLIENT_ID: 'test-id.apps.googleusercontent.com',
  GOOGLE_CLIENT_SECRET: 'test-secret',
};

function provider() {
  const auth = createAuth(env, new pg.Pool({ connectionString: 'postgresql://x:y@127.0.0.1:1/none' }));
  const options = auth.options.socialProviders?.google;
  if (!options || typeof options === 'function') throw new Error('google の設定がない');
  return google(options);
}

const idToken = (claims: object) =>
  [{ alg: 'RS256' }, claims].map((part) => Buffer.from(JSON.stringify(part)).toString('base64url')).join('.') + '.sig';

describe('ログインしていない人の呼び出し', () => {
  it('ログインの開始と、偽の Google からの戻りは、DB に接続しない。失敗はログインの画面へ戻す', async () => {
    const pool = new pg.Pool({ connectionString: 'postgresql://x:y@127.0.0.1:1/none' });
    const connect = vi.spyOn(pool, 'connect');
    const query = vi.spyOn(pool, 'query');
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const auth = createAuth(env, pool);
    const origin = env.BETTER_AUTH_URL;
    const started = await auth.handler(
      new Request(`${origin}/api/auth/sign-in/social`, {
        method: 'POST',
        headers: { origin, 'content-type': 'application/json' },
        body: JSON.stringify({ provider: 'google', callbackURL: '/', errorCallbackURL: '/login' }),
      }),
    );
    expect(started.status).toBe(200);
    expect(started.headers.getSetCookie().length).toBeGreaterThan(0);
    const fake = await auth.handler(new Request(`${origin}/api/auth/callback/google?state=abc&code=x`));
    expect(fake.status).toBe(302);
    expect(fake.headers.get('location')).toMatch(`${origin}/login?error=`);
    expect(connect).not.toHaveBeenCalled();
    expect(query).not.toHaveBeenCalled();
  });

  it('ID トークンを直接送るログインは受け付けず、DB に接続しない', async () => {
    const pool = new pg.Pool({ connectionString: 'postgresql://x:y@127.0.0.1:1/none' });
    const connect = vi.spyOn(pool, 'connect');
    const query = vi.spyOn(pool, 'query');
    vi.spyOn(console, 'error').mockImplementation(() => {});
    const auth = createAuth(env, pool);
    const origin = env.BETTER_AUTH_URL;
    const response = await auth.handler(
      new Request(`${origin}/api/auth/sign-in/social`, {
        method: 'POST',
        headers: { origin, 'content-type': 'application/json' },
        body: JSON.stringify({ provider: 'google', idToken: { token: idToken({ sub: '1', email: 'a@example.com' }) } }),
      }),
    );
    expect(response.status).toBe(404);
    expect(await response.json()).toMatchObject({ code: 'ID_TOKEN_NOT_SUPPORTED' });
    expect(connect).not.toHaveBeenCalled();
    expect(query).not.toHaveBeenCalled();
  });
});

describe('Google ログインで受け取る情報', () => {
  it('求めるのは openid と email だけで、前に許可された範囲も足さない', async () => {
    const url = await provider().createAuthorizationURL({
      state: 'state',
      codeVerifier: 'v'.repeat(64),
      redirectURI: 'http://localhost:3600/api/auth/callback/google',
    });
    const query = new URL(url.toString()).searchParams;
    expect(query.get('scope')?.split(' ').sort()).toEqual(['email', 'openid']);
    expect(query.has('include_granted_scopes')).toBe(false);
  });

  it('名前の欄はメールアドレスにし、名前と写真が返ってきても使わない', async () => {
    const info = await provider().getUserInfo({
      idToken: idToken({ sub: '1', email: 'a@example.com', email_verified: true, name: 'Taro', picture: 'https://example.com/p.png' }),
    });
    expect(info?.user).toMatchObject({ name: 'a@example.com', email: 'a@example.com', emailVerified: true });
    expect(info?.user.image).toBeUndefined();
  });
});
