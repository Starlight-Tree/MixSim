package main

// チャットの操作（Execute）。AI は発話を操作に翻訳するだけで、計算・結論・表は Go で作る（docs/api.md「チャット」）。
// ここにあるのは、操作の種類・検査・実行と、固定の返事。応答の形は chat_reply.go にある。
// 通常の会話の操作は、登録の配合を答える・比べる／熱伝導率・強度で絞る（chat_mixes.go）／材料を答える・比べる（chat_materials.go）／配合の条件から物性を予測する（chat_predict.go）／目標の物性から配合を提案する（chat_suggest.go）。
// ガイドの操作（guideOps）の計算と流れは、guide_*.go にある。

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

// 操作の種類。AI が選ぶ操作と、ボタンが送る操作。
const (
	opLookupMixes    = "lookup_mixes"
	opSearchMixes    = "search_mixes"
	opLookupMaterial = "lookup_materials"
	opPredictMix     = "predict_mix"
	opSuggestMixes   = "suggest_mixes"
	opClarify        = "clarify"
	opOutOfScope     = "out_of_scope"
	// あいさつ・お礼・使い方の質問（AI が選ぶだけ。返事は固定の文）
	opGreeting = "greeting"
	opThanks   = "thanks"
	opHelp     = "help"
	// ボタン専用（ガイド。AI は選ばない。ログインも回数も要らない）。計算と流れは guide_*.go
	opStartGuide  = "start_guide"  // ガイドを始める（探した条件を引き継ぐ）
	opNewDesign   = "new_design"   // 完了した設計のあと、新しい設計を始める
	opGuideField  = "guide_field"  // 分野を選ぶ
	opGuideApply  = "guide_apply"  // 条件を重ねる（選択肢・数値・ゆるめる条件）
	opGuidePick   = "guide_pick"   // 候補から配合を選ぶ
	opGuideRank   = "guide_rank"   // 候補を出し直す（もっと断熱・安く・強く・ほかの候補）
	opGuideRedo   = "guide_redo"   // 決めた内容を直す
	opGuideFix    = "guide_fix"    // どこを直すかを聞く
	opGuideResume = "guide_resume" // いまの質問を出し直す（質問に答えたあと、ガイドに戻る）
	opGuideReport = "guide_report" // 結果の配合で、A3 横のレポートを作る
)

// opShowResult は、完了したガイドの結果を、もう一度まとめて出す。ガイドの操作のうち、AI も選ぶ唯一のもの（結果のある状態だけ。allowedActions）。
const opShowResult = "show_result"

// guideOps は、ガイドの操作。
var guideOps = []string{opStartGuide, opNewDesign, opGuideField, opGuideApply, opGuidePick, opGuideRank, opGuideRedo, opGuideFix, opGuideResume, opGuideReport, opShowResult}

// 聞いた内容（asked）。
const (
	askedOverview     = "overview"
	askedMaterials    = "materials"
	askedCost         = "cost"
	askedPrice        = "price"
	askedConductivity = "conductivity"
	askedStrength     = "strength"
	askedGravity      = "gravity"
)

// 1 つの操作で扱う件数の上限（AI の schema の maxItems と同じ）
const (
	maxOpMixes     = 4
	maxOpMaterials = 6
	// 直前の回答の配合として覚える件数の上限
	maxRecentMixes = 32
)

