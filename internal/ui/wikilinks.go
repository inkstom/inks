package ui

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"gioui.org/layout"

	"inks/internal/buffer"
	"inks/internal/fuzzy"
	"inks/internal/platform"
	"inks/internal/vault"
)

// Obsidian-style Markdown: [[wikilinks]] resolved through a per-vault index
// (internal/vault), shown underlined in the editor (dashed when they lead
// nowhere), followed with ⌘-click or F12, completed after [[, and kept
// working when a note is renamed. "wikilinks": false turns it all off.

// vaults holds one index per vault root, shared by every window.
var vaults struct {
	sync.Mutex
	m     map[string]*vault.Index
	roots map[string]string // folder → its vault root
}

// vaultFor returns the index of the vault holding the note at p, building
// it in the background the first time. It is nil when wikilinks are off or
// p isn't a Markdown file.
func (a *App) vaultFor(p string) *vault.Index {
	if p == "" || !a.set.Bool("wikilinks") || !strings.EqualFold(filepath.Ext(p), ".md") {
		return nil
	}
	vaults.Lock()
	defer vaults.Unlock()
	if vaults.m == nil {
		vaults.m, vaults.roots = map[string]*vault.Index{}, map[string]string{}
	}
	dir := filepath.Dir(p)
	root, ok := vaults.roots[dir]
	if !ok {
		root = vault.Root(p, a.folders)
		vaults.roots[dir] = root
	}
	if x := vaults.m[root]; x != nil {
		return x
	}
	x := vault.New(root)
	vaults.m[root] = x
	go func() {
		start := time.Now()
		x.Build()
		took, n := time.Since(start).Round(time.Millisecond), len(x.Entries())
		a.Do(func() { a.setStatus(fmt.Sprintf("Indexed %d notes in %s (%v)", n, tildify(root), took), 0) })
	}()
	return x
}

// noteVault is vaultFor the note shown by d (a preview shows its source).
func (a *App) noteVault(d *Doc) *vault.Index {
	d = srcDoc(d)
	if !isMarkdown(d) {
		return nil
	}
	return a.vaultFor(d.Path)
}

// srcDoc is the document d shows: its source for a side preview.
func srcDoc(d *Doc) *Doc {
	if d != nil && d.pv != nil {
		return d.pv.src
	}
	return d
}

// refreshVaults brings every built index up to date with the disk, in the
// background (called by the window's file watcher tick).
func (a *App) refreshVaults() {
	vaults.Lock()
	defer vaults.Unlock()
	for _, x := range vaults.m {
		if x.Ready() {
			go func() {
				if x.Refresh() {
					a.Do(func() {})
				}
			}()
		}
	}
}

// linkAt is the link covering p (or ending right at it) on p's line.
func linkAt(d *Doc, p buffer.Pos) (vault.Link, bool) {
	for _, l := range vault.ParseLine(d.M.Buf.Line(p.Line), p.Line) {
		if p.Col >= l.Col && p.Col <= l.End {
			return l, true
		}
	}
	return vault.Link{}, false
}

// followLinkAt follows the link at p, reporting whether there was one
// (⌘-click and F12).
func (a *App) followLinkAt(d *Doc, p buffer.Pos) bool {
	if a.noteVault(d) == nil {
		return false
	}
	l, ok := linkAt(d, p)
	if !ok {
		return false
	}
	a.followLink(d, l)
	return true
}

// followLink opens the note or file a link points at, at its heading or
// block; a link that leads nowhere offers to create the note.
func (a *App) followLink(d *Doc, l vault.Link) {
	x := a.noteVault(d)
	src := srcDoc(d)
	if x == nil {
		return
	}
	if !x.Ready() {
		a.setStatus("Still indexing the vault…", 0)
		return
	}
	target := x.ResolveLink(l, src.Path)
	if target == "" {
		a.offerNewNote(x, l, src.Path)
		return
	}
	if d.pv != nil {
		a.activate(src) // open beside the source, not in the preview's group
	}
	nd := a.openPath(target)
	if nd == nil {
		return
	}
	nd.preview = false
	if l.Sub != "" {
		jumpToSub(nd, l.Sub)
	}
	if d.reading && d.pv == nil && isMarkdown(nd) {
		a.setReading(nd, true)
	}
}

