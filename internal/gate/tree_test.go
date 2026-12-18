package gate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// git runs git in dir with an identity and no configuration of the machine's.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com",
		"-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// A file rewritten in place, to the same size, with the same time as its
// index entry, is read for what it holds when the index is no newer than
// the entry, as git reads it: the tree is of the file as it is now, whenever
// the tree is read.
func TestReadTree_SeesAChangeTheIndexStatCannotShow(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "generated.txt")
	at := time.Date(2020, 1, 1, 0, 0, 10, 0, time.UTC)
	write := func(content string) {
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write("v1\n")
	git(t, dir, "init", "-q")
	git(t, dir, "config", "core.trustctime", "false")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "v1")
	committed := git(t, dir, "rev-parse", "HEAD^{tree}")

	// The entry and the index have one time, so that git cannot trust the
	// entry's stat and reads the file.
	write("v2\n")
	if err := os.Chtimes(filepath.Join(dir, ".git", "index"), at, at); err != nil {
		t.Fatal(err)
	}
	tree, err := ReadTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	if tree.ID == committed {
		t.Errorf("the tree is the committed one, %s, with generated.txt as v1; want the tree with v2", committed)
	}
}
