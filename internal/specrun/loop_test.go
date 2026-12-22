package specrun

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agent-fox-dev/spec/afspec"
)

// With nothing open, specrun starts no package: every package is done. The
// one session is the reconcile due when no reconcile was ever recorded
// (docs/errata/20_specrun_driver.md).
func TestLoop_EndsWhenEveryPackageIsDone(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "done")
	f.addPackage(t, "02_b", "02", "dropped")
	env, code, _ := runMain(t)
	if code != 0 || !env.OK || env.Result == nil || !env.Result.AllDone || len(env.Result.Landed) != 0 {
		t.Fatalf("code %d, result %+v, error %+v; want every package done", code, env.Result, env.Error)
	}
	if env.Summary != "specrun: every package is done, landed 0" {
		t.Errorf("summary %q", env.Summary)
	}
	if got := prompts(f.starts(t)); strings.Join(got, ",") != "reconcile" {
		t.Errorf("sessions %v; want the reconcile alone", got)
	}
	if _, code, _ := runMain(t); code != 0 || len(f.starts(t)) != 1 {
		t.Errorf("a second call: code %d, %d sessions; want none, a reconcile being the last step", code, len(f.starts(t)))
	}
}

// When packages are open and none can start, specrun stops before any
// session and says why, as speca --next words it.
func TestLoop_StopsWhenNoPackageCanStart(t *testing.T) {
	for name, tc := range map[string]struct {
		setup   func(f *fixture)
		waiting []string
		stage   string
	}{
		"a missing dependency": {func(f *fixture) {
			f.addPackage(t, "02_b", "02", "pending", "07")
		}, []string{".specs/02_b"}, "waiting"},
		"a package that does not load": {func(f *fixture) {
			f.addPackage(t, "01_a", "01", "done")
			writeFile(t, filepath.Join(f.root, ".specs", "03_bad", "prd.md"), "---\nspec_id: [\n---\n")
			f.commit(t, "a broken package")
		}, []string{".specs/03_bad"}, "waiting"},
		"a cycle": {func(f *fixture) {
			f.addPackage(t, "01_a", "01", "pending", "02")
			f.addPackage(t, "02_b", "02", "pending", "01")
		}, nil, "graph"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			tc.setup(f)
			env, code, _ := runMain(t)
			if code != 1 || env.OK || env.Error == nil || env.Error.Stage != tc.stage {
				t.Fatalf("code %d, error %+v; want exit 1 at stage %s", code, env.Error, tc.stage)
			}
			var waiting []string
			if env.Result != nil {
				for _, w := range env.Result.Waiting {
					waiting = append(waiting, w.SpecDir)
					if w.Reason == "" {
						t.Errorf("%s waits with no reason", w.SpecDir)
					}
				}
			}
			if strings.Join(waiting, ",") != strings.Join(tc.waiting, ",") {
				t.Errorf("waiting %v; want %v", waiting, tc.waiting)
			}
			if tc.stage == "graph" && !strings.Contains(env.Error.Message, ".specs/01_a → .specs/02_b → .specs/01_a") {
				t.Errorf("message %q does not name the cycle", env.Error.Message)
			}
			if len(f.starts(t)) != 0 {
				t.Error("a session was started")
			}
		})
	}
}

// A dry run says what the next step would be and changes nothing: no branch
// is switched, nothing is fetched, no session starts, no state or log exists.
func TestLoop_DryRunChangesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		setup   func(f *fixture)
		next    string
		waiting int
		done    bool
	}{
		"an open package": {func(f *fixture) {
			f.addPackage(t, "01_a", "01", "done")
			f.addPackage(t, "02_b", "02", "pending", "01")
		}, ".specs/02_b", 0, false},
		"nothing can start": {func(f *fixture) {
			f.addPackage(t, "02_b", "02", "pending", "07")
		}, "", 1, false},
		// The reconcile due when none was ever recorded
		// (docs/errata/20_specrun_driver.md).
		"every package done": {func(f *fixture) {
			f.addPackage(t, "01_a", "01", "done")
		}, "reconcile", 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			tc.setup(f)
			// origin moves on, and the dry run starts on another branch.
			other := filepath.Join(f.scratch, "other")
			git(t, f.scratch, "clone", "-q", f.origin, other)
			writeFile(t, filepath.Join(other, "later.txt"), "later")
			git(t, other, "add", "-A")
			git(t, other, "commit", "-q", "-m", "later")
			git(t, other, "push", "-q")
			git(t, f.root, "switch", "-q", "-c", "feature/elsewhere")
			originBefore := git(t, f.root, "rev-parse", "refs/remotes/origin/main")

			env, code, _ := runMain(t, "--dry-run")
			r := env.Result
			if code != 0 || !env.OK || r == nil || !r.DryRun {
				t.Fatalf("code %d, result %+v, error %+v; want a dry run", code, r, env.Error)
			}
			next := ""
			if r.NextStep != nil {
				next = r.NextStep.SpecDir
				if r.NextStep.Kind == "reconcile" {
					next = "reconcile"
				} else if r.NextStep.Kind != "implement" {
					t.Errorf("next step kind %q", r.NextStep.Kind)
				}
			}
			if next != tc.next || len(r.Waiting) != tc.waiting || r.AllDone != tc.done {
				t.Errorf("next %q, waiting %d, all done %v; want %q, %d, %v", next, len(r.Waiting), r.AllDone, tc.next, tc.waiting, tc.done)
			}
			if b := git(t, f.root, "branch", "--show-current"); b != "feature/elsewhere" {
				t.Errorf("the branch is %s", b)
			}
			if after := git(t, f.root, "rev-parse", "refs/remotes/origin/main"); after != originBefore {
				t.Error("origin was fetched")
			}
			if len(f.starts(t)) != 0 {
				t.Error("a session was started")
			}
			for _, d := range []string{filepath.Join(f.state, "agent-fox", "specrun"), filepath.Join(f.cache, "agent-fox", "specrun")} {
				if exists(d) {
					entries, _ := os.ReadDir(d)
					t.Errorf("%s exists, holding %v", d, entries)
				}
			}
		})
	}
}

// minimalTrailer is an AF-Run trailer with nothing counted.
const minimalTrailer = `AF-Run: {"gate":{"full":{"runs":0,"seconds":0,"reused":0},"task":{"runs":0,"seconds":0,"reused":0}},"open_items":{"opened":{},"closed":{},"passed_on":{},"reclassified":{}}}`

// The loop brings the base branch up to date, makes the package's work
// branch from its tip and starts the implementing session for the package
// afspec names next on it, with af-impl's command line, in the repository.
func TestLoop_StartsTheSessionForTheNextPackageOnAnUpToDateBase(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.addPackage(t, "02_b", "02", "pending", "01")
	// origin moves on after the clone: the session must start on its commit.
	other := filepath.Join(f.scratch, "other")
	git(t, f.scratch, "clone", "-q", f.origin, other)
	writeFile(t, filepath.Join(other, "later.txt"), "later")
	git(t, other, "add", "-A")
	git(t, other, "commit", "-q", "-m", "later")
	git(t, other, "push", "-q")
	upstream := git(t, other, "rev-parse", "HEAD")
	f.plan(t, land(0))

	env, code, stderr := runMain(t, "--max", "1")
	if code != 0 || !env.OK {
		t.Fatalf("code %d, error %+v\n%s", code, env.Error, stderr)
	}
	starts := f.starts(t)
	if len(starts) == 0 {
		t.Fatal("no session started")
	}
	result := filepath.Join(env.Result.RunDir, "0001-implement-01_a-result.json")
	want := []string{"-p", "/af-impl .specs/01_a --no-merge --external-review --unattended --result " + result,
		"--output-format", "stream-json", "--verbose", "--permission-mode", "bypassPermissions", "--disallowedTools", "ScheduleWakeup,CronCreate"}
	if s := starts[0]; strings.Join(s.Argv, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("argv %q; want %q", s.Argv, want)
	}
	if cwd, _ := filepath.EvalSymlinks(starts[0].Cwd); cwd != realPath(t, f.root) {
		t.Errorf("the session ran in %s; want %s", starts[0].Cwd, f.root)
	}
	if s := starts[0]; s.WaitMS != "1800000" || s.Head != upstream || s.Branch != "specrun/01_a" {
		t.Errorf("wait %q, head %s on %q; want 1800000 and origin's %s on specrun/01_a", s.WaitMS, s.Head, s.Branch, upstream)
	}
}

// workCommit commits a file of its own on the branch checked out in dir and
// returns the commit.
func workCommit(t *testing.T, dir, name string) string {
	t.Helper()
	writeFile(t, filepath.Join(dir, name), name)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", name)
	return git(t, dir, "rev-parse", "HEAD")
}

