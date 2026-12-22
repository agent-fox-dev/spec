package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/evidence"
	"github.com/agent-fox-dev/spec/internal/gate"
)

// measurement is what the close of one task learned from the mutants of its
// change: the count, or why none was taken.
type measurement struct {
	task   int
	count  evidence.MutantCount
	notRun string
}

// maxSurvivors is how many surviving mutants of a task a result lists.
const maxSurvivors = 20

// survivors are the survivors of the measure a result and its warning list:
// the first maxSurvivors, never nil.
func (m measurement) survivors() []envelope.SourceLine {
	out := []envelope.SourceLine{}
	for _, p := range m.count.Survivors[:min(len(m.count.Survivors), maxSurvivors)] {
		out = append(out, envelope.SourceLine{File: p.File, Line: p.Line})
	}
	return out
}

// low says whether the tests killed few enough of enough mutants to warn of:
// under 60 % of 5 or more (ADR 49).
func (m measurement) low() bool {
	return m.count.Total >= 5 && m.count.Killed*5 < m.count.Total*3
}

// warnings are what the close says of the measure: that it was not taken, or
// that it is low.
func (m measurement) warnings() []plannedWarning {
	switch {
	case m.notRun != "":
		return []plannedWarning{{cli.WarnEvidenceMutationNotRun, "low", fmt.Sprintf(
			"task %d closes with no measure of how many mutants of its change its tests kill: %s", m.task, m.notRun)}}
	case m.low():
		listed := m.survivors()
		at := make([]string, len(listed))
		for i, s := range listed {
			at[i] = fmt.Sprintf("%s:%d", s.File, s.Line)
		}
		which := "no test noticed those at"
		if n := len(m.count.Survivors); n > len(listed) {
			which = fmt.Sprintf("no test noticed %d, the first %d of them at", n, len(listed))
		}
		return []plannedWarning{{cli.WarnEvidenceMutationLow, "medium", fmt.Sprintf(
			"task %d closes with %d/%d mutants of the lines it changed killed by its tests, under 60 %%: %s %s",
			m.task, m.count.Killed, m.count.Total, which, strings.Join(at, ", "))}}
	}
	return nil
}

// mutationsOf are the tasks whose measure was taken, as the result lists
// them.
func mutationsOf(measured []measurement) []envelope.TaskMutation {
	var out []envelope.TaskMutation
	for _, m := range measured {
		if m.notRun == "" {
			out = append(out, envelope.TaskMutation{Task: m.task, Survivors: m.survivors(),
				MutationCount: envelope.MutationCount{Killed: m.count.Killed, Total: m.count.Total}})
		}
	}
	return out
}

// changedFile is a file a task changed outside its tests, by its path from
// the repository's top level, with the lines the task wrote.
type changedFile struct {
	path  string
	lines map[int]bool
}

// mutationCommand is the package's mutation command, "" for none.
func mutationCommand(spec *afspec.Spec) string {
	return valueOf(spec.Tasks.TestCommands.MutationTests)
}

// measureTask runs the package's mutation command on the files the task
// changed since its earliest failing run, with the tests the close just saw
// pass, and counts the mutants on the lines it changed (ADR 49). A measure
// that cannot be taken says why and does not stop the close. What does is a
// file that the command, which mutates it, did not leave as it was: the
// tests passed on another tree than the one the close would record.
func (c *call) measureTask(name string, spec *afspec.Spec, task *afspec.PlannedTask, elsewhere map[string]bool) (measurement, *cli.ErrorInfo) {
	m := measurement{task: task.Id}
	top := c.repoTop()
	entries := spec.TaskEvidence(task.Id)
	var tests []string
	for _, e := range entries {
		for _, t := range e.Tests {
			if !elsewhere[t.Test] && !slices.Contains(tests, t.Test) {
				tests = append(tests, t.Test)
			}
		}
	}
	if len(tests) == 0 {
		m.notRun = "the close ran none of its tests"
		return m, nil
	}
	changed, err := changedSinceFailing(top, spec, task, entries)
	switch {
	case err != nil:
		m.notRun = err.Error()
		return m, nil
	case len(changed) == 0:
		m.notRun = "no file changed outside its tests"
		return m, nil
	}

	files := make([]string, len(changed))
	lines := map[string]map[int]bool{}
	before := map[string]string{}
	for i, f := range changed {
		files[i], lines[f.path], before[f.path] = f.path, f.lines, fileNow(top, f.path)
	}
	command := mutationCommand(spec)
	mutants, err := evidence.MutationRunner{Command: command, Dir: c.root, Timeout: c.opts.timeout.value}.Run(files, tests)
	if left := slices.DeleteFunc(slices.Clone(files), func(f string) bool { return fileNow(top, f) == before[f] }); len(left) > 0 {
		return m, &cli.ErrorInfo{Stage: "evidence", Category: envelope.CategoryEvidence,
			Message: fmt.Sprintf("%s: task %d cannot close, so no task was changed: %s changed while the mutation command %q ran, "+
				"so it may hold a mutant, and it is not the file the tests passed on; put it back as it was, and have the command mutate a copy",
				name, task.Id, strings.Join(left, ", "), command)}
	}
	if err != nil {
		m.notRun = err.Error()
		return m, nil
	}
	m.count = evidence.CountMutants(mutants, lines)
	return m, nil
}

