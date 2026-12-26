package main

// 通常の会話の 3 操作の計算を、今の画面の JS の出力（testdata/chat/golden.json）と照合する。
// 数値は相対誤差 1e-9、表示の文字列は完全一致。DB は要らない（入力は、サンプルデータの API の応答の固定: testdata/chat/api/）。
// 正解データは、testdata/chat/gen/gen-golden.mjs が、画面の JS を Node で動かして作った。

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

type goldenBlock struct {
	Kind    string `json:"kind"`
	Label   string `json:"label"`
	Title   string `json:"title"`
	Columns []struct {
		Label string `json:"label"`
		Align string `json:"align"`
	} `json:"columns"`
	Rows  [][]string `json:"rows"`
	Items []struct {
		Term string `json:"term"`
		Text string `json:"text"`
	} `json:"items"`
}

type goldenPlan struct {
	MixID        int      `json:"mix_id"`
	Strength     *float64 `json:"strength"`
	Conductivity *float64 `json:"conductivity"`
	Gravity      *float64 `json:"gravity"`
	Cost         float64  `json:"cost"`
	Units        []struct {
		MaterialID int     `json:"material_id"`
		Kg         float64 `json:"kg"`
		Amount     float64 `json:"amount"`
	} `json:"units"`
}

type goldenMaterial struct {
	ID              int      `json:"id"`
	SpecificGravity *float64 `json:"specific_gravity"`
	BulkDensity     *float64 `json:"bulk_density"`
	KgPrice         *float64 `json:"kg_price"`
	UsedMixes       int      `json:"used_mixes"`
}

type goldenCase struct {
	Op       chatOp `json:"op"`
	Expected struct {
		Condition    string           `json:"condition"`
		Headline     string           `json:"headline"`
		Detail       string           `json:"detail"`
		Blocks       []goldenBlock    `json:"blocks"`
		Refs         []chatRef        `json:"refs"`
		Actions      []string         `json:"actions"`
		RecentMixIDs []int            `json:"recent_mix_ids"`
		Plans        []goldenPlan     `json:"plans"`
		Materials    []goldenMaterial `json:"materials"`
	} `json:"expected"`
}

type goldenFormat struct {
	Value   float64 `json:"value"`
	Digits  int     `json:"digits"`
	Fixed   string  `json:"fixed"`
	ToFixed string  `json:"to_fixed"`
	Plain   string  `json:"plain"`
	Round   float64 `json:"round"`
}

type goldenFile struct {
	ConductivityTemperature float64        `json:"conductivity_temperature"`
	Mixes                   []goldenCase   `json:"mixes"`
	Search                  []goldenCase   `json:"search"`
	Materials               []goldenCase   `json:"materials"`
	Format                  []goldenFormat `json:"format"`
}

func readFixture[T any](t *testing.T, name string) T {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "chat", name))
	if err != nil {
		t.Fatal(err)
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return out
}

// loadChatFixtureData は、固定した API の応答から、チャットのデータを作る。正解データは、予測が設定されているときの回答。
func loadChatFixtureData(t *testing.T) *chatData {
	t.Helper()
	reference := readFixture[ReferenceData](t, "api/reference-data.json")
	materials := readFixture[struct{ Materials []Material }](t, "api/materials.json")
	mixes := readFixture[struct{ Mixes []Mix }](t, "api/mixes.json")
	results := readFixture[struct {
		TestResults []TestResult `json:"test_results"`
	}](t, "api/test-results.json")
	d, err := newChatData(reference, materials.Materials, mixes.Mixes, results.TestResults)
	if err != nil {
		t.Fatal(err)
	}
	d.canPredict = true
	return d
}

// relClose は、相対誤差 1e-9 以内。
func relClose(a, b float64) bool {
	return math.Abs(a-b) <= 1e-9*math.Max(1, math.Max(math.Abs(a), math.Abs(b)))
}

func checkValue(t *testing.T, what string, cell chatCell, want *float64) {
	t.Helper()
	switch {
	case want == nil && cell.V != nil:
		t.Errorf("%s: 値のないマスに v があります (%v)", what, *cell.V)
	case want != nil && cell.V == nil:
		t.Errorf("%s: v がありません（期待 %v）", what, *want)
	case want != nil && !relClose(*cell.V, *want):
		t.Errorf("%s: v = %v、期待 %v", what, *cell.V, *want)
	}
}

func alignName(a string) string { return a }

