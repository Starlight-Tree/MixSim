package main

// チャットの計算に使うデータ（読み取りの結果を、配合・材料・測定結果の引き方にまとめたもの）と、配合ごとの値。
// 今の画面の JS（frontend/public/legacy の script.js・report.js・plan.js・src/lib/legacy-db.ts）の計算を移した。
// 浮動小数の足す順は JS のまま変えない（量の並び・測定の並びも同じ）。結果は testdata/chat/golden.json（JS の出力）と照合する。

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// チャットの前提の値（ここが正本）。種類の id は、画面の frontend/src/lib/screen-settings.ts（plan.type_id）にもある。
const (
	chatCuringWaterID = 1  // 水中
	chatCuringAirID   = 2  // 気中
	chatDefaultAge    = 28 // 日
	chatAirDryAge     = 28 // 気乾の含水率を測る材齢（日）
)

// 測定の値の決め方（script.js の MEASURES）。表とグラフは、決めた測定方法（と含水状態）の値だけを使う。
const (
	measureGravityMethod      = "質量と寸法の測定"
	measureGravityProperty    = "比重"
	measureGravityMoisture    = "絶乾"
	measureStrengthMethod     = "圧縮試験"
	measureStrengthProperty   = "圧縮強度"
	measureConductivityMethod = "熱流計法"
	measureConductivityProp   = "熱伝導率"
	measureConductivityMoist  = "絶乾"
	moistureProperty          = "含水率"
)

const (
	conductivityUnit = "W/(m·K)"
	// 計算の許容（plan.js の PLAN_EPSILON）
	planEpsilon = 1e-9
	// セメント 25 kg = 16.6 L（script.js の CEMENT_L_PER_KG）
	cementLitresPerKg = 16.6 / 25
)

// 材料の並び（配合表と同じく混和剤が最後）。ここにない種類は混和剤の前（script.js の COLUMN_CATEGORIES）
var columnCategories = []string{"軽量骨材", "結合材", "セメント", "水", "液体", "細骨材", "粗骨材", "充填材", "混和剤", "添加剤"}

func categoryRank(category string) float64 {
	if i := slices.Index(columnCategories, category); i >= 0 {
		return float64(i)
	}
	return float64(slices.Index(columnCategories, "混和剤")) - 0.5
}

// chatCondition は、どの養生・材齢の値で答えるか。
type chatCondition struct {
	curingID int
	age      int
}

type chatResultKey struct{ mixID, curingID, age int }

// chatResult は、配合・養生・材齢ごとの測定値（script.js の buildResults）。値がなければ nil。
type chatResult struct {
	gravity, strength, conductivity *float64
}

type chatUnit struct {
	material *Material
	kg       *float64 // 1 m³ の量。練混ぜの記録がなければ nil
}

type chatRatio struct {
	material *Material
	ratio    float64
}

// chatPlan は、登録の配合の、ある養生・材齢での値（plan.js の registeredPlan）。
type chatPlan struct {
	mix                             *Mix
	gravity, strength, conductivity *float64
	cost                            float64
	air                             float64
	units                           []chatUnit
	ratios                          []chatRatio
}

// value は、指標 key の値（材料費のほかは、測定値がなければ nil）。
func (p *chatPlan) value(key string) *float64 {
	switch key {
	case metricStrength:
		return p.strength
	case metricConductivity:
		return p.conductivity
	case metricGravity:
		return p.gravity
	}
	cost := p.cost
	return &cost
}

// chatData は、チャットが引くデータ。作ったあとは読み取りだけ（要求のたびに作り直してよい大きさ）。
type chatData struct {
	mixes       []Mix
	mixByID     map[int]*Mix
	materials   []Material
	materialIDs map[int]*Material
	typeNames   map[int]string
	typeOrder   []int
	companies   map[int]string
	curingSteps map[int][]string // 養生の id → 段の方法
	results     map[chatResultKey]*chatResult
	ages        []int // 測定のある材齢（小さい順）
	// 熱伝導率の測定の平均温度（測定結果は 1 つの温度だけ）
	conductivityTemperature float64
	// 気乾の含水率（材齢 28 日の測定。配合と養生ごとの平均）。ガイドの気乾比重に使う
	airDryMoisture map[[2]int]float64
	// 軽量骨材の吸水分（kg/m³。配合ごと。練混ぜの記録に体積と吸水分がなければない）。ガイドの量る水に使う
	absorbedWater map[int]float64
	// 材料の名前ごとの件数（同名は会社名を添える）
	nameCount map[string]int
	// 予測（predictor）が設定されているか。なければ、提案のボタンを付けない（suggestAction）
	canPredict bool
}

