package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/evidence"
)

// closeOnEvidence applies, to the moves a task-form call on a package that
// requires evidence would make, what the evidence asks of them (ADR 26), and
// returns the log of the tests it ran, if it ran any. A move to pending
// removes the task's evidence, its work being done again. A move to done is
// checked after the state machine's own checks: every criterion the task owns
// (for the integration task, every path) has an evidence entry; every test of
// an implement task has a failing run or is exempt; every test, run now, is
// pass. When every task to close passes, each test's passing run is recorded
// in the progress the call writes; when one does not, the whole call is
// refused, naming every fault. Then the package's mutation command, if it
// names one, measures the tests of each implement task (ADR 49). --force closes a task without the checks, with
// a high warning, and leaves its evidence as it is. A package that does not
// require evidence is left as it is.
func (c *call) closeOnEvidence(name string, spec *afspec.Spec, plan *movePlan) (string, *cli.ErrorInfo) {
	if !spec.RequiresEvidence() {
		return "", nil
	}
	var closing []*afspec.PlannedTask
	for i, m := range plan.moves {
		switch m.to {
		case afspec.TaskStatePending:
			setEvidence(plan.after, m.id, nil)
			setTouched(plan.after, m.id, nil)
			setForced(plan.after, m.id, nil)
			setMutation(plan.after, m.id, nil)
		case afspec.TaskStateDone:
			if c.opts.force {
				plan.moves[i].forced = true
				at := time.Now().UTC().Format(time.RFC3339)
				setForced(plan.after, m.id, &at)
				plan.warnings = append(plan.warnings, plannedWarning{cli.WarnTaskEvidenceForced, "high", fmt.Sprintf(
					"task %d was closed with --force, without the checks of its evidence: none of its tests was run, and its evidence is as it was", m.id)})
				continue
			}
			task, _ := spec.GetTask(m.id)
			closing = append(closing, task)
		}
	}
	if len(closing) == 0 {
		return "", nil
	}

	tests, elsewhere := recordedTests(spec, closing)
	var ran testRun
	if len(tests) > 0 {
		var failure *cli.ErrorInfo
		if ran, failure = c.runEvidenceTests(name, spec, tests, false); failure != nil {
			return "", failure
		}
	}

	top := c.repoTop()
	var faults []string
	for _, task := range closing {
		f := append(closeFaults(spec, task, ran, elsewhere), changedFileFaults(top, spec.TaskEvidence(task.Id))...)
		f = append(f, unchangedTreeFaults(spec.TaskEvidence(task.Id), ran)...)
		if ran.tree != nil {
			f = append(f, onlyTestsFaults(top, spec, task)...)
		}
		if len(f) > 0 {
			faults = append(faults, fmt.Sprintf("task %d: %s", task.Id, strings.Join(f, "; ")))
		}
	}
	if len(faults) > 0 {
		noun := "this task"
		if len(closing) > 1 {
			noun = "these tasks"
		}
		return "", &cli.ErrorInfo{Stage: "evidence", Category: envelope.CategoryEvidence, FixHint: &cli.FixHint{Flag: "--force"},
			Message: fmt.Sprintf("%s: %s cannot close on the evidence, so no task was changed: %s; record the evidence with --evidence, "+
				"make the tests pass, or give --force to close without the checks (a high task_evidence_forced warning)",
				name, noun, strings.Join(faults, ". "))}
	}

	if mutationCommand(spec) != "" {
		for _, task := range closing {
			if task.Kind != afspec.TaskKindImplement {
				continue
			}
			m, refusal := c.measureTask(name, spec, task, elsewhere)
			if refusal != nil {
				return "", refusal
			}
			plan.measured = append(plan.measured, m)
			plan.warnings = append(plan.warnings, m.warnings()...)
			if m.notRun == "" {
				setMutation(plan.after, task.Id, &afspec.MutationCount{Killed: m.count.Killed, Total: m.count.Total})
			}
		}
	}

	passed := &afspec.EvidenceRun{At: ran.at, Tree: ran.tree}
	for _, task := range closing {
		entries := spec.TaskEvidence(task.Id)
		for i := range entries {
			if spec.EntryEnvironment(task.Id, entries[i].Covers) != "" {
				continue
			}
			for j := range entries[i].Tests {
				run := *passed
				entries[i].Tests[j].Passed = &run
			}
			if entries[i].NoRed != nil {
				plan.warnings = append(plan.warnings, plannedWarning{cli.WarnEvidenceNoRed, "low", fmt.Sprintf(
					"task %d closes with %s exempt from a failing run: %s", task.Id, entries[i].Covers, *entries[i].NoRed)})
			}
			if changed := recordGreen(top, &entries[i]); len(changed) > 0 {
				plan.warnings = append(plan.warnings, plannedWarning{cli.WarnEvidenceTestChanged, "medium", fmt.Sprintf(
					"task %d closes with %s declared changed after its failing run (%s): %s", task.Id, entries[i].Covers,
					strings.Join(changed, ", "), *entries[i].ChangedAfterRed)})
			}
			if task.Kind == afspec.TaskKindImplement && len(entries[i].Files) == 0 {
				plan.warnings = append(plan.warnings, plannedWarning{cli.WarnEvidenceFilesUnnamed, "low", fmt.Sprintf(
					"task %d closes with %s naming no files: nothing shows that its tests are the tests that were seen failing", task.Id, entries[i].Covers)})
			}
		}
		setEvidence(plan.after, task.Id, entries)
	}
	if len(tests) > 0 && ran.tree == nil {
		plan.warnings = append(plan.warnings, plannedWarning{cli.WarnEvidenceNoTree, "low", fmt.Sprintf(
			"no git tree could be read in %s: the close compared neither the tree with the tree of the failing run "+
				"nor the files the task touches", c.root)})
	}
	plan.warnings = append(plan.warnings, ran.warnings...)
	return ran.log, nil
}

