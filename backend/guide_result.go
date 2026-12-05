package main

// ガイドの結果（練る量・使う材料と量・金額・1 m³ の配合・強度の曲線・ほかの配合との比較）と、実際に行った処理。
// 画面の JS（propose.ts の createProposal・calcStepOf ほか、report.ts の createStrengthSection・createPositionSection）の値と文を作る。
// 数値のマスは、丸める前の値（v）と表示の文字（t）の両方を返す。グラフは値だけを返し、描画は画面。

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// chatVerdict は、目標を満たすかの判定。
type chatVerdict struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}

// chatStrengthCurve は、強度の曲線の値（材齢 7 日と 28 日の 2 点を通る曲線 S(t) = t / (a + b t)。予測モデルではない）。
type chatStrengthCurve struct {
	Known []chatStrengthPoint `json:"known"` // 配合の値（材齢の順）
	Curve []chatStrengthDay   `json:"curve"` // 材齢 1〜28 日の曲線と幅
	Band  float64             `json:"band"`  // 曲線の幅（割合）
	Limit *float64            `json:"limit"` // 目標の強度（以上）。なければ null
}

type chatStrengthPoint struct {
	Age int     `json:"age"`
	V   float64 `json:"v"`
	T   string  `json:"t"`
}

type chatStrengthDay struct {
	Age   int     `json:"age"`
	Curve float64 `json:"curve"`
	Lower float64 `json:"lower"`
	Upper float64 `json:"upper"`
}

// chatPosition は、同じ種類の中の位置（強度と、横軸の項目の散布図）の値。
type chatPosition struct {
	Axes         []chatPositionAxis  `json:"axes"`
	Points       []chatPositionPoint `json:"points"`
	GoalStrength *float64            `json:"goal_strength"` // 目標の強度（以上）
	HasOthers    bool                `json:"has_others"`    // 選んだ配合のほかに点がある
	HasFront     bool                `json:"has_front"`     // 点が 2 つ以上ある（より良い配合がない線を引く）
}

type chatPositionAxis struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Heading string   `json:"heading"`
	Unit    string   `json:"unit"`
	Front   []string `json:"front"`    // より良い配合がない点の名前（横の値の順）
	GoalX   *float64 `json:"goal_x"`   // 横軸の項目の目標
	HasArea bool     `json:"has_area"` // 目標の範囲を示す
}

type chatPositionPoint struct {
	Name   string              `json:"name"`             // 配合の名前（吹き出し）
	Label  string              `json:"label"`            // 点の名前（かっこの中だけ）
	MixID  int                 `json:"mix_id,omitempty"` // 提案の配合（2 配合の間）はない
	Chosen bool                `json:"chosen"`
	Values map[string]chatCell `json:"values"` // strength・conductivity・gravity・cost
}

var metricNames = map[string]string{metricStrength: "圧縮強度", metricConductivity: "熱伝導率", metricGravity: "絶乾比重", metricAirDry: "気乾比重", metricCost: "材料費"}

/* ---------- 結果 ---------- */

func (r *guideRun) showResult(plan *guidePlan) chatTurn {
	g := r.design.clone()
	total, _ := batchTotal(g)
	order := guideOrderOf(plan, total)

	// 配合・量・条件が変わったときだけ、変わる点を出す（種類が違う配合は比べない）
	var previous *guidePlan
	var previousDesign guideDesign
	if r.last != nil && r.last.Pick != nil {
		lastPlan := r.d.guideResolve(*r.last.Pick, r.cond())
		lastTotal, ok := batchTotal(*r.last)
		if lastPlan != nil && ok && lastPlan.mixTypeID == plan.mixTypeID && (lastPlan.key() != plan.key() || lastTotal != total) {
			previous, previousDesign = lastPlan, *r.last
		}
	}

	r.steps = append(r.steps, r.resultSteps(plan, g, total)...)
	reply := r.proposal(plan, g, total, order, previous, previousDesign)
	reply.Actions = r.resultFollowUps()
	reply.Question = reportQuestion
	reply.Actions = append(reply.Actions,
		choice("OK", "A4 のレポートを作ります", chatOp{Type: opGuideReport}),
		choice("条件を変える", "作る量・割増・ミキサーなどを直します", chatOp{Type: opGuideFix}))
	if !r.done {
		reply.Divider = "設計が完了しました。このまま、結果について聞いたり直したりできます。"
		r.done = true
	}
	last := g.clone()
	r.last = &last
	return r.turn(reply, stepResult)
}

