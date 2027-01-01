package ui

import (
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gioui.org/app"

	"inks/internal/buffer"
)

// INKS_LSP_LIVE=<data dir> go test ./internal/ui -run LSPLive -v drives the
// real LSP package and its helpers (LSP-gopls, LSP-terraform, LSP-yaml,
// LSP-pyright) against real language servers, headless. The data dir needs
// them installed (inks › Packages › Install Package… in a profile made with
// INKS_USER_DATA).

// lspLive is an off-screen window with the plugin host running.
type lspLive struct {
	t   *testing.T
	s   *Shared
	a   *App
	dir string
}

func startLSPLive(t *testing.T, user map[string]string, files map[string]string) *lspLive {
	data := os.Getenv("INKS_LSP_LIVE")
	if data == "" {
		t.Skip("set INKS_LSP_LIVE to a data dir with the LSP packages installed")
	}
	t.Setenv("INKS_USER_DATA", data)
	t.Setenv("INKS_NO_SESSION", "1")
	udir := filepath.Join(data, "Packages", "User")
	_ = os.MkdirAll(udir, 0o755)
	for name, text := range user {
		p := filepath.Join(udir, name)
		old, readErr := os.ReadFile(p)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if readErr != nil {
				_ = os.Remove(p)
			} else {
				_ = os.WriteFile(p, old, 0o644)
			}
		})
	}
	l := &lspLive{t: t, dir: t.TempDir()}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(l.dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ask := platformAsk
	platformAsk = func(msg, detail string, buttons []string, def, cancel int) int {
		t.Logf("dialog %q: choosing %q", msg, buttons[len(buttons)-1])
		return len(buttons) - 1 // the affirmative button
	}
	t.Cleanup(func() { platformAsk = ask })
	l.s = NewShared()
	l.a = newApp(l.s, new(app.Window))
	l.a.editorRect = image.Rect(0, 0, 1000, 800) // what a frame would set
	l.a.id = 1
	l.do(func() {
		l.s.windows = append(l.s.windows, l.a)
		l.s.focused = l.a
		l.a.addFolder(l.dir)
	})
	return l
}

// do runs fn under the app lock.
func (l *lspLive) do(fn func()) {
	l.s.mu.Lock()
	defer l.s.mu.Unlock()
	fn()
}

// open opens a file of the test folder, starting the host on first use.
func (l *lspLive) open(name string) (d *Doc) {
	l.do(func() {
		d = l.a.openPath(filepath.Join(l.dir, name))
		if !l.s.py.started {
			l.s.py.start()
		}
	})
	return d
}

