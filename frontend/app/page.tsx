import { headers } from "next/headers";
import { LegacyScripts } from "../src/components/LegacyScripts.tsx";
import { Markup } from "../src/components/Markup.tsx";
import { fetchApiData, fetchCanRegister } from "../src/lib/api.ts";
import { sessionToken } from "../src/lib/auth-config.ts";
import { toLegacyDb, toScriptJson } from "../src/lib/legacy-db.ts";
import { currentUser } from "../src/lib/session.ts";

// データは開くたびに API から読む（ビルドのときには読まない）
export const dynamic = "force-dynamic";

// ログイン中の人と、測定値を登録できる人か（ログインしていなければ、聞かない）
async function login() {
  const user = await currentUser();
  const token = user ? sessionToken(await headers(), process.env) : null;
  return { user, canRegister: token !== null && (await fetchCanRegister(token)) };
}

export default async function Page() {
  const [data, { user, canRegister }] = await Promise.all([fetchApiData(), login()]);
  const db = toLegacyDb(data, canRegister);
  return (
    <>
      <Markup user={user} conductivityTemperature={db.conductivity_temperature} />
      <script id="mixsim-data" type="application/json" dangerouslySetInnerHTML={{ __html: toScriptJson(db) }} />
      <LegacyScripts />
    </>
  );
}
