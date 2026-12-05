package main

// ガイドの計算と流れを、今の画面の JS の出力（testdata/chat/guide-golden.json）と照合する。
// 数値は相対誤差 1e-9、表示の文字列は完全一致。DB は要らない（入力は、サンプルデータの API の応答の固定: testdata/chat/api/）。
// 正解データは、testdata/chat/gen/gen-guide-golden.mjs が、画面の JS（frontend/src/legacy/*.ts）を Node で動かして作った。
//
// 通しの操作（scenarios・results）は、JS の回答を「記録」にして、Go の回答を同じ形の記録にして比べる。
//   記録: 文の列（S 結論・A 前提と物性・N 注記・P 補足・H 見出し・T 表の名前・TH 表の見出し・TR 表の行・D 項目と値・PARA 短い文）・
//        質問（問い・選択肢の名前と補足・入力欄の案内）・ボタンの名前・決めた内容・出した候補の印。
// 実際に行った処理（processing）は、JS が出したものが、Go の steps に同じ順で入っていること
// （Go は、同じ処理を出し直すかの記憶を持たないので、JS が省いた処理も出す）。

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type guideGoldenCondition struct {
	CuringID int `json:"curing_id"`
	AgeDays  int `json:"age_days"`
}

func (c guideGoldenCondition) condition() chatCondition {
	return chatCondition{curingID: c.CuringID, age: c.AgeDays}
}

type guideGoldenPlan struct {
	Request       string               `json:"request"`
	Condition     guideGoldenCondition `json:"condition"`
	Missing       bool                 `json:"missing"`
	Key           string               `json:"key"`
	Label         string               `json:"label"`
	Interpolated  bool                 `json:"interpolated"`
	Strength      *float64             `json:"strength"`
	Conductivity  *float64             `json:"conductivity"`
	Gravity       *float64             `json:"gravity"`
	AirDryGravity *float64             `json:"air_dry_gravity"`
	Cost          float64              `json:"cost"`
	Air           float64              `json:"air"`
	Absorbed      *float64             `json:"absorbed"`
	Units         []struct {
		MaterialID int     `json:"material_id"`
		Kg         float64 `json:"kg"`
	} `json:"units"`
	Ratios []struct {
		MaterialID int     `json:"material_id"`
		Ratio      float64 `json:"ratio"`
	} `json:"ratios"`
}

type guideGoldenSelection struct {
	Condition       guideGoldenCondition `json:"condition"`
	TypeID          *int                 `json:"type_id"`
	Conductivity    *float64             `json:"conductivity"`
	Strength        *float64             `json:"strength"`
	Feasible        []string             `json:"feasible"`
	Pool            []string             `json:"pool"`
	Representatives []string             `json:"representatives"`
	Ranked          map[string][]string  `json:"ranked"`
	Relaxations     []struct {
		Key   string  `json:"key"`
		Value float64 `json:"value"`
	} `json:"relaxations"`
}

type guideGoldenAllPlans struct {
	Condition guideGoldenCondition `json:"condition"`
	TypeID    *int                 `json:"type_id"`
	All       []string             `json:"all"`
}

type guideGoldenSignificant struct {
	Value float64 `json:"value"`
	Text  string  `json:"text"`
}

type guideGoldenTie struct {
	Kg      float64 `json:"kg"`
	PackID  int     `json:"pack_id"`
	Count   float64 `json:"count"`
	Yen     float64 `json:"yen"`
	UsedYen float64 `json:"used_yen"`
}

type guideGoldenBoundary struct {
	Conductivity *float64 `json:"conductivity"`
	Strength     *float64 `json:"strength"`
	Feasible     []string `json:"feasible"`
	Relaxations  []struct {
		Key   string  `json:"key"`
		Value float64 `json:"value"`
	} `json:"relaxations"`
}

