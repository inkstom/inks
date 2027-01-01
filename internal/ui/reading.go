package ui

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"github.com/yuin/goldmark/v2"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	gmtext "github.com/yuin/goldmark/v2/text"

	"inks/internal/platform"
	"inks/internal/theme"
)

// Markdown Reading view: the document rendered read-only, in place of the
// editor, toggled with toggle_markdown_preview.

func isMarkdown(d *Doc) bool { return d != nil && strings.EqualFold(d.Lang, "markdown") }

// setReading switches a document between Source and Reading. The model is
// read-only while reading so commands can't edit text that isn't shown.
func (a *App) setReading(d *Doc, on bool) {
	if d.reading == on {
		return
	}
	d.reading = on
	if on {
		d.wasReadOnly, d.M.ReadOnly = d.M.ReadOnly, true
	} else {
		d.M.ReadOnly = d.wasReadOnly
		d.reveal = true
	}
	a.focusEditor = true
	a.win.Invalidate()
}

// ---------------------------------------------------------------------------
// Parsing: goldmark AST → a flat list of blocks.

type mdSpan struct {
	text                       string
	bold, italic, code, strike bool
	link                       string
	embed                      bool // a ![[wikilink]]
}

const (
	mdPara = iota
	mdHeading
	mdCode
	mdRule
	mdTable
	mdImage
)

type mdBlock struct {
	kind   int
	level  int // heading level
	indent int // list nesting
	quote  int // block quote nesting
	bullet string
	spans  []mdSpan
	code   []string
	rows   [][][]mdSpan // table rows of cells; the first is the header
	img    string       // image file (mdImage)
	line   int          // source line the block starts on
}

var mdParser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

func parseMarkdown(src []byte) []mdBlock { return parseMarkdownWith(src, nil, 0) }

// parseMarkdownWith parses with a vault (res, may be nil) for wikilinks
// and embeds; depth counts the notes embedded around this one.
func parseMarkdownWith(src []byte, res *mdResolver, depth int) []mdBlock {
	p := &mdParse{src: src, res: res, depth: depth}
	for i, c := range src {
		if c == '\n' {
			p.starts = append(p.starts, i+1)
		}
	}
	p.walk(mdParser.Parse(gmtext.NewReader(src)), 0, 0)
	return p.blocks
}

type mdParse struct {
	src    []byte
	blocks []mdBlock
	bullet string // marker for the next block (first block of a list item)
	res    *mdResolver
	depth  int
	starts []int // offsets where lines 1… start
	line   int   // source line of the block being parsed
}

func (p *mdParse) add(b mdBlock, indent, quote int) {
	b.indent, b.quote, b.bullet, b.line = indent, quote, p.bullet, p.line
	p.bullet = ""
	p.blocks = append(p.blocks, b)
}

func (p *mdParse) lines(n ast.Node) []string {
	var out []string
	l := n.Lines()
	for i := 0; i < l.Len(); i++ {
		seg := l.At(i)
		out = append(out, strings.TrimRight(string(seg.Value(p.src)), "\r\n"))
	}
	return out
}