// failedSentenceOf は、目標に届かないときの文（届けば空）。
func failedSentenceOf(subject string, p *guidePlan, t guideTargets) string {
	failed := failedTargets(p, t)
	if len(failed) == 0 {
		return ""
	}
	names := make([]string, len(failed))
	details := make([]string, len(failed))
	for i, rule := range failed {
		name := metricNames[rule.key]
		if rule.key == metricStrength {
			name = "強度"
		}
		names[i] = name
		details[i] = name + "は " + metricText(rule.key, p.value(rule.key)) + "（目標 " + plainNumber(*t.limit(rule.key)) + " " + rule.sense + "）"
	}
	return subject + "は、目標の" + strings.Join(names, "と") + "に届きません。" + strings.Join(details, "、") + "です。"
}

var endsWithAlnum = regexp.MustCompile(`[0-9A-Za-z]$`)

func resultPremiseOf(g guideDesign) []string {
	need := quantityText(g.Quantity)
	if g.Quantity.Method != quantityVolume {
		need += "（" + volumeText(*quantityM3(g.Quantity)) + "）"
	}
	lines := []string{need + " ＋ 割増 " + numberText(g.SparePct) + "%"}
	var targets []string
	if g.Conductivity.Value != nil {
		targets = append(targets, "熱伝導率 "+numberText(*g.Conductivity.Value)+" 以下")
	}
	if g.Strength.Value != nil {
		targets = append(targets, "4週強度 "+numberText(*g.Strength.Value)+" 以上")
	}
	if len(targets) == 0 {
		targets = []string{"目標は指定なし"}
	}
	return append(lines, targets...)
}

func packAmountText(p *guidePurchase) string {
	return plainNumber(p.pack.ContentAmount) + " " + p.pack.ContentUnit + " " + p.pack.PackageType + " × " + plainNumber(p.count)
}

func section(id, title string, children ...chatBlock) chatBlock {
	return chatBlock{Type: "section", ID: id, Title: title, Children: children}
}

func (r *guideRun) proposal(plan *guidePlan, g guideDesign, total float64, order guideOrder, previous *guidePlan, previousDesign guideDesign) chatReply {
	t := g.targets()
	batches := batchCount(total, g.MixerL)
	subject := plan.label
	if endsWithAlnum.MatchString(plan.label) {
		subject += " "
	}
	detail := failedSentenceOf(subject, plan, t)
	if g.WantsCost {
		detail += "使う分の材料費は約 " + yenText(order.usedYen) + " 円です。"
	}
	reply := emptyReply(kindGuideResult, plan.label+" を "+volumeText(total)+" 練ります（"+numberText(g.MixerL)+" L のミキサーで "+itoa(batches)+" 回）。")
	reply.Detail = detail
	reply.Premise = resultPremiseOf(g)

	reply.Blocks = []chatBlock{
		r.weighSection(plan, g, total, order, batches, false),
		r.propertyBlock(plan, t),
		{Type: "details", ID: "more", Title: "詳しく見る（金額・1 m³ の配合・強度の図・ほかの配合との比較）", Children: r.moreSections(plan, g, total, order, previous, previousDesign)},
	}
	return reply
}

// planFacts は、配合の中身の要点（軽量骨材があれば P:C などの容積比）。
func (d *chatData) planFacts(plan *guidePlan) (symbol, ratio string, hasLight bool, waterCement, air string) {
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
	for _, r := range plan.ratios {
		if isLightweight(r.material) {
			symbol = lightSymbols[d.lightKind(r.material)]
			if symbol == "" {
				symbol = "軽量骨材"
			}
			ratio, hasLight = lightToCementText(volumeRatio(plan.ratios)), true
			break
		}
	}
	return symbol, ratio, hasLight, fixedText(float64(water/cement)*100, 0) + "%", fixedText(plan.air, 1) + "%"
}

