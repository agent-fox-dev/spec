package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/specpkg"
)

// lifecycle is the five lifecycle statuses in the order of a package's life:
// the order the list's summary counts them in, and allowed_status names them.
var lifecycle = []string{
	string(afspec.PrdFrontmatterV3JsonStatusDraft),
	string(afspec.PrdFrontmatterV3JsonStatusActive),
	string(afspec.PrdFrontmatterV3JsonStatusSealed),
	string(afspec.PrdFrontmatterV3JsonStatusSuperseded),
	string(afspec.PrdFrontmatterV3JsonStatusArchived),
}

// Result is speca's result. Its fields are the envelope package's
// AdminResult, which a program reading the output decodes into; the methods
// are what the shell asks of a result.
type Result struct {
	envelope.AdminResult

	// What follows is state the shell asks of a result; none of it is written.

	// taskForm marks the result of the task form, whose summary names the
	// changes.
	taskForm bool
	// evidenceForm marks the result of the evidence form, whose summary says
	// whose evidence it recorded.
	evidenceForm bool
	// renderForm marks the result of the render form, whose summary names what
	// it did to spec.md and which suggests nothing.
	renderForm bool
	// migrateForm marks the result of the migrate form, whose summary counts
	// what it did to the packages and which suggests nothing.
	migrateForm bool
	// nextForm marks the result of --next, whose summary says what it chose.
	nextForm bool
	// callNext, where nextSet, is the next of a dry run: the one call that makes
	// the changes, or none. It replaces what the report would suggest, since the
	// result is that of a package that has not changed.
	callNext []cli.Next
	nextSet  bool
	// writable is whether the package the report is of can take a write, as
	// specpkg.Writable says. The report suggests a claim only if it can.
	writable bool
	// writableDirs holds, for each package of a list, whether it can take a
	// write, which an entry of the list does not say. The list suggests no claim
	// for one that cannot.
	writableDirs map[string]bool
	// lifecycle holds the status call the report suggests for the package, if one
	// is, which comes before any suggestion about its tasks. Only the report form
	// sets it.
	lifecycle []cli.Next
	// sentence is the status form's own summary, which it makes where it knows
	// what it did.
	sentence string
	// resumable is true of the failure to move a package under archive/ after
	// its status was written: running the same call again moves it.
	resumable bool
}

// Resumable says whether running the call again continues the work. The shell
// asks the result, and reports it in the error.
func (r *Result) Resumable() bool { return r.resumable }

// Summary is the envelope's one sentence. The fields a form fills say which
// form it was: packages for the list, validation for the verdict, and
// otherwise it is the report.
func (r *Result) Summary() string {
	switch {
	case r.sentence != "":
		return r.sentence
	case r.Gate != nil:
		return r.gateSummary()
	case r.GateReport != nil:
		return r.gateReportSummary()
	case r.EvidenceCheck != nil:
		return r.evidenceCheckSummary()
	case r.EvidenceCheckAll != nil:
		return r.evidenceCheckAllSummary()
	case r.evidenceForm:
		return r.evidenceSummary()
	case r.taskForm:
		return r.taskSummary()
	case r.renderForm:
		return r.renderSummary()
	case r.migrateForm:
		return r.migrateSummary()
	case r.nextForm:
		return r.nextSummary()
	case r.Packages != nil:
		return r.listSummary()
	case r.Validation != nil:
		return r.verdictSummary()
	default:
		return r.reportSummary()
	}
}

// dirName is the name of the package's directory, the one an agent calls it by.
func (r *Result) dirName() string { return filepath.Base(r.SpecDir) }

func (r *Result) reportSummary() string {
	done, total := 0, 0
	if c := r.TaskCounts; c != nil {
		done, total = c.Done, c.Total
	}
	s := fmt.Sprintf("%s: %s %s, %d of %d tasks done", tool, r.dirName(), r.Status, done, total)
	if r.NextTask != nil {
		s += fmt.Sprintf("; next task %d", r.NextTask.ID)
	}
	if r.Valid != nil && !*r.Valid {
		s += "; does not validate"
		if len(r.FailingRules) > 0 {
			s += " (" + strings.Join(r.FailingRules, ", ") + ")"
		}
	}
	return s
}

func (r *Result) verdictSummary() string {
	s := fmt.Sprintf("%s: %s", tool, r.dirName())
	if r.Validation.Valid && r.Validation.ErrorCount == 0 {
		s += " validates"
	} else {
		noun := "errors"
		if r.Validation.ErrorCount == 1 {
			noun = "error"
		}
		s += fmt.Sprintf(" does not validate (%d %s: %s)", r.Validation.ErrorCount, noun,
			strings.Join(specpkg.Rules(entriesOf(r.Validation.Errors)), ", "))
	}
	switch n := len(r.Hints); n {
	case 0:
	case 1:
		s += "; 1 authoring hint"
	default:
		s += fmt.Sprintf("; %d authoring hints", n)
	}
	return s
}

