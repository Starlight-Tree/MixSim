import { LegacyScripts } from "../src/components/LegacyScripts.tsx";
import { Markup } from "../src/components/Markup.tsx";
import { fetchApiData } from "../src/lib/api.ts";
import { toLegacyDb, toScriptJson } from "../src/lib/legacy-db.ts";
import { currentUser } from "../src/lib/session.ts";

// データは開くたびに API から読む（ビルドのときには読まない）
export const dynamic = "force-dynamic";

export default async function Page() {
  const [data, user] = await Promise.all([fetchApiData(), currentUser()]);
  const db = toLegacyDb(data);
  return (
    <>
      <Markup user={user} conductivityTemperature={db.conductivity_temperature} />
      <script id="mixsim-data" type="application/json" dangerouslySetInnerHTML={{ __html: toScriptJson(db) }} />
      <LegacyScripts />
    </>
  );
}
