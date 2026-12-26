package main

// チャットの操作（Execute）。AI は発話を操作に翻訳するだけで、計算・結論・表はここで作る（docs/api.md「チャット」）。
// 通常の会話の操作は、登録の配合を答える・比べる／熱伝導率・強度で絞る／材料を答える・比べる／配合の条件から物性を予測する（chat_predict.go）／目標の物性から配合を提案する（chat_suggest.go）。
// 文の組み立ては、画面の JS（frontend/public/legacy/ask.js の mixAnswer・filterAnswer・materialAnswer）と同じ文字にする。
// ガイドの操作（guideOps）の計算と流れは、guide_*.go にある。

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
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

/* ---------- 応答の形 ---------- */

type chatUnderstood struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

type chatColumn struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Align string `json:"align"`          // name・num・空
	Unit  string `json:"unit,omitempty"` // 単位（ガイドの候補の表。列名の下に添える）
}

// chatCell は表の 1 マス。v は数値（数値のマスだけ）、t は表示の文字列。
type chatCell struct {
	V    *float64 `json:"v,omitempty"`
	T    string   `json:"t"`
	Sub  string   `json:"sub,omitempty"`  // 補足（候補の表の、種類と主材料）
	Best bool     `json:"best,omitempty"` // 列でいちばん良い値
}

type chatItem struct {
	Term string `json:"term"`
	Text string `json:"text"`
}

// chatBlock は、回答の部品。type は table・facts（項目と値の並び）・notes（名前ごとの説明）。
// 予測は、warning（学習した範囲の外の項目。title と items。結論のすぐ下に出す）も使う。
// ガイドは、summary（結論の文。title が太字、text が続き）・paragraph・note（text）・
// section（title の見出しの下に children）・strength_curve・conductivity_chart（グラフの値。描画は画面と PDF）も使う。
type chatBlock struct {
	Type     string             `json:"type"`
	ID       string             `json:"id"`
	Title    string             `json:"title,omitempty"`
	Label    string             `json:"label,omitempty"` // 表の読み上げの名前
	Text     string             `json:"text,omitempty"`
	Columns  []chatColumn       `json:"columns,omitempty"`
	Rows     [][]chatCell       `json:"rows,omitempty"`
	Items    []chatItem         `json:"items,omitempty"`
	Children []chatBlock        `json:"children,omitempty"`
	Verdict  *chatVerdict       `json:"verdict,omitempty"`
	Strength *chatStrengthCurve `json:"strength,omitempty"`
	// conductivity_chart（熱伝導率の図の値。描画は画面と PDF）
	Conductivity *chatConductivityChart `json:"conductivity,omitempty"`
}

type chatRef struct {
	Type string `json:"type"` // mix・material・property_list
	ID   int    `json:"id,omitempty"`
	Text string `json:"text"`
}

type chatAction struct {
	Label string `json:"label"`
	Sub   string `json:"sub,omitempty"`   // 補足（選択肢の説明）
	Group string `json:"group,omitempty"` // choice（選択肢）・follow（回答のあとのボタン）。search の回答は空
	Op    chatOp `json:"op"`
}

// chatPrompt は、選択肢のほかに自由に答えるときの入力欄の案内。答えは、画面が数値などから操作（guide_apply）にして送る。
type chatPrompt struct {
	Placeholder string `json:"placeholder"`
	Hint        string `json:"hint"`
}

type chatReply struct {
	Kind     string       `json:"kind"`
	Headline string       `json:"headline"`
	Detail   string       `json:"detail"`
	Premise  []string     `json:"premise"`
	Blocks   []chatBlock  `json:"blocks"`
	Refs     []chatRef    `json:"refs"`
	Actions  []chatAction `json:"actions"`
	// ガイドだけ。notices は、回答の前に出す短い文（読み取った内容の注意など）、question は選択肢への問い、
	// divider は区切りの文、prompt は自由に答える欄の案内
	Notices  []string    `json:"notices,omitempty"`
	Question string      `json:"question,omitempty"`
	Divider  string      `json:"divider,omitempty"`
	Prompt   *chatPrompt `json:"prompt,omitempty"`
	// 予測だけ。この配合で測定値を登録するときの値（登録できない配合なら、項目を出さない）
	NewMix *chatNewMix `json:"new_mix,omitempty"`
}

