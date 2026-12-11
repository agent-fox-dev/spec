package afspec

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// newFileMode is the mode of a file a save creates. One it replaces keeps the
// mode it had.
const newFileMode os.FileMode = 0o644

// fileWrite is one file of a save: its name in the package directory and the
// bytes it is to hold.
type fileWrite struct {
	name string
	data []byte
}

// replaced is a file of a save in flight: the temporary file that holds its
// new bytes, and what was there before, kept until every file is in place.
type replaced struct {
	name   string
	tmp    string // the new bytes, until they are renamed into place
	backup string // a hard link to the file as it was; "" when there is none
	old    []byte // the file as it was, where it could not be linked
	mode   os.FileMode
	had    bool // a file of this name was there before
	placed bool // the new bytes are in place
}

// replaceFiles writes the files into dir so that a failure the writer sees
// leaves the directory as it was (ADR 38). Every file is first written whole
// to a temporary file beside its target and synced, with the mode of the file
// it replaces. Only then are they renamed into place, in order; a rename that
// fails puts back each file already replaced and removes each one created.
// The directory is synced last, so the renames outlast a power failure
// together where the filesystem can promise that.
//
// What it cannot cover is a process that dies between two renames: the files
// renamed stay new and the rest old. The order of the files makes that
// visible: the render is the last of them (format v3 §3).
func replaceFiles(dir string, files []fileWrite) (err error) {
	work := make([]replaced, len(files))
	defer func() {
		for _, w := range work {
			if w.tmp != "" && !w.placed {
				os.Remove(w.tmp) //nolint:errcheck // best-effort cleanup
			}
			if w.backup != "" {
				os.Remove(w.backup) //nolint:errcheck // best-effort cleanup
			}
		}
	}()

	for i, f := range files {
		w := &work[i]
		w.name, w.mode = f.name, newFileMode
		final := filepath.Join(dir, f.name)
		if info, statErr := os.Lstat(final); statErr == nil && info.Mode().IsRegular() {
			w.had, w.mode = true, info.Mode().Perm()
		}
		if w.tmp, err = writeTempFile(dir, f.name, f.data, w.mode); err != nil {
			return saveFailure("cannot write temp file for %s: %s", f.name, err)
		}
	}
	// What is there now is kept only once every new file is written, so a
	// save that cannot write has made nothing but temporary files.
	for i := range work {
		w := &work[i]
		if !w.had {
			continue
		}
		final := filepath.Join(dir, w.name)
		backup := fmt.Sprintf("%s.bak.%s", final, tempSuffix(w.tmp))
		if os.Link(final, backup) == nil {
			w.backup = backup
		} else if w.old, err = os.ReadFile(final); err != nil {
			return saveFailure("cannot keep %s to put it back: %s", w.name, err)
		}
	}

	for i := range work {
		w := &work[i]
		if renameErr := os.Rename(w.tmp, filepath.Join(dir, w.name)); renameErr != nil {
			err = saveFailure("cannot rename temp file to %s: %s", w.name, renameErr)
			if left := putBack(dir, work[:i]); len(left) > 0 {
				err = saveFailure("cannot rename temp file to %s: %s; the package is left half written, with the new %s beside the old files",
					w.name, renameErr, strings.Join(left, ", "))
			}
			return err
		}
		w.placed = true
	}
	syncDir(dir)
	return nil
}

// putBack undoes the renames of a save that failed after them: a file that
// was replaced gets its old content, mode and (where it was linked) its
// modification time back, and one that was created is removed. It returns the
// names it could not put back.
func putBack(dir string, done []replaced) []string {
	var left []string
	for i := range done {
		w := &done[i]
		final := filepath.Join(dir, w.name)
		var err error
		switch {
		case !w.had:
			err = os.Remove(final)
		case w.backup != "":
			if err = os.Rename(w.backup, final); err == nil {
				w.backup = ""
			}
		default:
			var tmp string
			if tmp, err = writeTempFile(dir, w.name, w.old, w.mode); err == nil {
				if err = os.Rename(tmp, final); err != nil {
					os.Remove(tmp) //nolint:errcheck // best-effort cleanup
				}
			}
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			left = append(left, w.name)
		}
	}
	syncDir(dir)
	return left
}

// tempSuffix is the random part CreateTemp gave a temporary file, reused for
// the backup beside it.
func tempSuffix(tmp string) string {
	return tmp[strings.LastIndex(tmp, ".")+1:]
}

// syncDir flushes the directory's entries, so the renames in it are on disk.
// A filesystem or platform that cannot sync a directory is not an error: the
// files themselves are synced.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()  //nolint:errcheck // best effort
		d.Close() //nolint:errcheck
	}
}

// writeTempFile writes data to a new temporary file inside dir (named
// "<name>.tmp.<random>") with the given mode, fsyncs it, and returns the
// path. The caller is responsible for either renaming the file to its final
// destination or removing it on failure.
func writeTempFile(dir, name string, data []byte, mode os.FileMode) (string, error) {
	tmp, err := os.CreateTemp(dir, name+".tmp.*")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	fail := func(err error) (string, error) {
		tmp.Close()        //nolint:errcheck
		os.Remove(tmpPath) //nolint:errcheck
		return "", err
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	// CreateTemp makes the file 0600, which the rename would keep.
	if err := tmp.Chmod(mode); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath) //nolint:errcheck
		return "", err
	}
	return tmpPath, nil
}
