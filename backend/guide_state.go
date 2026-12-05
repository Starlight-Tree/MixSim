package main

// ガイドの状態（決めた内容）と、ボタンの操作から読む「条件」（画面の JS の Design・Found）。
// 状態は信用しない。型・範囲・id の有無を毎回検査する（chat_state.go の parseState から呼ぶ）。

import (
	"math"
	"slices"
)

// ガイドの前提の値。画面の frontend/src/lib/screen-settings.ts の CHAT_SETTINGS.plan と同じ。ここを正本にして、
// 画面が Go の回答を読む形に変わったら、画面側は消す。配合・種類の id は、サンプルのデータ（backend/seed/seed.sql）の番号。
const (
	guideFieldConcrete    = "コンクリート"
	guideTypeID           = 1   // 提案できる種類（断熱コンクリート）
	guideRatioStep        = 0.1 // 2 配合の間を刻む P:C の幅
	guideDefaultSparePct  = 5.0 // 割増（%）
	guideDefaultMixerL    = 150.0
	guideSpecimenDiameter = 100.0 // 供試体の寸法（mm）
	guideSpecimenHeight   = 200.0
	guideStrengthBand     = 0.15 // 強度の曲線の幅（割合）
	guideConditionText    = "水中養生・4週"
)

// guideAnchors は、実測の 2 配合（P:C の小さい方と大きい方）。2 配合の間は直線で結ぶ（ratio は P:C のかさ容積比）。
var guideAnchors = [2]struct {
	mixID int
	ratio float64
}{{2, 4.5}, {1, 6}}

// guideField は、分野。ready でない分野は「準備中」。
type guideField struct {
	name  string
	ready bool
}

var guideFields = []guideField{{guideFieldConcrete, true}, {"ポリウレタンフォーム", false}, {"その他", false}}

// 質問の選択肢。conductivity は熱伝導率の上限（nil は条件なし）、strength は圧縮強度の下限の候補
type guideInsulationChoice struct {
	label        string
	conductivity *float64
	strength     []float64
}

var guideInsulationChoices = []guideInsulationChoice{
	{"高い断熱がほしい", ptrFloat(0.1), []float64{0.5, 1, 1.5}},
	{"ある程度の断熱がほしい", ptrFloat(0.2), []float64{1, 2, 5}},
	{"断熱は不要", nil, []float64{24, 30, 50}},
}

var (
	guideSpareChoices = []float64{0, 5, 10}
	guideMixerChoices = []float64{60, 150, 300}
)

// 散布図の横軸（種類の id → 項目）。ここにない種類は cost だけ
var guideAxesByType = map[int][]string{guideTypeID: {metricConductivity, metricCost, metricGravity}}

func guideAxesOf(typeID int) []string {
	if axes, ok := guideAxesByType[typeID]; ok {
		return axes
	}
	return []string{metricCost}
}

// 聞いている項目（state.step）
const (
	stepField      = "field"
	stepInsulation = "insulation"
	stepStrength   = "strength"
	stepCandidates = "candidates"
	stepQuantity   = "quantity"
	stepSpare      = "spare"
	stepMixer      = "mixer"
	stepRelax      = "relax"
	stepFix        = "fix"
	stepNewDesign  = "new_design"
	stepResult     = "result"
)

var guideSteps = []string{stepField, stepInsulation, stepStrength, stepCandidates, stepQuantity, stepSpare, stepMixer, stepRelax, stepFix, stepNewDesign, stepResult}

// 直せる項目（guide_redo の step。決めた内容の名前）
const (
	redoField      = "field"
	redoType       = "type"
	redoInsulation = "insulation"
	redoStrength   = "strength"
	redoPick       = "pick"
	redoQuantity   = "quantity"
	redoSpare      = "spare"
	redoMixer      = "mixer"
)

var redoSteps = []string{redoField, redoType, redoInsulation, redoStrength, redoPick, redoQuantity, redoSpare, redoMixer}

var redoNames = map[string]string{
	redoField: "分野", redoType: "種類の指定", redoInsulation: "断熱性", redoStrength: "圧縮強度", redoPick: "配合", redoQuantity: "作る量", redoSpare: "割増", redoMixer: "ミキサー",
}

/* ---------- 状態 ---------- */

