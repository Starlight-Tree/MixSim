import { refuseOtherSites, refuseUnknownId, relayWithSession } from '../../../../src/lib/chat-proxy.ts';

// 登録した記録の取り消しを、API（Go）の DELETE /api/measurements/{id} に渡す。確認は、登録（../route.ts）と同じ。
export const dynamic = 'force-dynamic';

export async function DELETE(request: Request, { params }: { params: Promise<{ id: string }> }): Promise<Response> {
  const refusal = refuseOtherSites(request);
  if (refusal) return refusal;
  const { id } = await params;
  return refuseUnknownId(id) ?? relayWithSession(request, `/api/measurements/${id}`, 'DELETE');
}
