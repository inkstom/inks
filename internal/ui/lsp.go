package ui

import (
	"encoding/json"
	"image"
	"image/color"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"gioui.org/layout"

	"inks/internal/buffer"
	"inks/internal/platform"
	"inks/internal/theme"
)

// platformAsk shows plugin dialogs (a variable so tests can answer them).
var platformAsk = platform.Ask

// Language servers come from the LSP package for Sublime Text and its helper
// packages (LSP-gopls, LSP-pyright…), which run in the plugin host. This file
// is the editor side they need: plugin API extras, text change events, hover,
// gutter marks and annotations, and handing goto definition, references and
// save over to LSP in views it serves (those with the "lsp_active" setting).

// lspAPI answers plugin API calls that need more than pyhost.api gives.
// ok is false to let api handle the call.
func (h *PyHost) lspAPI(a *App, d *Doc, method string, p map[string]any) (res any, ok bool, err error) {
	switch method {
	case "view_window":
		if d == nil || h.byID[d.ID] != nil {
			return nil, true, nil // output panels have no window
		}
		if w := h.s.ownerOf(d); w != nil {
			return w.id, true, nil
		}
		return nil, true, nil
	case "view_rowcol":
		if d == nil || pStr(p, "unit") == "" {
			return nil, false, nil
		}
		pos := d.pos(min(max(pInt(p, "pt"), 0), d.size()))
		return [2]int{pos.Line, colIn(d.M.Buf.Line(pos.Line)[:pos.Col], pStr(p, "unit"))}, true, nil
	case "view_text_point":
		if d == nil || pStr(p, "unit") == "" {
			return nil, false, nil
		}
		row := pInt(p, "row")
		if row >= d.M.Buf.LineCount() {
			return d.size(), true, nil
		}
		row = max(row, 0)
		line := d.M.Buf.Line(row)
		return d.pt(buffer.Pos{Line: row, Col: byteCol(line, pInt(p, "col"), pStr(p, "unit"))}), true, nil
	case "settings_get":
		// LSP formats on save only when inks' format on save gate allows it
		// (and, with format_on_save_only_if_clean, once the file is known clean).
		if pStr(p, "target") == "view" && pStr(p, "key") == "lsp_format_on_save" {
			if v := h.view(pInt(p, "ident")); v != nil && (!a.formatOnSaveEnabled(v) || a.set.Bool("format_on_save_only_if_clean") && v.fmtClean != 1) {
				return false, true, nil
			}
		}
		return nil, false, nil
	case "view_add_regions":
		var rs []buffer.Range
		for _, pr := range pairs(p["regions"]) {
			rs = append(rs, buffer.Range{Anchor: d.pos(pr[0]), Head: d.pos(pr[1])})
		}
		var notes []string
		if list, _ := p["annotations"].([]any); len(list) > 0 {
			for _, n := range list {
				s, _ := n.(string)
				notes = append(notes, htmlText(s))
			}
		}
		if d.regions == nil {
			d.regions = map[string]*regionSet{}
		}
		d.regions[pStr(p, "key")] = &regionSet{ranges: rs, scope: pStr(p, "scope"), flags: pInt(p, "flags"), icon: pStr(p, "icon"), annotations: notes}
		return nil, true, nil
	case "html_text":
		return htmlText(pStr(p, "html")), true, nil
	}
	return nil, false, nil
}

// colIn measures a line prefix in code points, or "utf8" bytes or "utf16" units.
func colIn(prefix, unit string) int {
	switch unit {
	case "utf8":
		return len(prefix)
	case "utf16":
		return len(utf16.Encode([]rune(prefix)))
	}
	return utf8.RuneCountInString(prefix)
}

// byteCol turns a column in unit into a byte offset in line (clamped).
func byteCol(line string, col int, unit string) int {
	if unit == "utf8" {
		return min(max(col, 0), len(line))
	}
	n := 0
	for i, r := range line {
		if n >= col {
			return i
		}
		n++
		if unit == "utf16" && r >= 0x10000 {
			n++
		}
	}
	return len(line)
}

// ---------------------------------------------------------------------------
// Text change events (what TextChangeListener.on_text_changed receives)

