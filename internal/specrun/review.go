package specrun

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agent-fox-dev/aflib/envelope"
	"github.com/agent-fox-dev/spec/afspec"
)

// The stops of a step's implementing and review sessions, by the words that
// name them.
const (
	reasonDiverged      = "work branch diverged"
	reasonNotOnWork     = "not on the work branch"
	reasonNotPushed     = "work branch not pushed"
	reasonReviewChanged = "review changed the repository"
	reasonUnresolved    = "review unresolved"
)

// workPrefix begins the name of a package's work branch: specrun/<NN_name>.
const workPrefix = "specrun/"

// The phases of an implement step, in the order they run: the state records
// the one under way, so that a step cut short is taken up there.
const (
	phaseImplement = "implement"
	phaseReview    = "review"
	phaseRework    = "rework"
	phaseLand      = "land"
	phaseIssues    = "issues"
)

// pkgStep is an implement step under way: its package, the name its files
// carry, its work branch, and what its sessions and reviews gave.
type pkgStep struct {
	dir     string // the package's spec_dir
	subject string // the package's directory name, NN_name
	name    string // the step's name, which its files carry
	branch  string // the work branch
	// phase is the phase to run next and round the review round it belongs
	// to; takenUp is the phase a step of an earlier run was taken up at,
	// until it has run.
	phase, takenUp string
	round          int
	// resultPath is the implementing session's result file, and result
	// what it holds; reviewResult, findingsPath and reworkResult are the
	// files of the round's review and rework.
	resultPath, reviewResult, findingsPath, reworkResult string
	result                                               *implResult
	// back are the findings the round's rework answers.
	back []finding
	// workTip is the work branch's tip the landing merges, and merge the
	// merge commit that landed it.
	workTip, merge string
	// binding is the binding count of each review, in order.
	binding []int
	// sessionID is the implementing session's claude session_id.
	sessionID string
	// unresolved are the findings a stop on an unresolved review names.
	unresolved []finding
	// reworkItems are the open items of each rework the step took.
	reworkItems [][]openItem
	// sessions are the step's sessions no ledger line has counted, and
	// reworks the reworks it has run.
	sessions []sessionRecord
	reworks  int
}

// newPkgStep is the step that implements the package in dir, named name.
func (r *run) newPkgStep(dir, name string) *pkgStep {
	subject := filepath.Base(dir)
	return &pkgStep{dir: dir, subject: subject, name: name, branch: workPrefix + subject, phase: phaseImplement,
		resultPath: filepath.Join(r.runDir, name+"-result.json")}
}

// takeUp continues the step an earlier run recorded at its phase, with what
// its earlier phases gave. A step whose implementing result can no longer be
// read is taken up from its start: af-impl finds its finished tasks done.
func (st *pkgStep) takeUp(run *runningStep) {
	st.sessions = run.Sessions
	if run.Phase == phaseImplement || run.Files == nil {
		return
	}
	res, err := readResult(run.Files.Result)
	if err != nil {
		return
	}
	st.phase, st.takenUp, st.round = run.Phase, run.Phase, run.Round
	st.resultPath, st.result = run.Files.Result, res
	st.binding, st.reworkItems, st.workTip = run.BindingFindings, run.ReworkItems, run.WorkTip
	if run.Phase == phaseRework {
		back, err := readFindings(run.Files.Findings)
		if err != nil {
			st.phase = phaseReview // the round is reviewed again
		}
		st.back = back
	}
	// What the step's earlier rounds gave, and no more: a phase cut short
	// runs again, so neither its review nor its rework counts yet.
	st.reworks = max(st.round-1, 0)
	reviewed := st.round - 1
	if st.phase != phaseReview {
		reviewed = st.round
	}
	st.binding = st.binding[:min(len(st.binding), max(reviewed, 0))]
	st.reworkItems = st.reworkItems[:min(len(st.reworkItems), st.reworks)]
}

// stepSession runs a session of the step, of the kind, and records it with
// its minutes by the clock, at once, so that a run cut short loses none.
func (r *run) stepSession(st *pkgStep, kind, name, prompt string) (outcome, string) {
	start := r.host.now().UTC().Truncate(time.Second)
	o, reason := r.runSession(name, prompt)
	end := r.host.now().UTC().Truncate(time.Second)
	if kind == phaseRework && reason != reasonNoSession {
		st.reworks++
	}
	st.sessions = append(st.sessions, sessionRecord{Kind: kind, Stream: filepath.Join(r.runDir, name+".jsonl"), Minutes: end.Sub(start).Minutes()})
	if run := r.state.Running; run != nil {
		run.Sessions = st.sessions
		r.saveState()
	}
	return o, reason
}

