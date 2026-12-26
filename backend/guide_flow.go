package main

// ガイドの流れ: 分野 → 断熱性 → 強度（届く範囲）→ 候補の表 →（もっと断熱・安く・強く・ほか）→ 緩和案 → 作る量 → 結果。
// 画面の JS（frontend/src/legacy/propose.ts）の流れを、(データ, 状態, 操作) → (回答, 新しい状態) にした。
// 状態の design・step・shown_keys・candidates・last_result に進みを持ち、毎回の操作で検査し直す。回答の組み立ては guide_view.go。

import (
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// guideRun は、1 回の操作の作業用の入れ物。状態の写しを直して、最後に chatTurn にする。
type guideRun struct {
	d          *chatData
	state      chatState
	design     guideDesign
	last       *guideDesign
	seen       []string // 出した候補の印（出した順）
	candidates []string // 直前に出した候補の印
	done       bool
	step       string
	notices    []string
	steps      []chatStep
}

func (d *chatData) newGuideRun(state chatState) *guideRun {
	r := &guideRun{d: d, state: state, done: state.Done, seen: slices.Clone(state.ShownKeys), candidates: slices.Clone(state.Candidates)}
	r.design = emptyGuideDesign()
	if state.Design != nil {
		r.design = state.Design.clone()
	}
	if state.LastResult != nil {
		last := state.LastResult.clone()
		r.last = &last
	}
	return r
}

func (r *guideRun) cond() chatCondition { return r.d.defaultCondition() }

func (r *guideRun) notice(text string) { r.notices = append(r.notices, text) }

// resetPlan は、決めた内容を空に戻す（画面の resetPlan）。
func (r *guideRun) resetPlan() {
	r.design = emptyGuideDesign()
	r.last = nil
	r.seen, r.candidates = nil, nil
}

// turn は、回答と、次の状態をまとめる。
func (r *guideRun) turn(reply chatReply, step string) chatTurn {
	state := r.state
	// 設計が完了するまでがガイド。完了後は、ガイドの操作を続けても search のまま（画面の completeDesign）
	state.Mode = modeGuide
	if r.done {
		state.Mode = modeSearch
	}
	state.Done = r.done
	state.Step = nil
	if step != "" {
		state.Step = &step
	}
	design := r.design.clone()
	state.Design = &design
	if r.last != nil {
		last := r.last.clone()
		state.LastResult = &last
	} else {
		state.LastResult = nil
	}
	state.ShownKeys = orEmpty(slices.Clone(r.seen))
	state.Candidates = orEmpty(slices.Clone(r.candidates))
	if len(r.notices) > 0 {
		reply.Notices = r.notices
	}
	return chatTurn{reply: reply, understood: []chatUnderstood{}, steps: orEmpty(r.steps), state: state, trail: r.d.trailOf(state)}
}

// fixedTurnOf は、計算のない固定の回答。ガイドの設計があれば、決めた内容も添える。
func (d *chatData) fixedTurn(state chatState, kind, headline string) chatTurn {
	turn := fixedTurn(state, kind, headline)
	turn.trail = d.trailOf(state)
	return turn
}

/* ---------- 操作の入口 ---------- */

var errGuideData = errors.New("ガイドに使うデータがありません")

func (d *chatData) executeGuide(state chatState, op chatOp) (chatTurn, error) {
	if _, _, ok := d.guideEnds(); !ok {
		return chatTurn{}, errGuideData
	}
	r := d.newGuideRun(state)
	found := guideFoundOf(op)
	switch op.Type {
	case opStartGuide, opNewDesign:
		inProgress := op.Type == opStartGuide && state.Design != nil && !state.Done && state.Design.Field != ""
		switch {
		case inProgress && found.empty():
			return r.resume(), nil
		case inProgress:
			// 配合を名指ししたら、前の目標で判定しない（画面の carryToSimulation）
			if pick, missing := d.guidePickFrom(found); (pick != nil || missing != "") && !found.hasTarget() {
				r.design.Conductivity, r.design.Strength, r.design.TypeID = guideTarget{}, guideTarget{}, nil
			}
			return r.applyFound(found), nil
		}
		r.resetPlan()
		r.done = false
		r.state = newChatState()
		r.state.RecentMixIDs = slices.Clone(state.RecentMixIDs)
		if found.empty() {
			return r.askField(), nil
		}
		return r.startRequest(found), nil
	case opGuideField:
		return r.chooseField(*fieldNamed(op.Field)), nil
	case opGuideApply:
		if found.priority != "" || found.more {
			// 優先や「ほかの候補」だけなら、候補を出し直す（画面の handleFollowUpText）
			only := found
			only.priority, only.more = "", false
			if only.empty() {
				return r.showRanked(found), nil
			}
		}
		return r.applyFound(found), nil
	case opGuidePick:
		pick := parsePickKey(op.PickKey)
		r.design.Pick = &pick
		if pick.MixID != nil && d.mixByID[*pick.MixID] == nil {
			// 候補を出したあとに、登録が取り消された
			r.design.Pick, r.state.pickGone = nil, true
		}
		return r.advance(), nil
	case opGuideRank:
		return r.rank(op.Mode), nil
	case opGuideRedo:
		return r.reask(op.Step), nil
	case opGuideFix:
		return r.askFix(), nil
	case opGuideReport:
		return r.showReport(), nil
	case opShowResult:
		return r.recapResult(), nil
	}
	return r.resume(), nil
}

// parsePickKey は、候補の印（m<配合の id>・r<P:C>）を決めた配合にする（形の検査は、isPickKey が済ませている）。
func parsePickKey(key string) guidePick {
	if key[0] == 'm' {
		id, _ := strconv.Atoi(key[1:])
		return guidePick{MixID: &id}
	}
	ratio, _ := strconv.ParseFloat(key[1:], 64)
	return guidePick{Ratio: &ratio}
}

// validPickKey は、候補の印の形と、配合が登録にあることを確かめる。
func validPickKey(d *chatData, key string) bool {
	return isPickKey(key) && (key[0] != 'm' || d.mixByID[*parsePickKey(key).MixID] != nil)
}

// isPickKey は、候補の印の形だけを確かめる。
func isPickKey(key string) bool {
	if len(key) < 2 || len(key) > maxShownKeyLen || !isKeyText(key) {
		return false
	}
	switch key[0] {
	case 'm':
		id, err := strconv.Atoi(key[1:])
		return err == nil && id > 0 && strconv.Itoa(id) == key[1:]
	case 'r':
		ratio, err := strconv.ParseFloat(key[1:], 64)
		return err == nil && ratio > 0 && ratio <= maxGuideRatio && numberText(ratio) == key[1:]
	}
	return false
}

/* ---------- 操作の検査 ---------- */

func onlyUses(op chatOp, clear func(*chatOp)) bool {
	rest := op
	clear(&rest)
	return reflect.DeepEqual(rest, chatOp{Type: op.Type})
}

// validateGuideOp は、ガイドの操作の形と値を検査する。
func (d *chatData) validateGuideOp(op chatOp) error {
	foundFields := func(o *chatOp) {
		o.MixIDs, o.TypeID, o.CuringID, o.AgeDays, o.ConductivityMax, o.StrengthMin = nil, nil, nil, nil, nil, nil
		o.NoConductivity, o.NoStrength, o.SparePct, o.MixerL, o.Quantity, o.Ratio, o.Nominal = false, false, nil, nil, nil, nil, nil
		o.Beads, o.Priority, o.More, o.OtherField = false, "", false, ""
	}
	switch op.Type {
	case opStartGuide, opNewDesign, opGuideApply:
		if !onlyUses(op, foundFields) || !d.validFound(op) {
			return errChatOp
		}
		if op.Type == opGuideApply && guideFoundOf(op).empty() {
			return errChatOp
		}
	case opGuideField:
		if !onlyUses(op, func(o *chatOp) { o.Field = "" }) || fieldNamed(op.Field) == nil {
			return errChatOp
		}
	case opGuidePick:
		if !onlyUses(op, func(o *chatOp) { o.PickKey = "" }) || !isPickKey(op.PickKey) {
			return errChatOp
		}
	case opGuideRank:
		if !onlyUses(op, func(o *chatOp) { o.Mode = "" }) || !guideModeValid(op.Mode) {
			return errChatOp
		}
	case opGuideRedo:
		if !onlyUses(op, func(o *chatOp) { o.Step = "" }) || !slices.Contains(redoSteps, op.Step) {
			return errChatOp
		}
	case opGuideFix, opGuideResume, opGuideReport, opShowResult:
		if !onlyUses(op, func(*chatOp) {}) {
			return errChatOp
		}
	default:
		return errChatOp
	}
	return nil
}

// validFound は、条件の値を検査する。
func (d *chatData) validFound(op chatOp) bool {
	if len(op.MixIDs) > 1 || (len(op.MixIDs) == 1 && d.mixByID[op.MixIDs[0]] == nil) {
		return false
	}
	if op.TypeID != nil {
		if _, ok := d.typeNames[*op.TypeID]; !ok {
			return false
		}
	}
	if op.CuringID != nil {
		if _, ok := d.curingSteps[*op.CuringID]; !ok {
			return false
		}
	}
	if op.AgeDays != nil && !slices.Contains(d.ages, *op.AgeDays) {
		return false
	}
	if (op.ConductivityMax != nil && op.NoConductivity) || (op.StrengthMin != nil && op.NoStrength) {
		return false
	}
	if !finitePositive(op.ConductivityMax, 10) || !finitePositive(op.StrengthMin, maxGuideTarget) {
		return false
	}
	if op.SparePct != nil && !(*op.SparePct >= 0 && *op.SparePct <= maxGuideSpare) {
		return false
	}
	if op.MixerL != nil && !finitePositive(op.MixerL, maxGuideMixer) {
		return false
	}
	if op.Quantity != nil && !validQuantity(op.Quantity) {
		return false
	}
	if !finitePositive(op.Ratio, maxGuideRatio) {
		return false
	}
	if op.Nominal != nil && (*op.Nominal < 1 || *op.Nominal > 1000) {
		return false
	}
	if op.Priority != "" && !slices.Contains(guidePriorities, op.Priority) {
		return false
	}
	if op.OtherField != "" && fieldNamed(op.OtherField) == nil {
		return false
	}
	return true
}

/* ---------- 会話の流れ ---------- */

// guidePickFrom は、条件で指定した配合。なければ両方が空、未登録は missing に名前。
func (d *chatData) guidePickFrom(f guideFound) (pick *guidePick, missing string) {
	// 回答の配合を引き継ぐとき
	if f.mixID != nil {
		return &guidePick{MixID: f.mixID}, ""
	}
	if f.beads {
		for i := range d.mixes {
			if strings.Contains(d.mixes[i].Name, "ビーズ") {
				id := d.mixes[i].ID
				return &guidePick{MixID: &id}, ""
			}
		}
		return nil, "ビーズコンクリート"
	}
	if f.nominal != nil {
		name := "呼び強度 " + itoa(*f.nominal)
		for i := range d.mixes {
			if d.mixes[i].Name == name {
				id := d.mixes[i].ID
				return &guidePick{MixID: &id}, ""
			}
		}
		return nil, name
	}
	if f.ratio != nil {
		r := *f.ratio
		return &guidePick{Ratio: &r}, ""
	}
	return nil, ""
}

// merged は、読み取った内容を重ねる（画面の mergeFound）。
func (g guideDesign) merged(f guideFound) guideDesign {
	next := g.clone()
	if f.quantity != nil {
		q := *f.quantity
		if q.Method == quantityArea && g.Quantity != nil && g.Quantity.Method == quantityArea {
			// 面積と厚さは、片方だけを直せる
			merged := *g.Quantity
			if q.Area != nil {
				merged.Area = q.Area
			}
			if q.Thickness != nil {
				merged.Thickness = q.Thickness
			}
			q = merged
		}
		next.Quantity = &q
	}
	if f.spare != nil {
		next.SparePct = *f.spare
	}
	if f.mixer != nil {
		next.MixerL = *f.mixer
	}
	if f.conductivitySet {
		next.Conductivity = guideTarget{Answered: true, Value: f.conductivity}
	}
	if f.strengthSet {
		next.Strength = guideTarget{Answered: true, Value: f.strength}
	}
	if f.typeID != nil {
		t := *f.typeID
		next.TypeID = &t
	}
	if f.priority == "cost" {
		next.WantsCost = true
	}
	return next
}

// advance は、決まっていない最初の項目へ進む。
func (r *guideRun) advance() chatTurn {
	g := &r.design
	if g.Field == "" {
		return r.askField()
	}
	if g.Pick != nil {
		plan := r.d.guideResolve(*g.Pick, r.cond())
		if plan == nil {
			g.Pick = nil
			r.notice("指定の配合は、この養生と材齢の値がないか、計算できる範囲（" + r.d.guideRangeText() + "）の外で、登録もありません。")
			return r.advance()
		}
		if quantityM3(g.Quantity) == nil {
			return r.askQuantity()
		}
		return r.showResult(plan)
	}
	if r.state.pickGone {
		r.state.pickGone = false
		r.notice("選んだ配合は、もう登録がありません。選び直してください。")
	}
	// 普通・高強度を指定したら、断熱性は聞かない
	if !g.Conductivity.Answered && g.TypeID != nil && *g.TypeID != guideTypeID {
		g.Conductivity = guideTarget{Answered: true}
	}
	switch {
	case !g.Conductivity.Answered:
		return r.askInsulation()
	case !g.Strength.Answered:
		return r.askStrength()
	}
	return r.searchCandidates(modeDefault)
}

// applyFound は、答えを重ね、影響する後の項目だけ選び直す（画面の applyFound）。
func (r *guideRun) applyFound(f guideFound) chatTurn {
	if f.otherField != "" {
		// 完了した設計は残し、別の分野は新しい会話で
		if r.done {
			return r.offerNewDesign(f)
		}
		return r.chooseField(*fieldNamed(f.otherField))
	}
	var before *guidePlan
	if r.design.Pick != nil {
		before = r.d.guideResolve(*r.design.Pick, r.cond())
	}
	pick, missing := r.d.guidePickFrom(f)
	r.design = r.design.merged(f)
	if r.design.Field == "" {
		r.design.Field = guideFields[0].name
	}
	c := r.cond()
	if (f.curingID != nil && *f.curingID != c.curingID) || (f.age != nil && *f.age != c.age) {
		r.notice("ガイドモードは、" + guideConditionText + "の値で比べます。")
	}
	if missing != "" {
		r.notice(missing + " は、まだ登録がありません。")
	} else if pick != nil {
		r.design.Pick = pick
	}

	// 断熱性だけを直して合う配合がなくなったら、強度を聞き直す
	onlyInsulation := f.conductivitySet && !f.strengthSet
	if onlyInsulation && pick == nil && missing == "" && r.design.Strength.Answered && r.design.Strength.Value != nil && len(r.d.guideFeasible(r.design)) == 0 {
		r.design.Strength = guideTarget{}
	}
	// 選んだ配合が新しい条件に合えば使い続ける
	changed := f.hasTarget() || f.typeID != nil
	if changed && r.design.Pick != nil && pick == nil && missing == "" {
		plan := r.d.guideResolve(*r.design.Pick, c)
		fits := plan != nil && meetsAll(plan, r.design.targets()) && (r.design.TypeID == nil || plan.mixTypeID == *r.design.TypeID)
		if !fits {
			r.design.Pick = nil
			if before != nil {
				r.notice("選んでいた " + before.label + " は、新しい条件に合いません。選び直してください。")
			}
		}
	}
	return r.advance()
}

// startRequest は、分野を選ぶ前の一文。書いていない性能は条件にしない（画面の startRequest）。
func (r *guideRun) startRequest(f guideFound) chatTurn {
	r.resetPlan()
	if f.otherField != "" {
		return r.chooseField(*fieldNamed(f.otherField))
	}
	r.design.Field = guideFields[0].name
	if f.hasTarget() {
		r.design.Conductivity, r.design.Strength = guideTarget{Answered: true}, guideTarget{Answered: true}
	}
	if pick, missing := r.d.guidePickFrom(f); f.priority != "" && !f.hasTarget() && pick == nil && missing == "" {
		r.design = r.design.merged(f)
		return r.showRanked(f)
	}
	return r.applyFound(f)
}

// showRanked は、優先や「ほかの候補」だけなら、候補を出し直す。
func (r *guideRun) showRanked(f guideFound) chatTurn {
	r.design.Pick = nil
	r.design.Conductivity = guideTarget{Answered: true, Value: r.design.Conductivity.Value}
	r.design.Strength = guideTarget{Answered: true, Value: r.design.Strength.Value}
	if f.priority == "cost" {
		r.design.WantsCost = true
	}
	mode := f.priority
	if f.more {
		mode = "more"
	}
	if mode == "" {
		mode = modeDefault
	}
	return r.searchCandidates(mode)
}

// rank は、候補の出し直し（もっと断熱・安く・強く・ほかの候補）。
func (r *guideRun) rank(mode string) chatTurn {
	r.design.Pick = nil
	r.design.Conductivity = guideTarget{Answered: true, Value: r.design.Conductivity.Value}
	r.design.Strength = guideTarget{Answered: true, Value: r.design.Strength.Value}
	if mode == "cost" {
		r.design.WantsCost = true
	}
	return r.showCandidates(mode)
}

func (r *guideRun) chooseField(field guideField) chatTurn {
	if !field.ready {
		r.resetPlan()
		name := field.name
		if name == "その他" {
			name = "ほかの分野"
		}
		r.notice(name + "は準備中です。今は、コンクリートだけ試せます。")
		return r.askField()
	}
	r.design.Field = field.name
	return r.advance()
}

// reask は、決めた内容を直す（画面の reask）。
func (r *guideRun) reask(step string) chatTurn {
	// 分野を変えるのは、別の設計
	if step == redoField && r.done {
		return r.offerNewDesign(guideFound{})
	}
	switch step {
	case redoField:
		r.resetPlan()
		return r.askField()
	case redoType, redoPick:
		if step == redoType {
			r.design.TypeID = nil
		}
		r.design.Pick = nil
		return r.advance()
	case redoInsulation:
		return r.askInsulation()
	case redoStrength:
		if !r.design.Conductivity.Answered {
			r.design.Conductivity = guideTarget{Answered: true}
		}
		return r.askStrength()
	case redoQuantity:
		return r.askQuantity()
	case redoSpare:
		return r.askAmount(stepSpare)
	}
	return r.askAmount(stepMixer)
}

// resume は、いまの質問を出し直す（質問に答えたあと、ガイドに戻る。画面の resumeSimulation と、答えたあとの repeat）。
func (r *guideRun) resume() chatTurn {
	g := r.design
	if g.Field == "" {
		return r.askField()
	}
	step := ""
	if r.state.Step != nil {
		step = *r.state.Step
	}
	switch step {
	case stepResult:
		return r.followUpsReply(kindGuideNotice, "", stepResult)
	case stepNewDesign:
		return r.followUpsReply(kindGuideNotice, "このまま続けます。結果について聞くか、直したいところを書いてください。", stepResult)
	case stepCandidates:
		if g.Pick == nil {
			return r.resumeCandidates()
		}
	case stepInsulation:
		return r.askInsulation()
	case stepStrength:
		return r.askStrength()
	case stepQuantity:
		return r.askQuantity()
	case stepSpare, stepMixer:
		return r.askAmount(step)
	case stepRelax:
		return r.showRelaxations()
	case stepFix:
		return r.askFix()
	}
	return r.advance()
}
