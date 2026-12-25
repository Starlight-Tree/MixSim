package reportpdf

import (
	_ "embed"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/signintech/gopdf"
)

//go:embed fonts/BIZUDPGothic-Regular.ttf
var fontRegular []byte

//go:embed fonts/BIZUDPGothic-Bold.ttf
var fontBold []byte

// 紙（A3 横）の寸法と枠。単位は mm。枠は余白の内側に引き、枠の内側にも余白を取る
const (
	pageW   = 420.0
	pageH   = 297.0
	margin  = 14.0
	padding = 7.0
	gutter  = 7.0 // 列の間
	columns = 3   // 本体の列の数
)

const (
	familyRegular = "regular"
	familyBold    = "bold"
)

type rgb struct{ r, g, b uint8 }

var (
	colText       = rgb{0x1f, 0x23, 0x28}
	colBody       = rgb{0x4a, 0x51, 0x5b}
	colMuted      = rgb{0x5c, 0x64, 0x70}
	colRule       = rgb{0xb4, 0xba, 0xc4}
	colRuleStrong = rgb{0x4a, 0x51, 0x5b}
	colHead       = rgb{0xee, 0xf0, 0xf3}
	colWhite      = rgb{0xff, 0xff, 0xff}
	colBlack      = rgb{0x0f, 0x12, 0x16}
	colOK         = rgb{0x01, 0x6a, 0x71}
	colNG         = rgb{0xb4, 0x23, 0x18}
	colGrid       = rgb{0xe1, 0xe4, 0xe9}
	colAxis       = rgb{0x8a, 0x91, 0x9b}
	colBand       = rgb{0xd9, 0xe7, 0xfa}
	colLine       = rgb{0x25, 0x7d, 0xe0}
	colGoal       = rgb{0xf4, 0x72, 0x30}
	donutColors   = []rgb{{0x25, 0x7d, 0xe0}, {0xf4, 0x72, 0x30}, {0x00, 0xb8, 0x94}, {0x2c, 0x4f, 0xcf}, {0x8a, 0x91, 0x9b}}
)

// Render は、レポートを A3 横 1 枚の PDF にする。紙いっぱいに収まる最大の大きさ（1.5 倍から 0.05 刻みで下げる。下限は 0.7 倍）で描く。
func Render(doc Doc) ([]byte, error) {
	// フォントの解析は重いので、1 回だけにして、大きさを試す間で使い回す
	fonts := &gopdf.FontContainer{}
	if err := errors.Join(fonts.AddTTFFontData(familyRegular, fontRegular), fonts.AddTTFFontData(familyBold, fontBold)); err != nil {
		return nil, fmt.Errorf("フォントを読めません: %w", err)
	}
	for scale := 1.5; ; scale -= 0.05 {
		pdf, bottom, limit, err := draw(doc, fonts, scale)
		if err != nil {
			return nil, err
		}
		if bottom <= limit || scale < 0.72 {
			return encode(pdf)
		}
	}
}

// encode は、描いた紙を PDF のバイト列にする。
func encode(pdf *gopdf.GoPdf) ([]byte, error) {
	out, err := pdf.GetBytesPdfReturnErr()
	if err != nil {
		return nil, err
	}
	if len(out) == 0 || !strings.HasPrefix(string(out[:5]), "%PDF-") {
		return nil, errors.New("PDF を作れませんでした")
	}
	return out, nil
}

type widthKey struct {
	bold bool
	size float64
	r    rune
}

// pen は、gopdf を包んだ描画の道具。最初の失敗を覚えて、あとの描画を止める。
type pen struct {
	pdf    *gopdf.GoPdf
	err    error
	k      float64 // 縮尺（1 が基準）
	bold   bool
	size   float64 // いまの文字の大きさ（pt）
	widths map[widthKey]float64
}

func (p *pen) fail(err error) {
	if p.err == nil && err != nil {
		p.err = err
	}
}

// mm は、pt を mm にする。
func mm(pt float64) float64 { return pt * 25.4 / 72 }

func (p *pen) font(bold bool, pt float64) {
	p.bold, p.size = bold, pt*p.k
	family := familyRegular
	if bold {
		family = familyBold
	}
	p.fail(p.pdf.SetFont(family, "", p.size))
}

// width は、いまの文字の大きさでの文字列の幅（mm）。1 文字ずつ測って足す（字間の調整はしない）。
func (p *pen) width(s string) float64 {
	var sum float64
	for _, r := range s {
		key := widthKey{p.bold, p.size, r}
		w, ok := p.widths[key]
		if !ok {
			var err error
			w, err = p.pdf.MeasureTextWidth(string(r))
			p.fail(err)
			p.widths[key] = w
		}
		sum += w
	}
	return sum
}

