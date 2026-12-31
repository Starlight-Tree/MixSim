import { refuseOtherSites, refuseUnknownId, relayWithSession } from '../../../../../src/lib/chat-proxy.ts';

// 使う版の切り替えを、API（Go）の POST /api/prediction-models/{id}/activate に渡す（本文なし）。確認は、一覧（../../route.ts）と同じ。
export const dynamic = 'force-dynamic';

export async function POST(request: Request, { params }: { params: Promise<{ id: string }> }): Promise<Response> {
  const refusal = refuseOtherSites(request);
  if (refusal) return refusal;
  const { id } = await params;
  return refuseUnknownId(id) ?? relayWithSession(request, `/api/prediction-models/${id}/activate`, 'POST');
}
