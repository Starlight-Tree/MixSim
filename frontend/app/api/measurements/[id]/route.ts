import { sessionToken } from '../../../../src/lib/auth-config.ts';
import { refuseOtherSites, relayJson, sendToApi } from '../../../../src/lib/chat-proxy.ts';

// 登録した記録の取り消しを、API（Go）の DELETE /api/measurements/{id} に渡す。確認は、登録（../route.ts）と同じ。
export const dynamic = 'force-dynamic';

export async function DELETE(request: Request, { params }: { params: Promise<{ id: string }> }): Promise<Response> {
  const refusal = refuseOtherSites(request);
  if (refusal) return refusal;
  const { id } = await params;
  // 番号のほかは、API の経路に入れない
  if (!/^\d{1,10}$/.test(id)) return Response.json({ detail: '見つかりません' }, { status: 404, headers: { 'cache-control': 'no-store' } });

  const token = sessionToken(request.headers, process.env);
  const sent = await sendToApi(`/api/measurements/${id}`, { method: 'DELETE', headers: token ? { authorization: `Bearer ${token}` } : {} });
  return 'failure' in sent ? sent.failure : relayJson(sent.upstream);
}
