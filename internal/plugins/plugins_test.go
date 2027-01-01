package plugins

import (
	"os/exec"
	"testing"
)

// Selectors as packages write them (LSP-yaml's, with parentheses).
func TestScoreSelector(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not on PATH")
	}
	const check = `
import sys; sys.path.insert(0, 'python'); import inks
s = inks.score_selector
yaml = '(source.yml | source.yaml) - (source.yaml.go | source.yaml.helm)'
assert s('source.yaml', yaml) and not s('source.yaml.helm', yaml) and not s('source.python', yaml)
assert s('source.terraform-vars', 'source.terraform | source.terraform-vars')
assert s('source.python', 'source.python - string') and not s('source.python string.quoted', 'source.python - string')
assert s('source.python comment', 'source.python & comment') and not s('source.python', 'source.python & comment')
assert not s('source.gomod', 'source.go')
`
	if out, err := exec.Command(py, "-c", check).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
