package ui

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/io/key"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"inks/internal/buffer"
	"inks/internal/linediff"
	"inks/internal/macmenu"
	"inks/internal/remote"
	"inks/internal/settings"
	"inks/internal/update"
	"inks/internal/vault"
)

// Snapshot renders the current UI off-screen into a PNG.
func (a *App) Snapshot(path string, w, h int, scale float32) error {
	win, err := headless.NewWindow(w, h)
	if err != nil {
		return err
	}
	defer win.Release()
	ops := new(op.Ops)
	gtx := layout.Context{Ops: ops, Constraints: layout.Exact(image.Pt(w, h)), Metric: unit.Metric{PxPerDp: scale, PxPerSp: scale}, Now: time.Now()}
	saved := a.gtx
	a.gtx = gtx
	a.drawUI(gtx)
	a.gtx = saved
	if err := win.Frame(ops); err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := win.Screenshot(img); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

// TestHooks runs scripted steps inside the live window, one per frame, and
// reports results on stdout (INKS_SELFTEST=1).
type TestHooks struct {
	steps  []func(a *App) error
	i      int
	passed int
	failed []string
	wait   int
	tries  int
}

var menuDump chan string

const selftestPlugin = `import inks
import inks_plugin


class SelftestInsertCommand(inks_plugin.TextCommand):
    def run(self, edit, text=""):
        for r in self.view.sel():
            self.view.insert(edit, r.begin(), text)
        found = self.view.find("beta", 0)
        self.view.add_regions("selftest", [found], "invalid", flags=inks.DRAW_SQUIGGLY_UNDERLINE | inks.DRAW_NO_FILL)
        self.view.set_status("selftest", "size %d" % self.view.size())


class SelftestListener(inks_plugin.EventListener):
    def on_query_completions(self, view, prefix, locations):
        return [["fooFromPlugin\tplugin", "fooFromPlugin"]]
`

// errWait makes a step run again on the next frame (for background work).
var errWait = fmt.Errorf("wait")

func (t *TestHooks) frame(a *App) {
	if t.wait > 0 {
		t.wait--
		a.win.Invalidate()
		return
	}
	if t.i >= len(t.steps) {
		if len(t.failed) > 0 {
			fmt.Printf("[selftest] FAIL %d checks failed:\n  %s\n", len(t.failed), strings.Join(t.failed, "\n  "))
			for _, l := range a.console {
				fmt.Println("[console]", l.text)
			}
			os.Exit(1)
		}
		fmt.Printf("[selftest] %d checks passed\n", t.passed)
		if shot := os.Getenv("INKS_SNAPSHOT"); shot != "" {
			snapshotScenes(a, shot)
		}
		os.Exit(0)
	}
	err := t.steps[t.i](a)
	if err == errWait && t.tries < 300 {
		t.tries++
		a.win.Invalidate()
		return
	}
	t.tries = 0
	if err != nil {
		t.failed = append(t.failed, fmt.Sprintf("step %d: %v", t.i+1, err))
	} else {
		t.passed++
	}
	t.i++
	t.wait = 1 // let a frame render between steps
	a.win.Invalidate()
}

func expect(cond bool, format string, args ...any) error {
	if cond {
		return nil
	}
	return fmt.Errorf(format, args...)
}

// SelfTest returns the built-in end-to-end checks.
func SelfTest(dir string) *TestHooks {
	file := dir + "/main.tf"
	_ = os.WriteFile(file, []byte("resource \"b\" \"x\" {\n  y = 2\n}\n\nresource \"a\" \"y\" {\n  long_name = 1\n  z = 3\n}\n"), 0o644)
	return &TestHooks{steps: append([]func(a *App) error{
		func(a *App) error {
			d := a.openPath(file)
			return expect(d != nil && d.Lang == "Terraform", "open + detect: %+v", d)
		},
		func(a *App) error {
			d := a.doc()
			return expect(d.hl.Version() > 0 && len(d.hl.Line(0)) > 0, "highlighting not ready")
		},
		func(a *App) error {
			a.run("sort_blocks", nil)
			return expect(strings.HasPrefix(a.doc().M.Buf.Text("\n"), "resource \"a\""), "sort blocks: %q", a.doc().M.Buf.Line(0))
		},
		func(a *App) error {
			d := a.doc()
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 1, Col: 2})}, 0)
			a.run("align_equals", nil)
			return expect(d.M.Buf.Line(1) == "  long_name = 1" && d.M.Buf.Line(2) == "  z         = 3", "align: %q / %q", d.M.Buf.Line(1), d.M.Buf.Line(2))
		},
		func(a *App) error {
			d := a.doc()
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{})}, 0)
			a.run("find_under_expand", nil)
			a.run("find_under_expand", nil)
			return expect(len(d.M.Sels) == 2, "cmd+d: %d selections", len(d.M.Sels))
		},
		func(a *App) error {
			d := a.doc()
			d.M.Insert("data")
			return expect(strings.Count(d.M.Buf.Text("\n"), "data \"") == 2 && d.Dirty(), "multi-cursor typing: %q", d.M.Buf.Text("\n"))
		},
		func(a *App) error {
			a.run("undo", nil)
			return expect(strings.Count(a.doc().M.Buf.Text("\n"), "resource") == 2, "undo")
		},
		func(a *App) error {
			a.run("show_find_panel", nil)
			a.find.find.SetText(`resource :[t] :[n] {:[body]}`)
			a.find.opts["structural"] = true
			return expect(a.find.visible && len(a.find.allMatches(a.doc())) == 2, "structural find: %d", len(a.find.allMatches(a.doc())))
		},
		func(a *App) error {
			a.find.repl.SetText(`module :[n] {:[body]}`)
			a.find.replaceAll()
			return expect(strings.HasPrefix(a.doc().M.Buf.Line(0), `module "y"`), "structural replace: %q", a.doc().M.Buf.Line(0))
		},
		func(a *App) error {
			a.run("escape", nil)
			a.run("show_overlay_command_palette", nil)
			return expect(a.quick.visible, "palette not visible")
		},
		func(a *App) error {
			a.quick.editor.SetText("upper")
			return nil
		},
		func(a *App) error {
			ok := len(a.quick.items) > 0 && a.quick.items[0].Caption == "Convert Case: Upper Case"
			a.quick.cancel()
			return expect(ok, "palette match: %+v", firstCaption(a.quick.items))
		},
		func(a *App) error {
			a.run("save", nil)
			data, _ := os.ReadFile(file)
			return expect(strings.HasPrefix(string(data), `module "y"`) && !a.doc().Dirty(), "save: %q", string(data))
		},
		func(a *App) error {
			a.addFolder(dir)
			a.showSidebar = true
			items := a.gotoFiles("main")
			return expect(len(items) > 0 && items[0].Caption == "main.tf", "goto anything: %+v", firstCaption(items))
		},
		// Find in files: search, skip one match, replace on disk, undo.
		func(a *App) error {
			_ = os.WriteFile(dir+"/a.tf", []byte("foo foo\n"), 0o644)
			_ = os.MkdirAll(dir+"/b", 0o755)
			_ = os.WriteFile(dir+"/b/c.tf", []byte("x = foo\n"), 0o644)
			_ = os.WriteFile(dir+"/notes.md", []byte("foo\n"), 0o644)
			a.run("show_find_in_files", nil)
			a.search.find.SetText("foo")
			a.search.exclude.SetText("*.md")
			a.search.start()
			return expect(a.sideMode == "search", "search view not shown")
		},
		func(a *App) error {
			s := a.search
			if s.running {
				return errWait
			}
			return expect(s.total == 3 && len(s.files) == 2 && s.files[0].rel == "a.tf", "find in files: %d results in %d files", s.total, len(s.files))
		},
		func(a *App) error {
			s := a.search
			s.files[0].matches[1].excluded = true
			s.repl.SetText("bar")
			s.replace(nil, -1, false)
			x, _ := os.ReadFile(dir + "/a.tf")
			y, _ := os.ReadFile(dir + "/b/c.tf")
			z, _ := os.ReadFile(dir + "/notes.md")
			return expect(string(x) == "bar foo\n" && string(y) == "x = bar\n" && string(z) == "foo\n", "replace in files: %q %q %q", x, y, z)
		},
		func(a *App) error {
			if a.search.running {
				return errWait
			}
			a.search.undoReplace()
			x, _ := os.ReadFile(dir + "/a.tf")
			y, _ := os.ReadFile(dir + "/b/c.tf")
			return expect(string(x) == "foo foo\n" && string(y) == "x = foo\n", "undo replace: %q %q", x, y)
		},
		func(a *App) error {
			// Open files are searched and replaced in the editor, not on disk.
			if a.search.running {
				return errWait
			}
			d := a.openPath(dir + "/b/c.tf")
			d.M.SetSels([]buffer.Range{buffer.Cursor(d.M.Buf.EndPos())}, 0)
			d.M.Insert("foo again")
			a.search.start()
			return nil
		},
		func(a *App) error {
			s := a.search
			if s.running {
				return errWait
			}
			if s.total != 4 {
				return fmt.Errorf("unsaved doc search: %d", s.total)
			}
			s.replace(nil, -1, false)
			d := a.doc()
			disk, _ := os.ReadFile(dir + "/b/c.tf")
			return expect(d.M.Buf.Text("\n") == "x = bar\nbar again" && string(disk) == "x = foo\n", "replace in open doc: %q / disk %q", d.M.Buf.Text("\n"), disk)
		},
		func(a *App) error {
			// Changes made by other programs are picked up.
			d := a.openPath(dir + "/a.tf")
			_ = os.WriteFile(dir+"/a.tf", []byte("changed outside\n"), 0o644)
			later := time.Now().Add(time.Minute)
			_ = os.Chtimes(dir+"/a.tf", later, later)
			a.checkDisk()
			return expect(d.M.Buf.Line(0) == "changed outside" && !d.Dirty(), "reload from disk: %q", d.M.Buf.Line(0))
		},
		func(a *App) error {
			// Git gutter: commit a file, change it, and wait for the marks.
			repo := dir + "/repo"
			_ = os.MkdirAll(repo, 0o755)
			_ = os.WriteFile(repo+"/g.txt", []byte("one\ntwo\nthree\nfour\n"), 0o644)
			for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "x"}} {
				if _, err := git(repo, args...); err != nil {
					return fmt.Errorf("git %v: %v", args, err)
				}
			}
			d := a.openPath(repo + "/g.txt")
			d.M.Buf.Apply([]buffer.Edit{{Start: buffer.Pos{Line: 1}, End: buffer.Pos{Line: 1, Col: 3}, Text: "TWO"}, {Start: buffer.Pos{Line: 3}, End: buffer.Pos{Line: 3}, Text: "new\n"}}, nil, buffer.ApplyOptions{})
			return nil
		},
		func(a *App) error {
			d := a.doc()
			a.updateGitMarks(d)
			if len(d.gitMarks) != d.M.Buf.LineCount() || d.gitMarksVer != d.M.Buf.Version() {
				return errWait
			}
			mk := d.gitMarks
			return expect(mk[0] == linediff.None && mk[1] == linediff.Modified && mk[3] == linediff.Added, "git marks: %v", mk)
		},
		func(a *App) error {
			a.refreshGit()
			return nil
		},
		func(a *App) error {
			if a.git.busy {
				return errWait
			}
			_, onDisk := a.git.status[dir+"/repo/g.txt"]
			br := a.gitBranchFor(a.doc())
			return expect(br != "" && !onDisk, "git status: branch %q, status %v", br, a.git.status)
		},
		// Blame, Open Changes and hunk actions on the same file.
		// NOTE: added without a GUI run; not yet run by make selftest.
		func(a *App) error {
			d := a.doc()
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{})}, 0)
			d.blink = time.Now().Add(-time.Second)
			c, ok := a.blameAt(d, 0)
			if !ok {
				return errWait
			}
			nc, ok2 := a.blameAt(d, 1)
			return expect(c.Author == "t" && c.Summary == "x" && ok2 && nc.Uncommitted(), "blame: %+v / %+v", c, nc)
		},
		func(a *App) error {
			// Drawn once the caret rests.
			if d := a.doc(); d.gx.blameRect.Empty() {
				d.blink = time.Now().Add(-time.Second)
				return errWait
			}
			return nil
		},
		func(a *App) error {
			a.stageChange(a.doc(), 3) // the added "new" line
			return nil
		},
		func(a *App) error {
			out, _ := git(dir+"/repo", "diff", "--cached")
			if !strings.Contains(out, "+new") {
				return errWait
			}
			return expect(!strings.Contains(out, "TWO"), "staged more than the change:\n%s", out)
		},
		func(a *App) error {
			d := a.doc()
			a.revertChange(d, 1)
			if d.M.Buf.Line(1) != "two" {
				return fmt.Errorf("revert change: %q", d.M.Buf.Line(1))
			}
			a.run("undo", nil)
			return expect(d.M.Buf.Line(1) == "TWO", "undo revert: %q", d.M.Buf.Line(1))
		},
		func(a *App) error {
			d := a.doc()
			a.run("git_open_changes", nil)
			r := a.doc()
			if r == d || r.gx.diff == nil || len(a.groups) != 2 {
				return fmt.Errorf("open changes: %d groups, diff view %v", len(a.groups), r.gx.diff != nil)
			}
			l := r.gx.diff.peer
			ok := l.M.Buf.LineCount() == r.M.Buf.LineCount() && l.M.Buf.Line(1) == "two" && r.M.Buf.Line(1) == "TWO" &&
				l.M.Buf.Line(3) == "" && r.M.Buf.Line(3) == "new" && r.M.MainSel().Head.Line == 1 && r.M.ReadOnly && l.M.ReadOnly
			a.run("git_next_change", nil)
			next := r.M.MainSel().Head.Line
			a.closeDocs([]*Doc{l, r})
			a.setLayout("single")
			a.activate(d)
			return expect(ok && next == 3, "open changes: left %q right %q next %d", l.M.Buf.Text("\n"), r.M.Buf.Text("\n"), next)
		},
		func(a *App) error {
			a.showCommit(a.doc(), 0)
			return nil
		},
		func(a *App) error {
			c := a.doc()
			if !strings.HasPrefix(c.Name, "commit ") {
				return errWait
			}
			ok := c.M.ReadOnly && strings.Contains(c.M.Buf.Text("\n"), "+one")
			a.closeDoc(a.active, nil)
			return expect(ok, "show commit: %q", c.M.Buf.Text("\n"))
		},
		func(a *App) error {
			a.run("git_stage_file", nil) // saves first
			return nil
		},
		func(a *App) error {
			out, _ := git(dir+"/repo", "diff", "--cached")
			if !strings.Contains(out, "+TWO") {
				return errWait
			}
			return expect(!a.doc().Dirty(), "stage file left unsaved changes")
		},
		func(a *App) error {
			a.run("git_toggle_inline_blame", nil)
			off := !a.set.Bool("git_blame_inline")
			a.run("git_toggle_inline_blame", nil)
			return expect(off && a.set.Bool("git_blame_inline"), "toggle inline blame")
		},
		func(a *App) error {
			// Outside a repository the git commands only say so.
			d := a.openPath(dir + "/a.tf")
			a.run("git_open_changes", nil)
			return expect(a.doc() == d && len(a.groups) == 1 && strings.Contains(a.status, "Not in a git repository"), "outside a repo: %q", a.status)
		},
		func(a *App) error {
			// Word wrap: a long line takes several rows; ↓ moves by row.
			d := a.newDoc("short\n"+strings.Repeat("wrap me please ", 40)+"\nend", "")
			v := true
			d.wrapOverride = &v
			g := a.geom(a.gtx, d)
			if g.rows.total() <= 3 {
				return fmt.Errorf("wrap rows: %d", g.rows.total())
			}
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 1, Col: 0})}, 0)
			a.moveRows(d, 1, false)
			h := d.M.MainSel().Head
			return expect(h.Line == 1 && h.Col > 0, "row move: %+v", h)
		},
		func(a *App) error {
			// Build: a Go module with a compile error; ⌘B, then F4 jumps to it.
			mod := dir + "/gomod"
			_ = os.MkdirAll(mod, 0o755)
			_ = os.WriteFile(mod+"/go.mod", []byte("module x\n\ngo 1.21\n"), 0o644)
			_ = os.WriteFile(mod+"/main.go", []byte("package main\n\nfunc main() {\n\tundefinedThing()\n}\n"), 0o644)
			d := a.openPath(mod + "/main.go")
			names := []string{}
			for _, b := range a.buildsFor(d) {
				names = append(names, b.Name)
			}
			if len(names) == 0 || names[0] != "Go: Build" {
				return fmt.Errorf("builds for go: %v", names)
			}
			a.run("build", nil)
			return expect(a.output.visible && a.output.running, "build did not start: %+v", a.output.lines)
		},
		func(a *App) error {
			if a.output.running {
				return errWait
			}
			d := a.doc()
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{})}, 0)
			a.run("next_result", nil)
			h := d.M.MainSel().Head
			var text []string
			for _, l := range a.output.lines {
				text = append(text, l.text)
			}
			return expect(h.Line == 3 && h.Col == 1, "build error jump: %+v\n%s", h, strings.Join(text, "\n"))
		},
		func(a *App) error {
			// Split layout: move the active file to a second column.
			n := len(a.allDocs())
			d := a.doc()
			a.run("move_to_group", map[string]any{"group": 1.0})
			if a.layoutName != "columns_2" || a.focus != 1 || a.doc() != d || len(a.allDocs()) != n {
				return fmt.Errorf("move to group: layout %s focus %d docs %d/%d", a.layoutName, a.focus, len(a.allDocs()), n)
			}
			a.run("focus_group", map[string]any{"group": 0.0})
			return expect(a.focus == 0 && a.doc() != d && a.isOpen(d), "focus group 0")
		},
		func(a *App) error {
			// Opening a file shown in another group switches to it.
			d := a.groups[1].docs[0]
			a.openPath(d.Path)
			if a.focus != 1 || a.doc() != d {
				return fmt.Errorf("open in other group: focus %d", a.focus)
			}
			n := len(a.allDocs())
			a.run("set_layout", map[string]any{"layout": "single"})
			return expect(len(a.groups) == 1 && len(a.allDocs()) == n, "back to single: %d groups, %d docs", len(a.groups), len(a.allDocs()))
		},
		func(a *App) error {
			// Preview tabs: a second preview replaces the first; editing keeps it.
			for _, f := range []string{"p1.txt", "p2.txt", "p3.txt"} {
				_ = os.WriteFile(dir+"/"+f, []byte(f+"\n"), 0o644)
			}
			n := len(a.docs)
			a.openPreview(dir + "/p1.txt")
			a.openPreview(dir + "/p2.txt")
			if len(a.docs) != n+1 && !a.isOpen(a.doc()) {
				return fmt.Errorf("preview replace: %d → %d", n, len(a.docs))
			}
			for _, d := range a.docs {
				if strings.HasSuffix(d.Path, "p1.txt") {
					return fmt.Errorf("first preview still open")
				}
			}
			d := a.doc()
			d.M.Insert("x")
			a.afterEdit(d)
			a.openPreview(dir + "/p3.txt")
			return expect(a.isOpen(d) && !d.preview && a.doc().preview, "preview kept after edit")
		},
		func(a *App) error {
			// Python plugins: write one into Packages/User and start the host.
			user := filepath.Join(settings.DataDir(), "Packages", "User")
			_ = os.MkdirAll(user, 0o755)
			_ = os.WriteFile(filepath.Join(user, "selftest_plugin.py"), []byte(selftestPlugin), 0o644)
			d := a.newDoc("alpha beta\ngamma", "")
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 1, Col: 5})}, 0)
			a.py.start()
			return expect(a.py.started, "plugin host did not start: %s", a.py.failed)
		},
		func(a *App) error {
			if !a.py.ready || a.py.commands["selftest_insert"] == "" {
				return errWait
			}
			a.run("selftest_insert", map[string]any{"text": "!"})
			return nil
		},
		func(a *App) error {
			d := a.doc()
			if !strings.Contains(d.M.Buf.Text("\n"), "gamma!") {
				return errWait
			}
			rs := d.regions["selftest"]
			if rs == nil || len(rs.ranges) != 1 || d.M.Buf.Slice(rs.ranges[0].Start(), rs.ranges[0].End()) != "beta" {
				return fmt.Errorf("plugin regions: %+v", rs)
			}
			return expect(d.status["selftest"] == "size 17", "plugin status: %q", d.status["selftest"])
		},
		func(a *App) error {
			// Plugin completions join buffer words.
			d := a.doc()
			d.M.SetSels([]buffer.Range{buffer.Cursor(d.M.Buf.EndPos())}, 0)
			d.M.Insert(" fo")
			a.complete.afterType(d, "o")
			return nil
		},
		func(a *App) error {
			c := a.complete
			for _, it := range c.items {
				if it.label == "fooFromPlugin" {
					c.index = 0
					for i, x := range c.items {
						if x.label == "fooFromPlugin" {
							c.index = i
						}
					}
					c.accept()
					line := a.doc().M.Buf.Line(1)
					return expect(strings.HasSuffix(line, " fooFromPlugin"), "accept completion: %q", line)
				}
			}
			return errWait
		},
		func(a *App) error {
			// Undo: the completion, the typing, then the plugin edit.
			d := a.doc()
			a.run("undo", nil)
			a.run("undo", nil)
			if t := d.M.Buf.Text("\n"); t != "alpha beta\ngamma!" {
				return fmt.Errorf("undo typing: %q", t)
			}
			a.run("undo", nil)
			return expect(d.M.Buf.Text("\n") == "alpha beta\ngamma", "undo plugin edit: %q", d.M.Buf.Text("\n"))
		},
		func(a *App) error {
			a.py.eval("print(6 * 7, view.size())")
			return nil
		},
		func(a *App) error {
			for _, l := range a.console {
				if l.text == "42 16" {
					return nil
				}
			}
			return errWait
		},
		func(a *App) error {
			// Folding: the block under the caret collapses to its header.
			d := a.newDoc("func a() {\n\tx := 1\n\ty := 2\n}\n\nfunc b() {\n\tz()\n}\n", "")
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 1, Col: 2})}, 0)
			a.run("fold", nil)
			g := a.geom(a.gtx, d)
			if g.rows.total() != d.M.Buf.LineCount()-2 || d.M.MainSel().Head.Line != 0 {
				return fmt.Errorf("fold: %d rows for %d lines, caret %+v, folds %+v", g.rows.total(), d.M.Buf.LineCount(), d.M.MainSel().Head, d.folds)
			}
			if l, _ := g.rows.lineOfRow(1); l != 3 {
				return fmt.Errorf("row after fold shows line %d", l)
			}
			a.run("fold_by_level", map[string]any{"level": 1.0})
			if len(d.folds) != 2 {
				return fmt.Errorf("fold level 1: %+v", d.folds)
			}
			a.run("unfold_all", nil)
			return expect(len(d.folds) == 0 && a.geom(a.gtx, d).rows.total() == d.M.Buf.LineCount(), "unfold all")
		},
		func(a *App) error {
			// Bookmarks follow edits; F2 cycles through them.
			d := a.doc()
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 5})}, 0)
			a.run("toggle_bookmark", nil)
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 1})}, 0)
			a.run("toggle_bookmark", nil)
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{})}, 0)
			d.M.Insert("// new\n")
			a.run("next_bookmark", nil)
			first := d.M.MainSel().Head.Line
			a.run("next_bookmark", nil)
			second := d.M.MainSel().Head.Line
			return expect(first == 2 && second == 6, "bookmarks: %d %d (%+v)", first, second, d.bookmarks)
		},
		func(a *App) error {
			// Macros: record typing and a command, play it back on another line.
			d := a.doc()
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 0})}, 0)
			a.run("toggle_record_macro", nil)
			a.recordText("> ")
			d.M.Insert("> ")
			a.run("upper_case", nil)
			a.editorKey(d, key.Event{Name: key.NameDownArrow, State: key.Press})
			a.run("toggle_record_macro", nil)
			before := d.M.MainSel().Head.Line
			a.run("run_macro", nil)
			return expect(len(a.macro) == 3 && strings.Contains(d.M.Buf.Line(before), "> ") && d.M.MainSel().Head.Line == before+1, "macro: %d steps, line %q", len(a.macro), d.M.Buf.Line(before))
		},
		func(a *App) error {
			// Jump back returns to where a big move started.
			d := a.doc()
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 1})}, 0)
			a.noteJumps()
			long := a.newDoc(strings.Repeat("x\n", 100), "")
			long.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 80})}, 0)
			a.noteJumps()
			a.run("jump_back", nil)
			return expect(a.doc() == d && d.M.MainSel().Head.Line == 1, "jump back: doc %v line %d", a.doc() == d, a.doc().M.MainSel().Head.Line)
		},
		func(a *App) error {
			// The side bar toggles even with no folder open.
			folders := a.folders
			a.folders = nil
			a.sideMode = "folders"
			a.setSidebar(false)
			a.run("toggle_side_bar", nil)
			on := a.sidebarVisible()
			a.run("toggle_side_bar", nil)
			off := !a.sidebarVisible()
			a.run("show_folders", nil)
			shown := a.sidebarVisible()
			a.reloadSettings() // must not reset it
			kept := a.sidebarVisible()
			a.folders = folders
			return expect(on && off && shown && kept, "side bar toggles: %v %v %v %v", on, off, shown, kept)
		},
		func(a *App) error {
			// ⌥⌘R / ⌥⌘B toggle regex and structural search (exclusive).
			a.run("show_find_panel", nil)
			a.run("toggle_regex", nil)
			r1 := a.find.opts["regex"]
			a.run("toggle_structural", nil)
			ok := r1 && !a.find.opts["regex"] && a.find.opts["structural"]
			a.run("toggle_structural", nil)
			a.run("hide_panel", nil)
			return expect(ok, "find toggles: %v", a.find.opts)
		},
		func(a *App) error {
			// Escape and the close command dismiss the find panel.
			a.run("show_find_panel", nil)
			a.run("escape", nil)
			if a.find.visible {
				return fmt.Errorf("escape left the find panel open")
			}
			a.run("show_replace_panel", nil)
			a.run("hide_panel", nil)
			return expect(!a.find.visible, "hide_panel left the find panel open")
		},
		func(a *App) error {
			// Multiple windows: File › New Window opens a second, focused one.
			before := len(a.windows)
			a.run("new_window", nil)
			if len(a.windows) != before+1 || a.focused == a {
				return fmt.Errorf("new window: %d → %d windows", before, len(a.windows))
			}
			a.focused = a
			// Keep this window in front: Gio stops drawing a covered window,
			// and these steps run in its frames.
			a.perform(system.ActionRaise)
			return nil
		},
		func(a *App) error {
			// Open in New Window moves the tab; opening the file again from the
			// first window shows it where it is instead of opening a copy.
			p := dir + "/moved.txt"
			_ = os.WriteFile(p, []byte("moved\n"), 0o644)
			d := a.openPath(p)
			n := len(a.windows)
			a.moveToNewWindow(d, false)
			if a.isOpen(d) || len(a.windows) != n+1 {
				return fmt.Errorf("move to new window: still here %v, %d windows", a.isOpen(d), len(a.windows))
			}
			other := a.ownerOf(d)
			if other == nil || other == a || other.doc() != d {
				return fmt.Errorf("moved doc not active in the new window")
			}
			a.perform(system.ActionRaise)
			count := len(a.allDocs())
			got := a.openPath(p)
			return expect(got == d && len(a.allDocs()) == count, "reopen should find the other window's tab (copies: %d→%d)", count, len(a.allDocs()))
		},
		func(a *App) error {
			// Dragging a tab within the bar reorders it.
			a.focused = a
			x := a.newDoc("x", "")
			y := a.newDoc("y", "")
			z := a.newDoc("z", "")
			a.moveTab(z, a.focus, a.indexOf(x))
			if a.indexOf(z) != a.indexOf(x)-1 || a.indexOf(y) != a.indexOf(x)+1 {
				return fmt.Errorf("reorder: x=%d y=%d z=%d", a.indexOf(x), a.indexOf(y), a.indexOf(z))
			}
			// Dropping it outside the window tears it off into a new window.
			n := len(a.windows)
			a.dropTab(&tabDrag{doc: y, group: a.focus, pos: image.Pt(-200, -200)})
			a.perform(system.ActionRaise)
			return expect(!a.isOpen(y) && len(a.windows) == n+1 && a.ownerOf(y) != nil, "tear off: %d windows", len(a.windows))
		},
		func(a *App) error {
			// Closing windows without unsaved files needs no questions.
			a.focused = a
			for _, w := range a.windows {
				if w != a && !w.hasUnsaved() {
					w.closeWindow()
				}
			}
			return nil
		},
		func(a *App) error {
			if len(a.windows) > 1 {
				a.perform(system.ActionRaise)
				return errWait
			}
			return expect(a.windows[0] == a && a.active >= 0, "windows left: %d", len(a.windows))
		},
		func(a *App) error {
			// Classic commands: brackets, marks, find under, layouts, distraction free.
			d := a.newDoc("call(alpha, [beta, gamma])\nalpha again\n", "")
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Col: 14})}, 0)
			a.run("expand_selection_to_brackets", nil)
			if r := d.M.MainSel(); d.M.Buf.Slice(r.Start(), r.End()) != "beta, gamma" {
				return fmt.Errorf("expand to brackets: %q", d.M.Buf.Slice(r.Start(), r.End()))
			}
			a.run("expand_selection_to_brackets", nil)
			if r := d.M.MainSel(); d.M.Buf.Slice(r.Start(), r.End()) != "[beta, gamma]" {
				return fmt.Errorf("expand again: %q", d.M.Buf.Slice(r.Start(), r.End()))
			}
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Col: 4})}, 0)
			a.run("move_to_brackets", nil)
			if h := d.M.MainSel().Head; h.Col != 25 {
				return fmt.Errorf("move to brackets: %+v", h)
			}
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Col: 5})}, 0)
			a.run("set_mark", nil)
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Col: 10})}, 0)
			a.run("select_to_mark", nil)
			if r := d.M.MainSel(); d.M.Buf.Slice(r.Start(), r.End()) != "alpha" {
				return fmt.Errorf("select to mark: %q", d.M.Buf.Slice(r.Start(), r.End()))
			}
			a.run("find_under", nil)
			if h := d.M.MainSel().Head; h.Line != 1 {
				return fmt.Errorf("find under: %+v", h)
			}
			a.run("set_layout", map[string]any{"layout": "columns_4"})
			four := len(a.groups) == 4
			a.run("set_layout", map[string]any{"layout": "single"})
			a.run("toggle_distraction_free", nil)
			df := a.distractionFree
			a.run("toggle_distraction_free", nil)
			return expect(four && df && !a.distractionFree, "layouts %v / distraction free %v", four, df)
		},
		func(a *App) error {
			// Open and Save dialogs start in the folder last used.
			a.lastDir = dir
			return expect(a.dialogDir("/elsewhere") == dir, "dialogDir: %q", a.dialogDir("/elsewhere"))
		},
		func(a *App) error {
			// The side bar notices files added and removed on disk.
			if len(a.folders) == 0 {
				a.addFolder(dir)
			}
			root := a.folders[0]
			has := func(name string) bool {
				for _, r := range a.tree.rows() {
					if r.name == name {
						return true
					}
				}
				return false
			}
			has("") // list the folder once
			p := filepath.Join(root, "appeared-later.txt")
			_ = os.WriteFile(p, []byte("x"), 0o644)
			later := time.Now().Add(2 * time.Second) // make sure the folder's mtime moves
			_ = os.Chtimes(root, later, later)
			if !a.tree.checkStale() || !has("appeared-later.txt") {
				return fmt.Errorf("new file not listed")
			}
			_ = os.Remove(p)
			_ = os.Chtimes(root, later.Add(time.Second), later.Add(time.Second))
			a.tree.checkStale()
			return expect(!has("appeared-later.txt"), "removed file still listed")
		},
		func(a *App) error {
			// Side bar file operations: duplicate, copy/cut and paste, rename
			// an open file, find in folder.
			root := filepath.Join(dir, "ops")
			_ = os.MkdirAll(filepath.Join(root, "dst"), 0o755)
			src := filepath.Join(root, "note.txt")
			_ = os.WriteFile(src, []byte("note\n"), 0o644)
			a.duplicate(src)
			if _, err := os.Stat(filepath.Join(root, "note copy.txt")); err != nil {
				return fmt.Errorf("duplicate: %v", err)
			}
			a.fileClip = &fileClipboard{paths: []string{src}}
			a.pasteFiles(filepath.Join(root, "dst"))
			if _, err := os.Stat(filepath.Join(root, "dst", "note.txt")); err != nil {
				return fmt.Errorf("copy+paste: %v", err)
			}
			d := a.openPath(src)
			a.fileClip = &fileClipboard{paths: []string{src}, cut: true}
			a.pasteFiles(filepath.Join(root, "dst")) // name taken: becomes "note copy.txt"
			moved := filepath.Join(root, "dst", "note copy.txt")
			if _, err := os.Stat(src); err == nil || d.Path != moved {
				return fmt.Errorf("cut+paste: source still there or doc path %q", d.Path)
			}
			renamed := filepath.Join(root, "dst", "renamed.txt")
			_ = os.Rename(moved, renamed)
			a.pathMoved(moved, renamed)
			if d.Path != renamed {
				return fmt.Errorf("rename: doc path %q", d.Path)
			}
			if len(a.folders) == 0 {
				a.addFolder(dir)
			}
			a.findInFolder(filepath.Join(a.folders[0], "ops"))
			inc := a.search.include.Text()
			a.sideMode = "folders"
			return expect(inc == "ops/**", "find in folder include: %q", inc)
		},
		func(a *App) error {
			// Selection matches: a whole word matches whole words, in any
			// case; exact-case ones are counted apart.
			d := a.newDoc("foo Foo foo food\nFOO bar\n", "")
			d.M.SetSels([]buffer.Range{{Anchor: buffer.Pos{Col: 0}, Head: buffer.Pos{Col: 3}, Goal: -1}}, 0)
			oc := a.selectionMatches(d)
			if oc == nil || len(oc.list) != 4 || oc.exact != 2 {
				return fmt.Errorf("selection matches of foo: %+v", oc)
			}
			_ = a.set.Set("highlight_case_insensitive_matches", false)
			oc = a.selectionMatches(d)
			_ = a.set.Set("highlight_case_insensitive_matches", true)
			if oc == nil || len(oc.list) != 2 {
				return fmt.Errorf("exact-case matches of foo: %+v", oc)
			}
			// Part of a word matches anywhere ("oo" in food too).
			d.M.SetSels([]buffer.Range{{Anchor: buffer.Pos{Col: 1}, Head: buffer.Pos{Col: 3}, Goal: -1}}, 0)
			if oc = a.selectionMatches(d); oc == nil || len(oc.list) != 5 {
				return fmt.Errorf("matches of oo: %+v", oc)
			}
			d.markSaved()
			a.closeDoc(a.indexOf(d), nil)
			return nil
		},
		func(a *App) error {
			// Expand and collapse all folders.
			deep := filepath.Join(dir, "cli", "sub", "deep")
			_ = os.MkdirAll(deep, 0o755)
			a.tree.refresh()
			a.tree.expandAll()
			if !a.tree.expanded[deep] {
				return fmt.Errorf("expand all left %s closed", deep)
			}
			a.tree.collapseAll()
			return expect(!a.tree.expanded[deep] && a.tree.expanded[a.folders[0]], "collapse all: %v", a.tree.expanded)
		},
		func(a *App) error {
			// The inks command: folders get their own window (once), files
			// go to the window whose folder holds them.
			root := filepath.Join(dir, "cli")
			file := filepath.Join(root, "sub", "a.txt")
			_ = os.WriteFile(file, []byte("one\ntwo\nthree\n"), 0o644)
			n := len(a.windows)
			folderOpen := a.openRequest(remote.Request{Cwd: root})
			w := a.windowWithFolder(root)
			if w == nil || w == a || len(a.windows) != n+1 {
				return fmt.Errorf("inks with no paths: window %v, %d windows (was %d)", w != nil, len(a.windows), n)
			}
			a.openRequest(remote.Request{Cwd: root})
			if len(a.windows) != n+1 {
				return fmt.Errorf("inks again opened another window")
			}
			fileOpen := a.openRequest(remote.Request{Cwd: dir, Files: []remote.File{{Path: file, Line: 2, Col: 3}}})
			d := w.doc()
			if d == nil || d.Path != file || d.M.Sels[0].Head != (buffer.Pos{Line: 1, Col: 2}) {
				return fmt.Errorf("inks -g file:2:3 opened %v at %v", d != nil && d.Path == file, d.M.Sels)
			}
			if !fileOpen() {
				return fmt.Errorf("--wait: file reported closed while open")
			}
			w.closeDoc(w.indexOf(d), nil)
			if fileOpen() {
				return fmt.Errorf("--wait: file still reported open after closing")
			}
			fresh := filepath.Join(root, "new.txt")
			a.openRequest(remote.Request{Cwd: root, Files: []remote.File{{Path: fresh}}})
			if d := w.doc(); d == nil || d.Path != fresh {
				return fmt.Errorf("inks new.txt didn't open a new file")
			}
			if _, err := os.Stat(fresh); err == nil {
				return fmt.Errorf("inks new.txt wrote the file")
			}
			piped := "piped text"
			a.openRequest(remote.Request{Cwd: root, Stdin: &piped})
			found := false
			for _, x := range a.windows {
				for _, d := range x.allDocs() {
					if d.M.Buf.Text("\n") == piped {
						found = true
						d.markSaved()
					}
				}
			}
			if !found {
				return fmt.Errorf("inks - didn't open standard input")
			}
			if !folderOpen() {
				return fmt.Errorf("--wait: folder window reported closed")
			}
			for _, d := range w.allDocs() {
				d.M.Buf.SetText("") // don't ask about unsaved changes
				d.markSaved()
			}
			// Closing the last tab leaves the window empty, not a new tab.
			for len(w.docs) > 0 {
				w.closeDoc(0, nil)
			}
			n = len(w.allDocs())
			w.forceClose()
			return expect(n == 0, "closing every tab left %d tabs", n)
		},
		func(a *App) error {
			// Menu shortcuts reflect key bindings.
			k, m := menuKey(a.keymap.SingleKeyFor("show_find_in_files", nil))
			if err := expect(k == "f" && m == macmenuCmdShift, "menu key: %q %x", k, m); err != nil {
				return err
			}
			return nil
		},
		// Update notice (unrun so far: added while the Mac was locked).
		func(a *App) error {
			if err := expect(a.commands["check_for_updates"] != nil && a.commands["update_options"] != nil, "update commands missing"); err != nil {
				return err
			}
			a.newRelease = &update.Release{Tag: "v99.0.0", Page: "https://github.com/inkstom/inks/releases/tag/v99.0.0"}
			text, cmd := a.updateItem()
			if err := expect(text == "inks 99.0.0 available" && cmd == "update_options", "status bar notice: %q %q", text, cmd); err != nil {
				return err
			}
			a.run("update_options", nil)
			return expect(a.quick.visible, "update choices not shown")
		},
		func(a *App) error {
			if len(a.quick.items) == 0 {
				return errWait
			}
			var got []string
			for _, it := range a.quick.items {
				got = append(got, it.Caption)
			}
			a.quick.cancel()
			a.newRelease = nil
			return expect(strings.Join(got, "|") == "Install inks 99.0.0 and Relaunch|Release Notes|Skip This Version", "update choices: %q", got)
		},
		func(a *App) error {
			// The dump runs on the main thread, which waits on frames: do it
			// outside the frame and poll.
			if menuDump == nil {
				menuDump = make(chan string, 1)
				go func() { menuDump <- macmenu.Dump() }()
			}
			var dump string
			select {
			case dump = <-menuDump:
			default:
				return errWait
			}
			if os.Getenv("INKS_DUMP_MENU") != "" {
				fmt.Print(dump)
			}
			return expect(strings.Contains(dump, "Find in Files… [⇧⌘f]") && strings.Contains(dump, "Quit inks [⌘q]") && strings.Contains(dump, "Open Recent") && strings.Contains(dump, "Check for Updates…"), "native menu missing items:\n%s", dump)
		},
	}, append(formatSelfTest(dir), vaultSteps(dir)...)...)}
}

