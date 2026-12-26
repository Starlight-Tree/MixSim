package main

// チャットの予測（predict_mix）: 発話の読み取り、言われない条件の補い方、回答の文と数字、predictor が使えないとき、連打の制限と結果の記憶。
// predictor の応答は、本物（predictor/data/training.csv で学習したもの）の値を固定して返す。DB も AI も使わない。

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// predictedWith は、predictor の応答（水中・材齢 28 日の 3 物性）。
func predictedWith(outOfRange, gravity, conductivity, strength string) string {
	row := func(property, values string) string {
		v := strings.Fields(values)
		return `{"curing":"20℃ 水中","age_days":28,"property":"` + property + `","value":` + v[0] + `,"low":` + v[1] + `,"high":` + v[2] + `}`
	}
	return `{"out_of_range":[` + outOfRange + `],"predictions":[` + row("gravity", gravity) + `,` + row("conductivity", conductivity) + `,` + row("strength", strength) + `]}`
}

var (
	// P:C=5:1・水セメント比 52%・空気量 18.7%
	predictedInside = predictedWith("", "0.503239 0.487504 0.519481", "0.102856 0.096489 0.109643", "1.866438 1.670832 2.084944")
	// P:C=8:1・水セメント比 75%・空気量 24.6%
	predictedOutside = predictedWith(`{"item":"volume_ratio","value":8,"low":3.6,"high":6.7},{"item":"water_cement_pct","value":75,"low":45,"high":64}`,
		"0.348737 0.307718 0.395224", "0.071322 0.053554 0.094986", "0.462737 0.328008 0.652805")
)

// learnedRangesJSON は、本物のモデルの ranges。
const learnedRangesJSON = `{"真珠岩パーライト":{"volume_ratio":[3.6,6.7],"water_cement_pct":[45.0,64.0],"air_pct":[10.5,31.0],"aggregate_bulk_l":[896.2817381084816,1083.673073021007]},` +
	`"黒曜石パーライト":{"volume_ratio":[2.8,5.4],"water_cement_pct":[42.0,60.0],"air_pct":[4.2,24.4],"aggregate_bulk_l":[800.7444180108561,1060.9322706846804]},` +
	`"発泡スチロールビーズ（50倍）":{"volume_ratio":[3.1,5.9],"water_cement_pct":[29.0,44.0],"air_pct":[9.1,27.5],"aggregate_bulk_l":[860.673458039733,1064.00263701295]}}`

// newPredictEnv は、予測つきのチャット。interpreter が nil なら、自由入力は使えない（ボタンだけ）。
func newPredictEnv(t *testing.T, interpreter *fakeInterpreter) (*chatEnv, *fakePredictor, *predictionService) {
	t.Helper()
	env := newChatEnv(t, interpreter, 50, 300)
	fake, client := newFakePredictor(t)
	fake.replies["/predict"] = predictedInside
	model := &PredictionModel{ID: 1, Model: json.RawMessage(`{"mixes":[` + strings.TrimSuffix(strings.Repeat(`[],`, 42), ",") + `],"ranges":` + learnedRangesJSON + `}`), Targets: []PredictionTarget{
		{PropertyID: 1, MeanError: 0.0918, MeanErrorPct: 5.8}, {PropertyID: 2, MeanError: 0.0041, MeanErrorPct: 3.5}, {PropertyID: 3, MeanError: 0.0087, MeanErrorPct: 1.6},
	}}
	service := newPredictionService(&memoryPredictions{basis: predictionBasis{Model: model}}, client, env.logs.logf)
	service.now, service.limiter = env.clock.Now, newPredictionLimiter(env.clock.Now)
	env.handler = newFullServer(newFixtureStore(t), chatFakeAuth{}, testRegistrants, env.logs.logf, env.service, service)
	return env, fake, service
}

func predictOp(over map[string]any) map[string]any {
	op := map[string]any{"type": opPredictMix}
	for k, v := range over {
		op[k] = v
	}
	return opTurn(op)
}

// replyText は、回答を画面の順の 1 行ずつの文字にする。
func replyText(got chatResponse) string {
	lines := []string{got.Reply.Headline + got.Reply.Detail}
	var understood []string
	for _, u := range got.Understood {
		understood = append(understood, u.Label+" "+u.Text)
	}
	lines = append(lines, "読み取り: "+strings.Join(understood, "、"))
	if len(got.Reply.Premise) > 0 {
		lines = append(lines, "前提: "+strings.Join(got.Reply.Premise, "／"))
	}
	var walk func(blocks []chatBlock)
	walk = func(blocks []chatBlock) {
		for _, b := range blocks {
			if b.Title != "" || b.Text != "" {
				lines = append(lines, "["+b.Type+"] "+strings.TrimSpace(b.Title+" "+b.Text))
			}
			for _, item := range b.Items {
				lines = append(lines, "- "+item.Term+" "+item.Text)
			}
			for _, row := range b.Rows {
				cells := make([]string, len(row))
				for i, cell := range row {
					cells[i] = cell.T
				}
				lines = append(lines, strings.Join(cells, " | "))
			}
			walk(b.Children)
		}
	}
	walk(got.Reply.Blocks)
	for _, ref := range got.Reply.Refs {
		lines = append(lines, "参照: "+ref.Text)
	}
	for _, a := range got.Reply.Actions {
		lines = append(lines, "ボタン: "+a.Label)
	}
	return strings.Join(lines, "\n")
}

