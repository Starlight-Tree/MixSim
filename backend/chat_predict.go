package main

// チャットの予測（predict_mix）。断熱コンクリートの比（P:C・B:C）・水セメント比・空気量から、物性の予測値と 1 m³ の量を答える（docs/api.md「チャット」）。
//   - 予測値と幅は predictor（predictions.go）、量・材料費・文はここで作る。AI は、発話を操作に直すだけ。
//   - 言われない条件は、登録の配合から補い、補った値は必ず前提（premise）に出す。比と、手がかりの足りない空気量（askAir）は、補わずに聞き返す。

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
)

const (
	textPredictionDown    = "いまは、予測を使えません。"
	textPredictionTooFast = "続けて予測しすぎのため、いまは予測できません。"
	textPredictionRetry   = "しばらくしてから、もう一度試してください。"
	textPredictionUnknown = "この材料の組み合わせは、予測できません。"
	textPredictionLearned = "学習した軽量骨材とセメントだけを、予測できます。"
	textPredictionType    = "予測できるのは、断熱コンクリートだけです。"
	textPredictionNoRatio = "比が決まっていないので、予測できません。"
)

// 予測を答える物性の順と、properties の名前。
var predictionMetrics = []struct{ key, property string }{
	{metricStrength, measureStrengthProperty}, {metricConductivity, measureConductivityProp}, {metricGravity, measureGravityProperty},
}

// 比を聞き返すとき、直線の両端（guideAnchors）の間に出す P:C
const predictionMiddleRatio = 5.0

/* ---------- 操作の検査 ---------- */

func (d *chatData) validatePredictOp(op chatOp) error {
	if !onlyUses(op, func(o *chatOp) {
		o.MaterialIDs, o.TypeID, o.CuringID, o.AgeDays, o.Ratio, o.WaterCementPct, o.AirContentPct = nil, nil, nil, nil, nil, nil, nil
	}) || !d.validPredictionBase(op) {
		return errChatOp
	}
	// 範囲は POST /api/predictions と同じ
	below := func(v *float64, max float64) bool { return v == nil || (*v > 0 && *v < max) }
	if !below(op.Ratio, 100) || !below(op.WaterCementPct, 1000) || (op.AirContentPct != nil && !(*op.AirContentPct >= 0 && *op.AirContentPct < 100)) {
		return errChatOp
	}
	return nil
}

// validPredictionBase は、材料・種類・養生・材齢を検査する（配合の提案と同じ決まり）。
func (d *chatData) validPredictionBase(op chatOp) bool {
	// 軽量骨材とセメントを、多くても 1 つずつ
	lights, cements := 0, 0
	for _, id := range op.MaterialIDs {
		switch m := d.materialIDs[id]; {
		case m != nil && isLightweight(m):
			lights++
		case m != nil && isCement(m):
			cements++
		default:
			return false
		}
	}
	if lights > 1 || cements > 1 {
		return false
	}
	if op.TypeID != nil {
		if _, ok := d.typeNames[*op.TypeID]; !ok {
			return false
		}
	}
	if op.CuringID != nil && *op.CuringID != chatCuringWaterID && *op.CuringID != chatCuringAirID {
		return false
	}
	return op.AgeDays == nil || slices.Contains(d.ages, *op.AgeDays)
}

/* ---------- 言われた条件 ---------- */

// predictionMaterials は、操作で指定した軽量骨材とセメント（なければ nil）。
func (d *chatData) predictionMaterials(op chatOp) (light, cement *Material) {
	for _, id := range op.MaterialIDs {
		if m := d.materialIDs[id]; isLightweight(m) {
			light = m
		} else {
			cement = m
		}
	}
	return light, cement
}

// ratioName は、比の呼び名（P:C・B:C）と、その説明。骨材の指定がなければパーライト。
func (d *chatData) ratioName(light *Material) (name, meaning string) {
	kind := lightKinds[0]
	if light != nil {
		kind = d.lightKind(light)
	}
	symbol := lightSymbols[kind]
	if symbol == "" {
		symbol = "軽量骨材"
	}
	return symbol + ":C", kind + "とセメントの容積比"
}

