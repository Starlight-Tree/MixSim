// チャット API（POST /api/chat/turn）の要求と回答の型（型だけで、実行時には何も読み込まない）。形は docs/api.md の「チャット」「ガイドモード」。
// 操作の中身は API が検査する。画面は、返ってきたボタンの操作（actions[].op・trail[].op）を、そのまま送り返す

type TurnOp = { type: string } & Record<string, unknown>;
type TurnInput = { type: "text"; text: string } | { type: "op"; op: TurnOp };

type TurnColumn = { key?: string; label: string; align?: string; unit?: string };
// 数値のマスだけ v（丸める前の値）を持つ。t は表示の文字。sub は補足（候補の表の種類と主材料）、best は列でいちばん良い値
type TurnCell = { v?: number | null; t: string; sub?: string; best?: boolean };
type TurnItem = { term: string; text: string };

type TurnStrengthCurve = {
  known: { age: number; v: number; t: string }[];
  curve: { age: number; curve: number; lower: number; upper: number }[];
  band: number;
  limit: number | null;
};
type TurnPosition = {
  axes: { key: string; label?: string; heading: string; unit: string; front: string[]; goal_x: number | null; has_area: boolean }[];
  points: { name: string; label: string; mix_id?: number; chosen: boolean; values: Record<string, TurnCell> }[];
  goal_strength: number | null;
  has_others: boolean;
  has_front: boolean;
};

type TurnBlock = {
  type: string;
  id?: string;
  title?: string;
  label?: string;
  text?: string;
  columns?: TurnColumn[] | null;
  rows?: TurnCell[][] | null;
  items?: TurnItem[] | null;
  children?: TurnBlock[] | null;
  verdict?: { ok: boolean; text: string } | null;
  strength?: TurnStrengthCurve | null;
  position?: TurnPosition | null;
};

// group は choice（選択肢）・follow（回答のあとのボタン）。search の回答は空
type TurnAction = { label: string; sub?: string; group?: string; op: TurnOp };

type TurnReply = {
  kind?: string;
  headline: string;
  detail?: string;
  premise?: string[] | null;
  blocks?: TurnBlock[] | null;
  refs?: { type: string; id?: number; text: string }[] | null;
  actions?: TurnAction[] | null;
  notices?: string[] | null;
  question?: string;
  divider?: string;
  prompt?: { placeholder: string; hint: string } | null;
};

// 実際に行った処理。lines は計算の式（名前と式）
type TurnStep = { title: string; count: number; lines?: TurnItem[] | null };
// 決めた内容の 1 項目（入力欄の上の帯。op は guide_redo）
type TurnTrail = { step: string; name: string; text: string; op: TurnOp };

type TurnResponse = {
  understood?: { label: string; text: string }[] | null;
  reply: TurnReply;
  steps?: TurnStep[] | null;
  trail?: TurnTrail[] | null;
  state: Record<string, unknown>;
  quota?: { used: number; limit: number } | null;
};

export type {
  TurnOp, TurnInput, TurnColumn, TurnCell, TurnItem, TurnStrengthCurve, TurnPosition, TurnBlock, TurnAction, TurnReply,
  TurnStep, TurnTrail, TurnResponse,
};
