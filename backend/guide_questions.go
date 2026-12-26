package main

// ガイドの質問・候補の表・緩和案・直す項目・決めた内容。画面の JS（propose.ts）の文と並びと同じにする。
// 選択肢は、次の操作（op）をそのまま持つ（actions）。画面は、選ばれた op を、そのまま送り返す。

import (
	"slices"
	"strings"
)

// 回答の下のボタン・選択肢の group
const (
	groupChoice = "choice"
	groupFollow = "follow"
)

const followUpHint = "「もっと安く」「5 m³ にして」「熱伝導率 0.095 以下」のように書いてください。"

// 自由に答える欄の案内。答えは、画面が数値などから操作（guide_apply）にして送る
var stepPrompts = map[string]chatPrompt{
	stepInsulation: {"熱伝導率の上限（例: 0.095）", "「0.095」のように熱伝導率の数値を書くか、選んでください。"},
	stepStrength:   {"圧縮強度の下限（例: 1.2）", "「1.2」のように圧縮強度の数値を書くか、選んでください。"},
	stepQuantity:   {"例: 5 m³、20 m² を厚さ 50 mm", "「5 m³」「20 m² を厚さ 50 mm」「供試体 6 本」のように書いてください。面積は、厚さも要ります。"},
	stepSpare:      {"数値（%）", "「8」のように数値を書いてください。"},
	stepMixer:      {"数値（L）", "「100」のように数値を書いてください。"},
}

func (r *guideRun) question(step, question string, options []chatAction, prompt *chatPrompt, before []chatBlock, after string) chatTurn {
	reply := emptyReply(kindGuideQuestion, "")
	reply.Question = question
	reply.Detail = after
	if before != nil {
		reply.Blocks = before
	}
	reply.Actions = options
	reply.Prompt = prompt
	return r.turn(reply, step)
}

func choice(label, sub string, op chatOp) chatAction {
	return chatAction{Label: label, Sub: sub, Group: groupChoice, Op: op}
}

func follow(label string, op chatOp) chatAction {
	return chatAction{Label: label, Group: groupFollow, Op: op}
}

func promptOf(step string) *chatPrompt {
	p := stepPrompts[step]
	return &p
}

// targetOp は、目標を決める操作（nil は条件にしない）。
func conductivityOp(op *chatOp, v *float64) {
	if v == nil {
		op.NoConductivity = true
	} else {
		op.ConductivityMax = ptrFloat(*v)
	}
}

func strengthOp(op *chatOp, v *float64) {
	if v == nil {
		op.NoStrength = true
	} else {
		op.StrengthMin = ptrFloat(*v)
	}
}

func (d *chatData) guideRangeText() string {
	parts := make([]string, len(guideAnchors))
	for i, a := range guideAnchors {
		parts[i] = plainNumber(a.ratio) + ":1"
	}
	return strings.Join(parts, "〜")
}

func (d *chatData) strengthLimitOf(plans []*guidePlan) string {
	max := num(plans[0].strength)
	for _, p := range plans[1:] {
		if v := num(p.strength); v > max {
			max = v
		}
	}
	return metricText(metricStrength, ptrFloat(floorStrength(max)))
}

/* ---------- 質問 ---------- */

func (r *guideRun) askField() chatTurn {
	options := make([]chatAction, len(guideFields))
	for i, f := range guideFields {
		sub := ""
		if !f.ready {
			sub = "準備中"
		}
		options[i] = choice(f.name, sub, chatOp{Type: opGuideField, Field: f.name})
	}
	return r.question(stepField, "どの分野の配合ですか？", options, &chatPrompt{Hint: "分野を選んでください。"}, nil, "")
}

