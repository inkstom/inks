package ui

import (
	"image"
	_ "image/gif" // image embeds
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"github.com/yuin/goldmark/ast"
	_ "golang.org/x/image/webp"

	"inks/internal/buffer"
	"inks/internal/editor"
	"inks/internal/syntax"
	"inks/internal/vault"
)

// The Reading view with a vault: wikilinks as links, ![[embeds]] of images
// and notes, and a live preview beside the editor.

// ---------------------------------------------------------------------------
// Side-by-side preview: a read-only tab in the next group that renders
// another document, refreshed shortly after typing stops and scrolled along
// with the editor.

type previewState struct {
	src         *Doc
	ver, synced int       // source version seen, and the one rendered
	at          time.Time // when ver was first seen
	top         int       // the source's top line last followed
}

const previewDelay = 250 * time.Millisecond

// openPreviewToSide shows the active Markdown document rendered in the
// next group (made a column if there's only one).
func (a *App) openPreviewToSide() {
	d := srcDoc(a.doc())
	if !isMarkdown(d) {
		a.setStatus("Preview is for Markdown files", 0)
		return
	}
	for _, x := range a.allDocs() {
		if x.pv != nil && x.pv.src == d {
			a.setStatus("Already previewed", 0)
			return
		}
	}
	p := &Doc{Lang: d.Lang, Encoding: "UTF-8", Scratch: true, ID: nextDocID(), Name: "Preview " + d.Title(), reading: true,
		M: editor.NewModel(buffer.New(d.M.Buf.Text("\n"))), pv: &previewState{src: d, ver: d.M.Buf.Version(), synced: d.M.Buf.Version(), top: -1}}
	p.M.ReadOnly = true
	p.hl = syntax.NewHighlighter(func() {})
	p.setInvalidate(a.win.Invalidate)
	from := a.focus
	if len(a.groups) < 2 {
		a.setLayout("columns_2")
	}
	a.setFocus((from + 1) % len(a.groups))
	a.docs = append(a.docs, p)
	a.active = len(a.docs) - 1
	a.setFocus(from)
}

// layoutPreview draws a side preview, catching up with its source once
// typing pauses, and following the source's scroll position.
func (a *App) layoutPreview(gtx layout.Context, d *Doc) layout.Dimensions {
	pv := d.pv
	src := pv.src
	d.reading, d.M.ReadOnly = true, true
	if v := src.M.Buf.Version(); v != pv.ver {
		pv.ver, pv.at = v, gtx.Now
	}
	if pv.synced != pv.ver {
		if wait := previewDelay - gtx.Now.Sub(pv.at); wait > 0 {
			gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(wait)})
		} else {
			d.M.Buf.SetText(src.M.Buf.Text("\n"))
			pv.synced = pv.ver
		}
	}
	if src.topLine != pv.top {
		pv.top = src.topLine
		px := gtx.Sp(unit.Sp(float32(a.fontSize()) * 1.15))
		d.readY = float32(a.mdLayout(d, gtx.Constraints.Max.X, px).yOfLine(src.topLine))
	}
	return a.layoutReading(gtx, d)
}

// yOfLine is where source line l is rendered, interpolated between the
// blocks around it.
func (v *mdView) yOfLine(l int) int {
	if l <= 0 || len(v.marks) == 0 {
		return 0
	}
	for i, m := range v.marks {
		if m[0] > l {
			if i == 0 {
				return 0
			}
			p := v.marks[i-1]
			if m[0] == p[0] {
				return p[1]
			}
			return p[1] + (m[1]-p[1])*(l-p[0])/(m[0]-p[0])
		}
	}
	return v.marks[len(v.marks)-1][1]
}

// ---------------------------------------------------------------------------
// Parsing with a vault.

// mdResolver resolves wikilinks and reads embedded notes while parsing.
type mdResolver struct {
	a    *App
	x    *vault.Index
	from string
}

