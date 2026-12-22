// Package specrun is the implementation loop: it runs /af-impl on one spec
// package after another, each in a fresh claude -p session, until every
// package is done, and checks from the repository that each landed instead of
// trusting the session (ADR 23). It imports nothing that links a model
// client: the sessions are claude's.
package specrun

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/agent-fox-dev/aflib/envelope"
	"github.com/agent-fox-dev/aflib/issuex"
	"github.com/agent-fox-dev/spec"
	"github.com/agent-fox-dev/spec/afspec"
)

const tool = "specrun"

// Result is specrun's result.
type Result struct {
	// Landed is the packages that landed in this run, by directory name, in order.
	Landed []string `json:"landed"`
	// AllDone is true when no package is open.
	AllDone bool `json:"all_done"`
	// Waiting is the open packages that cannot start, each with why.
	Waiting []Waiting `json:"waiting,omitempty"`
	// Stopped is the step the loop stopped at, when it stopped.
	Stopped *Stopped `json:"stopped,omitempty"`
	// DryRun is true under --dry-run.
	DryRun bool `json:"dry_run,omitempty"`
	// NextStep is the step a dry run would take.
	NextStep *NextStep `json:"next_step,omitempty"`
	// Versions is what the run runs.
	Versions *Versions `json:"versions,omitempty"`
	// WouldChange and WouldStop are, under --dry-run with a forge, what the
	// label rules would change as the labels now stand and the issues the
	// stop rule would name.
	WouldChange []labelChange `json:"would_change,omitzero"`
	WouldStop   []StopIssue   `json:"would_stop,omitzero"`
	// WouldAdopt is, under --dry-run, the issues a due reconcile would hand
	// over for adoption.
	WouldAdopt []adoptEntry `json:"would_adopt,omitzero"`
	// RepairQueue is, under --dry-run with a forge, the repair queue the
	// labels give now, in order and capped by --repair-max.
	RepairQueue []queued `json:"repair_queue,omitzero"`
	// OpenDeviations are the open deviations no person has settled, oldest
	// first, after a reconcile.
	OpenDeviations []OpenDeviation `json:"open_deviations,omitzero"`
	// RunID names this run, and RunDir is the directory of the log
	// directory that holds its sessions' files; both absent before the log
	// directory is ready, and under --dry-run.
	RunID  string `json:"run_id,omitempty"`
	RunDir string `json:"run_dir,omitempty"`
	// Diagnosis is where the repository stands, read from git, when the loop
	// stopped at a step it keeps to take up again or the base branch could
	// not be brought up to date; under --dry-run, for such a step.
	Diagnosis *Diagnosis `json:"diagnosis,omitempty"`
	// Recovery is what to do, in order, before running specrun again
	// continues the work.
	Recovery []RecoveryStep `json:"recovery,omitzero"`
	// StoppedAsAsked is true when an interrupt asked the loop to stop and it
	// stopped between steps, with no step left to take up again.
	StoppedAsAsked bool `json:"stopped_as_asked,omitempty"`
}

