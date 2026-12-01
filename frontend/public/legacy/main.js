/* 画面の JS の入口。src/components/LegacyScripts.tsx が <script type="module"> で読み込む */

// 実行順は、各ファイルの最初の import（1 つ前のファイル）で決まる。simulate → history → … → frame → data とたどり、
// data → frame → script → wide-table → insulation → detail → report → plan → propose → ask → history → simulate の順に実行する。
// ファイルは互いに import している（循環）ので、この順が崩れると、読み込みのときに「初期化の前に使った」エラーになる。
// 次の行は、この入口の最初の import のままにする
import "./simulate.js";

// 残りの 11 本を早く取りに行くための行（上の行で順が決まるので、実行順は変わらない）
import "./data.js";
import "./frame.js";
import "./script.js";
import "./wide-table.js";
import "./insulation.js";
import "./detail.js";
import "./report.js";
import "./plan.js";
import "./propose.js";
import "./ask.js";
import "./history.js";
