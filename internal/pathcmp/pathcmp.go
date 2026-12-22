// Package pathcmp compares paths.
package pathcmp

import "os"

// SameDir reports whether two paths are one directory, however they are
// spelled. A path that does not exist is none.
func SameDir(a, b string) bool {
	ia, erra := os.Stat(a)
	ib, errb := os.Stat(b)
	return erra == nil && errb == nil && os.SameFile(ia, ib)
}
