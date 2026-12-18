package gate

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	w, err := writeTree(dir, without)
	if err != nil {
		return Tree{}, err
	}
	defer removeAll(w.tmp)
	return w.Tree, nil
}

// Diff is the patch, in git's binary form with fixed a/ and b/ prefixes and
// no renames, that turns commit into the work tree that holds dir as ReadTree
// reads it, the paths of without (as ReadTreeWithout takes them) left out of
// both sides; empty when they do not differ. The repository's objects are
// read for the commit, and nothing is written to them.
func Diff(dir, commit string, without ...string) ([]byte, error) {
	w, err := writeTree(dir, without)
	if err != nil {
		return nil, err
	}
	defer removeAll(w.tmp)
	objects, err := gitOut(w.Top, nil, "rev-parse", "--git-path", "objects")
	if err != nil {
		return nil, err
	}
	args := []string{"diff-tree", "-r", "-p", "--binary", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", commit, w.ID, "--", "."}
	for _, file := range without {
		prefix, err := gitOut(filepath.Dir(file), nil, "rev-parse", "--show-prefix")
		if err != nil {
			return nil, err
		}
		args = append(args, ":(exclude,literal)"+prefix+filepath.Base(file))
	}
	env := []string{"GIT_OBJECT_DIRECTORY=" + w.objects, "GIT_ALTERNATE_OBJECT_DIRECTORIES=" + absUnder(w.Top, objects)}
	cmd := exec.Command("git", args...)
	cmd.Dir = w.Top
	cmd.Env = append(os.Environ(), append([]string{"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0"}, env...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git diff-tree: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// writtenTree is a tree ReadTreeWithout wrote, with the temporary directory
// that holds its index and its objects, which the caller removes.
type writtenTree struct {
	Tree
	tmp, objects string
}

// writeTree writes the tree of the work tree that holds dir into a temporary
// object directory, from a copy of the index, the paths of without left out.
func writeTree(dir string, without []string) (writtenTree, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return writtenTree{}, errors.New("git is not installed")
	}
	top, err := gitOut(dir, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return writtenTree{}, fmt.Errorf("%s is not in a git work tree", dir)
	}
	index, err := gitOut(top, nil, "rev-parse", "--git-path", "index")
	if err != nil {
		return writtenTree{}, err
	}
	index = absUnder(top, index)

	tmp, err := os.MkdirTemp("", "speca-gate-tree-")
	if err != nil {
		return writtenTree{}, err
	}
	w := writtenTree{tmp: tmp, objects: filepath.Join(tmp, "objects")}
	fail := func(err error) (writtenTree, error) {
		removeAll(tmp)
		return writtenTree{}, err
	}
	tmpIndex := filepath.Join(tmp, "index")
	if err := os.Mkdir(w.objects, 0o700); err != nil {
		return fail(err)
	}
	if err := copyFile(index, tmpIndex); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	}
	env := []string{"GIT_INDEX_FILE=" + tmpIndex, "GIT_OBJECT_DIRECTORY=" + w.objects}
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
	w.Tree = Tree{Top: top, ID: id, Commit: commit}
	return w, nil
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
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
