package main

// ガイドの結果（練る量・使う材料と量・物性。直したあとの変わる点、2 配合の間の根拠）。A3 横のレポートは guide_report.go、実際に行った処理は guide_steps.go。
// 画面の JS（propose.ts の createProposal ほか）の値と文を作る。
// 数値のマスは、丸める前の値（v）と表示の文字（t）の両方を返す。

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// chatVerdict は、目標を満たすかの判定。
type chatVerdict struct {
	OK   bool   `json:"ok"`
	Text string `json:"text"`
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
		choice("OK", "A3 横のレポートを作ります", chatOp{Type: opGuideReport}),
		choice("条件を変える", "作る量・割増・ミキサーなどを直します", chatOp{Type: opGuideFix}))
	r.done = true
	last := g.clone()
	r.last = &last
	return r.turn(reply, stepResult)
}

// reportQuestion は、結果のあとに聞く確認。OK を選ぶと、A3 横のレポートを出す（guide_report）。
const reportQuestion = "この配合でよいですか？"

// lastResult は、最後に出した結果の設計・配合・作る量。結果を出していないとき・配合や量が決まらないときは false。
func (r *guideRun) lastResult() (guideDesign, *guidePlan, float64, bool) {
	if r.last == nil || r.last.Pick == nil {
		return guideDesign{}, nil, 0, false
	}
	g := r.last.clone()
	plan := r.d.guideResolve(*g.Pick, r.cond())
	total, ok := batchTotal(g)
	return g, plan, total, ok && plan != nil
}

// recapResult は、完了したガイドの結果を、もう一度出す（「さっきの結果をまとめて」）。数値と文は、結果と同じ計算で Go が作る。
// 確認の質問は付けない（レポートは、最初の結果の「OK」で出す）。結果を出していないときは、いまの質問に戻る。
func (r *guideRun) recapResult() chatTurn {
	g, plan, total, ok := r.lastResult()
	if !r.done || !ok {
		return r.resume()
	}
	reply := r.proposal(plan, g, total, guideOrderOf(plan, total), nil, guideDesign{})
	reply.Actions = r.resultFollowUps()
	return r.turn(reply, stepResult)
}

// mixingText は、何をどれだけ練るか（結果の見出しと、レポートの題）。種類の名前を入れて、何の配合かが分かるようにする: 「断熱コンクリート（P:C=4.8:1）を 1.05 m³ 練る」
func (r *guideRun) mixingText(plan *guidePlan, total float64) string {
	subject := plan.label
	if name := r.d.typeName(plan.mixTypeID); name != "" {
		subject = name + "（" + plan.label + "）"
	}
	return subject + "を " + volumeText(total) + " 練る"
}

// mixerSentenceOf は、結果の見出しの 2 文目（ミキサーで何回練るか）。1 回で足りるときは「分けて」と言わない。
func mixerSentenceOf(mixerL float64, batches int) string {
	if batches <= 1 {
		return numberText(mixerL) + " L のミキサー 1 回で練れます。"
	}
	return numberText(mixerL) + " L のミキサーで " + itoa(batches) + " 回に分けて練ります。"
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
	reply := emptyReply(kindGuideResult, r.mixingText(plan, total)+"計画ができました。"+mixerSentenceOf(g.MixerL, batches))
	reply.Detail = detail
	reply.Premise = resultPremiseOf(g)

	reply.Blocks = []chatBlock{
		r.weighSection(plan, g, total, order, batches, false),
		r.propertyBlock(plan, t),
	}
	// 金額・1 m³ の配合・強度の図は、レポートに出す。結果には、直したときの変わる点と、2 配合の間の根拠だけを足す
	if previous != nil {
		reply.Blocks = append(reply.Blocks, r.changeSection(previous, previousDesign, plan, g, total))
	}
	if plan.interpolated {
		if basis, ok := r.basisSection(plan); ok {
			reply.Blocks = append(reply.Blocks, basis)
		}
	}
	return reply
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
