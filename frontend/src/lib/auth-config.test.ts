import { describe, expect, it } from 'vitest';
import { AUTH_COOKIE_PREFIX, authConfigProblem } from './auth-config';

const ok = {
  BETTER_AUTH_SECRET: 'x'.repeat(40),
  BETTER_AUTH_URL: 'http://localhost:3600',
  GOOGLE_CLIENT_ID: 'id',
  GOOGLE_CLIENT_SECRET: 'secret',
  DATABASE_URL: 'postgresql://u:p@db:5432/d',
};

describe('authConfigProblem', () => {
  it('全部そろっていれば問題なし', () => {
    expect(authConfigProblem(ok)).toBeNull();
  });

  it('未設定・空白だけの変数名を挙げる（値は出さない）', () => {
    expect(authConfigProblem({ ...ok, BETTER_AUTH_SECRET: undefined })).toBe('missing: BETTER_AUTH_SECRET');
    expect(authConfigProblem({ ...ok, GOOGLE_CLIENT_ID: '  ', GOOGLE_CLIENT_SECRET: '' })).toBe('missing: GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET');
    expect(authConfigProblem({})).toContain('DATABASE_URL');
  });

  it('公開されている既定の Secret・短すぎる Secret は通さない（値は出さない）', () => {
    expect(authConfigProblem({ ...ok, BETTER_AUTH_SECRET: 'better-auth-secret-123456789' })).toBe('BETTER_AUTH_SECRET is the public default value');
    expect(authConfigProblem({ ...ok, BETTER_AUTH_SECRET: 'short' })).toBe('BETTER_AUTH_SECRET is shorter than 32 characters');
  });

  it('BETTER_AUTH_URL は http(s) の URL だけ通す（localhost:3600 のような書き間違いを、起動のときに止める）', () => {
    for (const bad of ['localhost:3600', 'example.com', 'https//x.example', 'ftp://x.example', 'http://']) {
      expect(authConfigProblem({ ...ok, BETTER_AUTH_URL: bad }), bad).toBe('BETTER_AUTH_URL is not an http(s) URL');
    }
    expect(authConfigProblem({ ...ok, BETTER_AUTH_URL: 'https://mixsim.example.com/' })).toBeNull();
  });
});

describe('AUTH_COOKIE_PREFIX', () => {
  it('既定の better-auth ではない（同じ localhost の別のアプリと Cookie を取り合わない）', () => {
    expect(AUTH_COOKIE_PREFIX).not.toContain('better-auth');
    expect(AUTH_COOKIE_PREFIX).toMatch(/^[a-z][a-z0-9-]*$/);
  });
});
