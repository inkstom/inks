package vault

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestParseLine(t *testing.T) {
	line := "see [[Note]], [[Folder/Other#Sec|shown]], ![[pic.png]] and [[Note#^abc]] `[[not a link]]` [t](../a%20b.md#Top) ![i](<img x.png>) [web](https://x.y) [[T\\|al]]"
	ls := ParseLine(line, 3)
	type got struct {
		Raw, Target, Sub, Alias string
		Wiki, Embed             bool
	}
	var g []got
	for _, l := range ls {
		g = append(g, got{l.Raw(line), l.Target, l.Sub, l.Alias, l.Wiki, l.Embed})
		if l.Line != 3 || line[l.Col] != '[' && line[l.Col] != '!' {
			t.Errorf("bad position %+v", l)
		}
	}
	want := []got{
		{"Note", "Note", "", "", true, false},
		{"Folder/Other", "Folder/Other", "Sec", "shown", true, false},
		{"pic.png", "pic.png", "", "", true, true},
		{"Note", "Note", "^abc", "", true, false},
		{"T", "T", "", "al", true, false},
		{"../a%20b.md", "../a b.md", "Top", "t", false, false},
		{"img x.png", "img x.png", "", "i", false, true},
	}
	if !reflect.DeepEqual(g, want) {
		t.Fatalf("got\n%+v\nwant\n%+v", g, want)
	}
}

func TestParse(t *testing.T) {
	text := "---\ntitle: x\naliases:\n  - First One\n  - \"Second\"\ntags: [a]\n---\n# Top\n\n```\n# not a heading [[Nope]]\n```\n## Sub heading ##\ntext [[Yes]]\n"
	p := Parse(text)
	if !reflect.DeepEqual(p.Aliases, []string{"First One", "Second"}) {
		t.Errorf("aliases %q", p.Aliases)
	}
	if len(p.Headings) != 2 || p.Headings[0].Text != "Top" || p.Headings[1].Text != "Sub heading" || p.Headings[1].Level != 2 || p.Headings[1].Line != 12 {
		t.Errorf("headings %+v", p.Headings)
	}
	if len(p.Links) != 1 || p.Links[0].Target != "Yes" {
		t.Errorf("links %+v", p.Links)
	}
	for _, c := range []struct {
		fm   string
		want []string
	}{
		{"aliases: [One, Two]", []string{"One", "Two"}},
		{"alias: Solo", []string{"Solo"}},
		{"Aliases: \"Quoted\"", []string{"Quoted"}},
		{"other: x", nil},
	} {
		if got := Parse("---\n" + c.fm + "\n---\nbody").Aliases; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q want %q", c.fm, got, c.want)
		}
	}
	if Parse("no frontmatter\naliases: x").Aliases != nil {
		t.Error("aliases outside frontmatter")
	}
}

// mkvault writes files (relative path → contents) and indexes them.
func mkvault(t testing.TB, files map[string]string) *Index {
	t.Helper()
	root := t.TempDir()
	for rel, text := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	x := New(root)
	x.Build()
	return x
}