// predictionNumbers は、言われた数値の条件。
func (d *chatData) predictionNumbers(op chatOp) []chatUnderstood {
	light, _ := d.predictionMaterials(op)
	name, _ := d.ratioName(light)
	var items []chatUnderstood
	if op.Ratio != nil {
		items = append(items, chatUnderstood{Label: name, Text: plainNumber(*op.Ratio) + ":1"})
	}
	if op.WaterCementPct != nil {
		items = append(items, chatUnderstood{Label: "水セメント比", Text: plainNumber(*op.WaterCementPct) + "%"})
	}
	if op.AirContentPct != nil {
		items = append(items, chatUnderstood{Label: "空気量", Text: plainNumber(*op.AirContentPct) + "%"})
	}
	return items
}

// predictionConditions は、言われた数値の条件の文（「P:C=5:1、水セメント比 52%」）。
func (d *chatData) predictionConditions(op chatOp) string {
	var parts []string
	for _, item := range d.predictionNumbers(op) {
		separator := " "
		if strings.HasSuffix(item.Label, ":C") {
			separator = "="
		}
		parts = append(parts, item.Label+separator+item.Text)
	}
	return strings.Join(parts, "、")
}

func (d *chatData) predictionUnderstood(op chatOp) []chatUnderstood {
	items := orEmpty(d.predictionNumbers(op))
	items = append(items, targetsOf(op).understood()...)
	if op.TypeID != nil {
		items = append(items, chatUnderstood{Label: "種類", Text: d.typeName(*op.TypeID)})
	}
	if len(op.MaterialIDs) > 0 {
		var names []string
		for _, m := range d.materialsOf(op.MaterialIDs) {
			names = append(names, d.materialLabel(m))
		}
		items = append(items, chatUnderstood{Label: "材料", Text: strings.Join(names, "、")})
	}
	if op.CuringID != nil || op.AgeDays != nil {
		items = append(items, d.understoodCondition(op))
	}
	return items
}

/* ---------- 言われない条件を補う ---------- */

// predictionBase は、言われない条件の元にする、登録の配合（断熱コンクリート）。
type predictionBase struct {
	mix           *Mix
	recipe        []chatRatio
	light, cement *Material
	ratio         float64 // P:C・B:C（表示と同じ小数 1 桁）
	waterCement   float64 // %
}

// predictionBases は、比と水セメント比が分かる、登録の断熱コンクリート。
func (d *chatData) predictionBases() []predictionBase {
	var bases []predictionBase
	for i := range d.mixes {
		if d.mixes[i].MixTypeID != guideTypeID {
			continue
		}
		b := predictionBase{mix: &d.mixes[i], recipe: d.recipeOf(&d.mixes[i])}
		var water, cement float64
		for _, item := range b.recipe {
			switch {
			case isLightweight(item.material):
				b.light = item.material
			case isCement(item.material):
				b.cement, cement = item.material, item.ratio
			case item.material.Name == "水":
				water = item.ratio
			}
		}
		ratio := volumeRatio(b.recipe)
		if ratio == nil || water == 0 || cement == 0 {
			continue
		}
		b.ratio, b.waterCement = round1(*ratio), round1(water/cement*100)
		bases = append(bases, b)
	}
	return bases
}

func round1(v float64) float64 { return jsRound(v*10) / 10 }

// predictionMix は、予測する配合。
type predictionMix struct {
	base                    predictionBase
	light, cement           *Material
	ratio, waterCement, air float64
	premise                 []string // 補った値
	sources                 []*Mix   // 補うのに使った登録の配合
	askAir                  bool     // 空気量を補わずに聞き返す（ガイドの直線がない骨材で、登録の配合と比が違う）
}

func (m predictionMix) input() predictorMix {
	return predictorMix{Aggregate: m.light.Name, Cement: m.cement.Name, VolumeRatio: m.ratio, WaterCementPct: m.waterCement, AirPct: m.air}
}

