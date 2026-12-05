package main

// POST /api/chat/report-pdf。シミュレーションレポートを A3 横 1 枚の PDF にして返す（docs/api.md「レポートの PDF」）。
//
// 本文は /api/chat/turn と同じ形（v・input・state）。input は、レポートを出す操作（guide_report）だけを受ける。
// 会話の状態から、ガイドのレポートと同じ計算（data.execute）で guide_report の回答を作り、その部品を PDF に描く。
// 画面が持つ値は使わない（値は API が作ったものだけ）。AI も回数もログインも使わない。DB は、チャットと同じ読み取り（cachedStore）を使う。
// 描くのは、1 枚あたり 数十ミリ秒の CPU。公開の URL なので、同時に作る数を絞る（足りないときは 429）。

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mixsim/api/internal/reportpdf"
)

// reportPDFSlots は、PDF を同時に作れる数（Cloud Run の 1 台の CPU を、PDF で使い切らないため）。
var reportPDFSlots = make(chan struct{}, 2)

const reportPDFFilename = "mixsim-report.pdf"

func (s *server) chatReportPDF(w http.ResponseWriter, r *http.Request) {
	req, ok := readChatRequest(w, r)
	if !ok {
		return
	}
	if req.Input.Type != "op" || req.Input.Text != "" || req.Input.Op == nil || req.Input.Op.Type != opGuideReport {
		writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "入力が正しくありません")
		return
	}
	select {
	case reportPDFSlots <- struct{}{}:
		defer func() { <-reportPDFSlots }()
	default:
		writeTooFast(w, 2*time.Second, codeTooFast, "PDF を作る人が重なっています。少し待ってから、もう一度押してください")
		return
	}

	data, err := s.loadChatData(r.Context())
	if err != nil {
		s.chatFail(w, r, err)
		return
	}
	state, err := data.parseState(req.State)
	if err != nil {
		writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "会話の状態が正しくありません")
		return
	}
	turn, err := data.execute(state, *req.Input.Op)
	switch {
	case errors.Is(err, errGuideData):
		s.chatFail(w, r, err)
		return
	case err != nil:
		writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "操作が正しくありません")
		return
	}
	// 結果を出していない状態では、レポートにならない（いまの質問に戻る回答になる）
	if turn.reply.Kind != kindGuideReport {
		writeChatError(w, http.StatusBadRequest, codeInvalidRequest, "レポートにできる結果がありません")
		return
	}
	doc, err := reportDocOf(turn.reply, time.Now().In(reportZone))
	if err != nil {
		s.chatFail(w, r, err)
		return
	}
	started := time.Now()
	out, err := reportpdf.Render(doc)
	if err != nil {
		s.chatFail(w, r, err)
		return
	}
	s.logf("レポートの PDF を作りました bytes=%d ms=%d", len(out), time.Since(started).Milliseconds())
	h := w.Header()
	h.Set("Content-Type", "application/pdf")
	h.Set("Content-Disposition", `attachment; filename="`+reportPDFFilename+`"`)
	h.Set("Content-Length", strconv.Itoa(len(out)))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}

/* ---------- guide_report の回答 → PDF の中身 ---------- */

