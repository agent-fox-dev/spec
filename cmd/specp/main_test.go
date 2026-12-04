package main

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec"
	"github.com/agent-fox-dev/spec/internal/cli"
)

// A document that validates is read, whatever it holds of the format: the
// envelope says ok and names the file, the title and, where the document has
// them, its id, name and status.
func TestRead_AnswersForADocumentThatValidates(t *testing.T) {
	every := minimal()
	every["id"], every["name"], every["status"] = "10", "keep-a-prd-as-a-document", "ready"
	every["sections"] = []any{
		map[string]any{"id": "intent", "kind": "intent", "text": "Why."},
		map[string]any{"id": "goals", "kind": "goals", "items": []any{map[string]any{"id": "one", "text": "A goal."}}},
		map[string]any{"id": "non-goals", "kind": "non_goals", "items": []any{map[string]any{"id": "no-app", "title": "An app", "text": "Later."}}},
		map[string]any{"id": "background", "kind": "background", "text": "Context.", "items": []any{
			map[string]any{"id": "loader", "title": "The loader", "refs": []any{map[string]any{"to": "file", "target": "afspec/load.go"}}}}},
		map[string]any{"id": "requirements", "kind": "requirements", "items": []any{
			map[string]any{"id": "read", "title": "Read", "text": "It reads.", "tag": "flow"},
			map[string]any{"id": "limit", "text": "At most 20.", "tag": "constraint"}}},
		map[string]any{"id": "decisions", "kind": "decisions", "items": []any{
			map[string]any{"id": "json", "title": "JSON is the source", "state": "settled", "reason": "Pieces need ids.", "by": "person"}}},
		map[string]any{"id": "split", "kind": "split", "items": []any{
			map[string]any{"id": "render", "title": "prd_render", "text": "The render.", "covers": []any{"read"}},
			map[string]any{"id": "check", "title": "prd_check", "text": "The check.", "after": []any{"render"}, "suggested": true}}},
		map[string]any{"id": "dependencies", "kind": "dependencies", "items": []any{map[string]any{"id": "adr-14", "text": "ADR 14."}}},
		map[string]any{"id": "external-api", "kind": "external_api", "items": []any{
			map[string]any{"id": "jsonschema", "title": "jsonschema/v6", "text": "Compile, Validate.", "state": "verified",
				"refs": []any{map[string]any{"to": "package", "target": "github.com/santhosh-tekuri/jsonschema/v6", "version": "v6.0.3", "note": "read with go doc"}}}}},
		map[string]any{"id": "glossary", "kind": "glossary", "items": []any{map[string]any{"id": "document", "title": "document", "text": "A PRD as JSON."}}},
		map[string]any{"id": "rollout", "kind": "custom", "title": "Rollout", "text": "Behind a flag."},
	}

	nested := minimal()
	nested["sections"] = []any{map[string]any{"id": "requirements", "kind": "requirements", "items": []any{
		map[string]any{"id": "area", "title": "An area", "items": []any{
			map[string]any{"id": "first", "title": "First", "text": "One."},
			map[string]any{"id": "second", "text": "Two."}}}}}}

	extended := minimal()
	extended["x-thread"] = map[string]any{"id": 1}
	extended["sections"] = []any{map[string]any{"id": "background", "kind": "background", "x-thread": "s", "items": []any{
		map[string]any{"id": "loader", "text": "The loader.", "x-thread": []any{1, 2},
			"refs": []any{map[string]any{"to": "file", "target": "afspec/load.go", "x-thread": true}}}}}}

	for _, tc := range []struct {
		name             string
		doc              any
		id, docName, sts string
	}{
		{"a title and one intent section", minimal(), "", "", ""},
		{"every section kind with items", every, "10", "keep-a-prd-as-a-document", "ready"},
		{"an item with nested items", nested, "", "", ""},
		{"x- keys on the document, a section, an item and a ref", extended, "", "", ""},
		{"the example document", nil, "05", "push-a-workspace-branch-to-the-forge", "draft"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, title := example, "Push a workspace branch to the forge"
			if tc.doc != nil {
				file = writeDoc(t, t.TempDir(), "10-keep-a-prd-as-a-document.prd.json", tc.doc)
				title = tc.doc.(map[string]any)["title"].(string)
			}
			env, code, _ := run(t, file)
			if code != cli.ExitOK || !env.OK || env.Error != nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if env.Tool != "specp" || env.Result == nil {
				t.Fatalf("tool %q, result %+v", env.Tool, env.Result)
			}
			r := env.Result
			if r.File != file || r.Title != title {
				t.Errorf("file %q title %q; want %q %q", r.File, r.Title, file, title)
			}
			if r.ID != tc.id || r.Name != tc.docName || r.Status != tc.sts {
				t.Errorf("id %q name %q status %q; want %q %q %q", r.ID, r.Name, r.Status, tc.id, tc.docName, tc.sts)
			}
		})
	}
}

