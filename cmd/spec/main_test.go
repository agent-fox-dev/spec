package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agent-fox-dev/agentkit-go/core"
	"github.com/agent-fox-dev/agentkit-go/provider/faux"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/agentrun/indextest"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/prddoc"
	"github.com/agent-fox-dev/spec/specgen"
)

const idea = "a library that does a thing"

// -h, --help and a bare invocation print spec's help to stderr: the sentence
// naming the sibling commands between the title and Usage:, and the promise
// that --dry-run writes no files. Only the bare invocation is a usage error,
// with an envelope on stdout.
func TestHelp_NamesTheSiblingsAndSaysADryRunWritesNoFiles(t *testing.T) {
	for _, tc := range []struct {
		name string
		argv []string
		code int
	}{
		{"-h", []string{"-h"}, cli.ExitOK},
		{"--help", []string{"--help"}, cli.ExitOK},
		{"bare invocation", nil, cli.ExitUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleanEnv(t)
			var stdout, stderr bytes.Buffer
			code := newApp().Main(t.Context(), tc.argv, strings.NewReader(""), &stdout, &stderr)
			if code != tc.code {
				t.Fatalf("code %d, want %d; stdout %q", code, tc.code, stdout.String())
			}
			if tc.code == cli.ExitOK && stdout.Len() != 0 {
				t.Errorf("help wrote to stdout: %q", stdout.String())
			}
			if tc.code == cli.ExitUsage {
				env, err := envelope.DecodeSpec(stdout.Bytes())
				if err != nil || env.Error == nil || env.Error.Category != "usage" {
					t.Errorf("envelope %+v (%v)", env.Error, err)
				}
			}
			help := stderr.String()
			siblingLine(t, tc.name, help)
			if !strings.Contains(help, "specp reads and renders a PRD document") {
				t.Errorf("the help does not name specp:\n%s", help)
			}
			if flat := strings.Join(strings.Fields(help), " "); !strings.Contains(flat, "--dry-run changes nothing: it writes no files") {
				t.Errorf("the help does not say --dry-run writes no files:\n%s", help)
			}
		})
	}
}

// Every one of spec's flags, and the shared values the shell resolved, reach
// the options both the run and --preflight are built from.
func TestFlags_ReachTheRunsOptions(t *testing.T) {
	defaults := specgen.Options{Activate: true, MaxParallel: specgen.DefaultMaxParallel,
		Adversarial: true, AdversarialPlan: true, AdversarialRounds: 1}
	input := cli.Input{Kind: cli.KindText, Origin: "argument", Body: "an idea"}
	for _, tc := range []struct {
		name   string
		args   []string
		common cli.Common
		want   func(o *specgen.Options)
	}{
		{"defaults", nil, cli.Common{}, func(*specgen.Options) {}},
		{"--non-adversarial turns both reviews off", []string{"--non-adversarial"}, cli.Common{},
			func(o *specgen.Options) { o.Adversarial, o.AdversarialPlan = false, false }},
		{"--adversarial-rounds sets the rounds", []string{"--adversarial-rounds", "3"}, cli.Common{},
			func(o *specgen.Options) { o.AdversarialRounds = 3 }},
		{"--adversarial-rounds 1 given explicitly", []string{"--adversarial-rounds", "1"}, cli.Common{},
			func(*specgen.Options) {}},
		{"every other flag",
			[]string{"--specs-dir", "specs", "--name", "my_spec", "--architecture", "--no-activate", "--comment", "--max-parallel", "2"},
			cli.Common{},
			func(o *specgen.Options) {
				o.SpecsDir, o.Name, o.Architecture, o.Activate, o.Comment, o.MaxParallel = "specs", "my_spec", true, false, true, 2
			}},
		{"the shared flags", nil, cli.Common{DryRun: true, TotalBudgetUSD: 9, RepoMapTokens: 100},
			func(o *specgen.Options) { o.DryRun, o.TotalBudgetUSD, o.RepoMapTokens = true, 9, 100 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &specFlags{}
			fs := flag.NewFlagSet("spec", flag.ContinueOnError)
			f.register(fs)
			if err := fs.Parse(tc.args); err != nil {
				t.Fatal(err)
			}
			common := tc.common
			got := f.specOptions(cli.Deps{Common: &common, Input: input})
			want := defaults
			want.Input = input
			tc.want(&want)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("options:\n got %+v\nwant %+v", got, want)
			}
			// The flag reads back only a count that was given.
			wantRounds := ""
			if i := slices.Index(tc.args, "--adversarial-rounds"); i >= 0 {
				wantRounds = tc.args[i+1]
			}
			if got := fs.Lookup("adversarial-rounds").Value.String(); got != wantRounds {
				t.Errorf("--adversarial-rounds reads back as %q, want %q", got, wantRounds)
			}
		})
	}
}

// refusalHarness runs spec with a forge API that counts every request and a
// scripted model that records every call, so a test can say that nothing was
// fetched and no model was called.
type refusalHarness struct {
	t       *testing.T
	fetches atomic.Int32
	model   *faux.Provider
	dir     string
}

func newRefusalHarness(t *testing.T) *refusalHarness {
	t.Helper()
	cleanEnv(t)
	withIndex(t, nil)
	h := &refusalHarness{t: t, model: faux.New(), dir: t.TempDir()}
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		h.fetches.Add(1)
		http.Error(w, "the input must not be fetched", http.StatusTeapot)
	}))
	t.Cleanup(forge.Close)
	t.Setenv("GITHUB_API_URL", forge.URL)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	t.Cleanup(cli.SetProvider(h.model))
	return h
}

// A flag value that cannot hold is a usage error, with or without --preflight,
// before anything is fetched, any model called or any file written. The
// message must name the reason, so a refusal for another one (an undefined
// flag, say) does not pass for it.
func TestUsageErrors_AreRefusedBeforeAnythingRuns(t *testing.T) {
	const issue = "https://github.com/a/b/issues/1"
	for _, tc := range []struct {
		name    string
		args    []string
		input   string
		because string
	}{
		{"--max-parallel below one", []string{"--max-parallel", "0"}, issue, "--max-parallel must be at least 1"},
		{"--name that is not a spec name", []string{"--name", "Not-A-Name"}, issue, "must match"},
		{"--adversarial-rounds with --non-adversarial", []string{"--non-adversarial", "--adversarial-rounds", "2"}, issue, "--adversarial-rounds 2 was given with --non-adversarial"},
		{"--adversarial-rounds 0", []string{"--adversarial-rounds", "0"}, issue, "1 to 5"},
		{"--adversarial-rounds 6", []string{"--adversarial-rounds", "6"}, issue, "1 to 5"},
		{"--adversarial-rounds -1", []string{"--adversarial-rounds", "-1"}, issue, "1 to 5"},
		{"--adversarial-rounds abc", []string{"--adversarial-rounds", "abc"}, issue, "invalid value"},
		{"--adversarial-rounds 1.5", []string{"--adversarial-rounds", "1.5"}, issue, "invalid value"},
		{"--comment on an input that is no issue", []string{"--comment"}, idea, "--comment posts the PRD back"},
	} {
		for _, preflight := range []bool{false, true} {
			name := tc.name
			args := tc.args
			if preflight {
				name += " with --preflight"
				args = append([]string{"--preflight"}, args...)
			}
			t.Run(name, func(t *testing.T) {
				h := newRefusalHarness(t)
				argv := append(append([]string{"--dir", h.dir}, args...), tc.input)
				code, env := runSpecRaw(t, argv...)
				errInfo, _ := env["error"].(map[string]any)
				if code != cli.ExitUsage || errInfo["category"] != "usage" {
					t.Errorf("code %d, error %v", code, env["error"])
				}
				if msg, _ := errInfo["message"].(string); !strings.Contains(msg, tc.because) {
					t.Errorf("message %q does not say %q", msg, tc.because)
				}
				if n := h.fetches.Load(); n != 0 {
					t.Errorf("the input was fetched %d times", n)
				}
				if n := len(h.model.Requests()); n != 0 {
					t.Errorf("the model was called %d times", n)
				}
				if _, ok := env["usage"]; ok {
					t.Errorf("usage recorded phases: %v", env["usage"])
				}
				if _, err := os.Stat(filepath.Join(h.dir, ".specs")); err == nil {
					t.Error("a spec root was written")
				}
			})
		}
	}
}

