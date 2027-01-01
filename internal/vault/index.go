package vault

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Root is the vault holding file: the nearest folder above it with an
// .obsidian folder, else the workspace folder that contains it, else the
// file's own folder.
func Root(file string, workspace []string) string {
	for dir := filepath.Dir(file); ; {
		if st, err := os.Stat(filepath.Join(dir, ".obsidian")); err == nil && st.IsDir() {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			break
		}
		dir = up
	}
	best := ""
	for _, w := range workspace {
		if strings.HasPrefix(file, w+string(filepath.Separator)) && len(w) > len(best) {
			best = w
		}
	}
	if best != "" {
		return best
	}
	return filepath.Dir(file)
}

type note struct {
	Parsed
	mod time.Time
}

// Index is a vault's notes and files. It is safe for concurrent use.
type Index struct {
	Root string

	mu    sync.RWMutex
	notes map[string]*note    // .md files by absolute path
	names map[string][]string // lower-case file name → absolute paths, every file
	dirs  map[string]time.Time
	gen   int

	ready, refreshing atomic.Bool
}

// New returns an empty index of root; Build fills it.
func New(root string) *Index {
	return &Index{Root: root, notes: map[string]*note{}, names: map[string][]string{}, dirs: map[string]time.Time{}}
}

// Ready reports whether Build has finished.
func (x *Index) Ready() bool { return x.ready.Load() }

// Gen changes whenever the index does, for callers' caches.
func (x *Index) Gen() int {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.gen
}

func skipDir(name string) bool {
	return strings.HasPrefix(name, ".") || name == "node_modules"
}

func isNote(p string) bool { return strings.EqualFold(filepath.Ext(p), ".md") }

// Build reads the whole vault (run it in the background).
func (x *Index) Build() {
	x.walk(x.Root)
	x.ready.Store(true)
}

// walk adds every file under dir, parsing notes on all cores.
func (x *Index) walk(dir string) {
	var files []string
	dirs := map[string]time.Time{}
	_ = filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.IsDir() {
			if p != dir && skipDir(e.Name()) {
				return filepath.SkipDir
			}
			if st, err := e.Info(); err == nil {
				dirs[p] = st.ModTime()
			}
			return nil
		}
		files = append(files, p)
		return nil
	})
	parsed := make([]*note, len(files))
	var next atomic.Int64
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1)) - 1
				if i >= len(files) {
					return
				}
				if isNote(files[i]) {
					parsed[i] = readNote(files[i])
				}
			}
		}()
	}
	wg.Wait()
	x.mu.Lock()
	defer x.mu.Unlock()
	for d, mt := range dirs {
		x.dirs[d] = mt
	}
	for i, p := range files {
		x.addName(p)
		if parsed[i] != nil {
			x.notes[p] = parsed[i]
		}
	}
	x.gen++
}

func readNote(p string) *note {
	data, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	n := &note{Parsed: Parse(string(data))}
	if st, err := os.Stat(p); err == nil {
		n.mod = st.ModTime()
	}
	return n
}

func (x *Index) addName(p string) {
	k := strings.ToLower(filepath.Base(p))
	for _, q := range x.names[k] {
		if q == p {
			return
		}
	}
	x.names[k] = append(x.names[k], p)
}