// compareBlocks は、Go の回答の部品と、JS の木から作った部品を、文字と並びで比べる。
func compareBlocks(t *testing.T, got []chatBlock, want []goldenBlock) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("部品の数: %d、期待 %d", len(got), len(want))
	}
	for i, w := range want {
		g := got[i]
		switch w.Kind {
		case "table":
			if g.Type != "table" || g.Label != w.Label || len(g.Columns) != len(w.Columns) || len(g.Rows) != len(w.Rows) {
				t.Fatalf("表 %d: %s %q %d 列 %d 行、期待 %q %d 列 %d 行", i, g.Type, g.Label, len(g.Columns), len(g.Rows), w.Label, len(w.Columns), len(w.Rows))
			}
			for c, column := range w.Columns {
				if g.Columns[c].Label != column.Label || g.Columns[c].Align != alignName(column.Align) {
					t.Errorf("表 %q の列 %d: %+v、期待 %+v", w.Label, c, g.Columns[c], column)
				}
			}
			for r, row := range w.Rows {
				if len(g.Rows[r]) != len(row) {
					t.Fatalf("表 %q の行 %d: %d マス、期待 %d", w.Label, r, len(g.Rows[r]), len(row))
				}
				for c, text := range row {
					if g.Rows[r][c].T != text {
						t.Errorf("表 %q の %d 行 %d 列: %q、期待 %q", w.Label, r, c, g.Rows[r][c].T, text)
					}
				}
			}
		case "facts", "notes":
			if g.Type != w.Kind || g.Title != w.Title || len(g.Items) != len(w.Items) {
				t.Fatalf("%s %d: %s %q %d 件、期待 %q %d 件", w.Kind, i, g.Type, g.Title, len(g.Items), w.Title, len(w.Items))
			}
			for k, item := range w.Items {
				if g.Items[k].Term != item.Term || g.Items[k].Text != item.Text {
					t.Errorf("%s の %d 件目: %+v、期待 %+v", w.Kind, k, g.Items[k], item)
				}
			}
		default:
			t.Fatalf("知らない部品: %s", w.Kind)
		}
	}
}

// compareValues は、表の数値（v）を、丸める前の値と比べる。
func compareValues(t *testing.T, c goldenCase, blocks []chatBlock) {
	t.Helper()
	plans := map[int]goldenPlan{}
	for _, p := range c.Expected.Plans {
		plans[p.MixID] = p
	}
	materials := map[int]goldenMaterial{}
	for _, m := range c.Expected.Materials {
		materials[m.ID] = m
	}
	for _, b := range blocks {
		switch b.ID {
		case "mix_compare":
			for col := 1; col < len(b.Columns); col++ {
				p := c.Expected.Plans[col-1]
				cost := p.Cost
				for row, want := range []*float64{p.Strength, p.Conductivity, p.Gravity, &cost} {
					checkValue(t, "比較の表", b.Rows[row][col], want)
				}
			}
		case "mix_list":
			for row, p := range c.Expected.Plans {
				cost := p.Cost
				checkValue(t, "一覧の熱伝導率", b.Rows[row][2], p.Conductivity)
				checkValue(t, "一覧の強度", b.Rows[row][3], p.Strength)
				checkValue(t, "一覧の材料費", b.Rows[row][4], &cost)
			}
		case "mix_recipe":
			p := c.Expected.Plans[0]
			for row, u := range p.Units {
				kg, amount := u.Kg, u.Amount
				checkValue(t, "量の質量", b.Rows[row][2], &kg)
				checkValue(t, "量", b.Rows[row][1], &amount)
			}
		case "material_info", "material_compare":
			for col := 1; col < len(b.Columns); col++ {
				m := materials[c.Op.MaterialIDs[col-1]]
				used := float64(m.UsedMixes)
				checkValue(t, "材料の比重", b.Rows[1][col], m.SpecificGravity)
				checkValue(t, "材料の単位容積質量", b.Rows[2][col], m.BulkDensity)
				checkValue(t, "材料の単価", b.Rows[3][col], m.KgPrice)
				checkValue(t, "使っている配合", b.Rows[4][col], &used)
			}
		case "material_price":
			for row, id := range c.Op.MaterialIDs {
				checkValue(t, "単価の表", b.Rows[row][2], materials[id].KgPrice)
			}
		}
	}
}

