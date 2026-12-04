package main

// The tests here run the built specp: only a binary proves that the command,
// the schema embedded in it and the file system work together.

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
)

// builds holds the specp built for this test binary, built once on first use.
var builds struct {
	mu   sync.Mutex
	dir  string
	path string
}

func TestMain(m *testing.M) {
	code := m.Run()
	if builds.dir != "" {
		_ = os.RemoveAll(builds.dir)
	}
	os.Exit(code)
}

// buildSpecp returns the path of the real specp, built on first use. Building
// takes seconds, so -short skips what needs it.
func buildSpecp(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("-short: building specp takes seconds")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go tool is not on the path, so specp cannot be built")
	}
	builds.mu.Lock()
	defer builds.mu.Unlock()
	if builds.path != "" {
		return builds.path
	}
	if builds.dir, err = os.MkdirTemp("", "specp-builds"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(builds.dir, "specp")
	if out, err := exec.Command(goTool, "build", "-o", path, "github.com/agent-fox-dev/spec/cmd/specp").CombinedOutput(); err != nil {
		t.Fatalf("building specp: %v\n%s", err, out)
	}
	builds.path = path
	return path
}

// specp runs the built command and decodes the one JSON object it printed,
// failing when stdout holds anything more.
func specp(t *testing.T, bin string, argv ...string) (envelope.PRDEnvelope, int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(bin, argv...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("running specp: %v", err)
		}
		code = exit.ExitCode()
	}
	dec := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	var first json.RawMessage
	if err := dec.Decode(&first); err != nil {
		t.Fatalf("stdout is not JSON (%v):\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	if dec.More() {
		t.Fatalf("stdout holds more than one JSON object:\n%s", stdout.String())
	}
	env, err := envelope.DecodeSpecp(first)
	if err != nil {
		t.Fatalf("stdout is not an envelope (%v):\n%s", err, stdout.String())
	}
	return env, code
}

// An author renders a document with the built specp, then renders it again:
// the first call writes the render beside the document, the second finds it
// current and leaves it as it is, bytes and modification time.
func TestTheBuiltSpecpWritesTheRenderAndThenLeavesItAsItIs(t *testing.T) {
	bin := buildSpecp(t)
	dir := filepath.Join(t.TempDir(), ".specs", "prd")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := copyExample(t, dir, "10-name.prd.json")
	md := filepath.Join(dir, "10-name.md")

	first, code := specp(t, bin, file, "--render")
	if code != cli.ExitOK || first.Result == nil || first.Result.Rendered != envelope.RenderedWritten {
		t.Fatalf("first call: exit %d, result %+v, error %+v", code, first.Result, first.Error)
	}
	written, err := os.ReadFile(md)
	if err != nil {
		t.Fatal(err)
	}
	if want := renderOf(t, file); string(written) != want {
		t.Errorf("%s is not the render of the document:\n%s", md, written)
	}
	before, err := os.Stat(md)
	if err != nil {
		t.Fatal(err)
	}

	second, code := specp(t, bin, file, "--render")
	if code != cli.ExitOK || second.Result == nil || second.Result.Rendered != envelope.RenderedUnchanged {
		t.Fatalf("second call: exit %d, result %+v, error %+v", code, second.Result, second.Error)
	}
	again, err := os.ReadFile(md)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(md)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, written) || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("the second call changed %s: mtime %v, was %v", md, after.ModTime(), before.ModTime())
	}
}