// A file read as a PRD document that is not JSON, or does not follow
// prd.v1.json, is refused at the input before any model call, with or
// without --preflight: exit 1, a message naming the file and what is wrong,
// and nothing written under the spec root.
func TestSpec_RefusesADocumentThatDoesNotLoad(t *testing.T) {
	for _, tc := range []struct {
		name, file, content string
		args                []string
		mention             string
	}{
		{"not JSON", "10-name.prd.json", "{", nil, "not JSON"},
		{"a section of an unknown kind", "10-name.prd.json",
			`{"schema_version": 1, "title": "T", "sections": [{"id": "risks", "kind": "risks"}]}`, nil, `"/sections/0/kind"`},
		{"Markdown forced as a document", "10-name.md", "# Title\n\n## Intent\n\nWhy.\n", []string{"--input-kind", "prd"}, "not JSON"},
	} {
		for _, preflight := range []bool{false, true} {
			name := tc.name
			args := tc.args
			if preflight {
				name += " with --preflight"
				args = append([]string{"--preflight"}, args...)
			}
			t.Run(name, func(t *testing.T) {
				h := newRefusalHarness(t)
				root := filepath.Join(h.dir, ".specs")
				path := writeDocument(t, filepath.Join(root, "prd"), tc.file, tc.content)
				before := treeOf(t, root)
				code, env := runSpecRaw(t, append(append([]string{"--dir", h.dir}, args...), path)...)
				errInfo, _ := env["error"].(map[string]any)
				if code != cli.ExitFailed || errInfo["stage"] != "input" || errInfo["category"] != "input" {
					t.Fatalf("code %d, error %v", code, env["error"])
				}
				if msg, _ := errInfo["message"].(string); !strings.Contains(msg, path) || !strings.Contains(msg, tc.mention) {
					t.Errorf("message %q does not name %s and %q", msg, path, tc.mention)
				}
				if n := len(h.model.Requests()); n != 0 {
					t.Errorf("the model was called %d times", n)
				}
				if after := treeOf(t, root); !slices.Equal(after, before) {
					t.Errorf("the spec root changed: %v -> %v", before, after)
				}
			})
		}
	}
}

// A document that loads and fails one of its must lines is refused at the
// input before any model call, with or without --preflight: exit 1, a
// message listing each failing line with what it is about and the specp
// call that shows the checklist, and nothing written under the spec root.
func TestSpec_RefusesADocumentThatIsNotReady(t *testing.T) {
	intent := map[string]any{"id": "intent", "kind": "intent", "text": "Why the work is worth doing."}
	doc := func(sections ...any) map[string]any {
		return map[string]any{"schema_version": 1, "title": "Keep a PRD as a document", "status": "ready", "sections": sections}
	}
	decisions := func(ids ...string) map[string]any {
		var items []any
		for _, id := range ids {
			items = append(items, map[string]any{"id": id, "title": "What of " + id + "?", "state": "open"})
		}
		return map[string]any{"id": "decisions", "kind": "decisions", "items": items}
	}
	goals := func(items ...any) map[string]any {
		return map[string]any{"id": "goals", "kind": "goals", "items": items}
	}
	for _, tc := range []struct {
		name string
		doc  map[string]any
		want []string
	}{
		{"no intent section", doc(goals(map[string]any{"id": "fast", "text": "Be fast."})), []string{"intent"}},
		{"two open decisions", doc(intent, decisions("deadline", "event-outcomes")),
			[]string{"no_open_decisions: deadline, event-outcomes"}},
		{"a ref to a missing item", doc(intent, goals(map[string]any{"id": "fast", "text": "Be fast.",
			"refs": []any{map[string]any{"to": "item", "target": "gone"}}})), []string{"ids_resolve: gone"}},
		{"an open decision and a duplicate id", doc(intent, decisions("deadline"),
			goals(map[string]any{"id": "fast", "text": "Be fast."}, map[string]any{"id": "fast", "text": "Be quick."})),
			[]string{"no_open_decisions: deadline", "ids_resolve: fast"}},
	} {
		for _, preflight := range []bool{false, true} {
			name := tc.name
			var args []string
			if preflight {
				name += " with --preflight"
				args = []string{"--preflight"}
			}
			t.Run(name, func(t *testing.T) {
				h := newRefusalHarness(t)
				root := filepath.Join(h.dir, ".specs")
				path := writeDocument(t, filepath.Join(root, "prd"), "10-name.prd.json", tc.doc)
				if _, err := prddoc.Load(path); err != nil {
					t.Fatalf("the document does not load: %v", err)
				}
				before := treeOf(t, root)
				code, env := runSpecRaw(t, append(append([]string{"--dir", h.dir}, args...), path)...)
				errInfo, _ := env["error"].(map[string]any)
				if code != cli.ExitFailed || errInfo["stage"] != "input" || errInfo["category"] != "input" {
					t.Fatalf("code %d, error %v", code, env["error"])
				}
				msg, _ := errInfo["message"].(string)
				for _, want := range append(tc.want, "specp "+path+" --check") {
					if !strings.Contains(msg, want) {
						t.Errorf("message %q does not hold %q", msg, want)
					}
				}
				if n := len(h.model.Requests()); n != 0 {
					t.Errorf("the model was called %d times", n)
				}
				if after := treeOf(t, root); !slices.Equal(after, before) {
					t.Errorf("the spec root changed: %v -> %v", before, after)
				}
			})
		}
	}
}