// measured are the ledger's measures of the step's sessions, each read from
// its stream; a stream that cannot be read leaves its session's counts out,
// with a warning.
func (r *run) measured(st *pkgStep) []sessionLine {
	lines := make([]sessionLine, len(st.sessions))
	for i, s := range st.sessions {
		lines[i] = sessionLine{Kind: s.Kind, Minutes: s.Minutes}
		c, err := measureStream(s.Stream)
		if err != nil {
			r.warn(warnSessionUnmeasured, envelope.SeverityLow, "ledger",
				fmt.Sprintf("the stream %s of %s's %s session could not be read: %v; its ledger line has no tool calls for it", s.Stream, st.subject, s.Kind, err))
			continue
		}
		lines[i].ToolCalls, lines[i].Speca, lines[i].Specr, lines[i].Git, lines[i].Issue = &c.ToolCalls, &c.Speca, &c.Specr, &c.Git, &c.Issue
	}
	return lines
}

// enter records the phase the step begins, with what it needs to be taken
// up there, before anything of it runs.
func (r *run) enter(st *pkgStep, phase string) {
	st.phase = phase
	run := r.state.Running
	if run == nil {
		return
	}
	run.Phase, run.Round, run.WorkTip = phase, st.round, st.workTip
	run.Files = &stepFiles{Result: st.resultPath, ReviewResult: st.reviewResult, Findings: st.findingsPath, ReworkResult: st.reworkResult}
	run.BindingFindings, run.ReworkItems = st.binding, st.reworkItems
	r.saveState()
}

// runPackage implements, reviews and lands the step's package, from the
// phase it is at. Each round is a review and, for what it found or what the
// landing sent back, a rework; --rework-rounds reworks are allowed, and a
// review still finding after them is unresolved. It returns "" when the
// package landed, its open items owed in the state, or the reason the step
// stops with and what the check that stopped it found, and the check of the
// evidence at the landing.
func (r *run) runPackage(st *pkgStep) (reason, detail string, check evidenceCheck) {
	for {
		switch st.phase {
		case phaseImplement:
			r.enter(st, phaseImplement)
			if reason := r.takeUpWorkBranch(st.branch); reason != "" {
				return reason, "", check
			}
			if reason, detail := r.implementPhase(st); reason != "" {
				return reason, detail, check
			}
			st.phase, st.round = phaseReview, 1
		case phaseReview:
			if reason := r.takeUpWorkBranch(st.branch); reason != "" {
				return reason, "", check
			}
			res, reason := r.reviewPhase(st, st.round)
			if reason != "" {
				return reason, "", check
			}
			st.binding = append(st.binding, res.Findings.Binding)
			st.phase = phaseLand
			if res.Outcome == "findings" {
				if st.back, reason = r.bindingFindings(st, st.round); reason != "" {
					return reason, "", check
				}
				st.phase = phaseRework
			}
		case phaseLand:
			if st.takenUp == phaseLand {
				st.takenUp = ""
				if reason := r.takeUpLanding(st); reason != "" || st.merge != "" {
					if reason != "" {
						return reason, "", check
					}
					r.owe(st)
					continue
				}
			}
			if st.workTip = commitOf(r.root, "refs/heads/"+st.branch); st.workTip == "" {
				return fmt.Sprintf("%s: the work branch %s is gone", reasonMergeFailed, st.branch), "", check
			}
			r.enter(st, phaseLand)
			var sent *finding
			if reason, detail, check, sent = r.land(st, st.round); sent == nil {
				if reason != "" {
					return reason, detail, check
				}
				st.merge, _ = gitOutput(r.root, "rev-parse", "HEAD")
				r.owe(st)
				continue
			}
			st.back, check, st.phase = []finding{*sent}, evidenceCheck{}, phaseRework
		case phaseRework:
			if reason := r.checkOutWorkTip(st.branch); reason != "" {
				return reason, "", check
			}
			if st.round-1 >= r.opts.reworkRounds {
				return st.unresolve(st.back)
			}
			failed, reason := r.reworkPhase(st, st.round, st.back)
			if reason != "" {
				return reason, "", check
			}
			if failed != nil {
				return st.unresolve(failed)
			}
			st.phase, st.round = phaseReview, st.round+1
		case phaseIssues:
			if st.merge == "" {
				// Taken up here: the landing's merge is on the base branch.
				st.merge = r.mergeOf(st, "HEAD")
			}
			return "", "", check
		}
	}
}

