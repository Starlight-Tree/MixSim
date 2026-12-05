import { beforeEach, describe, expect, it, vi } from 'vitest';

// 数えた回数は、モジュールが覚えるので、テストごとに読み直す
let target: typeof import('./rate-limit.ts');
beforeEach(async () => {
  vi.resetModules();
  target = await import('./rate-limit.ts');
});

const T0 = 1_700_000_000_000;

/** Cloud Run を通った要求。x-forwarded-for の最後が接続元（前の値は、利用者が足したもの）。 */
const request = (path: string, method = 'GET', forwardedFor: string | null = '203.0.113.10') =>
  new Request(`https://example.test${path}`, { method, headers: forwardedFor === null ? {} : { 'x-forwarded-for': forwardedFor } });

/** 上限まで数える。 */
const useUp = (ip = '203.0.113.10', now = T0) => {
  for (let i = 0; i < target.LIMIT; i++) expect(target.rateLimitResponse(request('/', 'GET', ip), now), `${i + 1} 回目`).toBeNull();
};

describe('rateLimitResponse', () => {
  it('同じ接続元から 60 秒に 60 回までは通し、61 回目から 429（画面と /api/auth/* を 1 つの数にまとめる）', () => {
    expect(target.LIMIT).toBe(60);
    expect(target.WINDOW_MS).toBe(60_000);
    const paths: [string, string][] = [['/', 'GET'], ['/login', 'GET'], ['/api/auth/token', 'GET'], ['/api/auth/sign-out', 'POST']];
    for (let i = 0; i < target.LIMIT; i++) {
      const [path, method] = paths[i % paths.length]!;
      expect(target.rateLimitResponse(request(path, method), T0 + i), `${i + 1} 回目`).toBeNull();
    }
    expect(target.rateLimitResponse(request('/privacy'), T0 + 100)?.status).toBe(429);
    expect(target.rateLimitResponse(request('/api/auth/sign-in/social', 'POST'), T0 + 200)?.status).toBe(429);
  });

  it('超えた画面は、429 と読める文。Retry-After（窓が終わるまでの秒数）を付け、覚えさせない', async () => {
    useUp('203.0.113.10', T0);
    const response = target.rateLimitResponse(request('/'), T0 + 10_000);
    expect(response?.status).toBe(429);
    expect(response?.headers.get('retry-after')).toBe('50');
    expect(response?.headers.get('cache-control')).toBe('no-store');
    expect(response?.headers.get('content-type')).toBe('text/plain; charset=utf-8');
    expect(await response?.text()).toContain('1 分ほど待って');
  });

  it('超えた /api/ は、429 と JSON', async () => {
    useUp('203.0.113.10', T0);
    const response = target.rateLimitResponse(request('/api/auth/sign-in/social', 'POST'), T0);
    expect(response?.status).toBe(429);
    expect(response?.headers.get('retry-after')).toBe('60');
    expect(response?.headers.get('content-type')).toContain('application/json');
    expect(await response?.json()).toEqual({ error: 'rate_limited' });
  });

  it('Retry-After は 1 秒未満にしない（窓の終わりの直前でも 1）', () => {
    useUp('203.0.113.10', T0);
    expect(target.rateLimitResponse(request('/'), T0 + 59_999)?.headers.get('retry-after')).toBe('1');
  });

  it('窓が終わったら、また 60 回まで通す', () => {
    useUp('203.0.113.10', T0);
    expect(target.rateLimitResponse(request('/'), T0 + 59_999)?.status).toBe(429);
    expect(target.rateLimitResponse(request('/'), T0 + 60_000)).toBeNull();
    for (let i = 1; i < target.LIMIT; i++) expect(target.rateLimitResponse(request('/'), T0 + 60_000), `${i + 1} 回目`).toBeNull();
    expect(target.rateLimitResponse(request('/'), T0 + 60_001)?.status).toBe(429);
  });

  it('接続元ごとに数える（別の接続元は影響されない）', () => {
    useUp('203.0.113.10', T0);
    expect(target.rateLimitResponse(request('/', 'GET', '203.0.113.10'), T0)?.status).toBe(429);
    expect(target.rateLimitResponse(request('/', 'GET', '203.0.113.11'), T0)).toBeNull();
  });

  it('接続元は x-forwarded-for の最後の値。先頭の値を変えても、数は変わらない（利用者は先頭の側を偽れる）', () => {
    useUp('203.0.113.10', T0);
    for (const header of ['203.0.113.10', '1.1.1.1, 203.0.113.10', '9.9.9.9,8.8.8.8 , 203.0.113.10']) {
      expect(target.rateLimitResponse(request('/', 'GET', header), T0)?.status, header).toBe(429);
    }
    // 最後が別の接続元なら、先頭が同じでも別の数
    expect(target.rateLimitResponse(request('/', 'GET', '203.0.113.10, 203.0.113.99'), T0)).toBeNull();
  });

  it('GET /api/auth/jwks は、数えずに通す（API が JWT の検証の鍵を取る）', () => {
    useUp('203.0.113.10', T0);
    for (const path of ['/api/auth/jwks', '/api/auth/jwks?x=1']) {
      expect(target.rateLimitResponse(request(path), T0), path).toBeNull();
    }
    // 数えない: 上限の手前の接続元が、jwks を呼んでも、残りは減らない
    const other = '203.0.113.20';
    for (let i = 0; i < target.LIMIT * 2; i++) expect(target.rateLimitResponse(request('/api/auth/jwks', 'GET', other), T0)).toBeNull();
    for (let i = 0; i < target.LIMIT; i++) expect(target.rateLimitResponse(request('/', 'GET', other), T0)).toBeNull();
  });

  it('jwks に似た経路と、GET でない呼び出しは数える', () => {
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
    useUp('203.0.113.10', T0);
    for (const [path, method] of others) {
      expect(target.rateLimitResponse(request(path, method), T0)?.status, `${method} ${path}`).toBe(429);
    }
  });

  it('x-forwarded-for がない要求・IP の形でない値は、数えずに通す（Cloud Run を通る要求には必ず付く）', () => {
    for (let i = 0; i < target.LIMIT * 2; i++) {
      for (const header of [null, '', '  ', ',', 'unknown', '<script>']) {
        expect(target.rateLimitResponse(request('/', 'GET', header), T0), String(header)).toBeNull();
      }
    }
  });

  it('IPv6 は、同じ /64 なら 1 つの数にまとめる', () => {
    useUp('2001:db8:0:1::1', T0);
    expect(target.rateLimitResponse(request('/', 'GET', '2001:DB8:0:1:ffff:ffff:ffff:ffff'), T0)?.status).toBe(429);
    expect(target.rateLimitResponse(request('/', 'GET', '2001:db8:0:2::1'), T0)).toBeNull();
  });
});