// weighSection は、使う材料と量。水は、軽量骨材の吸水分を足した「量る水」。
// 単位や水の扱いの注記は、表の外の文でなく、材料名の下の補足（sub）にする。
// withYen のとき（レポート）は、買う金額の列と合計の行を足す。
func (r *guideRun) weighSection(plan *guidePlan, g guideDesign, total float64, order guideOrder, batches int, withYen bool) chatBlock {
	d := r.d
	split := batches > 1
	absorbed := plan.absorbed

	var kinds []string
	for _, u := range plan.units {
		if isLightweight(u.material) {
			if kind := d.lightKind(u.material); !slices.Contains(kinds, kind) {
				kinds = append(kinds, kind)
			}
		}
	}
	lightNames := strings.Join(kinds, "・")
	// 材料の名前の下に添える補足
	subOf := func(m *Material) string {
		switch {
		case isLightweight(m):
			return "かさ容積"
		case m.Category == "水":
			switch {
			case absorbed == nil:
				return "有効水量（骨材が吸う水は足していません）"
			case *absorbed > 0:
				return "乾いた" + lightNames + "が吸う分を含む"
			case lightNames != "":
				return lightNames + "が吸う水は足しません"
			}
		case (m.Category == "細骨材" || m.Category == "粗骨材") && absorbed != nil && *absorbed == 0:
			return "表乾（表面が乾き、中が水で満ちた状態）の質量"
		}
		return ""
	}

	var rows [][]chatCell
	for _, row := range order.rows {
		isWater := row.material.Category == "水"
		weighed := row.kg
		if isWater {
			weighed = row.kg + float64(num(absorbed)*total)
		}
		amount := func(kg float64) chatCell {
			cell := textCell(d.amountText(row.material, kg, plan.unitMix))
			if v, ok := amountFromKg(kg, row.material, d.amountUnit(row.material, plan.unitMix)); ok {
				cell.V = ptrFloat(v)
			}
			return cell
		}
		name := d.materialLabel(row.material)
		if isWater {
			name = "水（有効水量）"
			if absorbed != nil {
				name = "水（量る量）"
			}
		}
		label := textCell(name)
		label.Sub = subOf(row.material)
		cells := []chatCell{label}
		if split {
			cells = append(cells, amount(weighed/float64(batches)))
		}
		pack := textCell("—")
		if row.purchase != nil {
			pack = textCell(packAmountText(row.purchase))
		}
		cells = append(cells, amount(weighed), pack)
		if withYen {
			yen := textCell("—")
			if row.purchase != nil {
				yen = numberCell(row.purchase.yen, yenText(row.purchase.yen))
			}
			cells = append(cells, yen)
		}
		rows = append(rows, cells)
	}
	columns := []chatColumn{{Key: "material", Label: "材料", Align: "name"}}
	if split {
		columns = append(columns, chatColumn{Key: "per_batch", Label: "1 回の量", Align: "num"})
	}
	totalLabel := "量"
	if split {
		totalLabel = "全量（" + itoa(batches) + " 回）"
	}
	columns = append(columns, chatColumn{Key: "total", Label: totalLabel, Align: "num"}, chatColumn{Key: "package", Label: "用意する荷姿"})
	if !withYen {
		return section("weigh", "使う材料と量", table("weigh", "使う材料と量", columns, rows))
	}
	columns = append(columns, chatColumn{Key: "yen", Label: "買う金額 (円)", Align: "num"})
	sum := make([]chatCell, len(columns))
	for i := range sum {
		sum[i] = textCell("")
	}
	sum[0], sum[len(sum)-1] = textCell("合計"), numberCell(order.yen, yenText(order.yen))
	rows = append(rows, sum)
	return section("weigh", "使う材料と量",
		table("weigh", "使う材料と量", columns, rows),
		chatBlock{Type: "note", ID: "weigh_yen_note", Text: "金額は税抜で、この量を買うのがいちばん安い荷姿を選んでいます。使う分の費用は約 " + yenText(order.usedYen) + " 円です。"},
	)
}

// propertyBlock は、物性（この配合の値）と、目標との比べ。結果と目標を同じ行に並べ、目標のある項目は ✓ か ✕ を付ける。
func (r *guideRun) propertyBlock(plan *guidePlan, t guideTargets) chatBlock {
	failed := map[string]bool{}
	for _, rule := range failedTargets(plan, t) {
		failed[rule.key] = true
	}
	row := func(key, label string, value *float64, limit *float64, sense string) []chatCell {
		goal, mark := "—", ""
		if limit != nil {
			goal, mark = numberText(*limit)+" "+sense, map[bool]string{true: "✕", false: "✓"}[failed[key]]
		}
		return []chatCell{textCell(label), metricCell(key, value), textCell(goal), textCell(mark)}
	}
	rows := [][]chatCell{
		row(metricConductivity, r.d.metricHeading(metricConductivity)+" ("+conductivityUnit+")", plan.conductivity, t.conductivity, "以下"),
		row(metricStrength, "強度 (N/mm²)", plan.strength, t.strength, "以上"),
		row(metricGravity, metricNames[metricGravity]+" (−)", plan.gravity, nil, ""),
	}
	return section("properties", "物性（"+guideConditionText+"）", table("properties", "物性と目標", []chatColumn{
		{Key: "item", Label: "項目", Align: "name"}, {Key: "value", Label: "結果", Align: "num"}, {Key: "goal", Label: "目標", Align: "num"}, {Key: "mark", Label: "判定"},
	}, rows))
}