// formatSelfTest checks format on save with the real gofmt (or goimports).
func formatSelfTest(dir string) []func(a *App) error {
	file := dir + "/fmt.go"
	clean, messy := "package main\n\nfunc main() {}\n", "package main\n\nfunc  main(){}\n"
	_ = os.WriteFile(file, []byte(clean), 0o644)
	var d *Doc
	setText := func(text string) {
		e, _ := diffEdit(d.M.Buf, d.M.Buf.Text("\n"), text)
		d.M.Buf.Apply([]buffer.Edit{e}, d.M.Sels, buffer.ApplyOptions{})
	}
	menuChecked := func(a *App) bool {
		for _, m := range a.menuSpec() {
			for _, it := range m.sub {
				if it.cmd == "toggle_format_on_save" {
					return it.checked
				}
			}
		}
		return false
	}
	return []func(a *App) error{
		func(a *App) error {
			d = a.openPath(file)
			if d.fmtClean == 0 || d.fmtClean == 2 {
				a.formatStatus(d) // starts the background check
				return errWait
			}
			return expect(a.formatStatus(d) == "Format on Save" && menuChecked(a), "format status %q, fmtClean %d, menu checked %v", a.formatStatus(d), d.fmtClean, menuChecked(a))
		},
		func(a *App) error {
			setText(messy)
			a.run("save", nil)
			data, _ := os.ReadFile(file)
			return expect(string(data) == clean && d.M.Buf.Text("\n") == clean && !d.Dirty(), "format on save: disk %q, buffer %q", data, d.M.Buf.Text("\n"))
		},
		func(a *App) error {
			a.run("undo", nil)
			if err := expect(d.M.Buf.Text("\n") == messy, "one undo should bring back the unformatted text: %q", d.M.Buf.Text("\n")); err != nil {
				return err
			}
			a.run("save_without_formatting", nil)
			data, _ := os.ReadFile(file)
			return expect(string(data) == messy && !d.fmtSkip, "save without formatting wrote %q", data)
		},
		func(a *App) error {
			a.run("toggle_format_on_save_file", nil)
			setText(messy + "\n")
			a.run("save", nil)
			data, _ := os.ReadFile(file)
			off := string(data) == messy+"\n" && a.formatStatus(d) == "Format on Save: Off"
			a.run("toggle_format_on_save_file", nil)
			return expect(off && !d.fmtOff, "off for this file: disk %q", data)
		},
		func(a *App) error {
			a.run("toggle_format_on_save", nil)
			off := !a.set.Bool("format_on_save") && !a.formatOnSaveEnabled(d) && !menuChecked(a)
			a.run("toggle_format_on_save", nil)
			return expect(off && a.set.Bool("format_on_save"), "the Format on Save menu switch")
		},
		func(a *App) error {
			a.run("format_document", nil)
			return expect(d.M.Buf.Text("\n") == clean && a.keymap.KeysFor("save_without_formatting", nil) == "⌘K ⇧⌘S", "format document: %q, keys %q", d.M.Buf.Text("\n"), a.keymap.KeysFor("save_without_formatting", nil))
		},
	}
}

