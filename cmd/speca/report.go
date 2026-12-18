package main

import (
	"maps"
	"slices"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/gate"
	"github.com/agent-fox-dev/spec/internal/specpkg"
)

// report is the form of speca <spec>: the state of the package in dir, which
// it reads and changes nothing of.
func report(c *call, dir string) (*Result, *cli.ErrorInfo) {
	spec, failure := c.loadPackage(dir)
	if failure != nil {
		return nil, failure
	}
	r := c.reportOf(dir, spec)
	r.lifecycle = statusSuggestion(r, spec)
	r.AmendedBy = amendedCriteria(spec, c.amendments())
	return r, nil
}

// amendedCriteria are the package's criteria that later packages amend, in
// criterion order, each with the criteria that amend it; nil when none is.
func amendedCriteria(spec *afspec.Spec, amendments map[string][]string) []envelope.AmendedCriterion {
	if spec.Requirements == nil {
		return nil
	}
	var out []envelope.AmendedCriterion
	for _, r := range spec.Requirements.Requirements {
		for _, crit := range r.Criteria {
			if by := amendments[spec.SpecID+":"+crit.Id]; len(by) > 0 {
				out = append(out, envelope.AmendedCriterion{Criterion: crit.Id, By: by})
			}
		}
	}
	return out
}

// statusSuggestion is the status call the report suggests for the package: to
// activate a draft that validates and has an intent, and to seal an active
// package that has no task open. The conditions are the checks of the status
// form, the refusals that --force does not override and the ones it does, so that
// a suggestion never comes back as a refusal; a package for which any of them
// fails is not told to make the call. A package in another format version is
// told nothing: the status form does not change it.
func statusSuggestion(r *Result, spec *afspec.Spec) []cli.Next {
	if specpkg.Legacy(spec) {
		return nil
	}
	holdsKeys := slices.Contains(r.FailingRules, "unknown_field")
	if len(r.ActivationDrift) > 0 {
		return nil // no lifecycle move is taken until the frontmatter is restored
	}
	switch spec.Status {
	case string(afspec.PrdFrontmatterV3JsonStatusDraft):
		if r.Valid != nil && *r.Valid && afspec.HasIntent(spec.PRDBody) && !holdsKeys {
			return []cli.Next{{Tool: tool, Input: r.SpecDir, Flags: []string{"--status", "active"},
				Why: "the package validates and has an intent; activating it records the hash of its ## Intent"}}
		}
	case string(afspec.PrdFrontmatterV3JsonStatusActive):
		if len(openTasks(spec)) == 0 && !r.IntentDrift && len(specpkg.ContractDrift(spec)) == 0 && !holdsKeys {
			return []cli.Next{{Tool: tool, Input: r.SpecDir, Flags: []string{"--status", "sealed"},
				Why: "no task is open and the intent is as it was activated; sealing the package ends its work"}}
		}
	}
	return nil
}

// reportOf is the report on spec, which was loaded from dir. The task form
// calls it too, on the package after a change, which may not be on disk (under
// --dry-run it never is), so it reads nothing of the package from dir.
func (c *call) reportOf(dir string, spec *afspec.Spec) *Result {
	return c.reportWith(dir, spec, spec.Validate())
}

// reportWith is the report on spec with v as its verdict. The task form gives
// the verdict on the package as written, which is not Validate's when a write
// deletes keys the library reported.
func (c *call) reportWith(dir string, spec *afspec.Spec, v afspec.ValidationResult) *Result {
	r := &Result{AdminResult: c.identityOf(dir, spec), writable: specpkg.Writable(spec)}

	// The package's own verdict. A version 3 package that does not validate
	// raises no warning: valid and failing_rules are the answer.
	valid := v.Valid
	r.Valid = &valid
	if !valid {
		r.FailingRules = specpkg.Rules(v.Errors)
	}

	r.Tasks = specpkg.TaskInfos(spec)
	for i := range r.Tasks {
		r.Tasks[i].Evidence = evidenceOf(spec.TaskEvidence(r.Tasks[i].ID))
		if at := spec.TaskForced(r.Tasks[i].ID); at != nil {
			r.Tasks[i].Forced = *at
		}
	}
	r.EvidenceSummary = evidenceSummary(spec)
	r.Environments = environmentsOf(spec)
	r.TaskCounts = countTasks(spec)
	if next, ok := spec.NextTask(); ok {
		info := specpkg.TaskInfo(spec, *next)
		r.NextTask = &info
	}
	r.AllowedStatus = allowedStatus(spec.Status)
	r.DependsOn = dependsOn(spec)
	if metas, ok := c.discover("dependents is left out"); ok {
		r.Dependents = dependentsOf(metas, c.specsDir, spec.SpecID)
	}
	return r
}

// environmentsOf counts, for each environment a check of the package names,
// in name order, the criteria whose check runs there and those of them that
// are current: every task that owns the criterion is done, it has evidence,
// and every test of that evidence has a pass recorded there that is not
// stale. It is nil when no check names an environment. The report and the
// list give the same counts.
func environmentsOf(spec *afspec.Spec) []envelope.EnvironmentCriteria {
	type held struct {
		env   string
		done  bool
		tests []afspec.EvidenceTest
	}
	criteria := map[string]*held{}
	for _, t := range spec.Plan() {
		if t.Kind != afspec.TaskKindImplement {
			continue
		}
		entries := spec.TaskEvidence(t.Id)
		for _, id := range spec.Owned(t.Id) {
			env := spec.EntryEnvironment(t.Id, id)
			if env == "" {
				continue
			}
			h, ok := criteria[id]
			if !ok {
				h = &held{env: env, done: true}
				criteria[id] = h
			}
			h.done = h.done && t.State == afspec.TaskStateDone
			for _, e := range entries {
				if e.Covers == id {
					h.tests = append(h.tests, e.Tests...)
				}
			}
		}
	}
	if len(criteria) == 0 {
		return nil
	}
	fresh := recordFreshness(spec)
	counts := map[string]*envelope.EnvironmentCriteria{}
	for _, h := range criteria {
		c, ok := counts[h.env]
		if !ok {
			c = &envelope.EnvironmentCriteria{Name: h.env}
			counts[h.env] = c
		}
		c.Criteria++
		current := h.done && len(h.tests) > 0
		for _, test := range h.tests {
			current = current && fresh(test.EnvironmentRun, h.env) && test.EnvironmentRun.Status == afspec.EnvironmentRunStatusPass
		}
		if current {
			c.Current++
		}
	}
	var out []envelope.EnvironmentCriteria
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		out = append(out, *counts[name])
	}
	return out
}

