// サーバー側だけで使う、API の読み取り。ブラウザーは API を直接呼ばない。
import type { ApiData, Insulation, Material, Mix, ReferenceData, TestResult } from "./api-types.ts";

const API_BASE_URL = process.env.API_BASE_URL ?? "http://localhost:8600";
// 止まっていた DB の再開（API の起動時の DB 待ち）に約 20 秒かかりうるので、画面のデータの読み取りは 30 秒まで待つ。web の Cloud Run の時間切れ（60 秒）より短くする
const TIMEOUT_MS = 30_000;

export class ApiError extends Error {}

async function getJson<T>(path: string): Promise<T> {
  let response: Response;
  try {
    response = await fetch(`${API_BASE_URL}${path}`, { cache: "no-store", signal: AbortSignal.timeout(TIMEOUT_MS) });
  } catch {
    // 接続先などを画面に出さないよう、固定の文にする
    throw new ApiError("API に接続できません");
  }
  if (!response.ok) throw new ApiError(`API の応答が ${response.status} です: ${path}`);
  return (await response.json()) as T;
}

// 画面を待たせすぎない長さ（聞けなければ、ボタンを出さないだけ）
const ME_TIMEOUT_MS = 5_000;

/** ログイン中の人が、登録できる人か（GET /api/me）。画面がボタンを出すかを決めるためだけの物で、登録のたびに API が確かめる。聞けないときは false。 */
export async function fetchCanRegister(token: string): Promise<boolean> {
  try {
    const response = await fetch(`${API_BASE_URL}/api/me`, {
      headers: { authorization: `Bearer ${token}` },
      cache: "no-store",
      redirect: "manual",
      signal: AbortSignal.timeout(ME_TIMEOUT_MS),
    });
    return response.ok && ((await response.json()) as { can_register?: unknown } | null)?.can_register === true;
  } catch {
    return false;
  }
}

export async function fetchApiData(): Promise<ApiData> {
  const [reference, materials, mixes, testResults, insulation] = await Promise.all([
    getJson<ReferenceData>("/api/reference-data"),
    getJson<{ materials: Material[] }>("/api/materials"),
    getJson<{ mixes: Mix[] }>("/api/mixes"),
    getJson<{ test_results: TestResult[] }>("/api/test-results"),
    getJson<Insulation>("/api/insulation-products"),
  ]);
  return {
    reference,
    materials: materials.materials,
    mixes: mixes.mixes,
    testResults: testResults.test_results,
    insulation,
  };
}
