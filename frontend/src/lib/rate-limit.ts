// Cloudflare Workers の回数制限（Rate Limiting の binding。上限は wrangler.jsonc の ratelimits）。入口の worker.ts が、Next.js（OpenNext）に渡す前に呼ぶ。
// 公開の URL はだれでも呼べて、本番の DB は操作の回数に上限があるので、同じ接続元からの続けざまの呼び出しを 429 で止める。
//   - Worker に来る要求（画面・/api/auth/*・ないページ）を、接続元ごとに 1 つの数にまとめて数える（経路ごとに分けると、経路を変えれば上限が増える）。
//     静的なファイル（public/ と _next/static）は Worker を呼ばないので、数えない。
//   - 数えないのは GET /api/auth/jwks だけ。API（Cloud Run）が JWT の検証の鍵を取りに来る。Cloud Run の送信元は、ほかの利用者と共有する IP で、
//     数えると、他人の呼び出しで鍵が取れなくなりうる。この経路の DB の読み取りは、成功した応答を覚えて抑える（app/api/auth/[...all]/route.ts）。
//   - binding がないとき・呼び出しが失敗したときは、通す。負荷を抑える仕組みで、認証の境界ではない（数は拠点ごとのおおよそで、もともと厳密でない）。
//     止めると、設定の誤りや Cloudflare 側の不調で、画面の全体が使えなくなる。
// 抑えられないもの: Worker の呼び出し回数（429 で返す分も Worker は動く）、API（Cloud Run）を直接呼ぶ分、接続元を変えながらの呼び出し。

/** 429 の Retry-After（秒）。wrangler.jsonc の period と同じ値にする（テストで確かめる）。 */
export const RETRY_AFTER_SECONDS = 60;
const UNCOUNTED_PATH = '/api/auth/jwks';

export type RateLimitEnv = {
  RATE_LIMITER?: { limit(options: { key: string }): Promise<{ success: boolean }> };
};

/** 数える単位。接続元の IP（Cloudflare が付ける cf-connecting-ip）。IPv6 は、1 人が /64 の中のアドレスを自由に変えられるので、先頭の 64 ビットにまとめる。 */
export function clientKey(ip: string | null): string {
  const address = (ip ?? '').trim().toLowerCase();
  // Cloudflare を通る要求には必ず付く。ないものは、まとめて 1 つの接続元として数える
  if (address === '') return 'unknown';
  if (!address.includes(':')) return address;
  const mapped = /^::ffff:(\d{1,3}(?:\.\d{1,3}){3})$/.exec(address)?.[1];
  if (mapped) return mapped;
  const [head = '', tail] = address.split('::');
  const groups = (part: string) => (part === '' ? [] : part.split(':'));
  const left = groups(head);
  const right = groups(tail ?? '');
  const zeros = tail === undefined ? 0 : Math.max(0, 8 - left.length - right.length);
  const prefix = [...left, ...Array<string>(zeros).fill('0'), ...right].slice(0, 4);
  return `${prefix.map((group) => group.replace(/^0+(?=.)/, '')).join(':')}::/64`;
}

function tooManyRequests(pathname: string): Response {
  const headers = { 'retry-after': String(RETRY_AFTER_SECONDS), 'cache-control': 'no-store' };
  // /api/ は、ほかの失敗の応答（route.ts の 404・503）と同じ形の JSON。画面は、そのまま読める文にする
  if (pathname.startsWith('/api/')) return Response.json({ error: 'rate_limited' }, { status: 429, headers });
  return new Response('アクセスが続いたため、一時的に止めています。1 分ほど待ってから、開き直してください。', {
    status: 429,
    headers: { ...headers, 'content-type': 'text/plain; charset=utf-8' },
  });
}

// ログがあふれないよう、binding がないことは、動いている isolate ごとに 1 回だけ出す
let warnedMissing = false;

/** 回数を超えていれば 429 の応答。通すなら null。ログに IP は出さない。 */
export async function rateLimitResponse(request: Request, env: RateLimitEnv): Promise<Response | null> {
  const { pathname } = new URL(request.url);
  if (request.method === 'GET' && pathname === UNCOUNTED_PATH) return null;
  if (!env.RATE_LIMITER) {
    if (!warnedMissing) console.warn('rate-limit: RATE_LIMITER binding is missing; requests are not limited');
    warnedMissing = true;
    return null;
  }
  try {
    const { success } = await env.RATE_LIMITER.limit({ key: clientKey(request.headers.get('cf-connecting-ip')) });
    return success ? null : tooManyRequests(pathname);
  } catch (error) {
    console.error(`rate-limit: limit() failed: ${error instanceof Error ? error.name : 'Error'}`);
    return null;
  }
}
