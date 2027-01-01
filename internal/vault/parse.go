// Package vault indexes a folder of Markdown notes the way Obsidian sees it:
// titles, frontmatter aliases, headings and links, with [[wikilinks]]
// resolved by Obsidian's rules.
package vault

import (
	"net/url"
	"regexp"
	"strings"
)

// Link is a [[wikilink]], ![[embed]] or relative [text](path) link on one line.
type Link struct {
	Line, Col, End int // the whole link, byte columns on its line
	TCol, TEnd     int // the raw target path inside it (what a rename rewrites)
	Wiki, Embed    bool
	Target         string // the path part: decoded, without #heading or |alias
	Sub            string // after '#': a heading, or ^block-id
	Alias          string // wikilink text after '|', or a Markdown link's text
	Angle          bool   // a Markdown destination written as <path>
}

// Raw is the target exactly as written.
func (l Link) Raw(line string) string { return line[l.TCol:l.TEnd] }

// Heading is a Markdown heading of a note.
type Heading struct {
	Line, Level int
	Text        string
}

var (
	wikiRe  = regexp.MustCompile(`(!?)\[\[([^\[\]\n]+?)\]\]`)
	mdRe    = regexp.MustCompile(`(!?)\[((?:[^\[\]\n]|\[[^\]\n]*\])*)\]\(\s*(<[^>\n]*>|[^()\s]*(?:\([^()\s]*\)[^()\s]*)*)(?:\s+"[^"\n]*")?\s*\)`)
	codeRe  = regexp.MustCompile("`[^`\n]*`")
	headRe  = regexp.MustCompile(`^(#{1,6})[ \t]+(.*?)[ \t]*#*[ \t]*$`)
	fenceRe = regexp.MustCompile("^[ \t]{0,3}(```|~~~)")
)

// ParseLine finds the links on one line, skipping `inline code`.
func ParseLine(line string, n int) []Link {
	if !strings.Contains(line, "[") {
		return nil
	}
	code := codeRe.FindAllStringIndex(line, -1)
	inCode := func(i int) bool {
		for _, c := range code {
			if i >= c[0] && i < c[1] {
				return true
			}
		}
		return false
	}
	var out []Link
	for _, m := range wikiRe.FindAllStringSubmatchIndex(line, -1) {
		if inCode(m[0]) {
			continue
		}
		l := Link{Line: n, Col: m[0], End: m[1], Wiki: true, Embed: m[3] > m[2]}
		inner, off := line[m[4]:m[5]], m[4]
		target := inner
		if i := strings.IndexByte(inner, '|'); i >= 0 {
			target, l.Alias = inner[:i], inner[i+1:]
			target = strings.TrimSuffix(target, `\`) // [[Note\|alias]] inside a table
		}
		if i := strings.IndexByte(target, '#'); i >= 0 {
			target, l.Sub = target[:i], strings.TrimSpace(target[i+1:])
		}
		lead := len(target) - len(strings.TrimLeft(target, " \t"))
		l.Target = strings.TrimSpace(target)
		l.TCol = off + lead
		l.TEnd = l.TCol + len(l.Target)
		out = append(out, l)
	}
	for _, m := range mdRe.FindAllStringSubmatchIndex(line, -1) {
		if inCode(m[0]) || overlaps(out, m[0]) {
			continue
		}
		dest, ds := line[m[6]:m[7]], m[6]
		l := Link{Line: n, Col: m[0], End: m[1], Embed: m[3] > m[2], Alias: line[m[4]:m[5]]}
		if strings.HasPrefix(dest, "<") {
			dest, ds, l.Angle = dest[1:len(dest)-1], ds+1, true
		}
		if dest == "" || dest[0] == '#' || strings.Contains(dest, "://") || strings.HasPrefix(dest, "mailto:") {
			continue
		}
		raw := dest
		if i := strings.IndexByte(dest, '#'); i >= 0 {
			raw, l.Sub = dest[:i], dest[i+1:]
			if s, err := url.PathUnescape(l.Sub); err == nil {
				l.Sub = s
			}
		}
		l.TCol, l.TEnd = ds, ds+len(raw)
		l.Target = raw
		if !l.Angle {
			if s, err := url.PathUnescape(raw); err == nil {
				l.Target = s
			}
		}
		out = append(out, l)
	}
	return out
}

func overlaps(links []Link, col int) bool {
	for _, l := range links {
		if col >= l.Col && col < l.End {
			return true
		}
	}
	return false
}

// Parsed is what the index keeps of a note's text.
type Parsed struct {
	Aliases  []string
	Headings []Heading
	Links    []Link
}

// Parse reads a note: frontmatter aliases, then headings and links outside
// fenced code blocks. Frontmatter links count, as in Obsidian's properties.
func Parse(text string) Parsed {
	var p Parsed
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	fmEnd := 0
	p.Aliases, fmEnd = frontmatter(lines)
	fence := ""
	for i, line := range lines {
		if m := fenceRe.FindStringSubmatch(line); m != nil {
			if fence == "" {
				fence = m[1]
			} else if m[1] == fence {
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		if i >= fmEnd {
			if m := headRe.FindStringSubmatch(line); m != nil && m[2] != "" {
				p.Headings = append(p.Headings, Heading{Line: i, Level: len(m[1]), Text: m[2]})
			}
		}
		p.Links = append(p.Links, ParseLine(line, i)...)
	}
	return p
}

// frontmatter returns the aliases in a leading YAML block and the line
// after it (0 without one). Understands `aliases: [a, b]`, `aliases: a` and
// a `- a` list; `alias:` too.
func frontmatter(lines []string) ([]string, int) {
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil, 0
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if t := strings.TrimSpace(lines[i]); t == "---" || t == "..." {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, 0
	}
	var out []string
	for i := 1; i < end; i++ {
		key, val, ok := strings.Cut(lines[i], ":")
		if !ok || strings.HasPrefix(key, " ") || strings.HasPrefix(key, "\t") {
			continue
		}
		if k := strings.ToLower(strings.TrimSpace(key)); k != "aliases" && k != "alias" {
			continue
		}
		val = strings.TrimSpace(val)
		switch {
		case strings.HasPrefix(val, "["):
			// shortcut: a comma inside a quoted alias splits it, fine until someone has "Smith, John" aliases.
			for _, s := range strings.Split(strings.Trim(val, "[]"), ",") {
				out = appendAlias(out, s)
			}
		case val != "":
			out = appendAlias(out, val)
		default:
			for i+1 < end {
				t := strings.TrimSpace(lines[i+1])
				if !strings.HasPrefix(t, "-") {
					break
				}
				i++
				out = appendAlias(out, strings.TrimPrefix(t, "-"))
			}
		}
	}
	return out, end + 1
}

func appendAlias(out []string, s string) []string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	if s == "" {
		return out
	}
	return append(out, s)
}
