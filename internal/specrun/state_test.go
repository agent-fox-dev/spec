package specrun

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agent-fox-dev/aflib/issuex"
)

// The state is written while a step runs, naming it, its start and the
// process; after the step it is among the steps done. Nothing is written in
// the repository.
func TestState_RecordsTheRunningStepAndThenTheDoneOne(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	copied := filepath.Join(f.scratch, "state-copy.json")
	f.setenv("SPECRUN_FAKE_STATE_COPY", copied)
	f.plan(t, map[string]any{"events": 1, "actions": []string{"copy_state", "done", "push"}, "writes": map[string]any{}})
	if _, code, stderr := runMain(t); code != 0 {
		t.Fatalf("code %d\n%s", code, stderr)
	}
	var during struct {
		Running *struct {
			Subject   string `json:"subject"`
			StartedAt string `json:"started_at"`
			PID       int    `json:"pid"`
		} `json:"running"`
	}
	b, err := os.ReadFile(copied)
	if err != nil {
		t.Fatalf("the fake claude found no state file: %v", err)
	}
	if err := json.Unmarshal(b, &during); err != nil || during.Running == nil || during.Running.Subject != "01_a" || during.Running.PID != os.Getpid() {
		t.Fatalf("the state during the session: %s (%v)", b, err)
	}
	if _, err := time.Parse(time.RFC3339, during.Running.StartedAt); err != nil {
		t.Errorf("started_at %q: %v", during.Running.StartedAt, err)
	}
	var after struct {
		Done    []map[string]any `json:"done"`
		Running any              `json:"running"`
	}
	b, _ = os.ReadFile(f.statePath())
	if err := json.Unmarshal(b, &after); err != nil || len(after.Done) == 0 || after.Done[0]["subject"] != "01_a" || after.Running != nil {
		t.Errorf("the state after the run: %s (%v)", b, err)
	}
	if status := git(t, f.root, "status", "--porcelain"); status != "" {
		t.Errorf("the repository holds %q", status)
	}
}

// A step recorded as running is checked against the repository before
// anything else: one that landed is counted, one with its branch or nothing
// to tell is run again, and one whose package is gone is dropped.
func TestState_ResumesTheRunningStepFromTheRepository(t *testing.T) {
	for name, tc := range map[string]struct {
		setup  func(t *testing.T, f *fixture, head string)
		first  string
		landed int // ledger lines the resume adds
	}{
		"it landed on main": {func(t *testing.T, f *fixture, head string) {
			git(t, f.root, "switch", "-q", "-c", "feature/01-a")
			done(t, f, "01_a")
			git(t, f.root, "switch", "-q", "main")
			git(t, f.root, "merge", "-q", "--no-ff", "-m", "merge 01", "feature/01-a")
			git(t, f.root, "push", "-q")
		}, ".specs/02_b", 1},
		"its branch exists with a task done": {func(t *testing.T, f *fixture, head string) {
			git(t, f.root, "switch", "-q", "-c", "feature/01-a")
			f.commit(t, "task 1")
			git(t, f.root, "switch", "-q", "main")
		}, ".specs/01_a", 0},
		"no branch and nothing done": {func(*testing.T, *fixture, string) {}, ".specs/01_a", 0},
		"its package is gone": {func(t *testing.T, f *fixture, head string) {
			if err := os.RemoveAll(filepath.Join(f.root, ".specs", "01_a")); err != nil {
				t.Fatal(err)
			}
			f.commit(t, "remove 01")
			git(t, f.root, "push", "-q")
		}, ".specs/02_b", 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			f.addPackage(t, "02_b", "02", "pending")
			head := git(t, f.root, "rev-parse", "HEAD")
			f.writeState(t, ".specs/01_a", head, 0)
			tc.setup(t, f, head)
			f.plan(t, land(0))
			env, code, stderr := runMain(t, "--max", "1")
			if code != 0 {
				t.Fatalf("code %d, error %+v\n%s", code, env.Error, stderr)
			}
			if got := specDirs(f.starts(t)); len(got) == 0 || got[0] != tc.first {
				t.Errorf("the first session was for %v; want %s", got, tc.first)
			}
			var lines []map[string]any
			for _, l := range f.ledgerLines(t) {
				if l["kind"] == "implement" {
					lines = append(lines, l)
				}
			}
			if len(lines) != tc.landed+1 {
				t.Fatalf("%d ledger lines; want %d", len(lines), tc.landed+1)
			}
			if tc.landed == 1 && (lines[0]["subject"] != "01_a" || lines[0]["outcome"] != "landed" ||
				lines[0]["resumed_from"] != earlierRun || lines[0]["run_id"] != env.Result.RunID) {
				t.Errorf("the resumed step's line %v; want 01_a landed, written by this run, resumed from %s", lines[0], earlierRun)
			}
		})
	}
}

