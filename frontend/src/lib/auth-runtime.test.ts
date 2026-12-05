// Better Auth の作り方（1 つを使い回し、DB の接続は少なく）と、接続元の IP の読み方。DB には接続しない（Pool は作るだけで、問い合わせない）。
import { getIP } from 'better-auth/api';
import type pg from 'pg';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const settings = {
  BETTER_AUTH_URL: 'https://mixsim.example.test',
  BETTER_AUTH_SECRET: 'test-secret-0123456789-0123456789-0123456789',
  GOOGLE_CLIENT_ID: 'test-id.apps.googleusercontent.com',
  GOOGLE_CLIENT_SECRET: 'test-secret',
  DATABASE_URL: 'postgresql://x:y@127.0.0.1:1/from-env',
};

type AuthModule = typeof import('./auth.ts');
type Auth = Parameters<Parameters<AuthModule['withAuth']>[0]>[0];
const poolOf = (auth: Auth) => auth!.options.database as pg.Pool;

async function load(): Promise<AuthModule> {
  vi.resetModules();
  delete (globalThis as { __mixsimAuth?: unknown }).__mixsimAuth;
  return import('./auth.ts');
}

beforeEach(() => {
  for (const [name, value] of Object.entries(settings)) vi.stubEnv(name, value);
  vi.spyOn(console, 'warn').mockImplementation(() => {});
});
afterEach(() => {
  vi.unstubAllEnvs();
});

it('起動時の表の検査はしない（DB へ問い合わせて、止まっていた DB の再開を待たせないように）', async () => {
  const { withAuth } = await load();
  await withAuth(async (auth) => {
    expect(auth?.options.advanced?.database?.validateSchema).toBe(false);
  });
});

describe('接続元の IP', () => {
  it('cf-connecting-ip は使わない', async () => {
    const { withAuth } = await load();
    await withAuth(async (auth) => {
      const headers = new Headers({ 'cf-connecting-ip': '203.0.113.7', 'x-forwarded-for': '198.51.100.1' });
      expect(getIP(headers, auth!.options)).toBe('198.51.100.1');
    });
  });

  it('x-forwarded-for は、値が 1 つのときだけ信じる（利用者が足した先頭の値を、接続元にしない）', async () => {
    const { withAuth } = await load();
    await withAuth(async (auth) => {
      const spoofed = new Headers({ 'x-forwarded-for': '203.0.113.7, 198.51.100.1' });
      // 検査の環境（NODE_ENV=test）は、IP が決まらないとき 127.0.0.1 にする。偽られた先頭の値にはならない
      expect(getIP(spoofed, auth!.options)).not.toBe('203.0.113.7');
      expect(getIP(spoofed, auth!.options)).not.toBe('198.51.100.1');
    });
  });
});

describe('作り方', () => {
  it('1 つを使い回し、DB の接続は DATABASE_URL に 3 本まで。接続は閉じない', async () => {
    const { withAuth } = await load();
    const first = await withAuth(async (auth) => auth);
    const second = await withAuth(async (auth) => auth);
    expect(second).toBe(first);
    expect(poolOf(first).options).toMatchObject({ connectionString: settings.DATABASE_URL, max: 3 });
    expect(poolOf(first).ended).toBe(false);
  });

  it('use の中の失敗は、そのまま投げ、接続は閉じない', async () => {
    const { withAuth } = await load();
    let used: Auth = null;
    await expect(
      withAuth(async (auth) => {
        used = auth;
        throw new Error('boom');
      }),
    ).rejects.toThrow('boom');
    expect(poolOf(used).ended).toBe(false);
  });

  it('接続のエラーは、名前だけを記録する（本文は出さない）', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { withAuth } = await load();
    await withAuth(async (auth) => {
      poolOf(auth).emit('error', new TypeError('secret detail'));
    });
    expect(logged.mock.calls).toEqual([['auth: database pool error: TypeError']]);
  });

  it('設定が足りなければ null。DATABASE_URL がなければ足りない', async () => {
    vi.stubEnv('GOOGLE_CLIENT_ID', '');
    const { withAuth, authConfigured } = await load();
    expect(await withAuth(async (auth) => auth)).toBeNull();
    expect(await authConfigured()).toBe(false);

    vi.stubEnv('GOOGLE_CLIENT_ID', settings.GOOGLE_CLIENT_ID);
    vi.stubEnv('DATABASE_URL', '');
    const reloaded = await load();
    expect(await reloaded.withAuth(async (auth) => auth)).toBeNull();
    expect(await reloaded.authConfigured()).toBe(false);
  });

  it('そろっていれば、ログインの設定は使える', async () => {
    const { authConfigured } = await load();
    expect(await authConfigured()).toBe(true);
  });
});