// vaultSteps checks Obsidian-style Markdown: following links, creating a
// note from an unresolved one, completion, backlinks, renaming with link
// updates, the side preview and the "wikilinks" switch.
// shortcut: written while the Mac mini sat at the lock screen, so make selftest has not run these yet.
func vaultSteps(dir string) []func(a *App) error {
	root := filepath.Join(dir, "vault")
	note := filepath.Join(root, "notes", "Start.md")
	target := filepath.Join(root, "deep", "Target Note.md")
	other := filepath.Join(root, "Other.md")
	startText := "See [[Target Note#Second]] and [[Nowhere]].\n"
	var x *vault.Index
	preview := func(a *App, src *Doc) *Doc {
		for _, d := range a.allDocs() {
			if d.pv != nil && d.pv.src == src {
				return d
			}
		}
		return nil
	}
	return []func(a *App) error{
		func(a *App) error {
			for _, p := range []string{".obsidian", "notes", "deep"} {
				_ = os.MkdirAll(filepath.Join(root, p), 0o755)
			}
			_ = os.WriteFile(filepath.Join(root, ".obsidian", "app.json"), []byte(`{"newFileLocation": "folder", "newFileFolderPath": "Inbox"}`), 0o644)
			_ = os.WriteFile(note, []byte(startText), 0o644)
			_ = os.WriteFile(target, []byte("---\naliases: [TN]\n---\n# First\ntext\n## Second\nmore\n"), 0o644)
			_ = os.WriteFile(other, []byte("Also [[target note|the target]].\n"), 0o644)
			d := a.openPath(note)
			if d == nil {
				return fmt.Errorf("vault: couldn't open %s", note)
			}
			x = a.noteVault(d)
			return expect(x != nil && x.Root == root, "vault root: %+v", x)
		},
		func(a *App) error {
			if !x.Ready() {
				return errWait
			}
			// F12 on a wikilink opens the note at its heading.
			d := a.openPath(note)
			d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Col: 8})}, 0)
			a.run("goto_definition", nil)
			nd := a.doc()
			if nd == nil || nd.Path != target {
				return fmt.Errorf("F12 on [[Target Note#Second]] opened %v", nd)
			}
			return expect(nd.M.MainSel().Head.Line == 5, "F12 put the caret on line %d, want the heading on 5", nd.M.MainSel().Head.Line)
		},
		func(a *App) error {
			// An unresolved link creates its note in Obsidian's new-note folder.
			src := a.openPath(note)
			l, ok := linkAt(src, buffer.Pos{Col: 33})
			if !ok || l.Target != "Nowhere" || x.ResolveLink(l, note) != "" {
				return fmt.Errorf("unresolved link at col 33: %+v", l)
			}
			p := x.NewNotePath(l.Target, note)
			nd := a.createNote(x, p)
			return expect(nd != nil && p == filepath.Join(root, "Inbox", "Nowhere.md") && x.Resolve("nowhere", note) == p, "created %q", p)
		},
		func(a *App) error {
			// [[ completes note titles and aliases, [[Note# its headings.
			d := a.openPath(note)
			c := a.complete
			d.M.SetSels([]buffer.Range{buffer.Cursor(d.M.Buf.EndPos())}, 0)
			d.M.Insert("[[targ")
			a.complete.afterType(d, "g")
			if !c.visible || !c.wiki || len(c.items) == 0 || c.items[0].label != "Target Note" {
				return fmt.Errorf("note completion: %+v", c.items)
			}
			c.accept()
			if line := d.M.Buf.Line(d.M.Buf.LineCount() - 1); line != "[[Target Note]]" {
				return fmt.Errorf("accepted note: %q", line)
			}
			d.M.Insert(" [[TN")
			a.complete.afterType(d, "N")
			if len(c.items) == 0 || c.items[0].label != "TN" || c.items[0].apply != "Target Note|TN]]" {
				return fmt.Errorf("alias completion: %+v", c.items)
			}
			c.hide()
			d.M.Insert(" [[Target Note#se")
			a.complete.afterType(d, "e")
			if !c.visible || len(c.items) != 1 || c.items[0].label != "Second" {
				return fmt.Errorf("heading completion: %+v", c.items)
			}
			c.hide()
			d.M.Buf.SetText(startText)
			return expect(!d.Dirty(), "note left edited")
		},
		func(a *App) error {
			// Backlinks list the other notes linking here, with their lines.
			rows := backlinkRows(x, target)
			return expect(len(rows) == 2 && rows[0].path == other && rows[0].context == "Also [[target note|the target]].", "backlinks: %+v", rows)
		},
		func(a *App) error {
			// Renaming rewrites the links: undoable edits in open notes (saved,
			// as they had no other changes), atomic rewrites of closed ones.
			d := a.openPath(note)
			renamed := filepath.Join(root, "deep", "Renamed.md")
			if err := a.renameNote(x, target, renamed, true); err != nil {
				return err
			}
			if got := d.M.Buf.Line(0); got != "See [[Renamed#Second]] and [[Nowhere]]." || d.Dirty() {
				return fmt.Errorf("open note after rename: %q (unsaved %v)", got, d.Dirty())
			}
			if data, _ := os.ReadFile(other); string(data) != "Also [[Renamed|the target]].\n" {
				return fmt.Errorf("closed note after rename: %q", data)
			}
			a.activate(d)
			a.run("undo", nil)
			undone := d.M.Buf.Line(0)
			a.run("redo", nil)
			return expect(undone == strings.TrimSuffix(startText, "\n") && !d.Dirty(), "undo rename edits: %q", undone)
		},
		func(a *App) error {
			// The side preview renders the note and catches up after typing.
			d := a.openPath(note)
			a.openPreviewToSide()
			if preview(a, d) == nil || len(a.groups) < 2 {
				return fmt.Errorf("no side preview")
			}
			d.M.SetSels([]buffer.Range{buffer.Cursor(d.M.Buf.EndPos())}, 0)
			d.M.Insert("\n# Added")
			return nil
		},
		func(a *App) error {
			_, src := a.findOpen(note)
			pv := preview(a, src)
			if pv == nil {
				return fmt.Errorf("side preview gone")
			}
			if !strings.Contains(pv.M.Buf.Text("\n"), "# Added") || len(pv.mdBlocks) == 0 {
				return errWait
			}
			link := false
			for _, b := range pv.mdBlocks {
				for _, s := range b.spans {
					link = link || s.link == "[[Renamed#Second]]"
				}
			}
			gi, i := a.groupOf(pv)
			a.withGroup(gi, func() { a.closeDoc(i, nil) })
			src.M.Buf.SetText(startText)
			src.markSaved()
			a.setLayout("single")
			return expect(link, "preview blocks have no wikilink: %+v", pv.mdBlocks)
		},
		func(a *App) error {
			// "wikilinks": false turns it all off.
			_ = a.set.Set("wikilinks", false)
			d := a.openPath(note)
			off := a.noteVault(d) == nil && !a.followLinkAt(d, buffer.Pos{Col: 8})
			_ = a.set.Set("wikilinks", true)
			return expect(off, "wikilinks still active with the setting off")
		},
	}
}

