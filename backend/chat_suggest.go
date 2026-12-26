package main

// チャットの配合の提案（suggest_mixes）。目標（熱伝導率の上限・圧縮強度の下限）から、登録にない断熱コンクリートの配合を 3 つまで出す（docs/api.md「配合の提案」）。
//   - 学習した範囲の中だけで、比・水セメント比・空気量の組（格子）を作り、まとめて予測させて（predictions.go の predictGrids）、目標と材料費で選ぶ。
//   - 量と材料費は、予測の回答（predict_mix）と同じ計算（predictionMix.units）。提案のボタンで予測に戻しても、同じ値になる。

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
)

const (
	// 格子の刻み。水セメント比を 1% 刻みにすると、応答が骨材 1 つで 1 MB の上限（predictorMaxResponse）に届く
	suggestRatioStep = 0.1
	suggestWaterStep = 2.0
	suggestAirStep   = 1.0

	maxSuggestions = 3
	// 同じ骨材で、比の差がこれより小さい配合は、似た物として 1 つだけ出す
	suggestRatioGap = 0.5
)

const (
	textSuggestNoTarget  = "目標が決まっていないので、提案できません。"
	textSuggestAskTarget = "熱伝導率の上限か、圧縮強度の下限を決めてください。"
	textSuggestType      = "断熱コンクリートの目標を入れて、聞いてください。"
	labelSuggest         = "この目標で、新しい配合を提案する"
)

/* ---------- 目標 ---------- */

func targetsOf(op chatOp) guideTargets {
	return guideTargets{conductivity: op.ConductivityMax, strength: op.StrengthMin}
}

func (t guideTargets) any() bool { return t.conductivity != nil || t.strength != nil }

// without は、key の目標を外したもの。
func (t guideTargets) without(key string) guideTargets {
	if key == metricStrength {
		return guideTargets{conductivity: t.conductivity}
	}
	return guideTargets{strength: t.strength}
}

func (t guideTargets) with(key string, value float64) guideTargets {
	if key == metricStrength {
		t.strength = &value
	} else {
		t.conductivity = &value
	}
	return t
}

func (t guideTargets) metBy(strength, conductivity float64) bool {
	return (t.strength == nil || strength >= *t.strength-planEpsilon) && (t.conductivity == nil || conductivity <= *t.conductivity+planEpsilon)
}

func (t guideTargets) understood() (items []chatUnderstood) {
	if t.conductivity != nil {
		items = append(items, chatUnderstood{Label: "熱伝導率", Text: numberText(*t.conductivity) + " 以下"})
	}
	if t.strength != nil {
		items = append(items, chatUnderstood{Label: "圧縮強度", Text: numberText(*t.strength) + " 以上"})
	}
	return items
}

// text は、目標の文（「熱伝導率 0.1 以下、圧縮強度 1.5 以上」）。
func (t guideTargets) text() string {
	var parts []string
	for _, item := range t.understood() {
		parts = append(parts, item.Label+" "+item.Text)
	}
	return strings.Join(parts, "、")
}

/* ---------- 操作 ---------- */

func (d *chatData) validateSuggestOp(op chatOp) error {
	if !onlyUses(op, func(o *chatOp) {
		o.ConductivityMax, o.StrengthMin, o.MaterialIDs, o.TypeID, o.CuringID, o.AgeDays = nil, nil, nil, nil, nil, nil
	}) || !d.validPredictionBase(op) || !finitePositive(op.ConductivityMax, 10) || !finitePositive(op.StrengthMin, 1000) {
		return errChatOp
	}
	return nil
}

// suggestAction は、登録に合う配合がないときの、提案のボタン。断熱コンクリートの目標（熱伝導率の上限か、種類の指定）でないときと、予測が未設定のとき（押しても提案できない）は ok=false。
func (d *chatData) suggestAction(t guideTargets, typeID, curingID, ageDays *int) (action chatAction, ok bool) {
	insulating := t.conductivity != nil && typeID == nil || typeID != nil && *typeID == guideTypeID
	op := chatOp{Type: opSuggestMixes, ConductivityMax: t.conductivity, StrengthMin: t.strength, CuringID: curingID, AgeDays: ageDays}
	if !d.canPredict || !insulating || !t.any() || d.validateOp(op) != nil {
		return chatAction{}, false
	}
	return chatAction{Label: labelSuggest, Op: op}, true
}

/* ---------- 格子 ---------- */

// suggestSource は、格子を作る軽量骨材とセメント。セメント（指定がなければ）と混和剤の割合は、その骨材の登録の配合と同じ。
type suggestSource struct {
	light, cement *Material
	bases         []predictionBase
}

