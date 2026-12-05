package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// postReportPDF は、POST /api/chat/report-pdf。
func (e *chatEnv) postReportPDF(t *testing.T, body any, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/chat/report-pdf", bytes.NewReader(data))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	r := httptest.NewRecorder()
	e.handler.ServeHTTP(r, req)
	return r
}

// guideStates は、結果の状態と、レポートまで出した状態（画面が持ち回る state）。
func guideStates(t *testing.T, env *chatEnv) (result, report chatState, reply chatReply) {
	t.Helper()
	first := decodeChat(t, env.post(t, "", opTurn(map[string]any{
		"type": "start_guide", "ratio": 4.8, "quantity": map[string]any{"method": "volume", "volume": 1},
	})))
	if first.Reply.Kind != kindGuideResult {
		t.Fatalf("結果になりません: %s", first.Reply.Kind)
	}
	var ok *chatOp
	for i := range first.Reply.Actions {
		if first.Reply.Actions[i].Label == "OK" {
			ok = &first.Reply.Actions[i].Op
		}
	}
	if ok == nil {
		t.Fatal("OK の選択肢がありません")
	}
	second := decodeChat(t, env.post(t, "", map[string]any{"v": 1, "input": map[string]any{"type": "op", "op": ok}, "state": first.State}))
	if second.Reply.Kind != kindGuideReport {
		t.Fatalf("レポートになりません: %s", second.Reply.Kind)
	}
	return first.State, second.State, second.Reply
}

func TestReportPDF(t *testing.T) {
	env := newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "clarify"})), 20, 100)
	result, report, _ := guideStates(t, env)

	// 結果のあとの状態からも、レポートを出したあとの状態からも、同じ PDF の道で作れる
	for name, state := range map[string]chatState{"結果のあと": result, "レポートのあと": report} {
		r := env.postReportPDF(t, map[string]any{"v": 1, "input": map[string]any{"type": "op", "op": map[string]any{"type": opGuideReport}}, "state": state}, "application/json")
		if r.Code != http.StatusOK {
			t.Fatalf("%s: status = %d %s", name, r.Code, r.Body)
		}
		if got := r.Header().Get("Content-Type"); got != "application/pdf" {
			t.Errorf("%s: Content-Type = %q", name, got)
		}
		if got := r.Header().Get("Content-Disposition"); got != `attachment; filename="mixsim-report.pdf"` {
			t.Errorf("%s: Content-Disposition = %q", name, got)
		}
		if r.Header().Get("Cache-Control") != "no-store" || r.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: ヘッダー: %v", name, r.Header())
		}
		body := r.Body.Bytes()
		if !bytes.HasPrefix(body, []byte("%PDF-")) {
			t.Fatalf("%s: PDF ではありません: %q", name, body[:8])
		}
		if n := len(regexp.MustCompile(`/Type /Page\b`).FindAll(body, -1)); n != 1 {
			t.Errorf("%s: ページ数 = %d", name, n)
		}
		// 目で確かめるとき: REPORTPDF_OUT=/書き出す/パス.pdf go test -run TestReportPDF$
		if path := os.Getenv("REPORTPDF_OUT"); path != "" && name == "レポートのあと" {
			if err := os.WriteFile(path, body, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if env.interpreter.calls() != 0 {
		t.Error("PDF が AI を呼びました")
	}
	if !strings.Contains(env.logs.text(), "レポートの PDF を作りました") {
		t.Errorf("ログ: %s", env.logs.text())
	}
}

func TestReportPDFRejects(t *testing.T) {
	env := newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "clarify"})), 20, 100)
	result, _, _ := guideStates(t, env)
	good := map[string]any{"type": "op", "op": map[string]any{"type": opGuideReport}}

	cases := map[string]struct {
		body any
		want int
	}{
		"自由入力":        {map[string]any{"v": 1, "input": map[string]any{"type": "text", "text": "レポート"}, "state": result}, http.StatusBadRequest},
		"ほかの操作":       {map[string]any{"v": 1, "input": map[string]any{"type": "op", "op": map[string]any{"type": opGuideResume}}, "state": result}, http.StatusBadRequest},
		"状態がない（結果なし）": {map[string]any{"v": 1, "input": good}, http.StatusBadRequest},
		"状態が変":        {map[string]any{"v": 1, "input": good, "state": map[string]any{"mode": "guide", "design": nil}}, http.StatusBadRequest},
		"知らない項目":      {map[string]any{"v": 1, "input": good, "state": result, "admin": true}, http.StatusBadRequest},
		"版が違う":        {map[string]any{"v": 2, "input": good, "state": result}, http.StatusBadRequest},
	}
	for name, c := range cases {
		if r := env.postReportPDF(t, c.body, "application/json"); r.Code != c.want {
			t.Errorf("%s: status = %d（%d のはず）%s", name, r.Code, c.want, r.Body)
		}
	}
	if r := env.postReportPDF(t, map[string]any{"v": 1, "input": good, "state": result}, "text/plain"); r.Code != http.StatusUnsupportedMediaType {
		t.Errorf("Content-Type: status = %d", r.Code)
	}
	// 失敗の応答は JSON（PDF のふりをしない）
	r := env.postReportPDF(t, map[string]any{"v": 1, "input": good}, "application/json")
	if !strings.HasPrefix(r.Header().Get("Content-Type"), "application/json") || errorCode(t, r) != codeInvalidRequest {
		t.Errorf("失敗の形: %q %s", r.Header().Get("Content-Type"), r.Body)
	}
	// GET などは 405
	req := httptest.NewRequest(http.MethodGet, "/api/chat/report-pdf", nil)
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" {
		t.Errorf("GET: %d %v", rec.Code, rec.Header())
	}
}

