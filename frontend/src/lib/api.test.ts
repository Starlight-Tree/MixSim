import { afterEach, expect, it, vi } from 'vitest';
import { fetchApiData } from './api.ts';

afterEach(() => vi.unstubAllGlobals());

it('画面のデータの読み取りは、30 秒まで待つ（止まっていた DB の再開に約 20 秒かかりうる）', async () => {
  const timeout = vi.spyOn(AbortSignal, 'timeout');
  vi.stubGlobal('fetch', vi.fn(async () => Response.json({ materials: [], mixes: [], test_results: [] })));
  await fetchApiData();
  expect(timeout).toHaveBeenCalledTimes(5);
  for (const [ms] of timeout.mock.calls) expect(ms).toBe(30_000);
});
