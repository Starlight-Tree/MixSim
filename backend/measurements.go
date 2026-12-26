package main

// 測定値の登録と取り消し（POST /api/measurements・DELETE /api/measurements/{id}）。docs/api.md「測定値の登録」。
//   - 本文は、1 回の練混ぜと、その供試体の測定値。登録済みの配合に足すか、新しい配合（断熱コンクリートだけ）と一緒に登録する。
//   - 本文を確かめて、DB に書く形（measurementRecord）にするのが、ここの役目。書くのは store.go の CreateMeasurement。
//   - 吸水分と生比重（単位容積質量）は、量った量と体積から計算する。量の単位も、ここで決める。
// 画面（frontend/src/legacy/measure-input.ts）も、送る前に同じ検査をする。範囲や文を変えたら、両方を直す。

import (
	"context"
	"errors"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	// errSameMix は、同じ材料・比・水セメント比・空気量の配合がもうあるとき。
	errSameMix = errors.New("same mix")
	// errSampleData は、サンプルデータの記録を取り消そうとしたとき。
	errSampleData = errors.New("sample data")
)

const (
	maxMeasurementBody = 16 << 10
	textNotRegistrant  = "登録する権限がありません"

	measuredFirstDay     = "2020-01-01"
	maxMeasuredTests     = 4 // 養生 2 × 材齢 2
	maxMeasuredStrengths = 3
	maxMeasuredVolumeL   = 1000.0
	maxMeasuredAmount    = 10000.0 // kg（AE剤は ml）
	measuredAmountSlack  = 0.05    // 水のほかの材料の、配合の比率からのずれ
	measuredAmountStep   = 0.001   // 量の 1 目盛り。少ない材料は、丸めるだけで比率から 5% を超えることがあるので、この分までは通す
	measuredWaterSlack   = 0.01    // 水の、丸めの誤差とみなす分
	measuredTemperatureC = 23.0    // 熱伝導率の平均温度。サンプルデータと同じ（違う温度が混ざると、画面もチャットもデータを作れない）

	cylinderShape = "円柱 φ100×200 mm"
	plateShape    = "平板 300×300×50 mm"
)

var measuredAges = []int{7, 28}

var entryIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

/* ---------- DB に書く形 ---------- */

// measurementRecord は、検査と計算が済んだ登録。
type measurementRecord struct {
	entryID                       string
	mixID                         int             // 登録済みの配合。newMix があれば使わない
	newMix                        *measurementMix // 一緒に登録する新しい配合
	mixedOn                       string
	freshVolumeL, absorbedWaterKg float64
	amounts                       []measurementAmount
	freshResults                  []measurementResult // 練った直後（単位容積質量・スランプ・空気量）
	specimens                     []measurementSpecimen
}

type measurementMix struct {
	name                                 string
	lightID, cementID                    int
	ratio, waterCementPct, airContentPct float64
	materials                            []chatRatio // セメントを 100 とした質量の比率
}

type measurementAmount struct {
	materialID  int
	amount      float64
	unit        string
	moisturePct *float64
}

type measurementResult struct {
	methodID     int
	value        float64
	moisture     string   // 供試体の測定だけ
	temperatureC *float64 // 熱伝導率だけ
}

type measurementSpecimen struct {
	curingID, ageDays int
	shape             string
	results           []measurementResult
}

/* ---------- 検査 ---------- */

// fieldErrors は、項目の場所（tests[0].dry_gravity）と、直し方の文。
type fieldErrors map[string]string

// add は、同じ項目の最初の誤りだけを残す。
func (e fieldErrors) add(path, text string) {
	if _, ok := e[path]; !ok {
		e[path] = text
	}
}

// number は、範囲と小数の桁を確かめる。
func (e fieldErrors) number(path string, v, low, high float64, digits int) bool {
	scaled := v * math.Pow10(digits)
	switch {
	case !(v >= low && v <= high):
		e.add(path, plainNumber(low)+"〜"+plainNumber(high)+" の値を入れてください。")
	case math.Abs(scaled-math.Round(scaled)) > 1e-6:
		e.add(path, "小数は "+itoa(digits)+" 桁までにしてください。")
	default:
		return true
	}
	return false
}