// A step takes up the work branch that exists, here, on origin or both, at
// the tip that loses no commit of either.
func TestLoop_TakesUpAWorkBranchThatExists(t *testing.T) {
	for name, tc := range map[string]struct {
		setup func(t *testing.T, f *fixture) string // makes the branches and returns the tip to start on
	}{
		"on origin only": {func(t *testing.T, f *fixture) string {
			git(t, f.root, "switch", "-q", "-c", "specrun/01_a")
			tip := workCommit(t, f.root, "one.txt")
			git(t, f.root, "push", "-q", "origin", "specrun/01_a")
			git(t, f.root, "switch", "-q", "main")
			git(t, f.root, "branch", "-q", "-D", "specrun/01_a")
			git(t, f.root, "update-ref", "-d", "refs/remotes/origin/specrun/01_a")
			return tip
		}},
		"local only, one commit beyond the base": {func(t *testing.T, f *fixture) string {
			git(t, f.root, "switch", "-q", "-c", "specrun/01_a")
			tip := workCommit(t, f.root, "one.txt")
			git(t, f.root, "switch", "-q", "main")
			return tip
		}},
		"local and origin at the same commit": {func(t *testing.T, f *fixture) string {
			git(t, f.root, "switch", "-q", "-c", "specrun/01_a")
			tip := workCommit(t, f.root, "one.txt")
			git(t, f.root, "push", "-q", "origin", "specrun/01_a")
			git(t, f.root, "switch", "-q", "main")
			return tip
		}},
		"local one commit behind origin": {func(t *testing.T, f *fixture) string {
			git(t, f.root, "switch", "-q", "-c", "specrun/01_a")
			first := workCommit(t, f.root, "one.txt")
			tip := workCommit(t, f.root, "two.txt")
			git(t, f.root, "push", "-q", "origin", "specrun/01_a")
			git(t, f.root, "switch", "-q", "main")
			git(t, f.root, "branch", "-q", "-f", "specrun/01_a", first)
			return tip
		}},
		"local one commit ahead of origin": {func(t *testing.T, f *fixture) string {
			git(t, f.root, "switch", "-q", "-c", "specrun/01_a")
			workCommit(t, f.root, "one.txt")
			git(t, f.root, "push", "-q", "origin", "specrun/01_a")
			tip := workCommit(t, f.root, "two.txt")
			git(t, f.root, "switch", "-q", "main")
			return tip
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			tip := tc.setup(t, f)
			// The session does nothing and writes no result: the step stops
			// where it started.
			f.plan(t, map[string]any{"events": 1})
			_, _, stderr := runMain(t, "--max", "1")
			starts := f.starts(t)
			if len(starts) == 0 || starts[0].Head != tip || starts[0].Branch != "specrun/01_a" {
				t.Fatalf("starts %+v; want the session on specrun/01_a at %s\n%s", starts, tip, stderr)
			}
			if at := git(t, f.root, "rev-parse", "refs/heads/specrun/01_a"); at != tip {
				t.Errorf("specrun/01_a is at %s; want %s", at, tip)
			}
		})
	}
}

// A work branch whose local and origin's tips each hold a commit the other
// lacks stops the step before any session: neither can be taken up without
// losing a commit.
func TestLoop_StopsOnAWorkBranchThatDiverged(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	base := git(t, f.root, "rev-parse", "HEAD")
	git(t, f.root, "switch", "-q", "-c", "specrun/01_a")
	theirs := workCommit(t, f.root, "theirs.txt")
	git(t, f.root, "push", "-q", "origin", "specrun/01_a")
	git(t, f.root, "reset", "-q", "--hard", base)
	ours := workCommit(t, f.root, "ours.txt")
	git(t, f.root, "switch", "-q", "main")
	f.plan(t, land(0))

	env, code, stderr := runMain(t)
	r := env.Result
	if code != 1 || r == nil || r.Stopped == nil || !strings.HasPrefix(r.Stopped.Reason, "work branch diverged") {
		t.Fatalf("code %d, result %+v, error %+v; want a stop: work branch diverged\n%s", code, r, env.Error, stderr)
	}
	if !strings.Contains(r.Stopped.Reason, short(ours)) || !strings.Contains(r.Stopped.Reason, short(theirs)) {
		t.Errorf("reason %q; want both %s and %s named", r.Stopped.Reason, short(ours), short(theirs))
	}
	if n := len(f.starts(t)); n != 0 {
		t.Errorf("%d sessions; want none", n)
	}
}

// originTip is the commit origin's branch is at.
func (f *fixture) originTip(t *testing.T, branch string) string {
	t.Helper()
	return git(t, f.origin, "rev-parse", "refs/heads/"+branch)
}

// A session that ends without an error of its own and leaves no result, or
// one that is not valid against the published schema, stops the step: the
// repository alone does not say how the session ended.
func TestLoop_StopsWithoutAResultItCanRead(t *testing.T) {
	for name, tc := range map[string]struct {
		plan    map[string]any
		reason  string
		pointer string
	}{
		"writes no result file": {map[string]any{"events": 1, "actions": []string{"done", "push"}}, "no result", ""},
		"writes {}":             {map[string]any{"events": 1, "actions": []string{"done", "push"}, "raw_result": "{}"}, "invalid result", ""},
		"writes an outcome that is not one": {implementing(0, map[string]any{"outcome": "finished"}, "done", "push"),
			"invalid result", "/outcome"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			before := f.originTip(t, "main")
			f.plan(t, tc.plan)
			env, code, stderr := runMain(t)
			r := env.Result
			if code != 1 || r == nil || r.Stopped == nil || !strings.HasPrefix(r.Stopped.Reason, tc.reason) {
				t.Fatalf("code %d, result %+v, error %+v; want a stop: %s\n%s", code, r, env.Error, tc.reason, stderr)
			}
			if !strings.Contains(r.Stopped.Reason, "0001-implement-01_a-result.json") || !strings.Contains(r.Stopped.Reason, tc.pointer) {
				t.Errorf("reason %q; want the file and the pointer %q named", r.Stopped.Reason, tc.pointer)
			}
			if n := len(f.starts(t)); n != 1 {
				t.Errorf("%d sessions; want one", n)
			}
			if f.originTip(t, "main") != before {
				t.Error("origin's main moved")
			}
		})
	}
}

// A result that says the run did not finish stops the step with its outcome
// and its reason, and nothing is reviewed or merged.
func TestLoop_StopsOnAResultThatDidNotFinish(t *testing.T) {
	refusal := func(outcome, reason string) map[string]any {
		return map[string]any{"outcome": outcome, "reason": reason, "package": nil, "tasks": nil, "deviations": nil,
			"open_items": nil, "summary": nil, "run": nil}
	}
	parked := func(reason string) map[string]any {
		w := map[string]any{"outcome": "parked", "parked": map[string]any{"task": 1, "output": "FAIL TestX"}, "summary": nil, "run": nil}
		if reason != "" {
			w["reason"] = reason
		}
		return w
	}
	gateFailed := func(reason string) map[string]any {
		w := map[string]any{"outcome": "gate_failed", "gate": map[string]any{"verdict": "fail", "commands": []any{}}}
		if reason != "" {
			w["reason"] = reason
		}
		return w
	}
	const why = "the package does not validate"
	for name, tc := range map[string]struct {
		writes map[string]any
		reason string
	}{
		"refused_branch":        {refusal("refused_branch", why), "refused_branch: " + why},
		"refused_dependency":    {refusal("refused_dependency", why), "refused_dependency: " + why},
		"refused_dirty":         {refusal("refused_dirty", why), "refused_dirty: " + why},
		"refused_package":       {refusal("refused_package", why), "refused_package: " + why},
		"push_failed":           {map[string]any{"outcome": "push_failed", "reason": why, "pushed": false}, "push_failed: " + why},
		"parked":                {parked(""), "parked"},
		"parked with a reason":  {parked("r"), "parked: r"},
		"gate_failed":           {gateFailed(""), "gate_failed"},
		"gate_failed, a reason": {gateFailed("r"), "gate_failed: r"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			before := f.originTip(t, "main")
			f.plan(t, implementing(0, tc.writes, "done", "push"))
			env, code, stderr := runMain(t)
			r := env.Result
			if code != 1 || r == nil || r.Stopped == nil || r.Stopped.Reason != tc.reason {
				t.Fatalf("code %d, result %+v, error %+v; want a stop: %s\n%s", code, r, env.Error, tc.reason, stderr)
			}
			if n := len(f.starts(t)); n != 1 {
				t.Errorf("%d sessions; want one", n)
			}
			if f.originTip(t, "main") != before {
				t.Error("origin's main moved")
			}
		})
	}
}

// A step lands when the session leaves the base branch checked out and clean,
// HEAD moved and no task open, whatever the session's exit code; the loop then
// goes on to the next package.
func TestLoop_GoesOnWhenAPackageLandedWhateverTheExitCode(t *testing.T) {
	for _, exit := range []int{0, 1} {
		t.Run(fmt.Sprint("exit ", exit), func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			f.addPackage(t, "02_b", "02", "pending", "01")
			f.plan(t, land(exit))
			env, code, stderr := runMain(t)
			if code != 0 || env.Result == nil || strings.Join(env.Result.Landed, ",") != "01_a,02_b" || !env.Result.AllDone {
				t.Fatalf("code %d, result %+v, error %+v\n%s", code, env.Result, env.Error, stderr)
			}
			if got := specDirs(f.starts(t)); strings.Join(got, ",") != ".specs/01_a,.specs/02_b" {
				t.Errorf("sessions for %v", got)
			}
			if env.Summary != "specrun: every package is done, landed 2" {
				t.Errorf("summary %q", env.Summary)
			}
		})
	}
}