// lspChange is one replacement in the coordinates before it: the start and
// end as [pt, row, col, col_utf16, col_utf8], the new text, and the replaced
// length in UTF-8 and UTF-16.
func lspChange(d *Doc, e buffer.Edit, removed string) []any {
	prefix := d.M.Buf.Line(e.Start.Line)[:e.Start.Col] // unchanged by the edit
	a := []int{d.pt(e.Start), e.Start.Line, utf8.RuneCountInString(prefix), colIn(prefix, "utf16"), len(prefix)}
	b := []int{a[0] + utf8.RuneCountInString(removed), e.End.Line, a[2], a[3], a[4]}
	tail := removed
	if i := strings.LastIndexByte(removed, '\n'); i >= 0 {
		tail = removed[i+1:]
		b[2], b[3], b[4] = 0, 0, 0
	}
	b[2] += utf8.RuneCountInString(tail)
	b[3] += colIn(tail, "utf16")
	b[4] += len(tail)
	out := []any{a[0], a[1], a[2], a[3], a[4], b[0], b[1], b[2], b[3], b[4], e.Text, len(removed), colIn(removed, "utf16")}
	return out
}

// watchEdits records a document's edits for text change listeners.
func (h *PyHost) watchEdits(d *Doc) {
	if h.watched == nil {
		h.watched, h.changes = map[*Doc]bool{}, map[*Doc][]any{}
	}
	if h.watched[d] {
		return
	}
	h.watched[d] = true
	d.M.Buf.EditHooks = append(d.M.Buf.EditHooks, func(e buffer.Edit, _ buffer.Pos) {
		h.changes[d] = append(h.changes[d], lspChange(d, e, d.M.Buf.Removed))
	})
}

// sendTextChanges watches new documents and delivers pending edits.
func (h *PyHost) sendTextChanges(a *App) {
	if !h.events["on_text_changed"] {
		return
	}
	for _, d := range a.allDocs() {
		h.watchEdits(d)
	}
	h.flushTextChanges()
}

// flushTextChanges delivers the edits made since the last call, so plugins
// see them before any later event or command.
func (h *PyHost) flushTextChanges() {
	if len(h.changes) == 0 {
		return
	}
	pending := h.changes
	h.changes = map[*Doc][]any{}
	for d, list := range pending {
		h.event("on_text_changed", d, []any{list, d.M.Buf.Version()}, nil)
	}
}

// windowEvent tells listeners about a window (on_pre_close_window…).
func (h *PyHost) windowEvent(name string, w *App) {
	if !h.ready || !h.events[name] {
		return
	}
	h.request("event", map[string]any{"name": name, "window": w.id, "args": []any{}}, nil)
}

// ---------------------------------------------------------------------------
// Hover

// hoverMoved asks plugins about the text under a resting pointer.
func (a *App) hoverMoved(d *Doc, p buffer.Pos) {
	h := a.py
	if !h.ready || !h.events["on_hover"] || (h.hoverDoc == d && h.hoverPos == p) {
		return
	}
	h.hoverDoc, h.hoverPos = d, p
	if h.hoverTimer != nil {
		h.hoverTimer.Stop()
	}
	h.hoverTimer = time.AfterFunc(500*time.Millisecond, func() {
		a.Do(func() {
			if h.hoverDoc == d && h.hoverPos == p && a.isOpen(d) && p.Line < d.M.Buf.LineCount() {
				h.event("on_hover", d, []any{d.pt(p), 1}, nil)
			}
		})
	})
}

// ---------------------------------------------------------------------------
// Commands handed to LSP

// lspActive reports whether a language server serves d.
func (a *App) lspActive(d *Doc) bool {
	on, _ := d.overrides["lsp_active"].(bool)
	return on && a.py.ready
}

// lspRun runs an LSP command on d when a language server serves it.
func (a *App) lspRun(name string, d *Doc, args map[string]any) bool {
	if d == nil || !a.lspActive(d) || a.py.commands[name] == "" {
		return false
	}
	return a.py.runCommand(name, args, d)
}

func (a *App) registerLSPCommands(reg func(name, caption string, fn func(map[string]any))) {
	reg("find_references", "Goto: Find References", func(map[string]any) {
		if !a.lspRun("lsp_symbol_references", a.doc(), nil) {
			a.setStatus("Find References needs a language server: install the LSP package and a helper such as LSP-gopls", 0)
		}
	})
}

func init() {
	DefaultBindings = append(DefaultBindings, Binding{Keys: []string{"shift+f12"}, Command: "find_references"})
}