func TestResolve(t *testing.T) {
	x := mkvault(t, map[string]string{
		"Home.md":                "",
		"a/Dup.md":               "",
		"a/b/Dup.md":             "",
		"c/Dup.md":               "",
		"c/Deep/Only.md":         "",
		"attachments/Pic.PNG":    "",
		"x/Report.pdf":           "",
		"Dup.md.txt":             "",
		"notes/Some Note.md":     "",
		"notes/sub/Relative.md":  "",
		".obsidian/Skip.md":      "",
		"node_modules/Hidden.md": "",
	})
	r := func(p string) string { return filepath.Join(x.Root, filepath.FromSlash(p)) }
	from := r("Home.md")
	for _, c := range []struct{ target, from, want string }{
		{"home", from, "Home.md"},                 // case-insensitive, .md optional
		{"Home.md", from, "Home.md"},              // .md given
		{"only", from, "c/Deep/Only.md"},          // name anywhere
		{"Deep/Only", from, "c/Deep/Only.md"},     // partial path
		{"c/deep/only", from, "c/Deep/Only.md"},   // full path
		{"Dup", from, "a/Dup.md"},                 // duplicates: shortest path, then alphabetical
		{"Dup", r("a/b/x.md"), "a/b/Dup.md"},      // …but the linking note's folder first
		{"b/Dup", from, "a/b/Dup.md"},             // a path disambiguates
		{"c/Dup", r("a/b/x.md"), "c/Dup.md"},      // exact path beats same folder
		{"pic.png", from, "attachments/Pic.PNG"},  // attachments by name anywhere
		{"Report.pdf", from, "x/Report.pdf"},      //
		{"Some Note", from, "notes/Some Note.md"}, // spaces
		{"./sub/Relative", r("notes/Some Note.md"), "notes/sub/Relative.md"},
		{"../Home", r("notes/Some Note.md"), "Home.md"},
		{"Skip", from, ""},   // dot folders aren't indexed
		{"Hidden", from, ""}, // nor node_modules
		{"Missing", from, ""},
		{"", from, "Home.md"}, // [[#Heading]] is this note
	} {
		got := x.Resolve(c.target, c.from)
		want := ""
		if c.want != "" {
			want = r(c.want)
		}
		if got != want {
			t.Errorf("Resolve(%q from %s) = %q, want %q", c.target, x.Rel(c.from), got, want)
		}
	}
	if got := x.LinkPath(r("c/Deep/Only.md")); got != "Only" {
		t.Errorf("LinkPath unique = %q", got)
	}
	if got := x.LinkPath(r("a/b/Dup.md")); got != "a/b/Dup" {
		t.Errorf("LinkPath duplicate = %q", got)
	}
	if got := x.LinkPath(r("attachments/Pic.PNG")); got != "Pic.PNG" {
		t.Errorf("LinkPath attachment = %q", got)
	}
}

func TestRoot(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "v", ".obsidian"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "v", "a", "b"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "w", "c"), 0o755)
	if got := Root(filepath.Join(root, "v", "a", "b", "n.md"), []string{root}); got != filepath.Join(root, "v") {
		t.Errorf(".obsidian root: %s", got)
	}
	if got := Root(filepath.Join(root, "w", "c", "n.md"), []string{root, filepath.Join(root, "w")}); got != filepath.Join(root, "w") {
		t.Errorf("workspace root: %s", got)
	}
}

func TestBacklinksAndNewNotePath(t *testing.T) {
	x := mkvault(t, map[string]string{
		"Target.md":          "# T\n[[#T]]\n",
		"a/One.md":           "x [[target]] y\n\n[see](../Target.md#T)\n",
		"b/Two.md":           "![[Target#T|alias]]\n[[Other]]\n",
		".obsidian/app.json": `{"newFileLocation": "folder", "newFileFolderPath": "00 Inbox"}`,
	})
	r := func(p string) string { return filepath.Join(x.Root, filepath.FromSlash(p)) }
	var got []string
	for _, b := range x.Backlinks(r("Target.md")) {
		got = append(got, fmt.Sprintf("%s:%d", x.Rel(b.Path), b.Link.Line))
	}
	if want := []string{"a/One.md:0", "a/One.md:2", "b/Two.md:0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("backlinks %q, want %q", got, want)
	}
	if got := x.NewNotePath("New Idea", r("b/Two.md")); got != r("00 Inbox/New Idea.md") {
		t.Errorf("new note in folder: %s", got)
	}
	if got := x.NewNotePath("deep/New", r("b/Two.md")); got != r("deep/New.md") {
		t.Errorf("new note with path: %s", got)
	}
	_ = os.Remove(r(".obsidian/app.json"))
	if got := x.NewNotePath("New", r("b/Two.md")); got != r("b/New.md") {
		t.Errorf("new note beside: %s", got)
	}
}