describe('古い記録の掃除', () => {
  it('窓が終わった接続元の記録は、次の呼び出しで捨てる（メモリが増え続けない）', () => {
    for (let i = 0; i < 100; i++) target.countHit(`10.0.0.${i}`, T0);
    expect(target.trackedKeys()).toBe(100);
    // 窓の終わりの 1 ミリ秒前は、まだ残っている
    target.countHit('10.1.0.1', T0 + target.WINDOW_MS - 1);
    expect(target.trackedKeys()).toBe(101);
    // 終わったら、古い 100 件が消え、あとから入れた 1 件と新しい 1 件が残る
    target.countHit('10.1.0.2', T0 + target.WINDOW_MS);
    expect(target.trackedKeys()).toBe(2);
  });

  it('覚える接続元の数に上限がある。越えたら、期限がいちばん近い（いちばん古い）記録から捨てる', () => {
    for (let i = 0; i < target.MAX_KEYS; i++) target.countHit(`k${i}`, T0 + i);
    expect(target.trackedKeys()).toBe(target.MAX_KEYS);
    // k0 を上限まで数えてある。新しい接続元が入ると、k0 の記録が捨てられて、数え直しになる
    for (let i = 1; i < target.LIMIT; i++) target.countHit('k0', T0 + 1_000);
    expect(target.countHit('k0', T0 + 1_000)).toBeGreaterThanOrEqual(1);
    target.countHit('new-1', T0 + 2_000);
    expect(target.trackedKeys()).toBe(target.MAX_KEYS);
    expect(target.countHit('k0', T0 + 2_000)).toBeNull();
  });
});

describe('clientKey', () => {
  it('IPv4 はそのまま。IPv4 を写した IPv6 は IPv4 にする', () => {
    expect(target.clientKey('203.0.113.10')).toBe('203.0.113.10');
    expect(target.clientKey('::ffff:203.0.113.10')).toBe('203.0.113.10');
  });

  it('複数の値は、最後だけを使う。空白・大文字は整える', () => {
    expect(target.clientKey('1.1.1.1, 2.2.2.2 ,203.0.113.10')).toBe('203.0.113.10');
    expect(target.clientKey(' 2001:DB8:0:1::1 ')).toBe('2001:db8:0:1::/64');
    expect(target.clientKey('203.0.113.10,')).toBeNull();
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

  it('値がない・IP の形でないものは null（数えない）', () => {
    for (const value of [null, '', '  ', 'unknown', 'a b', 'x'.repeat(100)]) {
      expect(target.clientKey(value), String(value)).toBeNull();
    }
  });
});
