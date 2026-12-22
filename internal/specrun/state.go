package specrun

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/agent-fox-dev/aflib/envelope"
	"github.com/agent-fox-dev/spec/afspec"
)

// state is what specrun keeps between runs, in one JSON file outside the
// repository (ADR 23): the steps done, and the step running. The repository
// records the rest of the truth.
type state struct {
	Done    []doneStep   `json:"done"`
	Running *runningStep `json:"running,omitempty"`
	// Owner is the process id of the specrun whose loop works on the
	// repository, from its first step to its end, and OwnerRun its run ID;
	// absent otherwise.
	Owner    int    `json:"owner,omitempty"`
	OwnerRun string `json:"owner_run,omitempty"`
	// LabelCheck is the landed package whose label rules a forge call cut
	// short: the next start applies them again before it chooses a step.
	LabelCheck string `json:"label_check,omitempty"`
	// PendingComments are the comments of label changes made but not yet
	// posted: the next start posts them before anything else, since the
	// issue they speak of no longer shows what was missing.
	PendingComments []pendingComment `json:"pending_comments,omitempty"`
	// LastLanded is the package that landed last: every start checks it for
	// serious defects before it chooses a step, so a restart is not the way
	// past a stop.
	LastLanded string `json:"last_landed,omitempty"`
	// SinceReconcile counts the packages landed since the last reconcile.
	SinceReconcile int `json:"since_reconcile"`
	// RepairQueue is the rest of the repairs the last reconcile queued.
	RepairQueue []queued `json:"repair_queue,omitempty"`
	// OwedIssues are the open items of landed packages that the forge has
	// not yet taken as issues: the next start files them first.
	OwedIssues []owedIssue `json:"owed_issues,omitempty"`
}

// pendingComment is a comment a label rule owes an issue.
type pendingComment struct {
	Issue int    `json:"issue"`
	Body  string `json:"body"`
}

// doneStep is a step that landed.
type doneStep struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	EndedAt string `json:"ended_at"`
}

// runningStep is the step under way, or one that stopped and is to be run
// again: its kind and package, when it started, the commit HEAD was at, the
// process id of the specrun running it, 0 once that specrun has ended, and
// the run that started it.
type runningStep struct {
	Kind      string `json:"kind"`
	Subject   string `json:"subject"`
	SpecDir   string `json:"spec_dir"`
	StartedAt string `json:"started_at"`
	Head      string `json:"head"`
	PID       int    `json:"pid"`
	RunID     string `json:"run_id,omitempty"`
	// Phase is the phase of an implement step under way, recorded before
	// it begins, and Round the review round it belongs to; Files are the
	// result files the step has read and writes; WorkTip is the work
	// branch's tip the landing merges; BindingFindings is the binding count
	// of each review so far, and ReworkItems the open items of each rework.
	// A step written by a specrun that records no phase has none of them.
	// Sessions are the step's sessions no ledger line has counted yet,
	// and ReworkRounds the reworks the step has run.
	Sessions        []sessionRecord `json:"sessions,omitempty"`
	ReworkRounds    int             `json:"rework_rounds,omitempty"`
	Phase           string          `json:"phase,omitempty"`
	Round           int             `json:"round,omitempty"`
	Files           *stepFiles      `json:"files,omitempty"`
	WorkTip         string          `json:"work_tip,omitempty"`
	BindingFindings []int           `json:"binding_findings,omitempty"`
	ReworkItems     [][]openItem    `json:"rework_items,omitempty"`
}

// sessionRecord is a session of an implement step: its kind (implement,
// review or rework), the file its stream went to, and its minutes by the
// clock.
type sessionRecord struct {
	Kind    string  `json:"kind"`
	Stream  string  `json:"stream"`
	Minutes float64 `json:"minutes"`
}

// stepFiles are the result files of an implement step: the implementing
// session's result, the round's review result, and the findings and result
// of the round's rework.
type stepFiles struct {
	Result       string `json:"result,omitempty"`
	ReviewResult string `json:"review_result,omitempty"`
	Findings     string `json:"findings,omitempty"`
	ReworkResult string `json:"rework_result,omitempty"`
}

// repoKey names a repository in the state and cache directories: its
// directory's name, for a person to find it by, and the first eight hex
// digits of the SHA-256 of its path, symbolic links resolved, so that two
// clones in directories of the same name do not share a state or a log
// directory (ADR 39).
func repoKey(root string) string {
	root = filepath.Clean(root)
	sum := sha256.Sum256([]byte(resolve(root)))
	return filepath.Base(root) + "-" + hex.EncodeToString(sum[:4])
}