// chatNewMix は、POST /api/measurements の new_mix の値（名前のほか）と、1 m³ の量（kg。水は有効水量）。
type chatNewMix struct {
	AggregateID    int           `json:"aggregate_id"`
	CementID       int           `json:"cement_id"`
	Ratio          float64       `json:"ratio"`
	WaterCementPct float64       `json:"water_cement_pct"`
	AirContentPct  float64       `json:"air_content_pct"`
	Materials      []MixMaterial `json:"materials"`
}

// chatStep は、実際に行った処理（件数つき）。計算の式は lines（名前と式）に入れる。
type chatStep struct {
	Title string     `json:"title"`
	Count int        `json:"count"`
	Lines []chatItem `json:"lines,omitempty"`
}

// 回答の種類（reply.kind）
const (
	kindMixLookup      = "mix_lookup"
	kindSearchResult   = "search_result"
	kindMaterialLookup = "material_lookup"
	kindPrediction     = "prediction"
	kindSuggestions    = "mix_suggestions"
	// いま予測できない（predictor が止まっている・時間切れ・続けて予測しすぎ）
	kindPredictionDown = "prediction_unavailable"
	kindClarify        = "clarify"
	kindOutOfScope     = "out_of_scope"
	kindSmalltalk      = "smalltalk"
	kindUnreadable     = "unreadable"
	// ガイド
	kindGuideQuestion   = "guide_question"   // 選択肢で聞く
	kindGuideCandidates = "guide_candidates" // 候補の表
	kindGuideResult     = "guide_result"     // 結果（練る量・使う材料と量）
	kindGuideNotice     = "guide_notice"     // 短い案内（選択肢のない文）
	kindGuideReport     = "guide_report"     // A3 横のレポート（結果のあと、OK を選んだとき）
)

// 固定の文（仮の文。画面の文は 5 章で決める）
const (
	textClarify    = "うまく読み取れませんでした。配合や材料の名前、数値を入れて、聞いてください。"
	textUnreadable = "読み取れませんでした。言い換えるか、選択肢を使ってください。"
	textOutOfScope = "その質問には答えられません。登録した配合・材料・測定結果と、配合の計算について答えます。"
	// あいさつ・お礼・使い方の質問への、固定の返事
	textGreeting = "こんにちは。" + textGreetingRest
	// 朝と夜のあいさつには、出だしを合わせる（greetingText）
	textGreetingMorning = "おはようございます。" + textGreetingRest
	textGreetingEvening = "こんばんは。" + textGreetingRest
	textGreetingRest    = "登録した配合・材料・測定結果について、質問できます。"
	textThanks          = "どういたしまして。ほかに聞きたいことがあれば、どうぞ。"
	textHelp            = "登録した配合・材料・測定結果を、探したり、比べたり、単価を調べたりできます。配合を一緒に考える、ガイドモードもあります。"
	textHasMore         = "ほかの質問は、続けて聞いてください。"
)

// chatTurn は、1 回の応答の中身。
type chatTurn struct {
	reply      chatReply
	understood []chatUnderstood
	steps      []chatStep
	state      chatState
	trail      []chatTrail // ガイドで決めた内容（入力欄の上）。ガイドの設計があるときだけ
}

func emptyReply(kind, headline string) chatReply {
	return chatReply{Kind: kind, Headline: headline, Premise: []string{}, Blocks: []chatBlock{}, Refs: []chatRef{}, Actions: []chatAction{}}
}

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

func (d *chatData) mixRef(mix *Mix) chatRef {
	return chatRef{Type: "mix", ID: mix.ID, Text: "配合マスタ: " + shortMixName(mix)}
}