// chatOp は、1 つの操作。AI の出力は検証してこの形にし、ボタンは直接この形で送る。ID と数値は、Go が決めた単位（W/(m·K)・N/mm²・日）。
type chatOp struct {
	Type            string   `json:"type"`
	MixIDs          []int    `json:"mix_ids,omitempty"`
	MaterialIDs     []int    `json:"material_ids,omitempty"`
	TypeID          *int     `json:"type_id,omitempty"`
	CuringID        *int     `json:"curing_id,omitempty"` // なければ水中
	AgeDays         *int     `json:"age_days,omitempty"`  // なければ 28 日
	Asked           string   `json:"asked,omitempty"`
	ConductivityMax *float64 `json:"conductivity_max,omitempty"`
	ConductivityMin *float64 `json:"conductivity_min,omitempty"`
	StrengthMin     *float64 `json:"strength_min,omitempty"`
	StrengthMax     *float64 `json:"strength_max,omitempty"`
	SortBy          string   `json:"sort_by,omitempty"`
	Order           string   `json:"order,omitempty"`

	// 予測（predict_mix）だけ。比（P:C・B:C）は、下の Ratio
	WaterCementPct *float64 `json:"water_cement_pct,omitempty"`
	AirContentPct  *float64 `json:"air_content_pct,omitempty"`

	// ガイドの操作（ボタン専用）。条件（start_guide・new_design・guide_apply）は、画面の Found と同じ項目
	NoConductivity bool          `json:"no_conductivity,omitempty"` // 断熱は条件にしない
	NoStrength     bool          `json:"no_strength,omitempty"`     // 強度は指定しない
	SparePct       *float64      `json:"spare_pct,omitempty"`
	MixerL         *float64      `json:"mixer_l,omitempty"`
	Quantity       *chatQuantity `json:"quantity,omitempty"`
	Ratio          *float64      `json:"ratio,omitempty"`    // P:C
	Nominal        *int          `json:"nominal,omitempty"`  // 呼び強度
	Beads          bool          `json:"beads,omitempty"`    // ビーズコンクリート
	Priority       string        `json:"priority,omitempty"` // cost・insulation・strength
	More           bool          `json:"more,omitempty"`     // ほかの候補
	OtherField     string        `json:"other_field,omitempty"`
	Field          string        `json:"field,omitempty"`    // guide_field
	PickKey        string        `json:"pick_key,omitempty"` // guide_pick（m<配合の id>・r<P:C>）
	Mode           string        `json:"mode,omitempty"`     // guide_rank（insulation・cost・strength・more）
	Step           string        `json:"step,omitempty"`     // guide_redo
}

// hasGuideFields は、ガイドか予測の操作だけが使う項目があるか（検索の操作には付けない）。
func (op chatOp) hasGuideFields() bool {
	return op.WaterCementPct != nil || op.AirContentPct != nil ||
		op.NoConductivity || op.NoStrength || op.SparePct != nil || op.MixerL != nil || op.Quantity != nil || op.Ratio != nil ||
		op.Nominal != nil || op.Beads || op.Priority != "" || op.More || op.OtherField != "" || op.Field != "" || op.PickKey != "" ||
		op.Mode != "" || op.Step != ""
}

func (op chatOp) limits() chatLimits {
	return chatLimits{conductivityMax: op.ConductivityMax, conductivityMin: op.ConductivityMin, strengthMin: op.StrengthMin, strengthMax: op.StrengthMax}
}

// errChatOp は、操作の形が正しくないとき（ボタンの入力・AI の出力の検証の後の二重の確認）。応答は固定の文。
var errChatOp = errors.New("操作が正しくありません")

// exampleActions は、答えられる質問の例（ボタン。多くても 3 つ）。押すと、操作をそのまま送る（AI も回数も使わない）。
// 条件の例のほかは、登録された配合の名前から作る。検査を通らない例は出さない。
func (d *chatData) exampleActions() []chatAction {
	actions := []chatAction{}
	add := func(label string, op chatOp) {
		if d.validateOp(op) == nil {
			actions = append(actions, chatAction{Label: label, Op: op})
		}
	}
	add("熱伝導率 0.1 以下で、強度が 1 N/mm² 以上の配合は？", chatOp{Type: opSearchMixes, ConductivityMax: ptrFloat(0.1), StrengthMin: ptrFloat(1)})
	if len(d.mixes) > 1 {
		add(shortMixName(&d.mixes[0])+"と"+shortMixName(&d.mixes[1])+"を比べて", chatOp{Type: opLookupMixes, MixIDs: []int{d.mixes[0].ID, d.mixes[1].ID}})
	}
	add("ガイドモードで配合を考える", chatOp{Type: opStartGuide})
	return actions
}

