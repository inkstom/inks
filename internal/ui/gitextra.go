package ui

import (
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"

	"inks/internal/buffer"
	"inks/internal/gitx"
	"inks/internal/linediff"
	"inks/internal/platform"
	"inks/internal/syntax"
	"inks/internal/theme"
)

// More git: inline blame for the caret line, the commit behind it, and
// stage/revert of single changes (hunks) or whole files. Git runs in the
// background; buffers change on the UI goroutine as one undoable edit.

const (
	blameDelay    = 600 * time.Millisecond // idle time before the inline blame shows
	blameMaxBytes = 1 << 20                // files larger than this are not blamed
)

var errNoRepo = errors.New("not in a git repository")

// docGit is a document's git state beyond the gutter marks.
type docGit struct {
	hunks     []linediff.Hunk // changes against gitBase, for gitMarksVer
	blame     []gitx.Commit   // the commit of each line at HEAD
	blameKey  string          // the HEAD read and file version blame belongs to
	blaming   bool
	blameRect image.Rectangle // the inline blame's hit area, last frame
	diff      *diffView       // a side of Open Changes (gitdiff.go)
	// changesPending opens Open Changes once the HEAD version is read.
	changesPending bool
}

// inRepo reports whether d's file is known to be inside a repository.
func (a *App) inRepo(d *Doc) bool {
	return d != nil && d.Path != "" && a.git.cachedRoot(filepath.Dir(d.Path)) != ""
}

func docLines(d *Doc) []string { return strings.Split(d.M.Buf.Text("\n"), "\n") }

// changes returns d's hunks against HEAD, diffing now if the background
// diff is behind the text.
func (a *App) changes(d *Doc) []linediff.Hunk {
	if !d.gitTracked {
		return nil
	}
	if d.gitMarksVer == d.M.Buf.Version() {
		return d.gx.hunks
	}
	return linediff.Hunks(linediff.Diff(d.gitBase, docLines(d), 4000))
}

// blameAt returns the commit of a buffer line. Uncommitted lines (changed,
// added, or in a new file) give a Commit with no hash. ok is false while
// unknown.
func (a *App) blameAt(d *Doc, line int) (c gitx.Commit, ok bool) {
	if d.Path == "" || d.gitBaseAt.IsZero() {
		return c, false
	}
	if !d.gitTracked {
		s := a.git.statusOf(d.Path)
		return c, s == '?' || s == 'A'
	}
	if d.gitMarksVer != d.M.Buf.Version() {
		return c, false
	}
	old := linediff.OldLine(d.gx.hunks, line)
	if old < 0 {
		return c, true
	}
	a.loadBlame(d)
	if old >= len(d.gx.blame) {
		return c, false
	}
	return d.gx.blame[old], true
}

// loadBlame runs git blame once per HEAD read and file version (so saves,
// HEAD moves and outside changes refresh it).
func (a *App) loadBlame(d *Doc) {
	key := d.gitBaseAt.String() + "|" + d.modTime.String()
	if d.gx.blameKey == key || d.gx.blaming {
		return
	}
	d.gx.blameKey, d.gx.blame = key, nil
	size := 0
	for _, l := range d.gitBase {
		size += len(l) + 1
	}
	if size > blameMaxBytes {
		return
	}
	d.gx.blaming = true
	path := d.Path
	go func() {
		var lines []gitx.Commit
		if root, rel := a.git.repoPath(path); root != "" {
			lines, _ = gitx.Blame(root, rel)
		}
		a.Do(func() {
			d.gx.blaming = false
			if d.gx.blameKey == key {
				d.gx.blame = lines
			}
		})
	}()
}

// drawInlineBlame writes the caret line's blame, dimmed, after its text
// once the caret has rested for blameDelay.
func (a *App) drawInlineBlame(gtx layout.Context, d *Doc, vis []visRow, tx, baseline int, g editorGeom) {
	d.gx.blameRect = image.Rectangle{}
	if a.drawGroup != a.focus || d.composing || !a.set.Bool("git_blame_inline") || !a.inRepo(d) {
		return
	}
	if at := d.blink.Add(blameDelay); gtx.Now.Before(at) {
		gtx.Execute(op.InvalidateCmd{At: at})
		return
	}
	line := d.M.MainSel().Head.Line
	c, ok := a.blameAt(d, line)
	if !ok {
		return
	}
	for _, r := range vis {
		if r.line != line || !r.lastOfLine {
			continue
		}
		fnt := a.fonts.UI
		fnt.Style = font.Italic
		px := a.uiPx(gtx) - gtx.Dp(1)
		text := c.Label(time.Now())
		x := g.xAt(tx, d.M.Buf.Line(line), len(d.M.Buf.Line(line)), r, d.M.TabSize) + gtx.Dp(32)
		a.fonts.Draw(gtx.Ops, text, x, r.y+baseline, theme.Mix(a.scheme.Fg, a.scheme.Bg, 0.45), fnt, px)
		d.gx.blameRect = image.Rect(x, r.y, x+a.fonts.Width(text, fnt, px), r.y+g.lineH)
	}
}