// problems は、配合のデータがなくても分かる誤り。today は日本時間の今日。
func (in *NewMeasurement) problems(today time.Time) fieldErrors {
	e := fieldErrors{}
	if !entryIDPattern.MatchString(in.EntryID) {
		e.add("entry_id", "UUID を入れてください。")
	}
	if (in.MixID == nil) == (in.NewMix == nil) {
		e.add("mix_id", "mix_id か new_mix の、どちらか 1 つを入れてください。")
	}
	if in.NewMix != nil && !trimLine(&in.NewMix.Name) {
		e.add("new_mix.name", "100 文字までの名前を、1 行で入れてください。")
	}

	oldest := 0
	if len(in.Tests) < 1 || len(in.Tests) > maxMeasuredTests {
		e.add("tests", "養生と材齢の組を、1〜"+itoa(maxMeasuredTests)+" 個入れてください。")
	}
	for i, test := range in.Tests {
		at := "tests[" + itoa(i) + "]."
		if test.CuringID != chatCuringWaterID && test.CuringID != chatCuringAirID {
			e.add(at+"curing_id", "養生は、水中か気中を選んでください。")
		}
		if !slices.Contains(measuredAges, test.AgeDays) {
			e.add(at+"age_days", "材齢は、7 日か 28 日を選んでください。")
		} else {
			oldest = max(oldest, test.AgeDays)
		}
		if slices.ContainsFunc(in.Tests[:i], func(t NewTest) bool { return t.CuringID == test.CuringID && t.AgeDays == test.AgeDays }) {
			e.add(at+"age_days", "同じ養生と材齢の組が、もうあります。")
		}
		if len(test.Strengths) < 1 || len(test.Strengths) > maxMeasuredStrengths {
			e.add(at+"strengths", "圧縮強度を、1〜"+itoa(maxMeasuredStrengths)+" 本入れてください。")
		}
		for j, v := range test.Strengths {
			e.number(at+"strengths["+itoa(j)+"]", v, 0.01, 150, 3)
		}
		e.number(at+"conductivity", test.Conductivity, 0.02, 3, 3)
	}

	b := in.Batch
	if day, err := time.ParseInLocation(time.DateOnly, b.MixedOn, japanTime); err != nil || b.MixedOn < measuredFirstDay {
		e.add("batch.mixed_on", "2020年1月1日以後の日付を入れてください。")
	} else if latest := today.In(japanTime).AddDate(0, 0, -oldest); day.Format(time.DateOnly) > latest.Format(time.DateOnly) {
		text := "今日までの日付を入れてください。"
		if oldest > 0 {
			text = "材齢 " + itoa(oldest) + " 日に届く日付（" + latest.Format("2006年1月2日") + "以前）を入れてください。"
		}
		e.add("batch.mixed_on", text)
	}
	e.number("batch.fresh_volume_l", b.FreshVolumeL, 1, maxMeasuredVolumeL, 1)
	if b.SlumpCm != nil {
		e.number("batch.slump_cm", *b.SlumpCm, 0, 30, 3)
	}
	if b.AirContentPct != nil {
		e.number("batch.air_content_pct", *b.AirContentPct, 0, 50, 3)
	}
	return e
}

// newMixProblems は、新しい配合の比・水セメント比・空気量の誤り。学習した範囲の中の、小数 1 桁の値だけを受け付ける。
// 空気量の範囲は、比と水セメント比で変わる（1 m³ に入る軽量骨材のかさ容積も、学習した範囲に入れるため。airWithin）。
func (m predictionMix) newMixProblems(learned map[string][2]float64) fieldErrors {
	e := fieldErrors{}
	ratio, water := learned["volume_ratio"], learned["water_cement_pct"]
	ratioOK := e.number("new_mix.ratio", m.ratio, ratio[0], ratio[1], 1)
	waterOK := e.number("new_mix.water_cement_pct", m.waterCement, water[0], water[1], 1)
	if !ratioOK || !waterOK {
		return e
	}
	if low, high, ok := m.airWithin(learned); ok {
		e.number("new_mix.air_content_pct", m.air, low, high, 1)
	} else {
		e.add("new_mix.air_content_pct", "この比と水セメント比では、どの空気量でも学習した範囲の外です。")
	}
	return e
}

/* ---------- 配合と量 ---------- */

// weighedUnit は、量った量の単位。軽量骨材の配合の AE剤は ml、ほかは kg（サンプルデータと同じ）。
func weighedUnit(m *Material, recipe []chatRatio) string {
	if m.Name == "AE剤" && m.SpecificGravity != nil && slices.ContainsFunc(recipe, func(r chatRatio) bool { return isLightweight(r.material) }) {
		return "ml"
	}
	return "kg"
}

