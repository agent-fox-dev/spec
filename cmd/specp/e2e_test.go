package main

// The test here runs the built specp: only a binary proves that the command,
// the schema embedded in it and the file system work together.

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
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
