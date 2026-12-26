import { afterEach, describe, expect, it, vi } from 'vitest';
import { GET, POST } from './route';
import { POST as ACTIVATE } from './[id]/activate/route';

afterEach(() => vi.unstubAllGlobals());

/** API（Go）の偽物。受け取った要求を返す */
function api(answer: () => Response) {
  const upstream = vi.fn(async (_url: string, _init: RequestInit) => answer());
  vi.stubGlobal('fetch', upstream);
  return upstream;
}

const CALLS = {
  一覧: (request: Request) => GET(request),
  学習し直し: (request: Request) => POST(request),
  切り替え: (request: Request, id = '2') => ACTIVATE(request, { params: Promise.resolve({ id }) }),
};
const NAMES = Object.keys(CALLS) as (keyof typeof CALLS)[];
const requestOf = (name: keyof typeof CALLS, site: string | null = 'same-origin', cookie = 'other=1; mixsim.session=aaa.bbb.ccc') =>
  new Request('https://mixsim.example.test/api/prediction-models', { method: name === '一覧' ? 'GET' : 'POST', headers: { ...(site ? { 'sec-fetch-site': site } : {}), cookie } });

describe('予測モデルの版の中継', () => {
  it.each(NAMES)('%s は、この画面からの呼び出しでなければ断る（印のない呼び出しも）', async (name) => {
    const upstream = api(() => Response.json({}));
    for (const site of ['cross-site', 'same-site', 'none', null]) expect((await CALLS[name](requestOf(name, site))).status, String(site)).toBe(403);
    expect(upstream).not.toHaveBeenCalled();
  });

  it('セッション Cookie の値だけを渡し、状態と本文をそのまま返す', async () => {
    const sent = async (name: keyof typeof CALLS, answer: () => Response) => {
      const upstream = api(answer);
      const response = await CALLS[name](requestOf(name));
      const [url, init] = upstream.mock.calls[0]!;
      const headers = new Headers(init.headers);
      expect([headers.get('authorization'), headers.get('cookie'), init.body]).toEqual(['Bearer aaa.bbb.ccc', null, undefined]);
      return [init.method, url, response.status, await response.text()];
    };
    const base = 'http://localhost:8600/api/prediction-models';
    expect(await sent('一覧', () => Response.json({ models: [], pending: 0 }))).toEqual(['GET', base, 200, '{"models":[],"pending":0}']);
    expect(await sent('学習し直し', () => Response.json({ switched: true }, { status: 201 }))).toEqual(['POST', base, 201, '{"switched":true}']);
    expect(await sent('学習し直し', () => Response.json({ code: 'unchanged' }, { status: 409 }))).toEqual(['POST', base, 409, '{"code":"unchanged"}']);
    expect(await sent('切り替え', () => new Response(null, { status: 204 }))).toEqual(['POST', `${base}/2/activate`, 204, '']);
  });

  it('切り替えは、番号だけを経路に入れる。ログインしていなければ、トークンなしで渡す（断るのは API）', async () => {
    const upstream = api(() => Response.json({ detail: 'ログインが必要です' }, { status: 401 }));
    for (const id of ['', 'abc', '1/../../materials', '-1', '12345678901']) expect((await CALLS.切り替え(requestOf('切り替え'), id)).status, id).toBe(404);
    expect(upstream).not.toHaveBeenCalled();
    for (const name of NAMES) expect((await CALLS[name](requestOf(name, 'same-origin', ''))).status).toBe(401);
    for (const [, init] of upstream.mock.calls) expect(new Headers(init.headers).get('authorization')).toBeNull();
  });
});