// owe records the landed package's open items as owed their issues, and the
// step at the phase that files them, in one write of the state.
func (r *run) owe(st *pkgStep) {
	r.state.OwedIssues = append(r.state.OwedIssues, owedItems(st, st.merge)...)
	r.enter(st, phaseIssues)
}

// mergeOf is the merge commit on the branch at ref whose second parent is
// the step's work tip, "" when there is none. It is looked for in the whole
// history: the commit a step records as its start moves with every run that
// takes it up, and may be past the merge.
func (r *run) mergeOf(st *pkgStep, ref string) string {
	out, _ := gitOutput(r.root, "rev-list", "--merges", "--parents", ref)
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) > 2 && f[2] == st.workTip {
			return f[0]
		}
	}
	return ""
}

// takeUpLanding continues a landing an earlier run cut short. When origin's
// base branch holds a merge of the recorded work tip, the package landed:
// its merge is the step's, the work branch is deleted where it is left, and
// the base branch here is origin's. Otherwise nothing landed, and a merge
// the base branch here may hold was neither checked nor pushed: the base
// branch goes back to origin's, and the work branch is taken up to land
// again.
func (r *run) takeUpLanding(st *pkgStep) string {
	if _, err := gitOutput(r.root, "fetch", "--quiet", "origin", "+refs/heads/"+r.base+":refs/remotes/origin/"+r.base); err != nil {
		return fmt.Sprintf("%s: origin's %s could not be fetched: %v", reasonMergeFailed, r.base, err)
	}
	origin := "refs/remotes/origin/" + r.base
	st.merge = r.mergeOf(st, origin)
	if _, err := gitOutput(r.root, "switch", "--quiet", r.base); err != nil {
		return fmt.Sprintf("%s: the base branch %s could not be checked out: %v", reasonMergeFailed, r.base, err)
	}
	if _, err := gitOutput(r.root, "reset", "--quiet", "--hard", origin); err != nil {
		return fmt.Sprintf("%s: the base branch %s could not be set to origin's: %v", reasonMergeFailed, r.base, err)
	}
	if st.merge != "" {
		if tip, err := r.remoteTip(st.branch); err == nil && tip != "" {
			r.deleteWorkBranch(st.branch)
		} else {
			_, _ = gitOutput(r.root, "branch", "--quiet", "-D", st.branch)
		}
		return ""
	}
	return r.takeUpWorkBranch(st.branch)
}

// unresolve stops the step on the findings: the review is unresolved, and
// the stop names each.
func (st *pkgStep) unresolve(findings []finding) (reason, detail string, check evidenceCheck) {
	st.unresolved = findings
	said := make([]string, len(findings))
	for i, f := range findings {
		said[i] = f.ID
		if f.Criterion != "" {
			said[i] += " (" + f.Criterion + ")"
		}
		said[i] += ": " + f.Text
		if out := strings.TrimSpace(f.Output); out != "" {
			said[i] += ": " + strings.ReplaceAll(out, "\n", "; ")
		}
	}
	return reasonUnresolved, strings.Join(said, "; "), check
}

// bindingFindings are the binding findings of the round's review, in the
// order it wrote them.
func (r *run) bindingFindings(st *pkgStep, round int) ([]finding, string) {
	path := filepath.Join(r.runDir, fmt.Sprintf("%s-review-%d.json", st.name, round))
	all, err := readFindings(path)
	if err != nil {
		return nil, resultReason("review findings", err)
	}
	var out []finding
	for _, f := range all {
		if f.Binding {
			out = append(out, f)
		}
	}
	return out, ""
}

// checkOutWorkTip checks out the work branch at origin's tip, whatever its
// history: a rework that resolved a conflict rebased it and pushed it with
// force.
func (r *run) checkOutWorkTip(branch string) string {
	tip, err := r.remoteTip(branch)
	if err == nil && tip != "" {
		_, err = gitOutput(r.root, "fetch", "--quiet", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch)
	}
	if err == nil && tip != "" {
		_, err = gitOutput(r.root, "switch", "--quiet", "-C", branch, tip)
	}
	if err != nil || tip == "" {
		return fmt.Sprintf("the work branch %s could not be checked out at origin's tip: %v", branch, err)
	}
	return ""
}

