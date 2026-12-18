package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/evidence"
	"github.com/agent-fox-dev/spec/internal/specpkg"
)

// noPackageRequiresEvidence is the reason of the --all form in a spec root
// where no package requires evidence.
const noPackageRequiresEvidence = "no package requires evidence"

// flaky is the status of a test that did not pass and then passed when run
// again alone.
const flaky evidence.Status = "flaky"

// statusAmended is the status of a test that was not run, every criterion it
// covers being amended by a later package.
const statusAmended = "amended"

// maxFlaky is how many flaky tests one call takes before its verdict is
// fail: a few should not stop a landing, many mean the evidence no longer
// says anything.
const maxFlaky = 3

// executeVerify is the verify form: speca <spec> --verify-evidence. It runs
// every test recorded for every done task once, on the tree as it is, and
// answers with one verdict, as the gate does, in result.evidence_check. It
// writes nothing to the package and reads it whatever its status, a package
// whose contract drifted included; only a package that cannot be read fails
// the call (ADR 26).
func executeVerify(c *call, dir string) (*Result, *cli.ErrorInfo) {
	spec, failure := load(dir)
	if failure != nil {
		return nil, failure
	}
	p := collectEvidence(specpkg.Display(dir, c.root), spec, spec.RequiresEvidence(), c.amendments())
	if len(p.done) == 0 {
		p.check.Verdict = envelope.GateVerdictNotRun
		p.check.Reason = fmt.Sprintf("no done task of %s has evidence: there is nothing to check", p.name)
	} else {
		c.checkEvidence([]*verified{p})
		if reason := flakyBudget(p.check.Flaky); reason != "" {
			p.check.Verdict, p.check.Reason = envelope.GateVerdictFail, reason
		}
	}
	return &Result{AdminResult: envelope.AdminResult{
		SpecDir: p.name, SpecID: spec.SpecID, SpecName: spec.SpecName, Status: spec.Status, EvidenceCheck: &p.check,
	}}, nil
}

// executeVerifyAll is the --all form: speca --verify-evidence --all. It checks
// the evidence of every package under the spec root and under archive/ that
// was activated with a contract hash, whatever its status since, as the
// one-package form checks one, and answers with one verdict over them in
// result.evidence_check_all. A test that several packages run through one
// runner runs once. It writes nothing.
func executeVerifyAll(c *call) (*Result, *cli.ErrorInfo) {
	dirs, failure := c.packageDirs("checked")
	if failure != nil {
		return nil, failure
	}
	all := envelope.EvidenceCheckAll{Packages: []envelope.EvidenceCheckPackage{}, Flaky: []envelope.EvidenceFlakyTest{}}
	amended := c.amendments()
	var listed, checked []*verified
	for _, d := range dirs {
		name := specpkg.Display(d.path, c.root)
		spec, err := afspec.LoadSpec(d.path)
		if err != nil {
			id, _, _ := strings.Cut(filepath.Base(d.path), "_")
			p := &verified{name: name, id: id, check: newCheck()}
			p.check.Verdict, p.check.Reason = envelope.GateVerdictNotRun, fmt.Sprintf("the package %s could not be read: %v", name, err)
			listed = append(listed, p)
			continue
		}
		// A package activated with a contract hash closed its tasks on
		// evidence, and what it recorded is checked after it is sealed,
		// archived or superseded too.
		if spec.ContractHash == nil {
			continue
		}
		p := collectEvidence(name, spec, true, amended)
		switch {
		case spec.Status == string(afspec.PrdFrontmatterV3JsonStatusSuperseded):
			p.check.Verdict = envelope.EvidenceVerdictSuperseded
		case len(p.done) == 0:
			p.check.Verdict = envelope.EvidenceVerdictNothingToCheck
		default:
			checked = append(checked, p)
		}
		listed = append(listed, p)
	}
	c.checkEvidence(checked)

	var verdicts []string
	for _, p := range listed {
		all.Packages = append(all.Packages, envelope.EvidenceCheckPackage{SpecDir: p.name, SpecID: p.id,
			Verdict: p.check.Verdict, Reason: p.check.Reason, Counts: p.check.Counts, Tasks: p.check.Tasks})
		all.Flaky = append(all.Flaky, p.check.Flaky...)
		verdicts = append(verdicts, p.check.Verdict)
	}
	all.Verdict = overallVerdict(verdicts)
	switch {
	case len(listed) == 0:
		all.Verdict, all.Reason = envelope.GateVerdictNotRun, noPackageRequiresEvidence
	case all.Verdict == envelope.GateVerdictNotRun:
		all.Reason = notRunReason(listed)
	}
	if reason := flakyBudget(all.Flaky); reason != "" {
		all.Verdict, all.Reason = envelope.GateVerdictFail, reason
	}
	return &Result{AdminResult: envelope.AdminResult{EvidenceCheckAll: &all}}, nil
}

