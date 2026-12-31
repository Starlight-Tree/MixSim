import { refuseOtherSites, relayWithSession } from '../../../src/lib/chat-proxy.ts';

// 予測モデルの版の一覧（GET）と、学習し直し（POST。本文なし）を、API（Go）の /api/prediction-models に渡す。
// 確認は、測定値の登録（../measurements/route.ts）と同じ（登録できる人かどうかは、API が確かめる）。
export const dynamic = 'force-dynamic';

const relay = async (request: Request, method: 'GET' | 'POST'): Promise<Response> =>
  refuseOtherSites(request) ?? relayWithSession(request, '/api/prediction-models', method);

export const GET = (request: Request) => relay(request, 'GET');
export const POST = (request: Request) => relay(request, 'POST');
