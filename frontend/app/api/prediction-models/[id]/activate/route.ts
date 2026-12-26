import { sessionToken } from '../../../../../src/lib/auth-config.ts';
import { refuseOtherSites, relayJson, sendToApi } from '../../../../../src/lib/chat-proxy.ts';

// 使う版の切り替えを、API（Go）の POST /api/prediction-models/{id}/activate に渡す（本文なし）。確認は、一覧（../../route.ts）と同じ。
export const dynamic = 'force-dynamic';

export async function POST(request: Request, { params }: { params: Promise<{ id: string }> }): Promise<Response> {
  const refusal = refuseOtherSites(request);
  if (refusal) return refusal;
  const { id } = await params;
  // 番号のほかは、API の経路に入れない
  if (!/^\d{1,10}$/.test(id)) return Response.json({ detail: '見つかりません' }, { status: 404, headers: { 'cache-control': 'no-store' } });

  const token = sessionToken(request.headers, process.env);
  const sent = await sendToApi(`/api/prediction-models/${id}/activate`, { method: 'POST', headers: token ? { authorization: `Bearer ${token}` } : {} });
  return 'failure' in sent ? sent.failure : relayJson(sent.upstream);
}