// OpenDeviation is an open deviation that carries neither af:accepted nor
// af:rejected.
type OpenDeviation struct {
	Number    int    `json:"number"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	CreatedAt string `json:"created_at"`
}

// Waiting is an open package that cannot start, as speca --next words it.
type Waiting struct {
	SpecDir string   `json:"spec_dir"`
	SpecID  string   `json:"spec_id,omitempty"`
	WaitsOn []string `json:"waits_on,omitempty"`
	Reason  string   `json:"reason"`
}

// Stopped is the step the loop stopped at, and why.
type Stopped struct {
	Step    string `json:"step"`
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Reason  string `json:"reason"`
	// Detail is what the check that stopped the step found, where the
	// reason alone does not say: the tests and tasks of evidence that did
	// not hold, or why it could not be checked.
	Detail string `json:"detail,omitempty"`
	// Issues are the serious defects a stop on them names.
	Issues []StopIssue `json:"issues,omitempty"`
	// SessionReport is the start of what the step's session said last, and
	// Log the file that holds all of it; absent when it said nothing.
	SessionReport string `json:"session_report,omitempty"`
	Log           string `json:"log,omitempty"`
	// Findings are what a review left unresolved: the binding findings of
	// the last review, the findings a rework failed, or the finding of a
	// merge that conflicted or a merged tree that failed its checks.
	Findings []StopFinding `json:"findings,omitempty"`
	// Branch is the work branch a review left unresolved, which origin
	// keeps.
	Branch string `json:"branch,omitempty"`
}

// StopFinding is one finding a stop names.
type StopFinding struct {
	ID        string `json:"id"`
	Criterion string `json:"criterion,omitempty"`
	Text      string `json:"text"`
}

// StopIssue is an open defect the stop rule names.
//
// A package the loop would not start is an entry too, under --dry-run: its
// SpecDir and the Reason, with no issue.
type StopIssue struct {
	Number   int    `json:"number,omitempty"`
	URL      string `json:"url,omitempty"`
	Title    string `json:"title,omitempty"`
	Severity string `json:"severity,omitempty"`
	SpecDir  string `json:"spec_dir,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// NextStep is a step: its kind and the package it is for.
type NextStep struct {
	Kind    string `json:"kind"`
	SpecDir string `json:"spec_dir"`
	// Resumes is true when the step takes up a step an earlier run stopped
	// at.
	Resumes bool `json:"resumes,omitempty"`
	// Verifies is the call the step ends with for a package that requires
	// evidence, before its landing is recorded; absent for one that does
	// not.
	Verifies string `json:"verifies,omitempty"`
}

// The one kind of step in this version: implement the next package.
const kindImplement = "implement"

// run is one call of specrun.
type run struct {
	host     host
	ctx      context.Context
	opts     *options
	stdout   io.Writer
	stderr   io.Writer
	started  time.Time
	root     string // the repository's top level
	specsDir string
	base     string // the base branch
	// logDir holds the ledger of every run; runDir, under it, this run's
	// files, and runID names this run.
	logDir    string
	runDir    string
	runID     string
	runRecord *runRecord
	// statePath is the state file, and state what it holds.
	statePath string
	state     state
	holding   bool // this run holds the repository, as state.Owner says
	forge     issuex.Client
	repo      issuex.Repo
	result    *Result
	warnings  []envelope.Warning
	// asked is set by the first interrupt: the loop starts no further step.
	asked atomic.Bool
}

// warn records a warning of the run in its result and says it on stderr as
// it happens.
func (r *run) warn(code envelope.WarnCode, severity, stage, msg string) {
	r.warnings = append(r.warnings, envelope.Warning{Code: code, Severity: severity, Stage: stage, Message: msg})
	fmt.Fprintf(r.stderr, "%s: warning: %s\n", tool, msg)
}

// failure is a call that did not do its job: the stage, the category and the
// words of envelope.ErrorInfo.
func failure(stage, category, format string, args ...any) *envelope.ErrorInfo {
	return &envelope.ErrorInfo{Stage: stage, Category: category, Message: fmt.Sprintf(format, args...),
		Retryable: envelope.RetryableFor(category)}
}

// Main runs specrun with argv and returns its exit code. It writes exactly one
// envelope to stdout, except for --help and --version, which are for a person.
func Main(argv []string, stdout, stderr io.Writer) int {
	return runOn(processHost(), argv, stdout, stderr)
}

// runOn is Main on the host h.
func runOn(h host, argv []string, stdout, stderr io.Writer) int {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The stderr of a run is written by the loop, the base branch's watch and
	// the signal handler.
	stderr = &lockedWriter{w: stderr}
	r := &run{host: h, ctx: ctx, stdout: stdout, stderr: stderr, started: time.Now()}
	defer r.handleSignals(cancel)()
	opts, err := parseOptions(argv, h.lookup)
	if errors.Is(err, flag.ErrHelp) {
		printUsage(stderr)
		return envelope.ExitOK
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", tool, err)
		return r.emit(envelope.ExitUsage, "", failure("usage", envelope.CategoryUsage, "%v", err))
	}
	r.opts = opts
	if opts.version {
		fmt.Fprintf(stdout, "%s %s\n", tool, spec.Identity())
		return envelope.ExitOK
	}
	if f := r.locate(); f != nil {
		return r.emit(envelope.ExitFailed, "", f)
	}
	if opts.dryRun {
		_ = r.connect() // a dry run warns, and writes to no forge
		return r.dryRun()
	}
	if opts.ledger {
		return r.printLedger()
	}
	if opts.resetState {
		return r.resetState()
	}
	defer r.release()
	return r.loop()
}

// handleSignals makes an interrupt a request to stop between steps, and a
// second interrupt or a termination an immediate stop: that ends the session
// with everything it started, and the step is left to be taken up again.
// Stopping between steps loses nothing, where an immediate stop loses the
// work of the task in progress and leaves it in the working tree. The
// session runs in a process group of its own, so the terminal's interrupt
// does not reach it. The returned function stops the handling.
func (r *run) handleSignals(cancel context.CancelFunc) func() {
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case sig := <-ch:
				if sig == os.Interrupt && r.asked.CompareAndSwap(false, true) {
					fmt.Fprintf(r.stderr, "%s: stopping once the step in progress ends; interrupt again to stop now\n", tool)
					continue
				}
				cancel()
			}
		}
	}()
	return func() {
		signal.Stop(ch)
		close(done)
	}
}