// A complete result is taken on the repository's word only: the work branch
// checked out, the tree clean, origin's work branch at HEAD and no task open,
// checked in that order. The first that fails stops the step, naming it, and
// nothing is reviewed.
func TestLoop_StopsAtTheFirstLandingCheckThatFails(t *testing.T) {
	for name, tc := range map[string]struct {
		actions []string
		reason  string
	}{
		"left on main with an untracked file":      {[]string{"done", "push", "switch_main", "dirty"}, "not on the work branch"},
		"an untracked file and an unpushed commit": {[]string{"done", "dirty"}, "working tree not clean"},
		"an unpushed commit and task 2 pending":    {[]string{"done_one"}, "work branch not pushed"},
		"task 2 pending":                           {[]string{"done_one", "push"}, "tasks still open"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			f.addPackage(t, "02_b", "02", "pending")
			// The session says it pushed a complete package: only the
			// repository says otherwise.
			f.plan(t, implementing(0, map[string]any{"pushed": true}, tc.actions...))
			env, code, _ := runMain(t)
			r := env.Result
			if code != 1 || env.OK || r == nil || r.Stopped == nil || r.Stopped.Reason != tc.reason {
				t.Fatalf("code %d, result %+v, error %+v; want a stop: %s", code, r, env.Error, tc.reason)
			}
			if r.Stopped.Kind != "implement" || r.Stopped.Subject != "01_a" || !strings.Contains(r.Stopped.Step, "implement-01_a") {
				t.Errorf("stopped %+v", r.Stopped)
			}
			if n := len(f.starts(t)); n != 1 {
				t.Errorf("%d sessions; want one", n)
			}
		})
	}
}

// A dropped task is work the package does not do: a package lands with one
// only when another task is done and its result carries an open item for
// what was left out, checked before anything is merged. A session that drops
// every task has implemented nothing.
func TestLoop_HoldsALandingToTheTasksItDropped(t *testing.T) {
	for name, tc := range map[string]struct {
		action string
		writes map[string]any
		reason string
	}{
		"every task dropped":                   {"drop", map[string]any{}, "no task done"},
		"task 2 dropped and no open item":      {"drop:2", map[string]any{}, "tasks dropped with no open item"},
		"task 2 dropped and an item tracks it": {"drop:2", map[string]any{"outcome": "complete_with_open_items", "open_items": []any{untestedItem("what task 2 left out")}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			before := f.originTip(t, "main")
			f.plan(t, implementing(0, tc.writes, tc.action, "push"))
			env, code, stderr := runMain(t, "--stop-on", "")
			r := env.Result
			if tc.reason == "" {
				if code != 0 || r == nil || strings.Join(r.Landed, ",") != "01_a" {
					t.Fatalf("code %d, result %+v, error %+v; want 01_a landed\n%s", code, r, env.Error, stderr)
				}
				return
			}
			if code != 1 || r == nil || r.Stopped == nil || r.Stopped.Reason != tc.reason || len(r.Landed) != 0 {
				t.Fatalf("code %d, result %+v, error %+v; want a stop: %s\n%s", code, r, env.Error, tc.reason, stderr)
			}
			if !strings.Contains(r.Stopped.Detail, "2") {
				t.Errorf("detail %q; want task 2 named", r.Stopped.Detail)
			}
			if f.originTip(t, "main") != before {
				t.Error("origin's main moved")
			}
			if lines := f.ledgerLines(t); len(lines) != 1 || lines[0]["outcome"] != "stopped" {
				t.Errorf("ledger %v; want one line, stopped", lines)
			}
		})
	}
}

// A package whose implementing session finished is reviewed by a session of
// its own before anything is merged, on the tip that session pushed.
func TestLoop_ReviewsACompletePackageBeforeItLands(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.plan(t, land(0))
	env, code, stderr := runMain(t, "--max", "1")
	if code != 0 {
		t.Fatalf("code %d, error %+v\n%s", code, env.Error, stderr)
	}
	s := f.starts(t)
	if got := modes(s); len(got) < 2 || got[0] != "implement" || got[1] != "review" {
		t.Fatalf("sessions %v; want the implementing session and its review first", got)
	}
	rd := env.Result.RunDir
	want := "/af-impl .specs/01_a --review --base main --findings " + filepath.Join(rd, "0001-implement-01_a-review-1.json") +
		" --result " + filepath.Join(rd, "0001-implement-01_a-review-1-result.json") +
		" --run-result " + filepath.Join(rd, "0001-implement-01_a-result.json")
	if got := s[1].prompt(); got != want {
		t.Errorf("review prompt %q; want %q", got, want)
	}
	if tip := git(t, f.origin, "rev-parse", "refs/heads/main^2"); s[1].Head != tip || s[1].Branch != "specrun/01_a" {
		t.Errorf("the review started at %s on %q; want the pushed tip %s on specrun/01_a", s[1].Head, s[1].Branch, tip)
	}
}

// A review session reads and changes nothing: one that moved HEAD, checked
// out another branch or left the tree dirty, or whose result is missing, not
// valid or a refusal, stops the step before any rework or merge.
func TestLoop_StopsWhenTheReviewCannotBeTaken(t *testing.T) {
	refused := func(outcome string) map[string]any {
		return map[string]any{"writes": map[string]any{"outcome": outcome, "reason": "r", "base": nil, "findings": nil, "discrimination": nil}}
	}
	for name, tc := range map[string]struct {
		review map[string]any
		reason string
	}{
		"commits a file":            {map[string]any{"actions": []string{"commit"}, "writes": map[string]any{}}, "review changed the repository"},
		"checks out main":           {map[string]any{"actions": []string{"switch_main"}, "writes": map[string]any{}}, "review changed the repository"},
		"leaves an untracked file":  {map[string]any{"actions": []string{"dirty"}, "writes": map[string]any{}}, "review changed the repository"},
		"writes no result":          {map[string]any{"events": 1}, "no review result"},
		"writes an outcome of none": {map[string]any{"writes": map[string]any{"outcome": "done"}}, "invalid review result"},
		"refused_open_tasks":        {refused("refused_open_tasks"), "review refused_open_tasks: r"},
		"refused_branch":            {refused("refused_branch"), "review refused_branch: r"},
		"refused_dirty":             {refused("refused_dirty"), "review refused_dirty: r"},
		"refused_package":           {refused("refused_package"), "review refused_package: r"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			before := f.originTip(t, "main")
			f.plans(t, map[string]any{"runs": []any{land(0)}, "review": []any{tc.review}})
			env, code, stderr := runMain(t)
			r := env.Result
			if code != 1 || r == nil || r.Stopped == nil || !strings.HasPrefix(r.Stopped.Reason, tc.reason) {
				t.Fatalf("code %d, result %+v, error %+v; want a stop: %s\n%s", code, r, env.Error, tc.reason, stderr)
			}
			if tc.reason == "invalid review result" && !strings.Contains(r.Stopped.Reason, "/outcome") {
				t.Errorf("reason %q; want the pointer /outcome named", r.Stopped.Reason)
			}
			if n := len(f.starts(t)); n != 2 {
				t.Errorf("%d sessions; want two", n)
			}
			if f.originTip(t, "main") != before {
				t.Error("origin's main moved")
			}
		})
	}
}

// pushFromClone is a script a fake session runs: it pushes a commit adding
// name to origin's main from a clone of its own, as a person working beside
// the loop would, and writes the commit to the file at.
func (f *fixture) pushFromClone(t *testing.T, name, at string) string {
	t.Helper()
	script := filepath.Join(f.scratch, "push-"+name+".sh")
	clone := filepath.Join(f.scratch, "clone-"+name)
	writeFile(t, script, fmt.Sprintf(`set -e
git clone -q '%s' '%s'
cd '%s'
echo other > '%s'
git add -A
git commit -q -m 'add %s'
git push -q origin HEAD:main
git rev-parse HEAD > '%s'
`, f.origin, clone, clone, name, name, at))
	return "script:" + script
}

