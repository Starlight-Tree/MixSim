-- JWT の署名鍵を空にする。
-- 新しい Worker（mixsim）の BETTER_AUTH_SECRET は、旧い Worker（mixsim-web）のものと違う。
-- auth_jwks の privateKey は旧い Secret で暗号化してあり、新しい Secret では読めずにログインが失敗する。
-- 空にすると、Better Auth が次のログインのときに、新しい Secret で鍵を作り直す（古い JWT は無効になり、再ログインになる）。
DELETE FROM auth_jwks;
