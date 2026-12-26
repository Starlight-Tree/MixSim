package main

// チャットの配合の提案（suggest_mixes）: 選び方、回答の文と表、予測に戻したときの値、届かないときの案内、ボタン、発話の読み取り。
// predictor は、/predict と /predict-many が同じ式で答える偽物（fakeStrength・fakeConductivity）。DB も AI も使わない。

import (
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func fakeStrength(m predictorMix) float64 {
	return 30 * math.Exp(-0.3*m.VolumeRatio-0.02*(m.WaterCementPct-45)-0.04*m.AirPct)
}

func fakeConductivity(m predictorMix) float64 {
	return 0.25 - 0.018*m.VolumeRatio - 0.0004*m.WaterCementPct - 0.0015*m.AirPct
}

// newSuggestEnv は、偽の式の predictor とつないだチャット。幅は、強度が ±10%、熱伝導率が ±5%。
func newSuggestEnv(t *testing.T, interpreter *fakeInterpreter) (*chatEnv, *fakePredictor, *predictionService) {
	t.Helper()
	env, fake, service := newPredictEnv(t, interpreter)
	row := func(v, width float64) [3]float64 { return [3]float64{v, v * (1 - width), v * (1 + width)} }
	fake.respond["/predict-many"] = func(body string) string {
		var grid predictorGrid
		if err := json.Unmarshal([]byte(body), &grid); err != nil {
			t.Error(err)
		}
		out := map[string][][3]float64{}
		for _, m := range grid.Mixes {
			mix := predictorMix{grid.Aggregate, grid.Cement, m[0], m[1], m[2]}
			out["strength"] = append(out["strength"], row(fakeStrength(mix), 0.1))
			out["conductivity"] = append(out["conductivity"], row(fakeConductivity(mix), 0.05))
		}
		return mustJSON(t, out)
	}
	fake.respond["/predict"] = func(body string) string {
		var asked struct{ Mix predictorMix }
		if err := json.Unmarshal([]byte(body), &asked); err != nil {
			t.Error(err)
		}
		text := func(r [3]float64) string {
			return strings.Trim(strings.ReplaceAll(mustJSON(t, r), ",", " "), "[]")
		}
		return predictedWith("", "0.5 0.45 0.55", text(row(fakeConductivity(asked.Mix), 0.05)), text(row(fakeStrength(asked.Mix), 0.1)))
	}
	return env, fake, service
}

func suggestOp(over map[string]any) map[string]any {
	op := map[string]any{"type": opSuggestMixes}
	for k, v := range over {
		op[k] = v
	}
	return opTurn(op)
}

// press は、回答の i 番目のボタンを、画面と同じ形（op と state）で送る。
func press(t *testing.T, env *chatEnv, got chatResponse, i int) chatResponse {
	t.Helper()
	return decodeChat(t, env.post(t, "", map[string]any{"v": 1, "input": map[string]any{"type": "op", "op": got.Reply.Actions[i].Op}, "state": got.State}))
}

func blockByID(blocks []chatBlock, id string) *chatBlock {
	for i := range blocks {
		if blocks[i].ID == id {
			return &blocks[i]
		}
		if found := blockByID(blocks[i].Children, id); found != nil {
			return found
		}
	}
	return nil
}

// checkSuggestions は、提案の決まり（3 つまで・似た物は 1 つ・学習した範囲の中）と、ボタンで予測に戻したときに、強度・熱伝導率・材料費の表示が同じことを見る。
func checkSuggestions(t *testing.T, env *chatEnv, got chatResponse) {
	t.Helper()
	d := loadChatFixtureData(t)
	var learned map[string]map[string][2]float64
	if err := json.Unmarshal([]byte(learnedRangesJSON), &learned); err != nil {
		t.Fatal(err)
	}
	found := blockByID(got.Reply.Blocks, "suggestions")
	if got.Reply.Kind != kindSuggestions || found == nil || len(found.Rows) < 1 || len(found.Rows) > maxSuggestions {
		t.Fatalf("提案の表がありません: %s\n%s", got.Reply.Kind, replyText(got))
	}
	for i, row := range found.Rows {
		op := got.Reply.Actions[i].Op
		if op.Type != opPredictMix || len(op.MaterialIDs) != 2 || op.CuringID == nil || op.AgeDays == nil || op.Ratio == nil || op.WaterCementPct == nil || op.AirContentPct == nil {
			t.Fatalf("予測の条件がそろっていません: %s", mustJSON(t, op))
		}
		mix, ok := d.predictionMixOf(op)
		if low, high, inside := mix.airWithin(learned[mix.light.Name]); !ok || !inside || mix.air < low || mix.air > high {
			t.Errorf("学習した範囲の外です: %+v（空気量 %v〜%v）", mix.input(), low, high)
		}
		for _, other := range got.Reply.Actions[:i] {
			if other.Op.MaterialIDs[0] == op.MaterialIDs[0] && math.Abs(*other.Op.Ratio-*op.Ratio) < 0.5-1e-9 {
				t.Errorf("似た配合が並んでいます: %v と %v", *other.Op.Ratio, *op.Ratio)
			}
		}
		env.clock.advance(time.Minute)
		predicted := press(t, env, got, i)
		values := blockByID(predicted.Reply.Blocks, "predictions")
		cost := blockByID(predicted.Reply.Blocks, "prediction_cost")
		if predicted.Reply.Kind != kindPrediction || values == nil || cost == nil || blockByID(predicted.Reply.Blocks, "out_of_range") != nil {
			t.Fatalf("予測に戻せません: %s", replyText(predicted))
		}
		for column, line := range []int{0, 1} { // 強度・熱伝導率
			if cell := row[column+1]; cell.T != values.Rows[line][1].T || cell.Sub != values.Rows[line][2].T {
				t.Errorf("%d つ目の予測値: %s（%s）、予測に戻すと %s（%s）", i+1, cell.T, cell.Sub, values.Rows[line][1].T, values.Rows[line][2].T)
			}
		}
		if cost.Text != row[3].T+" 円/m³" {
			t.Errorf("%d つ目の材料費: %s、予測に戻すと %s", i+1, row[3].T, cost.Text)
		}
	}
}

func TestSuggestAnswers(t *testing.T) {
	numbers := []any{aiNumber("conductivity_max", 0.15, "none", "熱伝導率 0.15 以下"), aiNumber("strength_min", 2, "none", "強度 2 以上")}
	env, fake, _ := newSuggestEnv(t, scripted(aiOutput(t, map[string]any{"action": opSuggestMixes, "numbers": numbers})))
	got := decodeChat(t, env.post(t, "u1", textTurn("熱伝導率 0.15 以下、強度 2 以上の配合を提案して")))
	want := `目標に合う配合を 3 つ提案します。1 m³ の材料費が安い順です。
読み取り: 熱伝導率 0.15 以下、圧縮強度 2 以上
前提: 水中・材齢 28 日／学習した範囲の中だけで探しました／発泡スチロールビーズのセメントは普通ポルトランドセメント／AE剤 セメントの 0.05%
B:C=5.2:1（発泡スチロールビーズ） | 2.23 | 0.099 | 15,168
B:C=4.7:1（発泡スチロールビーズ） | 2.69 | 0.109 | 15,455
B:C=5.7:1（発泡スチロールビーズ） | 2.25 | 0.093 | 15,502
[note] 予測値の下は、95% の幅です。材料費は税抜です。
ボタン: B:C=5.2:1（発泡スチロールビーズ）の量と材料費を見る
ボタン: B:C=4.7:1（発泡スチロールビーズ）の量と材料費を見る
ボタン: B:C=5.7:1（発泡スチロールビーズ）の量と材料費を見る`
	if text := replyText(got); text != want {
		t.Errorf("%s\n期待:\n%s", text, want)
	}
	checkSuggestions(t, env, got)
	if env.interpreter.calls() != 1 || fake.calls["/predict-many"] != 3 {
		t.Errorf("AI %d 回、まとめた予測 %d 回", env.interpreter.calls(), fake.calls["/predict-many"])
	}

	for name, op := range map[string]map[string]any{
		"熱伝導率だけ":     {"conductivity_max": 0.12},
		"強度だけ":       {"strength_min": 3},
		"骨材とセメントの指定": {"strength_min": 1, "material_ids": []int{11, 7}},
		"気中・7 日":     {"conductivity_max": 0.15, "strength_min": 2, "type_id": 1},
	} {
		env.clock.advance(time.Minute)
		answer := decodeChat(t, env.post(t, "", suggestOp(op)))
		checkSuggestions(t, env, answer)
		if name == "骨材とセメントの指定" {
			for _, a := range answer.Reply.Actions {
				if !slices.Equal(a.Op.MaterialIDs, []int{11, 7}) {
					t.Errorf("%s: %v", name, a.Op.MaterialIDs)
				}
			}
			if strings.Contains(strings.Join(answer.Reply.Premise, ""), "のセメントは") {
				t.Errorf("指定したセメントが、補った材料に出ています: %v", answer.Reply.Premise)
			}
		}
	}
}

// 幅の悪い側（強度は下限・熱伝導率は上限）でも届く物が先で、それぞれ材料費の安い順。
func TestSuggestOrder(t *testing.T) {
	d := loadChatFixtureData(t)
	source := d.suggestSources(chatOp{MaterialIDs: []int{5}})
	if len(source) != 1 {
		t.Fatalf("骨材: %d", len(source))
	}
	point := func(ratio, low float64) gridPoint {
		return gridPoint{ratio: ratio, waterCement: 55, air: 20, strength: predictedRange{value: 2, low: low, high: 3}, conductivity: predictedRange{value: 0.1, low: 0.09, high: 0.11}}
	}
	grid := [][]gridPoint{{point(4, 1), point(4.6, 1.5), point(4.8, 1.6), point(5, 1.5), point(6.1, 1), point(6.5, 1.6)}}
	costOf := func(ratio float64) float64 {
		units, _ := d.mixOf(source[0], ratio, 55, 20).units()
		cost, _ := costPerM3(units)
		return cost
	}
	chosen, found := d.chooseSuggestions(source, grid, guideTargets{strength: fp(1.5)})
	var sure, rest []float64
	for _, s := range chosen {
		if s.sure {
			sure = append(sure, s.mix.ratio)
		} else {
			rest = append(rest, s.mix.ratio)
		}
		if s.cost != costOf(s.mix.ratio) {
			t.Errorf("%v の材料費 = %v", s.mix.ratio, s.cost)
		}
	}
	// 4.6・4.8・5 は似た物なので、安い 1 つだけ。残りは、幅の端では届かない物の安い方
	cheapest := 4.6
	for _, r := range []float64{4.8, 5} {
		if costOf(r) < costOf(cheapest) {
			cheapest = r
		}
	}
	wantSure := []float64{cheapest, 6.5}
	if costOf(6.5) < costOf(cheapest) {
		wantSure = []float64{6.5, cheapest}
	}
	// 6.1 は、6.5 と似た物なので入らない
	if found != 6 || !slices.Equal(sure, wantSure) || !slices.Equal(rest, []float64{4}) || !chosen[0].sure || !chosen[1].sure {
		t.Errorf("届いた %d、幅の端でも届く物 %v（期待 %v）、残り %v", found, sure, wantSure, rest)
	}

	// 熱伝導率は、幅の上側で見る
	chosen, _ = d.chooseSuggestions(source, grid, guideTargets{conductivity: fp(0.105)})
	if len(chosen) == 0 || chosen[0].sure {
		t.Errorf("熱伝導率の幅の上側を見ていません: %+v", chosen)
	}
}

// 予測値だけが届く物は、幅の端では届かないことがあると書く。
func TestSuggestUnsure(t *testing.T) {
	env, _, _ := newSuggestEnv(t, nil)
	limits := decodeChat(t, env.post(t, "", suggestOp(map[string]any{"strength_min": 1000})))
	reach := *limits.Reply.Actions[0].Op.StrengthMin
	for min, want := range map[float64]string{
		reach:        "目標に合う配合を 1 つ提案します。この配合は、幅の端では目標に届かないことがあります。",
		reach * 0.95: "目標に合う配合を 2 つ提案します。1 m³ の材料費が安い順です。どの配合も、幅の端では目標に届かないことがあります。",
	} {
		got := decodeChat(t, env.post(t, "", suggestOp(map[string]any{"strength_min": min})))
		note := blockByID(got.Reply.Blocks, "suggestions_edge")
		if note == nil || got.Reply.Headline+got.Reply.Detail+note.Text != want {
			t.Errorf("強度 %v 以上: %s", min, replyText(got))
		}
	}
	mixed := decodeChat(t, env.post(t, "", suggestOp(map[string]any{"strength_min": reach * 0.88})))
	note := blockByID(mixed.Reply.Blocks, "suggestions_edge")
	if !strings.HasPrefix(mixed.Reply.Detail, "幅の端でも目標に届く配合が先で") || note == nil || !strings.Contains(note.Text, "=") {
		t.Errorf("%s", replyText(mixed))
	}
}

// 1 つも届かないときは、もう片方の目標を守って届く値を示す。直したボタンでは、必ず 1 つ以上出る。
func TestSuggestOutOfReach(t *testing.T) {
	env, _, _ := newSuggestEnv(t, nil)
	for _, c := range []struct {
		name string
		op   map[string]any
		want string
	}{
		{"両立しない", map[string]any{"conductivity_max": 0.12, "strength_min": 5}, `学習した範囲では、両方を満たす配合はありません。熱伝導率 0.12 以下なら、圧縮強度は 4.44 まで上げられます。圧縮強度 5 以上なら、熱伝導率は 0.126 まで下げられます。
読み取り: 熱伝導率 0.12 以下、圧縮強度 5 以上
前提: 水中・材齢 28 日／学習した範囲の中だけで探しました
ボタン: 強度の目標を 4.44 にする
ボタン: 熱伝導率の目標を 0.126 にする`},
		{"強度だけ届かない", map[string]any{"conductivity_max": 0.12, "strength_min": 500}, `学習した範囲では、両方を満たす配合はありません。熱伝導率 0.12 以下なら、圧縮強度は 4.44 まで上げられます。
読み取り: 熱伝導率 0.12 以下、圧縮強度 500 以上
前提: 水中・材齢 28 日／学習した範囲の中だけで探しました
ボタン: 強度の目標を 4.44 にする`},
		{"どちらも届かない", map[string]any{"conductivity_max": 0.01, "strength_min": 500}, `学習した範囲では、両方を満たす配合はありません。圧縮強度は 11.25 まで上げられます。熱伝導率は 0.058 まで下げられます。
読み取り: 熱伝導率 0.01 以下、圧縮強度 500 以上
前提: 水中・材齢 28 日／学習した範囲の中だけで探しました
ボタン: 圧縮強度 11.25 以上で提案する
ボタン: 熱伝導率 0.058 以下で提案する`},
		{"熱伝導率 1 つ", map[string]any{"conductivity_max": 0.01}, `学習した範囲では、熱伝導率 0.01 以下の配合はありません。熱伝導率は 0.058 まで下げられます。
読み取り: 熱伝導率 0.01 以下
前提: 水中・材齢 28 日／学習した範囲の中だけで探しました
ボタン: 熱伝導率の目標を 0.058 にする`},
		{"骨材の指定", map[string]any{"strength_min": 500, "material_ids": []int{11}, "curing_id": 2, "age_days": 7}, `学習した範囲では、圧縮強度 500 以上の配合はありません。圧縮強度は 10.92 まで上げられます。
読み取り: 圧縮強度 500 以上、材料 発泡スチロールビーズ（50倍）、養生・材齢 気中・材齢 7 日
前提: 気中・材齢 7 日／学習した範囲の中だけで探しました
ボタン: 強度の目標を 10.92 にする`},
	} {
		t.Run(c.name, func(t *testing.T) {
			env.clock.advance(time.Minute)
			got := decodeChat(t, env.post(t, "", suggestOp(c.op)))
			if text := replyText(got); got.Reply.Kind != kindSuggestions || text != c.want {
				t.Errorf("%s\n%s\n期待:\n%s", got.Reply.Kind, text, c.want)
			}
			for i, a := range got.Reply.Actions {
				if next := press(t, env, got, i); next.Reply.Kind != kindSuggestions || blockByID(next.Reply.Blocks, "suggestions") == nil {
					t.Errorf("「%s」のあとに提案がありません: %s", a.Label, replyText(next))
				}
			}
		})
	}
}

func TestSuggestNotices(t *testing.T) {
	env, fake, service := newSuggestEnv(t, nil)
	for _, c := range []struct {
		name, want string
		op         map[string]any
	}{
		{"目標がない", textSuggestNoTarget + textSuggestAskTarget, map[string]any{}},
		{"断熱でない種類", textPredictionType + textSuggestType, map[string]any{"strength_min": 30, "type_id": 2}},
	} {
		got := decodeChat(t, env.post(t, "", suggestOp(c.op)))
		if got.Reply.Kind != kindClarify || got.Reply.Headline+got.Reply.Detail != c.want {
			t.Errorf("%s: %s %s", c.name, got.Reply.Kind, replyText(got))
		}
	}
	if len(fake.calls) != 0 {
		t.Errorf("予測しました: %v", fake.calls)
	}
	fake.status["/predict-many"] = http.StatusBadRequest
	if got := decodeChat(t, env.post(t, "", suggestOp(map[string]any{"strength_min": 1}))); got.Reply.Headline != textPredictionUnknown {
		t.Errorf("学習していない材料: %s", replyText(got))
	}
	fake.status["/predict-many"] = 0

	// predictor が止まっているときは、予測と同じ案内。直れば、同じ操作のボタンで提案できる
	url := service.predictor.baseURL
	service.predictor.baseURL = "http://127.0.0.1:1"
	down := decodeChat(t, env.post(t, "", suggestOp(map[string]any{"strength_min": 1})))
	if text := replyText(down); down.Reply.Kind != kindPredictionDown || text != textPredictionDown+textPredictionRetry+"\n読み取り: 圧縮強度 1 以上\nボタン: もう一度提案する" {
		t.Errorf("%s\n%s", down.Reply.Kind, text)
	}
	service.predictor.baseURL = url
	if got := press(t, env, down, 0); got.Reply.Kind != kindSuggestions {
		t.Errorf("直ったあと: %s", replyText(got))
	}
	service.predictor.baseURL = "http://127.0.0.1:1"
	if got := decodeChat(t, env.post(t, "", suggestOp(map[string]any{"strength_min": 2, "conductivity_max": 0.15}))); got.Reply.Kind != kindSuggestions {
		t.Errorf("覚えている格子: %s", replyText(got))
	}

	// 未設定・応答の数が合わない
	env = newChatEnv(t, nil, 20, 100)
	if got := decodeChat(t, env.post(t, "", suggestOp(map[string]any{"strength_min": 1}))); got.Reply.Kind != kindPredictionDown {
		t.Errorf("未設定: %s", got.Reply.Kind)
	}
	env, fake, _ = newSuggestEnv(t, nil)
	fake.respond["/predict-many"] = func(string) string { return `{"strength":[[1,0.9,1.1]],"conductivity":[]}` }
	if got := decodeChat(t, env.post(t, "", suggestOp(map[string]any{"strength_min": 1}))); got.Reply.Kind != kindPredictionDown {
		t.Errorf("応答の数が合わない: %s", got.Reply.Kind)
	}

	for _, text := range []string{textSuggestNoTarget + textSuggestAskTarget, textPredictionType + textSuggestType} {
		if problems := copyProblems(text, ""); len(problems) > 0 {
			t.Errorf("%q: %v", text, problems)
		}
	}
}

// 格子の計算は、骨材がいくつでも 1 回と数え、予測と合わせて絞る。目標を変えても、覚えている格子は計算し直さず、数えない。
func TestSuggestLimits(t *testing.T) {
	env, fake, _ := newSuggestEnv(t, nil)
	for i := range 20 {
		if got := env.post(t, "", suggestOp(map[string]any{"strength_min": 0.5 + float64(i)/10})); got.Code != http.StatusOK {
			t.Fatalf("%d 回目 = %d %s", i+1, got.Code, got.Body)
		}
	}
	if fake.calls["/predict-many"] != 3 {
		t.Errorf("まとめた予測 = %d 回", fake.calls["/predict-many"])
	}
	for i := range chatPerUserPerMinute - 1 {
		if got := env.post(t, "", predictOp(map[string]any{"ratio": 5, "water_cement_pct": 50 + i})); got.Code != http.StatusOK {
			t.Fatalf("予測 %d 回目 = %d", i+1, got.Code)
		}
	}
	other := suggestOp(map[string]any{"strength_min": 1, "age_days": 7})
	if got := env.post(t, "", other); got.Code != http.StatusTooManyRequests || errorCode(t, got) != codeTooFast {
		t.Errorf("上限のあと = %d %s", got.Code, got.Body)
	}
	if got := env.post(t, "", suggestOp(map[string]any{"strength_min": 1, "material_ids": []int{5, 1}})); got.Code != http.StatusOK {
		t.Errorf("覚えている格子（骨材の指定） = %d", got.Code)
	}
	env.clock.advance(time.Minute)
	if got := env.post(t, "", other); got.Code != http.StatusOK || fake.calls["/predict-many"] != 6 {
		t.Errorf("1 分後 = %d、まとめた予測 %d 回", got.Code, fake.calls["/predict-many"])
	}
	env.clock.advance(cacheTTL)
	if got := env.post(t, "", other); got.Code != http.StatusOK || fake.calls["/predict-many"] != 9 {
		t.Errorf("1 時間後 = %d、まとめた予測 %d 回", got.Code, fake.calls["/predict-many"])
	}
}

func TestInterpretSuggest(t *testing.T) {
	d := loadChatFixtureData(t)
	conductivity := aiNumber("conductivity_max", 0.1, "none", "0.1 以下")
	strength := aiNumber("strength_min", 1.5, "none", "1.5 以上")
	for name, c := range map[string]struct {
		utterance string
		over      map[string]any
		want      string // 操作の JSON。空は読み取れない
	}{
		"目標 2 つ":    {"熱伝導率 0.1 以下、強度 1.5 以上の新しい配合を考えて", map[string]any{"numbers": []any{conductivity, strength}}, `{"type":"suggest_mixes","conductivity_max":0.1,"strength_min":1.5}`},
		"断熱の程度の言葉":  {"断熱の高い配合を提案して", map[string]any{"level": "insulation_high"}, `{"type":"suggest_mixes","conductivity_max":0.1}`},
		"材料・養生・材齢":  {"真珠岩で強度 1.5 以上、気中 7 日の配合を提案して", map[string]any{"numbers": []any{strength, aiNumber("age", 7, "days", "7 日")}, "material_keys": []string{"mat5"}, "curing": "air"}, `{"type":"suggest_mixes","material_ids":[5],"curing_id":2,"age_days":7,"strength_min":1.5}`},
		"目標がない":     {"新しい配合を提案して", map[string]any{}, `{"type":"suggest_mixes"}`},
		"種類":        {"普通コンクリートで強度 1.5 以上を提案して", map[string]any{"numbers": []any{strength}, "type_key": "t2"}, `{"type":"suggest_mixes","type_id":2,"strength_min":1.5}`},
		"使えない数（上限）": {"強度 5 以下で提案して", map[string]any{"numbers": []any{aiNumber("strength_max", 5, "none", "5 以下")}}, ""},
		"使えない材料（砂）": {"砂で強度 1.5 以上を提案して", map[string]any{"numbers": []any{strength}, "material_keys": []string{"mat3"}}, ""},
		"発話にない数":    {"配合を提案して", map[string]any{"numbers": []any{strength}}, ""},
	} {
		c.over["action"] = opSuggestMixes
		got, err := interpretWith(t, d, c.utterance, c.over)
		if c.want == "" {
			if err == nil {
				t.Errorf("%s: 通りました: %s", name, mustJSON(t, got.op))
			}
			continue
		}
		if err != nil || got.op == nil || mustJSON(t, got.op) != c.want {
			t.Errorf("%s: %s %v、期待 %s", name, mustJSON(t, got.op), err, c.want)
		}
	}
}

func TestValidateSuggestOp(t *testing.T) {
	d := loadChatFixtureData(t)
	for name, op := range map[string]chatOp{
		"熱伝導率が 0":    {ConductivityMax: fp(0)},
		"熱伝導率が大きすぎる": {ConductivityMax: fp(11)},
		"強度が負":       {StrengthMin: fp(-1)},
		"強度の上限":      {StrengthMax: fp(1)},
		"比":          {StrengthMin: fp(1), Ratio: fp(5)},
		"骨材が 2 つ":    {StrengthMin: fp(1), MaterialIDs: []int{5, 8}},
		"骨材でない材料":    {StrengthMin: fp(1), MaterialIDs: []int{3}},
		"学習していない養生":  {StrengthMin: fp(1), CuringID: intPtr(3)},
		"ない材齢":       {StrengthMin: fp(1), AgeDays: intPtr(14)},
		"知らない種類":     {StrengthMin: fp(1), TypeID: intPtr(9)},
		"並べ方":        {StrengthMin: fp(1), SortBy: "cost"},
	} {
		op.Type = opSuggestMixes
		if d.validateOp(op) == nil {
			t.Errorf("%s: 通りました", name)
		}
	}
}

// 登録に合う配合がないときの検索と、ガイドの「合う配合がない」場面のボタン。AI も回数も、ログインも使わない。
func TestSuggestButtons(t *testing.T) {
	env, _, _ := newSuggestEnv(t, nil)
	button := func(got chatResponse) int {
		return slices.IndexFunc(got.Reply.Actions, func(a chatAction) bool { return a.Label == labelSuggest })
	}
	for _, c := range []struct {
		name string
		op   map[string]any
		want bool
	}{
		{"目標 2 つ", map[string]any{"conductivity_max": 0.12, "strength_min": 4}, true},
		{"断熱の強度だけ", map[string]any{"strength_min": 7, "type_id": 1}, true},
		{"合う配合がある", map[string]any{"conductivity_max": 0.2, "strength_min": 4}, false},
		{"普通コンクリート", map[string]any{"conductivity_max": 0.12, "type_id": 2}, false},
		{"種類を言わない強度だけ", map[string]any{"strength_min": 200}, false},
		{"上限と下限", map[string]any{"conductivity_max": 0.12, "conductivity_min": 0.119}, false},
	} {
		op := map[string]any{"type": opSearchMixes}
		for k, v := range c.op {
			op[k] = v
		}
		got := decodeChat(t, env.post(t, "", opTurn(op)))
		at := button(got)
		if (at >= 0) != c.want {
			t.Errorf("%s のボタン: %s", c.name, replyText(got))
		}
		if at >= 0 {
			if next := press(t, env, got, at); next.Reply.Kind != kindSuggestions || next.Quota != nil {
				t.Errorf("%s を押したあと: %s", c.name, replyText(next))
			}
		}
	}

	// ガイドの中の提案は、設計を変えず、配合のボタンと、続きに戻るボタンを出す
	got := decodeChat(t, env.post(t, "", opTurn(map[string]any{"type": opStartGuide, "conductivity_max": 0.12, "strength_min": 4})))
	at := button(got)
	if got.Reply.Kind != kindGuideQuestion || at < 0 || got.Reply.Actions[at].Group != groupChoice {
		t.Fatalf("ガイドのボタン: %s", replyText(got))
	}
	next := press(t, env, got, at)
	last := len(next.Reply.Actions) - 1
	if next.Reply.Kind != kindSuggestions || last < 1 || next.Reply.Actions[0].Op.Type != opPredictMix || next.Reply.Actions[last].Op.Type != opGuideResume ||
		mustJSON(t, next.State.Design) != mustJSON(t, got.State.Design) {
		t.Errorf("ガイドの中の提案: %s", replyText(next))
	}
	if back := press(t, env, next, last); back.Reply.Kind != kindGuideQuestion || button(back) != at {
		t.Errorf("ガイドの続き: %s", replyText(back))
	}
	// 断熱を条件にしない目標（普通・高強度の強さ）では、出さない
	got = decodeChat(t, env.post(t, "", opTurn(map[string]any{"type": opStartGuide, "no_conductivity": true, "strength_min": 200})))
	if button(got) >= 0 {
		t.Errorf("断熱が不要なガイド: %s", replyText(got))
	}
}

// 予測が未設定（PREDICTOR_URL がない）なら、押しても提案できないので、ボタンを付けない。ほかのボタンは変わらない。止まっているだけなら付ける。
func TestSuggestButtonNeedsPredictor(t *testing.T) {
	configured, _, service := newSuggestEnv(t, nil)
	service.predictor.baseURL = "http://127.0.0.1:1"
	unconfigured := newChatEnv(t, nil, 20, 100)
	for name, op := range map[string]map[string]any{
		"検索が 0 件": {"type": opSearchMixes, "conductivity_max": 0.12, "strength_min": 4},
		"ガイドの緩和案": {"type": opStartGuide, "conductivity_max": 0.12, "strength_min": 4},
	} {
		labels := func(env *chatEnv) (labels []string) {
			for _, a := range decodeChat(t, env.post(t, "", opTurn(op))).Reply.Actions {
				labels = append(labels, a.Label)
			}
			return labels
		}
		with, without := labels(configured), labels(unconfigured)
		at := slices.Index(with, labelSuggest)
		if at < 0 {
			t.Errorf("%s: 止まっているだけなのに、ボタンがありません: %v", name, with)
			continue
		}
		if want := slices.Delete(slices.Clone(with), at, at+1); len(want) == 0 || !slices.Equal(without, want) {
			t.Errorf("%s: 未設定のボタン = %v、期待 %v", name, without, want)
		}
	}
}