// --preflight through the real shell: exit 0, stage preflight, the checklist
// and the estimate of three phases in the default view, no usage, and nothing
// written: no spec root, no side effect, no artifact but the envelope's own
// report and events files.
func TestPreflight_ReportsTheChecklistAndWritesNothing(t *testing.T) {
	cleanEnv(t)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	dir := goRepo(t)

	code, env := runSpecRaw(t, "--preflight", "--dir", dir, idea)
	if code != cli.ExitOK {
		t.Fatalf("code = %d: %v", code, env)
	}
	res, _ := env["result"].(map[string]any)
	if res["stage"] != envelope.StagePreflight {
		t.Errorf("stage = %v", res["stage"])
	}
	if list, ok := res["preflight"].([]any); !ok || len(list) == 0 {
		t.Errorf("the default view dropped result.preflight: %v", res)
	}
	// The three generating phases, and a round of each review by default.
	if est, ok := res["estimate"].(map[string]any); !ok || est["phases"] != float64(3+2+2) {
		t.Errorf("estimate = %v", res["estimate"])
	}
	if _, ok := env["usage"]; ok {
		t.Error("no phase ran, so the envelope must carry no usage")
	}
	if list, _ := env["side_effects"].([]any); len(list) != 0 {
		t.Errorf("side_effects = %v, want none", list)
	}
	arts, _ := env["artifacts"].([]any)
	for _, a := range arts {
		if kind := a.(map[string]any)["kind"]; kind != "report_file" && kind != "events_file" {
			t.Errorf("artifact %v, want only report_file or events_file", a)
		}
	}
	if v, ok := env["untrusted_fields"].([]any); ok && len(v) != 0 {
		t.Errorf("untrusted_fields = %v, want none", v)
	}
	if _, err := os.Stat(filepath.Join(dir, ".specs")); err == nil {
		t.Error("--preflight created a spec root")
	}
}

// An input that does not split is one phase, so --total-budget lowers its
// ceiling like --budget, below spec's own default of $5. --preflight reports
// the per-phase ceiling the Runner resolved, so the fold is observed where it
// takes effect.
func TestTotalBudget_LowersTheOnePhasesCeiling(t *testing.T) {
	cleanEnv(t)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	dir := goRepo(t)
	for _, tc := range []struct {
		name string
		args []string
		want float64
	}{
		{"--budget above --total-budget", []string{"--budget", "10", "--total-budget", "4"}, 4},
		{"--total-budget above --budget", []string{"--budget", "4", "--total-budget", "10"}, 4},
		{"--total-budget alone, below the default", []string{"--total-budget", "1"}, 1},
		{"neither given: the default stands", nil, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			argv := append(append([]string{"--preflight", "--dir", dir}, tc.args...), idea)
			code, env, stderr := runSpec(t, argv...)
			if code != cli.ExitOK || env.Result == nil || env.Result.Estimate == nil {
				t.Fatalf("code = %d: %+v\n%s", code, env.Error, stderr)
			}
			if got := env.Result.Estimate.MaxBudgetPerPhaseUSD; got != tc.want {
				t.Errorf("estimate.max_budget_per_phase_usd = %v, want %v", got, tc.want)
			}
		})
	}
}

// For every failure before the first model call, adding --preflight changes
// neither the error nor the exit code, and a refused --preflight reports no
// checklist or estimate: both are built from the same options and mapped onto
// the envelope the same way.
func TestPreflight_FailsAsTheRunDoesBeforeTheFirstModelCall(t *testing.T) {
	// ambiguousPlans leaves two unfinished splits that both match the input,
	// which the run refuses at its preflight stage.
	ambiguousPlans := func(t *testing.T, dir string) {
		sum := sha256.Sum256([]byte(idea))
		root := filepath.Join(dir, ".specs")
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"one", "two"} {
			plan := map[string]any{
				"input":      map[string]any{"kind": "text", "origin": "argument", "sha256": hex.EncodeToString(sum[:])},
				"created_at": "2025-01-01T00:00:00Z",
				"updated_at": "2025-01-01T00:00:00Z",
				"scopes":     []map[string]any{{"name": name, "scope": "s"}, {"name": name + "_b", "scope": "t"}},
			}
			raw, _ := json.Marshal(plan)
			if err := os.WriteFile(filepath.Join(root, name+".split.json"), raw, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	for _, tc := range []struct {
		name  string
		key   string
		setup func(*testing.T, string)
		argv  []string
	}{
		{"unresolvable model", "test-key", nil, []string{"--model", "no-such-tier/at-all", idea}},
		{"missing model credential", "", nil, []string{idea}},
		{"ambiguous split plan", "test-key", ambiguousPlans, []string{idea}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleanEnv(t)
			t.Setenv("ANTHROPIC_API_KEY", tc.key)
			dir := goRepo(t)
			if tc.setup != nil {
				tc.setup(t, dir)
			}
			base := append([]string{"--dir", dir}, tc.argv...)

			codeA, envA := runSpecRaw(t, base...)
			codeB, envB := runSpecRaw(t, append([]string{"--preflight"}, base...)...)
			if codeA == cli.ExitOK {
				t.Fatalf("the scenario does not fail: %v", envA)
			}
			if codeA != codeB {
				t.Errorf("exit code %d without --preflight, %d with", codeA, codeB)
			}
			a, _ := json.Marshal(envA["error"])
			b, _ := json.Marshal(envB["error"])
			if len(a) == 0 || string(a) == "null" {
				t.Fatalf("no error object: %v", envA)
			}
			if !bytes.Equal(a, b) {
				t.Errorf("error objects differ:\n%s\n%s", a, b)
			}
			if envA["status"] != envB["status"] {
				t.Errorf("status = %v vs %v", envA["status"], envB["status"])
			}
			if res, ok := envB["result"].(map[string]any); ok {
				for _, k := range []string{"preflight", "estimate"} {
					if _, has := res[k]; has {
						t.Errorf("a refused --preflight run carries %q: %v", k, res)
					}
				}
			}
		})
	}
}

// The run's code-search index is closed exactly once, whether the run
// succeeds (here, --preflight) or fails (here, at the PRD phase, which the
// unscripted model ends without a result), and never invalidated: spec does
// not change the tree it searches.
func TestTheRunsIndexIsClosedOnceAndNeverInvalidated(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"success", []string{"--preflight"}, cli.ExitOK},
		{"failure", nil, cli.ExitFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cleanEnv(t)
			t.Cleanup(cli.SetProvider(faux.New()))
			idx := &indextest.Index{}
			withIndex(t, idx)
			argv := append(append([]string{"--dir", goRepo(t)}, tc.args...), idea)
			code, env := runSpecRaw(t, argv...)
			if code != tc.code {
				t.Fatalf("code = %d, want %d\n%v", code, tc.code, env)
			}
			if n := idx.CloseCalls(); n != 1 {
				t.Errorf("Close was called %d times, want 1", n)
			}
			if n := idx.InvalidateCalls(); n != 0 {
				t.Errorf("Invalidate was called %d times, want 0", n)
			}
		})
	}
}

