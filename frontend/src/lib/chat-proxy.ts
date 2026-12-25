// チャットの中継（app/api/chat/ の 2 本）で共通の部分。要求の検査・API（Go）への送信・失敗の応答。
// ヘッダーの追加（認証・接続元）と、成功の応答の形は、それぞれの route が持つ。
const API_BASE_URL = process.env.API_BASE_URL ?? 'http://localhost:8600';
const TIMEOUT_MS = 25_000; // API 側の全体（22 秒）より長く、web の Cloud Run の時間切れ（60 秒）より短く
const MAX_BODY_BYTES = 16 * 1024; // API の上限と同じ

const errorResponse = (status: number, code: string, detail: string) =>
  Response.json({ code, detail }, { status, headers: { 'cache-control': 'no-store' } });

/** 要求を検査して、本文を返す。通せないときは、そのまま返す応答。別のサイトからの呼び出し（Sec-Fetch-Site が same-origin でない）は断る。 */
export async function readChatBody(request: Request): Promise<string | Response> {
  const site = request.headers.get('sec-fetch-site');
  if (site !== null && site !== 'same-origin') return errorResponse(403, 'invalid_request', 'この画面からだけ使えます');
  if (!(request.headers.get('content-type') ?? '').toLowerCase().startsWith('application/json')) {
    return errorResponse(415, 'invalid_request', '形式が正しくありません');
  }
  const body = await request.text();
  if (new TextEncoder().encode(body).length > MAX_BODY_BYTES) return errorResponse(413, 'invalid_request', '長すぎます');
  return body;
}

/** API に POST する。つながらないときは 502（接続先などを画面に出さないよう、固定の文にする）。 */
export async function postToApi(path: string, body: string, headers: Record<string, string> = {}): Promise<{ upstream: Response } | { failure: Response }> {
  try {
    const upstream = await fetch(`${API_BASE_URL}${path}`, {
      method: 'POST',
      headers: { 'content-type': 'application/json', ...headers },
      body,
      cache: 'no-store',
      redirect: 'manual',
      signal: AbortSignal.timeout(TIMEOUT_MS),
    });
    return { upstream };
  } catch {
    return { failure: errorResponse(502, 'llm_unavailable', 'サーバーに接続できませんでした') };
  }
}

/** API の JSON の応答を渡す。引き継ぐのは、状態・本文・Retry-After だけ。 */
export async function relayJson(upstream: Response, status = upstream.status): Promise<Response> {
  const headers: Record<string, string> = { 'content-type': 'application/json', 'cache-control': 'no-store' };
  const retryAfter = upstream.headers.get('retry-after');
  if (retryAfter) headers['retry-after'] = retryAfter;
  return new Response(await upstream.text(), { status, headers });
}
