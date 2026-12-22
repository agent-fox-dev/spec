package specrun

import (
	"fmt"
	"strings"

	"github.com/agent-fox-dev/aflib/issuex"
)

// reasonIssuesOwed begins the reason a run stops with when the forge refused
// an issue a landing owes: the items not yet filed are kept in the state.
const reasonIssuesOwed = "open items not filed"

// owedIssue is an open item of a landed package that is owed its issue: a
// session under --no-merge files none, so the landing files them.
type owedIssue struct {
	Package string   `json:"package"` // the package's directory name, NN_name
	SpecID  string   `json:"spec_id"`
	Merge   string   `json:"merge"` // the merge commit that landed it
	Item    openItem `json:"item"`
}

// owedItems are the open items of the step's results, the implementing
// session's and then each rework's, an item of a title already taken left
// out: a rework repeats what it did not close.
func owedItems(st *pkgStep, merge string) []owedIssue {
	id, _, _ := strings.Cut(st.subject, "_")
	seen := map[string]bool{}
	var out []owedIssue
	for _, items := range append([][]openItem{st.result.OpenItems}, st.reworkItems...) {
		for _, it := range items {
			if seen[it.Title] {
				continue
			}
			seen[it.Title] = true
			out = append(out, owedIssue{Package: st.subject, SpecID: id, Merge: merge, Item: it})
		}
	}
	return out
}

// fileOwed opens the issue of each item the state owes, in order, and drops
// it from the state once it is open. An item whose issue is open already is
// not filed twice. It returns the error of the forge call that failed.
func (r *run) fileOwed() error {
	if len(r.state.OwedIssues) == 0 {
		return nil
	}
	open, err := r.listOpen(nil)
	if err != nil {
		return fmt.Errorf("listing the open issues: %w", err)
	}
	titles := map[string]bool{}
	for _, is := range open {
		titles[is.Title] = true
	}
	for len(r.state.OwedIssues) > 0 {
		o := r.state.OwedIssues[0]
		title := o.Package + ": " + o.Item.Title
		// The title names the package: an open issue of it is the item's,
		// and the label rules give it the labels it lacks.
		if !titles[title] {
			if _, err := r.forge.CreateIssue(r.ctx, r.repo, issuex.CreateIssueRequest{Title: title, Body: issueBody(o), Labels: issueLabels(o)}); err != nil {
				return fmt.Errorf("the issue %q could not be opened: %w", title, err)
			}
			titles[title] = true
		}
		r.state.OwedIssues = r.state.OwedIssues[1:]
		r.saveState()
	}
	return nil
}

// issueLabels are the labels of an item's issue: its kind, its package, a
// defect's severity and the package an awaits item waits for.
func issueLabels(o owedIssue) []string {
	labels := []string{"af:" + o.Item.Kind, "af:from-" + o.SpecID}
	if o.Item.Severity != "" {
		labels = append(labels, "af:severity-"+o.Item.Severity)
	}
	if o.Item.Awaits != "" {
		labels = append(labels, "af:awaits-"+o.Item.Awaits)
	}
	return labels
}

// issueBody is what an item's issue says: what is missing and why, the ids
// and the evidence, the ADR where there is one, what closes it, and the merge
// that landed the package without it.
func issueBody(o owedIssue) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\nWhy: %s\n\nConcerns: %s\n", o.Item.Missing, o.Item.Why, strings.Join(o.Item.IDs, ", "))
	if len(o.Item.Evidence) > 0 {
		b.WriteString("\nEvidence:\n")
		for _, e := range o.Item.Evidence {
			fmt.Fprintf(&b, "- %s\n", e)
		}
	}
	if o.Item.ADR != "" {
		fmt.Fprintf(&b, "\nADR: %s\n", o.Item.ADR)
	}
	fmt.Fprintf(&b, "\nCloses when: %s\n\nLanded without it in %s, merge %s.\n", o.Item.Closes, o.Package, o.Merge)
	return b.String()
}

// fileOwedAtStart files the issues an earlier landing still owes, before a
// step is chosen.
func (r *run) fileOwedAtStart() *Stopped {
	if len(r.state.OwedIssues) == 0 {
		return nil
	}
	pkg := r.state.OwedIssues[0].Package
	if err := r.fileOwed(); err != nil {
		return &Stopped{Step: "issues-" + pkg, Kind: "issues", Subject: pkg, Reason: owedReason(r, err)}
	}
	return nil
}

// owedReason is the reason a run stops with when the issues owed could not
// all be filed.
func owedReason(r *run, err error) string {
	if r.ctx.Err() != nil {
		return reasonInterrupted
	}
	return reasonIssuesOwed + ": " + err.Error()
}
