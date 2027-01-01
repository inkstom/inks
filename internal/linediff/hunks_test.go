package linediff

import (
	"slices"
	"strings"
	"testing"
)

func TestHunksAndOldLine(t *testing.T) {
	a := strings.Split("one\ntwo\nthree\nfour\nfive", "\n")
	b := strings.Split("one\nTWO\nthree\nnew\nfour", "\n")
	hs := Hunks(Diff(a, b, 0))
	want := []Hunk{{1, 2, 1, 2}, {3, 3, 3, 4}, {4, 5, 5, 5}}
	if !slices.Equal(hs, want) {
		t.Fatalf("hunks %v, want %v", hs, want)
	}
	for bl, al := range []int{0, -1, 2, -1, 3} {
		if got := OldLine(hs, bl); got != al {
			t.Errorf("OldLine(%d) = %d, want %d", bl, got, al)
		}
	}
	if h, ok := HunkAt(hs, 4, len(b)); !ok || h != hs[2] {
		t.Errorf("deletion at the end belongs to the last line: %v %v", h, ok)
	}
	if _, ok := HunkAt(hs, 0, len(b)); ok {
		t.Error("unchanged line has no hunk")
	}
}

func TestRows(t *testing.T) {
	a := strings.Split("keep\nold1\nold2\ngone\nkeep2", "\n")
	b := strings.Split("keep\nnew1\nkeep2\nadded", "\n")
	rows := Rows(Hunks(Diff(a, b, 0)), len(a), len(b))
	want := []Row{{0, 0, true}, {1, 1, false}, {2, -1, false}, {3, -1, false}, {4, 2, true}, {-1, 3, false}}
	if !slices.Equal(rows, want) {
		t.Fatalf("rows %v, want %v", rows, want)
	}
	// Every line of both sides appears once, in order.
	var ga, gb []int
	for _, r := range rows {
		if r.A >= 0 {
			ga = append(ga, r.A)
		}
		if r.B >= 0 {
			gb = append(gb, r.B)
		}
	}
	if len(ga) != len(a) || len(gb) != len(b) {
		t.Fatalf("rows lose lines: %v %v", ga, gb)
	}
}

func TestInlineSpan(t *testing.T) {
	a, b := "x := foo(1)", "x := bar(1, 2)"
	s, ea, eb := InlineSpan(a, b)
	if a[s:ea] != "foo(1" || b[s:eb] != "bar(1, 2" {
		t.Fatalf("span %q → %q", a[s:ea], b[s:eb])
	}
	s, ea, eb = InlineSpan("héllo", "hällo")
	if "héllo"[s:ea] != "é" || "hällo"[s:eb] != "ä" {
		t.Fatalf("runes: %d %d %d", s, ea, eb)
	}
}