func TestPredictAnswers(t *testing.T) {
	cases := []struct {
		name, utterance string
		numbers         []any
		predicted       string
		mix             predictorMix
		kind, want      string
	}{
		{
			"範囲内", "P:C=5:1、水セメント比 52% なら？",
			[]any{aiNumber("pc_ratio", 5, "none", "P:C=5:1"), aiNumber("water_cement", 52, "percent", "水セメント比 52%")},
			predictedInside, predictorMix{"真珠岩パーライト", "普通ポルトランドセメント", 5, 52, 18.7}, kindPrediction,
			`P:C=5:1、水セメント比 52% の予測は、圧縮強度 1.87、熱伝導率（平均温度 23℃） 0.103 です。水中・材齢 28 日の値です。
読み取り: P:C 5:1、水セメント比 52%
前提: 真珠岩パーライト／普通ポルトランドセメント／空気量 18.7%（P:C=4.5:1 と P:C=6:1 の間の直線の値）／AE剤 セメントの 0.05%
圧縮強度 (N/mm²) | 1.87 | 1.67〜2.08 | 0.09 (5.8%)
熱伝導率 23℃ (W/(m·K)) | 0.103 | 0.096〜0.110 | 0.004 (3.5%)
絶乾比重 (水=1) | 0.503 | 0.488〜0.519 | 0.009 (1.6%)
[note] モデルの誤差は、架空の学習データ 42 配合で確かめた、ずれの平均です。現実のコンクリートの精度ではありません。
[section] 1 m³ の量と材料費
真珠岩パーライト | 1,014 L | 111
普通ポルトランドセメント | 305 kg | 305
水 | 159 kg | 159
AE剤 | 147 ml | 0.15
[paragraph] 材料費（税抜） 30,988 円/m³
参照: 配合マスタ: P:C=4.5:1
参照: 配合マスタ: P:C=6:1`,
		},
		{
			"範囲外", "P:C=8:1、水セメント比 75% なら？",
			[]any{aiNumber("pc_ratio", 8, "none", "8:1"), aiNumber("water_cement", 75, "percent", "75%")},
			predictedOutside, predictorMix{"真珠岩パーライト", "普通ポルトランドセメント", 8, 75, 24.6}, kindPrediction,
			`P:C=8:1、水セメント比 75% は、学習した範囲の外です。下の予測値は、あてになりません。水中・材齢 28 日の値です。
読み取り: P:C 8:1、水セメント比 75%
前提: 真珠岩パーライト／普通ポルトランドセメント／空気量 24.6%（近い登録配合の P:C=6:1 と同じ値）／AE剤 セメントの 0.05%
[warning] 範囲の外の条件
- P:C比 8:1（学習した範囲は 3.6:1〜6.7:1）
- 水セメント比 75%（学習した範囲は 45〜64%）
圧縮強度 (N/mm²) | 0.46 | 0.33〜0.65 | 0.09 (5.8%)
熱伝導率 23℃ (W/(m·K)) | 0.071 | 0.054〜0.095 | 0.004 (3.5%)
絶乾比重 (水=1) | 0.349 | 0.308〜0.395 | 0.009 (1.6%)
[note] モデルの誤差は、架空の学習データ 42 配合で確かめた、ずれの平均です。現実のコンクリートの精度ではありません。
[section] 1 m³ の量と材料費
真珠岩パーライト | 1,004 L | 110
普通ポルトランドセメント | 189 kg | 189
水 | 142 kg | 142
AE剤 | 91 ml | 0.09
[paragraph] 材料費（税抜） 28,602 円/m³
参照: 配合マスタ: P:C=6:1`,
		},
		{
			"条件不足（P:C がない）", "水セメント比 52% なら？",
			[]any{aiNumber("water_cement", 52, "percent", "52%")},
			"", predictorMix{}, kindClarify,
			`水セメント比だけでは、予測できません。P:C（パーライトとセメントの容積比）も決めてください。
読み取り: 水セメント比 52%
ボタン: P:C=4.5:1、水セメント比 52% で予測する
ボタン: P:C=5:1、水セメント比 52% で予測する
ボタン: P:C=6:1、水セメント比 52% で予測する`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env, fake, _ := newPredictEnv(t, scripted(aiOutput(t, map[string]any{"action": opPredictMix, "numbers": c.numbers})))
			fake.replies["/predict"] = c.predicted
			got := decodeChat(t, env.post(t, "u1", textTurn(c.utterance)))
			text := replyText(got)
			if got.Reply.Kind != c.kind || text != c.want {
				t.Errorf("kind=%s\n%s\n期待:\n%s", got.Reply.Kind, text, c.want)
			}
			if c.predicted == "" {
				if len(fake.calls) != 0 {
					t.Errorf("予測しました: %v", fake.calls)
				}
				// 聞き返しのボタンは、そのまま予測になる（AI も回数も使わない）
				fake.replies["/predict"] = predictedInside
				next := decodeChat(t, env.post(t, "", map[string]any{"v": 1, "input": map[string]any{"type": "op", "op": got.Reply.Actions[1].Op}}))
				if next.Reply.Kind != kindPrediction || next.Quota != nil || env.interpreter.calls() != 1 {
					t.Errorf("ボタン: %s quota=%v AI %d 回", next.Reply.Kind, next.Quota, env.interpreter.calls())
				}
				return
			}
			var asked struct{ Mix predictorMix }
			if err := json.Unmarshal([]byte(fake.bodies["/predict"]), &asked); err != nil || asked.Mix != c.mix {
				t.Errorf("予測の本文 = %+v, %v", asked, err)
			}
		})
	}
}

