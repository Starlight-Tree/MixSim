// Google に求める範囲と、受け取った情報の扱い。DB には接続しない（Pool は作るだけで、問い合わせない）。
import { google } from 'better-auth/social-providers';
import pg from 'pg';
import { describe, expect, it } from 'vitest';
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
