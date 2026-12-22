package specrun

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/agent-fox-dev/aflib/envelope"
	"github.com/agent-fox-dev/spec/afspec"
	specenvelope "github.com/agent-fox-dev/spec/envelope"
)

// The landing checks, in the order they are made, by the words that name a
// failed one.
const (
	reasonNotOnBase = "not on the base branch"
	reasonDirty     = "working tree not clean"
	reasonTasksOpen = "tasks still open"
	// The two checks of a package's dropped tasks, made with the forge once
	// the four above hold.
	reasonNoTaskDone    = "no task done"
	reasonDroppedNoItem = "tasks dropped with no open item"
	reasonStalled       = "stalled"
	reasonNoSession     = "the session could not start"
	reasonInterrupted   = "interrupted"
	// A session that ended in an error and left the step unfinished stops
	// with one of these, then a colon and the first line of what it said.
	reasonSessionError = "the session ended with an error"
	reasonAPIError     = "the session ended with an API error"
)

// The check of a landed package's evidence, which comes after the landing
// checks, stops the loop with one of these: the evidence does not hold, or
// speca could not say whether it does (ADR 35).
const (
	reasonEvidenceFailed = "evidence failed"
	reasonEvidenceNotRun = "evidence not run"
)

// evidencePass is the verdict a landed line carries when the evidence of
// every package that requires it was verified.
const evidencePass = "pass"

// noPackageRequiresEvidence is speca's reason for a check that had no
// package to answer for: the landing is recorded without a verdict.
const noPackageRequiresEvidence = "no package requires evidence"

// defaultEvidenceLimit is how long speca may take to verify the evidence of
// every package.
const defaultEvidenceLimit = 30 * time.Minute

// verifyCall is the call that verifies the evidence of every package, as a
// stop and a dry run name it.
const verifyCall = "speca --verify-evidence --all"

// evidenceCheck is what the check at a landing found: the verdict to record
// ("" for none), or the reason the step stops with and what speca found,
// and the tests that were flaky.
type evidenceCheck struct {
	verdict, reason, detail string
	flaky                   []flakyTest
}

// verifyEvidence has speca run again every test recorded as evidence by
// every package that requires evidence, on the base branch as it is, at
// every landing, since a later package can break the evidence of an earlier
// one that it does not depend on: the speca on the host's PATH, in the
// root, in a process group of its own that is ended at the host's limit
// with the groups of the tests it started (ADR 23 has specrun call the
// tools, not link them).
func (r *run) verifyEvidence() evidenceCheck {
	notRun := func(format string, args ...any) evidenceCheck {
		return evidenceCheck{reason: reasonEvidenceNotRun, detail: fmt.Sprintf(format, args...)}
	}
	speca, err := r.host.lookPath("speca")
	if err != nil {
		return notRun("speca is not on the PATH: %s cannot be run", verifyCall)
	}
	limit := r.host.evidenceLimit
	if limit <= 0 {
		limit = defaultEvidenceLimit
	}
	ctx, cancel := context.WithTimeout(r.ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, speca, "--verify-evidence", "--all")
	cmd.Dir, cmd.Env = r.root, r.host.env
	stdout, stderr := capped{left: maxVerifyOutput}, capped{left: maxVerifyOutput}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 5 * time.Second
	isolateTree(cmd)
	runErr := cmd.Run()
	switch {
	case r.ctx.Err() != nil:
		return evidenceCheck{reason: reasonInterrupted}
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return notRun("%s was still running after %s and was ended", verifyCall, limit)
	}
	env, decodeErr := specenvelope.DecodeSpeca(stdout.buf.Bytes())
	if runErr != nil {
		if decodeErr == nil && env.Error != nil && env.Error.Message != "" {
			return notRun("%s", env.Error.Message)
		}
		return notRun("%s failed: %v%s", verifyCall, runErr, firstLine(stderr.buf.String()))
	}
	if decodeErr != nil || env.Result == nil || env.Result.EvidenceCheckAll == nil {
		return notRun("the output of %s could not be read as an envelope with an evidence_check_all", verifyCall)
	}
	check := env.Result.EvidenceCheckAll
	switch check.Verdict {
	case specenvelope.GateVerdictPass:
		out := evidenceCheck{verdict: evidencePass}
		for _, f := range check.Flaky {
			out.flaky = append(out.flaky, flakyTest{SpecDir: f.SpecDir, Test: f.Test})
		}
		return out
	case specenvelope.GateVerdictFail:
		return evidenceCheck{reason: reasonEvidenceFailed, detail: evidenceFaults(check)}
	}
	switch {
	case check.Reason == noPackageRequiresEvidence:
		return evidenceCheck{}
	case check.Reason != "":
		return notRun("%s", check.Reason)
	}
	return notRun("%s answered %q", verifyCall, check.Verdict)
}

// maxVerifyOutput is how much of speca's output the check keeps: an envelope
// that names every test of every package is far below it.
const maxVerifyOutput = 16 << 20

