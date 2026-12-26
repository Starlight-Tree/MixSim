package main

// AI が返した JSON の検証。schema は信用しない（提供元は schema の外の値を返しうる）。
// 数値は、発話の中の抜き出し（quote）と照合してから使う。単位の換算と範囲の検査は Go がする。
// 検査できないのは意味の取り違え（以上と以下・否定・別の配合）なので、読み取った内容は毎回 understood で画面に出す。
// AI の文字列は画面に出さない。

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const maxNumbers = 8

// errUnreadable は、応答は来たが検証を通らないとき（200 で reply.kind=unreadable。回数は戻さない）。
var errUnreadable = errors.New("AI の応答を読み取れません")

type rawNumber struct {
	Role  *string  `json:"role"`
	Value *float64 `json:"value"`
	Unit  *string  `json:"unit"`
	Quote *string  `json:"quote"`
}

type rawInterpretation struct {
	Action       string      `json:"action"`
	MixKeys      []string    `json:"mix_keys"`
	MaterialKeys []string    `json:"material_keys"`
	TypeKey      string      `json:"type_key"`
	Numbers      []rawNumber `json:"numbers"`
	Level        string      `json:"level"`
	Curing       string      `json:"curing"`
	Asked        string      `json:"asked"`
	SortBy       string      `json:"sort_by"`
	Order        string      `json:"order"`
	HasMore      bool        `json:"has_more"`
}

// interpretation は、検証を通った読み取りの結果。op が nil なら、聞き返しか範囲外（kind）。
type interpretation struct {
	op      *chatOp
	kind    string
	hasMore bool
}

var requiredFields = []string{"action", "mix_keys", "material_keys", "type_key", "numbers", "level", "curing", "asked", "sort_by", "order", "has_more"}

func decodeInterpretation(data []byte) (rawInterpretation, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || len(fields) != len(requiredFields) {
		return rawInterpretation{}, errUnreadable
	}
	for _, name := range requiredFields {
		if value, ok := fields[name]; !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return rawInterpretation{}, errUnreadable
		}
	}
	var out rawInterpretation
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&out) != nil {
		return rawInterpretation{}, errUnreadable
	}
	// 後ろの余りは拒む
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return rawInterpretation{}, errUnreadable
	}
	return out, nil
}