// predictionMixOf は、言われない条件を、比がいちばん近い登録の配合（骨材の指定がなければパーライト）で補う。補う元がなければ ok=false。
// 空気量だけは、ガイドの 2 配合の間なら、ガイドと同じ直線の値。直線は外へ延ばさず、外では近い登録の配合の値にする（強度が空気量で大きく変わるため）。
func (d *chatData) predictionMixOf(op chatOp) (mix predictionMix, ok bool) {
	mix.light, mix.cement = d.predictionMaterials(op)
	mix.ratio = *op.Ratio
	if mix.base, ok = d.nearestBase(d.predictionBases(), mix.light, mix.ratio); !ok {
		return mix, false
	}
	base := mix.base
	mix.sources = []*Mix{base.mix}
	near := "（近い登録配合の " + shortMixName(base.mix) + " と同じ値）"
	if mix.light == nil {
		mix.light = base.light
		mix.premise = append(mix.premise, d.materialLabel(mix.light))
	}
	if mix.cement == nil {
		mix.cement = base.cement
		mix.premise = append(mix.premise, d.materialLabel(mix.cement))
	}
	if op.WaterCementPct != nil {
		mix.waterCement = *op.WaterCementPct
	} else {
		mix.waterCement = base.waterCement
		mix.premise = append(mix.premise, "水セメント比 "+plainNumber(mix.waterCement)+"%"+near)
	}
	switch between := d.guideAirBetween(mix.ratio, mix.light); {
	case op.AirContentPct != nil:
		mix.air = *op.AirContentPct
	case between != nil:
		low, high, _ := d.guideEnds()
		mix.air = *between
		mix.premise = append(mix.premise, "空気量 "+fixedText(mix.air, 1)+"%（"+shortMixName(low)+" と "+shortMixName(high)+" の間の直線の値）")
		for _, end := range []*Mix{low, high} {
			if !slices.Contains(mix.sources, end) {
				mix.sources = append(mix.sources, end)
			}
		}
	default:
		mix.air = base.mix.AirContentPct
		mix.askAir = !d.guideCovers(mix.light) && base.ratio != mix.ratio
		mix.premise = append(mix.premise, "空気量 "+fixedText(mix.air, 1)+"%"+near)
	}
	mix.premise = append(mix.premise, mix.otherPremise()...)
	return mix, true
}

// otherPremise は、混和剤の割合の前提の文。
func (m predictionMix) otherPremise() (premise []string) {
	for _, item := range m.otherRatios() {
		premise = append(premise, item.material.Name+" セメントの "+plainNumber(item.ratio)+"%")
	}
	return premise
}

// nearestBase は、その軽量骨材（指定がなければパーライト）の登録の配合のうち、比がいちばん近いもの。
func (d *chatData) nearestBase(bases []predictionBase, light *Material, ratio float64) (nearest predictionBase, ok bool) {
	for _, b := range bases {
		if light == nil && d.lightKind(b.light) != lightKinds[0] || light != nil && b.light.ID != light.ID {
			continue
		}
		if !ok || math.Abs(b.ratio-ratio) < math.Abs(nearest.ratio-ratio) {
			nearest, ok = b, true
		}
	}
	return nearest, ok
}

// guideCovers は、ガイドの直線（2 配合の間）が使える骨材か。骨材の指定がなければ、直線があるかだけを見る。
func (d *chatData) guideCovers(light *Material) bool {
	low, _, ok := d.guideEnds()
	return ok && (light == nil || slices.ContainsFunc(low.Materials, func(i MixMaterial) bool { return i.MaterialID == light.ID }))
}

// guideAirBetween は、ガイドの 2 配合の間の直線の空気量（表示と同じ小数 1 桁）。比が間にないか、骨材が違えば nil。
func (d *chatData) guideAirBetween(ratio float64, light *Material) *float64 {
	if ratio <= guideAnchors[0].ratio || ratio >= guideAnchors[1].ratio {
		return nil
	}
	plan := d.guideAt(ratio, d.defaultCondition())
	if plan == nil || !plan.interpolated || !slices.ContainsFunc(plan.ratios, func(r chatRatio) bool { return r.material.ID == light.ID }) {
		return nil
	}
	return ptrFloat(round1(plan.air))
}

