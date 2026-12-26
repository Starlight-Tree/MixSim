package main

// ガイドの計算（正本）。画面の JS（frontend/src/legacy/plan.ts・propose.ts・report.ts・script.ts）の計算を移した。
// 浮動小数の計算の順は JS のまま変えない（Go が積と和を 1 つの命令にまとめないよう、積は float64() で丸める）。
// 同点は「先のもの」が勝つ（slices.SortStableFunc・先頭から比べる。map の順に頼らない）。
// 結果は testdata/chat/guide-golden.json（JS の出力）と照合する。

import (
	"cmp"
	"math"
	"slices"
)

func ptrFloat(v float64) *float64 { return &v }

// num は、JavaScript の Number(null)（値なしは 0）。
func num(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

type guideUnit struct {
	material *Material
	kg       float64
}

// guidePlan は、提案できる配合。登録の配合か、2 配合の間（interpolated）。
type guidePlan struct {
	label         string
	interpolated  bool
	ratio         float64 // 2 配合の間のときの P:C
	mix           *Mix    // 登録の配合（2 配合の間は nil）
	mixTypeID     int
	unitMix       *Mix // 量の単位を決める配合（2 配合の間は下端の配合）
	gravity       *float64
	strength      *float64
	conductivity  *float64
	airDryGravity *float64
	cost          float64
	ratios        []chatRatio
	air           float64
	units         []guideUnit
	absorbed      *float64 // 軽量骨材の吸水分（kg/m³）。記録がなければ nil
}

// key は、候補の印（state.shown_keys と guide_pick の pick_key）。登録の配合は m<id>、2 配合の間は r<P:C>。
func (p *guidePlan) key() string {
	if p.interpolated {
		return "r" + numberText(p.ratio)
	}
	return "m" + itoa(p.mix.ID)
}

func (p *guidePlan) pick() guidePick {
	if p.interpolated {
		r := p.ratio
		return guidePick{Ratio: &r}
	}
	id := p.mix.ID
	return guidePick{MixID: &id}
}

// asChatPlan は、登録の配合の表示（recipeBlocks）に渡す形。量の単位は unitMix で決める。
func (p *guidePlan) asChatPlan() *chatPlan {
	units := make([]chatUnit, len(p.units))
	for i := range p.units {
		kg := p.units[i].kg
		units[i] = chatUnit{material: p.units[i].material, kg: &kg}
	}
	return &chatPlan{
		mix: p.unitMix, gravity: p.gravity, strength: p.strength, conductivity: p.conductivity, cost: p.cost, air: p.air,
		units: units, ratios: p.ratios,
	}
}

func (p *guidePlan) chatUnits() []chatUnit { return p.asChatPlan().units }

// guidePoint は、散布図の点（配合の値。量の空欄があっても測定値があれば出す。画面の reportValuesOf）。
type guidePoint struct {
	label, name                                          string
	mixID                                                int // 提案の配合（2 配合の間）は 0
	strength, conductivity, gravity, airDryGravity, cost *float64
}

func (d *chatData) guideEnds() (low, high *Mix, ok bool) {
	low, high = d.mixByID[guideAnchors[0].mixID], d.mixByID[guideAnchors[1].mixID]
	return low, high, low != nil && high != nil
}

func (d *chatData) airDryGravityOf(gravity *float64, mixID int, c chatCondition) *float64 {
	// 気乾の含水率は 28 日の値だけ
	if c.age != chatAirDryAge || gravity == nil {
		return nil
	}
	moisture, ok := d.airDryMoisture[[2]int{mixID, c.curingID}]
	if !ok {
		return nil
	}
	v := *gravity * (1 + moisture/100)
	return &v
}

// guideRegistered は、登録の配合の値。測定値がないか、1 m³ の量に空欄があれば nil（量を 0 として計算しない）。
func (d *chatData) guideRegistered(mix *Mix, c chatCondition) *guidePlan {
	p := d.registeredPlan(mix, c)
	if p == nil {
		return nil
	}
	units := make([]guideUnit, len(p.units))
	for i, u := range p.units {
		units[i] = guideUnit{material: u.material, kg: *u.kg}
	}
	plan := &guidePlan{
		label: shortMixName(mix), mix: mix, mixTypeID: mix.MixTypeID, unitMix: mix,
		gravity: p.gravity, strength: p.strength, conductivity: p.conductivity,
		airDryGravity: d.airDryGravityOf(p.gravity, mix.ID, c),
		cost:          p.cost, ratios: p.ratios, air: p.air, units: units,
	}
	if v, ok := d.absorbedWater[mix.ID]; ok {
		plan.absorbed = &v
	}
	return plan
}

// guidePointOf は、配合の値（測定値がなければ nil）。
func (d *chatData) guidePointOf(mix *Mix, c chatCondition) *guidePoint {
	result := d.results[chatResultKey{mixID: mix.ID, curingID: c.curingID, age: c.age}]
	if result == nil {
		return nil
	}
	point := &guidePoint{
		label: shortMixName(mix), name: mix.Name, mixID: mix.ID,
		gravity: result.gravity, strength: result.strength, conductivity: result.conductivity,
		airDryGravity: d.airDryGravityOf(result.gravity, mix.ID, c),
	}
	if cost, ok := costPerM3(d.unitsOf(mix)); ok {
		point.cost = &cost
	}
	return point
}

func (p *guidePlan) point() *guidePoint {
	cost := p.cost
	point := &guidePoint{
		label: p.label, name: "提案の配合（" + p.label + "）", gravity: p.gravity, strength: p.strength, conductivity: p.conductivity,
		airDryGravity: p.airDryGravity, cost: &cost,
	}
	if p.mix != nil {
		point.name, point.mixID = p.mix.Name, p.mix.ID
	}
	return point
}

func ratioIn(mix *Mix, materialID int) float64 {
	for _, item := range mix.Materials {
		if item.MaterialID == materialID {
			return item.Ratio
		}
	}
	return 0
}

// guideAt は、実測の 2 配合の間を直線で結んだ配合（P:C が端なら登録の配合）。値が足りなければ nil。
func (d *chatData) guideAt(ratio float64, c chatCondition) *guidePlan {
	low, high, ok := d.guideEnds()
	if !ok {
		return nil
	}
	for i, end := range []*Mix{low, high} {
		if math.Abs(guideAnchors[i].ratio-ratio) < planEpsilon {
			return d.guideRegistered(end, c)
		}
	}
	t := (ratio - guideAnchors[0].ratio) / (guideAnchors[1].ratio - guideAnchors[0].ratio)
	lerp := func(from, to float64) float64 { return from + float64((to-from)*t) }

	var materials []*Material
	seen := map[int]bool{}
	for _, mix := range []*Mix{low, high} {
		for _, item := range d.recipeOf(mix) {
			if !seen[item.material.ID] {
				seen[item.material.ID] = true
				materials = append(materials, item.material)
			}
		}
	}
	slices.SortStableFunc(materials, byColumnOrder)
	ratios := make([]chatRatio, len(materials))
	for i, m := range materials {
		ratios[i] = chatRatio{material: m, ratio: lerp(ratioIn(low, m.ID), ratioIn(high, m.ID))}
	}
	air := lerp(low.AirContentPct, high.AirContentPct)
	// 容積の合計が 1 m³ になる量
	var litres float64
	for _, r := range ratios {
		litres += r.ratio / num(r.material.SpecificGravity)
	}
	units := make([]guideUnit, len(ratios))
	chatUnits := make([]chatUnit, len(ratios))
	for i, r := range ratios {
		kg := float64(r.ratio*(1000-float64(air*10))) / litres
		units[i] = guideUnit{material: r.material, kg: kg}
		chatUnits[i] = chatUnit{material: r.material, kg: &kg}
	}
	from, to := d.guidePointOf(low, c), d.guidePointOf(high, c)
	if from == nil || to == nil {
		return nil
	}
	cost, _ := costPerM3(chatUnits)
	plan := &guidePlan{
		label: "P:C=" + plainNumber(ratio) + ":1", interpolated: true, ratio: ratio, mixTypeID: guideTypeID, unitMix: low,
		cost: cost, ratios: ratios, air: air, units: units,
	}
	plan.gravity = ptrFloat(lerp(num(from.gravity), num(to.gravity)))
	if from.airDryGravity != nil && to.airDryGravity != nil {
		plan.airDryGravity = ptrFloat(lerp(*from.airDryGravity, *to.airDryGravity))
	}
	plan.strength = ptrFloat(lerp(num(from.strength), num(to.strength)))
	plan.conductivity = ptrFloat(lerp(num(from.conductivity), num(to.conductivity)))
	wetFrom, okFrom := d.absorbedWater[low.ID]
	wetTo, okTo := d.absorbedWater[high.ID]
	if okFrom && okTo {
		plan.absorbed = ptrFloat(lerp(wetFrom, wetTo))
	}
	return plan
}

// guideResolve は、決めた配合の値。値がないか、範囲外なら nil。
func (d *chatData) guideResolve(pick guidePick, c chatCondition) *guidePlan {
	if pick.MixID != nil {
		if mix := d.mixByID[*pick.MixID]; mix != nil {
			return d.guideRegistered(mix, c)
		}
		return nil
	}
	ratio := *pick.Ratio
	// 2 配合の間と同じ骨材の登録 → 2 配合の間 → ほかの骨材のパーライトの登録（範囲の外の P:C）の順
	if plan := d.guideRegisteredAt(ratio, c, d.guideCovers); plan != nil {
		return plan
	}
	if ratio >= guideAnchors[0].ratio && ratio <= guideAnchors[1].ratio {
		return d.guideAt(ratio, c)
	}
	return d.guideRegisteredAt(ratio, c, func(light *Material) bool { return d.lightKind(light) == lightKinds[0] })
}

// guideRegisteredAt は、P:C が ratio の登録の断熱コンクリートのうち、covers に合う軽量骨材の、先の物の値。値がある配合がなければ nil。
// 名前は登録のときに変えられるので、比は材料の比率から見る。
func (d *chatData) guideRegisteredAt(ratio float64, c chatCondition, covers func(light *Material) bool) *guidePlan {
	for _, b := range d.predictionBases() {
		if math.Abs(b.ratio-ratio) >= planEpsilon || !covers(b.light) {
			continue
		}
		if plan := d.guideRegistered(b.mix, c); plan != nil {
			return plan
		}
	}
	return nil
}

// guideCandidates は、2 配合の間を P:C の刻みで並べた配合（両端は登録の配合）。
func (d *chatData) guideCandidates(c chatCondition) []*guidePlan {
	count := int(jsRound((guideAnchors[1].ratio - guideAnchors[0].ratio) / guideRatioStep))
	var plans []*guidePlan
	for i := 0; i <= count; i++ {
		ratio := jsRound(float64(guideAnchors[0].ratio+float64(float64(i)*guideRatioStep))*100) / 100
		if plan := d.guideAt(ratio, c); plan != nil {
			plans = append(plans, plan)
		}
	}
	return plans
}

// guideAllPlans は、登録の配合と、2 配合の間の配合。同じ骨材で同じ比の登録があれば、間の配合は出さない（同じ比が 2 つ並ばないように）。
func (d *chatData) guideAllPlans(c chatCondition, typeID *int) []*guidePlan {
	var plans []*guidePlan
	for i := range d.mixes {
		if typeID != nil && d.mixes[i].MixTypeID != *typeID {
			continue
		}
		if plan := d.guideRegistered(&d.mixes[i], c); plan != nil {
			plans = append(plans, plan)
		}
	}
	if typeID == nil || *typeID == guideTypeID {
		for _, plan := range d.guideCandidates(c) {
			if plan.interpolated && d.guideRegisteredAt(plan.ratio, c, d.guideCovers) == nil {
				plans = append(plans, plan)
			}
		}
	}
	return plans
}

/* ---------- 目標の判定 ---------- */

type guideRule struct{ key, sense string }

// 目標にできる項目。以上は大きいほど、以下は小さいほどよい
var guideRules = []guideRule{{metricConductivity, "以下"}, {metricStrength, "以上"}}

func (t guideTargets) limit(key string) *float64 {
	if key == metricStrength {
		return t.strength
	}
	return t.conductivity
}

func (p *guidePlan) value(key string) *float64 {
	switch key {
	case metricStrength:
		return p.strength
	case metricConductivity:
		return p.conductivity
	case metricGravity:
		return p.gravity
	case metricAirDry:
		return p.airDryGravity
	}
	cost := p.cost
	return &cost
}

func meetsRule(p *guidePlan, t guideTargets, rule guideRule) bool {
	limit := t.limit(rule.key)
	if limit == nil {
		return true
	}
	if rule.sense == "以上" {
		return num(p.value(rule.key)) >= *limit-planEpsilon
	}
	return num(p.value(rule.key)) <= *limit+planEpsilon
}

func meetsAll(p *guidePlan, t guideTargets) bool {
	for _, rule := range guideRules {
		if !meetsRule(p, t, rule) {
			return false
		}
	}
	return true
}

// failedTargets は、届かない目標（強度が先）。
func failedTargets(p *guidePlan, t guideTargets) []guideRule {
	var failed []guideRule
	for _, rule := range guideRules {
		if t.limit(rule.key) != nil && (p.value(rule.key) == nil || !meetsRule(p, t, rule)) {
			failed = append(failed, rule)
		}
	}
	slices.Reverse(failed)
	return failed
}

func (d *chatData) guideFeasible(g guideDesign) []*guidePlan {
	var plans []*guidePlan
	t := g.targets()
	for _, plan := range d.guideAllPlans(d.defaultCondition(), g.TypeID) {
		if meetsAll(plan, t) {
			plans = append(plans, plan)
		}
	}
	return plans
}

/* ---------- 候補の選び方 ---------- */

type guideMerit struct {
	key   string
	score func(*guidePlan) float64 // 小さいほどよい
}

var guideMerits = []guideMerit{
	{"insulation", func(p *guidePlan) float64 { return num(p.conductivity) }},
	{"strength", func(p *guidePlan) float64 { return -num(p.strength) }},
	{"cost", func(p *guidePlan) float64 { return p.cost }},
}

func guideMeritOf(key string) guideMerit {
	for _, m := range guideMerits {
		if m.key == key {
			return m
		}
	}
	panic("提案の選び方「" + key + "」がありません")
}

// 断熱を求める配合の、熱伝導率の上限
func guideInsulatingMax() float64 {
	max := 0.0
	for _, c := range guideInsulationChoices {
		if c.conductivity != nil && *c.conductivity > max {
			max = *c.conductivity
		}
	}
	return max
}

func isInsulating(p *guidePlan) bool { return num(p.conductivity) <= guideInsulatingMax()+planEpsilon }

// bestOf は、点数がいちばん小さい配合。同点は先のもの。
func bestOf(plans []*guidePlan, merit guideMerit) *guidePlan {
	found := plans[0]
	for _, p := range plans[1:] {
		if merit.score(p) < merit.score(found) {
			found = p
		}
	}
	return found
}

func byConductivity(a, b *guidePlan) int {
	return cmp.Compare(num(a.conductivity), num(b.conductivity))
}

// guideListPool は、2 配合の間は、特徴が一番のものと P:C が 0.5 刻みのものに絞った、熱伝導率の低い順の一覧。
func guideListPool(feasible []*guidePlan) []*guidePlan {
	if len(feasible) == 0 {
		return nil
	}
	var best []*guidePlan
	for _, m := range guideMerits {
		best = append(best, bestOf(feasible, m))
	}
	var pool []*guidePlan
	for _, p := range feasible {
		if !p.interpolated || slices.Contains(best, p) || math.Trunc(p.ratio*2) == p.ratio*2 {
			pool = append(pool, p)
		}
	}
	slices.SortStableFunc(pool, byConductivity)
	return pool
}

// guideRepresentatives は、断熱・強度・材料費がそれぞれ一番の配合。足りなければ中ほどを足す。
func guideRepresentatives(feasible []*guidePlan) []*guidePlan {
	pool := guideListPool(feasible)
	if len(pool) <= 3 {
		return pool
	}
	var picks []*guidePlan
	add := func(p *guidePlan) {
		if !slices.Contains(picks, p) {
			picks = append(picks, p)
		}
	}
	for _, key := range []string{"insulation", "strength", "cost"} {
		add(bestOf(pool, guideMeritOf(key)))
	}
	for len(picks) < 3 {
		var rest []*guidePlan
		for _, p := range pool {
			if !slices.Contains(picks, p) {
				rest = append(rest, p)
			}
		}
		add(rest[(len(rest)-1)/2])
	}
	slices.SortStableFunc(picks, byConductivity)
	return picks
}

func guideRanked(feasible []*guidePlan, key string) []*guidePlan {
	merit := guideMeritOf(key)
	pool := guideListPool(feasible)
	slices.SortStableFunc(pool, func(a, b *guidePlan) int { return cmp.Compare(merit.score(a), merit.score(b)) })
	if len(pool) > 3 {
		pool = pool[:3]
	}
	return pool
}

// guideRelaxation は、条件を 1 つだけゆるめれば作れる値。
type guideRelaxation struct {
	key   string
	value float64
}

func guideRelaxations(candidates []*guidePlan, t guideTargets) []guideRelaxation {
	var out []guideRelaxation
	for _, rule := range guideRules {
		if t.limit(rule.key) == nil {
			continue
		}
		var others []*guidePlan
		for _, p := range candidates {
			ok := true
			for _, other := range guideRules {
				if other.key != rule.key && !meetsRule(p, t, other) {
					ok = false
				}
			}
			if ok {
				others = append(others, p)
			}
		}
		if len(others) == 0 {
			continue
		}
		upper := rule.sense == "以下"
		reachable := num(others[0].value(rule.key))
		for _, p := range others[1:] {
			v := num(p.value(rule.key))
			if (upper && v < reachable) || (!upper && v > reachable) {
				reachable = v
			}
		}
		// ゆるくなる側へ丸める
		scale := 100.0
		if rule.key == metricConductivity {
			scale = 1000
		}
		var value float64
		if upper {
			value = math.Ceil(float64(reachable*scale)-1e-6) / scale
		} else {
			value = math.Floor(float64(reachable*scale)+1e-6) / scale
		}
		out = append(out, guideRelaxation{key: rule.key, value: value})
	}
	return out
}

// floorStrength は、強度の上限を表示の桁（小数 2 桁）で切り捨てる。
func floorStrength(v float64) float64 { return math.Floor(float64(v*100)+1e-6) / 100 }

func conductivityWithin(plans []*guidePlan, limit *float64) []*guidePlan {
	var out []*guidePlan
	for _, p := range plans {
		if limit == nil || num(p.conductivity) <= *limit+planEpsilon {
			out = append(out, p)
		}
	}
	return out
}

func guideTypeIDs(plans []*guidePlan) []int {
	var ids []int
	for _, p := range plans {
		if !slices.Contains(ids, p.mixTypeID) {
			ids = append(ids, p.mixTypeID)
		}
	}
	slices.Sort(ids)
	return ids
}

/* ---------- 作る量 ---------- */

func positiveAll(values ...*float64) bool {
	for _, v := range values {
		if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) || !(*v > 0) {
			return false
		}
	}
	return true
}