func (r *guideRun) moreSections(plan *guidePlan, g guideDesign, total float64, order guideOrder, previous *guidePlan, previousDesign guideDesign) []chatBlock {
	var sections []chatBlock
	if previous != nil {
		sections = append(sections, r.changeSection(previous, previousDesign, plan, g, total))
	}
	sections = append(sections, r.costSection(plan, total, order), r.recipeSection(plan), r.strengthSection(plan, g.targets()))
	if plan.interpolated {
		if basis, ok := r.basisSection(plan); ok {
			sections = append(sections, basis)
		}
	}
	return append(sections, r.positionSection(plan, g.targets()))
}

func (r *guideRun) costSection(plan *guidePlan, total float64, order guideOrder) chatBlock {
	d := r.d
	var unpriced, leftovers []string
	var rows [][]chatCell
	for _, row := range order.rows {
		label := d.materialLabel(row.material)
		pack, yen := textCell("—"), textCell("—")
		if row.purchase == nil {
			unpriced = append(unpriced, label)
		} else {
			pack, yen = textCell(packAmountText(row.purchase)), numberCell(row.purchase.yen, yenText(row.purchase.yen))
			// 半分も使わない材料は、注記する
			if row.purchase.usedYen < row.purchase.yen/2 {
				leftovers = append(leftovers, label+"の"+row.purchase.pack.PackageType+"（"+yenText(float64(row.purchase.pack.PriceYen))+" 円）は、今回使うのが "+
					d.amountText(row.material, row.kg, plan.unitMix)+" です。")
			}
		}
		rows = append(rows, []chatCell{textCell(label), pack, yen})
	}
	rows = append(rows, []chatCell{textCell("合計"), textCell(""), numberCell(order.yen, yenText(order.yen))})
	note := "金額は税抜で、この量を買うのがいちばん安い荷姿を選んでいます。"
	if len(unpriced) > 0 {
		note += strings.Join(unpriced, "、") + "は単価がないので、含みません。"
	}
	return section("cost", "金額（"+volumeText(total)+"）",
		table("cost", "買う荷姿と金額", []chatColumn{
			{Key: "material", Label: "材料", Align: "name"}, {Key: "package", Label: "買う荷姿 × 数"}, {Key: "yen", Label: "買う金額 (円)", Align: "num"},
		}, rows),
		chatBlock{Type: "note", ID: "cost_note", Text: note},
		chatBlock{Type: "note", ID: "cost_used", Text: strings.Join(leftovers, "") + "「使う分の費用」の " + yenText(order.usedYen) + " 円は、荷姿のうち使う分だけを数えた金額です。"},
	)
}

func (r *guideRun) recipeSection(plan *guidePlan) chatBlock {
	blocks := r.d.recipeBlocks(plan.asChatPlan())
	blocks[0].Title = ""
	return section("recipe", "この配合（1 m³）", blocks...)
}

func (r *guideRun) strengthSection(plan *guidePlan, t guideTargets) chatBlock {
	d := r.d
	c := r.cond()
	var known []strengthPoint
	if plan.interpolated {
		// 提案の配合の、7 日と 28 日の強度
		for _, age := range []int{7, 28} {
			if p := d.guideAt(plan.ratio, chatCondition{curingID: c.curingID, age: age}); p != nil {
				known = append(known, strengthPoint{age: age, value: num(p.strength)})
			}
		}
	} else {
		known = d.strengthPointsOf(plan.mix, c.curingID)
	}
	title := "強度の伸び方（" + strings.Join(d.curingSteps[c.curingID], "→") + "）"
	if len(known) < 2 {
		return section("strength", title, chatBlock{Type: "note", ID: "strength_note", Text: "曲線を引くには、2 つの材齢の値が必要です。"})
	}
	predict := strengthCurveOf(known[0], known[len(known)-1])
	format := func(v float64) string { return metricText(metricStrength, &v) }
	upper := func(age float64) float64 { return float64(predict(age) * (1 + guideStrengthBand)) }
	lower := func(age float64) float64 { return float64(predict(age) * (1 - guideStrengthBand)) }
	curve := &chatStrengthCurve{Band: guideStrengthBand, Limit: t.strength}
	for _, k := range known {
		curve.Known = append(curve.Known, chatStrengthPoint{Age: k.age, V: k.value, T: format(k.value)})
	}
	for age := 1; age <= 28; age++ {
		a := float64(age)
		curve.Curve = append(curve.Curve, chatStrengthDay{Age: age, Curve: predict(a), Lower: lower(a), Upper: upper(a)})
	}
	var rows [][]chatCell
	for _, age := range []int{1, 3, 7, 14, 28} {
		a := float64(age)
		value := "—"
		for _, k := range known {
			if k.age == age {
				value = format(k.value)
			}
		}
		rows = append(rows, []chatCell{textCell(itoa(age)), textCell(value), numberCell(predict(a), format(predict(a))), textCell(format(lower(a)) + "〜" + format(upper(a)))})
	}
	band := "±" + itoa(int(jsRound(guideStrengthBand*100))) + "%"
	return section("strength", title,
		chatBlock{Type: "strength_curve", ID: "strength_curve", Label: d.strengthChartLabel(plan), Strength: curve},
		chatBlock{Type: "note", ID: "strength_note", Text: "曲線は " + itoa(len(known)) + " 点を通るように引いた線で、予測モデルではありません。幅の " + band + " は固定です。"},
		chatBlock{Type: "details", ID: "strength_table", Title: "値を表で見る", Children: []chatBlock{table("strength_table", "材齢ごとの圧縮強度", []chatColumn{
			{Key: "age", Label: "材齢（日）"}, {Key: "value", Label: "値 (N/mm²)", Align: "num"}, {Key: "curve", Label: "曲線", Align: "num"}, {Key: "band", Label: "幅", Align: "num"},
		}, rows)}},
	)
}