func (p *mdParse) walk(n ast.Node, indent, quote int) {
	if n.Type() == ast.TypeBlock && n.Lines().Len() > 0 {
		p.line = sort.SearchInts(p.starts, n.Lines().At(0).Start+1)
	}
	switch n := n.(type) {
	case *ast.Heading:
		spans := p.inline(n, mdSpan{bold: true})
		if p.res != nil {
			spans = wikiSpans(spans)
		}
		p.add(mdBlock{kind: mdHeading, level: n.Level, spans: spans}, indent, quote)
	case *ast.Paragraph, *ast.TextBlock:
		p.para(n, indent, quote)
	case *ast.ThematicBreak:
		p.add(mdBlock{kind: mdRule}, indent, quote)
	case *ast.FencedCodeBlock, *ast.CodeBlock:
		p.add(mdBlock{kind: mdCode, code: p.lines(n)}, indent, quote)
	case *ast.HTMLBlock:
		if ls := p.lines(n); len(ls) > 0 && !strings.HasPrefix(strings.TrimSpace(ls[0]), "<!--") {
			p.add(mdBlock{kind: mdCode, code: ls}, indent, quote)
		}
	case *ast.Blockquote:
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			p.walk(c, indent, quote+1)
		}
	case *ast.List:
		num := n.Start
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			p.bullet = "•"
			if n.IsOrdered() {
				p.bullet = strconv.Itoa(num) + "."
				num++
			}
			if c.FirstChild() == nil {
				p.add(mdBlock{kind: mdPara}, indent+1, quote)
			}
			for cc := c.FirstChild(); cc != nil; cc = cc.NextSibling() {
				p.walk(cc, indent+1, quote)
			}
		}
	case *extast.Table:
		var rows [][][]mdSpan
		for r := n.FirstChild(); r != nil; r = r.NextSibling() {
			var cells [][]mdSpan
			for c := r.FirstChild(); c != nil; c = c.NextSibling() {
				cells = append(cells, p.inline(c, mdSpan{bold: r.Kind() == extast.KindTableHeader}))
			}
			rows = append(rows, cells)
		}
		p.add(mdBlock{kind: mdTable, rows: rows}, indent, quote)
	default:
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			p.walk(c, indent, quote)
		}
	}
}

// plain is the text under n without formatting.
func (p *mdParse) plain(n ast.Node) string {
	var sb strings.Builder
	for _, s := range p.inline(n, mdSpan{}) {
		sb.WriteString(s.text)
	}
	return sb.String()
}