// 言われた条件はそのまま使い、言われない条件だけを補う。空気量の直線は、ガイドと同じ値で、外へ延ばさない。
func TestPredictionMix(t *testing.T) {
	d := loadChatFixtureData(t)
	const perlite, obsidian, beads, normal, early = "真珠岩パーライト", "黒曜石パーライト", "発泡スチロールビーズ（50倍）", "普通ポルトランドセメント", "早強ポルトランドセメント"
	for name, c := range map[string]struct {
		op   chatOp
		want predictorMix
	}{
		"直線の途中":           {chatOp{Ratio: fp(5)}, predictorMix{perlite, normal, 5, 55, 18.7}},
		"直線の下の端":          {chatOp{Ratio: fp(4.5)}, predictorMix{perlite, normal, 4.5, 55, 15.7}},
		"直線の上の端":          {chatOp{Ratio: fp(6)}, predictorMix{perlite, normal, 6, 50, 24.6}},
		"直線の下の外（延ばさない）":   {chatOp{Ratio: fp(4.2)}, predictorMix{perlite, normal, 4.2, 55, 15.7}},
		"直線の上の外（延ばさない）":   {chatOp{Ratio: fp(9)}, predictorMix{perlite, normal, 9, 50, 24.6}},
		"黒曜石の配合に近い比":      {chatOp{Ratio: fp(3.2)}, predictorMix{obsidian, early, 3.2, 55, 5}},
		"骨材の指定":           {chatOp{Ratio: fp(5), MaterialIDs: []int{8}}, predictorMix{obsidian, early, 5, 55, 5}},
		"セメントの指定（空気量は直線）": {chatOp{Ratio: fp(5), MaterialIDs: []int{7}}, predictorMix{perlite, early, 5, 55, 18.7}},
		"ビーズ":             {chatOp{Ratio: fp(5), MaterialIDs: []int{11}}, predictorMix{beads, normal, 5, 34, 17.6}},
		"全部の指定":           {chatOp{Ratio: fp(5), WaterCementPct: fp(48), AirContentPct: fp(0), MaterialIDs: []int{5, 1}}, predictorMix{perlite, normal, 5, 48, 0}},
		"空気量だけの指定（比は途中）":  {chatOp{Ratio: fp(5), AirContentPct: fp(20)}, predictorMix{perlite, normal, 5, 55, 20}},
	} {
		c.op.Type = opPredictMix
		if err := d.validateOp(c.op); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		mix, ok := d.predictionMixOf(c.op)
		if !ok || mix.input() != c.want {
			t.Errorf("%s: %+v %v、期待 %+v", name, mix.input(), ok, c.want)
		}
		// 直線のない骨材で、登録の配合と比が違うときだけ、空気量を聞き返す
		if want := c.want.Aggregate != perlite; mix.askAir != want {
			t.Errorf("%s の聞き返し: %v、期待 %v", name, mix.askAir, want)
		}
		// 補った数値は、前提に必ず出る。言われた数値は出ない
		premise := strings.Join(mix.premise, "／")
		if strings.Contains(premise, "空気量") != (c.op.AirContentPct == nil) || strings.Contains(premise, "水セメント比") != (c.op.WaterCementPct == nil) {
			t.Errorf("%s の前提: %s", name, premise)
		}
	}
	plan := d.guideAt(5, d.defaultCondition())
	if air := d.guideAirBetween(5, d.materialIDs[5]); air == nil || fixedText(*air, 1) != fixedText(plan.air, 1) {
		t.Errorf("空気量がガイド（%v）と違います: %v", plan.air, air)
	}

	// 1 m³ の量: ガイドと同じ条件なら、ガイドと同じ量になる
	same := predictionMix{base: d.predictionBases()[1], light: d.materialIDs[5], cement: d.materialIDs[1], ratio: *volumeRatio(plan.ratios), waterCement: 53.0 + 1.0/3, air: plan.air}
	units, ok := same.units()
	if !ok || len(units) != len(plan.units) {
		t.Fatalf("量: %v %d", ok, len(units))
	}
	for i, u := range units {
		if u.material.ID != plan.units[i].material.ID || !relClose(*u.kg, plan.units[i].kg) {
			t.Errorf("%s: %v、ガイドは %v", u.material.Name, *u.kg, plan.units[i].kg)
		}
	}
}

