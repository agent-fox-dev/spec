package afspec

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// progressStamp is what a package's progress.json held when it was read or
// last written by this Spec and its copies: whether the file was there, and
// the hash of its bytes.
type progressStamp struct {
	exists bool
	sum    [sha256.Size]byte
}

// readProgressStamp is the stamp of the progress file in dir as it is now.
func readProgressStamp(dir string) (progressStamp, error) {
	var stamp progressStamp
	data, err := os.ReadFile(filepath.Join(dir, ProgressFileName))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return stamp, nil
	case err != nil:
		return stamp, err
	}
	stamp.exists, stamp.sum = true, sha256.Sum256(data)
	return stamp, nil
}

// writeUnchanged runs write, which replaces files of the package in dir,
// unless the progress file there is no longer the one this Spec read: another
// writer moved a task since, and writing the states this Spec holds would
// undo that move. The compare and the write run under the package's lock, so
// of two saves that read the same progress exactly one writes and the other
// gets a ConflictError (ADR 37). A Spec that was not read from dir (its Dir is
// another, or it was built in memory) is not compared. After the write the
// Spec holds the stamp of what it wrote, so it can save again.
func (s *Spec) writeUnchanged(dir string, write func() error) error {
	defer lockPackage(dir)()
	own := s.seen != nil && s.Dir != "" && filepath.Clean(s.Dir) == filepath.Clean(dir)
	if own {
		now, err := readProgressStamp(dir)
		if err != nil {
			return saveFailure("cannot read %s to compare it: %s", ProgressFileName, err)
		}
		if now != *s.seen {
			msg := fmt.Sprintf("%s changed since the package was read: another writer moved a task or recorded evidence meanwhile, "+
				"and nothing was written", ProgressFileName)
			return &ConflictError{Msg: msg, Err: &SpecError{Msg: msg}}
		}
	}
	if err := write(); err != nil {
		return err
	}
	if now, err := readProgressStamp(dir); own && err == nil {
		*s.seen = now // shared with the copies made of this Spec
	}
	return nil
}