// wrap は、幅 w（mm）に収まるように行に分ける。英数字の連なりは途中で切らず、日本語は 1 文字ごとに切れる。行頭に来てはいけない文字（閉じかっこ・句読点）は前の行に残す。
func (p *pen) wrap(s string, w float64) []string {
	if s == "" {
		return []string{""}
	}
	var tokens []string
	var word []rune
	flush := func() {
		if len(word) > 0 {
			tokens = append(tokens, string(word))
			word = word[:0]
		}
	}
	for _, r := range s {
		switch {
		case r == ' ':
			flush()
			tokens = append(tokens, " ")
		case r < 0x80 || strings.ContainsRune("²³·−±", r):
			word = append(word, r)
		default:
			flush()
			tokens = append(tokens, string(r))
		}
	}
	flush()
	var lines []string
	var line string
	var lineW float64
	for _, token := range tokens {
		tokenW := p.width(token)
		if token == " " && line == "" {
			continue
		}
		if lineW+tokenW > w && line != "" && token != " " && !noLineStart(token) {
			lines = append(lines, strings.TrimRight(line, " "))
			line, lineW = "", 0
		}
		line += token
		lineW += tokenW
	}
	if line != "" {
		lines = append(lines, strings.TrimRight(line, " "))
	}
	// 最後の行が日本語 1 文字だけ（「…セメン」「ト」）にならないよう、前の行の最後の 1 文字を下ろす
	if n := len(lines); n >= 2 {
		last, prev := []rune(lines[n-1]), []rune(lines[n-2])
		if len(last) == 1 && last[0] >= 0x80 && len(prev) >= 3 && prev[len(prev)-1] >= 0x80 {
			lines[n-2] = string(prev[:len(prev)-1])
			lines[n-1] = string(prev[len(prev)-1]) + lines[n-1]
		}
	}
	return lines
}

func noLineStart(token string) bool {
	r := []rune(token)
	return len(r) == 1 && strings.ContainsRune("、。，．）」』】〕％%:：;；!！?？ー", r[0])
}

func (p *pen) color(c rgb) { p.pdf.SetTextColor(c.r, c.g, c.b) }

// text は、baseline の位置に文字を置く。align は left・right・center（x は、それぞれ左端・右端・中央）。
func (p *pen) text(s string, x, baseline float64, c rgb, align string) {
	if s == "" || p.err != nil {
		return
	}
	switch align {
	case "right":
		x -= p.width(s)
	case "center":
		x -= p.width(s) / 2
	}
	p.color(c)
	p.pdf.SetXY(x, baseline)
	p.fail(p.pdf.Text(s))
}

func (p *pen) stroke(c rgb, lw float64) {
	p.pdf.SetStrokeColor(c.r, c.g, c.b)
	p.pdf.SetLineWidth(lw * p.k)
}

func (p *pen) fill(c rgb) { p.pdf.SetFillColor(c.r, c.g, c.b) }

// box は、長方形。fill・line のどちらかが nil なら、その分は描かない。
func (p *pen) box(x, y, w, h float64, fill, line *rgb, lw float64) {
	if p.err != nil || (fill == nil && line == nil) {
		return
	}
	style := ""
	if fill != nil {
		p.fill(*fill)
		style += "F"
	}
	if line != nil {
		p.stroke(*line, lw)
		style += "D"
	}
	p.pdf.RectFromUpperLeftWithStyle(x, y, w, h, style)
}

func (p *pen) rule(x1, y1, x2, y2 float64, c rgb, lw float64) {
	if p.err != nil {
		return
	}
	p.stroke(c, lw)
	p.pdf.Line(x1, y1, x2, y2)
}

func (p *pen) polygon(points []gopdf.Point, fill, line *rgb, lw float64) {
	if p.err != nil || len(points) < 3 || (fill == nil && line == nil) {
		return
	}
	style := ""
	if fill != nil {
		p.fill(*fill)
		style += "F"
	}
	if line != nil {
		p.stroke(*line, lw)
		style += "D"
	}
	p.pdf.Polygon(points, style)
}

func (p *pen) polyline(points []gopdf.Point, c rgb, lw float64) {
	for i := 1; i < len(points); i++ {
		p.rule(points[i-1].X, points[i-1].Y, points[i].X, points[i].Y, c, lw)
	}
}

// dot は、円（多角形で近似する）。
func (p *pen) dot(cx, cy, r float64, fill, line *rgb, lw float64) {
	points := make([]gopdf.Point, 0, 24)
	for i := 0; i < 24; i++ {
		a := 2 * math.Pi * float64(i) / 24
		points = append(points, gopdf.Point{X: cx + r*math.Cos(a), Y: cy + r*math.Sin(a)})
	}
	p.polygon(points, fill, line, lw)
}

/* ---------- 表（罫線で囲んだマスの並び） ---------- */

type gcell struct {
	t, sub string
	bold   bool
	fill   *rgb
	right  bool
	span   int
	mark   bool // ✓ ✕ は、文字でなく線で描く（フォントにない字を避ける）
	color  rgb
}

const (
	bodyPt = 8.5
	subPt  = 6.8
)

func (p *pen) padX() float64 { return 1.8 * p.k }
func (p *pen) padY() float64 { return 1.0 * p.k }

// lineH は、いまの文字の大きさでの 1 行の高さ（mm）。
func (p *pen) lineH() float64 { return mm(p.size) * 1.42 }

// baseline は、高さ h の行（上端 top）の中央に文字を置くときの基準線。
func (p *pen) baseline(top, h float64) float64 { return top + h/2 + mm(p.size)*0.33 }