// reasonAsked is the reason of a step not started because an interrupt asked
// the loop to stop.
const reasonAsked = "stopped as asked"

// askedToStop is the stop of a step about to start, when an interrupt asked
// the loop to stop; nil otherwise.
func (r *run) askedToStop(kind, subject string) *Stopped {
	if !r.asked.Load() {
		return nil
	}
	return &Stopped{Kind: kind, Subject: subject, Reason: reasonAsked}
}

// lockedWriter serialises the writes of several goroutines to one writer.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// locate finds the repository the working directory is in, and its spec root.
func (r *run) locate() *envelope.ErrorInfo {
	if _, err := r.host.lookPath("git"); err != nil {
		return failure("preflight", "environment", "git is not on PATH: specrun reads and moves the repository through it")
	}
	top, err := gitOutput(r.host.dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return failure("preflight", "input", "the working directory is not in a git repository: %v", err)
	}
	r.root = top
	r.specsDir = afspec.ResolveSpecsDir("", top)
	r.result = &Result{Landed: []string{}}
	return nil
}

// display shows a path under the repository relative to it, with slashes, as
// speca shows a package directory.
func (r *run) display(path string) string {
	if rel, err := filepath.Rel(r.root, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(rel)
	}
	return path
}

// choose asks afspec for the next package, as speca --next does. It returns
// the package, or the failure that ends the call: nothing open is not one.
func (r *run) choose() (*afspec.NextPackage, *envelope.ErrorInfo) {
	choice, err := afspec.ChooseNext(r.specsDir, r.display)
	var cycle *afspec.CycleError
	switch {
	case errors.As(err, &cycle):
		return nil, failure("graph", "input", "%s", cycle.Error())
	case err != nil:
		return nil, failure("preflight", "input", "the spec root %s could not be read: %v", r.display(r.specsDir), err)
	}
	r.result.Waiting = nil
	for _, w := range choice.Waiting {
		r.result.Waiting = append(r.result.Waiting, Waiting{SpecDir: w.Dir, SpecID: w.SpecID, WaitsOn: w.WaitsOn, Reason: w.Reason})
	}
	r.result.AllDone = choice.AllDone
	if choice.Next == nil && !choice.AllDone {
		return nil, failure("waiting", "input", "no package can start: %d open package(s) wait on something no run can finish", len(choice.Waiting))
	}
	return choice.Next, nil
}

// dryRun reports the next step, or why there is none, and changes nothing.
func (r *run) dryRun() int {
	r.result.DryRun = true
	r.base = baseBranch(r.root)
	if f := r.wouldDo(); f != nil {
		return r.emit(envelope.ExitFailed, "", f)
	}
	next, f := r.choose()
	if f != nil && f.Stage != "waiting" {
		return r.emit(envelope.ExitFailed, "", f)
	}
	// A stopped step is taken up before anything else is chosen, a due
	// reconcile included, as the loop does.
	if step := r.stoppedStep(); step != nil {
		r.result.Diagnosis = r.diagnose(step)
		r.result.Recovery = r.recovery(r.result.Diagnosis, step)
		if spec := r.wouldResume(step); spec != nil {
			next = &afspec.NextPackage{Dir: step.SpecDir, Spec: spec}
			r.result.NextStep = &NextStep{Kind: kindImplement, SpecDir: step.SpecDir, Resumes: true, Verifies: verifyCall}
			r.result.AllDone = false
		}
	}
	if r.result.NextStep == nil && r.forge != nil && r.reconcileDue(r.result.AllDone) {
		if f := r.wouldReconcile(); f != nil {
			return r.emit(envelope.ExitFailed, "", f)
		}
		return r.emit(envelope.ExitOK, fmt.Sprintf("%s: dry run; the next step is a reconcile, %d issue(s) to adopt", tool, len(r.result.WouldAdopt)), nil)
	}
	switch {
	case next != nil && r.result.NextStep != nil:
		summary := fmt.Sprintf("%s: dry run; the next step takes up %s %s again", tool, kindImplement, next.Dir)
		if c := r.result.Diagnosis.Cause; c != "" {
			summary += ": " + c
		}
		r.printStop(nil)
		return r.emit(envelope.ExitOK, summary, nil)
	case next != nil:
		r.result.NextStep = &NextStep{Kind: kindImplement, SpecDir: next.Dir, Verifies: verifyCall}
		if why := r.handoffsRefuse(next); why != "" {
			r.result.WouldStop = append(r.result.WouldStop, StopIssue{SpecDir: next.Dir, Reason: why})
		}
		return r.emit(envelope.ExitOK, fmt.Sprintf("%s: dry run; the next step is %s %s", tool, kindImplement, next.Dir), nil)
	case r.result.AllDone:
		return r.emit(envelope.ExitOK, tool+": dry run; every package is done", nil)
	default:
		return r.emit(envelope.ExitOK, fmt.Sprintf("%s: dry run; no package can start, %d waiting", tool, len(r.result.Waiting)), nil)
	}
}