func (x *Index) dropName(p string) {
	k := strings.ToLower(filepath.Base(p))
	list := x.names[k]
	for i, q := range list {
		if q == p {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(x.names, k)
	} else {
		x.names[k] = list
	}
}

// Update re-reads one file (after a save or a change on disk).
func (x *Index) Update(p string) {
	if !strings.HasPrefix(p, x.Root+string(filepath.Separator)) {
		return
	}
	if _, err := os.Stat(p); err != nil {
		x.Remove(p)
		return
	}
	var n *note
	if isNote(p) {
		n = readNote(p)
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.addName(p)
	if n != nil {
		x.notes[p] = n
	}
	x.gen++
}

// Remove forgets a file, or every file under a folder.
func (x *Index) Remove(p string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.removeLocked(p)
	x.gen++
}

func (x *Index) removeLocked(p string) {
	prefix := p + string(filepath.Separator)
	for _, list := range x.names {
		for _, q := range append([]string(nil), list...) {
			if q == p || strings.HasPrefix(q, prefix) {
				x.dropName(q)
				delete(x.notes, q)
			}
		}
	}
	for d := range x.dirs {
		if d == p || strings.HasPrefix(d, prefix) {
			delete(x.dirs, d)
		}
	}
}

// Refresh brings the index up to date with the disk: folders whose
// modification time moved are re-listed (files added, removed, renamed) and
// notes whose modification time moved are re-read. It reports whether
// anything changed. Calls while one is running return false at once.
func (x *Index) Refresh() bool {
	if !x.ready.Load() || !x.refreshing.CompareAndSwap(false, true) {
		return false
	}
	defer x.refreshing.Store(false)
	x.mu.RLock()
	dirs := make(map[string]time.Time, len(x.dirs))
	for d, mt := range x.dirs {
		dirs[d] = mt
	}
	mods := make(map[string]time.Time, len(x.notes))
	for p, n := range x.notes {
		mods[p] = n.mod
	}
	x.mu.RUnlock()
	changed := false
	for dir, mt := range dirs {
		st, err := os.Stat(dir)
		if err == nil && st.ModTime().Equal(mt) {
			continue
		}
		changed = true
		if err != nil {
			x.Remove(dir)
			continue
		}
		x.relist(dir, st.ModTime())
	}
	for p, mt := range mods {
		if st, err := os.Stat(p); err == nil && !st.ModTime().Equal(mt) {
			x.Update(p)
			changed = true
		}
	}
	return changed
}

// relist syncs the files directly in dir with the disk and walks new folders.
func (x *Index) relist(dir string, mt time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	present := map[string]bool{}
	var newDirs []string
	x.mu.RLock()
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if e.IsDir() {
			if _, known := x.dirs[p]; !known && !skipDir(e.Name()) {
				newDirs = append(newDirs, p)
			}
			continue
		}
		present[p] = true
	}
	var gone []string
	for _, list := range x.names {
		for _, q := range list {
			if filepath.Dir(q) == dir && !present[q] {
				gone = append(gone, q)
			}
		}
	}
	var added []string
	for p := range present {
		if _, ok := x.notes[p]; !ok && (isNote(p) || !x.hasName(p)) {
			added = append(added, p)
		}
	}
	x.mu.RUnlock()
	for _, p := range added {
		x.Update(p)
	}
	for _, p := range newDirs {
		x.walk(p)
	}
	x.mu.Lock()
	for _, p := range gone {
		x.removeLocked(p)
	}
	x.dirs[dir] = mt
	x.gen++
	x.mu.Unlock()
}

func (x *Index) hasName(p string) bool {
	for _, q := range x.names[strings.ToLower(filepath.Base(p))] {
		if q == p {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Resolving links.

// Resolve returns the file a link target points at from the note at from,
// or "" when nothing matches. Like Obsidian: case-insensitive, ".md"
// optional, a bare name matches that file anywhere in the vault and a
// partial path matches the end of a path. With several matches it takes an
// exact vault path, then one in from's folder, then the shortest path.
// An empty target is the note itself ([[#Heading]]).
func (x *Index) Resolve(target, from string) string {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.resolve(target, from)
}

func (x *Index) resolve(target, from string) string {
	t := filepath.ToSlash(strings.TrimSpace(target))
	if t == "" {
		return from
	}
	if strings.HasPrefix(t, "./") || strings.HasPrefix(t, "../") {
		p := filepath.Join(filepath.Dir(from), filepath.FromSlash(t))
		if hit := x.exact(p); hit != "" {
			return hit
		}
		if hit := x.exact(p + ".md"); hit != "" {
			return hit
		}
		rel, err := filepath.Rel(x.Root, p)
		if err != nil || strings.HasPrefix(rel, "..") {
			return ""
		}
		t = filepath.ToSlash(rel)
	}
	t = strings.ToLower(strings.TrimPrefix(t, "/"))
	keys := []string{t + ".md", t}
	if strings.HasSuffix(t, ".md") {
		keys = keys[1:]
	}
	for _, k := range keys {
		var hits []string
		for _, p := range x.names[path.Base(k)] {
			rel := strings.ToLower(x.rel(p))
			if rel == k || strings.HasSuffix(rel, "/"+k) {
				hits = append(hits, p)
			}
		}
		if len(hits) == 0 {
			continue
		}
		sort.Slice(hits, func(i, j int) bool { return x.better(hits[i], hits[j], k, from) })
		return hits[0]
	}
	return ""
}

// better orders duplicate matches: exact vault path, same folder as the
// linking note, fewer folders deep, then alphabetical.
func (x *Index) better(a, b, k, from string) bool {
	ea, eb := strings.ToLower(x.rel(a)) == k, strings.ToLower(x.rel(b)) == k
	if ea != eb {
		return ea
	}
	dir := filepath.Dir(from)
	sa, sb := filepath.Dir(a) == dir, filepath.Dir(b) == dir
	if sa != sb {
		return sa
	}
	da, db := strings.Count(x.rel(a), "/"), strings.Count(x.rel(b), "/")
	if da != db {
		return da < db
	}
	return a < b
}

func (x *Index) exact(p string) string {
	for _, q := range x.names[strings.ToLower(filepath.Base(p))] {
		if strings.EqualFold(q, p) {
			return q
		}
	}
	return ""
}

// rel is p's vault path with forward slashes.
func (x *Index) rel(p string) string {
	r, err := filepath.Rel(x.Root, p)
	if err != nil {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(r)
}

// Rel is p's path inside the vault, with forward slashes.
func (x *Index) Rel(p string) string { return x.rel(p) }

// LinkPath is how a wikilink should name p: its name when that is unique in
// the vault, else its vault path ("shortest path when possible"). Notes
// drop ".md".
func (x *Index) LinkPath(p string) string {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.linkPath(p, len(x.names[strings.ToLower(filepath.Base(p))]) <= 1)
}

func (x *Index) linkPath(p string, unique bool) string {
	s := filepath.Base(p)
	if !unique {
		s = x.rel(p)
	}
	if isNote(s) {
		s = s[:len(s)-3]
	}
	return s
}

// ---------------------------------------------------------------------------
// Queries.

// Entry is a note for completion.
type Entry struct {
	Path, Title, Rel string
	Aliases          []string
}

// Entries lists every note, sorted by vault path.
func (x *Index) Entries() []Entry {
	x.mu.RLock()
	out := make([]Entry, 0, len(x.notes))
	for p, n := range x.notes {
		t := filepath.Base(p)
		out = append(out, Entry{Path: p, Title: t[:len(t)-len(filepath.Ext(t))], Rel: x.rel(p), Aliases: n.Aliases})
	}
	x.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out
}

// Headings lists a note's headings.
func (x *Index) Headings(p string) []Heading {
	x.mu.RLock()
	defer x.mu.RUnlock()
	if n := x.notes[p]; n != nil {
		return n.Headings
	}
	return nil
}

// Ref is a link in a note that points at another file.
type Ref struct {
	Path string
	Link Link
}

// Backlinks lists the links from other notes (and the note itself) that
// resolve to target, by vault path then position.
func (x *Index) Backlinks(target string) []Ref {
	x.mu.RLock()
	defer x.mu.RUnlock()
	var out []Ref
	for p, n := range x.notes {
		for _, l := range n.Links {
			if l.Target != "" && strings.EqualFold(x.resolveLink(l, p), target) {
				out = append(out, Ref{p, l})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return x.rel(out[i].Path) < x.rel(out[j].Path)
		}
		return out[i].Link.Line < out[j].Link.Line || out[i].Link.Line == out[j].Link.Line && out[i].Link.Col < out[j].Link.Col
	})
	return out
}

// ResolveLink is the file a parsed link points at from the note at from.
// Markdown links are tried relative to from's folder first.
func (x *Index) ResolveLink(l Link, from string) string {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.resolveLink(l, from)
}

func (x *Index) resolveLink(l Link, from string) string {
	if !l.Wiki && !strings.HasPrefix(l.Target, "/") {
		if hit := x.exact(filepath.Join(filepath.Dir(from), filepath.FromSlash(l.Target))); hit != "" {
			return hit
		}
	}
	return x.resolve(l.Target, from)
}

// NewNotePath is where following an unresolved link creates its note:
// a target with folders goes under the vault root, otherwise Obsidian's
// "Default location for new notes" (.obsidian/app.json) decides, and
// without that setting the note goes beside from.
func (x *Index) NewNotePath(target, from string) string {
	t := strings.TrimSpace(filepath.FromSlash(target))
	if !isNote(t) && filepath.Ext(t) == "" {
		t += ".md"
	}
	if strings.Contains(target, "/") {
		return filepath.Join(x.Root, t)
	}
	var cfg struct {
		NewFileLocation   string `json:"newFileLocation"`
		NewFileFolderPath string `json:"newFileFolderPath"`
	}
	if data, err := os.ReadFile(filepath.Join(x.Root, ".obsidian", "app.json")); err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	switch cfg.NewFileLocation {
	case "root":
		return filepath.Join(x.Root, t)
	case "folder":
		return filepath.Join(x.Root, filepath.FromSlash(cfg.NewFileFolderPath), t)
	}
	return filepath.Join(filepath.Dir(from), t)
}