// 言われた空気量で計算した 1 m³ の量と材料費（手計算と同じ値）。
func TestPredictionRecipe(t *testing.T) {
	env, _, _ := newPredictEnv(t, nil)
	got := decodeChat(t, env.post(t, "", predictOp(map[string]any{"ratio": 5, "water_cement_pct": 52, "air_content_pct": 15.7})))
	want := `[section] 1 m³ の量と材料費
真珠岩パーライト | 1,051 L | 116
普通ポルトランドセメント | 317 kg | 317
水 | 165 kg | 165
AE剤 | 152 ml | 0.16
[paragraph] 材料費（税抜） 32,132 円/m³`
	if text := replyText(got); !strings.Contains(text, want) || !strings.Contains(text, "P:C=5:1、水セメント比 52%、空気量 15.7% の予測は") {
		t.Errorf("%s\n期待:\n%s", text, want)
	}
	if got.State.RecentMixIDs != nil && len(got.State.RecentMixIDs) != 0 {
		t.Errorf("直前の配合: %v", got.State.RecentMixIDs)
	}
}

func TestInterpretPredict(t *testing.T) {
	d := loadChatFixtureData(t)
	ratio := aiNumber("pc_ratio", 5, "none", "5:1")
	water := aiNumber("water_cement", 52, "percent", "52%")
	for name, c := range map[string]struct {
		utterance string
		over      map[string]any
		want      string // 操作の JSON。空は読み取れない
	}{
		"比と水セメント比":  {"P:C=5:1、水セメント比 52%", map[string]any{"numbers": []any{ratio, water}}, `{"type":"predict_mix","water_cement_pct":52,"ratio":5}`},
		"全角":        {"Ｐ：Ｃ＝５：１、水セメント比５２％", map[string]any{"numbers": []any{ratio, water}}, `{"type":"predict_mix","water_cement_pct":52,"ratio":5}`},
		"養生と材齢":     {"P:C=5:1、気中 7 日", map[string]any{"numbers": []any{ratio, aiNumber("age", 7, "days", "7 日")}, "curing": "air"}, `{"type":"predict_mix","curing_id":2,"age_days":7,"ratio":5}`},
		"空気量 0%":    {"P:C=5:1、空気量 0%", map[string]any{"numbers": []any{ratio, aiNumber("air", 0, "percent", "0%")}}, `{"type":"predict_mix","air_content_pct":0,"ratio":5}`},
		"比がない":      {"水セメント比 52% なら", map[string]any{"numbers": []any{water}}, `{"type":"predict_mix","water_cement_pct":52}`},
		"条件がない":     {"強度を予測して", map[string]any{}, `{"type":"predict_mix"}`},
		"B:C はビーズ":  {"B:C=5:1 なら", map[string]any{"numbers": []any{ratio}}, `{"type":"predict_mix","material_ids":[11],"ratio":5}`},
		"ビーズの名前":    {"ビーズで 5:1 なら", map[string]any{"numbers": []any{ratio}, "material_keys": []string{"mat11"}}, `{"type":"predict_mix","material_ids":[11],"ratio":5}`},
		"同じ比の登録の配合": {"P:C=6:1 で水セメント比 52%", map[string]any{"numbers": []any{aiNumber("pc_ratio", 6, "none", "6:1"), water}, "mix_keys": []string{"m1"}}, `{"type":"predict_mix","water_cement_pct":52,"ratio":6}`},

		"比を落とした":          {"P:C=5:1、水セメント比 52%", map[string]any{"numbers": []any{water}}, ""},
		"比が 2 つ":          {"5:1 と 6:1 なら", map[string]any{"numbers": []any{ratio, aiNumber("pc_ratio", 6, "none", "6:1")}}, ""},
		"逆の比":             {"C:P=5:1 なら", map[string]any{"numbers": []any{ratio}}, ""},
		"B:C にパーライト":      {"B:C=5:1 なら", map[string]any{"numbers": []any{ratio}, "material_keys": []string{"mat5"}}, ""},
		"P:C にビーズ":        {"P:C=5:1 なら", map[string]any{"numbers": []any{ratio}, "material_keys": []string{"mat11"}}, ""},
		"比と違う登録の配合":       {"P:C=5:1 なら", map[string]any{"numbers": []any{ratio}, "mix_keys": []string{"m1"}}, ""},
		"比がなく、登録の配合だけ":    {"ビーズコンクリートで水セメント比 52%", map[string]any{"numbers": []any{water}, "mix_keys": []string{"m4"}}, ""},
		"予測に使えない材料（砂）":    {"5:1 で砂を入れたら", map[string]any{"numbers": []any{ratio}, "material_keys": []string{"mat3"}}, ""},
		"セメントが 2 つ":       {"5:1 で普通と早強", map[string]any{"numbers": []any{ratio}, "material_keys": []string{"mat1", "mat7"}}, ""},
		"予測に使えない数":        {"5:1 で強度 1 以上", map[string]any{"numbers": []any{ratio, aiNumber("strength_min", 1, "none", "強度 1 以上")}}, ""},
		"学習していない材齢":       {"5:1 で 14 日", map[string]any{"numbers": []any{ratio, aiNumber("age", 14, "days", "14 日")}}, ""},
		"水セメント比と空気量の取り違え": {"5:1、水セメント比 52%、空気量 20%", map[string]any{"numbers": []any{ratio, aiNumber("water_cement", 20, "percent", "20%"), aiNumber("air", 52, "percent", "52%")}}, ""},
	} {
		c.over["action"] = opPredictMix
		got, err := interpretWith(t, d, c.utterance, c.over)
		if c.want == "" {
			if err == nil {
				t.Errorf("%s: 通りました: %s %s", name, got.kind, mustJSON(t, got.op))
			}
			continue
		}
		if err != nil || got.op == nil || string(mustJSON(t, got.op)) != c.want {
			t.Errorf("%s: %s %v、期待 %s", name, mustJSON(t, got.op), err, c.want)
		}
	}
	// ほかの操作では、予測だけの数を使わない
	if got, err := interpretWith(t, d, "水セメント比 52%", map[string]any{"action": opLookupMixes, "mix_keys": []string{"m1"}, "numbers": []any{water}}); err == nil {
		t.Errorf("通りました: %+v", got)
	}
}

