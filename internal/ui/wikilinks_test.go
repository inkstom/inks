package ui

import (
	"os"
	"path/filepath"
	"testing"

	"inks/internal/vault"
)

func TestWikiSpans(t *testing.T) {
	// goldmark hands "[[Note|shown]]" over in pieces split at the brackets.
	in := []mdSpan{{text: "see "}, {text: "["}, {text: "[Note|shown]"}, {text: "]"}, {text: " and "}, {text: "![[pic.png]]"}, {text: "[[x]]", code: true}}
	out := wikiSpans(in)
	want := []mdSpan{{text: "see "}, {text: "shown", link: "[[Note|shown]]"}, {text: " and "}, {text: "pic.png", link: "[[pic.png]]", embed: true}, {text: "[[x]]", code: true}}
	if len(out) != len(want) {
		t.Fatalf("got %+v", out)
	}
	for i := range want {
		if out[i] != want[i] {
			t.Errorf("span %d: got %+v want %+v", i, out[i], want[i])
		}
	}
	if got := wikiLabel(vault.ParseLine("[[Note#Part]]", 0)[0]); got != "Note > Part" {
		t.Errorf("label %q", got)
	}
}

func TestParseMarkdownVault(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) string {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(text), 0o644)
		return p
	}
	mainText := "Intro [[Embedded|see]] and [[Missing]].\n\n![[pic.png]]\n\n![[Embedded#Part]]\n\n# Head\n"
	main := write("Main.md", mainText)
	write("sub/Embedded.md", "# E\nnot shown\n## Part\npart text ![[Main]]\n# Other\nnot shown\n")
	pic := write("attachments/pic.png", "")
	x := vault.New(root)
	x.Build()
	res := &mdResolver{a: &App{Shared: &Shared{}}, x: x, from: main}
	bs := parseMarkdownWith([]byte(mainText), res, 0)
	// Intro para, image, embed title, embedded heading + para, Head.
	if len(bs) != 6 {
		t.Fatalf("got %d blocks: %+v", len(bs), bs)
	}
	if bs[0].spans[1].link != "[[Embedded|see]]" || bs[0].spans[1].text != "see" {
		t.Errorf("wikilink span: %+v", bs[0].spans)
	}
	if bs[1].kind != mdImage || bs[1].img != pic {
		t.Errorf("image embed: %+v", bs[1])
	}
	if bs[2].quote != 1 || bs[2].spans[0].text != "Embedded" {
		t.Errorf("embed title: %+v", bs[2])
	}
	if bs[3].kind != mdHeading || bs[3].quote != 1 || bs[3].spans[0].text != "Part" {
		t.Errorf("embedded section heading: %+v", bs[3])
	}
	// One level deep: the embed inside the embed stays a link.
	if last := bs[4].spans[len(bs[4].spans)-1]; bs[4].quote != 1 || last.link != "[[Main]]" {
		t.Errorf("nested embed: %+v", bs[4])
	}
	if bs[5].kind != mdHeading || bs[5].line != 6 {
		t.Errorf("source line of # Head: %+v", bs[5])
	}
	v := &mdView{marks: [][2]int{{0, 10}, {4, 50}, {6, 90}}}
	if v.yOfLine(2) != 30 || v.yOfLine(0) != 0 || v.yOfLine(9) != 90 {
		t.Errorf("yOfLine: %d %d %d", v.yOfLine(2), v.yOfLine(0), v.yOfLine(9))
	}
}

func TestSection(t *testing.T) {
	text := "# A\na\n## B\nb\n### C\nc\n## D\nd line ^blk\n"
	if got := section(text, "B"); got != "## B\nb\n### C\nc" {
		t.Errorf("section B: %q", got)
	}
	if got := section(text, "A#D"); got != "## D\nd line ^blk\n" {
		t.Errorf("section D: %q", got)
	}
	if got := section(text, "^blk"); got != "d line" {
		t.Errorf("block: %q", got)
	}
}
