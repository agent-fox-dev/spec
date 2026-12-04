package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/agent-fox-dev/agentkit-go/provider/faux"
	"github.com/agent-fox-dev/agentkit-go/tools"
	"github.com/agent-fox-dev/agentkit-go/workspace"

	"github.com/agent-fox-dev/aflib/issuex"
	"github.com/agent-fox-dev/spec/internal/codeindex"
	"github.com/agent-fox-dev/spec/prddoc"
)

// newApp is an App whose Exec records the Deps it was given and, unless exec
// replaces it, succeeds with a small result.
func newApp(t *testing.T, exec func(context.Context, Deps) (int, any, *ErrorInfo)) (*App, *Deps) {
	t.Helper()
	var seen Deps
	app := &App{
		Name:      "tool",
		Version:   "test",
		Usage:     "usage\n",
		OpenIndex: codeindex.OpenIndex,
		Exec: func(ctx context.Context, d Deps) (int, any, *ErrorInfo) {
			seen = d
			if exec != nil {
				return exec(ctx, d)
			}
			return ExitOK, map[string]string{"stage": "done"}, nil
		},
	}
	return app, &seen
}

// refusingApp is an App whose Exec fails the test if it runs.
func refusingApp(t *testing.T) *App {
	t.Helper()
	app, _ := newApp(t, func(context.Context, Deps) (int, any, *ErrorInfo) {
		t.Error("Exec ran")
		return ExitOK, nil, nil
	})
	return app
}

// isolateHome points the state directory and the home directory at temporary
// ones, so a run reads no file of the user's (a global ignore file, a forge
// credential) and writes nothing under their real state directory.
func isolateHome(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
}

// runMain runs app's Main in an isolated home and returns what it printed and
// its exit code. Every test that runs Main goes through it.
func runMain(t *testing.T, app *App, argv []string, stdin string) (stdout, stderr *bytes.Buffer, code int) {
	t.Helper()
	isolateHome(t)
	stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}
	code = app.Main(context.Background(), argv, strings.NewReader(stdin), stdout, stderr)
	return stdout, stderr, code
}

// runApp runs app's Main and decodes the one JSON object it printed.
func runApp(t *testing.T, app *App, argv []string, stdin string) (Envelope, int, string) {
	t.Helper()
	stdout, stderr, code := runMain(t, app, argv, stdin)
	var env Envelope
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("stdout is not one JSON object (%v):\n%s", err, stdout.String())
	}
	return env, code, stderr.String()
}

// withoutIndex makes the index builder fail, so a test neither builds a real
// index nor depends on one.
func withoutIndex(t *testing.T) {
	t.Helper()
	old := codeindex.NewIndex
	codeindex.NewIndex = func(*workspace.Workspace) (tools.Index, error) { return nil, errors.New("no index in tests") }
	t.Cleanup(func() { codeindex.NewIndex = old })
}

// scripted makes the shell use a scripted model in place of Anthropic's, and
// build no code-search index.
func scripted(t *testing.T) {
	t.Helper()
	t.Cleanup(SetProvider(faux.New()))
	withoutIndex(t)
}

// noNetwork replaces the default HTTP transport with one that refuses every
// request, and returns the count of requests made.
func noNetwork(t *testing.T) *atomic.Int32 {
	t.Helper()
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	var requests atomic.Int32
	http.DefaultTransport = testRoundTripper(func(*http.Request) (*http.Response, error) {
		requests.Add(1)
		return nil, errors.New("no network in this test")
	})
	return &requests
}

// testRoundTripper is an http.RoundTripper made of a function.
type testRoundTripper func(*http.Request) (*http.Response, error)

func (f testRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// warningsOf are the warnings with the given code, in order.
func warningsOf(ws []Warning, code WarnCode) []Warning {
	var out []Warning
	for _, w := range ws {
		if w.Code == code {
			out = append(out, w)
		}
	}
	return out
}

// unwritableOutput returns a path whose parent cannot be created, because an
// ancestor is a regular file (this holds when running as root too).
func unwritableOutput(t *testing.T) string {
	t.Helper()
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(blocker, "sub", "out.json")
}

// mockForgeClient answers ReadIssue from readIssueFn, else with readErr, else
// with thread, and ListComments from commentPages by the position asked for.
type mockForgeClient struct {
	issuex.NoOpClient
	authenticated bool
	readErr       error
	thread        issuex.IssueThread
	readIssueFn   func(ctx context.Context, ref issuex.IssueRef) (issuex.IssueThread, error)
	commentPages  map[string]issuex.List[issuex.Comment]
}

func (m *mockForgeClient) ListComments(_ context.Context, _ issuex.IssueRef, page issuex.Page) (issuex.List[issuex.Comment], error) {
	l, ok := m.commentPages[page.Position]
	if !ok {
		return issuex.List[issuex.Comment]{}, fmt.Errorf("comments at %q: the forge said 502", page.Position)
	}
	return l, nil
}

func (m *mockForgeClient) Authenticated() bool { return m.authenticated }

func (m *mockForgeClient) ReadIssue(ctx context.Context, ref issuex.IssueRef) (issuex.IssueThread, error) {
	if m.readIssueFn != nil {
		return m.readIssueFn(ctx, ref)
	}
	if m.readErr != nil {
		return issuex.IssueThread{}, m.readErr
	}
	return m.thread, nil
}

// readyDocument is a PRD document that loads and passes its must lines: an
// intent and nothing else.
func readyDocument(intent string) map[string]any {
	return map[string]any{
		"schema_version": 1,
		"title":          "Keep a PRD as a document",
		"status":         "ready",
		"sections": []any{
			map[string]any{"id": "intent", "kind": "intent", "text": intent},
		},
	}
}

// writeDocument writes doc as JSON to dir/name and returns the path.
func writeDocument(t *testing.T, dir, name string, doc any) string {
	t.Helper()
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// renderOf is the render of the document at path, which a document input's
// body is.
func renderOf(t *testing.T, path string) string {
	t.Helper()
	doc, err := prddoc.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return prddoc.Render(doc, filepath.Base(path))
}