// lspBeforeSave lets LSP run its save tasks (format on save, code actions,
// will-save) first: it saves through the save command when done. It returns
// wait when LSP took over, else the callback to run after saving.
func (a *App) lspBeforeSave(d *Doc, then func()) (func(), bool) {
	h := a.py
	if h.lspSaving == nil {
		h.lspSaving = map[*Doc]func(){}
	}
	if pending, ok := h.lspSaving[d]; ok { // LSP is done and saves now
		delete(h.lspSaving, d)
		if pending != nil && then != nil {
			first := pending
			return func() { first(); then() }, false
		} else if pending != nil {
			return pending, false
		}
		return then, false
	}
	if !a.lspActive(d) || h.commands["lsp_save"] == "" {
		return then, false
	}
	h.lspSaving[d] = then
	if !h.runCommand("lsp_save", map[string]any{"async": true}, d) {
		delete(h.lspSaving, d)
		return then, false
	}
	// Never leave a file unsaved because a server hung.
	time.AfterFunc(4*time.Second, func() {
		a.Do(func() {
			if _, ok := h.lspSaving[d]; ok && a.isOpen(d) {
				a.save(d, nil)
			}
		})
	})
	return nil, true
}

// ---------------------------------------------------------------------------
// Drawing: gutter icons and end-of-line annotations for plugin regions

func (a *App) regionColor(scope string) color.NRGBA {
	switch {
	case strings.Contains(scope, "redish") || strings.Contains(scope, "error") || strings.Contains(scope, "invalid"):
		return a.scheme.Deleted
	case strings.Contains(scope, "yellowish") || strings.Contains(scope, "orangish") || strings.Contains(scope, "warning"):
		return a.scheme.Modified
	case strings.Contains(scope, "greenish"):
		return a.scheme.Added
	}
	return a.scheme.Caret
}

// drawRegionIcon marks a line in the gutter when a region with an icon
// starts on it (diagnostics), the most severe color winning.
func (a *App) drawRegionIcon(gtx layout.Context, d *Doc, r visRow, g editorGeom) {
	var c color.NRGBA
	found, rank := false, 99
	for _, rs := range d.regions {
		if rs.icon == "" || rs.flags&128 != 0 {
			continue
		}
		for _, rg := range rs.ranges {
			if rg.Start().Line == r.line {
				if k := severityRank(rs.scope); k < rank {
					c, found, rank = a.regionColor(rs.scope), true, k
				}
				break
			}
		}
	}
	if !found {
		return
	}
	sz := gtx.Dp(6)
	y := r.y + (g.lineH-sz)/2
	fillRound(gtx.Ops, image.Rect(gtx.Dp(2), y, gtx.Dp(2)+sz, y+sz), sz/2, c)
}

func severityRank(scope string) int {
	for i, k := range []string{"error", "warning", "info", "hint"} {
		if strings.Contains(scope, k) {
			return i
		}
	}
	return 4
}

// drawAnnotations shows region annotations (inline diagnostics) after the
// end of their line.
func (a *App) drawAnnotations(gtx layout.Context, d *Doc, vis []visRow, tx, baseline int, g editorGeom) {
	px := a.uiPx(gtx) - gtx.Dp(1)
	for _, rs := range d.regions {
		if len(rs.annotations) == 0 {
			continue
		}
		c := theme.Mix(a.regionColor(rs.scope), a.scheme.Bg, 0.2)
		for i, rg := range rs.ranges {
			if i >= len(rs.annotations) || rs.annotations[i] == "" {
				continue
			}
			for _, r := range vis {
				if r.line != rg.End().Line || !r.lastOfLine {
					continue
				}
				line := d.M.Buf.Line(r.line)
				x := g.xAt(tx, line, len(line), r, d.M.TabSize) + gtx.Dp(24)
				a.fonts.Draw(gtx.Ops, strings.ReplaceAll(rs.annotations[i], "\n", "  "), x, r.y+baseline, c, a.fonts.UI, px)
			}
		}
	}
}

// decodeCompletionCommand splits "name {json args}" (a command completion).
func decodeCompletionCommand(s string) (string, map[string]any) {
	name, raw, _ := strings.Cut(s, " ")
	var args map[string]any
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &args)
	}
	return name, args
}
