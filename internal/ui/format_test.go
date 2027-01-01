package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"inks/internal/buffer"
	"inks/internal/settings"
)

func TestRunFormatter(t *testing.T) {
	out, err := runFormatter(`tr a-z A-Z; printf %s "$file"`, t.TempDir(), "/x/y.go", "abc\n", time.Second)
	if err != nil || out != "ABC\n/x/y.go" {
		t.Fatalf("ok case: %q %v", out, err)
	}
	if out, err := runFormatter(`cat >/dev/null`, "", "", "", time.Second); err != nil || out != "" {
		t.Fatalf("empty in, empty out should be fine: %q %v", out, err)
	}
	for _, c := range []struct{ name, cmd, want string }{
		{"failure", `echo "bad input" >&2; exit 3`, "bad input"},
		{"missing", `no-such-formatter-inks`, "not found"},
		{"empty output", `cat >/dev/null`, "printed nothing"},
	} {
		if out, err := runFormatter(c.cmd, "", "", "x\n", time.Second); err == nil || !strings.Contains(err.Error(), c.want) || out != "" {
			t.Errorf("%s: got %q, %v; want an error with %q", c.name, out, err, c.want)
		}
	}
	start := time.Now()
	// The child keeps stdout open: the whole process group has to go.
	_, err = runFormatter(`sleep 10 | cat`, "", "", "x\n", 300*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "took over") || time.Since(start) > 3*time.Second {
		t.Fatalf("timeout: %v after %v", err, time.Since(start))
	}
}

func TestFormatEdits(t *testing.T) {
	for _, c := range []struct{ cur, next string }{
		{"a\nb\nc\n", "a\nB\nc\n"},
		{"a\nb", "a\nb\n"},
		{"a\nb\n", "a\n"},
		{"x\n", "new\nx\n"},
		{"func  main(){\n}\n\n\n", "func main() {\n}\n"},
		{"héllo\nwörld", "hállo\nwörld\n"},
		{"", "a\n"},
		{"same\n", "same\n"},
	} {
		b := buffer.New(c.cur)
		b.Apply(formatEdits(0, c.cur, c.next), nil, buffer.ApplyOptions{})
		if got := b.Text("\n"); got != c.next {
			t.Errorf("%q → %q: got %q", c.cur, c.next, got)
		}
	}

	// Hunks are minimal, carets and selections on untouched text keep their
	// place, and it's one undo step.
	cur := "package main\nimport  \"fmt\"\n\nfunc main(){\n\tfmt.Println(\"hi\")\n}\n"
	next := "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n"
	edits := formatEdits(0, cur, next)
	for _, e := range edits {
		if e.End.Line >= 4 || len(edits) > 3 {
			t.Fatalf("want a few small edits above line 5, got %+v", edits)
		}
	}
	b := buffer.New(cur)
	caret := buffer.Range{Anchor: buffer.Pos{Line: 4, Col: 1}, Head: buffer.Pos{Line: 4, Col: 4}}
	sels := b.Apply(edits, []buffer.Range{caret}, buffer.ApplyOptions{Kind: "format"})
	if b.Slice(sels[0].Start(), sels[0].End()) != "fmt" || sels[0].Head.Line != 5 {
		t.Fatalf("selection moved: %+v", sels[0])
	}
	if _, ok := b.Undo(); !ok || b.Text("\n") != cur {
		t.Fatalf("one undo should restore the text: %q", b.Text("\n"))
	}

	// Inside a file: offsets start at the given line.
	doc := "keep\n" + cur
	b = buffer.New(doc)
	b.Apply(formatEdits(1, cur, next), nil, buffer.ApplyOptions{})
	if b.Text("\n") != "keep\n"+next {
		t.Fatalf("offset by a line: %q", b.Text("\n"))
	}
}