// jumpToSub puts the caret on a note's heading ("Heading", or "A#B" for
// B under A) or on the line carrying a ^block id.
func jumpToSub(d *Doc, sub string) {
	m := d.M
	if i := strings.LastIndex(sub, "#"); i >= 0 {
		sub = sub[i+1:]
	}
	want := strings.ToLower(strings.TrimSpace(sub))
	for l := 0; l < m.Buf.LineCount(); l++ {
		line := strings.TrimSpace(m.Buf.Line(l))
		var hit bool
		if strings.HasPrefix(want, "^") {
			hit = strings.HasSuffix(strings.ToLower(line), " "+want) || strings.ToLower(line) == want
		} else if strings.HasPrefix(line, "#") {
			hit = strings.ToLower(strings.TrimSpace(strings.Trim(line, "#"))) == want
		}
		if hit {
			m.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: l})}, 0)
			d.reveal, d.centerOnReveal = true, true
			return
		}
	}
}

// offerNewNote asks before creating the note an unresolved link names.
func (a *App) offerNewNote(x *vault.Index, l vault.Link, from string) {
	p := x.NewNotePath(l.Target, from)
	if !l.Wiki {
		p = filepath.Join(filepath.Dir(from), filepath.FromSlash(l.Target))
		if filepath.Ext(p) == "" {
			p += ".md"
		}
	}
	if !strings.EqualFold(filepath.Ext(p), ".md") {
		a.setStatus("No such file: "+l.Target, 0)
		return
	}
	go func() {
		choice := platform.Ask("Create “"+strings.TrimSuffix(filepath.Base(p), ".md")+"”?", "No note is called that yet. It would be created as "+tildify(p)+".", []string{"Cancel", "Create Note"}, 1, 0)
		if choice == 1 {
			a.Do(func() { a.createNote(x, p) })
		}
	}()
}

// createNote makes an empty note (and its folders) and opens it.
func (a *App) createNote(x *vault.Index, p string) *Doc {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		a.setStatus(err.Error(), 0)
		return nil
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err == nil {
		f.Close()
	} else if !os.IsExist(err) {
		a.setStatus(err.Error(), 0)
		return nil
	}
	x.Update(p)
	a.afterFileChange()
	d := a.openPath(p)
	if d != nil {
		d.preview = false
	}
	return d
}

// drawLinks underlines the links on the visible lines: solid when they
// resolve, dashed when they lead nowhere.
func (a *App) drawLinks(gtx layout.Context, d *Doc, first, last int, rangeOnRows func(st, en buffer.Pos, paint func(image.Rectangle, bool))) {
	x := a.noteVault(d)
	if x == nil || !x.Ready() {
		return
	}
	col := a.chrome.Accent
	th := max(1, gtx.Dp(1))
	for ln := first; ln <= last && ln < d.M.Buf.LineCount(); ln++ {
		for _, l := range vault.ParseLine(d.M.Buf.Line(ln), ln) {
			ok := x.ResolveLink(l, d.Path) != ""
			rangeOnRows(buffer.Pos{Line: ln, Col: l.Col}, buffer.Pos{Line: ln, Col: l.End}, func(rr image.Rectangle, _ bool) {
				y := rr.Max.Y - gtx.Dp(3)
				if ok {
					fill(gtx.Ops, image.Rect(rr.Min.X, y, rr.Max.X, y+th), col)
					return
				}
				step := gtx.Dp(3)
				for x0 := rr.Min.X; x0 < rr.Max.X; x0 += 2 * step {
					fill(gtx.Ops, image.Rect(x0, y, min(x0+step, rr.Max.X), y+th), a.scheme.Gutter)
				}
			})
		}
	}
}

// ---------------------------------------------------------------------------
// Completion after [[ (notes and aliases) and [[Note# (headings).

var wikiOpenRe = regexp.MustCompile(`\[\[([^\[\]|\n]*)$`)

// wikiPrefix is the text typed after [[ (or after # for a heading) before
// the caret, if the caret is in an open wikilink.
func wikiPrefix(d *Doc) (note, sub string, heading, ok bool) {
	h := d.M.MainSel().Head
	line := d.M.Buf.Line(h.Line)
	m := wikiOpenRe.FindStringSubmatch(line[:h.Col])
	if m == nil {
		return "", "", false, false
	}
	note, sub, heading = strings.Cut(m[1], "#")
	return note, sub, heading, true
}

