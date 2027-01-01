package ui

import (
	"image"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"

	"inks/internal/buffer"
	"inks/internal/theme"
	"inks/internal/vault"
)

// Backlinks: a section at the foot of the side bar listing the notes that
// link to the current note, each with the line holding the link. Clicking
// one opens that note at the link.

type backlinkRow struct {
	path, title, context string
	line, col            int
}

type backlinksState struct {
	closed     bool // collapsed to its header
	x          *vault.Index
	path       string
	gen        int
	rows       []backlinkRow
	scroll     int
	tags       []rowTag
	head, area struct{ _ int }
}

// backlinksFor refreshes the list in the background when the note or the
// index changed, and returns the rows found so far.
func (a *App) backlinksFor(x *vault.Index, p string) []backlinkRow {
	b := &a.bl
	if g := x.Gen(); b.x != x || b.path != p || b.gen != g {
		if b.path != p {
			b.rows, b.scroll = nil, 0
		}
		b.x, b.path, b.gen = x, p, g
		go func() {
			rows := backlinkRows(x, p)
			a.Do(func() {
				if b.path == p {
					b.rows = rows
				}
			})
		}()
	}
	return b.rows
}

// backlinkRows finds the links to p with the text of their lines.
func backlinkRows(x *vault.Index, p string) []backlinkRow {
	var rows []backlinkRow
	lines := map[string][]string{}
	for _, r := range x.Backlinks(p) {
		if r.Path == p {
			continue // links within the note itself
		}
		ls, ok := lines[r.Path]
		if !ok {
			data, _ := os.ReadFile(r.Path)
			ls = strings.Split(string(data), "\n")
			lines[r.Path] = ls
		}
		ctx := ""
		if r.Link.Line < len(ls) {
			ctx = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(ls[r.Link.Line]), "#->*+ "))
		}
		title := strings.TrimSuffix(filepath.Base(r.Path), filepath.Ext(r.Path))
		rows = append(rows, backlinkRow{path: r.Path, title: title, context: ctx, line: r.Link.Line, col: r.Link.Col})
	}
	return rows
}

// layoutBacklinks draws the section at the bottom of a side bar h high and
// returns the height it took (0 when the current document isn't a note).
func (a *App) layoutBacklinks(gtx layout.Context, w, h int) int {
	d := srcDoc(a.doc())
	x := a.noteVault(d)
	if x == nil || d.Path == "" {
		return 0
	}
	b := &a.bl
	c := a.chrome
	px := a.uiPx(gtx)
	small := px - gtx.Dp(2)
	met := a.fonts.metrics(a.fonts.UI, px)
	headH, rowH := gtx.Dp(26), gtx.Dp(40)
	rows := a.backlinksFor(x, d.Path)
	secH := headH
	if !b.closed {
		secH = min(max(len(rows), 1)*rowH+headH+gtx.Dp(6), h*45/100)
	}
	top := h - secH
	fill(gtx.Ops, image.Rect(0, top, w-1, h), c.Sidebar)
	fill(gtx.Ops, image.Rect(0, top, w-1, top+1), c.Border)

	arrow := "▾"
	if b.closed {
		arrow = "▸"
	}
	label := "BACKLINKS"
	if x.Ready() {
		label += "  " + strconv.Itoa(len(rows))
	}
	if click, _ := a.hit(gtx, &b.head, image.Rect(0, top, w-1, top+headH), "Notes that link to this one"); click {
		b.closed = !b.closed
	}
	a.fonts.Draw(gtx.Ops, arrow, gtx.Dp(10), top+headH/2+met.Ascent/2-gtx.Dp(1), c.SidebarDim, a.fonts.UI, px)
	a.fonts.Draw(gtx.Ops, label, gtx.Dp(24), top+headH/2+met.Ascent/2-gtx.Dp(1), c.SidebarDim, a.fonts.UI, small)
	if b.closed {
		return secH
	}

	listTop := top + headH
	viewH := h - listTop
	area := clip.Rect{Min: image.Pt(0, listTop), Max: image.Pt(w, h)}.Push(gtx.Ops)
	defer area.Pop()
	event.Op(gtx.Ops, &b.area)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &b.area, Kinds: pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -1 << 30, Max: 1 << 30}})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			b.scroll += int(e.Scroll.Y)
		}
	}
	b.scroll = min(max(b.scroll, 0), max(0, len(rows)*rowH-viewH))
	if len(rows) == 0 {
		msg := "No notes link here"
		if !x.Ready() {
			msg = "Indexing the vault…"
		}
		a.fonts.Draw(gtx.Ops, msg, gtx.Dp(24), listTop+gtx.Dp(18), c.SidebarDim, a.fonts.UI, small)
		return secH
	}
	if len(b.tags) < len(rows) {
		b.tags = make([]rowTag, len(rows)+32)
	}
	for i, r := range rows {
		y := listTop + i*rowH - b.scroll
		if y+rowH < listTop || y > h {
			continue
		}
		rr := image.Rect(0, y, w-1, y+rowH)
		click, hover := a.hit(gtx, &b.tags[i], rr, tildify(r.path))
		if hover {
			fill(gtx.Ops, rr, c.SidebarHover)
		}
		a.fonts.Draw(gtx.Ops, a.fonts.Elide(r.title, a.fonts.UI, px, w-gtx.Dp(34)), gtx.Dp(24), y+gtx.Dp(16), c.SidebarFg, a.fonts.UI, px)
		a.fonts.Draw(gtx.Ops, a.fonts.Elide(r.context, a.fonts.UI, small, w-gtx.Dp(34)), gtx.Dp(24), y+gtx.Dp(33), theme.Alpha(c.SidebarDim, 0.9), a.fonts.UI, small)
		if click {
			a.openBacklink(r)
		}
	}
	return secH
}

// openBacklink opens a linking note with the caret on the link.
func (a *App) openBacklink(r backlinkRow) {
	nd := a.openPath(r.path)
	if nd == nil {
		return
	}
	nd.preview = false
	if nd.reading {
		a.setReading(nd, false)
	}
	p := nd.M.Buf.Clamp(buffer.Pos{Line: r.line, Col: r.col})
	nd.M.SetSels([]buffer.Range{buffer.Cursor(p)}, 0)
	nd.reveal, nd.centerOnReveal = true, true
}
