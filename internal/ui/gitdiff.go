package ui

import (
	"image"
	"strconv"
	"strings"

	"gioui.org/layout"

	"inks/internal/linediff"
	"inks/internal/theme"
)

// Open Changes: HEAD and the working text side by side in two read-only
// tabs in neighbouring groups, rows aligned with blank fillers, scrolling
// together.

// diffView is one side of an Open Changes pair.
type diffView struct {
	rows   []linediff.Row
	old    bool // the HEAD side
	peer   *Doc
	starts []int // first row of each change
}

// diffSides builds the aligned texts of both sides and the change starts.
func diffSides(base, cur []string) (rows []linediff.Row, left, right string, starts []int) {
	rows = linediff.Rows(linediff.Hunks(linediff.Diff(base, cur, 4000)), len(base), len(cur))
	l := make([]string, len(rows))
	r := make([]string, len(rows))
	for i, row := range rows {
		if row.A >= 0 {
			l[i] = base[row.A]
		}
		if row.B >= 0 {
			r[i] = cur[row.B]
		}
		if !row.Eq && (i == 0 || rows[i-1].Eq) {
			starts = append(starts, i)
		}
	}
	return rows, strings.Join(l, "\n"), strings.Join(r, "\n"), starts
}

// openChanges shows d against HEAD (an untracked file against nothing).
func (a *App) openChanges(d *Doc) {
	if d.gitBaseAt.IsZero() {
		if !a.set.Bool("git_gutter") {
			a.setStatus("Open Changes needs the git_gutter setting", 0)
			return
		}
		d.gx.changesPending = true // loadGitBase calls back
		a.loadGitBase(d)
		return
	}
	rows, left, right, starts := diffSides(d.gitBase, docLines(d))
	if len(starts) == 0 {
		a.setStatus(d.Title()+" has no changes", 0)
		return
	}
	// HEAD goes in the focused group, the working text in the next one.
	if len(a.groups) > 1 && a.focus == len(a.groups)-1 {
		a.setFocus(a.focus - 1)
	}
	noWrap := false
	side := func(text, label string, old bool) *Doc {
		nd := a.newDoc(text, "")
		nd.Name, nd.Scratch, nd.M.ReadOnly = d.Title()+" ("+label+")", true, true
		nd.setLang(d.Lang, a.set)
		nd.wrapOverride = &noWrap
		nd.gx.diff = &diffView{rows: rows, old: old, starts: starts}
		return nd
	}
	l := side(left, "HEAD", true)
	r := side(right, "working", false)
	l.gx.diff.peer, r.gx.diff.peer = r, l
	a.moveToGroup(a.focus + 1)
	a.gotoChange(r, 1)
}

// drawDiffRows colors the changed rows of an Open Changes side (with the
// changed part of paired lines stronger) and keeps the other side scrolled
// alongside.
func (a *App) drawDiffRows(gtx layout.Context, d *Doc, g editorGeom, vis []visRow, tx int) {
	v := d.gx.diff
	if v == nil {
		return
	}
	if p := v.peer; a.drawGroup == a.focus && (p.scrollY != d.scrollY || p.scrollX != d.scrollX) {
		p.scrollY, p.scrollX = d.scrollY, d.scrollX
		a.win.Invalidate()
	}
	s := a.scheme
	c := s.Added
	if v.old {
		c = s.Deleted
	}
	for _, r := range vis {
		if r.line >= len(v.rows) || v.rows[r.line].Eq {
			continue
		}
		mine, theirs := v.rows[r.line].B, v.rows[r.line].A
		if v.old {
			mine, theirs = theirs, mine
		}
		full := image.Rect(g.gutterW, r.y, g.textRight(), r.y+g.lineH)
		if mine < 0 {
			fill(gtx.Ops, full, theme.Alpha(s.Fg, 0.04))
			continue
		}
		fill(gtx.Ops, full, theme.Alpha(c, 0.15))
		if theirs < 0 {
			continue
		}
		line := d.M.Buf.Line(r.line)
		st, en, _ := linediff.InlineSpan(line, v.peer.M.Buf.Line(r.line))
		st, en = max(st, r.from), min(en, r.to)
		if en > st {
			x0, x1 := g.xAt(tx, line, st, r, d.M.TabSize), g.xAt(tx, line, en, r, d.M.TabSize)
			fillRound(gtx.Ops, image.Rect(x0, r.y, x1, r.y+g.lineH), gtx.Dp(2), theme.Alpha(c, 0.35))
		}
	}
}

// lineLabel is the gutter number of a line: its own line in an Open Changes
// side (blank for fillers).
func (d *Doc) lineLabel(line int) string {
	if v := d.gx.diff; v != nil && line < len(v.rows) {
		n := v.rows[line].B
		if v.old {
			n = v.rows[line].A
		}
		if n < 0 {
			return ""
		}
		line = n
	}
	return strconv.Itoa(line + 1)
}