// suggestSources は、探す骨材（指定がなければ、登録の断熱コンクリートの骨材の全部）。
func (d *chatData) suggestSources(op chatOp) []suggestSource {
	light, cement := d.predictionMaterials(op)
	bases := d.predictionBases()
	var sources []suggestSource
	for _, b := range bases {
		if light != nil && b.light.ID != light.ID || slices.ContainsFunc(sources, func(s suggestSource) bool { return s.light.ID == b.light.ID }) {
			continue
		}
		source := suggestSource{light: b.light, cement: b.cement, bases: bases}
		if cement != nil {
			source.cement = cement
		}
		sources = append(sources, source)
	}
	return sources
}

// mixOf は、格子の 1 つの配合。元にする登録の配合は、予測（predictionMixOf）と同じ選び方。
func (d *chatData) mixOf(s suggestSource, ratio, waterCement, air float64) predictionMix {
	base, _ := d.nearestBase(s.bases, s.light, ratio)
	return predictionMix{base: base, light: s.light, cement: s.cement, ratio: ratio, waterCement: waterCement, air: air}
}

// suggestGrid は、学習した範囲の中の、比・水セメント比・空気量の組。1 m³ のかさ容積も、範囲に入る物だけ（airWithin）。
func (d *chatData) suggestGrid(s suggestSource, learned map[string][2]float64) [][3]float64 {
	if learned == nil {
		return nil
	}
	var grid [][3]float64
	water := learned["water_cement_pct"]
	for _, ratio := range stepsWithin(learned["volume_ratio"][0], learned["volume_ratio"][1], suggestRatioStep) {
		for w := math.Ceil(water[0]); w <= water[1]; w += suggestWaterStep {
			low, high, ok := d.mixOf(s, ratio, w, 0).airWithin(learned)
			if !ok {
				continue
			}
			for _, air := range stepsWithin(low, high, suggestAirStep) {
				grid = append(grid, [3]float64{ratio, w, air})
			}
		}
	}
	return grid
}

// stepsWithin は、low〜high の中の、step の倍数（小さい順。小数 1 桁）。
func stepsWithin(low, high, step float64) (values []float64) {
	const slack = 1e-9 // 3.6 ÷ 0.1 のような、計算の誤差で端を落とすのを防ぐ
	for i := math.Ceil(low/step - slack); i <= high/step+slack; i++ {
		values = append(values, round1(i*step))
	}
	return values
}

/* ---------- 選び方 ---------- */

type suggestion struct {
	mix                    predictionMix
	strength, conductivity predictedRange
	cost                   float64
	sure                   bool // 95% の幅の悪い側でも、目標に届く
}