// loop runs one step at a time until every package is done, a step stops, or
// --max packages have landed. Before every step the base branch is checked
// out and pulled.
func (r *run) loop() int {
	if _, err := r.host.lookPath("claude"); err != nil {
		return r.emit(envelope.ExitFailed, "", failure("preflight", "environment",
			"claude is not on PATH: every session is a claude -p process"))
	}
	if f := r.versions(); f != nil {
		return r.emit(envelope.ExitFailed, "", f)
	}
	if f := r.connect(); f != nil {
		return r.emit(envelope.ExitFailed, "", f)
	}
	if f := r.loadState(); f != nil {
		return r.emit(envelope.ExitFailed, "", f)
	}
	if code, f := r.prepareLogDir(); f != nil {
		return r.emit(code, "", f)
	}
	r.base = baseBranch(r.root)
	schemed := false // the scheme is made from the spec root the first pull brings
	for {
		if r.opts.max > 0 && len(r.result.Landed) >= r.opts.max {
			if _, f := r.choose(); f == nil && r.result.AllDone {
				return r.finalReconcile()
			}
			return r.emit(envelope.ExitOK, fmt.Sprintf("%s: landed %d, as --max %d asks", tool, len(r.result.Landed), r.opts.max), nil)
		}
		before, f := r.syncBase()
		if f != nil {
			return r.emit(envelope.ExitFailed, "", f)
		}
		r.hold()
		if !schemed {
			if f := r.createScheme(r.ctx); f != nil {
				return r.emit(envelope.ExitFailed, "", f)
			}
			schemed = true
		}
		if run := r.state.Running; run != nil && run.Kind == kindReconcile {
			if stop := r.reconcile(); stop != nil {
				return r.stop(stop)
			}
		}
		if run := r.state.Running; run != nil && run.Kind == kindRepair {
			n, _ := strconv.Atoi(run.Subject)
			if stop := r.rerunRepair(n); stop != nil {
				return r.stop(stop)
			}
		}
		next, stop := r.resume()
		if stop != nil {
			return r.stop(stop)
		}
		if stop := r.fileOwedAtStart(); stop != nil {
			return r.stop(stop)
		}
		if stop := r.recheckLabels(); stop != nil {
			return r.stop(stop)
		}
		if stop := r.recheckDefects(); stop != nil {
			return r.stop(stop)
		}
		if stop := r.drainQueue(); stop != nil {
			return r.stop(stop)
		}
		// A reconcile already due, as after a restart, comes before any package.
		if next == nil && r.reconcileDue(false) {
			if stop := r.reconcile(); stop != nil {
				return r.stop(stop)
			}
		}
		if next == nil {
			var f *envelope.ErrorInfo
			if next, f = r.choose(); f != nil {
				return r.emit(envelope.ExitFailed, "", f)
			}
		}
		if next == nil {
			return r.finalReconcile()
		}
		if stop := r.implement(next, before); stop != nil {
			return r.stop(stop)
		}
		if r.reconcileDue(false) {
			if stop := r.reconcile(); stop != nil {
				return r.stop(stop)
			}
		}
	}
}

// stop ends the loop at the step.
//
// A step the state keeps to take up again is explained: what git shows of
// the repository, what the session said last, and what to do before running
// specrun again continues it.
func (r *run) stop(s *Stopped) int {
	if s.Reason == reasonAsked {
		// Nothing stopped: the step was not started, and the state holds
		// nothing to take up again.
		r.result.StoppedAsAsked = true
		next := s.Kind
		if s.Subject != "" && s.Subject != s.Kind {
			next += " " + s.Subject
		}
		return r.emit(envelope.ExitOK, fmt.Sprintf("%s: stopped as asked, before %s; landed %d", tool, next, len(r.result.Landed)), nil)
	}
	r.result.Stopped = s
	resumable := r.explainStop(s)
	f := failure(stopStage(s.Reason), stopCategory(s.Reason), "%s %s: %s", s.Kind, s.Subject, withDetail(s.Reason, s.Detail))
	if d := r.result.Diagnosis; d != nil && d.Cause != "" {
		f.Message += ": " + d.Cause
	}
	f.Resumable = resumable
	r.printStop(s)
	return r.emit(envelope.ExitFailed, fmt.Sprintf("%s: stopped at %s: %s; landed %d", tool, s.Step, s.Reason,
		len(r.result.Landed)), f)
}