func (r *guideRun) askInsulation() chatTurn {
	all := r.d.guideAllPlans(r.cond(), r.design.TypeID)
	options := make([]chatAction, len(guideInsulationChoices))
	for i, c := range guideInsulationChoices {
		within := conductivityWithin(all, c.conductivity)
		rangeText := "熱伝導率は条件にしない"
		if c.conductivity != nil {
			rangeText = "熱伝導率 " + numberText(*c.conductivity) + " " + conductivityUnit + " 以下"
		}
		limit := "合う配合がありません"
		if len(within) > 0 {
			limit = "圧縮強度は " + r.d.strengthLimitOf(within) + " まで"
		}
		op := chatOp{Type: opGuideApply}
		conductivityOp(&op, c.conductivity)
		options[i] = choice(c.label, rangeText+"・"+limit, op)
	}
	note := "熱伝導率は、平均温度 " + numberText(r.d.conductivityTemperature) + "℃ の値です。"
	return r.question(stepInsulation, "断熱性はどのくらい必要ですか？", options, promptOf(stepInsulation), nil, note)
}

// askStrength の選択肢は、断熱性で作れる範囲。
func (r *guideRun) askStrength() chatTurn {
	g := r.design
	limit := g.Conductivity.Value
	within := conductivityWithin(r.d.guideAllPlans(r.cond(), g.TypeID), limit)
	if len(within) == 0 {
		r.design.Strength = guideTarget{Answered: true}
		return r.searchCandidates(modeDefault)
	}
	level := guideInsulationChoices[len(guideInsulationChoices)-1]
	for _, item := range guideInsulationChoices {
		if (limit == nil && item.conductivity == nil) || (limit != nil && item.conductivity != nil && *limit <= *item.conductivity) {
			level = item
			break
		}
	}
	high := num(within[0].strength)
	for _, p := range within[1:] {
		if v := num(p.strength); v > high {
			high = v
		}
	}
	var values []float64
	for _, v := range level.strength {
		if v <= high+planEpsilon {
			values = append(values, v)
		}
	}
	if len(values) == 0 {
		values = []float64{floorStrength(high)}
	}
	options := make([]chatAction, 0, len(values)+1)
	for _, v := range values {
		var fits []*guidePlan
		for _, p := range within {
			if num(p.strength) >= v-planEpsilon {
				fits = append(fits, p)
			}
		}
		op := chatOp{Type: opGuideApply, StrengthMin: ptrFloat(v)}
		options = append(options, choice(numberText(v)+" N/mm² 以上", "合う種類: "+r.d.shortTypeNames(fits), op))
	}
	options = append(options, choice("指定しない", "", chatOp{Type: opGuideApply, NoStrength: true}))
	rangeText := "断熱の条件がなければ"
	if limit != nil {
		rangeText = "熱伝導率 " + numberText(*limit) + " 以下なら"
	}
	note := rangeText + "、圧縮強度は " + r.d.strengthLimitOf(within) + " N/mm² まで作れます。"
	return r.question(stepStrength, "圧縮強度はどのくらい必要ですか？", options, promptOf(stepStrength), nil, note)
}

// shortTypeNames は、プランの種類の短い名前（「断熱・普通」）。
func (d *chatData) shortTypeNames(plans []*guidePlan) string {
	ids := guideTypeIDs(plans)
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = d.shortTypeName(id)
	}
	return strings.Join(names, "・")
}

func (r *guideRun) askQuantity() chatTurn {
	var note string
	if q := r.design.Quantity; q != nil && q.Method == quantityArea {
		hasArea := q.Area != nil && *q.Area != 0
		hasThickness := q.Thickness != nil && *q.Thickness != 0
		if hasArea && !hasThickness {
			note = "面積は " + plainNumber(*q.Area) + " m² と読み取りました。厚さも書いてください（例: 厚さ 100 mm）。"
		}
		if hasThickness && !hasArea {
			note = "厚さは " + plainNumber(*q.Thickness) + " mm と読み取りました。面積も書いてください（例: 30 m²）。"
		}
	}
	options := []chatAction{
		choice("供試体 φ100×200 を 6 本", "試し練り", chatOp{Type: opGuideApply, Quantity: &chatQuantity{
			Method: quantitySpecimens, Count: ptrFloat(6), Diameter: ptrFloat(guideSpecimenDiameter), Height: ptrFloat(guideSpecimenHeight)}}),
		choice("1 m³", "", chatOp{Type: opGuideApply, Quantity: &chatQuantity{Method: quantityVolume, Volume: ptrFloat(1)}}),
		choice("30 m² を厚さ 100 mm", "壁・床", chatOp{Type: opGuideApply, Quantity: &chatQuantity{Method: quantityArea, Area: ptrFloat(30), Thickness: ptrFloat(100)}}),
	}
	return r.question(stepQuantity, "どのくらい作りますか？", options, promptOf(stepQuantity), nil, note)
}

