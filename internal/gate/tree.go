package gate

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Tree is the working tree a gate runs on, as git sees it.
type Tree struct {
	// Top is the absolute path of the work tree's top level.
	Top string
	// ID is git's tree id of the working tree as it is: tracked and untracked
	// files, ignored ones left out.
	ID string
	// Commit is the commit checked out, or empty when there is none yet.
	Commit string
}

// ReadTree works out the tree of the work tree that holds dir, without
// changing the repository: the index is copied to a temporary file, and the
// objects git writes go to a temporary object directory. The repository's own
// store is not made an alternate, because git refreshes the time of an object
// it finds there; write-tree takes the entries of the index without looking
// their objects up. Neither the user's index, nor the staged changes, nor
// anything under .git gains or changes a file, or its time. It fails when dir
// is not in a git work tree or git is not installed.
func ReadTree(dir string) (Tree, error) { return ReadTreeWithout(dir) }

// ReadTreeWithout is ReadTree with the named paths left out of the tree, each
// a file or a directory, in a directory that exists. A caller that compares
// the tree at two moments leaves out what it writes between them itself.
func ReadTreeWithout(dir string, without ...string) (Tree, error) {
	s, err := writeTree(dir, without)
	if err != nil {
		return Tree{}, err
	}
	defer s.Close()
	return s.Tree, nil
}

// Diff is the patch, in git's binary form with fixed a/ and b/ prefixes and
// no renames, that turns commit into the work tree that holds dir as ReadTree
// reads it, the paths of without (as ReadTreeWithout takes them) left out of
// both sides; empty when they do not differ. The repository's objects are
// read for the commit, and nothing is written to them.
func Diff(dir, commit string, without ...string) ([]byte, error) {
	s, err := Snap(dir)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	return s.Diff(commit, nil, without)
}

// Snapshot is the working tree of a work tree as ReadTree reads it, written
// to a temporary object directory, to be compared with commits as often as a
// caller needs. Close removes it.
type Snapshot struct {
	Tree
	tmp, objects string
	// alternates is the repository's own object directory, which the
	// snapshot's git calls read beside its own.
	alternates string
	// without are the paths the snapshot leaves out, which every Diff of it
	// leaves out too.
	without []string

	// mu guards prefixes, git's prefix of each directory a Diff has left a
	// path out of, which does not change for the life of the snapshot.
	mu       sync.Mutex
	prefixes map[string]string
}

// Snap takes the snapshot of the work tree that holds dir, without changing
// the repository, as ReadTreeWithout does, the paths of without left out.
func Snap(dir string, without ...string) (*Snapshot, error) { return writeTree(dir, without) }

// Close removes the snapshot's temporary directory.
func (s *Snapshot) Close() { RemoveAll(s.tmp) }

// HasCommit reports whether the repository holds commit as a commit.
func (s *Snapshot) HasCommit(commit string) bool {
	_, err := s.git("cat-file", "-e", commit+"^{commit}")
	return err == nil
}

