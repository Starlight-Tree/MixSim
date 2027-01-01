import { afterEach, describe, expect, it, vi } from 'vitest';
import { POST } from './route';
import { DELETE } from './[id]/route';

const COOKIE = 'other=1; mixsim.session=aaa.bbb.ccc';

afterEach(() => vi.unstubAllGlobals());

/** API（Go）の偽物。受け取った要求を返す */
function api(answer: () => Response | Promise<Response>) {
  const upstream = vi.fn(async (_url: string, _init: RequestInit) => answer());
  vi.stubGlobal('fetch', upstream);
  return upstream;
}

const send = (method: 'POST' | 'DELETE', { site = 'same-origin' as string | null, cookie = COOKIE, body = '{"mix_id":1}', id = '8', type = 'application/json' } = {}) => {
  const headers = { ...(site ? { 'sec-fetch-site': site } : {}), cookie, ...(method === 'POST' ? { 'content-type': type } : {}) };
  const request = new Request('https://mixsim.example.test/api/measurements', { method, headers, ...(method === 'POST' ? { body } : {}) });
  return method === 'POST' ? POST(request) : DELETE(request, { params: Promise.resolve({ id }) });
};

describe('測定値の登録と取り消しの中継', () => {
  it.each(['POST', 'DELETE'] as const)('%s は、この画面からの呼び出しでなければ断る（印のない呼び出しも）', async (method) => {
    const upstream = api(() => Response.json({}));
    for (const site of ['cross-site', 'same-site', 'none', null]) expect((await send(method, { site })).status, String(site)).toBe(403);
    expect(upstream).not.toHaveBeenCalled();
  });

  it('登録は、本文とセッション Cookie の値を渡し、状態と本文をそのまま返す', async () => {
    const upstream = api(() => Response.json({ mix_id: 1, batch_id: 8, batch_no: 2 }, { status: 201 }));
    const response = await send('POST');
    expect([response.status, response.headers.get('cache-control'), await response.json()]).toEqual([201, 'no-store', { mix_id: 1, batch_id: 8, batch_no: 2 }]);
    const [url, init] = upstream.mock.calls[0]!;
    const headers = new Headers(init.headers);
    expect([url, init.method, init.body]).toEqual(['http://localhost:8600/api/measurements', 'POST', '{"mix_id":1}']);
    expect([headers.get('authorization'), headers.get('content-type'), headers.get('cookie')]).toEqual(['Bearer aaa.bbb.ccc', 'application/json', null]);

    const problem = { detail: '入力が正しくありません', fields: { 'tests[0].dry_gravity': '直してください。' }, status: 400, title: 'Bad Request' };
    api(() => Response.json(problem, { status: 400, headers: { 'content-type': 'application/problem+json' } }));
    const refused = await send('POST');
    expect([refused.status, refused.headers.get('content-type'), await refused.json()]).toEqual([400, 'application/problem+json', problem]);

    // 知らない形式は、そのまま渡さない（画面のサイトで HTML として開かせない）
    api(() => new Response('{}', { status: 502, headers: { 'content-type': 'text/html' } }));
    expect((await send('POST')).headers.get('content-type')).toBe('application/json');
  });

  it('取り消しは、番号だけを経路に入れて渡す。204 は、本文なしで返す', async () => {
    const upstream = api(() => new Response(null, { status: 204 }));
    const response = await send('DELETE');
    expect([response.status, await response.text()]).toEqual([204, '']);
    const [url, init] = upstream.mock.calls[0]!;
    expect([url, init.method, new Headers(init.headers).get('authorization')]).toEqual(['http://localhost:8600/api/measurements/8', 'DELETE', 'Bearer aaa.bbb.ccc']);
    for (const id of ['', 'abc', '1/../../materials', '-1', '12345678901']) expect((await send('DELETE', { id })).status, id).toBe(404);
    expect(upstream).toHaveBeenCalledTimes(1);
  });

  it('ログインしていなければ、トークンなしで渡す（断るのは API）', async () => {
    for (const cookie of ['', 'mixsim.session=broken value']) {
      const upstream = api(() => Response.json({ detail: 'ログインが必要です' }, { status: 401 }));
      expect((await send('POST', { cookie })).status).toBe(401);
      expect((await send('DELETE', { cookie })).status).toBe(401);
      for (const [, init] of upstream.mock.calls) expect(new Headers(init.headers).get('authorization')).toBeNull();
    }
  });

  it('JSON でない本文は 415、つながらなければ 502（接続先は出さない）', async () => {
    const upstream = api(() => {
      throw new TypeError('connect ECONNREFUSED 10.0.0.1:8000');
    });
    expect((await send('POST', { type: 'text/plain' })).status).toBe(415);
    expect(upstream).not.toHaveBeenCalled();
    for (const method of ['POST', 'DELETE'] as const) {
      const response = await send(method);
      expect(response.status).toBe(502);
      expect(await response.text()).not.toContain('10.0.0.1');
    }
  });
});
