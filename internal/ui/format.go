package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"inks/internal/buffer"
	"inks/internal/linediff"
	"inks/internal/settings"
)

// formatter is an external command that reads a file on stdin and writes
// it, formatted, to stdout. $file is the file's path.
type formatter struct {
	Langs []string `json:"syntax"` // syntax names (any case)
	Cmd   string   `json:"cmd"`    // "" turns formatting off for these syntaxes
	Needs []string `json:"needs"`  // one of these must exist in the file's folder or above; cmd runs there
}

var prettierConfigs = []string{".prettierrc", ".prettierrc.json", ".prettierrc.yaml", ".prettierrc.yml", ".prettierrc.json5",
	".prettierrc.js", ".prettierrc.cjs", ".prettierrc.mjs", ".prettierrc.toml", "prettier.config.js", "prettier.config.cjs", "prettier.config.mjs"}

var builtinFormatters = []formatter{
	{Langs: []string{"Go"}, Cmd: `if command -v goimports >/dev/null 2>&1; then goimports; else gofmt; fi`},
	{Langs: []string{"Terraform"}, Cmd: `terraform fmt -`},
	{Langs: []string{"Python"}, Cmd: `if command -v ruff >/dev/null 2>&1; then ruff format --stdin-filename "$file" -; else black -q --stdin-filename "$file" -; fi`},
	{Langs: []string{"JavaScript", "TypeScript", "react", "JSON", "CSS", "SCSS", "markdown", "YAML"}, Needs: prettierConfigs,
		Cmd: `if [ -x node_modules/.bin/prettier ]; then node_modules/.bin/prettier --stdin-filepath "$file"; else prettier --stdin-filepath "$file"; fi`},
	{Langs: []string{"Bash"}, Cmd: `shfmt --filename "$file"`},
}

const formatTimeout = 3 * time.Second

// formatterFor picks d's formatter (yours first, then the built-in ones)
// and the folder to run it in.
func (a *App) formatterFor(d *Doc) (f formatter, dir string, ok bool) {
	var all []formatter
	_ = remarshal(a.set.Get("formatters"), &all) // a malformed list just means no user formatters
	for _, f := range append(all, builtinFormatters...) {
		if !langIn(d.Lang, f.Langs) {
			continue
		}
		dir = filepath.Dir(d.Path)
		if d.Path == "" {
			dir = a.defaultDir()
		}
		if len(f.Needs) == 0 {
			return f, dir, f.Cmd != ""
		}
		for _, n := range f.Needs {
			if root := findUp(dir, n); root != "" {
				return f, root, f.Cmd != ""
			}
		}
		return f, "", false
	}
	return formatter{}, "", false
}

func langIn(lang string, langs []string) bool {
	for _, l := range langs {
		if strings.EqualFold(l, lang) {
			return true
		}
	}
	return false
}

// formatSetting reads a format_on_save setting for d: a project's
// .inks-settings can only turn it off (so a cloned repo can't make inks
// run anything), then user settings, then defaults. With sub, it reads that
// entry of an object (case-insensitively), so objects merge per entry.
func (a *App) formatSetting(d *Doc, key, sub string) any {
	if entry(a.projectSettings(d)[key], sub) == false {
		return false
	}
	for _, v := range a.set.Layers(key) {
		if v = entry(v, sub); v != nil {
			return v
		}
	}
	return nil
}

func entry(v any, sub string) any {
	if sub == "" {
		return v
	}
	m, _ := v.(map[string]any)
	for k, x := range m {
		if strings.EqualFold(k, sub) {
			return x
		}
	}
	return nil
}

// projectSettings reads .inks-settings in the root of the workspace folder
// holding d.
func (a *App) projectSettings(d *Doc) map[string]any {
	root := ""
	for _, f := range a.folders {
		if d.Path != "" && strings.HasPrefix(d.Path, f+string(filepath.Separator)) && len(f) > len(root) {
			root = f
		}
	}
	if root == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(root, ".inks-settings"))
	if err != nil {
		return nil
	}
	m, _ := settings.ParseJSONC(string(data))
	return m
}

// loginPath is the PATH of a login shell, like builds get, found once.
var loginPath struct {
	sync.Mutex
	v string
}