// otherRatios は、骨材・セメント・水のほかの材料（混和剤）の、セメント 100 に対する割合。
func (m predictionMix) otherRatios() []chatRatio {
	var cement float64
	for _, item := range m.base.recipe {
		if isCement(item.material) {
			cement = item.ratio
		}
	}
	var others []chatRatio
	for _, item := range m.base.recipe {
		if !isLightweight(item.material) && !isCement(item.material) && item.material.Name != "水" {
			others = append(others, chatRatio{material: item.material, ratio: item.ratio * 100 / cement})
		}
	}
	return others
}

// ratios は、セメントを 100 とした質量の比率（軽量骨材・セメント・水・混和剤の順）。
func (m predictionMix) ratios() []chatRatio {
	ratios := []chatRatio{
		{material: m.light, ratio: float64(m.ratio*100*cementLitresPerKg) * num(m.light.BulkDensityKgPerL)},
		{material: m.cement, ratio: 100},
	}
	for _, item := range m.base.recipe {
		if item.material.Name == "水" {
			ratios = append(ratios, chatRatio{material: item.material, ratio: m.waterCement})
		}
	}
	return append(ratios, m.otherRatios()...)
}

// units は、容積の合計が 1 m³ になる量（guideAt と同じ計算）。比重か単位容積質量の登録がない材料があれば ok=false。
func (m predictionMix) units() (units []chatUnit, ok bool) {
	ratios := m.ratios()
	var litres float64
	for _, r := range ratios {
		gravity := num(r.material.SpecificGravity)
		if gravity == 0 || r.ratio == 0 {
			return nil, false
		}
		litres += r.ratio / gravity
	}
	for _, r := range ratios {
		kg := float64(r.ratio*(1000-float64(m.air*10))) / litres
		units = append(units, chatUnit{material: r.material, kg: &kg})
	}
	return units, true
}

/* ---------- 回答 ---------- */

// predictTurn は、予測の回答を作る。続けて予測しすぎなら *chatTooFast。いま予測できないときは、その案内を返す（ほかの回答は、そのまま使える）。
func (s *server) predictTurn(ctx context.Context, client string, d *chatData, op chatOp) (chatTurn, error) {
	if op.TypeID != nil && *op.TypeID != guideTypeID {
		return d.predictionNotice(op, kindClarify, textPredictionType, "断熱コンクリートの P:C（パーライトとセメントの容積比）を入れて、聞いてください。"), nil
	}
	if op.Ratio == nil {
		return d.askPredictionRatio(op), nil
	}
	mix, ok := d.predictionMixOf(op)
	if !ok {
		return s.predictionFailed(d, op, errUnpredictable)
	}
	ctx, cancel := context.WithTimeout(ctx, predictionTimeout)
	defer cancel()
	if mix.askAir {
		return d.askPredictionAir(op, mix, s.predictions.learnedRange(ctx, mix.light.Name)), nil
	}
	if s.predictions == nil {
		return d.predictionDownTurn(op, textPredictionDown), nil
	}
	ref, err := s.store.ReferenceData(ctx)
	var result PredictionResult
	if err == nil {
		result, err = s.predictions.predict(ctx, client, ref, mix.input())
	}
	if err != nil {
		return s.predictionFailed(d, op, err)
	}
	return d.predictionTurn(op, mix, ref, result), nil
}

// predictionFailed は、予測に失敗したときの案内。続けて予測しすぎ（*chatTooFast）だけは、誤りのまま返す。
func (s *server) predictionFailed(d *chatData, op chatOp, err error) (chatTurn, error) {
	var fast *chatTooFast
	switch {
	case errors.As(err, &fast):
		return chatTurn{}, err
	case errors.Is(err, errUnpredictable):
		return d.predictionNotice(op, kindClarify, textPredictionUnknown, textPredictionLearned), nil
	}
	s.logf("チャット 予測できません reason=%s (%T)", providerReason(err), err)
	return d.predictionDownTurn(op, textPredictionDown), nil
}

// predictionNotice は、予測しなかったときの短い回答。
func (d *chatData) predictionNotice(op chatOp, kind, headline, detail string) chatTurn {
	turn := fixedTurn(recentState(nil), kind, headline)
	turn.reply.Detail = detail
	turn.understood = d.predictionUnderstood(op)
	return turn
}

