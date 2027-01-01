//go:build !darwin

package update

import "os"

// exchange swaps two paths. shortcut: not atomic off macOS, which inks
// only ships for; this keeps the tests running on the Linux CI runner.
func exchange(a, b string) error {
	tmp := b + ".swap"
	if err := os.Rename(b, tmp); err != nil {
		return err
	}
	if err := os.Rename(a, b); err != nil {
		os.Rename(tmp, b)
		return err
	}
	return os.Rename(tmp, a)
}