// Diff is the patch, as the package's Diff gives it, from commit to the
// snapshot, over the paths given (each from the top of the work tree, a file
// or a directory; the whole tree when there are none), the paths the
// snapshot left out and those of without left out of both sides.
func (s *Snapshot) Diff(commit string, paths, without []string) ([]byte, error) {
	without = append(slices.Clip(s.without), without...)
	args := []string{"diff-tree", "-r", "-p", "--binary", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", commit, s.ID, "--"}
	if len(paths) == 0 {
		args = append(args, ".")
	}
	for _, p := range paths {
		args = append(args, ":(literal)"+p)
	}
	for _, file := range without {
		prefix, err := s.prefix(filepath.Dir(file))
		if err != nil {
			return nil, err
		}
		args = append(args, ":(exclude,literal)"+prefix+filepath.Base(file))
	}
	return s.git(args...)
}

// prefix is git's prefix of dir, the path from the top of the work tree that
// ends in a slash, asked of git once per directory.
func (s *Snapshot) prefix(dir string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.prefixes[dir]; ok {
		return p, nil
	}
	p, err := gitOut(dir, nil, "rev-parse", "--show-prefix")
	if err != nil {
		return "", err
	}
	if s.prefixes == nil {
		s.prefixes = map[string]string{}
	}
	s.prefixes[dir] = p
	return p, nil
}

// Files are the files of the snapshot by their path from the top of the work
// tree, each as git holds it: its mode and the id of its content.
func (s *Snapshot) Files() (map[string]TreeFile, error) { return s.files(s.ID) }

// FilesAt are the files of the tree that patch, a file that holds a patch as
// Diff gives it or "" for none, makes of commit. Both sides of a comparison
// with Files are as git stores them, whatever line endings or filters the
// repository converts in its work tree. Nothing is written to the repository.
func (s *Snapshot) FilesAt(commit, patch string) (map[string]TreeFile, error) {
	index := "GIT_INDEX_FILE=" + filepath.Join(s.tmp, "index-at")
	if _, err := s.gitWith(index, "read-tree", commit); err != nil {
		return nil, err
	}
	if patch != "" {
		if _, err := s.gitWith(index, "-c", "apply.whitespace=nowarn", "apply", "--cached", "--binary", patch); err != nil {
			return nil, err
		}
	}
	id, err := s.gitWith(index, "write-tree")
	if err != nil {
		return nil, err
	}
	return s.files(strings.TrimSpace(string(id)))
}

// TreeFile is a file of a tree: its mode and the id of its content.
type TreeFile struct{ Mode, ID string }

func (s *Snapshot) files(tree string) (map[string]TreeFile, error) {
	out, err := s.git("ls-tree", "-r", "-z", "--full-tree", tree)
	if err != nil {
		return nil, err
	}
	files := map[string]TreeFile{}
	for entry := range strings.SplitSeq(string(out), "\x00") {
		// An entry is "<mode> <type> <id>\t<path>".
		about, path, ok := strings.Cut(entry, "\t")
		if f := strings.Fields(about); ok && len(f) == 3 {
			files[path] = TreeFile{Mode: f[0], ID: f[2]}
		}
	}
	return files, nil
}

// Content is the content of a file of the snapshot or of FilesAt, as git
// stores it.
func (s *Snapshot) Content(f TreeFile) ([]byte, error) { return s.git("cat-file", "blob", f.ID) }

// git runs git at the top of the snapshot's work tree, reading the
// snapshot's objects and the repository's, and returns its output as it is.
func (s *Snapshot) git(args ...string) ([]byte, error) { return s.gitWith("", args...) }

// gitWith is git with one more variable in its environment, "" for none.
func (s *Snapshot) gitWith(env string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = s.Top
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0",
		"GIT_OBJECT_DIRECTORY="+s.objects, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+s.alternates)
	if env != "" {
		cmd.Env = append(cmd.Env, env)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// writeTree writes the tree of the work tree that holds dir into a temporary
// object directory, from a copy of the index, the paths of without left out.
func writeTree(dir string, without []string) (*Snapshot, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, errors.New("git is not installed")
	}
	top, err := gitOut(dir, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("%s is not in a git work tree", dir)
	}
	index, err := gitOut(top, nil, "rev-parse", "--git-path", "index")
	if err != nil {
		return nil, err
	}
	index = absUnder(top, index)
	objects, err := gitOut(top, nil, "rev-parse", "--git-path", "objects")
	if err != nil {
		return nil, err
	}

	tmp, err := os.MkdirTemp("", "speca-gate-tree-")
	if err != nil {
		return nil, err
	}
	s := &Snapshot{tmp: tmp, objects: filepath.Join(tmp, "objects"), alternates: absUnder(top, objects), without: without}
	fail := func(err error) (*Snapshot, error) {
		RemoveAll(tmp)
		return nil, err
	}
	tmpIndex := filepath.Join(tmp, "index")
	if err := os.Mkdir(s.objects, 0o700); err != nil {
		return fail(err)
	}
	if err := copyFile(index, tmpIndex); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	}
	env := []string{"GIT_INDEX_FILE=" + tmpIndex, "GIT_OBJECT_DIRECTORY=" + s.objects}
	if _, err := gitOut(top, env, "add", "--all", "--", "."); err != nil {
		return fail(err)
	}
	for _, file := range without {
		if _, err := gitOut(filepath.Dir(file), env, "rm", "-r", "--cached", "--quiet", "--ignore-unmatch", "--", filepath.Base(file)); err != nil {
			return fail(err)
		}
	}
	id, err := gitOut(top, env, "write-tree", "--missing-ok")
	if err != nil {
		return fail(err)
	}
	// No commit yet is a tree all the same.
	commit, _ := gitOut(top, nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	s.Tree = Tree{Top: top, ID: id, Commit: commit}
	return s, nil
}

// Head is the commit checked out in the work tree that holds dir, empty when
// there is none yet; it fails when dir is not in a git work tree.
func Head(dir string) (string, error) {
	if _, err := gitOut(dir, nil, "rev-parse", "--show-toplevel"); err != nil {
		return "", fmt.Errorf("%s is not in a git work tree", dir)
	}
	commit, _ := gitOut(dir, nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	return commit, nil
}

// ListFiles are the files under path, a path from top, that git lists as
// tracked or as untracked and not ignored, each from top with forward slashes.
func ListFiles(top, path string) ([]string, error) {
	out, err := gitOut(top, nil, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", path)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// gitOut runs git in dir with env added to the environment, taking no
// optional lock and never prompting, and returns its output, trimmed.
func gitOut(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), append([]string{"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0"}, env...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// absUnder makes a path git printed relative to top absolute.
func absUnder(top, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(top, p)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	// The copy keeps the index's time: git reads again a file whose entry is
	// no older than the index, since a change in that same moment leaves its
	// stat as it was. A copy made later would have git trust that stat, and
	// miss a file rewritten in place to the same size.
	return os.Chtimes(to, info.ModTime(), info.ModTime())
}
