package specrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/agent-fox-dev/spec/afspec"
	specenvelope "github.com/agent-fox-dev/spec/envelope"
)

// The landing checks, in the order they are made, by the words that name a
// failed one.
const (
	reasonNotOnBase = "not on the base branch"
	reasonDirty     = "working tree not clean"
	reasonHeadStill = "HEAD did not move"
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

// evidencePass is the verdict a landed line carries for a package whose
// evidence was verified.
const evidencePass = "pass"

// defaultEvidenceLimit is how long speca may take to verify a package's
// evidence.
const defaultEvidenceLimit = 30 * time.Minute

// verifyCall is the call that verifies the evidence of the package in
// specDir, as a dry run names it.
func verifyCall(specDir string) string { return "speca " + specDir + " --verify-evidence" }

// requiresEvidence reports whether the package in specDir, a path from the
// root, closes its tasks on evidence.
func (r *run) requiresEvidence(specDir string) bool {
	spec, err := afspec.LoadSpec(filepath.Join(r.root, filepath.FromSlash(specDir)))
	return err == nil && spec.RequiresEvidence()
}

// verifyEvidence has speca run again every test recorded as evidence for the
// package in specDir, on the tree as it is, for a package that requires
// evidence: the speca on the host's PATH, in the root, in a process group of
// its own that is ended at the host's limit with the groups of the tests it
// started (ADR 23 has specrun call the
// tools, not link them). It returns the verdict to record, "" for a package
// that requires none, or the reason the step stops with and what speca
// found.
func (r *run) verifyEvidence(specDir string) (verdict, reason, detail string) {
	if !r.requiresEvidence(specDir) {
		return "", "", ""
	}
	notRun := func(format string, args ...any) (string, string, string) {
		return "", reasonEvidenceNotRun, fmt.Sprintf(format, args...)
	}
	speca, err := r.host.lookPath("speca")
	if err != nil {
		return notRun("speca is not on the PATH: %s cannot be run", verifyCall(specDir))
	}
	limit := r.host.evidenceLimit
	if limit <= 0 {
		limit = defaultEvidenceLimit
	}
	ctx, cancel := context.WithTimeout(r.ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, speca, specDir, "--verify-evidence")
	cmd.Dir, cmd.Env = r.root, r.host.env
	stdout, stderr := capped{left: maxVerifyOutput}, capped{left: maxVerifyOutput}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 5 * time.Second
	isolateTree(cmd)
	runErr := cmd.Run()
	switch {
	case r.ctx.Err() != nil:
		return "", reasonInterrupted, ""
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return notRun("%s was still running after %s and was ended", verifyCall(specDir), limit)
	}
	env, decodeErr := specenvelope.DecodeSpeca(stdout.buf.Bytes())
	if runErr != nil {
		if decodeErr == nil && env.Error != nil && env.Error.Message != "" {
			return notRun("%s", env.Error.Message)
		}
		return notRun("%s failed: %v%s", verifyCall(specDir), runErr, firstLine(stderr.buf.String()))
	}
	if decodeErr != nil || env.Result == nil || env.Result.EvidenceCheck == nil {
		return notRun("the output of %s could not be read as an envelope with an evidence_check", verifyCall(specDir))
	}
	check := env.Result.EvidenceCheck
	switch check.Verdict {
	case specenvelope.GateVerdictPass:
		return evidencePass, "", ""
	case specenvelope.GateVerdictFail:
		return "", reasonEvidenceFailed, evidenceFaults(check)
	}
	if check.Reason != "" {
		return notRun("%s", check.Reason)
	}
	return notRun("%s answered %q", verifyCall(specDir), check.Verdict)
}

// maxVerifyOutput is how much of speca's output the check keeps: an envelope
// that names every test of a package is far below it.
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

// evidenceFaults names what a failed evidence check found: each test that is
// not pass with its status, and each task that could not be verified.
func evidenceFaults(check *specenvelope.EvidenceCheck) string {
	var faults []string
	for _, task := range check.Tasks {
		if task.Unverified != "" {
			faults = append(faults, fmt.Sprintf("task %d is unverified (%s)", task.ID, task.Unverified))
		}
		for _, e := range task.Evidence {
			for _, t := range e.Tests {
				if t.Status != "pass" {
					faults = append(faults, fmt.Sprintf("%s is %s (task %d, %s)", t.Test, t.Status, task.ID, e.Covers))
				}
			}
		}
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

// landed checks from the repository that the package in dir landed: the base
// branch is checked out, the working tree is clean, HEAD is not before, and
// the package has no task pending or in progress. It returns the first check
// that fails, or "".
func (r *run) landed(dir, before string) string {
	w, err := worktreeOf(r.root)
	switch {
	case err != nil || w.branch != r.base:
		return reasonNotOnBase
	case !w.clean:
		return reasonDirty
	case w.head == "" || w.head == before:
		return reasonHeadStill
	}
	spec, err := afspec.LoadSpec(dir)
	if err != nil || len(spec.OpenTasks()) > 0 {
		return reasonTasksOpen
	}
	return ""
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

// wouldVerify is the call a step for the package in specDir would end with,
// "" for a package that requires no evidence.
func (r *run) wouldVerify(specDir string) string {
	if !r.requiresEvidence(specDir) {
		return ""
	}
	return verifyCall(specDir)
}
