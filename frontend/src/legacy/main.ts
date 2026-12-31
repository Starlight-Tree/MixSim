/* 画面の JS の入口。src/components/LegacyScripts.tsx が import() で読み込む */

// 実行順は、各ファイルの最初の import（1 つ前のファイル）で決まる。simulate → history → … → frame → data とたどり、
// data → frame → script → wide-table → insulation → detail → report → request-parser → chat-parts → search-chat → history → simulate の順に実行する。
// ファイルは互いに import している（循環）ので、この順が崩れると、読み込みのときに「初期化の前に使った」エラーになる。
// 次の行は、この入口の最初の import のままにする
import "./simulate.ts";

// 残りの 11 本の import。上の行でたどれるので、実行順は変わらない（ファイルを別々に取っていた頃は、取得を並べるための行）
import "./data.ts";
import "./frame.ts";
import "./script.ts";
import "./wide-table.ts";
import "./insulation.ts";
import "./detail.ts";
import "./report.ts";
import "./request-parser.ts";
import "./chat-parts.ts";
import "./search-chat.ts";
import "./history.ts";
// 会話の左端の目印（ほかの部品に依存しない。#chat-log だけを見る）
import "./chat-rail.ts";