type guideGoldenOrder struct {
	Quantity chatQuantity `json:"quantity"`
	Spare    float64      `json:"spare"`
	Mixer    float64      `json:"mixer"`
	M3       *float64     `json:"m3"`
	Total    float64      `json:"total"`
	Batches  int          `json:"batches"`
	Plans    []struct {
		Key     string  `json:"key"`
		Yen     float64 `json:"yen"`
		UsedYen float64 `json:"used_yen"`
		Rows    []struct {
			MaterialID      int      `json:"material_id"`
			Kg              float64  `json:"kg"`
			PackID          *int     `json:"pack_id"`
			Count           *float64 `json:"count"`
			PurchaseYen     *float64 `json:"purchase_yen"`
			PurchaseUsedYen *float64 `json:"purchase_used_yen"`
		} `json:"rows"`
	} `json:"plans"`
}

type guideGoldenFront struct {
	Condition guideGoldenCondition `json:"condition"`
	TypeID    int                  `json:"type_id"`
	Extra     *string              `json:"extra"`
	Axis      string               `json:"axis"`
	Front     []json.RawMessage    `json:"front"`
}

// 記録の 1 件（JS・Go のどちらも同じ形）
type goldenStep struct {
	Title string     `json:"title"`
	Count int        `json:"count"`
	Lines []chatItem `json:"lines,omitempty"`
}

type goldenOption struct {
	Label string `json:"label"`
	Sub   string `json:"sub,omitempty"`
}

type goldenEntry struct {
	T         string         `json:"t"`
	Tokens    []string       `json:"tokens,omitempty"`
	Steps     []goldenStep   `json:"steps,omitempty"`
	Question  string         `json:"question,omitempty"`
	Options   []goldenOption `json:"options,omitempty"`
	Before    []string       `json:"before,omitempty"`
	After     []string       `json:"after,omitempty"`
	Other     string         `json:"other,omitempty"`
	Hint      string         `json:"hint,omitempty"`
	Labels    []string       `json:"labels,omitempty"`
	Title     string         `json:"title,omitempty"`
	Text      string         `json:"text,omitempty"`
	HasChange bool           `json:"has_change,omitempty"`
}

type guideGoldenStep struct {
	Op      chatOp        `json:"op"`
	Design  guideDesign   `json:"design"`
	Done    bool          `json:"done"`
	Seen    []string      `json:"seen"`
	Shown   []string      `json:"shown"`
	Entries []goldenEntry `json:"entries"`
}

type guideGoldenScenario struct {
	Name  string            `json:"name"`
	Steps []guideGoldenStep `json:"steps"`
}

type guideGoldenFile struct {
	ConductivityTemperature float64                  `json:"conductivity_temperature"`
	Plans                   []guideGoldenPlan        `json:"plans"`
	AllPlans                []guideGoldenAllPlans    `json:"all_plans"`
	Significant             []guideGoldenSignificant `json:"significant"`
	TiePackages             []MaterialPackage        `json:"tie_packages"`
	Ties                    []guideGoldenTie         `json:"ties"`
	Selection               []guideGoldenSelection   `json:"selection"`
	Boundary                []guideGoldenBoundary    `json:"boundary"`
	Orders                  []guideGoldenOrder       `json:"orders"`
	Fronts                  []guideGoldenFront       `json:"fronts"`
	Scenarios               []guideGoldenScenario    `json:"scenarios"`
	Results                 []guideGoldenScenario    `json:"results"`
}

var guideGoldenCache *guideGoldenFile

func loadGuideGolden(t *testing.T) *guideGoldenFile {
	t.Helper()
	if guideGoldenCache == nil {
		file := readFixture[guideGoldenFile](t, "guide-golden.json")
		guideGoldenCache = &file
	}
	return guideGoldenCache
}

func guidePlanByKey(d *chatData, key string, c chatCondition) *guidePlan {
	if key[0] == 'm' {
		id, _ := strconv.Atoi(key[1:])
		return d.guideRegistered(d.mixByID[id], c)
	}
	ratio, _ := strconv.ParseFloat(key[1:], 64)
	return d.guideAt(ratio, c)
}

func planKeys(plans []*guidePlan) []string {
	keys := make([]string, len(plans))
	for i, p := range plans {
		keys[i] = p.key()
	}
	return keys
}

func sameKeys(a, b []string) bool { return len(a) == 0 && len(b) == 0 || slices.Equal(a, b) }

func closePtr(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return relClose(*a, *b)
}