// recordedTests is every test the evidence of the tasks names, each once, in
// the order the entries give them.
func recordedTests(spec *afspec.Spec, tasks []*afspec.PlannedTask) ([]string, map[string]bool) {
	var tests []string
	elsewhere := map[string]bool{}
	for _, task := range tasks {
		for _, e := range spec.TaskEvidence(task.Id) {
			env := spec.EntryEnvironment(task.Id, e.Covers) != ""
			for _, t := range e.Tests {
				here, seen := elsewhere[t.Test]
				elsewhere[t.Test] = env && (here || !seen)
			}
		}
	}
	for _, task := range tasks {
		for _, e := range spec.TaskEvidence(task.Id) {
			for _, t := range e.Tests {
				if !elsewhere[t.Test] && !slices.Contains(tests, t.Test) {
					tests = append(tests, t.Test)
				}
			}
		}
	}
	return tests, elsewhere
}

// unchangedTreeFaults are the tests that pass in ran on the tree their
// failing run was on: nothing changed in between, so the pass says nothing
// about a change.
func unchangedTreeFaults(entries []afspec.EvidenceEntry, ran testRun) []string {
	if ran.tree == nil {
		return nil
	}
	var faults []string
	seen := map[string]bool{}
	for _, e := range entries {
		for _, t := range e.Tests {
			if seen[t.Test] || t.Failed == nil || t.Failed.Tree == nil || *t.Failed.Tree != *ran.tree || ran.status[t.Test] != evidence.Pass {
				continue
			}
			seen[t.Test] = true
			faults = append(faults, fmt.Sprintf("%s passes on the tree it failed on: nothing changed since its failing run, "+
				"and a test that passes on the tree it failed on is not deterministic", t.Test))
		}
	}
	return faults
}

// onlyTestsFaults is the fault of an implement task that changed its tests
// and nothing else it said it would touch. It needs both sides to be known:
// every entry names its test files, and the task's touched files, recorded
// with its evidence, hold a file that is none of them. Then one of those
// other files must have changed, appeared or disappeared since.
func onlyTestsFaults(top string, spec *afspec.Spec, task *afspec.PlannedTask) []string {
	entries, recorded := spec.TaskEvidence(task.Id), spec.TaskTouched(task.Id)
	if task.Kind != afspec.TaskKindImplement || len(entries) == 0 || len(recorded) == 0 {
		return nil
	}
	tests := map[string]bool{}
	for _, e := range entries {
		if len(e.Files) == 0 {
			return nil
		}
		for _, f := range e.Files {
			tests[f.Path] = true
		}
	}
	state := func(files []afspec.TouchedFile) map[string]string {
		out := map[string]string{}
		for _, f := range files {
			if tests[f.Path] {
				continue
			}
			out[f.Path] = ""
			if f.Sha256 != nil {
				out[f.Path] = *f.Sha256
			}
		}
		return out
	}
	before := state(recorded)
	if len(before) == 0 {
		return nil
	}
	now, n, err := touchedFiles(top, task.Touches)
	if err != nil {
		return []string{fmt.Sprintf("the files the task touches could not be compared with the ones of its failing run: %v", err)}
	}
	if n > maxTouchedFiles || !maps.Equal(before, state(now)) {
		return nil
	}
	return []string{fmt.Sprintf("only tests changed since the failing run: the other %d files the task touches were compared, "+
		"and none changed, appeared or disappeared", len(before))}
}