// The whole command against a scripted model: the real shell, the real
// pipeline, the real agent loop and submit handlers. The model writes the
// PRD, reads one file, then submits the two artifacts; spec writes,
// validates and activates the package and reports it.
func TestSpec_WritesAValidPackageFromAnIdea(t *testing.T) {
	cleanEnv(t)
	withIndex(t, nil)
	body, artifacts := fixture(t)
	turns := []faux.Turn{
		submit("p1", "list_files", map[string]any{}),
		submit("p2", "submit_prd", map[string]any{
			"spec_name": "test_feature", "title": "Test Feature", "body": body,
			"open_questions": []map[string]string{{"question": "Which store?", "decision": "The file store.", "why_unsure": "Not stated."}},
		}),
	}
	turns = append(turns, generation(t, artifacts)...)
	model := faux.New(turns...)
	t.Cleanup(cli.SetProvider(model))

	dir := goRepo(t)
	code, env, stderr := runSpec(t, "--dir", dir, "--repo-map-tokens", "0", "--detail", "full", "--non-adversarial",
		"--phase-model", "tasks=claude-haiku-4-5:low", "build the test feature")
	if code != cli.ExitOK || !env.OK || env.Result == nil {
		t.Fatalf("code = %d: %+v\n%s", code, env.Error, stderr)
	}
	r := env.Result
	if r.SpecID != "01" || r.SpecDir != filepath.Join(".specs", "01_test_feature") || r.Status != "active" || !r.Validation.Valid {
		t.Errorf("result = %+v", r)
	}
	if strings.Join(r.Artifacts, ",") != "prd.md,requirements.json,tasks.json,progress.json,spec.md" {
		t.Errorf("artifacts = %v", r.Artifacts)
	}
	if r.Requirements == 0 || r.Criteria == 0 || r.ExecutionPaths == 0 || r.Tasks == 0 || len(r.OpenQuestions) != 1 {
		t.Errorf("counts = %+v", r)
	}
	if len(env.Artifacts) != 1 || env.Artifacts[0].Kind != envelope.ArtifactSpecPackage || !env.Artifacts[0].Valid {
		t.Errorf("envelope artifacts = %+v", env.Artifacts)
	}
	if len(env.Next) != 1 || env.Next[0].Tool != "impl" || env.Next[0].Input != r.SpecDir {
		t.Errorf("next = %+v", env.Next)
	}
	if got := strings.Join(phaseNames(env), ","); got != "prd,generate:requirements,generate:tasks" {
		t.Errorf("phases = %v", got)
	}
	// STANDARD runs the PRD and the requirements at high effort and the tasks
	// at medium; --phase-model moved the tasks to another model.
	var models []string
	for _, p := range env.Usage.Phases {
		models = append(models, p.Model+"/"+p.Effort)
	}
	if got := strings.Join(models, ","); got != "claude-sonnet-5-5/high,claude-sonnet-5-5/high,claude-haiku-4-5/low" {
		t.Errorf("phase models = %s", got)
	}
	if env.Usage.Turns != len(turns) {
		t.Errorf("turns = %d, want %d", env.Usage.Turns, len(turns))
	}

	// The package on disk is the one reported, and it validates.
	spec, err := afspec.LoadSpec(filepath.Join(dir, r.SpecDir))
	if err != nil {
		t.Fatal(err)
	}
	if v := spec.Validate(); !v.Valid || spec.Status != "active" {
		t.Errorf("on disk: status %s, valid %v: %+v", spec.Status, v.Valid, v.Errors)
	}
	if !strings.Contains(spec.PRDBody, "## Intent") {
		t.Error("the PRD body was not written")
	}

	// Each phase was its own conversation: every generation phase started
	// from one user message, not the PRD phase's transcript.
	for i, req := range model.Requests() {
		if i == 0 || i == 2 {
			if n := len(req.Messages); n != 1 {
				t.Errorf("request %d starts a phase with %d messages, want 1", i, n)
			}
		}
	}
}

// A ready PRD document through the whole command: the render is the PRD
// phase's input, the package written from it keeps the document's intent and
// names the document as its source, the document's file is relevant, and the
// document itself is left as it was. The same document with a decision
// reopened is refused before the model is called.
func TestSpec_WritesAPackageFromAReadyDocument(t *testing.T) {
	cleanEnv(t)
	withIndex(t, nil)
	body, artifacts := fixture(t)
	intent := intentOf(t, body)
	turns := []faux.Turn{submit("p1", "submit_prd", map[string]any{
		"spec_name": "test_feature", "title": "Test Feature", "body": body,
	})}
	model := faux.New(append(turns, generation(t, artifacts)...)...)
	restore := cli.SetProvider(model)
	t.Cleanup(restore)

	dir := goRepo(t)
	t.Chdir(dir)
	if err := os.WriteFile("widget.go", []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{"schema_version": 1, "title": "Test Feature", "status": "ready", "sections": []any{
		map[string]any{"id": "intent", "kind": "intent", "text": intent},
		map[string]any{"id": "goals", "kind": "goals", "items": []any{map[string]any{
			"id": "validates", "text": "The feature validates.",
			"refs": []any{map[string]any{"to": "file", "target": "widget.go"}},
		}}},
		map[string]any{"id": "decisions", "kind": "decisions", "items": []any{map[string]any{
			"id": "store", "title": "Which store?", "text": "The file store.", "state": "settled",
		}}},
	}}
	path := writeDocument(t, filepath.Join(".specs", "prd"), "10-name.prd.json", doc)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	code, env, stderr := runSpec(t, "--dir", ".", "--repo-map-tokens", "0", "--detail", "full", "--non-adversarial", path)
	if code != cli.ExitOK || !env.OK || env.Result == nil {
		t.Fatalf("code = %d: %+v\n%s", code, env.Error, stderr)
	}
	if env.Input == nil || env.Input.Kind != "prd" || env.Input.Origin != path {
		t.Errorf("input = %+v, want kind prd from %s", env.Input, path)
	}
	if !slices.ContainsFunc(env.Result.RelevantFiles, func(f envelope.RelevantFile) bool { return f.Path == "widget.go" }) {
		t.Errorf("relevant_files = %+v, want widget.go", env.Result.RelevantFiles)
	}
	spec, err := afspec.LoadSpec(env.Result.SpecDir)
	if err != nil {
		t.Fatal(err)
	}
	if v := spec.Validate(); !v.Valid {
		t.Errorf("the package does not validate: %+v", v.Errors)
	}
	if got := intentOf(t, spec.PRDBody); got != intent {
		t.Errorf("prd.md's Intent = %q, want the document's %q", got, intent)
	}
	if spec.Source != path {
		t.Errorf("source = %q, want %q", spec.Source, path)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, before) {
		t.Errorf("the document changed (%v)", err)
	}

	// One decision reopened, and a model that must not be called.
	doc["sections"].([]any)[2].(map[string]any)["items"].([]any)[0].(map[string]any)["state"] = "open"
	reopened := writeDocument(t, filepath.Join(".specs", "prd"), "11-name.prd.json", doc)
	idle := faux.New()
	t.Cleanup(cli.SetProvider(idle))
	code, raw := runSpecRaw(t, "--dir", ".", reopened)
	errInfo, _ := raw["error"].(map[string]any)
	if code != cli.ExitFailed || errInfo["stage"] != "input" {
		t.Errorf("reopened: code %d, error %v; want exit 1 at stage input", code, raw["error"])
	}
	if n := len(idle.Requests()); n != 0 {
		t.Errorf("reopened: the model was called %d times", n)
	}
}

// intentOf is the text of body's ## Intent section, as afspec reads it for
// the intent hash.
func intentOf(t *testing.T, body string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^## Intent\s*\n([\s\S]*?)(?:^## |\z)`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no ## Intent section in:\n%s", body)
	}
	return strings.TrimSpace(m[1])
}

