package main

// ガイドの A3 横のレポート（金額・1 m³ の配合・質量の内訳・断熱性の図・強度の曲線）。使う材料と量・物性は、結果（guide_result.go）と同じ部品で作る。
// 画面の JS（report.ts の createStrengthSection）の値と文を作る。グラフは値だけを返し、描画は画面と PDF。

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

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

// chatConductivityChart は、熱伝導率の図の値（横が絶乾比重、縦が熱伝導率。登録の配合を点で並べ、選んだ配合に印を付ける）。
type chatConductivityChart struct {
	Points []chatConductivityPoint `json:"points"` // 絶乾比重の小さい順
	XTitle string                  `json:"x_title"`
	YTitle string                  `json:"y_title"`
	Limit  *float64                `json:"limit"` // 目標の熱伝導率（以下）。なければ null
}

type chatConductivityPoint struct {
	Name     string  `json:"name"`
	X        float64 `json:"x"`  // 絶乾比重
	Y        float64 `json:"y"`  // 熱伝導率
	XT       string  `json:"xt"` // 表示の文字
	YT       string  `json:"yt"`
	Selected bool    `json:"selected"` // 選んだ配合
}

// showReport は、結果を出した配合の、A3 横 1 枚のレポート。内容は結果の回答と同じ計算で、金額・1 m³ の配合・質量の内訳・物性と目標・強度の図を並べる。
// 結果を出していないとき（結果の前の操作）は、いまの質問に戻る。
func (r *guideRun) showReport() chatTurn {
	g, plan, total, ok := r.lastResult()
	if !ok {
		return r.resume()
	}
	order := guideOrderOf(plan, total)
	t := g.targets()

	reply := emptyReply(kindGuideReport, "シミュレーションレポート")
	reply.Detail = r.mixingText(plan, total)
	premise := resultPremiseOf(g)
	reply.Premise = premise
	batches := batchCount(total, g.MixerL)
	reply.Blocks = []chatBlock{
		// 紙の上の情報欄（項目と値。作る量と目標は、結果の前提条件と同じ文）
		{Type: "facts", ID: "report_info", Items: []chatItem{
			{Term: "配合", Text: plan.label},
			{Term: "練る量", Text: volumeText(total) + "（" + numberText(g.MixerL) + " L のミキサーで " + itoa(batches) + " 回）"},
			{Term: "作る量", Text: premise[0]},
			{Term: "作成日", Text: time.Now().In(japanTime).Format("2006年1月2日")},
			{Term: "目標", Text: strings.Join(premise[1:], "／")},
		}},
		r.weighSection(plan, g, total, order, batches, true),
		r.recipeSection(plan),
		r.compositionBlock(plan),
		r.propertyBlock(plan, t),
	}
	if conductivity, ok := r.conductivitySection(plan, t); ok {
		reply.Blocks = append(reply.Blocks, conductivity)
	}
	reply.Blocks = append(reply.Blocks,
		r.strengthSection(plan, t),
		chatBlock{Type: "note", ID: "report_note", Text: "このレポートの値はすべて架空です（実測値・規格値・製品値ではありません）。"},
	)
	reply.Actions = r.resultFollowUps()
	// OK のあと、シートの前に出す一言（会話の返事として）
	r.notice("選んだ内容を A3 横 1 枚のレポートにまとめました。紙の右上の「↓」を押すと PDF で保存でき、「レポート」タブにも残ります。")
	reply.Divider = "シミュレーションが完了しました。ガイドモードを終了します。"
	return r.turn(reply, stepResult)
}

func (r *guideRun) recipeSection(plan *guidePlan) chatBlock {
	blocks := r.d.recipeBlocks(plan.asChatPlan())
	blocks[0].Title = ""
	return section("recipe", "この配合（1 m³）", blocks...)
}

// conductivitySection は、断熱性の図（比重と熱伝導率）。断熱性のある登録の配合を点で並べ、選んだ配合を強調する。
// 選んだ配合の値がないか、点が 2 つに満たないときは出さない（ok が false）。
func (r *guideRun) conductivitySection(plan *guidePlan, t guideTargets) (block chatBlock, ok bool) {
	d := r.d
	pointOf := func(p *guidePlan, selected bool) (chatConductivityPoint, bool) {
		if p.gravity == nil || p.conductivity == nil {
			return chatConductivityPoint{}, false
		}
		return chatConductivityPoint{
			Name: p.label, X: *p.gravity, Y: *p.conductivity,
			XT: metricText(metricGravity, p.gravity), YT: metricText(metricConductivity, p.conductivity), Selected: selected,
		}, true
	}
	var points []chatConductivityPoint
	found := false
	for _, p := range d.guideAllPlans(r.cond(), nil) {
		selected := !plan.interpolated && p.mix == plan.mix
		if p.interpolated || (!isInsulating(p) && !selected) {
			continue
		}
		if point, has := pointOf(p, selected); has {
			points = append(points, point)
			found = found || selected
		}
	}
	if plan.interpolated {
		if point, has := pointOf(plan, true); has {
			points = append(points, point)
			found = true
		}
	}
	if !found || len(points) < 2 {
		return chatBlock{}, false
	}
	slices.SortStableFunc(points, func(a, b chatConductivityPoint) int { return cmp.Compare(a.X, b.X) })
	chart := &chatConductivityChart{
		Points: points,
		XTitle: metricNames[metricGravity] + "（−）",
		YTitle: d.metricHeading(metricConductivity) + "（" + conductivityUnit + "）",
		Limit:  t.conductivity,
	}
	return section("conductivity", "断熱性（比重と熱伝導率）",
		chatBlock{Type: "conductivity_chart", ID: "conductivity_chart", Label: "配合ごとの絶乾比重と熱伝導率。選んだ配合は " + plan.label + " です。", Conductivity: chart},
		chatBlock{Type: "note", ID: "conductivity_note", Text: "熱伝導率は絶乾の値です。大きい点が、この配合です。"},
	), true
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
	band := "±" + itoa(int(jsRound(guideStrengthBand*100))) + "%"
	return section("strength", title,
		chatBlock{Type: "strength_curve", ID: "strength_curve", Label: d.strengthChartLabel(plan), Strength: curve},
		chatBlock{Type: "note", ID: "strength_note", Text: "曲線は " + itoa(len(known)) + " 点を通るように引いた線で、予測モデルではありません。幅の " + band + " は固定です。"},
	)
}

func (d *chatData) strengthChartLabel(plan *guidePlan) string {
	if plan.interpolated {
		return "提案の配合（" + plan.label + "）"
	}
	return plan.mix.Name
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
