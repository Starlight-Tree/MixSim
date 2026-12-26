import { afterEach, expect, it, vi } from 'vitest';
import { fetchApiData, fetchCanRegister } from './api.ts';

afterEach(() => vi.unstubAllGlobals());

it('画面のデータの読み取りは、30 秒まで待つ（止まっていた DB の再開に約 20 秒かかりうる）', async () => {
  const timeout = vi.spyOn(AbortSignal, 'timeout');
  vi.stubGlobal('fetch', vi.fn(async () => Response.json({ materials: [], mixes: [], test_results: [] })));
  await fetchApiData();
  expect(timeout).toHaveBeenCalledTimes(5);
  for (const [ms] of timeout.mock.calls) expect(ms).toBe(30_000);
});

it('登録できる人かは、許可の答えが返ったときだけ true。古い API（404）・失敗・形の違う応答は false で、画面は止めない', async () => {
  const answers: [() => Response | Promise<Response>, boolean][] = [
    [() => Response.json({ can_register: true }), true],
    [() => Response.json({ can_register: false }), false],
    [() => Response.json({ can_register: 'true' }), false],
    [() => Response.json(null), false],
    [() => Response.json({ detail: '見つかりません' }, { status: 404 }), false],
    [() => Response.json({ can_register: true }, { status: 401 }), false],
    [() => new Response('<html>', { status: 200 }), false],
    [() => Promise.reject(new TypeError('fetch failed')), false],
  ];
  for (const [answer, expected] of answers) {
    const upstream = vi.fn(async (_url: string, _init: RequestInit) => answer());
    vi.stubGlobal('fetch', upstream);
    expect(await fetchCanRegister('aaa.bbb.ccc')).toBe(expected);
    const [url, init] = upstream.mock.calls[0]!;
    expect([url, new Headers(init.headers).get('authorization')]).toEqual(['http://localhost:8600/api/me', 'Bearer aaa.bbb.ccc']);
  }
});
