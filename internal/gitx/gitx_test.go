package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"inks/internal/linediff"
)

// repo makes a temporary repository with one committed file.
func repo(t *testing.T, name, text string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_AUTHOR_NAME", "Thomas")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Thomas")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
	must(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, name, text, "first")
	return dir
}

func must(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := Run(dir, "", args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

func commit(t *testing.T, dir, name, text, msg string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	must(t, dir, "add", name)
	must(t, dir, "commit", "-qm", msg)
}

func TestParseBlame(t *testing.T) {
	dir := repo(t, "f.txt", "one\ntwo\nthree\n")
	commit(t, dir, "f.txt", "one\nTWO\nthree\nfour\n", "second change")
	lines, err := Blame(dir, "f.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 4 {
		t.Fatalf("blame lines: %d", len(lines))
	}
	if lines[0].Summary != "first" || lines[1].Summary != "second change" || lines[2].Summary != "first" || lines[3].Summary != "second change" {
		t.Fatalf("summaries: %+v", lines)
	}
	if lines[0].Author != "Thomas" || lines[0].Time.IsZero() || lines[0].Hash == lines[1].Hash || lines[0].Hash != lines[2].Hash {
		t.Fatalf("commit details: %+v", lines)
	}
	now := lines[1].Time.Add(3 * 24 * time.Hour)
	if got := lines[1].Label(now); got != "Thomas, 3 days ago • second change" {
		t.Fatalf("label: %q", got)
	}
	if !(Commit{Hash: strings.Repeat("0", 40)}).Uncommitted() {
		t.Fatal("zero hash is uncommitted")
	}
	if show, err := Show(dir, lines[1].Hash); err != nil || !strings.Contains(show, "second change") || !strings.Contains(show, "+TWO") {
		t.Fatalf("show: %v\n%s", err, show)
	}
}

func TestAgo(t *testing.T) {
	now := time.Now()
	for d, want := range map[time.Duration]string{
		10 * time.Second:     "just now",
		time.Minute:          "1 minute ago",
		5 * time.Hour:        "5 hours ago",
		40 * 24 * time.Hour:  "1 month ago",
		800 * 24 * time.Hour: "2 years ago",
	} {
		if got := Ago(now.Add(-d), now); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

// stageHunk stages hunk k of the working file against HEAD, as the editor
// does, and returns `git diff --cached`.
func stageHunk(t *testing.T, dir, name string, cur string, k int) string {
	t.Helper()
	base := strings.Split(must(t, dir, "show", "HEAD:"+name), "\n")
	lines := strings.Split(cur, "\n")
	hs := linediff.Hunks(linediff.Diff(base, lines, 0))
	h := hs[k]
	applied := slices.Concat(base[:h.A0], lines[h.B0:h.B1], base[h.A1:])
	if err := StagePatch(dir, Patch(name, base, applied)); err != nil {
		t.Fatalf("stage: %v\n%s", err, Patch(name, base, applied))
	}
	return must(t, dir, "diff", "--cached", "-U0")
}

func TestStageHunk(t *testing.T) {
	var text strings.Builder
	for i := 1; i <= 20; i++ {
		text.WriteString("line " + string(rune('a'+i)) + "\n")
	}
	dir := repo(t, "f.txt", text.String())
	cur := strings.Replace(strings.Replace(text.String(), "line c\n", "line C\n", 1), "line s\n", "line s\nadded\n", 1)
	staged := stageHunk(t, dir, "f.txt", cur, 1)
	if !strings.Contains(staged, "+added") || strings.Contains(staged, "line C") {
		t.Fatalf("second hunk only:\n%s", staged)
	}
	// The index now differs from HEAD below the first hunk; it still applies.
	staged = stageHunk(t, dir, "f.txt", cur, 0)
	if !strings.Contains(staged, "+added") || !strings.Contains(staged, "+line C") {
		t.Fatalf("both hunks:\n%s", staged)
	}
}

func TestStageHunkEndOfFile(t *testing.T) {
	// Lines added to a file without a final newline, and a removed last line.
	dir := repo(t, "f.txt", "a\nb\nc")
	staged := stageHunk(t, dir, "f.txt", "a\nb\nc\nd\n", 0)
	if !strings.Contains(staged, "+d") {
		t.Fatalf("append at end:\n%s", staged)
	}
	if idx := must(t, dir, "show", ":f.txt"); idx != "a\nb\nc\nd\n" {
		t.Fatalf("index: %q", idx)
	}
	dir = repo(t, "g.txt", "a\nb\nc\n")
	stageHunk(t, dir, "g.txt", "a\nb\n", 0)
	if idx := must(t, dir, "show", ":g.txt"); idx != "a\nb\n" {
		t.Fatalf("index after deleting the last line: %q", idx)
	}
	dir = repo(t, "h.txt", "")
	stageHunk(t, dir, "h.txt", "new\n", 0)
	if idx := must(t, dir, "show", ":h.txt"); idx != "new\n" {
		t.Fatalf("index of a file that was empty: %q", idx)
	}
}

func TestWorktreeAndSubmodule(t *testing.T) {
	dir := repo(t, "f.txt", "one\n")
	wt := filepath.Join(t.TempDir(), "wt")
	must(t, dir, "worktree", "add", "-q", "--detach", wt)
	root := strings.TrimSpace(must(t, wt, "rev-parse", "--show-toplevel"))
	if lines, err := Blame(root, "f.txt"); err != nil || len(lines) != 1 || lines[0].Summary != "first" {
		t.Fatalf("worktree blame: %v %+v", err, lines)
	}
	if staged := stageHunk(t, root, "f.txt", "one\ntwo\n", 0); !strings.Contains(staged, "+two") {
		t.Fatalf("worktree stage:\n%s", staged)
	}

	sub := repo(t, "s.txt", "sub\n")
	must(t, dir, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "mod")
	inner := strings.TrimSpace(must(t, filepath.Join(dir, "mod"), "rev-parse", "--show-toplevel"))
	if lines, err := Blame(inner, "s.txt"); err != nil || len(lines) != 1 {
		t.Fatalf("submodule blame: %v %+v", err, lines)
	}
}