func TestValidatePredictOp(t *testing.T) {
	d := loadChatFixtureData(t)
	for name, op := range map[string]chatOp{
		"比が 0":       {Ratio: fp(0)},
		"比が 100":     {Ratio: fp(100)},
		"水セメント比が負":   {Ratio: fp(5), WaterCementPct: fp(-1)},
		"空気量が 100":   {Ratio: fp(5), AirContentPct: fp(100)},
		"知らない材料":     {Ratio: fp(5), MaterialIDs: []int{999}},
		"骨材でない材料":    {Ratio: fp(5), MaterialIDs: []int{3}},
		"骨材が 2 つ":    {Ratio: fp(5), MaterialIDs: []int{5, 8}},
		"学習していない養生":  {Ratio: fp(5), CuringID: intPtr(3)},
		"ない材齢":       {Ratio: fp(5), AgeDays: intPtr(14)},
		"知らない種類":     {Ratio: fp(5), TypeID: intPtr(9)},
		"ほかの操作の項目":   {Ratio: fp(5), StrengthMin: fp(1)},
		"配合の id が付く": {Ratio: fp(5), MixIDs: []int{1}},
	} {
		op.Type = opPredictMix
		if d.validateOp(op) == nil {
			t.Errorf("%s: 通りました", name)
		}
	}
	if d.validateOp(chatOp{Type: opSearchMixes, StrengthMin: fp(1), WaterCementPct: fp(50)}) == nil {
		t.Error("絞り込みに水セメント比が通りました")
	}
	if _, err := d.execute(newChatState(), chatOp{Type: opPredictMix, Ratio: fp(5)}); err == nil {
		t.Error("予測は execute では作れないはず")
	}
}

