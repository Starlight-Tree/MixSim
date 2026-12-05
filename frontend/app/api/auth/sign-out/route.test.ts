import { describe, expect, it } from 'vitest';
import { POST } from './route';

const post = (headers: Record<string, string> = {}) =>
  new Request('https://mixsim.example.test/api/auth/sign-out', { method: 'POST', headers: { 'sec-fetch-site': 'same-origin', ...headers } });

describe('POST /api/auth/sign-out', () => {
  it('セッション Cookie を消す（Cookie が無くても成功）', async () => {
    const response = await POST(post());
    expect(response.status).toBe(200);
    expect(response.headers.get('set-cookie')).toBe('mixsim.session=; Max-Age=0; Path=/; HttpOnly; SameSite=Lax');
    expect(await response.json()).toEqual({ ok: true });
  });

  it('Sec-Fetch-Site も Origin も無い呼び出しは断る', async () => {
    const request = post();
    request.headers.delete('sec-fetch-site');
    expect((await POST(request)).status).toBe(403);
  });

  it('別のサイトからの呼び出しは、Cookie を消さずに 403（ほかのサイトに、ログアウトさせない）', async () => {
    for (const site of ['cross-site', 'same-site']) {
      const response = await POST(post({ 'sec-fetch-site': site }));
      expect(response.status, site).toBe(403);
      expect(response.headers.get('set-cookie')).toBeNull();
    }
  });
});