// wikiComplete fills the completion list when the caret is in an open
// wikilink, reporting whether it is (then word completion stays away).
func (c *Completer) wikiComplete(d *Doc) bool {
	a := c.a
	c.wiki, c.wikiSkip = false, false
	x := a.noteVault(d)
	if x == nil || d.pv != nil || len(d.M.Sels) != 1 {
		return false
	}
	note, sub, heading, ok := wikiPrefix(d)
	if !ok {
		return false
	}
	h := d.M.MainSel().Head
	closing := "]]"
	if strings.HasPrefix(d.M.Buf.Line(h.Line)[h.Col:], "]]") {
		closing, c.wikiSkip = "", true
	}
	var items []completion
	prefix := note
	score := func(q, s string) (float64, bool) {
		if q == "" {
			return 0, true
		}
		r, ok := fuzzy.Match(q, s)
		if ok && strings.HasPrefix(strings.ToLower(s), strings.ToLower(q)) {
			r.Score += 50
		}
		return r.Score, ok
	}
	if heading {
		prefix = sub
		target := d.Path
		if note != "" {
			target = x.Resolve(note, d.Path)
		}
		hs := x.Headings(target)
		if target == d.Path {
			hs = vault.Parse(d.M.Buf.Text("\n")).Headings // unsaved headings too
		}
		for _, hd := range hs {
			if s, ok := score(sub, hd.Text); ok {
				items = append(items, completion{label: hd.Text, apply: hd.Text + closing, detail: strings.Repeat("#", hd.Level), score: s})
			}
		}
	} else {
		for _, e := range c.vaultEntries(x) {
			if e.Path == d.Path {
				continue
			}
			if s, ok := score(note, e.Title); ok {
				items = append(items, completion{label: e.Title, apply: e.Path, detail: filepath.Dir(e.Rel), score: s})
			}
			for _, al := range e.Aliases {
				if s, ok := score(note, al); ok && note != "" {
					items = append(items, completion{label: al, apply: e.Path, detail: "alias of " + e.Title, snippet: true, score: s - 1})
				}
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].score > items[j].score })
	items = items[:min(len(items), 200)]
	if !heading {
		for i := range items {
			lp := x.LinkPath(items[i].apply)
			if items[i].snippet { // an alias: [[Note|alias]]
				lp += "|" + items[i].label
			}
			items[i].apply, items[i].snippet = lp+closing, false
		}
	}
	c.doc, c.prefix, c.ver, c.items, c.index = d, prefix, d.M.Buf.Version(), items, 0
	c.visible, c.wiki = len(items) > 0, true
	return true
}

// vaultEntries caches the index's note list until the index changes.
func (c *Completer) vaultEntries(x *vault.Index) []vault.Entry {
	if g := x.Gen(); c.entIdx != x || c.entGen != g {
		c.entIdx, c.entGen, c.ents = x, g, x.Entries()
	}
	return c.ents
}

// currentPrefix is what the open list completes at the caret now.
func (c *Completer) currentPrefix(d *Doc) string {
	if !c.wiki {
		return prefixAt(d)
	}
	note, sub, heading, ok := wikiPrefix(d)
	switch {
	case !ok:
		return "\x00" // left the link: close the list
	case heading:
		return sub
	}
	return note
}

// ---------------------------------------------------------------------------
// Renaming a note updates the links to it.

