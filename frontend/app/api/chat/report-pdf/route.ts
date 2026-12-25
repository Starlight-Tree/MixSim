import { postToApi, readChatBody, relayJson } from '../../../../src/lib/chat-proxy.ts';

// レポートの PDF を、API（Go）の POST /api/chat/report-pdf から受け取って返す。ブラウザーは API を直接呼ばない。
//   - 本文は /api/chat/turn と同じ形（guide_report の操作と、そのレポートの会話の状態）。ログイン・AI・回数は使わない（API 側も同じ）。
//   - 別のサイトからの呼び出し（Sec-Fetch-Site が same-origin でない）は断る。回数の制限は、入口の proxy.ts が全経路で数える。
//   - 成功は PDF をそのまま返す。失敗は、状態・JSON の本文・Retry-After だけを返す（接続先などは出さない）。
export const dynamic = 'force-dynamic';

export async function POST(request: Request): Promise<Response> {
  const body = await readChatBody(request);
  if (body instanceof Response) return body;

  const sent = await postToApi('/api/chat/report-pdf', body);
  if ('failure' in sent) return sent.failure;
  const { upstream } = sent;

  const isPdf = upstream.ok && (upstream.headers.get('content-type') ?? '').startsWith('application/pdf');
  if (isPdf) {
    return new Response(await upstream.arrayBuffer(), {
      status: 200,
      headers: {
        'content-type': 'application/pdf',
        'content-disposition': 'attachment; filename="mixsim-report.pdf"',
        'cache-control': 'no-store',
        'x-content-type-options': 'nosniff',
      },
    });
  }
  // 成功なのに PDF でないときは 502
  return relayJson(upstream, upstream.ok ? 502 : upstream.status);
}