// askAmount は、割増とミキサー（結果の後に直す）。
func (r *guideRun) askAmount(step string) chatTurn {
	if step == stepSpare {
		options := make([]chatAction, len(guideSpareChoices))
		for i, v := range guideSpareChoices {
			options[i] = choice(numberText(v)+"%", "", chatOp{Type: opGuideApply, SparePct: ptrFloat(v)})
		}
		return r.question(stepSpare, "割増は何 % にしますか？", options, promptOf(stepSpare), nil, "")
	}
	options := make([]chatAction, len(guideMixerChoices))
	for i, v := range guideMixerChoices {
		options[i] = choice(numberText(v)+" L", "", chatOp{Type: opGuideApply, MixerL: ptrFloat(v)})
	}
	return r.question(stepMixer, "ミキサーは、1 回に何 L 練りますか？", options, promptOf(stepMixer), nil, "")
}

// showRelaxations は、全部は満たせないとき、ゆるめる条件を選ぶ。
func (r *guideRun) showRelaxations() chatTurn {
	t := r.design.targets()
	all := r.d.guideAllPlans(r.cond(), r.design.TypeID)
	relaxations := guideRelaxations(all, t)
	options := make([]chatAction, 0, len(relaxations)+1)
	for _, rel := range relaxations {
		// 断熱の範囲を超えてゆるめるのは、断熱不要と同じ
		noInsulation := rel.key == metricConductivity && rel.value > guideInsulatingMax()
		relaxed := t
		value := ptrFloat(rel.value)
		if noInsulation {
			value = nil
		}
		if rel.key == metricConductivity {
			relaxed.conductivity = value
		} else {
			relaxed.strength = value
		}
		var fits []*guidePlan
		for _, p := range all {
			if meetsAll(p, relaxed) {
				fits = append(fits, p)
			}
		}
		label := "圧縮強度を " + metricText(rel.key, &rel.value) + " 以上に下げる"
		if rel.key == metricConductivity {
			label = "断熱は不要にする"
			if !noInsulation {
				label = "熱伝導率を " + metricText(rel.key, &rel.value) + " 以下にゆるめる"
			}
		}
		names := make([]string, 0, 3)
		for _, p := range guideRepresentatives(fits) {
			names = append(names, p.label)
		}
		op := chatOp{Type: opGuideApply}
		conductivityOp(&op, relaxed.conductivity)
		strengthOp(&op, relaxed.strength)
		options = append(options, choice(label, r.d.shortTypeNames(fits)+": "+strings.Join(names, "、"), op))
	}
	relaxable := len(options) > 0
	if action, ok := r.d.suggestAction(t, r.design.TypeID, nil, nil); ok {
		options = append(options, choice(action.Label, "", action.Op))
	}
	options = append(options, choice("条件を直す", "", chatOp{Type: opGuideFix}))
	reason := ""
	if t.conductivity != nil && t.strength != nil {
		reason = "熱伝導率 " + numberText(*t.conductivity) + " 以下と圧縮強度 " + numberText(*t.strength) + " 以上は、両立しません。"
	}
	before := []chatBlock{{
		Type: "summary", ID: "relax_summary", Title: "この条件を満たす配合は、今のデータにありません。",
		Text: reason + r.d.conditionLabel(r.cond()) + "の値で調べました。",
	}}
	question := "条件を直しますか？"
	if relaxable {
		question = "どれをゆるめますか？"
	}
	prompt := &chatPrompt{Hint: "「熱伝導率 0.10 以下」のように書くか、選んでください。"}
	return r.question(stepRelax, question, options, prompt, before, "")
}

/* ---------- 決めた内容 ---------- */

// chatTrail は、決めた内容の 1 項目（入力欄の上。選ぶと、その項目を直せる）。
type chatTrail struct {
	Step string `json:"step"`
	Name string `json:"name"` // 直す項目の名前
	Text string `json:"text"`
	Op   chatOp `json:"op"`
}

