package specrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agent-fox-dev/aflib/envelope"
	"github.com/agent-fox-dev/aflib/issuex"
	"github.com/agent-fox-dev/spec/afspec"
)

// errNoForge is why a forge client could not be made.
var errNoForge = errors.New("no forge")

// defaultForge makes the forge client of the repository at root: the forge
// of its origin remote, with the token the issue command reads. A test gives
// its run an in-memory forge instead.
func defaultForge(root string) (issuex.Client, issuex.Repo, error) {
	env := issuex.ReadEnv()
	repo, ok := env.DetectRepo(root)
	if !ok {
		return nil, issuex.Repo{}, fmt.Errorf("%w: the repository has no origin remote that names a GitHub or GitLab repository", errNoForge)
	}
	var c issuex.Client
	cfg, err := env.Config(issuex.EnvRequest{Dir: root, Repo: repo, UserAgent: tool})
	if err == nil {
		c, err = issuex.New(cfg)
	}
	if err != nil {
		return nil, repo, fmt.Errorf("%w: the forge of %s is not supported: %v", errNoForge, repo, err)
	}
	if !c.Authenticated() {
		return nil, repo, fmt.Errorf("%w: no token is configured for %s: set GITHUB_TOKEN or GH_TOKEN for GitHub, GITLAB_TOKEN for GitLab", errNoForge, repo)
	}
	return c, repo, nil
}

// warnForgeUnavailable is raised by a dry run that has no forge client.
const warnForgeUnavailable envelope.WarnCode = "forge_unavailable"

// connect makes the forge client. Without one a run refuses to start, since
// the label rules decide what the loop does next; a dry run warns and goes
// on, and writes to no forge in any case.
func (r *run) connect() *envelope.ErrorInfo {
	c, repo, err := r.host.newForge(r.root)
	if err != nil {
		if r.opts.dryRun {
			r.warnings = append(r.warnings, envelope.Warning{Code: warnForgeUnavailable, Severity: envelope.SeverityLow,
				Stage: "preflight", Message: err.Error()})
			return nil
		}
		return failure("preflight", "environment", "%v", err)
	}
	r.forge, r.repo = c, repo
	return nil
}

// The fixed labels of the scheme: the four kinds of an open item, the four
// severities of a defect, and the outcomes a person or a repair records.
var schemeLabels = []issuex.Label{
	{Name: "af:awaits", Color: "1d76db", Description: "an open item a named later package must use or wire"},
	{Name: "af:defect", Color: "d73a4a", Description: "delivered code that behaves otherwise than its spec asks"},
	{Name: "af:untested", Color: "fbca04", Description: "believed to work, but no test asserts it"},
	{Name: "af:deviation", Color: "c5def5", Description: "a recorded departure from the spec, for a person to decide"},
	{Name: "af:severity-security", Color: "b60205", Description: "a defect that exposes something"},
	{Name: "af:severity-data-loss", Color: "b60205", Description: "a defect that loses data"},
	{Name: "af:severity-correctness", Color: "e99695", Description: "a defect that gives a wrong result"},
	{Name: "af:severity-minor", Color: "f9d0c4", Description: "a defect of little consequence"},
	{Name: "af:accepted", Color: "0e8a16", Description: "a deviation a person accepted"},
	{Name: "af:rejected", Color: "5319e7", Description: "a deviation a person rejected"},
	{Name: "af:repair-failed", Color: "000000", Description: "a repair that did not land"},
}

// createScheme creates every label of the scheme, the fixed ones and
// af:from-<NN> and af:awaits-<NN> for every package under the spec root and
// its archive. A label that exists is left as it is.
func (r *run) createScheme(ctx context.Context) *envelope.ErrorInfo {
	labels := append([]issuex.Label{}, schemeLabels...)
	for _, id := range r.specIDs() {
		labels = append(labels,
			issuex.Label{Name: "af:from-" + id, Color: "ededed", Description: "an open item package " + id + " opened"},
			issuex.Label{Name: "af:awaits-" + id, Color: "ededed", Description: "an open item package " + id + " must take up"})
	}
	for _, l := range labels {
		if _, _, err := r.forge.EnsureLabel(ctx, r.repo, l); err != nil {
			return failure("preflight", "forge", "the label %s could not be created on %s: %v", l.Name, r.repo, err)
		}
	}
	return nil
}

// specIDs is the spec id of every package under the spec root and archive/
// that loads, in number order.
func (r *run) specIDs() []string {
	var ids []string
	for _, dir := range []string{r.specsDir, filepath.Join(r.specsDir, "archive")} {
		names, _ := afspec.ListSpecDirs(dir)
		for _, n := range names {
			if spec, err := afspec.LoadSpec(filepath.Join(dir, n)); err == nil {
				ids = append(ids, spec.SpecID)
			}
		}
	}
	return ids
}

