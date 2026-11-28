package schemas

import (
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// implCase is one af-impl result document: the complete base with a change.
type implCase struct {
	name   string
	change func(doc map[string]any)
}

// implResult is the result of a --no-merge run that implemented every task
// of its package, left nothing open and pushed its branch; every case starts
// from a fresh copy.
func implResult() map[string]any {
	return map[string]any{
		"skill":   "af-impl",
		"mode":    "no_merge",
		"outcome": "complete",
		"package": map[string]any{
			"spec_dir":  ".specs/62_retry_budget",
			"spec_id":   "62",
			"spec_name": "retry_budget",
			"title":     "Bound the retries of a failed delivery",
			"status":    "active",
			"profile":   "full",
		},
		"branch":     "work/62",
		"head":       "0123456789abcdef0123456789abcdef01234567",
		"pushed":     true,
		"tasks":      []any{taskEntry(1, "done")},
		"deviations": []any{},
		"open_items": []any{},
		"summary":    "## Tasks\n\n1. Bound the retries of a failed delivery\n",
		"run":        implRun(),
	}
}

// implRun is the AF-Run trailer's object of a run that opened, closed and
// read no issue.
func implRun() map[string]any {
	return map[string]any{
		"gate": map[string]any{
			"full":                  map[string]any{"runs": 4, "seconds": 160.2, "reused": 1},
			"task":                  map[string]any{"runs": 6, "seconds": 219.8, "reused": 0},
			"baseline_full_seconds": 40.6,
			"last_full_seconds":     40.6,
		},
		"open_items": map[string]any{
			"opened":       map[string]any{},
			"closed":       map[string]any{},
			"passed_on":    map[string]any{},
			"reclassified": map[string]any{},
		},
	}
}

// taskEntry is one task of the run in the state it ended in; a done task
// carries its commit and its gate verdict.
func taskEntry(number int, outcome string) map[string]any {
	entry := map[string]any{"number": number, "outcome": outcome}
	if outcome == "done" {
		entry["commit"] = "89abcdef0123456789abcdef0123456789abcdef"
		entry["verdict"] = "pass"
	}
	return entry
}

// untestedItem is an open item for a criterion no test covers.
func untestedItem() map[string]any {
	return map[string]any{
		"kind":     "untested",
		"title":    "no test of the retry cap",
		"missing":  "a test that a sixth retry is refused",
		"why":      "the cap is enforced in the scheduler, which has no test seam",
		"ids":      []any{"REQ-2.3"},
		"evidence": []any{"retry/budget.go:41"},
		"closes":   "a test that schedules six retries and sees the sixth refused",
	}
}

// failedGate is speca's answer to a full gate whose suite failed.
func failedGate() map[string]any {
	return map[string]any{
		"level":   "full",
		"verdict": "fail",
		"commands": []any{map[string]any{
			"name": "all_tests", "exit_code": 1, "seconds": 3.2,
			"tail": "--- FAIL: TestBudget_RefusesTheSixthRetry",
		}},
	}
}

// implRefusal is a run that refused before it changed anything: a reason,
// and none of what a run past its refusals carries.
func implRefusal(outcome string) func(map[string]any) {
	return all(set("outcome", outcome, "reason", "the run cannot start here"),
		without("package", "tasks", "deviations", "open_items", "summary", "run"))
}

func parkedAt(task any) func(map[string]any) {
	return set("outcome", "parked", "parked", map[string]any{"task": task, "output": "--- FAIL: TestBudget_RefusesTheSixthRetry"})
}

// validateImpl validates the case's document against the published schema.
func validateImpl(t *testing.T, schema *jsonschema.Schema, compileErr error, c implCase) error {
	t.Helper()
	doc := implResult()
	if c.change != nil {
		c.change(doc)
	}
	return validateDocument(t, schema, compileErr, doc)
}

// namesWithin reports whether a validation error names the member itself or
// a location inside it, as a nested violation such as /gate/verdict does.
func namesWithin(err error, member string) bool {
	return names(err, member) || strings.Contains(err.Error(), "/"+member+"/")
}

func TestImplResultSchema_AcceptsEveryResultANoMergeRunWrites(t *testing.T) {
	schema, compileErr := jsonschema.NewCompiler().Compile("af-impl-result.v1.json")
	for _, c := range []implCase{
		{"a complete run", nil},
		{"a lite draft package", all(withPackage("status", "draft"), withPackage("profile", "lite"))},
		{"a complete run with an untested item open", all(set("outcome", "complete_with_open_items"),
			set("open_items", []any{untestedItem()}))},
		{"a parked run with its task and output and no record", all(parkedAt(2),
			set("tasks", []any{taskEntry(1, "done"), taskEntry(2, "in_progress"), taskEntry(3, "pending")}),
			without("summary", "run"))},
		{"a run whose full gate failed", set("outcome", "gate_failed", "gate", failedGate())},
		{"a push that failed", set("outcome", "push_failed", "pushed", false, "reason", "remote rejected: protected branch")},
		{"a push that failed before the record was written", all(
			set("outcome", "push_failed", "pushed", false, "reason", "remote rejected: protected branch"),
			without("summary", "run"))},
		{"refused_branch with a reason only", implRefusal("refused_branch")},
		{"refused_dependency with a reason only", implRefusal("refused_dependency")},
		{"refused_dirty with a reason only", implRefusal("refused_dirty")},
		{"refused_package with a reason only", implRefusal("refused_package")},
		{"refused_package naming a sealed package", all(implRefusal("refused_package"),
			set("package", pkg(implResult())), withPackage("status", "sealed"))},
		{"refused_dependency naming its package and pushing nothing", all(implRefusal("refused_dependency"),
			set("package", pkg(implResult()), "pushed", false))},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := validateImpl(t, schema, compileErr, c); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

func TestImplResultSchema_RefusesADocumentThatBreaksARule(t *testing.T) {
	schema, compileErr := jsonschema.NewCompiler().Compile("af-impl-result.v1.json")
	for _, c := range []struct {
		implCase
		member string
	}{
		{implCase{"without skill", without("skill")}, "skill"},
		{implCase{"without mode", without("mode")}, "mode"},
		{implCase{"without outcome", without("outcome")}, "outcome"},
		{implCase{"without branch", without("branch")}, "branch"},
		{implCase{"without head", without("head")}, "head"},
		{implCase{"without pushed", without("pushed")}, "pushed"},
		{implCase{"another skill", set("skill", "af-spec")}, "skill"},
		{implCase{"another mode", set("mode", "unattended")}, "mode"},
		{implCase{"the outcome of af-spec", set("outcome", "written")}, "outcome"},
		{implCase{"an outcome of a merge", set("outcome", "merged")}, "outcome"},
		{implCase{"an empty branch", set("branch", "")}, "branch"},
		{implCase{"an empty head", set("head", "")}, "head"},
		{implCase{"pushed as a number", set("pushed", 1)}, "pushed"},
		{implCase{"an unknown member", set("merge_commit", "fedcba9876543210fedcba9876543210fedcba98")}, "merge_commit"},
		{implCase{"a branch refusal without a reason", set("outcome", "refused_branch")}, "reason"},
		{implCase{"a dirty refusal with an empty reason", set("outcome", "refused_dirty", "reason", "")}, "reason"},
		{implCase{"a failed push without a reason", set("outcome", "push_failed", "pushed", false)}, "reason"},
		{implCase{"a complete run without its package", without("package")}, "package"},
		{implCase{"a complete run without tasks", without("tasks")}, "tasks"},
		{implCase{"a complete run without deviations", without("deviations")}, "deviations"},
		{implCase{"a complete run without open_items", without("open_items")}, "open_items"},
		{implCase{"a complete run of a sealed package", withPackage("status", "sealed")}, "status"},
		{implCase{"an unknown profile", withPackage("profile", "small")}, "profile"},
		{implCase{"a complete run without summary", without("summary")}, "summary"},
		{implCase{"a complete run without run", without("run")}, "run"},
		{implCase{"a failed gate without summary", all(set("outcome", "gate_failed", "gate", failedGate()),
			without("summary"))}, "summary"},
		{implCase{"a complete run with an item open", set("open_items", []any{untestedItem()})}, "open_items"},
		{implCase{"a run complete with open items and none open", set("outcome", "complete_with_open_items")}, "open_items"},
		{implCase{"a complete run not pushed", set("pushed", false)}, "pushed"},
		{implCase{"a parked run not pushed", all(parkedAt(2), set("pushed", false))}, "pushed"},
		{implCase{"a failed gate not pushed", set("outcome", "gate_failed", "gate", failedGate(), "pushed", false)}, "pushed"},
		{implCase{"a failed push that pushed", set("outcome", "push_failed", "reason", "remote rejected")}, "pushed"},
		{implCase{"a parked run without parked", set("outcome", "parked")}, "parked"},
		{implCase{"a parked run without its output", set("outcome", "parked", "parked", map[string]any{"task": 2})}, "parked"},
		{implCase{"a parked run without its task", set("outcome", "parked", "parked", map[string]any{"output": "--- FAIL"})}, "parked"},
		{implCase{"a parked run at task zero", parkedAt(0)}, "parked"},
		{implCase{"a failed gate without gate", set("outcome", "gate_failed")}, "gate"},
		{implCase{"a complete run with a failing gate", set("gate", failedGate())}, "gate"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := validateImpl(t, schema, compileErr, c.implCase)
			if err == nil {
				t.Fatal("accepted")
			}
			if !namesWithin(err, c.member) {
				t.Errorf("the error does not name %s: %v", c.member, err)
			}
		})
	}
}