// pushFromCloneNow pushes a commit adding name to origin's main from a clone
// of its own, at once.
func (f *fixture) pushFromCloneNow(t *testing.T, name string) {
	t.Helper()
	at := filepath.Join(f.scratch, "commit-"+name)
	cmd := exec.Command("sh", strings.TrimPrefix(f.pushFromClone(t, name, at), "script:"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// A clean review lands the work branch without a model: specrun merges it
// into the up-to-date base branch with the result's summary and run, gates
// the merged tree and verifies the evidence on it, pushes the base branch
// and deletes the work branch.
func TestLoop_LandsTheBranchOfACleanReview(t *testing.T) {
	f := newFixture(t)
	dir := f.addPackage(t, "01_a", "01", "pending")
	spec, err := afspec.LoadSpec(dir)
	if err != nil {
		t.Fatal(err)
	}
	otherAt := filepath.Join(f.scratch, "other-commit")
	run := map[string]any{"gate": map[string]any{"full": map[string]any{"runs": 2, "seconds": 41.5, "reused": 1},
		"task": map[string]any{"runs": 2, "seconds": 20, "reused": 0}, "baseline_full_seconds": 20.5, "last_full_seconds": 21},
		"open_items": map[string]any{"opened": map[string]any{}, "closed": map[string]any{}, "passed_on": map[string]any{}, "reclassified": map[string]any{}}}
	const summary = "## Tasks\n\n1. The first task, done.\n2. The second task, done."
	f.plan(t, implementing(0, map[string]any{"summary": summary, "run": run}, "done", f.pushFromClone(t, "OTHER.md", otherAt), "push"))

	env, code, stderr := runMain(t, "--max", "1")
	if code != 0 || env.Result == nil || strings.Join(env.Result.Landed, ",") != "01_a" {
		t.Fatalf("code %d, result %+v, error %+v\n%s", code, env.Result, env.Error, stderr)
	}
	c := f.originTip(t, "main")
	other, err := os.ReadFile(otherAt)
	if err != nil {
		t.Fatal(err)
	}
	reviewed := f.starts(t)[1].Head
	if parents := git(t, f.origin, "log", "-1", "--format=%P", c); parents != strings.TrimSpace(string(other))+" "+reviewed {
		t.Errorf("the merge's parents are %s; want the OTHER.md commit and the reviewed tip %s", parents, reviewed)
	}
	if subject := git(t, f.origin, "log", "-1", "--format=%s", c); subject != "Merge 01_a: "+spec.Title {
		t.Errorf("subject %q", subject)
	}
	body := git(t, f.origin, "log", "-1", "--format=%b", c)
	if !strings.Contains(body, summary) || !strings.Contains(body, "Reviews: 1, binding findings: [0]") {
		t.Errorf("body %q; want the summary and the review line", body)
	}
	var trailer map[string]any
	if err := json.Unmarshal([]byte(git(t, f.origin, "log", "-1", "--format=%(trailers:key=AF-Run,valueonly,unfold)", c)), &trailer); err != nil ||
		!reflect.DeepEqual(trailer, roundTrip(t, run)) {
		t.Errorf("trailer %v (%v); want %v", trailer, err, run)
	}
	if out := git(t, f.root, "ls-remote", "origin", "refs/heads/specrun/*"); out != "" {
		t.Errorf("origin still has %s", out)
	}
	if out := git(t, f.root, "branch", "--list", "specrun/*"); out != "" {
		t.Errorf("the repository still has %s", out)
	}
	var calls []string
	for _, h := range f.specaHeads(t) {
		calls = append(calls, h[0])
		if h[1] != c {
			t.Errorf("speca %s ran at %s; want the merge %s", h[0], h[1], c)
		}
	}
	if want := []string{".specs/01_a --gate full", "--verify-evidence --all"}; !slices.Equal(calls, want) {
		t.Errorf("speca calls %q; want %q", calls, want)
	}
}

// roundTrip is v as JSON reads it back.
func roundTrip(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// refuseOn installs a pre-receive hook in the fixture's origin that refuses
// every update of a ref the pattern matches, as a case pattern of sh, that
// the test of the hook holds: "delete" for a deletion, "any" for every
// update.
func (f *fixture) refuseOn(t *testing.T, pattern, which string) {
	t.Helper()
	test := `[ "$new" = 0000000000000000000000000000000000000000 ]`
	if which == "any" {
		test = "true"
	}
	hook := filepath.Join(f.origin, "hooks", "pre-receive")
	writeFile(t, hook, `#!/bin/sh
while read old new ref; do
	case "$ref" in
	`+pattern+`) if `+test+`; then echo "refused: $ref"; exit 1; fi ;;
	esac
done
exit 0
`)
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
}

// A work branch origin will not delete after the landing is kept, with a
// warning: the package landed all the same.
func TestLoop_KeepsAWorkBranchOriginWillNotDelete(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.refuseOn(t, "refs/heads/specrun/*", "delete")
	f.plan(t, land(0))
	env, code, stderr := runMain(t, "--max", "1")
	if code != 0 || env.Result == nil || strings.Join(env.Result.Landed, ",") != "01_a" {
		t.Fatalf("code %d, result %+v, error %+v\n%s", code, env.Result, env.Error, stderr)
	}
	found := false
	for _, w := range env.Warnings {
		found = found || w.Code == "work_branch_kept" && strings.Contains(w.Message, "specrun/01_a")
	}
	if !found {
		t.Errorf("warnings %+v; want work_branch_kept naming specrun/01_a", env.Warnings)
	}
	if lines := f.ledgerLines(t); len(lines) == 0 || lines[0]["outcome"] != "landed" {
		t.Errorf("ledger %v; want the package landed", lines)
	}
}

// A review's binding findings go to a rework, alone and in the review's
// order, on the work branch, and the branch is reviewed again after it.
func TestLoop_SendsBindingFindingsToAReworkAndReviewsAgain(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.plans(t, map[string]any{"runs": []any{land(0)},
		"review": []any{reviewing(reviewFinding("f3", true, "REQ-1.2"), reviewFinding("f2", false, "README.md"), reviewFinding("f1", true, "PATH-1")), reviewing()},
		"rework": []any{reworking(map[string]any{}, "commit", "push")}})
	env, code, stderr := runMain(t, "--max", "1")
	if code != 0 || env.Result == nil || strings.Join(env.Result.Landed, ",") != "01_a" {
		t.Fatalf("code %d, result %+v, error %+v\n%s", code, env.Result, env.Error, stderr)
	}
	s := f.starts(t)
	if got := modes(s); len(got) < 4 || strings.Join(got[:4], ",") != "implement,review,rework,review" {
		t.Fatalf("sessions %v; want implement, review, rework, review", got)
	}
	rd := env.Result.RunDir
	findings := filepath.Join(rd, "0001-implement-01_a-rework-1-findings.json")
	want := "/af-impl .specs/01_a --rework " + findings + " --base main --unattended --result " + filepath.Join(rd, "0001-implement-01_a-rework-1.json")
	if got := s[2].prompt(); got != want {
		t.Errorf("rework prompt %q; want %q", got, want)
	}
	if s[2].Branch != "specrun/01_a" {
		t.Errorf("the rework started on %q; want specrun/01_a", s[2].Branch)
	}
	got := findingsIn(t, findings)
	if strings.Join(ids(got), ",") != "f3,f1" || got[0]["criterion"] != "REQ-1.2" || got[1]["criterion"] != "PATH-1" {
		t.Errorf("the rework's findings %v; want f3 and f1, the binding ones, in the review's order", got)
	}
	if !strings.Contains(s[3].prompt(), "0001-implement-01_a-review-2.json") {
		t.Errorf("second review prompt %q; want round 2", s[3].prompt())
	}
}

// A review that still finds after --rework-rounds reworks, or a rework that
// failed a finding, leaves the review unresolved: the step stops without a
// merge, naming what is unresolved and the work branch origin keeps.
func TestLoop_StopsWhenFindingsOutlastTheReworkRounds(t *testing.T) {
	r1 := reviewing(reviewFinding("f1", true, "REQ-1.1"), reviewFinding("f2", false, "README.md"), reviewFinding("f3", true, "REQ-1.2"))
	r2 := reviewing(reviewFinding("f4", true, "REQ-1.3"))
	r3 := reviewing(reviewFinding("f5", true, "PATH-1"), reviewFinding("f6", false, "README.md"))
	fixed := reworking(map[string]any{}, "commit", "push")
	failed := reworking(map[string]any{"outcome": "rework_failed", "replies": []any{
		map[string]any{"id": "f1", "action": "fixed", "text": "fixed", "commit": strings.Repeat("a", 40)},
		map[string]any{"id": "f3", "action": "failed", "text": "the fix broke REQ-1.1"}}})
	for name, tc := range map[string]struct {
		rounds   string
		reviews  []any
		rework   map[string]any
		modes    string
		criteria map[string]string // the findings the stop names, by id
	}{
		"two rounds and three reviews": {"2", []any{r1, r2, r3}, fixed, "implement,review,rework,review,rework,review", map[string]string{"f5": "PATH-1"}},
		"one round and two reviews":    {"1", []any{r1, r2}, fixed, "implement,review,rework,review", map[string]string{"f4": "REQ-1.3"}},
		"no round and one review":      {"0", []any{r1}, fixed, "implement,review", map[string]string{"f1": "REQ-1.1", "f3": "REQ-1.2"}},
		"a rework that failed":         {"2", []any{r1}, failed, "implement,review,rework", map[string]string{"f3": "REQ-1.2"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			before := f.originTip(t, "main")
			f.plans(t, map[string]any{"runs": []any{land(0)}, "review": tc.reviews, "rework": []any{tc.rework}})
			env, code, stderr := runMain(t, "--max", "1", "--rework-rounds", tc.rounds)
			r := env.Result
			if code != 1 || r == nil || r.Stopped == nil || r.Stopped.Reason != "review unresolved" {
				t.Fatalf("code %d, result %+v, error %+v; want a stop: review unresolved\n%s", code, r, env.Error, stderr)
			}
			got := map[string]string{}
			for _, sf := range r.Stopped.Findings {
				got[sf.ID] = sf.Criterion
				if sf.Text != "the finding "+sf.ID {
					t.Errorf("finding %s says %q; want its text", sf.ID, sf.Text)
				}
			}
			if !reflect.DeepEqual(got, tc.criteria) {
				t.Errorf("the stop names %+v; want %v", r.Stopped.Findings, tc.criteria)
			}
			if r.Stopped.Branch != "specrun/01_a" {
				t.Errorf("the stop names the branch %q; want specrun/01_a", r.Stopped.Branch)
			}
			s := f.starts(t)
			if got := strings.Join(modes(s), ","); got != tc.modes {
				t.Errorf("sessions %s; want %s", got, tc.modes)
			}
			if f.originTip(t, "main") != before {
				t.Error("origin's main moved")
			}
			reviews := startsOf(s, "review")
			if tip := f.originTip(t, "specrun/01_a"); tip != reviews[len(reviews)-1].Head {
				t.Errorf("origin's specrun/01_a is at %s; want the last reviewed tip %s", tip, reviews[len(reviews)-1].Head)
			}
			if tc.rounds == "0" {
				l := f.ledgerLines(t)[0]
				sessions, _ := l["sessions"].([]any)
				if l["outcome"] != "stopped" || l["review_rounds"] != 1.0 || fmt.Sprint(l["binding_findings"]) != "[2]" || l["rework_rounds"] != 0.0 || len(sessions) != 2 {
					t.Errorf("ledger line %v; want stopped, review_rounds 1, binding_findings [2], rework_rounds 0 and two sessions", l)
				}
			}
		})
	}
}

// A rework whose result cannot be taken, or that left the repository other
// than pushed and clean on the work branch, stops the step before another
// review and before any merge.
func TestLoop_StopsWhenTheReworkCannotBeTaken(t *testing.T) {
	declined := []any{map[string]any{"id": "f1", "action": "declined", "text": "not a defect"}}
	unchanged := map[string]any{"outcome": "nothing_changed", "replies": declined}
	for name, tc := range map[string]struct {
		rework map[string]any
		reason string
	}{
		"push_failed": {reworking(map[string]any{"outcome": "push_failed", "reason": "remote rejected"}, "commit"), "rework push_failed: remote rejected"},
		"refused_open_tasks": {reworking(map[string]any{"outcome": "refused_open_tasks", "reason": "task 2 is pending", "replies": nil, "open_items": nil}),
			"rework refused_open_tasks: task 2 is pending"},
		"no result":                          {map[string]any{"events": 1}, "no rework result"},
		"an outcome of none":                 {reworking(map[string]any{"outcome": "finished"}), "invalid rework result"},
		"reworked, an untracked file":        {reworking(map[string]any{}, "commit", "push", "dirty"), "working tree not clean"},
		"nothing_changed, an untracked file": {reworking(unchanged, "dirty"), "working tree not clean"},
		"reworked, a commit not pushed":      {reworking(map[string]any{"pushed": true}, "commit"), "work branch not pushed"},
		"nothing_changed, a commit unpushed": {reworking(unchanged, "commit"), "work branch not pushed"},
		"reworked, on main":                  {reworking(map[string]any{}, "commit", "push", "switch_main"), "not on the work branch"},
		"nothing_changed, on main":           {reworking(unchanged, "switch_main"), "not on the work branch"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			before := f.originTip(t, "main")
			f.plans(t, map[string]any{"runs": []any{land(0)}, "review": []any{reviewing(reviewFinding("f1", true, "REQ-1.1"))}, "rework": []any{tc.rework}})
			env, code, stderr := runMain(t, "--max", "1")
			r := env.Result
			if code != 1 || r == nil || r.Stopped == nil || !strings.HasPrefix(r.Stopped.Reason, tc.reason) {
				t.Fatalf("code %d, result %+v, error %+v; want a stop: %s\n%s", code, r, env.Error, tc.reason, stderr)
			}
			if tc.reason == "invalid rework result" && !strings.Contains(r.Stopped.Reason, "/outcome") {
				t.Errorf("reason %q; want the pointer /outcome named", r.Stopped.Reason)
			}
			if got := strings.Join(modes(f.starts(t)), ","); got != "implement,review,rework" {
				t.Errorf("sessions %s; want implement, review, rework", got)
			}
			if f.originTip(t, "main") != before {
				t.Error("origin's main moved")
			}
		})
	}
}

// A merge of the work branch that conflicts is aborted and goes back to a
// rework as a binding finding naming the conflicting paths, counted as a
// round; the rework rebases the branch, and it is reviewed again.
func TestLoop_SendsAMergeConflictToARework(t *testing.T) {
	for name, rounds := range map[string]string{"a round left": "1", "no round left": "0"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			readme := filepath.Join(f.scratch, "readme.sh")
			writeFile(t, readme, "set -e\necho 'the work branch' > README.md\ngit add README.md\ngit commit -q -m 'change README.md'\n")
			rebase := filepath.Join(f.scratch, "rebase.sh")
			writeFile(t, rebase, `set -e
git fetch -q origin main
if ! git rebase -q origin/main >&2; then
	echo both > README.md
	git add README.md
	GIT_EDITOR=true git rebase --continue >&2
fi
git push -q --force-with-lease origin HEAD
`)
			otherAt := filepath.Join(f.scratch, "other-commit")
			f.plans(t, map[string]any{
				"runs":   []any{implementing(0, map[string]any{}, "done", "script:"+readme, f.pushFromClone(t, "README.md", otherAt), "push")},
				"rework": []any{reworking(map[string]any{}, "script:"+rebase)}})
			env, code, stderr := runMain(t, "--max", "1", "--rework-rounds", rounds)
			r := env.Result
			if rounds == "0" {
				if code != 1 || r == nil || r.Stopped == nil || r.Stopped.Reason != "review unresolved" ||
					strings.Join(ids(r.Stopped.Findings), ",") != "conflict-1" || !strings.Contains(r.Stopped.Findings[0].Text, "README.md") {
					t.Fatalf("code %d, result %+v, error %+v; want review unresolved on conflict-1 naming README.md\n%s", code, r, env.Error, stderr)
				}
				if main := git(t, f.root, "rev-parse", "main"); main != f.originTip(t, "main") {
					t.Errorf("the local main is at %s; want origin's", main)
				}
				if st := git(t, f.root, "status", "--porcelain"); st != "" {
					t.Errorf("the tree holds %q; want the merge aborted", st)
				}
				return
			}
			if code != 0 || r == nil || strings.Join(r.Landed, ",") != "01_a" {
				t.Fatalf("code %d, result %+v, error %+v; want the package landed\n%s", code, r, env.Error, stderr)
			}
			s := f.starts(t)
			if got := modes(s); len(got) < 4 || strings.Join(got[:4], ",") != "implement,review,rework,review" || s[2].Branch != "specrun/01_a" {
				t.Fatalf("sessions %v, the rework on %q; want implement, review, rework on specrun/01_a, review", got, s[2].Branch)
			}
			got := findingsIn(t, filepath.Join(r.RunDir, "0001-implement-01_a-rework-1-findings.json"))
			if len(got) != 1 || got[0]["source"] != "conflict" || got[0]["binding"] != true || !strings.Contains(fmt.Sprint(got[0]["text"]), "README.md") {
				t.Errorf("the rework's findings %v; want one binding conflict naming README.md", got)
			}
		})
	}
}

// A merged tree whose full gate does not pass, or whose evidence fails or
// cannot be checked while a package requires it, is undone and goes back to
// a rework as a binding gate finding holding what the check said, counted
// as a round.
func TestLoop_SendsARedMergedTreeToARework(t *testing.T) {
	twoFailing := map[string]any{"verdict": "fail", "flaky": []any{}, "packages": []any{
		map[string]any{"spec_dir": ".specs/01_a", "spec_id": "01", "verdict": "fail", "tasks": []any{
			map[string]any{"id": 1, "evidence": []any{map[string]any{"covers": "REQ-1.1", "tests": []any{
				map[string]any{"test": "./a:TestY", "status": "fail"},
				map[string]any{"test": "./b:TestZ", "status": "fail"}}}}}}}}}
	for name, tc := range map[string]struct {
		gate     func(f *fixture, t *testing.T) string // the first --gate full
		evidence func(f *fixture, t *testing.T) string // the first --verify-evidence --all
		check    string
		lines    []string // each on a line of its own in the finding's output
	}{
		"the full gate fails": {func(f *fixture, t *testing.T) string { return f.gateAnswer(t, "fail", "FAIL TestX") }, nil,
			"--gate full", []string{"FAIL TestX"}},
		"the full gate does not run": {func(f *fixture, t *testing.T) string { return f.gateAnswer(t, "not_run", "linter not found") }, nil,
			"--gate full", []string{"linter not found"}},
		"the evidence fails": {nil, func(f *fixture, t *testing.T) string { return f.answering(t, twoFailing) },
			"--verify-evidence --all", []string{"./a:TestY is fail", "./b:TestZ is fail"}},
		"the evidence cannot be checked": {nil, func(f *fixture, t *testing.T) string {
			return f.answering(t, map[string]any{"verdict": "not_run", "reason": "the tests could not be run", "packages": []any{}, "flaky": []any{}})
		}, "--verify-evidence --all", []string{"the tests could not be run"}},
	} {
		for _, rounds := range []string{"1", "0"} {
			t.Run(name+", rounds "+rounds, func(t *testing.T) {
				f := newFixture(t)
				f.requireEvidence(t, f.addPackage(t, "01_a", "01", "pending"))
				before := f.originTip(t, "main")
				gate, evidence := f.gateAnswer(t, "pass", ""), f.answering(t, passes)
				if tc.gate != nil {
					gate = f.onFirstCall("gate", tc.gate(f, t), gate)
				}
				if tc.evidence != nil {
					evidence = f.onFirstCall("evidence", tc.evidence(f, t), evidence)
				}
				f.fakeGate(t, gate)
				f.fakeSpeca(t, evidence)
				f.plans(t, map[string]any{"runs": []any{land(0)}, "rework": []any{reworking(map[string]any{}, "commit", "push")}})
				env, code, stderr := runMain(t, "--max", "1", "--rework-rounds", rounds)
				r := env.Result
				if rounds == "0" {
					if code != 1 || r == nil || r.Stopped == nil || r.Stopped.Reason != "review unresolved" ||
						strings.Join(ids(r.Stopped.Findings), ",") != "gate-1" || !strings.Contains(r.Stopped.Findings[0].Text, tc.check) {
						t.Fatalf("code %d, result %+v, error %+v; want review unresolved on gate-1 naming %s\n%s", code, r, env.Error, tc.check, stderr)
					}
					if f.originTip(t, "main") != before || git(t, f.root, "rev-parse", "main") != before {
						t.Error("main moved here or on origin; want the merge undone")
					}
					return
				}
				if code != 0 || r == nil || strings.Join(r.Landed, ",") != "01_a" {
					t.Fatalf("code %d, result %+v, error %+v; want the package landed after a rework\n%s", code, r, env.Error, stderr)
				}
				if got := modes(f.starts(t)); len(got) < 4 || strings.Join(got[2:4], ",") != "rework,review" {
					t.Errorf("sessions %v; want a rework and a review after the first", got)
				}
				got := findingsIn(t, filepath.Join(r.RunDir, "0001-implement-01_a-rework-1-findings.json"))
				if len(got) != 1 || got[0]["source"] != "gate" || got[0]["binding"] != true {
					t.Fatalf("the rework's findings %v; want one binding gate finding", got)
				}
				lines := strings.Split(fmt.Sprint(got[0]["output"]), "\n")
				for _, want := range tc.lines {
					n := 0
					for _, l := range lines {
						if strings.Contains(l, want) {
							n++
							for _, other := range tc.lines {
								if other != want && strings.Contains(l, other) {
									t.Errorf("line %q holds both %q and %q; want each on its own", l, want, other)
								}
							}
						}
					}
					if n == 0 {
						t.Errorf("output %q; want %q in it", got[0]["output"], want)
					}
				}
			})
		}
	}
}

// A push of the base branch that origin refuses is answered once: specrun
// takes origin's base branch, merges again, checks the new merged tree
// again and pushes; a second refusal stops the step with the base branch at
// origin's.
func TestLoop_MergesAgainWhenOriginRefusesThePush(t *testing.T) {
	t.Run("once", func(t *testing.T) {
		f := newFixture(t)
		f.addPackage(t, "01_a", "01", "pending")
		otherAt := filepath.Join(f.scratch, "other-commit")
		push := strings.TrimPrefix(f.pushFromClone(t, "OTHER.md", otherAt), "script:")
		pass := f.gateAnswer(t, "pass", "")
		f.fakeGate(t, f.onFirstCall("gate", "sh '"+push+"' >&2\n"+pass, pass))
		f.fakeSpeca(t, f.answering(t, passes))
		f.plan(t, land(0))
		env, code, stderr := runMain(t, "--max", "1")
		if code != 0 || env.Result == nil || strings.Join(env.Result.Landed, ",") != "01_a" {
			t.Fatalf("code %d, result %+v, error %+v\n%s", code, env.Result, env.Error, stderr)
		}
		c := f.originTip(t, "main")
		other, err := os.ReadFile(otherAt)
		if err != nil {
			t.Fatal(err)
		}
		reviewed := startsOf(f.starts(t), "review")[0].Head
		if parents := git(t, f.origin, "log", "-1", "--format=%P", c); parents != strings.TrimSpace(string(other))+" "+reviewed {
			t.Errorf("the merge's parents are %s; want the OTHER.md commit and the reviewed tip %s", parents, reviewed)
		}
		var gates, checks [][2]string
		for _, h := range f.specaHeads(t) {
			switch h[0] {
			case ".specs/01_a --gate full":
				gates = append(gates, h)
			case "--verify-evidence --all":
				checks = append(checks, h)
			}
		}
		if len(gates) != 2 || len(checks) != 2 || gates[1][1] != c || checks[1][1] != c {
			t.Errorf("gates %v, evidence checks %v; want two of each, the second at the landed merge %s", gates, checks, c)
		}
	})
	t.Run("twice", func(t *testing.T) {
		f := newFixture(t)
		f.addPackage(t, "01_a", "01", "pending")
		f.refuseOn(t, "refs/heads/main", "any")
		f.plan(t, land(0))
		env, code, stderr := runMain(t, "--max", "1")
		r := env.Result
		if code != 1 || r == nil || r.Stopped == nil || !strings.HasPrefix(r.Stopped.Reason, "push failed") || !strings.Contains(r.Stopped.Reason, "refused: refs/heads/main") {
			t.Fatalf("code %d, result %+v, error %+v; want a stop: push failed, with git's message\n%s", code, r, env.Error, stderr)
		}
		if main := git(t, f.root, "rev-parse", "main"); main != f.originTip(t, "main") {
			t.Errorf("the local main is at %s; want origin's", main)
		}
	})
}

// --max N ends the loop once N packages have landed in this run.
func TestLoop_EndsAfterMaxPackagesLanded(t *testing.T) {
	for _, n := range []int{1, 2, 5} {
		t.Run(fmt.Sprint("max ", n), func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			f.addPackage(t, "02_b", "02", "pending")
			f.addPackage(t, "03_c", "03", "pending")
			f.plan(t, land(0))
			env, code, _ := runMain(t, "--max", fmt.Sprint(n))
			want := min(n, 3)
			if code != 0 || env.Result == nil || len(env.Result.Landed) != want || env.Result.AllDone != (want == 3) {
				t.Fatalf("code %d, result %+v, error %+v; want %d landed", code, env.Result, env.Error, want)
			}
			if got := len(specDirs(f.starts(t))); got != want {
				t.Errorf("%d package sessions; want %d", got, want)
			}
		})
	}
}