// entriesOf turns reported findings back into the entries Rules reads.
func entriesOf(items []envelope.ValidationItem) []afspec.ValidationEntry {
	entries := make([]afspec.ValidationEntry, len(items))
	for i, it := range items {
		entries[i] = afspec.ValidationEntry{Check: it.Check}
	}
	return entries
}

// taskSummary names what the task form did: the one task and its states, the
// tasks and where they went, or that none changed; and, under --dry-run, that
// nothing was written.
func (r *Result) taskSummary() string {
	s := fmt.Sprintf("%s: %s", tool, r.dirName())
	switch n := len(r.Changes); n {
	case 0:
		s += " no task changed"
	case 1:
		c := r.Changes[0]
		s += fmt.Sprintf(" task %d %s → %s", c.ID, c.From, c.To)
	default:
		ids := make([]string, n)
		for i, c := range r.Changes {
			ids[i] = fmt.Sprint(c.ID)
		}
		s += fmt.Sprintf(" tasks %s → %s", strings.Join(ids, ", "), r.Changes[0].To)
	}
	if r.DryRun {
		s += " (dry run, nothing written)"
	}
	return s
}

// evidenceSummary says whose evidence the evidence form recorded, and how many
// tests it holds; and, under --dry-run, that nothing was written.
func (r *Result) evidenceSummary() string {
	id := r.Changes[0].ID
	tests := 0
	for _, t := range r.Tasks {
		if t.ID == id {
			for _, e := range t.Evidence {
				tests += len(e.Tests)
			}
		}
	}
	s := fmt.Sprintf("%s: %s evidence of task %d recorded, %d tests", tool, r.dirName(), id, tests)
	if r.DryRun {
		s += " (dry run, nothing written)"
	}
	return s
}

// evidenceCheckSummary gives the verify form's verdict, and how many tests of
// how many tasks it ran, or why it ran none.
func (r *Result) evidenceCheckSummary() string {
	ch := r.EvidenceCheck
	if ch.Verdict == envelope.GateVerdictNotRun {
		return fmt.Sprintf("%s: %s evidence not checked: %s", tool, r.dirName(), ch.Reason)
	}
	tests := 0
	for _, task := range ch.Tasks {
		for _, e := range task.Evidence {
			tests += len(e.Tests)
		}
	}
	return fmt.Sprintf("%s: %s evidence %s, %d tests of %d done tasks", tool, r.dirName(), ch.Verdict, tests, len(ch.Tasks))
}

// evidenceCheckAllSummary gives the --all form's verdict over how many
// packages, or why it is not_run.
func (r *Result) evidenceCheckAllSummary() string {
	ch := r.EvidenceCheckAll
	if ch.Verdict == envelope.GateVerdictNotRun {
		return fmt.Sprintf("%s: evidence of every package not checked: %s", tool, ch.Reason)
	}
	return fmt.Sprintf("%s: evidence of every package %s, %d packages", tool, ch.Verdict, len(ch.Packages))
}

// renderSummary counts what the render form did to the packages' spec.md:
// how many were written, how many were unchanged and how many failed, which add
// up to the entries; and, under --dry-run, that nothing was written.
func (r *Result) renderSummary() string {
	counts := map[string]int{}
	for _, e := range r.Rendered {
		counts[e.Rendered]++
	}
	return sweepSummary(counts, r.DryRun)
}

// migrateSummary counts what the migrate form did to the packages: how many
// were written as version 3, how many were version 3 already and how many
// failed, which add up to the entries; and, under --dry-run, that nothing was
// written.
func (r *Result) migrateSummary() string {
	counts := map[string]int{}
	for _, e := range r.Migrated {
		counts[e.Migrated]++
	}
	return sweepSummary(counts, r.DryRun)
}

// sweepSummary is the sentence of a form that goes over packages and writes,
// leaves or fails each: the count of each outcome.
func sweepSummary(counts map[string]int, dryRun bool) string {
	s := fmt.Sprintf("%s: %d %s, %d %s, %d %s", tool, counts[sweepWritten], sweepWritten,
		counts[sweepUnchanged], sweepUnchanged, counts[sweepFailed], sweepFailed)
	if dryRun {
		s += " (dry run, nothing written)"
	}
	return s
}

// gateSummary says the gate's level and verdict, and its seconds, or the
// commit a reused pass came from, or why it could not run.
func (r *Result) gateSummary() string {
	g := r.Gate
	s := fmt.Sprintf("%s: %s %s gate %s", tool, r.dirName(), g.Level, g.Verdict)
	switch {
	case g.Verdict == envelope.GateVerdictNotRun:
		return s + ": " + g.Reason
	case g.Reused != nil:
		commit := g.Reused.Commit
		if len(commit) > 7 {
			commit = commit[:7]
		}
		return s + ", reused from " + commit
	}
	return s + " in " + strconv.FormatFloat(g.Seconds, 'f', -1, 64) + "s"
}

