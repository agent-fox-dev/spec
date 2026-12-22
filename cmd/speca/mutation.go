package main

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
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

// measureTasks measures each implement task of closing, whose checks have all
// passed, when the package names a mutation command: the counts and the
// warnings go to the plan. A package whose progress the close could not write
// is refused first, so that a refused close runs no mutation command.
func (c *call) measureTasks(name string, spec *afspec.Spec, closing []*afspec.PlannedTask, elsewhere map[string]bool, plan *movePlan) *cli.ErrorInfo {
	if mutationCommand(spec) == "" {
		return nil
	}
	if refusal := lossyWrite(name, spec.Validate().Errors, ""); refusal != nil {
		return refusal
	}
	for _, task := range closing {
		if task.Kind != afspec.TaskKindImplement {
			continue
		}
		m, refusal := c.measureTask(name, spec, task, elsewhere)
		if refusal != nil {
			return refusal
		}
		plan.measured = append(plan.measured, m)
		plan.warnings = append(plan.warnings, m.warnings()...)
		if m.notRun == "" {
			setMutation(plan.after, task.Id, &afspec.MutationCount{Killed: m.count.Killed, Total: m.count.Total})
		}
	}
	return nil
}

// measureTask runs the package's mutation command on the files the task
// changed since its earliest failing run, with the tests the close just saw
// pass, and counts the mutants on the lines it changed (ADR 49). A measure
// that cannot be taken says why and does not stop the close. What does is a
// work tree that the command, which mutates files, did not leave as it was:
// the tests passed on another tree than the one the close would record.
func (c *call) measureTask(name string, spec *afspec.Spec, task *afspec.PlannedTask, elsewhere map[string]bool) (measurement, *cli.ErrorInfo) {
	m := measurement{task: task.Id}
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
	run, err := earliestFailingRun(entries)
	if err != nil {
		m.notRun = err.Error()
		return m, nil
	}
	snap, err := gate.Snap(c.root, ownFiles(spec.Dir)...)
	if err != nil {
		m.notRun = err.Error()
		return m, nil
	}
	defer snap.Close()
	before, err := snap.Files()
	if err != nil {
		m.notRun = err.Error()
		return m, nil
	}
	changed, err := changedSinceFailing(snap, before, spec, task, run)
	switch {
	case err != nil:
		m.notRun = err.Error()
		return m, nil
	case len(changed) == 0:
		m.notRun = "no file changed outside its tests"
		return m, nil
	}

	files := make([]string, len(changed))
	lines, sums := map[string]map[int]bool{}, map[string]string{}
	for i, f := range changed {
		files[i], lines[f.path], sums[f.path] = f.path, f.lines, fileNow(snap.Top, f.path)
	}
	command := mutationCommand(spec)
	mutants, err := evidence.MutationRunner{Command: command, Dir: c.root, Timeout: c.opts.timeout.value}.Run(files, tests)
	if refusal := c.leftChanged(name, spec, task, before, sums); refusal != nil {
		return m, refusal
	}
	if err != nil {
		m.notRun = err.Error()
		return m, nil
	}
	m.count = evidence.CountMutants(mutants, lines)
	return m, nil
}

// maxLeft is how many of the files a mutation command left changed a refusal
// names.
const maxLeft = 10

// leftChanged refuses the close when the work tree is not as it was before
// the mutation command ran: before are its files then, and sums the hashes of
// those the command was given, which git may ignore.
func (c *call) leftChanged(name string, spec *afspec.Spec, task *afspec.PlannedTask, before map[string]gate.TreeFile, sums map[string]string) *cli.ErrorInfo {
	refusal := func(what string) *cli.ErrorInfo {
		return &cli.ErrorInfo{Stage: "evidence", Category: envelope.CategoryEvidence, Message: fmt.Sprintf(
			"%s: task %d cannot close, so no task was changed: %s after the mutation command %q ran, so the tree may hold a mutant, "+
				"and it is not the tree the tests passed on; put it back as it was, and have the command work on a copy or in an ignored directory",
			name, task.Id, what, mutationCommand(spec))}
	}
	snap, err := gate.Snap(c.root, ownFiles(spec.Dir)...)
	if err != nil {
		return refusal(fmt.Sprintf("the work tree could not be read (%v)", err))
	}
	defer snap.Close()
	after, err := snap.Files()
	if err != nil {
		return refusal(fmt.Sprintf("the work tree could not be read (%v)", err))
	}
	left := map[string]bool{}
	for path, f := range before {
		left[path] = after[path] != f
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			left[path] = true
		}
	}
	for path, sum := range sums {
		left[path] = left[path] || fileNow(snap.Top, path) != sum
	}
	maps.DeleteFunc(left, func(_ string, changed bool) bool { return !changed })
	if len(left) == 0 {
		return nil
	}
	named := slices.Sorted(maps.Keys(left))
	more := ""
	if n := len(named) - maxLeft; n > 0 {
		named, more = named[:maxLeft], fmt.Sprintf(" and %d more", n)
	}
	return refusal(strings.Join(named, ", ") + more + " changed")
}

