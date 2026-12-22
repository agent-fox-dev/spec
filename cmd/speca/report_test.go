package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
)

func TestReport_CarriesThePackagesIdentity(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	rich := pkgDir(root, "09_agent_mode")
	activate(t, rich)
	editFile(t, filepath.Join(rich, "prd.md"), `schema_version: 3`, "schema_version: 3\nsupersedes: [\"07\"]\nprofile: \"full\"")
	addPackage(t, root, "08_plain", "08", "plain")

	env, code, _ := run(t, "--dir", root, "09")
	r := result(t, env)
	if code != cli.ExitOK || env.Error != nil {
		t.Fatalf("code %d: %+v", code, env.Error)
	}
	if r.SpecDir != filepath.Join(".specs", "09_agent_mode") || r.SpecID != "09" || r.SpecName != "agent_mode" ||
		r.Title != "Agent mode for the spec CLI" || r.Status != "active" ||
		r.CreatedAt != "2026-09-08T09:00:00Z" || r.UpdatedAt == "" {
		t.Errorf("identity = %+v", r)
	}
	if len(r.IntentHash) != 64 || !slices.Equal(r.Supersedes, []string{"07"}) || r.Profile != "full" {
		t.Errorf("intent_hash %q supersedes %v profile %q", r.IntentHash, r.Supersedes, r.Profile)
	}

	_, raw := rawRun(t, "--dir", root, "08")
	for _, absent := range []string{"intent_hash", "supersedes", "profile"} {
		if _, ok := raw[absent]; ok {
			t.Errorf("a package with no %s writes it: %s", absent, raw[absent])
		}
	}
	for _, present := range []string{"spec_dir", "spec_id", "spec_name", "title", "status", "created_at", "updated_at", "valid"} {
		if _, ok := raw[present]; !ok {
			t.Errorf("the report lacks %s", present)
		}
	}
}

// valid is always written, failing_rules only when it is false, and a package
// that does not validate raises no warning: the answer is in valid.
func TestReport_SaysWhetherThePackageValidates(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	_, raw := rawRun(t, "--dir", root, "09")
	if string(raw["valid"]) != "true" {
		t.Errorf("valid = %s; want true", raw["valid"])
	}
	if _, ok := raw["failing_rules"]; ok {
		t.Errorf("a valid package writes failing_rules: %s", raw["failing_rules"])
	}

	breakValidity(t, pkgDir(root, "09_agent_mode"))
	env, raw := rawRun(t, "--dir", root, "09")
	if env.ExitCode != cli.ExitOK || string(raw["valid"]) != "false" {
		t.Fatalf("exit %d, valid = %s; want 0 and false", env.ExitCode, raw["valid"])
	}
	if got := result(t, env).FailingRules; !slices.Equal(got, []string{"C4", "C5"}) {
		t.Errorf("failing_rules = %v; want C4 C5", got)
	}
	if len(env.Warnings) != 0 {
		t.Errorf("a package that does not validate raises %v; want no warning", warningCodes(env))
	}

	// A schema error is a rule too: tasks.json with a member the schema does not allow.
	editJSON(t, filepath.Join(pkgDir(root, "01_test_feature"), "tasks.json"), func(m map[string]any) { m["bogus"] = 1 })
	env, _, _ = run(t, "--dir", root, "01")
	if r := result(t, env); r.Valid == nil || *r.Valid || !slices.Contains(r.FailingRules, "unknown_field") || len(env.Warnings) != 0 {
		t.Errorf("an unknown member of tasks.json: valid %v rules %v warnings %v", r.Valid, r.FailingRules, warningCodes(env))
	}
}

// intent_drift is written, as true, only for an active package whose ## Intent
// section no longer hashes to its intent_hash, or is gone; an empty hash is a
// hash that is set and wrong.
func TestReport_IntentDrift(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	activePackage(t, root, "11_matching", "11", "matching")
	driftIntent(t, activePackage(t, root, "12_edited", "12", "edited"))
	removeIntent(t, activePackage(t, root, "13_nosection", "13", "nosection"))
	draft := addPackage(t, root, "14_draft", "14", "draft")
	editFile(t, filepath.Join(draft, "prd.md"), "intent_hash: null", `intent_hash: "0000"`)
	setStatus(t, addPackage(t, root, "15_nohash", "15", "nohash"), "active")
	emptyHash := activePackage(t, root, "16_emptyhash", "16", "emptyhash")
	editFile(t, filepath.Join(emptyHash, "prd.md"), `intent_hash: "`+intentHashOf(t, emptyHash)+`"`, `intent_hash: ""`)

	for ref, want := range map[string]bool{"11": false, "12": true, "13": true, "14": false, "15": false, "16": true} {
		_, raw := rawRun(t, "--dir", root, ref)
		switch got := raw["intent_drift"]; {
		case want && string(got) != "true":
			t.Errorf("package %s: intent_drift = %s; want true", ref, got)
		case !want && got != nil:
			t.Errorf("package %s: intent_drift = %s; want it absent", ref, got)
		}
	}
}

