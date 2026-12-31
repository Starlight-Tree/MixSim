package main

// チャットの配合の回答（登録の配合を答える・比べる lookup_mixes と、熱伝導率・強度で絞る search_mixes）。
// 文の組み立ては、画面の JS（frontend/public/legacy/ask.js の mixAnswer・filterAnswer）と同じ文字にする。

import (
	"slices"
	"strings"
	"unicode/utf8"
)

/* ---------- 登録の配合を答える・比べる ---------- */

var askedWords = map[string]string{
	askedMaterials: "材料", askedCost: "材料費", askedConductivity: "熱伝導率", askedStrength: "圧縮強度", askedGravity: "絶乾比重",
}

func (d *chatData) understoodCondition(op chatOp) chatUnderstood {
	return chatUnderstood{Label: "養生・材齢", Text: d.conditionLabel(d.conditionOf(op))}
}

func (d *chatData) lookupMixes(op chatOp) chatTurn {
	condition := d.conditionOf(op)
	mixes := d.mixesOf(op.MixIDs)
	var plans []*chatPlan
	names := make([]string, 0, len(mixes))
	for _, mix := range mixes {
		names = append(names, shortMixName(mix))
		if plan := d.registeredPlan(mix, condition); plan != nil {
			plans = append(plans, plan)
		}
	}
	understood := []chatUnderstood{{Label: "配合", Text: strings.Join(names, "、")}, d.understoodCondition(op)}
	if op.Asked != "" && op.Asked != askedOverview {
		understood = append(understood, chatUnderstood{Label: "聞いた内容", Text: askedWords[op.Asked]})
	}

	materialIDs := map[int]bool{}
	amountRows, packageRows := 0, 0
	for _, mix := range mixes {
		amountRows += len(mix.Materials)
		for _, item := range mix.Materials {
			if m := d.materialIDs[item.MaterialID]; m != nil && !materialIDs[m.ID] {
				materialIDs[m.ID] = true
				packageRows += len(m.Packages)
			}
		}
	}
	steps := []chatStep{
		{Title: "測定結果を調べる", Count: len(plans)},
		{Title: "配合の単位量を調べる", Count: amountRows},
		{Title: "材料の荷姿と単価を調べる", Count: packageRows},
	}

	reply := emptyReply(kindMixLookup, "")
	var answerMixes []*Mix
	if len(plans) == 0 {
		reply.Headline = strings.Join(names, "、") + " には、" + d.conditionLabel(condition) + "の値がありません。"
		for _, mix := range mixes {
			reply.Refs = append(reply.Refs, d.mixRef(mix))
		}
		answerMixes = mixes
	} else {
		reply.Blocks = append(reply.Blocks, d.compareMixesTable(plans))
		reply.Detail = d.conditionLabel(condition) + "の値です。"
		if len(plans) == 1 {
			asked := op.Asked
			if asked == askedOverview {
				asked = ""
			}
			reply.Headline = d.mixHeadline(plans[0], asked)
			if asked == askedMaterials {
				reply.Blocks = append(d.recipeBlocks(plans[0]), reply.Blocks...)
			}
		} else {
			planNames := make([]string, len(plans))
			for i, p := range plans {
				planNames[i] = shortMixName(p.mix)
			}
			reply.Headline = strings.Join(planNames, "、") + " を比べました。"
			strongest := bestPlan(plans, func(p *chatPlan) *float64 { return negate(p.strength) })
			insulating := bestPlan(plans, func(p *chatPlan) *float64 { return p.conductivity })
			if strongest != nil && insulating != nil {
				reply.Detail = "強度がいちばん高いのは " + shortMixName(strongest.mix) + "、熱伝導率がいちばん低いのは " + shortMixName(insulating.mix) + " です。" + reply.Detail
			}
		}
		answerMixes = make([]*Mix, len(plans))
		for i, p := range plans {
			answerMixes[i] = p.mix
			reply.Refs = append(reply.Refs, d.mixRef(p.mix))
		}
		reply.Refs = append(reply.Refs, d.measuredRef(condition))
	}
	if len(answerMixes) > 0 && len(answerMixes) <= 3 {
		for _, mix := range answerMixes {
			reply.Actions = append(reply.Actions, chatAction{
				Label: shortMixName(mix) + " を作る（ガイドモードへ）",
				Op:    chatOp{Type: opStartGuide, MixIDs: []int{mix.ID}},
			})
		}
	}
	return chatTurn{reply: reply, understood: understood, steps: steps, state: recentState(mixIDsOf(answerMixes))}
}