// grid は、マスの並びを (x, y) から描き、高さ（mm）を返す。widths は列の幅。
func (p *pen) grid(x, y float64, widths []float64, rows [][]gcell) float64 {
	top := y
	for _, row := range rows {
		// 行の高さ: 各マスの行数から
		heights := make([]float64, len(row))
		type laid struct{ lines, subs []string }
		layouts := make([]laid, len(row))
		col := 0
		var rowH float64
		for i, c := range row {
			span := max(c.span, 1)
			w := spanWidth(widths, col, span)
			inner := w - 2*p.padX()
			p.font(c.bold, bodyPt)
			lh := p.lineH()
			var l laid
			if c.mark {
				l.lines = []string{""}
			} else {
				l.lines = p.wrap(c.t, inner)
			}
			h := float64(len(l.lines)) * lh
			if c.sub != "" {
				p.font(false, subPt)
				l.subs = p.wrap(c.sub, inner)
				h += float64(len(l.subs)) * p.lineH() * 0.95
			}
			layouts[i], heights[i] = l, h
			rowH = math.Max(rowH, h)
			col += span
		}
		rowH += 2 * p.padY()
		col = 0
		cx := x
		for i, c := range row {
			span := max(c.span, 1)
			w := spanWidth(widths, col, span)
			fill := c.fill
			if fill == nil {
				fill = &colWhite
			}
			p.box(cx, y, w, rowH, fill, &colRule, 0.2)
			l := layouts[i]
			ty := y + (rowH-heights[i])/2
			p.font(c.bold, bodyPt)
			lh := p.lineH()
			textColor := c.color
			if textColor == (rgb{}) {
				textColor = colText
			}
			for _, line := range l.lines {
				at := cx + p.padX()
				align := "left"
				if c.right {
					at, align = cx+w-p.padX(), "right"
				}
				if c.mark {
					p.check(cx+p.padX(), y+rowH/2, c.t, textColor)
				} else {
					p.text(line, at, p.baseline(ty, lh), textColor, align)
				}
				ty += lh
			}
			if len(l.subs) > 0 {
				p.font(false, subPt)
				slh := p.lineH() * 0.95
				for _, line := range l.subs {
					at, align := cx+p.padX(), "left"
					if c.right {
						at, align = cx+w-p.padX(), "right"
					}
					p.text(line, at, p.baseline(ty, slh), colMuted, align)
					ty += slh
				}
			}
			cx += w
			col += span
		}
		y += rowH
	}
	return y - top
}

// check は、判定の印（✓ と ✕）を線で描く。cx は左端、cy は中央。
func (p *pen) check(x, cy float64, mark string, c rgb) {
	s := 1.3 * p.k
	switch mark {
	case "✓":
		p.polyline([]gopdf.Point{{X: x, Y: cy + 0.1*s}, {X: x + 0.9*s, Y: cy + 1.1*s}, {X: x + 2.6*s, Y: cy - 1.2*s}}, colOK, 0.45)
	case "✕":
		p.polyline([]gopdf.Point{{X: x, Y: cy - s}, {X: x + 2*s, Y: cy + s}}, colNG, 0.45)
		p.polyline([]gopdf.Point{{X: x + 2*s, Y: cy - s}, {X: x, Y: cy + s}}, colNG, 0.45)
	}
}

// columnWidths は、表の列の幅。文字の幅に合わせ、余りは名前の列（なければ最初の列）に足し、足りないときは名前の列から縮める。
func (p *pen) columnWidths(t Table, total float64) []float64 {
	n := len(t.Columns)
	natural := make([]float64, n)
	for i, c := range t.Columns {
		p.font(true, bodyPt)
		w := p.width(c.Label)
		p.font(false, bodyPt)
		for _, row := range t.Rows {
			if i < len(row) {
				w = math.Max(w, p.width(row[i].T))
			}
		}
		natural[i] = w + 2*p.padX() + 0.6
	}
	return fitWidths(natural, flexible(t.Columns), total)
}

func flexible(columns []Column) []bool {
	flex := make([]bool, len(columns))
	found := false
	for i, c := range columns {
		if c.Align == "name" {
			flex[i], found = true, true
		}
	}
	if !found {
		for i, c := range columns {
			if c.Align != "num" {
				flex[i], found = true, true
				break
			}
		}
	}
	if !found && len(flex) > 0 {
		flex[0] = true
	}
	return flex
}

// fitWidths は、自然な幅を、合計 total に合わせる。
func fitWidths(natural []float64, flex []bool, total float64) []float64 {
	out := append([]float64(nil), natural...)
	var sum, flexSum float64
	for i, w := range out {
		sum += w
		if flex[i] {
			flexSum += w
		}
	}
	switch {
	case sum <= total:
		extra := total - sum
		for i := range out {
			if flex[i] {
				out[i] += extra * natural[i] / flexSum
			}
		}
	default:
		// 足りない分を、縮められる列（最低 16mm）から削る。それでも足りなければ、全体を縮める
		need := sum - total
		room := 0.0
		for i, w := range out {
			if flex[i] {
				room += math.Max(0, w-16)
			}
		}
		if room > 0 {
			cut := math.Min(need, room)
			for i, w := range out {
				if flex[i] {
					out[i] -= cut * math.Max(0, w-16) / room
				}
			}
			need -= cut
		}
		if need > 1e-9 {
			var s float64
			for _, w := range out {
				s += w
			}
			for i := range out {
				out[i] *= total / s
			}
		}
	}
	return out
}

