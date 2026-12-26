package main

// ガイドの操作の確認（正解データ chat_guide_golden_test.go にない部分）: 操作・状態の検査、最小の道、検索からの引き継ぎ、
// 質問に答えて戻る、新しい設計、緩和、同額の荷姿、HTTP。

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// step は、操作を 1 回流し、返った状態を JSON で往復させて検査し直す（画面は、返った状態をそのまま送り返す）。
func step(t *testing.T, d *chatData, state chatState, op chatOp) (chatTurn, chatState) {
	t.Helper()
	turn, err := d.execute(state, op)
	if err != nil {
		t.Fatalf("%s: %v", mustJSON(t, op), err)
	}
	raw, err := json.Marshal(turn.state)
	if err != nil {
		t.Fatal(err)
	}
	next, err := d.parseState(raw)
	if err != nil {
		t.Fatalf("%s の状態を読めません: %v\n%s", mustJSON(t, op), err, raw)
	}
	return turn, next
}

func actionNamed(t *testing.T, turn chatTurn, label string) chatOp {
	t.Helper()
	for _, a := range turn.reply.Actions {
		if a.Label == label {
			return a.Op
		}
	}
	labels := make([]string, len(turn.reply.Actions))
	for i, a := range turn.reply.Actions {
		labels[i] = a.Label
	}
	t.Fatalf("ボタン %q がありません: %v", label, labels)
	return chatOp{}
}

func hasAction(turn chatTurn, label string) bool {
	return slices.ContainsFunc(turn.reply.Actions, func(a chatAction) bool { return a.Label == label })
}

// 最小の道: 分野 → 断熱性 → 強度 → 候補 → 配合 → 作る量 → 結果。ボタンの op だけで進む（AI も回数も使わない）。
func TestGuideMinimalPath(t *testing.T) {
	d := loadChatFixtureData(t)
	state := newChatState()

	turn, state := step(t, d, state, chatOp{Type: opStartGuide})
	if turn.reply.Kind != kindGuideQuestion || turn.reply.Question != "どの分野の配合ですか？" || state.Mode != modeGuide || *state.Step != stepField {
		t.Fatalf("開始: %s %q %+v", turn.reply.Kind, turn.reply.Question, state)
	}
	turn, state = step(t, d, state, actionNamed(t, turn, "コンクリート"))
	if turn.reply.Question != "断熱性はどのくらい必要ですか？" || len(turn.reply.Actions) != 3 || turn.reply.Actions[0].Sub == "" {
		t.Fatalf("断熱性: %+v", turn.reply)
	}
	turn, state = step(t, d, state, actionNamed(t, turn, "高い断熱がほしい"))
	if turn.reply.Question != "圧縮強度はどのくらい必要ですか？" || !strings.Contains(turn.reply.Detail, "熱伝導率 0.1 以下なら、圧縮強度は 1.60 N/mm² まで作れます。") {
		t.Fatalf("強度: %q %q", turn.reply.Question, turn.reply.Detail)
	}
	turn, state = step(t, d, state, actionNamed(t, turn, "1 N/mm² 以上"))
	if turn.reply.Kind != kindGuideCandidates || len(state.Candidates) == 0 || len(turn.steps) == 0 {
		t.Fatalf("候補: %+v", turn.reply)
	}
	if !hasAction(turn, "もっと断熱") || !hasAction(turn, "条件を直す") {
		t.Errorf("候補の下のボタン: %+v", turn.reply.Actions)
	}
	var pick chatOp
	for _, a := range turn.reply.Actions {
		if a.Group == groupChoice {
			pick = a.Op
			break
		}
	}
	turn, state = step(t, d, state, pick)
	if turn.reply.Question != "どのくらい作りますか？" || *state.Step != stepQuantity {
		t.Fatalf("作る量: %+v", turn.reply)
	}
	turn, state = step(t, d, state, actionNamed(t, turn, "1 m³"))
	if turn.reply.Kind != kindGuideResult || !state.Done || state.Mode != modeSearch || state.LastResult == nil || *state.Step != stepResult {
		t.Fatalf("結果: %+v %+v", turn.reply.Kind, state)
	}
	if !strings.HasPrefix(turn.reply.Headline, "断熱コンクリート（") || !strings.Contains(turn.reply.Headline, "）を 1.05 m³ 練る計画ができました。150 L のミキサーで 7 回に分けて練ります。") {
		t.Errorf("結論: %q", turn.reply.Headline)
	}
	if turn.reply.Divider != "" || len(turn.trail) != 5 {
		t.Errorf("結果に区切りは要らない・決めた内容: %q %+v", turn.reply.Divider, turn.trail)
	}
	// 直す: 作る量 → 割増 → ミキサー。結果の直しは、変わる点を出す
	turn, state = step(t, d, state, actionNamed(t, turn, "作る量を変える"))
	turn, state = step(t, d, state, actionNamed(t, turn, "30 m² を厚さ 100 mm"))
	if turn.reply.Kind != kindGuideResult || turn.reply.Divider != "" || !hasSection(turn.reply.Blocks, "change") {
		t.Errorf("直した結果: %+v", turn.reply.Kind)
	}
	// 結果のあとのボタンは 3 つ。割増・ミキサーは「条件を変える」から直す
	if hasAction(turn, "割増を変える") || hasAction(turn, "ミキサーを変える") || !hasAction(turn, "別の配合を考える") {
		t.Errorf("結果のあとのボタン: %+v", turn.reply.Actions)
	}
	turn, state = step(t, d, state, chatOp{Type: opGuideFix})
	if !hasAction(turn, "割増") || !hasAction(turn, "ミキサー") {
		t.Errorf("条件を変える: %+v", turn.reply.Actions)
	}
	turn, state = step(t, d, state, actionNamed(t, turn, "ミキサー"))
	turn, state = step(t, d, state, actionNamed(t, turn, "300 L"))
	if turn.reply.Kind != kindGuideResult || state.Design.MixerL != 300 {
		t.Errorf("ミキサー: %+v", state.Design)
	}
	// 分野を変えるのは、別の設計（新しい会話で始める）
	turn, state = step(t, d, state, actionNamed(t, turn, "別の配合を考える"))
	if turn.reply.Kind != kindGuideNotice || turn.reply.Headline != "新しい設計は、新しい会話で始めましょう。" || !hasAction(turn, "新しい会話で始める") {
		t.Fatalf("別の設計: %+v", turn.reply)
	}
	turn, state = step(t, d, state, actionNamed(t, turn, "新しい会話で始める"))
	if turn.reply.Question != "どの分野の配合ですか？" || state.Done || state.LastResult != nil || len(state.ShownKeys) != 0 {
		t.Errorf("新しい設計: %+v", state)
	}
}