// renameWithLinks renames a note, first offering to update the links to it
// across the vault when there are any. It reports false (and does nothing)
// when the file isn't a note in a ready vault, so the caller renames as
// usual.
func (a *App) renameWithLinks(old, p string) bool {
	x := a.vaultFor(old)
	if x == nil || !x.Ready() {
		return false
	}
	// Count off the UI thread (a much-linked note takes a moment), from the
	// open documents' text as it is now and the rest from disk.
	open := map[string]string{}
	for _, w := range a.windows {
		for _, d := range w.allDocs() {
			if d.Path != "" && isMarkdown(d) {
				open[d.Path] = d.M.Buf.Text("\n")
			}
		}
	}
	go func() {
		links, files := 0, 0
		for _, f := range a.renameTargets(x, old, p) {
			text, ok := open[f]
			if !ok {
				data, _ := os.ReadFile(f)
				text = string(data)
			}
			if n := len(x.RenameEdits(f, text, old, p)); n > 0 {
				links, files = links+n, files+1
			}
		}
		choice := 0
		if links > 0 {
			choice = platform.Ask(fmt.Sprintf("Update %d %s in %d %s?", links, plural(links, "link"), files, plural(files, "note")),
				"“"+filepath.Base(old)+"” becomes “"+filepath.Base(p)+"”. Open notes get undoable edits; the others are rewritten on disk.",
				[]string{"Don't Update", "Cancel", "Update Links"}, 2, 1)
		}
		if choice == 1 {
			return
		}
		a.Do(func() {
			if err := a.renameNote(x, old, p, choice == 2); err != nil {
				a.setStatus(err.Error(), 0)
			}
		})
	}()
	return true
}

func plural(n int, s string) string {
	if n == 1 {
		return s
	}
	return s + "s"
}

// renameTargets lists the notes whose text a rename may change.
func (a *App) renameTargets(x *vault.Index, old, p string) []string {
	files := x.Linkers(old)
	if filepath.Dir(old) != filepath.Dir(p) && !contains(files, old) {
		files = append(files, old) // its own relative links move with it
	}
	return files
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// noteText is a note's text: the open buffer's, else the file's.
func (a *App) noteText(p string) string {
	if _, d := a.findOpen(p); d != nil {
		return d.M.Buf.Text("\n")
	}
	data, _ := os.ReadFile(p)
	return string(data)
}

// renameNote renames old to p and, if update, rewrites the links to it:
// undoable edits in open documents (saved when they had no other unsaved
// changes), atomic rewrites of closed files.
func (a *App) renameNote(x *vault.Index, old, p string, update bool) error {
	type job struct {
		path  string
		doc   *Doc
		text  string
		edits []vault.Edit
	}
	var jobs []job
	if update {
		for _, f := range a.renameTargets(x, old, p) {
			_, d := a.findOpen(f)
			text := a.noteText(f)
			if e := x.RenameEdits(f, text, old, p); len(e) > 0 {
				jobs = append(jobs, job{f, d, text, e})
			}
		}
	}
	if err := os.Rename(old, p); err != nil {
		return err
	}
	a.pathMoved(old, p)
	x.Remove(old)
	x.Update(p)
	n := 0
	var failed []string
	for _, j := range jobs {
		if j.path == old {
			j.path = p
		}
		n += len(j.edits)
		if d := j.doc; d != nil {
			clean := !d.Dirty()
			edits := make([]buffer.Edit, len(j.edits))
			for i, e := range j.edits {
				edits[i] = buffer.Edit{Start: d.M.Buf.PosAt(e.Start), End: d.M.Buf.PosAt(e.End), Text: e.Text}
			}
			d.M.Buf.BreakUndoGroup()
			d.M.SetSels(d.M.Buf.Apply(edits, d.M.Sels, buffer.ApplyOptions{Kind: "rename links"}), d.M.Main)
			d.M.Buf.BreakUndoGroup()
			if clean && d.Path != "" {
				if err := d.Save(a.set); err != nil {
					failed = append(failed, filepath.Base(j.path))
				}
			}
		} else if err := writeAtomic(j.path, vault.Apply(j.text, j.edits)); err != nil {
			failed = append(failed, filepath.Base(j.path))
		}
		x.Update(j.path)
	}
	a.afterFileChange()
	if len(failed) > 0 {
		return fmt.Errorf("Renamed, but couldn't update links in %s", strings.Join(failed, ", "))
	}
	if update {
		a.setStatus(fmt.Sprintf("Renamed to %s and updated %d %s in %d %s", filepath.Base(p), n, plural(n, "link"), len(jobs), plural(len(jobs), "note")), 0)
	}
	return nil
}

// writeAtomic replaces a file's contents through a temporary file in the
// same folder, so a crash leaves the old or the new text, never half.
func writeAtomic(p, text string) error {
	mode := os.FileMode(0o644)
	if st, err := os.Stat(p); err == nil {
		mode = st.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(p), "."+filepath.Base(p)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if err == nil {
		err = f.Sync()
	}
	if err == nil {
		err = f.Chmod(mode)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
