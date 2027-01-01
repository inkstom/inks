package linediff

import "unicode/utf8"

// Hunk is one run of changes: old lines [A0, A1) became new lines [B0, B1).
type Hunk struct{ A0, A1, B0, B1 int }

// Hunks groups an edit script into runs of changes.
func Hunks(ops []Op) []Hunk {
	var hs []Hunk
	for i := 0; i < len(ops); {
		if ops[i].Kind == '=' {
			i++
			continue
		}
		h := Hunk{A0: ops[i].A, A1: ops[i].A, B0: ops[i].B, B1: ops[i].B}
		for ; i < len(ops) && ops[i].Kind != '='; i++ {
			if ops[i].Kind == '-' {
				h.A1 = ops[i].A + 1
			} else {
				h.B1 = ops[i].B + 1
			}
		}
		hs = append(hs, h)
	}
	return hs
}

// MarksFor classifies the n lines of the new text from its hunks.
func MarksFor(hs []Hunk, n int) []Mark {
	marks := make([]Mark, n)
	for _, h := range hs {
		for b := h.B0; b < h.B1; b++ {
			if b-h.B0 < h.A1-h.A0 {
				marks[b] = Modified
			} else {
				marks[b] = Added
			}
		}
		if h.B0 == h.B1 && h.A1 > h.A0 {
			if h.B0 < n {
				if marks[h.B0] == None {
					marks[h.B0] = Deleted
				}
			} else if n > 0 && marks[n-1] == None {
				marks[n-1] = Deleted
			}
		}
	}
	return marks
}

// OldLine maps new line b to its old line, or -1 when b was added or changed.
func OldLine(hs []Hunk, b int) int {
	shift := 0
	for _, h := range hs {
		if b < h.B0 {
			break
		}
		if b < h.B1 {
			return -1
		}
		shift = h.A1 - h.B1
	}
	return b + shift
}

// HunkAt returns the hunk whose gutter mark is on new line b (of n lines).
func HunkAt(hs []Hunk, b, n int) (Hunk, bool) {
	for _, h := range hs {
		if (b >= h.B0 && b < h.B1) || (h.B0 == h.B1 && (b == h.B0 || (h.B0 >= n && b == n-1))) {
			return h, true
		}
	}
	return Hunk{}, false
}

// Row pairs an old and a new line for a side-by-side view; -1 is a filler.
// Eq marks unchanged lines.
type Row struct {
	A, B int
	Eq   bool
}

// Rows aligns old (na lines) and new (nb lines): unchanged lines side by
// side, changed lines paired in order, the rest against fillers.
func Rows(hs []Hunk, na, nb int) []Row {
	var rows []Row
	a, b := 0, 0
	for _, h := range hs {
		for ; b < h.B0; a, b = a+1, b+1 {
			rows = append(rows, Row{a, b, true})
		}
		for k := 0; k < max(h.A1-h.A0, h.B1-h.B0); k++ {
			r := Row{-1, -1, false}
			if k < h.A1-h.A0 {
				r.A = h.A0 + k
			}
			if k < h.B1-h.B0 {
				r.B = h.B0 + k
			}
			rows = append(rows, r)
		}
		a, b = h.A1, h.B1
	}
	for ; b < nb && a < na; a, b = a+1, b+1 {
		rows = append(rows, Row{a, b, true})
	}
	return rows
}

// InlineSpan returns the byte ranges that differ between two versions of a
// line: a[start:endA] was replaced by b[start:endB].
func InlineSpan(a, b string) (start, endA, endB int) {
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	for start > 0 && start < len(a) && !utf8.RuneStart(a[start]) {
		start--
	}
	s := 0
	for s < len(a)-start && s < len(b)-start && a[len(a)-1-s] == b[len(b)-1-s] {
		s++
	}
	for s > 0 && !utf8.RuneStart(a[len(a)-s]) {
		s--
	}
	return start, len(a) - s, len(b) - s
}