func round3(v float64) float64 { return jsRound(v*1000) / 1000 }

func kgText(v float64) string { return fixedText(v, 3) + " kg" }

// weigh は、量った量を確かめて、書く形・吸水分（kg）・生比重（kg/L）にする。誤りは problems に足す。
// 水のほかの材料は、セメントを基準に、配合の比率からのずれを見る。水は、水セメント比の分を超えた量が、軽量骨材の吸った分。
// 量か体積に誤りがあって計算できなければ、生比重は 0。
func weigh(recipe []chatRatio, moisture map[int]*float64, batch NewBatch, problems fieldErrors) (rows []measurementAmount, absorbed, fresh float64) {
	at := map[int]string{} // 材料の id → 項目の場所
	kg := map[int]float64{}
	valid := true
	for i, a := range batch.Amounts {
		path := "batch.amounts[" + itoa(i) + "]"
		index := slices.IndexFunc(recipe, func(r chatRatio) bool { return r.material.ID == a.MaterialID })
		if _, twice := at[a.MaterialID]; index < 0 || twice {
			problems.add(path+".material_id", "この配合の材料を、1 つずつ入れてください。")
			valid = false
			continue
		}
		m := recipe[index].material
		at[m.ID] = path + ".amount"
		valid = problems.number(at[m.ID], a.Amount, 0.001, maxMeasuredAmount, 3) && valid
		unit := weighedUnit(m, recipe)
		kg[m.ID] = a.Amount
		if unit == "ml" {
			kg[m.ID] = a.Amount * *m.SpecificGravity / 1000
		}
		rows = append(rows, measurementAmount{materialID: m.ID, amount: a.Amount, unit: unit, moisturePct: moisture[m.ID]})
	}
	var missing []string
	var cementKg, cementRatio, waterKg, waterRatio, total float64
	light := false
	waterPath := ""
	for _, r := range recipe {
		if _, ok := at[r.material.ID]; !ok {
			missing = append(missing, r.material.Name)
		}
		total += kg[r.material.ID]
		light = light || isLightweight(r.material)
		switch r.material.Category {
		case "セメント":
			cementKg, cementRatio = cementKg+kg[r.material.ID], cementRatio+r.ratio
		case "水":
			waterKg, waterRatio, waterPath = waterKg+kg[r.material.ID], waterRatio+r.ratio, at[r.material.ID]
		}
	}
	if len(missing) > 0 {
		problems.add("batch.amounts", "量が足りない材料があります: "+strings.Join(missing, "、"))
		valid = false
	}
	if !valid {
		return rows, 0, 0
	}
	if cementRatio == 0 {
		problems.add("mix_id", "セメントのない配合には、登録できません。")
		return rows, 0, 0
	}
	for _, r := range recipe {
		if r.material.Category == "水" {
			continue
		}
		expected := cementKg * r.ratio / cementRatio
		text, step := kgText(expected), measuredAmountStep
		if weighedUnit(r.material, recipe) == "ml" {
			text = fixedText(expected / *r.material.SpecificGravity * 1000, 3) + " ml"
			step *= *r.material.SpecificGravity / 1000
		}
		if math.Abs(kg[r.material.ID]-expected) > max(expected*measuredAmountSlack, step)+planEpsilon {
			problems.add(at[r.material.ID], "配合の比率なら "+text+" です。ずれは 5% までにしてください。")
		}
	}
	effective := cementKg * waterRatio / cementRatio
	absorbed = waterKg - effective
	switch {
	case absorbed < -effective*measuredWaterSlack-planEpsilon:
		problems.add(waterPath, "水セメント比 "+plainNumber(waterRatio/cementRatio*100)+"% の水 "+kgText(effective)+" 以上を入れてください。")
	case !light && absorbed > effective*measuredWaterSlack+planEpsilon:
		// 吸水分は、軽量骨材が吸った分だけ（0001_schema.sql の absorbed_water_kg）
		problems.add(waterPath, "水セメント比 "+plainNumber(waterRatio/cementRatio*100)+"% の水は "+kgText(effective)+" です。ずれは 1% までにしてください。")
	case !light || absorbed < 0:
		absorbed = 0
	}
	if _, bad := problems["batch.fresh_volume_l"]; !bad {
		fresh = round3(total / batch.FreshVolumeL)
	}
	return rows, round3(absorbed), fresh
}

