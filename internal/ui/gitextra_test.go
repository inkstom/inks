package ui

import (
	"strings"
	"testing"

	"gioui.org/app"

	"inks/internal/buffer"
)

func TestRevertChange(t *testing.T) {
	a := &App{win: new(app.Window)}
	base := "one\ntwo\nthree\nfour\nfive\nsix\nseven\n"
	cur := "one\nTWO\nthree\nfour\nfive\nsix\nnew\nseven\n"
	d := &Doc{M: editorModel(cur), gitBase: strings.Split(base, "\n"), gitTracked: true, gitMarksVer: -1}
	d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 7, Col: 2})}, 0)
	a.revertChange(d, 6)
	if got := d.M.Buf.Text("\n"); got != "one\nTWO\nthree\nfour\nfive\nsix\nseven\n" {
		t.Fatalf("revert added line: %q", got)
	}
	if h := d.M.MainSel().Head; h != (buffer.Pos{Line: 6, Col: 2}) {
		t.Fatalf("caret not kept on its text: %+v", h)
	}
	a.revertChange(d, 1)
	if got := d.M.Buf.Text("\n"); got != base {
		t.Fatalf("revert changed line: %q", got)
	}
	// Each revert is one undo step.
	d.M.Buf.Undo()
	if got := d.M.Buf.Text("\n"); got != "one\nTWO\nthree\nfour\nfive\nsix\nseven\n" {
		t.Fatalf("undo: %q", got)
	}
	// A deletion at the end of the file comes back.
	d = &Doc{M: editorModel("one\ntwo"), gitBase: strings.Split("one\ntwo\nthree", "\n"), gitTracked: true, gitMarksVer: -1}
	a.revertChange(d, 1)
	if got := d.M.Buf.Text("\n"); got != "one\ntwo\nthree" {
		t.Fatalf("revert deletion at end: %q", got)
	}
}

func TestDiffSidesAndNavigation(t *testing.T) {
	base := strings.Split("a\nb\nc\nd\ne\nf\ng\nh", "\n")
	cur := strings.Split("a\nB\nc\nd\ne\nf\ng\nh\ni", "\n")
	rows, left, right, starts := diffSides(base, cur)
	l, r := strings.Split(left, "\n"), strings.Split(right, "\n")
	if len(l) != len(rows) || len(r) != len(rows) {
		t.Fatalf("sides not aligned: %d %d %d", len(l), len(r), len(rows))
	}
	if l[1] != "b" || r[1] != "B" || l[8] != "" || r[8] != "i" || len(starts) != 2 || starts[0] != 1 || starts[1] != 8 {
		t.Fatalf("rows %v\nleft %q\nright %q\nstarts %v", rows, l, r, starts)
	}
	a := &App{win: new(app.Window)}
	d := &Doc{M: editorModel(right), gx: docGit{diff: &diffView{rows: rows, starts: starts}}}
	if d.lineLabel(8) != "9" {
		t.Fatalf("label: %q", d.lineLabel(8))
	}
	d.gx.diff.old = true
	if d.lineLabel(8) != "" || d.lineLabel(1) != "2" {
		t.Fatalf("HEAD side labels: %q %q", d.lineLabel(8), d.lineLabel(1))
	}
	a.gotoChange(d, 1)
	a.gotoChange(d, 1)
	if h := d.M.MainSel().Head.Line; h != 8 {
		t.Fatalf("next change: %d", h)
	}
	a.gotoChange(d, 1)
	if h := d.M.MainSel().Head.Line; h != 1 {
		t.Fatalf("next change wraps: %d", h)
	}
	a.gotoChange(d, -1)
	if h := d.M.MainSel().Head.Line; h != 8 {
		t.Fatalf("previous change wraps: %d", h)
	}
}
