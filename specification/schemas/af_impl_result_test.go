package schemas

import (
	"fmt"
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

// defectItem is an open item for a fault the branch left, of the severity
// given.
func defectItem(severity string) map[string]any {
	return map[string]any{
		"kind":     "defect",
		"severity": severity,
		"title":    "the retry log repeats the delivery id",
		"missing":  "one log line per retry",
		"why":      "the scheduler logs before and after the backoff",
		"ids":      []any{"REQ-1.2"},
		"evidence": []any{"retry/log.go:17"},
		"closes":   "a test that counts one log line per retry",
	}
}

// deviationEntry is a deviation a task declared, with the ADR that records
// it.
func deviationEntry() map[string]any {
	return map[string]any{
		"key":    "D-2",
		"reason": "the cap is counted per delivery, not per message",
		"adr":    "docs/adr/31-cap-the-retries.md",
	}
}

// passingGate is speca's answer to a full gate that ran both commands and
// passed.
func passingGate() map[string]any {
	return map[string]any{
		"level":     "full",
		"verdict":   "pass",
		"clean_env": false,
		"commands": []any{
			map[string]any{"name": "linter", "exit_code": 0, "seconds": 0.137},
			map[string]any{"name": "all_tests", "exit_code": 0, "seconds": 0.148},
		},
		"seconds": 0.285,
	}
}

// reusedGate is speca's answer to a full gate answered from a recorded pass,
// which ran nothing.
func reusedGate() map[string]any {
	return map[string]any{
		"level":     "full",
		"verdict":   "pass",
		"clean_env": false,
		"reused":    map[string]any{"commit": "4388b9495c00bde4933113a81f32c2aeb7e5ea1d", "at": "2026-11-12T16:59:27Z", "seconds": 0.285},
		"commands":  []any{},
		"seconds":   0,
		"slowest": []any{
			map[string]any{"unit": "github.com/acme/search", "seconds": 1.208},
			map[string]any{"unit": "github.com/acme/index", "seconds": 0.64},
		},
	}
}

// at applies the change to the object the key holds.
func at(key string, change func(map[string]any)) func(map[string]any) {
	return func(doc map[string]any) { change(doc[key].(map[string]any)) }
}

// withTask sets tasks to one done task, changed as given.
func withTask(change func(map[string]any)) func(map[string]any) {
	return withEntry("tasks", taskEntry(1, "done"), change)
}

// withDeviation sets deviations to one deviation, changed as given.
func withDeviation(change func(map[string]any)) func(map[string]any) {
	return withEntry("deviations", deviationEntry(), change)
}

// withItem makes the run complete with one open item: the entry given,
// changed as given.
func withItem(entry map[string]any, change func(map[string]any)) func(map[string]any) {
	return all(set("outcome", "complete_with_open_items"), withEntry("open_items", entry, change))
}

// withRun sets run to the trailer's object, changed as given.
func withRun(change func(map[string]any)) func(map[string]any) {
	return func(doc map[string]any) {
		run := implRun()
		change(run)
		doc["run"] = run
	}
}

// withGate sets gate to a passing full gate, changed as given.
func withGate(change func(map[string]any)) func(map[string]any) {
	return func(doc map[string]any) {
		gate := passingGate()
		change(gate)
		doc["gate"] = gate
	}
}

// withCommand sets gate to a passing full gate whose first command is
// changed as given.
func withCommand(change func(map[string]any)) func(map[string]any) {
	return withGate(func(gate map[string]any) { change(gate["commands"].([]any)[0].(map[string]any)) })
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

// timedOutGate is speca's answer to a full gate whose suite ran past the
// timeout: the command was ended, so it has no exit code.
func timedOutGate() map[string]any {
	return map[string]any{
		"level":   "full",
		"verdict": "fail",
		"commands": []any{map[string]any{
			"name": "all_tests", "seconds": 600.004, "timed_out": true,
			"tail": "=== RUN   TestBudget_RefusesTheSixthRetry",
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
		{"a run whose full gate ran past the timeout", set("outcome", "gate_failed", "gate", timedOutGate())},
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
		{"tasks done on a failing baseline, dropped and done", all(set("tasks", []any{
			taskEntry(1, "done"), taskEntry(2, "dropped"), taskEntry(3, "done")}),
			func(doc map[string]any) {
				set("verdict", "pass_baseline_failing")(doc["tasks"].([]any)[0].(map[string]any))
			})},
		{"a deviation with its ADR", set("deviations", []any{deviationEntry()})},
		{"open items counted by kind", all(set("outcome", "complete_with_open_items",
			"open_items", []any{untestedItem(), defectItem("minor"), defectItem("minor")}),
			withRun(at("open_items", set("opened", map[string]any{"untested": 1, "defect:minor": 2}))))},
		{"a reused full gate as speca answers it", set("gate", reusedGate())},
		{"a gate command with its log and tail", all(set("outcome", "gate_failed", "gate", failedGate()),
			func(doc map[string]any) {
				command := doc["gate"].(map[string]any)["commands"].([]any)[0].(map[string]any)
				command["log"] = "~/.local/state/agent-fox/speca/docrepo-348918aa290c4691/logs/20261112T165928Z-all_tests-250984260.log"
			})},
		{"a gate and its command carrying members speca may add", all(
			withGate(set("budget", map[string]any{"seconds": 120})),
			withCommand(set("timed_out", false)))},
		{"a defect of severity security", withItem(defectItem("security"), nil)},
		{"a defect of severity data-loss", withItem(defectItem("data-loss"), nil)},
		{"a defect of severity correctness", withItem(defectItem("correctness"), nil)},
		{"a defect of severity minor", withItem(defectItem("minor"), nil)},
		{"an awaits item naming the receiving package by id", withItem(untestedItem(), set("kind", "awaits", "awaits", "31"))},
		{"a deviation item with its ADR", withItem(untestedItem(),
			set("kind", "deviation", "adr", "docs/adr/31-cap-the-retries.md"))},
		{"an item whose title has sixty characters", withItem(untestedItem(), set("title", strings.Repeat("t", 60)))},
		{"an item with no evidence", withItem(untestedItem(), set("evidence", []any{}))},
		{"an item concerning a criterion, a path and a decision", withItem(untestedItem(),
			set("ids", []any{"REQ-2.3", "PATH-1", "D-3"}))},
		{"a run that left the review to its caller", set("review", "external")},
		{"a run that reviewed itself", set("review", "self")},
		{"a run complete with open items that left the review to its caller", all(set("outcome", "complete_with_open_items",
			"open_items", []any{untestedItem()}), set("review", "external"))},
		{"a parked run that left the review to its caller", all(parkedAt(2),
			set("tasks", []any{taskEntry(1, "done"), taskEntry(2, "in_progress")}), without("summary", "run"),
			set("review", "external"))},
		{"a dirty refusal that left the review to its caller", all(implRefusal("refused_dirty"), set("review", "external"))},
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
		{implCase{"a parked run without its package", all(parkedAt(2), without("package"))}, "package"},
		{implCase{"a parked run without tasks", all(parkedAt(2), without("tasks"))}, "tasks"},
		{implCase{"a failed push without open_items", all(
			set("outcome", "push_failed", "pushed", false, "reason", "remote rejected"), without("open_items"))}, "open_items"},
		{implCase{"a failed gate without run", all(set("outcome", "gate_failed", "gate", failedGate()),
			without("run"))}, "run"},
		{implCase{"a run complete with open items without summary", all(withItem(untestedItem(), nil),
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
		{implCase{"a task without number", withTask(without("number"))}, "number"},
		{implCase{"a task without outcome", withTask(without("outcome"))}, "outcome"},
		{implCase{"a task numbered zero", withTask(set("number", 0))}, "number"},
		{implCase{"a task parked as its outcome", withTask(set("outcome", "parked"))}, "outcome"},
		{implCase{"a done task without commit", withTask(without("commit"))}, "commit"},
		{implCase{"a done task without verdict", withTask(without("verdict"))}, "verdict"},
		{implCase{"a task of verdict green", withTask(set("verdict", "green"))}, "verdict"},
		{implCase{"a task with an empty commit", withTask(set("commit", ""))}, "commit"},
		{implCase{"a task with a title", withTask(set("title", "Bound the retries"))}, "title"},
		{implCase{"a deviation without key", withDeviation(without("key"))}, "key"},
		{implCase{"a deviation without reason", withDeviation(without("reason"))}, "reason"},
		{implCase{"a deviation without adr", withDeviation(without("adr"))}, "adr"},
		{implCase{"a deviation with an empty reason", withDeviation(set("reason", ""))}, "reason"},
		{implCase{"a deviation with an empty key", withDeviation(set("key", ""))}, "key"},
		{implCase{"a deviation with an empty adr", withDeviation(set("adr", ""))}, "adr"},
		{implCase{"a run without gate", withRun(without("gate"))}, "gate"},
		{implCase{"a run without open_items", withRun(without("open_items"))}, "open_items"},
		{implCase{"a run gate without full", withRun(at("gate", without("full")))}, "full"},
		{implCase{"a run gate without task", withRun(at("gate", without("task")))}, "task"},
		{implCase{"a run gate without baseline_full_seconds", withRun(at("gate", without("baseline_full_seconds")))}, "baseline_full_seconds"},
		{implCase{"a run gate without last_full_seconds", withRun(at("gate", without("last_full_seconds")))}, "last_full_seconds"},
		{implCase{"a run gate whose full has no runs", withRun(at("gate", at("full", without("runs"))))}, "runs"},
		{implCase{"a run gate whose full has no seconds", withRun(at("gate", at("full", without("seconds"))))}, "seconds"},
		{implCase{"a run gate whose task has no reused", withRun(at("gate", at("task", without("reused"))))}, "reused"},
		{implCase{"run open items without opened", withRun(at("open_items", without("opened")))}, "opened"},
		{implCase{"run open items without closed", withRun(at("open_items", without("closed")))}, "closed"},
		{implCase{"run open items without passed_on", withRun(at("open_items", without("passed_on")))}, "passed_on"},
		{implCase{"run open items without reclassified", withRun(at("open_items", without("reclassified")))}, "reclassified"},
		{implCase{"an opened count that is not a number", withRun(at("open_items",
			set("opened", map[string]any{"untested": "one"})))}, "untested"},
		{implCase{"a gate without verdict", withGate(without("verdict"))}, "verdict"},
		{implCase{"a gate without commands", withGate(without("commands"))}, "commands"},
		{implCase{"a gate of verdict green", withGate(set("verdict", "green"))}, "verdict"},
		{implCase{"a gate command without name", withCommand(without("name"))}, "name"},
		{implCase{"a gate command without exit_code", withCommand(without("exit_code"))}, "exit_code"},
		{implCase{"a gate command that did not time out without exit_code", withCommand(all(without("exit_code"),
			set("timed_out", false)))}, "exit_code"},
		{implCase{"a gate command without seconds", withCommand(without("seconds"))}, "seconds"},
		{implCase{"an item without kind", withItem(untestedItem(), without("kind"))}, "kind"},
		{implCase{"an item without title", withItem(untestedItem(), without("title"))}, "title"},
		{implCase{"an item without missing", withItem(untestedItem(), without("missing"))}, "missing"},
		{implCase{"an item without why", withItem(untestedItem(), without("why"))}, "why"},
		{implCase{"an item without ids", withItem(untestedItem(), without("ids"))}, "ids"},
		{implCase{"an item without evidence", withItem(untestedItem(), without("evidence"))}, "evidence"},
		{implCase{"an item without closes", withItem(untestedItem(), without("closes"))}, "closes"},
		{implCase{"an item of kind todo", withItem(untestedItem(), set("kind", "todo"))}, "kind"},
		{implCase{"an item with an empty title", withItem(untestedItem(), set("title", ""))}, "title"},
		{implCase{"an item whose title has sixty-one characters", withItem(untestedItem(),
			set("title", strings.Repeat("t", 61)))}, "title"},
		{implCase{"an item with no ids", withItem(untestedItem(), set("ids", []any{}))}, "ids"},
		{implCase{"an item whose ids is a string", withItem(untestedItem(), set("ids", "REQ-2.3"))}, "ids"},
		{implCase{"an item with an empty missing", withItem(untestedItem(), set("missing", ""))}, "missing"},
		{implCase{"an item with an empty why", withItem(untestedItem(), set("why", ""))}, "why"},
		{implCase{"an item with an empty closes", withItem(untestedItem(), set("closes", ""))}, "closes"},
		{implCase{"an item with an issue", withItem(untestedItem(), set("issue", 42))}, "issue"},
		{implCase{"a defect without severity", withItem(untestedItem(), set("kind", "defect"))}, "severity"},
		{implCase{"a defect of severity major", withItem(defectItem("major"), nil)}, "severity"},
		{implCase{"an untested item with a severity", withItem(untestedItem(), set("severity", "minor"))}, "severity"},
		{implCase{"an awaits item without awaits", withItem(untestedItem(), set("kind", "awaits"))}, "awaits"},
		{implCase{"an awaits item awaiting a number", withItem(untestedItem(), set("kind", "awaits", "awaits", 31))}, "awaits"},
		{implCase{"an awaits item awaiting a package directory name", withItem(untestedItem(),
			set("kind", "awaits", "awaits", "31_af_impl_rework"))}, "awaits"},
		{implCase{"an untested item awaiting a package", withItem(untestedItem(), set("awaits", "31"))}, "awaits"},
		{implCase{"a review by the caller under another name", set("review", "caller")}, "review"},
		{implCase{"an empty review", set("review", "")}, "review"},
		{implCase{"a review given as a boolean", set("review", true)}, "review"},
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

// reworkResult is the result of a rework that fixed its one finding with a
// test, gated and pushed the branch and left nothing open; every case starts
// from a fresh copy.
func reworkResult() map[string]any {
	fixed := reply("f1", "fixed", "the scheduler now stops at the fifth retry")
	fixed["commit"] = "fedcba9876543210fedcba9876543210fedcba98"
	fixed["test"] = "TestBudget_CapsTheRetries"
	return map[string]any{
		"skill":      "af-impl",
		"mode":       "rework",
		"outcome":    "reworked",
		"package":    pkg(implResult()),
		"branch":     "work/62",
		"head":       "0123456789abcdef0123456789abcdef01234567",
		"pushed":     true,
		"replies":    []any{fixed},
		"open_items": []any{},
	}
}

// withReply adds a reply after the first: the entry given, changed as given.
func withReply(entry map[string]any, change func(map[string]any)) func(map[string]any) {
	return func(doc map[string]any) {
		if change != nil {
			change(entry)
		}
		doc["replies"] = append(doc["replies"].([]any), entry)
	}
}

// atReply changes the first reply as given.
func atReply(change func(map[string]any)) func(map[string]any) {
	return func(doc map[string]any) { change(doc["replies"].([]any)[0].(map[string]any)) }
}

// withReplies sets replies to the entries given, in order.
func withReplies(entries ...map[string]any) func(map[string]any) {
	return func(doc map[string]any) {
		replies := make([]any, len(entries))
		for i, entry := range entries {
			replies[i] = entry
		}
		doc["replies"] = replies
	}
}

// fixedReply is the base's own reply: its one finding fixed with a test.
func fixedReply() map[string]any {
	return reworkResult()["replies"].([]any)[0].(map[string]any)
}

// changed returns the entry with the change applied.
func changed(entry map[string]any, change func(map[string]any)) map[string]any {
	change(entry)
	return entry
}

// failedReply is a finding the rework set out to fix and could not.
func failedReply() map[string]any {
	return reply("f2", "failed", "the retry count lives in a library the package cannot change")
}

// reworkRefusal is a rework that refused before it changed anything: a
// reason, and none of what a rework past its refusals carries.
func reworkRefusal(outcome string) func(map[string]any) {
	return all(set("outcome", outcome, "reason", "the rework cannot start here"),
		without("package", "replies", "open_items"))
}

// asNoMerge replaces the document with the no_merge base, so that a rework
// table can hold a case of the other mode.
func asNoMerge(doc map[string]any) {
	for key := range doc {
		delete(doc, key)
	}
	for key, value := range implResult() {
		doc[key] = value
	}
}

// validateRework validates the case's document, the rework base with the
// case's change, against the published schema.
func validateRework(t *testing.T, schema *jsonschema.Schema, compileErr error, c implCase) error {
	t.Helper()
	doc := reworkResult()
	if c.change != nil {
		c.change(doc)
	}
	return validateDocument(t, schema, compileErr, doc)
}

func TestImplResultSchema_AcceptsEveryResultAReworkWrites(t *testing.T) {
	schema, compileErr := jsonschema.NewCompiler().Compile("af-impl-result.v1.json")
	for _, c := range []implCase{
		{"a rework that fixed its finding with a test", nil},
		{"a second fix with a commit and no test", withReply(reply("f2", "fixed", "the field is renamed"),
			set("commit", "76543210fedcba9876543210fedcba9876543210"))},
		{"a second finding declined", withReply(reply("f2", "declined", "the name is the one the API uses"), nil)},
		{"a second finding not reproduced, with its commit and test", withReply(
			reply("f2", "not_reproduced", "the sixth retry is already refused"),
			set("commit", "76543210fedcba9876543210fedcba9876543210", "test", "TestBudget_RefusesTheSixthRetry"))},
		{"a declined reply that names a test", withReply(reply("f2", "declined", "the test already asserts the cap"),
			set("test", "TestBudget_CapsTheRetries"))},
		{"a rework with an untested item open", set("open_items", []any{untestedItem()})},
		{"nothing changed after a declined finding", all(set("outcome", "nothing_changed"),
			withReplies(reply("f1", "declined", "the name is the one the API uses")))},
		{"nothing changed after a finding not reproduced whose test stays local", all(
			set("outcome", "nothing_changed", "pushed", false),
			withReplies(changed(fixedReply(), set("action", "not_reproduced"))))},
		{"a failed rework with a failed finding beside the fixed one", all(set("outcome", "rework_failed", "pushed", false),
			withReply(failedReply(), nil))},
		{"a failed rework whose fixes did not pass the gate", set("outcome", "rework_failed", "pushed", false,
			"gate", failedGate())},
		{"a failed rework of one failed finding before any commit", all(set("outcome", "rework_failed"),
			withReplies(failedReply()))},
		{"a rework whose push failed", set("outcome", "push_failed", "pushed", false,
			"reason", "! [rejected] work/62 (stale info)")},
		{"refused_findings with a reason only", reworkRefusal("refused_findings")},
		{"refused_open_tasks with a reason only", reworkRefusal("refused_open_tasks")},
		{"refused_branch of a rework with a reason only", reworkRefusal("refused_branch")},
		{"refused_dependency of a rework with a reason only", reworkRefusal("refused_dependency")},
		{"refused_dirty of a rework with a reason only", reworkRefusal("refused_dirty")},
		{"refused_package of a rework with a reason only", reworkRefusal("refused_package")},
		{"refused_open_tasks naming its package", all(reworkRefusal("refused_open_tasks"),
			set("package", pkg(implResult())))},
		{"the no_merge base beside the rework", asNoMerge},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := validateRework(t, schema, compileErr, c); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

func TestImplResultSchema_RefusesAReworkDocumentThatBreaksARule(t *testing.T) {
	schema, compileErr := jsonschema.NewCompiler().Compile("af-impl-result.v1.json")
	notReproduced := func() map[string]any {
		entry := reply("f2", "not_reproduced", "the sixth retry is already refused")
		entry["commit"] = "76543210fedcba9876543210fedcba9876543210"
		entry["test"] = "TestBudget_RefusesTheSixthRetry"
		return entry
	}
	for _, c := range []struct {
		implCase
		member string
	}{
		{implCase{"without replies", without("replies")}, "replies"},
		{implCase{"no replies", set("replies", []any{})}, "replies"},
		{implCase{"replies given as an object", set("replies", map[string]any{"f1": "fixed"})}, "replies"},
		{implCase{"a reply without id", atReply(without("id"))}, "id"},
		{implCase{"a reply without action", atReply(without("action"))}, "action"},
		{implCase{"a reply without text", atReply(without("text"))}, "text"},
		{implCase{"a reply with an empty id", atReply(set("id", ""))}, "id"},
		{implCase{"a reply with an empty text", atReply(set("text", ""))}, "text"},
		{implCase{"a reply of action changed", atReply(set("action", "changed"))}, "action"},
		{implCase{"a reply of action done", atReply(set("action", "done"))}, "action"},
		{implCase{"a fixed reply without commit", atReply(without("commit"))}, "commit"},
		{implCase{"a reply with an empty commit", atReply(set("commit", ""))}, "commit"},
		{implCase{"a reply not reproduced without test", withReply(notReproduced(), without("test"))}, "test"},
		{implCase{"a reply not reproduced without commit", withReply(notReproduced(), without("commit"))}, "commit"},
		{implCase{"a reply with an empty test", atReply(set("test", ""))}, "test"},
		{implCase{"a reply naming its finding", atReply(set("finding", "f1"))}, "finding"},
		{implCase{"a rework ending complete", set("outcome", "complete")}, "outcome"},
		{implCase{"a rework ending parked", parkedAt(1)}, "outcome"},
		{implCase{"a rework ending as af-spec does", set("outcome", "written")}, "outcome"},
		{implCase{"a no_merge run ending reworked", all(asNoMerge, set("outcome", "reworked"))}, "outcome"},
		{implCase{"a no_merge run refusing its findings", all(asNoMerge,
			set("outcome", "refused_findings", "reason", "the findings file repeats f1"))}, "outcome"},
		{implCase{"a no_merge run refusing open tasks", all(asNoMerge,
			set("outcome", "refused_open_tasks", "reason", "task 2 is pending"))}, "outcome"},
		{implCase{"a rework in the mode repair", set("mode", "repair")}, "mode"},
		{implCase{"a rework without its package", without("package")}, "package"},
		{implCase{"a rework without open_items", without("open_items")}, "open_items"},
		{implCase{"a findings refusal without a reason", all(reworkRefusal("refused_findings"), without("reason"))}, "reason"},
		{implCase{"an open tasks refusal with an empty reason", all(reworkRefusal("refused_open_tasks"),
			set("reason", ""))}, "reason"},
		{implCase{"a rework whose push failed without a reason", set("outcome", "push_failed", "pushed", false)}, "reason"},
		{implCase{"a rework whose push failed and that pushed", set("outcome", "push_failed",
			"reason", "! [rejected] work/62 (stale info)")}, "pushed"},
		{implCase{"a reworked branch not pushed", set("pushed", false)}, "pushed"},
		{implCase{"a reworked branch whose one finding was declined", atReply(set("action", "declined"))}, "replies"},
		{implCase{"a reworked branch with a failed finding", withReply(failedReply(), nil)}, "replies"},
		{implCase{"nothing changed with a fixed finding", set("outcome", "nothing_changed")}, "replies"},
		{implCase{"nothing changed with a failed finding", all(set("outcome", "nothing_changed"),
			withReplies(failedReply()))}, "replies"},
		{implCase{"a failed rework with its fix and no gate", set("outcome", "rework_failed", "pushed", false)}, "gate"},
		{implCase{"a failed rework with its fix and a passing gate", set("outcome", "rework_failed", "pushed", false,
			"gate", passingGate())}, "gate"},
		{implCase{"a rework carrying tasks", set("tasks", []any{taskEntry(1, "done")})}, "tasks"},
		{implCase{"a rework carrying deviations", set("deviations", []any{})}, "deviations"},
		{implCase{"a rework carrying a summary", set("summary", "## Findings\n")}, "summary"},
		{implCase{"a rework carrying a run", set("run", implRun())}, "run"},
		{implCase{"a rework carrying parked", set("parked", map[string]any{"task": 1, "output": "--- FAIL"})}, "parked"},
		{implCase{"a no_merge run carrying replies", all(asNoMerge, withReplies(fixedReply()))}, "replies"},
		{implCase{"a rework saying it reviewed itself", set("review", "self")}, "review"},
		{implCase{"a dirty refusal of a rework saying it reviewed itself", all(reworkRefusal("refused_dirty"),
			set("review", "self"))}, "review"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := validateRework(t, schema, compileErr, c.implCase)
			if err == nil {
				t.Fatal("accepted")
			}
			if !namesWithin(err, c.member) {
				t.Errorf("the error does not name %s: %v", c.member, err)
			}
		})
	}
}

// reviewResult is the result of a review that found nothing binding in a
// pushed branch; every case starts from a fresh copy.
func reviewResult() map[string]any {
	return map[string]any{
		"skill":          "af-impl",
		"mode":           "review",
		"outcome":        "clean",
		"package":        pkg(implResult()),
		"branch":         "specrun/62_retry_budget",
		"head":           "0123456789abcdef0123456789abcdef01234567",
		"pushed":         true,
		"base":           "main",
		"findings":       map[string]any{"binding": 0, "other": 0},
		"discrimination": map[string]any{"read": 12, "of": 12},
	}
}

// asFindings makes the review end with two binding findings.
func asFindings(doc map[string]any) {
	doc["outcome"] = "findings"
	doc["findings"] = map[string]any{"binding": 2, "other": 0}
}

// reviewRefusal is a review that refused before it read anything: a reason,
// and none of what a review past its refusals carries.
func reviewRefusal(outcome string) func(map[string]any) {
	return all(set("outcome", outcome, "reason", "the package has task 3 in_progress"),
		without("package", "base", "findings", "discrimination"))
}

// asRework replaces the document with the rework base, so that a review
// table can hold a case of the other mode.
func asRework(doc map[string]any) {
	for key := range doc {
		delete(doc, key)
	}
	for key, value := range reworkResult() {
		doc[key] = value
	}
}

// validateReview validates the case's document, the review base with the
// case's change, against the published schema.
func validateReview(t *testing.T, schema *jsonschema.Schema, compileErr error, c implCase) error {
	t.Helper()
	doc := reviewResult()
	if c.change != nil {
		c.change(doc)
	}
	return validateDocument(t, schema, compileErr, doc)
}

func TestImplResultSchema_AcceptsEveryResultAReviewWrites(t *testing.T) {
	schema, compileErr := jsonschema.NewCompiler().Compile("af-impl-result.v1.json")
	cases := []implCase{
		{"a clean review", nil},
		{"a clean review with findings that bind nothing", set("findings", map[string]any{"binding": 0, "other": 3})},
		{"a review with one binding finding", set("outcome", "findings", "findings", map[string]any{"binding": 1, "other": 0})},
		{"a review with binding and other findings", set("outcome", "findings", "findings", map[string]any{"binding": 7, "other": 2})},
		{"a review that read twenty of forty-one criteria", set("discrimination", map[string]any{"read": 20, "of": 41})},
		{"a review of a package with no criterion to read", set("discrimination", map[string]any{"read": 0, "of": 0})},
	}
	for _, outcome := range []string{"refused_open_tasks", "refused_branch", "refused_dirty", "refused_package"} {
		cases = append(cases,
			implCase{outcome + " with a reason only", reviewRefusal(outcome)},
			implCase{outcome + " naming its package", all(reviewRefusal(outcome), set("package", pkg(implResult())))})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := validateReview(t, schema, compileErr, c); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

func TestImplResultSchema_RefusesAReviewDocumentThatBreaksARule(t *testing.T) {
	schema, compileErr := jsonschema.NewCompiler().Compile("af-impl-result.v1.json")
	type refused struct {
		implCase
		member string
	}
	var cases []refused
	for _, outcome := range []string{"complete", "complete_with_open_items", "parked", "gate_failed", "push_failed",
		"reworked", "nothing_changed", "rework_failed", "refused_findings", "refused_dependency"} {
		cases = append(cases, refused{implCase{"a review ending " + outcome, set("outcome", outcome, "reason", "r")}, "outcome"})
	}
	cases = append(cases,
		refused{implCase{"a clean review with a binding finding", set("findings", map[string]any{"binding": 1, "other": 0})}, "binding"},
		refused{implCase{"a findings review with no binding finding", all(asFindings,
			set("findings", map[string]any{"binding": 0, "other": 2}))}, "binding"},
		refused{implCase{"a review whose discrimination read is a string", set("discrimination", map[string]any{"read": "12", "of": 12})}, "read"},
		refused{implCase{"a review whose findings name a severity", set("findings", map[string]any{"binding": 0, "other": 0, "critical": 1})}, "critical"},
	)
	for _, base := range []struct {
		name   string
		change func(map[string]any)
	}{{"a clean review", nil}, {"a findings review", asFindings}} {
		at := func(change func(map[string]any)) func(map[string]any) {
			if base.change == nil {
				return change
			}
			return all(base.change, change)
		}
		for _, member := range []string{"package", "base", "findings", "discrimination"} {
			cases = append(cases, refused{implCase{base.name + " without " + member, at(without(member))}, member})
		}
		for _, count := range []struct{ object, member string }{
			{"findings", "binding"}, {"findings", "other"}, {"discrimination", "read"}, {"discrimination", "of"},
		} {
			cases = append(cases, refused{implCase{base.name + " without " + count.object + "." + count.member,
				at(func(doc map[string]any) { delete(doc[count.object].(map[string]any), count.member) })}, count.member})
		}
	}
	for _, count := range []struct {
		object, member string
		base           func(map[string]any)
	}{
		{"findings", "binding", nil}, {"findings", "other", nil}, {"discrimination", "read", nil}, {"discrimination", "of", nil},
	} {
		for _, value := range []any{-1, 0.5} {
			change := func(doc map[string]any) { doc[count.object].(map[string]any)[count.member] = value }
			cases = append(cases, refused{implCase{fmt.Sprintf("a review whose %s.%s is %v", count.object, count.member, value), change}, count.member})
		}
	}
	cases = append(cases, refused{implCase{"a findings review whose binding count is 1.5", all(asFindings,
		func(doc map[string]any) { doc["findings"].(map[string]any)["binding"] = 1.5 })}, "binding"})
	foreign := []struct {
		member string
		value  func() any
	}{
		{"tasks", func() any { return []any{taskEntry(1, "done")} }},
		{"deviations", func() any { return []any{} }},
		{"replies", func() any { return []any{} }},
		{"summary", func() any { return "x" }},
		{"run", func() any { return implRun() }},
		{"parked", func() any { return 3 }},
		{"open_items", func() any { return []any{} }},
		{"gate", func() any { return passingGate() }},
	}
	refusal := func(doc map[string]any) {
		reviewRefusal("refused_dirty")(doc)
		doc["reason"] = "the working tree is not clean"
		doc["package"] = pkg(implResult())
	}
	for _, base := range []struct {
		name   string
		change func(map[string]any)
	}{{"a clean review", nil}, {"a findings review", asFindings}, {"a dirty refusal of a review", refusal}} {
		for _, f := range foreign {
			change := func(doc map[string]any) {
				if base.change != nil {
					base.change(doc)
				}
				doc[f.member] = f.value()
			}
			cases = append(cases, refused{implCase{base.name + " carrying " + f.member, change}, f.member})
		}
	}
	cases = append(cases,
		refused{implCase{"a clean review saying who reviewed", set("review", "external")}, "review"},
		refused{implCase{"a findings review saying who reviewed", all(asFindings, set("review", "external"))}, "review"},
		refused{implCase{"a dirty refusal of a review saying who reviewed", all(refusal, set("review", "external"))}, "review"},
	)
	cases = append(cases,
		refused{implCase{"a dirty refusal of a review with a negative binding count", all(refusal,
			set("findings", map[string]any{"binding": -1, "other": 0}))}, "binding"},
		refused{implCase{"a dirty refusal of a review with a fractional read count", all(refusal,
			set("discrimination", map[string]any{"read": 0.5, "of": 1}))}, "read"},
	)
	for _, other := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"a complete no_merge run", asNoMerge},
		{"a dirty refusal of a no_merge run", all(asNoMerge, implRefusal("refused_dirty"))},
		{"a reworked branch", asRework},
		{"a findings refusal of a rework", all(asRework, reworkRefusal("refused_findings"))},
	} {
		for _, member := range []struct {
			name  string
			value func() any
		}{
			{"base", func() any { return "main" }},
			{"findings", func() any { return map[string]any{"binding": 0, "other": 0} }},
			{"discrimination", func() any { return map[string]any{"read": 1, "of": 1} }},
		} {
			cases = append(cases, refused{implCase{other.name + " carrying " + member.name,
				all(other.change, func(doc map[string]any) { doc[member.name] = member.value() })}, member.name})
		}
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := validateReview(t, schema, compileErr, c.implCase)
			if err == nil {
				t.Fatal("accepted")
			}
			if !namesWithin(err, c.member) {
				t.Errorf("the error does not name %s: %v", c.member, err)
			}
		})
	}
}