// done marks every task of the package done and commits it.
func done(t *testing.T, f *fixture, dirName string) {
	t.Helper()
	editJSON(t, filepath.Join(f.root, ".specs", dirName, "progress.json"), func(m map[string]any) {
		for _, task := range m["tasks"].([]any) {
			task.(map[string]any)["state"] = "done"
		}
	})
	f.commit(t, "done "+dirName)
}

// --reset-state removes the state file and does nothing else; with none, it
// does nothing at all.
func TestState_ResetRemovesTheFileAndStartsNothing(t *testing.T) {
	for _, withFile := range []bool{true, false} {
		f := newFixture(t)
		f.addPackage(t, "01_a", "01", "pending")
		if withFile {
			f.writeState(t, ".specs/01_a", "abc", 0)
		}
		env, code, _ := runMain(t, "--reset-state")
		if code != 0 || !env.OK || exists(f.statePath()) || len(f.starts(t)) != 0 {
			t.Errorf("with a file %v: code %d, error %+v, file left %v, sessions %d", withFile, code, env.Error, exists(f.statePath()), len(f.starts(t)))
		}
	}
}

// A state file that cannot be parsed, or one whose running step belongs to a
// live process, refuses the start and is left as it is.
func TestState_RefusesToStartOnAStateItCannotTrust(t *testing.T) {
	for name, write := range map[string]func(f *fixture){
		"not json":              func(f *fixture) { writeFile(t, f.statePath(), "not json") },
		"a live specrun's step": func(f *fixture) { f.writeState(t, ".specs/01_a", "abc", os.Getpid()) },
		"a live specrun's loop, between steps": func(f *fixture) {
			writeFile(t, f.statePath(), fmt.Sprintf(`{"done":[],"owner":%d}`, os.Getpid()))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			f.plan(t, land(0))
			write(f)
			before, _ := os.ReadFile(f.statePath())
			env, code, _ := runMain(t)
			if code != 1 || env.Error == nil || env.Error.Stage != "state" || !strings.Contains(env.Error.Message, f.statePath()) {
				t.Fatalf("code %d, error %+v; want a refusal at stage state naming the file", code, env.Error)
			}
			if name == "not json" && !strings.Contains(env.Error.Message, "--reset-state") {
				t.Errorf("message %q does not name --reset-state", env.Error.Message)
			}
			after, _ := os.ReadFile(f.statePath())
			if string(after) != string(before) || len(f.starts(t)) != 0 {
				t.Error("the file changed, or a session started")
			}
		})
	}
}

// A running step whose recorded process is alive but is not specrun, as after
// a reboot that gave its id to another program, does not refuse the start.
func TestState_TakesUpAStepWhoseProcessIsAnotherProgram(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.plan(t, land(0))
	other := exec.Command("sleep", "30")
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Process.Kill(); _ = other.Wait() })
	f.writeState(t, ".specs/01_a", "abc", other.Process.Pid)
	env, code, stderr := runMain(t)
	if code != 0 || env.Result == nil || len(env.Result.Landed) != 1 {
		t.Errorf("code %d, error %+v\n%s", code, env.Error, stderr)
	}
}