// capped keeps the first bytes written to it, up to left, and drops the rest.
type capped struct {
	buf  bytes.Buffer
	left int
}

func (c *capped) Write(p []byte) (int, error) {
	keep := min(len(p), c.left)
	c.buf.Write(p[:keep])
	c.left -= keep
	return len(p), nil
}

// evidenceFaults names what a failed check found, each with its package:
// each test that is not pass with its status, each task that could not be
// verified, and the check's own reason, which the flaky tests give.
func evidenceFaults(check *specenvelope.EvidenceCheckAll) string {
	var faults []string
	for _, p := range check.Packages {
		for _, task := range p.Tasks {
			if task.Unverified != "" {
				faults = append(faults, fmt.Sprintf("%s: task %d is unverified (%s)", p.SpecDir, task.ID, task.Unverified))
			}
			for _, e := range task.Evidence {
				for _, t := range e.Tests {
					if t.Status != "pass" && t.Status != "flaky" && t.Status != "amended" && t.Status != "environment" {
						faults = append(faults, fmt.Sprintf("%s: %s is %s (task %d, %s)", p.SpecDir, t.Test, t.Status, task.ID, e.Covers))
					}
				}
			}
		}
	}
	if check.Reason != "" {
		faults = append(faults, check.Reason)
	}
	return strings.Join(faults, "; ")
}

// firstLine is the first line of what a command wrote, after a colon; ""
// when it wrote nothing.
func firstLine(out string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	if line == "" {
		return ""
	}
	return ": " + line
}

// droppedTasks holds a package that passed the landing checks to what it
// dropped: a dropped task is work the package does not do, so the package
// lands only when at least one task is done and an open issue of the package
// (af:from-<id>, or titled for it) tracks what was left out. A session that
// drops every task has not implemented the package, whatever it merged. It
// returns "" for a package that dropped nothing, or the reason the step stops
// with and the tasks it is about.
func (r *run) droppedTasks(specDir string) (reason, detail string) {
	spec, err := afspec.LoadSpec(filepath.Join(r.root, filepath.FromSlash(specDir)))
	if err != nil {
		return "", ""
	}
	var dropped []string
	done := 0
	for _, t := range spec.Plan() {
		switch t.State {
		case afspec.TaskStateDropped:
			dropped = append(dropped, fmt.Sprint(t.Id))
		case afspec.TaskStateDone:
			done++
		}
	}
	if len(dropped) == 0 {
		return "", ""
	}
	which := fmt.Sprintf("%s dropped %s", specDir, countedTasks(dropped))
	if done == 0 {
		return reasonNoTaskDone, which + " and did none"
	}
	open, err := r.listOpen(nil)
	if err != nil {
		if r.ctx.Err() != nil {
			return reasonInterrupted, ""
		}
		return fmt.Sprintf("%s: listing the open issues: %v", reasonDroppedNoItem, err), which
	}
	if len(issuesOf(open, spec.SpecID, filepath.Base(specDir))) == 0 {
		return reasonDroppedNoItem, fmt.Sprintf("%s, and no open issue carries af:from-%s or is titled %q",
			which, spec.SpecID, filepath.Base(specDir)+": …")
	}
	return "", ""
}

// countedTasks is "task 2" or "tasks 1, 2 and 3".
func countedTasks(ids []string) string {
	switch len(ids) {
	case 1:
		return "task " + ids[0]
	default:
		return "tasks " + strings.Join(ids[:len(ids)-1], ", ") + " and " + ids[len(ids)-1]
	}
}

// The stops of a landing, by the words that name them.
const (
	reasonGateFailed  = "gate failed"
	reasonGateNotRun  = "gate not run"
	reasonMergeFailed = "merge failed"
	reasonPushFailed  = "push failed"
)

// warnWorkBranchKept is raised for a landed package whose work branch could
// not be deleted.
const warnWorkBranchKept envelope.WarnCode = "work_branch_kept"

