// ログイン（Identity Platform。Google と、デモ用の共有アカウント 1 つのメールログイン）。画面のサーバー（Next.js。Cloud Run の mixsim-web）の中で、セッションを作って確かめる。
//   - ログインの操作そのもの（Google の画面を開き、本人が許可する）は、ブラウザーの Firebase SDK（src/components/LoginButton.tsx）がする。
//     終わると、Google が発行した ID トークン（1 時間）がブラウザーに届く。
//   - ブラウザーは、その ID トークンを POST /api/auth/session（app/api/auth/session/route.ts）で送る。ここで ID トークンを確かめ、
//     セッション Cookie（14 日・HttpOnly・Google の署名つきの JWT）に替える。ブラウザーの JS は、ログインの状態を持たない。
//   - 画面の描画（session.ts）は、セッション Cookie を確かめる。API（Go）へは、チャットの自由入力のときに、同じ Cookie の値を Bearer で渡し、
//     API が Google の公開鍵で検証する（backend/internal/auth）。画面のサーバーは、API の代わりに人を保証しない。
//   - 利用者の表・鍵・Secret は持たない（データベースにも書かない）。使うのはプロジェクト ID だけで、Google への認証は、Cloud Run のサービスアカウントで行う。
// 設定が足りないとき（Identity Platform をまだ設定していない、など）は withAuth() が null を渡し、/api/auth/* は 503（ほかの画面は動く）。
import { applicationDefault, getApp, getApps, initializeApp, type App } from 'firebase-admin/app';
import { getAuth, type Auth } from 'firebase-admin/auth';
import { authConfigProblem, SESSION_SECONDS, type AuthEnv } from './auth-config.ts';

/** セッション Cookie を作ってよい、ログインしてからの長さ。長く前にログインした ID トークンでは、作らない（Google の勧め）。 */
const MAX_AUTH_AGE_SECONDS = 5 * 60;
/** ログインに使ってよい方法。Google。 */
const PROVIDER = 'google.com';
/** デモ用の共有アカウントだけに許す方法（メールとパスワード）。 */
const DEMO_PROVIDER = 'password';

/** name は、表示名（Identity Platform に設定してあるときだけ。Google には openid と email しか求めないので、ふつうは null）。 */
export type SessionUser = { uid: string; email: string; name: string | null };

/** ログインを断る理由（ログ用の固定の語。ブラウザーへは返さない）。 */
export class LoginRefused extends Error {
  constructor(readonly reason: 'invalid_token' | 'provider' | 'no_email' | 'stale') {
    super(`login refused (${reason})`);
    this.name = 'LoginRefused';
  }
}

const APP_NAME = 'mixsim';

function adminAuth(env: AuthEnv): Auth {
  // 開発サーバーの再読み込みで、アプリが増えて「すでにある」と言われないよう、名前で探す
  const app: App = getApps().some((a) => a.name === APP_NAME)
    ? getApp(APP_NAME)
    : initializeApp({ projectId: (env.IDENTITY_PLATFORM_PROJECT_ID ?? '').trim(), credential: applicationDefault() }, APP_NAME);
  return getAuth(app);
}

/** 設定がそろっているか。 */
export function authConfigured(env: AuthEnv = process.env): boolean {
  return authConfigProblem(env) === null;
}

type Use<T> = (auth: Auth) => Promise<T>;

/** 認証の道具を use に渡して、その結果を返す。設定が足りなければ null を返す（足りない変数の名前は、ログに 1 回出す）。 */
export async function withAuth<T>(use: Use<T>, env: AuthEnv = process.env): Promise<T | null> {
  const problem = authConfigProblem(env);
  if (problem !== null) {
    warnOnce(problem);
    return null;
  }
  return use(adminAuth(env));
}

let warned = false;
function warnOnce(problem: string): void {
  if (warned) return;
  warned = true;
  console.warn(`auth: not configured (${problem})`);
}

/**
 * ブラウザーから届いた ID トークンを確かめて、セッション Cookie の値に替える。断るときは LoginRefused。
 * 確かめるのは、Google の署名・発行元・対象・期限（verifyIdToken）と、Google でのログインであること・メールがあること・つい先ほどのログインであること。
 * 例外は、demoEmail（クイックログインの共有アカウント）だけ。そのメールでのメール・パスワードのログインは通す。それ以外のメールログインは断る。
 */
export async function createSession(
  auth: Auth,
  idToken: string,
  nowSeconds: number = Math.floor(Date.now() / 1000),
  demoEmail: string | null = null,
): Promise<string> {
  let decoded;
  try {
    decoded = await auth.verifyIdToken(idToken);
  } catch {
    throw new LoginRefused('invalid_token');
  }
  const provider = decoded.firebase?.sign_in_provider;
  const isDemo =
    provider === DEMO_PROVIDER && demoEmail !== null && typeof decoded.email === 'string' && decoded.email.toLowerCase() === demoEmail.toLowerCase();
  if (provider !== PROVIDER && !isDemo) throw new LoginRefused('provider');
  if (typeof decoded.email !== 'string' || decoded.email === '') throw new LoginRefused('no_email');
  if (typeof decoded.auth_time !== 'number' || nowSeconds - decoded.auth_time > MAX_AUTH_AGE_SECONDS) throw new LoginRefused('stale');
  return auth.createSessionCookie(idToken, { expiresIn: SESSION_SECONDS * 1000 });
}

/** セッション Cookie の値から、ログイン中の人。無効・期限切れ・メールなしは null。Google の公開鍵で確かめる（失効の確認はしない。ネットワークの往復を、描画のたびに入れないため）。 */
export async function verifySession(auth: Auth, cookie: string): Promise<SessionUser | null> {
  try {
    const decoded = await auth.verifySessionCookie(cookie, false);
    if (typeof decoded.email !== 'string' || decoded.email === '') return null;
    const name = typeof decoded.name === 'string' && decoded.name.trim() !== '' ? decoded.name.trim() : null;
    return { uid: decoded.uid, email: decoded.email, name };
  } catch {
    return null;
  }
}