// A landing of an earlier run's step, found on restart, is held to the same
// verification before it is recorded: with evidence that holds it is
// recorded, with the verdict; with evidence that does not, the run stops and
// the step stays the one to take up, for this run and the next.
func TestState_VerifiesTheEvidenceOfALandingItFinds(t *testing.T) {
	for name, tc := range map[string]struct {
		check  map[string]any
		reason string
	}{
		"the evidence holds":         {passes, ""},
		"the evidence does not hold": {fails, "evidence failed"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.requireEvidence(t, f.addPackage(t, "01_a", "01", "pending"))
			head := git(t, f.root, "rev-parse", "HEAD")
			f.writeState(t, ".specs/01_a", head, 0)
			git(t, f.root, "switch", "-q", "-c", "feature/01-a")
			done(t, f, "01_a")
			git(t, f.root, "switch", "-q", "main")
			git(t, f.root, "merge", "-q", "--no-ff", "-m", "merge 01", "feature/01-a")
			git(t, f.root, "push", "-q")
			f.fakeSpeca(t, f.answering(t, tc.check))
			f.plan(t, land(0))

			env, code, stderr := runMain(t, "--max", "1")
			if calls := f.specaCalls(t); len(calls) == 0 || !strings.Contains(calls[0], "\t--verify-evidence --all\t") {
				t.Errorf("speca calls %q; want --verify-evidence --all", calls)
			}
			if tc.reason == "" {
				lines := f.landedLines(t)
				if code != 0 || len(lines) != 1 || lines[0]["subject"] != "01_a" || lines[0]["resumed_from"] != earlierRun || lines[0]["evidence"] != "pass" {
					t.Fatalf("code %d, landed lines %v, error %+v; want the landing of the earlier run recorded with evidence pass\n%s",
						code, lines, env.Error, stderr)
				}
				return
			}
			for i := range 2 {
				if i > 0 {
					env, code, _ = runMain(t, "--max", "1")
				}
				r := env.Result
				if code != 1 || r == nil || r.Stopped == nil || r.Stopped.Reason != tc.reason || r.Stopped.Subject != "01_a" ||
					!strings.Contains(r.Stopped.Detail, "task 2") {
					t.Fatalf("run %d: code %d, result %+v, error %+v; want a stop at 01_a: %s", i+1, code, r, env.Error, tc.reason)
				}
			}
			if lines := f.landedLines(t); len(lines) != 0 {
				t.Errorf("landed lines %v; want none", lines)
			}
			if n := len(f.starts(t)); n != 0 {
				t.Errorf("%d sessions started; want none while the landing is not verified", n)
			}
			// A dry run says the same: the package is taken up again, to be
			// verified, and it calls nothing.
			calls := len(f.specaCalls(t))
			env, code, _ = runMain(t, "--dry-run")
			if r := env.Result; code != 0 || r == nil || r.NextStep == nil || r.NextStep.SpecDir != ".specs/01_a" || !r.NextStep.Resumes ||
				r.NextStep.Verifies != "speca --verify-evidence --all" {
				t.Fatalf("the dry run: code %d, result %+v, error %+v; want 01_a taken up again and verified", code, r, env.Error)
			}
			if n := len(f.specaCalls(t)); n != calls {
				t.Errorf("the dry run called speca %d times; want none", n-calls)
			}
		})
	}
}

