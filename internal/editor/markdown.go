package editor

import (
	"regexp"
	"strconv"
	"strings"

	"inks/internal/buffer"
)

// Markdown formatting: the edits behind the Markdown toolbar.

// mdMarker matches a line's leading block marker: heading, task, bullet,
// numbered item or quote.
var mdMarker = regexp.MustCompile(`^(\s*)(#{1,6} |[-*+] \[[ xX]\] |[-*+] |\d+[.)] |> )?`)

// LineMarker returns the Markdown block marker at the start of line l ("" for none).
func (m *Model) LineMarker(l int) string {
	return mdMarker.FindStringSubmatch(m.Buf.Line(l))[2]
}

func sameMarker(have, want string) bool {
	if want == "1. " {
		return have != "" && have[0] >= '0' && have[0] <= '9'
	}
	return have == want
}

// ToggleLinePrefix gives every selected line the block marker prefix
// (replacing any other marker), or removes it when all lines already have it.
// "1. " numbers the lines.
func (m *Model) ToggleLinePrefix(prefix string) {
	lines := m.selectedLines()
	all := true
	for _, l := range lines {
		if strings.TrimSpace(m.Buf.Line(l)) != "" && !sameMarker(m.LineMarker(l), prefix) {
			all = false
		}
	}
	var edits []buffer.Edit
	n := 0
	for _, l := range lines {
		line := m.Buf.Line(l)
		if strings.TrimSpace(line) == "" && len(lines) > 1 {
			continue
		}
		sm := mdMarker.FindStringSubmatch(line)
		ind, have := len(sm[1]), sm[2]
		text := ""
		if !all {
			n++
			text = prefix
			if prefix == "1. " {
				text = strconv.Itoa(n) + ". "
			}
		}
		edits = append(edits, buffer.Edit{Start: Pos{Line: l, Col: ind}, End: Pos{Line: l, Col: ind + len(have)}, Text: text})
	}
	m.lineEdits("markdown", edits)
}

// WrapSelections toggles an inline marker ("**", "_", "`", "~~") around each
// selection, or around the word at an empty caret. With no word it inserts a
// pair and puts the caret between.
func (m *Model) WrapSelections(mark string) {
	n := len(mark)
	m.edit("markdown", false, func(r Range) (buffer.Edit, Range) {
		s, e := r.Start(), r.End()
		empty := r.Empty()
		if empty {
			if ws, we, ok := m.WordAt(r.Head); ok {
				s, e = ws, we
			}
		}
		k := r.Head.Col - s.Col // caret offset into the target, for an empty selection
		t := m.Buf.Slice(s, e)
		var repl string
		inner := 0 // where t's (new) text starts in repl
		first, last := m.Buf.Line(s.Line), m.Buf.Line(e.Line)
		switch {
		case len(t) >= 2*n && strings.HasPrefix(t, mark) && strings.HasSuffix(t, mark):
			t = t[n : len(t)-n]
			repl, k = t, max(k-n, 0)
		case s.Col >= n && first[s.Col-n:s.Col] == mark && e.Col+n <= len(last) && last[e.Col:e.Col+n] == mark:
			s, e = Pos{Line: s.Line, Col: s.Col - n}, Pos{Line: e.Line, Col: e.Col + n}
			repl = t
		default:
			repl, inner = mark+t+mark, n
		}
		ed := buffer.Edit{Start: s, End: e, Text: repl}
		if empty {
			return ed, buffer.Cursor(Pos{Col: inner + min(k, len(t))})
		}
		return ed, Range{Anchor: Pos{Col: inner}, Head: relEnd(repl[:inner+len(t)]), Goal: -1}
	})
}

// InsertLink turns each selection (or the word at the caret) into
// [text](), leaving the caret where the URL goes; a selected URL becomes
// [](url) with the caret in the brackets.
func (m *Model) InsertLink() {
	m.edit("markdown", false, func(r Range) (buffer.Edit, Range) {
		s, e := r.Start(), r.End()
		if r.Empty() {
			if ws, we, ok := m.WordAt(r.Head); ok {
				s, e = ws, we
			}
		}
		t := m.Buf.Slice(s, e)
		ed := buffer.Edit{Start: s, End: e}
		if strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") {
			ed.Text = "[](" + t + ")"
			return ed, buffer.Cursor(Pos{Col: 1})
		}
		ed.Text = "[" + t + "]()"
		if t == "" {
			return ed, buffer.Cursor(Pos{Col: 1})
		}
		return ed, buffer.Cursor(relEnd("[" + t + "]("))
	})
}