var errChatData = errors.New("チャットのデータを作れません")

func chatDataError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errChatData, fmt.Sprintf(format, args...))
}

// newChatData は、API の読み取りの結果から、チャットが引くデータを作る。
// 測定結果は、含水率と、平均温度のない熱伝導率を除く。違う温度が混ざれば作れない（src/lib/legacy-db.ts と同じ）。
func newChatData(ref ReferenceData, materials []Material, mixes []Mix, testResults []TestResult) (*chatData, error) {
	d := &chatData{
		mixes: mixes, mixByID: map[int]*Mix{}, materials: materials, materialIDs: map[int]*Material{},
		typeNames: map[int]string{}, companies: map[int]string{}, curingSteps: map[int][]string{},
		results: map[chatResultKey]*chatResult{}, nameCount: map[string]int{},
		airDryMoisture: map[[2]int]float64{}, absorbedWater: map[int]float64{},
	}
	for i := range d.mixes {
		d.mixByID[d.mixes[i].ID] = &d.mixes[i]
	}
	for i := range d.materials {
		d.materialIDs[d.materials[i].ID] = &d.materials[i]
		d.nameCount[d.materials[i].Name]++
	}
	for _, t := range ref.MixTypes {
		d.typeNames[t.ID] = t.Name
		d.typeOrder = append(d.typeOrder, t.ID)
	}
	for _, c := range ref.Companies {
		d.companies[c.ID] = c.Name
	}
	for _, c := range ref.CuringConditions {
		methods := make([]string, len(c.Steps))
		for i, s := range c.Steps {
			methods[i] = s.Method
		}
		d.curingSteps[c.ID] = methods
	}
	for _, id := range []int{chatCuringWaterID, chatCuringAirID} {
		if len(d.curingSteps[id]) == 0 {
			return nil, chatDataError("養生 %d がありません", id)
		}
	}

	propertyNames := map[int]string{}
	for _, p := range ref.Properties {
		propertyNames[p.ID] = p.Name
	}
	type method struct{ name, property string }
	methods := map[int]method{}
	moistureMethods, conductivityMethods := map[int]bool{}, map[int]bool{}
	for _, m := range ref.TestMethods {
		property := propertyNames[m.PropertyID]
		methods[m.ID] = method{name: m.Name, property: property}
		moistureMethods[m.ID] = property == moistureProperty
		conductivityMethods[m.ID] = property == measureConductivityProp
	}

	// 供試体 → 配合・養生。入れ子の親から引く（db タグで入る親の id には頼らない）
	type specimenKey struct{ mixID, curingID int }
	specimens := map[int]specimenKey{}
	for _, mix := range mixes {
		for _, batch := range mix.Batches {
			for _, s := range batch.Specimens {
				specimens[s.ID] = specimenKey{mixID: mix.ID, curingID: s.CuringConditionID}
			}
		}
	}

	// 気乾の含水率: 含水率の測定（材齢 28 日）を、配合と養生ごとに平均する（小数 3 桁。src/lib/legacy-db.ts の airDryMoisture と同じ）
	type moistureSum struct {
		sum float64
		n   int
	}
	moistureSums := map[[2]int]*moistureSum{}
	for _, row := range testResults {
		if !moistureMethods[row.TestMethodID] || row.AgeDays != chatAirDryAge {
			continue
		}
		specimen, ok := specimens[row.SpecimenID]
		if !ok {
			return nil, chatDataError("供試体 %d がありません", row.SpecimenID)
		}
		key := [2]int{specimen.mixID, specimen.curingID}
		if moistureSums[key] == nil {
			moistureSums[key] = &moistureSum{}
		}
		moistureSums[key].sum += row.Value
		moistureSums[key].n++
	}
	for key, m := range moistureSums {
		d.airDryMoisture[key] = jsRound(m.sum/float64(m.n)*1000) / 1000
	}
	// 吸水分: 体積と吸水分がそろった、いちばん新しい練混ぜの記録（日付、同じ日は回の番号が大きいほう）。吸水分 ÷ 練り上がりの体積（小数 1 桁）
	for i := range mixes {
		var latest *Batch
		for j := range mixes[i].Batches {
			b := &mixes[i].Batches[j]
			if b.FreshVolumeL == nil || b.AbsorbedWaterKg == nil {
				continue
			}
			if latest == nil || b.MixedOn > latest.MixedOn || (b.MixedOn == latest.MixedOn && b.BatchNo > latest.BatchNo) {
				latest = b
			}
		}
		if latest != nil {
			d.absorbedWater[mixes[i].ID] = jsRound(*latest.AbsorbedWaterKg*10000 / *latest.FreshVolumeL) / 10
		}
	}

	type measurement struct {
		TestResult
		key chatResultKey
	}
	groups := map[chatResultKey][]measurement{}
	temperatures := map[float64]bool{}
	for _, row := range testResults {
		if moistureMethods[row.TestMethodID] || (conductivityMethods[row.TestMethodID] && row.TestTemperatureC == nil) {
			continue
		}
		if conductivityMethods[row.TestMethodID] {
			temperatures[*row.TestTemperatureC] = true
		}
		specimen, ok := specimens[row.SpecimenID]
		if !ok {
			return nil, chatDataError("供試体 %d がありません", row.SpecimenID)
		}
		key := chatResultKey{mixID: specimen.mixID, curingID: specimen.curingID, age: row.AgeDays}
		groups[key] = append(groups[key], measurement{TestResult: row, key: key})
	}
	if len(temperatures) != 1 {
		return nil, chatDataError("熱伝導率の測定の平均温度が 1 つではありません")
	}
	for t := range temperatures {
		d.conductivityTemperature = t
	}

	ageSet := map[int]bool{}
	for key, rows := range groups {
		average := func(property, methodName, moisture string) *float64 {
			var sum float64
			var n int
			for _, row := range rows {
				m := methods[row.TestMethodID]
				if m.property != property || m.name != methodName || (moisture != "" && row.MoistureState != moisture) {
					continue
				}
				sum += row.Value
				n++
			}
			if n == 0 {
				return nil
			}
			v := jsRound(sum/float64(n)*1000) / 1000
			return &v
		}
		d.results[key] = &chatResult{
			gravity:      average(measureGravityProperty, measureGravityMethod, measureGravityMoisture),
			strength:     average(measureStrengthProperty, measureStrengthMethod, ""),
			conductivity: average(measureConductivityProp, measureConductivityMethod, measureConductivityMoist),
		}
		ageSet[key.age] = true
	}
	for age := range ageSet {
		d.ages = append(d.ages, age)
	}
	slices.Sort(d.ages)
	if !ageSet[chatDefaultAge] {
		return nil, chatDataError("材齢 %d 日の測定がありません", chatDefaultAge)
	}
	return d, nil
}