func (p *mdParse) inline(n ast.Node, st mdSpan) []mdSpan {
	var out []mdSpan
	emit := func(s string, st mdSpan) {
		if s != "" {
			st.text = s
			out = append(out, st)
		}
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			s := string(c.Segment.Value(p.src))
			if c.HardLineBreak() {
				s += "\n"
			} else if c.SoftLineBreak() {
				s += " "
			}
			emit(s, st)
		case *ast.String:
			emit(string(c.Value), st)
		case *ast.CodeSpan:
			cs := st
			cs.code = true
			emit(p.plain(c), cs)
		case *ast.Emphasis:
			es := st
			if c.Level >= 2 {
				es.bold = true
			} else {
				es.italic = true
			}
			out = append(out, p.inline(c, es)...)
		case *ast.Link:
			ls := st
			ls.link = string(c.Destination)
			out = append(out, p.inline(c, ls)...)
		case *ast.AutoLink:
			ls := st
			ls.link = string(c.URL(p.src))
			emit(string(c.Label(p.src)), ls)
		case *ast.Image:
			ls := st
			ls.link = string(c.Destination)
			emit("[image: "+p.plain(c)+"]", ls)
		case *ast.RawHTML:
			if s := strings.ToLower(string(c.Segments.Value(p.src))); strings.HasPrefix(s, "<br") {
				emit("\n", st)
			}
		case *extast.Strikethrough:
			ss := st
			ss.strike = true
			out = append(out, p.inline(c, ss)...)
		case *extast.TaskCheckBox:
			emit(map[bool]string{true: "☑ ", false: "☐ "}[c.IsChecked], st)
		default:
			out = append(out, p.inline(c, st)...)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Layout: blocks → positioned text and rectangles, cached per text version
// and width.

type mdItem struct {
	r    image.Rectangle // text box, or the rectangle to fill when text is ""
	text string
	base int // text baseline
	fnt  font.Font
	px   int
	col  color.NRGBA
	link string
	img  *mdImg
}

type mdView struct {
	ver, width, px int
	scheme         *theme.Scheme
	items          []mdItem
	height         int
	marks          [][2]int // each block's source line and y
}

var mdWords = regexp.MustCompile(`\n|\s+|\S+`)

func (a *App) mdLayout(d *Doc, width, px int) *mdView {
	ver := d.M.Buf.Version()
	if v := d.mdView; v != nil && v.ver == ver && v.width == width && v.px == px && v.scheme == a.scheme {
		return v
	}
	s := a.scheme
	v := &mdView{ver: ver, width: width, px: px, scheme: s}
	d.mdView = v
	if d.mdBlocks == nil || d.mdVer != ver {
		d.mdBlocks, d.mdVer = a.parseDoc(d), ver
	}
	ui, mono := a.fonts.UI, a.fonts.Mono
	muted := theme.Mix(s.Fg, s.Bg, 0.35)
	codeBg := theme.Mix(s.Bg, s.Fg, 0.07)
	link := a.chrome.Accent
	pad := px * 2
	colW := min(width-2*pad, px*44)
	left := max(pad, (width-colW)/2)
	indentW, quoteW := px*3/2, px
	y := pad

	styleFont := func(sp mdSpan) font.Font {
		f := ui
		if sp.code {
			f = mono
		}
		if sp.bold {
			f.Weight = font.Bold
		}
		if sp.italic {
			f.Style = font.Italic
		}
		return f
	}
	// flow wraps spans into lines starting at x0, returns the height used.
	flow := func(spans []mdSpan, x0, w, px int, fg color.NRGBA) int {
		lineH := px * 155 / 100
		met := a.fonts.metrics(ui, px)
		top, x := y, x0
		base := func() int { return top + (lineH-(met.Ascent+met.Descent))/2 + met.Ascent }
		for _, sp := range spans {
			f, spx, col := styleFont(sp), px, fg
			if sp.code {
				spx = px * 9 / 10
			}
			if sp.link != "" {
				col = link
				if !a.wikiResolved(d, sp.link) {
					col = muted
				}
			}
			for _, word := range mdWords.FindAllString(sp.text, -1) {
				if word == "\n" {
					top, x = top+lineH, x0
					continue
				}
				space := strings.TrimSpace(word) == ""
				if space {
					if x == x0 {
						continue
					}
					word = " "
				}
				ww := a.fonts.Width(word, f, spx)
				if !space && x > x0 && x+ww > x0+w {
					top, x = top+lineH, x0
				}
				r := image.Rect(x, top, x+ww, top+lineH)
				if sp.code && !space {
					v.items = append(v.items, mdItem{r: image.Rect(x-2, top+lineH/8, x+ww+2, top+lineH*7/8), col: codeBg})
				}
				v.items = append(v.items, mdItem{r: r, text: word, base: base(), fnt: f, px: spx, col: col, link: sp.link})
				if sp.strike && !space {
					v.items = append(v.items, mdItem{r: image.Rect(x, base()-met.Ascent/3, x+ww, base()-met.Ascent/3+max(1, px/14)), col: col})
				}
				if sp.link != "" && !space {
					v.items = append(v.items, mdItem{r: image.Rect(x, base()+2, x+ww, base()+3), col: theme.Alpha(link, 0.5)})
				}
				x += ww
			}
		}
		if x > x0 || top == y {
			top += lineH
		}
		return top - y
	}

	for i, b := range d.mdBlocks {
		x0 := left + b.indent*indentW + b.quote*quoteW
		w := colW - (x0 - left)
		start := y
		fg := s.Fg
		if b.quote > 0 {
			fg = muted
		}
		if b.bullet != "" {
			bw := a.fonts.Width(b.bullet, ui, px)
			met := a.fonts.metrics(ui, px)
			lineH := px * 155 / 100
			v.items = append(v.items, mdItem{r: image.Rect(x0-bw-px/2, y, x0-px/2, y+lineH), text: b.bullet, base: y + (lineH-(met.Ascent+met.Descent))/2 + met.Ascent, fnt: ui, px: px, col: muted})
		}
		gap := px * 3 / 4
		v.marks = append(v.marks, [2]int{b.line, start})
		switch b.kind {
		case mdHeading:
			hpx := px * []int{0, 200, 160, 130, 112, 100, 100}[min(b.level, 6)] / 100
			if i > 0 {
				y += px / 2
			}
			y += flow(b.spans, x0, w, hpx, fg)
			if b.level <= 2 {
				v.items = append(v.items, mdItem{r: image.Rect(x0, y+px/4, x0+w, y+px/4+1), col: s.Guide})
				y += px / 2
			}
		case mdPara:
			y += flow(b.spans, x0, w, px, fg)
			if b.indent > 0 && i+1 < len(d.mdBlocks) && d.mdBlocks[i+1].indent > 0 {
				gap = px / 4 // tight list items
			}
		case mdRule:
			v.items = append(v.items, mdItem{r: image.Rect(x0, y+px/2, x0+w, y+px/2+1), col: s.Guide})
			y += px
		case mdCode:
			cpx := px * 9 / 10
			met := a.fonts.metrics(mono, cpx)
			lineH := cpx * 145 / 100
			h := len(b.code)*lineH + px
			v.items = append(v.items, mdItem{r: image.Rect(x0, y, x0+w, y+h), col: codeBg})
			for j, line := range b.code {
				top := y + px/2 + j*lineH
				// shortcut: long code lines are cut with an ellipsis, not scrolled sideways.
				line = a.fonts.Elide(strings.ReplaceAll(line, "\t", "    "), mono, cpx, w-px)
				v.items = append(v.items, mdItem{r: image.Rect(x0+px/2, top, x0+w, top+lineH), text: line, base: top + (lineH-(met.Ascent+met.Descent))/2 + met.Ascent, fnt: mono, px: cpx, col: fg})
			}
			y += h
		case mdTable:
			y += a.mdTable(v, b.rows, x0, y, w, px, fg)
		case mdImage:
			if im := loadImage(b.img); im.ok {
				iw := min(im.size.X, w)
				ih := im.size.Y * iw / im.size.X
				v.items = append(v.items, mdItem{r: image.Rect(x0, y, x0+iw, y+ih), img: im})
				y += ih
			} else {
				y += flow([]mdSpan{{text: "[image: " + filepath.Base(b.img) + "]"}}, x0, w, px, muted)
			}
		}
		for q := 0; q < b.quote; q++ {
			bx := left + b.indent*indentW + q*quoteW
			v.items = append(v.items, mdItem{r: image.Rect(bx, start, bx+max(2, px/6), y+gap), col: s.Guide})
		}
		y += gap
	}
	v.height = y + pad
	return v
}

// mdTable lays out a table with one line per cell, columns as wide as their
// widest cell (shrunk to fit). It returns the height used.
func (a *App) mdTable(v *mdView, rows [][][]mdSpan, x0, y, w, px int, fg color.NRGBA) int {
	ui := a.fonts.UI
	cellText := func(c []mdSpan) string {
		var sb strings.Builder
		for _, s := range c {
			sb.WriteString(strings.ReplaceAll(s.text, "\n", " "))
		}
		return sb.String()
	}
	cellPad := px / 2
	var widths []int
	for _, r := range rows {
		for j, c := range r {
			f := ui
			if len(c) > 0 && c[0].bold {
				f.Weight = font.Bold
			}
			cw := a.fonts.Width(cellText(c), f, px) + 2*cellPad
			if j >= len(widths) {
				widths = append(widths, 0)
			}
			widths[j] = max(widths[j], cw)
		}
	}
	total := 0
	for _, cw := range widths {
		total += cw
	}
	if total > w && total > 0 {
		for j := range widths {
			widths[j] = widths[j] * w / total
		}
		total = w
	}
	lineH := px * 175 / 100
	met := a.fonts.metrics(ui, px)
	border := v.scheme.Guide
	for i, r := range rows {
		top := y + i*lineH
		if i == 0 {
			v.items = append(v.items, mdItem{r: image.Rect(x0, top, x0+total, top+lineH), col: theme.Mix(v.scheme.Bg, v.scheme.Fg, 0.05)})
		}
		x := x0
		for j, c := range r {
			if j >= len(widths) {
				break
			}
			f := ui
			if len(c) > 0 && c[0].bold {
				f.Weight = font.Bold
			}
			t := a.fonts.Elide(cellText(c), f, px, widths[j]-2*cellPad)
			v.items = append(v.items, mdItem{r: image.Rect(x+cellPad, top, x+widths[j], top+lineH), text: t, base: top + (lineH-(met.Ascent+met.Descent))/2 + met.Ascent, fnt: f, px: px, col: fg})
			x += widths[j]
		}
		v.items = append(v.items, mdItem{r: image.Rect(x0, top+lineH-1, x0+total, top+lineH), col: border})
	}
	h := len(rows) * lineH
	v.items = append(v.items, mdItem{r: image.Rect(x0, y, x0+total, y+1), col: border})
	x := x0
	for _, cw := range append([]int{0}, widths...) {
		x += cw
		v.items = append(v.items, mdItem{r: image.Rect(x, y, x+1, y+h), col: border})
	}
	return h
}

// ---------------------------------------------------------------------------
// Drawing and input.

func (a *App) layoutReading(gtx layout.Context, d *Doc) layout.Dimensions {
	size := gtx.Constraints.Max
	if a.drawGroup == a.focus {
		a.editorRect = image.Rectangle{Max: size}
	}
	px := gtx.Sp(unit.Sp(float32(a.fontSize()) * 1.15))
	v := a.mdLayout(d, size.X, px)
	defer clip.Rect(image.Rectangle{Max: size}).Push(gtx.Ops).Pop()
	fill(gtx.Ops, image.Rectangle{Max: size}, a.scheme.Bg)

	event.Op(gtx.Ops, a.editorTag)
	key.InputHintOp{Tag: a.editorTag, Hint: key.HintAny}.Add(gtx.Ops)
	maxY := float32(max(0, v.height-size.Y))
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: a.editorTag, Kinds: pointer.Press | pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -1 << 30, Max: 1 << 30}})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch e.Kind {
		case pointer.Scroll:
			d.readY += e.Scroll.Y
		case pointer.Press:
			a.pressed = true
			a.popup = nil
			gtx.Execute(key.FocusCmd{Tag: a.editorTag})
			p := e.Position.Round().Add(image.Pt(0, int(d.readY)))
			for _, it := range v.items {
				if it.link != "" && p.In(it.r) {
					a.openLink(d, it.link)
					break
				}
			}
		}
	}
	d.readY = max(0, min(d.readY, maxY))

	top := int(d.readY)
	for _, it := range v.items {
		if it.r.Max.Y < top || it.r.Min.Y > top+size.Y {
			continue
		}
		r := it.r.Sub(image.Pt(0, top))
		if it.img != nil {
			drawImage(gtx.Ops, it.img, r)
			continue
		}
		if it.text == "" {
			fill(gtx.Ops, r, it.col)
			continue
		}
		a.fonts.Draw(gtx.Ops, it.text, r.Min.X, it.base-top, it.col, it.fnt, it.px)
		if it.link != "" {
			area := clip.Rect(r).Push(gtx.Ops)
			pointer.CursorPointer.Add(gtx.Ops)
			area.Pop()
		}
	}
	return layout.Dimensions{Size: size}
}

