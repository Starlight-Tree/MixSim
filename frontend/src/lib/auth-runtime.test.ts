// Better Auth の作り方（Node は使い回し、Cloudflare Workers は要求ごと）。DB には接続しない（Pool は作るだけで、問い合わせない）。
import { getIP } from 'better-auth/api';
import type pg from 'pg';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const cloudflare = vi.hoisted(() => ({
  env: {} as { HYPERDRIVE?: { connectionString: string } },
  closing: [] as Promise<unknown>[],
}));
vi.mock('@opennextjs/cloudflare', () => ({
  getCloudflareContext: () => ({ env: cloudflare.env, ctx: { waitUntil: (task: Promise<unknown>) => cloudflare.closing.push(task) } }),
}));

const settings = {
  BETTER_AUTH_URL: 'https://mixsim.example.test',
  BETTER_AUTH_SECRET: 'test-secret-0123456789-0123456789-0123456789',
  GOOGLE_CLIENT_ID: 'test-id.apps.googleusercontent.com',
  GOOGLE_CLIENT_SECRET: 'test-secret',
  DATABASE_URL: 'postgresql://x:y@127.0.0.1:1/from-env',
};
const hyperdrive = 'postgresql://x:y@127.0.0.1:1/from-hyperdrive';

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
  cloudflare.env = { HYPERDRIVE: { connectionString: hyperdrive } };
  cloudflare.closing = [];
  vi.spyOn(console, 'warn').mockImplementation(() => {});
});
afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

it('起動時の表の検査はしない（作るたびに DB へ問い合わせないように）', async () => {
  const { withAuth } = await load();
  await withAuth(async (auth) => {
    expect(auth?.options.advanced?.database?.validateSchema).toBe(false);
  });
});

describe('Node', () => {
  it('接続元の IP は、cf-connecting-ip を信じない（既定のまま）', async () => {
    const { withAuth } = await load();
    await withAuth(async (auth) => {
      const headers = new Headers({ 'cf-connecting-ip': '203.0.113.7', 'x-forwarded-for': '198.51.100.1' });
      expect(getIP(headers, auth!.options)).toBe('198.51.100.1');
    });
  });

  it('1 つを使い回し、接続は閉じない', async () => {
    const { withAuth } = await load();
    const first = await withAuth(async (auth) => auth);
    const second = await withAuth(async (auth) => auth);
    expect(second).toBe(first);
    expect(poolOf(first).options).toMatchObject({ connectionString: settings.DATABASE_URL, max: 4 });
    expect(poolOf(first).ended).toBe(false);
    expect(cloudflare.closing).toHaveLength(0);
  });

  it('設定が足りなければ null', async () => {
    vi.stubEnv('GOOGLE_CLIENT_ID', '');
    const { withAuth, authConfigured } = await load();
    expect(await withAuth(async (auth) => auth)).toBeNull();
    expect(await authConfigured()).toBe(false);
  });
});

describe('Cloudflare Workers', () => {
  beforeEach(() => vi.stubGlobal('navigator', { userAgent: 'Cloudflare-Workers' }));

  it('接続元の IP は、cf-connecting-ip から読む（x-forwarded-for は読まない）', async () => {
    const { withAuth } = await load();
    await withAuth(async (auth) => {
      const headers = new Headers({ 'cf-connecting-ip': '203.0.113.7', 'x-forwarded-for': '198.51.100.1' });
      expect(getIP(headers, auth!.options)).toBe('203.0.113.7');
    });
  });

  it('呼ぶたびに、Hyperdrive への接続 1 本で作り、使った後で閉じる', async () => {
    const { withAuth, authConfigured } = await load();
    const used: Auth[] = [];
    for (let i = 0; i < 2; i++) {
      const result = await withAuth(async (auth) => {
        expect(poolOf(auth).ended).toBe(false);
        used.push(auth);
        return 'result';
      });
      expect(result).toBe('result');
    }
    expect(used[1]).not.toBe(used[0]);
    expect(cloudflare.closing).toHaveLength(2);
    await Promise.all(cloudflare.closing);
    for (const auth of used) {
      expect(poolOf(auth).options).toMatchObject({ connectionString: hyperdrive, max: 1 });
      expect(poolOf(auth).ended).toBe(true);
    }
    expect(await authConfigured()).toBe(true);
  });

  it('接続のエラーは、閉じる前は記録し、閉じた後は記録しない', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => {});
    const { withAuth } = await load();
    let used: Auth = null;
    await withAuth(async (auth) => {
      used = auth;
      poolOf(auth).emit('error', new TypeError('secret detail'));
    });
    expect(logged.mock.calls).toEqual([['auth: database pool error: TypeError']]);
    await Promise.all(cloudflare.closing);
    poolOf(used).emit('error', new TypeError('This socket has been closed.'));
    expect(logged).toHaveBeenCalledTimes(1);
  });

  it('use が失敗しても閉じる', async () => {
    const { withAuth } = await load();
    let used: Auth = null;
    await expect(
      withAuth(async (auth) => {
        used = auth;
        throw new Error('boom');
      }),
    ).rejects.toThrow('boom');
    await Promise.all(cloudflare.closing);
    expect(poolOf(used).ended).toBe(true);
  });

  it('Hyperdrive がなければ、環境変数の DATABASE_URL では動かさない', async () => {
    cloudflare.env = {};
    const { withAuth, authConfigured } = await load();
    expect(await withAuth(async (auth) => auth)).toBeNull();
    expect(await authConfigured()).toBe(false);
    expect(cloudflare.closing).toHaveLength(0);
  });
});