// overallVerdict is the verdict of the --all form over the packages' own: fail
// when one is fail, else not_run when one is not_run, else pass. A package
// with nothing to check, or superseded, does not count: one that has not
// started its work has nothing that can have decayed, and counting it would
// stop every landing before its first task.
func overallVerdict(verdicts []string) string {
	counted := slices.DeleteFunc(slices.Clone(verdicts), func(v string) bool {
		return v == envelope.EvidenceVerdictNothingToCheck || v == envelope.EvidenceVerdictSuperseded
	})
	switch {
	case slices.Contains(counted, envelope.GateVerdictFail):
		return envelope.GateVerdictFail
	case slices.Contains(counted, envelope.GateVerdictNotRun):
		return envelope.GateVerdictNotRun
	}
	return envelope.GateVerdictPass
}

// flakyBudget is the reason a call with more than maxFlaky flaky tests
// fails, naming each of them; "" within the budget. A test several packages
// recorded ran once, and is one test.
func flakyBudget(list []envelope.EvidenceFlakyTest) string {
	var names []string
	for _, f := range list {
		if !slices.Contains(names, f.Test) {
			names = append(names, f.Test)
		}
	}
	if len(names) <= maxFlaky {
		return ""
	}
	return fmt.Sprintf("%d tests are flaky, more than %d: %s", len(names), maxFlaky, strings.Join(names, ", "))
}

// notRunReason names the packages whose evidence the --all form could not
// check.
func notRunReason(listed []*verified) string {
	var names []string
	for _, p := range listed {
		if p.check.Verdict == envelope.GateVerdictNotRun {
			names = append(names, p.name)
		}
	}
	return "the evidence of " + strings.Join(names, ", ") + " could not be checked"
}

// verified is one package of a verify call: its done tasks, the tests they
// recorded that are to run, those that are amended with the criteria that
// amend them, and the answer the call gives it.
type verified struct {
	name, id string
	spec     *afspec.Spec
	done     []heldTask
	tests    []string
	amended  map[string][]string
	check    envelope.EvidenceCheck
}

// heldTask is a done task of a verify call: its evidence, or why it cannot
// be verified.
type heldTask struct {
	id         int
	entries    []afspec.EvidenceEntry
	unverified string
}

func newCheck() envelope.EvidenceCheck {
	return envelope.EvidenceCheck{Tasks: []envelope.EvidenceCheckTask{}, Flaky: []envelope.EvidenceFlakyTest{}}
}

