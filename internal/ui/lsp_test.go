package ui

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gioui.org/app"

	"inks/internal/buffer"
	"inks/internal/settings"
)

// Text change events carry both ends in code points, UTF-16 and UTF-8.
func TestLSPChange(t *testing.T) {
	t.Setenv("INKS_USER_DATA", t.TempDir())
	d := newDoc("é😀ab\ncd", "", settings.Load(), func() {})
	var got []any
	d.M.Buf.EditHooks = append(d.M.Buf.EditHooks, func(e buffer.Edit, _ buffer.Pos) {
		got = lspChange(d, e, d.M.Buf.Removed)
	})
	// Replace "ab\nc" (from after the emoji) with "X".
	d.M.Buf.Apply([]buffer.Edit{{Start: buffer.Pos{Line: 0, Col: len("é😀")}, End: buffer.Pos{Line: 1, Col: 1}, Text: "X"}}, nil, buffer.ApplyOptions{})
	want := []any{2, 0, 2, 3, 6, 6, 1, 1, 1, 1, "X", 4, 4}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lspChange = %v, want %v", got, want)
	}
	if c := byteCol("é😀ab", 3, "utf16"); c != len("é😀") {
		t.Fatalf("byteCol utf16 = %d", c)
	}
}

// lsp_format_on_save is forced off where inks' format on save gate is.
func TestLSPFormatOnSaveGate(t *testing.T) {
	t.Setenv("INKS_USER_DATA", t.TempDir())
	dir := t.TempDir()
	p := filepath.Join(dir, "main.go")
	_ = os.WriteFile(p, []byte("package main\n"), 0o644)
	s := NewShared()
	a := newApp(s, new(app.Window))
	s.windows = append(s.windows, a)
	d := a.openPath(p)
	d.fmtClean = 1 // known clean, for format_on_save_only_if_clean
	get := func() (any, bool) {
		res, ok, _ := s.py.lspAPI(a, d, "settings_get", map[string]any{"target": "view", "ident": float64(d.ID), "key": "lsp_format_on_save"})
		return res, ok
	}
	if _, ok := get(); ok {
		t.Fatal("gate on: the view's own setting should be read")
	}
	d.fmtOff = true
	if res, ok := get(); !ok || res != false {
		t.Fatalf("gate off: got %v %v", res, ok)
	}
}

// "Preferences: LSP Settings" opens the package defaults beside the user file.
func TestEditPackageSettings(t *testing.T) {
	data := t.TempDir()
	t.Setenv("INKS_USER_DATA", data)
	base := filepath.Join(data, "Packages", "LSP", "LSP.sublime-settings")
	_ = os.MkdirAll(filepath.Dir(base), 0o755)
	_ = os.WriteFile(base, []byte("{}\n"), 0o644)
	a := newApp(NewShared(), new(app.Window))
	a.run("edit_settings", map[string]any{"base_file": "${packages}/LSP/LSP.sublime-settings", "default": "{\n\t$0\n}\n"})
	var ro, user *Doc
	for _, d := range a.allDocs() {
		switch d.Path {
		case base:
			ro = d
		case filepath.Join(settings.UserDir(), "LSP.sublime-settings"):
			user = d
		}
	}
	if ro == nil || !ro.M.ReadOnly || user == nil || user.M.Buf.Text("\n") != "{\n\t\n}\n" {
		t.Fatalf("defaults %v, user %v", ro, user)
	}
}