// tableGrid は、見出しの行と本体の行にする。最後の行の最初のマスが「合計」なら、その行は太字。
func tableGrid(t Table) [][]gcell {
	head := make([]gcell, len(t.Columns))
	for i, c := range t.Columns {
		head[i] = gcell{t: c.Label, bold: true, fill: &colHead, right: c.Align == "num"}
	}
	rows := [][]gcell{head}
	for _, row := range t.Rows {
		cells := make([]gcell, len(t.Columns))
		total := len(row) > 0 && row[0].T == "合計"
		for i := range t.Columns {
			var c Cell
			if i < len(row) {
				c = row[i]
			}
			g := gcell{t: c.T, sub: c.Sub, right: t.Columns[i].Align == "num", bold: total}
			if c.T == "✓" || c.T == "✕" {
				g.mark = true
			}
			cells[i] = g
		}
		rows = append(rows, cells)
	}
	return rows
}

func factsGrid(facts []Pair) [][]gcell {
	rows := make([][]gcell, 0, len(facts))
	for _, f := range facts {
		rows = append(rows, []gcell{{t: f.Term, fill: &colHead, color: colBody}, {t: f.Text}})
	}
	return rows
}

/* ---------- 部品 ---------- */

// heading は、見出し（太字）。高さを返す。
func (p *pen) heading(s string, x, y float64) float64 {
	p.font(true, 9.5)
	h := 5.0 * p.k
	p.text(s, x, p.baseline(y, h), colText, "left")
	return h
}

// note は、小さな注（折り返す）。高さを返す。
func (p *pen) note(s string, x, y, w float64) float64 {
	if s == "" {
		return 0
	}
	p.font(false, subPt)
	lh := p.lineH() * 1.05
	lines := p.wrap(s, w)
	for i, line := range lines {
		p.text(line, x, p.baseline(y+float64(i)*lh, lh), colMuted, "left")
	}
	return float64(len(lines)) * lh
}

func (p *pen) section(s Section, x, y, w float64) float64 {
	top := y
	if s.Title != "" {
		y += p.heading(s.Title, x, y)
	}
	if len(s.Facts) > 0 {
		widths := p.factWidths(s.Facts, w)
		y += p.grid(x, y, widths, factsGrid(s.Facts)) + 1.8*p.k
	}
	if len(s.Table.Columns) > 0 {
		y += p.grid(x, y, p.columnWidths(s.Table, w), tableGrid(s.Table))
	}
	if s.Note != "" {
		y += 1.6 * p.k
		y += p.note(s.Note, x, y, w)
	}
	return y - top
}

func (p *pen) factWidths(facts []Pair, w float64) []float64 {
	p.font(false, bodyPt)
	var term, text float64
	for _, f := range facts {
		term = math.Max(term, p.width(f.Term))
		text = math.Max(text, p.width(f.Text))
	}
	term += 2*p.padX() + 0.6
	text += 2*p.padX() + 0.6
	return fitWidths([]float64{term, text}, []bool{true, false}, w)
}

// donut は、質量の内訳（輪と凡例）。
func (p *pen) donut(d Donut, x, y, w float64) float64 {
	top := y
	y += p.heading(d.Title, x, y) + 1.5*p.k
	var sum float64
	for _, s := range d.Slices {
		sum += math.Max(s.Share, 0)
	}
	outer := 16.0 * p.k
	inner := outer * 0.63
	cx, cy := x+w/2, y+outer
	if sum > 0 {
		angle := -math.Pi / 2
		for i, s := range d.Slices {
			if s.Share < 0.2 {
				continue
			}
			sweep := 2 * math.Pi * s.Share / sum
			color := donutColors[i%len(donutColors)]
			steps := max(2, int(math.Ceil(sweep/(math.Pi/90))))
			points := make([]gopdf.Point, 0, 2*steps+2)
			for j := 0; j <= steps; j++ {
				a := angle + sweep*float64(j)/float64(steps)
				points = append(points, gopdf.Point{X: cx + outer*math.Cos(a), Y: cy + outer*math.Sin(a)})
			}
			for j := steps; j >= 0; j-- {
				a := angle + sweep*float64(j)/float64(steps)
				points = append(points, gopdf.Point{X: cx + inner*math.Cos(a), Y: cy + inner*math.Sin(a)})
			}
			p.polygon(points, &color, &colWhite, 0.25)
			angle += sweep
		}
	}
	// 中央の文字（「合計 748 kg」を 2 行に）
	if d.Total != "" {
		head, tail, _ := strings.Cut(d.Total, " ")
		p.font(false, 6.8)
		p.text(head, cx, cy-mm(p.size)*0.2, colMuted, "center")
		p.font(true, 8)
		p.text(tail, cx, cy+mm(p.size)*1.05, colText, "center")
	}
	y += 2*outer + 3.5*p.k
	// 凡例（色・名前・割合）
	for i, s := range d.Slices {
		color := donutColors[i%len(donutColors)]
		p.font(false, bodyPt)
		share := p.width(s.Text)
		lines := p.wrap(s.Name, w-5-share-2)
		lh := p.lineH()
		rowH := float64(len(lines)) * lh
		p.box(x, y+(lh-2.4*p.k)/2, 2.4*p.k, 2.4*p.k, &color, nil, 0)
		for j, line := range lines {
			p.text(line, x+4.6*p.k, p.baseline(y+float64(j)*lh, lh), colText, "left")
		}
		p.text(s.Text, x+w, p.baseline(y, lh), colBody, "right")
		y += rowH + 0.6*p.k
	}
	return y - top
}