func (d *chatData) defaultCondition() chatCondition {
	return chatCondition{curingID: chatCuringWaterID, age: chatDefaultAge}
}

// conditionLabel は「水中・材齢 28 日」（画面の chatConditionLabel）。
func (d *chatData) conditionLabel(c chatCondition) string {
	return strings.Join(d.curingSteps[c.curingID], "→") + "・材齢 " + strconv.Itoa(c.age) + " 日"
}

/* ---------- 名前 ---------- */

var shortMixNamePattern = regexp.MustCompile(`（([^（）]+)）$`)

// shortMixName は、配合の名前のかっこの中だけ（なければ名前のまま）。
func shortMixName(mix *Mix) string {
	if m := shortMixNamePattern.FindStringSubmatch(mix.Name); m != nil {
		return m[1]
	}
	return mix.Name
}

// materialLabel は、材料の名前。同名の材料（製造会社違い）は、会社名を添える。
func (d *chatData) materialLabel(m *Material) string {
	if m.ManufacturerID != nil && d.nameCount[m.Name] > 1 {
		return m.Name + "（" + d.companies[*m.ManufacturerID] + "）"
	}
	return m.Name
}

func (d *chatData) typeName(id int) string { return d.typeNames[id] }

// shortTypeName は「断熱」「普通」「高強度」。
func (d *chatData) shortTypeName(id int) string {
	return strings.TrimSuffix(d.typeNames[id], "コンクリート")
}

func isCement(m *Material) bool      { return m.Category == "セメント" }
func isLightweight(m *Material) bool { return m.Category == "軽量骨材" }

