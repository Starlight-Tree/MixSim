// 画面のサーバーで、ログイン中の人を確かめる（Better Auth の Cookie のセッション。HttpOnly で、画面の JS は読めない）。
import { headers } from 'next/headers';
import { getAuth } from './auth.ts';
import { isUnauthorized, logAuthError } from './auth-log.ts';

export type LoginUser = { email: string };

/** ログイン中の人。ログインしていない・設定が無い・確かめられないときは null（画面はそのまま使える）。 */
export async function currentUser(): Promise<LoginUser | null> {
  const auth = getAuth();
  if (!auth) return null;
  const requestHeaders = await headers();
  try {
    const session = await auth.api.getSession({ headers: requestHeaders });
    if (!session) return null;
    return { email: session.user.email };
  } catch (error) {
    // 原因（migrate の前に使った・BETTER_AUTH_SECRET を変えた・DB に届かない）は、ここにしか残らない
    if (!isUnauthorized(error)) logAuthError('currentUser', error);
    return null;
  }
}