func shellPath() string {
	loginPath.Lock()
	defer loginPath.Unlock()
	if loginPath.v != "" {
		return loginPath.v
	}
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// Markers, because a profile may print things of its own.
	out, _ := exec.CommandContext(ctx, sh, "-l", "-c", `printf '<inks-path>%s</inks-path>' "$PATH"`).Output()
	s := string(out)
	if i, j := strings.LastIndex(s, "<inks-path>"), strings.LastIndex(s, "</inks-path>"); i >= 0 && j > i {
		loginPath.v = s[i+len("<inks-path>") : j]
		return loginPath.v
	}
	return os.Getenv("PATH")
}

// runFormatter pipes text through cmdline in dir. It fails, rather than
// returning something wrong, when the command is missing, exits non-zero,
// runs past timeout, or prints nothing for non-empty input.
func runFormatter(cmdline, dir, file, text string, timeout time.Duration) (string, error) {
	env := append(os.Environ(), "PATH="+shellPath(), "file="+file) // before the clock starts
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// sh, not the login shell: profile output must not end up in the file.
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", cmdline)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = strings.NewReader(text)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	switch {
	case ctx.Err() != nil:
		return "", fmt.Errorf("the formatter took over %v", timeout)
	case err != nil:
		msg, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
		if msg == "" {
			msg = err.Error()
		}
		if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 127 {
			loginPath.Lock()
			loginPath.v = "" // maybe installed since: ask the shell again next time
			loginPath.Unlock()
		}
		return "", errors.New(msg)
	case out.Len() == 0 && strings.TrimSpace(text) != "":
		return "", errors.New("the formatter printed nothing")
	}
	return strings.ReplaceAll(out.String(), "\r\n", "\n"), nil
}

// formatEdits turns cur into next (cur starting at the beginning of line
// line) with one edit per changed run of lines, each trimmed to the bytes
// that differ, so carets and folds on untouched text stay where they are.
func formatEdits(line int, cur, next string) []buffer.Edit {
	a, b := strings.SplitAfter(cur, "\n"), strings.SplitAfter(next, "\n")
	off := make([]int, len(a)+1)
	for i, l := range a {
		off[i+1] = off[i] + len(l)
	}
	var edits []buffer.Edit
	ops := linediff.Diff(a, b, 1000)
	ai, bi := 0, 0
	for i := 0; i < len(ops); {
		if ops[i].Kind == '=' {
			ai, bi, i = ai+1, bi+1, i+1
			continue
		}
		a0, b0 := ai, bi
		for ; i < len(ops) && ops[i].Kind != '='; i++ {
			if ops[i].Kind == '-' {
				ai++
			} else {
				bi++
			}
		}
		old, repl := cur[off[a0]:off[ai]], strings.Join(b[b0:bi], "")
		p, s := commonAffix(old, repl)
		at := buffer.Pos{Line: line + a0}
		edits = append(edits, buffer.Edit{Start: buffer.EndOf(at, old[:p]), End: buffer.EndOf(at, old[:len(old)-s]), Text: repl[p : len(repl)-s]})
	}
	return edits
}

// formatDoc formats the selected lines (or the whole file, with no
// selection or !selOnly) and applies the result as one undoable edit.
// Nothing changes if the formatter fails.
func (a *App) formatDoc(d *Doc, selOnly bool) error {
	f, dir, ok := a.formatterFor(d)
	if !ok {
		return fmt.Errorf("no formatter for %s", d.Lang)
	}
	if d.M.ReadOnly {
		return errors.New("the file is read-only")
	}
	m := d.M
	var targets [][2]buffer.Pos
	for _, r := range m.Sels {
		if selOnly && !r.Empty() {
			s, e := r.Start(), r.End()
			if e.Col == 0 && e.Line > s.Line {
				e.Line--
			}
			targets = append(targets, [2]buffer.Pos{{Line: s.Line}, {Line: e.Line, Col: len(m.Buf.Line(e.Line))}})
		}
	}
	if len(targets) == 0 {
		targets = [][2]buffer.Pos{{{}, m.Buf.EndPos()}}
	}
	var edits []buffer.Edit
	for _, t := range targets {
		in := m.Buf.Slice(t[0], t[1])
		out, err := runFormatter(f.Cmd, dir, d.Path, in, formatTimeout)
		if err != nil {
			return err
		}
		if len(targets) > 1 || t[1] != m.Buf.EndPos() || t[0] != (buffer.Pos{}) {
			out = strings.TrimSuffix(out, "\n") // a selection's lines, without their last newline
		}
		edits = append(edits, formatEdits(t[0].Line, in, out)...)
	}
	if len(edits) > 0 {
		m.SetSels(m.Buf.Apply(edits, m.Sels, buffer.ApplyOptions{Kind: "format"}), m.Main)
	}
	return nil
}

