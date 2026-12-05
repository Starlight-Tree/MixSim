// ログイン（Better Auth。Google だけ）。画面のサーバー（Next.js。Cloud Run の mixsim-web）の中で動く。JobNavi の同じ名前のファイルを土台にした（同じ Better Auth 1.7.18）。
//   - 会員登録は、Google での初めてのログイン（利用者の行ができる）。メール + パスワードは使わない。
//   - ブラウザーからの /api/auth/* は、app/api/auth/[...all]/route.ts が受ける（Google への行き来・Cookie・JWKS）。
//   - API（Go）の材料の登録は、JWT（15 分・ES256）を Bearer で受け、JWKS（/api/auth/jwks）で検証する。JWT は、ログインしたブラウザーで /api/auth/token を開くと取れる。
//     画面は API の読み取りだけなので、JWT を使わない。
//   - 利用者の表は auth_ 付きの名前（backend/migrations/0002_better_auth.sql）。API はこの表を読まない。
// 設定が足りないとき（Google の OAuth クライアントをまだ作っていない、など）は withAuth() が null を渡し、/api/auth/* は 503（ほかの画面は動く）。値は環境変数だけで受ける（DB の接続先は DATABASE_URL。Cloud Run では AlloyDB Auth Proxy のサイドカー経由の 127.0.0.1:5432）。
import { betterAuth } from 'better-auth';
import { jwt } from 'better-auth/plugins';
import pg from 'pg';
import { authConfigProblem, AUTH_COOKIE_PREFIX, type AuthEnv } from './auth-config.ts';

const SESSION_SECONDS = 60 * 60 * 24 * 14; // 14 日
/** JWT の対象（aud）の既定。API の AUTH_AUDIENCE と同じ値にする。 */
export const DEFAULT_AUDIENCE = 'mixsim';

/** DB の接続の数。Cloud Run の 1 台は最大 80 件を同時に受けるが、DB の接続は少なく抑える（足りない分は、空くまで待つ）。 */
const POOL_MAX = 3;

const text = (value: unknown): string | null => (typeof value === 'string' && value !== '' ? value : null);