// niceStep は、最大値 max を 4 つほどに区切る、きりのよい間隔。
func niceStep(max float64) float64 {
	if max <= 0 {
		return 1
	}
	raw := max / 4
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	n := raw / mag
	switch {
	case n <= 1:
		return mag
	case n <= 2:
		return 2 * mag
	case n <= 2.5:
		return 2.5 * mag
	case n <= 5:
		return 5 * mag
	}
	return 10 * mag
}

func plainNumber(v float64) string {
	return strconv.FormatFloat(math.Round(v*1e6)/1e6, 'f', -1, 64)
}

// strength は、強度の伸び方の図（帯・曲線・配合の点・目標）と、凡例・注。
func (p *pen) strength(s Strength, x, y, w float64) float64 {
	top := y
	y += p.heading(s.Title, x, y)
	if len(s.Days) == 0 || len(s.Known) == 0 {
		return y - top + p.note(s.Note, x, y, w)
	}
	at := func(age int) (Day, bool) {
		for _, d := range s.Days {
			if d.Age == age {
				return d, true
			}
		}
		return Day{}, false
	}
	last, ok := at(28)
	if !ok {
		last = s.Days[len(s.Days)-1]
	}
	maxV := last.Upper
	for _, k := range s.Known {
		maxV = math.Max(maxV, k.V)
	}
	if s.Limit != nil {
		maxV = math.Max(maxV, *s.Limit)
	}
	step := niceStep(maxV)
	yMax := math.Ceil(maxV/step-1e-9) * step

	// 目盛りの文字と軸の題の分の余白を取った、描く範囲
	chartH := 48.0 * p.k
	left, right, upTop, bottom := 9.5*p.k, 2.0*p.k, 4.6*p.k, 8.0*p.k
	px, py := x+left, y+upTop
	pw, ph := w-left-right, chartH-upTop-bottom
	sx := func(age float64) float64 { return px + pw*age/28 }
	sy := func(v float64) float64 { return py + ph*(1-v/yMax) }

	p.font(false, 6.5)
	p.text("圧縮強度（N/mm²）", x, y+mm(p.size)*0.95, colMuted, "left")
	for v := 0.0; v <= yMax+step/2; v += step {
		p.rule(px, sy(v), px+pw, sy(v), colGrid, 0.15)
		p.text(plainNumber(v), px-1.4*p.k, sy(v)+mm(p.size)*0.33, colMuted, "right")
	}
	p.axes(px, py, pw, ph)
	for _, t := range []int{1, 3, 7, 14, 21, 28} {
		p.rule(sx(float64(t)), py+ph, sx(float64(t)), py+ph+0.9*p.k, colAxis, 0.25)
		p.text(strconv.Itoa(t), sx(float64(t)), py+ph+mm(p.size)*1.55+0.6, colMuted, "center")
	}
	p.text("材齢（日）", px+pw/2, y+chartH-0.4*p.k, colMuted, "center")

	// 帯（曲線の幅）と曲線。材齢 0 日は強度 0 から
	var upper, lower, curve []gopdf.Point
	upper = append(upper, gopdf.Point{X: sx(0), Y: sy(0)})
	lower = append(lower, gopdf.Point{X: sx(0), Y: sy(0)})
	curve = append(curve, gopdf.Point{X: sx(0), Y: sy(0)})
	for _, d := range s.Days {
		upper = append(upper, gopdf.Point{X: sx(float64(d.Age)), Y: sy(d.Upper)})
		lower = append(lower, gopdf.Point{X: sx(float64(d.Age)), Y: sy(d.Lower)})
		curve = append(curve, gopdf.Point{X: sx(float64(d.Age)), Y: sy(d.Curve)})
	}
	band := append([]gopdf.Point(nil), upper...)
	for i := len(lower) - 1; i >= 0; i-- {
		band = append(band, lower[i])
	}
	p.polygon(band, &colBand, nil, 0)
	p.polyline(curve, colLine, 0.5)

	if s.Limit != nil {
		p.goalRule(sx(0), sx(28), sy(*s.Limit), 1.2, 0.9)
		p.font(false, 6.5)
		p.text("目標 "+plainNumber(*s.Limit)+" 以上", sx(0)+1.2*p.k, sy(*s.Limit)-0.9*p.k, colGoal, "left")
	}
	for _, k := range s.Known {
		p.dot(sx(float64(k.Age)), sy(k.V), 1.1*p.k, &colLine, &colWhite, 0.3)
		p.font(true, 7)
		p.text(k.Text, sx(float64(k.Age))-1.8*p.k, sy(k.V)-1.5*p.k, colText, "right")
	}
	y += chartH + 1.5*p.k

	// 凡例
	p.font(false, 6.8)
	key := p.legend(x, y)
	key("配合の値", func(x, cy float64) { p.dot(x+1.5*p.k, cy, 1.1*p.k, &colLine, &colWhite, 0.3) })
	key("曲線", func(x, cy float64) { p.rule(x, cy, x+3.4*p.k, cy, colLine, 0.5) })
	key(fmt.Sprintf("曲線の ±%d%%", int(math.Round(s.Band*100))), func(x, cy float64) { p.box(x, cy-1.2*p.k, 3.4*p.k, 2.4*p.k, &colBand, nil, 0) })
	if s.Limit != nil {
		key("目標", func(x, cy float64) { p.goalRule(x, x+3.4*p.k, cy, 0.9, 0.7) })
	}
	y += 4.2 * p.k
	y += p.note(s.Note, x, y, w)
	return y - top
}