// gitClick handles a press on the inline blame (show the commit) or on a
// gutter change mark (the change's menu).
func (a *App) gitClick(gtx layout.Context, d *Doc, g editorGeom, p f32.Point) bool {
	pt := image.Pt(int(p.X), int(p.Y))
	if pt.In(d.gx.blameRect) {
		a.showCommit(d, d.M.MainSel().Head.Line)
		return true
	}
	if g.gutterW == 0 || pt.X >= gtx.Dp(8) || len(d.gitMarks) != d.M.Buf.LineCount() {
		return false
	}
	line := a.posAt(d, g, p).Line
	if d.gitMarks[line] == linediff.None {
		return false
	}
	a.changeMenu(d, line)
	return true
}

// changeMenu pops up the HEAD text of the change at line, with Revert and
// Stage.
func (a *App) changeMenu(d *Doc, line int) {
	h, ok := linediff.HunkAt(a.changes(d), line, d.M.Buf.LineCount())
	if !ok {
		return
	}
	var m []menuEntry
	old := d.gitBase[h.A0:h.A1]
	for i, l := range old {
		if i == 12 {
			m = append(m, menuEntry{label: fmt.Sprintf("… %d more lines", len(old)-i), disabled: true})
			break
		}
		l = strings.ReplaceAll(l, "\t", "    ")
		if utf8.RuneCountInString(l) > 100 {
			l = string([]rune(l)[:100]) + "…"
		}
		m = append(m, menuEntry{label: "− " + l, disabled: true})
	}
	if len(old) == 0 {
		m = append(m, menuEntry{label: "Added lines", disabled: true})
	}
	m = append(m, menuSep,
		menuEntry{label: "Revert Change", cmd: "git_revert_change", fn: func() { a.revertChange(d, line) }},
		menuEntry{label: "Stage Change", cmd: "git_stage_change", fn: func() { a.stageChange(d, line) }})
	a.showMenu(m)
}

// replaceText sets d's text as one undoable edit, keeping the selections.
func (a *App) replaceText(d *Doc, text, kind string) {
	e, ok := diffEdit(d.M.Buf, d.M.Buf.Text("\n"), text)
	if !ok {
		return
	}
	d.M.Buf.BreakUndoGroup()
	sels := d.M.Buf.Apply([]buffer.Edit{e}, d.M.Sels, buffer.ApplyOptions{Kind: kind})
	d.M.SetSels(sels, min(d.M.Main, len(sels)-1))
	d.M.Buf.BreakUndoGroup()
	a.afterEdit(d)
}

// revertChange puts back the HEAD lines of the change at line.
func (a *App) revertChange(d *Doc, line int) {
	h, ok := linediff.HunkAt(a.changes(d), line, d.M.Buf.LineCount())
	if !ok {
		a.setStatus("No change on this line", 0)
		return
	}
	cur := docLines(d)
	a.replaceText(d, strings.Join(slices.Concat(cur[:h.B0], d.gitBase[h.A0:h.A1], cur[h.B1:]), "\n"), "revert")
}

// stageChange stages the change at line, as the buffer has it, by applying
// a patch to the index.
// shortcut: the patch is made against HEAD, so it fails if the index already
// differs from HEAD around the change; diff against the index if that bites.
func (a *App) stageChange(d *Doc, line int) {
	h, ok := linediff.HunkAt(a.changes(d), line, d.M.Buf.LineCount())
	if !ok {
		a.setStatus("No change on this line", 0)
		return
	}
	cur := docLines(d)
	base := d.gitBase
	staged := slices.Concat(base[:h.A0], cur[h.B0:h.B1], base[h.A1:])
	if d.CRLF {
		base, staged = withCR(base), withCR(staged)
	}
	path := d.Path
	go func() {
		err := errNoRepo
		if root, rel := a.git.repoPath(path); root != "" {
			err = gitx.StagePatch(root, gitx.Patch(rel, base, staged))
		}
		a.Do(func() { a.gitDone("Staged the change", "Unable to stage the change", err) })
	}()
}

// withCR restores the "\r" of CRLF line endings (the last element has none).
func withCR(lines []string) []string {
	out := slices.Clone(lines)
	for i := range len(out) - 1 {
		out[i] += "\r"
	}
	return out
}

func (a *App) gitDone(ok, fail string, err error) {
	if err != nil {
		a.setStatus(fail+": "+err.Error(), 8*time.Second)
		return
	}
	a.setStatus(ok, 0)
	a.refreshGit()
}

// stageFile saves d if needed and runs git add on it.
func (a *App) stageFile(d *Doc) {
	path := d.Path
	stage := func() {
		go func() {
			err := errNoRepo
			if root, rel := a.git.repoPath(path); root != "" {
				_, err = gitx.Run(root, "", "add", "--", rel)
			}
			a.Do(func() { a.gitDone("Staged "+filepath.Base(path), "Unable to stage "+filepath.Base(path), err) })
		}()
	}
	if d.Dirty() {
		a.save(d, stage)
	} else {
		stage()
	}
}