export function createAuth(env: AuthEnv, pool: pg.Pool) {
  const baseURL = (env.BETTER_AUTH_URL ?? '').trim().replace(/\/+$/, '');
  return betterAuth({
    database: pool,
    baseURL,
    secret: (env.BETTER_AUTH_SECRET ?? '').trim(),
    user: {
      modelName: 'auth_user',
    },
    // ログインは、最初のログインから 14 日で切れる（延長しない）。画面のサーバーの描画から延長すると、DB の期限だけが延びて Cookie の期限は延びないので、閉じる
    session: { modelName: 'auth_session', expiresIn: SESSION_SECONDS, disableSessionRefresh: true },
    // Cookie 名の接頭辞。既定（better-auth）のままだと、同じ localhost で動く別のアプリと、Cookie を上書きし合う
    // 表はマイグレーションで管理するので、起動時の表の検査はしない（検査は DB へ問い合わせる。止まっていた DB の再開を待たせない）
    // 接続元の IP（Better Auth の回数制限とログインの記録）は既定（x-forwarded-for）のまま。Better Auth は、値が 1 つのときだけ信じる
    // （Cloud Run が付ける本物の接続元の前に、利用者が足した値があると、信じない）。画面の回数制限は、最後の値で数える（rate-limit.ts）
    advanced: {
      cookiePrefix: AUTH_COOKIE_PREFIX,
      database: { validateSchema: false },
    },
    // Google のアクセス・更新トークンは、ログイン後に使わないが、DB に置く分は暗号化する（既定は平文）。ID トークンは、ライブラリの仕様で暗号化されない
    // ログインの途中の状態（state と PKCE の検証値）は、暗号化した Cookie に置く。既定の DB だと、ログインしていない人の呼び出しでも、
    // DB の読み書きが起きる（本番の DB は、操作の回数に上限がある）
    account: { modelName: 'auth_account', encryptOAuthTokens: true, storeStateStrategy: 'cookie' },
    // ログインの途中の失敗は、行き先が分からないものもログインの画面へ戻す（既定の /api/auth/error は、通す経路に入れていない）
    onAPIError: { errorURL: `${baseURL}/login` },
    verification: { modelName: 'auth_verification' },
    socialProviders: {
      google: {
        clientId: (env.GOOGLE_CLIENT_ID ?? '').trim(),
        clientSecret: (env.GOOGLE_CLIENT_SECRET ?? '').trim(),
        // Google に求めるのは、本人の確認（openid）とメールアドレス（email）だけ。名前と写真（profile）は受け取らない。
        // includeGrantedScopes を切るのは、同じクライアントで前に許可された範囲（profile など）が足されないようにするため（既定は足す）
        disableDefaultScope: true,
        scope: ['openid', 'email'],
        includeGrantedScopes: false,
        // ID トークンを直接送るログインは受け付けない。画面は使わず、この経路は state と PKCE の確認を通らないため
        disableIdTokenSignIn: true,
        // 名前の列は空にできないので、メールアドレスを入れる。名前と写真は、返ってきても使わない・保存しない
        mapProfileToUser: (profile) => ({ name: profile.email, image: undefined }),
      },
    },
    // メール + パスワードは使わない（既定で無効）。名前・画像を書き換える画面はないので、この更新 API も閉じる
    disabledPaths: ['/update-user'],
    plugins: [
      jwt({
        jwks: { keyPairConfig: { alg: 'ES256' } },
        jwt: {
          issuer: baseURL,
          audience: (env.JWT_AUDIENCE ?? '').trim() || DEFAULT_AUDIENCE,
          expirationTime: '15m',
          // 既定は利用者の全項目。JobNavi と同じ項目に絞る（sub は、利用者の ID）
          definePayload: ({ user }) => {
            const u = user as Record<string, unknown>;
            return {
              email: text(u.email),
              email_verified: u.emailVerified === true,
              name: text(u.name),
              picture: text(u.image),
            };
          },
        },
        schema: { jwks: { modelName: 'auth_jwks' } },
      }),
    ],
  });
}

export type Auth = ReturnType<typeof createAuth>;

function newPool(env: AuthEnv): pg.Pool {
  const { Pool } = pg;
  const pool = new Pool({
    connectionString: (env.DATABASE_URL ?? '').trim(),
    max: POOL_MAX,
    connectionTimeoutMillis: 10_000,
    idleTimeoutMillis: 30_000,
  });
  // 接続が切れてもプロセスを落とさない。次のクエリで張り直す。本文は出さない
  pool.on('error', (err) => console.error(`auth: database pool error: ${err.name}`));
  return pool;
}

/** 設定が足りていれば true。足りなければ、足りないものの名前をログに出す（値は出さない）。 */
function checkConfig(env: AuthEnv): boolean {
  const problem = authConfigProblem(env);
  if (problem !== null) console.warn(`auth: not configured (${problem})`);
  return problem === null;
}

type Holder = { auth?: Auth | null };
// 開発サーバーの再読み込みで、接続プールが増えないよう、globalThis に 1 つだけ持つ
const holder = ((globalThis as { __mixsimAuth?: Holder }).__mixsimAuth ??= {});

/** Better Auth。最初の 1 回だけ作る。設定が足りなければ null（作り直しもしない。環境変数を直したら、サーバーを再起動する）。 */
function nodeAuth(env: AuthEnv): Auth | null {
  if (holder.auth !== undefined) return holder.auth;
  return (holder.auth = checkConfig(env) ? createAuth(env, newPool(env)) : null);
}

/** ログインの設定がそろっているか（DB には接続しない）。 */
export async function authConfigured(): Promise<boolean> {
  return authConfigProblem(process.env) === null;
}

/** Better Auth を use に渡して、その結果を返す。設定が足りなければ null を渡す。最初に作った 1 つを使い回し、接続は閉じない。 */
export async function withAuth<T>(use: (auth: Auth | null) => Promise<T>): Promise<T> {
  return use(nodeAuth(process.env));
}