// parseDoc parses a document for the Reading view, with its vault when
// wikilinks are on.
func (a *App) parseDoc(d *Doc) []mdBlock {
	src := []byte(d.M.Buf.Text("\n"))
	if x := a.noteVault(d); x != nil {
		return parseMarkdownWith(src, &mdResolver{a: a, x: x, from: srcDoc(d).Path}, 0)
	}
	return parseMarkdown(src)
}

var wikiSpanRe = regexp.MustCompile(`!?\[\[[^\[\]\n]+?\]\]`)

// wikiSpans turns [[links]] in plain text spans into link spans. goldmark
// splits "[[Note]]" at the brackets, so neighbours in the same style are
// joined first.
func wikiSpans(in []mdSpan) []mdSpan {
	var merged []mdSpan
	for _, s := range in {
		if n := len(merged); n > 0 && s.link == "" && !s.code && sameStyle(merged[n-1], s) {
			merged[n-1].text += s.text
			continue
		}
		merged = append(merged, s)
	}
	var out []mdSpan
	for _, s := range merged {
		if s.code || s.link != "" {
			out = append(out, s)
			continue
		}
		last := 0
		for _, m := range wikiSpanRe.FindAllStringIndex(s.text, -1) {
			ls := vault.ParseLine(s.text[m[0]:m[1]], 0)
			if len(ls) == 0 {
				continue
			}
			if m[0] > last {
				pre := s
				pre.text = s.text[last:m[0]]
				out = append(out, pre)
			}
			l := ls[0]
			ws := s
			ws.text, ws.link, ws.embed = wikiLabel(l), strings.TrimPrefix(s.text[m[0]:m[1]], "!"), l.Embed
			out = append(out, ws)
			last = m[1]
		}
		if last < len(s.text) {
			rest := s
			rest.text = s.text[last:]
			out = append(out, rest)
		}
	}
	return out
}

func sameStyle(a, b mdSpan) bool {
	a.text, b.text = "", ""
	return a == b
}

// wikiLabel is how a wikilink reads: its alias, else "Note > Heading".
func wikiLabel(l vault.Link) string {
	if l.Alias != "" {
		return l.Alias
	}
	s := l.Target
	if l.Sub != "" {
		if s != "" {
			s += " > "
		}
		s += strings.TrimPrefix(l.Sub, "^")
	}
	return s
}

// wikiTarget parses a "[[…]]" span link.
func wikiTarget(link string) (vault.Link, bool) {
	if !strings.HasPrefix(link, "[[") {
		return vault.Link{}, false
	}
	ls := vault.ParseLine(link, 0)
	return firstLink(ls)
}

func firstLink(ls []vault.Link) (vault.Link, bool) {
	if len(ls) == 0 {
		return vault.Link{}, false
	}
	return ls[0], true
}

var imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// para adds a paragraph, with ![[embeds]] as blocks of their own: images,
// and notes as a quoted block (one level deep).
func (p *mdParse) para(n ast.Node, indent, quote int) {
	spans := p.inline(n, mdSpan{})
	if p.res == nil {
		p.add(mdBlock{kind: mdPara, spans: spans}, indent, quote)
		return
	}
	var cur []mdSpan
	flush := func() {
		if len(cur) > 0 && strings.TrimSpace(spansText(cur)) != "" {
			p.add(mdBlock{kind: mdPara, spans: cur}, indent, quote)
		}
		cur = nil
	}
	for _, s := range wikiSpans(spans) {
		l, ok := wikiTarget(s.link)
		target := ""
		if ok && s.embed {
			target = p.res.x.Resolve(l.Target, p.res.from)
		}
		switch {
		case target == "":
			cur = append(cur, s)
		case imageExts[strings.ToLower(filepath.Ext(target))]:
			flush()
			p.add(mdBlock{kind: mdImage, img: target}, indent, quote)
		case strings.EqualFold(filepath.Ext(target), ".md") && p.depth == 0 && target != p.res.from:
			flush()
			title := s
			title.embed, title.bold, title.text = false, true, strings.TrimSuffix(filepath.Base(target), filepath.Ext(target))
			p.add(mdBlock{kind: mdPara, spans: []mdSpan{title}}, indent, quote+1)
			line := p.line
			for _, b := range parseMarkdownWith([]byte(section(p.res.a.noteText(target), l.Sub)), p.res, p.depth+1) {
				b.indent += indent
				b.quote += quote + 1
				b.line = line
				p.blocks = append(p.blocks, b)
			}
		default:
			s.embed = false // a PDF or such: a link to it
			cur = append(cur, s)
		}
	}
	flush()
}