// predictionDownTurn は、いま予測できないときの案内。同じ操作を送り直すボタンを付ける（AI の回数を使わない）。
func (d *chatData) predictionDownTurn(op chatOp, headline string) chatTurn {
	turn := d.predictionNotice(op, kindPredictionDown, headline, textPredictionRetry)
	label := "もう一度予測する"
	if op.Type == opSuggestMixes {
		label = "もう一度提案する"
	}
	turn.reply.Actions = []chatAction{{Label: label, Op: op}}
	return turn
}

// askPredictionRatio は、比がないとき。予測せずに聞き返し、比を足したボタンを出す。
func (d *chatData) askPredictionRatio(op chatOp) chatTurn {
	light, _ := d.predictionMaterials(op)
	name, meaning := d.ratioName(light)
	headline, also := textPredictionNoRatio, "を"
	if len(d.predictionNumbers(op)) > 0 {
		headline, also = d.notEnoughFor(op), "も"
	}
	turn := d.predictionNotice(op, kindClarify, headline, name+"（"+meaning+"）"+also+"決めてください。")
	// 直線で空気量を補える骨材は、両端とその間。ほかの骨材は、登録の配合の比だけ
	var ratios []float64
	if d.guideCovers(light) {
		ratios = []float64{guideAnchors[0].ratio, predictionMiddleRatio, guideAnchors[1].ratio}
	} else {
		for _, b := range d.predictionBases() {
			if light != nil && b.light.ID == light.ID {
				ratios = append(ratios, b.ratio)
			}
		}
	}
	for _, ratio := range ratios {
		next := op
		next.Ratio = ptrFloat(ratio)
		turn.reply.Actions = append(turn.reply.Actions, chatAction{Label: d.predictionConditions(next) + " で予測する", Op: next})
	}
	return turn
}

// notEnoughFor は、言われた数値の条件だけでは足りないときの文。
func (d *chatData) notEnoughFor(op chatOp) string {
	given := d.predictionNumbers(op)
	labels := make([]string, len(given))
	for i, item := range given {
		labels[i] = item.Label
	}
	return strings.Join(labels, "と") + "だけでは、予測できません。"
}

// askPredictionAir は、空気量の手がかりが足りないとき。比の違う登録の配合の値で補うと、強度が大きくずれるので、予測せずに聞き返す。
// 学習した範囲（learned）に入る空気量と、登録の配合の値を示す。ボタンは、範囲の中で登録の配合にいちばん近い値。
// 範囲に入る空気量がなければ、ボタンは付けない。範囲が分からなければ（learned が nil）、登録の配合の値のボタンだけ。
func (d *chatData) askPredictionAir(op chatOp, mix predictionMix, learned map[string][2]float64) chatTurn {
	registered := mix.base.mix.AirContentPct
	detail, air := "空気量も決めてください。", ptrFloat(registered)
	if learned != nil {
		if low, high, ok := mix.airWithin(learned); ok {
			detail += "この条件では、" + plainNumber(low) + "〜" + plainNumber(high) + "% が学習した範囲です。"
			air = ptrFloat(nearestAir(registered, low, high))
		} else {
			detail += "この条件では、どの空気量でも学習した範囲の外です。"
			air = nil
		}
	}
	name := shortMixName(mix.base.mix) + "（" + d.materialLabel(mix.light) + "）"
	turn := d.predictionNotice(op, kindClarify, d.notEnoughFor(op), detail+"登録配合の "+name+"は "+plainNumber(registered)+"% です。")
	if air != nil {
		next := op
		next.AirContentPct = air
		turn.reply.Actions = []chatAction{{Label: d.predictionConditions(next) + " で予測する", Op: next}}
	}
	return turn
}

