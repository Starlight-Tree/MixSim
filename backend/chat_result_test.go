package main

// ガイドの途中・完了後の自由入力の確認: 固定の返事に例のボタンを重ねないこと（次の質問の候補が 6 つになった不具合）。

import "testing"

// guideDoneState は、最小の道（ボタンの操作だけ）で結果まで進めた回答と状態。
func guideDoneState(t *testing.T, d *chatData) (chatTurn, chatState) {
	t.Helper()
	turn, state := step(t, d, newChatState(), chatOp{Type: opStartGuide})
	turn, state = step(t, d, state, actionNamed(t, turn, "コンクリート"))
	turn, state = step(t, d, state, actionNamed(t, turn, "高い断熱がほしい"))
	turn, state = step(t, d, state, actionNamed(t, turn, "1 N/mm² 以上"))
	var pick chatOp
	for _, a := range turn.reply.Actions {
		if a.Group == groupChoice {
			pick = a.Op
			break
		}
	}
	turn, state = step(t, d, state, pick)
	turn, state = step(t, d, state, actionNamed(t, turn, "1 m³"))
	if turn.reply.Kind != kindGuideResult || !state.Done || state.LastResult == nil {
		t.Fatalf("結果まで進めません: %s %+v", turn.reply.Kind, state)
	}
	return turn, state
}

// ガイドの途中・完了後の固定の返事は、例のボタンを出さず、ガイドの続きに戻るボタンだけを付ける。
// 例が付くと、画面が出し直す前の選択肢と重なって、次の質問の候補が 6 つになる。
func TestFixedRepliesInGuideHaveOnlyTheResumeButton(t *testing.T) {
	d := loadChatFixtureData(t)
	_, done := guideDoneState(t, d)
	_, midway := step(t, d, newChatState(), chatOp{Type: opStartGuide})
	for _, c := range []struct {
		name  string
		state chatState
		label string
	}{{"完了後", done, "直しの続き"}, {"途中", midway, "ガイドの続き"}} {
		turns := map[string]chatTurn{
			"範囲外":  d.withExamples(d.fixedTurn(c.state, kindOutOfScope, textOutOfScope)),
			"聞き返し": d.withExamples(d.fixedTurn(c.state, kindClarify, textClarify)),
			"あいさつ": d.talkTurn(c.state, opGreeting),
			"使い方":  d.talkTurn(c.state, opHelp),
		}
		for name, turn := range turns {
			if len(turn.reply.Actions) != 1 || turn.reply.Actions[0].Label != c.label || turn.reply.Actions[0].Op.Type != opGuideResume {
				t.Errorf("%s・%s のボタンは「%s」だけのはず: %+v", c.name, name, c.label, turn.reply.Actions)
			}
		}
	}
}
