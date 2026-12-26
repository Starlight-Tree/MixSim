package main

// 正解データ（JS の出力）にない部分の確認: 操作の検査、向き・並び順、値のない配合、同点、状態、数値の書き方の端。

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func fp(v float64) *float64 { return &v }

func TestValidateOp(t *testing.T) {
	d := loadChatFixtureData(t)
	valid := []chatOp{
		{Type: opLookupMixes, MixIDs: []int{1}},
		{Type: opLookupMixes, MixIDs: []int{1, 2, 3, 4}, CuringID: intPtr(2), AgeDays: intPtr(7), Asked: askedMaterials},
		{Type: opLookupMixes, MixIDs: []int{1}, CuringID: intPtr(3)}, // 測定結果のない養生は「値がありません」の回答になる
		{Type: opSearchMixes, StrengthMin: fp(1)},
		{Type: opSearchMixes, ConductivityMin: fp(0.1), StrengthMax: fp(30), TypeID: intPtr(1), SortBy: "cost", Order: "desc"},
		{Type: opLookupMaterial, MaterialIDs: []int{1, 2}, Asked: askedPrice},
	}
	for _, op := range valid {
		if err := d.validateOp(op); err != nil {
			t.Errorf("%s: %v", mustJSON(t, op), err)
		}
	}
	invalid := map[string]chatOp{
		"知らない操作":      {Type: "drop_table"},
		"空":           {},
		"配合なし":        {Type: opLookupMixes},
		"配合が 5 つ":     {Type: opLookupMixes, MixIDs: []int{1, 2, 3, 4, 5}},
		"ない配合":        {Type: opLookupMixes, MixIDs: []int{99}},
		"配合の重なり":      {Type: opLookupMixes, MixIDs: []int{1, 1}},
		"ない養生":        {Type: opLookupMixes, MixIDs: []int{1}, CuringID: intPtr(9)},
		"ない材齢":        {Type: opLookupMixes, MixIDs: []int{1}, AgeDays: intPtr(14)},
		"配合に材料":       {Type: opLookupMixes, MixIDs: []int{1}, MaterialIDs: []int{1}},
		"配合に条件":       {Type: opLookupMixes, MixIDs: []int{1}, StrengthMin: fp(1)},
		"配合に price":   {Type: opLookupMixes, MixIDs: []int{1}, Asked: askedPrice},
		"条件なしの絞り込み":   {Type: opSearchMixes},
		"絞り込みに配合":     {Type: opSearchMixes, StrengthMin: fp(1), MixIDs: []int{1}},
		"絞り込みに asked": {Type: opSearchMixes, StrengthMin: fp(1), Asked: askedCost},
		"ない種類":        {Type: opSearchMixes, StrengthMin: fp(1), TypeID: intPtr(9)},
		"0 の条件":       {Type: opSearchMixes, StrengthMin: fp(0)},
		"負の条件":        {Type: opSearchMixes, ConductivityMax: fp(-1)},
		"大きすぎる条件":     {Type: opSearchMixes, StrengthMin: fp(1001)},
		"知らない並び":      {Type: opSearchMixes, StrengthMin: fp(1), SortBy: "color"},
		"並びなしの向き":     {Type: opSearchMixes, StrengthMin: fp(1), Order: "asc"},
		"材料なし":        {Type: opLookupMaterial},
		"材料が 7 つ":     {Type: opLookupMaterial, MaterialIDs: []int{1, 2, 3, 4, 5, 6, 7}},
		"材料に養生":       {Type: opLookupMaterial, MaterialIDs: []int{1}, CuringID: intPtr(1)},
		"材料に条件":       {Type: opLookupMaterial, MaterialIDs: []int{1}, StrengthMin: fp(1)},
		"材料に cost":    {Type: opLookupMaterial, MaterialIDs: []int{1}, Asked: askedCost},
	}
	for name, op := range invalid {
		if err := d.validateOp(op); !errors.Is(err, errChatOp) {
			t.Errorf("%s: 通りました (%v)", name, err)
		}
	}
	// ガイドの操作（ボタン専用）は guide_test.go で確かめる。検索の操作に、ガイドの項目は付けられない
	for _, op := range []chatOp{
		{Type: opSearchMixes, StrengthMin: fp(1), NoStrength: true},
		{Type: opLookupMixes, MixIDs: []int{1}, Step: "quantity"},
		{Type: opLookupMaterial, MaterialIDs: []int{1}, PickKey: "m1"},
	} {
		if err := d.validateOp(op); !errors.Is(err, errChatOp) {
			t.Errorf("%s: 通りました (%v)", mustJSON(t, op), err)
		}
	}
	for _, op := range []chatOp{{Type: opStartGuide}, {Type: opStartGuide, MixIDs: []int{1}}} {
		if err := d.validateOp(op); err != nil {
			t.Errorf("start_guide: %v", err)
		}
	}
}