func (d *chatData) trailItemsOf(g guideDesign) [][2]string {
	var items [][2]string
	if g.Field != "" {
		items = append(items, [2]string{redoField, g.Field})
	}
	if g.TypeID != nil {
		items = append(items, [2]string{redoType, d.typeName(*g.TypeID) + "を指定"})
	}
	if g.Conductivity.Answered {
		text := "断熱は条件なし"
		if g.Conductivity.Value != nil {
			text = "熱伝導率 " + numberText(*g.Conductivity.Value) + " 以下"
		}
		items = append(items, [2]string{redoInsulation, text})
	}
	if g.Strength.Answered {
		text := "強度は指定なし"
		if g.Strength.Value != nil {
			text = "圧縮強度 " + numberText(*g.Strength.Value) + " 以上"
		}
		items = append(items, [2]string{redoStrength, text})
	}
	if g.Pick != nil {
		if plan := d.guideResolve(*g.Pick, d.defaultCondition()); plan != nil {
			items = append(items, [2]string{redoPick, plan.label + "（" + d.shortTypeName(plan.mixTypeID) + "）"})
		}
	}
	if quantityM3(g.Quantity) != nil {
		items = append(items, [2]string{redoQuantity, quantityText(g.Quantity)})
	}
	return items
}

// trailOf は、決めた内容。ガイドの設計がなければ nil。
func (d *chatData) trailOf(state chatState) []chatTrail {
	if state.Design == nil {
		return nil
	}
	items := d.trailItemsOf(*state.Design)
	trail := make([]chatTrail, len(items))
	for i, item := range items {
		trail[i] = chatTrail{Step: item[0], Name: redoNames[item[0]], Text: item[1], Op: chatOp{Type: opGuideRedo, Step: item[0]}}
	}
	return trail
}

func (r *guideRun) askFix() chatTurn {
	var items [][2]string
	for _, item := range r.d.trailItemsOf(r.design) {
		if item[0] != redoPick {
			items = append(items, item)
		}
	}
	for _, step := range []string{redoInsulation, redoStrength} {
		if !slices.ContainsFunc(items, func(item [2]string) bool { return item[0] == step }) {
			items = append(items, [2]string{step, "未入力"})
		}
	}
	// 割増・ミキサーは、作る量を決めたあと（結果の段）から直せる
	if quantityM3(r.design.Quantity) != nil {
		items = append(items,
			[2]string{redoSpare, numberText(r.design.SparePct) + "%"},
			[2]string{redoMixer, numberText(r.design.MixerL) + " L"})
	}
	options := make([]chatAction, len(items))
	for i, item := range items {
		options[i] = choice(redoNames[item[0]], "今は "+item[1], chatOp{Type: opGuideRedo, Step: item[0]})
	}
	return r.question(stepFix, "どこを直しますか？", options, &chatPrompt{Hint: "直す項目を選んでください。"}, nil, "")
}

// offerNewDesign は、完了した設計は残して、新しい会話で始めるかを聞く。
func (r *guideRun) offerNewDesign(f guideFound) chatTurn {
	reply := emptyReply(kindGuideNotice, "新しい設計は、新しい会話で始めましょう。")
	reply.Detail = "今の会話は、履歴に残ります。"
	hasChange := !f.empty() && f.otherField == ""
	start := chatOp{Type: opNewDesign}
	if f.otherField != "" {
		start.OtherField = f.otherField
	}
	reply.Actions = []chatAction{choice("新しい会話で始める", "", start)}
	if hasChange {
		reply.Actions = append(reply.Actions, choice("今の結果を直す", "", foundOp(f)))
	} else {
		reply.Actions = append(reply.Actions, choice("このまま会話する", "", chatOp{Type: opGuideResume}))
	}
	return r.turn(reply, stepNewDesign)
}

