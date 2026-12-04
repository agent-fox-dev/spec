package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/prddoc"
)

// example is the example document of the format, read where it is checked in.
var example = filepath.Join("..", "..", "specification", "examples", "05-push-a-workspace-branch-to-the-forge.prd.json")

// run runs specp and decodes the one JSON object it printed with the public
// decoder, so the tests read the output the way a program would.
func run(t *testing.T, argv ...string) (envelope.PRDEnvelope, int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Main(argv, &stdout, &stderr)
	env, err := envelope.DecodeSpecp(stdout.Bytes())
	if err != nil {
		t.Fatalf("stdout is not one envelope (%v):\n%s", err, stdout.String())
	}
	if code != env.ExitCode {
		t.Fatalf("exit code %d, envelope says %d", code, env.ExitCode)
	}
	return env, code, stderr.String()
}

// minimal is the smallest document that validates: a title and an intent.
func minimal() map[string]any {
	return map[string]any{
		"schema_version": 1,
		"title":          "Keep a PRD as a document",
		"sections": []any{
			map[string]any{"id": "intent", "kind": "intent", "text": "Why the work is worth doing."},
		},
	}
}

// writeDoc writes doc as JSON to dir/name, or, when doc is a string, those
// bytes, and returns the path.
func writeDoc(t *testing.T, dir, name string, doc any) string {
	t.Helper()
	b, ok := doc.(string)
	if !ok {
		raw, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		b = string(raw)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(b), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// treeOf records what every file under dir holds and when it was written.
func treeOf(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if d.IsDir() {
			out[rel] = "dir"
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[rel] = info.ModTime().String() + "\x00" + string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// copyExample copies the example document into dir as name and returns its
// path.
func copyExample(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	return writeDoc(t, dir, name, string(b))
}

// renderOf is the render of the document at file, as the library gives it.
func renderOf(t *testing.T, file string) string {
	t.Helper()
	doc, err := prddoc.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	return prddoc.Render(doc, filepath.Base(file))
}

// namesIn lists the names of the entries of dir, sorted.
func namesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return names
}

// repository is a temporary repository with a directory .specs/prd/ for
// documents; it returns the repository and that directory.
func repository(t *testing.T) (string, string) {
	t.Helper()
	repo := t.TempDir()
	prd := filepath.Join(repo, ".specs", "prd")
	if err := os.MkdirAll(prd, 0o755); err != nil {
		t.Fatal(err)
	}
	return repo, prd
}

// lineOf is the line id of the checklist in r, failing the test when there is
// none.
func lineOf(t *testing.T, r *envelope.PRDResult, id string) envelope.PRDCheckLine {
	t.Helper()
	i := slices.IndexFunc(r.Checklist, func(l envelope.PRDCheckLine) bool { return l.ID == id })
	if i < 0 {
		t.Fatalf("no line %s: %+v", id, r.Checklist)
	}
	return r.Checklist[i]
}
