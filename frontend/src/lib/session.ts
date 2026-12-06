// 画面のサーバーで、ログイン中の人を確かめる（セッション Cookie。HttpOnly で、画面の JS は読めない）。
import { cookies } from 'next/headers';
import { isSecureContext, sessionCookieName } from './auth-config.ts';
import { verifySession, withAuth } from './auth.ts';
import { logAuthError } from './auth-log.ts';

export type LoginUser = { email: string; name: string | null };

/** ログイン中の人。ログインしていない・設定が無い・確かめられないときは null（画面はそのまま使える）。 */
export async function currentUser(): Promise<LoginUser | null> {
  const store = await cookies();
  const cookie = store.get(sessionCookieName(isSecureContext(process.env)))?.value;
  if (!cookie) return null;
  try {
    const user = await withAuth((auth) => verifySession(auth, cookie));
    return user ? { email: user.email, name: user.name } : null;
  } catch (error) {
    // 設定の誤り（認証の資格情報・プロジェクト ID）は、ここにしか残らない
    logAuthError('currentUser', error);
    return null;
  }
}
