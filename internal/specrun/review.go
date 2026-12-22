package specrun

import (
	"fmt"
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
}

// newPkgStep is the step that implements the package in dir, named name.
func (r *run) newPkgStep(dir, name string) *pkgStep {
	subject := filepath.Base(dir)
	return &pkgStep{dir: dir, subject: subject, name: name, branch: workPrefix + subject,
		resultPath: filepath.Join(r.runDir, name+"-result.json")}
}

// runPackage implements, reviews and lands the step's package. It returns
// "" when the package landed, or the reason the step stops with and what the
// check that stopped it found, and the check of the evidence at the landing.
func (r *run) runPackage(st *pkgStep) (reason, detail string, check evidenceCheck) {
	if reason := r.takeUpWorkBranch(st.branch); reason != "" {
		return reason, "", check
	}
	if reason, detail := r.implementPhase(st); reason != "" {
		return reason, detail, check
	}
	res, reason := r.reviewPhase(st, 1)
	if reason != "" {
		return reason, "", check
	}
	st.binding = append(st.binding, res.Findings.Binding)
	if res.Outcome != "clean" {
		return reasonUnresolved, "", check
	}
	return r.land(st)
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