// rangeStep は、幅 gap を 4〜5 区間に分ける、きりのよい間隔（1・2・2.5・5 の 10 のべき乗倍）。
func rangeStep(gap float64) float64 {
	raw := gap / 5
	mag := math.Pow(10, math.Floor(math.Log10(raw)))
	for _, n := range []float64{1, 2, 2.5, 5, 10} {
		if n*mag >= raw-1e-12 {
			return n * mag
		}
	}
	return 10 * mag
}

// niceRange は、lo〜hi を含む、きりのよい目盛りの範囲と間隔（上下に少し余白を足す。下は 0 を下回らない）。
func niceRange(lo, hi float64) (low, high, step float64) {
	gap := hi - lo
	if gap <= 0 {
		gap = math.Abs(hi) * 0.2
		if gap == 0 {
			gap = 1
		}
		lo -= gap / 2
		hi += gap / 2
	}
	lo = math.Max(0, lo-gap*0.12)
	hi += gap * 0.12
	step = rangeStep(hi - lo)
	return math.Floor(lo/step+1e-9) * step, math.Ceil(hi/step-1e-9) * step, step
}

// extent は、文字や点が占める範囲。ラベルが重ならないようにするための印。
type extent struct{ x0, y0, x1, y1 float64 }

func (a extent) overlaps(b extent) bool {
	return a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1
}

