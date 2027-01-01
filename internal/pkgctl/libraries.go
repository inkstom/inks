package pkgctl

import (
	"archive/zip"
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// LibraryChannel lists Python libraries (wheels) per Python version, the
// format packages declare in dependencies.json.
const LibraryChannel = "https://packagecontrol.github.io/channel/channel_v4.json"

type libRelease struct {
	Version   string   `json:"version"`
	URL       string   `json:"url"`
	Builds    string   `json:"sublime_text"`
	Platforms []string `json:"platforms"`
	Pythons   []string `json:"python_versions"`
}

// LibDir is where wheels are unpacked; the plugin host puts it on sys.path.
func (m *Manager) LibDir() string {
	return filepath.Join(filepath.Dir(m.Packages), "Lib", "python3")
}

// libName normalizes a library name the way wheels do.
func libName(s string) string {
	return strings.NewReplacer("_", "-", ".", "-").Replace(strings.ToLower(strings.TrimSpace(s)))
}

func (m *Manager) pythonVersion() string {
	if m.Python == "" {
		m.Python = "3.13"
		if m.PythonExe != "" {
			if out, err := exec.Command(m.PythonExe, "-c", "import sys; print('%d.%d' % sys.version_info[:2])").Output(); err == nil {
				m.Python = strings.TrimSpace(string(out))
			}
		}
	}
	return m.Python
}

func minor(v string) int {
	if _, after, ok := strings.Cut(v, "."); ok {
		n, _ := strconv.Atoi(after)
		return n
	}
	return -1
}

// loadLibraries reads the library channel (cached for an hour).
func (m *Manager) loadLibraries() map[string][]libRelease {
	if m.libs != nil {
		return m.libs
	}
	cache := filepath.Join(m.Cache, "Packages", "channel_v4.json")
	var data []byte
	if st, err := os.Stat(cache); err == nil && time.Since(st.ModTime()) < time.Hour {
		data, _ = os.ReadFile(cache)
	}
	if data == nil {
		if fresh, err := m.fetch(LibraryChannel); err == nil {
			data = fresh
			_ = os.MkdirAll(filepath.Dir(cache), 0o755)
			_ = os.WriteFile(cache, data, 0o644)
		} else {
			data, _ = os.ReadFile(cache)
		}
	}
	m.libs = parseLibraries(data)
	return m.libs
}

func parseLibraries(data []byte) map[string][]libRelease {
	var raw struct {
		Libraries map[string][]struct {
			Name     string       `json:"name"`
			Releases []libRelease `json:"releases"`
		} `json:"libraries_cache"`
	}
	out := map[string][]libRelease{}
	if json.Unmarshal(data, &raw) != nil {
		return out
	}
	for _, list := range raw.Libraries {
		for _, l := range list {
			out[libName(l.Name)] = l.Releases
		}
	}
	return out
}

// pickLibrary chooses the release for this platform and the newest Python
// version it supports that is not newer than py.
func pickLibrary(rels []libRelease, py string) *libRelease {
	var best *libRelease
	bestScore := -1
	for i, r := range rels {
		if r.URL == "" || !VersionMatches(r.Builds, Build) || !platformMatches(r.Platforms) {
			continue
		}
		for _, v := range r.Pythons {
			if s := minor(v); s <= minor(py) && s > bestScore && strings.HasPrefix(v, "3.") {
				best, bestScore = &rels[i], s
			}
		}
	}
	return best
}

// declaredDeps reads a package's dependencies.json for this platform and build.
func declaredDeps(dir string) []string {
	b, err := os.ReadFile(filepath.Join(dir, "dependencies.json"))
	if err != nil {
		return nil
	}
	var sel map[string]map[string][]string
	if json.Unmarshal(b, &sel) != nil {
		return nil
	}
	for _, plat := range []string{"osx-arm64", "osx", "*"} {
		builds, ok := sel[plat]
		if !ok {
			continue
		}
		var out []string
		for s, names := range builds {
			if VersionMatches(s, Build) {
				out = append(out, names...)
			}
		}
		return out
	}
	return nil
}

// installDep installs one dependency: a wheel from the library channel when
// there is one for our Python, otherwise a legacy dependency folder.
func (m *Manager) installDep(name string, log func(string), seen map[string]bool) {
	key := libName(name)
	if seen[key] {
		return
	}
	seen[key] = true
	if r := pickLibrary(m.loadLibraries()[key], m.pythonVersion()); r != nil && strings.HasSuffix(r.URL, ".whl") {
		requires, fresh, err := m.installWheel(key, r)
		if err != nil {
			log("unable to install library " + name + ": " + err.Error())
			return
		}
		if fresh {
			log("installed library " + name + " " + r.Version)
		}
		for _, dep := range requires {
			m.installDep(dep, log, seen)
		}
		return
	}
	idx, _ := m.Load(false)
	var d *Package
	if idx != nil {
		d = idx.Deps[name]
	}
	if d == nil {
		log("dependency " + name + " not found")
		return
	}
	dest := filepath.Join(m.Packages, name)
	if _, err := os.Stat(dest); err == nil {
		return
	}
	if err := m.download(d.Release.URL, dest); err != nil {
		log("unable to install dependency " + name + ": " + err.Error())
		return
	}
	order := d.LoadOrder
	if order == "" {
		order = "50"
	}
	_ = os.WriteFile(filepath.Join(dest, ".inks-dependency"), []byte(order), 0o644)
	log("installed dependency " + name)
	for _, dep := range declaredDeps(dest) {
		m.installDep(dep, log, seen)
	}
}

// installWheel unpacks a wheel into LibDir, replacing an older version of
// the same library, and returns its required libraries.
func (m *Manager) installWheel(key string, r *libRelease) (requires []string, fresh bool, err error) {
	lib := m.LibDir()
	if old := findDistInfo(lib, key); old != "" {
		if strings.HasSuffix(strings.TrimSuffix(filepath.Base(old), ".dist-info"), "-"+r.Version) {
			return readRequires(filepath.Join(old, "METADATA")), false, nil
		}
		removeRecorded(lib, old)
	}
	data, err := m.fetch(r.URL)
	if err != nil {
		return nil, false, err
	}
	tmp := filepath.Join(m.Cache, "Packages", "downloads")
	_ = os.MkdirAll(tmp, 0o755)
	zf := filepath.Join(tmp, filepath.Base(r.URL))
	if err := os.WriteFile(zf, data, 0o644); err != nil {
		return nil, false, err
	}
	if err := extractInto(zf, lib); err != nil {
		return nil, false, err
	}
	if di := findDistInfo(lib, key); di != "" {
		requires = readRequires(filepath.Join(di, "METADATA"))
	}
	return requires, true, nil
}

func findDistInfo(lib, key string) string {
	matches, _ := filepath.Glob(filepath.Join(lib, "*.dist-info"))
	for _, d := range matches {
		name, _, _ := strings.Cut(filepath.Base(d), "-")
		if libName(name) == key {
			return d
		}
	}
	return ""
}

func removeRecorded(lib, distInfo string) {
	f, err := os.Open(filepath.Join(distInfo, "RECORD"))
	if err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			p, _, _ := strings.Cut(sc.Text(), ",")
			if t := filepath.Join(lib, filepath.FromSlash(p)); p != "" && strings.HasPrefix(t, lib+string(filepath.Separator)) {
				_ = os.Remove(t)
			}
		}
		f.Close()
	}
	_ = os.RemoveAll(distInfo)
}

var requiresRe = regexp.MustCompile(`^Requires-Dist:\s*([A-Za-z0-9_.\-]+)`)

// readRequires lists Requires-Dist names, skipping optional extras.
func readRequires(metadata string) []string {
	b, err := os.ReadFile(metadata)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		if m := requiresRe.FindStringSubmatch(line); m != nil && !strings.Contains(line, "extra ==") {
			out = append(out, m[1])
		}
	}
	return out
}

// extractInto unpacks a zip into dir, merging with what is there and
// refusing paths that escape it.
func extractInto(zipPath, dir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		target := filepath.Join(dir, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(target, dir+string(filepath.Separator)) {
			return fmt.Errorf("unsafe path in archive: %s", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode().Perm()|0o600)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, io.LimitReader(rc, 512<<20))
		rc.Close()
		out.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