// The state file and the log directory are named for the repository's path,
// so two clones in directories of the same name each have their own.
func TestRepoKey_TellsClonesInDirectoriesOfTheSameNameApart(t *testing.T) {
	base := t.TempDir()
	a, b := filepath.Join(base, "a", "spec"), filepath.Join(base, "b", "spec")
	mustMkdir(t, a)
	mustMkdir(t, b)
	if repoKey(a) == repoKey(b) {
		t.Errorf("two clones share the key %s", repoKey(a))
	}
	if repoKey(a) != repoKey(a+string(filepath.Separator)+".") || !strings.HasPrefix(repoKey(a), "spec-") {
		t.Errorf("key %s; want one path to have one key, named for its directory", repoKey(a))
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(a, link); err == nil && repoKey(link) != "link-"+strings.TrimPrefix(repoKey(a), "spec-") {
		t.Errorf("a link to the clone has the key %s, the clone %s; want the same hash", repoKey(link), repoKey(a))
	}
}

// A state file or log directory written under the directory's name alone is
// taken over by the first run that writes, and read where it is by a call
// that writes nothing.
func TestRun_TakesOverWhatWasNamedForTheDirectoryAlone(t *testing.T) {
	for _, tc := range []struct {
		name          string
		opts          options
		keyed, legacy bool // which of the two exist before
		want          string
		legacyRemains bool
	}{
		{"only the old name", options{}, false, true, "keyed", false},
		{"both", options{}, true, true, "keyed", true},
		{"neither", options{}, false, false, "keyed", false},
		{"only the old name, in a dry run", options{dryRun: true}, false, true, "legacy", true},
		{"only the old name, printing the ledger", options{ledger: true}, false, true, "legacy", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := map[string]string{"keyed": filepath.Join(dir, "spec-0a1b2c3d"), "legacy": filepath.Join(dir, "spec")}
			if tc.keyed {
				writeFile(t, filepath.Join(paths["keyed"], "ledger.jsonl"), "new\n")
			}
			if tc.legacy {
				writeFile(t, filepath.Join(paths["legacy"], "ledger.jsonl"), "old\n")
			}
			r := &run{opts: &tc.opts, stderr: io.Discard}
			got := r.keyed(paths["keyed"], paths["legacy"])
			if got != paths[tc.want] || exists(paths["legacy"]) != tc.legacyRemains {
				t.Fatalf("keyed = %s, the old one remains: %v; want the %s path, remains: %v", got, exists(paths["legacy"]), tc.want, tc.legacyRemains)
			}
			if tc.legacy && !tc.keyed {
				if b, _ := os.ReadFile(filepath.Join(got, "ledger.jsonl")); string(b) != "old\n" {
					t.Errorf("the place taken over holds %q; want what the old one held", b)
				}
			}
		})
	}
}

// stoppedAtFirstReview runs specrun to a stop at the package's first review,
// whose session writes no result, the implementing session's result holding
// the open item; it returns the work branch's tip.
func stoppedAtFirstReview(t *testing.T, f *fixture, item map[string]any) string {
	t.Helper()
	f.plans(t, map[string]any{"runs": []any{implementing(0, withOpenItems(item), "done", "push")}, "review": []any{map[string]any{"events": 1}}})
	if env, code, stderr := runMain(t); code != 1 {
		t.Fatalf("the first run: code %d, error %+v; want a stop at the review\n%s", code, env.Error, stderr)
	}
	return f.originTip(t, "specrun/01_a")
}

// mergeWork merges the work branch into main as a landing does; pushed, it
// also deletes the work branch, here and on origin. It returns the merge.
func mergeWork(t *testing.T, f *fixture, pushed bool) string {
	t.Helper()
	git(t, f.root, "switch", "-q", "main")
	git(t, f.root, "merge", "-q", "--no-ff", "-m", "Merge 01_a: the package", "specrun/01_a")
	if pushed {
		git(t, f.root, "push", "-q", "origin", "main")
		git(t, f.root, "push", "-q", "origin", "--delete", "specrun/01_a")
		git(t, f.root, "branch", "-q", "-D", "specrun/01_a")
	}
	return git(t, f.root, "rev-parse", "HEAD")
}

// atPhase records the running step at the phase, with the work tip, and,
// when head is given, the commit a run that took it up started from.
func (f *fixture) atPhase(t *testing.T, phase, workTip, head string, owed ...map[string]any) {
	t.Helper()
	editJSON(t, f.statePath(), func(m map[string]any) {
		running := m["running"].(map[string]any)
		running["phase"], running["work_tip"] = phase, workTip
		if head != "" {
			running["head"] = head
		}
		if owed != nil {
			m["owed_issues"] = owed
		}
	})
}

