package specrun

import (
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

// land is a plan for one session that implements its package and merges it
// into main, exiting with code.
// The merge commit carries the AF-Run trailer af-impl writes.
func land(code int) map[string]any {
	return map[string]any{"events": 2, "actions": []string{"land"}, "result": "landed", "exit": code, "trailer": minimalTrailer}
}

// minimalTrailer is an AF-Run trailer with nothing counted.
const minimalTrailer = `AF-Run: {"gate":{"full":{"runs":0,"seconds":0,"reused":0},"task":{"runs":0,"seconds":0,"reused":0}},"open_items":{"opened":{},"closed":{},"passed_on":{},"reclassified":{}}}`

// The loop brings the base branch up to date and starts one session for the
// package afspec names next, with af-impl's command line, in the repository.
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
	if len(starts) != 1 {
		t.Fatalf("%d sessions; want one", len(starts))
	}
	want := []string{"-p", "/af-impl .specs/01_a --unattended", "--output-format", "stream-json", "--verbose",
		"--permission-mode", "bypassPermissions", "--disallowedTools", "ScheduleWakeup,CronCreate"}
	if s := starts[0]; strings.Join(s.Argv, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("argv %q; want %q", s.Argv, want)
	}
	if cwd, _ := filepath.EvalSymlinks(starts[0].Cwd); cwd != realPath(t, f.root) {
		t.Errorf("the session ran in %s; want %s", starts[0].Cwd, f.root)
	}
	if starts[0].WaitMS != "1800000" || starts[0].Head != upstream {
		t.Errorf("wait %q, head %s; want 1800000 and origin's %s", starts[0].WaitMS, starts[0].Head, upstream)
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

// A step that fails a landing check stops the loop, naming the check, and no
// further session starts.
func TestLoop_StopsAtTheFirstLandingCheckThatFails(t *testing.T) {
	for name, tc := range map[string]struct {
		actions []string
		reason  string
	}{
		"stays on the feature branch":         {[]string{"branch", "done"}, "not on the base branch"},
		"merges and leaves an untracked file": {[]string{"land", "dirty"}, "working tree not clean"},
		"changes nothing":                     {nil, "HEAD did not move"},
		"merges with a task left pending":     {[]string{"branch", "leave_pending", "merge"}, "tasks still open"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			f.addPackage(t, "02_b", "02", "pending")
			f.plan(t, map[string]any{"events": 1, "actions": tc.actions, "exit": 0})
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
// only when another task is done and an open issue of the package tracks what
// was left out. A session that drops every task has implemented nothing.
func TestLoop_HoldsALandingToTheTasksItDropped(t *testing.T) {
	for name, tc := range map[string]struct {
		action string
		issue  []string // the labels of an open issue, when there is one
		reason string
	}{
		"every task dropped":                            {"drop", []string{"af:defect", "af:severity-minor", "af:from-01"}, "no task done"},
		"one task dropped, nothing opened":              {"drop_one", nil, "tasks dropped with no open item"},
		"one task dropped, an issue of another package": {"drop_one", []string{"af:defect", "af:severity-minor", "af:from-02"}, "tasks dropped with no open item"},
		"one task dropped, an open item tracks it":      {"drop_one", []string{"af:defect", "af:severity-minor", "af:from-01"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			if tc.issue != nil {
				f.forge.add("what task 1 left out", "open", tc.issue...)
			}
			f.plan(t, map[string]any{"events": 1, "actions": []string{"branch", tc.action, "merge"}, "exit": 0})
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
			if !strings.Contains(r.Stopped.Detail, "task") {
				t.Errorf("detail %q; want the dropped tasks named", r.Stopped.Detail)
			}
			if lines := f.ledgerLines(t); len(lines) != 1 || lines[0]["outcome"] != "stopped" {
				t.Errorf("ledger %v; want one line, stopped", lines)
			}
		})
	}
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
// on the base branch, whether or not the package requires evidence itself:
// one call, after the session and before the ledger line, whose verdict goes
// on the line.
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
			want := realPath(t, f.root) + "\t--verify-evidence --all\tafter-session ledger-unwritten"
			if len(calls) != 1 || calls[0] != want {
				t.Errorf("speca calls %q; want one, %q", calls, want)
			}
		})
	}
}

// Evidence that does not hold stops the loop like any landing check that
// fails: the stop names, with its package, each test that is not pass and
// each task that could not be verified, or the reason the flaky tests gave,
// and the package is not recorded as landed.
func TestLoop_StopsWhenTheEvidenceDoesNotHold(t *testing.T) {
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
			env, code, _ := runMain(t)
			r := env.Result
			if code != 1 || env.OK || r == nil || r.Stopped == nil || r.Stopped.Reason != "evidence failed" {
				t.Fatalf("code %d, result %+v, error %+v; want a stop: evidence failed", code, r, env.Error)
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
			if n := len(f.starts(t)); n != 1 {
				t.Errorf("%d sessions; want one", n)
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
	if calls := f.specaCalls(t); len(calls) != 2 {
		t.Errorf("speca calls %q; want one at each landing", calls)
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

// When speca cannot give a verdict, the loop stops too, with what stood in
// the way, and a call that ran out of time is ended with every process it
// started.
func TestLoop_StopsWhenTheEvidenceCannotBeChecked(t *testing.T) {
	for name, tc := range map[string]struct {
		speca func(t *testing.T, f *fixture) string
		says  []string
	}{
		"speca is not on the PATH": {nil, []string{"speca", "PATH"}},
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
			if tc.speca != nil {
				f.fakeSpeca(t, tc.speca(t, f))
			} else {
				gitBin, err := exec.LookPath("git")
				if err != nil {
					t.Skip("git is not installed")
				}
				f.setenv("PATH", strings.Join([]string{fakeBin(t), filepath.Dir(gitBin), "/usr/bin", "/bin"}, string(os.PathListSeparator)))
			}
			f.plan(t, land(0))
			env, code, _ := runMain(t)
			r := env.Result
			if code != 1 || r == nil || r.Stopped == nil || r.Stopped.Reason != "evidence not run" {
				t.Fatalf("code %d, result %+v, error %+v; want a stop: evidence not run", code, r, env.Error)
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
