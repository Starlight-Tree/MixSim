package main

// チャットの応答の形（回答の部品・回答の種類・固定の文）と、回答の部品（参照・表のマス）を作る関数。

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
