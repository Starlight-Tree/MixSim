import { readFileSync } from 'node:fs';
import { beforeEach, describe, expect, it, vi } from 'vitest';

// binding がないことの記録は、モジュールが覚えるので、テストごとに読み直す
let target: typeof import('./rate-limit.ts');
beforeEach(async () => {
  vi.resetModules();
  target = await import('./rate-limit.ts');
});

const request = (path: string, method = 'GET', ip: string | null = '203.0.113.10') =>
  new Request(`https://example.test${path}`, { method, headers: ip === null ? {} : { 'cf-connecting-ip': ip } });

const limiter = (success: boolean) => {
  const limit = vi.fn(async (_options: { key: string }) => ({ success }));
  return { limit, env: { RATE_LIMITER: { limit } } };
};

describe('rateLimitResponse', () => {
  it('上限の中は通す。画面と /api/auth/* を、接続元の IP の 1 つの数にまとめる', async () => {
    const { limit, env } = limiter(true);
    for (const [path, method] of [['/', 'GET'], ['/login', 'GET'], ['/api/auth/token', 'GET'], ['/api/auth/sign-out', 'POST']]) {
      expect(await target.rateLimitResponse(request(path!, method), env)).toBeNull();
    }
    expect(limit.mock.calls).toEqual(Array(4).fill([{ key: '203.0.113.10' }]));
  });

  it('超えた画面は、429 と読める文。Retry-After を付け、覚えさせない', async () => {
    const response = await target.rateLimitResponse(request('/'), limiter(false).env);
    expect(response?.status).toBe(429);
    expect(response?.headers.get('retry-after')).toBe('60');
    expect(response?.headers.get('cache-control')).toBe('no-store');
    expect(response?.headers.get('content-type')).toBe('text/plain; charset=utf-8');
    expect(await response?.text()).toContain('1 分ほど待って');
  });

  it('超えた /api/auth/* は、429 と JSON', async () => {
    const response = await target.rateLimitResponse(request('/api/auth/sign-in/social', 'POST'), limiter(false).env);
    expect(response?.status).toBe(429);
    expect(response?.headers.get('retry-after')).toBe('60');
    expect(await response?.json()).toEqual({ error: 'rate_limited' });
  });

  it('GET /api/auth/jwks は、数えずに通す（API が JWT の検証の鍵を取る）', async () => {
    const { limit, env } = limiter(false);
    for (const path of ['/api/auth/jwks', '/api/auth/jwks?x=1']) {
      expect(await target.rateLimitResponse(request(path), env)).toBeNull();
    }
    expect(limit).not.toHaveBeenCalled();
  });

  it('jwks に似た経路と、GET でない呼び出しは数える', async () => {
    const { limit, env } = limiter(false);
    const others: [string, string][] = [
      ['/api/auth/jwks', 'HEAD'],
      ['/api/auth/jwks', 'POST'],
      ['/api/auth/jwks/', 'GET'],
      ['/api/auth/jwks/x', 'GET'],
      ['//api/auth/jwks', 'GET'],
      ['/api/auth/%6A%77%6B%73', 'GET'],
      ['/API/AUTH/JWKS', 'GET'],
      ['/?p=/api/auth/jwks', 'GET'],
    ];
    for (const [path, method] of others) {
      expect((await target.rateLimitResponse(request(path, method), env))?.status, `${method} ${path}`).toBe(429);
    }
    expect(limit).toHaveBeenCalledTimes(others.length);
  });

  it('binding がなければ通して、ログは 1 回だけ', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    expect(await target.rateLimitResponse(request('/'), {})).toBeNull();
    expect(await target.rateLimitResponse(request('/api/auth/token'), {})).toBeNull();
    expect(warn).toHaveBeenCalledTimes(1);
  });

  it('呼び出しが失敗したら通す。ログは例外の名前だけ（本文と IP は出さない）', async () => {
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    const env = { RATE_LIMITER: { limit: async () => Promise.reject(new TypeError('detail 203.0.113.10')) } };
    expect(await target.rateLimitResponse(request('/'), env)).toBeNull();
    expect(error.mock.calls).toEqual([['rate-limit: limit() failed: TypeError']]);
  });
});

describe('clientKey', () => {
  it('IPv4 はそのまま。IPv4 を写した IPv6 は IPv4 にする', () => {
    expect(target.clientKey('203.0.113.10')).toBe('203.0.113.10');
    expect(target.clientKey('::ffff:203.0.113.10')).toBe('203.0.113.10');
  });

  it('IPv6 は、省略や大文字の書き方が違っても、同じ /64 なら同じ数にする', () => {
    const key = '2001:db8:0:1::/64';
    for (const ip of ['2001:db8:0:1::1', '2001:DB8:0:1:ffff:ffff:ffff:ffff', '2001:0db8:0000:0001:0000:0000:0000:0002', '2001:db8::1:0:0:0:9']) {
      expect(target.clientKey(ip), ip).toBe(key);
    }
    expect(target.clientKey('2001:db8:0:2::1')).toBe('2001:db8:0:2::/64');
    expect(target.clientKey('2001:db8::1')).toBe('2001:db8:0:0::/64');
    expect(target.clientKey('::1')).toBe('0:0:0:0::/64');
  });

  it('IP がない要求は、まとめて 1 つの数にする', async () => {
    expect(target.clientKey(null)).toBe('unknown');
    expect(target.clientKey('  ')).toBe('unknown');
    const { limit, env } = limiter(true);
    await target.rateLimitResponse(request('/', 'GET', null), env);
    expect(limit).toHaveBeenCalledWith({ key: 'unknown' });
  });
});

describe('wrangler.jsonc', () => {
  // binding がないと黙って通すので、設定が消えたり、入口が戻ったりしないことを確かめる。コメントは、行の全体のものだけを除く
  const config = JSON.parse(readFileSync(new URL('../../wrangler.jsonc', import.meta.url), 'utf8').replace(/^\s*\/\/.*$/gm, ''));

  it('入口は、回数制限をかける worker.ts', () => {
    expect(config.main).toBe('worker.ts');
  });

  it('回数制限の binding があり、period はコードの Retry-After と同じ', () => {
    expect(config.ratelimits).toEqual([
      { name: 'RATE_LIMITER', namespace_id: expect.stringMatching(/^[1-9]\d*$/), simple: { limit: 60, period: target.RETRY_AFTER_SECONDS } },
    ]);
    expect([10, 60]).toContain(target.RETRY_AFTER_SECONDS);
  });

  it('静的なファイルは Worker を呼ばない（run_worker_first を足さない）', () => {
    expect(config.assets.run_worker_first).toBeUndefined();
  });
});