// reportDocOf は、guide_report の回答（blocks）を、PDF の中身にする。部品の id は、showReport が付けたもの。
func reportDocOf(reply chatReply, created time.Time) (reportpdf.Doc, error) {
	var missing []string
	find := func(blocks []chatBlock, typ, id string) *chatBlock {
		for i := range blocks {
			if blocks[i].Type == typ && blocks[i].ID == id {
				return &blocks[i]
			}
		}
		missing = append(missing, typ+":"+id)
		return nil
	}
	pairs := func(b *chatBlock) []reportpdf.Pair {
		if b == nil {
			return nil
		}
		out := make([]reportpdf.Pair, 0, len(b.Items))
		for _, it := range b.Items {
			out = append(out, reportpdf.Pair{Term: it.Term, Text: it.Text})
		}
		return out
	}
	table := func(b *chatBlock) reportpdf.Table {
		var t reportpdf.Table
		if b == nil {
			return t
		}
		for _, c := range b.Columns {
			t.Columns = append(t.Columns, reportpdf.Column{Label: c.Label, Align: c.Align})
		}
		for _, row := range b.Rows {
			cells := make([]reportpdf.Cell, 0, len(row))
			for _, c := range row {
				cells = append(cells, reportpdf.Cell{T: c.T, Sub: c.Sub})
			}
			t.Rows = append(t.Rows, cells)
		}
		return t
	}
	// section は、見出しの下に、表と注を並べた部品（id は section・表で同じ名前を使うことがある）
	children := func(section *chatBlock) []chatBlock {
		if section == nil {
			return nil
		}
		return section.Children
	}

	doc := reportpdf.Doc{Title: reply.Headline, Created: created, Brand: "MixSim"}
	doc.Info = pairs(find(reply.Blocks, "facts", "report_info"))

	weigh := find(reply.Blocks, "section", "weigh")
	doc.Weigh = reportpdf.Section{Title: sectionTitle(weigh), Table: table(find(children(weigh), "table", "weigh"))}
	if note := findOptional(children(weigh), "note", "weigh_yen_note"); note != nil {
		doc.Weigh.Note = note.Text
	}

	recipe := find(reply.Blocks, "section", "recipe")
	doc.Recipe = reportpdf.Section{
		Title: sectionTitle(recipe),
		Facts: pairs(find(children(recipe), "facts", "mix_facts")),
		Table: table(find(children(recipe), "table", "mix_recipe")),
	}

	if composition := find(reply.Blocks, "table", "composition"); composition != nil {
		doc.Donut = reportpdf.Donut{Title: "質量の内訳（1 m³）", Total: composition.Text}
		for _, row := range composition.Rows {
			if len(row) < 3 {
				continue
			}
			slice := reportpdf.Slice{Name: row[0].T, Text: percentText(row[2].T)}
			if row[2].V != nil {
				slice.Share = *row[2].V
			}
			doc.Donut.Slices = append(doc.Donut.Slices, slice)
		}
	}

	props := find(reply.Blocks, "section", "properties")
	doc.Props = reportpdf.Section{Title: sectionTitle(props), Table: table(find(children(props), "table", "properties"))}

	// 断熱性の図は、点が足りないときは出ない（結果の配合に値がないとき）
	if conductivity := findOptional(reply.Blocks, "section", "conductivity"); conductivity != nil {
		doc.Conductivity = reportpdf.Scatter{Title: sectionTitle(conductivity)}
		if note := findOptional(children(conductivity), "note", "conductivity_note"); note != nil {
			doc.Conductivity.Note = note.Text
		}
		if chart := findOptional(children(conductivity), "conductivity_chart", "conductivity_chart"); chart != nil && chart.Conductivity != nil {
			c := chart.Conductivity
			doc.Conductivity.XTitle, doc.Conductivity.YTitle, doc.Conductivity.Limit = c.XTitle, c.YTitle, c.Limit
			for _, p := range c.Points {
				doc.Conductivity.Points = append(doc.Conductivity.Points, reportpdf.Dot{Name: p.Name, X: p.X, Y: p.Y, XT: p.XT, YT: p.YT, Selected: p.Selected})
			}
		}
	}

	strength := find(reply.Blocks, "section", "strength")
	doc.Strength = reportpdf.Strength{Title: sectionTitle(strength)}
	if note := findOptional(children(strength), "note", "strength_note"); note != nil {
		doc.Strength.Note = note.Text
	}
	// 曲線は、2 点そろわないときは出ない（注だけになる）
	if curve := findOptional(children(strength), "strength_curve", "strength_curve"); curve != nil && curve.Strength != nil {
		c := curve.Strength
		doc.Strength.Label, doc.Strength.Band, doc.Strength.Limit = curve.Label, c.Band, c.Limit
		for _, k := range c.Known {
			doc.Strength.Known = append(doc.Strength.Known, reportpdf.Known{Age: k.Age, V: k.V, Text: k.T})
		}
		for _, d := range c.Curve {
			doc.Strength.Days = append(doc.Strength.Days, reportpdf.Day{Age: d.Age, Curve: d.Curve, Lower: d.Lower, Upper: d.Upper})
		}
	}

	if note := find(reply.Blocks, "note", "report_note"); note != nil {
		doc.Note = note.Text
	}
	if len(missing) > 0 {
		return reportpdf.Doc{}, errors.New("レポートの部品が足りません: " + strings.Join(missing, ", "))
	}
	return doc, nil
}

func findOptional(blocks []chatBlock, typ, id string) *chatBlock {
	for i := range blocks {
		if blocks[i].Type == typ && blocks[i].ID == id {
			return &blocks[i]
		}
	}
	return nil
}

func sectionTitle(b *chatBlock) string {
	if b == nil {
		return ""
	}
	return b.Title
}

// percentText は、割合の列の文字（見出しが (%) なので、返ってくるのは数だけ）に % を付ける。「0.1 未満」は「0.1% 未満」にする（画面の donut と同じ）。
func percentText(t string) string {
	if strings.HasSuffix(t, "未満") {
		return strings.TrimSpace(strings.TrimSuffix(t, "未満")) + "% 未満"
	}
	return t + "%"
}