// landed01 reports whether the ledger records 01_a landed.
func (f *fixture) landed01(t *testing.T) bool {
	t.Helper()
	return slices.ContainsFunc(f.ledgerLines(t), func(l map[string]any) bool {
		return l["kind"] == "implement" && l["subject"] == "01_a" && l["outcome"] == "landed"
	})
}

// A step that stopped or was cut short is taken up at the phase and round
// its state records: that phase runs again from its start, on the work
// branch as the phase needs it, and no earlier phase runs again. An
// interrupted filing of the issues starts no session.
func TestState_TakesUpAStepAtItsPhase(t *testing.T) {
	noResult := map[string]any{"events": 1}
	for name, tc := range map[string]struct {
		plans map[string]any
		mode  string // the first session of the second run
		files string // what its file names carry
		local bool   // it starts at the local tip, ahead of origin's
		// binding and reworks are the step's rounds the landed line holds.
		binding string
		reworks float64
	}{
		"review, round 2": {map[string]any{"runs": []any{land(0)},
			"review": []any{reviewing(reviewFinding("f1", true, "REQ-1.1")), noResult, reviewing()},
			"rework": []any{reworking(map[string]any{}, "commit", "push")}}, "review", "-review-2.json", false, "[1 0]", 1},
		"rework, round 1, the local branch diverged": {map[string]any{"runs": []any{land(0)},
			"review": []any{reviewing(reviewFinding("f1", true, "REQ-1.1")), reviewing()},
			"rework": []any{map[string]any{"events": 1, "actions": []string{"amend"}}, reworking(map[string]any{}, "commit", "push")}},
			"rework", "-rework-1-findings.json", false, "[1 0]", 1},
		"implement, the local branch a commit ahead": {map[string]any{
			"runs": []any{map[string]any{"events": 1, "actions": []string{"done_one", "push", "commit"}}, land(0)}}, "implement", "", true, "[0]", 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			f.plans(t, tc.plans)
			if env, code, stderr := runMain(t); code != 1 {
				t.Fatalf("the first run: code %d, error %+v; want a stop\n%s", code, env.Error, stderr)
			}
			want := f.originTip(t, "specrun/01_a")
			if tc.local {
				want = git(t, f.root, "rev-parse", "specrun/01_a")
			}
			before := len(f.starts(t))
			env, code, stderr := runMain(t, "--max", "1")
			if code != 0 || !f.landed01(t) {
				t.Fatalf("the second run: code %d, error %+v; want 01_a landed\n%s", code, env.Error, stderr)
			}
			s := f.starts(t)[before:]
			if s[0].Mode != tc.mode || !strings.Contains(s[0].prompt(), tc.files) || s[0].Branch != "specrun/01_a" || s[0].Head != want {
				t.Errorf("the first session: %s %q on %s at %s; want %s with %s on specrun/01_a at %s", s[0].Mode, s[0].prompt(), s[0].Branch, s[0].Head, tc.mode, tc.files, want)
			}
			// The rounds count the step's reviews and reworks once each,
			// a phase run again included.
			l := f.ledgerLines(t)
			at := slices.IndexFunc(l, func(l map[string]any) bool { return l["subject"] == "01_a" && l["outcome"] == "landed" })
			if landed := l[at]; fmt.Sprint(landed["binding_findings"]) != tc.binding || landed["rework_rounds"] != tc.reworks {
				t.Errorf("the landed line's binding_findings %v and rework_rounds %v; want %s and %v", landed["binding_findings"], landed["rework_rounds"], tc.binding, tc.reworks)
			}
			if tc.mode != "implement" && slices.Contains(modes(s), "implement") {
				t.Errorf("sessions %v; want no implementing session again", modes(s))
			}
		})
	}
	t.Run("issues", func(t *testing.T) {
		f := newFixture(t)
		f.addPackage(t, "01_a", "01", "pending")
		item := openItemOf("untested", "an untested branch", nil)
		tip := stoppedAtFirstReview(t, f, item)
		merge := mergeWork(t, f, true)
		f.atPhase(t, "issues", tip, "", map[string]any{"package": "01_a", "spec_id": "01", "merge": merge, "item": item})
		before := len(f.starts(t))
		env, code, stderr := runMain(t, "--max", "1")
		if code != 0 || !f.landed01(t) {
			t.Fatalf("code %d, error %+v; want 01_a landed\n%s", code, env.Error, stderr)
		}
		if got := modes(f.starts(t)[before:]); slices.ContainsFunc(got, func(m string) bool { return m != "reconcile" }) {
			t.Errorf("sessions %v; want none of 01_a", got)
		}
		if !slices.ContainsFunc(f.forge.issues, func(is issuex.Issue) bool { return is.Title == "01_a: an untested branch" }) {
			t.Errorf("issues %v; want the owed item's", f.forge.issues)
		}
	})
}