// recordFreshness answers whether a test's record of a run in an environment
// is one of env, and still says something of the tree: until the code this
// package changes is known, a record is fresh when HEAD names its commit.
func recordFreshness(spec *afspec.Spec) func(r *afspec.EnvironmentRun, env string) bool {
	head, _ := gate.Head(spec.Dir)
	return func(r *afspec.EnvironmentRun, env string) bool {
		return r != nil && r.Environment == env && head != "" && r.Commit == head
	}
}

// evidenceSummary counts what the record of evidence of a package that
// requires it holds, nil for a package that requires none. The report and
// the list give the same counts.
func evidenceSummary(spec *afspec.Spec) *envelope.EvidenceSummary {
	if !spec.RequiresEvidence() {
		return nil
	}
	sum := &envelope.EvidenceSummary{}
	unseen := map[string]bool{}
	for _, task := range spec.Plan() {
		if task.State == afspec.TaskStateDone {
			sum.DoneTasks++
		}
		if spec.TaskForced(task.Id) != nil {
			sum.Forced++
		}
		for _, e := range spec.TaskEvidence(task.Id) {
			if e.NoRed != nil {
				sum.NoRed++
			}
			if e.ChangedAfterRed != nil {
				sum.ChangedAfterRed++
			}
			if task.Kind != afspec.TaskKindImplement {
				continue
			}
			if len(e.Files) == 0 {
				sum.FilesUnnamed++
			}
			for _, t := range e.Tests {
				if t.Failed == nil {
					unseen[t.Test] = true
				}
			}
		}
	}
	sum.TestsWithoutFailingRun = len(unseen)
	return sum
}

// evidenceOf is a task's evidence as the report writes it, nil for none.
func evidenceOf(entries []afspec.EvidenceEntry) []envelope.TaskEvidence {
	var out []envelope.TaskEvidence
	for _, e := range entries {
		te := envelope.TaskEvidence{Covers: e.Covers, Tests: []envelope.EvidenceTest{}}
		if e.NoRed != nil {
			te.NoRed = *e.NoRed
		}
		if e.ChangedAfterRed != nil {
			te.ChangedAfterRed = *e.ChangedAfterRed
		}
		for _, f := range e.Files {
			file := envelope.EvidenceFile{Path: f.Path, Red: f.Red}
			if f.Green != nil {
				file.Green = *f.Green
			}
			te.Files = append(te.Files, file)
		}
		for _, t := range e.Tests {
			te.Tests = append(te.Tests, envelope.EvidenceTest{Test: t.Test, Failed: runOf(t.Failed), Passed: runOf(t.Passed)})
		}
		out = append(out, te)
	}
	return out
}

// runOf is a recorded run as the report writes it, nil for none.
func runOf(r *afspec.EvidenceRun) *envelope.EvidenceRun {
	if r == nil {
		return nil
	}
	out := &envelope.EvidenceRun{At: r.At}
	if r.Tree != nil {
		out.Tree = *r.Tree
	}
	return out
}

// countTasks counts the plan's tasks by state, the derived integration task
// included. Total is the number of tasks, so a task whose state is none of
// the four (which the package's validation reports) is in the total and in
// no count.
func countTasks(spec *afspec.Spec) *envelope.TaskCounts {
	c := &envelope.TaskCounts{}
	plan := spec.Plan()
	for _, t := range plan {
		switch t.State {
		case afspec.TaskStatePending:
			c.Pending++
		case afspec.TaskStateInProgress:
			c.InProgress++
		case afspec.TaskStateDone:
			c.Done++
		case afspec.TaskStateDropped:
			c.Dropped++
		}
	}
	c.Total = len(plan)
	return c
}

// allowedStatus lists the lifecycle states a package can move to from status,
// in the order of the lifecycle; none for a terminal status.
func allowedStatus(status string) []string {
	out := []string{}
	for _, target := range lifecycle {
		if afspec.ValidTransition(status, target) {
			out = append(out, target)
		}
	}
	return out
}

// dependsOn lists the spec ids the package's own tasks.json depends on, in
// file order, each once. It does not need the spec root, so it is known when
// the root cannot be read.
func dependsOn(spec *afspec.Spec) []string {
	out := []string{}
	if spec.Tasks == nil {
		return out
	}
	for _, d := range spec.Tasks.Dependencies {
		if !slices.Contains(out, d.Spec) {
			out = append(out, d.Spec)
		}
	}
	return out
}

// dependentsOf lists the spec ids of the other packages in the spec root that
// depend on the package, sorted and each once.
func dependentsOf(metas []afspec.SpecMeta, specsDir, id string) []string {
	// The graph's error says a package depends on one that is not in the root;
	// the graph it returns alongside holds every edge that was read.
	graph, _ := afspec.BuildDependencyGraph(metas, specsDir)
	out := []string{}
	for _, e := range graph.Dependents(id) {
		if e.FromSpec != id {
			out = append(out, e.FromSpec)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