func (d *chatData) materialRef(m *Material) chatRef {
	return chatRef{Type: "material", ID: m.ID, Text: "材料マスタ: " + d.materialLabel(m)}
}

func (d *chatData) measuredRef(c chatCondition) chatRef {
	return chatRef{Type: "property_list", Text: "測定結果: " + d.conditionLabel(c)}
}

func table(id, label string, columns []chatColumn, rows [][]chatCell) chatBlock {
	return chatBlock{Type: "table", ID: id, Label: label, Columns: columns, Rows: rows}
}

func textCell(t string) chatCell { return chatCell{T: t} }

func numberCell(v float64, t string) chatCell { return chatCell{V: &v, T: t} }

// metricCell は、指標の数値のマス（値のないマスは「—」）。
func metricCell(key string, v *float64) chatCell {
	if v == nil {
		return textCell("—")
	}
	return numberCell(*v, metricText(key, v))
}

func costCell(cost float64) chatCell { return numberCell(cost, yenText(cost)) }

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

/* ---------- 登録の配合を答える・比べる ---------- */

var askedWords = map[string]string{
	askedMaterials: "材料", askedCost: "材料費", askedConductivity: "熱伝導率", askedStrength: "圧縮強度", askedGravity: "絶乾比重",
}

func (d *chatData) understoodCondition(op chatOp) chatUnderstood {
	return chatUnderstood{Label: "養生・材齢", Text: d.conditionLabel(d.conditionOf(op))}
}

func (d *chatData) lookupMixes(op chatOp) chatTurn {
	condition := d.conditionOf(op)
	mixes := d.mixesOf(op.MixIDs)
	var plans []*chatPlan
	names := make([]string, 0, len(mixes))
	for _, mix := range mixes {
		names = append(names, shortMixName(mix))
		if plan := d.registeredPlan(mix, condition); plan != nil {
			plans = append(plans, plan)
		}
	}
	understood := []chatUnderstood{{Label: "配合", Text: strings.Join(names, "、")}, d.understoodCondition(op)}
	if op.Asked != "" && op.Asked != askedOverview {
		understood = append(understood, chatUnderstood{Label: "聞いた内容", Text: askedWords[op.Asked]})
	}

	materialIDs := map[int]bool{}
	amountRows, packageRows := 0, 0
	for _, mix := range mixes {
		amountRows += len(mix.Materials)
		for _, item := range mix.Materials {
			if m := d.materialIDs[item.MaterialID]; m != nil && !materialIDs[m.ID] {
				materialIDs[m.ID] = true
				packageRows += len(m.Packages)
			}
		}
	}
	steps := []chatStep{
		{Title: "測定結果を調べる", Count: len(plans)},
		{Title: "配合の単位量を調べる", Count: amountRows},
		{Title: "材料の荷姿と単価を調べる", Count: packageRows},
	}

	reply := emptyReply(kindMixLookup, "")
	var answerMixes []*Mix
	if len(plans) == 0 {
		reply.Headline = strings.Join(names, "、") + " には、" + d.conditionLabel(condition) + "の値がありません。"
		for _, mix := range mixes {
			reply.Refs = append(reply.Refs, d.mixRef(mix))
		}
		answerMixes = mixes
	} else {
		reply.Blocks = append(reply.Blocks, d.compareMixesTable(plans))
		reply.Detail = d.conditionLabel(condition) + "の値です。"
		if len(plans) == 1 {
			asked := op.Asked
			if asked == askedOverview {
				asked = ""
			}
			reply.Headline = d.mixHeadline(plans[0], asked)
			if asked == askedMaterials {
				reply.Blocks = append(d.recipeBlocks(plans[0]), reply.Blocks...)
			}
		} else {
			planNames := make([]string, len(plans))
			for i, p := range plans {
				planNames[i] = shortMixName(p.mix)
			}
			reply.Headline = strings.Join(planNames, "、") + " を比べました。"
			strongest := bestPlan(plans, func(p *chatPlan) *float64 { return negate(p.strength) })
			insulating := bestPlan(plans, func(p *chatPlan) *float64 { return p.conductivity })
			if strongest != nil && insulating != nil {
				reply.Detail = "強度がいちばん高いのは " + shortMixName(strongest.mix) + "、熱伝導率がいちばん低いのは " + shortMixName(insulating.mix) + " です。" + reply.Detail
			}
		}
		answerMixes = make([]*Mix, len(plans))
		for i, p := range plans {
			answerMixes[i] = p.mix
			reply.Refs = append(reply.Refs, d.mixRef(p.mix))
		}
		reply.Refs = append(reply.Refs, d.measuredRef(condition))
	}
	if len(answerMixes) > 0 && len(answerMixes) <= 3 {
		for _, mix := range answerMixes {
			reply.Actions = append(reply.Actions, chatAction{
				Label: shortMixName(mix) + " を作る（ガイドモードへ）",
				Op:    chatOp{Type: opStartGuide, MixIDs: []int{mix.ID}},
			})
		}
	}
	return chatTurn{reply: reply, understood: understood, steps: steps, state: recentState(mixIDsOf(answerMixes))}
}