func isAlphanumeric(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == '³' || r == '²'
}

func negate(v *float64) *float64 {
	if v == nil {
		return nil
	}
	n := -*v
	return &n
}

// bestPlan は、点数（小さいほどよい）がいちばん小さい配合。同点は先のもの。点数のない配合は選ばない（全部ないときは nil）。
func bestPlan(plans []*chatPlan, score func(*chatPlan) *float64) *chatPlan {
	var best *chatPlan
	var bestScore float64
	for _, p := range plans {
		s := score(p)
		if s == nil {
			continue
		}
		if best == nil || *s < bestScore {
			best, bestScore = p, *s
		}
	}
	return best
}

func (d *chatData) compareMixesTable(plans []*chatPlan) chatBlock {
	columns := []chatColumn{{Key: "item", Label: "項目", Align: "name"}}
	for _, p := range plans {
		columns = append(columns, chatColumn{Key: "mix_" + itoa(p.mix.ID), Label: shortMixName(p.mix), Align: "num"})
	}
	var rows [][]chatCell
	for _, key := range []string{metricStrength, metricConductivity, metricGravity, metricCost} {
		row := []chatCell{textCell(d.metricHeading(key) + " (" + metricUnit(key) + ")")}
		for _, p := range plans {
			if key == metricCost {
				row = append(row, costCell(p.cost))
			} else {
				row = append(row, metricCell(key, p.value(key)))
			}
		}
		rows = append(rows, row)
	}
	return table("mix_compare", "配合の性能", columns, rows)
}

// mixHeadline は、1 つの配合の結論の文。asked が空なら概要。
func (d *chatData) mixHeadline(plan *chatPlan, asked string) string {
	name := shortMixName(plan.mix)
	switch asked {
	case askedMaterials:
		amounts := make([]string, len(plan.units))
		for i, u := range plan.units {
			amounts[i] = d.summaryName(u.material, plan.units) + " " + d.amountText(u.material, *u.kg, plan.mix)
		}
		list := strings.Join(amounts, "、")
		// 英数字の後は「です」の前を空ける
		space := ""
		if last, _ := utf8.DecodeLastRuneInString(list); isAlphanumeric(last) {
			space = " "
		}
		return name + " の 1 m³ の材料は、" + list + space + "です。"
	case "":
		return name + " は、圧縮強度 " + metricText(metricStrength, plan.strength) + "、" + d.metricLabel(metricConductivity) + " " + metricText(metricConductivity, plan.conductivity) + " の配合です。"
	}
	key := asked
	var value string
	switch key {
	case askedCost:
		key, value = metricCost, yenText(plan.cost)
	case askedStrength:
		value = metricText(metricStrength, plan.strength)
	case askedConductivity:
		value = metricText(metricConductivity, plan.conductivity)
	default:
		key, value = metricGravity, metricText(metricGravity, plan.gravity)
	}
	if key != metricGravity {
		value += " " + metricUnit(key)
	}
	return name + " の" + d.metricLabel(key) + "は " + value + " です。"
}