// withExamples は、固定の返事に、聞き方の例（ボタン）を添える。ガイドの設計があるときは、例の代わりに、ガイドの続きに戻るボタンだけを付ける
// （例と、画面が出し直す前の選択肢が重なって、次の質問の候補が 6 つになるのを防ぐ）。
func (d *chatData) withExamples(turn chatTurn) chatTurn {
	if turn.state.Design != nil {
		d.inGuideAnswer(&turn)
		return turn
	}
	turn.reply.Actions = append(turn.reply.Actions, d.exampleActions()...)
	return turn
}

// greetingText は、あいさつへの返事。発話の語に出だしを合わせる（おはよう・こんばんは。ほかは「こんにちは。」）。
func greetingText(utterance string) string {
	switch {
	case strings.Contains(utterance, "おはよ"), strings.Contains(utterance, "お早う"):
		return textGreetingMorning
	case strings.Contains(utterance, "こんばん"):
		return textGreetingEvening
	}
	return textGreeting
}

// talkTurn は、あいさつ・お礼・使い方の質問への固定の返事（文は AI に作らせない）。
func (d *chatData) talkTurn(state chatState, action, utterance string) chatTurn {
	text := map[string]string{opGreeting: greetingText(utterance), opThanks: textThanks, opHelp: textHelp}[action]
	turn := d.fixedTurn(state, kindSmalltalk, text)
	if action == opThanks {
		return turn
	}
	return d.withExamples(turn)
}

// fixedTurn は、計算のない固定の回答（聞き返し・範囲外・読み取れなかった）。
func fixedTurn(state chatState, kind, headline string) chatTurn {
	return chatTurn{reply: emptyReply(kind, headline), understood: []chatUnderstood{}, steps: []chatStep{}, state: state}
}

/* ---------- 操作の検査 ---------- */

// validateOp は、操作の形と値を検査する。ボタンの入力も、AI の出力から作った操作も、同じ検査を通す。
func (d *chatData) validateOp(op chatOp) error {
	switch op.Type {
	case opLookupMixes, opSearchMixes, opLookupMaterial:
		if op.hasGuideFields() {
			return errChatOp
		}
	case opPredictMix:
		return d.validatePredictOp(op)
	case opSuggestMixes:
		return d.validateSuggestOp(op)
	default:
		if slices.Contains(guideOps, op.Type) {
			return d.validateGuideOp(op)
		}
		return errChatOp
	}
	if op.CuringID != nil {
		if _, ok := d.curingSteps[*op.CuringID]; !ok {
			return errChatOp
		}
	}
	if op.AgeDays != nil && !slices.Contains(d.ages, *op.AgeDays) {
		return errChatOp
	}
	if op.TypeID != nil {
		if _, ok := d.typeNames[*op.TypeID]; !ok {
			return errChatOp
		}
	}
	for _, id := range op.MixIDs {
		if d.mixByID[id] == nil {
			return errChatOp
		}
	}
	for _, id := range op.MaterialIDs {
		if d.materialIDs[id] == nil {
			return errChatOp
		}
	}
	if hasDuplicate(op.MixIDs) || hasDuplicate(op.MaterialIDs) {
		return errChatOp
	}
	if !finitePositive(op.ConductivityMax, 10) || !finitePositive(op.ConductivityMin, 10) ||
		!finitePositive(op.StrengthMin, 1000) || !finitePositive(op.StrengthMax, 1000) {
		return errChatOp
	}
	if !slices.Contains([]string{"", "conductivity", "strength", "cost", "gravity"}, op.SortBy) ||
		!slices.Contains([]string{"", "asc", "desc"}, op.Order) || (op.SortBy == "" && op.Order != "") {
		return errChatOp
	}
	limits := op.limits()
	hasLimit, hasSort := limits.any(), op.SortBy != ""
	hasCondition := op.CuringID != nil || op.AgeDays != nil
	switch op.Type {
	case opLookupMixes:
		if len(op.MixIDs) < 1 || len(op.MixIDs) > maxOpMixes || len(op.MaterialIDs) > 0 || op.TypeID != nil || hasLimit || hasSort {
			return errChatOp
		}
		if !slices.Contains([]string{"", askedOverview, askedMaterials, askedCost, askedConductivity, askedStrength, askedGravity}, op.Asked) {
			return errChatOp
		}
	case opSearchMixes:
		if len(op.MixIDs) > 0 || len(op.MaterialIDs) > 0 || !hasLimit || op.Asked != "" {
			return errChatOp
		}
	case opLookupMaterial:
		if len(op.MaterialIDs) < 1 || len(op.MaterialIDs) > maxOpMaterials || len(op.MixIDs) > 0 || op.TypeID != nil || hasLimit || hasSort || hasCondition {
			return errChatOp
		}
		if !slices.Contains([]string{"", askedOverview, askedPrice}, op.Asked) {
			return errChatOp
		}
	}
	return nil
}