// land merges the step's reviewed work branch into the up-to-date base
// branch with --no-ff, runs the full gate and the check of every package's
// evidence on the merged tree, pushes the base branch and deletes the work
// branch, with no session: merging, gating and pushing are the same every
// time. A merged tree that fails a check is taken off the base branch, which
// was never pushed with it.
func (r *run) land(st *pkgStep) (reason, detail string, check evidenceCheck) {
	if _, err := gitOutput(r.root, "switch", "--quiet", r.base); err != nil {
		return fmt.Sprintf("%s: the base branch %s could not be checked out: %v", reasonMergeFailed, r.base, err), "", check
	}
	if _, err := gitOutput(r.root, "pull", "--quiet", "--ff-only", "origin", r.base); err != nil {
		// The work branch is where the step left the work.
		_, _ = gitOutput(r.root, "switch", "--quiet", st.branch)
		return fmt.Sprintf("%s: the base branch %s could not be brought up to date: %v", reasonMergeFailed, r.base, err), "", check
	}
	before, err := gitOutput(r.root, "rev-parse", "HEAD")
	if err != nil {
		return fmt.Sprintf("%s: %v", reasonMergeFailed, err), "", check
	}
	if _, err := gitOutput(r.root, append([]string{"merge", "--quiet", "--no-ff", "--cleanup=whitespace"}, r.mergeMessage(st)...)...); err != nil {
		_, _ = gitOutput(r.root, "merge", "--abort")
		return fmt.Sprintf("%s: %v", reasonMergeFailed, err), "", check
	}
	undo := func() { _, _ = gitOutput(r.root, "reset", "--quiet", "--hard", before) }
	if reason, detail := r.gateFull(st.dir); reason != "" {
		undo()
		return reason, detail, check
	}
	if check = r.verifyEvidence(); check.reason != "" {
		undo()
		return check.reason, check.detail, check
	}
	if _, err := gitOutput(r.root, "push", "--quiet", "origin", r.base); err != nil {
		undo()
		return fmt.Sprintf("%s: %v", reasonPushFailed, err), "", check
	}
	r.deleteWorkBranch(st.branch)
	return "", "", check
}

// mergeMessage is the merge's message and the branch it merges, as git
// merge takes them: the subject names the package and its title; the body
// holds the implementing session's summary and the review rounds, with each
// round's binding findings; the AF-Run trailer holds its run object, which
// the ledger reads back from the merge commit.
func (r *run) mergeMessage(st *pkgStep) []string {
	title := ""
	if st.result.Package != nil {
		title = st.result.Package.Title
	}
	counts := make([]string, len(st.binding))
	for i, n := range st.binding {
		counts[i] = fmt.Sprint(n)
	}
	body := strings.TrimSpace(st.result.Summary)
	if body != "" {
		body += "\n\n"
	}
	body += fmt.Sprintf("Reviews: %d, binding findings: [%s]", len(st.binding), strings.Join(counts, ", "))
	args := []string{"-m", fmt.Sprintf("Merge %s: %s", st.subject, title), "-m", body}
	var run bytes.Buffer
	if json.Compact(&run, st.result.Run) == nil && run.Len() > 0 {
		args = append(args, "-m", "AF-Run: "+run.String())
	}
	return append(args, st.branch)
}

// gateFull has speca run the package's full gate on the tree checked out:
// "" when it passes, or the reason the landing stops with and the failing
// command's tail or why the gate did not run.
func (r *run) gateFull(specDir string) (reason, detail string) {
	notRun := func(format string, args ...any) (string, string) {
		return reasonGateNotRun, fmt.Sprintf(format, args...)
	}
	speca, err := r.host.lookPath("speca")
	if err != nil {
		return notRun("speca is not on the PATH: the full gate cannot be run")
	}
	limit := r.host.evidenceLimit
	if limit <= 0 {
		limit = defaultEvidenceLimit
	}
	ctx, cancel := context.WithTimeout(r.ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, speca, specDir, "--gate", "full")
	cmd.Dir, cmd.Env = r.root, r.host.env
	stdout, stderr := capped{left: maxVerifyOutput}, capped{left: maxVerifyOutput}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 5 * time.Second
	isolateTree(cmd)
	runErr := cmd.Run()
	switch {
	case r.ctx.Err() != nil:
		return reasonInterrupted, ""
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return notRun("speca %s --gate full was still running after %s and was ended", specDir, limit)
	}
	env, decodeErr := specenvelope.DecodeSpeca(stdout.buf.Bytes())
	if decodeErr != nil || env.Result == nil || env.Result.Gate == nil {
		if runErr != nil {
			return notRun("speca %s --gate full failed: %v%s", specDir, runErr, firstLine(stderr.buf.String()))
		}
		return notRun("the output of speca %s --gate full could not be read as an envelope with a gate", specDir)
	}
	gate := env.Result.Gate
	switch gate.Verdict {
	case specenvelope.GateVerdictPass:
		return "", ""
	case specenvelope.GateVerdictFail:
		for _, c := range gate.Commands {
			if c.Tail != nil {
				return reasonGateFailed, fmt.Sprintf("%s: %s", c.Name, strings.TrimSpace(*c.Tail))
			}
		}
		return reasonGateFailed, ""
	}
	return notRun("%s", gate.Reason)
}

// deleteWorkBranch deletes the landed work branch on origin and here. One
// that origin keeps is a warning: the package landed all the same.
func (r *run) deleteWorkBranch(branch string) {
	if _, err := gitOutput(r.root, "push", "--quiet", "origin", "--delete", branch); err != nil {
		r.warn(warnWorkBranchKept, envelope.SeverityLow, "land",
			fmt.Sprintf("the work branch %s could not be deleted on origin, and is kept there: %v", branch, err))
	}
	_, _ = gitOutput(r.root, "branch", "--quiet", "-D", branch)
}
