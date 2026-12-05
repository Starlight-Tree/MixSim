package reportpdf

import (
	"bytes"
	"os"
	"regexp"
	"testing"
	"time"
)

// 録った実際のレポート（P:C=4.8:1・1 m³）と同じ値の見本
func sampleDoc() Doc {
	limit, conductivityLimit := 2.0, 0.2
	days := make([]Day, 0, 28)
	for age := 1; age <= 28; age++ {
		a := float64(age)
		c := a / (3.0 + 2.2*a) * 4.2 // 見本の曲線（形だけ）
		days = append(days, Day{Age: age, Curve: c, Lower: c * 0.85, Upper: c * 1.15})
	}
	return Doc{
		Title:   "シミュレーションレポート",
		Created: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
		Info: []Pair{
			{"配合", "P:C=4.8:1"}, {"練る量", "1.05 m³（150 L のミキサーで 7 回）"}, {"作る量", "1 m³ ＋ 割増 5%"},
			{"作成日", "2026年12月5日"}, {"目標", "熱伝導率 0.2 以下／4週強度 2 以上"},
		},
		Weigh: Section{
			Title: "使う材料と量",
			Table: Table{
				Columns: []Column{{"材料", "name"}, {"1 回の量", "num"}, {"全量（7 回）", "num"}, {"用意する荷姿", ""}, {"買う金額 (円)", "num"}},
				Rows: [][]Cell{
					{{"真珠岩パーライト", "かさ容積"}, {"151 L", ""}, {"1,060 L", ""}, {"100 L 袋 × 11", ""}, {"27,500", ""}},
					{{"普通ポルトランドセメント", ""}, {"47.3 kg", ""}, {"331 kg", ""}, {"25 kg 袋 × 14", ""}, {"9,100", ""}},
					{{"水（量る量）", "乾いたパーライトが吸う分を含む"}, {"48.2 kg", ""}, {"338 kg", ""}, {"—", ""}, {"—", ""}},
					{{"AE剤", ""}, {"22.7 ml", ""}, {"159 ml", ""}, {"18 kg 缶 × 1", ""}, {"18,000", ""}},
					{{"合計", ""}, {"", ""}, {"", ""}, {"", ""}, {"54,600", ""}},
				},
			},
			Note: "金額は税抜で、この量を買うのがいちばん安い荷姿を選んでいます。使う分の費用は約 35,262 円です。",
		},
		Recipe: Section{
			Title: "この配合（1 m³）",
			Facts: []Pair{{"P:C比（かさ容積）", "4.8:1"}, {"水セメント比（有効水量）", "54%"}, {"目標空気量（気泡とすき間の合計）", "17.5%"}},
			Table: Table{
				Columns: []Column{{"材料", "name"}, {"量 (/m³)", "num"}, {"質量 (kg)", "num"}},
				Rows: [][]Cell{
					{{"真珠岩パーライト", ""}, {"1,009 L", ""}, {"111", ""}},
					{{"普通ポルトランドセメント", ""}, {"315 kg", ""}, {"315", ""}},
					{{"水", ""}, {"170 kg", ""}, {"170", ""}},
					{{"AE剤", ""}, {"152 ml", ""}, {"0.16", ""}},
				},
			},
		},
		Donut: Donut{
			Title: "質量の内訳（1 m³）",
			Total: "合計 748 kg",
			Slices: []Slice{
				{"真珠岩パーライト", "14.8%", 14.8}, {"普通ポルトランドセメント", "42.2%", 42.2}, {"水", "43.0%", 43.0}, {"AE剤", "0.1% 未満", 0.02},
			},
		},
		Props: Section{
			Title: "物性（水中養生・4週）",
			Table: Table{
				Columns: []Column{{"項目", "name"}, {"結果", "num"}, {"目標", "num"}, {"判定", ""}},
				Rows: [][]Cell{
					{{"熱伝導率 23℃ (W/(m·K))", ""}, {"0.106", ""}, {"0.2 以下", ""}, {"✓", ""}},
					{{"強度 (N/mm²)", ""}, {"2.04", ""}, {"2 以上", ""}, {"✓", ""}},
					{{"絶乾比重 (−)", ""}, {"0.510", ""}, {"—", ""}, {"", ""}},
				},
			},
		},
		Conductivity: Scatter{
			Title: "断熱性（比重と熱伝導率）", XTitle: "絶乾比重（−）", YTitle: "熱伝導率 23℃（W/(m·K)）", Limit: &conductivityLimit,
			Points: []Dot{
				{"B:C=4.5:1", 0.409, 0.085, "0.409", "0.085", false}, {"P:C=6:1", 0.430, 0.090, "0.430", "0.090", false},
				{"P:C=4.8:1", 0.510, 0.106, "0.510", "0.106", true}, {"P:C=4.5:1", 0.530, 0.110, "0.530", "0.110", false},
				{"P:C=3:1", 0.750, 0.150, "0.750", "0.150", false},
			},
			Note: "熱伝導率は絶乾の値です。大きい点が、この配合です。",
		},
		Strength: Strength{
			Title: "強度の伸び方（水中）", Label: "提案の配合（P:C=4.8:1）",
			Known: []Known{{7, 1.38, "1.38"}, {28, 2.04, "2.04"}}, Days: days, Band: 0.15, Limit: &limit,
			Note: "曲線は 2 点を通るように引いた線で、予測モデルではありません。幅の ±15% は固定です。",
		},
		Note:  "このレポートの値はすべて架空です（実測値・規格値・製品値ではありません）。",
		Brand: "MixSim",
	}
}

func TestRenderOnePage(t *testing.T) {
	out, err := Render(sampleDoc())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF-")) {
		t.Fatalf("PDF の先頭が違う: %q", out[:8])
	}
	if n := len(regexp.MustCompile(`/Type /Page\b`).FindAll(out, -1)); n != 1 {
		t.Errorf("ページ数 = %d（1 枚に収まるはず）", n)
	}
	// ページは A3 横（1190.55 × 841.89 pt）
	box := regexp.MustCompile(`/MediaBox \[ 0 0 ([\d.]+) ([\d.]+) \]`).FindSubmatch(out)
	if box == nil || string(box[1]) != "1190.55" || string(box[2]) != "841.89" {
		t.Errorf("ページの大きさ = %q（A3 横 1190.55 × 841.89 のはず）", box)
	}
	if len(out) > 600_000 {
		t.Errorf("大きすぎる: %d バイト（使った文字だけを埋め込むはず）", len(out))
	}
	if path := os.Getenv("REPORTPDF_OUT"); path != "" {
		if err := os.WriteFile(path, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
