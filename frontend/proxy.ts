// 画面のサーバーの入口（Next 16 の proxy。以前の名前は middleware）。画面と /api/auth/* の要求を、Next.js の処理に渡す前に、回数制限（src/lib/rate-limit.ts）にかける。
// 止めた要求は Next.js に渡らないので、DB にも API にも届かない。
import { NextResponse } from 'next/server';
import type { NextRequest } from 'next/server';
import { rateLimitResponse } from './src/lib/rate-limit.ts';

// 制限は本番だけ（手元の next dev は、つないでくる相手が Docker の入口でいつも同じなので、開発の操作が 1 つの数になる）。NODE_ENV はビルドのときに決まる
export function proxy(request: NextRequest): Response {
  return (process.env.NODE_ENV === 'production' ? rateLimitResponse(request) : null) ?? NextResponse.next();
}

// 静的な資産は、数えない（1 回の画面の表示で何本も読まれ、DB にも API にも触れない）: _next/static・_next/image と、public/ と app/icon.svg のもの。
// public/ に置くものを足したら、ここにも足す（足さないと、数えられる）。matcher は、ビルドのときに読む定数でなければならない
export const config = {
  matcher: ['/((?!_next/static/|_next/image|legacy/|images/|icon\\.svg$|icons-license\\.txt$).*)'],
};