func TestSearchLimitsAndSort(t *testing.T) {
	d := loadChatFixtureData(t)
	idsOf := func(op chatOp) []int {
		t.Helper()
		turn, err := d.execute(newChatState(), op)
		if err != nil {
			t.Fatal(err)
		}
		return turn.state.RecentMixIDs
	}
	// 下限と上限（強度 24 以上 50 以下 = 呼び強度 24・30。水中 28 日）
	if got := idsOf(chatOp{Type: opSearchMixes, StrengthMin: fp(24), StrengthMax: fp(50)}); !slices.Equal(got, []int{5, 6}) {
		t.Errorf("強度 24〜50: %v", got)
	}
	// 熱伝導率の下限: 0.1 以上 0.2 以下 = P:C=4.5:1・3:1
	if got := idsOf(chatOp{Type: opSearchMixes, ConductivityMin: fp(0.1), ConductivityMax: fp(0.2)}); !slices.Equal(got, []int{2, 3}) {
		t.Errorf("熱伝導率 0.1〜0.2: %v", got)
	}
	// 種類の絞り込み
	if got := idsOf(chatOp{Type: opSearchMixes, StrengthMin: fp(1), TypeID: intPtr(2)}); !slices.Equal(got, []int{5, 6}) {
		t.Errorf("普通コンクリート: %v", got)
	}
	// 並び: 材料費の安い順（断熱 4 件）・強度の高い順
	cheap := idsOf(chatOp{Type: opSearchMixes, ConductivityMax: fp(0.2), SortBy: "cost", Order: "asc"})
	if !slices.Equal(cheap, []int{4, 1, 2, 3}) {
		t.Errorf("材料費の安い順: %v", cheap)
	}
	strong := idsOf(chatOp{Type: opSearchMixes, ConductivityMax: fp(0.2), SortBy: "strength", Order: "desc"})
	// ビーズ（配合 4）の圧縮強度は 0.8 で、6:1（配合 1。1.0）より低い（seed の dac8603）
	if !slices.Equal(strong, []int{3, 2, 1, 4}) {
		t.Errorf("強度の高い順: %v", strong)
	}
	turn, err := d.execute(newChatState(), chatOp{Type: opSearchMixes, ConductivityMax: fp(0.2), SortBy: "cost", Order: "asc"})
	if err != nil || !strings.Contains(turn.reply.Detail, "材料費の安い順に並べています。") {
		t.Errorf("並びの説明: %q %v", turn.reply.Detail, err)
	}
	// 並びを指定しなければ、登録の順（配合の id の順）
	if got := idsOf(chatOp{Type: opSearchMixes, ConductivityMax: fp(0.2)}); !slices.Equal(got, []int{1, 2, 3, 4}) {
		t.Errorf("登録の順: %v", got)
	}
}

