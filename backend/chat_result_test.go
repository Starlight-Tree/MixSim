package main

// ガイドの途中・完了後の自由入力の確認: 固定の返事に例のボタンを重ねないこと（次の質問の候補が 6 つになった不具合）と、
// 完了したガイドの結果を、もう一度まとめて出せること（show_result）。

import (
	"slices"
	"testing"
)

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
			"あいさつ": d.talkTurn(c.state, opGreeting, "こんにちは"),
			"使い方":  d.talkTurn(c.state, opHelp, "使い方は？"),
		}
		for name, turn := range turns {
			if len(turn.reply.Actions) != 1 || turn.reply.Actions[0].Label != c.label || turn.reply.Actions[0].Op.Type != opGuideResume {
				t.Errorf("%s・%s のボタンは「%s」だけのはず: %+v", c.name, name, c.label, turn.reply.Actions)
			}
		}
	}
}

// 結果のあとに「さっきの結果をまとめて」と聞くと、結果をもう一度出す（数値と文は Go が作る）。確認の質問は付けず、続きのボタンだけ。
func TestShowResultRecapsTheFinishedGuide(t *testing.T) {
	d := loadChatFixtureData(t)
	first, state := guideDoneState(t, d)
	turn, next := step(t, d, state, chatOp{Type: opShowResult})
	if turn.reply.Kind != kindGuideResult || turn.reply.Headline != first.reply.Headline || turn.reply.Question != "" {
		t.Fatalf("まとめ: %s %q %q", turn.reply.Kind, turn.reply.Headline, turn.reply.Question)
	}
	if len(turn.reply.Blocks) == 0 || len(turn.reply.Actions) != 3 || !hasAction(turn, "作る量を変える") || hasAction(turn, "OK") {
		t.Errorf("まとめの中身とボタン: %d ブロック %+v", len(turn.reply.Blocks), turn.reply.Actions)
	}
	if !next.Done || next.LastResult == nil || next.Step == nil || *next.Step != stepResult {
		t.Errorf("まとめのあとの状態は、結果のまま: %+v", next)
	}
}

// 結果が無いとき（完了していない・状態が空）は、結果を作らず、いまの質問に戻る。AI にも選ばせない。
func TestShowResultWithoutResult(t *testing.T) {
	d := loadChatFixtureData(t)
	turn, _ := step(t, d, newChatState(), chatOp{Type: opShowResult})
	if turn.reply.Kind == kindGuideResult {
		t.Errorf("結果が無いのに結果を出しました: %+v", turn.reply)
	}
	_, done := guideDoneState(t, d)
	_, midway := step(t, d, newChatState(), chatOp{Type: opStartGuide})
	if slices.Contains(allowedActions(newChatState()), opShowResult) || slices.Contains(allowedActions(midway), opShowResult) {
		t.Error("結果が無い状態で、AI に show_result を選ばせています")
	}
	if !slices.Contains(allowedActions(done), opShowResult) {
		t.Error("結果がある状態で、AI に show_result を選ばせていません")
	}
}

// 自由入力の端から端まで: 結果のある状態で AI が show_result を選べば結果が出る。結果が無い状態で選んだら、読み取れなかった扱い。
func TestShowResultThroughTheChatHandler(t *testing.T) {
	d := loadChatFixtureData(t)
	first, done := guideDoneState(t, d)

	env := newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "show_result"})), 20, 100)
	body := textTurn("さっきのレポートの結果を簡潔にまとめて")
	body["state"] = done
	got := decodeChat(t, env.post(t, "u1", body))
	if got.Reply.Kind != kindGuideResult || got.Reply.Headline != first.reply.Headline {
		t.Errorf("結果のある状態: %s %q", got.Reply.Kind, got.Reply.Headline)
	}

	env = newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "show_result"})), 20, 100)
	got = decodeChat(t, env.post(t, "u1", textTurn("さっきのレポートの結果を簡潔にまとめて")))
	if got.Reply.Kind != kindUnreadable {
		t.Errorf("結果の無い状態で選んだとき: %s", got.Reply.Kind)
	}
}
