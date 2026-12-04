package specgen

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/prddoc"
)

// A document whose must lines pass is written as a package whatever its
// status; a draft, or a document that says nothing of its status, is named in
// one low warning, and a ready one in none.
func TestRun_WarnsOfADraftDocumentAndGoesOn(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		warned       bool
	}{
		{"status draft", "draft", true},
		{"no status", "", true},
		{"status ready", "ready", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := newWorkspace(t)
			o := documentOptions(t, ws, newAuthor(t, "01", "test_feature"), prdDocument(tc.status))
			res, err := Run(context.Background(), o)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if res.SpecDir == "" || !exists(filepath.Join(ws.Root(), res.SpecDir, "prd.md")) {
				t.Errorf("no package was written: %+v", res.Package)
			}
			var drafts []cli.Warning
			for _, w := range o.Run.Warnings() {
				if w.Code == cli.WarnPRDStatusDraft {
					drafts = append(drafts, w)
				}
			}
			if !tc.warned {
				if len(drafts) != 0 {
					t.Errorf("a ready document was warned of: %+v", drafts)
				}
				return
			}
			if len(drafts) != 1 || drafts[0].Severity != "low" || !strings.Contains(drafts[0].Message, o.Input.Origin) {
				t.Errorf("warnings = %+v, want one low warning naming %s", drafts, o.Input.Origin)
			}
		})
	}
}

// refsTo are the refs of an item to targets of one kind.
func refsTo(to string, targets ...string) []any {
	var refs []any
	for _, target := range targets {
		refs = append(refs, map[string]any{"to": to, "target": target})
	}
	return refs
}

// requirementsSection is a requirements section of one area, which points at
// the files given, and holds one nested item pointing at nested.
func requirementsSection(files []string, nested ...string) map[string]any {
	area := map[string]any{"id": "loading", "title": "Loading", "text": "Packages load from disk with every artifact."}
	if len(files) > 0 {
		area["refs"] = refsTo("file", files...)
	}
	if len(nested) > 0 {
		area["items"] = []any{map[string]any{"id": "loading-errors", "text": "A missing artifact is named.", "refs": refsTo("file", nested...)}}
	}
	return map[string]any{"id": "requirements", "kind": "requirements", "items": []any{area}}
}

// The PRD phase is given the render of the document as it was read, never
// the Markdown file beside it, whether there is one or not.
func TestRun_GivesThePRDPhaseTheRenderNotTheFileBesideIt(t *testing.T) {
	for _, tc := range []struct {
		name   string
		beside map[string]string
	}{
		{"no Markdown beside the document", nil},
		{"a stale Markdown beside the document", map[string]string{".specs/prd/10-packages.md": "# STALE RENDER\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := newWorkspace(t)
			writeFiles(t, ws.Root(), tc.beside)
			a := newAuthor(t, "01", "test_feature")
			o := documentOptions(t, ws, a, prdDocument("ready", requirementsSection(nil)))
			if _, err := Run(context.Background(), o); err != nil {
				t.Fatalf("Run: %v", err)
			}
			prompt := a.prdRequests[0].prefix()
			if !strings.Contains(prompt, "Packages load from disk with every artifact.") {
				t.Errorf("the prompt lacks the render's requirements:\n%s", prompt)
			}
			if strings.Contains(prompt, "STALE RENDER") {
				t.Errorf("the prompt holds the Markdown beside the document:\n%s", prompt)
			}
		})
	}
}

// The package written from a document names the document's path as its
// source, and every PRD phase of the run is held to the document's intent.
func TestRun_WritesTheDocumentsPathAsSourceAndHoldsThePRDToItsIntent(t *testing.T) {
	ws := newWorkspace(t)
	a := newAuthor(t, "01", "test_feature")
	o := documentOptions(t, ws, a, prdDocument("ready"))
	res, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	loaded, err := afspec.LoadSpec(filepath.Join(ws.Root(), res.SpecDir))
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Source != o.Input.Origin || res.Source != o.Input.Origin {
		t.Errorf("source %q, reported %q; want the document's path %q", loaded.Source, res.Source, o.Input.Origin)
	}
	if doc := a.prdRequests[0].Document; doc == nil || doc.intent != "A library that loads and validates spec packages." {
		t.Errorf("the PRD phase is not held to the document's intent: %+v", doc)
	}
}