func hasSection(blocks []chatBlock, id string) bool {
	for _, b := range blocks {
		if b.ID == id || hasSection(b.Children, id) {
			return true
		}
	}
	return false
}

// 検索の回答のボタンが持つ start_guide の op で、探した条件を引き継ぐ。
func TestGuideCarriesSearchConditions(t *testing.T) {
	d := loadChatFixtureData(t)
	turn, state := step(t, d, newChatState(), chatOp{Type: opSearchMixes, ConductivityMax: fp(0.1), StrengthMin: fp(1)})
	start := actionNamed(t, turn, "この条件で配合を決める（ガイドモードへ）")
	if start.Type != opStartGuide || start.ConductivityMax == nil || start.StrengthMin == nil {
		t.Fatalf("op: %+v", start)
	}
	turn, state = step(t, d, state, start)
	if turn.reply.Kind != kindGuideCandidates || state.Design.Conductivity.Value == nil || *state.Design.Conductivity.Value != 0.1 || *state.Design.Strength.Value != 1 {
		t.Fatalf("引き継ぎ: %+v %+v", turn.reply, state.Design)
	}
	if got := turn.reply.Premise; len(got) != 3 || got[0] != "熱伝導率 0.1 W/(m·K) 以下" || got[1] != "4週強度 1 N/mm² 以上" {
		t.Errorf("前提条件: %v", got)
	}
	// 回答した配合を引き継ぐ（それを作る）: 作る量を聞く
	turn, _ = step(t, d, newChatState(), chatOp{Type: opLookupMixes, MixIDs: []int{2}})
	turn, state = step(t, d, newChatState(), actionNamed(t, turn, "P:C=4.5:1 を作る（ガイドモードへ）"))
	if turn.reply.Question != "どのくらい作りますか？" || state.Design.Pick == nil || *state.Design.Pick.MixID != 2 {
		t.Errorf("配合の引き継ぎ: %+v", turn.reply)
	}
	// 作る量まで書いてあれば、結果まで進む
	turn, _ = step(t, d, newChatState(), chatOp{Type: opStartGuide, MixIDs: []int{2}, Quantity: &chatQuantity{Method: quantityVolume, Volume: fp(2)}})
	if turn.reply.Kind != kindGuideResult || !strings.HasPrefix(turn.reply.Headline, "断熱コンクリート（P:C=4.5:1）を 2.10 m³ 練る計画ができました。") {
		t.Errorf("結果まで: %q", turn.reply.Headline)
	}
	// ポリウレタンフォームは準備中
	turn, state = step(t, d, newChatState(), chatOp{Type: opStartGuide, OtherField: "ポリウレタンフォーム"})
	if turn.reply.Question != "どの分野の配合ですか？" || len(turn.reply.Notices) != 1 || turn.reply.Notices[0] != "ポリウレタンフォームは準備中です。今は、コンクリートだけ試せます。" {
		t.Errorf("準備中: %+v", turn.reply)
	}
	// 引き継ぐ条件の養生・材齢がガイドの固定と違えば、注意を出す
	turn, _ = step(t, d, newChatState(), chatOp{Type: opStartGuide, ConductivityMax: fp(0.1), CuringID: intPtr(2), AgeDays: intPtr(7)})
	if len(turn.reply.Notices) != 1 || turn.reply.Notices[0] != "ガイドモードは、水中養生・4週の値で比べます。" {
		t.Errorf("条件の違い: %v", turn.reply.Notices)
	}
}