// keyed is where the repository keeps one of its two places, the state file
// or the log directory: path, named by repoKey. One written before the key
// held the path's hash is named by the directory's name alone, at legacy;
// where only that one exists it is renamed to path, and a call that writes
// nothing (the dry run, --ledger) reads it where it is.
func (r *run) keyed(path, legacy string) string {
	if exists(path) || !exists(legacy) {
		return path
	}
	if r.opts.dryRun || r.opts.ledger {
		return legacy
	}
	if err := os.Rename(legacy, path); err != nil {
		fmt.Fprintf(r.stderr, "%s: %s could not be renamed to %s (%v); it is used where it is\n", tool, legacy, path, err)
		return legacy
	}
	return path
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// statePath is the state file of the repository at root: <its key>.json
// under agent-fox/specrun in the user's state directory ($XDG_STATE_HOME when
// it is an absolute path, else ~/.local/state).
func (r *run) statePathOf() (string, error) {
	dir := r.host.getenv("XDG_STATE_HOME")
	if dir == "" || !filepath.IsAbs(dir) {
		home, err := r.host.homeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".local", "state")
	}
	dir = filepath.Join(dir, "agent-fox", "specrun")
	return r.keyed(filepath.Join(dir, repoKey(r.root)+".json"), filepath.Join(dir, filepath.Base(r.root)+".json")), nil
}

// loadState reads the state file. A missing one is an empty state; one that
// cannot be parsed, or whose running step belongs to a live process, refuses
// the start.
func (r *run) loadState() *envelope.ErrorInfo {
	path, err := r.statePathOf()
	if err != nil {
		return failure("state", "environment", "the state file could not be found: %v", err)
	}
	r.statePath = path
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return failure("state", "environment", "the state file %s could not be read: %v", path, err)
	}
	if err := json.Unmarshal(b, &r.state); err != nil {
		return failure("state", "input", "the state file %s cannot be parsed (%v): specrun --reset-state discards it", path, err)
	}
	if run := r.state.Running; run != nil && run.PID > 0 && isSpecrun(run.PID) {
		return failure("state", "input", "the state file %s records %s %s as running in process %d%s, a specrun that is alive: "+
			"another specrun works on this repository", path, run.Kind, run.Subject, run.PID, ofRun(run.RunID))
	}
	if o := r.state.Owner; o > 0 && isSpecrun(o) {
		return failure("state", "input", "the state file %s records process %d, a specrun that is alive, as working on this repository%s",
			path, o, ofRun(r.state.OwnerRun))
	}
	return nil
}

// ofRun names the run in a refusal, as " (run <id>)"; nothing for a state
// written before runs had IDs.
func ofRun(id string) string {
	if id == "" {
		return ""
	}
	return " (run " + id + ")"
}

// saveState writes the state through a temporary file that is renamed, so
// that the file parses whenever it exists.
func (r *run) saveState() {
	if r.statePath == "" {
		return
	}
	if err := writeAtomic(r.statePath, r.state); err != nil {
		fmt.Fprintf(r.stderr, "%s: the state file %s could not be written: %v\n", tool, r.statePath, err)
	}
}

func writeAtomic(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	return os.Rename(f.Name(), path)
}

// resetState is --reset-state: the state file removed, and nothing else.
func (r *run) resetState() int {
	path, err := r.statePathOf()
	if err != nil {
		return r.emit(envelope.ExitFailed, "", failure("state", "environment", "the state file could not be found: %v", err))
	}
	switch err := os.Remove(path); {
	case errors.Is(err, fs.ErrNotExist):
		return r.emit(envelope.ExitOK, fmt.Sprintf("%s: there is no state file %s", tool, path), nil)
	case err != nil:
		return r.emit(envelope.ExitFailed, "", failure("state", "environment", "the state file %s could not be removed: %v", path, err))
	}
	return r.emit(envelope.ExitOK, fmt.Sprintf("%s: removed the state file %s", tool, path), nil)
}