// chooseSuggestions は、予測値が目標に届く配合から、3 つまで選ぶ。幅の悪い側でも届く物が先で、それぞれ材料費の安い順。found は、届いた配合の数。
func (d *chatData) chooseSuggestions(sources []suggestSource, grids [][]gridPoint, t guideTargets) (chosen []suggestion, found int) {
	var all []suggestion
	for i, source := range sources {
		for _, p := range grids[i] {
			if !t.metBy(p.strength.value, p.conductivity.value) {
				continue
			}
			mix := d.mixOf(source, p.ratio, p.waterCement, p.air)
			units, ok := mix.units()
			if !ok {
				continue
			}
			cost, _ := costPerM3(units)
			all = append(all, suggestion{
				mix: mix, strength: p.strength, conductivity: p.conductivity, cost: cost,
				sure: t.metBy(p.strength.low, p.conductivity.high),
			})
		}
	}
	slices.SortStableFunc(all, func(a, b suggestion) int {
		if a.sure != b.sure {
			if a.sure {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.cost, b.cost)
	})
	for _, s := range all {
		similar := slices.ContainsFunc(chosen, func(c suggestion) bool {
			return c.mix.light.ID == s.mix.light.ID && math.Abs(c.mix.ratio-s.mix.ratio) < suggestRatioGap-planEpsilon
		})
		if !similar {
			chosen = append(chosen, s)
		}
		if len(chosen) == maxSuggestions {
			break
		}
	}
	return chosen, len(all)
}

// reachOf は、目標 keep に届く配合の中で、key のいちばん良い予測値（なければ nil）。表示の桁へ、ゆるい側に丸める（その値を目標にすれば、必ず 1 つ以上届く）。
func reachOf(grids [][]gridPoint, key string, keep guideTargets) *float64 {
	var reach *float64
	for _, grid := range grids {
		for _, p := range grid {
			if !keep.metBy(p.strength.value, p.conductivity.value) {
				continue
			}
			value := p.conductivity.value
			better := reach == nil || value < *reach
			if key == metricStrength {
				value = p.strength.value
				better = reach == nil || value > *reach
			}
			if better {
				reach = &value
			}
		}
	}
	if reach == nil {
		return nil
	}
	if key == metricStrength {
		return ptrFloat(math.Floor(*reach*100) / 100)
	}
	return ptrFloat(math.Ceil(*reach*1000) / 1000)
}

/* ---------- 回答 ---------- */

// suggestTurn は、配合の提案の回答を作る。続けて予測しすぎなら *chatTooFast。いま予測できないときは、予測（predictTurn）と同じ案内。
func (s *server) suggestTurn(ctx context.Context, client string, d *chatData, op chatOp) (chatTurn, error) {
	if op.TypeID != nil && *op.TypeID != guideTypeID {
		return d.predictionNotice(op, kindClarify, textPredictionType, textSuggestType), nil
	}
	if !targetsOf(op).any() {
		return d.predictionNotice(op, kindClarify, textSuggestNoTarget, textSuggestAskTarget), nil
	}
	sources := d.suggestSources(op)
	if len(sources) == 0 {
		return s.predictionFailed(d, op, errUnpredictable)
	}
	if s.predictions == nil {
		return d.predictionDownTurn(op, textPredictionDown), nil
	}
	ctx, cancel := context.WithTimeout(ctx, predictionTimeout)
	defer cancel()
	ref, err := s.store.ReferenceData(ctx)
	if err != nil {
		return s.predictionFailed(d, op, err)
	}
	condition := d.conditionOf(op)
	curing := slices.IndexFunc(ref.CuringConditions, func(c CuringCondition) bool { return c.ID == condition.curingID })
	queries := make([]gridQuery, len(sources))
	for i, source := range sources {
		queries[i] = gridQuery{
			aggregate: source.light.Name, cement: source.cement.Name, curing: ref.CuringConditions[curing].Name, ageDays: condition.age,
			mixes: func(learned map[string][2]float64) [][3]float64 { return d.suggestGrid(source, learned) },
		}
	}
	grids, err := s.predictions.predictGrids(ctx, client, queries)
	if err == nil && !slices.ContainsFunc(grids, func(grid []gridPoint) bool { return len(grid) > 0 }) {
		err = errUnpredictable // どの骨材も学習していない
	}
	if err != nil {
		return s.predictionFailed(d, op, err)
	}
	return d.suggestionTurn(op, sources, grids), nil
}

// suggestionTurn は、提案の表とボタン。1 つも届かなければ、届く値の案内。
func (d *chatData) suggestionTurn(op chatOp, sources []suggestSource, grids [][]gridPoint) chatTurn {
	chosen, found := d.chooseSuggestions(sources, grids, targetsOf(op))
	predicted := 0
	for _, grid := range grids {
		predicted += len(grid)
	}
	turn := chatTurn{
		reply: emptyReply(kindSuggestions, ""), understood: d.predictionUnderstood(op), state: recentState(nil),
		steps: []chatStep{
			{Title: "学習した範囲の配合を作って、物性を予測する", Count: predicted},
			{Title: "目標に合う配合を選んで、材料費を計算する", Count: found},
		},
	}
	reply := &turn.reply
	if len(chosen) == 0 {
		reply.Premise = d.suggestPremise(op, nil)
		d.outOfReach(reply, op, grids)
		return turn
	}
	mixes := make([]predictionMix, 0, len(chosen))
	var unsure []string
	for _, s := range chosen {
		mixes = append(mixes, s.mix)
		if !s.sure {
			unsure = append(unsure, d.suggestionName(s.mix))
		}
	}
	reply.Premise = d.suggestPremise(op, mixes)
	reply.Headline = "目標に合う配合を " + itoa(len(chosen)) + " つ提案します。"
	if len(chosen) > 1 {
		reply.Detail = "1 m³ の材料費が安い順です。"
	}
	edge := strings.Join(unsure, "と") + "は、"
	switch len(unsure) {
	case 0:
	case len(chosen):
		edge = "どの配合も、"
		if len(chosen) == 1 {
			edge = "この配合は、"
		}
	default:
		reply.Detail = "幅の端でも目標に届く配合が先で、それぞれ材料費の安い順です。"
	}
	reply.Blocks = append(reply.Blocks, d.suggestionTable(chosen))
	if len(unsure) > 0 {
		reply.Blocks = append(reply.Blocks, chatBlock{Type: "note", ID: "suggestions_edge", Text: edge + "幅の端では目標に届かないことがあります。"})
	}
	reply.Blocks = append(reply.Blocks, chatBlock{Type: "note", ID: "suggestions_note", Text: "予測値の下は、95% の幅です。材料費は税抜です。"})
	condition := d.conditionOf(op)
	for _, s := range chosen {
		reply.Actions = append(reply.Actions, chatAction{Label: d.suggestionName(s.mix) + "の量と材料費を見る", Op: chatOp{
			Type: opPredictMix, MaterialIDs: []int{s.mix.light.ID, s.mix.cement.ID}, CuringID: intPtr(condition.curingID), AgeDays: intPtr(condition.age),
			Ratio: ptrFloat(s.mix.ratio), WaterCementPct: ptrFloat(s.mix.waterCement), AirContentPct: ptrFloat(s.mix.air),
		}})
	}
	return turn
}

// suggestionName は、提案の配合の呼び名（「P:C=5.2:1（真珠岩パーライト）」）。
func (d *chatData) suggestionName(m predictionMix) string {
	name, _ := d.ratioName(m.light)
	return name + "=" + plainNumber(m.ratio) + ":1（" + baseName(m.light) + "）"
}

func (d *chatData) suggestionTable(chosen []suggestion) chatBlock {
	columns := []chatColumn{
		{Key: "mix", Label: "配合", Align: "name"},
		{Key: metricStrength, Label: "圧縮強度の予測 (" + metricUnit(metricStrength) + ")", Align: "num"},
		{Key: metricConductivity, Label: d.metricHeading(metricConductivity) + " の予測 (" + metricUnit(metricConductivity) + ")", Align: "num"},
		{Key: metricCost, Label: "材料費 (" + metricUnit(metricCost) + ")", Align: "num"},
	}
	predicted := func(key string, r predictedRange) chatCell {
		cell := numberCell(r.value, metricText(key, &r.value))
		cell.Sub = metricText(key, &r.low) + "〜" + metricText(key, &r.high)
		return cell
	}
	rows := make([][]chatCell, len(chosen))
	for i, s := range chosen {
		rows[i] = []chatCell{
			{T: d.suggestionName(s.mix), Sub: "水セメント比 " + plainNumber(s.mix.waterCement) + "%・空気量 " + plainNumber(s.mix.air) + "%"},
			predicted(metricStrength, s.strength), predicted(metricConductivity, s.conductivity), costCell(s.cost),
		}
	}
	return table("suggestions", "配合の提案", columns, rows)
}

// suggestPremise は、養生・材齢、探した範囲、提案の配合に補った材料。
func (d *chatData) suggestPremise(op chatOp, mixes []predictionMix) []string {
	premise := []string{d.conditionLabel(d.conditionOf(op)), "学習した範囲の中だけで探しました"}
	_, cement := d.predictionMaterials(op)
	add := func(item string) {
		if !slices.Contains(premise, item) {
			premise = append(premise, item)
		}
	}
	for _, m := range mixes {
		if cement == nil {
			add(baseName(m.light) + "のセメントは" + d.materialLabel(m.cement))
		}
	}
	for _, m := range mixes {
		for _, item := range m.otherPremise() {
			add(item)
		}
	}
	return premise
}

// outOfReach は、目標に届く配合が 1 つもないとき。もう片方の目標を守って届く値と、その値に直すボタンを出す。
// どちらの目標も、もう片方がなくても届かないときは、片方ずつの届く値を出す。
func (d *chatData) outOfReach(reply *chatReply, op chatOp, grids [][]gridPoint) {
	t := targetsOf(op)
	reply.Headline = "学習した範囲では、" + t.text() + "の配合はありません。"
	both := t.strength != nil && t.conductivity != nil
	if both {
		reply.Headline = "学習した範囲では、両方を満たす配合はありません。"
	}
	metrics := []struct{ key, short, name, end string }{
		{metricStrength, "強度", "圧縮強度", "まで上げられます。"}, {metricConductivity, "熱伝導率", "熱伝導率", "まで下げられます。"},
	}
	add := func(label, detail string, next guideTargets) {
		o := op
		o.ConductivityMax, o.StrengthMin = next.conductivity, next.strength
		reply.Detail += detail
		reply.Actions = append(reply.Actions, chatAction{Label: label, Op: o})
	}
	for _, m := range metrics {
		keep := t.without(m.key)
		if t.limit(m.key) == nil {
			continue
		}
		if reach := reachOf(grids, m.key, keep); reach != nil {
			lead := ""
			if keep.any() {
				lead = keep.text() + "なら、"
			}
			add(m.short+"の目標を "+numberText(*reach)+" にする", lead+m.name+"は "+numberText(*reach)+" "+m.end, t.with(m.key, *reach))
		}
	}
	if len(reply.Actions) > 0 {
		return
	}
	for _, m := range metrics {
		reach := reachOf(grids, m.key, guideTargets{})
		next := guideTargets{}.with(m.key, *reach)
		add(next.text()+"で提案する", m.name+"は "+numberText(*reach)+" "+m.end, next)
	}
}