// foundOp は、条件を操作にする（guide_apply）。
func foundOp(f guideFound) chatOp {
	op := chatOp{Type: opGuideApply, SparePct: f.spare, MixerL: f.mixer, Quantity: f.quantity, CuringID: f.curingID, AgeDays: f.age,
		Beads: f.beads, Ratio: f.ratio, Nominal: f.nominal, TypeID: f.typeID, OtherField: f.otherField, Priority: f.priority, More: f.more}
	if f.mixID != nil {
		op.MixIDs = []int{*f.mixID}
	}
	if f.conductivitySet {
		conductivityOp(&op, f.conductivity)
	}
	if f.strengthSet {
		strengthOp(&op, f.strength)
	}
	return op
}

/* ---------- 候補 ---------- */

var candidateOrders = map[string]string{"cost": "材料費の安い順", "insulation": "熱伝導率の低い順", "strength": "強度の高い順"}

// 候補の表の列（画面の CANDIDATE_COLUMNS）。merit のある列は、いちばん良い値を示す
var candidateColumns = []struct {
	key, label, merit string
}{
	{metricAirDry, "気乾比重", ""},
	{metricStrength, "4週強度", "strength"},
	{metricConductivity, "", "insulation"},
	{metricCost, "材料費", "cost"},
}

func (d *chatData) candidateTextOf(p *guidePlan, key string) string {
	if key == metricCost {
		return yenText(p.cost)
	}
	return metricText(key, p.value(key))
}

// 表の桁で同じ値はどれも一番（1 件なら示さない）
func (d *chatData) bestTextsOf(list []*guidePlan) map[string]string {
	best := map[string]string{}
	if len(list) < 2 {
		return best
	}
	for _, c := range candidateColumns {
		if c.merit != "" {
			best[c.key] = d.candidateTextOf(bestOf(list, guideMeritOf(c.merit)), c.key)
		}
	}
	return best
}

// shortNameOf は、「主材料」の名前（セメントは「セメント」、発泡倍率つきの軽量骨材は「50倍発泡ビーズ」）。
func shortNameOf(m *Material) string {
	if isCement(m) {
		if strings.HasSuffix(m.Name, "ポルトランドセメント") {
			return strings.TrimSuffix(m.Name, "ポルトランドセメント") + "セメント"
		}
		return m.Name
	}
	// 末尾が発泡倍率なら「50倍発泡ビーズ」
	if note := shortMixNamePattern.FindStringSubmatch(m.Name); note != nil && strings.HasSuffix(note[1], "倍") {
		return note[1] + "発泡ビーズ"
	}
	return m.Name
}

// materialsUsedOf は、軽量骨材とセメントを「／」で分けた主材料（画面の chatMaterialsOf）。
func (d *chatData) materialsUsedOf(mix *Mix) string {
	items := slices.Clone(mix.Materials)
	slices.SortStableFunc(items, func(a, b MixMaterial) int { return a.MaterialID - b.MaterialID })
	namesOf := func(matches func(*Material) bool) string {
		var names []string
		for _, item := range items {
			if m := d.materialIDs[item.MaterialID]; m != nil && matches(m) {
				names = append(names, shortNameOf(m))
			}
		}
		return strings.Join(names, "・")
	}
	var parts []string
	for _, text := range []string{namesOf(isLightweight), namesOf(isCement)} {
		if text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "／")
}

func (r *guideRun) candidateRows(list []*guidePlan, best map[string]string, withType bool) [][]chatCell {
	rows := make([][]chatCell, len(list))
	for i, p := range list {
		mix := p.mix
		if p.interpolated {
			// 2 配合の間の配合の主材料は、元の配合と同じ
			mix = p.unitMix
		}
		materials := strings.NewReplacer("パーライト", "", "／", "・").Replace(r.d.materialsUsedOf(mix))
		info := materials
		if withType {
			info = r.d.typeName(p.mixTypeID) + "・" + materials
		}
		row := []chatCell{{T: p.label, Sub: info}}
		for _, c := range candidateColumns {
			text := r.d.candidateTextOf(p, c.key)
			cell := chatCell{T: text, Best: text == best[c.key] && (c.key != metricConductivity || isInsulating(p))}
			if c.key == metricCost {
				cell.V = ptrFloat(p.cost)
			} else if v := p.value(c.key); v != nil {
				cell.V = ptrFloat(*v)
			}
			row = append(row, cell)
		}
		rows[i] = row
	}
	return rows
}