/* ---------- 単価と材料費 ---------- */

// latestPackages は、荷姿と仕入先の組ごとの、いちばん新しい単価（script.js の latestPricesOf）。出てきた順。
func latestPackages(m *Material) []MaterialPackage {
	var latest []MaterialPackage
	index := map[string]int{}
	for _, p := range m.Packages {
		supplier := ""
		if p.SupplierID != nil {
			supplier = strconv.Itoa(*p.SupplierID)
		}
		key := strings.Join([]string{strconv.Itoa(m.ID), supplier, p.PackageType, numberText(p.ContentAmount), p.ContentUnit}, "|")
		if i, ok := index[key]; ok {
			if latest[i].PriceDate < p.PriceDate {
				latest[i] = p
			}
			continue
		}
		index[key] = len(latest)
		latest = append(latest, p)
	}
	return latest
}

// priceOptions は、荷姿と仕入先の組ごとの最新の単価を、kg 単価の安い順に（script.js の priceOptions）。kg に換算できない荷姿は含めない。
func priceOptions(m *Material) []MaterialPackage {
	latest := latestPackages(m)
	options := latest[:0:0]
	for _, p := range latest {
		if p.YenPerKg != nil {
			options = append(options, p)
		}
	}
	slices.SortStableFunc(options, func(a, b MaterialPackage) int { return cmp.Compare(*a.YenPerKg, *b.YenPerKg) })
	return options
}

// lowestKgPrice は最安の kg 単価（出せなければ nil）。
func lowestKgPrice(m *Material) *float64 {
	if options := priceOptions(m); len(options) > 0 {
		return options[0].YenPerKg
	}
	return nil
}

// costPerM3 は、最安の kg 単価で計算した 1 m³ の材料費。単価のない材料は含めない。量に空欄があれば ok=false。
func costPerM3(units []chatUnit) (float64, bool) {
	var sum float64
	for _, u := range units {
		if u.kg == nil {
			return 0, false
		}
		price := 0.0
		if p := lowestKgPrice(u.material); p != nil {
			price = *p
		}
		sum += float64(*u.kg * price)
	}
	return jsRound(sum), true
}

/* ---------- 配合の値 ---------- */

// recipeOf は、配合の材料を配合表の順に（種類の順、同じなら id の順）。
func (d *chatData) recipeOf(mix *Mix) []chatRatio {
	items := make([]chatRatio, 0, len(mix.Materials))
	for _, item := range mix.Materials {
		if m := d.materialIDs[item.MaterialID]; m != nil {
			items = append(items, chatRatio{material: m, ratio: item.Ratio})
		}
	}
	slices.SortStableFunc(items, func(a, b chatRatio) int { return byColumnOrder(a.material, b.material) })
	return items
}

func byColumnOrder(a, b *Material) int {
	if c := cmp.Compare(categoryRank(a.Category), categoryRank(b.Category)); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}

// unitsOf は、1 m³ の材料ごとの量（配合表の順）。
func (d *chatData) unitsOf(mix *Mix) []chatUnit {
	amounts := map[int]*float64{}
	for i := range mix.Materials {
		amounts[mix.Materials[i].MaterialID] = mix.Materials[i].UnitKgPerM3
	}
	recipe := d.recipeOf(mix)
	units := make([]chatUnit, len(recipe))
	for i, item := range recipe {
		units[i] = chatUnit{material: item.material, kg: amounts[item.material.ID]}
	}
	return units
}

// registeredPlan は、登録の配合の値。測定値がないか、1 m³ の量に空欄があれば nil（量を 0 として計算しない）。
func (d *chatData) registeredPlan(mix *Mix, c chatCondition) *chatPlan {
	result := d.results[chatResultKey{mixID: mix.ID, curingID: c.curingID, age: c.age}]
	if result == nil {
		return nil
	}
	units := d.unitsOf(mix)
	cost, ok := costPerM3(units)
	if !ok {
		return nil
	}
	return &chatPlan{
		mix: mix, gravity: result.gravity, strength: result.strength, conductivity: result.conductivity,
		cost: cost, air: mix.AirContentPct, units: units, ratios: d.recipeOf(mix),
	}
}