func (d *chatData) strengthChartLabel(plan *guidePlan) string {
	if plan.interpolated {
		return "提案の配合（" + plan.label + "）"
	}
	return plan.mix.Name
}

// basisSection は、根拠（2 配合の間の配合だけ）。
func (r *guideRun) basisSection(plan *guidePlan) (chatBlock, bool) {
	low, high, ok := r.d.guideEnds()
	if !ok {
		return chatBlock{}, false
	}
	from, to := r.d.guideRegistered(low, r.cond()), r.d.guideRegistered(high, r.cond())
	if from == nil || to == nil {
		return chatBlock{}, false
	}
	var rows [][]chatCell
	for _, item := range []*guidePlan{from, plan, to} {
		name := item.label
		if item == plan {
			name += "（今回）"
		}
		rows = append(rows, []chatCell{textCell(name), metricCell(metricConductivity, item.conductivity), metricCell(metricStrength, item.strength)})
	}
	return section("basis", "根拠",
		chatBlock{Type: "paragraph", ID: "basis_text", Text: "P:C が " + r.d.guideRangeText() + " の間は、2 つの配合の値を直線で結んで計算します。この範囲の外の P:C は計算しません。"},
		table("basis", "計算の元にした配合", []chatColumn{
			{Key: "mix", Label: "配合", Align: "name"},
			{Key: metricConductivity, Label: r.d.metricHeading(metricConductivity) + " (" + conductivityUnit + ")", Align: "num"},
			{Key: metricStrength, Label: "圧縮強度 (N/mm²)", Align: "num"},
		}, rows),
	), true
}

func (r *guideRun) positionSection(plan *guidePlan, t guideTargets) chatBlock {
	d := r.d
	c := r.cond()
	var points []*guidePoint
	for i := range d.mixes {
		if d.mixes[i].MixTypeID == plan.mixTypeID {
			if p := d.guidePointOf(&d.mixes[i], c); p != nil {
				points = append(points, p)
			}
		}
	}
	var proposed *guidePoint
	if plan.interpolated {
		proposed = plan.point()
		points = append(points, proposed)
	}
	pos := &chatPosition{GoalStrength: t.strength, HasFront: len(points) > 1}
	for _, p := range points {
		chosen := p == proposed || (proposed == nil && p.mixID == plan.mix.ID)
		if !chosen {
			pos.HasOthers = true
		}
		cost := chatCell{T: "—"}
		if p.cost != nil {
			cost = numberCell(*p.cost, metricText(metricCost, p.cost))
		}
		pos.Points = append(pos.Points, chatPositionPoint{
			Name: p.name, Label: p.label, MixID: p.mixID, Chosen: chosen,
			Values: map[string]chatCell{
				metricStrength: metricCell(metricStrength, p.strength), metricConductivity: metricCell(metricConductivity, p.conductivity),
				metricGravity: metricCell(metricGravity, p.gravity), metricCost: cost,
			},
		})
	}
	for _, key := range guideAxesOf(plan.mixTypeID) {
		var shown []*guidePoint
		for _, p := range points {
			if pointValue(p, key) != nil && p.strength != nil {
				shown = append(shown, p)
			}
		}
		axis := chatPositionAxis{Key: key, Label: metricNames[key], Heading: d.metricHeading(key), Unit: metricUnit(key), Front: []string{}}
		for _, p := range paretoFront(shown, key) {
			axis.Front = append(axis.Front, p.label)
		}
		if key == metricConductivity {
			axis.GoalX = t.conductivity
		}
		axis.HasArea = t.strength != nil || axis.GoalX != nil
		pos.Axes = append(pos.Axes, axis)
	}

	columns := []chatColumn{{Key: "mix", Label: "配合", Align: "name"}}
	keys := []string{metricStrength, metricConductivity, metricCost, metricGravity}
	for _, key := range keys {
		columns = append(columns, chatColumn{Key: key, Label: d.metricHeading(key), Align: "num"})
	}
	rows := make([][]chatCell, len(points))
	for i, p := range points {
		row := []chatCell{textCell(p.label)}
		for _, key := range keys {
			row = append(row, textCell(metricText(key, pointValue(p, key))))
		}
		rows[i] = row
	}
	note := "同じ種類の配合が 1 件だけなので、比べる相手はありません。"
	if len(points) > 1 {
		note = "線は、横の値がもっと低く、強度ももっと高い配合がほかにない点を結びます（パレート）。"
	}
	return section("position", "同じ種類の中の位置（"+d.typeName(plan.mixTypeID)+"・"+d.conditionLabel(c)+"）",
		chatBlock{Type: "position", ID: "position", Position: pos},
		chatBlock{Type: "note", ID: "position_note", Text: note},
		chatBlock{Type: "details", ID: "position_table", Title: "値を表で見る", Children: []chatBlock{table("position_table", "同じ種類の配合の値", columns, rows)}},
	)
}