// By default the PRD is reviewed, revised, reviewed clean, and the
// package generated from the revision, through the real command, agent loop,
// review tools and validation.
func TestAdversarial_GeneratesThePackageFromTheRevisedPRD(t *testing.T) {
	cleanEnv(t)
	withIndex(t, nil)
	body, artifacts := fixture(t)
	revised := body + "\n\nREVISED: a missing spec package is reported by name.\n"
	finding := map[string]any{"severity": "major", "rubric": "prd", "section": "Requirements", "flaw": "No error path for a missing package.",
		"evidence": "the PRD says nothing about it", "remedy": "say what happens", "reopens": ""}
	turns := []faux.Turn{
		submit("p1", "submit_prd", map[string]any{"spec_name": "test_feature", "title": "Test Feature", "body": body}),
		submit("r1", "submit_prd_review", map[string]any{"findings": []any{finding}}),
		submit("v1", "submit_prd_revision", map[string]any{"body": revised,
			"dispositions": []any{map[string]any{"id": "R1-F1", "disposition": "fixed", "reason": "", "counter_evidence": "",
				"question": "", "options": []string{}, "decision": ""}}}),
		submit("r2", "submit_prd_review", map[string]any{"findings": []any{}}),
	}
	turns = append(turns, generation(t, artifacts)...)
	// Two clean rounds of the plan's review converge within the two allowed.
	turns = append(turns, cleanReview("submit_plan_review"), cleanReview("submit_plan_review"))
	t.Cleanup(cli.SetProvider(faux.New(turns...)))

	dir := goRepo(t)
	code, env, stderr := runSpec(t, "--dir", dir, "--repo-map-tokens", "0", "--detail", "full",
		"--adversarial-rounds", "2", "build the test feature")
	if code != cli.ExitOK || env.Result == nil {
		t.Fatalf("code = %d: %+v\n%s", code, env.Error, stderr)
	}
	if got := strings.Join(phaseNames(env), ","); got !=
		"prd,prd_review,prd_revision,prd_review,generate:requirements,generate:tasks,plan_review,plan_review" {
		t.Errorf("phases = %v", got)
	}
	r := env.Result
	if r.Review == nil || r.Review.RoundsRun != 2 || r.Review.RoundsAllowed != 2 ||
		r.Review.StopReason != envelope.ReviewStopRoundsExhausted || r.Review.Rounds[0].Findings[0].ID != "R1-F1" ||
		r.Review.Rounds[0].Findings[0].Disposition != envelope.DispositionFixed {
		t.Errorf("review = %+v", r.Review)
	}
	spec, err := afspec.LoadSpec(filepath.Join(dir, r.SpecDir))
	if err != nil {
		t.Fatal(err)
	}
	if v := spec.Validate(); !v.Valid || !strings.Contains(spec.PRDBody, "REVISED: a missing spec package") {
		t.Errorf("on disk: valid %v (%+v), revised body %v", v.Valid, v.Errors, strings.Contains(spec.PRDBody, "REVISED"))
	}
	if !strings.Contains(env.Summary, "review: 2 rounds, 1 finding, 1 fixed") {
		t.Errorf("summary = %q", env.Summary)
	}
}

// A review that the real Runner stops at its --budget leaves a high warning
// naming the scope, the round, the phase and the budget, and the package is
// generated from the PRD phase's PRD, with exit 0.
func TestAdversarial_AReviewStoppedByTheBudgetKeepsThePackage(t *testing.T) {
	cleanEnv(t)
	withIndex(t, nil)
	body, artifacts := fixture(t)
	expensive := submit("r1", "list_files", map[string]any{})
	expensive.Usage = core.Usage{InputTokens: 2_000_000, OutputTokens: 10}
	turns := []faux.Turn{
		submit("p1", "submit_prd", map[string]any{"spec_name": "test_feature", "title": "Test Feature", "body": body}),
		expensive,
	}
	turns = append(turns, generation(t, artifacts)...)
	turns = append(turns, cleanReview("submit_plan_review"))
	t.Cleanup(cli.SetProvider(faux.New(turns...)))

	dir := goRepo(t)
	code, env, stderr := runSpec(t, "--dir", dir, "--repo-map-tokens", "0", "--detail", "full",
		"--budget", "1", "build the test feature")
	if code != cli.ExitOK || env.Result == nil {
		t.Fatalf("code = %d: %+v\n%s", code, env.Error, stderr)
	}
	var w *envelope.Warning
	for i := range env.Warnings {
		if env.Warnings[i].Code == envelope.WarnPRDReviewIncomplete {
			w = &env.Warnings[i]
		}
	}
	if w == nil || w.Severity != "high" {
		t.Fatalf("warnings = %+v", env.Warnings)
	}
	for _, want := range []string{"test_feature", "round 1", "prd_review", "budget"} {
		if !strings.Contains(w.Message, want) {
			t.Errorf("the warning does not name %q: %s", want, w.Message)
		}
	}
	if env.Result.Review == nil || env.Result.Review.StopReason != envelope.ReviewStopIncomplete {
		t.Errorf("review = %+v", env.Result.Review)
	}
	spec, err := afspec.LoadSpec(filepath.Join(dir, env.Result.SpecDir))
	if err != nil || strings.TrimSpace(spec.PRDBody) != strings.TrimSpace(body) || !spec.Validate().Valid {
		t.Errorf("the package is not the PRD phase's (%v)", err)
	}
}

// promptText is everything a request sent the model: its system prompt and
// the text of its messages.
func promptText(req core.Request) string {
	var b strings.Builder
	add := func(blocks []core.ContentBlock) {
		for _, block := range blocks {
			if t, ok := block.(core.TextBlock); ok {
				b.WriteString(t.Text)
			}
		}
	}
	add(req.System)
	for _, m := range req.Messages {
		if um, ok := m.(core.UserMessage); ok {
			add(um.Content)
		}
	}
	return b.String()
}

// runAgainstSteering runs spec end to end on the scripted model, in a
// repository whose spec root holds the steering file, and returns the result,
// the written prd.md and every prompt the model was sent.
func runAgainstSteering(t *testing.T, steering string) (envelope.SpecEnvelope, string, []string) {
	t.Helper()
	cleanEnv(t)
	withIndex(t, nil)
	body, artifacts := fixture(t)
	turns := append([]faux.Turn{submit("p1", "submit_prd", map[string]any{
		"spec_name": "test_feature", "title": "Test Feature", "body": body})}, generation(t, artifacts)...)
	model := faux.New(turns...)
	t.Cleanup(cli.SetProvider(model))

	dir := goRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, ".specs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".specs", "steering.md"), []byte(steering), 0o644); err != nil {
		t.Fatal(err)
	}
	code, env, stderr := runSpec(t, "--dir", dir, "--repo-map-tokens", "0", "--detail", "full", "--non-adversarial", "build the test feature")
	if code != cli.ExitOK || env.Result == nil || !env.Result.Validation.Valid {
		t.Fatalf("code %d: %+v\n%s", code, env.Error, stderr)
	}
	prd, err := os.ReadFile(filepath.Join(dir, env.Result.SpecDir, "prd.md"))
	if err != nil {
		t.Fatal(err)
	}
	var prompts []string
	for _, req := range model.Requests() {
		prompts = append(prompts, promptText(req))
	}
	return env, string(prd), prompts
}