// lastMoisture は、いちばん新しい回の計量の含水率（材料の id → %）。
func lastMoisture(mix *Mix) map[int]*float64 {
	moisture := map[int]*float64{}
	last := 0
	for _, b := range mix.Batches {
		if b.BatchNo < last {
			continue
		}
		last = b.BatchNo
		for _, m := range b.Materials {
			moisture[m.MaterialID] = m.MoisturePct
		}
	}
	return moisture
}

// newMixOf は、一緒に登録する新しい配合（誤りがあれば nil で、problems に足す）。比率は、予測の回答の量（predictionMix.units）と同じ計算。
func (s *server) newMixOf(ctx context.Context, d *chatData, in NewMix, problems fieldErrors) (*measurementMix, error) {
	light, cement := d.materialIDs[in.AggregateID], d.materialIDs[in.CementID]
	switch {
	case light == nil || !isLightweight(light):
		problems.add("new_mix.aggregate_id", "軽量骨材を選んでください。")
		return nil, nil
	case cement == nil || !isCement(cement):
		problems.add("new_mix.cement_id", "セメントを選んでください。")
		return nil, nil
	}
	if s.predictions == nil {
		return nil, providerFailure(errPredictionUnavailable, "not_configured")
	}
	model, err := s.predictions.currentModel(ctx)
	if err != nil {
		return nil, err
	}
	base, ok := d.nearestBase(d.predictionBases(), light, in.Ratio)
	learned := learnedRanges(model)[light.Name]
	if !ok || learned == nil {
		problems.add("new_mix.aggregate_id", textPredictionUnknown)
		return nil, nil
	}
	if !learnedCement(model, cement.Name) {
		problems.add("new_mix.cement_id", textPredictionUnknown)
		return nil, nil
	}
	mix := predictionMix{base: base, light: light, cement: cement, ratio: in.Ratio, waterCement: in.WaterCementPct, air: in.AirContentPct}
	if found := mix.newMixProblems(learned); len(found) > 0 {
		for path, text := range found {
			problems.add(path, text)
		}
		return nil, nil
	}
	out := &measurementMix{
		name: in.Name, lightID: light.ID, cementID: cement.ID, ratio: in.Ratio, waterCementPct: in.WaterCementPct, airContentPct: in.AirContentPct,
		materials: mix.ratios(),
	}
	for i := range out.materials {
		out.materials[i].ratio = round3(out.materials[i].ratio)
	}
	return out, nil
}

/* ---------- 書く形にする ---------- */

// methodID は、測定方法の id。
func methodID(ref ReferenceData, property, method string) (int, error) {
	for _, m := range ref.TestMethods {
		if m.Name == method && slices.ContainsFunc(ref.Properties, func(p Property) bool { return p.ID == m.PropertyID && p.Name == property }) {
			return m.ID, nil
		}
	}
	return 0, errors.New("測定方法がありません: " + property)
}

// strengthMoisture は、圧縮強度を測るときの含水状態。
func strengthMoisture(curingID int) string {
	if curingID == chatCuringAirID {
		return "気乾"
	}
	return "湿潤"
}