// changedSinceFailing are the files the task touches that are not as they
// were in the tree of its earliest failing run, in path order, less the files
// its entries name as their tests', the package's own files speca writes, and
// a file that is gone. The tree is rebuilt in a temporary directory, removed
// however it ends; an error says why it cannot be.
func changedSinceFailing(top string, spec *afspec.Spec, task *afspec.PlannedTask, entries []afspec.EvidenceEntry) ([]changedFile, error) {
	run, err := earliestFailingRun(entries)
	if err != nil {
		return nil, err
	}
	if fault := rebuildable(top, spec, run); fault != "" {
		return nil, errors.New(fault)
	}
	touched, n, err := touchedFiles(top, task.Touches)
	switch {
	case err != nil:
		return nil, err
	case n > maxTouchedFiles:
		return nil, fmt.Errorf("its touches name %d files, more than the %d speca compares", n, maxTouchedFiles)
	}
	own, err := gitPrefix(spec.Dir)
	if err != nil {
		return nil, err
	}
	touched = slices.DeleteFunc(touched, func(f afspec.TouchedFile) bool {
		return f.Sha256 == nil || f.Path == own+afspec.ProgressFileName || strings.HasPrefix(f.Path, own+redDir+"/") ||
			slices.ContainsFunc(entries, func(e afspec.EvidenceEntry) bool {
				return slices.ContainsFunc(e.Files, func(named afspec.EvidenceFile) bool { return named.Path == f.Path })
			})
	})
	if len(touched) == 0 {
		return nil, nil
	}

	tmp, err := os.MkdirTemp("", "speca-mutation-")
	if err != nil {
		return nil, err
	}
	defer gate.RemoveAll(tmp)
	if err := rebuildTree(top, spec, run, tmp); err != nil {
		return nil, fmt.Errorf("the tree of its failing run on %s cannot be rebuilt: %w", run.commit, err)
	}
	var changed []changedFile
	for _, f := range touched {
		before := filepath.Join(tmp, filepath.FromSlash(f.Path))
		switch fileNow(tmp, f.Path) {
		case *f.Sha256:
			continue
		case "":
			before = ""
		}
		lines, err := changedLines(before, filepath.Join(top, filepath.FromSlash(f.Path)))
		if err != nil {
			return nil, fmt.Errorf("the lines changed in %s cannot be read: %w", f.Path, err)
		}
		changed = append(changed, changedFile{f.Path, lines})
	}
	return changed, nil
}

// earliestFailingRun is the first of the failing runs the entries record, by
// its time, then in the order the entries name the tests: the last state
// before the task's implementation that can be rebuilt.
func earliestFailingRun(entries []afspec.EvidenceEntry) (*failingRun, error) {
	var first *afspec.EvidenceRun
	var test string
	var at time.Time
	for _, e := range entries {
		for _, t := range e.Tests {
			if t.Failed == nil {
				continue
			}
			when, _ := time.Parse(time.RFC3339, t.Failed.At)
			if first == nil || when.Before(at) {
				first, test, at = t.Failed, t.Test, when
			}
		}
	}
	switch {
	case first == nil || first.Commit == nil:
		return nil, errors.New("it has no failing run with a commit to compare its files with")
	case first.PatchNotStored != nil && *first.PatchNotStored:
		return nil, fmt.Errorf("the patch of the failing run of %s was not stored", test)
	}
	return &failingRun{commit: *first.Commit, patch: valueOf(first.Patch), tree: first.Tree, tests: []string{test}}, nil
}

// hunkHeader is the header of a hunk of a diff without context, with the
// first line and the number of lines of the new side.
var hunkHeader = regexp.MustCompile(`(?m)^@@ -\S+ \+(\d+)(?:,(\d+))? @@`)

// changedLines are the lines of the file at after, from 1, that a line diff
// from the file at before marks as added or replaced; with no before, every
// line. The diff is git's, with none of the caller's configuration.
func changedLines(before, after string) (map[int]bool, error) {
	if before == "" {
		before = os.DevNull
	}
	cmd := exec.Command("git", "-c", "core.attributesFile="+os.DevNull, "diff", "--no-index", "--unified=0", "--inter-hunk-context=0",
		"--text", "--no-ext-diff", "--no-textconv", "--no-color", "--", before, after)
	cmd.Dir = os.TempDir()
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	// Exit code 1 says the files differ.
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return nil, fmt.Errorf("git diff: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	lines := map[int]bool{}
	for _, h := range hunkHeader.FindAllStringSubmatch(string(out), -1) {
		first, _ := strconv.Atoi(h[1])
		n := 1
		if h[2] != "" {
			n, _ = strconv.Atoi(h[2])
		}
		for i := range n {
			lines[first+i] = true
		}
	}
	return lines, nil
}