// A base branch that cannot be switched to or pulled, or a missing claude,
// stops specrun before any session and changes nothing. A base branch that
// diverged from origin's is diagnosed, with the command that puts it back.
func TestLoop_StopsBeforeASessionWhenThePreflightFails(t *testing.T) {
	for name, tc := range map[string]struct {
		setup   func(t *testing.T, f *fixture)
		says    string
		cause   string // what the diagnosis finds, when there is one
		recover string // the first recovery step's command
	}{
		"a local main that diverged from origin": {func(t *testing.T, f *fixture) {
			other := filepath.Join(f.scratch, "other")
			git(t, f.scratch, "clone", "-q", f.origin, other)
			writeFile(t, filepath.Join(other, "README.md"), "theirs\n")
			git(t, other, "commit", "-q", "-am", "theirs")
			git(t, other, "push", "-q")
			writeFile(t, filepath.Join(f.root, "README.md"), "ours\n")
			f.commit(t, "ours")
		}, "git pull", "have diverged", "git reset --hard origin/main"},
		"a diverged main, started on another branch": {func(t *testing.T, f *fixture) {
			other := filepath.Join(f.scratch, "other")
			git(t, f.scratch, "clone", "-q", f.origin, other)
			writeFile(t, filepath.Join(other, "README.md"), "theirs\n")
			git(t, other, "commit", "-q", "-am", "theirs")
			git(t, other, "push", "-q")
			writeFile(t, filepath.Join(f.root, "README.md"), "ours\n")
			f.commit(t, "ours")
			git(t, f.root, "switch", "-q", "-c", "elsewhere")
		}, "git pull", "have diverged", "git branch -f main origin/main"},
		"a dirty tree on another branch": {func(t *testing.T, f *fixture) {
			git(t, f.root, "switch", "-q", "-c", "other")
			writeFile(t, filepath.Join(f.root, "README.md"), "other\n")
			f.commit(t, "other")
			writeFile(t, filepath.Join(f.root, "README.md"), "uncommitted\n")
		}, "not clean", "the working tree on other has uncommitted changes (README.md)", "git status"},
		"no claude on PATH": {func(t *testing.T, f *fixture) {
			f.setenv("PATH", strings.Join(slices.DeleteFunc(filepath.SplitList(os.Getenv("PATH")), func(d string) bool {
				return exists(filepath.Join(d, "claude"))
			}), string(os.PathListSeparator)))
		}, "claude", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			f.plan(t, land(0))
			tc.setup(t, f)
			head, status := git(t, f.root, "rev-parse", "HEAD"), git(t, f.root, "status", "--porcelain")
			branch := git(t, f.root, "branch", "--show-current")
			env, code, _ := runMain(t)
			if code != 1 || env.Error == nil || env.Error.Stage != "preflight" || !strings.Contains(env.Error.Message, tc.says) {
				t.Fatalf("code %d, error %+v; want stage preflight saying %q", code, env.Error, tc.says)
			}
			if tc.recover != "" {
				rec := env.Result.Recovery
				if !strings.Contains(env.Error.Message, tc.cause) || len(rec) != 2 || rec[0].Run != tc.recover || !rec[0].Decide {
					t.Errorf("message %q, recovery %+v; want %q named and %q first", env.Error.Message, rec, tc.cause, tc.recover)
				}
			}
			if len(f.starts(t)) != 0 {
				t.Error("a session was started")
			}
			if git(t, f.root, "rev-parse", "HEAD") != head || git(t, f.root, "status", "--porcelain") != status ||
				git(t, f.root, "branch", "--show-current") != branch {
				t.Error("the repository changed")
			}
			if exists(filepath.Join(f.state, "agent-fox", "specrun")) {
				t.Error("a state file was written")
			}
		})
	}
}

