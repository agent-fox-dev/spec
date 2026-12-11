//go:build unix

package afspec

import (
	"os"
	"syscall"
)

// lockPackage takes an exclusive advisory lock on the package directory, so
// that one save at a time compares progress.json with what it read and then
// replaces it, and returns the call that releases it. The lock is on the
// directory itself, which leaves no file behind. Where the lock cannot be
// taken (a filesystem without one), the save goes on without it: the compare
// still catches every change but one made in the instant between it and the
// rename.
func lockPackage(dir string) func() {
	f, err := os.Open(dir)
	if err != nil {
		return func() {}
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close() //nolint:errcheck // nothing was locked
		return func() {}
	}
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN) //nolint:errcheck // closing releases it too
		f.Close()                                   //nolint:errcheck
	}
}
