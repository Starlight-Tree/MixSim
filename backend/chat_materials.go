package main

// チャットの材料の回答（材料を答える・比べる lookup_materials）。
// 文の組み立ては、画面の JS（frontend/public/legacy/ask.js の materialAnswer）と同じ文字にする。

import "strings"

func (d *chatData) lookupMaterials(op chatOp) chatTurn {
	materials := d.materialsOf(op.MaterialIDs)
	names := make([]string, len(materials))
	packageRows := 0
	for i, m := range materials {
		names[i] = d.materialLabel(m)
		packageRows += len(m.Packages)
	}
	asksPrice := op.Asked == askedPrice
	understood := []chatUnderstood{{Label: "材料", Text: strings.Join(names, "、")}}
	if asksPrice {
		understood = append(understood, chatUnderstood{Label: "聞いた内容", Text: "単価"})
	}
	steps := []chatStep{
		{Title: "材料の登録を調べる", Count: len(materials)},
		{Title: "材料の荷姿と単価を調べる", Count: packageRows},
	}
	reply := emptyReply(kindMaterialLookup, "")
	for _, m := range materials {
		reply.Refs = append(reply.Refs, d.materialRef(m))
	}
	turn := chatTurn{reply: reply, understood: understood, steps: steps, state: recentState(nil)}

	if asksPrice {
		turn.reply.Headline, turn.reply.Detail = d.priceHeadline(materials), "税抜で、1 kg あたりがいちばん安い荷姿の値です。"
		rows := make([][]chatCell, len(materials))
		for i, m := range materials {
			rows[i] = []chatCell{textCell(names[i]), textCell(d.packText(m)), d.kgPriceCell(m)}
		}
		turn.reply.Blocks = []chatBlock{table("material_price", "材料の単価", []chatColumn{
			{Key: "material", Label: "材料", Align: "name"}, {Key: "package", Label: "荷姿・価格"}, {Key: "yen_per_kg", Label: "単価 (円/kg)", Align: "num"},
		}, rows)}
		return turn
	}

	columns := []chatColumn{{Key: "item", Label: "項目", Align: "name"}}
	for _, m := range materials {
		columns = append(columns, chatColumn{Key: "material_" + itoa(m.ID), Label: d.materialLabel(m), Align: "num"})
	}
	density := func(v *float64) chatCell {
		if v == nil {
			return textCell("—")
		}
		return numberCell(*v, formatDensity(*v))
	}
	type attribute struct {
		label  string
		cellOf func(*Material) chatCell
	}
	attributes := []attribute{
		{"分類", func(m *Material) chatCell { return textCell(m.Category) }},
		{"比重（水=1）", func(m *Material) chatCell { return density(m.SpecificGravity) }},
		{"単位容積質量 (kg/L)", func(m *Material) chatCell { return density(m.BulkDensityKgPerL) }},
		{"単価 (円/kg)", d.kgPriceCell},
		{"使っている配合", func(m *Material) chatCell {
			n := d.usedMixCount(m)
			return numberCell(float64(n), itoa(n)+" 件")
		}},
	}
	rows := make([][]chatCell, len(attributes))
	for i, a := range attributes {
		row := []chatCell{textCell(a.label)}
		for _, m := range materials {
			row = append(row, a.cellOf(m))
		}
		rows[i] = row
	}
	if len(materials) == 1 {
		m := materials[0]
		turn.reply.Headline = names[0] + "は、" + m.Category + "です。"
		if m.Category == m.Name {
			turn.reply.Headline = names[0] + "の登録内容です。"
		}
		turn.reply.Detail = deref(m.Description)
		turn.reply.Blocks = []chatBlock{table("material_info", "材料の登録内容", columns, rows)}
		return turn
	}
	notes := make([]chatItem, len(materials))
	summaries := make([]string, len(materials))
	for i, m := range materials {
		notes[i] = chatItem{Term: names[i], Text: deref(m.Description)}
		summaries[i] = names[i] + "は「" + deref(m.Summary) + "」"
	}
	turn.reply.Headline = "違いを比べました。"
	turn.reply.Detail = strings.Join(summaries, "、") + "です。"
	turn.reply.Blocks = []chatBlock{
		table("material_compare", "材料の比較", columns, rows),
		{Type: "notes", ID: "material_notes", Items: notes},
	}
	return turn
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (d *chatData) kgPriceCell(m *Material) chatCell {
	p := lowestKgPrice(m)
	if p == nil {
		return textCell("—")
	}
	return numberCell(*p, formatKgPrice(p))
}

func (d *chatData) packText(m *Material) string {
	options := priceOptions(m)
	if len(options) == 0 {
		return "登録なし"
	}
	pack := options[0]
	return pack.PackageType + " " + plainNumber(pack.ContentAmount) + " " + pack.ContentUnit + "・" + yenText(float64(pack.PriceYen)) + " 円"
}

func (d *chatData) priceHeadline(materials []*Material) string {
	if len(materials) == 1 {
		m := materials[0]
		if len(priceOptions(m)) > 0 {
			return d.materialLabel(m) + "の単価は、1 kg あたり " + formatKgPrice(lowestKgPrice(m)) + " 円です。"
		}
		return d.materialLabel(m) + "は、単価の登録がありません。"
	}
	parts := make([]string, len(materials))
	for i, m := range materials {
		price := "登録なし"
		if len(priceOptions(m)) > 0 {
			price = formatKgPrice(lowestKgPrice(m)) + " 円"
		}
		parts[i] = d.materialLabel(m) + "が " + price
	}
	return "1 kg あたりの単価は、" + strings.Join(parts, "、") + "です。"
}

// usedMixCount は、その材料を使っている配合の数。
func (d *chatData) usedMixCount(m *Material) int {
	n := 0
	for i := range d.mixes {
		for _, item := range d.mixes[i].Materials {
			if item.MaterialID == m.ID {
				n++
				break
			}
		}
	}
	return n
}