// Without git on PATH specrun stops before anything, saying so.
func TestLoop_StopsWithoutGit(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.plan(t, land(0))
	f.setenv("PATH", fakeBin(t))
	env, code, _ := runMain(t)
	if code != 1 || env.Error == nil || env.Error.Stage != "preflight" || !strings.Contains(env.Error.Message, "git") {
		t.Errorf("code %d, error %+v; want stage preflight naming git", code, env.Error)
	}
	if len(f.starts(t)) != 0 {
		t.Error("a session was started")
	}
}

// handoffFixture is a repository with 01 finished, handing H-1 to 02, and 02
// open; with taken, 02's first task takes it.
func handoffFixture(t *testing.T, taken bool) *fixture {
	t.Helper()
	f := newFixture(t)
	one := f.addPackage(t, "01_a", "01", "done")
	two := f.addPackage(t, "02_b", "02", "pending", "01")
	editJSON(t, filepath.Join(one, "requirements.json"), func(m map[string]any) {
		m["handoffs"] = []any{map[string]any{"id": "H-1", "what": "after-landing hooks", "to": "02", "criteria": []any{"REQ-1.1"}}}
	})
	if taken {
		editJSON(t, filepath.Join(two, "tasks.json"), func(m map[string]any) {
			m["tasks"].([]any)[0].(map[string]any)["takes_handoffs"] = []any{"01:H-1"}
		})
	}
	f.commit(t, "handoffs")
	git(t, f.root, "push", "-q")
	f.plan(t, land(0))
	return f
}

