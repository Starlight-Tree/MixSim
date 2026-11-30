-- ログイン（Better Auth。画面のサーバー（Next.js）の中。1.7.18）の表。表を足すだけ（既存の行・値は変えない）。
-- 表の名前は auth_ 付き（frontend/src/lib/auth.ts の modelName と同じ）。列の名前はライブラリが決めたまま（camelCase。引用符つき）。
-- 形は、同じ設定から getMigrations(auth.options).compileMigrations() で生成した SQL と同じ。版を上げて列が変わるときは、新しい番号の SQL で足す。
-- auth_ の表は、画面のサーバー（Better Auth）だけが読み書きする。API（Go）は読まない（JWT を JWKS で検証するだけ）。

-- 利用者。Google のアカウントごとに 1 行で、初めてのログインでできる（会員登録）。id は JWT の sub になる。
CREATE TABLE auth_user (
    "id"            text        NOT NULL PRIMARY KEY,
    "name"          text        NOT NULL,
    "email"         text        NOT NULL UNIQUE,
    "emailVerified" boolean     NOT NULL,
    "image"         text,
    "createdAt"     timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updatedAt"     timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- ログイン中の印。token は Cookie の値（署名つき）の元になる。
CREATE TABLE auth_session (
    "id"        text        NOT NULL PRIMARY KEY,
    "expiresAt" timestamptz NOT NULL,
    "token"     text        NOT NULL UNIQUE,
    "createdAt" timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updatedAt" timestamptz NOT NULL,
    "ipAddress" text,
    "userAgent" text,
    "userId"    text        NOT NULL REFERENCES auth_user ("id") ON DELETE CASCADE
);
CREATE INDEX "auth_session_userId_idx" ON auth_session ("userId");

-- 外のログイン元（Google）との結び。Google のアクセス・更新トークンは、アプリの設定（encryptOAuthTokens）で暗号化して入れる（ID トークンは、ライブラリの仕様で暗号化されない）。
CREATE TABLE auth_account (
    "id"                    text        NOT NULL PRIMARY KEY,
    "accountId"             text        NOT NULL,
    "providerId"            text        NOT NULL,
    "userId"                text        NOT NULL REFERENCES auth_user ("id") ON DELETE CASCADE,
    "accessToken"           text,
    "refreshToken"          text,
    "idToken"               text,
    "accessTokenExpiresAt"  timestamptz,
    "refreshTokenExpiresAt" timestamptz,
    "scope"                 text,
    "password"              text,
    "createdAt"             timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updatedAt"             timestamptz NOT NULL
);
CREATE INDEX "auth_account_userId_idx" ON auth_account ("userId");

-- ログインの途中の一時的な値（OAuth の state など）。期限つき。
CREATE TABLE auth_verification (
    "id"         text        NOT NULL PRIMARY KEY,
    "identifier" text        NOT NULL,
    "value"      text        NOT NULL,
    "expiresAt"  timestamptz NOT NULL,
    "createdAt"  timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updatedAt"  timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX auth_verification_identifier_idx ON auth_verification ("identifier");

-- JWT の署名鍵（ES256）。privateKey は Better Auth が BETTER_AUTH_SECRET で暗号化して入れる（Secret を変えると読めなくなる）。publicKey は /api/auth/jwks で公開される。
CREATE TABLE auth_jwks (
    "id"         text        NOT NULL PRIMARY KEY,
    "publicKey"  text        NOT NULL,
    "privateKey" text        NOT NULL,
    "createdAt"  timestamptz NOT NULL,
    "expiresAt"  timestamptz,
    "alg"        text,
    "crv"        text
);
