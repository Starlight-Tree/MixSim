// レポートの PDF を、API（Go）の POST /api/chat/report-pdf から受け取って返す。ブラウザーは API を直接呼ばない。
//   - 本文は /api/chat/turn と同じ形（guide_report の操作と、そのレポートの会話の状態）。ログイン・AI・回数は使わない（API 側も同じ）。
//   - 別のサイトからの呼び出し（Sec-Fetch-Site が same-origin でない）は断る。回数の制限は、入口の worker.ts が全経路で数える。
//   - 成功は PDF をそのまま返す。失敗は、状態・JSON の本文・Retry-After だけを返す（接続先などは出さない）。
export const dynamic = 'force-dynamic';

const API_BASE_URL = process.env.API_BASE_URL ?? 'http://localhost:8600';
const TIMEOUT_MS = 25_000;
const MAX_BODY_BYTES = 16 * 1024; // API の上限と同じ

const json = (status: number, code: string, detail: string, headers: Record<string, string> = {}) =>
  Response.json({ code, detail }, { status, headers: { 'cache-control': 'no-store', ...headers } });

export async function POST(request: Request): Promise<Response> {
  const site = request.headers.get('sec-fetch-site');
  if (site !== null && site !== 'same-origin') return json(403, 'invalid_request', 'この画面からだけ使えます');
  if (!(request.headers.get('content-type') ?? '').toLowerCase().startsWith('application/json')) {
    return json(415, 'invalid_request', '形式が正しくありません');
  }
  const body = await request.text();
  if (new TextEncoder().encode(body).length > MAX_BODY_BYTES) return json(413, 'invalid_request', '長すぎます');

  let upstream: Response;
  try {
    upstream = await fetch(`${API_BASE_URL}/api/chat/report-pdf`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body,
      cache: 'no-store',
      redirect: 'manual',
      signal: AbortSignal.timeout(TIMEOUT_MS),
    });
  } catch {
    return json(502, 'llm_unavailable', 'サーバーに接続できませんでした');
  }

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
  const responseHeaders: Record<string, string> = { 'content-type': 'application/json', 'cache-control': 'no-store' };
  const retryAfter = upstream.headers.get('retry-after');
  if (retryAfter) responseHeaders['retry-after'] = retryAfter;
  return new Response(await upstream.text(), { status: upstream.ok ? 502 : upstream.status, headers: responseHeaders });
}