func TestSortPlansKeepsTies(t *testing.T) {
	cost := func(id int, v float64) *chatPlan { return &chatPlan{mix: &Mix{ID: id}, cost: v, strength: fp(v)} }
	order := func(plans []*chatPlan) []int {
		ids := make([]int, len(plans))
		for i, p := range plans {
			ids[i] = p.mix.ID
		}
		return ids
	}
	for _, descending := range []bool{false, true} {
		plans := []*chatPlan{cost(1, 5), cost(2, 3), cost(3, 5), cost(4, 3), cost(5, 5)}
		sortPlans(plans, "cost", descending)
		want := []int{2, 4, 1, 3, 5}
		if descending {
			want = []int{1, 3, 5, 2, 4}
		}
		// 同点は、元の順（先のものが前）。昇順でも降順でも
		if !slices.Equal(order(plans), want) {
			t.Errorf("降順=%v: %v、期待 %v", descending, order(plans), want)
		}
	}
	// 値のない配合は、昇順でも降順でも最後
	missing := &chatPlan{mix: &Mix{ID: 9}}
	for _, descending := range []bool{false, true} {
		plans := []*chatPlan{missing, cost(1, 2), cost(2, 7)}
		sortPlans(plans, "strength", descending)
		if plans[2] != missing {
			t.Errorf("降順=%v: 値のない配合が最後ではありません", descending)
		}
	}
	// いちばん良い配合の同点は、先のもの
	plans := []*chatPlan{cost(1, 4), cost(2, 2), cost(3, 2)}
	if best := bestPlan(plans, func(p *chatPlan) *float64 { return &p.cost }); best.mix.ID != 2 {
		t.Errorf("同点: %d", best.mix.ID)
	}
	if best := bestPlan([]*chatPlan{{mix: &Mix{ID: 1}}}, func(p *chatPlan) *float64 { return p.conductivity }); best != nil {
		t.Error("値のない配合を選びました")
	}
}

// 測定値のない指標（サンプルデータにはない組）: 「—」と出し、条件があれば満たさないことにする。
func TestMissingMeasurement(t *testing.T) {
	st := newFixtureStore(t)
	// P:C=6:1（水中・28 日）の熱伝導率の測定を消す
	specimens := map[int]bool{}
	for _, b := range st.mixes[0].Batches {
		for _, s := range b.Specimens {
			if s.CuringConditionID == chatCuringWaterID {
				specimens[s.ID] = true
			}
		}
	}
	var kept []TestResult
	for _, r := range st.results {
		if r.TestMethodID == 2 && r.AgeDays == 28 && specimens[r.SpecimenID] {
			continue
		}
		kept = append(kept, r)
	}
	d, err := newChatData(st.reference, st.materials, st.mixes, kept)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := d.execute(newChatState(), chatOp{Type: opLookupMixes, MixIDs: []int{1, 2}})
	if err != nil {
		t.Fatal(err)
	}
	rows := turn.reply.Blocks[0].Rows
	if rows[1][1].T != "—" || rows[1][1].V != nil || rows[1][2].T != "0.110" {
		t.Errorf("熱伝導率の行: %+v", rows[1])
	}
	// 値のない配合が「いちばん低い」にならない
	if !strings.Contains(turn.reply.Detail, "熱伝導率がいちばん低いのは P:C=4.5:1 です") {
		t.Errorf("説明: %q", turn.reply.Detail)
	}
	if turn.reply.Headline != "P:C=6:1、P:C=4.5:1 を比べました。" {
		t.Errorf("結論: %q", turn.reply.Headline)
	}
	turn, err = d.execute(newChatState(), chatOp{Type: opSearchMixes, ConductivityMax: fp(0.2), TypeID: intPtr(1)})
	if err != nil {
		t.Fatal(err)
	}
	if got := turn.state.RecentMixIDs; !slices.Equal(got, []int{2, 3, 4}) {
		t.Errorf("熱伝導率の値のない配合を通しました: %v", got)
	}
	turn, _ = d.execute(newChatState(), chatOp{Type: opSearchMixes, StrengthMin: fp(1), TypeID: intPtr(1)})
	if got := turn.reply.Blocks[0].Rows[0]; got[2].T != "—" {
		t.Errorf("一覧の熱伝導率: %+v", got)
	}
}