// formatOnSave formats d before it's written, if it should be, and returns
// a note for the "Saved" status. It never stops the save.
func (a *App) formatOnSave(d *Doc) string {
	defer func() { d.fmtSkip = false }()
	if !a.formatOnSaveEnabled(d) {
		return ""
	}
	f, dir, ok := a.formatterFor(d)
	if !ok {
		return ""
	}
	if a.set.Bool("format_on_save_only_if_clean") && !a.wasClean(d, f, dir) {
		return " (not formatted: it wasn't formatted when opened; Format Document opts it in)"
	}
	if err := a.formatDoc(d, false); err != nil {
		return " (not formatted: " + err.Error() + ")"
	}
	return ""
}

// wasClean reports whether d was formatter-clean as inks read it (d.saved
// until the first save), or empty. The answer is kept for the session.
func (a *App) wasClean(d *Doc, f formatter, dir string) bool {
	if d.fmtClean == 0 || d.fmtClean == 2 {
		d.fmtClean = cleanState(f, dir, d.Path, d.saved)
	}
	return d.fmtClean > 0
}

// cleanState is 1 when text is empty or the formatter leaves it unchanged,
// else -1 (a formatter error counts as not clean).
func cleanState(f formatter, dir, file, text string) int8 {
	if strings.TrimSpace(text) == "" {
		return 1
	}
	if out, err := runFormatter(f.Cmd, dir, file, text, formatTimeout); err == nil && out == text {
		return 1
	}
	return -1
}

// formatStatus is the status bar text for d ("" when it has no formatter).
// It checks in the background whether d was clean, so the text is right
// before the first save.
func (a *App) formatStatus(d *Doc) string {
	f, dir, ok := a.formatterFor(d)
	if !ok {
		return ""
	}
	on := a.formatOnSaveEnabled(d)
	onlyClean := a.set.Bool("format_on_save_only_if_clean")
	if on && onlyClean && d.fmtClean == 0 {
		d.fmtClean = 2 // checking
		path, text := d.Path, d.saved
		go func() {
			c := cleanState(f, dir, path, text)
			a.Do(func() {
				if d.fmtClean == 2 {
					d.fmtClean = c
				}
			})
		}()
	}
	if on && (d.fmtClean >= 0 || !onlyClean) {
		return "Format on Save"
	}
	return "Format on Save: Off"
}

func (a *App) registerFormatCommands(reg func(name, caption string, fn func(map[string]any))) {
	reg("save_without_formatting", "File: Save Without Formatting", func(map[string]any) {
		if d := a.doc(); d != nil {
			d.fmtSkip = true
			a.save(d, nil)
		}
	})
	format := func(selOnly bool) func(map[string]any) {
		return func(map[string]any) {
			d := a.doc()
			if d == nil {
				return
			}
			if err := a.formatDoc(d, selOnly); err != nil {
				a.setStatus("Not formatted: "+err.Error(), 6*time.Second)
				return
			}
			if !selOnly {
				d.fmtClean = 1
			}
			a.setStatus("Formatted", 2*time.Second)
		}
	}
	reg("format_document", "Edit: Format Document", format(false))
	reg("format_selection", "Edit: Format Selection", format(true))
	reg("toggle_format_on_save", "Edit: Toggle Format on Save", func(map[string]any) {
		on := !a.set.Bool("format_on_save")
		a.setSetting("format_on_save", on)
		a.setStatus(map[bool]string{true: "Format on Save is on", false: "Format on Save is off"}[on], 3*time.Second)
	})
	reg("toggle_format_on_save_file", "Edit: Toggle Format on Save for This File", func(map[string]any) {
		d := a.doc()
		if d == nil {
			return
		}
		if !d.fmtOff && !a.formatOnSaveEnabled(d) {
			a.setStatus("Format on Save is off in Settings (format_on_save, format_on_save_syntaxes) or this project's .inks-settings", 6*time.Second)
			return
		}
		d.fmtOff = !d.fmtOff
		switch {
		case d.fmtOff:
			a.setStatus("Format on Save is off for "+d.Title()+" until inks quits", 4*time.Second)
		case d.fmtClean < 0 && a.set.Bool("format_on_save_only_if_clean"):
			a.setStatus("This file wasn't formatted when opened: Format Document opts it in", 6*time.Second)
		default:
			a.setStatus("Format on Save is on for "+d.Title(), 3*time.Second)
		}
	})
}