/* ---------- 前の結果との差 ---------- */

var percentSuffix = regexp.MustCompile(`（[+−]\d+%）$`)

// differenceText は、表の桁で丸めてから引く（画面の differenceCells）。
func differenceText(from, to *float64, format func(float64) string) string {
	if from == nil || to == nil {
		return "—"
	}
	rounded := func(v float64) float64 {
		n, _ := strconv.ParseFloat(strings.ReplaceAll(format(v), ",", ""), 64)
		return n
	}
	diff := rounded(*to) - rounded(*from)
	if math.Abs(diff) < 1e-9 {
		return "±0"
	}
	// 1% 未満は割合を出さない
	ratio := 0.0
	if rounded(*from) != 0 {
		ratio = math.Abs(jsRound(float64(diff/rounded(*from)) * 100))
	}
	sign := "−"
	if diff > 0 {
		sign = "+"
	}
	percent := ""
	if ratio != 0 {
		percent = "（" + sign + numberText(ratio) + "%）"
	}
	return sign + format(math.Abs(diff)) + percent
}

func (r *guideRun) changeSection(previous *guidePlan, previousDesign guideDesign, current *guidePlan, currentDesign guideDesign, total float64) chatBlock {
	previousTotal, _ := batchTotal(previousDesign)
	totals := []float64{previousTotal, total}
	orders := []guideOrder{guideOrderOf(previous, previousTotal), guideOrderOf(current, total)}
	row := func(label string, values []*float64, format func(float64) string, strip bool) []chatCell {
		cells := []chatCell{textCell(label)}
		for _, v := range values {
			if v == nil {
				cells = append(cells, textCell("—"))
			} else {
				cells = append(cells, numberCell(*v, format(*v)))
			}
		}
		diff := differenceText(values[0], values[1], format)
		if strip {
			diff = percentSuffix.ReplaceAllString(diff, "")
		}
		return append(cells, textCell(diff))
	}
	strengthFormat := func(v float64) string { return metricText(metricStrength, &v) }
	conductivityFormat := func(v float64) string { return metricText(metricConductivity, &v) }
	volumeFormat := func(v float64) string { return fixedText(v, 3) }
	same := "—"
	if previous.label == current.label {
		same = "同じ"
	}
	rows := [][]chatCell{
		{textCell("配合"), textCell(previous.label), textCell(current.label), textCell(same)},
		row(r.d.metricHeading(metricConductivity)+" ("+conductivityUnit+")", []*float64{previous.conductivity, current.conductivity}, conductivityFormat, false),
		row("圧縮強度 (N/mm²)", []*float64{previous.strength, current.strength}, strengthFormat, false),
		row("練る量 (m³)", []*float64{&totals[0], &totals[1]}, volumeFormat, true),
		row("使う分の費用 (円)", []*float64{&orders[0].usedYen, &orders[1].usedYen}, yenText, true),
		row("買う金額 (円)", []*float64{&orders[0].yen, &orders[1].yen}, yenText, true),
	}
	return section("change", "変わる点", table("change", "前の結果と今の結果の違い", []chatColumn{
		{Key: "item", Label: "項目", Align: "name"}, {Key: "previous", Label: "前の結果", Align: "num"}, {Key: "current", Label: "今の結果", Align: "num"}, {Key: "difference", Label: "差", Align: "num"},
	}, rows))
}

/* ---------- 実際に行った処理 ---------- */