// 測定のない養生・材齢の指定は、「値がありません」と答え、直前の配合は答えた配合のまま。
func TestLookupWithoutValues(t *testing.T) {
	d := loadChatFixtureData(t)
	turn, err := d.execute(newChatState(), chatOp{Type: opLookupMixes, MixIDs: []int{1, 5}, CuringID: intPtr(3)})
	if err != nil {
		t.Fatal(err)
	}
	if turn.reply.Headline != "P:C=6:1、呼び強度 24 には、水中→気中・材齢 28 日の値がありません。" || len(turn.reply.Blocks) != 0 {
		t.Errorf("%q %d", turn.reply.Headline, len(turn.reply.Blocks))
	}
}

func TestParseState(t *testing.T) {
	d := loadChatFixtureData(t)
	if state, err := d.parseState(nil); err != nil || state.Mode != modeSearch || len(state.RecentMixIDs) != 0 {
		t.Errorf("空: %+v %v", state, err)
	}
	if _, err := d.parseState(json.RawMessage("null")); err != nil {
		t.Errorf("null: %v", err)
	}
	good := `{"mode":"search","done":false,"step":null,"design":null,"recent_mix_ids":[2,1],"shown_keys":["m1","r5.2"],"last_result":null}`
	state, err := d.parseState(json.RawMessage(good))
	if err != nil || !slices.Equal(state.RecentMixIDs, []int{2, 1}) || len(state.ShownKeys) != 2 {
		t.Errorf("正しい状態: %+v %v", state, err)
	}
	long := `"` + strings.Repeat("a", 33) + `"`
	many := "[" + strings.TrimSuffix(strings.Repeat(`"a",`, 65), ",") + "]"
	bad := map[string]string{
		"ガイドのモード":     `{"mode":"guide"}`,
		"設計の中身":       `{"mode":"search","design":{"field":"concrete"}}`,
		"直前の結果":       `{"mode":"search","last_result":{"x":1}}`,
		"配合の番号が 0":    `{"mode":"search","recent_mix_ids":[0]}`,
		"配合の重なり":      `{"mode":"search","recent_mix_ids":[1,1]}`,
		"配合が多すぎる":     `{"mode":"search","recent_mix_ids":[` + strings.TrimSuffix(strings.Repeat("1,", 33), ",") + `]}`,
		"型が違う":        `{"mode":"search","recent_mix_ids":"1"}`,
		"未知の項目":       `{"mode":"search","quota_left":999}`,
		"key が長い":     `{"mode":"search","shown_keys":[` + long + `]}`,
		"key が多い":     `{"mode":"search","shown_keys":` + many + `}`,
		"key に使えない文字": `{"mode":"search","shown_keys":["a b"]}`,
		"step が長い":    `{"mode":"search","step":"` + strings.Repeat("s", 33) + `"}`,
		"配列でない":       `[]`,
	}
	for name, raw := range bad {
		if _, err := d.parseState(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: 通りました", name)
		}
	}
}