// closeFaults are what stops the task from closing on its evidence and the
// tests' statuses in ran: each criterion (for the integration task, path) it
// owns without an entry, each test of an implement task without a failing run
// that is not exempt, and each test that is not pass now.
func closeFaults(spec *afspec.Spec, task *afspec.PlannedTask, ran testRun, elsewhere map[string]bool) []string {
	entries := spec.TaskEvidence(task.Id)
	covered := map[string]bool{}
	exempt := map[string]bool{}
	for _, e := range entries {
		covered[e.Covers] = true
		for _, t := range e.Tests {
			listed, ok := exempt[t.Test]
			exempt[t.Test] = (listed || !ok) && e.NoRed != nil
		}
	}
	var unmapped []string
	for _, id := range spec.Owned(task.Id) {
		if !covered[id] {
			unmapped = append(unmapped, id)
		}
	}
	var faults []string
	if len(unmapped) > 0 {
		faults = append(faults, fmt.Sprintf("%s %s no evidence entry", strings.Join(unmapped, ", "), hasOrHave(len(unmapped))))
	}
	seen := map[string]bool{}
	for _, e := range entries {
		for _, t := range e.Tests {
			if seen[t.Test] {
				continue
			}
			seen[t.Test] = true
			if task.Kind == afspec.TaskKindImplement && t.Failed == nil && !exempt[t.Test] {
				faults = append(faults, fmt.Sprintf("%s has no failing run and is not exempt", t.Test))
			}
			if s := ran.status[t.Test]; s != evidence.Pass && !elsewhere[t.Test] {
				faults = append(faults, fmt.Sprintf("%s is %s now", t.Test, s))
			}
		}
	}
	return faults
}

// fileNow is the hash of the recorded file as it is under top, "" when it is
// gone, is no regular file any more (a link put in its place is not the
// file) or cannot be read.
func fileNow(top, path string) string {
	full := filepath.Join(top, filepath.FromSlash(path))
	if info, err := os.Lstat(full); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	sum, err := hashFile(full)
	if err != nil {
		return ""
	}
	return sum
}

// changedFileFaults are the files of the entries that are no longer the files
// of the failing run, in an entry that does not declare the change: each
// stops the close, once, with the two ways on.
func changedFileFaults(top string, entries []afspec.EvidenceEntry) []string {
	var faults []string
	seen := map[string]bool{}
	for _, e := range entries {
		if e.ChangedAfterRed != nil {
			continue
		}
		for _, f := range e.Files {
			if seen[f.Path] {
				continue
			}
			seen[f.Path] = true
			switch now := fileNow(top, f.Path); {
			case now == "":
				faults = append(faults, fmt.Sprintf("%s, which its tests were seen failing in, is gone or cannot be read "+
					"(record the evidence again with --evidence, or declare the change with changed_after_red)", f.Path))
			case now != f.Red:
				faults = append(faults, fmt.Sprintf("%s changed since its tests were seen failing "+
					"(record the evidence again with --evidence, or declare the change with changed_after_red)", f.Path))
			}
		}
	}
	return faults
}

// recordGreen stores, for an entry that declares a change, the hash at the
// close of each of its files that is no longer the file of the failing run,
// and returns those files.
func recordGreen(top string, e *afspec.EvidenceEntry) []string {
	if e.ChangedAfterRed == nil {
		return nil
	}
	var changed []string
	for i := range e.Files {
		now := fileNow(top, e.Files[i].Path)
		if now == e.Files[i].Red {
			continue
		}
		changed = append(changed, e.Files[i].Path)
		if now != "" {
			e.Files[i].Green = &now
		}
	}
	return changed
}

func hasOrHave(n int) string {
	if n == 1 {
		return "has"
	}
	return "have"
}

// setForced records in p when the task with the given id was closed without
// the checks of its evidence, nil for a task that was not.
func setForced(p *afspec.ProgressV3Json, id int, at *string) {
	for i := range p.Tasks {
		if p.Tasks[i].Id == id {
			p.Tasks[i].Forced = at
		}
	}
}

// setMutation sets the count of the mutation run of the task with the given id
// in p, nil for none.
func setMutation(p *afspec.ProgressV3Json, id int, count *afspec.MutationCount) {
	for i := range p.Tasks {
		if p.Tasks[i].Id == id {
			p.Tasks[i].Mutation = count
		}
	}
}

// setEvidence sets the evidence of the task with the given id in p, nil for
// none.
func setEvidence(p *afspec.ProgressV3Json, id int, entries []afspec.EvidenceEntry) {
	for i := range p.Tasks {
		if p.Tasks[i].Id == id {
			p.Tasks[i].Evidence = entries
		}
	}
}