// The kinds of an open item, one label each.
var kindLabels = []string{"af:awaits", "af:defect", "af:untested", "af:deviation"}

// labelChange is what a label rule does to one issue: the labels it adds and
// removes, and the comment that says why.
type labelChange struct {
	Issue  int      `json:"issue"`
	Rule   string   `json:"rule"`
	Add    []string `json:"add"`
	Remove []string `json:"remove"`
	// Close closes the issue, the comment going with it.
	Close   bool   `json:"close,omitempty"`
	Comment string `json:"-"`
}

// The label rules, by name.
const (
	ruleIncompleteLabels = "incomplete-labels"
	ruleAwaitsFinished   = "awaits-finished"
)

// incompleteLabels is the rule incomplete-labels over the open issues of the
// package id: an issue that lacks a kind, carries two, lacks af:from-<id>, is
// a defect without exactly one severity, or is awaits without an
// af:awaits-<MM>, becomes a deviation (a person decides it), keeps or gains
// af:from-<id>, and gets a comment naming the rule, what was missing and the
// base commit. A complete issue gets no change, so the rule changes nothing
// the second time.
func incompleteLabels(issues []issuex.Issue, id, base string) []labelChange {
	var out []labelChange
	for _, is := range issues {
		var kinds, severities []string
		awaits := false
		for _, l := range is.Labels {
			switch {
			case slices.Contains(kindLabels, l):
				kinds = append(kinds, l)
			case strings.HasPrefix(l, "af:severity-"):
				severities = append(severities, l)
			case strings.HasPrefix(l, "af:awaits-"):
				awaits = true
			}
		}
		from := "af:from-" + id
		var missing []string
		switch {
		case len(kinds) == 0:
			missing = append(missing, "it has no kind")
		case len(kinds) > 1:
			missing = append(missing, "it has "+strings.Join(kinds, " and ")+", two kinds")
		case kinds[0] == "af:defect" && len(severities) != 1:
			missing = append(missing, "it is a defect without exactly one af:severity- label")
		case kinds[0] == "af:awaits" && !awaits:
			missing = append(missing, "it is awaits without an af:awaits-<NN> label naming the package that takes it up")
		}
		if !slices.Contains(is.Labels, from) {
			missing = append(missing, "it lacks "+from)
		}
		if len(missing) == 0 {
			continue
		}
		c := labelChange{Issue: is.Number, Rule: ruleIncompleteLabels}
		for _, k := range kinds {
			if k != "af:deviation" {
				c.Remove = append(c.Remove, k)
			}
		}
		for _, l := range []string{"af:deviation", from} {
			if !slices.Contains(is.Labels, l) {
				c.Add = append(c.Add, l)
			}
		}
		c.Comment = fmt.Sprintf("specrun, rule incomplete-labels, on %s: %s. It is now af:deviation, for a person to decide.",
			base, strings.Join(missing, "; "))
		out = append(out, c)
	}
	return out
}

// awaitsFinished is the rule awaits-finished over the open issues labelled
// af:awaits: one whose every af:awaits-<NN> names a package that is finished,
// or no package at all, will never be taken up, and becomes a correctness
// defect: its awaits labels removed, af:defect and af:severity-correctness
// added, and a comment naming the rule, the packages and the base commit. One
// that still awaits a package that is not finished is left alone, since that
// package may yet take it up. known reports whether a package with the id
// exists, and whether it is finished.
func awaitsFinished(issues []issuex.Issue, known func(id string) (exists, finished bool), base string) []labelChange {
	var out []labelChange
	for _, is := range issues {
		if is.State != "open" || !slices.Contains(is.Labels, "af:awaits") {
			continue
		}
		remove := []string{"af:awaits"}
		var why []string
		for _, l := range is.Labels {
			id, ok := strings.CutPrefix(l, "af:awaits-")
			if !ok {
				continue
			}
			exists, finished := known(id)
			if exists && !finished {
				why = nil
				break
			}
			remove = append(remove, l)
			if exists {
				why = append(why, "the package "+id+" it awaited has landed")
			} else {
				why = append(why, "no package "+id+" exists to take it up")
			}
		}
		if len(why) == 0 {
			continue
		}
		c := labelChange{Issue: is.Number, Rule: ruleAwaitsFinished, Remove: remove,
			Comment: fmt.Sprintf("specrun, rule awaits-finished, on %s: %s, so nothing will close it. "+
				"It is now a correctness defect.", base, strings.Join(why, ", and "))}
		for _, add := range []string{"af:defect", "af:severity-correctness"} {
			if !slices.Contains(is.Labels, add) {
				c.Add = append(c.Add, add)
			}
		}
		out = append(out, c)
	}
	return out
}

