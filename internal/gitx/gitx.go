// Package gitx runs the git commands behind inline blame and change
// staging, and parses or builds their text formats.
package gitx

import (
	"bytes"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"inks/internal/linediff"
)

// Run runs git in dir with optional stdin and returns stdout, or an error
// carrying git's message.
func Run(dir, stdin string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return string(out), fmt.Errorf("%s", msg)
		}
	}
	return string(out), err
}

// Commit is the blame of one line.
type Commit struct {
	Hash, Author, Summary string
	Time                  time.Time
}

// Uncommitted reports the all-zero hash git uses for lines not yet committed.
func (c Commit) Uncommitted() bool { return strings.Trim(c.Hash, "0") == "" }

// Blame returns the commit of each line of rel (relative to root) at HEAD.
func Blame(root, rel string) ([]Commit, error) {
	out, err := Run(root, "", "blame", "--porcelain", "HEAD", "--", rel)
	if err != nil {
		return nil, err
	}
	return ParseBlame(out), nil
}

// ParseBlame reads `git blame --porcelain` output: one Commit per final line.
func ParseBlame(out string) []Commit {
	commits := map[string]*Commit{}
	var lines []Commit
	var cur *Commit
	final := 0
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "\t") {
			if cur != nil && final > 0 {
				for len(lines) < final {
					lines = append(lines, Commit{})
				}
				lines[final-1] = *cur
			}
			continue
		}
		k, v, _ := strings.Cut(l, " ")
		if len(k) == 40 && strings.Trim(k, "0123456789abcdef") == "" {
			if commits[k] == nil {
				commits[k] = &Commit{Hash: k}
			}
			cur = commits[k]
			f := strings.Fields(v)
			if len(f) >= 2 {
				final, _ = strconv.Atoi(f[1])
			}
			continue
		}
		if cur == nil {
			continue
		}
		switch k {
		case "author":
			cur.Author = v
		case "author-time":
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				cur.Time = time.Unix(n, 0)
			}
		case "summary":
			cur.Summary = v
		}
	}
	return lines
}

// Label is the inline blame text: author, relative date and summary.
func (c Commit) Label(now time.Time) string {
	if c.Uncommitted() {
		return "Not committed yet"
	}
	return c.Author + ", " + Ago(c.Time, now) + " • " + c.Summary
}

// Ago formats the time since t in words ("3 days ago").
func Ago(t, now time.Time) string {
	d := now.Sub(t)
	unit := func(n int, s string) string {
		if n == 1 {
			return "1 " + s + " ago"
		}
		return strconv.Itoa(n) + " " + s + "s ago"
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return unit(int(d/time.Minute), "minute")
	case d < 24*time.Hour:
		return unit(int(d/time.Hour), "hour")
	case d < 30*24*time.Hour:
		return unit(int(d/(24*time.Hour)), "day")
	case d < 365*24*time.Hour:
		return unit(int(d/(30*24*time.Hour)), "month")
	}
	return unit(int(d/(365*24*time.Hour)), "year")
}

// Patch returns a one-hunk unified diff turning old into new, for
// `git apply`. Both are whole files split on "\n" (a trailing "" is the
// final newline).
func Patch(rel string, old, new []string) string {
	o, oEOL := fileLines(old)
	n, nEOL := fileLines(new)
	// A last line without its newline differs from the same text with one.
	cmp := func(l []string, eol bool) []string {
		if eol || len(l) == 0 {
			return l
		}
		c := append([]string(nil), l...)
		c[len(c)-1] += "\x00"
		return c
	}
	hs := linediff.Hunks(linediff.Diff(cmp(o, oEOL), cmp(n, nEOL), 0))
	if len(hs) == 0 {
		return ""
	}
	const ctx = 3
	a0 := max(hs[0].A0-ctx, 0)
	b0 := hs[0].B0 - (hs[0].A0 - a0)
	last := hs[len(hs)-1]
	a1 := min(last.A1+ctx, len(o))
	b1 := last.B1 + (a1 - last.A1)
	var sb strings.Builder
	fmt.Fprintf(&sb, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -%s +%s @@\n", rel, rel, rel, rel, span(a0, a1), span(b0, b1))
	emit := func(prefix byte, lines []string, i int, eol bool) {
		sb.WriteByte(prefix)
		sb.WriteString(lines[i])
		sb.WriteByte('\n')
		if i == len(lines)-1 && !eol {
			sb.WriteString("\\ No newline at end of file\n")
		}
	}
	a := a0
	for _, h := range hs {
		for ; a < h.A0; a++ {
			emit(' ', o, a, oEOL)
		}
		for i := h.A0; i < h.A1; i++ {
			emit('-', o, i, oEOL)
		}
		for i := h.B0; i < h.B1; i++ {
			emit('+', n, i, nEOL)
		}
		a = h.A1
	}
	for ; a < a1; a++ {
		emit(' ', o, a, oEOL)
	}
	return sb.String()
}

func fileLines(l []string) ([]string, bool) {
	if len(l) > 0 && l[len(l)-1] == "" {
		return l[:len(l)-1], true
	}
	return l, false
}

// span formats a hunk range as "start,count" (start is the line before an
// empty range, as in diff -u).
func span(from, to int) string {
	if to == from {
		return strconv.Itoa(from) + ",0"
	}
	return strconv.Itoa(from+1) + "," + strconv.Itoa(to-from)
}

// StagePatch applies a patch to the index of the repository at root.
func StagePatch(root, patch string) error {
	_, err := Run(root, patch, "apply", "--cached", "--whitespace=nowarn", "-")
	return err
}

// Show returns a commit's message and diff.
func Show(root, hash string) (string, error) {
	return Run(root, "", "show", "--no-color", "--no-ext-diff", "--format=fuller", "--stat", "--patch", hash)
}
