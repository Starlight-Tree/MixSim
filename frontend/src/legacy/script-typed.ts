// script.js の値に、型をつけて渡す窓口（script.js が .ts になったら、この窓口は要らない）。
// どれも script.js の値そのもので、写しは作らない。JS の型推論は「初期値の形」で決まるので、後から変わる値や、形が足される値は、実際の型をここで言う。
import {
  state as scriptState,
  RESULTS as scriptResults,
  MEASURES as scriptMeasures,
  tabPanel as scriptTabPanel,
  createTableBody as scriptCreateTableBody,
  createGroupButton as scriptCreateGroupButton,
} from "./script.js";
import type { Cell, Measure, Result, ScreenState } from "./types.ts";

// 初期値の null や {} は、型が狭く推論される。より広い型への代入なので、型の宣言だけで足りる
export const state: ScreenState = scriptState;

// buildResults は、測定値の項目（gravity など）を後から足すので、JS の型推論には見えない
export const RESULTS = scriptResults as Result[];

// key は、JS の型推論では文字列になる
export const MEASURES = scriptMeasures as Measure[];

// JS では、tag を渡す createElement の戻り値が HTMLElement になる。実際は tbody
export const createTableBody = scriptCreateTableBody as (
  columns: { className?: string }[],
  rows: Cell[][],
) => HTMLTableSectionElement;

// 種類の見出しのボタン。note は省ける（JS の型推論では、分割代入の項目が全部必須になる）
export const createGroupButton = scriptCreateGroupButton as (options: {
  key: string;
  name: string;
  count: number;
  note?: string;
  open: boolean;
}) => HTMLElement;

// $ の戻り値は、JS の型推論では要素の型の長い union になる。実際は #tab-panel の要素
export const tabPanel: Element | null = scriptTabPanel;