// withDetail is a stop's reason followed by what the check found, when it
// found something to say.
func withDetail(reason, detail string) string {
	if detail == "" {
		return reason
	}
	return reason + ": " + detail
}

// stopCategory is the category of the failure a stopped step is reported
// with: an API error a session ended with may pass when the step runs again;
// every other stop needs somebody to look first.
func stopCategory(reason string) string {
	if strings.HasPrefix(reason, reasonAPIError) {
		return envelope.CategoryAPI
	}
	return envelope.CategoryInput
}

// recheckLabels applies the label rules a forge call cut short in an earlier
// run, before a step is chosen.
func (r *run) recheckLabels() *Stopped {
	dir := r.state.LabelCheck
	if dir == "" && len(r.state.PendingComments) == 0 {
		return nil
	}
	err := r.postPending()
	if err == nil && dir != "" {
		err = r.checkLabels(dir)
	}
	if err != nil {
		return &Stopped{Step: "labels-" + filepath.Base(dir), Kind: "labels", Subject: filepath.Base(dir), Reason: err.Error()}
	}
	r.state.LabelCheck = ""
	r.saveState()
	return nil
}

// recheckDefects stops before a step is chosen while the last package that
// landed still has an open defect of a severity in --stop-on.
func (r *run) recheckDefects() *Stopped {
	dir := r.state.LastLanded
	if dir == "" {
		return nil
	}
	issues, err := r.seriousDefects(dir)
	subject := filepath.Base(dir)
	// The same stop the landing made: its step is the package's last ledger line.
	s := &Stopped{Step: stepName(0, kindImplement, subject), Kind: kindImplement, Subject: subject}
	if lines, _ := readLedger(r.logDir); len(lines) > 0 {
		for i := len(lines) - 1; i >= 0; i-- {
			if lines[i].Kind == kindImplement && lines[i].Subject == subject {
				s.Step = stepName(i+1, kindImplement, subject)
				break
			}
		}
	}
	switch {
	case err != nil:
		s.Reason = err.Error()
	case len(issues) > 0:
		s.Reason, s.Issues = reasonSeriousDefect, issues
		if r.opts.repair {
			return r.repairSerious(dir, s)
		}
	default:
		return nil
	}
	return s
}

// reasonNotValid begins the reason a package is not started for under
// --strict-handoffs.
const reasonNotValid = "package does not validate"

// handoffsRefuse is, under --strict-handoffs, why the package is not started:
// its own rules and the cross-spec rules, an inbound handoff no task takes an
// error, find something; "" when they find nothing, or without the flag.
// afspec gives the verdict, so the loop needs neither speca nor its packages.
func (r *run) handoffsRefuse(next *afspec.NextPackage) string {
	if !r.opts.strictHandoffs || next.Spec == nil {
		return ""
	}
	v, err := afspec.ValidateInRoot(r.specsDir, next.Spec)
	if err != nil {
		return fmt.Sprintf("%s: the spec root could not be read: %v", reasonNotValid, err)
	}
	v = afspec.StrictHandoffs(v)
	if v.Valid {
		return ""
	}
	var found []string
	for _, e := range v.Errors {
		found = append(found, e.Check+": "+e.Message)
	}
	return reasonNotValid + ": " + strings.Join(found, "; ")
}

// stopStage is the stage of the failure a stopped step is reported with.
func stopStage(reason string) string {
	if strings.HasPrefix(reason, reasonNotValid) {
		return "validate"
	}
	if reason == reasonSeriousDefect || reason == reasonRepairFailed {
		return "defect"
	}
	if strings.HasPrefix(reason, reasonSessionError) || strings.HasPrefix(reason, reasonAPIError) {
		return "session"
	}
	if strings.HasPrefix(reason, "serious defects:") || strings.HasPrefix(reason, reasonIssuesOwed) {
		return "forge"
	}
	for _, rule := range []string{ruleIncompleteLabels, ruleAwaitsFinished, ruleAdoptionUnsettled, ruleDeviationAccepted, ruleDeviationRejected, "reconcile:"} {
		if strings.HasPrefix(reason, rule) {
			return "forge"
		}
	}
	switch reason {
	case reasonStalled:
		return "stall"
	case reasonNoSession:
		return "session"
	case reasonInterrupted:
		return "interrupt"
	}
	return "land"
}