// keyID は、カタログの key（接頭辞 + 番号。0 始まりや余計な文字は不可）から id を取る。
func keyID(prefix, key string) (int, bool) {
	number, ok := strings.CutPrefix(key, prefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.Atoi(number)
	if err != nil || id < 1 || strconv.Itoa(id) != number {
		return 0, false
	}
	return id, true
}

// idsOf は、key の一覧を id にする。カタログにない key・多すぎる件数は errUnreadable。同じ key は、先の 1 つにまとめる。
func idsOf(keys []string, prefix string, max int, exists func(int) bool) ([]int, error) {
	if len(keys) > max {
		return nil, errUnreadable
	}
	ids := make([]int, 0, len(keys))
	for _, key := range keys {
		id, ok := keyID(prefix, key)
		if !ok || !exists(id) {
			return nil, errUnreadable
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

/* ---------- 発話の中の数値 ---------- */

// numberRule は、役割ごとの単位と範囲。換算の後の値は、正の有限数で上限以下（allowZero は 0 も可）。
type numberRule struct {
	units     map[string]func(float64) float64 // 単位 → 決めた単位（W/(m·K)・N/mm²・日・m³・m²・mm・L・%）への換算
	max       float64
	allowZero bool
	integer   bool
}

func identity(v float64) float64 { return v }
func times(n float64) func(float64) float64 {
	return func(v float64) float64 { return v * n }
}
func over(n float64) func(float64) float64 {
	return func(v float64) float64 { return v / n }
}

var lengthMm = map[string]func(float64) float64{"mm": identity, "cm": times(10), "m": times(1000)}

var numberRules = map[string]numberRule{
	"conductivity_max": {units: map[string]func(float64) float64{"none": identity}, max: 10},
	"conductivity_min": {units: map[string]func(float64) float64{"none": identity}, max: 10},
	"strength_min":     {units: map[string]func(float64) float64{"none": identity}, max: 1000},
	"strength_max":     {units: map[string]func(float64) float64{"none": identity}, max: 1000},
	"pc_ratio":         {units: map[string]func(float64) float64{"none": identity}, max: 100},
	"nominal_strength": {units: map[string]func(float64) float64{"none": identity}, max: 200},
	"age":              {units: map[string]func(float64) float64{"days": identity, "weeks": times(7)}, max: 3650, integer: true},
	"volume":           {units: map[string]func(float64) float64{"m3": identity, "L": over(1000)}, max: 1000},
	"area":             {units: map[string]func(float64) float64{"m2": identity}, max: 1e6},
	"thickness":        {units: lengthMm, max: 10000},
	"count":            {units: map[string]func(float64) float64{"none": identity}, max: 100000, integer: true},
	"diameter":         {units: lengthMm, max: 10000},
	"height":           {units: lengthMm, max: 10000},
	"spare":            {units: map[string]func(float64) float64{"percent": identity}, max: 100, allowZero: true},
	"mixer":            {units: map[string]func(float64) float64{"L": identity, "m3": times(1000)}, max: 100000},
	"water_cement":     {units: map[string]func(float64) float64{"percent": identity, "none": waterCementPct}, max: 1000},
	"air":              {units: map[string]func(float64) float64{"percent": identity, "none": identity}, max: 100, allowZero: true},
}

// waterCementPct は、単位のない水セメント比を % にする。2 以下は比で書いた値（0.52 は 52%）、ほかは % の書き忘れ（52 は 52%）。
func waterCementPct(v float64) float64 {
	if v <= 2 {
		return round1(v * 100)
	}
	return v
}

// normalizeUtterance は、NFKC（全角の数字・記号を半角にする）にして、桁区切りの「,」を除く。
func normalizeUtterance(s string) string {
	runes := []rune(norm.NFKC.String(s))
	out := make([]rune, 0, len(runes))
	isDigit := func(i int) bool { return i >= 0 && i < len(runes) && runes[i] >= '0' && runes[i] <= '9' }
	for i, r := range runes {
		// 数字 , 数字 3 桁（その後に数字が続かない）は桁区切り
		if r == ',' && isDigit(i-1) && isDigit(i+1) && isDigit(i+2) && isDigit(i+3) && !isDigit(i+4) {
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

// 小数点から始まる数（「.5」）は 0.5。「5」に縮めない
var numberToken = regexp.MustCompile(`\d+(?:\.\d+)?|\.\d+`)

// 単位の m2・m3 の数字は、数値に数えない
var unitDigits = regexp.MustCompile(`(?i)m[23]`)

func quoteTokens(quote string) []string {
	return numberToken.FindAllString(unitDigits.ReplaceAllString(quote, "m"), -1)
}

// quoteNumberEnd は、quote の中の最後の数値（m2・m3 の数字を除く）の終わりの位置。なければ -1。
var numberOrUnitDigits = regexp.MustCompile(`(?i)m[23]|\d+(?:\.\d+)?`)

func quoteNumberEnd(quote string) int {
	end := -1
	for _, loc := range numberOrUnitDigits.FindAllStringIndex(quote, -1) {
		if quote[loc[0]] >= '0' && quote[loc[0]] <= '9' {
			end = loc[1]
		}
	}
	return end
}

// ratioPattern は、比（「5:1」「5対1」）。1 つ目の数が、比の値
var ratioPattern = regexp.MustCompile(`(\d+(?:\.\d+)?|\.\d+)\s*[:∶対]\s*(\d+(?:\.\d+)?|\.\d+)`)

// numberLabels は、数の直前に書かれる条件の名前（小文字）。直前にほかの条件の名前がある数は、その役割に使わない（水セメント比と空気量の取り違え）。
var numberLabels = map[string][]string{"water_cement": {"水セメント比", "w/c"}, "air": {"空気量"}}

// misplacedNumber は、発話の at から始まる数が、その役割の数ではないか（比の中の数か、直前にほかの条件の名前がある）。
func misplacedNumber(role, utterance string, at int) bool {
	for _, span := range ratioPattern.FindAllStringIndex(utterance, -1) {
		if at >= span[0] && at < span[1] {
			return true
		}
	}
	before := strings.TrimRight(strings.ToLower(utterance[:at]), " =:はがをも約")
	for other, labels := range numberLabels {
		if other != role && slices.ContainsFunc(labels, func(label string) bool { return strings.HasSuffix(before, label) }) {
			return true
		}
	}
	return false
}

func isDigitRune(r rune) bool { return r >= '0' && r <= '9' }

// cutsNumber は、発話の [start, end) の抜き出しが、数の途中で切れているか。
// 「0.15」の「0.1」・「0.1」の「1」・「0.15」の「0」・「16:1」の「6:1」のように、桁や小数点の途中で切った抜き出しは、別の数になる。
func cutsNumber(utterance string, start, end int) bool {
	head, _ := utf8.DecodeRuneInString(utterance[start:end])
	tail, _ := utf8.DecodeLastRuneInString(utterance[start:end])
	before, _ := utf8.DecodeLastRuneInString(utterance[:start])
	after, afterSize := utf8.DecodeRuneInString(utterance[end:])
	afterNext, _ := utf8.DecodeRuneInString(utterance[end+afterSize:])
	// 前: 数字か小数点から始まる抜き出しの前に、数字か小数点がある（「0.1」の「1」・「.5」の「5」・「0.15」の「.15」）
	if (head == '.' || isDigitRune(head)) && (isDigitRune(before) || before == '.') {
		return true
	}
	// 後ろ: 数字の後ろに数字か「.数字」が続く（「0.15」の「0.1」・「0.15」の「0」）。小数点で終わる抜き出しも同じ
	if isDigitRune(tail) && (isDigitRune(after) || (after == '.' && isDigitRune(afterNext))) {
		return true
	}
	return tail == '.' && isDigitRune(after)
}

// quotePositions は、quote が、数の途中で切れずに発話に現れる位置（先頭から順に）。
func quotePositions(utterance, quote string) []int {
	var positions []int
	for from := 0; from < len(utterance); {
		i := strings.Index(utterance[from:], quote)
		if i < 0 {
			break
		}
		start := from + i
		if !cutsNumber(utterance, start, start+len(quote)) {
			positions = append(positions, start)
		}
		_, size := utf8.DecodeRuneInString(utterance[start:])
		from = start + size
	}
	return positions
}

// 単位の語（NFKC・小文字にした発話の、数の直後に書かれる語）。長い語を先に見て、「mm」を「m」と読まない。
var unitWords = []struct {
	unit  string
	words []string
}{
	{"m3", []string{"m3", "立米", "立方メートル"}},
	{"m2", []string{"m2", "平米", "平方メートル"}},
	{"mm", []string{"mm", "ミリメートル", "ミリ"}},
	{"cm", []string{"cm", "センチメートル", "センチ"}},
	{"m", []string{"m", "メートル"}},
	{"L", []string{"l", "リットル", "リッター"}},
	{"days", []string{"日間", "日", "days", "day", "d"}},
	{"weeks", []string{"週間", "週", "weeks", "week", "w"}},
	{"percent", []string{"%", "パーセント"}},
}

// statedUnit は、数の直後（空白は読み飛ばす）に書かれた単位。決まらなければ空。
func statedUnit(after string) string {
	text := strings.ToLower(strings.TrimLeft(after, " "))
	best, bestLen := "", 0
	for _, u := range unitWords {
		for _, w := range u.words {
			if len(w) > bestLen && strings.HasPrefix(text, w) {
				best, bestLen = u.unit, len(w)
			}
		}
	}
	return best
}

// checkNumber は、1 つの数値を検査して、決めた単位の値にする。
// quote が（正規化した）発話の部分文字列で（数の途中で切れていないこと）、quote の中の数字が value と一致すること（比は「A:1」の A）。
// 比の役割（pc_ratio）は、比の形の抜き出しだけを通す。ほかの役割には、比の中の数を使わせない。
// 単位（none 以外）は、発話の数の直後に書かれた単位の語と一致すること。漢数字は照合できないので通らない。
func checkNumber(n rawNumber, utterance string) (role string, value float64, err error) {
	if n.Role == nil || n.Value == nil || n.Unit == nil || n.Quote == nil {
		return "", 0, errUnreadable
	}
	rule, ok := numberRules[*n.Role]
	convert := rule.units[*n.Unit]
	if !ok || convert == nil || math.IsNaN(*n.Value) || math.IsInf(*n.Value, 0) {
		return "", 0, errUnreadable
	}
	quote := strings.TrimSpace(normalizeUtterance(*n.Quote))
	if quote == "" || utf8.RuneCountInString(quote) > chatMaxUtteranceRunes {
		return "", 0, errUnreadable
	}
	positions := quotePositions(utterance, quote)
	if len(positions) == 0 {
		return "", 0, errUnreadable
	}
	tokens := quoteTokens(quote)
	if *n.Role == "pc_ratio" {
		// 「6:1」「6対1」の 6
		if ratio := ratioPattern.FindStringSubmatch(quote); len(tokens) != 2 || ratio == nil || ratio[2] != "1" {
			return "", 0, errUnreadable
		}
	} else {
		if len(tokens) != 1 {
			return "", 0, errUnreadable
		}
		numberStart := strings.Index(quote, tokens[0])
		positions = slices.DeleteFunc(positions, func(start int) bool { return misplacedNumber(*n.Role, utterance, start+numberStart) })
		if len(positions) == 0 {
			return "", 0, errUnreadable
		}
	}
	if quoted, err := strconv.ParseFloat(tokens[0], 64); err != nil || quoted != *n.Value {
		return "", 0, errUnreadable
	}
	// 単位は、発話の数の直後に書かれた語と一致すること（1 週を days、5 m2 を m3 と読んだら通さない）。単位のない役割（none）は見ない
	if *n.Unit != "none" {
		numberEnd := quoteNumberEnd(quote)
		if numberEnd < 0 || !slices.ContainsFunc(positions, func(start int) bool {
			return statedUnit(utterance[start+numberEnd:]) == *n.Unit
		}) {
			return "", 0, errUnreadable
		}
	} else if len(rule.units) > 1 {
		// 単位を省いてもよい役割で「単位なし」と読んだときは、発話の数にも単位が付いていないこと（0.52% を 0.52 と読んだら通さない）
		numberEnd := quoteNumberEnd(quote)
		positions = slices.DeleteFunc(positions, func(start int) bool { return statedUnit(utterance[start+numberEnd:]) != "" })
		if len(positions) == 0 {
			return "", 0, errUnreadable
		}
	}
	value = convert(*n.Value)
	if !(value > 0 || (rule.allowZero && value == 0)) || value > rule.max || (rule.integer && value != math.Trunc(value)) {
		return "", 0, errUnreadable
	}
	return *n.Role, value, nil
}

// usableRoles は、操作ごとに使える数値の役割。使えない役割の数値が 1 つでもあれば、黙って捨てずに読み取れなかったことにする。
var usableRoles = map[string][]string{
	opLookupMixes:    {"age"},
	opSearchMixes:    {"conductivity_max", "conductivity_min", "strength_min", "strength_max", "age"},
	opLookupMaterial: {},
	opPredictMix:     {"pc_ratio", "water_cement", "air", "age"},
	opSuggestMixes:   {"conductivity_max", "strength_min", "age"},
}

// interpret は、AI の出力（JSON）を検証して、操作にする。state は検査済みのもの。
func (d *chatData) interpret(output []byte, utterance string, state chatState) (interpretation, error) {
	raw, err := decodeInterpretation(output)
	if err != nil {
		return interpretation{}, err
	}
	if !slices.Contains(allowedActions(state), raw.Action) ||
		!slices.Contains(levels, raw.Level) || !slices.Contains(curings, raw.Curing) || !slices.Contains(askedValues, raw.Asked) ||
		!slices.Contains(sortByValue, raw.SortBy) || !slices.Contains(orders, raw.Order) {
		return interpretation{}, errUnreadable
	}
	if len(raw.Numbers) > maxNumbers {
		return interpretation{}, errUnreadable
	}
	mixIDs, err := idsOf(raw.MixKeys, "m", maxOpMixes, func(id int) bool { return d.mixByID[id] != nil })
	if err != nil {
		return interpretation{}, err
	}
	materialIDs, err := idsOf(raw.MaterialKeys, "mat", maxOpMaterials, func(id int) bool { return d.materialIDs[id] != nil })
	if err != nil {
		return interpretation{}, err
	}
	var typeID *int
	if raw.TypeKey != "none" {
		id, ok := keyID("t", raw.TypeKey)
		if _, exists := d.typeNames[id]; !ok || !exists {
			return interpretation{}, errUnreadable
		}
		typeID = &id
	}

	normalized := normalizeUtterance(utterance)
	numbers := map[string]float64{}
	for _, n := range raw.Numbers {
		role, value, err := checkNumber(n, normalized)
		if err != nil {
			return interpretation{}, err
		}
		if _, dup := numbers[role]; dup {
			return interpretation{}, errUnreadable
		}
		numbers[role] = value
	}

	result := interpretation{hasMore: raw.HasMore}
	switch raw.Action {
	case opClarify, opOutOfScope, opGreeting, opThanks, opHelp:
		result.kind = raw.Action
		return result, nil
	}
	for role := range numbers {
		if !slices.Contains(usableRoles[raw.Action], role) {
			return interpretation{}, errUnreadable
		}
	}

	op := chatOp{Type: raw.Action}
	if age, ok := numbers["age"]; ok {
		days := int(age)
		op.AgeDays = &days
		if !slices.Contains(d.ages, days) {
			return interpretation{}, errUnreadable
		}
	}
	switch raw.Curing {
	case "water":
		op.CuringID = intPtr(chatCuringWaterID)
	case "air":
		op.CuringID = intPtr(chatCuringAirID)
	}
	number := func(role string) *float64 {
		if v, ok := numbers[role]; ok {
			return &v
		}
		return nil
	}

	// 熱伝導率の上限。断熱の程度の言葉は、ガイドの選択肢と同じ値にする。数値もあれば、数値を使う
	conductivityMax := func() *float64 {
		if v := number("conductivity_max"); v != nil {
			return v
		}
		return conductivityOfLevel(raw.Level)
	}

	switch raw.Action {
	case opLookupMixes:
		op.MixIDs = mixIDs
		switch raw.Asked {
		case "none", askedOverview:
		case askedPrice:
			op.Asked = askedCost
		default:
			op.Asked = raw.Asked
		}
		if len(op.MixIDs) == 0 {
			return clarifyOf(result), nil
		}
	case opSearchMixes:
		op.TypeID = typeID
		op.ConductivityMax, op.ConductivityMin = conductivityMax(), number("conductivity_min")
		op.StrengthMin, op.StrengthMax = number("strength_min"), number("strength_max")
		if raw.SortBy != "none" {
			op.SortBy, op.Order = raw.SortBy, raw.Order
			if raw.Order == "none" {
				op.Order = "asc"
				if raw.SortBy == "strength" {
					op.Order = "desc"
				}
			}
		}
		if !op.limits().any() {
			return clarifyOf(result), nil
		}
	case opLookupMaterial:
		// 材料には養生・材齢がない
		op.CuringID = nil
		op.MaterialIDs = materialIDs
		if raw.Asked == askedPrice {
			op.Asked = askedPrice
		}
		if len(op.MaterialIDs) == 0 {
			return clarifyOf(result), nil
		}
	case opPredictMix:
		op.TypeID, op.MaterialIDs = typeID, materialIDs
		op.Ratio, op.WaterCementPct, op.AirContentPct = number("pc_ratio"), number("water_cement"), number("air")
		if op.MaterialIDs, err = d.checkPredictRatio(op, mixIDs, normalized); err != nil {
			return interpretation{}, err
		}
	case opSuggestMixes:
		op.TypeID, op.MaterialIDs = typeID, materialIDs
		op.ConductivityMax, op.StrengthMin = conductivityMax(), number("strength_min")
	}
	if err := d.validateOp(op); err != nil {
		return interpretation{}, errUnreadable
	}
	result.op = &op
	return result, nil
}

// ratioLabel は、比の呼び名（P:C・B:C。「P/C」も）。
var ratioLabel = regexp.MustCompile(`(?i)([pbc])\s*[:/]\s*([pbc])`)

// checkPredictRatio は、予測の比を発話と照合して、使う材料を返す。比の落とし（発話に比があるのに読んでいない）・
// 逆の比（C:P）・比の呼び名と合わない骨材（B:C なのにパーライト）・比と違う登録の配合は、読み取れなかったことにする。
func (d *chatData) checkPredictRatio(op chatOp, mixIDs []int, utterance string) (materialIDs []int, err error) {
	if op.Ratio == nil && ratioPattern.MatchString(utterance) {
		return nil, errUnreadable
	}
	// 登録の配合の key は、言われた比と同じ配合だけ（同じ内容の重なり）
	for _, id := range mixIDs {
		if !slices.ContainsFunc(d.predictionBases(), func(b predictionBase) bool { return b.mix.ID == id && op.Ratio != nil && b.ratio == *op.Ratio }) {
			return nil, errUnreadable
		}
	}
	kinds := map[string]bool{}
	for _, label := range ratioLabel.FindAllStringSubmatch(utterance, -1) {
		if !strings.EqualFold(label[2], "c") {
			return nil, errUnreadable
		}
		for kind, symbol := range lightSymbols {
			if strings.EqualFold(label[1], symbol) {
				kinds[kind] = true
			}
		}
	}
	if strings.Contains(utterance, "ビーズ") {
		kinds["ビーズ"] = true
	}
	if len(kinds) == 0 {
		return op.MaterialIDs, nil
	}
	if len(kinds) > 1 {
		return nil, errUnreadable
	}
	light, _ := d.predictionMaterials(op)
	if light != nil {
		if !kinds[d.lightKind(light)] {
			return nil, errUnreadable
		}
		return op.MaterialIDs, nil
	}
	if kinds["ビーズ"] {
		// 骨材を読んでいなければ、B:C の B を補う（何も言われなければパーライトになるため）
		for i := range d.materials {
			if m := &d.materials[i]; isLightweight(m) && d.lightKind(m) == "ビーズ" {
				return append([]int{m.ID}, op.MaterialIDs...), nil
			}
		}
	}
	return op.MaterialIDs, nil
}

// conductivityOfLevel は、断熱の程度の語（level）に当たる、ガイドの選択肢の熱伝導率の上限。上限のない語（断熱は不要・none）は nil。
func conductivityOfLevel(level string) *float64 {
	for _, c := range guideInsulationChoices {
		if c.level == level && c.conductivity != nil {
			return ptrFloat(*c.conductivity)
		}
	}
	return nil
}

func clarifyOf(r interpretation) interpretation {
	r.kind, r.op = opClarify, nil
	return r
}

func intPtr(n int) *int { return &n }