// collectEvidence reads the package's done tasks and the tests they recorded,
// each test once. Where bound, a done task closed without the checks, or
// with no evidence, cannot be verified: it is listed with the reason and
// none of its tests is run (ADR 35). A test every entry of which covers a
// criterion that amendments holds is amended: it is not run, since a later
// package changed the behaviour it checks on purpose.
func collectEvidence(name string, spec *afspec.Spec, bound bool, amendments map[string][]string) *verified {
	p := &verified{name: name, id: spec.SpecID, spec: spec, amended: map[string][]string{}, check: newCheck()}
	covers := map[string][]string{}
	for _, t := range spec.Plan() {
		if t.State != afspec.TaskStateDone {
			continue
		}
		entries := spec.TaskEvidence(t.Id)
		if bound && (spec.TaskForced(t.Id) != nil || len(entries) == 0) {
			why := "no evidence"
			if spec.TaskForced(t.Id) != nil {
				why = "forced"
			}
			p.done = append(p.done, heldTask{id: t.Id, unverified: why})
			continue
		}
		if len(entries) == 0 {
			continue
		}
		p.done = append(p.done, heldTask{id: t.Id, entries: entries})
		for _, e := range entries {
			for _, test := range e.Tests {
				if _, seen := covers[test.Test]; !seen {
					p.tests = append(p.tests, test.Test)
				}
				covers[test.Test] = append(covers[test.Test], e.Covers)
			}
		}
	}
	p.tests = slices.DeleteFunc(p.tests, func(test string) bool {
		by := amendedBy(spec.SpecID, covers[test], amendments)
		if by != nil {
			p.amended[test] = by
		}
		return by != nil
	})
	return p
}

// amendedBy are the criteria that amend a test of the package id that covers
// the criteria given, in spec order; nil when one of them is not amended.
func amendedBy(id string, covers []string, amendments map[string][]string) []string {
	var by []string
	for _, criterion := range covers {
		amending := amendments[id+":"+criterion]
		if len(amending) == 0 {
			return nil
		}
		for _, a := range amending {
			if !slices.Contains(by, a) {
				by = append(by, a)
			}
		}
	}
	slices.SortStableFunc(by, func(a, b string) int { return cmpSpecID(a, b) })
	return by
}

// cmpSpecID orders two "<spec id>:…" by their spec ids as numbers.
func cmpSpecID(a, b string) int {
	x, _, _ := strings.Cut(a, ":")
	y, _, _ := strings.Cut(b, ":")
	m, _ := strconv.Atoi(x)
	n, _ := strconv.Atoi(y)
	return m - n
}

// amendments maps each criterion that a package of the spec root or of
// archive/ amends, as "<spec id>:REQ-N.M", to the criteria that amend it, in
// spec order. Only the amends of a package that is active, sealed or
// archived count, wherever it is: a test stops counting once the package
// that replaces its criterion is committed to, and a draft is not; a
// superseded one, moved under archive/ too, was replaced in turn. A package
// that does not load amends nothing.
func (c *call) amendments() map[string][]string {
	var specs []*afspec.Spec
	for _, root := range []string{c.specsDir, filepath.Join(c.specsDir, "archive")} {
		names, _ := specpkg.List(root)
		for _, name := range names {
			spec, err := afspec.LoadSpec(filepath.Join(root, name))
			if err != nil {
				continue
			}
			switch afspec.PrdFrontmatterV3JsonStatus(spec.Status) {
			case afspec.PrdFrontmatterV3JsonStatusActive, afspec.PrdFrontmatterV3JsonStatusSealed, afspec.PrdFrontmatterV3JsonStatusArchived:
				specs = append(specs, spec)
			}
		}
	}
	slices.SortStableFunc(specs, func(a, b *afspec.Spec) int { return cmpSpecID(a.SpecID, b.SpecID) })
	out := map[string][]string{}
	for _, spec := range specs {
		if spec.Requirements == nil {
			continue
		}
		for _, r := range spec.Requirements.Requirements {
			for _, crit := range r.Criteria {
				for _, entry := range crit.Amends {
					out[entry] = append(out[entry], spec.SpecID+":"+crit.Id)
				}
			}
		}
	}
	return out
}