// Every file ref of the document that names a file of the repository is
// named to the PRD phase as a file to read first, and reported among the
// package's relevant files beside the phase's own, each once; one that names
// nothing is in neither.
func TestRun_ReportsTheDocumentsFilesAsRelevant(t *testing.T) {
	ws := newWorkspace(t)
	writeFiles(t, ws.Root(), map[string]string{"a.go": "package x\n", "b.go": "package x\n", "c.go": "package x\n"})
	a := newAuthor(t, "01", "test_feature")
	a.prd.RelevantFiles = []RelevantFile{{Path: "c.go", Why: "the phase read it"}}
	doc := prdDocument("ready", requirementsSection([]string{"a.go", "missing.go"}, "b.go", "a.go"))
	res, err := Run(context.Background(), documentOptions(t, ws, a, doc))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	var paths []string
	for _, f := range res.RelevantFiles {
		paths = append(paths, f.Path)
	}
	slices.Sort(paths)
	if !slices.Equal(paths, []string{"a.go", "b.go", "c.go"}) {
		t.Errorf("relevant files %v; want a.go, b.go and c.go, each once", paths)
	}
	prompt := a.prdRequests[0].prefix()
	for _, want := range []string{"`a.go`", "`b.go`"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the PRD prompt does not name %s:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "missing.go") {
		t.Errorf("the PRD prompt names a file that does not exist:\n%s", prompt)
	}
}

// A file ref that names nothing in the repository and a spec ref that names
// no package are left out, each named in a warning, and the run goes on to a
// valid package that does not depend on the unknown spec.
func TestRun_LeavesOutAndWarnsOfRefsThatNameNothing(t *testing.T) {
	ws := newWorkspace(t)
	a := newAuthor(t, "01", "test_feature")
	deps := map[string]any{"id": "dependencies", "kind": "dependencies", "items": []any{
		map[string]any{"id": "store", "title": "The store", "refs": refsTo("spec", "77")},
	}}
	o := documentOptions(t, ws, a, prdDocument("ready", requirementsSection([]string{"missing.go"}), deps))
	res, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if w, ok := warning(o.Run, cli.WarnRelevantFilesUnavailable); !ok || !strings.Contains(w.Message, "missing.go") {
		t.Errorf("no relevant_files_unavailable warning naming missing.go: %s", warningText(o.Run))
	}
	if w, ok := warning(o.Run, cli.WarnPRDSpecRefUnknown); !ok || !strings.Contains(w.Message, "77") {
		t.Errorf("no prd_spec_ref_unknown warning naming 77: %s", warningText(o.Run))
	}
	if !res.Validation.Valid {
		t.Errorf("the package does not validate: %+v", res.Validation.Errors)
	}
	loaded, err := afspec.LoadSpec(filepath.Join(ws.Root(), res.SpecDir))
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Tasks.Dependencies) != 0 {
		t.Errorf("dependencies %+v; want none", loaded.Tasks.Dependencies)
	}
}

// Every package a spec ref of the document names, by number or by directory,
// is a dependency of the package's tasks, once: a tasks submission that
// lacks one is turned back naming its number.
func TestRun_RequiresTheDocumentsSpecsAsDependencies(t *testing.T) {
	ws := newWorkspace(t)
	up := newAuthor(t, "01", "base")
	up.shapes = map[string]packageShape{"base": {actor: "operator"}}
	if res, err := Run(context.Background(), newOptions(ws, up)); err != nil || res.SpecDir == "" {
		t.Fatalf("the package depended on: %v", err)
	}
	a := newAuthor(t, "02", "test_feature")
	a.shapes = map[string]packageShape{"test_feature": {actor: "operator"}}
	a.retry = map[string]packageShape{"test_feature": {dependsOn: "01"}}
	deps := map[string]any{"id": "dependencies", "kind": "dependencies", "items": []any{
		map[string]any{"id": "base", "title": "The base", "refs": refsTo("spec", "01")},
		map[string]any{"id": "base-again", "title": "The base by name", "refs": refsTo("spec", "01_base")},
	}}
	res, err := Run(context.Background(), documentOptions(t, ws, a, prdDocument("ready", deps)))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(a.turnedBack) != 1 || !strings.Contains(a.turnedBack[0], "01") {
		t.Errorf("turned back %q; want the tasks without a dependency on 01 turned back once, naming it", a.turnedBack)
	}
	loaded, err := afspec.LoadSpec(filepath.Join(ws.Root(), res.SpecDir))
	if err != nil {
		t.Fatal(err)
	}
	if d := loaded.Tasks.Dependencies; len(d) != 1 || d[0].Spec != "01" {
		t.Errorf("dependencies %+v; want exactly one, on 01", d)
	}
}

