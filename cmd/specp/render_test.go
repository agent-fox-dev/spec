package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
)

// The bare form answers with the render in result.markdown, says nothing of
// a render file, and writes nothing beside the document. The Markdown reaches
// stdout unescaped: a reader of the raw JSON sees the comment's < as it is.
func TestRead_AnswersWithTheRenderAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	file := copyExample(t, dir, "10-name.prd.json")

	var stdout, stderr bytes.Buffer
	code := Main([]string{file}, &stdout, &stderr)
	env, err := envelope.DecodeSpecp(stdout.Bytes())
	if err != nil {
		t.Fatalf("stdout is not one envelope (%v):\n%s", err, stdout.String())
	}
	if code != cli.ExitOK || env.Result == nil {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	if want := renderOf(t, file); env.Result.Markdown != want {
		t.Errorf("result.markdown is not the render:\n%s\nwant:\n%s", env.Result.Markdown, want)
	}
	if env.Result.Rendered != "" || env.Result.RenderFile != "" || env.Result.DryRun {
		t.Errorf("rendered %q, render_file %q, dry_run %v; want all absent", env.Result.Rendered, env.Result.RenderFile, env.Result.DryRun)
	}
	if got := namesIn(t, dir); !slices.Equal(got, []string{"10-name.prd.json"}) {
		t.Errorf("the directory holds %v; want the document alone", got)
	}
	if !strings.Contains(stdout.String(), `"<!-- Generated from 10-name.prd.json`) {
		t.Errorf("stdout does not hold the render's opening comment as it is")
	}
	for _, esc := range []string{"3c", "3e", "26"} {
		if strings.Contains(stdout.String(), "\\u00"+esc) {
			t.Errorf("stdout escapes HTML (u00%s)", esc)
		}
	}
}

// --render writes the render beside the document, named for it with .md in
// place of .prd.json, when no file is there or the file there holds other
// bytes, and says where; it leaves no temporary file behind and puts no
// Markdown in the result.
func TestRender_WritesTheRenderBesideTheDocument(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before *string
	}{
		{"no render beside the document", nil},
		{"a render with other content", ptr("<!-- an older render -->\n# Old\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := copyExample(t, dir, "10-name.prd.json")
			md := filepath.Join(dir, "10-name.md")
			if tc.before != nil {
				if err := os.WriteFile(md, []byte(*tc.before), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			env, code, _ := run(t, file, "--render")
			if code != cli.ExitOK || env.Result == nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			r := env.Result
			if r.Rendered != envelope.RenderedWritten || r.RenderFile != md || r.DryRun {
				t.Errorf("rendered %q, render_file %q, dry_run %v; want written, %s", r.Rendered, r.RenderFile, r.DryRun, md)
			}
			if r.Markdown != "" {
				t.Errorf("result.markdown is set with --render")
			}
			got, err := os.ReadFile(md)
			if err != nil {
				t.Fatal(err)
			}
			if want := renderOf(t, file); string(got) != want {
				t.Errorf("%s holds:\n%s\nwant the render:\n%s", md, got, want)
			}
			if names := namesIn(t, dir); !slices.Equal(names, []string{"10-name.md", "10-name.prd.json"}) {
				t.Errorf("the directory holds %v; want the document and its render alone", names)
			}
		})
	}
}

// --render --dry-run reports what --render alone would, sets dry_run, and
// leaves every file as it was.
func TestRender_DryRunReportsWhatItWouldDoAndWritesNothing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before func(render string) *string
		want   string
	}{
		{"no render beside the document", func(string) *string { return nil }, envelope.RenderedWritten},
		{"a stale render", func(string) *string { return ptr("# Old\n") }, envelope.RenderedWritten},
		{"a current render", func(r string) *string { return &r }, envelope.RenderedUnchanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := copyExample(t, dir, "10-name.prd.json")
			if before := tc.before(renderOf(t, file)); before != nil {
				if err := os.WriteFile(filepath.Join(dir, "10-name.md"), []byte(*before), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			snapshot := treeOf(t, dir)
			env, code, _ := run(t, file, "--render", "--dry-run")
			if code != cli.ExitOK || env.Result == nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if env.Result.Rendered != tc.want || !env.Result.DryRun {
				t.Errorf("rendered %q, dry_run %v; want %q, true", env.Result.Rendered, env.Result.DryRun, tc.want)
			}
			if after := treeOf(t, dir); !maps.Equal(after, snapshot) {
				t.Errorf("the directory changed:\nbefore %v\nafter  %v", snapshot, after)
			}
		})
	}
}

// A render that cannot be written fails at the write, naming the render
// file, and leaves no partial file: an older render keeps its bytes.
func TestRender_FailsAtTheWriteAndLeavesTheOlderRender(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}
	for _, tc := range []struct {
		name   string
		before *string
	}{
		{"no render beside the document", nil},
		{"an older render", ptr("# Old\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := copyExample(t, dir, "10-name.prd.json")
			md := filepath.Join(dir, "10-name.md")
			if tc.before != nil {
				if err := os.WriteFile(md, []byte(*tc.before), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Chmod(dir, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

			env, code, _ := run(t, file, "--render")
			if code != cli.ExitFailed || env.Error == nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if env.Error.Stage != "write" || env.Error.Category != "disk" {
				t.Errorf("stage %q category %q; want write, disk", env.Error.Stage, env.Error.Category)
			}
			if !strings.Contains(env.Error.Message, md) {
				t.Errorf("the message does not name %s: %s", md, env.Error.Message)
			}
			got, err := os.ReadFile(md)
			switch {
			case tc.before == nil && !os.IsNotExist(err):
				t.Errorf("%s exists after a failed write (%v)", md, err)
			case tc.before != nil && string(got) != *tc.before:
				t.Errorf("the older render changed: %q (%v)", got, err)
			}
			want := []string{"10-name.prd.json"}
			if tc.before != nil {
				want = []string{"10-name.md", "10-name.prd.json"}
			}
			if names := namesIn(t, dir); !slices.Equal(names, want) {
				t.Errorf("the directory holds %v; want %v", names, want)
			}
		})
	}
}

func ptr(s string) *string { return &s }
