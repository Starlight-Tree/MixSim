import { describe, expect, it } from 'vitest';
import {
  authConfigProblem,
  demoLogin,
  isSameOriginRequest,
  isSecureContext,
  readCookie,
  SESSION_SECONDS,
  sessionClearCookie,
  sessionCookieName,
  sessionSetCookie,
  webAuthConfig,
} from './auth-config.ts';

const complete = { IDENTITY_PLATFORM_PROJECT_ID: 'mixsim-test-1', IDENTITY_PLATFORM_API_KEY: 'AIzaTestKey' };

describe('authConfigProblem', () => {
  it('そろっていれば null。足りなければ、変数名だけを含む（値は含めない）', () => {
    expect(authConfigProblem(complete)).toBeNull();
    expect(authConfigProblem({})).toBe('missing: IDENTITY_PLATFORM_PROJECT_ID, IDENTITY_PLATFORM_API_KEY');
    expect(authConfigProblem({ ...complete, IDENTITY_PLATFORM_API_KEY: '  ' })).toBe('missing: IDENTITY_PLATFORM_API_KEY');
  });

  it('プロジェクト ID とホスト名の形を確かめる（値は返さない）', () => {
    for (const id of ['Mixsim-Test', '1abcdef', 'abc', 'a'.repeat(31), 'abcde-', 'abc_def', 'https://x.test']) {
      expect(authConfigProblem({ ...complete, IDENTITY_PLATFORM_PROJECT_ID: id }), id).toBe('IDENTITY_PLATFORM_PROJECT_ID is not a project ID');
    }
    for (const domain of ['https://a.test', 'a.test/x', 'a.test:3000', 'localhost', '-a.test', 'a b.test']) {
      expect(authConfigProblem({ ...complete, IDENTITY_PLATFORM_AUTH_DOMAIN: domain }), domain).toBe('IDENTITY_PLATFORM_AUTH_DOMAIN is not a host name');
    }
    expect(authConfigProblem({ ...complete, IDENTITY_PLATFORM_AUTH_DOMAIN: 'mixsim.example.test' })).toBeNull();
  });
});

describe('demoLogin（クイックログインの共有アカウント）', () => {
  it('メールとパスワードがそろい、形が正しければ返す（メールは小文字・前後の空白は除く）', () => {
    expect(demoLogin({ DEMO_LOGIN_EMAIL: ' Demo@Example.com\n', DEMO_LOGIN_PASSWORD: 'secret-1 \n' })).toEqual({
      email: 'demo@example.com',
      password: 'secret-1',
    });
  });

  it('どちらかが無い・空・形が違う（メールに @ が無い・パスワードが 6 文字未満）なら null', () => {
    expect(demoLogin({})).toBeNull();
    expect(demoLogin({ DEMO_LOGIN_EMAIL: 'demo@example.com' })).toBeNull();
    expect(demoLogin({ DEMO_LOGIN_PASSWORD: 'secret-1' })).toBeNull();
    expect(demoLogin({ DEMO_LOGIN_EMAIL: 'not-an-email', DEMO_LOGIN_PASSWORD: 'secret-1' })).toBeNull();
    expect(demoLogin({ DEMO_LOGIN_EMAIL: 'demo@example.com', DEMO_LOGIN_PASSWORD: '12345' })).toBeNull();
  });
});

describe('webAuthConfig', () => {
  it('ブラウザーへ渡す設定。authDomain の既定は <プロジェクト ID>.firebaseapp.com', () => {
    expect(webAuthConfig(complete)).toEqual({ apiKey: 'AIzaTestKey', authDomain: 'mixsim-test-1.firebaseapp.com', projectId: 'mixsim-test-1' });
    expect(webAuthConfig({ ...complete, IDENTITY_PLATFORM_AUTH_DOMAIN: ' auth.example.test ' })?.authDomain).toBe('auth.example.test');
  });

  it('足りなければ null', () => {
    expect(webAuthConfig({})).toBeNull();
  });
});