// A step cut short at its landing merges nothing twice: when origin's base
// holds the merge of the recorded work tip it goes on with the issues; when
// only the local base does, that merge is dropped and the step lands again,
// checked and pushed once.
func TestState_TakesUpALandingWithoutMergingTwice(t *testing.T) {
	for name, tc := range map[string]struct {
		pushed bool // the merge reached origin
		later  bool // a commit on top of origin's base after it
	}{
		"origin holds the merge":                                {true, false},
		"origin holds the merge and a later one":                {true, true},
		"only the local base holds the merge":                   {false, false},
		"only the local base holds the merge, and origin moved": {false, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			item := openItemOf("untested", "an untested branch", nil)
			tip := stoppedAtFirstReview(t, f, item)
			merge := mergeWork(t, f, tc.pushed)
			if tc.later {
				f.pushFromCloneNow(t, "LATER.md")
			}
			// A run that took the step up already, and was cut short too,
			// recorded the base branch it started from: the merge.
			head := ""
			if tc.pushed {
				head = merge
			}
			f.atPhase(t, "land", tip, head)
			originBefore := f.originTip(t, "main")
			calls := len(f.specaHeads(t))
			before := len(f.starts(t))
			env, code, stderr := runMain(t, "--max", "1")
			if code != 0 || !f.landed01(t) {
				t.Fatalf("code %d, error %+v; want 01_a landed\n%s", code, env.Error, stderr)
			}
			if got := modes(f.starts(t)[before:]); slices.ContainsFunc(got, func(m string) bool { return m != "reconcile" }) {
				t.Errorf("sessions %v; want none of 01_a", got)
			}
			c := f.originTip(t, "main")
			landed := merge
			if !tc.pushed {
				landed = c
			}
			if !slices.ContainsFunc(f.forge.issues, func(is issuex.Issue) bool {
				return is.Title == "01_a: an untested branch" && strings.Contains(is.Body, landed)
			}) {
				t.Errorf("issues %v; want the result's open item's, naming the merge %s", f.forge.issues, landed)
			}
			merges := strings.Fields(git(t, f.origin, "log", "--merges", "--format=%P", "main"))
			n := 0
			for i := 1; i < len(merges); i += 2 {
				if merges[i] == tip {
					n++
				}
			}
			if n != 1 {
				t.Errorf("origin's main holds %d merges of the work tip; want one", n)
			}
			if tc.pushed {
				if c != originBefore {
					t.Errorf("origin's main moved from %s to %s; want it left", originBefore, c)
				}
				return
			}
			if parents := git(t, f.origin, "log", "-1", "--format=%P", c); c == merge || parents != originBefore+" "+tip {
				t.Errorf("origin's main is %s with parents %s; want a new merge of %s onto %s", c, parents, tip, originBefore)
			}
			var checked []string
			for _, h := range f.specaHeads(t)[calls:] {
				if h[1] == c {
					checked = append(checked, h[0])
				}
			}
			if !slices.Equal(checked, []string{".specs/01_a --gate full", "--verify-evidence --all"}) {
				t.Errorf("speca ran %v at the new merge; want the full gate, then the evidence", checked)
			}
		})
	}
}
