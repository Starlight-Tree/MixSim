// 入口の proxy.ts: 回数制限をかけて、通す要求は Next.js へ渡す。数え方そのものは src/lib/rate-limit.test.ts。
import { NextRequest } from 'next/server';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// 数えた回数は、モジュールが覚えるので、テストごとに読み直す
let target: typeof import('./proxy.ts');
beforeEach(async () => {
  vi.resetModules();
  vi.stubEnv('NODE_ENV', 'production');
  target = await import('./proxy.ts');
});
afterEach(() => vi.unstubAllEnvs());

const request = (path: string, forwardedFor = '203.0.113.10') =>
  new NextRequest(`https://mixsim.example.test${path}`, { headers: { 'x-forwarded-for': forwardedFor } });

describe('proxy', () => {
  it('上限の中は、そのまま Next.js へ渡す', () => {
    const response = target.proxy(request('/login'));
    expect(response.status).toBe(200);
    expect(response.headers.get('x-middleware-next')).toBe('1');
  });

  it('同じ接続元の 61 回目は 429 で、Next.js へ渡さない', async () => {
    for (let i = 0; i < 60; i++) expect(target.proxy(request('/privacy')).headers.get('x-middleware-next'), `${i + 1} 回目`).toBe('1');
    const response = target.proxy(request('/'));
    expect(response.status).toBe(429);
    expect(response.headers.get('x-middleware-next')).toBeNull();
    expect(response.headers.get('retry-after')).toMatch(/^\d+$/);
    expect(target.proxy(request('/', '203.0.113.99')).headers.get('x-middleware-next')).toBe('1');
  });

  it('x-forwarded-for がなければ数えない', () => {
    for (let i = 0; i < 100; i++) {
      const response = target.proxy(new NextRequest('http://localhost:3000/'));
      expect(response.headers.get('x-middleware-next'), `${i + 1} 回目`).toBe('1');
    }
  });

  it('本番でなければ（手元の next dev）、回数をいくら超えても止めない', async () => {
    vi.stubEnv('NODE_ENV', 'development');
    vi.resetModules();
    target = await import('./proxy.ts');
    for (let i = 0; i < 100; i++) expect(target.proxy(request('/privacy')).headers.get('x-middleware-next'), `${i + 1} 回目`).toBe('1');
  });
});

describe('matcher', () => {
  // Next.js は matcher を、先頭の / から始まる経路の全体に当てる
  const matches = (path: string) => target.config.matcher.some((source) => new RegExp(`^${source}$`).test(path));

  it('画面と /api/ の経路は数える', () => {
    for (const path of ['/', '/login', '/privacy', '/api/auth/session', '/api/auth/sign-out', '/api/chat/turn', '/api/chat/report-pdf', '/not-found']) {
      expect(matches(path), path).toBe(true);
    }
  });

  it('静的な資産（_next/static・public/・app/icon.svg）は数えない', () => {
    for (const path of [
      '/_next/static/chunks/main.js',
      '/_next/static/css/app.css',
      '/_next/image',
      '/legacy/style.css',
      '/images/google-g.svg',
      '/images/mock.svg',
      '/icon.svg',
      '/icons-license.txt',
    ]) {
      expect(matches(path), path).toBe(false);
    }
  });

  it('public/ にあるものは、全部 matcher の外にしてある（足したのに、ここに足し忘れない）', async () => {
    const { readdirSync } = await import('node:fs');
    const entries = readdirSync(new URL('./public', import.meta.url), { withFileTypes: true });
    for (const entry of entries) {
      const path = entry.isDirectory() ? `/${entry.name}/x.png` : `/${entry.name}`;
      expect(matches(path), path).toBe(false);
    }
  });
});