func itoa(n int) string { return strconv.Itoa(n) }

func isAlphanumeric(r rune) bool {
	return r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == '³' || r == '²'
}

func negate(v *float64) *float64 {
	if v == nil {
		return nil
	}
	n := -*v
	return &n
}

// bestPlan は、点数（小さいほどよい）がいちばん小さい配合。同点は先のもの。点数のない配合は選ばない（全部ないときは nil）。
func bestPlan(plans []*chatPlan, score func(*chatPlan) *float64) *chatPlan {
	var best *chatPlan
	var bestScore float64
	for _, p := range plans {
		s := score(p)
		if s == nil {
			continue
		}
		if best == nil || *s < bestScore {
			best, bestScore = p, *s
		}
	}
	return best
}

func (d *chatData) compareMixesTable(plans []*chatPlan) chatBlock {
	columns := []chatColumn{{Key: "item", Label: "項目", Align: "name"}}
	for _, p := range plans {
		columns = append(columns, chatColumn{Key: "mix_" + itoa(p.mix.ID), Label: shortMixName(p.mix), Align: "num"})
	}
	var rows [][]chatCell
	for _, key := range []string{metricStrength, metricConductivity, metricGravity, metricCost} {
		row := []chatCell{textCell(d.metricHeading(key) + " (" + metricUnit(key) + ")")}
		for _, p := range plans {
			if key == metricCost {
				row = append(row, costCell(p.cost))
			} else {
				row = append(row, metricCell(key, p.value(key)))
			}
		}
		rows = append(rows, row)
	}
	return table("mix_compare", "配合の性能", columns, rows)
}

// mixHeadline は、1 つの配合の結論の文。asked が空なら概要。
func (d *chatData) mixHeadline(plan *chatPlan, asked string) string {
	name := shortMixName(plan.mix)
	switch asked {
	case askedMaterials:
		amounts := make([]string, len(plan.units))
		for i, u := range plan.units {
			amounts[i] = d.summaryName(u.material, plan.units) + " " + d.amountText(u.material, *u.kg, plan.mix)
		}
		list := strings.Join(amounts, "、")
		// 英数字の後は「です」の前を空ける
		space := ""
		if last, _ := utf8.DecodeLastRuneInString(list); isAlphanumeric(last) {
			space = " "
		}
		return name + " の 1 m³ の材料は、" + list + space + "です。"
	case "":
		return name + " は、圧縮強度 " + metricText(metricStrength, plan.strength) + "、" + d.metricLabel(metricConductivity) + " " + metricText(metricConductivity, plan.conductivity) + " の配合です。"
	}
	key := asked
	var value string
	switch key {
	case askedCost:
		key, value = metricCost, yenText(plan.cost)
	case askedStrength:
		value = metricText(metricStrength, plan.strength)
	case askedConductivity:
		value = metricText(metricConductivity, plan.conductivity)
	default:
		key, value = metricGravity, metricText(metricGravity, plan.gravity)
	}
	if key != metricGravity {
		value += " " + metricUnit(key)
	}
	return name + " の" + d.metricLabel(key) + "は " + value + " です。"
}

