package editor

import "testing"

func sel(l0, c0, l1, c1 int) Range {
	return Range{Anchor: Pos{Line: l0, Col: c0}, Head: Pos{Line: l1, Col: c1}, Goal: -1}
}

func TestWrapSelections(t *testing.T) {
	m := model("say hello now")
	m.SetSels([]Range{sel(0, 4, 0, 9)}, 0)
	m.WrapSelections("**")
	if text(m) != "say **hello** now" || m.Buf.Slice(m.Sels[0].Start(), m.Sels[0].End()) != "hello" {
		t.Fatalf("wrap: %q sel %+v", text(m), m.Sels[0])
	}
	m.WrapSelections("**") // the markers sit just outside the selection
	if text(m) != "say hello now" || m.Buf.Slice(m.Sels[0].Start(), m.Sels[0].End()) != "hello" {
		t.Fatalf("unwrap outside: %q sel %+v", text(m), m.Sels[0])
	}
	m.SetSels([]Range{sel(0, 4, 0, 9)}, 0)
	m.WrapSelections("_")
	m.SetSels([]Range{sel(0, 4, 0, 11)}, 0) // "_hello_" selected
	m.WrapSelections("_")
	if text(m) != "say hello now" {
		t.Fatalf("unwrap inside: %q", text(m))
	}

	m = model("say hello")
	m.SetSels([]Range{at(0, 6)}, 0) // caret inside "hello"
	m.WrapSelections("`")
	if text(m) != "say `hello`" || m.Sels[0].Head != (Pos{Col: 7}) {
		t.Fatalf("word: %q caret %+v", text(m), m.Sels[0].Head)
	}
	m.WrapSelections("`")
	if text(m) != "say hello" || m.Sels[0].Head != (Pos{Col: 6}) {
		t.Fatalf("word unwrap: %q caret %+v", text(m), m.Sels[0].Head)
	}

	m = model("a ")
	m.SetSels([]Range{at(0, 2)}, 0)
	m.WrapSelections("**")
	if text(m) != "a ****" || m.Sels[0].Head != (Pos{Col: 4}) {
		t.Fatalf("empty: %q caret %+v", text(m), m.Sels[0].Head)
	}
}

func TestToggleLinePrefix(t *testing.T) {
	m := model("one\n\ntwo\n- three")
	m.SetSels([]Range{sel(0, 0, 3, 3)}, 0)
	m.ToggleLinePrefix("1. ")
	if text(m) != "1. one\n\n2. two\n3. three" {
		t.Fatalf("number: %q", text(m))
	}
	m.ToggleLinePrefix("1. ")
	if text(m) != "one\n\ntwo\nthree" {
		t.Fatalf("unnumber: %q", text(m))
	}
	m = model("  ## Title")
	m.ToggleLinePrefix("> ")
	if text(m) != "  > Title" || m.LineMarker(0) != "> " {
		t.Fatalf("replace marker: %q", text(m))
	}
	m.ToggleLinePrefix("- [ ] ")
	if m.LineMarker(0) != "- [ ] " {
		t.Fatalf("task: %q", text(m))
	}
}

func TestInsertLink(t *testing.T) {
	m := model("see docs")
	m.SetSels([]Range{sel(0, 4, 0, 8)}, 0)
	m.InsertLink()
	if text(m) != "see [docs]()" || m.Sels[0].Head != (Pos{Col: 11}) {
		t.Fatalf("link: %q caret %+v", text(m), m.Sels[0].Head)
	}
	m = model("https://x.io")
	m.SetSels([]Range{sel(0, 0, 0, 12)}, 0)
	m.InsertLink()
	if text(m) != "[](https://x.io)" || m.Sels[0].Head != (Pos{Col: 1}) {
		t.Fatalf("url: %q caret %+v", text(m), m.Sels[0].Head)
	}
}
