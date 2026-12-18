package envelope

// EvidenceCheck is the answer of speca's verify form: every test recorded as
// evidence for a done task, run again on the tree as it is.
type EvidenceCheck struct {
	Verdict      string               `json:"verdict" description:"pass when every test is pass or flaky, fail when one is not, a task is unverified or more than 3 tests are flaky (a test several packages recorded counted once), not_run when no done task has evidence or the tests could not be run"`
	Reason       string               `json:"reason,omitempty" description:"not_run: why no test was checked; fail: why when more than 3 flaky tests or --strict-environments caused it; absent otherwise"`
	Tasks        []EvidenceCheckTask  `json:"tasks" description:"each done task that has evidence, in plan order, with its tests' statuses, and in a package that requires evidence each done task that cannot be verified; [] when none was checked"`
	Counts       EvidenceCounts       `json:"counts" description:"how many of the tasks' tests have each status, a test counted once for every entry that records it"`
	Flaky        []EvidenceFlakyTest  `json:"flaky" description:"each test that did not pass and then passed when run again alone; [] when none"`
	Environments []EnvironmentRecords `json:"environments,omitempty" description:"for each environment a check of the tests names, in name order, how many of their records are current, stale and missing, a test counted once for every entry that records it; absent when no test runs in an environment"`
	Log          string               `json:"log,omitempty" description:"the log of the run, under the gate's state directory; absent when no test ran or the log could not be written"`
}

// The verdicts of a package in the --all form that do not count in its
// overall verdict.
const (
	// EvidenceVerdictNothingToCheck is a package with no done task: nothing
	// of it can have decayed.
	EvidenceVerdictNothingToCheck = "nothing_to_check"
	// EvidenceVerdictSuperseded is a package another one replaced.
	EvidenceVerdictSuperseded = "superseded"
)

// EvidenceCounts counts the tests of an evidence check by status.
type EvidenceCounts struct {
	Pass    int `json:"pass" description:"tests that passed"`
	Fail    int `json:"fail" description:"tests that failed"`
	Error   int `json:"error" description:"tests that could not be built or collected"`
	Missing int `json:"missing" description:"tests the runner did not find"`
	Skipped int `json:"skipped" description:"tests the runner skipped"`
	Flaky   int `json:"flaky" description:"tests that did not pass and then passed when run again alone"`
	Amended int `json:"amended" description:"tests not run, every criterion they cover being amended by a later package"`
}

// EvidenceFlakyTest is a test that did not pass and then passed when run
// again alone, with the package that recorded it.
type EvidenceFlakyTest struct {
	SpecDir string `json:"spec_dir" description:"the package that recorded the test, as a path from the repository"`
	Test    string `json:"test" description:"the test identifier"`
}

// EnvironmentRecords counts the records of the tests of one environment.
type EnvironmentRecords struct {
	Name    string `json:"name" description:"the environment"`
	Current int    `json:"current" description:"tests whose record is a pass on a commit from which no file their task touches has changed"`
	Stale   int    `json:"stale" description:"tests whose record is a pass on a commit from which a file their task touches has changed, or one the repository does not hold"`
	Missing int    `json:"missing" description:"tests with no record of a pass in the environment"`
}

// EvidenceCheckAll is the answer of speca --verify-evidence --all: the
// evidence of every package that requires it, checked at once.
type EvidenceCheckAll struct {
	Verdict  string                 `json:"verdict" description:"fail when a package is fail or more than 3 tests are flaky, else not_run when one is not_run or no package requires evidence, else pass; a package that is nothing_to_check or superseded does not count"`
	Reason   string                 `json:"reason,omitempty" description:"not_run: why; fail: why when the flaky tests caused it; absent otherwise"`
	Packages []EvidenceCheckPackage `json:"packages" description:"each package that requires evidence, in the order of speca --list --all; [] when none does"`
	Flaky    []EvidenceFlakyTest    `json:"flaky" description:"each test that did not pass and then passed when run again alone, with its package; [] when none"`
}

// EvidenceCheckPackage is one package of the --all form, with the answer the
// one-package form gives it.
type EvidenceCheckPackage struct {
	SpecDir      string               `json:"spec_dir" description:"the package's directory, as a path from the repository"`
	SpecID       string               `json:"spec_id" description:"the package's spec id"`
	Verdict      string               `json:"verdict" description:"pass, fail and not_run as the one-package form answers them; nothing_to_check for a package with no done task, superseded for a superseded one"`
	Reason       string               `json:"reason,omitempty" description:"not_run: why the package was not checked; fail: why when --strict-environments caused it; absent otherwise"`
	Counts       EvidenceCounts       `json:"counts" description:"how many of its tests have each status; all 0 when none ran"`
	Tasks        []EvidenceCheckTask  `json:"tasks" description:"its done tasks with their tests' statuses, as the one-package form lists them; [] when none was checked"`
	Environments []EnvironmentRecords `json:"environments,omitempty" description:"for each environment a check of the tests names, in name order, how many of their records are current, stale and missing, a test counted once for every entry that records it; absent when no test runs in an environment"`
}

// EvidenceCheckTask is one done task of an evidence check.
type EvidenceCheckTask struct {
	ID                     int                  `json:"id" description:"the task id"`
	Unverified             string               `json:"unverified,omitempty" description:"in a package that requires evidence, why the task cannot be verified: forced for a task closed with --force, no evidence for a done task without any; absent for a task whose tests ran"`
	Evidence               []EvidenceCheckEntry `json:"evidence" description:"each entry of its evidence; [] for an unverified task"`
	UnverifiedEnvironments []string             `json:"unverified_environments,omitempty" description:"the environments, in name order, of which a test of the task has a stale or missing record; absent when none has"`
}

// EvidenceCheckEntry is one entry of a task's evidence, checked.
type EvidenceCheckEntry struct {
	Covers string              `json:"covers" description:"the criterion (for the integration task, the path) the entry covers"`
	Tests  []EvidenceCheckTest `json:"tests" description:"its tests, each with its status"`
}

// EvidenceCheckTest is one test of an evidence check and its status.
type EvidenceCheckTest struct {
	Test        string   `json:"test" description:"the test identifier"`
	Status      string   `json:"status" description:"pass, fail, error, missing or skipped; flaky for one that did not pass and then passed when run again alone; amended for one not run, every criterion it covers being amended; environment for one not run, its check running in an environment the gate does not have, which counts in no count and in no verdict but that of --strict-environments"`
	Environment string   `json:"environment,omitempty" description:"environment: the environment the test's check runs in; absent otherwise"`
	Record      string   `json:"record,omitempty" description:"environment: the state of the test's record of a run there, current, stale or missing; absent otherwise"`
	AmendedBy   []string `json:"amended_by,omitempty" description:"amended: the criteria of later packages that amend what the test covers, each as <spec id>:REQ-N.M; absent otherwise"`
}