// ガイドの途中・完了後の検索（質問に答える）は、ガイドの状態を壊さず、続きに戻るボタンを付ける。
func TestGuideAnswersAndResumes(t *testing.T) {
	d := loadChatFixtureData(t)
	turn, state := step(t, d, newChatState(), chatOp{Type: opStartGuide})
	turn, state = step(t, d, state, chatOp{Type: opGuideField, Field: guideFieldConcrete})
	before := state
	answer, after := step(t, d, state, chatOp{Type: opLookupMaterial, MaterialIDs: []int{1}, Asked: askedPrice})
	if answer.reply.Kind != kindMaterialLookup || answer.reply.Divider != "ガイドの続きです。" || len(answer.reply.Actions) != 1 || answer.reply.Actions[0].Op.Type != opGuideResume {
		t.Fatalf("途中の回答: %+v", answer.reply)
	}
	if after.Mode != before.Mode || *after.Step != *before.Step || !jsonEqual(t, after.Design, before.Design) {
		t.Errorf("ガイドの進みが変わりました: %+v → %+v", before, after)
	}
	turn, _ = step(t, d, after, answer.reply.Actions[0].Op)
	if turn.reply.Question != "断熱性はどのくらい必要ですか？" {
		t.Errorf("続き: %q", turn.reply.Question)
	}
	// 検索の操作の「ガイドへ」の案内は、ガイドの途中には出さない
	search, _ := step(t, d, after, chatOp{Type: opSearchMixes, ConductivityMax: fp(0.1)})
	if hasAction(search, "この条件で配合を決める（ガイドモードへ）") || !hasAction(search, "ガイドの続き") {
		t.Errorf("案内: %+v", search.reply.Actions)
	}

	// 候補の途中: 続きは、直前に出した候補の選択肢と下のボタン
	_, state = step(t, d, newChatState(), chatOp{Type: opStartGuide, ConductivityMax: fp(0.2), NoStrength: true})
	resumed, _ := step(t, d, state, chatOp{Type: opGuideResume})
	if resumed.reply.Kind != kindGuideCandidates || resumed.reply.Headline != "候補の続きです。配合を選ぶか、直したいところを書いてください。" ||
		len(state.Candidates) == 0 || len(resumed.reply.Actions) < len(state.Candidates)+1 {
		t.Errorf("候補の続き: %+v", resumed.reply)
	}

	// 完了後: 直しの続きは、結果のあとのボタン
	_, state = step(t, d, newChatState(), chatOp{Type: opStartGuide, MixIDs: []int{2}, Quantity: &chatQuantity{Method: quantityVolume, Volume: fp(1)}})
	answer, after = step(t, d, state, chatOp{Type: opLookupMixes, MixIDs: []int{1}})
	if answer.reply.Divider != "直しの続きです。" || !after.Done || after.Design == nil || after.LastResult == nil {
		t.Errorf("完了後の回答: %+v %+v", answer.reply, after)
	}
	resumed, _ = step(t, d, after, answer.reply.Actions[0].Op)
	if !hasAction(resumed, "作る量を変える") || !hasAction(resumed, "別の配合を考える") {
		t.Errorf("直しの続き: %+v", resumed.reply.Actions)
	}
}

func jsonEqual(t *testing.T, a, b any) bool {
	t.Helper()
	return mustJSON(t, a) == mustJSON(t, b)
}

// 全部は満たせない条件は、ゆるめる条件を選べる。選ぶと、その条件で候補が出る。
func TestGuideRelaxation(t *testing.T) {
	d := loadChatFixtureData(t)
	turn, state := step(t, d, newChatState(), chatOp{Type: opStartGuide, ConductivityMax: fp(0.1), StrengthMin: fp(24)})
	if turn.reply.Kind != kindGuideQuestion || turn.reply.Question != "どれをゆるめますか？" || *state.Step != stepRelax {
		t.Fatalf("緩和: %+v", turn.reply)
	}
	summary := turn.reply.Blocks[0]
	if summary.Type != "summary" || summary.Title != "この条件を満たす配合は、今のデータにありません。" ||
		!strings.HasPrefix(summary.Text, "熱伝導率 0.1 以下と圧縮強度 24 以上は、両立しません。水中・材齢 28 日の値で調べました。") {
		t.Errorf("案内: %+v", summary)
	}
	last := turn.reply.Actions[len(turn.reply.Actions)-1]
	if last.Label != "条件を直す" || last.Op.Type != opGuideFix || len(turn.reply.Actions) < 2 {
		t.Fatalf("選択肢: %+v", turn.reply.Actions)
	}
	relaxed, state := step(t, d, state, turn.reply.Actions[0].Op)
	if relaxed.reply.Kind != kindGuideCandidates {
		t.Errorf("ゆるめた後: %+v", relaxed.reply)
	}
	// 条件を直す: 決めた内容の一覧から、直す項目を選ぶ
	fix, _ := step(t, d, state, chatOp{Type: opGuideFix})
	if fix.reply.Question != "どこを直しますか？" || len(fix.reply.Actions) < 3 || fix.reply.Actions[0].Label != "分野" || !strings.HasPrefix(fix.reply.Actions[0].Sub, "今は ") {
		t.Errorf("直す項目: %+v", fix.reply)
	}
}

// 候補は「ほかの候補を見る」で出し尽くすと、全部出したと答える。出した印は積み重なる。
func TestGuideMoreCandidates(t *testing.T) {
	d := loadChatFixtureData(t)
	turn, state := step(t, d, newChatState(), chatOp{Type: opStartGuide, ConductivityMax: fp(0.2), NoStrength: true})
	seen := len(state.ShownKeys)
	for i := 0; i < 20 && hasAction(turn, "ほかの候補を見る"); i++ {
		turn, state = step(t, d, state, actionNamed(t, turn, "ほかの候補を見る"))
		if turn.reply.Headline != "ほかの候補はこちらです。" && turn.reply.Headline != "条件に合う候補は、これで全部です。条件を直すと、別の候補が出ます。" {
			t.Fatalf("ほかの候補: %q", turn.reply.Headline)
		}
		if len(state.ShownKeys) < seen {
			t.Fatalf("出した印が減りました: %v", state.ShownKeys)
		}
		seen = len(state.ShownKeys)
	}
	if hasAction(turn, "ほかの候補を見る") {
		t.Error("出し尽くしても、ほかの候補のボタンが残っています")
	}
}