// registeredPlans は、条件に合う種類（nil は全部）の登録の配合の値。値のない配合は含めない。配合の id の順。
func (d *chatData) registeredPlans(typeID *int, c chatCondition) []*chatPlan {
	var plans []*chatPlan
	for i := range d.mixes {
		mix := &d.mixes[i]
		if typeID != nil && mix.MixTypeID != *typeID {
			continue
		}
		if plan := d.registeredPlan(mix, c); plan != nil {
			plans = append(plans, plan)
		}
	}
	return plans
}

// meetsLimits は、熱伝導率の上限と強度の下限（nil は条件なし）を満たすか（plan.js の meetsAllTargets）。
// 測定値がない配合は、条件があれば満たさない（画面の JS は、値なしを 0 として比べていた。サンプルデータには値なしの組がなく、結果は同じ）。
func (p *chatPlan) meetsLimits(l chatLimits) bool {
	within := func(v *float64, min, max *float64) bool {
		if min == nil && max == nil {
			return true
		}
		if v == nil {
			return false
		}
		return (min == nil || *v >= *min-planEpsilon) && (max == nil || *v <= *max+planEpsilon)
	}
	return within(p.conductivity, l.conductivityMin, l.conductivityMax) && within(p.strength, l.strengthMin, l.strengthMax)
}

// chatLimits は、絞り込みの条件。nil は条件なし。上限は「以下」、下限は「以上」。
type chatLimits struct {
	conductivityMax, conductivityMin *float64
	strengthMin, strengthMax         *float64
}

func (l chatLimits) any() bool {
	return l.conductivityMax != nil || l.conductivityMin != nil || l.strengthMin != nil || l.strengthMax != nil
}

/* ---------- 量と書き方 ---------- */

// amountUnit は、量の単位。軽量骨材はかさ容積 L、軽量骨材の配合の AE剤は ml、ほかは kg。
func (d *chatData) amountUnit(m *Material, mix *Mix) string {
	if isLightweight(m) {
		return "L"
	}
	if m.Name == "AE剤" {
		for _, item := range d.recipeOf(mix) {
			if isLightweight(item.material) {
				return "ml"
			}
		}
	}
	return "kg"
}

// amountFromKg は、kg を量の単位の値にする。L は単位容積質量、ml は比重から。割れない（空欄・0）ときは ok=false。
func amountFromKg(kg float64, m *Material, unit string) (float64, bool) {
	switch unit {
	case "L":
		if m.BulkDensityKgPerL == nil || *m.BulkDensityKgPerL == 0 {
			return 0, false
		}
		return kg / *m.BulkDensityKgPerL, true
	case "ml":
		if m.SpecificGravity == nil || *m.SpecificGravity == 0 {
			return 0, false
		}
		return kg / *m.SpecificGravity * 1000, true
	}
	return kg, true
}

// amountText は、回答の文に入れる量（桁は値の大きさで変える。画面の planAmountText）。
func (d *chatData) amountText(m *Material, kg float64, mix *Mix) string {
	unit := d.amountUnit(m, mix)
	value, ok := amountFromKg(kg, m, unit)
	if !ok {
		return "— " + unit
	}
	digits := 2
	switch {
	case value >= 100:
		digits = 0
	case value >= 1:
		digits = 1
	}
	return fixedText(value, digits) + " " + unit
}

// tableAmount は、1 m³ の表の量の欄（kg の混和剤と添加剤だけ小数 2 桁。画面の formatAmount）。
func (d *chatData) tableAmount(m *Material, kg float64, mix *Mix) (value float64, text string, ok bool) {
	unit := d.amountUnit(m, mix)
	value, ok = amountFromKg(kg, m, unit)
	if !ok {
		return 0, "— " + unit, false
	}
	digits := 0
	if unit == "kg" && (m.Category == "混和剤" || m.Category == "添加剤") {
		digits = 2
	}
	return value, fixedText(value, digits) + " " + unit, true
}

// smallText は、質量の欄（1 未満は 2 桁、以上は整数。画面の formatSmall）。
func smallText(kg float64) string {
	if kg < 1 {
		return fixedText(kg, 2)
	}
	return fixedText(kg, 0)
}

// 指標の書き方（report.js の REPORT_METRICS）。値の大きさで桁を変える。
const (
	metricStrength     = "strength"
	metricConductivity = "conductivity"
	metricGravity      = "gravity"
	metricCost         = "cost"
	metricAirDry       = "airDryGravity" // 気乾比重（ガイドの候補の表）
)