// quantityM3 は、練る前の量（m³。足りなければ nil）。
func quantityM3(q *chatQuantity) *float64 {
	if q == nil {
		return nil
	}
	switch q.Method {
	case quantityArea:
		if positiveAll(q.Area, q.Thickness) {
			return ptrFloat(float64(*q.Area**q.Thickness) / 1000)
		}
	case quantityVolume:
		if positiveAll(q.Volume) {
			return ptrFloat(*q.Volume)
		}
	default:
		if positiveAll(q.Count, q.Diameter, q.Height) {
			radius := *q.Diameter / 2
			return ptrFloat(float64(float64(float64(*q.Count*math.Pi)*float64(radius*radius))**q.Height) / 1e9)
		}
	}
	return nil
}

func quantityText(q *chatQuantity) string {
	if q == nil || quantityM3(q) == nil {
		return "未入力"
	}
	switch q.Method {
	case quantityArea:
		return plainNumber(*q.Area) + " m² × 厚さ " + plainNumber(*q.Thickness) + " mm"
	case quantityVolume:
		return plainNumber(*q.Volume) + " m³"
	}
	return "供試体 φ" + plainNumber(*q.Diameter) + "×" + plainNumber(*q.Height) + " mm を " + plainNumber(*q.Count) + " 本"
}