// A file that is not JSON, or JSON that does not follow the schema, is
// refused at the load and read no further, even with --render: exit 1, and a
// message that names the file and every failing value by its JSON pointer, in
// pointer order, at most 20 of them and then how many more there are.
func TestRead_RefusesAFileThatIsNotADocument(t *testing.T) {
	withItems := func(items ...any) map[string]any {
		doc := minimal()
		doc["sections"] = append(doc["sections"].([]any), map[string]any{"id": "goals", "kind": "goals", "items": items})
		return doc
	}
	noSections := minimal()
	delete(noSections, "sections")
	risks := minimal()
	risks["sections"] = []any{map[string]any{"id": "risks", "kind": "risks"}}
	owner := minimal()
	owner["owner"] = "somebody"
	version2 := minimal()
	version2["schema_version"] = 2
	var many []any
	for i := range 25 {
		many = append(many, map[string]any{"id": fmt.Sprintf("Goal-%d", i), "text": "A goal."})
	}

	var first20 []string
	for i := range 20 {
		first20 = append(first20, fmt.Sprintf(`"/sections/1/items/%d/id"`, i))
	}

	for _, tc := range []struct {
		name    string
		doc     any
		want    []string // in this order
		notWant []string
	}{
		{"not JSON", "{", []string{"not JSON"}, nil},
		{"no sections", noSections, []string{`"":`, "sections"}, nil},
		{"a section of an unknown kind", risks, []string{`"/sections/0/kind"`}, nil},
		{"an item with neither title nor text", withItems(map[string]any{"id": "untitled"}), []string{`"/sections/1/items/0"`}, nil},
		{"an item with an uppercase id", withItems(map[string]any{"id": "Goal", "text": "A goal."}), []string{`"/sections/1/items/0/id"`}, nil},
		{"an unknown member", owner, []string{`"":`, "owner"}, nil},
		{"schema version 2", version2, []string{`"/schema_version"`}, nil},
		{"25 invalid ids", withItems(many...), append(first20, "and 5 more"),
			[]string{`"/sections/1/items/20/id"`, `"/sections/1/items/24/id"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := writeDoc(t, dir, "10-keep-a-prd-as-a-document.prd.json", tc.doc)
			env, code, _ := run(t, file, "--render")
			if code != cli.ExitFailed || env.OK || env.Error == nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if env.Error.Stage != "load" || env.Error.Category != "input" {
				t.Errorf("stage %q category %q", env.Error.Stage, env.Error.Category)
			}
			msg := env.Error.Message
			if !strings.Contains(msg, file) {
				t.Errorf("the message does not name the file %s: %s", file, msg)
			}
			at := 0
			for _, want := range tc.want {
				i := strings.Index(msg[at:], want)
				if i < 0 {
					t.Errorf("the message does not hold %s after offset %d: %s", want, at, msg)
					continue
				}
				at += i + len(want)
			}
			for _, notWant := range tc.notWant {
				if strings.Contains(msg, notWant) {
					t.Errorf("the message holds %s: %s", notWant, msg)
				}
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if strings.HasSuffix(e.Name(), ".md") {
					t.Errorf("%s was written", e.Name())
				}
			}
		})
	}
}

// An invocation that cannot name a document, or a flag that cannot hold, is
// refused before anything is read: exit 2, a usage error naming the path or
// the flag and what is expected, and nothing written.
func TestUsage_RefusesAnInvocationBeforeAnythingIsRead(t *testing.T) {
	dir := t.TempDir()
	valid := writeDoc(t, dir, "10-keep-a-prd-as-a-document.prd.json", minimal())
	missing := filepath.Join(dir, "11-missing.prd.json")
	directory := filepath.Join(dir, "12-directory.prd.json")
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	plainJSON := writeDoc(t, dir, "10-name.json", minimal())
	markdown := writeDoc(t, dir, "10-name.md", "# A PRD\n")

	for _, tc := range []struct {
		name string
		argv []string
		want []string
	}{
		{"a path that does not exist", []string{missing}, []string{missing, "does not exist"}},
		{"a directory", []string{directory}, []string{directory, "directory"}},
		{"a file named .json", []string{plainJSON}, []string{plainJSON, ".prd.json"}},
		{"a file named .md", []string{markdown}, []string{markdown, ".prd.json"}},
		{"no argument", nil, []string{"no input", ".prd.json"}},
		{"an unknown flag", []string{valid, "--frobnicate"}, []string{"frobnicate"}},
		{"--dry-run without --render", []string{valid, "--dry-run"}, []string{"--dry-run", "--render"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := treeOf(t, dir)
			env, code, _ := run(t, tc.argv...)
			if code != cli.ExitUsage || env.OK || env.Error == nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if env.Error.Category != "usage" || env.Result != nil {
				t.Errorf("category %q, result %+v", env.Error.Category, env.Result)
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

func TestVersion_PrintsTheToolAndTheBuild(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Main([]string{"--version"}, &stdout, &stderr); code != cli.ExitOK {
		t.Fatalf("code %d", code)
	}
	if want := "specp " + spec.Identity() + "\n"; stdout.String() != want {
		t.Errorf("--version = %q; want %q", stdout.String(), want)
	}
}

// -h and --help print the help to stderr: the sentence naming the sibling
// commands between the title and Usage:, the forms, the meta flags and the
// exit codes.
func TestHelp_NamesTheSiblingsTheFormsAndTheExitCodes(t *testing.T) {
	for _, flag := range []string{"-h", "--help"} {
		t.Run(flag, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := Main([]string{flag}, &stdout, &stderr); code != cli.ExitOK || stdout.Len() != 0 {
				t.Fatalf("code %d, stdout %q", code, stdout.String())
			}
			help := stderr.String()
			usage := strings.Index(help, "Usage:")
			if usage < 0 || !strings.Contains(help[:usage], "\n\n"+cli.SiblingCommands+"\n\n") {
				t.Errorf("the sibling sentence is not on a line of its own before Usage::\n%s", help)
			}
			for _, want := range []string{"specp <file>", "specp <file> --render", "--dry-run",
				"specp <file> --check", "--dir <repo>", "--specs-dir <dir>", "--schema", "--version", "Exit codes:",
				"specp --import <file.md> [--force] [--dry-run]", "NN-name.prd.json", "--force",
				"specp --import docs/prd/10-keep-a-prd-as-a-document.md"} {
				if !strings.Contains(help, want) {
					t.Errorf("the help does not say %q", want)
				}
			}
		})
	}
}