// formatTestApp has user settings in a temp profile with a squeeze-spaces
// formatter for Go, and dir as its folder.
func formatTestApp(t *testing.T, user string) (*App, string) {
	t.Setenv("INKS_USER_DATA", t.TempDir())
	s := settings.Load()
	if err := os.WriteFile(s.Path, []byte(user), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	return &App{Shared: &Shared{set: s}, folders: []string{dir}}, dir
}

const squeeze = `{"formatters": [{"syntax": ["Go"], "cmd": "tr -s ' '"}, {"syntax": ["Python"], "cmd": "exit 1"}]`

func TestFormatOnSave(t *testing.T) {
	a, dir := formatTestApp(t, squeeze+"}")
	open := func(text string) *Doc {
		d := newDoc(text, filepath.Join(dir, "x.go"), a.set, nil)
		a.docs, a.active = []*Doc{d}, 0
		return d
	}
	edit := func(d *Doc, text string) {
		e, _ := diffEdit(d.M.Buf, d.M.Buf.Text("\n"), text)
		d.M.Buf.Apply([]buffer.Edit{e}, d.M.Sels, buffer.ApplyOptions{})
	}

	// Clean when opened: formatted, as one undo step.
	d := open("a b\n")
	edit(d, "a  b\nc  d\n")
	if note := a.formatOnSave(d); note != "" || d.M.Buf.Text("\n") != "a b\nc d\n" {
		t.Fatalf("clean file: %q %q", note, d.M.Buf.Text("\n"))
	}
	if d.M.Buf.Undo(); d.M.Buf.Text("\n") != "a  b\nc  d\n" {
		t.Fatalf("undo: %q", d.M.Buf.Text("\n"))
	}

	// Not clean when opened: left alone, and saying why.
	d = open("a  b\n")
	edit(d, "a  b\nc  d\n")
	if note := a.formatOnSave(d); !strings.Contains(note, "wasn't formatted") || d.M.Buf.Text("\n") != "a  b\nc  d\n" {
		t.Fatalf("unclean file: %q %q", note, d.M.Buf.Text("\n"))
	}
	if a.formatStatus(d) != "Format on Save: Off" {
		t.Fatalf("status for an unclean file: %q", a.formatStatus(d))
	}
	// Format Document opts it in.
	if err := a.formatDoc(d, false); err != nil || d.M.Buf.Text("\n") != "a b\nc d\n" {
		t.Fatalf("format document: %v %q", err, d.M.Buf.Text("\n"))
	}

	// Format Selection: only the selected lines.
	d = open("a  b\nc  d\ne  f\n")
	d.M.SetSels([]buffer.Range{{Anchor: buffer.Pos{Line: 1, Col: 1}, Head: buffer.Pos{Line: 2, Col: 0}}}, 0)
	if err := a.formatDoc(d, true); err != nil || d.M.Buf.Text("\n") != "a  b\nc d\ne  f\n" {
		t.Fatalf("format selection: %v %q", err, d.M.Buf.Text("\n"))
	}

	// A new file counts as clean.
	d = open("")
	edit(d, "x  y\n")
	if a.formatOnSave(d); d.M.Buf.Text("\n") != "x y\n" {
		t.Fatalf("new file: %q", d.M.Buf.Text("\n"))
	}

	// Save Without Formatting skips once; the per-file switch until undone.
	d = open("a b\n")
	edit(d, "a  b\n")
	d.fmtSkip = true
	if a.formatOnSave(d); d.M.Buf.Text("\n") != "a  b\n" || d.fmtSkip {
		t.Fatalf("save without formatting: %q skip=%v", d.M.Buf.Text("\n"), d.fmtSkip)
	}
	d.fmtOff = true
	if a.formatOnSave(d); d.M.Buf.Text("\n") != "a  b\n" || a.formatStatus(d) != "Format on Save: Off" {
		t.Fatalf("off for this file: %q", d.M.Buf.Text("\n"))
	}

	// A failing formatter leaves the text as it was.
	d = newDoc("", filepath.Join(dir, "x.py"), a.set, nil)
	a.docs = []*Doc{d}
	edit(d, "x  =  1\n")
	d.fmtClean = 1
	a.set.Set("format_on_save_syntaxes", map[string]any{"python": true})
	if note := a.formatOnSave(d); !strings.Contains(note, "not formatted") || d.M.Buf.Text("\n") != "x  =  1\n" {
		t.Fatalf("failing formatter: %q %q", note, d.M.Buf.Text("\n"))
	}
}

func TestFormatSettings(t *testing.T) {
	a, dir := formatTestApp(t, `{"format_on_save_syntaxes": {"Markdown": true}}`)
	doc := func(name string) *Doc { return newDoc("", filepath.Join(dir, name), a.set, nil) }
	// Defaults: Go and Terraform on, others off; your entries merge per syntax.
	for name, want := range map[string]bool{"a.go": true, "a.tf": true, "a.md": true, "a.py": false, "a.sh": false} {
		if got := a.formatOnSaveEnabled(doc(name)); got != want {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
	// A project can turn it off, per syntax or entirely, but never on.
	os.WriteFile(filepath.Join(dir, ".inks-settings"), []byte(`{"format_on_save_syntaxes": {"go": false, "Python": true}}`), 0o644)
	if a.formatOnSaveEnabled(doc("a.go")) || a.formatOnSaveEnabled(doc("a.py")) || !a.formatOnSaveEnabled(doc("a.tf")) {
		t.Error("project per-syntax override")
	}
	os.WriteFile(filepath.Join(dir, ".inks-settings"), []byte("// off here\n{\"format_on_save\": false}"), 0o644)
	if a.formatOnSaveEnabled(doc("a.tf")) {
		t.Error("project master switch")
	}
	os.Remove(filepath.Join(dir, ".inks-settings"))
	a.set.Set("format_on_save", false)
	os.WriteFile(filepath.Join(dir, ".inks-settings"), []byte(`{"format_on_save": true}`), 0o644)
	if a.formatOnSaveEnabled(doc("a.go")) {
		t.Error("a project turned format on save on")
	}

	// Formatters: yours first, "" turns one off, prettier needs a config.
	if f, _, ok := a.formatterFor(doc("a.go")); !ok || !strings.Contains(f.Cmd, "gofmt") {
		t.Errorf("built-in Go formatter: %+v", f)
	}
	if _, _, ok := a.formatterFor(doc("a.js")); ok {
		t.Error("prettier without a config")
	}
	os.WriteFile(filepath.Join(dir, ".prettierrc"), []byte("{}"), 0o644)
	if f, root, ok := a.formatterFor(doc("a.js")); !ok || root != dir || !strings.Contains(f.Cmd, "prettier") {
		t.Errorf("prettier with a config: %+v %q", f, root)
	}
	a.set.Set("formatters", []any{map[string]any{"syntax": []any{"go"}, "cmd": ""}})
	if _, _, ok := a.formatterFor(doc("a.go")); ok {
		t.Error(`"cmd": "" should turn the Go formatter off`)
	}
}

// TestBuiltinFormatters runs the default commands for the formatters that
// are installed here.
func TestBuiltinFormatters(t *testing.T) {
	a, dir := formatTestApp(t, "{}")
	for _, c := range []struct{ file, tool, in, want string }{
		{"a.go", "gofmt", "package main\nfunc  main(){}\n", "package main\n\nfunc main() {}\n"},
		{"a.tf", "terraform", "resource \"a\" \"b\" {\nx=1\n}\n", "resource \"a\" \"b\" {\n  x = 1\n}\n"},
		{"a.sh", "shfmt", "if true;then\necho  hi\nfi\n", "if true; then\n\techo hi\nfi\n"},
	} {
		if _, err := runFormatter("command -v "+c.tool, "", "", "", time.Second); err != nil {
			t.Logf("%s isn't installed, skipping", c.tool)
			continue
		}
		d := newDoc(c.in, filepath.Join(dir, c.file), a.set, nil)
		if err := a.formatDoc(d, false); err != nil || d.M.Buf.Text("\n") != c.want {
			t.Errorf("%s: %v %q", c.file, err, d.M.Buf.Text("\n"))
		}
	}
}
