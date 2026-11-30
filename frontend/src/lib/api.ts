// サーバー側だけで使う、API の読み取り。ブラウザーは API を直接呼ばない。
import type { ApiData, Insulation, Material, Mix, ReferenceData, TestResult } from "./api-types.ts";

const API_BASE_URL = process.env.API_BASE_URL ?? "http://localhost:8600";
const TIMEOUT_MS = 10_000;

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