// knownPackages tells, by spec id, whether a package exists under the spec
// root or its archive, and whether it is finished: one under archive/ is.
func (r *run) knownPackages() func(id string) (bool, bool) {
	finished := map[string]bool{}
	for _, sub := range []string{"", "archive"} {
		dir := filepath.Join(r.specsDir, sub)
		names, _ := afspec.ListSpecDirs(dir)
		for _, n := range names {
			id, fin := "", false
			if spec, err := afspec.LoadSpec(filepath.Join(dir, n)); err == nil {
				id, fin = spec.SpecID, sub == "archive" || spec.IsFinished()
			} else {
				// A package that does not load exists, and whether it is
				// finished is not known: it is taken as not finished, as the
				// choice of the next package takes it.
				id, _, _ = strings.Cut(n, "_")
			}
			f, seen := finished[id]
			finished[id] = (!seen || f) && fin
		}
	}
	return func(id string) (bool, bool) {
		f, ok := finished[id]
		return ok, f
	}
}

// labelChanges is what the label rules would change after the package in
// specDir landed, as the labels now stand: incomplete-labels over its issues,
// then awaits-finished over every awaits issue. A package found nowhere has
// no issues to check, and nil spec.
func (r *run) labelChanges(specDir string) ([]labelChange, error) {
	spec := r.findPackage(specDir)
	base, _ := gitOutput(r.root, "rev-parse", "HEAD")
	open, err := r.listOpen(nil)
	if err != nil {
		return nil, fmt.Errorf("%s: listing the open issues: %w", ruleIncompleteLabels, err)
	}
	var out []labelChange
	if spec != nil {
		out = incompleteLabels(issuesOf(open, spec.SpecID, filepath.Base(specDir)), spec.SpecID, base)
	} else {
		fmt.Fprintf(r.stderr, "%s: the package %s is gone, and its issues are not checked\n", tool, specDir)
	}
	return append(out, awaitsFinished(awaitingAmong(open, out), r.knownPackages(), base)...), nil
}

// awaitingAmong selects from the open issues those labelled af:awaits. An
// issue incomplete-labels changes is not judged again in the same pass.
func awaitingAmong(open []issuex.Issue, changed []labelChange) []issuex.Issue {
	var out []issuex.Issue
	for _, is := range open {
		if slices.Contains(is.Labels, "af:awaits") &&
			!slices.ContainsFunc(changed, func(c labelChange) bool { return c.Issue == is.Number }) {
			out = append(out, is)
		}
	}
	return out
}

// findPackage loads the package in specDir, or under archive/ when it has
// moved there; nil when it is found nowhere.
func (r *run) findPackage(specDir string) *afspec.Spec {
	if spec, err := afspec.LoadSpec(filepath.Join(r.root, filepath.FromSlash(specDir))); err == nil {
		return spec
	}
	if r.specsDir != "" {
		if spec, err := afspec.LoadSpec(filepath.Join(r.specsDir, "archive", filepath.Base(specDir))); err == nil {
			return spec
		}
	}
	return nil
}

// maxIssues bounds a listing of a repository's issues: what lies beyond it
// is not read.
const maxIssues = 25600

// listIssues lists the issues of the repository in state, open, closed or
// all, that carry every one of labels, page by page up to maxIssues.
func (r *run) listIssues(state string, labels []string) ([]issuex.Issue, error) {
	issues, _, err := issuex.ReadAllIssues(r.ctx, r.forge, r.repo, issuex.IssueFilter{State: state, Labels: labels}, maxIssues)
	if err != nil {
		return nil, err
	}
	return issues, nil
}

// listOpen lists the open issues carrying every one of labels.
func (r *run) listOpen(labels []string) ([]issuex.Issue, error) {
	return r.listIssues("open", labels)
}

// issuesOf selects from the open issues those of the package: those labelled
// af:from-<id>, and those whose title starts with its directory name and a
// colon, as af-impl titles an open item; lowest number first.
func issuesOf(open []issuex.Issue, id, dirName string) []issuex.Issue {
	var out []issuex.Issue
	for _, is := range open {
		if slices.Contains(is.Labels, "af:from-"+id) || strings.HasPrefix(is.Title, dirName+":") {
			out = append(out, is)
		}
	}
	slices.SortFunc(out, func(a, b issuex.Issue) int { return a.Number - b.Number })
	return out
}

// checkLabels applies the label rules after the package in specDir landed.
// A change's comment is recorded as pending in the state before its labels
// change, so that a comment cut short is posted later. A forge call that
// fails returns its error: the rules after it would decide on labels that are
// not known.
func (r *run) checkLabels(specDir string) error {
	changes, err := r.labelChanges(specDir)
	if err != nil {
		return err
	}
	return r.apply(changes)
}