// readingKey scrolls the Reading view from the keyboard.
func (a *App) readingKey(d *Doc, e key.Event) {
	line := float32(a.fontSize() * 3)
	page := float32(a.editorRect.Dy()) * 0.9
	switch e.Name {
	case key.NameUpArrow:
		d.readY -= line
	case key.NameDownArrow:
		d.readY += line
	case key.NamePageUp:
		d.readY -= page
	case key.NamePageDown, key.NameSpace:
		if e.Modifiers.Contain(key.ModShift) {
			d.readY -= page
		} else {
			d.readY += page
		}
	case key.NameHome:
		d.readY = 0
	case key.NameEnd:
		d.readY = 1 << 30
	}
}

// openLink follows a link: web links in the browser, local files in inks.
func (a *App) openLink(d *Doc, target string) {
	if a.followMdLink(d, target) {
		return
	}
	if strings.HasPrefix(target, "#") {
		return
	}
	if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
		go platform.Open(target)
		return
	}
	p, _, _ := strings.Cut(target, "#")
	if d.Path != "" && !filepath.IsAbs(p) {
		p = filepath.Join(filepath.Dir(d.Path), p)
	}
	if _, err := os.Stat(p); err != nil {
		a.setStatus("No such file: "+target, 0)
		return
	}
	if nd := a.openPath(p); nd != nil && isMarkdown(nd) && d.reading {
		a.setReading(nd, true)
	}
}