// recipeBlocks は、1 つの配合の中身（P:C 比・水セメント比・空気量と、1 m³ の量の表）。
func (d *chatData) recipeBlocks(plan *chatPlan) []chatBlock {
	var items []chatItem
	var light *Material
	for _, r := range plan.ratios {
		if isLightweight(r.material) {
			light = r.material
			break
		}
	}
	if light != nil {
		symbol := lightSymbols[d.lightKind(light)]
		if symbol == "" {
			symbol = "軽量骨材"
		}
		items = append(items, chatItem{Term: symbol + ":C比（かさ容積）", Text: lightToCementText(volumeRatio(plan.ratios))})
	}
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
	waterCement := "—"
	if cement != 0 {
		waterCement = fixedText(water/cement*100, 0) + "%"
	}
	airTerm := "目標空気量"
	if light != nil {
		airTerm = "目標空気量（気泡とすき間の合計）"
	}
	items = append(items,
		chatItem{Term: "水セメント比（有効水量）", Text: waterCement},
		chatItem{Term: airTerm, Text: fixedText(plan.air, 1) + "%"},
	)
	facts := chatBlock{Type: "facts", ID: "mix_facts", Title: "この配合（1 m³）", Items: items}

	return []chatBlock{facts, d.recipeTable(plan)}
}

// recipeTable は、1 m³ の量の表。
func (d *chatData) recipeTable(plan *chatPlan) chatBlock {
	var rows [][]chatCell
	for _, u := range plan.units {
		value, text, ok := d.tableAmount(u.material, *u.kg, plan.mix)
		amount := textCell(text)
		if ok {
			amount = numberCell(value, text)
		}
		rows = append(rows, []chatCell{textCell(d.materialLabel(u.material)), amount, numberCell(*u.kg, smallText(*u.kg))})
	}
	return table("mix_recipe", "1 m³ あたりの量", []chatColumn{
		{Key: "material", Label: "材料", Align: "name"},
		{Key: "amount", Label: "量 (/m³)", Align: "num"},
		{Key: "mass_kg", Label: "質量 (kg)", Align: "num"},
	}, rows)
}

/* ---------- 熱伝導率・強度で絞る ---------- */

var sortLabels = map[string][2]string{
	// 並べ方 → {昇順の言い方, 降順の言い方}
	"conductivity": {"熱伝導率の低い順", "熱伝導率の高い順"},
	"strength":     {"圧縮強度の低い順", "圧縮強度の高い順"},
	"cost":         {"材料費の安い順", "材料費の高い順"},
	"gravity":      {"絶乾比重の小さい順", "絶乾比重の大きい順"},
}

func sortText(by, order string) string {
	labels := sortLabels[by]
	if order == "desc" {
		return labels[1]
	}
	return labels[0]
}

