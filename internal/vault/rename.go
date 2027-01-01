package vault

import (
	"net/url"
	"path/filepath"
	"sort"
	"strings"
)

// Edit replaces text[Start:End] with Text (byte offsets).
type Edit struct {
	Start, End int
	Text       string
}

// Linkers lists the notes with a link that resolves to target.
func (x *Index) Linkers(target string) []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range x.Backlinks(target) {
		if !seen[r.Path] {
			seen[r.Path] = true
			out = append(out, r.Path)
		}
	}
	return out
}

// RenameEdits returns the edits to text, the contents of the note at from,
// that keep its links working when oldPath is renamed to newPath. Call it
// before the rename, while the index still has oldPath.
//
// Wikilinks keep their form: a bare name stays a bare name unless the new
// name is taken elsewhere (then the vault path is used), a path stays a
// path, and ".md", #headings, |aliases and the embed "!" are kept. Markdown
// links get the relative path from the linking note, %20-encoded unless
// written as <path>. When the note itself moves to another folder, its own
// relative Markdown links are rewritten too.
func (x *Index) RenameEdits(from, text, oldPath, newPath string) []Edit {
	x.mu.RLock()
	defer x.mu.RUnlock()
	newBase := strings.ToLower(filepath.Base(newPath))
	unique := true
	for _, q := range x.names[newBase] {
		if !strings.EqualFold(q, oldPath) {
			unique = false
		}
	}
	self := strings.EqualFold(from, oldPath)
	newFrom := from
	if self {
		newFrom = newPath
	}
	moved := self && filepath.Dir(oldPath) != filepath.Dir(newPath)

	var out []Edit
	off := 0
	lines := strings.Split(text, "\n")
	starts := make([]int, len(lines))
	for i, l := range lines {
		starts[i] = off
		off += len(l) + 1
	}
	for _, l := range Parse(text).Links {
		if l.Target == "" {
			continue
		}
		line := strings.TrimSuffix(lines[l.Line], "\r")
		raw := l.Raw(line)
		to := x.resolveLink(l, from)
		repl := ""
		switch {
		case strings.EqualFold(to, oldPath) && l.Wiki:
			keepExt := isNote(raw)
			if strings.Contains(raw, "/") || !unique {
				repl = x.rel(newPath)
			} else {
				repl = filepath.Base(newPath)
			}
			if isNote(repl) && !keepExt {
				repl = repl[:len(repl)-3]
			}
		case strings.EqualFold(to, oldPath):
			repl = relLink(newFrom, newPath, l.Angle)
		case moved && !l.Wiki && to != "" && !strings.HasPrefix(l.Target, "/"):
			if x.exact(filepath.Join(filepath.Dir(from), filepath.FromSlash(l.Target))) == "" {
				continue // found by name, not by relative path: still works
			}
			repl = relLink(newFrom, to, l.Angle)
		default:
			continue
		}
		if repl != raw {
			out = append(out, Edit{Start: starts[l.Line] + l.TCol, End: starts[l.Line] + l.TEnd, Text: repl})
		}
	}
	return out
}

// relLink is the Markdown link path from the note at from to p.
func relLink(from, p string, angle bool) string {
	rel, err := filepath.Rel(filepath.Dir(from), p)
	if err != nil {
		rel = p
	}
	rel = filepath.ToSlash(rel)
	if angle {
		return rel
	}
	parts := strings.Split(rel, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

// Apply performs edits on text (sorted or not, non-overlapping).
func Apply(text string, edits []Edit) string {
	var sb strings.Builder
	last := 0
	for _, e := range sorted(edits) {
		sb.WriteString(text[last:e.Start])
		sb.WriteString(e.Text)
		last = e.End
	}
	sb.WriteString(text[last:])
	return sb.String()
}

func sorted(edits []Edit) []Edit {
	out := append([]Edit(nil), edits...)
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}
