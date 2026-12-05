// Package reportpdf は、シミュレーションレポートを A3 横 1 枚の PDF にする。
//
// 値と文は呼び出し側（API の回答 guide_report）が作ったものをそのまま使い、ここでは計算しない（曲線の目盛りと図の座標だけを作る）。
// 日本語は、BIZ UDPGothic（SIL Open Font License 1.1。fonts/OFL.txt）を埋め込む。PDF には、使った文字だけが入る。
package reportpdf

import "time"

// Doc は、レポートの中身。画面の紙（frontend の showReport）と同じ並び。
type Doc struct {
	Title        string
	Created      time.Time
	Info         []Pair  // 配合・練る量・作る量・作成日・目標
	Weigh        Section // 使う材料と量
	Recipe       Section // この配合（1 m³）
	Donut        Donut   // 質量の内訳（1 m³）
	Props        Section // 物性と目標
	Conductivity Scatter // 断熱性の図（比重と熱伝導率）。Points が空のときは出さない
	Strength     Strength
	Note         string // 下端の注記（値は架空）
	Brand        string // 下端のアプリ名
}

// Pair は、項目と値。
type Pair struct{ Term, Text string }

// Cell は、表の 1 マス。Sub は、文字の下に小さく添える補足。
type Cell struct{ T, Sub string }

// Column は、表の列。Align は name（左）・num（右）・空（左）。
type Column struct{ Label, Align string }

// Table は、見出しの行と本体。
type Table struct {
	Columns []Column
	Rows    [][]Cell
}

// Section は、見出しと、項目と値・表・注。空の部分は出さない。
type Section struct {
	Title string
	Facts []Pair
	Table Table
	Note  string
}

// Slice は、円グラフの 1 つ。Share は割合（%）、Text は表に出す文字。
type Slice struct {
	Name  string
	Text  string
	Share float64
}

// Donut は、質量の内訳の円グラフ（輪）と凡例。Total は中央の文字（「合計 748 kg」）。
type Donut struct {
	Title  string
	Slices []Slice
	Total  string
}

// Known は、配合の値の点。Day は、材齢ごとの曲線と幅。
type (
	Known struct {
		Age  int
		V    float64
		Text string
	}
	Day struct {
		Age                 int
		Curve, Lower, Upper float64
	}
)

// Strength は、強度の伸び方の図。Limit は目標（以上）で、なければ nil。
type Strength struct {
	Title string
	Label string
	Known []Known
	Days  []Day
	Band  float64
	Limit *float64
	Note  string
}

// Dot は、熱伝導率の図の 1 点（横が絶乾比重、縦が熱伝導率）。Selected は、選んだ配合。
type Dot struct {
	Name     string
	X, Y     float64
	XT, YT   string
	Selected bool
}

// Scatter は、熱伝導率の図。Limit は目標（以下）で、なければ nil。
type Scatter struct {
	Title  string
	XTitle string
	YTitle string
	Points []Dot
	Limit  *float64
	Note   string
}