// An author checks a document with the built specp while a decision is still
// open and no render is beside it, settles the decision, renders, and checks
// again; then edits a goal without rendering and checks once more. Each check
// exits 0 and leaves the repository as it found it.
func TestTheBuiltSpecpChecksADocumentUntilItIsReady(t *testing.T) {
	bin := buildSpecp(t)
	repo, prd := repository(t)
	decision := map[string]any{"id": "the-id", "title": "Where the render goes", "state": "open"}
	goal := map[string]any{"id": "one-call", "text": "One call."}
	doc := minimal()
	doc["sections"] = append(doc["sections"].([]any),
		map[string]any{"id": "goals", "kind": "goals", "items": []any{goal}},
		map[string]any{"id": "decisions", "kind": "decisions", "items": []any{decision}})
	file := writeDoc(t, prd, "10-name.prd.json", doc)
	md := filepath.Join(prd, "10-name.md")

	check := func(t *testing.T) *envelope.PRDResult {
		t.Helper()
		before := treeOf(t, repo)
		env, code := specp(t, bin, file, "--check", "--dir", repo)
		if code != cli.ExitOK || env.Result == nil || env.Result.Ready == nil {
			t.Fatalf("check: exit %d, result %+v, error %+v", code, env.Result, env.Error)
		}
		if after := treeOf(t, repo); !maps.Equal(before, after) {
			t.Errorf("the check changed the repository:\nbefore %v\nafter  %v", before, after)
		}
		return env.Result
	}

	first := check(t)
	if *first.Ready {
		t.Errorf("first check: ready with an open decision")
	}
	if about := lineOf(t, first, "no_open_decisions").About; !slices.Equal(about, []string{"the-id"}) {
		t.Errorf("first check: no_open_decisions about %q; want [the-id]", about)
	}
	if l := lineOf(t, first, "render_current"); l.Passed || !slices.Equal(l.About, []string{md}) {
		t.Errorf("first check: render_current passed %v, about %q; want failed about [%s]", l.Passed, l.About, md)
	}

	decision["state"] = "settled"
	writeDoc(t, prd, "10-name.prd.json", doc)
	if env, code := specp(t, bin, file, "--render"); code != cli.ExitOK || env.Result == nil {
		t.Fatalf("render: exit %d, error %+v", code, env.Error)
	}
	second := check(t)
	if !*second.Ready {
		t.Errorf("second check: not ready after the decision was settled: %+v", second.Checklist)
	}
	if l := lineOf(t, second, "render_current"); !l.Passed {
		t.Errorf("second check: render_current about %q after the render", l.About)
	}

	goal["text"] = "One call, and nothing written."
	writeDoc(t, prd, "10-name.prd.json", doc)
	third := check(t)
	if l := lineOf(t, third, "render_current"); l.Passed || !slices.Equal(l.About, []string{md}) {
		t.Errorf("third check: render_current passed %v, about %q after a goal changed; want failed about [%s]", l.Passed, l.About, md)
	}
}

// headingLines are the lines of md that start with one to three # and a
// space, outside fenced blocks.
func headingLines(md string) []string {
	var out []string
	fence := ""
	for line := range strings.SplitSeq(md, "\n") {
		bare := strings.TrimLeft(line, " \t")
		switch {
		case fence != "":
			if strings.HasPrefix(bare, fence) && strings.TrimSpace(strings.TrimLeft(bare, fence[:1])) == "" {
				fence = ""
			}
		case strings.HasPrefix(bare, "```") || strings.HasPrefix(bare, "~~~"):
			fence = bare[:len(bare)-len(strings.TrimLeft(bare, bare[:1]))]
		case strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "### "):
			out = append(out, line)
		}
	}
	return out
}

// An author imports a Markdown PRD of this repository with the built specp
// and reads the document back: the import writes the document beside the
// unchanged Markdown and no render, the document validates and renders with
// the Markdown's headings, and a second import leaves the document as it is.
func TestTheBuiltSpecpImportsAMarkdownPRDAndReadsItBack(t *testing.T) {
	bin := buildSpecp(t)
	src, err := os.ReadFile(filepath.Join("..", "..", "docs", "prd", "10-keep-a-prd-as-a-document-of-addressable-pieces.md"))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "docs", "prd")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	md := writeDoc(t, dir, "10-name.md", string(src))
	file := filepath.Join(dir, "10-name.prd.json")

	imported, code := specp(t, bin, "--import", md)
	if code != cli.ExitOK || imported.Result == nil || imported.Result.Imported != envelope.ImportedWritten {
		t.Fatalf("import: exit %d, result %+v, error %+v", code, imported.Result, imported.Error)
	}
	if names := namesIn(t, dir); !slices.Equal(names, []string{"10-name.md", "10-name.prd.json"}) {
		t.Errorf("the directory holds %q; want the Markdown and the document beside it, and no render", names)
	}
	if after, err := os.ReadFile(md); err != nil || !bytes.Equal(after, src) {
		t.Errorf("the import changed the Markdown (%v)", err)
	}

	read, code := specp(t, bin, file)
	if code != cli.ExitOK || read.Result == nil {
		t.Fatalf("reading the document: exit %d, error %+v", code, read.Error)
	}
	if got, want := headingLines(read.Result.Markdown), headingLines(string(src)); !slices.Equal(got, want) {
		t.Errorf("the render's headings\n%q\nwant the Markdown's\n%q", got, want)
	}

	written, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	again, code := specp(t, bin, "--import", md)
	if code != cli.ExitUsage || again.Error == nil {
		t.Errorf("second import: exit %d, error %+v; want %d", code, again.Error, cli.ExitUsage)
	}
	if after, err := os.ReadFile(file); err != nil || !bytes.Equal(after, written) {
		t.Errorf("the second import changed the document (%v)", err)
	}
}