func TestPredictNotices(t *testing.T) {
	for _, c := range []struct {
		name   string
		op     map[string]any
		status int // predictor の応答の状態
		want   string
	}{
		{"条件がない", map[string]any{}, 0, "比が決まっていないので、予測できません。P:C（パーライトとセメントの容積比）を決めてください。"},
		{"水セメント比と空気量だけ", map[string]any{"water_cement_pct": 52, "air_content_pct": 20}, 0, "水セメント比と空気量だけでは、予測できません。P:C（パーライトとセメントの容積比）も決めてください。"},
		{"ビーズ", map[string]any{"water_cement_pct": 34, "material_ids": []int{11}}, 0, "水セメント比だけでは、予測できません。B:C（ビーズとセメントの容積比）も決めてください。"},
		{"黒曜石で空気量がない", map[string]any{"ratio": 5, "water_cement_pct": 52, "material_ids": []int{8}}, 0, "P:Cと水セメント比だけでは、予測できません。空気量も決めてください。この条件では、9.6〜24.4% が学習した範囲です。登録配合の P:C=3:1（黒曜石パーライト）は 5% です。"},
		{"黒曜石で、比が学習した範囲の外", map[string]any{"ratio": 8, "material_ids": []int{8}}, 0, "P:Cだけでは、予測できません。空気量も決めてください。この条件では、どの空気量でも学習した範囲の外です。登録配合の P:C=3:1（黒曜石パーライト）は 5% です。"},
		{"ビーズで空気量がない", map[string]any{"ratio": 5, "material_ids": []int{11}}, 0, "B:Cだけでは、予測できません。空気量も決めてください。この条件では、13.1〜27.5% が学習した範囲です。登録配合の B:C=4.5:1（発泡スチロールビーズ（50倍））は 17.6% です。"},
		{"断熱でない種類", map[string]any{"ratio": 5, "type_id": 2}, 0, textPredictionType},
		{"学習していない材料", map[string]any{"ratio": 5}, http.StatusBadRequest, textPredictionUnknown + textPredictionLearned},
	} {
		env, fake, _ := newPredictEnv(t, nil)
		fake.status["/predict"] = c.status
		got := decodeChat(t, env.post(t, "", predictOp(c.op)))
		if got.Reply.Kind != kindClarify || !strings.HasPrefix(got.Reply.Headline+got.Reply.Detail, c.want) {
			t.Errorf("%s: %s %q %q", c.name, got.Reply.Kind, got.Reply.Headline, got.Reply.Detail)
		}
		if c.name == "ビーズ" && (len(got.Reply.Actions) != 1 || got.Reply.Actions[0].Label != "B:C=4.5:1、水セメント比 34% で予測する") {
			t.Errorf("ビーズのボタン: %+v", got.Reply.Actions)
		}
		if c.name == "黒曜石で、比が学習した範囲の外" && len(got.Reply.Actions) != 0 {
			t.Errorf("範囲の外にしかならないボタン: %+v", got.Reply.Actions)
		}
	}
	// 空気量を聞き返すボタンと、空気量を言ったとき・登録の配合と同じ比のときは、予測する
	env, _, service := newPredictEnv(t, nil)
	asked := decodeChat(t, env.post(t, "", predictOp(map[string]any{"ratio": 5, "material_ids": []int{8}})))
	if len(asked.Reply.Actions) != 1 || asked.Reply.Actions[0].Label != "P:C=5:1、空気量 9% で予測する" {
		t.Fatalf("空気量のボタン: %+v", asked.Reply.Actions)
	}
	if got := decodeChat(t, env.post(t, "", map[string]any{"v": 1, "input": map[string]any{"type": "op", "op": asked.Reply.Actions[0].Op}})); got.Reply.Kind != kindPrediction {
		t.Errorf("空気量のボタンを押したあと: %s", got.Reply.Kind)
	}
	if got := decodeChat(t, env.post(t, "", predictOp(map[string]any{"ratio": 4.5, "material_ids": []int{11}}))); got.Reply.Kind != kindPrediction || !strings.Contains(strings.Join(got.Reply.Premise, ""), "空気量 17.6%") {
		t.Errorf("登録の配合と同じ比: %s %v", got.Reply.Kind, got.Reply.Premise)
	}
	// 学習した範囲が分からないとき（モデルを使えない）は、登録の配合の値だけを示す
	service.model.forget()
	service.basis.forget()
	service.store = &memoryPredictions{}
	unknown := decodeChat(t, env.post(t, "", predictOp(map[string]any{"ratio": 5, "material_ids": []int{8}})))
	if unknown.Reply.Detail != "空気量も決めてください。登録配合の P:C=3:1（黒曜石パーライト）は 5% です。" ||
		len(unknown.Reply.Actions) != 1 || unknown.Reply.Actions[0].Label != "P:C=5:1、空気量 5% で予測する" {
		t.Errorf("範囲が分からないとき: %s %+v", unknown.Reply.Detail, unknown.Reply.Actions)
	}
	for _, text := range []string{
		textPredictionDown + textPredictionRetry, textPredictionTooFast + textPredictionRetry, textPredictionUnknown + textPredictionLearned,
	} {
		if problems := copyProblems(text, "予測"); len(problems) > 0 {
			t.Errorf("%q: %v", text, problems)
		}
	}
}