// scatter は、熱伝導率の図（配合ごとの点と、目標の線）と、凡例・注。選んだ配合は大きく濃い点で、名前を太字にする。
func (p *pen) scatter(s Scatter, x, y, w float64) float64 {
	top := y
	y += p.heading(s.Title, x, y)
	if len(s.Points) == 0 {
		return y - top + p.note(s.Note, x, y, w)
	}
	loX, hiX := s.Points[0].X, s.Points[0].X
	loY, hiY := s.Points[0].Y, s.Points[0].Y
	for _, d := range s.Points {
		loX, hiX = math.Min(loX, d.X), math.Max(hiX, d.X)
		loY, hiY = math.Min(loY, d.Y), math.Max(hiY, d.Y)
	}
	if s.Limit != nil {
		loY, hiY = math.Min(loY, *s.Limit), math.Max(hiY, *s.Limit)
	}
	xMin, xMax, xStep := niceRange(loX, hiX)
	yMin, yMax, yStep := niceRange(loY, hiY)

	chartH := 48.0 * p.k
	left, right, upTop, bottom := 11.5*p.k, 3.0*p.k, 4.6*p.k, 8.0*p.k
	px, py := x+left, y+upTop
	pw, ph := w-left-right, chartH-upTop-bottom
	sx := func(v float64) float64 { return px + pw*(v-xMin)/(xMax-xMin) }
	sy := func(v float64) float64 { return py + ph*(1-(v-yMin)/(yMax-yMin)) }

	p.font(false, 6.5)
	p.text(s.YTitle, x, y+mm(p.size)*0.95, colMuted, "left")
	for i := 0; yMin+float64(i)*yStep <= yMax+yStep/2; i++ {
		v := yMin + float64(i)*yStep
		p.rule(px, sy(v), px+pw, sy(v), colGrid, 0.15)
		p.text(plainNumber(v), px-1.4*p.k, sy(v)+mm(p.size)*0.33, colMuted, "right")
	}
	p.axes(px, py, pw, ph)
	for i := 0; xMin+float64(i)*xStep <= xMax+xStep/2; i++ {
		v := xMin + float64(i)*xStep
		p.rule(sx(v), py+ph, sx(v), py+ph+0.9*p.k, colAxis, 0.25)
		p.text(plainNumber(v), sx(v), py+ph+mm(p.size)*1.55+0.6, colMuted, "center")
	}
	p.text(s.XTitle, px+pw/2, y+chartH-0.4*p.k, colMuted, "center")

	// 目標の線（以下）
	if s.Limit != nil {
		p.goalRule(px, px+pw, sy(*s.Limit), 1.2, 0.9)
		p.font(false, 6.5)
		p.text("目標 "+plainNumber(*s.Limit)+" 以下", px+pw-0.6*p.k, sy(*s.Limit)-0.9*p.k, colGoal, "right")
	}

	// 点。ラベルは、点と先に置いたラベルに重ならない位置（右・左・上・下の順）に置く
	radius := func(d Dot) float64 {
		if d.Selected {
			return 1.7 * p.k
		}
		return 1.1 * p.k
	}
	taken := []extent{}
	if s.Limit != nil {
		taken = append(taken, extent{px, sy(*s.Limit) - 3.2*p.k, px + pw, sy(*s.Limit)})
	}
	for _, d := range s.Points {
		r := radius(d)
		taken = append(taken, extent{sx(d.X) - r, sy(d.Y) - r, sx(d.X) + r, sy(d.Y) + r})
	}
	order := make([]int, 0, len(s.Points))
	for i, d := range s.Points {
		if d.Selected {
			order = append(order, i)
		}
	}
	for i, d := range s.Points {
		if !d.Selected {
			order = append(order, i)
		}
	}
	for _, i := range order {
		d := s.Points[i]
		cx, cy, r := sx(d.X), sy(d.Y), radius(d)
		p.font(d.Selected, 6.8)
		tw, th := p.width(d.Name), mm(p.size)*1.15
		gap := 0.9 * p.k
		type spot struct {
			box   extent
			align string
			at    float64
		}
		dx, dy := r+gap, r+gap
		around := func(x0, y0 float64, align string, at float64) spot {
			return spot{extent{x0, y0, x0 + tw, y0 + th}, align, at}
		}
		spots := []spot{
			around(cx+dx, cy-th/2, "left", cx+dx),
			around(cx-dx-tw, cy-th/2, "right", cx-dx),
			around(cx-tw/2, cy-dy-th, "center", cx),
			around(cx-tw/2, cy+dy, "center", cx),
			around(cx+dx*0.7, cy-dy*0.7-th, "left", cx+dx*0.7),
			around(cx-dx*0.7-tw, cy-dy*0.7-th, "right", cx-dx*0.7),
			around(cx+dx*0.7, cy+dy*0.7, "left", cx+dx*0.7),
			around(cx-dx*0.7-tw, cy+dy*0.7, "right", cx-dx*0.7),
		}
		chosen, fewest := spots[0], len(taken)+1
		for _, sp := range spots {
			if sp.box.x0 < px || sp.box.x1 > px+pw+right || sp.box.y0 < py-1 || sp.box.y1 > py+ph {
				continue
			}
			hits := 0
			for _, t := range taken {
				if sp.box.overlaps(t) {
					hits++
				}
			}
			if hits < fewest {
				chosen, fewest = sp, hits
			}
			if hits == 0 {
				break
			}
		}
		taken = append(taken, chosen.box)
		p.text(d.Name, chosen.at, chosen.box.y0+th/2+mm(p.size)*0.33, colText, chosen.align)
	}
	for _, d := range s.Points {
		if !d.Selected {
			p.dot(sx(d.X), sy(d.Y), radius(d), &colAxis, &colWhite, 0.3)
		}
	}
	for _, d := range s.Points {
		if d.Selected {
			p.dot(sx(d.X), sy(d.Y), radius(d), &colLine, &colWhite, 0.4)
		}
	}
	y += chartH + 1.5*p.k

	// 凡例
	p.font(false, 6.8)
	key := p.legend(x, y)
	key("登録の配合", func(x, cy float64) { p.dot(x+1.5*p.k, cy, 1.1*p.k, &colAxis, &colWhite, 0.3) })
	key("この配合", func(x, cy float64) { p.dot(x+1.5*p.k, cy, 1.7*p.k, &colLine, &colWhite, 0.4) })
	if s.Limit != nil {
		key("目標", func(x, cy float64) { p.goalRule(x, x+3.4*p.k, cy, 0.9, 0.7) })
	}
	y += 4.2 * p.k
	y += p.note(s.Note, x, y, w)
	return y - top
}

/* ---------- 図の共通の部品 ---------- */

// axes は、縦と横の軸の線。
func (p *pen) axes(px, py, pw, ph float64) {
	p.rule(px, py, px, py+ph, colAxis, 0.25)
	p.rule(px, py+ph, px+pw, py+ph, colAxis, 0.25)
}

// goalRule は、目標の横の破線。
func (p *pen) goalRule(x0, x1, y, dash, gap float64) {
	p.pdf.SetCustomLineType([]float64{dash, gap}, 0)
	p.rule(x0, y, x1, y, colGoal, 0.35)
	p.pdf.SetLineType("solid")
}

// legend は、凡例の項目を左から順に置く関数を返す。draw は、項目の印を描く。
func (p *pen) legend(x, y float64) func(label string, draw func(x, cy float64)) {
	return func(label string, draw func(x, cy float64)) {
		draw(x, y+1.6*p.k)
		p.text(label, x+4.6*p.k, p.baseline(y, 3.2*p.k), colBody, "left")
		x += 4.6*p.k + p.width(label) + 3.5*p.k
	}
}

/* ---------- 紙 1 枚 ---------- */