// checkEvidence runs the tests of the packages and answers each. The tests
// are grouped by the runner that runs them, the package's evidence command
// or the built-in Go runner, since two commands may give one identifier two
// meanings: each group runs once, each test once in it, and every package
// that recorded a test gets its status. A group whose run cannot reach its
// end leaves each of its packages not_run.
func (c *call) checkEvidence(ps []*verified) {
	var commands []string
	groups := map[string][]*verified{}
	for _, p := range ps {
		command := evidenceCommand(p.spec)
		if _, ok := groups[command]; !ok {
			commands = append(commands, command)
		}
		groups[command] = append(groups[command], p)
	}
	for _, command := range commands {
		var tests []string
		for _, p := range groups[command] {
			for _, test := range p.tests {
				if !slices.Contains(tests, test) {
					tests = append(tests, test)
				}
			}
		}
		ran, err := c.runTestsOf(command, tests)
		if err != nil {
			for _, p := range groups[command] {
				p.check.Verdict = envelope.GateVerdictNotRun
				p.check.Reason = fmt.Sprintf("%s: the tests could not be run, and nothing was written: %v", p.name, err)
			}
			continue
		}
		for _, w := range ran.warnings {
			c.run.Warn(w.code, w.severity, "%s", w.message)
		}
		c.runAgainAlone(command, tests, ran.status)
		for _, p := range groups[command] {
			p.answer(ran)
		}
	}
}

// runAgainAlone runs every test whose status is not pass once more, alone,
// through command, since the other tests may be what made it fail: one that
// passes then is flaky; one that does not, or whose run cannot reach its
// end, keeps the status of its first run.
func (c *call) runAgainAlone(command string, tests []string, status map[string]evidence.Status) {
	for _, test := range tests {
		if status[test] == evidence.Pass {
			continue
		}
		if again, err := c.runTestsOf(command, []string{test}); err == nil && again.status[test] == evidence.Pass {
			status[test] = flaky
		}
	}
}

// runTestsOf runs the tests through command, none when there are none.
func (c *call) runTestsOf(command string, tests []string) (testRun, error) {
	if len(tests) == 0 {
		return testRun{}, nil
	}
	return c.runTests(command, c.repoTop(), tests)
}

// answer gives the package its verdict from the statuses of its tests: pass
// when every test passed or is flaky and no task is unverified, fail
// otherwise. Each flaky test is listed once with the package.
func (p *verified) answer(ran testRun) {
	check := &p.check
	listed := map[string]bool{}
	check.Verdict, check.Log = envelope.GateVerdictPass, ran.log
	for _, h := range p.done {
		if h.unverified != "" {
			check.Verdict = envelope.GateVerdictFail
		}
		task := envelope.EvidenceCheckTask{ID: h.id, Unverified: h.unverified, Evidence: []envelope.EvidenceCheckEntry{}}
		for _, e := range h.entries {
			entry := envelope.EvidenceCheckEntry{Covers: e.Covers}
			for _, test := range e.Tests {
				if by, ok := p.amended[test.Test]; ok {
					check.Counts.Amended++
					entry.Tests = append(entry.Tests, envelope.EvidenceCheckTest{Test: test.Test, Status: statusAmended, AmendedBy: by})
					continue
				}
				status := ran.status[test.Test]
				switch {
				case status == flaky && !listed[test.Test]:
					listed[test.Test] = true
					check.Flaky = append(check.Flaky, envelope.EvidenceFlakyTest{SpecDir: p.name, Test: test.Test})
				case status != evidence.Pass && status != flaky:
					check.Verdict = envelope.GateVerdictFail
				}
				count(&check.Counts, status)
				entry.Tests = append(entry.Tests, envelope.EvidenceCheckTest{Test: test.Test, Status: string(status)})
			}
			task.Evidence = append(task.Evidence, entry)
		}
		check.Tasks = append(check.Tasks, task)
	}
}

// count adds one test of the status to the counts.
func count(c *envelope.EvidenceCounts, status evidence.Status) {
	switch status {
	case evidence.Pass:
		c.Pass++
	case evidence.Fail:
		c.Fail++
	case evidence.Error:
		c.Error++
	case evidence.Missing:
		c.Missing++
	case evidence.Skipped:
		c.Skipped++
	case flaky:
		c.Flaky++
	}
}