// reworkPhase sends the findings to a rework session of the round, on the
// work branch, and takes its result: valid, a rework's, and agreed with by
// the repository. It returns the findings the rework failed, nil when it
// failed none, or the reason the step stops with.
func (r *run) reworkPhase(st *pkgStep, round int, findings []finding) ([]finding, string) {
	name := fmt.Sprintf("%s-rework-%d", st.name, round)
	file := filepath.Join(r.runDir, name+"-findings.json")
	result := filepath.Join(r.runDir, name+".json")
	b, err := json.MarshalIndent(findings, "", "  ")
	if err == nil {
		err = os.WriteFile(file, append(b, '\n'), 0o644)
	}
	if err != nil {
		return nil, fmt.Sprintf("the findings of the rework could not be written to %s: %v", file, err)
	}
	st.findingsPath, st.reworkResult = file, result
	r.enter(st, phaseRework)
	prompt := fmt.Sprintf("/af-impl %s --rework %s --base %s --unattended --result %s", st.dir, file, r.base, result)
	o, reason := r.stepSession(st, phaseRework, name, prompt)
	if reason != "" {
		return nil, reason
	}
	res, err := readResult(result)
	switch {
	case err != nil:
		return nil, o.explain(resultReason("rework result", err))
	case res.Mode != "rework":
		return nil, o.explain(fmt.Sprintf("invalid rework result: %s at %q: the mode is %s, not rework", result, "/mode", res.Mode))
	case res.Outcome == "rework_failed":
		return failedOf(findings, res.Replies), ""
	case res.Outcome != "reworked" && res.Outcome != "nothing_changed":
		return nil, o.explain(withDetail("rework "+res.Outcome, res.Reason))
	}
	if reason := o.explain(r.onWorkBranch(st.branch)); reason != "" {
		return nil, reason
	}
	st.reworkItems = append(st.reworkItems, res.OpenItems)
	return nil, ""
}

// failedOf are the findings a failed rework replied failed to, in the order
// they were sent; every finding when it failed none, its gate on the tip
// having failed instead.
func failedOf(findings []finding, replies []reply) []finding {
	failed := map[string]bool{}
	for _, rp := range replies {
		if rp.Action == "failed" {
			failed[rp.ID] = true
		}
	}
	var out []finding
	for _, f := range findings {
		if failed[f.ID] {
			out = append(out, f)
		}
	}
	if out == nil {
		return findings
	}
	return out
}

// takeUpWorkBranch checks out the package's work branch: made from the base
// branch's tip when neither the repository nor origin has it, else at the
// tip that loses no commit, origin's when the branch here is absent or
// behind it, the one here when origin has none or it is ahead. A pair that
// diverged is not taken up.
func (r *run) takeUpWorkBranch(branch string) string {
	remote, err := r.remoteTip(branch)
	if err != nil {
		return fmt.Sprintf("the work branch %s could not be read on origin: %v", branch, err)
	}
	if remote != "" {
		if _, err := gitOutput(r.root, "fetch", "--quiet", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch); err != nil {
			return fmt.Sprintf("the work branch %s could not be fetched: %v", branch, err)
		}
	}
	local := commitOf(r.root, "refs/heads/"+branch)
	var args []string
	switch {
	case local == "" && remote == "":
		args = []string{"switch", "--quiet", "-c", branch}
	case local == "" || local != remote && isAncestor(r.root, local, remote):
		args = []string{"switch", "--quiet", "-C", branch, remote}
	case remote == "" || local == remote || isAncestor(r.root, remote, local):
		args = []string{"switch", "--quiet", branch}
	default:
		return fmt.Sprintf("%s: %s is at %s here and at %s on origin, and each holds a commit the other lacks",
			reasonDiverged, branch, short(local), short(remote))
	}
	if _, err := gitOutput(r.root, args...); err != nil {
		return fmt.Sprintf("the work branch %s could not be checked out: %v", branch, err)
	}
	return ""
}

// remoteTip is the commit origin's branch is at, "" when origin has none.
func (r *run) remoteTip(branch string) (string, error) {
	out, err := gitOutput(r.root, "ls-remote", "origin", "refs/heads/"+branch)
	if err != nil {
		return "", err
	}
	tip, _, _ := strings.Cut(out, "\t")
	return tip, nil
}