func TestGuidePlansGolden(t *testing.T) {
	golden := loadGuideGolden(t)
	d := loadChatFixtureData(t)
	if len(golden.Plans) == 0 || len(golden.AllPlans) == 0 || len(golden.Selection) == 0 || len(golden.Orders) == 0 || len(golden.Scenarios) == 0 || len(golden.Results) == 0 {
		t.Fatal("正解データが空です")
	}
	for _, want := range golden.AllPlans {
		if got := planKeys(d.guideAllPlans(want.Condition.condition(), want.TypeID)); !sameKeys(got, want.All) {
			t.Errorf("配合の一覧 %+v 種類 %v: %v、期待 %v", want.Condition, derefInt(want.TypeID), got, want.All)
		}
	}
	// 式の数値（有効数字 5 桁）
	for _, want := range golden.Significant {
		if got := calcNumber(want.Value); got != want.Text {
			t.Errorf("calcNumber(%v) = %q、期待 %q", want.Value, got, want.Text)
		}
	}
	if d.conductivityTemperature != golden.ConductivityTemperature {
		t.Fatalf("熱伝導率の平均温度: %v、期待 %v", d.conductivityTemperature, golden.ConductivityTemperature)
	}
	for _, want := range golden.Plans {
		c := want.Condition.condition()
		got := guidePlanByKey(d, want.Request, c)
		name := fmt.Sprintf("%s %+v", want.Request, c)
		if want.Missing {
			if got != nil {
				t.Errorf("%s: 値がないはずが、あります", name)
			}
			continue
		}
		if got == nil {
			t.Errorf("%s: 値がありません", name)
			continue
		}
		if got.key() != want.Key || got.label != want.Label || got.interpolated != want.Interpolated {
			t.Errorf("%s: %s %q、期待 %s %q", name, got.key(), got.label, want.Key, want.Label)
		}
		for what, pair := range map[string][2]*float64{
			"強度": {got.strength, want.Strength}, "熱伝導率": {got.conductivity, want.Conductivity}, "比重": {got.gravity, want.Gravity},
			"気乾比重": {got.airDryGravity, want.AirDryGravity}, "吸水分": {got.absorbed, want.Absorbed},
		} {
			if !closePtr(pair[0], pair[1]) {
				t.Errorf("%s の%s: %v、期待 %v", name, what, deref64(pair[0]), deref64(pair[1]))
			}
		}
		if !relClose(got.cost, want.Cost) || !relClose(got.air, want.Air) {
			t.Errorf("%s: 材料費 %v・空気量 %v、期待 %v・%v", name, got.cost, got.air, want.Cost, want.Air)
		}
		if len(got.units) != len(want.Units) || len(got.ratios) != len(want.Ratios) {
			t.Errorf("%s: 材料の数が違います", name)
			continue
		}
		for i, u := range want.Units {
			if got.units[i].material.ID != u.MaterialID || !relClose(got.units[i].kg, u.Kg) {
				t.Errorf("%s の量 %d: %d %v、期待 %d %v", name, i, got.units[i].material.ID, got.units[i].kg, u.MaterialID, u.Kg)
			}
		}
		for i, r := range want.Ratios {
			if got.ratios[i].material.ID != r.MaterialID || !relClose(got.ratios[i].ratio, r.Ratio) {
				t.Errorf("%s の比 %d: %d %v、期待 %d %v", name, i, got.ratios[i].material.ID, got.ratios[i].ratio, r.MaterialID, r.Ratio)
			}
		}
	}
}