func spansText(spans []mdSpan) string {
	var sb strings.Builder
	for _, s := range spans {
		sb.WriteString(s.text)
	}
	return sb.String()
}

// section is the part of a note an embed shows: all of it, the lines under
// a heading, or the line carrying a ^block id.
func section(text, sub string) string {
	if sub == "" {
		return text
	}
	lines := strings.Split(text, "\n")
	if strings.HasPrefix(sub, "^") {
		for _, l := range lines {
			if strings.HasSuffix(strings.TrimSpace(l), " "+sub) {
				return strings.TrimSuffix(strings.TrimSpace(l), " "+sub)
			}
		}
		return ""
	}
	if i := strings.LastIndex(sub, "#"); i >= 0 {
		sub = sub[i+1:]
	}
	hs := vault.Parse(text).Headings
	for i, h := range hs {
		if !strings.EqualFold(h.Text, strings.TrimSpace(sub)) {
			continue
		}
		end := len(lines)
		for _, n := range hs[i+1:] {
			if n.Level <= h.Level {
				end = n.Line
				break
			}
		}
		return strings.Join(lines[h.Line:end], "\n")
	}
	return ""
}

// wikiResolved reports whether a span's link leads somewhere (links that
// aren't wikilinks always do).
func (a *App) wikiResolved(d *Doc, link string) bool {
	l, ok := wikiTarget(link)
	if !ok {
		return true
	}
	x := a.noteVault(d)
	return x == nil || x.Resolve(l.Target, srcDoc(d).Path) != ""
}

// followMdLink follows a Reading view link through the vault: wikilinks,
// and relative links (found by name when the path is stale). It reports
// whether it handled the link.
func (a *App) followMdLink(d *Doc, target string) bool {
	if a.noteVault(d) == nil || strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") || strings.HasPrefix(target, "#") {
		return false
	}
	if l, ok := wikiTarget(target); ok {
		a.followLink(d, l)
		return true
	}
	raw, sub, _ := strings.Cut(target, "#")
	if s, err := url.PathUnescape(raw); err == nil {
		raw = s
	}
	if filepath.IsAbs(raw) {
		return false
	}
	a.followLink(d, vault.Link{Target: raw, Sub: sub})
	return true
}

// ---------------------------------------------------------------------------
// Images.

type mdImg struct {
	mod  time.Time
	op   paint.ImageOp
	size image.Point
	ok   bool
}

var mdImages = map[string]*mdImg{}

// loadImage decodes an image file once (again when it changes).
// shortcut: decodes on the UI thread, so a huge photo stalls one frame; move to a goroutine if that bites.
func loadImage(p string) *mdImg {
	st, err := os.Stat(p)
	if err != nil || st.Size() > 32<<20 {
		return &mdImg{}
	}
	if c := mdImages[p]; c != nil && c.mod.Equal(st.ModTime()) {
		return c
	}
	c := &mdImg{mod: st.ModTime()}
	if f, err := os.Open(p); err == nil {
		if img, _, err := image.Decode(f); err == nil {
			c.op, c.size, c.ok = paint.NewImageOp(img), img.Bounds().Size(), true
		}
		f.Close()
	}
	mdImages[p] = c
	return c
}

// drawImage paints an image scaled into r.
func drawImage(ops *op.Ops, im *mdImg, r image.Rectangle) {
	sc := float32(r.Dx()) / float32(im.size.X)
	off := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(sc, sc)).Offset(f32.Pt(float32(r.Min.X), float32(r.Min.Y)))).Push(ops)
	cl := clip.Rect(image.Rectangle{Max: im.size}).Push(ops)
	im.op.Add(ops)
	paint.PaintOp{}.Add(ops)
	cl.Pop()
	off.Pop()
}