// revertFile replaces d's text with the HEAD version after asking.
func (a *App) revertFile(d *Doc) {
	if !d.gitTracked {
		a.setStatus(d.Title()+" is not in the last commit", 0)
		return
	}
	go func() {
		choice := platform.Ask("Revert "+d.Title()+" to the last commit?", "Your changes to this file are replaced by the committed version. Undo brings them back.", []string{"Cancel", "Revert"}, 1, 0)
		a.Do(func() {
			if choice == 1 {
				a.replaceText(d, strings.Join(d.gitBase, "\n"), "revert")
			}
		})
	}()
}

// showCommit opens the commit that last changed line in a read-only tab.
func (a *App) showCommit(d *Doc, line int) {
	if !d.gitTracked {
		a.setStatus("Not committed yet", 0)
		return
	}
	old := linediff.OldLine(a.changes(d), line)
	if old < 0 {
		a.setStatus("Not committed yet", 0)
		return
	}
	cached := d.gx.blame
	path := d.Path
	go func() {
		out, name, err := "", "", errNoRepo
		if root, rel := a.git.repoPath(path); root != "" {
			lines := cached
			if old >= len(lines) {
				lines, err = gitx.Blame(root, rel)
			}
			if old < len(lines) {
				name = "commit " + lines[old].Hash[:8]
				out, err = gitx.Show(root, lines[old].Hash)
			} else if err == nil {
				err = errors.New("no blame for this line")
			}
		}
		a.Do(func() {
			if err != nil {
				a.setStatus("Unable to show the commit: "+err.Error(), 8*time.Second)
				return
			}
			for _, x := range a.allDocs() {
				if x.Path == "" && x.Name == name {
					a.activate(x)
					return
				}
			}
			nd := a.newDoc(out, "")
			nd.Name, nd.Scratch, nd.M.ReadOnly = name, true, true
			nd.setLang(syntax.Detect("commit.diff", ""), a.set)
		})
	}()
}

// gotoChange moves the caret to the next (dir > 0) or previous change,
// wrapping around.
func (a *App) gotoChange(d *Doc, dir int) {
	var starts []int
	if v := d.gx.diff; v != nil {
		starts = v.starts
	} else {
		for _, h := range a.changes(d) {
			starts = append(starts, min(h.B0, d.M.Buf.LineCount()-1))
		}
	}
	if len(starts) == 0 {
		a.setStatus("No changes", 0)
		return
	}
	cur, target := d.M.MainSel().Head.Line, -1
	if dir > 0 {
		for _, s := range starts {
			if s > cur {
				target = s
				break
			}
		}
		if target < 0 {
			target = starts[0]
		}
	} else {
		for i := len(starts) - 1; i >= 0; i-- {
			if starts[i] < cur {
				target = starts[i]
				break
			}
		}
		if target < 0 {
			target = starts[len(starts)-1]
		}
	}
	d.M.SetSels([]buffer.Range{buffer.Cursor(buffer.Pos{Line: target})}, 0)
	d.reveal, d.centerOnReveal = true, true
}

func (a *App) registerGitCommands() {
	reg := func(name, caption string, fn func(d *Doc)) {
		a.commands[name] = &Command{Run: func(map[string]any) {
			if d := a.doc(); d != nil {
				fn(d)
			}
		}}
		a.palette = append(a.palette, PaletteEntry{Caption: caption, Command: name})
	}
	// repo hides a command's work outside repositories.
	repo := func(fn func(d *Doc)) func(d *Doc) {
		return func(d *Doc) {
			if a.inRepo(d) {
				fn(d)
			} else {
				a.setStatus("Not in a git repository", 0)
			}
		}
	}
	caret := func(d *Doc) int { return d.M.MainSel().Head.Line }
	a.commands["git_toggle_inline_blame"] = &Command{Run: func(map[string]any) {
		a.setSetting("git_blame_inline", !a.set.Bool("git_blame_inline"))
	}}
	a.palette = append(a.palette, PaletteEntry{Caption: "Git: Toggle Inline Blame", Command: "git_toggle_inline_blame"})
	reg("git_show_commit", "Git: Show Commit", repo(func(d *Doc) { a.showCommit(d, caret(d)) }))
	reg("git_open_changes", "Git: Open Changes", repo(a.openChanges))
	// Change navigation also works in the Open Changes view.
	nav := func(dir int) func(d *Doc) {
		return func(d *Doc) {
			if d.gx.diff != nil {
				a.gotoChange(d, dir)
			} else {
				repo(func(d *Doc) { a.gotoChange(d, dir) })(d)
			}
		}
	}
	reg("git_next_change", "Git: Next Change", nav(1))
	reg("git_prev_change", "Git: Previous Change", nav(-1))
	reg("git_stage_change", "Git: Stage Change", repo(func(d *Doc) { a.stageChange(d, caret(d)) }))
	reg("git_revert_change", "Git: Revert Change", repo(func(d *Doc) { a.revertChange(d, caret(d)) }))
	reg("git_stage_file", "Git: Stage File", repo(a.stageFile))
	reg("git_revert_file", "Git: Revert File", repo(a.revertFile))
}