func TestRenameEdits(t *testing.T) {
	x := mkvault(t, map[string]string{
		"notes/Old Name.md":  "[self](../other/Far.md) [[Old Name#Top]]\n",
		"other/Far.md":       "[[Old Name]] [[old name|Alias]] ![[Old Name#Top|x]] [[notes/Old Name]] [[Old Name.md]] [[Unrelated]]\n[l](../notes/Old%20Name.md#Top) [m](<../notes/Old Name.md>)\n",
		"notes/Near.md":      "[n](Old%20Name.md) [[Old Name\\|t]]\n",
		"elsewhere/Taken.md": "",
	})
	r := func(p string) string { return filepath.Join(x.Root, filepath.FromSlash(p)) }
	old := r("notes/Old Name.md")
	rewrite := func(from, newPath string) string {
		data, _ := os.ReadFile(from)
		return Apply(string(data), x.RenameEdits(from, string(data), old, newPath))
	}
	// Same folder, new unique name.
	if got, want := rewrite(r("other/Far.md"), r("notes/New Name.md")),
		"[[New Name]] [[New Name|Alias]] ![[New Name#Top|x]] [[notes/New Name]] [[New Name.md]] [[Unrelated]]\n[l](../notes/New%20Name.md#Top) [m](<../notes/New Name.md>)\n"; got != want {
		t.Errorf("far:\n got %q\nwant %q", got, want)
	}
	if got, want := rewrite(r("notes/Near.md"), r("notes/New Name.md")), "[n](New%20Name.md) [[New Name\\|t]]\n"; got != want {
		t.Errorf("near:\n got %q\nwant %q", got, want)
	}
	// A name taken elsewhere: bare wikilinks become paths.
	if got, want := rewrite(r("notes/Near.md"), r("notes/Taken.md")), "[n](Taken.md) [[notes/Taken\\|t]]\n"; got != want {
		t.Errorf("taken:\n got %q\nwant %q", got, want)
	}
	// Moving the note to another folder fixes its own relative links too.
	if got, want := rewrite(old, r("archive/2026/Old Name.md")), "[self](../../other/Far.md) [[Old Name#Top]]\n"; got != want {
		t.Errorf("self:\n got %q\nwant %q", got, want)
	}
	if got := x.Linkers(old); len(got) != 3 {
		t.Errorf("linkers %q", got)
	}
}

func TestRefresh(t *testing.T) {
	x := mkvault(t, map[string]string{"a/One.md": "[[Two]]", "Two.md": "# Two"})
	r := func(p string) string { return filepath.Join(x.Root, filepath.FromSlash(p)) }
	later := time.Now().Add(2 * time.Second)
	_ = os.MkdirAll(r("new/deeper"), 0o755)
	_ = os.WriteFile(r("new/deeper/Three.md"), []byte("# Three"), 0o644)
	_ = os.Rename(r("Two.md"), r("a/Two renamed.md"))
	_ = os.WriteFile(r("a/One.md"), []byte("[[Three]]\n# Head"), 0o644)
	for _, p := range []string{"", "a", "new", "new/deeper", "a/One.md"} {
		_ = os.Chtimes(r(p), later, later)
	}
	if !x.Refresh() {
		t.Fatal("refresh saw no change")
	}
	if x.Resolve("Two", r("a/One.md")) != "" || x.Resolve("Two renamed", "") != r("a/Two renamed.md") || x.Resolve("Three", "") != r("new/deeper/Three.md") {
		t.Errorf("after refresh: %v", x.Entries())
	}
	if h := x.Headings(r("a/One.md")); len(h) != 1 || h[0].Text != "Head" {
		t.Errorf("edited note not re-read: %+v", h)
	}
	if len(x.Backlinks(r("new/deeper/Three.md"))) != 1 {
		t.Error("backlink to the new note missing")
	}
	if x.Refresh() {
		t.Error("second refresh saw changes")
	}
}