func TestValidateGuideOp(t *testing.T) {
	d := loadChatFixtureData(t)
	valid := []chatOp{
		{Type: opStartGuide},
		{Type: opStartGuide, MixIDs: []int{1}, ConductivityMax: fp(0.1), StrengthMin: fp(1), TypeID: intPtr(1)},
		{Type: opNewDesign, NoConductivity: true, StrengthMin: fp(24)},
		{Type: opStartGuide, Quantity: &chatQuantity{Method: quantitySpecimens, Count: fp(6)}, SparePct: fp(0), MixerL: fp(150)},
		{Type: opGuideApply, Quantity: &chatQuantity{Method: quantityArea, Area: fp(30)}},
		{Type: opGuideApply, Priority: "cost"},
		{Type: opGuideApply, More: true},
		{Type: opGuideApply, Ratio: fp(4.7), Nominal: intPtr(24), Beads: true},
		{Type: opGuideApply, OtherField: "ポリウレタンフォーム"},
		{Type: opGuideField, Field: "その他"},
		{Type: opGuidePick, PickKey: "m3"},
		{Type: opGuidePick, PickKey: "r4.7"},
		{Type: opGuideRank, Mode: "more"},
		{Type: opGuideRedo, Step: redoQuantity},
		{Type: opGuideFix},
		{Type: opGuideResume},
	}
	for _, op := range valid {
		if err := d.validateOp(op); err != nil {
			t.Errorf("%s: %v", mustJSON(t, op), err)
		}
	}
	invalid := map[string]chatOp{
		"何も指定しない apply":      {Type: opGuideApply},
		"ない配合":               {Type: opStartGuide, MixIDs: []int{99}},
		"配合が 2 つ":            {Type: opStartGuide, MixIDs: []int{1, 2}},
		"ない種類":               {Type: opGuideApply, TypeID: intPtr(9)},
		"ない材齢":               {Type: opStartGuide, AgeDays: intPtr(14)},
		"0 の熱伝導率":            {Type: opGuideApply, ConductivityMax: fp(0)},
		"条件と不要":              {Type: opGuideApply, ConductivityMax: fp(0.1), NoConductivity: true},
		"強度が大きすぎる":           {Type: opGuideApply, StrengthMin: fp(1001)},
		"割増が負":               {Type: opGuideApply, SparePct: fp(-1)},
		"割増が大きすぎる":           {Type: opGuideApply, SparePct: fp(101)},
		"ミキサーが 0":            {Type: opGuideApply, MixerL: fp(0)},
		"量の method がない":      {Type: opGuideApply, Quantity: &chatQuantity{}},
		"体積に面積":              {Type: opGuideApply, Quantity: &chatQuantity{Method: quantityVolume, Volume: fp(1), Area: fp(1)}},
		"体積が負":               {Type: opGuideApply, Quantity: &chatQuantity{Method: quantityVolume, Volume: fp(-1)}},
		"面積も厚さもない":           {Type: opGuideApply, Quantity: &chatQuantity{Method: quantityArea}},
		"供試体が小数":             {Type: opGuideApply, Quantity: &chatQuantity{Method: quantitySpecimens, Count: fp(1.5)}},
		"供試体の数がない":           {Type: opGuideApply, Quantity: &chatQuantity{Method: quantitySpecimens}},
		"P:C が 0":            {Type: opGuideApply, Ratio: fp(0)},
		"呼び強度が 0":            {Type: opGuideApply, Nominal: intPtr(0)},
		"知らない優先":             {Type: opGuideApply, Priority: "color"},
		"知らない分野":             {Type: opGuideApply, OtherField: "木材"},
		"知らない分野の選択":          {Type: opGuideField, Field: "木材"},
		"分野の選択に条件":           {Type: opGuideField, Field: guideFieldConcrete, StrengthMin: fp(1)},
		"配合の印がない":            {Type: opGuidePick},
		"配合の印の番号が 0":         {Type: opGuidePick, PickKey: "m0"},
		"印の形":                {Type: opGuidePick, PickKey: "x1"},
		"印の数":                {Type: opGuidePick, PickKey: "r04.7"},
		"P:C が範囲外":           {Type: opGuidePick, PickKey: "r1000"},
		"知らない並べ方":            {Type: opGuideRank, Mode: "color"},
		"並べ方がない":             {Type: opGuideRank},
		"知らない直す項目":           {Type: opGuideRedo, Step: "color"},
		"直す項目に分野の選択":         {Type: opGuideRedo, Step: redoQuantity, Field: "x"},
		"fix に何か":            {Type: opGuideFix, Mode: "more"},
		"resume に何か":         {Type: opGuideResume, StrengthMin: fp(1)},
		"検索の項目を apply に付ける":  {Type: opGuideApply, StrengthMin: fp(1), ConductivityMin: fp(1)},
		"asked を apply に付ける": {Type: opGuideApply, StrengthMin: fp(1), Asked: askedCost},
	}
	for name, op := range invalid {
		if err := d.validateOp(op); !errors.Is(err, errChatOp) {
			t.Errorf("%s: 通りました (%v)", name, err)
		}
	}
}

