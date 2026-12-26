import { sessionToken } from '../../../src/lib/auth-config.ts';
import { refuseOtherSites, relayJson, sendToApi } from '../../../src/lib/chat-proxy.ts';

// 予測モデルの版の一覧（GET）と、学習し直し（POST。本文なし）を、API（Go）の /api/prediction-models に渡す。
// 確認は、測定値の登録（../measurements/route.ts）と同じ（登録できる人かどうかは、API が確かめる）。
export const dynamic = 'force-dynamic';

async function relay(request: Request, method: 'GET' | 'POST'): Promise<Response> {
  const refusal = refuseOtherSites(request);
  if (refusal) return refusal;
  const token = sessionToken(request.headers, process.env);
  const sent = await sendToApi('/api/prediction-models', { method, headers: token ? { authorization: `Bearer ${token}` } : {} });
  return 'failure' in sent ? sent.failure : relayJson(sent.upstream);
}

export const GET = (request: Request) => relay(request, 'GET');
export const POST = (request: Request) => relay(request, 'POST');