// TestIndexSpeed builds a synthetic 5,000-note vault and times indexing and
// the queries the editor runs while typing.
func TestIndexSpeed(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	root := t.TempDir()
	for i := range 5000 {
		dir := filepath.Join(root, fmt.Sprintf("f%02d", i%50), fmt.Sprintf("s%d", i%7))
		_ = os.MkdirAll(dir, 0o755)
		var sb strings.Builder
		fmt.Fprintf(&sb, "---\naliases: [Alias %d]\n---\n# Note %d\n\n", i, i)
		for j := range 30 {
			fmt.Fprintf(&sb, "Line %d mentions [[Note %d]] and [[Note %d#Heading %d|alias]] with text.\n## Heading %d\n", j, (i*7+j)%5000, (i+j)%5000, j, j)
		}
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("Note %d.md", i)), []byte(sb.String()), 0o644)
	}
	start := time.Now()
	x := New(root)
	x.Build()
	build := time.Since(start)
	start = time.Now()
	n := len(x.Entries())
	entries := time.Since(start)
	start = time.Now()
	bl := x.Backlinks(x.Resolve("Note 42", ""))
	back := time.Since(start)
	start = time.Now()
	changed := x.Refresh()
	refresh := time.Since(start)
	t.Logf("5000 notes: build %v, entries %v, backlinks %v (%d), idle refresh %v", build, entries, back, len(bl), refresh)
	if n != 5000 || len(bl) == 0 || changed {
		t.Fatalf("entries %d, backlinks %d, changed %v", n, len(bl), changed)
	}
	if build > 5*time.Second || back > time.Second {
		t.Errorf("too slow: build %v, backlinks %v", build, back)
	}
}

// TestRealVault indexes a copy of a real vault: INKS_VAULT=/path go test -run RealVault -v
func TestRealVault(t *testing.T) {
	root := os.Getenv("INKS_VAULT")
	if root == "" {
		t.Skip("INKS_VAULT not set")
	}
	start := time.Now()
	x := New(root)
	x.Build()
	build := time.Since(start)
	links, unresolved := 0, 0
	x.mu.RLock()
	for p, n := range x.notes {
		for _, l := range n.Links {
			links++
			if x.resolveLink(l, p) == "" {
				unresolved++
			}
		}
	}
	x.mu.RUnlock()
	resolveAll := time.Since(start) - build
	start = time.Now()
	x.Refresh()
	t.Logf("%d notes, %d links (%d unresolved): build %v, resolve all %v, idle refresh %v", len(x.Entries()), links, unresolved, build, resolveAll, time.Since(start))

	// Rename the most linked-to note in a throwaway copy (never in root)
	// and check every link still finds it.
	tmp := t.TempDir()
	if err := os.CopyFS(tmp, os.DirFS(root)); err != nil {
		t.Fatal(err)
	}
	y := New(tmp)
	y.Build()
	counts := map[string]int{}
	y.mu.RLock()
	for p, n := range y.notes {
		for _, l := range n.Links {
			if to := y.resolveLink(l, p); to != "" && to != p && isNote(to) {
				counts[to]++
			}
		}
	}
	y.mu.RUnlock()
	old, most := "", 0
	for p, c := range counts {
		if c > most || c == most && p < old {
			old, most = p, c
		}
	}
	renamed := filepath.Join(filepath.Dir(old), "Renamed "+filepath.Base(old))
	start = time.Now()
	edits, files := 0, 0
	type job struct {
		p    string
		text string
		e    []Edit
	}
	var jobs []job
	for _, f := range y.Linkers(old) {
		data, _ := os.ReadFile(f)
		if e := y.RenameEdits(f, string(data), old, renamed); len(e) > 0 {
			jobs = append(jobs, job{f, string(data), e})
			edits += len(e)
			files++
		}
	}
	plan := time.Since(start)
	if err := os.Rename(old, renamed); err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if err := os.WriteFile(j.p, []byte(Apply(j.text, j.e)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	z := New(tmp)
	z.Build()
	after := 0
	for _, r := range z.Backlinks(renamed) {
		if r.Path != renamed {
			after++
		}
	}
	t.Logf("renaming %s (%d links in): %d edits in %d notes planned in %v; %d links resolve to the new name", y.Rel(old), most, edits, files, plan, after)
	if after != most {
		t.Errorf("after the rename %d links resolve, want %d", after, most)
	}
}