func TestParseGuideState(t *testing.T) {
	d := loadChatFixtureData(t)
	design := `{"field":"コンクリート","type_id":null,"conductivity":{"answered":true,"value":0.1},"strength":{"answered":false,"value":null},` +
		`"pick":{"mix_id":2},"quantity":{"method":"volume","volume":1},"spare_pct":5,"mixer_l":150,"wants_cost":false}`
	good := `{"mode":"guide","done":false,"step":"quantity","design":` + design + `,"recent_mix_ids":[],"shown_keys":["m1","r4.7"],"candidates":["m1"],"last_result":null}`
	state, err := d.parseState(json.RawMessage(good))
	if err != nil || state.Design == nil || state.Design.Conductivity.Value == nil || *state.Design.Pick.MixID != 2 || *state.Step != stepQuantity {
		t.Fatalf("正しい状態: %+v %v", state, err)
	}
	bad := map[string]string{
		"設計なしのガイド":   `{"mode":"guide","design":null}`,
		"設計なしの完了":    `{"mode":"search","done":true}`,
		"設計なしの項目":    `{"mode":"search","step":"quantity"}`,
		"知らない項目":     `{"mode":"guide","step":"color","design":` + design + `}`,
		"知らないモード":    `{"mode":"sim","design":` + design + `}`,
		"知らない分野":     `{"mode":"guide","design":` + strings.Replace(design, "コンクリート", "木材", 1) + `}`,
		"ない種類":       `{"mode":"guide","design":` + strings.Replace(design, `"type_id":null`, `"type_id":9`, 1) + `}`,
		"未回答に値":      `{"mode":"guide","design":` + strings.Replace(design, `"strength":{"answered":false,"value":null}`, `"strength":{"answered":false,"value":3}`, 1) + `}`,
		"負の目標":       `{"mode":"guide","design":` + strings.Replace(design, `"value":0.1`, `"value":-1`, 1) + `}`,
		"選んだ配合の番号":   `{"mode":"guide","design":` + strings.Replace(design, `"mix_id":2`, `"mix_id":0`, 1) + `}`,
		"配合と P:C":    `{"mode":"guide","design":` + strings.Replace(design, `"mix_id":2`, `"mix_id":2,"ratio":4.7`, 1) + `}`,
		"量の形":        `{"mode":"guide","design":` + strings.Replace(design, `"volume":1`, `"volume":-1`, 1) + `}`,
		"割増が大きすぎる":   `{"mode":"guide","design":` + strings.Replace(design, `"spare_pct":5`, `"spare_pct":1000`, 1) + `}`,
		"ミキサーが 0":    `{"mode":"guide","design":` + strings.Replace(design, `"mixer_l":150`, `"mixer_l":0`, 1) + `}`,
		"設計の未知の項目":   `{"mode":"guide","design":` + strings.Replace(design, `"wants_cost":false`, `"wants_cost":false,"admin":true`, 1) + `}`,
		"直前の結果に配合なし": `{"mode":"search","done":true,"design":` + design + `,"last_result":` + strings.Replace(design, `"pick":{"mix_id":2}`, `"pick":null`, 1) + `}`,
		"候補の印":       `{"mode":"guide","design":` + design + `,"candidates":["x1"]}`,
	}
	for name, raw := range bad {
		if _, err := d.parseState(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: 通りました", name)
		}
	}
	// 直前の結果は、配合と量がそろっていれば通る
	done := `{"mode":"search","done":true,"step":"result","design":` + design + `,"last_result":` + design + `}`
	if _, err := d.parseState(json.RawMessage(done)); err != nil {
		t.Errorf("完了: %v", err)
	}
}

// 同額の荷姿は、使う分の金額が安いほう、それも同じなら先のもの（kg 単価の安い順）。
func TestPurchaseTies(t *testing.T) {
	price := func(id int, amount float64, unit string, yen int, perKg float64) MaterialPackage {
		return MaterialPackage{ID: id, PackageType: "袋", ContentAmount: amount, ContentUnit: unit, PriceYen: yen, PriceDate: "2026-01-01", YenPerKg: fp(perKg)}
	}
	material := func(packs ...MaterialPackage) *Material {
		return &Material{ID: 1, Name: "試験", BulkDensityKgPerL: fp(1), Packages: packs}
	}
	// 25 kg 袋 2 つ（どちらも 1 袋 500 円）と、10 kg 袋（1 袋 300 円）。20 kg は、500 円・500 円・600 円で、同額は先のもの
	m := material(price(1, 25, "kg", 500, 20), price(2, 25, "kg", 500, 20), price(3, 10, "kg", 300, 30))
	p := purchaseOf(m, 20)
	if p == nil || p.pack.ID != 1 || p.count != 1 || p.yen != 500 {
		t.Errorf("同額: %+v", p)
	}
	// 40 kg: 25 kg 袋 2 袋は 1000 円。10 kg 袋（1 袋 190 円）4 袋は 760 円で安い
	m = material(price(1, 25, "kg", 500, 20), price(3, 10, "kg", 190, 19))
	if p := purchaseOf(m, 40); p == nil || p.pack.ID != 3 || p.count != 4 || p.yen != 760 {
		t.Errorf("安い荷姿: %+v", p)
	}
	// 同額（25 kg 袋 2 袋 = 1000 円と、50 kg 袋 1 袋 = 1000 円）は、使う分の金額が安いほう（量がぴったりに近い袋は同じ → 先のもの）
	m = material(price(1, 25, "kg", 500, 20), price(2, 50, "kg", 1000, 20))
	if p := purchaseOf(m, 50); p == nil || p.pack.ID != 1 || p.count != 2 {
		t.Errorf("同額で先のもの: %+v", p)
	}
	// 許容（1e-9）の内側は、足りているとみなす（25.00000000001 kg は 1 袋）
	if p := purchaseOf(material(price(1, 25, "kg", 500, 20)), 25+1e-11); p == nil || p.count != 1 {
		t.Errorf("許容: %+v", p)
	}
	// L・m³・t の荷姿は、単位容積質量で直す。直せなければ選ばない
	if p := purchaseOf(material(price(1, 100, "L", 2500, 25)), 150); p == nil || p.count != 2 {
		t.Errorf("L: %+v", p)
	}
	noBulk := &Material{ID: 2, Packages: []MaterialPackage{price(1, 100, "L", 2500, 25)}}
	if p := purchaseOf(noBulk, 150); p != nil {
		t.Errorf("単位容積質量がない: %+v", p)
	}
}