// A run against a versioned steering records the version in the package it
// writes, names it in every prompt, and sends none of the record.
func TestSpec_RecordsTheSteeringVersionItWasGeneratedAgainst(t *testing.T) {
	const steering = "---\nversion: 1.1.0\namendments:\n" +
		"  - version: 1.1.0\n    date: 2031-07-19\n    change: AMENDMENT-ONE added a directive.\n" +
		"  - version: 1.0.0\n    date: 2030-02-03\n    change: AMENDMENT-TWO was the baseline.\n" +
		"---\n# Steering\n\nDIRECTIVE: use make check.\n"
	env, prd, prompts := runAgainstSteering(t, steering)
	if !strings.Contains(prd, `steering_version: "1.1.0"`) {
		t.Errorf("prd.md does not record the steering version:\n%s", prd)
	}
	for _, w := range env.Result.Validation.Warnings {
		if w.Check == "steering_version" {
			t.Errorf("the run's verdict carries %+v; the versions are equal", w)
		}
	}
	for i, p := range prompts {
		if !strings.Contains(p, "Steering version 1.1.0") || !strings.Contains(p, "DIRECTIVE: use make check.") {
			t.Errorf("prompt %d lacks the version line or the directive", i)
		}
		for _, s := range []string{"2031-07-19", "2030-02-03", "AMENDMENT-ONE", "AMENDMENT-TWO"} {
			if strings.Contains(p, s) {
				t.Errorf("prompt %d carries the record: %q", i, s)
			}
		}
	}
}

// A run against a malformed record warns once, gives every phase the
// directives with no version, and writes no version.
func TestSpec_WarnsOnceAboutAMalformedSteeringAndWritesNoVersion(t *testing.T) {
	const steering = "---\nversion: 2.0.0\namendments:\n" +
		"  - version: 2.0.0\n    date: 2026-10-25\n    change: B.\n" +
		"  - version: 2.1.0\n    date: 2026-10-15\n    change: A mistyped version.\n" +
		"---\n# Steering\n\nDIRECTIVE: use make check.\n"
	env, prd, prompts := runAgainstSteering(t, steering)
	var malformed []envelope.Warning
	for _, w := range env.Warnings {
		if w.Code == envelope.WarnSteeringMalformed {
			malformed = append(malformed, w)
		}
	}
	if len(malformed) != 1 || malformed[0].Severity != "high" || malformed[0].Stage != "preflight" ||
		!strings.Contains(malformed[0].Message, "strictly decrease") {
		t.Errorf("warnings %+v; want one high steering_malformed at preflight naming the broken rule", env.Warnings)
	}
	if strings.Contains(prd, "steering_version") {
		t.Errorf("prd.md records a steering version:\n%s", prd)
	}
	for i, p := range prompts {
		if !strings.Contains(p, "DIRECTIVE: use make check.") || strings.Contains(p, "Steering version") {
			t.Errorf("prompt %d: want the directive and no version line", i)
		}
	}
}

// reviewFinding is one finding as the reviewer submits it.
func reviewFinding(severity, rubric, section, flaw, evidence string) map[string]any {
	return map[string]any{"severity": severity, "rubric": rubric, "section": section, "flaw": flaw,
		"evidence": evidence, "remedy": "say what happens", "reopens": ""}
}

// revisionAnswer is one answer as the reviser submits it.
func revisionAnswer(id, disposition string, fields map[string]any) map[string]any {
	a := map[string]any{"id": id, "disposition": disposition, "reason": "", "counter_evidence": "",
		"question": "", "options": []string{}, "decision": ""}
	for k, v := range fields {
		a[k] = v
	}
	return a
}

// adversarialRun runs spec end to end on the scripted model with the PRD's
// review, and clean reviews of the plan, and returns the result and the model.
func adversarialRun(t *testing.T, dir string, rounds string, review ...faux.Turn) (envelope.SpecEnvelope, *faux.Provider) {
	t.Helper()
	body, artifacts := fixture(t)
	turns := append([]faux.Turn{submit("p1", "submit_prd", map[string]any{"spec_name": "test_feature", "title": "Test Feature", "body": body})}, review...)
	// Two clean rounds of the plan's review converge, whatever the limit.
	turns = append(append(turns, generation(t, artifacts)...), cleanReview("submit_plan_review"), cleanReview("submit_plan_review"))
	model := faux.New(turns...)
	t.Cleanup(cli.SetProvider(model))
	code, env, stderr := runSpec(t, "--dir", dir, "--repo-map-tokens", "0", "--detail", "full", "--adversarial-rounds", rounds,
		"build the test feature")
	if code != cli.ExitOK || env.Result == nil || !env.Result.Validation.Valid {
		t.Fatalf("code = %d: %+v\n%s", code, env.Error, stderr)
	}
	return env, model
}

// A major finding fixed, a minor one fixed, then nothing: the second and third
// rounds are clean and the rounds converge, with no revision for the third.
func TestAdversarial_TwoConsecutiveCleanRoundsConverge(t *testing.T) {
	cleanEnv(t)
	withIndex(t, nil)
	body, _ := fixture(t)
	env, _ := adversarialRun(t, goRepo(t), "3",
		submit("r1", "submit_prd_review", map[string]any{"findings": []any{
			reviewFinding("major", "prd", "Requirements", "No error path for a missing package.", "the PRD says nothing about it")}}),
		submit("v1", "submit_prd_revision", map[string]any{"body": body + "\nREVISED-1: a missing package is reported.\n",
			"dispositions": []any{revisionAnswer("R1-F1", "fixed", nil)}}),
		submit("r2", "submit_prd_review", map[string]any{"findings": []any{
			reviewFinding("minor", "prd", "Goals", "A goal is worded loosely.", "the PRD says load quickly")}}),
		submit("v2", "submit_prd_revision", map[string]any{"body": body + "\nREVISED-1: a missing package is reported.\nREVISED-2\n",
			"dispositions": []any{revisionAnswer("R2-F1", "fixed", nil)}}),
		submit("r3", "submit_prd_review", map[string]any{"findings": []any{}}),
	)
	r := env.Result.Review
	if r == nil || r.StopReason != envelope.ReviewStopConverged || r.RoundsRun != 3 {
		t.Fatalf("review = %+v", r)
	}
	if got := []bool{r.Rounds[0].Clean, r.Rounds[1].Clean, r.Rounds[2].Clean}; !slices.Equal(got, []bool{false, true, true}) {
		t.Errorf("clean = %v; want false, true, true", got)
	}
	if got := strings.Join(phaseNames(env), ","); got !=
		"prd,prd_review,prd_revision,prd_review,prd_revision,prd_review,generate:requirements,generate:tasks,plan_review,plan_review" {
		t.Errorf("phases = %v; want no revision for the third round", got)
	}
	if !strings.Contains(env.Summary, "review: 3 rounds, 2 findings, 2 fixed") {
		t.Errorf("summary = %q", env.Summary)
	}
}