func TestReportPDFLimitsConcurrency(t *testing.T) {
	env := newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "clarify"})), 20, 100)
	result, _, _ := guideStates(t, env)
	body := map[string]any{"v": 1, "input": map[string]any{"type": "op", "op": map[string]any{"type": opGuideReport}}, "state": result}
	// 空きがないとき: 429 と Retry-After。作らない
	for i := 0; i < cap(reportPDFSlots); i++ {
		reportPDFSlots <- struct{}{}
	}
	r := env.postReportPDF(t, body, "application/json")
	for i := 0; i < cap(reportPDFSlots); i++ {
		<-reportPDFSlots
	}
	if r.Code != http.StatusTooManyRequests || r.Header().Get("Retry-After") == "" || errorCode(t, r) != codeTooFast {
		t.Errorf("満杯: %d %v %s", r.Code, r.Header(), r.Body)
	}
	// 終わったら、枠は戻っている
	if r := env.postReportPDF(t, body, "application/json"); r.Code != http.StatusOK {
		t.Errorf("枠が戻りません: %d", r.Code)
	}
	if len(reportPDFSlots) != 0 {
		t.Errorf("枠が残っています: %d", len(reportPDFSlots))
	}
}

// 回答の部品が PDF の中身になる（値は、回答の t をそのまま使う）。
func TestReportDocOf(t *testing.T) {
	env := newChatEnv(t, scripted(aiOutput(t, map[string]any{"action": "clarify"})), 20, 100)
	_, _, reply := guideStates(t, env)
	doc, err := reportDocOf(reply, time.Date(2026, 12, 5, 12, 0, 0, 0, reportZone))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "シミュレーションレポート" || len(doc.Info) != 5 || doc.Info[0].Term != "配合" || doc.Info[0].Text != "P:C=4.8:1" {
		t.Errorf("題・情報欄: %q %+v", doc.Title, doc.Info)
	}
	if len(doc.Weigh.Table.Columns) != 5 || len(doc.Weigh.Table.Rows) < 4 || doc.Weigh.Note == "" || doc.Weigh.Title != "使う材料と量" {
		t.Errorf("使う材料と量: %+v", doc.Weigh)
	}
	// 補足（かさ容積など）は、名前の下に残る
	if sub := doc.Weigh.Table.Rows[0][0].Sub; sub == "" {
		t.Error("材料名の補足が落ちています")
	}
	if len(doc.Recipe.Facts) != 3 || len(doc.Recipe.Table.Rows) == 0 {
		t.Errorf("この配合: %+v", doc.Recipe)
	}
	if len(doc.Donut.Slices) == 0 || !strings.HasPrefix(doc.Donut.Total, "合計 ") {
		t.Errorf("内訳: %+v", doc.Donut)
	}
	var sum float64
	for _, s := range doc.Donut.Slices {
		sum += s.Share
		if !strings.HasSuffix(s.Text, "%") && !strings.HasSuffix(s.Text, "% 未満") {
			t.Errorf("割合の文字に %% がありません: %q", s.Text)
		}
	}
	if sum < 99 || sum > 101 {
		t.Errorf("割合の合計 = %v", sum)
	}
	if len(doc.Props.Table.Rows) == 0 || doc.Props.Title == "" {
		t.Errorf("物性: %+v", doc.Props)
	}
	if len(doc.Conductivity.Points) < 3 || doc.Conductivity.Title == "" || doc.Conductivity.XTitle == "" || doc.Conductivity.Note == "" {
		t.Errorf("断熱性の図: %+v", doc.Conductivity)
	}
	if len(doc.Strength.Known) != 2 || len(doc.Strength.Days) != 28 || doc.Strength.Band != guideStrengthBand || doc.Strength.Note == "" {
		t.Errorf("強度: %+v", doc.Strength)
	}
	if doc.Note == "" || doc.Brand != "MixSim" {
		t.Errorf("下端: %q %q", doc.Note, doc.Brand)
	}

	// 部品が足りないときは、何が足りないかを返す（PDF にしない）
	broken := reply
	broken.Blocks = reply.Blocks[:2]
	if _, err := reportDocOf(broken, time.Date(2026, 12, 5, 12, 0, 0, 0, reportZone)); err == nil || !strings.Contains(err.Error(), "recipe") {
		t.Errorf("足りない部品: %v", err)
	}
}

func TestPercentText(t *testing.T) {
	for in, want := range map[string]string{"14.8": "14.8%", "0.1 未満": "0.1% 未満", "100": "100%"} {
		if got := percentText(in); got != want {
			t.Errorf("percentText(%q) = %q（%q のはず）", in, got, want)
		}
	}
}
