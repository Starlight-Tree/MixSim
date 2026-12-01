// 画面の JS が共有する型（型だけで、実行時には何も読み込まない）。
// 表の行は、サーバーが画面に渡すデータ（LegacyDb）の型から取る。複数のファイルが使う、画面の JS が作る形もここに書く
import type { LegacyDb } from "../lib/legacy-db.ts";

// 表（行の配列）の 1 行
type Row<Table extends keyof LegacyDb> = LegacyDb[Table] extends readonly (infer Item)[] ? Item : never;

export type Mix = Row<"mixes">;
export type Material = Row<"materials">;
export type MaterialPackage = Row<"material_packages">;
export type Curing = Row<"curing_conditions">;
export type Batch = Row<"batches">;
export type Grading = Row<"material_gradings">;
export type Company = Row<"companies">;
export type MixType = Row<"mix_types">;
export type Specimen = Row<"specimens">;
export type Property = Row<"properties">;
export type TestMethod = Row<"test_methods">;
export type SpecItem = Row<"spec_items">;

// 表示する測定値の項目（script.ts の MEASURES の key）
export type MeasureKey = "gravity" | "strength" | "conductivity";

// 配合・養生・材齢ごとの測定値の平均（script.ts の buildResults）。測定がない項目は null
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

// 画面の状態（script.ts の state）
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

// 回答に出す配合。提案の配合（2 配合の間）は、登録の配合の形をしていない（id は "plan"）
export type ReportMix = { id: number | string; name: string; mix_type_id: number; base_mix_id: number | null };

// 配合の材料と比率（script.ts の recipeOf）
export type RecipeItem = { material: Material; ratio: number };

// 表の列。sortKey と sortValue がある列は、並べ替えのボタンが付く。sortValue が null の行は、常に後ろ
export type Column<Item = never> = {
  label: string;
  className?: string;
  sortKey?: string;
  sortValue?: (item: Item) => string | number | null;
};
