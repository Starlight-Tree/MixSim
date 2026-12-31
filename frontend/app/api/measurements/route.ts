import { readChatBody, refuseOtherSites, relayWithSession } from '../../../src/lib/chat-proxy.ts';

// 測定値の登録を、API（Go）の POST /api/measurements に渡す。ブラウザーは API を直接呼ばない。
//   - ログインの確認と、登録できる人かの確認は、API がする。ここは、セッション Cookie の値（JWT）を Authorization に付けるだけ（無ければ API が 401）。
//   - 応答は、状態と JSON の本文をそのまま返す（誤りの項目は、画面が欄の下に出す）。
export const dynamic = 'force-dynamic';

export async function POST(request: Request): Promise<Response> {
  const refusal = refuseOtherSites(request);
  if (refusal) return refusal;
  const body = await readChatBody(request);
  if (body instanceof Response) return body;
  return relayWithSession(request, '/api/measurements', 'POST', body);
}
