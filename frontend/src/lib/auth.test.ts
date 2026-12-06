// セッションの作り方・確かめ方。Google（Identity Platform）には接続しない（Auth は偽物）。
import type { Auth } from 'firebase-admin/auth';
import { describe, expect, it, vi } from 'vitest';
import { createSession, LoginRefused, verifySession, withAuth } from './auth.ts';
import { SESSION_SECONDS } from './auth-config.ts';

const NOW = 1_800_000_000;
const goodToken = {
  uid: 'Zk3tQ0bX9mA1nP7sD5fG2hJ4kL6a',
  email: 'tanaka@example.com',
  auth_time: NOW - 30,
  firebase: { sign_in_provider: 'google.com' },
};

function fakeAuth(overrides: Partial<Record<'verifyIdToken' | 'createSessionCookie' | 'verifySessionCookie', unknown>> = {}) {
  const auth = {
    verifyIdToken: vi.fn(async () => goodToken),
    createSessionCookie: vi.fn(async () => 'session.cookie.jwt'),
    verifySessionCookie: vi.fn(async () => goodToken),
    ...overrides,
  };
  return { auth, typed: auth as unknown as Auth };
}

const refusedWith = async (promise: Promise<unknown>) => {
  const error = await promise.then(
    () => null,
    (e: unknown) => e,
  );
  expect(error).toBeInstanceOf(LoginRefused);
  return (error as LoginRefused).reason;
};

describe('createSession（ID トークンをセッション Cookie に替える）', () => {
  it('Google でのログインで、メールがあり、先ほどのログインなら、14 日のセッション Cookie を作る', async () => {
    const { auth, typed } = fakeAuth();
    await expect(createSession(typed, 'id-token', NOW)).resolves.toBe('session.cookie.jwt');
    expect(auth.verifyIdToken).toHaveBeenCalledWith('id-token'); // 失効の確認はしない（第 2 引数なし）
    expect(auth.createSessionCookie).toHaveBeenCalledWith('id-token', { expiresIn: SESSION_SECONDS * 1000 });
  });

  it('ID トークンが確かめられなければ断る（Cookie は作らない）', async () => {
    const { auth, typed } = fakeAuth({ verifyIdToken: vi.fn(async () => Promise.reject(new Error('bad signature'))) });
    expect(await refusedWith(createSession(typed, 'forged', NOW))).toBe('invalid_token');
    expect(auth.createSessionCookie).not.toHaveBeenCalled();
  });

  it('Google 以外のログイン方法は断る（メール・パスワードも、デモ用の共有アカウントが無ければ断る）', async () => {
    for (const provider of ['password', 'anonymous', 'custom', 'github.com', undefined]) {
      const { auth, typed } = fakeAuth({
        verifyIdToken: vi.fn(async () => ({ ...goodToken, firebase: provider === undefined ? {} : { sign_in_provider: provider } })),
      });
      expect(await refusedWith(createSession(typed, 't', NOW)), String(provider)).toBe('provider');
      expect(auth.createSessionCookie).not.toHaveBeenCalled();
    }
  });

  describe('デモ用の共有アカウント（メール・パスワードのログイン）', () => {
    const demoToken = { ...goodToken, email: 'Demo@Example.com', firebase: { sign_in_provider: 'password' } };
    const withToken = (token: object) => fakeAuth({ verifyIdToken: vi.fn(async () => token) });

    it('デモのメールでのメール・パスワードのログインは通す（大文字小文字は区別しない）', async () => {
      const { auth, typed } = withToken(demoToken);
      await expect(createSession(typed, 't', NOW, 'demo@example.com')).resolves.toBe('session.cookie.jwt');
      expect(auth.createSessionCookie).toHaveBeenCalledTimes(1);
    });

    it('デモのメール以外のメール・パスワードは断る', async () => {
      const { auth, typed } = withToken({ ...demoToken, email: 'someone@example.com' });
      expect(await refusedWith(createSession(typed, 't', NOW, 'demo@example.com'))).toBe('provider');
      expect(auth.createSessionCookie).not.toHaveBeenCalled();
    });

    it('デモが設定されていない（null）ときは、デモのメールでも断る', async () => {
      const { auth, typed } = withToken(demoToken);
      expect(await refusedWith(createSession(typed, 't', NOW, null))).toBe('provider');
      expect(await refusedWith(createSession(typed, 't', NOW))).toBe('provider');
      expect(auth.createSessionCookie).not.toHaveBeenCalled();
    });

    it('デモのメールでも、メール・パスワード以外の方法（Google 以外）は断る', async () => {
      const { typed } = withToken({ ...demoToken, firebase: { sign_in_provider: 'custom' } });
      expect(await refusedWith(createSession(typed, 't', NOW, 'demo@example.com'))).toBe('provider');
    });

    it('デモでも、5 分を超えた ID トークンは断る', async () => {
      const { typed } = withToken({ ...demoToken, auth_time: NOW - 301 });
      expect(await refusedWith(createSession(typed, 't', NOW, 'demo@example.com'))).toBe('stale');
    });
  });

  it('メールが無い・空・文字列でないなら断る', async () => {
    for (const email of [undefined, '', 5, null]) {
      const { typed } = fakeAuth({ verifyIdToken: vi.fn(async () => ({ ...goodToken, email })) });
      expect(await refusedWith(createSession(typed, 't', NOW)), String(email)).toBe('no_email');
    }
  });

  it('ログインしてから 5 分を超えた ID トークンは断る（ちょうど 5 分は通す）', async () => {
    const at = (age: number) => fakeAuth({ verifyIdToken: vi.fn(async () => ({ ...goodToken, auth_time: NOW - age })) }).typed;
    await expect(createSession(at(300), 't', NOW)).resolves.toBe('session.cookie.jwt');
    expect(await refusedWith(createSession(at(301), 't', NOW))).toBe('stale');
    const noTime = fakeAuth({ verifyIdToken: vi.fn(async () => ({ ...goodToken, auth_time: undefined })) }).typed;
    expect(await refusedWith(createSession(noTime, 't', NOW))).toBe('stale');
  });

  it('Cookie の作成で失敗したら、断りでなく、そのままの失敗（設定・接続の誤り）', async () => {
    const failure = new Error('permission denied');
    const { typed } = fakeAuth({ createSessionCookie: vi.fn(async () => Promise.reject(failure)) });
    await expect(createSession(typed, 't', NOW)).rejects.toBe(failure);
  });
});