// 聞き返しに出す空気量の両端は、学習した範囲に入り、0.1 外へ出すと範囲の外になる。
func TestAirWithinLearnedRange(t *testing.T) {
	d := loadChatFixtureData(t)
	var learned map[string]map[string][2]float64
	if err := json.Unmarshal([]byte(learnedRangesJSON), &learned); err != nil {
		t.Fatal(err)
	}
	inside := func(mix predictionMix, air float64, ranges map[string][2]float64) bool {
		mix.air = air
		units, ok := mix.units()
		if !ok {
			t.Fatal("量を計算できません")
		}
		bulk := *units[0].kg / num(mix.light.BulkDensityKgPerL)
		within := func(v float64, r [2]float64) bool { return v >= r[0] && v <= r[1] }
		return within(air, ranges["air_pct"]) && within(bulk, ranges["aggregate_bulk_l"])
	}
	found := 0
	for id, waters := range map[int][]float64{8: {42, 50, 60}, 11: {29, 36, 44}} {
		ranges := learned[d.materialIDs[id].Name]
		for ratio := ranges["volume_ratio"][0]; ratio <= ranges["volume_ratio"][1]; ratio += 0.2 {
			for _, water := range waters {
				mix, ok := d.predictionMixOf(chatOp{Type: opPredictMix, Ratio: fp(round1(ratio)), WaterCementPct: fp(water), MaterialIDs: []int{id}})
				if !ok {
					t.Fatal("配合を作れません")
				}
				low, high, ok := mix.airWithin(ranges)
				if !ok {
					continue
				}
				found++
				if !inside(mix, low, ranges) || !inside(mix, high, ranges) || inside(mix, low-0.1, ranges) || inside(mix, high+0.1, ranges) {
					t.Errorf("材料 %d 比 %.1f 水セメント比 %.0f: %.1f〜%.1f", id, ratio, water, low, high)
				}
				if air := nearestAir(mix.base.mix.AirContentPct, low, high); !inside(mix, air, ranges) {
					t.Errorf("材料 %d 比 %.1f 水セメント比 %.0f: ボタンの空気量 %.1f", id, ratio, water, air)
				}
			}
		}
	}
	if found < 50 {
		t.Errorf("確かめた条件が少なすぎます: %d", found)
	}
}

// predictor が使えないときは、しばらくしてからの案内と、同じ操作のボタンを返す。ほかの回答は動き、直ればボタンで予測できる。
func TestPredictWithoutPredictor(t *testing.T) {
	numbers := []any{aiNumber("pc_ratio", 5, "none", "5:1")}
	env, fake, service := newPredictEnv(t, scripted(aiOutput(t, map[string]any{"action": opPredictMix, "numbers": numbers})))
	url := service.predictor.baseURL
	service.predictor.baseURL = "http://127.0.0.1:1"
	down := decodeChat(t, env.post(t, "u1", textTurn("P:C=5:1 なら？")))
	if text := replyText(down); down.Reply.Kind != kindPredictionDown || down.Quota == nil ||
		text != textPredictionDown+textPredictionRetry+"\n読み取り: P:C 5:1\nボタン: もう一度予測する" {
		t.Fatalf("%s\n%s", down.Reply.Kind, text)
	}
	if strings.Contains(env.logs.text(), "127.0.0.1") {
		t.Errorf("ログに接続先が出ています: %s", env.logs.text())
	}
	if got := decodeChat(t, env.post(t, "", opTurn(map[string]any{"type": opSearchMixes, "strength_min": 1}))); got.Reply.Kind != kindSearchResult {
		t.Errorf("ほかの回答: %s", got.Reply.Kind)
	}
	service.predictor.baseURL = url
	retry := map[string]any{"v": 1, "input": map[string]any{"type": "op", "op": down.Reply.Actions[0].Op}, "state": down.State}
	if got := decodeChat(t, env.post(t, "", retry)); got.Reply.Kind != kindPrediction || fake.calls["/predict"] != 1 {
		t.Errorf("直ったあと: %s %v", got.Reply.Kind, fake.calls)
	}

	// 予測が未設定（PREDICTOR_URL がない）
	env = newChatEnv(t, nil, 20, 100)
	if got := decodeChat(t, env.post(t, "", predictOp(map[string]any{"ratio": 5}))); got.Reply.Kind != kindPredictionDown {
		t.Errorf("未設定: %s", got.Reply.Kind)
	}
}

// 期限を過ぎたら待たずに返す。計算は続いて結果を覚えるので、次は計算し直さない。
func TestPredictionTimeout(t *testing.T) {
	unblock := make(chan struct{})
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		<-unblock
		_, _ = io.WriteString(w, predictedInside)
	}))
	t.Cleanup(server.Close)
	db := &memoryPredictions{basis: predictionBasis{Model: &PredictionModel{ID: 1, Model: json.RawMessage(`{}`)}}}
	service := newPredictionService(db, newPredictorClient(server.URL), t.Logf)
	ref := newFixtureStore(t).reference
	mix := predictorMix{"真珠岩パーライト", "普通ポルトランドセメント", 5, 52, 18.7}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := service.predict(ctx, "a", ref, mix); !errors.Is(err, errPredictionUnavailable) || providerReason(err) != "timeout" {
		t.Fatalf("時間切れ = %v", err)
	}
	close(unblock)
	// 同じ条件の計算が続いていれば、その結果を待つ（別の人の要求として）
	if result, err := service.predict(t.Context(), "b", ref, mix); err != nil || len(result.Predictions) != 3 || calls != 1 {
		t.Errorf("続き = %d 件, %v, 呼び出し %d 回", len(result.Predictions), err, calls)
	}
}