// airWithin は、比と水セメント比を変えずに、学習した範囲に入る空気量（小数 1 桁。範囲の内側へ丸める）。入る値がなければ ok=false。
func (m predictionMix) airWithin(learned map[string][2]float64) (low, high float64, ok bool) {
	outside := func(key string, v float64) bool { return v < learned[key][0] || v > learned[key][1] }
	if outside("volume_ratio", m.ratio) || outside("water_cement_pct", m.waterCement) {
		return 0, 0, false
	}
	m.air = 0
	units, ok := m.units()
	if !ok {
		return 0, 0, false
	}
	// 軽量骨材（units の先頭）のかさ容積は、空気 0% のときの (1 − 空気量) 倍
	full := *units[0].kg / num(m.light.BulkDensityKgPerL)
	air, bulk := learned["air_pct"], learned["aggregate_bulk_l"]
	const slack = 1e-9 // 4.2 × 10 のような、計算の誤差で 1 目盛りずれるのを防ぐ
	low = math.Ceil(max(air[0], 100*(1-bulk[1]/full))*10-slack) / 10
	high = math.Floor(min(air[1], 100*(1-bulk[0]/full))*10+slack) / 10
	return low, high, low <= high
}

// nearestAir は、low〜high の中で、登録の配合の空気量にいちばん近い値。登録の値が範囲の外なら、きりのよい整数にする（整数が入らなければ端の値）。
func nearestAir(registered, low, high float64) float64 {
	switch {
	case registered < low:
		return min(math.Ceil(low), high)
	case registered > high:
		return max(math.Floor(high), low)
	}
	return registered
}

// predictionTurn は、予測値・幅・誤差の表と、1 m³ の量の回答。
func (d *chatData) predictionTurn(op chatOp, mix predictionMix, ref ReferenceData, result PredictionResult) chatTurn {
	condition := d.conditionOf(op)
	var rows [][]chatCell
	var spoken []string
	for _, metric := range predictionMetrics {
		property := slices.IndexFunc(ref.Properties, func(p Property) bool { return p.Name == metric.property })
		if property < 0 {
			continue
		}
		id := ref.Properties[property].ID
		value := slices.IndexFunc(result.Predictions, func(p PredictedValue) bool {
			return p.PropertyID == id && p.CuringConditionID == condition.curingID && p.AgeDays == condition.age
		})
		// 誤差の登録がある物性だけに、予測値を出す
		target := slices.IndexFunc(result.Model.Targets, func(t PredictionTarget) bool { return t.PropertyID == id })
		if value < 0 || target < 0 {
			continue
		}
		text := func(v float64) string { return metricText(metric.key, &v) }
		predicted, score := result.Predictions[value], result.Model.Targets[target]
		rows = append(rows, []chatCell{
			textCell(d.metricHeading(metric.key) + " (" + metricUnit(metric.key) + ")"),
			numberCell(predicted.Value, text(predicted.Value)),
			textCell(text(predicted.Low) + "〜" + text(predicted.High)),
			numberCell(score.MeanError, text(score.MeanError)+" ("+fixedText(score.MeanErrorPct, 1)+"%)"),
		})
		if metric.key != metricGravity {
			spoken = append(spoken, d.metricLabel(metric.key)+" "+text(predicted.Value))
		}
	}
	if len(rows) == 0 {
		return d.predictionNotice(op, kindClarify, "この養生と材齢は、予測できません。", "")
	}

	reply := emptyReply(kindPrediction, d.predictionConditions(op)+" の予測は、"+strings.Join(spoken, "、")+" です。")
	reply.Detail = d.conditionLabel(condition) + "の値です。"
	if len(result.OutOfRange) > 0 {
		reply.Headline = d.predictionConditions(op) + " は、学習した範囲の外です。"
		reply.Detail = "下の予測値は、あてになりません。" + reply.Detail
		reply.Blocks = append(reply.Blocks, d.outOfRangeBlock(mix.light, result.OutOfRange))
	}
	reply.Premise = orEmpty(mix.premise)
	learned := "架空の学習データ"
	if n := learnedMixes(result.Model); n > 0 {
		learned += " " + itoa(n) + " 配合"
	}
	reply.Blocks = append(reply.Blocks,
		table("predictions", "物性の予測", []chatColumn{
			{Key: "property", Label: "物性"},
			{Key: "value", Label: "予測値", Align: "num"},
			{Key: "range", Label: "95% の幅", Align: "num"},
			{Key: "error", Label: "モデルの誤差", Align: "num"},
		}, rows),
		chatBlock{Type: "note", ID: "prediction_note", Text: "モデルの誤差は、" + learned + "で確かめた、ずれの平均です。現実のコンクリートの精度ではありません。"},
	)
	steps := []chatStep{
		{Title: "近い登録配合を調べる", Count: len(d.predictionBases())},
		{Title: "物性を予測する", Count: len(rows)},
	}
	if units, ok := mix.units(); ok {
		plan := &chatPlan{mix: mix.base.mix, units: units}
		// 量に空欄がないので、必ず計算できる
		cost, _ := costPerM3(units)
		reply.Blocks = append(reply.Blocks, chatBlock{Type: "section", ID: "prediction_recipe", Title: "1 m³ の量と材料費", Children: []chatBlock{
			d.recipeTable(plan),
			{Type: "paragraph", ID: "prediction_cost", Title: "材料費（税抜）", Text: yenText(cost) + " " + metricUnit(metricCost)},
		}})
		packages := 0
		for _, u := range units {
			packages += len(u.material.Packages)
		}
		steps = append(steps, chatStep{Title: "材料の荷姿と単価を調べる", Count: packages})
		reply.NewMix = d.registrableMix(mix, units, learnedRanges(&result.Model)[mix.light.Name])
	}
	for _, source := range mix.sources {
		reply.Refs = append(reply.Refs, d.mixRef(source))
	}
	return chatTurn{reply: reply, understood: d.predictionUnderstood(op), steps: steps, state: recentState(nil)}
}