// measurementOf は、本文を確かめて、書く形にする。誤りがあれば problems に入る。配合がなければ errNotFound、学習した範囲を読めなければ errPredictionUnavailable。
func (s *server) measurementOf(ctx context.Context, in *NewMeasurement) (record measurementRecord, problems fieldErrors, err error) {
	problems = in.problems(time.Now())
	if (in.MixID == nil) == (in.NewMix == nil) {
		return record, problems, nil
	}
	d, err := s.loadChatData(ctx)
	if err != nil {
		return record, problems, err
	}
	ref, err := s.store.ReferenceData(ctx)
	if err != nil {
		return record, problems, err
	}

	var recipe []chatRatio
	moisture := map[int]*float64{}
	if in.MixID != nil {
		mix := d.mixByID[*in.MixID]
		if mix == nil {
			return record, problems, errNotFound
		}
		record.mixID, recipe, moisture = mix.ID, d.recipeOf(mix), lastMoisture(mix)
	} else {
		if record.newMix, err = s.newMixOf(ctx, d, *in.NewMix, problems); err != nil || record.newMix == nil {
			return record, problems, err
		}
		recipe = record.newMix.materials
		moisture[record.newMix.lightID] = ptrFloat(0)
	}
	var fresh float64
	record.amounts, record.absorbedWaterKg, fresh = weigh(recipe, moisture, in.Batch, problems)
	for i, test := range in.Tests {
		path := "tests[" + itoa(i) + "].dry_gravity"
		// 生比重が分からないとき（量の誤り）は、上限を見ない
		if problems.number(path, test.DryGravity, 0.001, 100, 3) && fresh > 0 && test.DryGravity >= fresh {
			problems.add(path, "生比重 "+plainNumber(fresh)+" より小さい値を入れてください。")
		}
	}
	if len(problems) > 0 {
		return record, problems, nil
	}

	methods := map[string]int{}
	for _, m := range []struct{ property, method string }{
		{measureStrengthProperty, measureStrengthMethod}, {measureGravityProperty, measureGravityMethod}, {measureConductivityProp, measureConductivityMethod},
		{"スランプ", "スランプ試験"}, {"空気量", "容積方法"}, {"単位容積質量", "容器の質量の測定"},
	} {
		if methods[m.property], err = methodID(ref, m.property, m.method); err != nil {
			return record, problems, err
		}
	}
	record.entryID, record.mixedOn, record.freshVolumeL = in.EntryID, in.Batch.MixedOn, in.Batch.FreshVolumeL
	record.freshResults = []measurementResult{{methodID: methods["単位容積質量"], value: fresh}}
	if v := in.Batch.SlumpCm; v != nil {
		record.freshResults = append(record.freshResults, measurementResult{methodID: methods["スランプ"], value: *v})
	}
	if v := in.Batch.AirContentPct; v != nil {
		record.freshResults = append(record.freshResults, measurementResult{methodID: methods["空気量"], value: *v})
	}
	for _, test := range in.Tests {
		moist := strengthMoisture(test.CuringID)
		specimen := measurementSpecimen{curingID: test.CuringID, ageDays: test.AgeDays, shape: cylinderShape}
		for _, v := range test.Strengths {
			specimen.results = []measurementResult{{methodID: methods[measureStrengthProperty], value: v, moisture: moist}}
			record.specimens = append(record.specimens, specimen)
		}
		specimen.shape = plateShape
		specimen.results = []measurementResult{
			{methodID: methods[measureGravityProperty], value: test.DryGravity, moisture: measureGravityMoisture},
			{methodID: methods[measureConductivityProp], value: test.Conductivity, moisture: measureConductivityMoist, temperatureC: ptrFloat(measuredTemperatureC)},
		}
		record.specimens = append(record.specimens, specimen)
	}
	return record, problems, nil
}

/* ---------- 経路 ---------- */

func (s *server) createMeasurement(w http.ResponseWriter, r *http.Request) {
	if !requireJSON(w, r) {
		return
	}
	const invalid = "入力が正しくありません"
	var input NewMeasurement
	if !readJSON(w, r, maxMeasurementBody, &input) {
		writeError(w, http.StatusBadRequest, invalid)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), predictionTimeout)
	defer cancel()
	record, problems, err := s.measurementOf(ctx, &input)
	switch {
	case errors.Is(err, errPredictionUnavailable):
		s.logf("新しい配合を確かめられません reason=%s", providerReason(err))
		writeError(w, http.StatusServiceUnavailable, "いま新しい配合を登録できません。しばらくしてから、もう一度試してください")
		return
	case err != nil:
		s.fail(w, r, err)
		return
	case len(problems) > 0:
		writeJSON(w, http.StatusBadRequest, map[string]any{"detail": invalid, "fields": problems})
		return
	}
	created, err := s.store.CreateMeasurement(ctx, record)
	// 409 は、どちらの重複かを code で分ける。もうある記録・配合の番号も返す（画面が、その詳細を開けるように）
	conflict := func(code, detail string) {
		body := map[string]any{"code": code, "detail": detail}
		if created.MixID > 0 {
			body["mix_id"] = created.MixID
		}
		writeJSON(w, http.StatusConflict, body)
	}
	switch {
	case errors.Is(err, errDuplicate):
		conflict("already_registered", "もう登録されています")
	case errors.Is(err, errSameMix):
		conflict("same_mix", "同じ配合がもうあります")
	case err != nil:
		s.fail(w, r, err)
	default:
		w.Header().Set("Location", "/api/mixes/"+strconv.Itoa(created.MixID))
		writeJSON(w, http.StatusCreated, created)
	}
}

func (s *server) deleteMeasurement(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err == nil {
		err = s.store.DeleteMeasurement(r.Context(), id)
	}
	switch {
	case errors.Is(err, errSampleData):
		writeError(w, http.StatusConflict, "サンプルデータの記録は、取り消せません")
	case err != nil:
		s.fail(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
