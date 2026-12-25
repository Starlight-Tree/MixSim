package main

// 固定の返事の文を、規則で自動に点検する（API も DB も使わない。毎回同じ結果になる）。
// 規則は、チャットボットの「答えられない」返事の指針（最初に限界を言う・できることか次の一手を残す・短くする）と、
// 画面で指摘された読みにくさ（「聞けます」は「聞こえます」にも読める）から作った。
// 文の良し悪しを LLM に採点させない（決められることは規則で決める）。規則が増えたら、下の「悪い例」にも足す。

import (
	"strings"
	"testing"
	"unicode/utf8"
)

const (
	maxSentenceRunes = 45 // 1 文の長さの上限（文字数）
	maxTextRunes     = 90 // 返事全体の長さの上限（文字数）
)

// copyProblems は、固定の文 text の問題を返す。limit が空でなければ、それは「答えられない」返事で、
// 最初の文に limit の語（限界）があり、続けて 2 文目（できることか、次の一手）があることを求める。
func copyProblems(text, limit string) []string {
	problems := []string{}
	sentences := []string{}
	for _, s := range strings.Split(text, "。") {
		if s != "" {
			sentences = append(sentences, s)
		}
	}
	for _, s := range sentences {
		if n := utf8.RuneCountInString(s); n > maxSentenceRunes {
			problems = append(problems, "1 文が長い（"+s+"）")
		}
	}
	if utf8.RuneCountInString(text) > maxTextRunes {
		problems = append(problems, "全体が長い")
	}
	if !strings.HasSuffix(text, "。") {
		problems = append(problems, "句点で終わっていない")
	}
	if strings.Contains(text, "聞けます") {
		problems = append(problems, "「聞けます」は「聞こえます」とも読める。「質問できます」にする")
	}
	if limit != "" {
		if len(sentences) == 0 || !strings.Contains(sentences[0], limit) {
			problems = append(problems, "最初の文で「"+limit+"」と限界を言っていない")
		}
		if len(sentences) < 2 {
			problems = append(problems, "限界のあとに、できることか次の一手が無い")
		}
	}
	return problems
}

func TestFixedReplyCopy(t *testing.T) {
	cases := []struct {
		name, text, limit string
	}{
		{"範囲外", textOutOfScope, "答えられません"},
		{"聞き返し", textClarify, "読み取れませんでした"},
		{"読めなかった", textUnreadable, "読み取れませんでした"},
		{"あいさつ", textGreeting, ""},
		{"朝のあいさつ", textGreetingMorning, ""},
		{"夜のあいさつ", textGreetingEvening, ""},
		{"お礼", textThanks, ""},
		{"使い方", textHelp, ""},
		{"続きの案内", textHasMore, ""},
	}
	for _, c := range cases {
		if problems := copyProblems(c.text, c.limit); len(problems) > 0 {
			t.Errorf("%s の文 %q: %v", c.name, c.text, problems)
		}
	}
}

// 規則が、実際に画面で指摘された文を見つけられること（規則が緩すぎて何も見つけない状態を防ぐ）。
func TestCopyProblemsCatchesKnownBadCopy(t *testing.T) {
	cases := []struct {
		name, text, limit string
		want              string
	}{
		{"限界を言わない範囲外（2026-12-07 に指摘）", "このチャットは、登録した配合・材料・測定結果と、配合の計算に答えます。", "答えられません", "限界を言っていない"},
		{"「聞けます」のあいさつ", "こんにちは。登録した配合・材料・測定結果について、聞けます。", "", "聞こえます"},
		{"「聞けます」の前置き", "たとえば、次のように聞けます。", "", "聞こえます"},
		{"1 文だけで終わる範囲外", "その質問には答えられません。", "答えられません", "次の一手"},
		{"長すぎる文", "登録した配合や材料や測定結果について、探したり、比べたり、単価を調べたり、配合を一緒に考えたりすることができます。", "", "長い"},
		{"句点が無い", "どういたしまして", "", "句点"},
	}
	for _, c := range cases {
		problems := strings.Join(copyProblems(c.text, c.limit), " / ")
		if !strings.Contains(problems, c.want) {
			t.Errorf("%s: %q を見つけるはずが、見つかった問題は %q", c.name, c.want, problems)
		}
	}
}