// With --strict-handoffs a package that leaves an inbound handoff untaken is
// not started: the loop stops, naming it; a dry run says it would.
func TestLoop_StrictHandoffsStopBeforeAPackageThatDoesNotTakeOne(t *testing.T) {
	for name, tc := range map[string]struct {
		taken bool
		argv  []string
		env   map[string]string
		stop  bool
	}{
		"no flag":                      {false, nil, nil, false},
		"--strict-handoffs, untaken":   {false, []string{"--strict-handoffs"}, nil, true},
		"--strict-handoffs, taken":     {true, []string{"--strict-handoffs"}, nil, false},
		"SPECRUN_STRICT_HANDOFFS=true": {false, nil, map[string]string{"SPECRUN_STRICT_HANDOFFS": "true"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := handoffFixture(t, tc.taken)
			for k, v := range tc.env {
				f.setenv(k, v)
			}
			env, code, _ := runMain(t, append(tc.argv, "--max", "1")...)
			started := specDirs(f.starts(t))
			if !tc.stop {
				if code != 0 || strings.Join(started, ",") != ".specs/02_b" {
					t.Errorf("code %d, sessions %v; want 02 started", code, started)
				}
				return
			}
			s := env.Result.Stopped
			if code != 1 || len(started) != 0 || s == nil || !strings.HasPrefix(s.Reason, "package does not validate") ||
				!strings.Contains(s.Reason, "handoff_not_taken") || !strings.Contains(s.Reason, "01:H-1") {
				t.Errorf("code %d, sessions %v, stopped %+v; want a stop naming the untaken handoff and no session", code, started, s)
			}
		})
	}

	f := handoffFixture(t, false)
	env, code, _ := runMain(t, "--dry-run", "--strict-handoffs")
	if code != 0 || len(f.starts(t)) != 0 || !slices.ContainsFunc(env.Result.WouldStop, func(s StopIssue) bool {
		return s.SpecDir == ".specs/02_b" && strings.Contains(s.Reason, "01:H-1")
	}) {
		t.Errorf("code %d, would_stop %+v; want 02 named, nothing started", code, env.Result.WouldStop)
	}
}

// A session that ended in an error and left its package unfinished stops the
// loop with the error it ended with, not with the landing check the error
// happened to leave failing; an API error is reported as retryable. A session
// that ended in an error after its package landed has landed.
func TestLoop_StopsWithTheErrorASessionEndedWith(t *testing.T) {
	const cloudflare = "Failed to authenticate. API Error: 403 Attention Required! | Cloudflare"
	for name, tc := range map[string]struct {
		session   map[string]any
		reason    string
		category  string
		retryable bool
	}{
		"an API error on the feature branch": {
			map[string]any{"events": 1, "actions": []string{"branch", "done"}, "result": cloudflare, "is_error": true, "api_status": 403},
			"the session ended with an API error (403): " + cloudflare, "api", true},
		"an API error that changed nothing": {
			map[string]any{"events": 1, "result": "", "is_error": true, "api_status": 529},
			"the session ended with an API error (529)", "api", true},
		"another error, its first line": {
			map[string]any{"events": 1, "actions": []string{"branch", "done"}, "result": "Reached max turns\nmore", "is_error": true},
			"the session ended with an error: Reached max turns", "input", false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			f.plan(t, tc.session)
			env, code, stderr := runMain(t)
			r := env.Result
			if code != 1 || r == nil || r.Stopped == nil || r.Stopped.Reason != tc.reason {
				t.Fatalf("code %d, result %+v, error %+v; want a stop: %s\n%s", code, r, env.Error, tc.reason, stderr)
			}
			if e := env.Error; e.Stage != "session" || e.Category != tc.category || e.Retryable != tc.retryable {
				t.Errorf("error %+v; want stage session, category %s, retryable %t", e, tc.category, tc.retryable)
			}
		})
	}
	t.Run("an API error after the package landed", func(t *testing.T) {
		f := newFixture(t)
		f.addPackage(t, "01_a", "01", "pending")
		session := land(1)
		session["result"], session["is_error"], session["api_status"] = cloudflare, true, 403
		f.plan(t, session)
		env, code, stderr := runMain(t)
		if code != 0 || env.Result == nil || strings.Join(env.Result.Landed, ",") != "01_a" {
			t.Fatalf("code %d, result %+v, error %+v; want the package landed\n%s", code, env.Result, env.Error, stderr)
		}
	})
}

// A package lands only once speca has verified the evidence of every package
// on the merged tree, whether or not the package requires evidence itself:
// one call, after the full gate and before the ledger line, whose verdict
// goes on the line.
func TestLoop_VerifiesTheEvidenceOfAPackageBeforeItLands(t *testing.T) {
	for name, required := range map[string]bool{"a package with a contract hash": true, "a package without": false} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			dir := f.addPackage(t, "01_a", "01", "pending")
			if required {
				f.requireEvidence(t, dir)
			}
			f.fakeSpeca(t, f.answering(t, passes))
			f.plan(t, land(0))
			env, code, stderr := runMain(t)
			if code != 0 || env.Result == nil || strings.Join(env.Result.Landed, ",") != "01_a" {
				t.Fatalf("code %d, result %+v, error %+v\n%s", code, env.Result, env.Error, stderr)
			}
			lines, calls := f.landedLines(t), f.specaCalls(t)
			if len(lines) != 1 || lines[0]["subject"] != "01_a" {
				t.Fatalf("landed lines %v; want one, of 01_a", lines)
			}
			if lines[0]["evidence"] != "pass" {
				t.Errorf("the line's evidence is %v; want pass", lines[0]["evidence"])
			}
			want := realPath(t, f.root) + "\t--verify-evidence --all\tafter-session ledger-unwritten\t"
			if len(calls) != 2 || !strings.HasPrefix(calls[1], want) {
				t.Errorf("speca calls %q; want the gate, then %q", calls, want)
			}
		})
	}
}