// 結果は、数値のない配合・範囲外の P:C を、選び直しに戻す。
func TestGuidePickWithoutValues(t *testing.T) {
	d := loadChatFixtureData(t)
	turn, state := step(t, d, newChatState(), chatOp{Type: opStartGuide, Ratio: fp(7), Quantity: &chatQuantity{Method: quantityVolume, Volume: fp(1)}})
	if len(turn.reply.Notices) != 1 || turn.reply.Notices[0] != "指定の配合は、この養生と材齢の値がないか、計算できる範囲（4.5:1〜6:1）の外で、登録もありません。" {
		t.Errorf("範囲外: %v", turn.reply.Notices)
	}
	if state.Design.Pick != nil || turn.reply.Kind != kindGuideQuestion {
		t.Errorf("選び直し: %+v", turn.reply.Kind)
	}
	turn, _ = step(t, d, newChatState(), chatOp{Type: opStartGuide, Nominal: intPtr(99)})
	if len(turn.reply.Notices) == 0 || turn.reply.Notices[0] != "呼び強度 99 は、まだ登録がありません。" {
		t.Errorf("未登録: %v", turn.reply.Notices)
	}
}

// ボタンの操作は、ログインも回数も要らない。応答に、決めた内容（trail）が付く。
func TestGuideOpsOverHTTP(t *testing.T) {
	env := newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "clarify"})), 20, 100)
	r := env.post(t, "", opTurn(map[string]any{"type": "start_guide", "conductivity_max": 0.1}))
	if r.Code != http.StatusOK {
		t.Fatalf("status = %d %s", r.Code, r.Body)
	}
	response := decodeChat(t, r)
	if response.Reply.Kind != kindGuideCandidates || response.Quota != nil || response.State.Design == nil || len(response.Trail) == 0 {
		t.Fatalf("応答: %+v", response)
	}
	if env.interpreter.calls() != 0 {
		t.Error("ボタンの操作が AI を呼びました")
	}
	// 返った状態と、選択肢の op を、そのまま送り返す
	var pick chatOp
	for _, a := range response.Reply.Actions {
		if a.Group == groupChoice {
			pick = a.Op
			break
		}
	}
	body := map[string]any{"v": 1, "input": map[string]any{"type": "op", "op": pick}, "state": response.State}
	r = env.post(t, "", body)
	if r.Code != http.StatusOK {
		t.Fatalf("status = %d %s", r.Code, r.Body)
	}
	if next := decodeChat(t, r); next.Reply.Question != "どのくらい作りますか？" {
		t.Errorf("次: %+v", next.Reply)
	}
	// 形が違う操作・状態は 400
	for name, bad := range map[string]map[string]any{
		"知らない項目":   {"v": 1, "input": map[string]any{"type": "op", "op": map[string]any{"type": "guide_apply", "admin": true}}},
		"空の apply": {"v": 1, "input": map[string]any{"type": "op", "op": map[string]any{"type": "guide_apply"}}},
		"状態が変":     {"v": 1, "input": map[string]any{"type": "op", "op": map[string]any{"type": "guide_resume"}}, "state": map[string]any{"mode": "guide", "design": nil}},
	} {
		if r := env.post(t, "", bad); r.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d", name, r.Code)
		}
	}
}

// 完了した設計は残し、別の分野は新しい会話で始める。
func TestGuideNewDesignForOtherField(t *testing.T) {
	d := loadChatFixtureData(t)
	_, state := step(t, d, newChatState(), chatOp{Type: opStartGuide, MixIDs: []int{2}, Quantity: &chatQuantity{Method: quantityVolume, Volume: fp(1)}})
	if !state.Done {
		t.Fatal("結果まで進みませんでした")
	}
	turn, kept := step(t, d, state, chatOp{Type: opGuideApply, OtherField: "ポリウレタンフォーム"})
	if turn.reply.Kind != kindGuideNotice || !hasAction(turn, "新しい会話で始める") || !hasAction(turn, "このまま会話する") || !kept.Done || kept.LastResult == nil {
		t.Fatalf("案内: %+v %+v", turn.reply, kept)
	}
	offer := turn
	start := actionNamed(t, turn, "新しい会話で始める")
	if start.Type != opNewDesign || start.OtherField != "ポリウレタンフォーム" {
		t.Errorf("op: %+v", start)
	}
	turn, fresh := step(t, d, kept, start)
	if turn.reply.Question != "どの分野の配合ですか？" || len(turn.reply.Notices) != 1 || fresh.Done || fresh.LastResult != nil {
		t.Errorf("新しい設計: %+v %+v", turn.reply, fresh)
	}
	// このまま会話する: 結果のあとのボタンに戻る
	turn, _ = step(t, d, kept, actionNamed(t, offer, "このまま会話する"))
	if turn.reply.Headline != "このまま続けます。結果について聞くか、直したいところを書いてください。" || !hasAction(turn, "作る量を変える") {
		t.Errorf("このまま: %+v", turn.reply)
	}
}

