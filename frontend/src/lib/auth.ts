// ログイン（Better Auth。Google だけ）。画面のサーバー（Next.js）の中で動く。JobNavi の同じ名前のファイルを土台にした（同じ Better Auth 1.7.18）。
//   - 会員登録は、Google での初めてのログイン（利用者の行ができる）。メール + パスワードは使わない。
//   - ブラウザーからの /api/auth/* は、app/api/auth/[...all]/route.ts が受ける（Google への行き来・Cookie・JWKS）。
//   - API（Go）の材料の登録は、JWT（15 分・ES256）を Bearer で受け、JWKS（/api/auth/jwks）で検証する。JWT は、ログインしたブラウザーで /api/auth/token を開くと取れる。
//     画面は API の読み取りだけなので、JWT を使わない。
//   - 利用者の表は auth_ 付きの名前（backend/migrations/0002_better_auth.sql）。API はこの表を読まない。
// 設定が足りないとき（Google の OAuth クライアントをまだ作っていない、など）は getAuth() が null を返し、/api/auth/* は 503（ほかの画面は動く）。値は環境変数だけで受ける。
import { betterAuth } from 'better-auth';
import { jwt } from 'better-auth/plugins';
import pg from 'pg';
import { authConfigProblem, AUTH_COOKIE_PREFIX, type AuthEnv } from './auth-config.ts';

const SESSION_SECONDS = 60 * 60 * 24 * 14; // 14 日
/** JWT の対象（aud）の既定。API の AUTH_AUDIENCE と同じ値にする。 */
export const DEFAULT_AUDIENCE = 'mixsim';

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
    advanced: { cookiePrefix: AUTH_COOKIE_PREFIX },
    // Google のアクセス・更新トークンは、ログイン後に使わないが、DB に置く分は暗号化する（既定は平文）。ID トークンは、ライブラリの仕様で暗号化されない
    account: { modelName: 'auth_account', encryptOAuthTokens: true },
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

type Holder = { auth?: Auth | null; pool?: pg.Pool };
// 開発サーバーの再読み込みで、接続プールが増えないよう、globalThis に 1 つだけ持つ
const holder = ((globalThis as { __mixsimAuth?: Holder }).__mixsimAuth ??= {});

/** Better Auth。設定が足りなければ null（作り直しもしない。環境変数を直したら、サーバーを再起動する）。 */
export function getAuth(env: AuthEnv = process.env): Auth | null {
  if (holder.auth !== undefined) return holder.auth;
  const problem = authConfigProblem(env);
  if (problem !== null) {
    console.warn(`auth: not configured (${problem})`);
    return (holder.auth = null);
  }
  const { Pool } = pg;
  holder.pool = new Pool({ connectionString: (env.DATABASE_URL ?? '').trim(), max: 4, connectionTimeoutMillis: 10_000, idleTimeoutMillis: 30_000 });
  // 接続が切れてもプロセスを落とさない。次のクエリで張り直す。本文は出さない
  holder.pool.on('error', (err) => console.error(`auth: database pool error: ${err.name}`));
  return (holder.auth = createAuth(env, holder.pool));
}