// volumeText は、0.1 m³ 未満は L で書く。
func volumeText(m3 float64) string {
	if m3 >= 0.1 {
		return fixedText(m3, 2) + " m³"
	}
	return fixedText(m3*1000, 1) + " L"
}

// batchTotal は、割増を足した量（m³）。量が決まっていなければ ok=false。
func batchTotal(g guideDesign) (float64, bool) {
	m3 := quantityM3(g.Quantity)
	if m3 == nil {
		return 0, false
	}
	return float64(*m3 * (1 + g.SparePct/100)), true
}

func batchCount(total, mixerL float64) int {
	return int(math.Max(1, math.Ceil(float64(total*1000)/mixerL-planEpsilon)))
}

/* ---------- 荷姿と金額 ---------- */

// amountInPackageUnit は、荷姿の単位に直す（直せなければ ok=false）。
func amountInPackageUnit(m *Material, kg float64, unit string) (float64, bool) {
	switch unit {
	case "kg":
		return kg, true
	case "t":
		return kg / 1000, true
	}
	bulk := num(m.BulkDensityKgPerL)
	if bulk == 0 {
		return 0, false
	}
	switch unit {
	case "L":
		return kg / bulk, true
	case "m³":
		return kg / bulk / 1000, true
	}
	return 0, false
}