// implementPhase runs the implementing session on the work branch and takes
// its result: valid against the published schema, finished, and agreed with
// by the repository, then held to the tasks it dropped. A session that ended
// in an error of its own stops with that error, of which the rest is only the
// effect.
func (r *run) implementPhase(st *pkgStep) (reason, detail string) {
	prompt := fmt.Sprintf("/af-impl %s --no-merge --external-review --unattended --result %s", st.dir, st.resultPath)
	o, reason := r.stepSession(st, phaseImplement, st.name, prompt)
	st.sessionID = o.sessionID
	if reason != "" {
		return reason, ""
	}
	res, err := readResult(st.resultPath)
	switch {
	case err != nil:
		return o.explain(resultReason("result", err)), ""
	case res.Mode != "no_merge":
		return o.explain(fmt.Sprintf("invalid result: %s at %q: the mode is %s, not no_merge", st.resultPath, "/mode", res.Mode)), ""
	case res.Outcome != "complete" && res.Outcome != "complete_with_open_items":
		return o.explain(withDetail(res.Outcome, res.Reason)), ""
	}
	st.result = res
	if reason := r.onWorkBranch(st.branch); reason != "" {
		return o.explain(reason), ""
	}
	spec, err := afspec.LoadSpec(filepath.Join(r.root, filepath.FromSlash(st.dir)))
	if err != nil || len(spec.OpenTasks()) > 0 {
		return o.explain(reasonTasksOpen), ""
	}
	return droppedWithoutItems(st.dir, spec, res.OpenItems)
}

// onWorkBranch checks the repository after a session that says it pushed the
// work branch: the branch checked out, the tree clean and origin's branch at
// HEAD, in that order. It returns the first check that fails, or "".
func (r *run) onWorkBranch(branch string) string {
	w, err := worktreeOf(r.root)
	switch {
	case err != nil || w.branch != branch:
		return reasonNotOnWork
	case !w.clean:
		return reasonDirty
	}
	if tip, err := r.remoteTip(branch); err != nil || tip != w.head {
		return reasonNotPushed
	}
	return ""
}

// droppedWithoutItems holds a package to what it dropped: a dropped task is
// work the package does not do, so the package lands only when a task is
// done and its result carries an open item for what was left out. It
// returns "" for a package that dropped nothing, or the reason the step
// stops with and the tasks it is about.
func droppedWithoutItems(specDir string, spec *afspec.Spec, items []openItem) (reason, detail string) {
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
	switch {
	case done == 0:
		return reasonNoTaskDone, which + " and did none"
	case len(items) == 0:
		return reasonDroppedNoItem, which + ", and its result holds no open item"
	}
	return "", ""
}

// reviewPhase runs the review session of the round on the work branch and
// takes its result. The session changes nothing: one that moved HEAD,
// checked out another branch or left the tree dirty is not taken, whatever
// it says.
func (r *run) reviewPhase(st *pkgStep, round int) (*implResult, string) {
	name := fmt.Sprintf("%s-review-%d", st.name, round)
	findings := filepath.Join(r.runDir, name+".json")
	result := filepath.Join(r.runDir, name+"-result.json")
	st.reviewResult = result
	r.enter(st, phaseReview)
	before, err := worktreeOf(r.root)
	if err != nil {
		return nil, fmt.Sprintf("the work branch could not be read before the review: %v", err)
	}
	prompt := fmt.Sprintf("/af-impl %s --review --base %s --findings %s --result %s --run-result %s",
		st.dir, r.base, findings, result, st.resultPath)
	o, reason := r.stepSession(st, phaseReview, name, prompt)
	if reason != "" {
		return nil, reason
	}
	if after, err := worktreeOf(r.root); err != nil || after.head != before.head || after.branch != before.branch || !after.clean {
		return nil, o.explain(reasonReviewChanged)
	}
	res, err := readResult(result)
	switch {
	case err != nil:
		return nil, o.explain(resultReason("review result", err))
	case res.Mode != "review":
		return nil, o.explain(fmt.Sprintf("invalid review result: %s at %q: the mode is %s, not review", result, "/mode", res.Mode))
	case res.Outcome != "clean" && res.Outcome != "findings":
		return nil, o.explain(withDetail("review "+res.Outcome, res.Reason))
	}
	return res, ""
}