describe('verifySession（セッション Cookie から、ログイン中の人）', () => {
  it('有効なら、uid とメール。失効の確認はしない', async () => {
    const { auth, typed } = fakeAuth();
    await expect(verifySession(typed, 'cookie')).resolves.toEqual({ uid: goodToken.uid, email: goodToken.email, name: null });
    expect(auth.verifySessionCookie).toHaveBeenCalledWith('cookie', false);
  });

  it('表示名（name）があれば返す。空・文字列でないなら null', async () => {
    const named = fakeAuth({ verifySessionCookie: vi.fn(async () => ({ ...goodToken, name: ' デモ用アカウント ' })) }).typed;
    await expect(verifySession(named, 'cookie')).resolves.toEqual({ uid: goodToken.uid, email: goodToken.email, name: 'デモ用アカウント' });
    for (const name of ['', '  ', 5, null]) {
      const unnamed = fakeAuth({ verifySessionCookie: vi.fn(async () => ({ ...goodToken, name })) }).typed;
      await expect(verifySession(unnamed, 'cookie'), String(name)).resolves.toMatchObject({ name: null });
    }
  });

  it('無効・期限切れ・メールなしは null', async () => {
    const bad = fakeAuth({ verifySessionCookie: vi.fn(async () => Promise.reject(new Error('expired'))) }).typed;
    await expect(verifySession(bad, 'cookie')).resolves.toBeNull();
    const noEmail = fakeAuth({ verifySessionCookie: vi.fn(async () => ({ ...goodToken, email: undefined })) }).typed;
    await expect(verifySession(noEmail, 'cookie')).resolves.toBeNull();
  });
});

describe('withAuth', () => {
  it('設定が足りなければ、道具を作らずに null（足りない変数の名前をログに 1 回出す）', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const use = vi.fn(async () => 'used');
    await expect(withAuth(use, {})).resolves.toBeNull();
    await expect(withAuth(use, {})).resolves.toBeNull();
    expect(use).not.toHaveBeenCalled();
    expect(warn).toHaveBeenCalledTimes(1);
    expect(warn.mock.calls[0]?.[0]).toContain('IDENTITY_PLATFORM_PROJECT_ID');
    warn.mockRestore();
  });
});