type guidePurchase struct {
	pack                MaterialPackage
	count, yen, usedYen float64
}

// purchaseOf は、買う金額が最も安い荷姿（同額は使う分の金額が安いほう、それも同じなら先のもの）。なければ nil。
func purchaseOf(m *Material, kg float64) *guidePurchase {
	var best *guidePurchase
	for _, pack := range priceOptions(m) {
		need, ok := amountInPackageUnit(m, kg, pack.ContentUnit)
		if !ok {
			continue
		}
		count := math.Ceil(need/pack.ContentAmount - planEpsilon)
		candidate := &guidePurchase{
			pack: pack, count: count, yen: float64(count * float64(pack.PriceYen)),
			usedYen: float64(float64(need/pack.ContentAmount) * float64(pack.PriceYen)),
		}
		if best == nil || candidate.yen < best.yen || (candidate.yen == best.yen && candidate.usedYen < best.usedYen) {
			best = candidate
		}
	}
	return best
}

type guideOrderRow struct {
	material *Material
	kg       float64
	purchase *guidePurchase
}

type guideOrder struct {
	rows         []guideOrderRow
	yen, usedYen float64
}

func guideOrderOf(plan *guidePlan, totalM3 float64) guideOrder {
	var order guideOrder
	for _, u := range plan.units {
		kg := float64(u.kg * totalM3)
		order.rows = append(order.rows, guideOrderRow{material: u.material, kg: kg, purchase: purchaseOf(u.material, kg)})
	}
	for _, row := range order.rows {
		if row.purchase != nil {
			order.yen += row.purchase.yen
		}
	}
	for _, row := range order.rows {
		if row.purchase != nil {
			order.usedYen += row.purchase.usedYen
		}
	}
	return order
}