// pump runs frames until cond holds (under the app lock).
func (l *lspLive) pump(what string, timeout time.Duration, cond func() bool) {
	l.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		l.s.mu.Lock()
		if l.s.py.ready {
			l.s.py.afterFrame(l.a)
		}
		ok := cond()
		l.s.mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			l.do(func() {
				for _, c := range l.s.console {
					l.t.Log("console: " + c.text)
				}
			})
			l.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// diagnosed waits for a gutter icon and a squiggle on line (0-based), or
// for an icon on any line with -1 (multi-line diagnostics have no squiggle).
func (l *lspLive) diagnosed(d *Doc, line int) {
	l.t.Helper()
	want := line
	l.pump("diagnostics in "+filepath.Base(d.Path), 90*time.Second, func() bool {
		squiggle, icon := false, false
		for _, rs := range d.regions {
			for _, r := range rs.ranges {
				if want < 0 || r.Start().Line == want {
					squiggle = squiggle || rs.flags&(2048|1024|512) != 0
					icon = icon || rs.icon != ""
					line = r.Start().Line
				}
			}
		}
		return icon && (squiggle || want < 0)
	})
	l.t.Logf("%s: diagnostic on line %d, status %q", filepath.Base(d.Path), line+1, d.pluginStatus())
}

// stop ends the host and checks its language servers exited with it.
func (l *lspLive) stop() {
	l.t.Helper()
	var kids []int
	l.do(func() {
		if out, err := exec.Command("pgrep", "-P", strconv.Itoa(l.s.py.cmd.Process.Pid)).Output(); err == nil {
			for _, f := range strings.Fields(string(out)) {
				n, _ := strconv.Atoi(f)
				kids = append(kids, n)
			}
		}
		l.s.py.stop()
	})
	if len(kids) == 0 {
		l.t.Fatal("no language server processes under the plugin host")
	}
	deadline := time.Now().Add(5 * time.Second)
	for _, pid := range kids {
		for syscall.Kill(pid, 0) == nil {
			if time.Now().After(deadline) {
				l.t.Fatalf("server process %d still running after the host stopped", pid)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	l.t.Logf("shutdown: %d server process(es) exited with the host", len(kids))
}

func TestLSPLiveGopls(t *testing.T) {
	if _, err := exec.LookPath("gopls"); err != nil {
		t.Skip("gopls is not on PATH")
	}
	l := startLSPLive(t, map[string]string{
		"LSP-gopls.sublime-settings": `{"command": ["gopls"], "settings": {"manageGoplsBinary": false}}`,
		"LSP.sublime-settings":       `{"lsp_format_on_save": true}`,
	}, map[string]string{
		"go.mod":    "module example.com/demo\n\ngo 1.22\n",
		"helper.go": "package main\n\n// Greet says hello.\nfunc Greet(name string) string {\n\treturn \"hello \" + name\n}\n",
		"main.go":   "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tvar n int = \"oops\"\n\tfmt.Println(Greet(\"x\"), n)\n\t_ = Greet(\"y\")\n}\n",
	})
	s, a := l.s, l.a
	d := l.open("main.go")
	at := func(line, col int) { d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: line, Col: col})}, 0) }
	setLine4 := func(text string) {
		l.do(func() {
			d.M.Buf.Apply([]buffer.Edit{{Start: buffer.Pos{Line: 4}, End: buffer.Pos{Line: 4, Col: len(d.M.Buf.Line(4))}, Text: text}}, nil, buffer.ApplyOptions{})
		})
	}
	saved := func() string { b, _ := os.ReadFile(d.Path); return string(b) }

	l.pump("LSP to serve main.go", 60*time.Second, func() bool { return a.lspActive(d) })
	t.Log("lsp_active set on main.go")

	l.diagnosed(d, 5)

	l.do(func() { s.py.event("on_hover", d, []any{d.pt(buffer.Pos{Line: 6, Col: 6}), 1}, nil) })
	l.pump("hover popup", 20*time.Second, func() bool { return a.popup != nil })
	if !strings.Contains(a.popup.text, "Println") {
		t.Fatalf("hover text: %q", a.popup.text)
	}
	t.Logf("hover: %q", firstLines(a.popup.text, 1))

	l.do(func() {
		a.popup = nil
		at(6, 9) // fmt.Pr|intln
		a.complete.doc, a.complete.prefix = d, "Pr"
		a.complete.ver = d.M.Buf.Version()
		a.complete.queryPlugins(d, "Pr")
	})
	l.pump("completions", 20*time.Second, func() bool {
		for _, c := range a.complete.plugin {
			if strings.HasPrefix(c.label, "Println") && c.command {
				return true
			}
		}
		return false
	})
	t.Logf("completions: %d from the server, e.g. %q", len(a.complete.plugin), a.complete.plugin[0].label)

	// F12 on Greet opens helper.go at the function.
	l.do(func() { at(6, 15); a.gotoDefinition() })
	l.pump("goto definition", 20*time.Second, func() bool {
		cur := a.doc()
		return cur != nil && filepath.Base(cur.Path) == "helper.go" && cur.M.MainSel().Head.Line == 3
	})
	helper := a.doc()
	t.Log("goto definition (F12): helper.go line 4")

	// ⇧F12 from the definition lists both calls.
	l.pump("LSP to serve helper.go", 20*time.Second, func() bool { return a.lspActive(helper) })
	l.do(func() { a.run("find_references", nil) })
	l.pump("references", 20*time.Second, func() bool { return a.quick.visible && len(a.quick.source("")) >= 2 })
	refs := a.quick.source("")
	t.Logf("references (⇧F12): %d in the quick panel, first %q", len(refs), refs[0].Caption)
	l.do(func() {
		if a.quick.onCancel != nil {
			a.quick.onCancel()
		}
		a.quick.hide()
	})

	l.do(func() {
		helper.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 3, Col: 6})}, 0)
		a.runFromPlugin("lsp_symbol_rename", map[string]any{"new_name": "Welcome"}, helper)
	})
	l.pump("rename", 20*time.Second, func() bool {
		return strings.Contains(helper.M.Buf.Text("\n"), "func Welcome(") && strings.Contains(d.M.Buf.Text("\n"), "Welcome(\"x\")")
	})
	t.Log("rename: Greet → Welcome in helper.go and main.go")

	setLine4("func   main()   {")
	l.do(func() { a.runFromPlugin("lsp_format_document", nil, d) })
	l.pump("format document", 20*time.Second, func() bool { return d.M.Buf.Line(4) == "func main() {" })
	t.Log("format document: gofmt applied")

	// Saving right after an edit: the server must have seen the edit.
	setLine4("func main()  {")
	l.do(func() { a.save(d, nil) })
	l.pump("format on save", 20*time.Second, func() bool {
		return strings.Contains(saved(), "\nfunc main() {\n") && !d.Dirty()
	})
	t.Log("format on save: saved file is formatted")

	// inks' format on save gate wins over lsp_format_on_save.
	l.do(func() { d.fmtOff = true })
	setLine4("func main()  {")
	l.do(func() { a.save(d, nil) })
	l.pump("save without formatting", 20*time.Second, func() bool {
		return strings.Contains(saved(), "\nfunc main()  {\n") && !d.Dirty()
	})
	t.Log("format on save off for the file: saved as typed")

	l.stop()
}

// Other servers need to start and report diagnostics.
func TestLSPLiveOthers(t *testing.T) {
	cases := []struct {
		file, text string
		line       int
	}{
		{"main.tf", "resource \"aws_instance\" \"x\" {\n  ami = \n}\n", -1},
		{"config.yaml", "a: 1\na: 2\n", 1},
		{"app.py", "def f() -> int:\n    return \"no\"\n", 1},
	}
	files := map[string]string{}
	for _, c := range cases {
		files[c.file] = c.text
	}
	l := startLSPLive(t, nil, files)
	for _, c := range cases {
		d := l.open(c.file)
		l.pump("LSP to serve "+c.file, 180*time.Second, func() bool { return l.a.lspActive(d) })
		l.diagnosed(d, c.line)
	}
	l.stop()
}

func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	return strings.Join(lines[:min(n, len(lines))], " / ")
}