// An escalated finding is decided provisionally in the PRD, and its question
// reaches the caller.
func TestAdversarial_AnEscalationReachesTheCaller(t *testing.T) {
	cleanEnv(t)
	withIndex(t, nil)
	body, _ := fixture(t)
	const decision = "A missing package is skipped with a warning."
	revised := body + "\n## Design Decisions\n\n9. Provisional: " + decision + "\n"
	dir := goRepo(t)
	env, _ := adversarialRun(t, dir, "1",
		submit("r1", "submit_prd_review", map[string]any{"findings": []any{
			reviewFinding("major", "prd", "Requirements", "What a missing package does is undecided.", "the PRD says nothing about it")}}),
		submit("v1", "submit_prd_revision", map[string]any{"body": revised, "dispositions": []any{revisionAnswer("R1-F1", "escalated", map[string]any{
			"question": "Should a missing package fail the run?",
			"options":  []string{"Fail the run.", "Skip it with a warning.", "Ask the caller."},
			"decision": decision, "reason": "the input does not say which a caller wants"})}}),
	)
	f := env.Result.Review.Rounds[0].Findings[0]
	if f.Disposition != envelope.DispositionEscalated || f.Question == "" || len(f.Options) != 3 || f.Decision != decision || f.Reason == "" {
		t.Errorf("finding = %+v", f)
	}
	found := false
	for _, q := range env.Result.OpenQuestions {
		found = found || (q.Question == "Should a missing package fail the run?" && q.Decision == decision && q.Why != "")
	}
	if !found {
		t.Errorf("open questions %+v lack the escalation", env.Result.OpenQuestions)
	}
	prd, err := os.ReadFile(filepath.Join(dir, env.Result.SpecDir, "prd.md"))
	if err != nil || !strings.Contains(string(prd), "Provisional: "+decision) {
		t.Errorf("the written prd.md lacks the provisional decision (%v)", err)
	}
}

// A PRD that contradicts a steering directive gets a steering finding, which
// the reviser may not decline: the refusal reaches the model as a tool error,
// and the escalation it submits instead is recorded and handed on.
func TestAdversarial_ASteeringFindingCannotBeDeclined(t *testing.T) {
	cleanEnv(t)
	withIndex(t, nil)
	body, _ := fixture(t)
	const directive = "Every command writes exactly one JSON object to stdout."
	dir := goRepo(t)
	if err := os.MkdirAll(filepath.Join(dir, ".specs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".specs", "steering.md"), []byte("# Steering\n\n- "+directive+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const decision = "The loader writes its report as one JSON object."
	env, model := adversarialRun(t, dir, "1",
		submit("r1", "submit_prd_review", map[string]any{"findings": []any{reviewFinding("major", "steering", "Requirements",
			"The PRD asks for a text report on stdout.", `"`+directive+`" against "print a table of the packages"`)}}),
		submit("v1", "submit_prd_revision", map[string]any{"body": body, "dispositions": []any{
			revisionAnswer("R1-F1", "declined", map[string]any{"reason": "out of scope"})}}),
		submit("v2", "submit_prd_revision", map[string]any{"body": body + "\n## Design Decisions\n\n9. Provisional: " + decision + "\n",
			"dispositions": []any{revisionAnswer("R1-F1", "escalated", map[string]any{
				"question": "Should the loader print a table, which the steering forbids?",
				"options":  []string{"Write JSON only.", "Amend the steering."},
				"decision": decision, "reason": "the input asks for a table"})}}),
	)
	refused := false
	for _, req := range model.Requests() {
		b, _ := json.Marshal(req.Messages)
		refused = refused || strings.Contains(string(b), "cannot be declined")
	}
	if !refused {
		t.Error("the declined steering finding was not turned back to the model as a tool error")
	}
	f := env.Result.Review.Rounds[0].Findings[0]
	if f.Rubric != envelope.RubricSteering || f.Disposition != envelope.DispositionEscalated {
		t.Errorf("finding = %+v; want a steering finding, escalated", f)
	}
	if !strings.Contains(env.Summary, "review: 1 round, 1 finding (1 steering), 0 fixed") {
		t.Errorf("summary = %q", env.Summary)
	}
	found := false
	for _, q := range env.Result.OpenQuestions {
		found = found || strings.Contains(q.Question, "which the steering forbids")
	}
	if !found {
		t.Errorf("open questions %+v lack the escalation", env.Result.OpenQuestions)
	}
}

// planArtifacts are the fixture's two artifacts as a plan reviser submits
// them, each a JSON object.
func planArtifacts(t *testing.T, artifacts map[afspec.GenerationStep]string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, step := range afspec.GenerationSteps {
		var m map[string]any
		if err := json.Unmarshal([]byte(artifacts[step]), &m); err != nil {
			t.Fatal(err)
		}
		out[string(step)] = m
	}
	return out
}

// A run reviews the plan, the reviewer finds a touches path that is not
// there, and the reviser grounds it on one that is.
func TestAdversarialPlan_GroundsAPathThatIsNotThere(t *testing.T) {
	cleanEnv(t)
	withIndex(t, nil)
	body, artifacts := fixture(t)
	revised := planArtifacts(t, artifacts)
	task2 := revised["tasks"]["tasks"].([]any)[1].(map[string]any)
	task2["touches"] = []any{"go.mod"}
	turns := []faux.Turn{submit("p1", "submit_prd", map[string]any{"spec_name": "test_feature", "title": "Test Feature", "body": body}),
		cleanReview("submit_prd_review")}
	turns = append(turns, generation(t, artifacts)...)
	turns = append(turns,
		submit("r1", "submit_plan_review", map[string]any{"findings": []any{map[string]any{
			"severity": "major", "rubric": "grounding", "section": "task 2",
			"flaw":     "The path `afspec/validate.go` does not exist and no step of task 2 creates it.",
			"evidence": "grounding fact: `afspec/validate.go` does not exist", "remedy": "touch a file that exists", "reopens": "",
			"counterexample": ""}}}),
		submit("v1", "submit_plan_revision", map[string]any{"requirements": revised["requirements"],
			"tasks": revised["tasks"], "dispositions": []any{revisionAnswer("R1-F1", "fixed", nil)}}),
	)
	model := faux.New(turns...)
	t.Cleanup(cli.SetProvider(model))

	dir := goRepo(t)
	code, env, stderr := runSpec(t, "--dir", dir, "--repo-map-tokens", "0", "--detail", "full", "build the test feature")
	if code != cli.ExitOK || env.Result == nil || !env.Result.Validation.Valid {
		t.Fatalf("code = %d: %+v\n%s", code, env.Error, stderr)
	}
	pr := env.Result.PlanReview
	if pr == nil || len(pr.Rounds) != 1 || pr.Rounds[0].Findings[0].Rubric != envelope.RubricGrounding ||
		pr.Rounds[0].Findings[0].Disposition != envelope.DispositionFixed {
		t.Fatalf("plan review = %+v", pr)
	}
	written, err := os.ReadFile(filepath.Join(dir, env.Result.SpecDir, "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), `"go.mod"`) || strings.Contains(string(written), "afspec/validate.go") {
		t.Errorf("the written tasks.json does not name the grounded path:\n%s", written)
	}
	if !strings.Contains(env.Summary, "plan review: 1 round, 1 finding, 1 fixed") {
		t.Errorf("summary = %q", env.Summary)
	}
	// The plan's phases are not shown the input.
	for _, req := range model.Requests() {
		if p := promptText(req); strings.Contains(p, "submit_plan") && strings.Contains(p, "build the test feature") {
			t.Error("a plan phase was shown the input")
		}
	}
}

// routedModel answers each phase from a script of its own, so phases that a
// pipelined split runs at once each get their own turns: the PRD phases from
// one queue, since the coordinator writes them one after another, and every
// other phase by its terminating tool and the spec it is for.
type routedModel struct {
	mu     sync.Mutex
	routes map[string]*faux.Provider
	// before, when set, runs before a request is answered, with its key.
	before func(key string)
}

var (
	generationSpec = regexp.MustCompile(`for spec "\d+" \((\w+)\)`)
	planSpec       = regexp.MustCompile("\\*\\*Spec name:\\*\\* `(\\w+)`")
)

func (m *routedModel) key(req core.Request) string {
	tool := ""
	for _, w := range req.Tools {
		if strings.HasPrefix(w.Name, "submit_") {
			tool = w.Name
			break
		}
	}
	if tool == "submit_prd" {
		return tool
	}
	text := promptText(req)
	for _, re := range []*regexp.Regexp{generationSpec, planSpec} {
		if s := re.FindStringSubmatch(text); s != nil {
			return tool + "|" + s[1]
		}
	}
	return tool
}

func (m *routedModel) Stream(ctx context.Context, req core.Request) (<-chan core.StreamEvent, error) {
	key := m.key(req)
	if m.before != nil {
		m.before(key)
	}
	m.mu.Lock()
	p, ok := m.routes[key]
	m.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("no script for %q", key)
	}
	return p.Stream(ctx, req)
}

// relabelled is a fixture artifact as a scope's generation submits it: its
// ids carry no spec prefix, and the identity is the submit handler's to write.
func relabelled(artifact, id string) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(artifact), &m); err != nil {
		panic(err)
	}
	delete(m, "spec_id")
	delete(m, "spec_name")
	return m
}