// recipeBlocks は、1 つの配合の中身（P:C 比・水セメント比・空気量と、1 m³ の量の表）。
func (d *chatData) recipeBlocks(plan *chatPlan) []chatBlock {
	var items []chatItem
	var light *Material
	for _, r := range plan.ratios {
		if isLightweight(r.material) {
			light = r.material
			break
		}
	}
	if light != nil {
		symbol := lightSymbols[d.lightKind(light)]
		if symbol == "" {
			symbol = "軽量骨材"
		}
		items = append(items, chatItem{Term: symbol + ":C比（かさ容積）", Text: lightToCementText(volumeRatio(plan.ratios))})
	}
	var water, cement float64
	for _, r := range plan.ratios {
		if r.material.Name == "水" {
			water += r.ratio
		}
	}
	for _, r := range plan.ratios {
		if isCement(r.material) {
			cement += r.ratio
		}
	}
	waterCement := "—"
	if cement != 0 {
		waterCement = fixedText(water/cement*100, 0) + "%"
	}
	airTerm := "目標空気量"
	if light != nil {
		airTerm = "目標空気量（気泡とすき間の合計）"
	}
	items = append(items,
		chatItem{Term: "水セメント比（有効水量）", Text: waterCement},
		chatItem{Term: airTerm, Text: fixedText(plan.air, 1) + "%"},
	)
	facts := chatBlock{Type: "facts", ID: "mix_facts", Title: "この配合（1 m³）", Items: items}

	return []chatBlock{facts, d.recipeTable(plan)}
}

// recipeTable は、1 m³ の量の表。
func (d *chatData) recipeTable(plan *chatPlan) chatBlock {
	var rows [][]chatCell
	for _, u := range plan.units {
		value, text, ok := d.tableAmount(u.material, *u.kg, plan.mix)
		amount := textCell(text)
		if ok {
			amount = numberCell(value, text)
		}
		rows = append(rows, []chatCell{textCell(d.materialLabel(u.material)), amount, numberCell(*u.kg, smallText(*u.kg))})
	}
	return table("mix_recipe", "1 m³ あたりの量", []chatColumn{
		{Key: "material", Label: "材料", Align: "name"},
		{Key: "amount", Label: "量 (/m³)", Align: "num"},
		{Key: "mass_kg", Label: "質量 (kg)", Align: "num"},
	}, rows)
}

/* ---------- 熱伝導率・強度で絞る ---------- */

var sortLabels = map[string][2]string{
	// 並べ方 → {昇順の言い方, 降順の言い方}
	"conductivity": {"熱伝導率の低い順", "熱伝導率の高い順"},
	"strength":     {"圧縮強度の低い順", "圧縮強度の高い順"},
	"cost":         {"材料費の安い順", "材料費の高い順"},
	"gravity":      {"絶乾比重の小さい順", "絶乾比重の大きい順"},
}

func sortText(by, order string) string {
	labels := sortLabels[by]
	if order == "desc" {
		return labels[1]
	}
	return labels[0]
}

