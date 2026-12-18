package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/evidence"
	"github.com/agent-fox-dev/spec/internal/gate"
	"github.com/agent-fox-dev/spec/internal/specpkg"
)

// The verdicts of the replay form.
const (
	replayReproduced    = "reproduced"
	replayNotReproduced = "not_reproduced"
)

// failingRun is one distinct failing run of a task: the commit and the patch
// it was recorded on, the tree it recorded, and the tests seen failing in it.
type failingRun struct {
	commit, patch string
	tree          *string
	tests         []string
}

// executeReplay is the replay form: speca <spec> --replay-red --task N. It
// rebuilds each distinct failing run of the task in a directory of its own
// under the system's temporary directory, from the commit the run recorded
// and the patch stored under the package's red/, runs the tests recorded
// failing in it there through the package's runner, and answers whether they
// fail again (ADR 42). It reads the package whatever its status and writes
// nothing under --dir; every directory it makes is removed however it ends.
func executeReplay(c *call, dir string) (*Result, *cli.ErrorInfo) {
	spec, failure := load(dir)
	if failure != nil {
		return nil, failure
	}
	name := specpkg.Display(dir, c.root)
	wanted, _ := parseTaskSpec(c.opts.tasks) // checked with the flags: one id
	if refusal := checkNamedTasks(name, spec, wanted); refusal != nil {
		return nil, refusal
	}
	id := wanted.ids[0]
	replay := &envelope.Replay{Runs: []envelope.ReplayRun{}}
	result := &Result{AdminResult: envelope.AdminResult{
		SpecDir: name, SpecID: spec.SpecID, SpecName: spec.SpecName, Status: spec.Status, Replay: replay,
	}}

	runs, faults := groupFailingRuns(spec, id)
	if len(runs) == 0 && len(faults) == 0 {
		faults = append(faults, fmt.Sprintf("task %d has no failing run: none of its tests was recorded failing", id))
	}
	top, err := gate.Top(c.root)
	if err != nil && len(runs) > 0 {
		faults = append(faults, fmt.Sprintf("the failing runs cannot be rebuilt: %v", err))
		runs = nil
	}
	var passed, unrun []string
	for _, run := range runs {
		if fault := rebuildable(top, spec, run); fault != "" {
			faults = append(faults, fault)
			continue
		}
		replayed, err := c.replayRun(top, spec, run)
		if err != nil {
			faults = append(faults, fmt.Sprintf("the run on %s could not be made again: %v", run.commit, err))
			continue
		}
		replay.Runs = append(replay.Runs, replayed)
		for _, test := range replayed.Tests {
			switch evidence.Status(test.Status) {
			case evidence.Fail:
			case evidence.Pass:
				passed = append(passed, test.Test)
			default:
				unrun = append(unrun, fmt.Sprintf("%s is %s on the run's tree", test.Test, test.Status))
			}
		}
	}
	switch {
	case len(passed) > 0:
		replay.Verdict = replayNotReproduced
		replay.Reason = "passes on the tree it was recorded failing on: " + strings.Join(passed, ", ")
		if more := append(unrun, faults...); len(more) > 0 {
			replay.Reason += "; " + strings.Join(more, "; ")
		}
	case len(unrun)+len(faults) > 0:
		replay.Verdict = envelope.GateVerdictNotRun
		replay.Reason = strings.Join(append(faults, unrun...), "; ")
	default:
		replay.Verdict = replayReproduced
	}
	return result, nil
}

// groupFailingRuns groups the tests of the task's evidence by the failing run they
// were recorded in, each run once, in the order the tests first name it. A
// test whose run cannot be rebuilt from what was recorded is a fault: one
// recorded before the commit was kept, or whose patch was too large to store.
func groupFailingRuns(spec *afspec.Spec, id int) ([]*failingRun, []string) {
	var runs []*failingRun
	var faults []string
	seen := map[string]bool{}
	for _, e := range spec.TaskEvidence(id) {
		for _, t := range e.Tests {
			if t.Failed == nil || seen[t.Test] {
				continue
			}
			seen[t.Test] = true
			switch {
			case t.Failed.Commit == nil:
				faults = append(faults, fmt.Sprintf("%s's failing run was recorded before the commit was kept", t.Test))
				continue
			case t.Failed.PatchNotStored != nil && *t.Failed.PatchNotStored:
				faults = append(faults, fmt.Sprintf("%s's failing run cannot be rebuilt: the patch was not stored", t.Test))
				continue
			}
			patch := valueOf(t.Failed.Patch)
			i := slices.IndexFunc(runs, func(r *failingRun) bool { return r.commit == *t.Failed.Commit && r.patch == patch })
			if i < 0 {
				runs = append(runs, &failingRun{commit: *t.Failed.Commit, patch: patch, tree: t.Failed.Tree})
				i = len(runs) - 1
			}
			runs[i].tests = append(runs[i].tests, t.Test)
		}
	}
	return runs, faults
}

