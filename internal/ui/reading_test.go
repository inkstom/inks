package ui

import "testing"

func TestParseMarkdown(t *testing.T) {
	src := "# Title\n\nSome **bold** and `code` with [a link](x.md).\n\n- one\n- [x] done\n\n> quoted\n\n```\nfn()\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |\n"
	bs := parseMarkdown([]byte(src))
	kinds := []int{mdHeading, mdPara, mdPara, mdPara, mdPara, mdCode, mdTable}
	if len(bs) != len(kinds) {
		t.Fatalf("got %d blocks: %+v", len(bs), bs)
	}
	for i, k := range kinds {
		if bs[i].kind != k {
			t.Fatalf("block %d kind %d, want %d", i, bs[i].kind, k)
		}
	}
	var bold, code, link bool
	for _, s := range bs[1].spans {
		bold = bold || (s.bold && s.text == "bold")
		code = code || (s.code && s.text == "code")
		link = link || (s.link == "x.md" && s.text == "a link")
	}
	if !bold || !code || !link {
		t.Fatalf("inline styles lost: %+v", bs[1].spans)
	}
	if bs[2].bullet != "•" || bs[2].indent != 1 || bs[3].spans[0].text != "☑ " {
		t.Fatalf("list: %+v %+v", bs[2], bs[3])
	}
	if bs[4].quote != 1 || bs[5].code[0] != "fn()" || len(bs[6].rows) != 2 || !bs[6].rows[0][0][0].bold {
		t.Fatalf("quote/code/table: %+v %+v %+v", bs[4], bs[5], bs[6])
	}
}