func (d *chatData) searchMixes(op chatOp) chatTurn {
	condition := d.conditionOf(op)
	limits := op.limits()
	candidates := d.registeredPlans(op.TypeID, condition)
	var plans []*chatPlan
	for _, p := range candidates {
		if p.meetsLimits(limits) {
			plans = append(plans, p)
		}
	}
	if op.SortBy != "" {
		sortPlans(plans, op.SortBy, op.Order == "desc")
	}

	var conds []string
	var understoodItems []chatUnderstood
	if op.TypeID != nil {
		understoodItems = append(understoodItems, chatUnderstood{Label: "種類", Text: d.typeName(*op.TypeID)})
	}
	add := func(label string, v *float64, sense string) {
		if v == nil {
			return
		}
		text := numberText(*v) + " " + sense
		conds = append(conds, label+" "+text)
		understoodItems = append(understoodItems, chatUnderstood{Label: label, Text: text})
	}
	add("熱伝導率", limits.conductivityMax, "以下")
	add("圧縮強度", limits.strengthMin, "以上")
	add("熱伝導率", limits.conductivityMin, "以上")
	add("圧縮強度", limits.strengthMax, "以下")
	understoodItems = append(understoodItems, d.understoodCondition(op))
	if op.SortBy != "" {
		understoodItems = append(understoodItems, chatUnderstood{Label: "並び", Text: sortText(op.SortBy, op.Order)})
	}

	reply := emptyReply(kindSearchResult, "条件を満たす登録の配合はありません。")
	if len(plans) > 0 {
		reply.Headline = "条件を満たす登録の配合は " + itoa(len(plans)) + " 件です。"
		reply.Blocks = append(reply.Blocks, d.mixListTable(plans))
		reply.Refs = make([]chatRef, 0, len(plans)+1)
		for _, p := range plans {
			reply.Refs = append(reply.Refs, d.mixRef(p.mix))
		}
		reply.Refs = append(reply.Refs, d.measuredRef(condition))
	}
	reply.Detail = strings.Join(conds, "、") + "（" + d.conditionLabel(condition) + "の値）で調べました。"
	if op.SortBy != "" {
		reply.Detail += sortText(op.SortBy, op.Order) + "に並べています。"
	}
	// ガイドに引き継げるのは、熱伝導率の上限と強度の下限
	if limits.conductivityMax != nil || limits.strengthMin != nil {
		reply.Actions = append(reply.Actions, chatAction{
			Label: "この条件で配合を決める（ガイドモードへ）",
			Op:    chatOp{Type: opStartGuide, ConductivityMax: limits.conductivityMax, StrengthMin: limits.strengthMin},
		})
	}
	if len(plans) == 0 && limits.conductivityMin == nil && limits.strengthMax == nil {
		if action, ok := d.suggestAction(targetsOf(op), op.TypeID, op.CuringID, op.AgeDays); ok {
			reply.Actions = append(reply.Actions, action)
		}
	}
	answerMixes := make([]*Mix, len(plans))
	for i, p := range plans {
		answerMixes[i] = p.mix
	}
	steps := []chatStep{
		{Title: "測定結果を調べる", Count: len(candidates)},
		{Title: "材料費を計算する", Count: len(candidates)},
		{Title: "条件で絞り込む", Count: len(plans)},
	}
	return chatTurn{reply: reply, understood: understoodItems, steps: steps, state: recentState(mixIDsOf(answerMixes))}
}

// sortPlans は、並べ替え。同点は元の順（先のものが前）。値のない配合は、昇順・降順のどちらでも最後。
func sortPlans(plans []*chatPlan, by string, descending bool) {
	slices.SortStableFunc(plans, func(a, b *chatPlan) int {
		va, vb := a.value(by), b.value(by)
		switch {
		case va == nil && vb == nil:
			return 0
		case va == nil:
			return 1
		case vb == nil:
			return -1
		}
		c := 0
		switch {
		case *va < *vb:
			c = -1
		case *va > *vb:
			c = 1
		}
		if descending {
			c = -c
		}
		return c
	})
}

func (d *chatData) mixListTable(plans []*chatPlan) chatBlock {
	columns := []chatColumn{
		{Key: "mix", Label: "配合", Align: "name"},
		{Key: "type", Label: "種類"},
		{Key: metricConductivity, Label: d.metricHeading(metricConductivity) + " (" + conductivityUnit + ")", Align: "num"},
		{Key: metricStrength, Label: "圧縮強度 (N/mm²)", Align: "num"},
		{Key: metricCost, Label: "材料費 (円/m³)", Align: "num"},
	}
	rows := make([][]chatCell, len(plans))
	for i, p := range plans {
		rows[i] = []chatCell{
			textCell(shortMixName(p.mix)), textCell(d.shortTypeName(p.mix.MixTypeID)),
			metricCell(metricConductivity, p.conductivity), metricCell(metricStrength, p.strength), costCell(p.cost),
		}
	}
	return table("mix_list", "配合の一覧", columns, rows)
}

/* ---------- 材料を答える・比べる ---------- */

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
