/* 画面の JS の入口。src/components/LegacyScripts.tsx が import() で読み込む */

// 実行順は、各ファイルの最初の import（1 つ前のファイル）で決まる。simulate → history → … → frame → data とたどり、
// data → frame → script → wide-table → insulation → detail → report → plan → propose → ask → history → simulate の順に実行する。
// ファイルは互いに import している（循環）ので、この順が崩れると、読み込みのときに「初期化の前に使った」エラーになる。
// 次の行は、この入口の最初の import のままにする
import "./simulate.js";

// 残りの 11 本の import。上の行でたどれるので、実行順は変わらない（ファイルを別々に取っていた頃は、取得を並べるための行）
import "./data.ts";
import "./frame.js";
import "./script.js";
import "./wide-table.ts";
import "./insulation.js";
import "./detail.ts";
import "./report.js";
import "./plan.js";
import "./propose.js";
import "./ask.js";
import "./history.js";
