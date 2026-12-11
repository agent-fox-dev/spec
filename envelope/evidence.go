package envelope

// TaskEvidence is one entry of a task's evidence in speca's report: a
// criterion the task owns (for the integration task, an execution path), the
// tests that cover it and the runs speca recorded of each.
type TaskEvidence struct {
	Covers string         `json:"covers" description:"the id of a criterion the task owns, or for the integration task of an execution path"`
	NoRed  string         `json:"no_red,omitempty" description:"the exemption: why the entry's tests need not be seen failing first; absent when there is none"`
	Tests  []EvidenceTest `json:"tests" description:"the tests that cover it, each with the runs recorded of it"`
	// ChangedAfterRed and Files are what the entry records of the files that
	// hold its tests.
	ChangedAfterRed string         `json:"changed_after_red,omitempty" description:"the declaration that a file of the entry changed after its failing run, with the reason; absent when there is none"`
	Files           []EvidenceFile `json:"files,omitempty" description:"the files that hold the entry's tests, each with its hash at the failing run; absent when the evidence file named none"`
}

// EvidenceFile is one file that holds tests of an evidence entry, with the
// SHA-256 of its bytes when the failing run was recorded and, for a file that
// changed under a declared change, at the close.
type EvidenceFile struct {
	Path  string `json:"path" description:"the file's path from the repository's top level"`
	Red   string `json:"red" description:"the SHA-256 of the file when the failing run was recorded"`
	Green string `json:"green,omitempty" description:"the SHA-256 of the file at the close, for a file that changed under a declared change; absent otherwise"`
}

// EvidenceTest is one test of an evidence entry, with the run in which speca
// saw it fail and the run in which it saw it pass, each absent until
// recorded.
type EvidenceTest struct {
	Test   string       `json:"test" description:"the test identifier, as the evidence command takes it"`
	Failed *EvidenceRun `json:"failed,omitempty" description:"the run in which speca saw the test fail; absent until then, and for an exempt test or one of the integration task"`
	Passed *EvidenceRun `json:"passed,omitempty" description:"the run in which speca saw the test pass when the task closed; absent until then"`
}

// EvidenceRun is when a run of a test was, and on which tree.
type EvidenceRun struct {
	At   string `json:"at" description:"when the run was, RFC 3339"`
	Tree string `json:"tree,omitempty" description:"the git tree id of the working tree the run was on, as the gate computes it; absent outside a git work tree"`
}
