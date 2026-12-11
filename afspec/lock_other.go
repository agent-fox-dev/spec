//go:build !unix

package afspec

// lockPackage takes no lock where the platform has no advisory lock on a
// directory: a save still compares progress.json with what it read, which
// catches every change but one made in the instant between the compare and
// the rename.
func lockPackage(string) func() { return func() {} }