describe('セッション Cookie', () => {
  it('名前は、https（本番）のときだけ __Secure- を付ける', () => {
    expect(sessionCookieName(true)).toBe('__Secure-mixsim.session');
    expect(sessionCookieName(false)).toBe('mixsim.session');
    expect(isSecureContext({ NODE_ENV: 'production' })).toBe(true);
    expect(isSecureContext({ NODE_ENV: 'development' })).toBe(false);
    expect(isSecureContext({})).toBe(false);
  });

  it('置くときは HttpOnly・SameSite=Lax・14 日。本番は Secure も付く', () => {
    const prod = sessionSetCookie('abc.def.ghi', true);
    expect(prod).toBe(`__Secure-mixsim.session=abc.def.ghi; Max-Age=${SESSION_SECONDS}; Path=/; HttpOnly; SameSite=Lax; Secure`);
    expect(SESSION_SECONDS).toBe(14 * 24 * 60 * 60);
    expect(sessionSetCookie('abc.def.ghi', false)).toBe(`mixsim.session=abc.def.ghi; Max-Age=${SESSION_SECONDS}; Path=/; HttpOnly; SameSite=Lax`);
  });

  it('消すときは、同じ名前・同じ属性で Max-Age=0', () => {
    expect(sessionClearCookie(true)).toBe('__Secure-mixsim.session=; Max-Age=0; Path=/; HttpOnly; SameSite=Lax; Secure');
    expect(sessionClearCookie(false)).toBe('mixsim.session=; Max-Age=0; Path=/; HttpOnly; SameSite=Lax');
  });
});

describe('isSameOriginRequest', () => {
  const h = (headers: Record<string, string>) => new Headers(headers);

  it('Sec-Fetch-Site があれば、same-origin だけ true（Origin は見ない）', () => {
    expect(isSameOriginRequest(h({ 'sec-fetch-site': 'same-origin' }))).toBe(true);
    for (const site of ['cross-site', 'same-site', 'none']) expect(isSameOriginRequest(h({ 'sec-fetch-site': site })), site).toBe(false);
    expect(isSameOriginRequest(h({ 'sec-fetch-site': 'cross-site', origin: 'https://a.test', host: 'a.test' }))).toBe(false);
  });

  it('Sec-Fetch-Site が無いときは、Origin のホストが Host と同じときだけ true', () => {
    expect(isSameOriginRequest(h({ origin: 'https://a.test', host: 'a.test' }))).toBe(true);
    expect(isSameOriginRequest(h({ origin: 'https://evil.test', host: 'a.test' }))).toBe(false);
    expect(isSameOriginRequest(h({ origin: 'null', host: 'a.test' }))).toBe(false);
    expect(isSameOriginRequest(h({ origin: 'https://a.test' }))).toBe(false);
    expect(isSameOriginRequest(h({ host: 'a.test' }))).toBe(false);
    expect(isSameOriginRequest(h({}))).toBe(false);
  });
});

describe('readCookie', () => {
  it('名前が完全に一致する値だけを取り出す', () => {
    expect(readCookie('a=1; mixsim.session=x.y.z; b=2', 'mixsim.session')).toBe('x.y.z');
    expect(readCookie('a=1;mixsim.session=x.y.z', 'mixsim.session')).toBe('x.y.z');
    expect(readCookie('xmixsim.session=bad; mixsim.session.other=bad', 'mixsim.session')).toBeNull();
    expect(readCookie('mixsim.session=a=b', 'mixsim.session')).toBe('a=b');
  });

  it('無い・空・ヘッダーなしは null', () => {
    expect(readCookie(null, 'mixsim.session')).toBeNull();
    expect(readCookie('', 'mixsim.session')).toBeNull();
    expect(readCookie('mixsim.session=', 'mixsim.session')).toBeNull();
    expect(readCookie('novalue', 'novalue')).toBeNull();
  });
});
