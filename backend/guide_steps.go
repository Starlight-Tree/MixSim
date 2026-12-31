package main

// ガイドの、実際に行った処理（調べた件数と、量を計算した式）。
// 画面の JS（propose.ts の calcStepOf ほか）の値と文を作る。

import (
	"math"
	"slices"
)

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