// contract_drift is written for a package that has a contract hash, true
// exactly when a contract file no longer hashes to it; evidence_required is
// written, as true, for an active package that has one. An extension key is
// not part of the contract.
func TestReport_ContractDrift(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	addPackage(t, root, "11_draft", "11", "draft")
	activePackage(t, root, "12_nohash", "12", "nohash")
	contractPackage(t, root, "13_matching", "13", "matching")
	editCriterionAction(t, contractPackage(t, root, "14_requirements", "14", "requirements"))
	editTaskStep(t, contractPackage(t, root, "15_tasks", "15", "tasks"))
	extended := contractPackage(t, root, "16_extended", "16", "extended")
	editJSON(t, filepath.Join(extended, afspec.RequirementsFileName), func(m map[string]any) { m["x-team"] = "search" })
	unknown := contractPackage(t, root, "17_unknown", "17", "unknown")
	editJSON(t, filepath.Join(unknown, afspec.TasksFileName), func(m map[string]any) { m["owner"] = "someone" })

	for ref, want := range map[string]struct{ drift, required string }{
		"11": {"", ""}, "12": {"", ""}, "13": {"false", "true"}, "14": {"true", "true"}, "15": {"true", "true"}, "16": {"false", "true"}, "17": {"true", "true"},
	} {
		_, raw := rawRun(t, "--dir", root, ref)
		if got := string(raw["contract_drift"]); got != want.drift {
			t.Errorf("package %s: contract_drift = %q; want %q", ref, got, want.drift)
		}
		if got := string(raw["evidence_required"]); got != want.required {
			t.Errorf("package %s: evidence_required = %q; want %q", ref, got, want.required)
		}
	}
}