// 結果のあとに「この配合でよいですか？」を聞き、OK なら A3 横のレポートを出す（金額・1 m³ の配合・質量の内訳・物性と目標・強度の図）。
func TestGuideReport(t *testing.T) {
	d := loadChatFixtureData(t)
	turn, state := step(t, d, newChatState(), chatOp{Type: opStartGuide, Ratio: fp(4.8), Quantity: &chatQuantity{Method: quantityVolume, Volume: fp(1)}})
	if turn.reply.Kind != kindGuideResult || turn.reply.Question != reportQuestion {
		t.Fatalf("結果と確認の質問: %s %q", turn.reply.Kind, turn.reply.Question)
	}
	var labels []string
	for _, a := range turn.reply.Actions {
		if a.Group == groupChoice {
			labels = append(labels, a.Label)
		}
	}
	if !slices.Equal(labels, []string{"OK", "条件を変える"}) {
		t.Fatalf("確認の選択肢: %v", labels)
	}
	// 結果の回答には、比の行・注記の文・物性の文はない（材料名の下の補足と、目標つきの表にした）
	for _, id := range []string{"weigh_facts", "weigh_notes"} {
		if hasSection(turn.reply.Blocks, id) {
			t.Errorf("結果に %s は要りません", id)
		}
	}

	turn, state = step(t, d, state, actionNamed(t, turn, "OK"))
	if turn.reply.Kind != kindGuideReport || turn.reply.Headline != "シミュレーションレポート" || !state.Done || *state.Step != stepResult {
		t.Fatalf("レポート: %s %+v", turn.reply.Kind, state)
	}
	// レポートのあとに、ガイドモードの終わりの区切りが付く
	if turn.reply.Divider != "シミュレーションが完了しました。ガイドモードを終了します。" {
		t.Errorf("レポートの区切り: %q", turn.reply.Divider)
	}
	// シートの前に、会話の返事として一言が付く
	if len(turn.reply.Notices) != 1 || !strings.Contains(turn.reply.Notices[0], "PDF で保存") {
		t.Errorf("レポートの前の一言: %v", turn.reply.Notices)
	}
	// 題には主語（種類と配合）が入る
	if !regexp.MustCompile(`^断熱コンクリート（P:C=[\d.]+:1）を [\d.]+ m³ 練る$`).MatchString(turn.reply.Detail) {
		t.Errorf("レポートの題: %q", turn.reply.Detail)
	}
	var ids []string
	for _, b := range turn.reply.Blocks {
		ids = append(ids, b.ID)
	}
	if !slices.Equal(ids, []string{"report_info", "weigh", "recipe", "composition", "properties", "conductivity", "strength", "report_note"}) {
		t.Fatalf("レポートの並び: %v", ids)
	}
	// 紙の上の情報欄: 配合・練る量・作る量・作成日・目標
	var terms []string
	for _, item := range turn.reply.Blocks[0].Items {
		terms = append(terms, item.Term)
		if item.Text == "" {
			t.Errorf("情報欄の %s が空です", item.Term)
		}
	}
	if !slices.Equal(terms, []string{"配合", "練る量", "作る量", "作成日", "目標"}) {
		t.Errorf("情報欄の項目: %v", terms)
	}
	// 断熱性の図: 登録の配合の点と、選んだ配合（P:C=4.8:1。2 配合の間）の印、目標の線
	conductivity := turn.reply.Blocks[5].Children[0]
	if conductivity.Type != "conductivity_chart" || conductivity.Conductivity == nil {
		t.Fatalf("断熱性の図: %+v", conductivity)
	}
	chart := conductivity.Conductivity
	selected := 0
	for i, p := range chart.Points {
		if p.Selected {
			selected++
			if p.Name != "P:C=4.8:1" {
				t.Errorf("選んだ配合の点: %+v", p)
			}
		}
		if p.XT == "" || p.YT == "" || (i > 0 && p.X < chart.Points[i-1].X) {
			t.Errorf("点の文字と並び（絶乾比重の小さい順）: %+v", chart.Points)
		}
	}
	if selected != 1 || len(chart.Points) < 3 || chart.Limit != nil || chart.XTitle != "絶乾比重（−）" || !strings.HasPrefix(chart.YTitle, "熱伝導率 ") {
		t.Errorf("断熱性の図の値: 選んだ点 %d・%+v", selected, chart)
	}
	weigh := turn.reply.Blocks[1].Children[0]
	last := weigh.Columns[len(weigh.Columns)-1]
	if last.Key != "yen" || weigh.Rows[len(weigh.Rows)-1][0].T != "合計" {
		t.Errorf("金額の列と合計の行: %+v", weigh.Columns)
	}
	var share float64
	for _, row := range turn.reply.Blocks[3].Rows {
		share += *row[2].V
	}
	if math.Abs(share-100) > 1e-9 {
		t.Errorf("質量の内訳の割合の合計: %v", share)
	}
	if len(turn.reply.Premise) == 0 || !strings.Contains(turn.reply.Blocks[7].Text, "架空") {
		t.Errorf("前提条件と注記: %v %q", turn.reply.Premise, turn.reply.Blocks[7].Text)
	}

	// 結果を出す前は、いまの質問に戻る。操作は、ほかの項目を持たない
	early, err := d.execute(newChatState(), chatOp{Type: opGuideReport})
	if err != nil || early.reply.Kind != kindGuideQuestion {
		t.Errorf("結果の前のレポート: %v %+v", err, early.reply.Kind)
	}
	if err := d.validateOp(chatOp{Type: opGuideReport, Ratio: fp(1)}); err == nil {
		t.Error("項目つきの guide_report は受け付けません")
	}
}