// ---------------------------------------------------------------------------
// Toolbar above Markdown files: Source / Reading, then formatting.

var mdButtons = []struct{ label, cmd, tip string }{
	{"B", "markdown_bold", "Bold"},
	{"I", "markdown_italic", "Italic"},
	{"S", "markdown_strikethrough", "Strikethrough"},
	{"H", "markdown_heading", "Heading (cycles # → ## → ### → none)"},
	{"</>", "markdown_code", "Inline code"},
	{"Link", "markdown_link", "Link"},
	{"• List", "markdown_bullet_list", "Bulleted list"},
	{"1. List", "markdown_numbered_list", "Numbered list"},
	{"☐ Task", "markdown_task_list", "Task list"},
	{"❝ Quote", "markdown_quote", "Quote"},
}

func (a *App) layoutMarkdownBar(gtx layout.Context, d *Doc) layout.Dimensions {
	c := a.chrome
	h := gtx.Dp(28)
	w := gtx.Constraints.Max.X
	fill(gtx.Ops, image.Rect(0, 0, w, h), c.TabBar)
	fill(gtx.Ops, image.Rect(0, h-1, w, h), c.Border)
	px := a.uiPx(gtx) - gtx.Dp(1)
	met := a.fonts.metrics(a.fonts.UI, px)
	base := h/2 + met.Ascent/2 - gtx.Dp(1)
	x := gtx.Dp(8)
	tag := 0
	button := func(label string, f font.Font, active bool, tip string) bool {
		tw := a.fonts.Width(label, f, px)
		r := image.Rect(x, gtx.Dp(4), x+tw+gtx.Dp(16), h-gtx.Dp(4))
		click, hover := a.hit(gtx, &d.mdTags[tag], r, tip)
		tag++
		if active {
			fillRound(gtx.Ops, r, gtx.Dp(4), c.Tab)
		} else if hover {
			fillRound(gtx.Ops, r, gtx.Dp(4), c.TabHover)
		}
		fg := c.TabFg
		if active {
			fg = c.TabActiveFg
		}
		a.fonts.Draw(gtx.Ops, label, x+gtx.Dp(8), base, fg, f, px)
		x = r.Max.X + gtx.Dp(2)
		return click
	}
	if button("Source", a.fonts.UI, !d.reading, "Edit the Markdown source") {
		a.setReading(d, false)
	}
	if button("Reading", a.fonts.UI, d.reading, "Read the rendered Markdown ("+a.keymap.KeysFor("toggle_markdown_preview", nil)+")") {
		a.setReading(d, true)
	}
	if !d.reading {
		x += gtx.Dp(8)
		fill(gtx.Ops, image.Rect(x, gtx.Dp(7), x+1, h-gtx.Dp(7)), c.Border)
		x += gtx.Dp(9)
		for _, b := range mdButtons {
			f := a.fonts.UI
			switch b.label {
			case "B":
				f.Weight = font.Bold
			case "I":
				f.Style = font.Italic
			case "</>":
				f = a.fonts.Mono
			}
			if button(b.label, f, false, b.tip) {
				a.run(b.cmd, nil)
				a.focusEditor = true
			}
		}
	}
	return layout.Dimensions{Size: image.Pt(w, h)}
}