// A package whose contract changed after activation still answers every form
// that reads it or runs its commands: only the writes of its tasks and its
// sealing are refused.
func TestReport_EveryReadingFormAnswersOnAChangedContract(t *testing.T) {
	root := newRepo(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := addPackage(t, root, "03_a", "03", "a")
	setCommandsOf(t, dir, "true", "true")
	activateWithContract(t, dir)
	editCriterionAction(t, dir)
	gitInit(t, root)
	for _, flags := range [][]string{nil, {"--validate"}, {"--gate", "task"}, {"--gate-report"}, {"--render"}, {"--verify-evidence"}} {
		env, code, _ := run(t, append([]string{"--dir", root, "03_a"}, flags...)...)
		if code != cli.ExitOK || env.Error != nil {
			t.Errorf("%v: code %d, error %+v; want an answer", flags, code, env.Error)
		}
	}
}

// Each task that holds evidence is reported with it, entry by entry and test
// by test, a run absent until it was recorded; a task that holds none has no
// evidence key.
func TestReport_ShowsEachTasksEvidence(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	setTasks(t, dir, planTask(1, "in_progress", nil), planTask(2, "pending", nil))
	evidence := []any{
		map[string]any{"covers": "REQ-1.1", "tests": []any{
			map[string]any{"test": "./p:TestFailedOnly", "failed": map[string]any{"at": "2026-11-13T10:00:00Z", "tree": "aaa"}},
			map[string]any{"test": "./p:TestBoth", "failed": map[string]any{"at": "2026-11-13T10:00:00Z", "tree": "aaa"},
				"passed": map[string]any{"at": "2026-11-13T11:00:00Z", "tree": "bbb"}},
		}},
		map[string]any{"covers": "REQ-1.2", "no_red": "the behaviour already existed", "tests": []any{
			map[string]any{"test": "./p:TestExempt"},
		}},
	}
	editJSON(t, filepath.Join(dir, afspec.ProgressFileName), func(m map[string]any) {
		m["tasks"].([]any)[0].(map[string]any)["evidence"] = evidence
	})

	env, raw := rawRun(t, "--dir", root, "09")
	want := []envelope.TaskEvidence{
		{Covers: "REQ-1.1", Tests: []envelope.EvidenceTest{
			{Test: "./p:TestFailedOnly", Failed: &envelope.EvidenceRun{At: "2026-11-13T10:00:00Z", Tree: "aaa"}},
			{Test: "./p:TestBoth", Failed: &envelope.EvidenceRun{At: "2026-11-13T10:00:00Z", Tree: "aaa"},
				Passed: &envelope.EvidenceRun{At: "2026-11-13T11:00:00Z", Tree: "bbb"}},
		}},
		{Covers: "REQ-1.2", NoRed: "the behaviour already existed", Tests: []envelope.EvidenceTest{{Test: "./p:TestExempt"}}},
	}
	if got := result(t, env).Tasks[0].Evidence; !reflect.DeepEqual(got, want) {
		t.Errorf("task 1 evidence %+v; want %+v", got, want)
	}
	var tasks []map[string]json.RawMessage
	if err := json.Unmarshal(raw["tasks"], &tasks); err != nil {
		t.Fatal(err)
	}
	if _, ok := tasks[1]["evidence"]; ok {
		t.Errorf("task 2 has an evidence key: %s", tasks[1]["evidence"])
	}
	var first []map[string]json.RawMessage
	if err := json.Unmarshal(tasks[0]["evidence"], &first); err != nil {
		t.Fatal(err)
	}
	if _, ok := first[0]["no_red"]; ok {
		t.Errorf("an entry without an exemption has a no_red key: %s", tasks[0]["evidence"])
	}
}

// The report lists every task with its readiness, the derived integration
// task last, counts them by state, and names the task to work on: one in
// progress before a ready one.
func TestReport_ListsAndCountsTheTasks(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	setTasks(t, pkgDir(root, "09_agent_mode"),
		planTask(1, "done", nil),
		planTask(2, "in_progress", []int{1}),
		planTask(3, "pending", []int{1}), // its dependency is done: ready
		planTask(4, "pending", []int{2}), // its dependency is under way: blocked
		planTask(5, "dropped", []int{1}),
		// The integration task, 6, is pending and blocked while 2 is under way.
	)
	setTasks(t, addPackage(t, root, "11_empty", "11", "empty"))
	setTasks(t, addPackage(t, root, "12_finished", "12", "finished"), planTask(1, "done", nil), planTask(2, "done", []int{1}), planTask(3, "dropped", []int{2}), integrationTask("done"))

	env, code, _ := run(t, "--dir", root, "09")
	r := result(t, env)
	if code != cli.ExitOK {
		t.Fatalf("code %d: %+v", code, env.Error)
	}
	var taskIDs []int
	var ready []bool
	var kinds []string
	for _, task := range r.Tasks {
		taskIDs = append(taskIDs, task.ID)
		ready = append(ready, task.Ready)
		kinds = append(kinds, task.Kind)
	}
	if !slices.Equal(taskIDs, []int{1, 2, 3, 4, 5, 6}) || !slices.Equal(ready, []bool{false, false, true, false, false, false}) {
		t.Errorf("tasks %v ready %v", taskIDs, ready)
	}
	if !slices.Equal(kinds, []string{"implement", "implement", "implement", "implement", "implement", "integration"}) ||
		r.Tasks[5].Title != "Verify every execution path end to end" || !slices.Equal(r.Tasks[5].DependsOn, []int{1, 2, 3, 4, 5}) {
		t.Errorf("kinds %v, the last task %+v; want the integration task last, depending on every other", kinds, r.Tasks[5])
	}
	if want := (envelope.TaskCounts{Pending: 3, InProgress: 1, Done: 1, Dropped: 1, Total: 6}); r.TaskCounts == nil || *r.TaskCounts != want {
		t.Errorf("task_counts = %+v; want %+v", r.TaskCounts, want)
	}
	if r.NextTask == nil || r.NextTask.ID != 2 || r.NextTask.State != "in_progress" {
		t.Errorf("next_task = %+v; want the task in progress", r.NextTask)
	}

	_, raw := rawRun(t, "--dir", root, "11")
	if string(raw["tasks"]) != "[]" {
		t.Errorf("a plan without tasks writes tasks = %s; want []", raw["tasks"])
	}
	var counts envelope.TaskCounts
	if err := json.Unmarshal(raw["task_counts"], &counts); err != nil || counts != (envelope.TaskCounts{}) {
		t.Errorf("task_counts = %s", raw["task_counts"])
	}
	if _, ok := raw["next_task"]; ok {
		t.Errorf("a plan without tasks writes next_task: %s", raw["next_task"])
	}

	env, _, _ = run(t, "--dir", root, "12")
	if result(t, env).NextTask != nil || result(t, env).TaskCounts.Done != 3 {
		t.Errorf("a finished plan: next_task %+v counts %+v", result(t, env).NextTask, result(t, env).TaskCounts)
	}
}

// A task that waits for nothing is told from one that waits for the task
// before it: the first is written with an empty depends_on, the second with
// none.
func TestReport_TellsNoDependenciesFromThePreviousTask(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	setTasks(t, pkgDir(root, "09_agent_mode"),
		planTask(1, "pending", nil),
		planTask(2, "pending", []int{}),
		planTask(3, "pending", nil),
	)
	_, raw := rawRun(t, "--dir", root, "09")
	var tasks []map[string]json.RawMessage
	if err := json.Unmarshal(raw["tasks"], &tasks); err != nil || len(tasks) < 3 {
		t.Fatalf("tasks = %s (%v)", raw["tasks"], err)
	}
	if got := string(tasks[1]["depends_on"]); got != "[]" {
		t.Errorf("a task that waits for nothing writes depends_on = %q; want []", got)
	}
	if got, ok := tasks[2]["depends_on"]; ok {
		t.Errorf("a task that waits for the one before it writes depends_on = %s; want none", got)
	}
	if string(tasks[1]["ready"]) != "true" || tasks[2]["ready"] != nil {
		t.Errorf("ready = %s and %s; want the second task ready and the third not", tasks[1]["ready"], tasks[2]["ready"])
	}
}

// For any plan, the counts add up to the tasks listed: the tasks of
// tasks.json and, when there is one, their integration task.
func TestReport_TaskCountsAddUp(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	rng := rand.New(rand.NewPCG(10, 30))
	for range 80 {
		n := rng.IntN(9)
		var tasks []map[string]any
		for id := 1; id <= n; id++ {
			var deps []int
			if rng.IntN(2) == 0 {
				for range rng.IntN(3) {
					deps = append(deps, 1+rng.IntN(n+1))
				}
				if deps == nil {
					deps = []int{}
				}
			}
			tasks = append(tasks, planTask(id, wantTaskStates[rng.IntN(len(wantTaskStates))], deps))
		}
		tasks = append(tasks, integrationTask(wantTaskStates[rng.IntN(len(wantTaskStates))]))
		setTasks(t, dir, tasks...)
		listed := n
		if n > 0 {
			listed++
		}

		env, code, _ := run(t, "--dir", root, "09")
		r := result(t, env)
		if code != cli.ExitOK || r.TaskCounts == nil {
			t.Fatalf("code %d: %+v", code, env.Error)
		}
		c := r.TaskCounts
		if c.Total != len(r.Tasks) || c.Total != listed || c.Total != c.Pending+c.InProgress+c.Done+c.Dropped {
			t.Fatalf("%d tasks: counts %+v, %d listed", n, *c, len(r.Tasks))
		}
	}
}

// allowed_status lists the moves the lifecycle allows from the package's status,
// in the order of the lifecycle, and is written as [] for a terminal one.
func TestReport_AllowedStatus(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	for i, tc := range []struct {
		status string
		want   []string
	}{
		{"draft", []string{"active", "archived"}},
		{"active", []string{"sealed"}},
		{"sealed", []string{"superseded", "archived"}},
		{"superseded", []string{"archived"}},
		{"archived", []string{}},
	} {
		t.Run(tc.status, func(t *testing.T) {
			id := fmt.Sprintf("%02d", 20+i)
			packageWith(t, root, id+"_"+tc.status, id, tc.status, tc.status)
			env, raw := rawRun(t, "--dir", root, id)
			if got := result(t, env).AllowedStatus; !slices.Equal(got, tc.want) {
				t.Errorf("allowed_status = %v; want %v", got, tc.want)
			}
			if len(tc.want) == 0 && string(raw["allowed_status"]) != "[]" {
				t.Errorf("a terminal status writes allowed_status = %s; want []", raw["allowed_status"])
			}
		})
	}
}

// depends_on is the package's own dependencies, each once; dependents are the
// other packages of the spec root that name it, sorted and each once. A
// dependency on a package that is not there stops neither.
func TestReport_DependsOnAndDependents(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, p := range []struct{ id, name string }{{"01", "a"}, {"02", "b"}, {"03", "c"}, {"04", "d"}, {"05", "e"}, {"06", "f"}} {
		addPackage(t, root, p.id+"_"+p.name, p.id, p.name)
	}
	setDependencies(t, pkgDir(root, "03_c"), "01", "01", "02")
	setDependencies(t, pkgDir(root, "04_d"), "03")
	setDependencies(t, pkgDir(root, "05_e"), "03", "03")
	setDependencies(t, pkgDir(root, "06_f"), "99", "05") // 99 is not in the root

	decode := func(raw json.RawMessage) []string {
		t.Helper()
		var out []string
		if raw == nil || json.Unmarshal(raw, &out) != nil {
			t.Fatalf("%s is not a list", raw)
		}
		return out
	}
	for ref, want := range map[string]struct{ dependsOn, dependents []string }{
		"01": {nil, []string{"03"}},
		"03": {[]string{"01", "02"}, []string{"04", "05"}},
		"05": {[]string{"03"}, []string{"06"}},
		"06": {[]string{"99", "05"}, nil},
	} {
		env, raw := rawRun(t, "--dir", root, ref)
		if got := decode(raw["depends_on"]); !slices.Equal(got, want.dependsOn) {
			t.Errorf("%s: depends_on %v; want %v", ref, got, want.dependsOn)
		}
		if got := decode(raw["dependents"]); !slices.Equal(got, want.dependents) {
			t.Errorf("%s: dependents %v; want %v", ref, got, want.dependents)
		}
		if len(env.Warnings) != 0 {
			t.Errorf("%s: warnings %v; a dangling dependency is the verdict's to report", ref, warningCodes(env))
		}
	}
}

// A spec root that cannot be read costs the report its dependents and nothing
// else, with a low warning that names it.
func TestReport_WithAnUnreadableSpecRoot(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	pkg := pkgDir(root, "09_agent_mode")
	file := filepath.Join(t.TempDir(), "not-a-directory")
	writeFile(t, file, "")
	missing := filepath.Join(t.TempDir(), "missing")

	for name, specsDir := range map[string]string{"missing": missing, "a file": file} {
		env, raw := rawRun(t, "--specs-dir", specsDir, pkg)
		if env.ExitCode != cli.ExitOK || !env.OK {
			t.Fatalf("%s: exit %d: %+v", name, env.ExitCode, env.Error)
		}
		if _, ok := raw["dependents"]; ok {
			t.Errorf("%s: dependents is written: %s", name, raw["dependents"])
		}
		if len(env.Warnings) != 1 {
			t.Fatalf("%s: warnings = %+v", name, env.Warnings)
		}
		w := env.Warnings[0]
		if w.Code != cli.WarnSpecsDirUnreadable || w.Severity != "low" || w.Stage != "preflight" || !strings.Contains(w.Message, specsDir) {
			t.Errorf("%s: warning = %+v", name, w)
		}
		r := result(t, env)
		if r.SpecID != "09" || r.Valid == nil || !*r.Valid || len(r.Tasks) != 3 || r.NextTask == nil || len(r.DependsOn) != 1 || len(r.AllowedStatus) == 0 {
			t.Errorf("%s: the rest of the report is missing: %+v", name, r)
		}
	}
}

// The report suggests the status call first, where there is one, then the
// claim of a ready next task on a package that can take a write and has nothing
// in progress, then the render of the next task.
func TestReport_SuggestsTheStatusCallTheClaimAndTheRender(t *testing.T) {
	t.Parallel()
	const dir = ".specs/09_agent_mode"
	activateIt := envelope.Next{Tool: "speca", Input: dir, Flags: []string{"--status", "active"}}
	render := func(id int) envelope.Next {
		return envelope.Next{Tool: "specr", Input: dir, Flags: []string{"--task", fmt.Sprint(id)}}
	}
	for name, tc := range map[string]struct {
		setup func(t *testing.T, dir string)
		want  []envelope.Next
	}{
		"a draft that validates, with a ready task": {func(*testing.T, string) {}, []envelope.Next{activateIt, claim(dir, 1), render(1)}},
		"a draft with no intent":                    {removeIntent, []envelope.Next{claim(dir, 1), render(1)}},
		"a draft that does not validate":            {breakValidity, []envelope.Next{claim(dir, 1), render(1)}},
		"a draft that holds a key":                  {withFrontmatterKey, []envelope.Next{claim(dir, 1), render(1)}},
		// The plan validates, so the draft is told to activate; the task in
		// progress is rendered, not claimed.
		"a task in progress": {func(t *testing.T, dir string) {
			setTasks(t, dir, planTask(1, "in_progress", nil), planTask(2, "pending", []int{}))
		}, []envelope.Next{activateIt, render(1)}},
		"a sealed package": {func(t *testing.T, dir string) { setStatus(t, dir, "sealed") }, []envelope.Next{render(1)}},
		"an active package whose intent drifted": {func(t *testing.T, dir string) {
			activate(t, dir)
			driftIntent(t, dir)
		}, []envelope.Next{render(1)}},
		"an active package with no task open": {func(t *testing.T, dir string) {
			activate(t, dir)
			setTasks(t, dir, planTask(1, "done", nil), planTask(2, "dropped", []int{}), integrationTask("done"))
		}, []envelope.Next{{Tool: "speca", Input: dir, Flags: []string{"--status", "sealed"}}}},
		"an active package with only the integration task open": {func(t *testing.T, dir string) {
			activate(t, dir)
			setTasks(t, dir, planTask(1, "done", nil), planTask(2, "dropped", []int{}))
		}, []envelope.Next{claim(dir, 3), render(3)}},
		"an active package with a task open": {func(t *testing.T, dir string) {
			activate(t, dir)
			setTasks(t, dir, planTask(1, "done", nil), planTask(2, "pending", nil))
		}, []envelope.Next{claim(dir, 2), render(2)}},
	} {
		t.Run(name, func(t *testing.T) {
			root := newRepo(t)
			tc.setup(t, pkgDir(root, "09_agent_mode"))
			env, _, _ := run(t, "--dir", root, "09")
			if len(env.Next) != len(tc.want) {
				t.Fatalf("next = %+v; want %+v", env.Next, tc.want)
			}
			for i, n := range env.Next {
				if !sameCall(n, tc.want[i]) || n.Why == "" {
					t.Errorf("next[%d] = %+v; want %+v, with a reason", i, n, tc.want[i])
				}
			}
			if c := slices.IndexFunc(env.Next, func(n envelope.Next) bool { return n.Tool == "speca" && slices.Contains(n.Flags, "--task") }); c >= 0 &&
				!strings.Contains(env.Next[c].Why, "task "+env.Next[c].Flags[1]) {
				t.Errorf("the claim's reason %q does not name its task", env.Next[c].Why)
			}
		})
	}
}

// The list suggests no status call, whatever the packages it lists.
func TestReport_TheListSuggestsNoStatusCall(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	activePackage(t, root, "03_done", "03", "done", planTask(1, "done", nil))
	env, _, _ := run(t, "--dir", root, "--list")
	if got := statusCalls(env.Next); len(got) != 0 {
		t.Errorf("the list suggests %+v", got)
	}
}

// For any package, a status call the report suggests is a call that goes
// through. Packages are made in every status, and in the states that make the
// checks refuse: no intent, an invalid package, tasks open, a drifted intent,
// keys the schema does not allow. Each is the one package of its own
// repository, under the name the example validates under.
func TestReport_ASuggestedStatusCallIsNeverRefused(t *testing.T) {
	t.Parallel()
	keys := map[string]func(t *testing.T, dir string){
		"no keys":                  func(*testing.T, string) {},
		"a key in tasks.json":      addUnknownKey,
		"a key in the frontmatter": withFrontmatterKey,
	}
	drifts := map[string]func(t *testing.T, dir string){
		"no drift":           func(*testing.T, string) {},
		"the intent edited":  driftIntent,
		"the intent removed": removeIntent,
	}
	plans := map[string][]map[string]any{
		"no tasks": {}, "all done": {planTask(1, "done", nil)}, "all done, the integration task too": {planTask(1, "done", nil), integrationTask("done")},
		"one pending": {planTask(1, "pending", nil)}, "one in progress": {planTask(1, "in_progress", nil)},
		"done and one open": {planTask(1, "done", nil), planWithOpenTasks()[1]},
	}

	recipes := map[string]func(t *testing.T, dir string){}
	for _, status := range []string{"sealed", "superseded", "archived"} {
		recipes[status] = func(t *testing.T, dir string) { setStatus(t, dir, status) }
	}
	for _, hasIntent := range []bool{true, false} {
		for _, valid := range []bool{true, false} {
			for keyName, addKey := range keys {
				recipes[fmt.Sprintf("a draft; intent %v; valid %v; %s", hasIntent, valid, keyName)] = func(t *testing.T, dir string) {
					if !hasIntent {
						removeIntent(t, dir)
					}
					if !valid {
						breakValidity(t, dir)
					}
					addKey(t, dir)
				}
			}
		}
	}
	for planName, plan := range plans {
		for driftName, drift := range drifts {
			for keyName, addKey := range keys {
				recipes[fmt.Sprintf("active; %s; %s; %s", planName, driftName, keyName)] = func(t *testing.T, dir string) {
					activate(t, dir)
					setTasks(t, dir, plan...)
					drift(t, dir)
					addKey(t, dir)
				}
			}
		}
	}

	suggested := map[string]int{}
	for name, recipe := range recipes {
		root := newRepo(t)
		dir := pkgDir(root, "09_agent_mode")
		recipe(t, dir)
		env, _, _ := run(t, "--dir", root, "09")
		status := statusOnDisk(t, dir)
		for _, call := range statusCalls(env.Next) {
			suggested[strings.Join(call.Flags, " ")]++
			if status != "draft" && status != "active" {
				t.Errorf("%s: the package is %s, and the report suggests %v", name, status, call.Flags)
			}
			if out, code := followed(t, root, call); code != cli.ExitOK {
				t.Errorf("%s: the suggested call %v exits %d: %+v", name, call.Flags, code, out.Error)
			}
		}
	}
	if suggested["--status active"] == 0 || suggested["--status sealed"] == 0 {
		t.Errorf("suggestions made: %v; the property was checked of none of one kind", suggested)
	}
}

// summarised lays out a package that requires evidence with one of each thing
// the summary counts: task 1 closed on three entries, one exempt and naming
// no files, one with a declared change; task 2 closed with --force; the
// integration task pending.
func summarised(t *testing.T) *evidenceRepo {
	t.Helper()
	r := newEvidenceRepo(t, true)
	r.write(t, "a/x_test.go", "one")
	r.write(t, "a/y_test.go", "two")
	entries := []entry{
		{Covers: "REQ-1.1", Tests: []string{"T1"}, NoRed: "the behaviour was there"},
		{Covers: "REQ-1.2", Tests: []string{"T2"}, Files: []string{"a/x_test.go"}},
		{Covers: "REQ-1.3", Tests: []string{"T3"}, Files: []string{"a/y_test.go"}},
	}
	r.answer(t, map[string]string{"T1": "pass", "T2": "fail", "T3": "fail"})
	steps := []func() (envelope.AdminEnvelope, int){
		func() (envelope.AdminEnvelope, int) { return r.record(t, 1, r.file(t, entries...)) },
		func() (envelope.AdminEnvelope, int) {
			r.write(t, "a/x_test.go", "one, corrected")
			entries[1].ChangedAfterRed = "the assertion compared the wrong field"
			return r.record(t, 1, r.file(t, entries...))
		},
		func() (envelope.AdminEnvelope, int) {
			r.answer(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
			return r.move(t, "1", "done")
		},
		func() (envelope.AdminEnvelope, int) { return r.move(t, "2", "in_progress") },
		func() (envelope.AdminEnvelope, int) { return r.move(t, "2", "done", "--force") },
	}
	for i, step := range steps {
		if env, code := step(); code != cli.ExitOK {
			t.Fatalf("step %d: code %d, error %+v", i+1, code, env.Error)
		}
	}
	return r
}

// The report of a package that requires evidence counts what weakens it: the
// forced closes, the exemptions, the declared changes, the entries that name
// no files and the tests never seen failing. A package that requires none
// has no such count.
func TestReport_SummarisesThePackagesEvidence(t *testing.T) {
	t.Parallel()
	r := summarised(t)
	_, raw := rawRun(t, "--dir", r.root, "05")
	var got map[string]int
	if err := json.Unmarshal(raw["evidence_summary"], &got); err != nil {
		t.Fatalf("evidence_summary is %s (%v)", raw["evidence_summary"], err)
	}
	want := map[string]int{"done_tasks": 2, "forced": 1, "no_red": 1, "changed_after_red": 1, "files_unnamed": 1, "tests_without_failing_run": 1}
	if !maps.Equal(got, want) {
		t.Errorf("evidence_summary %v; want %v", got, want)
	}

	if _, raw := rawRun(t, "--dir", newRepo(t), "09"); raw["evidence_summary"] != nil {
		t.Errorf("a package that requires no evidence has the summary %s; want none", raw["evidence_summary"])
	}
}

// The report counts, per environment a check names, the criteria whose check
// names it and those of them whose every recorded test has a current pass
// there; a package whose checks name none has no environments.
func TestReport_CountsTheCriteriaOfEachEnvironment(t *testing.T) {
	t.Parallel()
	a, dir := environmentsCounted(t)
	env, raw := rawRun(t, "--dir", a.root, "05")
	want := []envelope.EnvironmentCriteria{{Name: "cluster", Criteria: 2, Current: 1}, {Name: "device", Criteria: 1, Current: 0}}
	if got := result(t, env).Environments; !reflect.DeepEqual(got, want) {
		t.Errorf("environments %+v; want %+v (%s)", got, want, raw["environments"])
	}
	setTaskState(t, dir, 1, "in_progress")
	if got := result(t, run1(t, "--dir", a.root, "05")).Environments; len(got) != 2 || got[0].Current != 0 || got[0].Criteria != 2 {
		t.Errorf("with task 1 not done, environments %+v; want the criteria counted and none current", got)
	}
	if _, raw := rawRun(t, "--dir", newRepo(t), "09"); raw["environments"] != nil {
		t.Errorf("a package whose checks name no environment has environments %s; want none", raw["environments"])
	}
}

// environmentsCounted is a package whose REQ-1.1 and REQ-1.2 checks name
// cluster and REQ-1.3 device, with task 1 done, REQ-1.1's test having a pass
// on the commit, and REQ-1.2's and REQ-1.3's none.
func environmentsCounted(t *testing.T) (*allRoot, string) {
	t.Helper()
	a, dir := envRepo(t, map[string]string{"REQ-1.1": "cluster", "REQ-1.2": "cluster", "REQ-1.3": "device"},
		entry{Covers: "REQ-1.1", Tests: []string{"./a:TestC1"}}, entry{Covers: "REQ-1.2", Tests: []string{"./a:TestC2"}},
		entry{Covers: "REQ-1.3", Tests: []string{"./a:TestD1"}})
	head := git(t, a.root, "rev-parse", "HEAD")
	editJSON(t, filepath.Join(dir, afspec.ProgressFileName), func(m map[string]any) {
		test := m["tasks"].([]any)[0].(map[string]any)["evidence"].([]any)[0].(map[string]any)["tests"].([]any)[0].(map[string]any)
		test["environment_run"] = map[string]any{"environment": "cluster", "status": "pass", "at": "2026-12-18T10:00:00Z", "commit": head, "dirty": false}
	})
	return a, dir
}

func run1(t *testing.T, argv ...string) envelope.AdminEnvelope {
	t.Helper()
	env, _, _ := run(t, argv...)
	return env
}

// The report names each criterion of the package that later packages amend,
// in criterion order, with the amending criteria in spec order, and leaves
// the package's render as it was; a package amended by nothing has no
// amended_by.
func TestReport_ShowsTheCriteriaLaterPackagesAmend(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	five := activePackage(t, root, "05_a", "05", "a")
	seven := addPackage(t, root, "07_c", "07", "c")
	amendCriterion(t, seven, "REQ-1.3", "05:REQ-1.1")
	activate(t, seven)
	six := addPackage(t, root, "06_b", "06", "b")
	amendCriterion(t, six, "REQ-2.1", "05:REQ-1.1")
	activate(t, six)
	render := filepath.Join(five, "spec.md")
	before := readFile(t, render)

	env, _ := rawRun(t, "--dir", root, "05")
	want := []envelope.AmendedCriterion{{Criterion: "REQ-1.1", By: []string{"06:REQ-2.1", "07:REQ-1.3"}}}
	if got := result(t, env).AmendedBy; !reflect.DeepEqual(got, want) {
		t.Errorf("amended_by %+v; want %+v", got, want)
	}
	if readFile(t, render) != before {
		t.Error("the report changed the package's spec.md")
	}
	if _, raw := rawRun(t, "--dir", root, "06"); raw["amended_by"] != nil {
		t.Errorf("06 has amended_by %s; want none", raw["amended_by"])
	}
}

// The report shows on each task the count its close stored, and nothing on a
// task that has none.
func TestReport_ShowsEachTasksMutation(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	setTasks(t, dir, planTask(1, "done", nil), planTask(2, "pending", nil))
	editJSON(t, filepath.Join(dir, afspec.ProgressFileName), func(m map[string]any) {
		m["tasks"].([]any)[0].(map[string]any)["mutation"] = map[string]any{"killed": 4, "total": 6}
	})
	_, raw := rawRun(t, "--dir", root, "09")
	var tasks []map[string]any
	if err := json.Unmarshal(raw["tasks"], &tasks); err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"killed": 4.0, "total": 6.0}; !reflect.DeepEqual(tasks[0]["mutation"], want) {
		t.Errorf("task 1 shows the mutation %v; want %v", tasks[0]["mutation"], want)
	}
	if got, ok := tasks[1]["mutation"]; ok {
		t.Errorf("task 2 shows the mutation %v; want no key", got)
	}
}