// Evidence that does not hold on the merged tree, with no rework round
// left, leaves the review unresolved: the stop names, with its package, each
// test that is not pass and each task that could not be verified, or the
// reason the flaky tests gave, and the package is not recorded as landed.
func TestLoop_StopsWhenTheEvidenceDoesNotHoldAndNoRoundIsLeft(t *testing.T) {
	budget := "5 tests are flaky, more than 3: ./a:T1, ./a:T2, ./a:T3, ./b:T4, ./b:T5"
	tooFlaky := maps.Clone(passes)
	tooFlaky["verdict"], tooFlaky["reason"] = "fail", budget
	elsewhere := map[string]any{"verdict": "fail", "flaky": []any{}, "packages": []any{
		map[string]any{"spec_dir": ".specs/05_x", "spec_id": "05", "verdict": "fail", "tasks": []any{
			map[string]any{"id": 1, "evidence": []any{map[string]any{"covers": "REQ-1.1", "tests": []any{
				map[string]any{"test": "./a:TestX", "status": "fail"},
				map[string]any{"test": "./a:TestEnv", "status": "environment", "environment": "cluster", "record": "missing"}}}}}}}}}
	for name, tc := range map[string]struct {
		check map[string]any
		says  []string
	}{
		"a failing test and an unverified task": {fails,
			[]string{".specs/05_x: ./a:TestX is fail (task 2, REQ-1.1)", ".specs/06_y: task 1 is unverified (forced)"}},
		"too many flaky tests":                           {tooFlaky, []string{budget}},
		"a failing test beside a test of an environment": {elsewhere, []string{".specs/05_x: ./a:TestX is fail (task 1, REQ-1.1)"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.requireEvidence(t, f.addPackage(t, "01_a", "01", "pending"))
			f.addPackage(t, "02_b", "02", "pending")
			f.fakeSpeca(t, f.answering(t, tc.check))
			f.plan(t, land(0))
			env, code, _ := runMain(t, "--rework-rounds", "0")
			r := env.Result
			if code != 1 || env.OK || r == nil || r.Stopped == nil || r.Stopped.Reason != "review unresolved" {
				t.Fatalf("code %d, result %+v, error %+v; want a stop: review unresolved", code, r, env.Error)
			}
			for _, text := range []string{r.Stopped.Detail, env.Error.Message} {
				for _, want := range tc.says {
					if !strings.Contains(text, want) {
						t.Errorf("the stop says %q; want %q in it", text, want)
					}
				}
				if strings.Contains(text, "TestY") || strings.Contains(text, "TestEnv") {
					t.Errorf("the stop says %q; want no test that passes, and none of an environment, in it", text)
				}
			}
			if lines := f.landedLines(t); len(lines) != 0 || len(r.Landed) != 0 {
				t.Errorf("landed lines %v, landed %v; want none", lines, r.Landed)
			}
			if got := modes(f.starts(t)); strings.Join(got, ",") != "implement,review" {
				t.Errorf("sessions %v; want the package's and its review", got)
			}
		})
	}
}

// A landing whose check finds no package that requires evidence is recorded
// without an evidence verdict, and the loop goes on.
func TestLoop_LandsWithoutEvidenceWhenNoPackageRequiresIt(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.addPackage(t, "02_b", "02", "pending")
	f.fakeSpeca(t, f.answering(t, noneRequired))
	f.plan(t, land(0), land(0))
	env, code, stderr := runMain(t)
	if code != 0 || env.Result == nil || strings.Join(env.Result.Landed, ",") != "01_a,02_b" {
		t.Fatalf("code %d, result %+v, error %+v; want both packages landed\n%s", code, env.Result, env.Error, stderr)
	}
	for _, line := range f.landedLines(t) {
		if _, has := line["evidence"]; has {
			t.Errorf("landed line %v has an evidence key", line)
		}
	}
	if calls := f.specaCalls(t); len(calls) != 4 {
		t.Errorf("speca calls %q; want the gate and the evidence at each landing", calls)
	}
}

// The landed line holds how many tests were flaky in the landing's check, a
// test two packages recorded counted once, and each of them with its
// package; neither key when none was.
func TestLoop_RecordsTheFlakyTestsOnTheLandedLine(t *testing.T) {
	for name, flaky := range map[string][][2]string{
		"two flaky tests of two packages": {{".specs/01_a", "./a:TestX"}, {".specs/02_b", "./b:TestZ"}},
		"one flaky test of two packages":  {{".specs/01_a", "./a:TestX"}, {".specs/02_b", "./a:TestX"}},
		"none":                            nil,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			f.fakeSpeca(t, f.answering(t, flakyIn(flaky...)))
			f.plan(t, land(0))
			if _, code, stderr := runMain(t); code != 0 {
				t.Fatalf("code %d\n%s", code, stderr)
			}
			lines := f.landedLines(t)
			if len(lines) != 1 {
				t.Fatalf("landed lines %v; want one", lines)
			}
			if flaky == nil {
				for _, key := range []string{"flaky", "flaky_tests"} {
					if _, has := lines[0][key]; has {
						t.Errorf("the line has %s: %v", key, lines[0])
					}
				}
				return
			}
			var want []any
			tests := map[string]bool{}
			for _, f := range flaky {
				want = append(want, map[string]any{"spec_dir": f[0], "test": f[1]})
				tests[f[1]] = true
			}
			if lines[0]["flaky"] != float64(len(tests)) || !reflect.DeepEqual(lines[0]["flaky_tests"], want) {
				t.Errorf("the line's flaky %v, flaky_tests %v; want %d, each test once, and %v", lines[0]["flaky"], lines[0]["flaky_tests"], len(tests), want)
			}
		})
	}
}

// When speca cannot give a verdict on the merged tree and no rework round is
// left, the loop stops too, with what stood in the way, and a call that ran
// out of time is ended with every process it started.
func TestLoop_StopsWhenTheEvidenceCannotBeCheckedAndNoRoundIsLeft(t *testing.T) {
	for name, tc := range map[string]struct {
		speca func(t *testing.T, f *fixture) string
		says  []string
	}{
		"speca exits 1 with an error": {func(t *testing.T, f *fixture) string {
			return f.printing(t, map[string]any{"tool": "speca", "ok": false, "exit_code": 1,
				"error": map[string]any{"stage": "load", "category": "input", "message": "the package cannot be read"}}, 1)
		}, []string{"the package cannot be read"}},
		"speca prints no envelope": {func(*testing.T, *fixture) string { return "echo not json" }, []string{"could not be read"}},
		"speca answers the one-package form": {func(t *testing.T, f *fixture) string {
			return f.printing(t, map[string]any{"tool": "speca", "ok": true, "exit_code": 0, "result": map[string]any{"evidence_check": passes}}, 0)
		}, []string{"evidence_check_all"}},
		"speca answers not_run": {func(t *testing.T, f *fixture) string {
			return f.answering(t, map[string]any{"verdict": "not_run", "reason": "no runner", "packages": []any{}, "flaky": []any{}})
		}, []string{"no runner"}},
		"speca is still running at the limit": {func(t *testing.T, f *fixture) string {
			f.evidenceLimit = 200 * time.Millisecond
			return "sleep 60 &\necho $! > '" + filepath.Join(f.scratch, "speca-pids") + "'\nwait"
		}, []string{"still running"}},
		// speca runs a package's tests in a process group of their own.
		"speca's tests are still running at the limit, in a group of their own": {func(t *testing.T, f *fixture) string {
			f.evidenceLimit = 200 * time.Millisecond
			return "set -m\nsleep 60 &\necho $! > '" + filepath.Join(f.scratch, "speca-pids") + "'\nwait"
		}, []string{"still running"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.requireEvidence(t, f.addPackage(t, "01_a", "01", "pending"))
			f.fakeSpeca(t, tc.speca(t, f))
			f.plan(t, land(0))
			env, code, _ := runMain(t, "--rework-rounds", "0")
			r := env.Result
			if code != 1 || r == nil || r.Stopped == nil || r.Stopped.Reason != "review unresolved" {
				t.Fatalf("code %d, result %+v, error %+v; want a stop: review unresolved", code, r, env.Error)
			}
			for _, want := range tc.says {
				if !strings.Contains(r.Stopped.Detail, want) {
					t.Errorf("the stop says %q; want %q in it", r.Stopped.Detail, want)
				}
			}
			if lines := f.landedLines(t); len(lines) != 0 {
				t.Errorf("landed lines %v; want none", lines)
			}
			if pids := filepath.Join(f.scratch, "speca-pids"); exists(pids) {
				if alive := pidsAlive(t, pids); len(alive) != 0 {
					t.Errorf("processes %v of the call that was ended are still alive", alive)
				}
			}
		})
	}
}

// A dry run names the verification a step would end with, for every
// package, and starts nothing.
func TestLoop_DryRunNamesTheEvidenceCheck(t *testing.T) {
	for name, required := range map[string]bool{"a package with a contract hash": true, "a package without": false} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			dir := f.addPackage(t, "01_a", "01", "pending")
			if required {
				f.requireEvidence(t, dir)
			}
			f.fakeSpeca(t, f.answering(t, passes))
			before := git(t, f.root, "rev-parse", "HEAD") + git(t, f.root, "status", "--porcelain")
			env, code, _ := runMain(t, "--dry-run")
			r := env.Result
			if code != 0 || r == nil || r.NextStep == nil || r.NextStep.SpecDir != ".specs/01_a" {
				t.Fatalf("code %d, result %+v, error %+v; want the next step to be 01_a", code, r, env.Error)
			}
			if after := git(t, f.root, "rev-parse", "HEAD") + git(t, f.root, "status", "--porcelain"); after != before {
				t.Errorf("the dry run changed the repository: %q, was %q", after, before)
			}
			if n := len(f.starts(t)); n != 0 {
				t.Errorf("the dry run started %d sessions", n)
			}
			if want := "speca --verify-evidence --all"; r.NextStep.Verifies != want {
				t.Errorf("the next step verifies with %q; want %q", r.NextStep.Verifies, want)
			}
			if calls := f.specaCalls(t); len(calls) != 0 {
				t.Errorf("the dry run called speca: %q", calls)
			}
		})
	}
}
