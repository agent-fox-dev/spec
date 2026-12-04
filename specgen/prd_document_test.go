package specgen

import (
	"context"
	"os"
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

// A spec ref to an archived package names a package, so it is no unknown
// ref, but that package has landed and is not in the spec root, where a
// dependency must name one: the package written does not depend on it, and
// it validates.
func TestRun_DoesNotRequireAnArchivedSpecAsADependency(t *testing.T) {
	ws := newWorkspace(t)
	up := newAuthor(t, "01", "base")
	res, err := Run(context.Background(), newOptions(ws, up))
	if err != nil || res.SpecDir == "" {
		t.Fatalf("the package archived: %v", err)
	}
	archive := filepath.Join(ws.Root(), filepath.Dir(res.SpecDir), "archive")
	if err := os.MkdirAll(archive, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(ws.Root(), res.SpecDir), filepath.Join(archive, filepath.Base(res.SpecDir))); err != nil {
		t.Fatal(err)
	}
	a := newAuthor(t, "02", "test_feature")
	deps := map[string]any{"id": "dependencies", "kind": "dependencies", "items": []any{
		map[string]any{"id": "base", "title": "The base", "refs": refsTo("spec", "01")},
	}}
	o := documentOptions(t, ws, a, prdDocument("ready", deps))
	res, err = Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(a.turnedBack) != 0 {
		t.Errorf("turned back %q; want no dependency on the archived package asked for", a.turnedBack)
	}
	if w, ok := warning(o.Run, cli.WarnPRDSpecRefUnknown); ok {
		t.Errorf("prd_spec_ref_unknown for an archived package: %s", w.Message)
	}
	if !res.Validation.Valid {
		t.Errorf("the package does not validate: %+v", res.Validation.Errors)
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

// part is a part of a document's split: its text, the requirement items it
// covers and the parts it comes after.
func part(id string, covers, after []string) map[string]any {
	p := map[string]any{"id": id, "text": "Part " + id + " of the work."}
	if len(covers) > 0 {
		p["covers"] = covers
	}
	if len(after) > 0 {
		p["after"] = after
	}
	return p
}

// splitSection is a split section of the parts given.
func splitSection(parts ...map[string]any) map[string]any {
	s := map[string]any{"id": "split", "kind": "split"}
	if len(parts) > 0 {
		items := make([]any, len(parts))
		for i, p := range parts {
			items[i] = p
		}
		s["items"] = items
	}
	return s
}

// chainOfThree is a split of three confirmed parts, each after the one
// before it.
func chainOfThree(first, second, third string) map[string]any {
	return splitSection(part(first, nil, nil), part(second, nil, []string{first}), part(third, nil, []string{second}))
}

// delivering is a scope of a split that delivers the parts given.
func delivering(name, reason string, parts ...string) SplitScope {
	return SplitScope{Name: name, Scope: "Delivers " + strings.Join(parts, " and ") + ".", Parts: parts, Reason: reason}
}

// partsAuthor answers the first PRD phase with split and gives every package
// an execution path of the same actor, and the dependencies in deps, by spec
// name.
func partsAuthor(t *testing.T, split []SplitScope, deps map[string]string) *scriptedAuthor {
	t.Helper()
	a := newAuthor(t, "01", split[0].Name)
	a.prd.RecommendedSplit = split
	a.shapes = map[string]packageShape{}
	for _, s := range split {
		a.shapes[s.Name] = packageShape{actor: "operator", dependsOn: deps[s.Name]}
	}
	for name, dep := range deps {
		a.shapes[name] = packageShape{actor: "operator", dependsOn: dep}
	}
	return a
}

// dependenciesOf are the specs the tasks of the package in dir depend on.
func dependenciesOf(t *testing.T, ws interface{ Root() string }, dir string) []string {
	t.Helper()
	loaded, err := afspec.LoadSpec(filepath.Join(ws.Root(), ".specs", dir))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range loaded.Tasks.Dependencies {
		out = append(out, d.Spec)
	}
	return out
}

// phasePrompt is everything the PRD phase of req is sent beyond its system
// prompt: the cached input and the task.
func phasePrompt(req prdRequest) string { return req.prefix() + req.task() }

// The parts block names every part in the document's order, as the package
// it becomes, with its text, the titles of what it covers and the parts it
// comes after, and tells the phase what it may do with them and that a
// change needs a reason; a split with a part nobody confirmed has none.
func TestPartsBlock_NamesThePartsInOrder(t *testing.T) {
	area := func(id, title string) prddoc.Item { return prddoc.Item{ID: id, Title: title, Text: title + "."} }
	piece := func(id, covers string, after ...string) prddoc.Item {
		return prddoc.Item{ID: id, Text: "The text of " + id + ".", Covers: []string{covers}, After: after}
	}
	doc := &prddoc.Document{Sections: []prddoc.Section{
		{ID: "intent", Kind: "intent", Text: "Why."},
		{ID: "requirements", Kind: "requirements", Items: []prddoc.Item{
			area("reads", "Reading issues"), area("writes", "Writing comments"),
			area("webhooks", "Receiving webhooks"), area("upstream", "Choosing upstream targets"),
		}},
		{ID: "split", Kind: "split", Items: []prddoc.Item{
			piece("forge-client-reads", "reads"), piece("forge-writes", "writes", "forge-client-reads"),
			piece("forge-webhook-ingress", "webhooks"), piece("forge-upstream-targets", "upstream"),
		}},
	}}
	block := partsBlock(doc)
	names := []string{"forge_client_reads", "forge_writes", "forge_webhook_ingress", "forge_upstream_targets"}
	titles := []string{"Reading issues", "Writing comments", "Receiving webhooks", "Choosing upstream targets"}
	at := -1
	for i, name := range names {
		next := strings.Index(block, "`"+name+"`")
		if next <= at {
			t.Fatalf("%s is not named after the part before it:\n%s", name, block)
		}
		at = next
		end := len(block)
		if i+1 < len(names) {
			end = strings.Index(block, "`"+names[i+1]+"`")
		}
		if end < at {
			t.Fatalf("%s is not named after %s:\n%s", names[i+1], name, block)
		}
		entry := block[at:end]
		id := strings.ReplaceAll(name, "_", "-")
		for _, want := range []string{"The text of " + id + ".", titles[i]} {
			if !strings.Contains(entry, want) {
				t.Errorf("the entry of %s lacks %q:\n%s", name, want, entry)
			}
		}
		if name == "forge_writes" && (!strings.Contains(entry, "after") || !strings.Contains(entry, "forge_client_reads")) {
			t.Errorf("forge_writes is not said to come after forge_client_reads:\n%s", entry)
		}
	}
	for _, want := range []string{"keep", "merge", "divide", "reorder", "every part", "reason"} {
		if !strings.Contains(block, want) {
			t.Errorf("the block does not say %q:\n%s", want, block)
		}
	}

	doc.Sections[2].Items[3].Suggested = true
	if block := partsBlock(doc); block != "" {
		t.Errorf("a block for a split with a suggested part:\n%s", block)
	}
}

// A split that keeps every part names each package after its part, whatever
// the phase called its scope, reports every part kept by that one scope,
// and makes each package depend on the packages of the parts it comes
// after: a tasks submission without that dependency is turned back.
func TestRun_NamesAKeptPartsPackageAfterItAndDependsOnWhatItComesAfter(t *testing.T) {
	ws := newWorkspace(t)
	a := partsAuthor(t, []SplitScope{
		delivering("first_scope", "", "a-b"), delivering("second_scope", "", "c-d"), delivering("third_scope", "", "e-f"),
	}, map[string]string{"e_f": "02"})
	a.shapes["a_b"], a.shapes["c_d"] = packageShape{actor: "operator"}, packageShape{actor: "operator"}
	a.retry = map[string]packageShape{"c_d": {actor: "operator", dependsOn: "01"}}
	res, err := Run(context.Background(), documentOptions(t, ws, a, prdDocument("ready", chainOfThree("a-b", "c-d", "e-f"))))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if dirs := specDirs(t, ws); dirs != "01_a_b,02_c_d,03_e_f,prd" {
		t.Fatalf("the spec root holds %s", dirs)
	}
	want := []PartReport{
		{Part: "a-b", Outcome: PartKept, Scopes: []string{"a_b"}},
		{Part: "c-d", Outcome: PartKept, Scopes: []string{"c_d"}},
		{Part: "e-f", Outcome: PartKept, Scopes: []string{"e_f"}},
	}
	if !slices.EqualFunc(res.Parts, want, samePart) {
		t.Errorf("parts %+v; want %+v", res.Parts, want)
	}
	if d := dependenciesOf(t, ws, "02_c_d"); !slices.Contains(d, "01") {
		t.Errorf("02_c_d depends on %v; want 01", d)
	}
	if d := dependenciesOf(t, ws, "03_e_f"); !slices.Contains(d, "02") {
		t.Errorf("03_e_f depends on %v; want 02", d)
	}
	if len(a.turnedBack) != 1 || !strings.Contains(a.turnedBack[0], "01") {
		t.Errorf("turned back %q; want the tasks of c_d without a dependency on 01 turned back once, naming it", a.turnedBack)
	}
}

// samePart reports whether two part reports say the same.
func samePart(a, b PartReport) bool {
	return a.Part == b.Part && a.Outcome == b.Outcome && slices.Equal(a.Scopes, b.Scopes) && a.Reason == b.Reason
}

// A part the phase merges with another, divides over several scopes or
// moves out of the document's order is reported changed, with the scopes
// that deliver it and the phase's reason; every other part is kept, and
// every part of the document has one entry, in its order.
func TestRun_ReportsWhatBecameOfEachPart(t *testing.T) {
	const why = "the code shows a better cut"
	kept := func(id string) PartReport {
		return PartReport{Part: id, Outcome: PartKept, Scopes: []string{strings.ReplaceAll(id, "-", "_")}}
	}
	changed := func(id string, scopes ...string) PartReport {
		return PartReport{Part: id, Outcome: PartChanged, Scopes: scopes, Reason: why}
	}
	for _, tc := range []struct {
		name  string
		split []SplitScope
		deps  map[string]string
		want  []PartReport
	}{
		{"a-b and c-d merged", []SplitScope{delivering("a_b", why, "a-b", "c-d"), delivering("e_f", "", "e-f")},
			map[string]string{"e_f": "01"}, []PartReport{changed("a-b", "a_b"), changed("c-d", "a_b"), kept("e-f")}},
		{"e-f divided", []SplitScope{delivering("a_b", "", "a-b"), delivering("c_d", "", "c-d"),
			delivering("e_f_reads", why, "e-f"), delivering("e_f_writes", why, "e-f")},
			map[string]string{"c_d": "01"}, []PartReport{kept("a-b"), kept("c-d"), changed("e-f", "e_f_reads", "e_f_writes")}},
		{"e-f put first", []SplitScope{delivering("e_f", why, "e-f"), delivering("a_b", "", "a-b"), delivering("c_d", "", "c-d")},
			map[string]string{"c_d": "02"}, []PartReport{kept("a-b"), kept("c-d"), changed("e-f", "e_f")}},
		{"every part kept", []SplitScope{delivering("a_b", "", "a-b"), delivering("c_d", "", "c-d"), delivering("e_f", "", "e-f")},
			map[string]string{"c_d": "01", "e_f": "02"}, []PartReport{kept("a-b"), kept("c-d"), kept("e-f")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := newWorkspace(t)
			a := partsAuthor(t, tc.split, tc.deps)
			res, err := Run(context.Background(), documentOptions(t, ws, a, prdDocument("ready", chainOfThree("a-b", "c-d", "e-f"))))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(res.Parts) != 3 || !slices.EqualFunc(res.Parts, tc.want, samePart) {
				t.Errorf("parts %+v; want %+v", res.Parts, tc.want)
			}
		})
	}
}

// A document without a split, with an empty one, or with a part nobody
// confirmed is split from its prose as a Markdown PRD is: the phase is shown
// no parts, the result reports none, and only a suggested part is warned of.
func TestRun_SplitsFromProseWithoutConfirmedParts(t *testing.T) {
	for _, tc := range []struct {
		name      string
		sections  []any
		suggested bool
	}{
		{"no split section", nil, false},
		{"an empty split section", []any{splitSection()}, false},
		{"a suggested part among three", []any{func() map[string]any {
			s := chainOfThree("a-b", "c-d", "e-f")
			s["items"].([]any)[1].(map[string]any)["suggested"] = true
			return s
		}()}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := newWorkspace(t)
			a := newAuthor(t, "01", "widget_core")
			a.prd.RecommendedSplit = []SplitScope{{Name: "widget_core", Scope: "The model."}, {Name: "widget_store", Scope: "The store."}}
			o := documentOptions(t, ws, a, prdDocument("ready", tc.sections...))
			res, err := Run(context.Background(), o)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if dirs := specDirs(t, ws); dirs != "01_widget_core,02_widget_store,prd" {
				t.Errorf("the spec root holds %s", dirs)
			}
			if len(res.Parts) != 0 {
				t.Errorf("parts %+v; want none", res.Parts)
			}
			if _, warned := warning(o.Run, cli.WarnPRDSplitSuggested); warned != tc.suggested {
				t.Errorf("prd_split_suggested warned %v, want %v: %s", warned, tc.suggested, warningText(o.Run))
			}
			if p := phasePrompt(a.prdRequests[0]); strings.Contains(p, partsHeading) || strings.Contains(a.prdRequests[0].task(), "c_d") {
				t.Errorf("the PRD phase was shown parts:\n%s", p)
			}
		})
	}
}

// A split whose parts are all confirmed and do not cover every requirement
// area is shown all the same, with a warning naming what the checklist's
// line is about.
func TestRun_ShowsAnIncompleteSplitAndWarns(t *testing.T) {
	ws := newWorkspace(t)
	areas := map[string]any{"id": "requirements", "kind": "requirements", "items": []any{
		map[string]any{"id": "area-one", "title": "Area one"}, map[string]any{"id": "area-two", "title": "Area two"},
		map[string]any{"id": "area-three", "title": "Area three"}, map[string]any{"id": "area-four", "title": "Area four"},
	}}
	split := splitSection(part("p-one", []string{"area-one", "area-two"}, nil), part("p-two", []string{"area-three"}, []string{"p-one"}))
	a := partsAuthor(t, []SplitScope{delivering("p_one", "", "p-one"), delivering("p_two", "", "p-two")}, map[string]string{"p_two": "01"})
	o := documentOptions(t, ws, a, prdDocument("ready", areas, split))
	res, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if w, ok := warning(o.Run, cli.WarnPRDSplitIncomplete); !ok || !strings.Contains(w.Message, "area-four") {
		t.Errorf("no prd_split_incomplete warning naming area-four: %s", warningText(o.Run))
	}
	if block := partsBlock(o.Input.Document); block == "" || !strings.Contains(phasePrompt(a.prdRequests[0]), block) {
		t.Errorf("the PRD phase was not shown the parts:\n%s", phasePrompt(a.prdRequests[0]))
	}
	if len(res.Parts) != 2 {
		t.Errorf("parts %+v; want two", res.Parts)
	}
}

// A split of a document that stopped early resumes from its plan on the next
// run on the same document, edited or not, and reports the parts as the
// first run decided them; an edited document is reported stale.
func TestRun_AStoppedDocumentSplitResumesWithItsParts(t *testing.T) {
	for _, tc := range []struct {
		name   string
		edit   func(doc map[string]any)
		edited bool
	}{
		{"the same document", func(map[string]any) {}, false},
		{"an edited document", func(doc map[string]any) { doc["title"] = "Load, validate and adopt spec packages" }, true},
		{"an edit the render leaves out", func(doc map[string]any) { doc["x-owner"] = "the widget team" }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := newWorkspace(t)
			split := []SplitScope{delivering("widget_core", "", "widget-core"),
				delivering("widget_github", "", "widget-github"), delivering("widget_adopt", "", "widget-adopt")}
			deps := map[string]string{"widget_github": "01", "widget_adopt": "02"}
			doc := prdDocument("ready", chainOfThree("widget-core", "widget-github", "widget-adopt"))
			first := partsAuthor(t, split, deps)
			stopAtScope(t, ws, documentOptions(t, ws, first, doc), first, "widget_github")

			tc.edit(doc)
			b := partsAuthor(t, split, deps)
			o := documentOptions(t, ws, b, doc)
			res, err := Run(context.Background(), o)
			if err != nil {
				t.Fatalf("resume: %v", err)
			}
			if len(b.prdRequests) != 2 || b.prdRequests[0].Split == nil || b.prdRequests[0].Split.Index != 1 {
				t.Fatalf("the resumed run should start at the second scope; %d PRD phases", len(b.prdRequests))
			}
			if dirs := specDirs(t, ws); dirs != "01_widget_core,02_widget_github,03_widget_adopt,prd" {
				t.Fatalf("the spec root holds %s", dirs)
			}
			want := []PartReport{
				{Part: "widget-core", Outcome: PartKept, Scopes: []string{"widget_core"}},
				{Part: "widget-github", Outcome: PartKept, Scopes: []string{"widget_github"}},
				{Part: "widget-adopt", Outcome: PartKept, Scopes: []string{"widget_adopt"}},
			}
			if !slices.EqualFunc(res.Parts, want, samePart) {
				t.Errorf("parts %+v; want %+v", res.Parts, want)
			}
			if _, stale := warning(o.Run, cli.WarnSplitPlanStale); stale != tc.edited {
				t.Errorf("split_plan_stale warned %v, want %v: %s", stale, tc.edited, warningText(o.Run))
			}
		})
	}
}

// Only the PRD phase of the whole input is shown the parts and held to them:
// a later scope's phase writes one scope of a split already decided, and
// recommends none.
func TestPRDRequest_HoldsOnlyTheFirstPhaseToTheParts(t *testing.T) {
	ws := prdWorkspace(t)
	doc := &documentInput{intent: "Count widgets once per request.", parts: threeParts()}
	for _, tc := range []struct {
		name     string
		split    *splitContext
		accepted bool
	}{
		{"the PRD phase of the input", nil, false},
		{"the PRD phase of a later scope", scopeTwoOfThree(), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := prdRequest{Root: ws.Root(), Document: doc, Split: tc.split}
			var sink prdSink
			res := req.submitTool(&sink, ws).Execute(context.Background(), mustJSON(t, validPRDArgs()))
			if accepted := res.OK && res.Terminate; accepted != tc.accepted {
				t.Errorf("a PRD without a split accepted %v, want %v: %s %s", accepted, tc.accepted, res.Error, res.Detail)
			}
			if shown := strings.Contains(req.task(), partsHeading); shown == tc.accepted {
				t.Errorf("parts shown %v, want %v:\n%s", shown, !tc.accepted, req.task())
			}
		})
	}
}