// draw は、縮尺 scale で 1 枚に描く。下端の位置（mm）と、収める限界を返す。
func draw(doc Doc, fonts *gopdf.FontContainer, scale float64) (pdf *gopdf.GoPdf, bottom, limit float64, err error) {
	pdf = &gopdf.GoPdf{}
	// ページの大きさは、単位（mm）で渡す（A3 横: 420 × 297 mm）。定義済みの PageSizeA4 などは pt で、mm の単位には使えない
	pdf.Start(gopdf.Config{Unit: gopdf.UnitMM, PageSize: gopdf.Rect{W: pageW, H: pageH}})
	if err = pdf.AddTTFFontFromFontContainer(familyRegular, fonts); err != nil {
		return nil, 0, 0, fmt.Errorf("フォントを読めません: %w", err)
	}
	if err = pdf.AddTTFFontFromFontContainer(familyBold, fonts); err != nil {
		return nil, 0, 0, fmt.Errorf("フォントを読めません: %w", err)
	}
	pdf.SetInfo(gopdf.PdfInfo{Title: doc.Title, Author: "MixSim", Creator: "MixSim", Producer: "MixSim", CreationDate: doc.Created})
	pdf.AddPage()
	p := &pen{pdf: pdf, k: scale, widths: map[widthKey]float64{}}

	frameX, frameY, frameW, frameH := margin, margin, pageW-2*margin, pageH-2*margin
	p.box(frameX, frameY, frameW, frameH, nil, &colRuleStrong, 0.3)
	x := frameX + padding
	w := frameW - 2*padding
	y := frameY + padding
	// 下端の行（注記とアプリ名）の高さ
	footH := 6.0
	limit = frameY + frameH - padding - footH - 2

	// 題と、太い下線
	p.font(true, 15)
	titleH := 8.0 * p.k
	p.text(doc.Title, x, p.baseline(y, titleH), colText, "left")
	y += titleH + 1.0*p.k
	p.rule(x, y, x+w, y, colBlack, 0.5)
	y += 3.5 * p.k

	// 情報欄: 項目名・値を 3 組ずつ。最後の行が足りないときは、最後の値を横いっぱいに広げる
	const pairs = 3
	p.font(true, bodyPt)
	var label float64
	for _, it := range doc.Info {
		label = math.Max(label, p.width(it.Term))
	}
	label += 2*p.padX() + 0.6
	value := (w - pairs*label) / pairs
	widths := make([]float64, 0, 2*pairs)
	for i := 0; i < pairs; i++ {
		widths = append(widths, label, value)
	}
	var rows [][]gcell
	for i := 0; i < len(doc.Info); i += pairs {
		var row []gcell
		last := min(pairs, len(doc.Info)-i)
		for j := 0; j < last; j++ {
			it := doc.Info[i+j]
			cell := gcell{t: it.Text}
			if j == last-1 && last < pairs {
				cell.span = 1 + 2*(pairs-last)
			}
			row = append(row, gcell{t: it.Term, bold: true, fill: &colHead, color: colBody}, cell)
		}
		rows = append(rows, row)
	}
	y += p.grid(x, y, widths, rows) + 5*p.k

	// 本体: 3 列。列の高さのいちばん高いところが、本体の下端
	// 左の列（使う材料の表）は、材料名が縦に割れないよう、少し広くとる
	share := [columns]float64{0.44, 0.28, 0.28}
	inner := w - (columns-1)*gutter
	colW := func(i int) float64 { return inner * share[i] }
	colX := func(i int) float64 {
		cx := x
		for j := 0; j < i; j++ {
			cx += colW(j) + gutter
		}
		return cx
	}
	gap := 5 * p.k
	// 左: 買う量と金額・物性と目標（結果）／中: 1 m³ の配合と質量の内訳（配合）／右: 断熱性と強度の図（図）
	left := p.section(doc.Weigh, colX(0), y, colW(0))
	left += gap + p.section(doc.Props, colX(0), y+left+gap, colW(0))
	middle := p.section(doc.Recipe, colX(1), y, colW(1))
	middle += gap + p.donut(doc.Donut, colX(1), y+middle+gap, colW(1))
	var right float64
	if len(doc.Conductivity.Points) > 0 {
		right = p.scatter(doc.Conductivity, colX(2), y, colW(2)) + gap
	}
	right += p.strength(doc.Strength, colX(2), y+right, colW(2))
	y += math.Max(left, math.Max(middle, right))
	bottom = y

	// 下端の行: 値が架空である注記と、アプリ名
	footY := frameY + frameH - padding - footH
	p.rule(x, footY, x+w, footY, colRule, 0.2)
	p.font(true, 8)
	brand := p.width(doc.Brand)
	p.text(doc.Brand, x+w, p.baseline(footY, footH), colMuted, "right")
	p.font(false, 7)
	for i, line := range p.wrap(doc.Note, w-brand-4) {
		p.text(line, x, p.baseline(footY+float64(i)*3.4, footH), colMuted, "left")
	}

	if p.err != nil {
		return nil, 0, 0, p.err
	}
	return pdf, bottom, limit, nil
}

// spanWidth は、表の col 列目から span 列ぶんの幅。
func spanWidth(widths []float64, col, span int) float64 {
	w := 0.0
	for _, width := range widths[min(col, len(widths)):min(col+span, len(widths))] {
		w += width
	}
	return w
}