// valueOf is what p points to, "" for nil.
func valueOf(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// rebuildable is why the run cannot be rebuilt in the repository at top, ""
// when it can: its commit is not there, or its patch file is missing.
func rebuildable(top string, spec *afspec.Spec, run *failingRun) string {
	if err := exec.Command("git", "-C", top, "cat-file", "-e", run.commit+"^{commit}").Run(); err != nil {
		return fmt.Sprintf("the commit %s of the failing run of %s is not in the repository", run.commit, strings.Join(run.tests, ", "))
	}
	if run.patch == "" {
		return ""
	}
	if _, err := os.Stat(patchPath(spec, run.patch)); err != nil {
		return fmt.Sprintf("the patch file %s of the failing run of %s is missing",
			filepath.ToSlash(filepath.Join(redDir, run.patch+".patch")), strings.Join(run.tests, ", "))
	}
	return ""
}

// patchPath is the file under the package's red/ that holds the patch.
func patchPath(spec *afspec.Spec, patch string) string {
	return filepath.Join(spec.Dir, redDir, patch+".patch")
}

// replayRun rebuilds the run's tree in a temporary directory, which it
// removes however it ends: the commit exported with git archive, the patch
// applied with git apply. It says whether the result, read as the gate reads
// a tree, is the tree the run recorded, and runs the run's tests there.
func (c *call) replayRun(top string, spec *afspec.Spec, run *failingRun) (envelope.ReplayRun, error) {
	out := envelope.ReplayRun{Commit: run.commit, Patch: run.patch}
	tmp, err := os.MkdirTemp("", "speca-replay-")
	if err != nil {
		return out, err
	}
	defer removeAll(tmp)
	if err := exportCommit(top, run.commit, tmp); err != nil {
		return out, err
	}
	if err := runIn(tmp, "git", "init", "-q"); err != nil {
		return out, err
	}
	if run.patch != "" {
		patch, err := filepath.Abs(patchPath(spec, run.patch))
		if err != nil {
			return out, err
		}
		if err := runIn(tmp, "git", "apply", "--binary", patch); err != nil {
			return out, fmt.Errorf("its patch does not apply: %w", err)
		}
	}
	if prefix, err := gitPrefix(spec.Dir); err == nil && run.tree != nil {
		pkg := filepath.Join(tmp, filepath.FromSlash(prefix))
		tree, err := gate.ReadTreeWithout(tmp, filepath.Join(pkg, afspec.ProgressFileName), filepath.Join(pkg, redDir))
		out.TreeMatches = err == nil && tree.ID == *run.tree
	}
	runner := evidence.Runner{Dir: tmp, Timeout: c.opts.timeout.value, Command: evidenceCommand(spec)}
	if store, err := gate.OpenStore(top); err == nil {
		runner.LogDir = store.LogDir()
	}
	res, err := runner.Run(run.tests)
	if err != nil {
		return out, err
	}
	for _, test := range run.tests {
		status := res.Status[test]
		if status == "" {
			status = evidence.Missing
		}
		out.Tests = append(out.Tests, envelope.ReplayTest{Test: test, Status: string(status)})
	}
	return out, nil
}

// exportCommit writes the files of commit, in the repository at top, into
// dir: git archive piped to tar.
func exportCommit(top, commit, dir string) error {
	archive := exec.Command("git", "-C", top, "archive", "--format=tar", commit)
	archive.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	untar := exec.Command("tar", "-x", "-f", "-", "-C", dir)
	// The pipe's ends belong to the two processes alone: with the read end
	// still open here, a tar that ends early would leave git archive blocked
	// on a full pipe instead of ending it with a broken one.
	read, write, err := os.Pipe()
	if err != nil {
		return err
	}
	archive.Stdout, untar.Stdin = write, read
	var archiveErr, untarErr bytes.Buffer
	archive.Stderr, untar.Stderr = &archiveErr, &untarErr
	err = archive.Start()
	_ = write.Close()
	if err != nil {
		_ = read.Close()
		return err
	}
	err = untar.Run()
	_ = read.Close()
	if err != nil {
		_ = archive.Wait()
		return fmt.Errorf("tar: %v: %s", err, strings.TrimSpace(untarErr.String()))
	}
	if err := archive.Wait(); err != nil {
		return fmt.Errorf("git archive: %v: %s", err, strings.TrimSpace(archiveErr.String()))
	}
	return nil
}

// runIn runs the command in dir, its output kept for the error.
func runIn(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// gitPrefix is the path of dir from the top of its work tree, with a
// trailing slash, as git rev-parse --show-prefix gives it.
func gitPrefix(dir string) (string, error) {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-prefix").Output()
	if err != nil {
		return "", errors.New("not in a git work tree")
	}
	return strings.TrimSpace(string(out)), nil
}

// removeAll removes dir, making its directories writable first, since a
// test run in it may have left one read-only.
func removeAll(dir string) {
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(path, 0o700)
		}
		return nil
	})
	_ = os.RemoveAll(dir)
}
