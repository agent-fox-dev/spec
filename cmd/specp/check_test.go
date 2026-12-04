package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
)

// checklistLines are the checklist's lines in their fixed order, each with
// its level.
var checklistLines = []struct{ id, level string }{
	{"intent", "must"},
	{"no_open_decisions", "must"},
	{"ids_resolve", "must"},
	{"goals", "should"},
	{"non_goals", "should"},
	{"background", "should"},
	{"requirement_area", "should"},
	{"flow", "should"},
	{"size", "should"},
	{"split_covers", "should"},
	{"refs_exist", "should"},
	{"packages_in_manifest", "should"},
	{"nothing_suggested", "should"},
	{"render_current", "should"},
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

// completeDoc is a document that lacks nothing the checklist asks for.
func completeDoc() map[string]any {
	doc := minimal()
	doc["sections"] = []any{
		map[string]any{"id": "intent", "kind": "intent", "text": "Why the work is worth doing."},
		map[string]any{"id": "goals", "kind": "goals", "items": []any{map[string]any{"id": "one-call", "text": "One call."}}},
		map[string]any{"id": "non-goals", "kind": "non_goals", "items": []any{map[string]any{"id": "no-app", "text": "No app."}}},
		map[string]any{"id": "background", "kind": "background", "text": "What is there today."},
		map[string]any{"id": "requirements", "kind": "requirements", "items": []any{
			map[string]any{"id": "check", "title": "Check", "text": "It checks.", "tag": "flow"}}},
		map[string]any{"id": "decisions", "kind": "decisions", "items": []any{
			map[string]any{"id": "json", "title": "JSON is the source", "state": "settled"}}},
	}
	return doc
}

// --check reports the fourteen lines of the checklist in their fixed order,
// whatever they say, and exits 0: a line that passed names nothing, one that
// did not names what it is about, and ready says whether the must lines
// passed. A complete document with its render beside it passes every line.
func TestCheck_ReportsTheFourteenLinesInOrder(t *testing.T) {
	bare := minimal()
	bare["sections"] = []any{}

	for _, tc := range []struct {
		name      string
		write     func(t *testing.T, prd string) (file, title string)
		allPassed bool
	}{
		{"a complete document with its render beside it", func(t *testing.T, prd string) (string, string) {
			file := writeDoc(t, prd, "10-complete.prd.json", completeDoc())
			if err := os.WriteFile(renderFile(file), []byte(renderOf(t, file)), 0o644); err != nil {
				t.Fatal(err)
			}
			return file, "Keep a PRD as a document"
		}, true},
		{"the example document without the files it points at", func(t *testing.T, prd string) (string, string) {
			return copyExample(t, prd, "05-push-a-workspace-branch-to-the-forge.prd.json"), "Push a workspace branch to the forge"
		}, false},
		{"a title and no sections", func(t *testing.T, prd string) (string, string) {
			return writeDoc(t, prd, "10-bare.prd.json", bare), "Keep a PRD as a document"
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, prd := repository(t)
			file, title := tc.write(t, prd)
			env, code, _ := run(t, file, "--check", "--dir", repo)
			if code != cli.ExitOK || !env.OK || env.Result == nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			r := env.Result
			if r.File != file || r.Title != title {
				t.Errorf("file %q, title %q; want %q, %q", r.File, r.Title, file, title)
			}
			if len(r.Checklist) != len(checklistLines) {
				t.Fatalf("%d lines; want %d: %+v", len(r.Checklist), len(checklistLines), r.Checklist)
			}
			for i, want := range checklistLines {
				l := r.Checklist[i]
				if l.ID != want.id || l.Level != want.level {
					t.Errorf("line %d is %s (%s); want %s (%s)", i, l.ID, l.Level, want.id, want.level)
				}
				if l.Passed && len(l.About) > 0 {
					t.Errorf("%s passed and names %q", l.ID, l.About)
				}
				if !l.Passed && len(l.About) == 0 {
					t.Errorf("%s did not pass and names nothing", l.ID)
				}
				if tc.allPassed && !l.Passed {
					t.Errorf("%s did not pass on a complete document: about %q", l.ID, l.About)
				}
			}
			must := r.Checklist[0].Passed && r.Checklist[1].Passed && r.Checklist[2].Passed
			if r.Ready == nil || *r.Ready != must {
				t.Errorf("ready %v; want %v", r.Ready, must)
			}
		})
	}
}

// --check writes nothing, not even over a stale render, and opens no
// connection: a url ref is never fetched, and refs_exist does not name it.
func TestCheck_WritesNothingAndFetchesNothing(t *testing.T) {
	repo, prd := repository(t)
	doc := completeDoc()
	doc["sections"] = append(doc["sections"].([]any), map[string]any{"id": "background-refs", "kind": "background", "items": []any{
		map[string]any{"id": "upstream", "text": "Never reached.", "refs": []any{map[string]any{"to": "url", "target": "http://127.0.0.1:1/never"}}}}})
	file := writeDoc(t, prd, "10-complete.prd.json", doc)
	if err := os.WriteFile(renderFile(file), []byte("<!-- a stale render -->\n# Old\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	before := treeOf(t, repo)
	env, code, _ := run(t, file, "--check", "--dir", repo)
	if code != cli.ExitOK || env.Result == nil {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	if after := treeOf(t, repo); !maps.Equal(before, after) {
		t.Errorf("the repository changed:\nbefore %v\nafter  %v", before, after)
	}
	i := slices.IndexFunc(env.Result.Checklist, func(l envelope.PRDCheckLine) bool { return l.ID == "refs_exist" })
	if i < 0 {
		t.Fatalf("no refs_exist line: %+v", env.Result.Checklist)
	}
	if slices.Contains(env.Result.Checklist[i].About, "http://127.0.0.1:1/never") {
		t.Errorf("refs_exist names the url: %q", env.Result.Checklist[i].About)
	}
}

// --check refuses a file that is not a document as every form does: exit 1
// at the load, and no checklist.
func TestCheck_RefusesAFileThatIsNotADocument(t *testing.T) {
	risks := minimal()
	risks["sections"] = []any{map[string]any{"id": "risks", "kind": "risks"}}

	for _, tc := range []struct {
		name string
		doc  any
	}{
		{"not JSON", "{"},
		{"a section of an unknown kind", risks},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, prd := repository(t)
			file := writeDoc(t, prd, "10-keep-a-prd-as-a-document.prd.json", tc.doc)
			env, code, _ := run(t, file, "--check", "--dir", repo)
			if code != cli.ExitFailed || env.OK || env.Error == nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if env.Error.Stage != "load" || env.Error.Category != "input" {
				t.Errorf("stage %q category %q", env.Error.Stage, env.Error.Category)
			}
			if env.Result != nil {
				t.Errorf("a result came with the refusal: %+v", env.Result)
			}
		})
	}
}

// --check with a flag that writes, or with a --dir that is no directory, is
// refused before anything is read: exit 2, a usage error naming the flags
// that cannot be combined or the --dir value.
func TestCheck_RefusesAFlagThatCannotHold(t *testing.T) {
	repo, prd := repository(t)
	valid := writeDoc(t, prd, "10-keep-a-prd-as-a-document.prd.json", completeDoc())
	aFile := writeDoc(t, repo, "notes.txt", "notes\n")
	missing := filepath.Join(repo, "missing")

	for _, tc := range []struct {
		name string
		argv []string
		want []string
	}{
		{"--check --render", []string{valid, "--check", "--render"}, []string{"--check", "--render"}},
		{"--check --dry-run", []string{valid, "--check", "--dry-run"}, []string{"--check", "--dry-run"}},
		{"--check --dir naming a file", []string{valid, "--check", "--dir", aFile}, []string{"--dir", aFile}},
		{"--check --dir naming nothing", []string{valid, "--check", "--dir", missing}, []string{"--dir", missing}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := treeOf(t, repo)
			env, code, _ := run(t, tc.argv...)
			if code != cli.ExitUsage || env.OK || env.Error == nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if env.Error.Category != "usage" || env.Result != nil {
				t.Errorf("category %q, result %+v", env.Error.Category, env.Result)
			}
			for _, want := range tc.want {
				if !strings.Contains(env.Error.Message, want) {
					t.Errorf("the message does not name %q: %s", want, env.Error.Message)
				}
			}
			if after := treeOf(t, repo); !maps.Equal(before, after) {
				t.Errorf("the repository changed:\nbefore %v\nafter  %v", before, after)
			}
		})
	}
}