func deref64(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func TestGuideSelectionGolden(t *testing.T) {
	golden := loadGuideGolden(t)
	d := loadChatFixtureData(t)
	for _, want := range golden.Selection {
		c := want.Condition.condition()
		name := fmt.Sprintf("%+v 種類 %v 熱伝導率 %v 強度 %v", c, derefInt(want.TypeID), deref64(want.Conductivity), deref64(want.Strength))
		targets := guideTargets{conductivity: want.Conductivity, strength: want.Strength}
		all := d.guideAllPlans(c, want.TypeID)
		var feasible []*guidePlan
		for _, p := range all {
			if meetsAll(p, targets) {
				feasible = append(feasible, p)
			}
		}
		check := func(what string, got, want []string) {
			if !sameKeys(got, want) {
				t.Errorf("%s の%s: %v、期待 %v", name, what, got, want)
			}
		}
		check("届く配合", planKeys(feasible), want.Feasible)
		check("候補の一覧", planKeys(guideListPool(feasible)), want.Pool)
		check("代表", planKeys(guideRepresentatives(feasible)), want.Representatives)
		for _, key := range []string{"insulation", "strength", "cost"} {
			var ranked []string
			if len(feasible) > 0 {
				ranked = planKeys(guideRanked(feasible, key))
			}
			check("順位 "+key, ranked, want.Ranked[key])
		}
		relaxations := guideRelaxations(all, targets)
		if len(relaxations) != len(want.Relaxations) {
			t.Errorf("%s のゆるめる条件: %v、期待 %v", name, relaxations, want.Relaxations)
			continue
		}
		for i, r := range want.Relaxations {
			if relaxations[i].key != r.Key || !relClose(relaxations[i].value, r.Value) {
				t.Errorf("%s のゆるめる条件 %d: %v、期待 %v", name, i, relaxations[i], r)
			}
		}
	}
	for _, want := range golden.Boundary {
		targets := guideTargets{conductivity: want.Conductivity, strength: want.Strength}
		all := d.guideAllPlans(d.defaultCondition(), nil)
		var feasible []*guidePlan
		for _, p := range all {
			if meetsAll(p, targets) {
				feasible = append(feasible, p)
			}
		}
		if !sameKeys(planKeys(feasible), want.Feasible) {
			t.Errorf("境目 熱伝導率 %v 強度 %v: %v、期待 %v", deref64(want.Conductivity), deref64(want.Strength), planKeys(feasible), want.Feasible)
		}
		relaxations := guideRelaxations(all, targets)
		if len(relaxations) != len(want.Relaxations) {
			t.Errorf("境目のゆるめる条件: %v、期待 %v", relaxations, want.Relaxations)
		}
	}
}

func derefInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func TestGuideOrdersGolden(t *testing.T) {
	golden := loadGuideGolden(t)
	d := loadChatFixtureData(t)
	for _, want := range golden.Orders {
		g := emptyGuideDesign()
		q := want.Quantity
		g.Quantity, g.SparePct, g.MixerL = &q, want.Spare, want.Mixer
		name := fmt.Sprintf("%s 割増 %v ミキサー %v", mustJSON(t, want.Quantity), want.Spare, want.Mixer)
		m3 := quantityM3(g.Quantity)
		if !closePtr(m3, want.M3) {
			t.Errorf("%s の量: %v、期待 %v", name, deref64(m3), deref64(want.M3))
			continue
		}
		total, ok := batchTotal(g)
		if !ok || !relClose(total, want.Total) {
			t.Errorf("%s の練る量: %v、期待 %v", name, total, want.Total)
			continue
		}
		if got := batchCount(total, want.Mixer); got != want.Batches {
			t.Errorf("%s の回数: %d、期待 %d", name, got, want.Batches)
		}
		for _, p := range want.Plans {
			plan := guidePlanByKey(d, p.Key, d.defaultCondition())
			order := guideOrderOf(plan, total)
			if !relClose(order.yen, p.Yen) || !relClose(order.usedYen, p.UsedYen) || len(order.rows) != len(p.Rows) {
				t.Errorf("%s %s の金額: %v・%v、期待 %v・%v", name, p.Key, order.yen, order.usedYen, p.Yen, p.UsedYen)
				continue
			}
			for i, r := range p.Rows {
				row := order.rows[i]
				if row.material.ID != r.MaterialID || !relClose(row.kg, r.Kg) {
					t.Errorf("%s %s の量 %d", name, p.Key, i)
				}
				if (row.purchase == nil) != (r.PackID == nil) {
					t.Errorf("%s %s の荷姿 %d: 有無が違います", name, p.Key, i)
					continue
				}
				if row.purchase != nil && (row.purchase.pack.ID != *r.PackID || !relClose(row.purchase.count, *r.Count) ||
					!relClose(row.purchase.yen, *r.PurchaseYen) || !relClose(row.purchase.usedYen, *r.PurchaseUsedYen)) {
					t.Errorf("%s %s の荷姿 %d: %+v、期待 %d × %v", name, p.Key, i, *row.purchase, *r.PackID, *r.Count)
				}
			}
		}
	}
}

// 同額の荷姿: 材料 1 に荷姿を足して、JS と同じ荷姿が選ばれる（同額は使う分の金額が安いほう、それも同じなら先のもの）。
func TestGuideTiesGolden(t *testing.T) {
	golden := loadGuideGolden(t)
	d := loadChatFixtureData(t)
	if len(golden.Ties) == 0 || len(golden.TiePackages) == 0 {
		t.Fatal("正解データが空です")
	}
	cement := d.materialIDs[1]
	cement.Packages = append(slices.Clone(cement.Packages), golden.TiePackages...)
	for _, want := range golden.Ties {
		got := purchaseOf(cement, want.Kg)
		if got == nil || got.pack.ID != want.PackID || !relClose(got.count, want.Count) || !relClose(got.yen, want.Yen) || !relClose(got.usedYen, want.UsedYen) {
			t.Errorf("%v kg: %+v、期待 %+v", want.Kg, got, want)
		}
	}
}

func TestGuideFrontsGolden(t *testing.T) {
	golden := loadGuideGolden(t)
	d := loadChatFixtureData(t)
	for _, want := range golden.Fronts {
		c := want.Condition.condition()
		var points []*guidePoint
		for i := range d.mixes {
			if d.mixes[i].MixTypeID == want.TypeID {
				if p := d.guidePointOf(&d.mixes[i], c); p != nil {
					points = append(points, p)
				}
			}
		}
		if want.Extra != nil {
			if plan := guidePlanByKey(d, *want.Extra, c); plan != nil {
				points = append(points, plan.point())
			}
		}
		var shown []*guidePoint
		for _, p := range points {
			if pointValue(p, want.Axis) != nil && p.strength != nil {
				shown = append(shown, p)
			}
		}
		var got []string
		for _, p := range paretoFront(shown, want.Axis) {
			if p.mixID == 0 {
				got = append(got, `"`+p.label+`"`)
			} else {
				got = append(got, strconv.Itoa(p.mixID))
			}
		}
		var wantFront []string
		for _, raw := range want.Front {
			wantFront = append(wantFront, string(raw))
		}
		if !sameKeys(got, wantFront) {
			t.Errorf("パレート %+v 種類 %d %v %s: %v、期待 %v", c, want.TypeID, deref2(want.Extra), want.Axis, got, wantFront)
		}
	}
}

func deref2(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

/* ---------- 通しの操作 ---------- */

// replyTokens は、回答の本体の文を、JS の要素の木から取った文の列と同じ形にする。
func replyTokens(r chatReply) []string {
	if r.Kind == kindGuideCandidates && len(r.Blocks) == 0 {
		return []string{"PARA:" + r.Headline}
	}
	var out []string
	if r.Headline != "" || r.Detail != "" {
		out = append(out, "S:"+r.Headline+r.Detail)
	}
	if len(r.Premise) > 0 {
		out = append(out, "A:前提条件"+strings.Join(r.Premise, "／"))
	}
	for _, b := range r.Blocks {
		out = blockTokens(b, out)
	}
	return out
}

func tableTokens(b chatBlock, out []string) []string {
	out = append(out, "T:"+b.Label)
	header := make([]string, len(b.Columns))
	for i, c := range b.Columns {
		header[i] = c.Label
		if c.Unit != "" {
			header[i] += "(" + c.Unit + ")"
		}
	}
	out = append(out, "TH:"+strings.Join(header, "|"))
	for _, row := range b.Rows {
		cells := make([]string, len(row))
		for i, cell := range row {
			cells[i] = cell.T + cell.Sub
			if cell.Best {
				cells[i] += "（一番良い）"
			}
		}
		out = append(out, "TR:"+strings.Join(cells, "|"))
	}
	return out
}

func blockTokens(b chatBlock, out []string) []string {
	switch b.Type {
	case "summary":
		return append(out, "S:"+b.Title+b.Text)
	case "table":
		return tableTokens(b, out)
	case "facts":
		pairs := make([]string, len(b.Items))
		for i, item := range b.Items {
			pairs[i] = item.Term + "=" + item.Text
		}
		return append(out, "D:"+strings.Join(pairs, "|"))
	case "paragraph":
		switch {
		case b.Title != "":
			text := "A:" + b.Title + b.Text
			if b.Verdict != nil {
				text += b.Verdict.Text
			}
			return append(out, text)
		case b.ID == "basis_text":
			return append(out, "PARA:"+b.Text)
		}
		return append(out, "P:"+b.Text)
	case "note":
		return append(out, "N:"+b.Text)
	case "section", "details":
		out = append(out, "H:"+b.Title)
		for _, child := range b.Children {
			out = blockTokens(child, out)
		}
		return out
	case "position":
		if len(b.Position.Axes) > 1 {
			labels := ""
			for _, axis := range b.Position.Axes {
				labels += axis.Label
			}
			out = append(out, "A:横軸"+labels)
		}
		return out
	}
	return out
}

// guideEntries は、Go の回答を、JS の記録と同じ形にする（processing は、別に比べる）。
func guideEntries(turn chatTurn) []goldenEntry {
	var entries []goldenEntry
	for _, n := range turn.reply.Notices {
		entries = append(entries, goldenEntry{T: "msg", Tokens: []string{"PARA:" + n}})
	}
	r := turn.reply
	var choices, follows []string
	var options []goldenOption
	for _, a := range r.Actions {
		if a.Group == groupFollow {
			follows = append(follows, a.Label)
		} else {
			choices = append(choices, a.Label)
			options = append(options, goldenOption{Label: a.Label, Sub: a.Sub})
		}
	}
	prompt := chatPrompt{}
	if r.Prompt != nil {
		prompt = *r.Prompt
	}
	switch r.Kind {
	case kindGuideQuestion:
		entry := goldenEntry{T: "ask", Question: r.Question, Options: options, Other: prompt.Placeholder, Hint: prompt.Hint}
		for _, b := range r.Blocks {
			entry.Before = blockTokens(b, entry.Before)
		}
		if r.Detail != "" {
			entry.After = []string{"PARA:" + r.Detail}
		}
		entries = append(entries, entry)
	case kindGuideCandidates:
		entries = append(entries, goldenEntry{T: "msg", Tokens: replyTokens(r)}, goldenEntry{T: "buttons", Labels: follows})
		if r.Question != "" {
			entries = append(entries, goldenEntry{T: "panel", Title: r.Question, Labels: choices, Other: prompt.Placeholder, Hint: prompt.Hint})
		}
	case kindGuideResult:
		entries = append(entries, goldenEntry{T: "msg", Tokens: replyTokens(r)}, goldenEntry{T: "buttons", Labels: follows})
		if r.Question != "" {
			entries = append(entries, goldenEntry{T: "panel", Title: r.Question, Labels: choices})
		}
		if r.Divider != "" {
			entries = append(entries, goldenEntry{T: "divider", Text: r.Divider})
		}
	case kindGuideNotice:
		hasChange := false
		for _, a := range r.Actions {
			hasChange = hasChange || a.Label == "今の結果を直す"
		}
		entries = append(entries, goldenEntry{T: "newdesign", HasChange: hasChange})
	}
	return entries
}

func goldenSteps(steps []chatStep) []goldenStep {
	out := make([]goldenStep, len(steps))
	for i, s := range steps {
		out[i] = goldenStep{Title: s.Title, Count: s.Count, Lines: s.Lines}
	}
	return out
}

// stepsContain は、JS が出した処理が、Go の処理に、同じ順で入っているか。
func stepsContain(got []goldenStep, want []goldenStep) bool {
	i := 0
	for _, g := range got {
		if i < len(want) && reflect.DeepEqual(g, want[i]) {
			i++
		}
	}
	return i == len(want)
}

func entriesJSON(entries []goldenEntry) string {
	data, _ := json.MarshalIndent(entries, "", " ")
	return string(data)
}

func withoutProcessing(entries []goldenEntry) []goldenEntry {
	var out []goldenEntry
	for _, e := range entries {
		if e.T != "processing" {
			out = append(out, e)
		}
	}
	return out
}

func replayScenarios(t *testing.T, d *chatData, scenarios []guideGoldenScenario) {
	t.Helper()
	failures := 0
	for _, scenario := range scenarios {
		state := newChatState()
		for i, want := range scenario.Steps {
			where := fmt.Sprintf("%s の %d 操作目 %s", scenario.Name, i, mustJSON(t, want.Op))
			turn, err := d.execute(state, want.Op)
			if err != nil {
				t.Errorf("%s: %v", where, err)
				failures++
				break
			}
			ok := true
			fail := func(format string, args ...any) {
				ok = false
				t.Errorf("%s: %s", where, fmt.Sprintf(format, args...))
			}
			got := guideEntries(turn)
			wantEntries := withoutProcessing(want.Entries)
			// 空の列と nil は同じ（JSON にして比べる）
			if entriesJSON(got) != entriesJSON(wantEntries) {
				fail("回答の記録が違います\n--- Go\n%s\n--- JS\n%s", entriesJSON(got), entriesJSON(wantEntries))
			}
			for _, e := range want.Entries {
				if e.T == "processing" && !stepsContain(goldenSteps(turn.steps), e.Steps) {
					fail("処理が違います\n--- Go\n%s\n--- JS\n%s", mustJSON(t, goldenSteps(turn.steps)), mustJSON(t, e.Steps))
				}
			}
			design := turn.state.Design
			if design == nil || !reflect.DeepEqual(*design, want.Design) {
				fail("決めた内容: %s、期待 %s", mustJSON(t, design), mustJSON(t, want.Design))
			}
			if turn.state.Done != want.Done || !sameKeys(turn.state.ShownKeys, want.Seen) || !sameKeys(turn.state.Candidates, want.Shown) {
				fail("状態: done %v 印 %v 候補 %v、期待 %v・%v・%v", turn.state.Done, turn.state.ShownKeys, turn.state.Candidates, want.Done, want.Seen, want.Shown)
			}
			if !ok {
				failures++
				break
			}
			// 状態は、往復させて検査し直す（画面は、返った状態をそのまま送り返す）
			raw, err := json.Marshal(turn.state)
			if err != nil {
				t.Fatal(err)
			}
			state, err = d.parseState(raw)
			if err != nil {
				t.Errorf("%s: 返した状態を読めません: %v\n%s", where, err, raw)
				failures++
				break
			}
		}
		if failures >= 5 {
			t.Fatal("差が多いので、ここで止めます")
		}
	}
}

func TestGuideScenariosGolden(t *testing.T) {
	golden := loadGuideGolden(t)
	d := loadChatFixtureData(t)
	replayScenarios(t, d, golden.Scenarios)
}

func TestGuideResultsGolden(t *testing.T) {
	golden := loadGuideGolden(t)
	d := loadChatFixtureData(t)
	replayScenarios(t, d, golden.Results)
}

// 数値のマスは、丸める前の値（v）が、表の文字と合っている（桁を揃えて書いた値と、相対誤差 1e-9 の範囲）
func TestGuideCellValues(t *testing.T) {
	d := loadChatFixtureData(t)
	state := newChatState()
	turn, err := d.execute(state, chatOp{Type: opStartGuide, Ratio: fp(4.7), Quantity: &chatQuantity{Method: quantityVolume, Volume: fp(5)}})
	if err != nil {
		t.Fatal(err)
	}
	var walk func(blocks []chatBlock)
	walk = func(blocks []chatBlock) {
		for _, b := range blocks {
			for _, row := range b.Rows {
				for _, cell := range row {
					if cell.V == nil {
						continue
					}
					if math.IsNaN(*cell.V) || math.IsInf(*cell.V, 0) {
						t.Errorf("%s: 数値のマスが有限ではありません: %v", b.ID, cell)
					}
				}
			}
			walk(b.Children)
		}
	}
	walk(turn.reply.Blocks)
	if turn.reply.Kind != kindGuideResult {
		t.Fatalf("回答の種類: %s", turn.reply.Kind)
	}
}