// printLedger is --ledger: the ledger as a table on stdout, which is for a
// person, and nothing started.
func (r *run) printLedger() int {
	dir, err := r.logDirFor()
	if err == nil {
		err = printLedger(r.stdout, dir, r.opts.run)
	}
	if err != nil {
		fmt.Fprintf(r.stderr, "%s: the ledger could not be read: %v\n", tool, err)
		return envelope.ExitFailed
	}
	return envelope.ExitOK
}

// baseBranch is the branch refs/remotes/origin/HEAD names, else main.
func baseBranch(root string) string {
	if ref, err := gitOutput(root, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil && ref != "" {
		if _, branch, ok := strings.Cut(ref, "/"); ok {
			return branch
		}
	}
	return "main"
}

// syncBase checks out the base branch, when it is not checked out already,
// and pulls it with --ff-only, and returns the commit HEAD is at then. A
// working tree that is not clean, or a failure of either, is the
// preflight's, in git's own words and explained from git.
func (r *run) syncBase() (string, *envelope.ErrorInfo) {
	at, _ := worktreeOf(r.root)
	was := at.branch
	// Every step leaves the tree clean. Changes in it are a person's, or the
	// unfinished task of an interrupted session; checking out the base
	// branch would carry them along, or fail on them.
	if !at.clean {
		return "", r.baseFailure("the working tree is not clean, so the base branch %s was not checked out", r.base)
	}
	if was != r.base {
		if _, err := gitOutput(r.root, "switch", "--quiet", r.base); err != nil {
			return "", r.baseFailure("the base branch %s could not be checked out: %v", r.base, err)
		}
	}
	if _, err := gitOutput(r.root, "pull", "--quiet", "--ff-only", "origin", r.base); err != nil && !r.landingCutShort() {
		// The repository is left as it was found.
		if was != "" && was != r.base {
			_, _ = gitOutput(r.root, "switch", "--quiet", was)
		}
		return "", r.baseFailure("the base branch %s could not be brought up to date: %v", r.base, err)
	}
	head, err := gitOutput(r.root, "rev-parse", "HEAD")
	if err != nil {
		return "", failure("preflight", "input", "%v", err)
	}
	return head, nil
}

// landingCutShort reports whether the state keeps an implement step cut
// short at its landing: the base branch may hold its merge, unchecked and
// unpushed, while origin's moved on, and taking the landing up puts it back
// on origin's.
func (r *run) landingCutShort() bool {
	run := r.state.Running
	return run != nil && run.Kind == kindImplement && run.Phase == phaseLand
}

// baseFailure is the preflight's failure to make the base branch ready,
// explained as a stopped step is (ADR 27): the diagnosis, which covers the
// step the state keeps to take up again when there is one, and what to do.
func (r *run) baseFailure(format string, args ...any) *envelope.ErrorInfo {
	f := failure("preflight", "input", format, args...)
	step := r.state.Running
	r.result.Diagnosis = r.diagnose(step)
	if c := r.result.Diagnosis.Cause; c != "" {
		f.Message += ": " + c
		fmt.Fprintf(r.stderr, "%s:   cause: %s\n", tool, c)
	}
	r.result.Recovery = r.recovery(r.result.Diagnosis, step)
	printRecovery(r.stderr, r.result.Recovery)
	return f
}

// implement runs the step that implements the package next: the
// implementing session on the package's work branch, its review by a session
// of its own, and the landing, which specrun does itself; then the step's
// ledger line. It returns the stop, or nil when the package landed.
func (r *run) implement(next *afspec.NextPackage, before string) *Stopped {
	earlier, _ := readLedger(r.logDir)
	subject := filepath.Base(next.Dir)
	if s := r.askedToStop(kindImplement, subject); s != nil {
		return s
	}
	step := stepName(len(earlier)+1, kindImplement, subject)
	if why := r.handoffsRefuse(next); why != "" {
		fmt.Fprintf(r.stderr, "%s: %s not started: %s\n", tool, subject, why)
		return &Stopped{Step: step, Kind: kindImplement, Subject: subject, Reason: why}
	}
	started := r.host.now().UTC().Truncate(time.Second)
	st, resumedFrom := r.beginStep(next, step, before, started)
	reason, detail, check := r.runPackage(st)
	line := r.stepLine(st, started, resumedFrom)
	line.withEvidence(check)
	short := ""
	var labelErr, issuesErr error
	var serious []StopIssue
	switch reason {
	case "":
		merge := st.merge
		if merge == "" {
			merge = "HEAD"
		}
		if t, ok := r.readTrailer(merge); ok {
			line.Gate, line.OpenItems = t.Gate, t.OpenItems
			short = trailerSummary(t)
		}
		// The open items were owed their issues the moment the package
		// landed: kept in the state, they survive a forge that refuses.
		if issuesErr = r.fileOwed(); issuesErr == nil {
			serious, labelErr = r.afterLanding(next.Dir)
			line.Issues = serious
		}
	case reasonStalled:
		line.Outcome = outcomeStalled
	default:
		line.Outcome = outcomeStopped
	}
	r.record(line)
	if reason != "" {
		r.releaseStep()
		fmt.Fprintf(r.stderr, "%s: %s %s in %.1f min: %s\n", tool, step, line.Outcome, line.WallMinutes, withDetail(reason, detail))
		s := &Stopped{Step: step, Kind: kindImplement, Subject: subject, Reason: reason, Detail: detail}
		if reason == reasonUnresolved {
			s.Branch = st.branch
			for _, f := range st.unresolved {
				s.Findings = append(s.Findings, StopFinding{ID: f.ID, Criterion: f.Criterion, Text: f.Text})
			}
		}
		return s
	}
	r.finishStep(kindImplement, subject)
	r.result.Landed = append(r.result.Landed, subject)
	fmt.Fprintf(r.stderr, "%s: %s landed in %.1f min%s\n", tool, step, line.WallMinutes, short)
	if median, slow := slowerThanUsual(earlier, line.WallMinutes); slow {
		fmt.Fprintf(r.stderr, "%s: warning: %s took %.1f min, more than twice the median of %.1f min of the packages landed before it\n",
			tool, subject, line.WallMinutes, median)
	}
	if issuesErr != nil {
		// The label rules wait for the issues they judge.
		r.state.LabelCheck = next.Dir
		r.saveState()
		reason := owedReason(r, issuesErr)
		fmt.Fprintf(r.stderr, "%s: %s: %s\n", tool, step, reason)
		return &Stopped{Step: step, Kind: kindImplement, Subject: subject, Reason: reason}
	}
	if labelErr != nil {
		reason := labelErr.Error()
		if r.ctx.Err() != nil {
			reason = reasonInterrupted
		}
		fmt.Fprintf(r.stderr, "%s: %s: %s\n", tool, step, reason)
		return &Stopped{Step: step, Kind: kindImplement, Subject: subject, Reason: reason}
	}
	if len(serious) > 0 {
		for _, is := range serious {
			fmt.Fprintf(r.stderr, "%s: %s left a %s defect open: #%d %s\n", tool, subject, is.Severity, is.Number, is.Title)
		}
		s := &Stopped{Step: step, Kind: kindImplement, Subject: subject, Reason: reasonSeriousDefect, Issues: serious}
		if r.opts.repair {
			return r.repairSerious(next.Dir, s)
		}
		return s
	}
	return nil
}

// beginStep is the implement step of the package, recorded as running: the
// step an earlier run cut short goes on at its phase, as this run's from
// here, with the run it was taken up from; any other starts.
func (r *run) beginStep(next *afspec.NextPackage, step, before string, started time.Time) (*pkgStep, string) {
	st := r.newPkgStep(next.Dir, step)
	run := r.state.Running
	if run == nil || run.Kind != kindImplement || run.SpecDir != next.Dir || run.Phase == "" {
		r.startStep(kindImplement, next, before, started)
		return st, ""
	}
	st.takeUp(run)
	from := run.RunID
	// The ledger line times this run's part of the step.
	run.StartedAt = started.Format(time.RFC3339)
	run.Head, run.PID, run.RunID = before, os.Getpid(), r.runID
	r.saveState()
	fmt.Fprintf(r.stderr, "%s: %s taken up at its %s phase\n", tool, st.subject, st.phase)
	return st, from
}

// stepLine is the ledger line of the step that ended now, landed until the
// caller says otherwise: its times, its reviews and reworks, and what each
// of its sessions spent, which no later line counts again.
func (r *run) stepLine(st *pkgStep, started time.Time, resumedFrom string) ledgerLine {
	ended := r.host.now().UTC().Truncate(time.Second)
	reviews, reworks := len(st.binding), st.reworks
	line := ledgerLine{Kind: kindImplement, Subject: st.subject, StartedAt: started.Format(time.RFC3339),
		EndedAt: ended.Format(time.RFC3339), WallMinutes: ended.Sub(started).Minutes(), Outcome: outcomeLanded,
		ClaudeSessionID: st.sessionID, ResumedFrom: resumedFrom,
		ReviewRounds: &reviews, BindingFindings: st.binding, ReworkRounds: &reworks, Sessions: r.measured(st)}
	if run := r.state.Running; run != nil {
		run.Sessions = nil
		r.saveState()
	}
	return line
}

// afterLanding applies the label rules for the package in specDir, which
// has landed, and lists its serious defects. The check is owed in the state
// until it is done, so that a crash in it leaves it to the next start.
func (r *run) afterLanding(specDir string) ([]StopIssue, error) {
	r.state.LabelCheck = specDir
	r.saveState()
	if err := r.checkLabels(specDir); err != nil {
		return nil, err
	}
	r.state.LabelCheck = ""
	r.saveState()
	return r.seriousDefects(specDir)
}

// session is the session of the step, its stream going to <step>.jsonl and
// its stderr to <step>.stderr in the run's directory.
func (r *run) session(step string) *runningSession {
	return &runningSession{session: session{dir: r.root, stall: r.opts.stall, host: r.host, runID: r.runID},
		base: filepath.Join(r.runDir, step), watch: func(ctx context.Context) func() { return r.watchBase(ctx, step) }}
}

// runningSession is a session whose stream and stderr are saved to files,
// with the base branch watched while it runs.
type runningSession struct {
	session
	base  string
	watch func(ctx context.Context) func()
}

func (s *runningSession) run(ctx context.Context, prompt string) (outcome, error) {
	stream, err := os.Create(s.base + ".jsonl")
	if err != nil {
		return outcome{}, err
	}
	defer stream.Close()
	errs, err := os.Create(s.base + ".stderr")
	if err != nil {
		return outcome{}, err
	}
	defer errs.Close()
	s.stream, s.errs = stream, errs
	if s.watch != nil {
		defer s.watch(ctx)()
	}
	return s.session.run(ctx, prompt)
}

// emit writes the one envelope and returns its exit code. An empty summary is
// the failure's message, or a count of what landed.
func (r *run) emit(code int, summary string, f *envelope.ErrorInfo) int {
	if summary == "" {
		switch {
		case f != nil:
			summary = tool + ": " + f.Message
		default:
			summary = fmt.Sprintf("%s: landed %d", tool, len(r.result.Landed))
		}
	}
	env := envelope.Envelope[*Result]{
		Tool: tool, Version: spec.Identity(), OK: code == envelope.ExitOK && f == nil, Status: envelope.StatusFor(code),
		ExitCode: code, Summary: shorten(summary, 200), Error: f, Warnings: r.warnings, Result: r.result,
		DurationMS: time.Since(r.started).Milliseconds(), StartedAt: r.started.UTC().Format(time.RFC3339),
	}
	b, err := envelope.Encode(env)
	if err != nil {
		fmt.Fprintf(r.stderr, "%s: the envelope could not be encoded: %v\n", tool, err)
		return envelope.ExitFailed
	}
	_, _ = r.stdout.Write(b)
	r.endRunRecord(b)
	return code
}

// shorten cuts s to n characters, ending in an ellipsis when it was cut.
func shorten(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// gitOutput runs git in dir (the working directory when empty) and returns
// its output, trimmed; the error holds git's own words.
// worktree is where a repository stands: the branch checked out ("" when
// HEAD is detached), the commit at HEAD ("" before the first), and whether
// the working tree is clean, an untracked file counting and an ignored one
// not.
type worktree struct {
	branch, head string
	clean        bool
}

// worktreeOf reads where the repository at dir stands in one git process,
// where asking for the branch, the status and HEAD apart takes three.
func worktreeOf(dir string) (worktree, error) {
	out, err := gitOutput(dir, "status", "--porcelain=v2", "--branch", "--no-ahead-behind")
	if err != nil {
		return worktree{}, err
	}
	w := worktree{clean: true}
	for _, line := range strings.Split(out, "\n") {
		switch {
		case line == "":
		case strings.HasPrefix(line, "# branch.oid "):
			if oid := strings.TrimPrefix(line, "# branch.oid "); oid != "(initial)" {
				w.head = oid
			}
		case strings.HasPrefix(line, "# branch.head "):
			if b := strings.TrimPrefix(line, "# branch.head "); b != "(detached)" {
				w.branch = b
			}
		case strings.HasPrefix(line, "#"):
		default:
			w.clean = false
		}
	}
	return w, nil
}

func gitOutput(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	detach(cmd) // the interrupt that asks the loop to stop is not git's
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}