// gateReportSummary counts the runs the report counted.
func (r *Result) gateReportSummary() string {
	g := r.GateReport
	return fmt.Sprintf("%s: %s gate report: %d full, %d task, %d reused", tool, r.dirName(),
		g.Full.Runs, g.Task.Runs, g.Full.Reused+g.Task.Reused)
}

// refused is the result of a call that was refused or failed after the package
// was read: the report of the package as it is, so that the caller sees its
// tasks without another call. It has no sentence of its own, so the envelope's
// summary is the refusal, and no next: a suggestion after a refused claim could
// point one agent at the task another agent holds.
type refused struct{ *Result }

func (refused) Summary() string  { return "" }
func (refused) Next() []cli.Next { return nil }

func (r *Result) listSummary() string {
	noun := "packages"
	if len(r.Packages) == 1 {
		noun = "package"
	}
	counts := map[string]int{}
	unreadable := 0
	for _, p := range r.Packages {
		if p.LoadError != "" {
			unreadable++
			continue
		}
		counts[p.Status]++
	}
	var parts []string
	for _, status := range lifecycle {
		if n := counts[status]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, status))
		}
	}
	if unreadable > 0 {
		parts = append(parts, fmt.Sprintf("%d unreadable", unreadable))
	}
	s := fmt.Sprintf("%s: %d %s", tool, len(r.Packages), noun)
	if len(parts) > 0 {
		s += " (" + strings.Join(parts, ", ") + ")"
	}
	return s
}

// Next suggests only calls that exist: rendering the task to work on with
// specr. The verdict, the gate and the gate report suggest none, and neither
// does a report or a list that has no task to name.
func (r *Result) Next() []cli.Next {
	switch {
	case r.nextSet:
		return r.callNext
	case r.renderForm, r.migrateForm, r.Gate != nil, r.GateReport != nil, r.EvidenceCheck != nil, r.EvidenceCheckAll != nil:
		return nil
	case r.nextForm:
		return r.nextNext()
	case r.Packages != nil:
		return r.listNext()
	case r.Validation != nil:
		return nil
	default:
		return r.reportNext()
	}
}

// reportNext is the report's suggestions: the status call, if there is one,
// then the calls about the next task.
func (r *Result) reportNext() []cli.Next {
	return append(slices.Clone(r.lifecycle), r.taskNext()...)
}

// taskNext is the claim of the next task, where it can be claimed, and the
// render of it.
func (r *Result) taskNext() []cli.Next {
	t := r.NextTask
	if t == nil {
		return nil
	}
	why := fmt.Sprintf("task %d (%s) is the next ready task; render the package scoped to it", t.ID, t.Title)
	if t.State == string(afspec.TaskStateInProgress) {
		why = fmt.Sprintf("task %d (%s) is in progress; render the package scoped to it", t.ID, t.Title)
	}
	render := cli.Next{Tool: "specr", Input: r.SpecDir, Flags: []string{"--task", fmt.Sprint(t.ID)}, Why: why}
	// A ready task is claimed before it is worked on, so the claim comes first,
	// for a package that can take it: a draft, or an active one whose intent
	// still matches its hash. A task already in progress has been claimed.
	if t.State == string(afspec.TaskStatePending) && t.Ready && r.writable {
		return []cli.Next{claimOf(r.SpecDir, *t), render}
	}
	return []cli.Next{render}
}

// claimOf is the call that claims task t of the package at dir: speca's own task
// form, which moves it to in_progress.
func claimOf(dir string, t envelope.TaskInfo) cli.Next {
	return cli.Next{Tool: tool, Input: dir, Flags: []string{"--task", fmt.Sprint(t.ID), "--state", string(afspec.TaskStateInProgress)},
		Why: fmt.Sprintf("task %d (%s) is the next ready task and nothing is in progress; claim it before working on it", t.ID, t.Title)}
}

// listNext names the first package, in list order, that is waiting for
// someone: an active one, not under archive/, with no task in progress and a
// ready task. With none in progress, a package's next task is its first ready
// one.
func (r *Result) listNext() []cli.Next {
	for _, p := range r.Packages {
		if p.Archived || p.LoadError != "" || p.Status != string(afspec.PrdFrontmatterV3JsonStatusActive) ||
			p.TaskCounts == nil || p.TaskCounts.InProgress > 0 || p.NextTask == nil || !p.NextTask.Ready || !r.writableDirs[p.SpecDir] {
			continue
		}
		why := fmt.Sprintf("%s is active with no task in progress; task %d (%s) is the next ready task", p.SpecDir, p.NextTask.ID, p.NextTask.Title)
		return []cli.Next{
			claimOf(p.SpecDir, *p.NextTask),
			{Tool: "specr", Input: p.SpecDir, Flags: []string{"--task", fmt.Sprint(p.NextTask.ID)}, Why: why},
		}
	}
	return nil
}
