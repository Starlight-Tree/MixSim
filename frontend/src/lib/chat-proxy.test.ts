import { describe, expect, it } from 'vitest';
import { readChatBody } from './chat-proxy.ts';

const headers = { 'content-type': 'application/json', 'sec-fetch-site': 'same-origin' };
const url = 'https://mixsim.example.test/api/chat/turn';

/** 1 KB ずつ、最大 1 MB を流す本文。read() は、読まれた KB 数 */
function streamed(extra: Record<string, string> = {}) {
  let pulled = 0;
  const body = new ReadableStream<Uint8Array>(
    {
      pull(controller) {
        pulled += 1;
        controller.enqueue(new Uint8Array(1024).fill(97));
        if (pulled === 1024) controller.close();
      },
    },
    { highWaterMark: 0 },
  );
  const request = new Request(url, { method: 'POST', headers: { ...headers, ...extra }, body, duplex: 'half' } as RequestInit);
  return { request, read: () => pulled };
}

describe('readChatBody', () => {
  it('上限（16 KB）ちょうどの本文は、そのまま返す（複数バイトの文字も崩れない）', async () => {
    const text = 'あ'.repeat(5461) + 'a';
    expect(new TextEncoder().encode(text)).toHaveLength(16 * 1024);
    expect(await readChatBody(new Request(url, { method: 'POST', headers, body: text }))).toBe(text);
  });

  it('上限を超える本文は、途中で読むのをやめて 413', async () => {
    const { request, read } = streamed();
    const result = await readChatBody(request);
    expect(result).toBeInstanceOf(Response);
    expect((result as Response).status).toBe(413);
    expect(read()).toBeLessThanOrEqual(18);
  });

  it('Content-Length が上限を超えていれば、読まずに 413', async () => {
    const { request, read } = streamed({ 'content-length': String(1024 * 1024) });
    expect(((await readChatBody(request)) as Response).status).toBe(413);
    expect(read()).toBe(0);
  });
});