func firstCaption(items []QuickItem) string {
	if len(items) == 0 {
		return "(none)"
	}
	return items[0].Caption
}

// snapshotScenes renders a few representative screens for visual checks.
func snapshotScenes(a *App, base string) {
	repo, _ := os.Getwd()
	a.folders = nil
	a.sideMode = "folders"
	a.addFolder(repo)
	a.tree.expanded[repo+"/internal"] = true
	a.showSidebar = true
	d := a.openPath(repo + "/internal/editor/model.go")
	if d != nil {
		for i := 0; i < 50 && d.hl.Version() == 0; i++ {
			time.Sleep(20 * time.Millisecond)
		}
		d.Highlight()
		time.Sleep(200 * time.Millisecond)
		d.M.SetSels([]buffer.Range{{Anchor: buffer.Pos{Line: 120, Col: 6}, Head: buffer.Pos{Line: 120, Col: 15}, Goal: -1}}, 0)
		d.scrollY = float32(100 * 26)
		d.addFold(144, 155)
		d.bookmarks = []buffer.Pos{{Line: 139}}
	}
	shot := func(name string) {
		if err := a.Snapshot(base+"-"+name+".png", 1440, 900, 1); err != nil {
			fmt.Println("[snapshot] error:", err)
		} else {
			fmt.Println("[snapshot] " + base + "-" + name + ".png")
		}
	}
	shot("editor")
	// Selection matches: "sels" selected, so "sels" is filled and "Sels"
	// (another case) outlined.
	if d != nil {
		if line := d.M.Buf.Line(47); strings.Contains(line, "(sels") {
			col := strings.Index(line, "(sels") + 1
			saved, scroll := d.M.Sels, d.scrollY
			d.M.SetSels([]buffer.Range{{Anchor: buffer.Pos{Line: 47, Col: col}, Head: buffer.Pos{Line: 47, Col: col + 4}, Goal: -1}}, 0)
			d.scrollY = float32(30 * 26)
			shot("matches")
			d.M.SetSels(saved, 0)
			d.scrollY = scroll
		}
	}
	if md := a.openPath(repo + "/README.md"); md != nil {
		for i := 0; i < 50 && md.hl.Version() == 0; i++ {
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
		shot("wrap")
		a.setReading(md, true)
		shot("reading")
		a.setReading(md, false)
		a.activate(d)
	}
	a.showGoto("model")
	shot("goto")
	a.quick.hide()
	a.find.visible, a.find.replace = true, true
	a.find.find.SetText("Sels")
	a.find.origin = 0
	a.find.searchAsYouType()
	shot("find")
	a.find.visible = false
	a.output.visible = false
	a.setLayout("columns_2")
	a.moveToGroup(1)
	a.setFocus(0)
	shot("split")
	a.setLayout("single")
	// Plugin regions, autocomplete and the console.
	pd := a.newDoc("package main\n\nfunc main() {\n\tfmt.Println(\"hello\")\n\tundefinedThing()\n\tfm\n}\n", "")
	pd.setLang("Go", a.set)
	pd.Highlight()
	time.Sleep(150 * time.Millisecond)
	pd.regions = map[string]*regionSet{"lint": {ranges: []buffer.Range{{Anchor: buffer.Pos{Line: 4, Col: 1}, Head: buffer.Pos{Line: 4, Col: 15}}}, scope: "invalid", flags: 2048 | 32}}
	pd.phantoms = map[string][]phantom{"lint": {{pos: buffer.Pos{Line: 4, Col: 1}, text: "undefined: undefinedThing"}}}
	pd.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 5, Col: 3})}, 0)
	a.complete.refresh(pd)
	a.consoleLog("plugin host ready (Python 3.14)", false)
	a.consoleLog(">>> view.file_name()", false)
	a.showPanel("console", false)
	a.Snapshot(base+"-plugin.png", 1440, 900, 1) // lays out once so the caret position is known
	shot("plugin")
	a.output.visible = false
	a.search.find.SetText("SetSels")
	a.search.repl.SetText("SetSelections")
	a.search.include.SetText("*.go")
	a.search.show()
	a.search.start()
	for i := 0; i < 200 && a.search.running; i++ {
		time.Sleep(10 * time.Millisecond)
		a.runTasks()
	}
	a.search.files[0].matches[0].excluded = true
	a.search.hovering = true
	a.search.hover = image.Pt(100, 330)
	shot("search")
}
