package specrun

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