func (d *chatData) searchMixes(op chatOp) chatTurn {
	condition := d.conditionOf(op)
	limits := op.limits()
	candidates := d.registeredPlans(op.TypeID, condition)
	var plans []*chatPlan
	for _, p := range candidates {
		if p.meetsLimits(limits) {
			plans = append(plans, p)
		}
	}
	if op.SortBy != "" {
		sortPlans(plans, op.SortBy, op.Order == "desc")
	}

	var conds []string
	var understoodItems []chatUnderstood
	if op.TypeID != nil {
		understoodItems = append(understoodItems, chatUnderstood{Label: "種類", Text: d.typeName(*op.TypeID)})
	}
	add := func(label string, v *float64, sense string) {
		if v == nil {
			return
		}
		text := numberText(*v) + " " + sense
		conds = append(conds, label+" "+text)
		understoodItems = append(understoodItems, chatUnderstood{Label: label, Text: text})
	}
	add("熱伝導率", limits.conductivityMax, "以下")
	add("圧縮強度", limits.strengthMin, "以上")
	add("熱伝導率", limits.conductivityMin, "以上")
	add("圧縮強度", limits.strengthMax, "以下")
	understoodItems = append(understoodItems, d.understoodCondition(op))
	if op.SortBy != "" {
		understoodItems = append(understoodItems, chatUnderstood{Label: "並び", Text: sortText(op.SortBy, op.Order)})
	}

	reply := emptyReply(kindSearchResult, "条件を満たす登録の配合はありません。")
	if len(plans) > 0 {
		reply.Headline = "条件を満たす登録の配合は " + itoa(len(plans)) + " 件です。"
		reply.Blocks = append(reply.Blocks, d.mixListTable(plans))
		reply.Refs = make([]chatRef, 0, len(plans)+1)
		for _, p := range plans {
			reply.Refs = append(reply.Refs, d.mixRef(p.mix))
		}
		reply.Refs = append(reply.Refs, d.measuredRef(condition))
	}
	reply.Detail = strings.Join(conds, "、") + "（" + d.conditionLabel(condition) + "の値）で調べました。"
	if op.SortBy != "" {
		reply.Detail += sortText(op.SortBy, op.Order) + "に並べています。"
	}
	// ガイドに引き継げるのは、熱伝導率の上限と強度の下限
	if limits.conductivityMax != nil || limits.strengthMin != nil {
		reply.Actions = append(reply.Actions, chatAction{
			Label: "この条件で配合を決める（ガイドモードへ）",
			Op:    chatOp{Type: opStartGuide, ConductivityMax: limits.conductivityMax, StrengthMin: limits.strengthMin},
		})
	}
	if len(plans) == 0 && limits.conductivityMin == nil && limits.strengthMax == nil {
		if action, ok := d.suggestAction(targetsOf(op), op.TypeID, op.CuringID, op.AgeDays); ok {
			reply.Actions = append(reply.Actions, action)
		}
	}
	answerMixes := make([]*Mix, len(plans))
	for i, p := range plans {
		answerMixes[i] = p.mix
	}
	steps := []chatStep{
		{Title: "測定結果を調べる", Count: len(candidates)},
		{Title: "材料費を計算する", Count: len(candidates)},
		{Title: "条件で絞り込む", Count: len(plans)},
	}
	return chatTurn{reply: reply, understood: understoodItems, steps: steps, state: recentState(mixIDsOf(answerMixes))}
}

// sortPlans は、並べ替え。同点は元の順（先のものが前）。値のない配合は、昇順・降順のどちらでも最後。
func sortPlans(plans []*chatPlan, by string, descending bool) {
	slices.SortStableFunc(plans, func(a, b *chatPlan) int {
		va, vb := a.value(by), b.value(by)
		switch {
		case va == nil && vb == nil:
			return 0
		case va == nil:
			return 1
		case vb == nil:
			return -1
		}
		c := 0
		switch {
		case *va < *vb:
			c = -1
		case *va > *vb:
			c = 1
		}
		if descending {
			c = -c
		}
		return c
	})
}

func (d *chatData) mixListTable(plans []*chatPlan) chatBlock {
	columns := []chatColumn{
		{Key: "mix", Label: "配合", Align: "name"},
		{Key: "type", Label: "種類"},
		{Key: metricConductivity, Label: d.metricHeading(metricConductivity) + " (" + conductivityUnit + ")", Align: "num"},
		{Key: metricStrength, Label: "圧縮強度 (N/mm²)", Align: "num"},
		{Key: metricCost, Label: "材料費 (円/m³)", Align: "num"},
	}
	rows := make([][]chatCell, len(plans))
	for i, p := range plans {
		rows[i] = []chatCell{
			textCell(shortMixName(p.mix)), textCell(d.shortTypeName(p.mix.MixTypeID)),
			metricCell(metricConductivity, p.conductivity), metricCell(metricStrength, p.strength), costCell(p.cost),
		}
	}
	return table("mix_list", "配合の一覧", columns, rows)
}