// A split reviews each scope's plan inside that scope's build, so the next
// scope's PRD phase starts while an earlier scope's plan is under review.
func TestAdversarialPlan_ASplitReviewsEachScopesPlan(t *testing.T) {
	cleanEnv(t)
	withIndex(t, nil)
	body, artifacts := fixture(t)
	scopes := []string{"widget_core", "widget_github", "widget_adopt"}
	split := []map[string]string{}
	for _, s := range scopes {
		split = append(split, map[string]string{"name": s, "scope": "the " + s + " part of the work"})
	}
	prds := []faux.Turn{submit("p1", "submit_prd", map[string]any{"spec_name": scopes[0], "title": "Widget core", "body": body,
		"recommended_split": split})}
	for i, s := range scopes[1:] {
		prds = append(prds, submit(fmt.Sprintf("p%d", i+2), "submit_prd", map[string]any{"spec_name": s, "title": s, "body": body}))
	}
	m := &routedModel{routes: map[string]*faux.Provider{"submit_prd": faux.New(prds...)}}
	for i, s := range scopes {
		id := fmt.Sprintf("%02d", i+1)
		for _, step := range afspec.GenerationSteps {
			m.routes["submit_"+string(step)+"|"+s] = faux.New(submit("g"+id+string(step), "submit_"+string(step), relabelled(artifacts[step], id)))
		}
		m.routes["submit_prd_review|"+s] = faux.New(cleanReview("submit_prd_review"))
		m.routes["submit_plan_review|"+s] = faux.New(submit("r"+id, "submit_plan_review", map[string]any{"findings": []any{}}))
	}
	var prdCalls atomic.Int32
	secondPRD := make(chan struct{})
	m.before = func(key string) {
		switch key {
		case "submit_prd":
			if prdCalls.Add(1) == 2 {
				close(secondPRD)
			}
		case "submit_plan_review|widget_core":
			select {
			case <-secondPRD: // the second scope's PRD started while this plan was still under review
			case <-time.After(10 * time.Second):
				t.Error("the first scope's plan review held up the second scope's PRD")
			}
		}
	}
	t.Cleanup(cli.SetProvider(m))

	dir := goRepo(t)
	code, env, stderr := runSpec(t, "--dir", dir, "--repo-map-tokens", "0", "--detail", "full", "build the widgets")
	if code != cli.ExitOK || env.Result == nil {
		t.Fatalf("code = %d: %+v\n%s", code, env.Error, stderr)
	}
	for _, w := range env.Warnings {
		if w.Code == envelope.WarnPRDReviewIncomplete {
			t.Errorf("a PRD review did not finish: %s", w.Message)
		}
	}
	pkgs := append([]envelope.Package{env.Result.Package}, env.Result.FollowOnSpecs...)
	if len(pkgs) != 3 {
		t.Fatalf("%d packages; want 3", len(pkgs))
	}
	for _, p := range pkgs {
		if p.PlanReview == nil || !p.Validation.Valid {
			t.Errorf("%s: plan review %+v, valid %v", p.SpecDir, p.PlanReview, p.Validation.Valid)
		}
		if _, err := afspec.LoadSpec(filepath.Join(dir, p.SpecDir)); err != nil {
			t.Errorf("%s is not on disk: %v", p.SpecDir, err)
		}
	}
}

// A preflight prices both reviews — two phases per allowed round each — and
// names their phases' models, without a model call.
func TestPreflight_PricesThePlanReview(t *testing.T) {
	cleanEnv(t)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	model := faux.New()
	t.Cleanup(cli.SetProvider(model))
	dir := goRepo(t)
	code, env := runSpecRaw(t, "--preflight", "--dir", dir, "--adversarial-rounds", "3", idea)
	if code != cli.ExitOK {
		t.Fatalf("code = %d: %v", code, env)
	}
	res, _ := env["result"].(map[string]any)
	if est, ok := res["estimate"].(map[string]any); !ok || est["phases"] != float64(3+6+6) {
		t.Errorf("estimate = %v; want the three generating phases and six for each review", res["estimate"])
	}
	detail := ""
	for _, c := range res["preflight"].([]any) {
		if check := c.(map[string]any); check["check"] == "phase_models" {
			detail, _ = check["detail"].(string)
		}
	}
	for _, want := range []string{"requirements claude-sonnet-5-5/high", "prd_review ", "prd_revision ",
		"plan_review claude-sonnet-5-5/high", "plan_revision claude-sonnet-5-5/high"} {
		if !strings.Contains(detail, want) {
			t.Errorf("phase_models %q lacks %q", detail, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".specs")); model.Calls() != 0 || err == nil {
		t.Errorf("%d model calls; the spec root was created: %v", model.Calls(), err == nil)
	}
}
