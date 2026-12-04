package prddoc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repository builds a temporary repository for a check and returns the
// options of a check of a document at .specs/prd/10-doc.prd.json in it, with
// .specs as the spec root. Each key of files is a path, with slashes,
// relative to the repository: one that ends in a slash becomes a directory,
// any other a file that holds its value. A path may leave the repository
// through .., to put a file beside it.
func repository(t *testing.T, files map[string]string) CheckOptions {
	t.Helper()
	root := filepath.Join(t.TempDir(), "repo")
	opts := CheckOptions{
		File:     filepath.Join(root, ".specs", "prd", "10-doc.prd.json"),
		Root:     root,
		SpecsDir: filepath.Join(root, ".specs"),
	}
	if err := os.MkdirAll(filepath.Dir(opts.File), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return opts
}

// exampleDoc is the example document of the format, loaded where it is
// checked in.
func exampleDoc(t *testing.T) *Document {
	t.Helper()
	doc, err := Load(filepath.Join("..", "specification", "examples", "05-push-a-workspace-branch-to-the-forge.prd.json"))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}
