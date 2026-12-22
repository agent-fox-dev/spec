package specrun

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// rewrittenBase is the plan of a session that finishes the package on its
// work branch and pushes it while someone replaces main with an unrelated
// commit, so that specrun cannot land it.
func rewrittenBase() map[string]any {
	return map[string]any{"events": 1, "actions": []string{"done", "push", "rewrite_base"}, "writes": map[string]any{},
		"result": "01_a is finished and pushed on specrun/01_a.\nIts result is written.\n\nDetails follow."}
}

// A step that stops on a landing check is explained from the repository:
// the cause in one sentence, the base branch and the package's branch as git
// shows them, the start of the session's last report with the file that
// holds it, and the steps that continue the work, specrun last.
func TestDiagnose_ExplainsAStoppedStepAndHowToContinue(t *testing.T) {
	for name, tc := range map[string]struct {
		plan     map[string]any
		check    func(t *testing.T, d *Diagnosis)
		cause    []string
		recovery []string // the commands of the steps, in order
	}{
		"main rewritten under a package finished on its branch": {rewrittenBase(), func(t *testing.T, d *Diagnosis) {
			w := d.WorkBranch
			if d.BaseSinceStart != "rewritten" || d.BaseVsOrigin != "unrelated" || !strings.Contains(d.BaseLastMove, "a direct write of the ref") ||
				w == nil || !w.Exists || !w.Pushed || w.Merged || w.TasksDone != w.TasksTotal || w.TasksTotal == 0 {
				t.Errorf("diagnosis %+v, work branch %+v", d, w)
			}
		}, []string{"the base branch main was rewritten during the step", "no history shared with origin/main",
			"01_a is finished on specrun/01_a", "pushed) but not merged into main"},
			[]string{"git branch -f main origin/main", "specrun"}},
		"a package left with one task done": {map[string]any{"events": 1, "actions": []string{"done_one"}}, func(t *testing.T, d *Diagnosis) {
			if w := d.WorkBranch; d.BaseSinceStart != "unchanged" || d.BaseVsOrigin != "same" || w == nil || w.TasksDone != 1 || w.TasksTotal < 2 || w.Pushed {
				t.Errorf("diagnosis %+v, work branch %+v", d, d.WorkBranch)
			}
		}, []string{"01_a has 1 of", "tasks done on specrun/01_a"}, []string{"specrun"}},
		"a session left on main with an untracked file": {map[string]any{"events": 1, "actions": []string{"done", "push", "switch_main", "dirty"}, "writes": map[string]any{}}, func(t *testing.T, d *Diagnosis) {
			if d.Clean || d.Branch != "main" || !slices.Equal(d.Uncommitted, []string{"stray.txt"}) || d.BaseSinceStart != "unchanged" ||
				!d.WorkBranch.Pushed || d.WorkBranch.Merged {
				t.Errorf("diagnosis %+v, work branch %+v", d, d.WorkBranch)
			}
		}, []string{"the working tree on main has uncommitted changes (stray.txt)"}, []string{"git status", "specrun"}},
		"a task left unfinished in the working tree": {map[string]any{"events": 1, "actions": []string{"done_one", "dirty"}}, func(t *testing.T, d *Diagnosis) {
			if d.Clean || d.Branch != "specrun/01_a" || !slices.Equal(d.Uncommitted, []string{"stray.txt"}) {
				t.Errorf("diagnosis %+v", d)
			}
		}, []string{"the working tree on specrun/01_a has uncommitted changes (stray.txt)"}, []string{"git stash push --include-untracked", "specrun"}},
		"a session that does nothing": {map[string]any{"events": 1}, func(t *testing.T, d *Diagnosis) {
			if w := d.WorkBranch; w == nil || !w.Exists || w.TasksDone != 0 || w.Pushed {
				t.Errorf("work branch %+v; want the one specrun made, with nothing done and nothing pushed", d.WorkBranch)
			}
		}, []string{"01_a has 0 of", "tasks done on specrun/01_a"}, []string{"specrun"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			f.plan(t, tc.plan)
			env, code, stderr := runMain(t)
			r := env.Result
			if code != 1 || r.Stopped == nil || r.Diagnosis == nil || env.Error == nil || !env.Error.Resumable {
				t.Fatalf("code %d, result %+v, error %+v; want a resumable stop with a diagnosis", code, r, env.Error)
			}
			tc.check(t, r.Diagnosis)
			for _, want := range tc.cause {
				if !strings.Contains(r.Diagnosis.Cause, want) || !strings.Contains(env.Error.Message, want) || !strings.Contains(stderr, want) {
					t.Errorf("cause %q, message %q; want both, and stderr, to say %q", r.Diagnosis.Cause, env.Error.Message, want)
				}
			}
			var runs []string
			for _, s := range r.Recovery {
				runs = append(runs, s.Run)
				if !strings.Contains(stderr, "$ "+s.Run) {
					t.Errorf("stderr does not show %q:\n%s", s.Run, stderr)
				}
			}
			if !slices.Equal(runs, tc.recovery) || r.Recovery[len(r.Recovery)-1].Decide {
				t.Errorf("recovery %+v; want the commands %v, specrun last and nobody's call", r.Recovery, tc.recovery)
			}
			for _, s := range r.Recovery[:len(r.Recovery)-1] {
				if !s.Decide {
					t.Errorf("recovery step %+v discards something; want it marked as the person's call", s)
				}
			}
			if said, _ := tc.plan["result"].(string); said != "" {
				if want := strings.ReplaceAll(strings.SplitN(said, "\n\n", 2)[0], "\n", " "); r.Stopped.SessionReport != want {
					t.Errorf("session report %q; want %q", r.Stopped.SessionReport, want)
				}
				if b, err := os.ReadFile(r.Stopped.Log); err != nil || string(b) != said {
					t.Errorf("log %s: %q, %v; want the whole report", r.Stopped.Log, b, err)
				}
			}
		})
	}
}

