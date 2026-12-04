package main

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/prddoc"
)

// aPRD is a small Markdown PRD, titled "A PRD".
const aPRD = "# A PRD\n\n## Intent\n\nWhy the work is worth doing.\n\n## Goals\n\n- One goal.\n"

// --import writes the document beside the Markdown file, named for it with
// .prd.json in place of .md: a document that validates, indented by two
// spaces, ending in one newline, with the Markdown's < and & as they are. The
// Markdown is left as it was and no render is written.
func TestImport_WritesTheDocumentBesideTheMarkdown(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "docs", "prd", "09-run-af-spec-and-af-impl-under-a-controller.md"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	md := writeDoc(t, dir, "09-run-af-spec-and-af-impl-under-a-controller.md", string(src))
	out := filepath.Join(dir, "09-run-af-spec-and-af-impl-under-a-controller.prd.json")

	env, code, _ := run(t, "--import", md)
	if code != cli.ExitOK || env.Result == nil {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	r := env.Result
	if r.Imported != envelope.ImportedWritten || r.File != out || r.DryRun || r.Document != nil {
		t.Errorf("imported %q, file %q, dry_run %v, document %v; want written, %s", r.Imported, r.File, r.DryRun, r.Document != nil, out)
	}
	if r.Title != "Run af-spec and af-impl under a controller" || r.ID != "09" || r.Name != "run-af-spec-and-af-impl-under-a-controller" {
		t.Errorf("title %q, id %q, name %q", r.Title, r.ID, r.Name)
	}
	if _, err := prddoc.Load(out); err != nil {
		t.Errorf("the document written does not load: %v", err)
	}
	if got := namesIn(t, dir); !slices.Equal(got, []string{filepath.Base(md), filepath.Base(out)}) {
		t.Errorf("the directory holds %v; want the Markdown and the document alone", got)
	}
	if after, _ := os.ReadFile(md); string(after) != string(src) {
		t.Errorf("the Markdown changed")
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(b), "}\n") || strings.HasSuffix(string(b), "\n\n") {
		t.Errorf("the document does not end in one newline: %q", b[max(0, len(b)-10):])
	}
	if lines := strings.Split(string(b), "\n"); len(lines) < 2 || !strings.HasPrefix(lines[1], `  "`) {
		t.Errorf("the document is not indented by two spaces: %q", lines[:min(len(lines), 3)])
	}
	for _, esc := range []string{"3c", "3e", "26"} {
		if strings.Contains(string(b), "\\u00"+esc) {
			t.Errorf("the document escapes HTML (u00%s)", esc)
		}
	}
	if !strings.Contains(string(b), "<") {
		t.Errorf("the document does not hold the Markdown's < as it is")
	}
}

// An existing document beside the Markdown is never overwritten without
// --force: the call is refused as a usage error that names the document and
// the flag, and the document keeps its bytes.
func TestImport_RefusesToOverwriteADocumentWithoutForce(t *testing.T) {
	dir := t.TempDir()
	md := writeDoc(t, dir, "10-name.md", aPRD)
	writeDoc(t, dir, "10-name.prd.json", `{"title": "The former document"}`+"\n")
	before := treeOf(t, dir)

	env, code, _ := run(t, "--import", md)
	if code != cli.ExitUsage || env.Error == nil || env.Result != nil {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	if env.Error.Category != "usage" {
		t.Errorf("category %q; want usage", env.Error.Category)
	}
	for _, want := range []string{"10-name.prd.json", "--force"} {
		if !strings.Contains(env.Error.Message, want) {
			t.Errorf("the message does not say %q: %s", want, env.Error.Message)
		}
	}
	if after := treeOf(t, dir); !maps.Equal(before, after) {
		t.Errorf("the directory changed:\nbefore %v\nafter  %v", before, after)
	}
}

// With --force the import replaces the document beside the Markdown, and
// nothing of the former one is left.
func TestImport_ReplacesADocumentWithForce(t *testing.T) {
	dir := t.TempDir()
	md := writeDoc(t, dir, "10-name.md", aPRD)
	out := writeDoc(t, dir, "10-name.prd.json", `{"title": "The former document", "x-former": true}`+"\n")

	env, code, _ := run(t, "--import", md, "--force")
	if code != cli.ExitOK || env.Result == nil {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	if env.Result.Imported != envelope.ImportedWritten || env.Result.File != out {
		t.Errorf("imported %q, file %q; want written, %s", env.Result.Imported, env.Result.File, out)
	}
	doc, err := prddoc.Load(out)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "A PRD" {
		t.Errorf("title %q; want A PRD", doc.Title)
	}
	if b, _ := os.ReadFile(out); strings.Contains(string(b), "former") {
		t.Errorf("the document holds the former one:\n%s", b)
	}
}

// --dry-run writes nothing, whether or not a document is beside the
// Markdown, and gives the document in the result as the call without
// --dry-run writes it.
func TestImport_DryRunGivesTheDocumentAndWritesNothing(t *testing.T) {
	for _, tc := range []struct {
		name     string
		existing bool
	}{
		{"no document beside the Markdown", false},
		{"a document beside the Markdown", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			md := writeDoc(t, dir, "10-name.md", aPRD)
			out := filepath.Join(dir, "10-name.prd.json")
			if tc.existing {
				writeDoc(t, dir, "10-name.prd.json", `{"title": "The former document"}`+"\n")
			}
			snapshot := treeOf(t, dir)

			env, code, _ := run(t, "--import", md, "--dry-run")
			if code != cli.ExitOK || env.Result == nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if !env.Result.DryRun || env.Result.File != out {
				t.Errorf("dry_run %v, file %q; want true, %s", env.Result.DryRun, env.Result.File, out)
			}
			doc, ok := env.Result.Document.(map[string]any)
			if !ok || doc["title"] != "A PRD" {
				t.Fatalf("result.document is %#v; want the document titled A PRD", env.Result.Document)
			}
			if after := treeOf(t, dir); !maps.Equal(after, snapshot) {
				t.Errorf("the directory changed:\nbefore %v\nafter  %v", snapshot, after)
			}

			if _, code, _ := run(t, "--import", md, "--force"); code != cli.ExitOK {
				t.Fatalf("the import without --dry-run: code %d", code)
			}
			b, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			var written any
			if err := json.Unmarshal(b, &written); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(written, env.Result.Document) {
				t.Errorf("the document written:\n%s\ndiffers from result.document:\n%#v", b, env.Result.Document)
			}
		})
	}
}

// lineNumber is a line a message names.
var lineNumber = regexp.MustCompile(`line [0-9]+`)

// Markdown that is no PRD is refused at the import: an empty file, no #
// title before the first ## heading, a second # title, or frontmatter. The
// message names the file, the reason and, but for an empty file, the line;
// nothing is written.
func TestImport_RefusesMarkdownThatIsNoPRD(t *testing.T) {
	for _, tc := range []struct {
		name string
		md   string
		want []string
	}{
		{"an empty file", "", []string{"empty"}},
		{"a section before any title", "## Intent\n\nWhy.\n", []string{"no title", "line 1"}},
		{"a second title", "# A\n\n## Intent\n\nWhy.\n\n# B\n", []string{"second", "line 7"}},
		{"frontmatter", "---\ntitle: x\n---\n\n# A\n\n## Intent\n\nWhy.\n", []string{"frontmatter", "line 1"}},
		{"a title only inside a fenced block", "```\n# A\n```\n\n## Intent\n\nWhy.\n", []string{"no title", "line 5"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			md := writeDoc(t, dir, "10-name.md", tc.md)
			env, code, _ := run(t, "--import", md)
			if code != cli.ExitFailed || env.Error == nil || env.Result != nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if env.Error.Stage != "import" || env.Error.Category != "input" {
				t.Errorf("stage %q category %q; want import, input", env.Error.Stage, env.Error.Category)
			}
			for _, want := range append([]string{md}, tc.want...) {
				if !strings.Contains(env.Error.Message, want) {
					t.Errorf("the message does not say %q: %s", want, env.Error.Message)
				}
			}
			if tc.md != "" && !lineNumber.MatchString(env.Error.Message) {
				t.Errorf("the message names no line: %s", env.Error.Message)
			}
			if got := namesIn(t, dir); !slices.Equal(got, []string{"10-name.md"}) {
				t.Errorf("the directory holds %v; want the Markdown alone", got)
			}
		})
	}
}

// An --import that cannot name a Markdown PRD, or a flag that cannot go with
// it, is refused before anything is read: exit 2, a usage error naming the
// path or the flags, and nothing written.
func TestImport_RefusesAnInvocationBeforeAnythingIsRead(t *testing.T) {
	dir := t.TempDir()
	md := writeDoc(t, dir, "10-name.md", aPRD)
	doc := writeDoc(t, dir, "11-doc.prd.json", minimal())
	missing := filepath.Join(dir, "12-missing.md")
	directory := filepath.Join(dir, "13-directory.md")
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	notes := writeDoc(t, dir, "notes.txt", aPRD)

	for _, tc := range []struct {
		name string
		argv []string
		want []string
	}{
		{"a value that does not exist", []string{"--import", missing}, []string{missing, "does not exist"}},
		{"a directory", []string{"--import", directory}, []string{directory, "directory"}},
		{"a file not named .md", []string{"--import", notes}, []string{notes, ".md"}},
		{"a positional file beside it", []string{"--import", md, doc}, []string{"--import", doc}},
		{"--render beside it", []string{"--import", md, "--render"}, []string{"--import", "--render"}},
		{"--check beside it", []string{"--import", md, "--check"}, []string{"--import", "--check"}},
		{"--dir beside it", []string{"--import", md, "--dir", dir}, []string{"--import", "--dir"}},
		{"--specs-dir beside it", []string{"--import", md, "--specs-dir", dir}, []string{"--import", "--specs-dir"}},
		{"--force without it", []string{doc, "--force"}, []string{"--force", "--import"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := treeOf(t, dir)
			env, code, _ := run(t, tc.argv...)
			if code != cli.ExitUsage || env.Error == nil || env.Result != nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if env.Error.Category != "usage" {
				t.Errorf("category %q; want usage", env.Error.Category)
			}
			for _, want := range tc.want {
				if !strings.Contains(env.Error.Message, want) {
					t.Errorf("the message does not say %q: %s", want, env.Error.Message)
				}
			}
			if after := treeOf(t, dir); !maps.Equal(before, after) {
				t.Errorf("the directory changed:\nbefore %v\nafter  %v", before, after)
			}
		})
	}
}

// A document that cannot be written fails at the write, naming the
// document, and leaves no partial file beside the Markdown.
func TestImport_FailsAtTheWriteAndLeavesNoFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only directory")
	}
	dir := t.TempDir()
	md := writeDoc(t, dir, "10-name.md", aPRD)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	env, code, _ := run(t, "--import", md)
	if code != cli.ExitFailed || env.Error == nil {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	if env.Error.Stage != "write" || env.Error.Category != "disk" {
		t.Errorf("stage %q category %q; want write, disk", env.Error.Stage, env.Error.Category)
	}
	if out := filepath.Join(dir, "10-name.prd.json"); !strings.Contains(env.Error.Message, out) {
		t.Errorf("the message does not name %s: %s", out, env.Error.Message)
	}
	if got := namesIn(t, dir); !slices.Equal(got, []string{"10-name.md"}) {
		t.Errorf("the directory holds %v; want the Markdown alone", got)
	}
}