func hasDuplicate(ids []int) bool {
	seen := map[int]bool{}
	for _, id := range ids {
		if seen[id] {
			return true
		}
		seen[id] = true
	}
	return false
}

func (d *chatData) conditionOf(op chatOp) chatCondition {
	c := d.defaultCondition()
	if op.CuringID != nil {
		c.curingID = *op.CuringID
	}
	if op.AgeDays != nil {
		c.age = *op.AgeDays
	}
	return c
}

/* ---------- 実行 ---------- */

// execute は、状態と操作から、回答と次の状態を作る。状態は、呼ぶ側が検査したもの。予測（predict_mix）と提案（suggest_mixes）は、predictor を呼ぶので server.runOp。
func (d *chatData) execute(state chatState, op chatOp) (chatTurn, error) {
	if err := d.validateOp(op); err != nil {
		return chatTurn{}, err
	}
	if slices.Contains(guideOps, op.Type) {
		return d.executeGuide(state, op)
	}
	var turn chatTurn
	switch op.Type {
	case opLookupMixes:
		turn = d.lookupMixes(op)
	case opSearchMixes:
		turn = d.searchMixes(op)
	case opLookupMaterial:
		turn = d.lookupMaterials(op)
	default:
		return chatTurn{}, errChatOp
	}
	return d.answered(state, turn), nil
}

// answered は、通常の会話の回答に、次の状態を付ける。
func (d *chatData) answered(state chatState, turn chatTurn) chatTurn {
	// 直前の回答の配合を覚える（材料の回答は空に戻る）。ガイドの状態（モード・設計・進み）は、そのまま残す
	state.RecentMixIDs = turn.state.RecentMixIDs
	turn.state = state
	d.inGuideAnswer(&turn)
	return turn
}

func mixIDsOf(mixes []*Mix) []int {
	ids := make([]int, 0, len(mixes))
	for _, m := range mixes {
		ids = append(ids, m.ID)
	}
	return ids
}

func (d *chatData) mixesOf(ids []int) []*Mix {
	mixes := make([]*Mix, 0, len(ids))
	for _, id := range ids {
		mixes = append(mixes, d.mixByID[id])
	}
	return mixes
}

func (d *chatData) materialsOf(ids []int) []*Material {
	materials := make([]*Material, 0, len(ids))
	for _, id := range ids {
		materials = append(materials, d.materialIDs[id])
	}
	return materials
}

func recentState(ids []int) chatState {
	if len(ids) > maxRecentMixes {
		ids = ids[:maxRecentMixes]
	}
	state := newChatState()
	state.RecentMixIDs = ids
	return state
}

func itoa(n int) string { return strconv.Itoa(n) }