/* ---------- 強度の曲線 ---------- */

// 材齢 7 日と 28 日の 2 点を通る曲線 S(t) = t / (a + b t)。予測モデルではない
type strengthPoint struct {
	age   int
	value float64
}

func strengthCurveOf(early, late strengthPoint) func(age float64) float64 {
	ea, la := float64(early.age), float64(late.age)
	b := (la/late.value - ea/early.value) / (la - ea)
	a := ea/early.value - float64(b*ea)
	return func(age float64) float64 { return age / (a + float64(b*age)) }
}

// strengthPointsOf は、配合の実測の強度（材齢の順）。
func (d *chatData) strengthPointsOf(mix *Mix, curingID int) []strengthPoint {
	var points []strengthPoint
	for _, age := range d.ages {
		if r := d.results[chatResultKey{mixID: mix.ID, curingID: curingID, age: age}]; r != nil && r.strength != nil {
			points = append(points, strengthPoint{age: age, value: *r.strength})
		}
	}
	return points
}

// 横の値がより低く、強度もより高い配合がほかにない点（パレート）。横の値の順
func paretoFront(points []*guidePoint, key string) []*guidePoint {
	value := func(p *guidePoint) float64 { return num(pointValue(p, key)) }
	var front []*guidePoint
	for _, p := range points {
		dominated := false
		for _, o := range points {
			if o != p && value(o) <= value(p) && num(o.strength) >= num(p.strength) && (value(o) < value(p) || num(o.strength) > num(p.strength)) {
				dominated = true
				break
			}
		}
		if !dominated {
			front = append(front, p)
		}
	}
	slices.SortStableFunc(front, func(a, b *guidePoint) int { return cmp.Compare(value(a), value(b)) })
	return front
}

func pointValue(p *guidePoint, key string) *float64 {
	switch key {
	case metricStrength:
		return p.strength
	case metricConductivity:
		return p.conductivity
	case metricGravity:
		return p.gravity
	case metricAirDry:
		return p.airDryGravity
	}
	return p.cost
}

/* ---------- 書き方 ---------- */