func candidatePremiseOf(g guideDesign) []string {
	var targets []string
	if g.Conductivity.Value != nil {
		targets = append(targets, "熱伝導率 "+numberText(*g.Conductivity.Value)+" "+conductivityUnit+" 以下")
	}
	if g.Strength.Value != nil {
		targets = append(targets, "4週強度 "+numberText(*g.Strength.Value)+" N/mm² 以上")
	}
	if len(targets) == 0 {
		targets = []string{"目標は指定なし"}
	}
	return append(targets, "水中養生")
}

// 先頭の案内は 1 文
func (d *chatData) candidateHeadlineOf(list, feasible []*guidePlan, mode string) string {
	if mode == "more" {
		return "ほかの候補はこちらです。"
	}
	if order, ok := candidateOrders[mode]; ok {
		return order + "に " + itoa(len(list)) + " 件を並べました。"
	}
	types := guideTypeIDs(feasible)
	names := d.typeName(types[0])
	if len(types) == 2 {
		names = d.typeName(types[0]) + "と" + d.typeName(types[1])
	}
	if len(types) > 2 {
		short := make([]string, len(types))
		for i, id := range types {
			short[i] = d.shortTypeName(id)
		}
		names = strings.Join(short, "・") + "のコンクリート"
	}
	return names + "の候補が " + itoa(len(list)) + " 件見つかりました。"
}

// candidateFollowUps は、候補の下のボタン（もっと断熱・安く・強く・ほかの候補・条件を直す）。
func (r *guideRun) candidateFollowUps(feasible []*guidePlan) []chatAction {
	var actions []chatAction
	rank := func(mode string) chatOp { return chatOp{Type: opGuideRank, Mode: mode} }
	if len(feasible) > 1 {
		if slices.ContainsFunc(feasible, isInsulating) {
			actions = append(actions, follow("もっと断熱", rank("insulation")))
		}
		actions = append(actions, follow("もっと安く", rank("cost")), follow("もっと強く", rank("strength")))
	}
	for _, p := range guideListPool(feasible) {
		if !slices.Contains(r.seen, p.key()) {
			actions = append(actions, follow("ほかの候補を見る", rank("more")))
			break
		}
	}
	return append(actions, follow("条件を直す", chatOp{Type: opGuideFix}))
}

func (r *guideRun) pickOptions(keys []string) []chatAction {
	var options []chatAction
	for _, key := range keys {
		if plan := r.d.guideResolve(parsePickKey(key), r.cond()); plan != nil {
			options = append(options, choice(plan.label, "", chatOp{Type: opGuidePick, PickKey: key}))
		}
	}
	return options
}

func appendUnique(list []string, key string) []string {
	if slices.Contains(list, key) {
		return list
	}
	return append(list, key)
}

func (r *guideRun) searchCandidates(mode string) chatTurn {
	r.steps = append(r.steps, r.candidateSteps()...)
	return r.showCandidates(mode)
}