// resume checks the step the state records as running against the
// repository, once the base branch is up to date. A package with no open task
// whose base branch moved past the recorded commit landed: its ledger line is
// written. A package that still exists is run again (af-impl
// continues its branch when there is one). A package that is gone is dropped.
// It returns the package to run again, or nil to choose anew. A landing it
// finds is held to the check of its evidence first, as a landing of this run
// is: when that fails, it returns the stop and the step stays the one to
// take up.
func (r *run) resume() (*afspec.NextPackage, *Stopped) {
	run := r.state.Running
	if run == nil {
		return nil, nil
	}
	dir := filepath.Join(r.root, filepath.FromSlash(run.SpecDir))
	spec, err := afspec.LoadSpec(dir)
	if err != nil {
		r.state.Running = nil
		r.saveState()
		return nil, nil
	}
	// A step that records its phase is taken up there.
	if run.Kind == kindImplement && run.Phase != "" {
		return &afspec.NextPackage{Dir: run.SpecDir, Spec: spec}, nil
	}
	if len(spec.OpenTasks()) == 0 && r.movedPast(run.Head) {
		var check evidenceCheck
		reason, detail := r.droppedTasks(run.SpecDir)
		if reason == "" {
			check = r.verifyEvidence()
			reason, detail = check.reason, check.detail
		}
		if reason != "" {
			earlier, _ := readLedger(r.logDir)
			step := stepName(len(earlier)+1, run.Kind, run.Subject)
			r.releaseStep()
			fmt.Fprintf(r.stderr, "%s: %s %s landed before this run, and is not recorded: %s\n", tool, run.Kind, run.Subject, withDetail(reason, detail))
			return nil, &Stopped{Step: step, Kind: run.Kind, Subject: run.Subject, Reason: reason, Detail: detail}
		}
		ended := r.host.now().UTC().Truncate(time.Second)
		started, perr := time.Parse(time.RFC3339, run.StartedAt)
		minutes := 0.0
		if perr == nil {
			minutes = ended.Sub(started).Minutes()
		}
		line := ledgerLine{Kind: run.Kind, Subject: run.Subject, StartedAt: run.StartedAt,
			EndedAt: ended.Format(time.RFC3339), WallMinutes: minutes, Outcome: outcomeLanded, ResumedFrom: run.RunID}
		line.withEvidence(check)
		if t, ok := r.readTrailer("HEAD"); ok {
			line.Gate, line.OpenItems = t.Gate, t.OpenItems
		}
		r.record(line)
		// It landed in the run that was interrupted, not in this one: it is in
		// the ledger, and neither in landed nor counted against --max.
		fmt.Fprintf(r.stderr, "%s: %s %s landed before this run, as the repository shows\n", tool, run.Kind, run.Subject)
		r.state.LabelCheck = run.SpecDir // its issues are checked like any landed package's
		r.state.LastLanded = run.SpecDir
		r.finishStep(run.Kind, run.Subject)
		return nil, nil
	}
	return &afspec.NextPackage{Dir: run.SpecDir, Spec: spec}, nil
}

// movedPast reports whether HEAD is a descendant of commit and not commit
// itself.
func (r *run) movedPast(commit string) bool {
	head, err := gitOutput(r.root, "rev-parse", "HEAD")
	if err != nil || commit == "" || head == commit {
		return false
	}
	_, err = gitOutput(r.root, "merge-base", "--is-ancestor", commit, head)
	return err == nil
}

// startStep records the step as running.
func (r *run) startStep(kind string, next *afspec.NextPackage, head string, started time.Time) {
	r.state.Running = &runningStep{Kind: kind, Subject: filepath.Base(next.Dir), SpecDir: next.Dir,
		StartedAt: started.Format(time.RFC3339), Head: head, PID: os.Getpid(), RunID: r.runID}
	r.saveState()
}

// finishStep moves the running step to the steps done, and records its
// package as the last that landed.
func (r *run) finishStep(kind, subject string) {
	r.state.Done = append(r.state.Done, doneStep{Kind: kind, Subject: subject, EndedAt: r.host.now().UTC().Format(time.RFC3339)})
	if r.state.Running != nil && kind == kindImplement {
		// A package that landed counts towards the next reconcile, whether
		// or not a rule after it stops the loop.
		r.state.LastLanded = r.state.Running.SpecDir
		r.state.SinceReconcile++
	}
	r.state.Running = nil
	r.saveState()
}

// releaseStep keeps the stopped step as running, to be run again, with no
// process holding it.
func (r *run) releaseStep() {
	if r.state.Running != nil {
		r.state.Running.PID = 0
		r.saveState()
	}
}

// hold records this specrun as the one working on the repository, so that a
// second one is refused between steps too.
func (r *run) hold() {
	if r.statePath != "" && !r.holding {
		r.state.Owner, r.state.OwnerRun, r.holding = os.Getpid(), r.runID, true
		r.saveState()
	}
}

// release gives the repository up when the loop ends, however it ends, if
// this run held it.
func (r *run) release() {
	if r.holding {
		r.state.Owner, r.state.OwnerRun, r.holding = 0, "", false
		r.saveState()
	}
}

// stoppedStep is, for a dry run, the step an earlier run stopped at and keeps
// to take up again, read from the state file without the checks a start
// makes and without writing it: nil when there is none, when the file cannot
// be read, or when a live specrun runs the step.
func (r *run) stoppedStep() *runningStep {
	path, err := r.statePathOf()
	if err != nil {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var st state
	if json.Unmarshal(b, &st) != nil || st.Running == nil || st.Running.PID > 0 && isSpecrun(st.Running.PID) {
		return nil
	}
	return st.Running
}

// wouldResume is the package of the stopped implement step that a start
// would run again, as resume decides once the base branch is up to date: nil
// for another kind of step or a package that is gone. A landed package is
// taken up too: resume verifies the evidence of every package before it
// records the landing.
func (r *run) wouldResume(step *runningStep) *afspec.Spec {
	if step.Kind != kindImplement {
		return nil
	}
	spec, err := afspec.LoadSpec(filepath.Join(r.root, filepath.FromSlash(step.SpecDir)))
	if err != nil {
		return nil
	}
	return spec
}