// 画面から登録した配合を取り消したあとも、その配合が出た会話を続けられる。
func TestStateWithGoneMixes(t *testing.T) {
	d := loadChatFixtureData(t)
	state, err := d.parseState(json.RawMessage(`{"mode":"search","recent_mix_ids":[99,2]}`))
	if err != nil || !slices.Equal(state.RecentMixIDs, []int{2}) {
		t.Errorf("直前の配合: %+v %v", state, err)
	}

	design := func(id int) string {
		return `{"field":"コンクリート","type_id":null,"conductivity":{"answered":true,"value":0.1},"strength":{"answered":true,"value":null},` +
			`"pick":{"mix_id":` + itoa(id) + `},"quantity":{"method":"volume","volume":1},"spare_pct":5,"mixer_l":150,"wants_cost":false}`
	}
	const notice = "選んだ配合は、もう登録がありません。選び直してください。"
	for name, raw := range map[string]string{
		"作る量を聞いている": `{"mode":"guide","step":"quantity","design":` + design(99) + `,"shown_keys":["m99"],"candidates":["m99","m1"]}`,
		"結果のあと":     `{"mode":"search","done":true,"step":"result","design":` + design(99) + `,"last_result":` + design(99) + `}`,
	} {
		state, err := d.parseState(json.RawMessage(raw))
		if err != nil || state.Design.Pick != nil || state.LastResult != nil || slices.Contains(state.Candidates, "m99") {
			t.Fatalf("%s: %+v %v", name, state, err)
		}
		for _, op := range []string{opGuideResume, opShowResult, opGuideReport} {
			turn, err := d.execute(state, chatOp{Type: op})
			if err != nil || !slices.Contains(turn.reply.Notices, notice) || *turn.state.Step != stepCandidates || turn.state.Design.Quantity == nil {
				t.Errorf("%s・%s: %+v %v", name, op, turn, err)
			}
		}
		// 選び直せば、残っている作る量で結果が出る
		turn, err := d.execute(state, chatOp{Type: opGuidePick, PickKey: "m2"})
		if err != nil || len(turn.reply.Notices) > 0 || *turn.state.Step != stepResult {
			t.Errorf("%s・選び直し: %+v %v", name, turn, err)
		}
		// 別の設計を始めるときは、知らせない
		if turn, err := d.execute(state, chatOp{Type: opNewDesign}); err != nil || len(turn.reply.Notices) > 0 {
			t.Errorf("%s・別の設計: %+v %v", name, turn, err)
		}
	}

	// 結果を出したあとに、別の配合を選び直していれば、その続きになる
	state, err = d.parseState(json.RawMessage(`{"mode":"search","done":true,"step":"quantity","design":` + design(2) + `,"last_result":` + design(99) + `}`))
	if err != nil || state.LastResult != nil || *state.Design.Pick.MixID != 2 || *state.Step != stepQuantity {
		t.Errorf("前の結果だけ: %+v %v", state, err)
	}
	// 候補を出したあとに、取り消された
	op := chatOp{Type: opGuidePick, PickKey: "m99"}
	state, err = d.parseState(json.RawMessage(`{"mode":"guide","step":"candidates","design":` + strings.Replace(design(1), `{"mix_id":1}`, "null", 1) + `,"candidates":["m99"]}`))
	if err != nil || d.validateOp(op) != nil {
		t.Fatalf("候補のボタン: %v %v", err, d.validateOp(op))
	}
	if turn, err := d.execute(state, op); err != nil || !slices.Contains(turn.reply.Notices, notice) || *turn.state.Step != stepCandidates {
		t.Errorf("候補のボタン: %+v %v", turn, err)
	}
}

func TestNumberFormatEdges(t *testing.T) {
	for _, tc := range []struct {
		got, want string
	}{
		{jsToFixed(0.125, 2), "0.13"},
		{jsToFixed(1.005, 2), "1.00"},
		{jsToFixed(0.5, 0), "1"},
		{jsToFixed(2.5, 0), "3"},
		{jsToFixed(-1.5, 0), "-2"},
		{jsToFixed(0.0004, 2), "0.00"},
		{fixedText(0.0004, 2), "0.00"},
		{fixedText(-0.0004, 2), "-0.00"},
		{fixedText(1234567.891, 1), "1,234,567.9"},
		{fixedText(12, 2), "12.00"},
		{plainNumber(1234.5678), "1,234.568"},
		{plainNumber(-1234.5), "-1,234.5"},
		{plainNumber(999.9995), "1,000"},
		{plainNumber(25), "25"},
		{plainNumber(0.1 + 0.2), "0.3"},
		{numberText(0.0999999995), "0.0999999995"},
	} {
		if tc.got != tc.want {
			t.Errorf("%q、期待 %q", tc.got, tc.want)
		}
	}
	if jsRound(-2.5) != -2 || jsRound(2.5) != 3 || jsRound(0.49999999999999994) != 0 || jsRound(-0.5) != 0 {
		t.Error("jsRound")
	}
}

func TestChatDataRequiresSingleTemperature(t *testing.T) {
	st := newFixtureStore(t)
	results := slices.Clone(st.results)
	for i := range results {
		if results[i].TestMethodID == 2 {
			t30 := 30.0
			results[i].TestTemperatureC = &t30
			break
		}
	}
	if _, err := newChatData(st.reference, st.materials, st.mixes, results); !errors.Is(err, errChatData) {
		t.Errorf("違う温度が混ざったのに、作れました: %v", err)
	}
}
