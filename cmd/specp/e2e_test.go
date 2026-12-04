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
	line := func(t *testing.T, r *envelope.PRDResult, id string) envelope.PRDCheckLine {
		t.Helper()
		i := slices.IndexFunc(r.Checklist, func(l envelope.PRDCheckLine) bool { return l.ID == id })
		if i < 0 {
			t.Fatalf("no line %s: %+v", id, r.Checklist)
		}
		return r.Checklist[i]
	}

	first := check(t)
	if *first.Ready {
		t.Errorf("first check: ready with an open decision")
	}
	if about := line(t, first, "no_open_decisions").About; !slices.Equal(about, []string{"the-id"}) {
		t.Errorf("first check: no_open_decisions about %q; want [the-id]", about)
	}
	if l := line(t, first, "render_current"); l.Passed || !slices.Equal(l.About, []string{md}) {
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
	if l := line(t, second, "render_current"); !l.Passed {
		t.Errorf("second check: render_current about %q after the render", l.About)
	}

	goal["text"] = "One call, and nothing written."
	writeDoc(t, prd, "10-name.prd.json", doc)
	third := check(t)
	if l := line(t, third, "render_current"); l.Passed || !slices.Equal(l.About, []string{md}) {
		t.Errorf("third check: render_current passed %v, about %q after a goal changed; want failed about [%s]", l.Passed, l.About, md)
	}
}