// 画面から登録した配合が、2 配合の間と同じ比でも、候補に同じ比が 2 つ出ない。違う骨材の配合を、真珠岩の比と取り違えない。
func TestGuideWithRegisteredMixes(t *testing.T) {
	// add は、サンプルの配合 from の写しを、P:C が ratio の配合として足す（名前は、比と関係なくてよい）
	add := func(st *fixtureStore, from int, ratio, bulk float64, name string, measured bool) {
		mix := st.mixes[from-1]
		mix.ID, mix.Name, mix.BaseMixID = len(st.mixes)+1, name, nil
		mix.Materials = slices.Clone(mix.Materials)
		for i := range mix.Materials {
			if m := &mix.Materials[i]; isLightweight(&st.materials[m.MaterialID-1]) {
				m.Ratio = float64(ratio*100*cementLitresPerKg) * bulk
			}
		}
		specimen := Specimen{ID: 1000 + mix.ID, CuringConditionID: chatCuringWaterID, SpecimenNo: 1}
		mix.Batches = []Batch{{ID: 1000 + mix.ID, BatchNo: 1, MixedOn: "2026-11-20", FreshVolumeL: fp(40), AbsorbedWaterKg: fp(1), Specimens: []Specimen{specimen}}}
		st.mixes = append(st.mixes, mix)
		if !measured {
			return
		}
		for method, value := range map[int]float64{1: 1.7, 2: 0.099, 3: 0.48} {
			row := TestResult{ID: 1000 + len(st.results), SpecimenID: specimen.ID, TestMethodID: method, AgeDays: 28, MoistureState: "絶乾", Value: value}
			if method == 2 {
				row.TestTemperatureC = fp(23)
			}
			st.results = append(st.results, row)
		}
	}
	build := func(change func(*fixtureStore)) *chatData {
		t.Helper()
		st := newFixtureStore(t)
		change(st)
		d, err := newChatData(st.reference, st.materials, st.mixes, st.results)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	keys := func(d *chatData) []string {
		return planKeys(d.guideAllPlans(d.defaultCondition(), intPtr(guideTypeID)))
	}
	resolve := func(d *chatData, ratio float64) string {
		if plan := d.guideResolve(guidePick{Ratio: fp(ratio)}, d.defaultCondition()); plan != nil {
			return plan.key()
		}
		return ""
	}
	seed := build(func(*fixtureStore) {})
	for _, c := range []struct {
		name        string
		change      func(*fixtureStore)
		added, gone string // 登録で増える候補と、出なくなる候補
		picked      string // P:C=5:1 の配合
	}{
		{"真珠岩", func(st *fixtureStore) { add(st, 1, 5, 0.11, "試し練り", true) }, "m8", "r5", "m8"},
		{"黒曜石", func(st *fixtureStore) { add(st, 3, 5, 0.18, "パーライトコンクリート（P:C=5:1）", true) }, "m8", "", "r5"},
		{"4週の値がない真珠岩", func(st *fixtureStore) { add(st, 1, 5, 0.11, "パーライトコンクリート（P:C=5:1）", false) }, "", "", "r5"},
	} {
		d := build(c.change)
		var want []string
		for _, key := range keys(seed) {
			if key != c.gone {
				want = append(want, key)
			}
			// 登録の配合は、サンプルの断熱コンクリート（m1〜m4）の後に並ぶ
			if key == "m4" && c.added != "" {
				want = append(want, c.added)
			}
		}
		if got := keys(d); !slices.Equal(got, want) {
			t.Errorf("%s: 候補 = %v, want %v", c.name, got, want)
		}
		if got := resolve(d, 5); got != c.picked {
			t.Errorf("%s: P:C=5:1 = %q, want %q", c.name, got, c.picked)
		}
		// ほかの比は変わらない（端は登録の配合、3:1 は範囲の外の黒曜石、ビーズの 4.5:1 とは取り違えない）
		for ratio, key := range map[float64]string{4.5: "m2", 6: "m1", 3: "m3", 5.1: "r5.1", 5.05: "r5.05", 7: ""} {
			if got := resolve(d, ratio); got != key || resolve(seed, ratio) != key {
				t.Errorf("%s: P:C=%v:1 = %q（登録の前は %q）, want %q", c.name, ratio, got, resolve(seed, ratio), key)
			}
		}
	}
}