// registrableMix は、この配合を新しい配合として登録するときの値（measurements.go の newMixOf が受け付ける物）。学習した範囲の外と、もう登録がある配合は nil。
func (d *chatData) registrableMix(m predictionMix, units []chatUnit, learned map[string][2]float64) *chatNewMix {
	if learned == nil || len(m.newMixProblems(learned)) > 0 || slices.ContainsFunc(d.predictionBases(), func(b predictionBase) bool {
		return b.light.ID == m.light.ID && b.cement.ID == m.cement.ID && b.ratio == m.ratio && b.waterCement == m.waterCement && b.mix.AirContentPct == m.air
	}) {
		return nil
	}
	mix := &chatNewMix{AggregateID: m.light.ID, CementID: m.cement.ID, Ratio: m.ratio, WaterCementPct: m.waterCement, AirContentPct: m.air}
	for i, r := range m.ratios() {
		mix.Materials = append(mix.Materials, MixMaterial{MaterialID: r.material.ID, Ratio: round3(r.ratio), UnitKgPerM3: units[i].kg})
	}
	return mix
}

// learnedMixes は、モデルの学習に使った配合の数（読めなければ 0）。
func learnedMixes(model PredictionModel) int {
	var learned struct{ Mixes []json.RawMessage }
	if json.Unmarshal(model.Model, &learned) != nil {
		return 0
	}
	return len(learned.Mixes)
}

// outOfRangeBlock は、学習した範囲の外の項目と、その範囲。
func (d *chatData) outOfRangeBlock(light *Material, ranges []PredictionRange) chatBlock {
	name, _ := d.ratioName(light)
	items := make([]chatItem, len(ranges))
	for i, r := range ranges {
		term, unit, digits := r.Item, "", 3
		switch r.Item {
		case "volume_ratio":
			term, unit = name+"比", ":1"
		case "water_cement_pct":
			term, unit = "水セメント比", "%"
		case "air_content_pct":
			term, unit = "空気量", "%"
		case "aggregate_bulk_l":
			term, unit, digits = "軽量骨材のかさ容積", " L/m³", 1
		}
		text := func(v float64) string { return localeNumber(v, 0, digits) }
		low := text(r.Low)
		if r.Item == "volume_ratio" {
			low += unit
		}
		items[i] = chatItem{Term: term, Text: text(r.Value) + unit + "（学習した範囲は " + low + "〜" + text(r.High) + unit + "）"}
	}
	return chatBlock{Type: "warning", ID: "out_of_range", Title: "範囲の外の条件", Items: items}
}
