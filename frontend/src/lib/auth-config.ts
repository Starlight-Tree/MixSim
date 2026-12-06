// ログイン（Identity Platform）の設定値の検査と、セッション Cookie の名前・読み書き。依存を持たない（単体で試せる）。
// 返すのは変数名だけ（値は含めない）。

export type AuthEnv = Record<string, string | undefined>;

/** 画面に出す Web の設定（Firebase SDK に渡す）。apiKey は公開してよい値（Google が Web 用に発行する。使える API とリファラーを、Google Cloud 側で絞る）。 */
export type WebAuthConfig = { apiKey: string; authDomain: string; projectId: string };

const REQUIRED = ['IDENTITY_PLATFORM_PROJECT_ID', 'IDENTITY_PLATFORM_API_KEY'] as const;
/** GCP のプロジェクト ID の形（小文字・数字・ハイフン。6〜30 文字。先頭は英字、末尾はハイフンでない）。 */
const PROJECT_ID = /^[a-z][a-z0-9-]{4,28}[a-z0-9]$/;
/** ホスト名の形（ポート・パス・スキームを含まない）。 */
const HOST = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$/;

/** クイックログイン（デモ用の共有アカウント）。メールとパスワードは公開してよい値（職務経歴書・README にも載せる）。 */
export type DemoLogin = { email: string; password: string };

/**
 * DEMO_LOGIN_EMAIL と DEMO_LOGIN_PASSWORD がそろい、形が正しいときだけ値を返す。どちらかが無い・形が違うなら null
 * （null のあいだは、ボタンを出さず、サーバーもメールでのログインを通さない）。メールは小文字にそろえる。パスワードは 6 文字以上（Identity Platform の下限）。
 */
export function demoLogin(env: AuthEnv): DemoLogin | null {
  const email = (env.DEMO_LOGIN_EMAIL ?? '').trim().toLowerCase();
  const password = (env.DEMO_LOGIN_PASSWORD ?? '').trim();
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email) || password.length < 6) return null;
  return { email, password };
}

/** ログインが 14 日で切れる（Identity Platform のセッション Cookie の上限。延長しない）。 */
export const SESSION_SECONDS = 60 * 60 * 24 * 14;
/** セッション Cookie の名前。https では `__Secure-` を付ける（Secure なしでは、ブラウザーが受け付けない名前）。 */
export const SESSION_COOKIE = 'mixsim.session';

/** 問題があれば、変数名だけを含む説明を返す。問題が無ければ null。 */
export function authConfigProblem(env: AuthEnv): string | null {
  const missing = REQUIRED.filter((name) => (env[name] ?? '').trim() === '');
  if (missing.length > 0) return `missing: ${missing.join(', ')}`;
  if (!PROJECT_ID.test((env.IDENTITY_PLATFORM_PROJECT_ID ?? '').trim())) return 'IDENTITY_PLATFORM_PROJECT_ID is not a project ID';
  const domain = (env.IDENTITY_PLATFORM_AUTH_DOMAIN ?? '').trim();
  if (domain !== '' && !HOST.test(domain)) return 'IDENTITY_PLATFORM_AUTH_DOMAIN is not a host name';
  return null;
}

/** ブラウザーへ渡す設定。足りなければ null。authDomain の既定は `<プロジェクト ID>.firebaseapp.com`（Google が、ログインの途中の画面を置く）。 */
export function webAuthConfig(env: AuthEnv): WebAuthConfig | null {
  if (authConfigProblem(env) !== null) return null;
  const projectId = (env.IDENTITY_PLATFORM_PROJECT_ID ?? '').trim();
  const authDomain = (env.IDENTITY_PLATFORM_AUTH_DOMAIN ?? '').trim() || `${projectId}.firebaseapp.com`;
  return { apiKey: (env.IDENTITY_PLATFORM_API_KEY ?? '').trim(), authDomain, projectId };
}

/** 本番（https）かどうか。手元の開発（http://localhost）では、Secure と `__Secure-` を付けない。 */
export const isSecureContext = (env: AuthEnv): boolean => env.NODE_ENV === 'production';

export const sessionCookieName = (secure: boolean): string => (secure ? `__Secure-${SESSION_COOKIE}` : SESSION_COOKIE);

/**
 * この画面からの呼び出しか。ブラウザーが付ける Sec-Fetch-Site が same-origin なら true。
 * 付いていない古いブラウザーなどは、Origin のホストが Host と同じときだけ true。どちらも無い・違うときは false
 * （別のサイトが、本人に代わってログイン・ログアウトさせる試みを断る。ブラウザーでない呼び出しは、ログインできないので困らない）。
 */
export function isSameOriginRequest(headers: Headers): boolean {
  const site = headers.get('sec-fetch-site');
  if (site !== null) return site === 'same-origin';
  const origin = headers.get('origin');
  const host = headers.get('host');
  if (origin === null || host === null) return false;
  try {
    return new URL(origin).host === host;
  } catch {
    return false;
  }
}

/** Cookie ヘッダーから、名前が name の値を取り出す。無ければ null。 */
export function readCookie(header: string | null, name: string): string | null {
  for (const part of (header ?? '').split(';')) {
    const index = part.indexOf('=');
    if (index < 0) continue;
    if (part.slice(0, index).trim() === name) return part.slice(index + 1).trim() || null;
  }
  return null;
}

/** セッション Cookie を置く Set-Cookie の値。JS からは読めず（HttpOnly）、別のサイトからの POST には付かない（SameSite=Lax）。 */
export function sessionSetCookie(value: string, secure: boolean): string {
  return `${sessionCookieName(secure)}=${value}; Max-Age=${SESSION_SECONDS}; Path=/; HttpOnly; SameSite=Lax${secure ? '; Secure' : ''}`;
}

/** セッション Cookie を消す Set-Cookie の値。 */
export function sessionClearCookie(secure: boolean): string {
  return `${sessionCookieName(secure)}=; Max-Age=0; Path=/; HttpOnly; SameSite=Lax${secure ? '; Secure' : ''}`;
}