// Doing what the recovery says continues the stopped step: a dry run first
// names the step it takes up and why it stopped, and once main is back on
// origin's, the next start lands the package from its work branch at the
// landing it stopped in, without a session.
func TestDiagnose_FollowingTheRecoveryContinuesTheStep(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.plan(t, rewrittenBase(), implementing(0, map[string]any{}))
	env, code, _ := runMain(t)
	if code != 1 || env.Result.Recovery == nil {
		t.Fatalf("code %d, result %+v; want a stop with a recovery", code, env.Result)
	}
	recovery := env.Result.Recovery

	dry, code, _ := runMain(t, "--dry-run")
	if n := dry.Result.NextStep; code != 0 || n == nil || !n.Resumes || n.SpecDir != ".specs/01_a" ||
		dry.Result.Diagnosis == nil || !strings.Contains(dry.Summary, "was rewritten") {
		t.Fatalf("dry run: code %d, summary %q, next step %+v; want it to take up 01_a again, saying why", code, dry.Summary, n)
	}
	if len(f.starts(t)) != 2 {
		t.Fatal("the dry run started a session")
	}

	for _, s := range recovery {
		if s.Run == "specrun" {
			continue
		}
		cmd := exec.Command("sh", "-c", s.Run)
		cmd.Dir = f.root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", s.Run, err, out)
		}
	}
	env, code, stderr := runMain(t)
	if code != 0 || !slices.Equal(env.Result.Landed, []string{"01_a"}) || !env.Result.AllDone {
		t.Fatalf("after the recovery: code %d, result %+v, error %+v\n%s", code, env.Result, env.Error, stderr)
	}
	if got := modes(f.starts(t)); !slices.Equal(got[:min(2, len(got))], []string{"implement", "review"}) || slices.Contains(got[2:], "implement") {
		t.Errorf("sessions %v; want 01_a's landing taken up without its sessions again", got)
	}
}

// While a session runs, a base branch that stops holding the commit the
// session started from is warned about at once, not hours later at the
// landing; a base branch left alone is not.
func TestDiagnose_WarnsWhileASessionRunsWhenTheBaseIsRewritten(t *testing.T) {
	for name, tc := range map[string]struct {
		plan map[string]any
		warn bool
	}{
		"main rewritten":  {rewrittenBase(), true},
		"main left alone": {land(0), false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.baseWatch = 20 * time.Millisecond
			f.addPackage(t, "01_a", "01", "pending")
			tc.plan["silence_s"] = 1 // time for the watch to look
			f.plan(t, tc.plan)
			env, _, stderr := runMain(t)
			var warned []string
			for _, w := range env.Warnings {
				if w.Code == warnBaseRewritten {
					warned = append(warned, w.Message)
				}
			}
			if !tc.warn {
				if len(warned) != 0 || strings.Contains(stderr, "was rewritten") {
					t.Errorf("warnings %v; want none", warned)
				}
				return
			}
			if len(warned) != 1 || !strings.Contains(warned[0], "the base branch main was rewritten") ||
				!strings.Contains(warned[0], "implement-01_a runs") || !strings.Contains(stderr, "warning: "+warned[0]) {
				t.Errorf("warnings %v; want one, on stderr too, naming main and the step\n%s", warned, stderr)
			}
		})
	}
}

// A start on a working tree that is not clean, as an interrupted task leaves
// it, changes nothing and says why, with the stopped step's branch, and how
// to set the changes aside; once they are, the step is taken up again.
func TestDiagnose_AStartOnAnUncleanTreeSaysHowToSetTheChangesAside(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.plan(t, map[string]any{"events": 1, "actions": []string{"done_one", "dirty"}}, land(0))
	if _, code, _ := runMain(t); code != 1 {
		t.Fatalf("code %d; want the step to stop", code)
	}
	env, code, stderr := runMain(t)
	rec := env.Result.Recovery
	if code != 1 || env.Error == nil || env.Error.Stage != "preflight" || !strings.Contains(env.Error.Message, "not clean") ||
		!strings.Contains(env.Error.Message, "01_a has 1 of") || len(rec) != 2 || rec[0].Run != "git stash push --include-untracked" {
		t.Fatalf("code %d, error %+v, recovery %+v; want a preflight stop naming the step's branch and the stash first\n%s", code, env.Error, rec, stderr)
	}
	if len(f.starts(t)) != 1 || git(t, f.root, "branch", "--show-current") != "specrun/01_a" {
		t.Fatal("the start changed something: a session started or the branch moved")
	}
	git(t, f.root, "stash", "push", "--include-untracked")
	if env, code, stderr := runMain(t); code != 0 || !slices.Equal(env.Result.Landed, []string{"01_a"}) {
		t.Fatalf("after the stash: code %d, result %+v, error %+v\n%s", code, env.Result, env.Error, stderr)
	}
}
