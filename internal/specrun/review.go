package specrun

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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

// pkgStep is an implement step under way: its package, the name its files
// carry, its work branch, and what its sessions and reviews gave.
type pkgStep struct {
	dir     string // the package's spec_dir
	subject string // the package's directory name, NN_name
	name    string // the step's name, which its files carry
	branch  string // the work branch
	// resultPath is the implementing session's result file, and result
	// what it holds.
	resultPath string
	result     *implResult
	// binding is the binding count of each review, in order.
	binding []int
	// sessionID is the implementing session's claude session_id.
	sessionID string
	// unresolved are the findings a stop on an unresolved review names.
	unresolved []finding
	// reworkItems are the open items of each rework the step took.
	reworkItems [][]openItem
}

// newPkgStep is the step that implements the package in dir, named name.
func (r *run) newPkgStep(dir, name string) *pkgStep {
	subject := filepath.Base(dir)
	return &pkgStep{dir: dir, subject: subject, name: name, branch: workPrefix + subject,
		resultPath: filepath.Join(r.runDir, name+"-result.json")}
}

// runPackage implements, reviews and lands the step's package. Each round
// is a review and, for what it found or what the landing sent back, a
// rework; --rework-rounds reworks are allowed, and a review still finding
// after them is unresolved. It returns "" when the package landed, or the
// reason the step stops with and what the check that stopped it found, and
// the check of the evidence at the landing.
func (r *run) runPackage(st *pkgStep) (reason, detail string, check evidenceCheck) {
	if reason := r.takeUpWorkBranch(st.branch); reason != "" {
		return reason, "", check
	}
	if reason, detail := r.implementPhase(st); reason != "" {
		return reason, detail, check
	}
	for round, reworks := 1, 0; ; round++ {
		res, reason := r.reviewPhase(st, round)
		if reason != "" {
			return reason, "", check
		}
		st.binding = append(st.binding, res.Findings.Binding)
		var back []finding
		if res.Outcome == "findings" {
			if back, reason = r.bindingFindings(st, round); reason != "" {
				return reason, "", check
			}
		} else {
			var sent *finding
			if reason, detail, check, sent = r.land(st, round); sent == nil {
				return reason, detail, check
			}
			back, check = []finding{*sent}, evidenceCheck{}
		}
		if reason := r.checkOutWorkTip(st.branch); reason != "" {
			return reason, "", check
		}
		if reworks == r.opts.reworkRounds {
			return st.unresolve(back)
		}
		reworks++
		failed, reason := r.reworkPhase(st, round, back)
		if reason != "" {
			return reason, "", check
		}
		if failed != nil {
			return st.unresolve(failed)
		}
	}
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
	prompt := fmt.Sprintf("/af-impl %s --rework %s --base %s --unattended --result %s", st.dir, file, r.base, result)
	o, reason := r.runSession(name, prompt)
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
	o, reason := r.runSession(st.name, prompt)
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
	before, _ := worktreeOf(r.root)
	prompt := fmt.Sprintf("/af-impl %s --review --base %s --findings %s --result %s --run-result %s",
		st.dir, r.base, findings, result, st.resultPath)
	o, reason := r.runSession(name, prompt)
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