func (d *chatData) guideSourceIDs(plans []*guidePlan) []int {
	var ids []int
	for _, p := range plans {
		if p.interpolated {
			for _, a := range guideAnchors {
				if !slices.Contains(ids, a.mixID) {
					ids = append(ids, a.mixID)
				}
			}
		} else if !slices.Contains(ids, p.mix.ID) {
			ids = append(ids, p.mix.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

// amountSteps は、配合の単位量と、材料の荷姿と単価を調べた件数。
func (d *chatData) amountSteps(mixIDs []int, title string) [2]chatStep {
	amounts := 0
	var materialIDs []int
	for _, id := range mixIDs {
		mix := d.mixByID[id]
		if mix == nil {
			continue
		}
		recipe := d.recipeOf(mix)
		amounts += len(recipe)
		for _, item := range recipe {
			if !slices.Contains(materialIDs, item.material.ID) {
				materialIDs = append(materialIDs, item.material.ID)
			}
		}
	}
	packages := 0
	for _, id := range materialIDs {
		packages += len(latestPackages(d.materialIDs[id]))
	}
	return [2]chatStep{{Title: title, Count: amounts}, {Title: "材料の荷姿と単価を調べる", Count: packages}}
}

func (r *guideRun) candidateSteps() []chatStep {
	d := r.d
	c := r.cond()
	measured := 0
	for key, result := range d.results {
		if key.curingID != c.curingID || key.age != c.age {
			continue
		}
		if r.design.TypeID != nil && d.mixByID[key.mixID].MixTypeID != *r.design.TypeID {
			continue
		}
		for _, v := range []*float64{result.gravity, result.strength, result.conductivity} {
			if v != nil {
				measured++
			}
		}
	}
	plans := guideListPool(d.guideFeasible(r.design))
	ids := []int{guideAnchors[0].mixID, guideAnchors[1].mixID}
	if len(plans) > 0 {
		ids = d.guideSourceIDs(plans)
	}
	amount := d.amountSteps(ids, "候補にする配合の単位量を調べる")
	return []chatStep{{Title: "4週の測定結果を調べる", Count: measured}, amount[0], amount[1]}
}

func (r *guideRun) resultSteps(plan *guidePlan, g guideDesign, total float64) []chatStep {
	d := r.d
	ids := d.guideSourceIDs([]*guidePlan{plan})
	amount := d.amountSteps(ids, "選んだ配合の単位量を調べる")
	absorbed := 0
	for _, id := range ids {
		if _, ok := d.absorbedWater[id]; ok {
			absorbed++
		}
	}
	return []chatStep{amount[0], {Title: "練混ぜの記録から吸水分を調べる", Count: absorbed}, amount[1], r.calcStep(plan, g, total)}
}

func calcVolume(m3 float64) string { return calcNumber(m3) + " m³" }

// calcStep は、量を計算した式（名前と式）。式を計算し直すと、表の量になる。
func (r *guideRun) calcStep(plan *guidePlan, g guideDesign, total float64) chatStep {
	d := r.d
	q := g.Quantity
	volume := *quantityM3(q)
	batches := batchCount(total, g.MixerL)
	times := calcNumber(total)
	var lines []chatItem
	add := func(name, formula string) { lines = append(lines, chatItem{Term: name, Text: formula}) }
	switch q.Method {
	case quantityArea:
		add("作る量", plainNumber(*q.Area)+" m² × "+plainNumber(*q.Thickness/1000)+" m = "+calcVolume(volume))
	case quantitySpecimens:
		add("作る量", quantityText(q)+" = "+calcVolume(volume))
	}
	add("練る量", calcVolume(volume)+" × "+calcNumber(1+g.SparePct/100)+"（割増 "+numberText(g.SparePct)+"%） = "+calcVolume(total))
	exact := math.Abs(float64(total*1000)/g.MixerL-float64(batches)) < planEpsilon
	rounding := "（切り上げ）"
	if exact {
		rounding = ""
	}
	add("回数", localeNumber(float64(total*1000), 0, 1)+" L ÷ "+numberText(g.MixerL)+" L → "+itoa(batches)+" 回"+rounding)

	if plan.interpolated {
		low, high, _ := d.guideEnds()
		from, to := d.absorbedWater[low.ID], d.absorbedWater[high.ID]
		add("1 m³ の量", shortMixName(low)+" と "+shortMixName(high)+" の比率を直線で結び、空気量と比重から求める")
		if plan.absorbed != nil {
			share := (plan.ratio - guideAnchors[0].ratio) / (guideAnchors[1].ratio - guideAnchors[0].ratio)
			add("吸水分", calcNumber(from)+" + ("+calcNumber(to)+" − "+calcNumber(from)+") × "+calcNumber(share)+" = "+calcNumber(*plan.absorbed)+" kg/m³")
		}
	}
	units := plan.chatUnits()
	for _, u := range plan.units {
		isWater := u.material.Category == "水"
		kg := u.kg
		if isWater {
			kg += num(plan.absorbed)
		}
		weighed := float64(kg * total)
		unit := d.amountUnit(u.material, plan.unitMix)
		result := d.amountText(u.material, weighed, plan.unitMix)
		name := d.summaryName(u.material, units)
		if isLightweight(u.material) && d.lightKind(u.material) == "ビーズ" {
			name = "ビーズ"
		}
		formula := calcNumber(u.kg) + " kg/m³ × " + times
		if isWater && num(plan.absorbed) > 0 {
			formula = "(有効 " + calcNumber(u.kg) + " + 吸水 " + calcNumber(*plan.absorbed) + ") kg/m³ × " + times
		}
		switch unit {
		case "L":
			formula += " ÷ " + calcNumber(num(u.material.BulkDensityKgPerL)) + " kg/L"
		case "ml":
			formula += " ÷ 比重 " + calcNumber(num(u.material.SpecificGravity)) + " × 1,000"
		}
		suffix := ""
		if isWater && plan.absorbed == nil {
			suffix = "（有効水量）"
		}
		add(name, formula+" = "+result+suffix)
	}
	if batches > 1 {
		add("1 回の量", "全量 ÷ "+itoa(batches))
	}
	return chatStep{Title: "量を計算する", Count: len(lines), Lines: lines}
}

/* ---------- レポート ---------- */

// reportZone は、レポートの作成日を書く時刻（日本時間）。
var reportZone = time.FixedZone("JST", 9*60*60)

// reportQuestion は、結果のあとに聞く確認。OK を選ぶと、A4 のレポートを出す（guide_report）。
const reportQuestion = "この配合でよいですか？"

// showReport は、結果を出した配合の、A4 1 枚のレポート。内容は結果の回答と同じ計算で、金額・1 m³ の配合・質量の内訳・物性と目標・強度の図を並べる。
// 結果を出していないとき（結果の前の操作）は、いまの質問に戻る。
func (r *guideRun) showReport() chatTurn {
	if r.last == nil || r.last.Pick == nil {
		return r.resume()
	}
	g := r.last.clone()
	plan := r.d.guideResolve(*g.Pick, r.cond())
	total, ok := batchTotal(g)
	if plan == nil || !ok {
		return r.resume()
	}
	order := guideOrderOf(plan, total)
	t := g.targets()
	strength := r.strengthSection(plan, t)
	strength.Children = slices.DeleteFunc(slices.Clone(strength.Children), func(b chatBlock) bool { return b.Type == "details" })

	reply := emptyReply(kindGuideReport, "シミュレーションレポート")
	reply.Detail = plan.label + " を " + volumeText(total) + " 練る"
	reply.Premise = resultPremiseOf(g)
	reply.Blocks = []chatBlock{
		{Type: "paragraph", ID: "report_date", Text: "作成日 " + time.Now().In(reportZone).Format("2006年1月2日")},
		r.weighSection(plan, g, total, order, batchCount(total, g.MixerL), true),
		r.recipeSection(plan),
		r.compositionBlock(plan),
		r.propertyBlock(plan, t),
		strength,
		{Type: "note", ID: "report_note", Text: "このレポートの値はすべて架空です（実測値・規格値・製品値ではありません）。"},
	}
	reply.Actions = r.resultFollowUps()
	return r.turn(reply, stepResult)
}

// compositionBlock は、1 m³ の質量の内訳（レポートの図の元）。水は、軽量骨材が吸う分を足した、量る水。
func (r *guideRun) compositionBlock(plan *guidePlan) chatBlock {
	masses := make([]float64, len(plan.units))
	var sum float64
	for i, u := range plan.units {
		masses[i] = u.kg
		if u.material.Category == "水" {
			masses[i] += num(plan.absorbed)
		}
		sum += masses[i]
	}
	var rows [][]chatCell
	for i, u := range plan.units {
		share := masses[i] / sum * 100
		shareText := fixedText(share, 1)
		if share < 0.05 {
			shareText = "0.1 未満"
		}
		rows = append(rows, []chatCell{textCell(r.d.materialLabel(u.material)), numberCell(masses[i], smallText(masses[i])), numberCell(share, shareText)})
	}
	block := table("composition", "1 m³ の質量の内訳", []chatColumn{
		{Key: "material", Label: "材料", Align: "name"}, {Key: "mass_kg", Label: "質量 (kg/m³)", Align: "num"}, {Key: "share", Label: "割合 (%)", Align: "num"},
	}, rows)
	block.Text = "合計 " + fixedText(sum, 0) + " kg"
	return block
}
