// 画面の JS が共有する型（型だけで、実行時には何も読み込まない）。
// 表の行は、サーバーが画面に渡すデータ（LegacyDb）の型から取る。script.js がまだ JS の間、script.js が作る形はここに書く（.ts にしたら、そちらへ寄せる）
import type { LegacyDb } from "../lib/legacy-db.ts";

// 表（行の配列）の 1 行
type Row<Table extends keyof LegacyDb> = LegacyDb[Table] extends readonly (infer Item)[] ? Item : never;

export type Mix = Row<"mixes">;
export type Material = Row<"materials">;
export type MaterialPackage = Row<"material_packages">;
export type Curing = Row<"curing_conditions">;
export type Batch = Row<"batches">;
export type Grading = Row<"material_gradings">;

// 表示する測定値の項目（script.js の MEASURES の key）
export type MeasureKey = "gravity" | "strength" | "conductivity";

// 配合・養生・材齢ごとの測定値の平均（script.js の buildResults）。測定がない項目は null
export type Result = {
  mix: Mix;
  curing: Curing;
  age: number;
  counts: Record<MeasureKey, number>;
  states: Record<MeasureKey, string>;
} & Record<MeasureKey, number | null>;

export type Measure = {
  key: MeasureKey;
  method: string;
  property: string;
  moisture: string | null;
  label: string;
  unit: string;
  digits: number;
};

// 詳細の小窓の対象
export type DetailTarget = { type: "material" | "mix"; id: number };

// 画面の状態（script.js の state）
export type ScreenState = {
  section: string;
  tab: Record<string, string>;
  domain: number;
  insulationType: string;
  propertyType: string;
  curing: string;
  age: string;
  detail: DetailTarget | null;
  // 材料の id → 選んだ荷姿の id
  packageChoice: Record<number, number>;
  // 表の id → 並べ替え
  sort: Record<string, { key: string; direction: "ascending" | "descending" }>;
  // 閉じている種類（"画面:種類の id"）
  closedGroups: Set<string>;
};

// 表のセルの中身（文字列は textContent で入る）
export type Cell = string | Node;