// guideTarget は、目標。answered=false は未回答、answered=true で value が null は「条件なし」。
type guideTarget struct {
	Answered bool     `json:"answered"`
	Value    *float64 `json:"value"`
}

// guidePick は、決めた配合。登録の配合（mix_id）か、P:C（ratio。2 配合の間も含む）。
type guidePick struct {
	MixID *int     `json:"mix_id,omitempty"`
	Ratio *float64 `json:"ratio,omitempty"`
}

// chatQuantity は、作る量。method ごとに使う項目が違う（面積と厚さは、片方だけのこともある）。
// specimens: count・diameter・height（mm。なければ φ100×200）、area: area（m²）・thickness（mm）、volume: volume（m³）
type chatQuantity struct {
	Method    string   `json:"method"`
	Area      *float64 `json:"area,omitempty"`
	Thickness *float64 `json:"thickness,omitempty"`
	Volume    *float64 `json:"volume,omitempty"`
	Count     *float64 `json:"count,omitempty"`
	Diameter  *float64 `json:"diameter,omitempty"`
	Height    *float64 `json:"height,omitempty"`
}

const (
	quantitySpecimens = "specimens"
	quantityArea      = "area"
	quantityVolume    = "volume"
)

// guideDesign は、ガイドで決めた内容。last_result にも同じ形で、結果を出したときの内容を入れる。
type guideDesign struct {
	Field        string        `json:"field"` // 空は未選択
	TypeID       *int          `json:"type_id"`
	Conductivity guideTarget   `json:"conductivity"`
	Strength     guideTarget   `json:"strength"`
	Pick         *guidePick    `json:"pick"`
	Quantity     *chatQuantity `json:"quantity"`
	SparePct     float64       `json:"spare_pct"`
	MixerL       float64       `json:"mixer_l"`
	WantsCost    bool          `json:"wants_cost"`
}

func emptyGuideDesign() guideDesign {
	return guideDesign{SparePct: guideDefaultSparePct, MixerL: guideDefaultMixerL}
}

func (g guideDesign) clone() guideDesign {
	c := g
	if g.TypeID != nil {
		v := *g.TypeID
		c.TypeID = &v
	}
	if g.Pick != nil {
		p := *g.Pick
		c.Pick = &p
	}
	if g.Quantity != nil {
		q := *g.Quantity
		c.Quantity = &q
	}
	return c
}

// targets は、目標（未回答は条件なしとして扱う。画面の targetOf）。
func (g guideDesign) targets() guideTargets {
	return guideTargets{conductivity: g.Conductivity.Value, strength: g.Strength.Value}
}

// guideTargets は、判定に使う目標。nil は条件なし。熱伝導率は「以下」、強度は「以上」。
type guideTargets struct{ conductivity, strength *float64 }

func finitePositive(v *float64, max float64) bool {
	return v == nil || (!math.IsNaN(*v) && *v > 0 && *v <= max)
}

const (
	maxGuideTarget   = 1000.0
	maxGuideSpare    = 100.0
	maxGuideMixer    = 10000.0
	maxGuideQuantity = 1e6
	maxGuideCount    = 100000.0
	maxGuideRatio    = 100.0
)

func validTarget(t guideTarget, max float64) bool {
	if !t.Answered {
		return t.Value == nil
	}
	return t.Value == nil || finitePositive(t.Value, max)
}

// validQuantity は、作る量の形と範囲（部分的な面積・厚さも通す）。
func validQuantity(q *chatQuantity) bool {
	if q == nil {
		return true
	}
	positive := func(v *float64) bool { return finitePositive(v, maxGuideQuantity) }
	switch q.Method {
	case quantityVolume:
		return q.Volume != nil && positive(q.Volume) && q.Area == nil && q.Thickness == nil && q.Count == nil && q.Diameter == nil && q.Height == nil
	case quantityArea:
		return (q.Area != nil || q.Thickness != nil) && positive(q.Area) && positive(q.Thickness) &&
			q.Volume == nil && q.Count == nil && q.Diameter == nil && q.Height == nil
	case quantitySpecimens:
		return q.Count != nil && finitePositive(q.Count, maxGuideCount) && *q.Count == math.Trunc(*q.Count) &&
			positive(q.Diameter) && positive(q.Height) && q.Area == nil && q.Thickness == nil && q.Volume == nil
	}
	return false
}