// A document's profile is the package's, whichever profile the PRD phase
// submits; a document without one leaves it to the phase.
func TestRun_WritesTheDocumentsProfile(t *testing.T) {
	for _, tc := range []struct {
		name, document, submitted string
		lite                      bool
	}{
		{"a lite document, the phase naming none", "lite", "", true},
		{"a full document, the phase submitting lite", "full", afspec.ProfileLite, false},
		{"a document without a profile, the phase submitting lite", "", afspec.ProfileLite, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := newWorkspace(t)
			a := newAuthor(t, "01", "test_feature")
			a.prd.Profile = tc.submitted
			a.shapes = map[string]packageShape{"test_feature": {lite: tc.lite}}
			doc := prdDocument("ready")
			if tc.document != "" {
				doc["profile"] = tc.document
			}
			res, err := Run(context.Background(), documentOptions(t, ws, a, doc))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			loaded, err := afspec.LoadSpec(filepath.Join(ws.Root(), res.SpecDir))
			if err != nil {
				t.Fatal(err)
			}
			if loaded.IsLite() != tc.lite {
				t.Errorf("profile %q; want lite %v", loaded.Profile, tc.lite)
			}
		})
	}
}

// The block names each provisional decision by its question and its answer,
// as one the PRD phase may revisit, and none of the others; a document with
// no provisional decision has no block.
func TestProvisionalDecisionsBlock_NamesOnlyTheProvisionalDecisions(t *testing.T) {
	decision := func(id, state string) prddoc.Item {
		return prddoc.Item{ID: id, Title: "Question " + id + "?", Text: "Answer " + id + ".", State: state}
	}
	for _, tc := range []struct {
		name       string
		decisions  []prddoc.Item
		named, not []string
	}{
		{"two provisional among five", []prddoc.Item{
			decision("one", "settled"), decision("two", "provisional"), decision("three", "settled"),
			decision("four", "provisional"), decision("five", "settled"),
		}, []string{"Question two?", "Answer two.", "Question four?", "Answer four.", "revisit"},
			[]string{"Question one?", "Answer one.", "Question three?", "Answer three.", "Question five?", "Answer five."}},
		{"none provisional", []prddoc.Item{decision("one", "settled")}, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := &prddoc.Document{Sections: []prddoc.Section{
				{ID: "intent", Kind: "intent", Text: "Why."},
				{ID: "decisions", Kind: "decisions", Items: tc.decisions},
			}}
			block := provisionalDecisionsBlock(doc)
			if tc.named == nil {
				if block != "" {
					t.Errorf("a block for no provisional decision:\n%s", block)
				}
				return
			}
			for _, want := range tc.named {
				if !strings.Contains(block, want) {
					t.Errorf("the block lacks %q:\n%s", want, block)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(block, not) {
					t.Errorf("the block names %q:\n%s", not, block)
				}
			}
		})
	}
}

// The PRD phase is told the document's provisional decisions after its
// input.
func TestRun_TellsThePRDPhaseTheProvisionalDecisions(t *testing.T) {
	ws := newWorkspace(t)
	a := newAuthor(t, "01", "test_feature")
	decisions := map[string]any{"id": "decisions", "kind": "decisions", "items": []any{
		map[string]any{"id": "cache", "title": "Cache the packages?", "text": "No, read them each time.", "state": "provisional"},
	}}
	o := documentOptions(t, ws, a, prdDocument("ready", decisions))
	if _, err := Run(context.Background(), o); err != nil {
		t.Fatalf("Run: %v", err)
	}
	prompt := a.prdRequests[0].prefix()
	block := provisionalDecisionsBlock(o.Input.Document)
	if block == "" || !strings.Contains(prompt, block) || strings.Index(prompt, block) < strings.Index(prompt, "--- END INPUT ---") {
		t.Errorf("the prompt does not name the provisional decisions after the input:\n%s", prompt)
	}
}