func runGoldenCases(t *testing.T, d *chatData, cases []goldenCase) {
	t.Helper()
	for _, c := range cases {
		name := mustJSON(t, c.Op)
		turn, err := d.execute(newChatState(), c.Op)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		e := c.Expected
		if turn.reply.Headline != e.Headline {
			t.Errorf("%s\n結論: %q\n期待: %q", name, turn.reply.Headline, e.Headline)
		}
		if turn.reply.Detail != e.Detail {
			t.Errorf("%s\n説明: %q\n期待: %q", name, turn.reply.Detail, e.Detail)
		}
		compareBlocks(t, turn.reply.Blocks, e.Blocks)
		compareValues(t, c, turn.reply.Blocks)
		if len(turn.reply.Refs) != len(e.Refs) {
			t.Errorf("%s 参照: %+v、期待 %+v", name, turn.reply.Refs, e.Refs)
		} else {
			for i, ref := range e.Refs {
				if turn.reply.Refs[i] != ref {
					t.Errorf("%s 参照 %d: %+v、期待 %+v", name, i, turn.reply.Refs[i], ref)
				}
			}
		}
		labels := make([]string, len(turn.reply.Actions))
		for i, a := range turn.reply.Actions {
			labels[i] = a.Label
		}
		if !slices.Equal(labels, e.Actions) && !(len(labels) == 0 && len(e.Actions) == 0) {
			t.Errorf("%s 次の操作: %v、期待 %v", name, labels, e.Actions)
		}
		if !slices.Equal(turn.state.RecentMixIDs, e.RecentMixIDs) && !(len(turn.state.RecentMixIDs) == 0 && len(e.RecentMixIDs) == 0) {
			t.Errorf("%s 直前の配合: %v、期待 %v", name, turn.state.RecentMixIDs, e.RecentMixIDs)
		}
		if t.Failed() {
			t.FailNow()
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestChatGolden(t *testing.T) {
	golden := readFixture[goldenFile](t, "golden.json")
	d := loadChatFixtureData(t)
	if d.conductivityTemperature != golden.ConductivityTemperature {
		t.Fatalf("熱伝導率の平均温度: %v、期待 %v", d.conductivityTemperature, golden.ConductivityTemperature)
	}
	t.Run("登録の配合を答える・比べる", func(t *testing.T) { runGoldenCases(t, d, golden.Mixes) })
	t.Run("熱伝導率・強度で絞る", func(t *testing.T) { runGoldenCases(t, d, golden.Search) })
	t.Run("材料を答える・比べる", func(t *testing.T) { runGoldenCases(t, d, golden.Materials) })
	t.Run("数値の書き方", func(t *testing.T) {
		for _, f := range golden.Format {
			if f.Digits < 0 {
				if got := plainNumber(f.Value); got != f.Plain {
					t.Errorf("plainNumber(%v) = %q、期待 %q", f.Value, got, f.Plain)
				}
				if got := jsRound(f.Value); got != f.Round {
					t.Errorf("jsRound(%v) = %v、期待 %v", f.Value, got, f.Round)
				}
				continue
			}
			if got := fixedText(f.Value, f.Digits); got != f.Fixed {
				t.Errorf("fixedText(%v, %d) = %q、期待 %q", f.Value, f.Digits, got, f.Fixed)
			}
			if got := jsToFixed(f.Value, f.Digits); got != f.ToFixed {
				t.Errorf("jsToFixed(%v, %d) = %q、期待 %q", f.Value, f.Digits, got, f.ToFixed)
			}
		}
	})
}

// 曲げ強度・静弾性係数・乾燥収縮（seed に足した 3 項目）は、3 操作の計算に影響しない（測定の値の決め方は、比重・圧縮強度・熱伝導率だけ）。
// 3 項目の測定結果を除いても、チャットのデータは同じ。
func TestChatIgnoresUnusedProperties(t *testing.T) {
	reference := readFixture[ReferenceData](t, "api/reference-data.json")
	materials := readFixture[struct{ Materials []Material }](t, "api/materials.json")
	mixes := readFixture[struct{ Mixes []Mix }](t, "api/mixes.json")
	results := readFixture[struct {
		TestResults []TestResult `json:"test_results"`
	}](t, "api/test-results.json")

	unusedProperty := map[int]bool{}
	for _, p := range reference.Properties {
		if p.Name == "曲げ強度" || p.Name == "静弾性係数" || p.Name == "乾燥収縮" {
			unusedProperty[p.ID] = true
		}
	}
	unusedMethod := map[int]bool{}
	for _, m := range reference.TestMethods {
		if unusedProperty[m.PropertyID] {
			unusedMethod[m.ID] = true
		}
	}
	var without []TestResult
	for _, r := range results.TestResults {
		if !unusedMethod[r.TestMethodID] {
			without = append(without, r)
		}
	}
	if len(unusedProperty) != 3 || len(without) >= len(results.TestResults) {
		t.Fatalf("固定した API の応答に、3 項目の測定結果がありません（項目 %d・除いた後 %d / %d 件）", len(unusedProperty), len(without), len(results.TestResults))
	}
	full, err := newChatData(reference, materials.Materials, mixes.Mixes, results.TestResults)
	if err != nil {
		t.Fatal(err)
	}
	reduced, err := newChatData(reference, materials.Materials, mixes.Mixes, without)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(full.results, reduced.results) || !slices.Equal(full.ages, reduced.ages) || full.conductivityTemperature != reduced.conductivityTemperature {
		t.Error("3 項目の測定結果で、チャットのデータが変わります")
	}
}
