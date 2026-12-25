import { afterEach, describe, expect, it, vi } from 'vitest';
import { POST } from './route';

/** 画面からの 1 回の送信。API（Go）へ送ったヘッダーを返す */
async function sentHeaders(input: unknown, cookie = 'mixsim.session=aaa.bbb.ccc') {
  const upstream = vi.fn(async (_url: string, _init: RequestInit) => Response.json({ v: 1 }));
  vi.stubGlobal('fetch', upstream);
  const request = new Request('https://mixsim.example.test/api/chat/turn', {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'sec-fetch-site': 'same-origin', cookie },
    body: typeof input === 'string' ? input : JSON.stringify({ v: 1, input }),
  });
  expect((await POST(request)).status).toBe(200);
  expect(upstream).toHaveBeenCalledTimes(1);
  return new Headers(upstream.mock.calls[0]![1].headers);
}

afterEach(() => vi.unstubAllGlobals());

describe('POST /api/chat/turn のトークン', () => {
  it('自由入力（text）には、セッション Cookie の値を Bearer で付ける', async () => {
    expect((await sentHeaders({ type: 'text', text: 'こんにちは' })).get('authorization')).toBe('Bearer aaa.bbb.ccc');
  });

  it('ボタンの操作（op）には付けない（ログインを使わないので、Cookie が無効・期限切れでも押せる）', async () => {
    expect((await sentHeaders({ type: 'op', op: { type: 'start_guide' } })).get('authorization')).toBeNull();
  });

  it('読めない本文は、これまでどおりトークンを付けて API に渡す（断るのは API）', async () => {
    for (const body of ['{', 'null', '[]']) expect((await sentHeaders(body)).get('authorization'), body).toBe('Bearer aaa.bbb.ccc');
  });

  it('Cookie が無ければ付けない', async () => {
    expect((await sentHeaders({ type: 'text', text: 'こんにちは' }, 'other=1')).get('authorization')).toBeNull();
  });
});
