import { STATUS_CODES } from 'node:http';

/** 誤りの応答（RFC 9457 の application/problem+json）。形は API（Go）の writeProblem と同じで、画面は code で見分ける。 */
export const problemResponse = (status: number, problem: { code?: string; detail?: string }, headers: Record<string, string> = {}) =>
  Response.json(
    { title: STATUS_CODES[status], status, ...problem },
    { status, headers: { 'content-type': 'application/problem+json', 'cache-control': 'no-store', ...headers } },
  );