// showCandidates は、mode が default・insulation・cost・strength・more のどれか。
func (r *guideRun) showCandidates(mode string) chatTurn {
	g := r.design
	feasible := r.d.guideFeasible(g)
	if len(feasible) == 0 {
		return r.showRelaxations()
	}
	var list []*guidePlan
	if mode == "more" {
		for _, p := range guideListPool(feasible) {
			if !slices.Contains(r.seen, p.key()) {
				list = append(list, p)
			}
		}
		if len(list) > 3 {
			list = list[:3]
		}
		if len(list) == 0 {
			// 出した候補の選択肢は、そのまま残す
			reply := emptyReply(kindGuideCandidates, "条件に合う候補は、これで全部です。条件を直すと、別の候補が出ます。")
			return r.candidatesTurn(reply, feasible)
		}
	} else {
		r.seen = nil
		if mode == modeDefault {
			list = guideRepresentatives(feasible)
		} else {
			list = guideRanked(feasible, mode)
		}
	}
	r.candidates = nil
	for _, p := range list {
		r.candidates = append(r.candidates, p.key())
		r.seen = appendUnique(r.seen, p.key())
	}

	best := r.d.bestTextsOf(list)
	columns := []chatColumn{{Key: "mix", Label: "配合", Align: "name"}}
	for _, c := range candidateColumns {
		label := c.label
		if c.key == metricConductivity {
			label = r.d.metricHeading(metricConductivity)
		}
		columns = append(columns, chatColumn{Key: c.key, Label: label, Align: "num", Unit: metricUnit(c.key)})
	}
	withType := len(guideTypeIDs(list)) > 1
	reply := emptyReply(kindGuideCandidates, r.d.candidateHeadlineOf(list, feasible, mode))
	reply.Premise = candidatePremiseOf(g)
	reply.Blocks = []chatBlock{table("candidates", "候補の比較", columns, r.candidateRows(list, best, withType))}
	var without []string
	for i := range r.d.mixes {
		mix := &r.d.mixes[i]
		if (g.TypeID == nil || mix.MixTypeID == *g.TypeID) && r.d.guidePointOf(mix, r.cond()) == nil {
			without = append(without, shortMixName(mix))
		}
	}
	if len(without) > 0 {
		reply.Blocks = append(reply.Blocks, chatBlock{Type: "note", ID: "candidates_without", Text: "4週の値がない配合（" + strings.Join(without, "、") + "）は、候補にありません。"})
	}
	reply.Blocks = append(reply.Blocks, chatBlock{Type: "note", ID: "candidates_note",
		Text: "熱伝導率は絶乾、平均温度 " + numberText(r.d.conductivityTemperature) + "℃ の値です。材料費は税抜です。"})
	return r.candidatesTurn(reply, feasible)
}

// candidatesTurn は、候補の回答の終わり（質問・入力欄の案内・ボタン）を付ける。r.candidates を決めたあとに呼ぶ。
func (r *guideRun) candidatesTurn(reply chatReply, feasible []*guidePlan) chatTurn {
	reply.Question = "どの配合の結果を見ますか？"
	reply.Prompt = &chatPrompt{Placeholder: "例: 5 m³ にして", Hint: followUpHint}
	reply.Actions = append(r.pickOptions(r.candidates), r.candidateFollowUps(feasible)...)
	return r.turn(reply, stepCandidates)
}

// resumeCandidates は、質問に答えたあと、候補の続き（直前の候補の選択肢と、下のボタン）。
func (r *guideRun) resumeCandidates() chatTurn {
	feasible := r.d.guideFeasible(r.design)
	if len(feasible) == 0 {
		return r.advance()
	}
	reply := emptyReply(kindGuideCandidates, "候補の続きです。配合を選ぶか、直したいところを書いてください。")
	return r.candidatesTurn(reply, feasible)
}

// followUpsReply は、結果のあとのボタン（作る量を変える・ほかの候補を見る・別の配合を考える）。
func (r *guideRun) followUpsReply(kind, headline, step string) chatTurn {
	reply := emptyReply(kind, headline)
	reply.Actions = r.resultFollowUps()
	return r.turn(reply, step)
}

func (r *guideRun) resultFollowUps() []chatAction {
	redo := func(step string) chatOp { return chatOp{Type: opGuideRedo, Step: step} }
	return []chatAction{
		follow("作る量を変える", redo(redoQuantity)),
		follow("ほかの候補を見る", redo(redoPick)),
		follow("別の配合を考える", redo(redoField)),
	}
}

// inGuideAnswer は、ガイドの途中や完了後の検索の回答（質問に答えて戻る）。ガイドの開始の案内は出さず、続きに戻るボタンを付ける。
func (d *chatData) inGuideAnswer(turn *chatTurn) {
	if turn.state.Design == nil {
		return
	}
	label, divider := "ガイドの続き", "ガイドの続きです。"
	if turn.state.Done {
		label, divider = "直しの続き", "直しの続きです。"
	}
	turn.reply.Divider = divider
	resume := follow(label, chatOp{Type: opGuideResume})
	if turn.reply.Kind == kindSuggestions {
		// 提案は、ボタンで配合を開くまでが答えなので、残す
		turn.reply.Actions = append(turn.reply.Actions, resume)
	} else {
		turn.reply.Actions = []chatAction{resume}
	}
	turn.trail = d.trailOf(turn.state)
}
