package update

import "golang.org/x/sys/unix"

// exchange swaps two paths atomically (renamex_np with RENAME_SWAP).
func exchange(a, b string) error { return unix.RenamexNp(a, b, unix.RENAME_SWAP) }
