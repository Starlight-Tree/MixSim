// API（Go）への中継（app/api/chat/・app/api/measurements/・app/api/prediction-models/）で共通の部分。要求の検査・API への送信・失敗の応答。
// ログインのトークンを付けてそのまま渡すだけの中継は relayWithSession。チャット（接続元のヘッダーを足す・ボタンにはトークンを付けない）は、ヘッダーを route が作る。
import { sessionToken } from './auth-config.ts';
import { problemResponse } from './problem.ts';
import { readBody } from './read-body.ts';

const API_BASE_URL = process.env.API_BASE_URL ?? 'http://localhost:8600';
const TIMEOUT_MS = 25_000; // API 側の全体（22 秒）より長く、web の Cloud Run の時間切れ（60 秒）より短く
const MAX_BODY_BYTES = 16 * 1024; // API の上限と同じ

/** DB に書く中継の入口。この画面からの呼び出し（Sec-Fetch-Site が same-origin）でなければ、断る応答。付いていない呼び出しも断る（ログインの Cookie で書き込むため）。 */
export const refuseOtherSites = (request: Request): Response | null =>
  request.headers.get('sec-fetch-site') === 'same-origin' ? null : problemResponse(403, { code: 'invalid_request', detail: 'この画面からだけ使えます' });

/** 要求を検査して、本文を返す。通せないときは、そのまま返す応答。別のサイトからの呼び出し（Sec-Fetch-Site が same-origin でない）は断る。 */
export async function readChatBody(request: Request): Promise<string | Response> {
  if (request.headers.has('sec-fetch-site')) {
    const refusal = refuseOtherSites(request);
    if (refusal) return refusal;
  }
  if (!(request.headers.get('content-type') ?? '').toLowerCase().startsWith('application/json')) {
    return problemResponse(415, { code: 'invalid_request', detail: '形式が正しくありません' });
  }
  return (await readBody(request, MAX_BODY_BYTES)) ?? problemResponse(413, { code: 'invalid_request', detail: '長すぎます' });
}

/** 経路に入れる番号の検査。番号のほかは、API の経路に入れない（404 を返す）。 */
export const refuseUnknownId = (id: string): Response | null =>
  /^\d{1,10}$/.test(id) ? null : problemResponse(404, { detail: '見つかりません' });

type Sent = { upstream: Response } | { failure: Response };

export const postToApi = (path: string, body: string, headers: Record<string, string> = {}): Promise<Sent> =>
  sendToApi(path, { method: 'POST', headers: { 'content-type': 'application/json', ...headers }, body });

/** API に送る。つながらないときは 502（接続先などを画面に出さないよう、固定の文にする）。 */
export async function sendToApi(path: string, init: RequestInit): Promise<Sent> {
  try {
    const upstream = await fetch(`${API_BASE_URL}${path}`, {
      ...init,
      cache: 'no-store',
      redirect: 'manual',
      signal: AbortSignal.timeout(TIMEOUT_MS),
    });
    return { upstream };
  } catch {
    return { failure: problemResponse(502, { code: 'llm_unavailable', detail: 'サーバーに接続できませんでした' }) };
  }
}

/** API の JSON の応答を渡す。引き継ぐのは、状態・本文・誤りの形式（application/problem+json）か・Retry-After だけ。 */
export async function relayJson(upstream: Response, status = upstream.status): Promise<Response> {
  const isProblem = upstream.headers.get('content-type') === 'application/problem+json';
  const headers: Record<string, string> = { 'content-type': isProblem ? 'application/problem+json' : 'application/json', 'cache-control': 'no-store' };
  const retryAfter = upstream.headers.get('retry-after');
  if (retryAfter) headers['retry-after'] = retryAfter;
  // 204 には、本文を付けられない
  if (status === 204) return new Response(null, { status, headers: { 'cache-control': 'no-store' } });
  return new Response(await upstream.text(), { status, headers });
}

/**
 * セッション Cookie の値（JWT）を Authorization に付けて API に送り、応答をそのまま返す。値が無ければ付けない（断るのは API の 401）。
 * json は、JSON の本文（なければ本文なしで送る）。呼び出し元の検査（refuseOtherSites など）は、先に route がする。
 */
export async function relayWithSession(request: Request, path: string, method: 'GET' | 'POST' | 'DELETE', json?: string): Promise<Response> {
  const token = sessionToken(request.headers, process.env);
  const headers: Record<string, string> = json === undefined ? {} : { 'content-type': 'application/json' };
  if (token) headers.authorization = `Bearer ${token}`;
  const sent = await sendToApi(path, { method, headers, body: json });
  return 'failure' in sent ? sent.failure : relayJson(sent.upstream);
}