// 計算は、接続元ごとに 1 分 6 回、全体で 1 分 20 回まで。覚えている結果は数えない。
func TestPredictionLimits(t *testing.T) {
	env, fake, _ := newPredictEnv(t, scripted(aiOutput(t, map[string]any{"action": opPredictMix, "numbers": []any{aiNumber("pc_ratio", 5.5, "none", "5.5:1")}})))
	ask := func(client string, water int) *httptest.ResponseRecorder {
		req := newJSONRequest(predictOp(map[string]any{"ratio": 5, "water_cement_pct": water}), "")
		req.Header.Set("X-Mixsim-Client", client)
		return serve(env.handler, req)
	}
	for i := range chatPerUserPerMinute {
		if got := ask("10.0.0.1", 50+i); got.Code != http.StatusOK {
			t.Fatalf("%d 回目 = %d %s", i+1, got.Code, got.Body)
		}
	}
	over := ask("10.0.0.1", 60)
	if over.Code != http.StatusTooManyRequests || errorCode(t, over) != codeTooFast || over.Header().Get("Retry-After") != "60" {
		t.Errorf("7 回目 = %d %s", over.Code, over.Body)
	}
	if got := ask("10.0.0.1", 50); got.Code != http.StatusOK || fake.calls["/predict"] != chatPerUserPerMinute {
		t.Errorf("覚えている結果 = %d、計算 %d 回", got.Code, fake.calls["/predict"])
	}
	// POST /api/predictions も、同じ数で数える
	api := httptest.NewRequest(http.MethodPost, "/api/predictions", strings.NewReader(strings.Replace(validPrediction, "52", "61", 1)))
	api.Header.Set("Content-Type", "application/json")
	api.Header.Set("X-Mixsim-Client", "10.0.0.1")
	if got := serve(env.handler, api); got.Code != http.StatusTooManyRequests || got.Header().Get("Retry-After") != "60" {
		t.Errorf("POST /api/predictions = %d %s", got.Code, got.Body)
	}
	// 接続元を変えても、全体の上限で止まる
	for i := range predictionAllPerMinute - chatPerUserPerMinute {
		if got := ask("10.0.1."+itoa(i), 100+i); got.Code != http.StatusOK {
			t.Fatalf("別の接続元 %d = %d %s", i, got.Code, got.Body)
		}
	}
	if got := ask("10.0.2.1", 200); got.Code != http.StatusTooManyRequests {
		t.Errorf("全体の上限の次 = %d", got.Code)
	}
	// 自由入力は AI の回数を使ったあとなので、断らずに案内とボタンを返す
	if got := decodeChat(t, env.post(t, "u1", textTurn("P:C=5.5:1 なら？"))); got.Reply.Kind != kindPredictionDown || got.Reply.Headline != textPredictionTooFast || len(got.Reply.Actions) != 1 {
		t.Errorf("自由入力: %s", replyText(got))
	}
	env.clock.advance(time.Minute)
	if got := ask("10.0.0.1", 60); got.Code != http.StatusOK {
		t.Errorf("1 分後 = %d %s", got.Code, got.Body)
	}
}

// 覚える条件の数には上限がある。
func TestPredictionResultsAreBounded(t *testing.T) {
	service := newPredictionService(&memoryPredictions{}, nil, t.Logf)
	for i := range maxRememberedPredictions + 10 {
		service.entryOf(resultKey{mix: predictorMix{VolumeRatio: float64(i)}})
	}
	if len(service.results) != maxRememberedPredictions {
		t.Errorf("覚えた数 = %d", len(service.results))
	}
}

// ガイドの途中で予測を聞いても、設計はそのままで、続きに戻れる。
func TestPredictInGuide(t *testing.T) {
	env, _, _ := newPredictEnv(t, nil)
	started := decodeChat(t, env.post(t, "", opTurn(map[string]any{"type": opStartGuide, "conductivity_max": 0.1})))
	body := predictOp(map[string]any{"ratio": 5})
	body["state"] = started.State
	got := decodeChat(t, env.post(t, "", body))
	if got.Reply.Kind != kindPrediction || got.State.Design == nil || len(got.Reply.Actions) != 1 || got.Reply.Actions[0].Op.Type != opGuideResume || len(got.Trail) == 0 {
		t.Errorf("ガイドの途中: %s %+v", got.Reply.Kind, got.Reply.Actions)
	}
}
