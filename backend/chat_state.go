package main

// 会話の状態。クライアントが毎回送り、Go が毎回検査する（信用しない）。権限や回数は入れない。
// 偽っても本人の画面が変わるだけなので、署名はしない（docs/api.md「チャット」）。

import (
	"bytes"
	"encoding/json"
	"errors"
)

// 状態のモード。今は通常の会話（search）だけ。ガイドのモードは、ガイドの計算を移すときに足す。
const modeSearch = "search"

const (
	maxShownKeys    = 64
	maxShownKeyLen  = 32
	maxStateStepLen = 32
)

// chatState は、会話の状態。design と last_result は、ガイドの手順で使う（今は null だけを受け付ける）。
type chatState struct {
	Mode         string          `json:"mode"`
	Done         bool            `json:"done"`
	Step         *string         `json:"step"`
	Design       json.RawMessage `json:"design"`
	RecentMixIDs []int           `json:"recent_mix_ids"`
	ShownKeys    []string        `json:"shown_keys"`
	LastResult   json.RawMessage `json:"last_result"`
}

var errChatState = errors.New("会話の状態が正しくありません")

func newChatState() chatState {
	return chatState{Mode: modeSearch, Design: json.RawMessage("null"), RecentMixIDs: []int{}, ShownKeys: []string{}, LastResult: json.RawMessage("null")}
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
	if state.Mode != modeSearch || !isNull(state.Design) || !isNull(state.LastResult) {
		return chatState{}, errChatState
	}
	if state.Step != nil && len(*state.Step) > maxStateStepLen {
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
	state.Design, state.LastResult = json.RawMessage("null"), json.RawMessage("null")
	return state, nil
}

func isKeyText(s string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}
