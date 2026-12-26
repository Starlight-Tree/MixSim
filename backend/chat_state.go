package main

// 会話の状態。クライアントが毎回送り、Go が毎回検査する（信用しない）。権限や回数は入れない。
// 偽っても本人の画面が変わるだけなので、署名はしない（docs/api.md「チャット」）。

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
)

// 状態のモード。通常の会話（search）とガイド（guide）。設計が完了すると search に戻る（done が true）。
const (
	modeSearch = "search"
	modeGuide  = "guide"
)

const (
	maxShownKeys   = 64
	maxShownKeyLen = 32
)

// chatState は、会話の状態。design は、ガイドで決めた内容（なければ null）、step は、いま聞いている項目、
// shown_keys は、出した候補の印、last_result は、直前の結果を出したときの内容（変わる点の比較用）。
type chatState struct {
	Mode         string       `json:"mode"`
	Done         bool         `json:"done"`
	Step         *string      `json:"step"`
	Design       *guideDesign `json:"design"`
	RecentMixIDs []int        `json:"recent_mix_ids"`
	ShownKeys    []string     `json:"shown_keys"`
	Candidates   []string     `json:"candidates"` // 直前に出した候補の印（質問に答えたあと、選択肢を出し直すため）
	LastResult   *guideDesign `json:"last_result"`

	pickGone bool // 決めた配合が、もう登録にない（forgetGoneMixes。ガイドの続きで知らせる。画面には返さない）
}

var errChatState = errors.New("会話の状態が正しくありません")

func newChatState() chatState {
	return chatState{Mode: modeSearch, RecentMixIDs: []int{}, ShownKeys: []string{}, Candidates: []string{}}
}

func isNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

// parseState は、送られた状態を検査して読む。なければ（null も）最初の状態。
func (d *chatData) parseState(raw json.RawMessage) (chatState, error) {
	if isNull(raw) {
		return newChatState(), nil
	}
	var state chatState
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&state); err != nil {
		return chatState{}, errChatState
	}
	d.forgetGoneMixes(&state)
	if state.Mode != modeSearch && state.Mode != modeGuide {
		return chatState{}, errChatState
	}
	if state.Step != nil && !slices.Contains(guideSteps, *state.Step) {
		return chatState{}, errChatState
	}
	if state.Design != nil && !d.validateGuideDesign(state.Design, false) {
		return chatState{}, errChatState
	}
	if state.LastResult != nil && !d.validateGuideDesign(state.LastResult, true) {
		return chatState{}, errChatState
	}
	// 設計がないのに、ガイドのモード・完了・聞いている項目・直前の結果があるのは、つじつまが合わない
	if state.Design == nil && (state.Mode == modeGuide || state.Done || state.Step != nil || state.LastResult != nil) {
		return chatState{}, errChatState
	}
	if state.RecentMixIDs == nil {
		state.RecentMixIDs = []int{}
	}
	if len(state.RecentMixIDs) > maxRecentMixes || hasDuplicate(state.RecentMixIDs) {
		return chatState{}, errChatState
	}
	for _, id := range state.RecentMixIDs {
		if d.mixByID[id] == nil {
			return chatState{}, errChatState
		}
	}
	if state.ShownKeys == nil {
		state.ShownKeys = []string{}
	}
	if len(state.ShownKeys) > maxShownKeys {
		return chatState{}, errChatState
	}
	for _, key := range state.ShownKeys {
		if key == "" || len(key) > maxShownKeyLen || !isKeyText(key) {
			return chatState{}, errChatState
		}
	}
	if state.Candidates == nil {
		state.Candidates = []string{}
	}
	if len(state.Candidates) > maxShownKeys {
		return chatState{}, errChatState
	}
	for _, key := range state.Candidates {
		if !validPickKey(d, key) {
			return chatState{}, errChatState
		}
	}
	return state, nil
}

// forgetGoneMixes は、もう登録にない配合への参照を、状態から外す。画面から登録した配合は、取り消すと消えるので、
// 消える前の会話の続きを、状態ごと断らないようにする。形の誤りは残す（このあとの検査で断る）。
func (d *chatData) forgetGoneMixes(state *chatState) {
	gone := func(id int) bool { return id > 0 && d.mixByID[id] == nil }
	picksGone := func(g *guideDesign) bool {
		return g != nil && g.Pick != nil && g.Pick.Ratio == nil && g.Pick.MixID != nil && gone(*g.Pick.MixID)
	}
	state.RecentMixIDs = slices.DeleteFunc(state.RecentMixIDs, gone)
	state.Candidates = slices.DeleteFunc(state.Candidates, func(key string) bool {
		return isPickKey(key) && key[0] == 'm' && gone(*parsePickKey(key).MixID)
	})
	if picksGone(state.LastResult) {
		state.LastResult = nil
	}
	if picksGone(state.Design) {
		// 作る量などは残し、配合を選ぶところへ戻す
		state.Design.Pick, state.Step, state.pickGone = nil, nil, true
	}
}

func isKeyText(s string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}