// apply makes the changes on the forge, each with its comment: a change's
// comment is owed in the state before its labels change, so that one cut
// short is posted later; a closing carries its own. A forge call that fails
// returns its error, naming the rule.
func (r *run) apply(changes []labelChange) error {
	for _, c := range changes {
		ref := issuex.IssueRef{Repo: r.repo, Number: c.Issue}
		if c.Close {
			if err := r.forge.CloseIssue(r.ctx, ref, c.Comment); err != nil {
				return fmt.Errorf("%s: issue #%d: %w", c.Rule, c.Issue, err)
			}
			fmt.Fprintf(r.stderr, "%s: issue #%d: %s closed it\n", tool, c.Issue, c.Rule)
			continue
		}
		r.state.PendingComments = append(r.state.PendingComments, pendingComment{Issue: c.Issue, Body: c.Comment})
		r.saveState()
		if len(c.Add) > 0 {
			if err := r.forge.AddLabels(r.ctx, ref, c.Add); err != nil {
				return fmt.Errorf("%s: issue #%d: %w", c.Rule, c.Issue, err)
			}
		}
		for _, l := range c.Remove {
			if err := r.forge.RemoveLabel(r.ctx, ref, l); err != nil {
				return fmt.Errorf("%s: issue #%d: %w", c.Rule, c.Issue, err)
			}
		}
		if err := r.postPending(); err != nil {
			return err
		}
		fmt.Fprintf(r.stderr, "%s: issue #%d: %s added %v, removed %v\n", tool, c.Issue, c.Rule, c.Add, c.Remove)
	}
	return nil
}

// postPending posts the comments the state owes, each removed once posted.
func (r *run) postPending() error {
	for len(r.state.PendingComments) > 0 {
		p := r.state.PendingComments[0]
		if _, err := r.forge.AddComment(r.ctx, issuex.IssueRef{Repo: r.repo, Number: p.Issue}, p.Body); err != nil {
			return fmt.Errorf("incomplete-labels: the comment on issue #%d: %w", p.Issue, err)
		}
		r.state.PendingComments = r.state.PendingComments[1:]
		r.saveState()
	}
	return nil
}

// seriousDefects lists the open defects of the package in specDir whose
// severity is one of --stop-on.
func (r *run) seriousDefects(specDir string) ([]StopIssue, error) {
	spec := r.findPackage(specDir)
	if spec == nil || len(r.opts.stopOn) == 0 {
		return nil, nil
	}
	issues, err := r.listOpen([]string{"af:defect", "af:from-" + spec.SpecID})
	if err != nil {
		return nil, fmt.Errorf("serious defects: listing the defects of %s: %w", specDir, err)
	}
	var out []StopIssue
	for _, is := range issues {
		for _, l := range is.Labels {
			if s, ok := strings.CutPrefix(l, "af:severity-"); ok && slices.Contains(r.opts.stopOn, s) {
				out = append(out, StopIssue{Number: is.Number, URL: is.HTMLURL, Title: is.Title, Severity: s})
				break
			}
		}
	}
	return out, nil
}

// reasonSeriousDefect is the reason of a stop on serious defects.
const reasonSeriousDefect = "serious defect"

// wouldDo is what a dry run with a forge client reports of the label rules:
// what they would change as the labels now stand, for the last package that
// landed and for every awaits issue, and the issues the stop rule would
// name. It reads the state and writes nothing, to the forge or elsewhere.
func (r *run) wouldDo() *envelope.ErrorInfo {
	if r.forge == nil {
		return nil
	}
	r.result.WouldChange, r.result.WouldStop = []labelChange{}, []StopIssue{}
	var st state
	if path, err := r.statePathOf(); err == nil {
		if b, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(b, &st)
		}
	}
	// Read, never written: a dry run has no state path and creates no log
	// directory.
	r.state = st
	r.logDir, _ = r.logDirFor()
	// The package whose rules are owed, else the one that landed last.
	pkg := st.LabelCheck
	if pkg == "" {
		pkg = st.LastLanded
	}
	var changes []labelChange
	var err error
	if pkg != "" {
		changes, err = r.labelChanges(pkg)
	} else {
		var awaiting []issuex.Issue
		if awaiting, err = r.listOpen([]string{"af:awaits"}); err == nil {
			base, _ := gitOutput(r.root, "rev-parse", "HEAD")
			changes = awaitsFinished(awaiting, r.knownPackages(), base)
		}
	}
	if err != nil {
		return failure("forge", "forge", "%v", err)
	}
	r.result.WouldChange = append(r.result.WouldChange, changes...)
	if pkg != "" {
		serious, err := r.seriousDefects(pkg)
		if err != nil {
			return failure("forge", "forge", "%v", err)
		}
		r.result.WouldStop = append(r.result.WouldStop, serious...)
	}
	queue, err := r.buildQueue()
	if err != nil {
		return failure("forge", "forge", "%v", err)
	}
	r.result.RepairQueue = queue
	return nil
}
