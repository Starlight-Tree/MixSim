// 画面のサーバー（Next.js。Cloud Run の mixsim-web）の回数制限。入口の proxy.ts が、Next.js の処理に渡す前に呼ぶ。
// 公開の URL はだれでも呼べて、DB と API には、続けざまの呼び出しを受ける余裕がないので、同じ接続元からの呼び出しを 429 で止める。
//   - proxy.ts を通る要求（画面・/api/auth/*・ないページ）を、接続元ごとに 1 つの数にまとめて数える（経路ごとに分けると、経路を変えれば上限が増える）。
//     同じ接続元から 60 秒に 60 回まで。静的なファイル（_next/static・public/）は proxy.ts の matcher で外れるので、数えない。
//   - 数えるのは、このプロセス（Cloud Run の 1 台）のメモリの中だけ。台数が増えると（最大 2 台）、全体の上限もその分だけ増え、再起動で数は消える。
//     負荷を抑える仕組みで、認証の境界でも、厳密な上限でもない。
//   - 接続元は、x-forwarded-for の最後の値。Cloud Run が、受け取った相手の IP を最後に足す。先頭の側は利用者が自由に書けるので、使わない。
//     値がない（または IP の形でない）要求は、数えずに通す。Cloud Run を通る要求には必ず付く（Next.js は、値がないと、つないできた相手のアドレスを入れる）。
//   - 制限は本番（NODE_ENV=production）だけ。手元の next dev は、つないでくる相手がいつも同じ（Docker の入口）で、1 つの数になってしまうので、proxy.ts が通す。
//   - 数えないのは GET /api/auth/jwks だけ。API（Cloud Run の mixsim-api-v2）が JWT の検証の鍵を取りに来る。Cloud Run の送信元は、ほかの利用者と共有する IP で、
//     数えると、他人の呼び出しで鍵が取れなくなりうる。この経路の DB の読み取りは、成功した応答を覚えて抑える（app/api/auth/[...all]/route.ts）。
// 抑えられないもの: 429 で返す分の処理、API（Cloud Run）を直接呼ぶ分、接続元を変えながらの呼び出し。

/** 同じ接続元から、1 つの窓（WINDOW_MS）に通す回数。 */
export const LIMIT = 60;
/** 数える窓の長さ（ミリ秒）。窓は、その接続元の最初の呼び出しから始まる。 */
export const WINDOW_MS = 60_000;
/** 覚えておく接続元の数の上限。越えたら、期限がいちばん近い記録から捨てる（メモリが増え続けないように。期限の切れた記録は、呼ぶたびに先に捨てる）。 */
export const MAX_KEYS = 10_000;
const UNCOUNTED_PATH = '/api/auth/jwks';

type Entry = { count: number; resetAt: number };
// Map は入れた順を覚える。窓の長さは同じで、期限が切れた記録は入れ直す（delete → set）ので、先頭ほど期限が近い
const entries = new Map<string, Entry>();

/**
 * 数える単位。x-forwarded-for の最後の値（接続元の IP）。IPv6 は、1 人が /64 の中のアドレスを自由に変えられるので、先頭の 64 ビットにまとめる。
 * 値がない・IP の形でないときは null（数えない）。
 */
export function clientKey(forwardedFor: string | null): string | null {
  const address = (forwardedFor ?? '').split(',').pop()?.trim().toLowerCase() ?? '';
  if (!/^[0-9a-f:.]{2,45}$/.test(address)) return null;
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

/** key の 1 回を数える。通すなら null、上限を超えているなら、窓が終わるまでの秒数（1 以上）。 */
export function countHit(key: string, now: number = Date.now()): number | null {
  // 期限の切れた記録を、先頭から捨てる。先頭が切れていなければ、残りも切れていない
  for (const [oldKey, oldEntry] of entries) {
    if (oldEntry.resetAt > now) break;
    entries.delete(oldKey);
  }
  const entry = entries.get(key);
  if (entry) {
    if (entry.count >= LIMIT) return Math.max(1, Math.ceil((entry.resetAt - now) / 1000));
    entry.count += 1;
    return null;
  }
  if (entries.size >= MAX_KEYS) {
    const oldest = entries.keys().next().value;
    if (oldest !== undefined) entries.delete(oldest);
  }
  entries.set(key, { count: 1, resetAt: now + WINDOW_MS });
  return null;
}

/** 覚えている接続元の数（テスト用）。 */
export const trackedKeys = (): number => entries.size;

function tooManyRequests(pathname: string, retryAfterSeconds: number): Response {
  const headers = { 'retry-after': String(retryAfterSeconds), 'cache-control': 'no-store' };
  // /api/ は、ほかの失敗の応答（route.ts の 404・503）と同じ形の JSON。画面は、そのまま読める文にする
  if (pathname.startsWith('/api/')) return Response.json({ error: 'rate_limited' }, { status: 429, headers });
  return new Response('アクセスが続いたため、一時的に止めています。1 分ほど待ってから、開き直してください。', {
    status: 429,
    headers: { ...headers, 'content-type': 'text/plain; charset=utf-8' },
  });
}

/** 回数を超えていれば 429 の応答。通すなら null。ログに IP は出さない。 */
export function rateLimitResponse(request: Request, now: number = Date.now()): Response | null {
  const { pathname } = new URL(request.url);
  if (request.method === 'GET' && pathname === UNCOUNTED_PATH) return null;
  const key = clientKey(request.headers.get('x-forwarded-for'));
  if (key === null) return null;
  const retryAfter = countHit(key, now);
  return retryAfter === null ? null : tooManyRequests(pathname, retryAfter);
}