// validateGuideDesign は、状態の design を検査する。
func (d *chatData) validateGuideDesign(g *guideDesign, needPick bool) bool {
	if g.Field != "" && g.Field != guideFieldConcrete {
		return false
	}
	if g.TypeID != nil {
		if _, ok := d.typeNames[*g.TypeID]; !ok {
			return false
		}
	}
	if !validTarget(g.Conductivity, 10) || !validTarget(g.Strength, maxGuideTarget) {
		return false
	}
	if g.Pick != nil {
		if (g.Pick.MixID == nil) == (g.Pick.Ratio == nil) {
			return false
		}
		if g.Pick.MixID != nil && d.mixByID[*g.Pick.MixID] == nil {
			return false
		}
		if g.Pick.Ratio != nil && !finitePositive(g.Pick.Ratio, maxGuideRatio) {
			return false
		}
	}
	if needPick && (g.Pick == nil || g.Quantity == nil || quantityM3(g.Quantity) == nil) {
		return false
	}
	if !validQuantity(g.Quantity) {
		return false
	}
	if math.IsNaN(g.SparePct) || g.SparePct < 0 || g.SparePct > maxGuideSpare || !(g.MixerL > 0 && g.MixerL <= maxGuideMixer) {
		return false
	}
	return true
}

/* ---------- ボタンの操作から読む条件（画面の Found） ---------- */

// guideFound は、条件。決めた内容に重ねる。目標は、未指定・「条件なし」（set で value が nil）・数値の 3 通り。
type guideFound struct {
	mixer, spare    *float64
	quantity        *chatQuantity
	conductivitySet bool
	conductivity    *float64
	strengthSet     bool
	strength        *float64
	curingID, age   *int
	beads           bool
	ratio           *float64
	nominal         *int
	typeID          *int
	otherField      string
	priority        string
	more            bool
	mixID           *int
}

func (f guideFound) hasTarget() bool { return f.conductivitySet || f.strengthSet }

func (f guideFound) empty() bool {
	return f.mixer == nil && f.spare == nil && f.quantity == nil && !f.conductivitySet && !f.strengthSet && f.curingID == nil && f.age == nil &&
		!f.beads && f.ratio == nil && f.nominal == nil && f.typeID == nil && f.otherField == "" && f.priority == "" && !f.more && f.mixID == nil
}

// guideFoundOf は、操作から条件を読む（検査は validateGuideOp が済ませている）。
func guideFoundOf(op chatOp) guideFound {
	f := guideFound{
		mixer: op.MixerL, spare: op.SparePct, curingID: op.CuringID, age: op.AgeDays,
		beads: op.Beads, ratio: op.Ratio, nominal: op.Nominal, typeID: op.TypeID, otherField: op.OtherField,
		priority: op.Priority, more: op.More,
	}
	if op.Quantity != nil {
		q := *op.Quantity
		// 供試体の寸法を書かなければ、φ100×200（画面の parseRequest）
		if q.Method == quantitySpecimens {
			if q.Diameter == nil {
				q.Diameter = ptrFloat(guideSpecimenDiameter)
			}
			if q.Height == nil {
				q.Height = ptrFloat(guideSpecimenHeight)
			}
		}
		f.quantity = &q
	}
	if len(op.MixIDs) > 0 {
		id := op.MixIDs[0]
		f.mixID = &id
	}
	if op.ConductivityMax != nil || op.NoConductivity {
		f.conductivitySet, f.conductivity = true, op.ConductivityMax
	}
	if op.StrengthMin != nil || op.NoStrength {
		f.strengthSet, f.strength = true, op.StrengthMin
	}
	return f
}

// 候補を出す並べ方（guide_rank の mode）。default は、断熱・強度・材料費がそれぞれ一番の配合
const modeDefault = "default"

var guidePriorities = []string{"cost", "insulation", "strength"}

func fieldNamed(name string) *guideField {
	for i := range guideFields {
		if guideFields[i].name == name {
			return &guideFields[i]
		}
	}
	return nil
}

func guideModeValid(mode string) bool {
	return slices.Contains([]string{"insulation", "cost", "strength", "more"}, mode)
}
