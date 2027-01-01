package ui

import (
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gioui.org/app"

	"inks/internal/buffer"
)

// INKS_LSP_LIVE=<data dir> go test ./internal/ui -run LSPLive -v drives the
// real LSP and LSP-gopls packages against gopls, headless. The data dir
// needs them installed (inks › Packages › Install Package… in a profile
// made with INKS_USER_DATA) and gopls on PATH.
func TestLSPLive(t *testing.T) {
	data := os.Getenv("INKS_LSP_LIVE")
	if data == "" {
		t.Skip("set INKS_LSP_LIVE to a data dir with the LSP packages installed")
	}
	if _, err := exec.LookPath("gopls"); err != nil {
		t.Skip("gopls is not on PATH")
	}
	t.Setenv("INKS_USER_DATA", data)
	t.Setenv("INKS_NO_SESSION", "1")
	user := filepath.Join(data, "Packages", "User")
	_ = os.MkdirAll(user, 0o755)
	_ = os.WriteFile(filepath.Join(user, "LSP-gopls.sublime-settings"), []byte(`{"command": ["gopls"], "settings": {"manageGoplsBinary": false}}`), 0o644)
	_ = os.WriteFile(filepath.Join(user, "LSP.sublime-settings"), []byte(`{"lsp_format_on_save": true, "log_debug": true}`), 0o644)

	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("go.mod", "module example.com/demo\n\ngo 1.22\n")
	write("helper.go", "package main\n\n// Greet says hello.\nfunc Greet(name string) string {\n\treturn \"hello \" + name\n}\n")
	mainGo := write("main.go", "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tvar n int = \"oops\"\n\tfmt.Println(Greet(\"x\"), n)\n\t_ = Greet(\"y\")\n}\n")

	platformAsk = func(msg, detail string, buttons []string, def, cancel int) int {
		t.Logf("dialog %q: choosing %q", msg, buttons[len(buttons)-1])
		return len(buttons) - 1 // the affirmative button
	}
	s := NewShared()
	a := newApp(s, new(app.Window))
	a.editorRect = image.Rect(0, 0, 1000, 800) // what a frame would set
	a.id = 1
	s.mu.Lock()
	s.windows = append(s.windows, a)
	s.focused = a
	a.addFolder(dir)
	d := a.openPath(mainGo)
	s.py.start()
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.py.stop()
		s.mu.Unlock()
	}()

	// pump runs frames until cond holds (under the app lock).
	pump := func(what string, timeout time.Duration, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(timeout)
		for {
			s.mu.Lock()
			if s.py.ready {
				s.py.afterFrame(a)
			}
			ok := cond()
			s.mu.Unlock()
			if ok {
				return
			}
			if time.Now().After(deadline) {
				s.mu.Lock()
				for _, l := range s.console {
					t.Log("console: " + l.text)
				}
				s.mu.Unlock()
				t.Fatalf("timed out waiting for %s", what)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	at := func(line, col int) { d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: line, Col: col})}, 0) }

	if os.Getenv("INKS_LSP_DEBUG") != "" {
		time.Sleep(8 * time.Second)
		s.mu.Lock()
		t.Logf("events %v doc %v d %v lastActive %v", s.py.events, a.doc(), d, s.py.lastActive)
		s.py.eval("import LSP.plugin.documents as D; print('VL', inks_plugin._view_listeners, 'TL', inks_plugin._text_listeners, 'IDS', dict(D.TextChangeListener.ids_to_listeners)); print('REG', [(l, l._registered, l._manager) for ls in inks_plugin._view_listeners.values() for l in ls if hasattr(l, '_registered')])")
		s.mu.Unlock()
		time.Sleep(2 * time.Second)
		s.mu.Lock()
		for _, l := range s.console {
			t.Log("console: " + l.text)
		}
		s.mu.Unlock()
	}
	pump("LSP to serve main.go", 60*time.Second, func() bool { return a.lspActive(d) })
	t.Log("lsp_active set on main.go")
	s.mu.Lock()
	s.py.eval("exec(" + strconv.Quote(`import LSP.plugin.documents as D
_sh = {}
def _idx(txt, row, col):
    lines = txt.split("\n")
    return sum(len(l) + 1 for l in lines[:row]) + col
_otc = D.TextChangeListener.on_text_changed
def _p(self, changes):
    v = self.buffer.primary_view()
    vid = v.id()
    txt = _sh.get(vid)
    if txt is not None:
        for c in changes:
            i, j = _idx(txt, c.a.row, c.a.col), _idx(txt, c.b.row, c.b.col)
            txt = txt[:i] + c.str + txt[j:]
        real = v.substr(inks.Region(0, v.size()))
        print("SHADOW", vid, "ok" if txt == real else "MISMATCH %r %r %r" % (changes, txt, real))
        _sh[vid] = txt
    else:
        _sh[vid] = v.substr(inks.Region(0, v.size()))
    _otc(self, changes)
D.TextChangeListener.on_text_changed = _p
`) + ")")
	s.mu.Unlock()

	// Diagnostics: a squiggle and a gutter icon on line 6, and the status.
	pump("diagnostics", 30*time.Second, func() bool {
		squiggle, icon := false, false
		for _, rs := range d.regions {
			for _, r := range rs.ranges {
				if r.Start().Line == 5 {
					squiggle = squiggle || rs.flags&(2048|1024|512) != 0
					icon = icon || rs.icon != ""
				}
			}
		}
		return squiggle && icon
	})
	t.Logf("diagnostics status: %q", d.pluginStatus())

	// Hover over Println.
	s.mu.Lock()
	s.py.event("on_hover", d, []any{d.pt(buffer.Pos{Line: 6, Col: 6}), 1}, nil)
	s.mu.Unlock()
	pump("hover popup", 20*time.Second, func() bool { return a.popup != nil })
	if !strings.Contains(a.popup.text, "Println") {
		t.Fatalf("hover text: %q", a.popup.text)
	}
	t.Logf("hover: %q", firstLines(a.popup.text, 3))

	// Completion after "fmt.Pr".
	s.mu.Lock()
	a.popup = nil
	at(6, 9) // fmt.Pr|intln
	a.complete.doc, a.complete.prefix = d, "Pr"
	a.complete.ver = d.M.Buf.Version()
	a.complete.queryPlugins(d, "Pr")
	s.mu.Unlock()
	pump("completions", 20*time.Second, func() bool {
		for _, c := range a.complete.plugin {
			if strings.HasPrefix(c.label, "Println") && c.command {
				return true
			}
		}
		return false
	})
	t.Logf("completions: %d from the server, e.g. %q", len(a.complete.plugin), a.complete.plugin[0].label)

	// Goto definition (F12) on Greet opens helper.go at the function.
	s.mu.Lock()
	at(6, 15)
	a.gotoDefinition()
	s.mu.Unlock()
	pump("goto definition", 20*time.Second, func() bool {
		cur := a.doc()
		return cur != nil && filepath.Base(cur.Path) == "helper.go" && cur.M.MainSel().Head.Line == 3
	})
	t.Log("goto definition: helper.go line 4")

	// Find references from the definition: the declaration and the call.
	pump("LSP to serve helper.go", 20*time.Second, func() bool { return a.lspActive(a.doc()) })
	s.mu.Lock()
	a.run("find_references", nil)
	s.mu.Unlock()
	pump("references", 20*time.Second, func() bool { return a.quick.visible && len(a.quick.source("")) >= 2 })
	refs := a.quick.source("")
	t.Logf("references: %d in the quick panel, first %q %q", len(refs), refs[0].Caption, refs[0].Detail)
	s.mu.Lock()
	if a.quick.onCancel != nil {
		a.quick.onCancel()
	}
	a.quick.hide()
	var helper *Doc
	for _, x := range a.allDocs() {
		if filepath.Base(x.Path) == "helper.go" {
			helper = x
		}
	}
	s.mu.Unlock()

	// Rename Greet to Welcome across both files.
	s.mu.Lock()
	helper.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: 3, Col: 6})}, 0)
	a.runFromPlugin("lsp_symbol_rename", map[string]any{"new_name": "Welcome"}, helper)
	s.mu.Unlock()
	pump("rename", 20*time.Second, func() bool {
		return strings.Contains(helper.M.Buf.Text("\n"), "func Welcome(") && strings.Contains(d.M.Buf.Text("\n"), "Welcome(\"x\")")
	})
	t.Log("rename: Greet → Welcome in helper.go and main.go")

	// Format document.
	s.mu.Lock()
	d.M.Buf.Apply([]buffer.Edit{{Start: buffer.Pos{Line: 4}, End: buffer.Pos{Line: 4, Col: len("func main() {")}, Text: "func   main()   {"}}, nil, buffer.ApplyOptions{})
	s.mu.Unlock()
	pump("edit to reach the server", 5*time.Second, func() bool { return true })
	time.Sleep(time.Second)
	s.mu.Lock()
	a.runFromPlugin("lsp_format_document", nil, d)
	s.mu.Unlock()
	pump("format document", 20*time.Second, func() bool { return d.M.Buf.Line(4) == "func main() {" })
	t.Log("format document: gofmt applied")

	// Format on save, through the same gate as inks' own formatters.
	s.mu.Lock()
	d.M.Buf.Apply([]buffer.Edit{{Start: buffer.Pos{Line: 4}, End: buffer.Pos{Line: 4, Col: len("func main() {")}, Text: "func main()  {"}}, nil, buffer.ApplyOptions{})
	s.mu.Unlock()
	time.Sleep(time.Second)
	s.mu.Lock()
	s.py.eval("exec(" + strconv.Quote(`import LSP.plugin.formatting as F, LSP.plugin.save_command as SC, LSP.plugin.lsp_task as T
_r = F.FormatOnSaveTask.run_async
def _ra(self): print("FOS run"); _r(self)
F.FormatOnSaveTask.run_async = _ra
_o = F.FormatOnSaveTask._on_response_async
def _oa(self, resp): print("FOS resp", resp, self._cancelled); _o(self, resp)
F.FormatOnSaveTask._on_response_async = _oa
_t = T.LspTask._on_timeout
def _ta(self): print("FOS timeout", type(self).__name__); _t(self)
T.LspTask._on_timeout = _ta
_c = SC.LspSaveCommand.run
def _ca(self, edit, **kw): print("FOS lsp_save", kw, [t.__name__ for t in self.tasks if t.is_applicable(self.view)]); _c(self, edit, **kw)
SC.LspSaveCommand.run = _ca
`) + ")")
	s.mu.Unlock()
	time.Sleep(500 * time.Millisecond)
	s.mu.Lock()
	a.save(d, nil)
	s.mu.Unlock()
	s.mu.Lock()
	s.py.eval(fmt.Sprintf("import LSP.plugin.formatting as F; from LSP.plugin.core.settings import userprefs; v = inks.View(%d); print('FOS sync', [(sv.session_buffer._last_synced_version, sv.session_buffer._pending_changes) for l in inks_plugin._view_listeners.get(v.id(), []) if hasattr(l, 'session_views_async') for sv in l.session_views_async()], v.change_count()); print('FOS', F.FormatOnSaveTask.is_applicable(v), v.settings().get('lsp_format_on_save', None), userprefs().lsp_format_on_save, v.window(), v.file_name())", d.ID))
	s.mu.Unlock()
	time.Sleep(3 * time.Second)
	s.mu.Lock()
	for _, l := range s.console {
		if strings.Contains(l.text, "FOS") || strings.Contains(l.text, "SHADOW") || strings.Contains(l.text, "rror") || strings.Contains(l.text, "ormat") || strings.Contains(l.text, "ave") || strings.Contains(l.text, "imeout") {
			t.Log(l.text)
		}
	}
	s.mu.Unlock()
	if b, err := os.ReadFile(mainGo); true {
		t.Logf("after save: dirty=%v status=%q saving=%v err=%v line4=%q file=%q", d.Dirty(), a.status, s.py.lspSaving, err, d.M.Buf.Line(4), b)
	}
	if os.Getenv("INKS_LSP_DEBUG") != "" {
		s.mu.Lock()
		a.runFromPlugin("lsp_format_document", nil, d)
		s.mu.Unlock()
		time.Sleep(2 * time.Second)
		t.Logf("format document after the save: line4=%q", d.M.Buf.Line(4))
	}
	pump("format on save", 20*time.Second, func() bool {
		b, _ := os.ReadFile(mainGo)
		return strings.Contains(string(b), "\nfunc main() {\n") && !d.Dirty()
	})
	t.Log("format on save: saved file is formatted")

	s.mu.Lock()
	d.setOverride(a, "format_on_save", false)
	d.M.Buf.Apply([]buffer.Edit{{Start: buffer.Pos{Line: 4}, End: buffer.Pos{Line: 4, Col: len("func main() {")}, Text: "func main()  {"}}, nil, buffer.ApplyOptions{})
	s.mu.Unlock()
	time.Sleep(time.Second)
	s.mu.Lock()
	a.save(d, nil)
	s.mu.Unlock()
	pump("save without formatting", 20*time.Second, func() bool {
		b, _ := os.ReadFile(mainGo)
		return strings.Contains(string(b), "\nfunc main()  {\n") && !d.Dirty()
	})
	t.Log("format_on_save false: saved as typed")
}

func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	return strings.Join(lines[:min(n, len(lines))], " / ")
}