// changedSinceFailing are the files the task touches that are not as they
// were in the tree of run, in path order, less the files its entries name as
// their tests', the package's own files speca writes, and a file that is
// gone. now are the files of snap, the work tree; both sides are compared as
// git stores them. A file the tree of run does not hold is changed on every
// line. An error says why that tree cannot be had.
func changedSinceFailing(snap *gate.Snapshot, now map[string]gate.TreeFile, spec *afspec.Spec, task *afspec.PlannedTask, run *failingRun) ([]changedFile, error) {
	if fault := rebuildable(snap.Top, spec, run); fault != "" {
		return nil, errors.New(fault)
	}
	touched, n, err := touchedFiles(snap.Top, task.Touches)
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
	skip := map[string]bool{own + afspec.ProgressFileName: true}
	for _, e := range spec.TaskEvidence(task.Id) {
		for _, f := range e.Files {
			skip[f.Path] = true
		}
	}
	patch := ""
	if run.patch != "" {
		if patch, err = filepath.Abs(patchPath(spec, run.patch)); err != nil {
			return nil, err
		}
	}
	then, err := snap.FilesAt(run.commit, patch)
	if err != nil {
		return nil, fmt.Errorf("the tree of its failing run on %s cannot be rebuilt: %w", run.commit, err)
	}

	tmp, err := os.MkdirTemp("", "speca-mutation-")
	if err != nil {
		return nil, err
	}
	defer gate.RemoveAll(tmp)
	var changed []changedFile
	for _, f := range touched {
		if f.Sha256 == nil || skip[f.Path] || strings.HasPrefix(f.Path, own+redDir+"/") {
			continue
		}
		was, held := then[f.Path]
		is, tracked := now[f.Path]
		if held && tracked && was.ID == is.ID {
			continue
		}
		before, after := "", filepath.Join(snap.Top, filepath.FromSlash(f.Path))
		if held {
			before = filepath.Join(tmp, "before")
			if err := writeContent(snap, was, before); err != nil {
				return nil, err
			}
			if tracked {
				stored := filepath.Join(tmp, "after")
				if err := writeContent(snap, is, stored); err != nil {
					return nil, err
				}
				// The command names lines of the file in the work tree, and
				// the diff those of the file in git.
				if same, err := sameLineCount(stored, after); err != nil {
					return nil, err
				} else if !same {
					return nil, fmt.Errorf("%s holds another number of lines in the work tree than in git, whose filters add or drop some", f.Path)
				}
				after = stored
			}
		}
		lines, err := changedLines(before, after)
		if err != nil {
			return nil, fmt.Errorf("the lines changed in %s cannot be read: %w", f.Path, err)
		}
		changed = append(changed, changedFile{f.Path, lines})
	}
	return changed, nil
}

// sameLineCount reports whether the two files have as many line ends.
func sameLineCount(a, b string) (bool, error) {
	x, err := os.ReadFile(a)
	if err != nil {
		return false, err
	}
	y, err := os.ReadFile(b)
	if err != nil {
		return false, err
	}
	return bytes.Count(x, []byte{'\n'}) == bytes.Count(y, []byte{'\n'}), nil
}

// writeContent writes the content of f, a file of snap, to path.
func writeContent(snap *gate.Snapshot, f gate.TreeFile, path string) error {
	b, err := snap.Content(f)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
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
			when, err := time.Parse(time.RFC3339, t.Failed.At)
			if err != nil {
				return nil, fmt.Errorf("the time of the failing run of %s cannot be read: %w", t.Test, err)
			}
			if first == nil || when.Before(at) {
				first, test, at = t.Failed, t.Test, when
			}
		}
	}
	switch {
	case first == nil:
		return nil, errors.New("it has no failing run with a commit to compare its files with")
	case first.Commit == nil:
		return nil, errors.New("its earliest failing run records no commit to compare its files with")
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
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_NOSYSTEM=1", "GIT_DIFF_OPTS=", "GIT_OPTIONAL_LOCKS=0")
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