func metricText(key string, v *float64) string {
	if v == nil {
		return "—"
	}
	switch key {
	case metricStrength:
		if *v < 10 {
			return fixedText(*v, 2)
		}
		return fixedText(*v, 1)
	case metricConductivity, metricGravity, metricAirDry:
		if *v < 1 {
			return fixedText(*v, 3)
		}
		return fixedText(*v, 2)
	}
	return fixedText(*v, 0)
}

// yenText は、円の書き方（四捨五入した整数。画面の yenText）。
func yenText(v float64) string { return fixedText(jsRound(v), 0) }

func (d *chatData) metricHeading(key string) string {
	switch key {
	case metricStrength:
		return "圧縮強度"
	case metricConductivity:
		return "熱伝導率 " + numberText(d.conductivityTemperature) + "℃"
	case metricGravity:
		return "絶乾比重"
	case metricAirDry:
		return "気乾比重"
	}
	return "材料費"
}

// metricLabel は文の中の呼び名。熱伝導率は、平均温度を添える（画面の spoken）。
func (d *chatData) metricLabel(key string) string {
	if key == metricConductivity {
		return "熱伝導率（平均温度 " + numberText(d.conductivityTemperature) + "℃）"
	}
	return d.metricHeading(key)
}

func metricUnit(key string) string {
	switch key {
	case metricStrength:
		return "N/mm²"
	case metricConductivity:
		return conductivityUnit
	case metricGravity:
		return "水=1"
	case metricAirDry:
		return "−"
	}
	return "円/m³"
}

// formatDensity は、比重・単位容積質量の書き方（0.1 未満は 3 桁。toFixed と同じ丸め）。
func formatDensity(v float64) string {
	if v < 0.1 {
		return jsToFixed(v, 3)
	}
	return jsToFixed(v, 2)
}

// formatKgPrice は、kg 単価の書き方（小数 1 桁）。
func formatKgPrice(v *float64) string {
	if v == nil {
		return "—"
	}
	return fixedText(*v, 1)
}

/* ---------- 配合の中身の説明（1 m³ の配合の表の上に出す値） ---------- */

var lightKinds = []string{"パーライト", "ビーズ"}
var lightSymbols = map[string]string{"パーライト": "P", "ビーズ": "B"}

var trailingNotePattern = regexp.MustCompile(`（[^（）]*）$`)

func baseName(m *Material) string { return trailingNotePattern.ReplaceAllString(m.Name, "") }

// lightKind は、軽量骨材の呼び名（真珠岩と黒曜石は「パーライト」）。
func (d *chatData) lightKind(m *Material) string {
	for _, word := range lightKinds {
		if strings.HasSuffix(baseName(m), word) {
			return word
		}
	}
	return d.materialLabel(m)
}

// volumeRatio は、P:C・B:C のかさ容積比（C が 1）。軽量骨材かセメントがないか、軽量骨材の単位容積質量がなければ nil。
func volumeRatio(items []chatRatio) *float64 {
	var lightLitres, cementLitres float64
	var lights, cements int
	for _, item := range items {
		if isLightweight(item.material) {
			if item.material.BulkDensityKgPerL == nil || *item.material.BulkDensityKgPerL == 0 {
				return nil
			}
			lights++
		}
		if isCement(item.material) {
			cements++
		}
	}
	if lights == 0 || cements == 0 {
		return nil
	}
	for _, item := range items {
		if isLightweight(item.material) {
			lightLitres += item.ratio / *item.material.BulkDensityKgPerL
		}
	}
	for _, item := range items {
		if isCement(item.material) {
			cementLitres += item.ratio * cementLitresPerKg
		}
	}
	v := lightLitres / cementLitres
	return &v
}

func lightToCementText(v *float64) string {
	if v == nil {
		return "—"
	}
	return localeNumber(*v, 0, 1) + ":1"
}

// summaryName は、結論の文に使う材料名（セメントは「セメント」、パーライトが 1 種類なら「パーライト」）。
func (d *chatData) summaryName(m *Material, units []chatUnit) string {
	if isCement(m) {
		return "セメント"
	}
	isPerlite := func(x *Material) bool { return strings.HasSuffix(x.Name, "パーライト") }
	perlites := 0
	for _, u := range units {
		if isPerlite(u.material) {
			perlites++
		}
	}
	if isPerlite(m) && perlites == 1 {
		return "パーライト"
	}
	return d.materialLabel(m)
}
