package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
)

// The version 3 types read none of a version 2 plan's states, which live in
// its tasks.json and not in a progress.json, so a package in another format
// version is refused before anything, --force or not, and pointed at the
// migrate form.
func TestTask_RefusesAPackageInAnotherFormatVersion(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	addLegacyPackage(t, root)
	for _, extra := range [][]string{nil, {"--force"}, {"--dry-run"}} {
		argv := append([]string{"--dir", root, "07", "--task", "1", "--state", "in_progress"}, extra...)
		refusedAsUsage(t, root, argv, "07_legacy", "format version 2", "writes format version 3 only", "none of its task states",
			"speca .specs/07_legacy --migrate converts a version 2 package")
		if env, _, _ := run(t, argv...); len(env.Warnings) != 0 {
			t.Errorf("%v: warnings %v; a refusal does not also report what loaded", extra, warningCodes(env))
		}
	}
}

// A --task that names what the plan cannot supply is a usage error, whatever
// --force says: an id it does not have, next when there is no next task, all
// when there is no task. The plan is the package's, the integration task
// included: the example's two tasks and their integration task are 1, 2 and 3.
func TestTask_RefusesTasksThePlanDoesNotHave(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		tasks  []map[string]any // nil keeps the example's three
		argv   []string
		want   []string
		notSay string
		hint   *cli.FixHint
	}{
		"unknown ids": {nil, []string{"--task", "2,7,9", "--state", "done"}, []string{"09_agent_mode", "has no tasks 7, 9;"}, "",
			&cli.FixHint{Flag: "--task", Valid: []string{"1", "2", "3"}}},
		"an unknown id under --force": {nil, []string{"--task", "99", "--state", "done", "--force"}, []string{"has no task 99;"}, "",
			&cli.FixHint{Flag: "--task", Valid: []string{"1", "2", "3"}}},
		"an id on a plan with no tasks": {[]map[string]any{}, []string{"--task", "1", "--state", "in_progress"}, []string{"09_agent_mode", "no tasks"}, "", nil},
		"next with every task done or dropped": {[]map[string]any{planTask(1, "done", nil), planTask(2, "dropped", []int{1}), integrationTask("done")},
			[]string{"--task", "next", "--state", "in_progress"}, []string{"09_agent_mode", "every task is done or dropped"}, "", nil},
		// The integration task is pending too, and not ready while task 2 is not done.
		"next with the pending tasks blocked": {[]map[string]any{planTask(1, "dropped", nil), planTask(2, "pending", []int{1})},
			[]string{"--task", "next", "--state", "in_progress"}, []string{"09_agent_mode", "no pending task has its dependencies done", "the pending tasks are 2, 3"}, "",
			&cli.FixHint{Flag: "--task", Valid: []string{"2", "3"}}},
		// A plan with no tasks has none, not all done.
		"next on a plan with no tasks": {[]map[string]any{}, []string{"--task", "next", "--state", "in_progress"}, []string{"09_agent_mode", "no tasks"}, "done or dropped", nil},
		"all on a plan with no tasks":  {[]map[string]any{}, []string{"--task", "all", "--state", "done"}, []string{"09_agent_mode", "no tasks"}, "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			root := newRepo(t)
			if tc.tasks != nil {
				setTasks(t, pkgDir(root, "09_agent_mode"), tc.tasks...)
			}
			e := refusedAsUsage(t, root, append([]string{"--dir", root, "09"}, tc.argv...), tc.want...)
			if e == nil {
				return
			}
			if tc.notSay != "" && strings.Contains(e.Message, tc.notSay) {
				t.Errorf("message %q says %q", e.Message, tc.notSay)
			}
			if !reflect.DeepEqual(e.FixHint, tc.hint) {
				t.Errorf("fix_hint = %+v; want %+v", e.FixHint, tc.hint)
			}
		})
	}
}

// A package that cannot take a write is refused at stage status before any move
// is looked at, an unknown id included, and --dry-run and --force change
// nothing of the refusal: the library has no way to write such a package.
func TestTask_RefusesAPackageThatCannotTakeAWrite(t *testing.T) {
	t.Parallel()
	drifted := []string{"09_agent_mode", "every write", "intent matches its hash again"}
	for name, tc := range map[string]struct {
		setup  func(t *testing.T, dir string)
		want   []string
		notSay string
	}{
		"sealed":     {func(t *testing.T, dir string) { setStatus(t, dir, "sealed") }, []string{"09_agent_mode", "sealed", "no longer change", "supersedes"}, ""},
		"superseded": {func(t *testing.T, dir string) { setStatus(t, dir, "superseded") }, []string{"superseded", "no longer change", "supersedes"}, ""},
		"archived":   {func(t *testing.T, dir string) { setStatus(t, dir, "archived") }, []string{"archived", "no longer change", "supersedes"}, ""},
		"active, its intent edited": {func(t *testing.T, dir string) {
			activate(t, dir)
			driftIntent(t, dir)
		}, drifted, ""},
		"active, its intent gone": {func(t *testing.T, dir string) {
			activate(t, dir)
			removeIntent(t, dir)
		}, drifted, ""},
		// An empty hash is set, and is not the hash of the intent.
		"active, with an empty hash": {func(t *testing.T, dir string) {
			activate(t, dir)
			editFile(t, filepath.Join(dir, "prd.md"), `intent_hash: "`+intentHashOf(t, dir)+`"`, `intent_hash: ""`)
		}, drifted, ""},
		// A status the format does not define is refused by name: the package is
		// not sealed, superseded or archived, and nothing supersedes it.
		"a status the format does not define": {func(t *testing.T, dir string) { setStatus(t, dir, "weird") }, []string{`"weird"`}, "supersedes it"},
		"a status in the wrong case":          {func(t *testing.T, dir string) { setStatus(t, dir, "Draft") }, []string{`"Draft"`}, "supersedes it"},
	} {
		t.Run(name, func(t *testing.T) {
			root := newRepo(t)
			tc.setup(t, pkgDir(root, "09_agent_mode"))
			base := []string{"09", "--task", "99", "--state", "done"}
			want := refusedWithReport(t, root, "status", "lifecycle", base...).Error
			saysAll(t, base, want.Message, tc.want...)
			if tc.notSay != "" && strings.Contains(want.Message, tc.notSay) {
				t.Errorf("message %q says %q", want.Message, tc.notSay)
			}
			if want.FixHint != nil {
				t.Errorf("fix_hint %+v; want none", want.FixHint)
			}
			for _, extra := range []string{"--dry-run", "--force"} {
				got := refusedWithReport(t, root, "status", "lifecycle", append(slices.Clone(base), extra)...).Error
				if got.Message != want.Message {
					t.Errorf("%s: %q; want the refusal without it, %q", extra, got.Message, want.Message)
				}
			}
		})
	}
}

// A package whose contract files no longer match the contract hash recorded
// at activation takes no task change and cannot be sealed, with or without
// --force or --dry-run: the refusal names each file that differs and the two
// ways out, and nothing is written.
func TestTask_RefusesAPackageWhoseContractChanged(t *testing.T) {
	t.Parallel()
	calls := [][]string{
		{"--task", "1", "--state", "in_progress"},
		{"--task", "1", "--state", "done"},
		{"--task", "1", "--state", "pending"},
		{"--task", "1", "--state", "done", "--force"},
		{"--task", "1", "--state", "done", "--dry-run"},
		{"--task", "1", "--evidence", "MAP"},
		{"--task", "1", "--begin"},
		{"--task", "1", "--finish", "--message", "MSG"},
		{"--status", "sealed"},
		{"--status", "sealed", "--force"},
	}
	for name, tc := range map[string]struct {
		edit  func(t *testing.T, dir string)
		calls [][]string
		names []string
	}{
		"requirements.json edited": {editCriterionAction, calls, []string{"requirements.json"}},
		"requirements.json and tasks.json edited": {func(t *testing.T, dir string) {
			editCriterionAction(t, dir)
			editTaskStep(t, dir)
		}, calls[1:2], []string{"requirements.json", "tasks.json"}},
	} {
		for _, call := range tc.calls {
			t.Run(name+" "+strings.Join(call, " "), func(t *testing.T) {
				root := newRepo(t)
				dir := contractPackage(t, root, "03_a", "03", "a", planTask(1, "in_progress", nil))
				tc.edit(t, dir)
				before := treeBytes(t, dir)
				argv := []string{"--dir", root, "03_a"}
				for _, a := range call {
					if a == "MSG" {
						a = messageFile(t, "feat: a change\n")
					}
					if a == "MAP" {
						a = filepath.Join(t.TempDir(), "map.json")
						writeFile(t, a, `{"evidence":[{"covers":"REQ-1.1","tests":["T1"]}]}`)
					}
					argv = append(argv, a)
				}
				env, code, _ := run(t, argv...)
				e := env.Error
				if code != cli.ExitFailed || e == nil || e.Stage != "status" || e.Category != "lifecycle" {
					t.Fatalf("%v: code %d, error %+v; want exit 1 at stage status, category lifecycle", call, code, e)
				}
				saysAll(t, call, e.Message, append(slices.Clone(tc.names), "restore", "supersedes")...)
				if strings.Contains(e.Message, "tasks.json") != slices.Contains(tc.names, "tasks.json") {
					t.Errorf("%v: message %q; want it to name exactly %v", call, e.Message, tc.names)
				}
				if e.FixHint != nil {
					t.Errorf("%v: fix_hint %+v; want none", call, e.FixHint)
				}
				if !maps.Equal(before, treeBytes(t, dir)) {
					t.Errorf("%v: the package changed", call)
				}
			})
		}
	}
}

// A draft takes a task change, and so does an active package whose intent
// matches its hash.
//
// Neither requires evidence, a draft or a package activated without a
// contract hash: a task closes as it always has, with no test run, no
// evidence asked for and no evidence warning, in a directory where nothing
// could run a test.
func TestTask_TakesAChangeOnADraftOrAnActivePackage(t *testing.T) {
	t.Parallel()
	for name, active := range map[string]bool{"a draft": false, "an active package": true} {
		root := newRepo(t)
		dir := pkgDir(root, "09_agent_mode")
		if active {
			activate(t, dir)
		}
		env, code, _ := run(t, "--dir", root, "09", "--task", "1", "--state", "in_progress")
		if code != cli.ExitOK || onDisk(t, dir)[1] != "in_progress" {
			t.Errorf("%s: code %d: %+v; on disk %v", name, code, env.Error, onDisk(t, dir))
		}
		if active && result(t, env).Status != "active" {
			t.Errorf("%s: status %q", name, result(t, env).Status)
		}
		done, code, _ := run(t, "--dir", root, "09", "--task", "1", "--state", "done")
		if code != cli.ExitOK || onDisk(t, dir)[1] != "done" || loadSpec(t, dir).TaskEvidence(1) != nil {
			t.Errorf("%s: closing: code %d: %+v; on disk %v", name, code, done.Error, onDisk(t, dir))
		}
		for _, w := range done.Warnings {
			if strings.HasPrefix(string(w.Code), "evidence_") || strings.HasPrefix(string(w.Code), "task_evidence_") {
				t.Errorf("%s: warning %+v; want no evidence warning", name, w)
			}
		}
	}
}

// Claiming a task that is in progress is refused by the machine, which is how a
// second agent learns the task is taken: with the states it may move to, the
// package as it is on disk, and nothing touched.
func TestTask_RefusesAClaimOfATakenTask(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	setTasks(t, pkgDir(root, "09_agent_mode"), planTask(1, "in_progress", nil), planTask(2, "pending", []int{1}))
	env := refusedWithReport(t, root, "task", "lifecycle", "09", "--task", "1", "--state", "in_progress")
	if h := env.Error.FixHint; h == nil || h.Flag != "--state" || !slices.Equal(h.Valid, []string{"pending", "done"}) {
		t.Errorf("fix_hint = %+v; want --state with pending and done", h)
	}
	if r := env.Result; len(r.Tasks) != 3 || r.Tasks[0].State != "in_progress" || r.NextTask == nil || r.NextTask.ID != 1 {
		t.Errorf("result = %+v; want task 1 in progress, as on disk, and the integration task after the two", r)
	}
}

// --task next is the task the report calls next_task.
func TestTask_NextIsTheReportsNextTask(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	if env, _, _ := run(t, "--dir", root, "09"); result(t, env).NextTask == nil || result(t, env).NextTask.ID != 1 {
		t.Fatalf("the report's next_task = %+v; want task 1", result(t, env).NextTask)
	}
	env, code, _ := run(t, "--dir", root, "09", "--task", "next", "--state", "in_progress")
	if code != cli.ExitOK || !slices.Equal(changed(result(t, env)), []int{1}) {
		t.Fatalf("code %d: changes %+v, error %+v", code, result(t, env).Changes, env.Error)
	}
	if c := result(t, env).Changes[0]; c.Kind != "task" || c.From != "pending" || c.To != "in_progress" || c.Forced {
		t.Errorf("change = %+v", c)
	}
	if got := onDisk(t, pkgDir(root, "09_agent_mode")); got[1] != "in_progress" || got[2] != "pending" || got[3] != "pending" {
		t.Errorf("on disk: %v", got)
	}
}

// The integration task, which the plan derives, is moved like any other: by
// its id, as next once every other task is done or dropped, and by all.
func TestTask_MovesTheIntegrationTask(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	setTasks(t, dir, planTask(1, "done", nil), planTask(2, "dropped", []int{}))

	env, r := succeeds(t, root, "09", "--task", "next", "--state", "in_progress")
	if !slices.Equal(changed(r), []int{3}) || r.Changes[0].From != "pending" || onDisk(t, dir)[3] != "in_progress" {
		t.Fatalf("next: changes %+v, on disk %v; want the integration task 3 claimed", r.Changes, onDisk(t, dir))
	}
	if r.NextTask == nil || r.NextTask.ID != 3 || r.NextTask.Kind != "integration" || r.NextTask.State != "in_progress" {
		t.Errorf("next_task %+v; want the integration task, in progress", r.NextTask)
	}
	if len(env.Next) != 1 || !sameCall(env.Next[0], envelope.Next{Tool: "specr", Input: ".specs/09_agent_mode", Flags: []string{"--task", "3"}}) {
		t.Errorf("next = %+v; want the render of task 3", env.Next)
	}

	_, r = succeeds(t, root, "09", "--task", "3", "--state", "done")
	if !slices.Equal(changed(r), []int{3}) || r.TaskCounts == nil || *r.TaskCounts != (envelope.TaskCounts{Done: 2, Dropped: 1, Total: 3}) {
		t.Errorf("by id: changes %+v, counts %+v", r.Changes, r.TaskCounts)
	}

	setTasks(t, dir, planTask(1, "pending", nil), planTask(2, "pending", []int{}))
	_, r = succeeds(t, root, "09", "--task", "all", "--state", "dropped")
	if !slices.Equal(changed(r), []int{1, 2, 3}) || !maps.Equal(onDisk(t, dir), map[int]string{1: "dropped", 2: "dropped", 3: "dropped"}) {
		t.Errorf("all: changes %+v, on disk %v; want every task dropped, the integration task too", r.Changes, onDisk(t, dir))
	}
}

// A success is the report of the package as it was written, and the changes, in
// plan order, each task once however often --task named it.
func TestTask_ReportsThePackageAfterTheChange(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	setTasks(t, dir, planTask(1, "pending", nil), planTask(2, "done", nil), planTask(3, "pending", []int{}))
	env, raw := rawRun(t, "--dir", root, "09", "--task", "3", "--task", "1,3", "--state", "in_progress")
	r := result(t, env)
	if env.ExitCode != cli.ExitOK || !slices.Equal(changed(r), []int{1, 3}) {
		t.Fatalf("exit %d: changes %+v, error %+v", env.ExitCode, r.Changes, env.Error)
	}
	for _, c := range r.Changes {
		if c.Kind != "task" || c.From != "pending" || c.To != "in_progress" || c.Forced {
			t.Errorf("change = %+v", c)
		}
	}
	if r.SpecDir != filepath.Join(".specs", "09_agent_mode") || r.SpecID != "09" {
		t.Errorf("package %q %q", r.SpecDir, r.SpecID)
	}
	if want := (envelope.TaskCounts{Pending: 1, InProgress: 2, Done: 1, Total: 4}); r.TaskCounts == nil || *r.TaskCounts != want {
		t.Errorf("task_counts = %+v; want %+v, the counts after the change, the integration task counted", r.TaskCounts, want)
	}
	if len(r.Tasks) != 4 || r.Tasks[0].State != "in_progress" || r.Tasks[2].State != "in_progress" || r.Tasks[3].Kind != "integration" {
		t.Errorf("tasks = %+v", r.Tasks)
	}
	if got := onDisk(t, dir); !maps.Equal(got, map[int]string{1: "in_progress", 2: "done", 3: "in_progress", 4: "pending"}) {
		t.Errorf("on disk: %v", got)
	}
	for _, k := range []string{"spec_dir", "spec_id", "status", "valid", "tasks", "task_counts", "next_task", "allowed_status", "depends_on", "dependents", "changes"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("the result lacks %s", k)
		}
	}
}

// A call that resolves to no move succeeds, changes nothing and writes nothing:
// not a byte, not updated_at. Since it writes nothing it deletes no key either,
// so the keys the schema does not allow neither refuse it nor warn.
func TestTask_NothingToMoveWritesNothing(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	setTasks(t, dir, planTask(1, "done", nil), planTask(2, "dropped", nil), integrationTask("done"))
	addProgressKey(t, dir)
	before := snapshot(t, root)
	env, raw := rawRun(t, "--dir", root, "09", "--task", "all", "--state", "done")
	if env.ExitCode != cli.ExitOK || !env.OK || len(env.Warnings) != 0 {
		t.Fatalf("exit %d: %+v, warnings %v", env.ExitCode, env.Error, warningCodes(env))
	}
	if _, ok := raw["changes"]; ok {
		t.Errorf("changes = %s; want none", raw["changes"])
	}
	if env.Summary != "speca: 09_agent_mode no task changed" {
		t.Errorf("summary = %q", env.Summary)
	}
	if got := result(t, env).UpdatedAt; got != "2026-09-08T09:00:00Z" {
		t.Errorf("updated_at = %q; want the fixture's", got)
	}
	if after := snapshot(t, root); !maps.Equal(before, after) {
		t.Errorf("the repository changed:\nbefore %v\nafter  %v", before, after)
	}
}

// A call applies every named move or none, never a subset. For any plan, ids and
// target, with and without --force: a call that is refused leaves the files as
// they were, and one that goes ahead has put every named task in the target
// state and left the rest alone, the integration task among them.
func TestTask_AppliesEveryMoveOrNone(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(11, 21))
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	for range 120 {
		n := 1 + rng.IntN(8)
		var tasks []map[string]any
		before := map[int]string{}
		for id := 1; id <= n; id++ {
			state := wantTaskStates[rng.IntN(len(wantTaskStates))]
			before[id] = state
			var deps []int
			if rng.IntN(2) == 0 && id > 1 {
				deps = []int{1 + rng.IntN(id-1)}
			}
			tasks = append(tasks, planTask(id, state, deps))
		}
		before[n+1] = wantTaskStates[rng.IntN(len(wantTaskStates))]
		tasks = append(tasks, integrationTask(before[n+1]))
		setTasks(t, dir, tasks...)
		files := snapshot(t, root)

		var named []int
		for _, id := range rng.Perm(n + 1)[:1+rng.IntN(n+1)] {
			named = append(named, id+1)
		}
		target := wantTaskStates[rng.IntN(len(wantTaskStates))]
		taskIDs := make([]string, len(named))
		for i, id := range named {
			taskIDs[i] = fmt.Sprint(id)
		}
		argv := []string{"--dir", root, "09", "--task", strings.Join(taskIDs, ","), "--state", target}
		if rng.IntN(2) == 0 {
			argv = append(argv, "--force")
		}

		if _, code, _ := run(t, argv...); code != cli.ExitOK {
			if !maps.Equal(files, snapshot(t, root)) {
				t.Fatalf("%v: refused with exit %d, and the repository changed (plan %v)", argv, code, before)
			}
			continue
		}
		got := onDisk(t, dir)
		for id := 1; id <= n+1; id++ {
			if slices.Contains(named, id) {
				if got[id] != target {
					t.Fatalf("%v: task %d is %s; want %s, the call having gone ahead (plan %v)", argv, id, got[id], target, before)
				}
			} else if got[id] != before[id] {
				t.Fatalf("%v: task %d, not named, went from %s to %s", argv, id, before[id], got[id])
			}
		}
	}
}

// A plan with a task id twice is invalid, and still takes a change: the library
// addresses a task by id, and the progress keeps one state for the id, so the
// id is moved once.
func TestTask_ADuplicateTaskIDIsMovedOnce(t *testing.T) {
	t.Parallel()
	duplicated := []map[string]any{planTask(1, "pending", nil), planTask(2, "pending", []int{}), planTask(1, "pending", []int{})}
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	setTasks(t, dir, duplicated...)

	env, code, _ := run(t, "--dir", root, "09", "--task", "1", "--state", "in_progress")
	if code != cli.ExitOK || !slices.Equal(changed(result(t, env)), []int{1}) {
		t.Fatalf("code %d: changes %+v, error %+v", code, result(t, env).Changes, env.Error)
	}
	if spec := loadSpec(t, dir); spec.TaskState(1) != afspec.TaskStateInProgress || spec.TaskState(2) != afspec.TaskStatePending {
		t.Errorf("states on disk: task 1 %s, task 2 %s; want task 1 in progress and task 2 as it was", spec.TaskState(1), spec.TaskState(2))
	}

	other := newRepo(t)
	setTasks(t, pkgDir(other, "09_agent_mode"), duplicated...)
	env, code, _ = run(t, "--dir", other, "09", "--task", "all", "--state", "in_progress")
	if code != cli.ExitOK || !slices.Equal(changed(result(t, env)), []int{1, 2, 3}) {
		t.Errorf("all: code %d: changes %+v, error %+v; want 1 once, 2 and the integration task 3", code, result(t, env).Changes, env.Error)
	}
}

// After a move, next is what the report would say of the package now: the
// render of a claimed task, the claim of the next one, the integration task
// last, and nothing when there is no task left.
func TestTask_NextAfterAMove(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	setTasks(t, pkgDir(root, "09_agent_mode"), planTask(1, "pending", nil), planTask(2, "pending", []int{1}))
	dir := filepath.Join(".specs", "09_agent_mode")
	step := func(id, state string) envelope.AdminEnvelope {
		env, code, _ := run(t, "--dir", root, "09", "--task", id, "--state", state)
		if code != cli.ExitOK {
			t.Fatalf("task %s to %s: code %d: %+v", id, state, code, env.Error)
		}
		return env
	}

	env := step("1", "in_progress")
	if len(env.Next) != 1 || !sameCall(env.Next[0], envelope.Next{Tool: "specr", Input: dir, Flags: []string{"--task", "1"}}) {
		t.Errorf("after the claim: next = %+v; want the render of task 1", env.Next)
	}
	env = step("1", "done")
	if len(env.Next) == 0 || !sameCall(env.Next[0], claim(dir, 2)) {
		t.Errorf("after task 1 is done: next = %+v; want the claim of task 2 first", env.Next)
	}
	step("2", "in_progress")
	if env = step("2", "done"); len(env.Next) == 0 || !sameCall(env.Next[0], claim(dir, 3)) {
		t.Errorf("after task 2 is done: next = %+v; want the claim of the integration task 3 first", env.Next)
	}
	step("3", "in_progress")
	if env = step("3", "done"); len(env.Next) != 0 {
		t.Errorf("after the integration task: next = %+v; want none", env.Next)
	}
}

// A task move writes progress.json and no other file, re-encoded from the Go
// types, which drops the keys they lack: a write that would delete keys the
// schema does not allow from progress.json is refused at stage validate.
// --force writes over them, with a high warning naming them, and the package it
// writes holds none and validates. A key in another artifact, or in the
// frontmatter of prd.md, is not touched by the write, so it neither refuses
// the move nor is deleted by it.
func TestTask_UnknownKeys(t *testing.T) {
	t.Parallel()
	t.Run("in progress.json", func(t *testing.T) {
		root := newRepo(t)
		dir := pkgDir(root, "09_agent_mode")
		addProgressKey(t, dir)
		argv := []string{"09", "--task", "1", "--state", "in_progress"}

		refused := refusedWithReport(t, root, "validate", "invalid_spec", argv...)
		saysAll(t, argv, refused.Error.Message, "progress.json", "stale", "delete", "--force")
		if refused.Error.FixHint != nil || len(refused.Warnings) != 0 {
			t.Errorf("fix_hint %+v, warnings %v; want neither", refused.Error.FixHint, warningCodes(refused))
		}
		if r := refused.Result; r.Tasks[0].State != "pending" || *r.Valid {
			t.Errorf("result %+v; want the package on disk, which does not validate", r)
		}

		env, r := succeeds(t, root, append(argv, "--force")...)
		if onDisk(t, dir)[1] != "in_progress" {
			t.Errorf("on disk %v; want task 1 in progress", onDisk(t, dir))
		}
		if w := oneWarning(t, env, "spec_invalid", "high"); w.Stage != "validate" || !strings.Contains(w.Message, "progress.json") || !strings.Contains(w.Message, "stale") {
			t.Errorf("warning %+v; want one at stage validate naming progress.json stale", w)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, afspec.ProgressFileName)); strings.Contains(string(b), "stale") {
			t.Errorf("progress.json still holds the key")
		}
		if r.Valid == nil || !*r.Valid || len(r.FailingRules) != 0 {
			t.Errorf("valid %v failing_rules %v; want the package as written, which validates", r.Valid, r.FailingRules)
		}
	})

	for name, tc := range map[string]struct {
		add   func(t *testing.T, dir string)
		file  string
		key   string
		valid bool
	}{
		"in tasks.json":      {addUnknownKey, "tasks.json", "traceability", false},
		"in the frontmatter": {withFrontmatterKey, "prd.md", "badkey", false},
	} {
		t.Run(name, func(t *testing.T) {
			root := newRepo(t)
			dir := pkgDir(root, "09_agent_mode")
			tc.add(t, dir)
			before := treeBytes(t, dir)

			env, _ := succeeds(t, root, "09", "--task", "1", "--state", "in_progress")
			if onDisk(t, dir)[1] != "in_progress" {
				t.Errorf("on disk %v; want task 1 in progress", onDisk(t, dir))
			}
			if ws := warningsOf(env, "spec_invalid"); len(ws) != 0 && (ws[0].Severity == "high" || strings.Contains(ws[0].Message, tc.key)) {
				t.Errorf("warnings %+v; the write does not touch %s, so it deletes nothing of it", ws, tc.file)
			}
			// The key leaves the package invalid, after the move as before it.
			fresh, _, _ := run(t, "--dir", root, "09")
			if v := result(t, fresh).Valid; v == nil || *v != tc.valid {
				t.Errorf("after the move the package is valid %v; want %v, as it was", v, tc.valid)
			}
			after := treeBytes(t, dir)
			delete(before, afspec.ProgressFileName)
			delete(after, afspec.ProgressFileName)
			if !maps.Equal(before, after) {
				t.Errorf("a file other than progress.json changed")
			}
			if b, _ := os.ReadFile(filepath.Join(dir, tc.file)); !strings.Contains(string(b), tc.key) {
				t.Errorf("%s lost %s", tc.file, tc.key)
			}
		})
	}
}

// An extension key is the format's own allowance for a team's metadata: a
// write keeps it, so a task move on a package that holds one in progress.json,
// on the file or on an entry, is neither refused nor warned about, and the
// key is still there after it.
func TestTask_KeepsExtensionKeys(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	editJSON(t, filepath.Join(dir, afspec.ProgressFileName), func(m map[string]any) {
		m["x-board"] = "core"
		m["tasks"].([]any)[0].(map[string]any)["x-claimed-by"] = "agent-7"
	})

	env, _ := succeeds(t, root, "09", "--task", "1", "--state", "in_progress")
	if len(env.Warnings) != 0 {
		t.Errorf("warnings %v; want none", warningCodes(env))
	}
	if onDisk(t, dir)[1] != "in_progress" {
		t.Errorf("on disk %v; want task 1 in progress", onDisk(t, dir))
	}
	progress, _ := os.ReadFile(filepath.Join(dir, afspec.ProgressFileName))
	for _, want := range []string{`"x-board": "core"`, `"x-claimed-by": "agent-7"`} {
		if !strings.Contains(string(progress), want) {
			t.Errorf("progress.json lost %s:\n%s", want, progress)
		}
	}
}

// The report a forced write returns is of the package as it was written: it
// validates as a fresh report of the package does, and the rules that the
// unknown keys had hidden (the library checks the cross-file rules only after
// the schema) are reported. A dry run says the same.
func TestTask_TheResultOfAForcedWriteValidatesAsTheWrittenPackageDoes(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string]func(t *testing.T, dir string){
		"only the unknown key":         func(*testing.T, string) {},
		"and a broken cross-file rule": breakValidity,
	} {
		for _, dry := range []bool{false, true} {
			root := newRepo(t)
			dir := pkgDir(root, "09_agent_mode")
			addProgressKey(t, dir)
			damage(t, dir)
			argv := []string{"--dir", root, "09", "--task", "1", "--state", "in_progress", "--force"}
			if dry {
				argv = append(argv, "--dry-run")
			}
			env, code, _ := run(t, argv...)
			r := result(t, env)
			if code != cli.ExitOK || r.Valid == nil {
				t.Fatalf("%s, dry run %v: code %d: %+v", name, dry, code, env.Error)
			}
			if dry {
				// Write it for real, to see what the dry run should have said.
				if _, code, _ = run(t, argv[:len(argv)-1]...); code != cli.ExitOK {
					t.Fatalf("%s: the real call: code %d", name, code)
				}
			}
			fresh, _, _ := run(t, "--dir", root, "09")
			f := result(t, fresh)
			if *r.Valid != *f.Valid || !slices.Equal(r.FailingRules, f.FailingRules) {
				t.Errorf("%s, dry run %v: the call said valid %v %v; the package, read again, is valid %v %v",
					name, dry, *r.Valid, r.FailingRules, *f.Valid, f.FailingRules)
			}
			if slices.Contains(r.FailingRules, "unknown_field") {
				t.Errorf("%s, dry run %v: failing_rules %v names keys the write removed", name, dry, r.FailingRules)
			}
		}
	}
}

// A package that does not validate still takes the change, with one low
// warning that names the rules it breaks.
func TestTask_AnInvalidPackageStillTakesTheChange(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	setTasks(t, dir, planTask(1, "pending", nil), planTask(2, "pending", []int{99}))
	errs, _ := ownChecks(t, dir)
	if len(errs) == 0 {
		t.Fatal("the fixture validates")
	}
	env, _ := succeeds(t, root, "09", "--task", "1", "--state", "in_progress")
	if onDisk(t, dir)[1] != "in_progress" {
		t.Errorf("on disk %v", onDisk(t, dir))
	}
	w := oneWarning(t, env, "spec_invalid", "low")
	if w.Stage != "validate" {
		t.Errorf("warning stage %q; want validate", w.Stage)
	}
	saysAll(t, nil, w.Message, errs...)
}

// Whatever is wrong with a package, a call raises at most one spec_invalid
// warning.
func TestTask_RaisesAtMostOneSpecInvalidWarning(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(11, 36))
	for range 40 {
		root := newRepo(t)
		dir := pkgDir(root, "09_agent_mode")
		if rng.IntN(2) == 0 {
			breakValidity(t, dir)
		}
		if rng.IntN(2) == 0 {
			editJSON(t, filepath.Join(dir, "tasks.json"), func(m map[string]any) {
				m["tasks"].([]any)[1].(map[string]any)["depends_on"] = []any{99}
			})
		}
		if rng.IntN(2) == 0 {
			addUnknownKey(t, dir)
		}
		if rng.IntN(2) == 0 {
			addProgressKey(t, dir)
		}
		if rng.IntN(3) == 0 {
			editJSON(t, filepath.Join(dir, "requirements.json"), func(m map[string]any) { m["leaked"] = 1 })
		}
		argv := []string{"--dir", root, "09", "--task", []string{"1", "next", "all"}[rng.IntN(3)], "--state", []string{"in_progress", "done"}[rng.IntN(2)]}
		if rng.IntN(2) == 0 {
			argv = append(argv, "--force")
		}
		env, _, _ := run(t, argv...)
		if n := len(warningsOf(env, "spec_invalid")); n > 1 {
			t.Fatalf("%v: %d spec_invalid warnings: %+v", argv, n, env.Warnings)
		}
	}
}

// A call that is refused, or whose write fails, raises none of the warnings of
// the moves it did not make.
func TestTask_ARefusedCallRaisesNoWarning(t *testing.T) {
	// A claim of a task that is not ready, beside a claim of one that is taken.
	taken := newRepo(t)
	setTasks(t, pkgDir(taken, "09_agent_mode"), planTask(1, "pending", nil), planTask(2, "pending", []int{1}), planTask(3, "in_progress", []int{}))
	env, code, _ := run(t, "--dir", taken, "09", "--task", "2,3", "--state", "in_progress")
	if code != cli.ExitFailed || env.Error == nil || env.Error.Stage != "task" || len(env.Warnings) != 0 {
		t.Errorf("a refused move: code %d, error %+v, warnings %v; want none", code, env.Error, warningCodes(env))
	}

	// The same claim, refused for the unknown keys the write would delete.
	keys := newRepo(t)
	setTasks(t, pkgDir(keys, "09_agent_mode"), planTask(1, "pending", nil), planTask(2, "pending", []int{1}))
	addProgressKey(t, pkgDir(keys, "09_agent_mode"))
	env, code, _ = run(t, "--dir", keys, "09", "--task", "2", "--state", "in_progress")
	if code != cli.ExitFailed || env.Error == nil || env.Error.Stage != "validate" || len(env.Warnings) != 0 {
		t.Errorf("unknown keys: code %d, error %+v, warnings %v; want none", code, env.Error, warningCodes(env))
	}

	// A move set through a bypass, whose write then fails.
	failWith(t, &saveProgress, func(*afspec.Spec, string) error { return &afspec.SaveError{Msg: "cannot rename progress.json"} })
	failed := newRepo(t)
	setTasks(t, pkgDir(failed, "09_agent_mode"), planTask(1, "dropped", nil))
	env, code, _ = run(t, "--dir", failed, "09", "--task", "1", "--state", "pending", "--force")
	if code != cli.ExitFailed || env.Error == nil || env.Error.Stage != "write" || len(env.Warnings) != 0 {
		t.Errorf("a failed write: code %d, error %+v, warnings %v; want none", code, env.Error, warningCodes(env))
	}
}

// What SaveProgress returns is reported by what it says: a lifecycle or intent
// error as the status refusal it is, a save error as a write failure that
// tells the caller what may be left of progress.json.
func TestTask_SaveErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		err             error
		stage, category string
		want            []string
	}{
		"lifecycle": {&afspec.LifecycleError{Msg: "cannot save spec in sealed state"}, "status", "lifecycle", nil},
		"intent":    {&afspec.IntentError{Msg: "intent drift detected"}, "status", "lifecycle", nil},
		"save": {&afspec.SaveError{Msg: "cannot rename progress.json"}, "write", "disk",
			[]string{"temporary file", "unchanged", "final rename", "replaced progress.json", "`speca .specs/09_agent_mode`"}},
	} {
		t.Run(name, func(t *testing.T) {
			failWith(t, &saveProgress, func(*afspec.Spec, string) error { return tc.err })
			root := newRepo(t)
			env := refusedWithReport(t, root, tc.stage, tc.category, "09", "--task", "1", "--state", "in_progress")
			saysAll(t, nil, env.Error.Message, append([]string{tc.err.Error()}, tc.want...)...)
		})
	}
}

// Two calls claim one task at the same moment: the second reads the package
// before the first has written. The first writes; the second is refused as a
// conflict, retryable, writes nothing over the first, and on its next run is
// told by the state machine that the task is taken.
func TestTask_OneOfTwoClaimsMadeAtTheSameMomentIsRefused(t *testing.T) {
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	setTasks(t, dir, planTask(1, "pending", nil), planTask(2, "pending", []int{}))

	// The first call's write is held until another call has claimed the task.
	var other envelope.AdminEnvelope
	var otherCode int
	raced := false
	failWith(t, &saveProgress, func(spec *afspec.Spec, to string) error {
		if !raced {
			raced = true
			other, otherCode, _ = run(t, "--dir", root, "09", "--task", "1", "--state", "in_progress")
		}
		return spec.SaveProgress(to)
	})
	env, code, _ := run(t, "--dir", root, "09", "--task", "1,2", "--state", "in_progress")

	if otherCode != cli.ExitOK {
		t.Fatalf("the call that wrote first: code %d, %+v", otherCode, other.Error)
	}
	e := env.Error
	if code != cli.ExitFailed || e == nil || e.Stage != "task" || e.Category != envelope.CategoryConflict || !e.Retryable {
		t.Fatalf("the call that wrote second: code %d, error %+v; want a retryable conflict at stage task", code, e)
	}
	saysAll(t, nil, e.Message, "another call", afspec.ProgressFileName, "nothing was written")
	if got := onDisk(t, dir); got[1] != "in_progress" || got[2] != "pending" {
		t.Errorf("states on disk %v; want task 1 claimed once and task 2 untouched", got)
	}
	if r := env.Result; r == nil || len(r.Tasks) == 0 || r.Tasks[0].State != "in_progress" || len(r.Changes) != 0 {
		t.Errorf("result %+v; want the report of the package as the other call left it, without changes", r)
	}

	// Run again, the call is judged on what is there now.
	refusedWithReport(t, root, "task", envelope.CategoryLifecycle, "09", "--task", "1", "--state", "in_progress")
}

// A change sets updated_at, which is progress.json's, to now, in UTC, in RFC
// 3339, every time, and the progress is written with it.
func TestTask_SetsUpdatedAtOnEveryWrite(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	for _, state := range []string{"in_progress", "done"} {
		// The second call finds an old updated_at, and must leave a new one.
		setUpdatedAt(t, dir, "2000-01-01T00:00:00Z")
		start := time.Now().UTC().Truncate(time.Second)
		env, r := succeeds(t, root, "09", "--task", "1", "--state", state)
		got := updatedAtIn(t, dir)
		if got.Before(start) || got.After(time.Now().UTC()) {
			t.Errorf("to %s: updated_at %s; want the time of the call, from %s", state, got.Format(time.RFC3339), start.Format(time.RFC3339))
		}
		if onDisk(t, dir)[1] != state || r.UpdatedAt != loadSpec(t, dir).UpdatedAt {
			t.Errorf("to %s: on disk %v, result updated_at %q; want the state and the file's time (%+v)", state, onDisk(t, dir), r.UpdatedAt, env.Error)
		}
	}
}

// A write goes through Spec.SaveProgress, which writes progress.json alone:
// that file is replaced by a temporary one renamed over it, with the mode it
// had, and every other file of the package is the file it was, with the
// content and the mode it had.
func TestTask_AMoveRewritesProgressAlone(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	files := []string{"prd.md", afspec.RequirementsFileName, afspec.TasksFileName, afspec.ProgressFileName}
	var before []os.FileInfo
	for _, f := range files {
		if err := os.Chmod(filepath.Join(dir, f), 0o644); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		before = append(before, info)
	}
	was := treeBytes(t, dir)

	succeeds(t, root, "09", "--task", "1", "--state", "in_progress")

	for i, f := range files {
		info, err := os.Stat(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		if f != afspec.ProgressFileName {
			if !os.SameFile(before[i], info) || info.Mode().Perm() != 0o644 || treeBytes(t, dir)[f] != was[f] {
				t.Errorf("%s was replaced, changed or re-moded; a task move writes progress.json alone", f)
			}
			continue
		}
		if os.SameFile(before[i], info) {
			t.Errorf("%s was not replaced", f)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
			t.Errorf("%s has mode %v; want 0644, the mode it had", f, info.Mode().Perm())
		}
	}
	if exists(filepath.Join(dir, afspec.RenderedFileName)) {
		t.Error("a task move wrote spec.md, which never changes with the progress")
	}
}

// --dry-run runs every check and writes nothing, updated_at included, and
// returns the result the call would have produced, which the real call then
// produces.
func TestTask_ADryRunWritesNothingAndReportsTheChange(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	before := snapshot(t, root)
	env, code, _ := run(t, "--dir", root, "09", "--task", "1", "--state", "in_progress", "--dry-run")
	r := result(t, env)
	if code != cli.ExitOK || !r.DryRun || len(r.Changes) != 1 || r.Changes[0].ID != 1 || r.Changes[0].To != "in_progress" {
		t.Fatalf("code %d: dry_run %v, changes %+v", code, r.DryRun, r.Changes)
	}
	if after := snapshot(t, root); !maps.Equal(before, after) {
		t.Errorf("the repository changed:\nbefore %v\nafter  %v", before, after)
	}
	if r.UpdatedAt == "2026-09-08T09:00:00Z" || r.UpdatedAt == "" {
		t.Errorf("updated_at = %q; want the time the write would have set", r.UpdatedAt)
	}
	if r.TaskCounts == nil || r.TaskCounts.InProgress != 1 || r.Tasks[0].State != "in_progress" {
		t.Errorf("the result does not show the change: counts %+v", r.TaskCounts)
	}
	if !strings.HasSuffix(env.Summary, " (dry run, nothing written)") {
		t.Errorf("summary = %q", env.Summary)
	}
	real, _, _ := run(t, "--dir", root, "09", "--task", "1", "--state", "in_progress")
	if !slices.Equal(result(t, real).Changes, r.Changes) || result(t, real).DryRun {
		t.Errorf("the real call changed %+v; the dry run said %+v", result(t, real).Changes, r.Changes)
	}
}

// A dry run is refused exactly as the real call is.
func TestTask_ADryRunIsRefusedAsTheRealCallIs(t *testing.T) {
	t.Parallel()
	taken := newRepo(t)
	setTasks(t, pkgDir(taken, "09_agent_mode"), planTask(1, "in_progress", nil), planTask(2, "pending", []int{1}))
	unknown := newRepo(t)
	addProgressKey(t, pkgDir(unknown, "09_agent_mode"))

	for name, root := range map[string]string{"a taken task": taken, "unknown keys": unknown} {
		base := []string{"--dir", root, "09", "--task", "1", "--state", "in_progress"}
		real, realCode, _ := run(t, base...)
		dry, dryCode, _ := run(t, append(slices.Clone(base), "--dry-run")...)
		if realCode == cli.ExitOK || dryCode != realCode || real.Error == nil || dry.Error == nil {
			t.Errorf("%s: real exit %d, dry exit %d", name, realCode, dryCode)
			continue
		}
		if a, b := real.Error, dry.Error; !reflect.DeepEqual(a, b) {
			t.Errorf("%s: the dry run was refused as %+v; the real call as %+v", name, b, a)
		}
	}
}

// A dry run suggests the one call that makes the changes, naming the ids it
// resolved and keeping --force, and the call it suggests does what it said;
// with nothing to change it suggests nothing.
func TestTask_ADryRunSuggestsTheRealCall(t *testing.T) {
	t.Parallel()
	const dir = ".specs/09_agent_mode"
	for name, tc := range map[string]struct {
		tasks []map[string]any
		argv  []string
		want  envelope.Next
	}{
		// all names the two tasks and their integration task.
		"all, resolved to ids": {[]map[string]any{planTask(1, "pending", []int{}), planTask(2, "pending", []int{})},
			[]string{"--task", "all", "--state", "in_progress", "--force"},
			envelope.Next{Tool: "speca", Input: dir, Flags: []string{"--task", "1,2,3", "--state", "in_progress", "--force"}}},
		"a forced recovery of a dropped task": {[]map[string]any{planTask(1, "done", nil), planTask(2, "done", []int{1}), planTask(3, "dropped", nil)},
			[]string{"--task", "3", "--state", "pending", "--force"},
			envelope.Next{Tool: "speca", Input: dir, Flags: []string{"--task", "3", "--state", "pending", "--force"}}},
	} {
		t.Run(name, func(t *testing.T) {
			root := newRepo(t)
			setTasks(t, pkgDir(root, "09_agent_mode"), tc.tasks...)
			dry, r := succeeds(t, root, append([]string{"09", "--dry-run"}, tc.argv...)...)
			if len(dry.Next) != 1 || !sameCall(dry.Next[0], tc.want) || dry.Next[0].Why == "" {
				t.Fatalf("next = %+v; want one entry, %+v", dry.Next, tc.want)
			}
			real, code := followed(t, root, dry.Next[0])
			if code != cli.ExitOK || result(t, real).DryRun || !slices.Equal(result(t, real).Changes, r.Changes) ||
				!slices.Equal(warningCodes(real), warningCodes(dry)) {
				t.Errorf("the suggested call: code %d, changes %+v, warnings %v; the dry run said %+v, %v",
					code, result(t, real).Changes, warningCodes(real), r.Changes, warningCodes(dry))
			}
			for _, c := range r.Changes {
				if onDisk(t, pkgDir(root, "09_agent_mode"))[c.ID] != c.To {
					t.Errorf("task %d is not %s on disk", c.ID, c.To)
				}
			}
		})
	}

	root := newRepo(t)
	setTasks(t, pkgDir(root, "09_agent_mode"), planTask(1, "done", nil), planTask(2, "dropped", nil), integrationTask("done"))
	if env, _ := succeeds(t, root, "09", "--task", "all", "--state", "done", "--dry-run"); len(env.Next) != 0 {
		t.Errorf("no changes: next = %+v; want none", env.Next)
	}
}

// unknownKeys reads the key out of the library's message, and falls back to the
// whole message when it cannot; progressUnknownKeys keeps those of
// progress.json, the one file a task move writes.
func TestUnknownKeys_NamesTheKeysThatWouldBeLost(t *testing.T) {
	t.Parallel()
	entries := []afspec.ValidationEntry{
		{Check: "unknown_field", Artifact: "tasks.json", Message: "tasks.json: the key /traceability is not allowed by the schema (additionalProperties: false); remove it"},
		{Check: "unknown_field", Artifact: "tasks.json", Message: "tasks.json: the key /tasks/0/a b is not allowed by the schema (additionalProperties: false); remove it"},
		{Check: "unknown_field", Artifact: "progress.json", Message: "progress.json: the key /stale is not allowed by the schema (additionalProperties: false); remove it"},
		{Check: "unknown_field", Artifact: "progress.json", Message: "a message in other words"},
		{Check: "C4", Artifact: "progress.json", Message: "the key /x is not allowed by the schema"},
	}
	want := []string{"tasks.json /traceability", "tasks.json /tasks/0/a b", "progress.json /stale", "a message in other words"}
	if got := unknownKeys(entries); !slices.Equal(got, want) {
		t.Errorf("unknownKeys = %q; want %q", got, want)
	}
	if got, want := progressUnknownKeys(entries), want[2:]; !slices.Equal(got, want) {
		t.Errorf("progressUnknownKeys = %q; want %q", got, want)
	}
}

// recordAll records, for task 1 of the repository, one failing test for each
// of its criteria: T1 for REQ-1.1, T2 for REQ-1.2, T3 for REQ-1.3.
func (r *evidenceRepo) recordAll(t *testing.T, entries ...entry) {
	t.Helper()
	if len(entries) == 0 {
		entries = []entry{{Covers: "REQ-1.1", Tests: []string{"T1"}}, {Covers: "REQ-1.2", Tests: []string{"T2"}}, {Covers: "REQ-1.3", Tests: []string{"T3"}}}
	}
	fail := map[string]string{}
	for _, e := range entries {
		for _, test := range e.Tests {
			fail[test] = "fail"
		}
	}
	r.answer(t, fail)
	if env, code := r.record(t, 1, r.file(t, entries...)); code != cli.ExitOK {
		t.Fatalf("recording the evidence: code %d, error %+v", code, env.Error)
	}
	r.forget(t)
}

// close runs speca 05 --task <ids> --state <state> [extra].
func (r *evidenceRepo) move(t *testing.T, ids, state string, extra ...string) (envelope.AdminEnvelope, int) {
	t.Helper()
	env, code, _ := run(t, append([]string{"--dir", r.root, "05", "--task", ids, "--state", state}, extra...)...)
	return env, code
}

// A task closes on its evidence: every test runs again, passes, and has its
// passing run recorded beside its failing one, with the state, in the one
// write of progress.json.
func TestTask_ClosesATaskOnItsEvidence(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepo(t, true)
	r.recordAll(t)
	r.answer(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
	failed := r.evidenceOnDisk(t, 1)
	before := treeBytes(t, r.dir)

	env, code := r.move(t, "1", "done")
	if code != cli.ExitOK || onDisk(t, r.dir)[1] != "done" {
		t.Fatalf("code %d, error %+v; on disk %v", code, env.Error, onDisk(t, r.dir))
	}
	ev := r.evidenceOnDisk(t, 1)
	for i, e := range ev {
		got := e.Tests[0]
		if got.Passed == nil || got.Passed.At == "" || got.Passed.Tree == nil || !reflect.DeepEqual(got.Failed, failed[i].Tests[0].Failed) {
			t.Errorf("%s %s recorded as %+v; want its failed run kept and a passed run on a tree", e.Covers, got.Test, got)
		}
	}
	if asked := r.askedTests(t); !slices.Equal(asked, []string{"T1", "T2", "T3"}) {
		t.Errorf("the close ran %v; want each test once", asked)
	}
	if want := []envelope.Change{{Kind: "task", ID: 1, From: "in_progress", To: "done"}}; !slices.Equal(result(t, env).Changes, want) {
		t.Errorf("changes %+v; want %+v", result(t, env).Changes, want)
	}
	after := treeBytes(t, r.dir)
	for name := range before {
		if name != afspec.ProgressFileName && before[name] != after[name] {
			t.Errorf("%s changed; want progress.json alone written", name)
		}
	}
}

// A test whose check runs in an environment is held to its failing run at
// the close, as any test is, and is neither run nor recorded passing there:
// the gate does not have its environment.
func TestTask_ClosesATaskWithoutRunningItsEnvironmentTests(t *testing.T) {
	t.Parallel()
	cluster := func(dir string) { setEnvironments(t, dir, map[string]string{"REQ-1.1": "cluster"}) }
	r := newEvidenceRepoWith(t, true, nil, cluster)
	r.recordAll(t)
	r.answer(t, map[string]string{"T1": "fail", "T2": "pass", "T3": "pass"})
	env, code := r.move(t, "1", "done")
	if code != cli.ExitOK || onDisk(t, r.dir)[1] != "done" {
		t.Fatalf("code %d, error %+v; on disk %v", code, env.Error, onDisk(t, r.dir))
	}
	ev := r.evidenceOnDisk(t, 1)
	if got := testOf(ev, "REQ-1.1", "T1"); got.Failed == nil || got.Passed != nil {
		t.Errorf("T1 recorded as %+v; want its failing run and no passing run", got)
	}
	for _, c := range [][2]string{{"REQ-1.2", "T2"}, {"REQ-1.3", "T3"}} {
		if got := testOf(ev, c[0], c[1]); got.Passed == nil {
			t.Errorf("%s recorded as %+v; want a passing run", c[1], got)
		}
	}
	if asked := r.askedTests(t); !slices.Equal(asked, []string{"T2", "T3"}) {
		t.Errorf("the close ran %v; want T2 and T3 alone", asked)
	}

	r = newEvidenceRepoWith(t, true, nil, cluster)
	r.recordAll(t)
	editJSON(t, filepath.Join(r.dir, afspec.ProgressFileName), func(m map[string]any) {
		test := m["tasks"].([]any)[0].(map[string]any)["evidence"].([]any)[0].(map[string]any)["tests"].([]any)[0].(map[string]any)
		delete(test, "failed")
	})
	r.answer(t, map[string]string{"T2": "pass", "T3": "pass"})
	env, code = r.move(t, "1", "done")
	if code != cli.ExitFailed || env.Error == nil || !strings.Contains(env.Error.Message, "T1 has no failing run") {
		t.Errorf("without T1's failing run: code %d, error %+v; want the close refused naming T1", code, env.Error)
	}
}

// A task that fails a check of the close is not closed, and neither is any
// other task of the call: the refusal names each criterion without an entry,
// each test without a failing run and each test that does not pass, and
// offers --force.
func TestTask_RefusesToCloseATaskWithoutItsEvidence(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		setup func(t *testing.T, r *evidenceRepo)
		ids   string
		says  []string
	}{
		"a criterion with no entry": {func(t *testing.T, r *evidenceRepo) {
			r.recordAll(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}}, entry{Covers: "REQ-1.2", Tests: []string{"T2"}})
			r.answer(t, map[string]string{"T1": "pass", "T2": "pass"})
		}, "1", []string{"REQ-1.3"}},
		"a test with no failing run": {func(t *testing.T, r *evidenceRepo) {
			r.recordAll(t)
			editJSON(t, filepath.Join(r.dir, afspec.ProgressFileName), func(m map[string]any) {
				task := m["tasks"].([]any)[0].(map[string]any)
				test := task["evidence"].([]any)[1].(map[string]any)["tests"].([]any)[0].(map[string]any)
				delete(test, "failed")
			})
			r.answer(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
		}, "1", []string{"T2", "no failing run"}},
		"a test that fails now": {func(t *testing.T, r *evidenceRepo) {
			r.recordAll(t)
			r.answer(t, map[string]string{"T1": "fail", "T2": "pass", "T3": "pass"})
		}, "1", []string{"T1", "fail"}},
		"a test that is missing now": {func(t *testing.T, r *evidenceRepo) {
			r.recordAll(t)
			r.answer(t, map[string]string{"T2": "pass", "T3": "pass"})
		}, "1", []string{"T1", "missing"}},
		"two tasks, one of them not ready to close": {func(t *testing.T, r *evidenceRepo) {
			setTaskState(t, r.dir, 2, "in_progress")
			r.recordAll(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}})
			r.answer(t, map[string]string{"T4": "fail", "T5": "fail"})
			if env, code := r.record(t, 2, r.file(t, entry{Covers: "REQ-2.1", Tests: []string{"T4"}}, entry{Covers: "REQ-2.2", Tests: []string{"T5"}})); code != cli.ExitOK {
				t.Fatalf("recording task 2: %+v", env.Error)
			}
			r.answer(t, map[string]string{"T1": "pass", "T4": "pass", "T5": "pass"})
		}, "1,2", []string{"task 1", "REQ-1.2", "REQ-1.3"}},
		// The close runs a test that does not pass once, and does not ask
		// whether it would pass run again.
		"a test that would pass run again": {func(t *testing.T, r *evidenceRepo) {
			a := &allRoot{root: r.root, bin: r.bin}
			cmd := a.command(t, "seq")
			r.setCommand(t, &cmd)
			a.answer(t, "seq", map[string][]string{"T1": {"fail", "fail", "pass"}, "T2": {"fail", "pass"}, "T3": {"fail", "pass"}})
			r.recordAll(t)
			r.write(t, "impl/behaviour", "changed")
			writeFile(t, filepath.Join(r.bin, "seq.calls"), "")
		}, "1", []string{"T1", "fail"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepo(t, true)
			tc.setup(t, r)
			before := treeBytes(t, r.dir)
			env, code := r.move(t, tc.ids, "done")
			e := refusedAtEvidence(t, env, code, before, treeBytes(t, r.dir))
			saysAll(t, []string{name}, e.Message, tc.says...)
			if calls := filepath.Join(r.bin, "seq.calls"); name == "a test that would pass run again" {
				if n := len(strings.Split(strings.TrimSpace(readFile(t, calls)), "\n")); n != 1 {
					t.Errorf("the close called the tests %d times; want once", n)
				}
			}
			if e.FixHint == nil || e.FixHint.Flag != "--force" {
				t.Errorf("fix_hint %+v; want --force", e.FixHint)
			}
		})
	}
}

// The integration task closes on a smoke test for every execution path, which
// must pass and need not have failed first.
func TestTask_ClosesTheIntegrationTaskOnItsSmokeTests(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepo(t, true, "done", "done", "in_progress")
	r.answer(t, map[string]string{"S1": "pass"})
	if env, code := r.record(t, 3, r.file(t, entry{Covers: "PATH-1", Tests: []string{"S1"}})); code != cli.ExitOK {
		t.Fatalf("recording: %+v", env.Error)
	}
	if env, code := r.move(t, "3", "done"); code != cli.ExitOK {
		t.Fatalf("closing: code %d, error %+v", code, env.Error)
	}
	if got := testOf(r.evidenceOnDisk(t, 3), "PATH-1", "S1"); got == nil || got.Failed != nil || got.Passed == nil {
		t.Errorf("S1 recorded as %+v; want a passed run and no failed one", got)
	}

	unmapped := newEvidenceRepo(t, true, "done", "done", "in_progress")
	before := treeBytes(t, unmapped.dir)
	env, code := unmapped.move(t, "3", "done")
	e := refusedAtEvidence(t, env, code, before, treeBytes(t, unmapped.dir))
	saysAll(t, []string{"unmapped"}, e.Message, "PATH-1")
}

// Each exempt entry of a task that closes is a low warning naming the task,
// the criterion and the reason.
func TestTask_WarnsOfEachExemptEntryAtTheClose(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepo(t, true)
	r.recordAll(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}}, entry{Covers: "REQ-1.2", Tests: []string{"T2"}, NoRed: "already reported"},
		entry{Covers: "REQ-1.3", Tests: []string{"T3"}})
	r.answer(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
	env, code := r.move(t, "1", "done")
	if code != cli.ExitOK {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	var found []envelope.Warning
	for _, w := range env.Warnings {
		if w.Code == "evidence_no_red" {
			found = append(found, w)
		}
	}
	if len(found) != 1 || found[0].Severity != "low" {
		t.Fatalf("warnings %+v; want one low evidence_no_red", env.Warnings)
	}
	saysAll(t, []string{"no_red"}, found[0].Message, "task 1", "REQ-1.2", "already reported")
}

// --force closes a task without the checks and without running a test,
// keeps its evidence as it is, and says so, high.
func TestTask_ForceClosesWithoutTheChecks(t *testing.T) {
	t.Parallel()
	for name, partial := range map[string]bool{"no evidence": false, "partial evidence": true} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepo(t, true)
			if partial {
				r.recordAll(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}})
			}
			kept := r.evidenceOnDisk(t, 1)
			env, code := r.move(t, "1", "done", "--force")
			if code != cli.ExitOK || onDisk(t, r.dir)[1] != "done" {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if asked := r.askedTests(t); len(asked) != 0 {
				t.Errorf("the forced close ran %v; want no test", asked)
			}
			if c := result(t, env).Changes; len(c) != 1 || !c[0].Forced {
				t.Errorf("changes %+v; want the close marked forced", c)
			}
			var found bool
			for _, w := range env.Warnings {
				found = found || (w.Code == "task_evidence_forced" && w.Severity == "high" && strings.Contains(w.Message, "task 1"))
			}
			if !found {
				t.Errorf("warnings %+v; want a high task_evidence_forced naming task 1", env.Warnings)
			}
			if got := r.evidenceOnDisk(t, 1); !reflect.DeepEqual(got, kept) {
				t.Errorf("evidence %+v after the forced close; want it as it was, %+v", got, kept)
			}
			// The record keeps that the task was forced, and when.
			forced, _ := r.rawTask(t, 1)["forced"].(string)
			if _, err := time.Parse(time.RFC3339, forced); err != nil {
				t.Errorf("progress.json records forced as %q; want the time of the close", forced)
			}
			_, raw := rawRun(t, "--dir", r.root, "05")
			var tasks []map[string]any
			if err := json.Unmarshal(raw["tasks"], &tasks); err != nil || len(tasks) == 0 || tasks[0]["forced"] != forced || forced == "" {
				t.Errorf("the report shows task 1 as %v (%v); want forced %q", tasks, err, forced)
			}
		})
	}

	// A package whose tasks close without evidence has no check to go past.
	root := newRepo(t)
	dir := activePackage(t, root, "03_a", "03", "a", planTask(1, "in_progress", nil), integrationTask("pending"))
	succeeds(t, root, "03_a", "--task", "1", "--state", "done", "--force")
	if strings.Contains(readFile(t, filepath.Join(dir, afspec.ProgressFileName)), "forced") {
		t.Errorf("progress.json of a package that needs no evidence records a forced close:\n%s", readFile(t, filepath.Join(dir, afspec.ProgressFileName)))
	}
}

// A task that moves back to pending loses its evidence, its work being done
// again; a task dropped needs none.
func TestTask_ReopeningATaskRemovesItsEvidence(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		close  bool
		argv   []string
		forced bool
	}{
		"in progress to pending":        {close: false},
		"done to pending":               {close: true},
		"done to pending, with --force": {close: true, argv: []string{"--force"}},
		"forced done to pending":        {close: true, forced: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepoTouching(t, true, []string{"impl/"})
			r.recordAll(t)
			if tc.close {
				r.answer(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
				var how []string
				if tc.forced {
					how = []string{"--force"}
				}
				if env, code := r.move(t, "1", "done", how...); code != cli.ExitOK {
					t.Fatalf("closing: %+v", env.Error)
				}
			}
			editJSON(t, filepath.Join(r.dir, afspec.ProgressFileName), func(m map[string]any) {
				m["tasks"].([]any)[0].(map[string]any)["mutation"] = map[string]any{"killed": 4, "total": 6}
			})
			if r.touchedOf(t, 1) == nil {
				t.Fatal("the task has no touched files to lose")
			}
			if env, code := r.move(t, "1", "pending", tc.argv...); code != cli.ExitOK {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if got := r.evidenceOnDisk(t, 1); got != nil {
				t.Errorf("evidence %+v; want none", got)
			}
			for _, key := range []string{"forced", "mutation", "touched"} {
				if left, ok := r.rawTask(t, 1)[key]; ok {
					t.Errorf("%s is still %v; want it removed with the evidence", key, left)
				}
			}
		})
	}

	r := newEvidenceRepo(t, true, "done", "pending", "pending")
	r.forget(t)
	if env, code := r.move(t, "2", "dropped"); code != cli.ExitOK || onDisk(t, r.dir)[2] != "dropped" {
		t.Fatalf("dropping: code %d, error %+v", code, env.Error)
	}
	if asked := r.askedTests(t); len(asked) != 0 {
		t.Errorf("dropping ran %v; want no test", asked)
	}
}

// A dry-run close runs the tests and the checks and writes nothing: its
// result is the real close's, and so is its refusal.
func TestTask_ADryRunCloseWritesNothing(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepo(t, true)
	r.recordAll(t)
	r.answer(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
	before := treeBytes(t, r.dir)
	env, code := r.move(t, "1", "done", "--dry-run")
	if code != cli.ExitOK || !result(t, env).DryRun || result(t, env).Tasks[0].State != "done" {
		t.Fatalf("code %d, error %+v; want a dry run that closes task 1", code, env.Error)
	}
	if ev := result(t, env).Tasks[0].Evidence; len(ev) != 3 || ev[0].Tests[0].Passed == nil {
		t.Errorf("the dry run reported %+v; want the passed runs the close would record", ev)
	}
	if !maps.Equal(before, treeBytes(t, r.dir)) {
		t.Error("the dry run wrote to the package")
	}
	if asked := r.askedTests(t); len(asked) != 3 {
		t.Errorf("the dry run ran %v; want the three tests", asked)
	}

	r.answer(t, map[string]string{"T1": "fail", "T2": "pass", "T3": "pass"})
	dry, dryCode := r.move(t, "1", "done", "--dry-run")
	real, realCode := r.move(t, "1", "done")
	if dryCode != cli.ExitFailed || realCode != cli.ExitFailed || dry.Error.Message != real.Error.Message {
		t.Errorf("the dry run's refusal %+v; want the real call's, %+v", dry.Error, real.Error)
	}
}

// withFiles are the three entries of task 1, each naming the file of its test.
func withFiles() []entry {
	return []entry{
		{Covers: "REQ-1.1", Tests: []string{"T1"}, Files: []string{"a/x_test.go"}},
		{Covers: "REQ-1.2", Tests: []string{"T2"}, Files: []string{"a/y_test.go"}},
		{Covers: "REQ-1.3", Tests: []string{"T3"}, Files: []string{"a/y_test.go"}},
	}
}

// recordFiles writes the two test files and the implementation file of task
// 1, records the failing runs of the entries, which name them, and then
// changes the implementation, so that the tests may pass.
func (r *evidenceRepo) recordFiles(t *testing.T, entries ...entry) {
	t.Helper()
	r.write(t, "a/x_test.go", "one")
	r.write(t, "a/y_test.go", "two")
	r.write(t, "a/impl.go", "before")
	r.recordAll(t, entries...)
	r.write(t, "a/impl.go", "after")
	r.answer(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
}

// The close is held to the files of the failing run: with each as it was the
// task closes, and with one changed or gone it does not, the refusal naming
// that file and the two ways on.
func TestTask_HoldsTheCloseToTheFilesOfTheFailingRun(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change  func(t *testing.T, r *evidenceRepo)
		refused []string
		silent  string
	}{
		"each file as it was": {change: func(*testing.T, *evidenceRepo) {}},
		"a byte appended": {change: func(t *testing.T, r *evidenceRepo) { r.write(t, "a/x_test.go", "one!") },
			refused: []string{"a/x_test.go"}, silent: "a/y_test.go"},
		"a file gone": {change: func(t *testing.T, r *evidenceRepo) {
			if err := os.Remove(filepath.Join(r.root, "a", "x_test.go")); err != nil {
				t.Fatal(err)
			}
		}, refused: []string{"a/x_test.go"}, silent: "a/y_test.go"},
		"the file of the second entry changed": {change: func(t *testing.T, r *evidenceRepo) { r.write(t, "a/y_test.go", "two!") },
			refused: []string{"a/y_test.go"}, silent: "a/x_test.go"},
		"a file replaced by a link to its copy": {change: func(t *testing.T, r *evidenceRepo) {
			copied := filepath.Join(t.TempDir(), "x_test.go")
			writeFile(t, copied, "one")
			link := filepath.Join(r.root, "a", "x_test.go")
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(copied, link); err != nil {
				t.Fatal(err)
			}
		}, refused: []string{"a/x_test.go"}, silent: "a/y_test.go"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepo(t, true)
			r.recordFiles(t, withFiles()...)
			tc.change(t, r)
			before := treeBytes(t, r.dir)
			env, code := r.move(t, "1", "done")
			if tc.refused == nil {
				if code != cli.ExitOK || onDisk(t, r.dir)[1] != "done" {
					t.Fatalf("code %d, error %+v; on disk %v", code, env.Error, onDisk(t, r.dir))
				}
				if ws := warningsOf(env, "evidence_test_changed"); len(ws) != 0 {
					t.Errorf("warnings %+v; want none about the files", ws)
				}
				return
			}
			e := refusedAtEvidence(t, env, code, before, treeBytes(t, r.dir))
			saysAll(t, []string{name}, e.Message, append(tc.refused, "--evidence", "changed_after_red")...)
			if strings.Contains(e.Message, tc.silent) {
				t.Errorf("the refusal names %s, which is as it was: %s", tc.silent, e.Message)
			}
		})
	}
}

// A task whose entry declares the change of its file closes: the file's hash
// at the close is stored beside the one of the failing run, and a medium
// warning names the entry, the file and the reason.
func TestTask_ClosesADeclaredChangeWithItsTwoHashes(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepo(t, true)
	r.recordFiles(t, withFiles()...)
	r.write(t, "a/x_test.go", "one, corrected")
	reason := "the assertion compared the wrong field"
	declared := withFiles()
	declared[0].ChangedAfterRed = reason
	if env, code := r.record(t, 1, r.file(t, declared...)); code != cli.ExitOK {
		t.Fatalf("declaring the change: code %d, error %+v", code, env.Error)
	}
	env, code := r.move(t, "1", "done")
	if code != cli.ExitOK || onDisk(t, r.dir)[1] != "done" {
		t.Fatalf("code %d, error %+v; on disk %v", code, env.Error, onDisk(t, r.dir))
	}
	files := rawFiles(r.rawEntry(t, 1, "REQ-1.1"))
	if len(files) != 1 || files[0]["red"] != sha256Of("one") || files[0]["green"] != sha256Of("one, corrected") {
		t.Errorf("the files are %v; want the hash of the failing run as red and the hash at the close as green", files)
	}
	if other := rawFiles(r.rawEntry(t, 1, "REQ-1.2")); len(other) != 1 || other[0]["green"] != nil {
		t.Errorf("the files of an entry whose file is as it was are %v; want no green", other)
	}
	w := oneWarning(t, env, "evidence_test_changed", "medium")
	saysAll(t, []string{"evidence_test_changed"}, w.Message, "REQ-1.1", "a/x_test.go", reason)
}

// An entry of an implement task that names no files is a low warning at the
// close, naming the entry; an entry of the integration task is none.
func TestTask_WarnsOfEachEntryThatNamesNoFiles(t *testing.T) {
	t.Parallel()
	t.Run("one entry of three names none", func(t *testing.T) {
		r := newEvidenceRepo(t, true)
		entries := withFiles()
		entries[1].Files = nil
		r.recordFiles(t, entries...)
		env, code := r.move(t, "1", "done")
		if code != cli.ExitOK {
			t.Fatalf("code %d, error %+v", code, env.Error)
		}
		w := oneWarning(t, env, "evidence_files_unnamed", "low")
		saysAll(t, []string{"evidence_files_unnamed"}, w.Message, "REQ-1.2")
	})
	t.Run("every entry names its files", func(t *testing.T) {
		r := newEvidenceRepo(t, true)
		r.recordFiles(t, withFiles()...)
		env, code := r.move(t, "1", "done")
		if code != cli.ExitOK {
			t.Fatalf("code %d, error %+v", code, env.Error)
		}
		if ws := warningsOf(env, "evidence_files_unnamed"); len(ws) != 0 {
			t.Errorf("warnings %+v; want none", ws)
		}
	})
	t.Run("the integration task", func(t *testing.T) {
		r := newEvidenceRepo(t, true, "done", "done", "in_progress")
		r.answer(t, map[string]string{"S1": "pass"})
		if env, code := r.record(t, 3, r.file(t, entry{Covers: "PATH-1", Tests: []string{"S1"}})); code != cli.ExitOK {
			t.Fatalf("recording: %+v", env.Error)
		}
		r.write(t, "a/impl.go", "after")
		env, code := r.move(t, "3", "done")
		if code != cli.ExitOK {
			t.Fatalf("code %d, error %+v", code, env.Error)
		}
		if ws := warningsOf(env, "evidence_files_unnamed"); len(ws) != 0 {
			t.Errorf("warnings %+v; want none for the integration task", ws)
		}
	})
}

// A test that passes on the very tree it failed on proves nothing about a
// change: the close is refused, naming the test.
func TestTask_RefusesACloseOnTheTreeOfTheFailingRun(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepo(t, true)
	all := map[string]string{"T1": "fail", "T2": "fail", "T3": "fail"}
	r.answerAlone(t, all)
	if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}},
		entry{Covers: "REQ-1.2", Tests: []string{"T2"}}, entry{Covers: "REQ-1.3", Tests: []string{"T3"}})); code != cli.ExitOK {
		t.Fatalf("recording: code %d, error %+v", code, env.Error)
	}
	r.answerAlone(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
	before := treeBytes(t, r.dir)
	env, code := r.move(t, "1", "done")
	e := refusedAtEvidence(t, env, code, before, treeBytes(t, r.dir))
	saysAll(t, []string{"the refusal"}, e.Message, "T1", "nothing changed", "not deterministic")

	r.write(t, "a/impl.go", "the change")
	if env, code := r.move(t, "1", "done"); code != cli.ExitOK || onDisk(t, r.dir)[1] != "done" {
		t.Fatalf("with a file changed: code %d, error %+v", code, env.Error)
	}
}

// A task whose entries all name their test files, and whose touches name
// other files too, does not close when none of those other files changed,
// appeared or disappeared since the evidence was recorded. The rule needs
// both, so without either the task closes.
func TestTask_RefusesACloseThatChangedOnlyTests(t *testing.T) {
	t.Parallel()
	touches := []string{"a/impl.go", "a/new.go", "a/x_test.go"}
	changeTest := func(t *testing.T, r *evidenceRepo) {
		r.write(t, "a/x_test.go", "one, corrected")
		declared := withFiles()
		declared[0].ChangedAfterRed = "the assertion compared the wrong field"
		if env, code := r.record(t, 1, r.file(t, declared...)); code != cli.ExitOK {
			t.Fatalf("declaring the change: code %d, error %+v", code, env.Error)
		}
	}
	changeOther := func(t *testing.T, r *evidenceRepo) { r.write(t, "c/other.go", "changed") }
	for name, tc := range map[string]struct {
		touches []string
		entries func() []entry
		many    bool
		change  func(t *testing.T, r *evidenceRepo)
		refused bool
	}{
		"only the test file changed":      {touches: touches, change: changeTest, refused: true},
		"only a file not touched changed": {touches: touches, change: changeOther, refused: true},
		"a touched file changed":          {touches: touches, change: func(t *testing.T, r *evidenceRepo) { r.write(t, "a/impl.go", "after") }},
		"a touched file appeared":         {touches: touches, change: func(t *testing.T, r *evidenceRepo) { r.write(t, "a/new.go", "new") }},
		"a touched file disappeared": {touches: touches, change: func(t *testing.T, r *evidenceRepo) {
			if err := os.Remove(filepath.Join(r.root, "a", "impl.go")); err != nil {
				t.Fatal(err)
			}
		}},
		"an entry names no files": {touches: touches, change: changeOther, entries: func() []entry {
			e := withFiles()
			e[2].Files = nil
			return e
		}},
		"the touches name the test file alone": {touches: []string{"a/x_test.go"}, change: changeTest},
		"the touches were not hashed":          {touches: []string{"a/impl.go", "big"}, many: true, change: changeOther},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepoTouching(t, true, tc.touches)
			r.write(t, "a/x_test.go", "one")
			r.write(t, "a/y_test.go", "two")
			r.write(t, "a/impl.go", "before")
			r.write(t, "c/other.go", "before")
			if tc.many {
				for i := range 201 {
					r.write(t, fmt.Sprintf("big/f%03d.go", i), "x")
				}
			}
			entries := withFiles()
			if tc.entries != nil {
				entries = tc.entries()
			}
			r.recordAll(t, entries...)
			r.answerAlone(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
			tc.change(t, r)
			before := treeBytes(t, r.dir)
			env, code := r.move(t, "1", "done")
			if !tc.refused {
				if code != cli.ExitOK || onDisk(t, r.dir)[1] != "done" {
					t.Fatalf("code %d, error %+v; want the task closed", code, env.Error)
				}
				return
			}
			e := refusedAtEvidence(t, env, code, before, treeBytes(t, r.dir))
			saysAll(t, []string{name}, e.Message, "only tests changed", "2 files")
			if e.FixHint == nil || e.FixHint.Flag != "--force" {
				t.Errorf("fix hint %+v; want the flag --force", e.FixHint)
			}
		})
	}
}

// Outside a git work tree there is no tree to compare and no touched file
// recorded: the task closes on its tests, with one low warning that says so.
func TestTask_ClosesOutsideAGitWorkTreeWithAWarning(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepoTouching(t, false, []string{"a/impl.go"})
	r.write(t, "a/impl.go", "before")
	r.recordAll(t)
	r.answerAlone(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
	env, code := r.move(t, "1", "done")
	if code != cli.ExitOK || onDisk(t, r.dir)[1] != "done" {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	for _, e := range r.evidenceOnDisk(t, 1) {
		for _, test := range e.Tests {
			if test.Failed == nil || test.Passed == nil || test.Failed.Tree != nil || test.Passed.Tree != nil {
				t.Errorf("%s: failed %+v, passed %+v; want both runs, neither with a tree", test.Test, test.Failed, test.Passed)
			}
		}
	}
	if got := r.touchedOf(t, 1); got != nil {
		t.Errorf("touched is %v; want none", got)
	}
	oneWarning(t, env, "evidence_no_tree", "low")
}

// A task is opened from the commit it starts on: the claim and the commit
// HEAD names are written to progress.json together, and nothing else changes.
func TestTask_BeginOpensATaskFromTheCommitItStartsOn(t *testing.T) {
	g := newTaskRepo(t)
	head := git(t, g.root, "rev-parse", "HEAD")

	r := g.begin(t, "1")
	if r.Task == nil || r.Task.ID != 1 || r.Task.State != "in_progress" || r.Task.StartedFrom != head || r.Resumed {
		t.Fatalf("result.task %+v, resumed %v; want task 1 in_progress started from %s", r.Task, r.Resumed, head)
	}
	if e := progressEntry(t, g.dir, 1); e["state"] != "in_progress" || e["started_from"] != head || len(e) != 3 {
		t.Errorf("progress.json holds %v for task 1; want {id 1, state in_progress, started_from %s}", e, head)
	}
	if status := git(t, g.root, "status", "--porcelain"); status != "M .specs/05_gate/progress.json" {
		t.Errorf("git status %q; want progress.json alone changed", status)
	}
}

// With --markdown-file, --begin writes the task's scoped render, the bytes
// specr writes for the same task.
func TestTask_BeginWritesTheTasksScopedRender(t *testing.T) {
	g := newTaskRepo(t)
	path := filepath.Join(t.TempDir(), "a.md")

	r := g.begin(t, "2", "--markdown-file", path)
	if r.MarkdownFile != path {
		t.Errorf("result.markdown_file %q; want %q", r.MarkdownFile, path)
	}
	if got, want := readFile(t, path), g.specrRender(t, "2"); got != want {
		t.Errorf("the render --begin wrote differs from specr's:\n%s\n--- specr ---\n%s", got, want)
	}
}

// A second --begin of a task in progress answers it as it stands, from the
// commit it started on, writes nothing to the package, and writes the render
// asked for.
func TestTask_BeginAgainResumesTheTask(t *testing.T) {
	g := newTaskRepo(t)
	first := git(t, g.root, "rev-parse", "HEAD")
	g.begin(t, "1")
	writeFile(t, filepath.Join(g.root, "a.go"), "package a\n")
	g.commit(t, "a change mid-task")
	before := readFile(t, filepath.Join(g.dir, afspec.ProgressFileName))
	path := filepath.Join(t.TempDir(), "r.md")

	r := g.begin(t, "1", "--markdown-file", path)
	if !r.Resumed || r.Task == nil || r.Task.StartedFrom != first || r.Task.State != "in_progress" {
		t.Fatalf("resumed %v, task %+v; want task 1 resumed, started from %s", r.Resumed, r.Task, first)
	}
	if after := readFile(t, filepath.Join(g.dir, afspec.ProgressFileName)); after != before {
		t.Errorf("progress.json changed:\n%s\nwas\n%s", after, before)
	}
	if got, want := readFile(t, path), g.specrRender(t, "1"); got != want {
		t.Errorf("the render differs from specr's")
	}
}

// --begin is refused, writing nothing, outside a git work tree, before the
// first commit, on a task claimed without a start commit, and on a task that
// is done or dropped.
func TestTask_BeginRefusesWhatItCannotOpen(t *testing.T) {
	for name, tc := range map[string]struct {
		setup           func(t *testing.T) *gateRepo
		stage, category string
		says            func(g *gateRepo) []string
	}{
		"outside a git work tree": {func(t *testing.T) *gateRepo {
			g := newGateDir(t)
			activate(t, g.dir)
			return g
		}, "git", "input", func(g *gateRepo) []string { return []string{g.root} }},
		"no commit": {func(t *testing.T) *gateRepo {
			g := newGateDir(t)
			activate(t, g.dir)
			git(t, g.root, "init", "-q")
			return g
		}, "git", "input", func(g *gateRepo) []string { return []string{g.root} }},
		"in progress without a start commit": {func(t *testing.T) *gateRepo {
			g := newTaskRepo(t)
			succeeds(t, g.root, "05", "--task", "1", "--state", "in_progress")
			return g
		}, "task", "input", func(*gateRepo) []string { return []string{"--state done"} }},
		"done with a start commit": {func(t *testing.T) *gateRepo {
			g := newTaskRepo(t)
			g.begin(t, "1")
			succeeds(t, g.root, "05", "--task", "1", "--state", "done")
			if progressEntry(t, g.dir, 1)["started_from"] == nil {
				t.Fatal("task 1 lost its start commit when it was closed")
			}
			return g
		}, "task", "lifecycle", nil},
		"dropped": {func(t *testing.T) *gateRepo {
			g := newTaskRepo(t)
			succeeds(t, g.root, "05", "--task", "1", "--state", "dropped")
			return g
		}, "task", "lifecycle", nil},
	} {
		t.Run(name, func(t *testing.T) {
			g := tc.setup(t)
			before := treeBytes(t, g.dir)
			path := filepath.Join(t.TempDir(), "r.md")

			env, code, _ := run(t, "--dir", g.root, "05", "--task", "1", "--begin", "--markdown-file", path)
			e := env.Error
			if code != cli.ExitFailed || e == nil || e.Stage != tc.stage || e.Category != tc.category {
				t.Fatalf("code %d, error %+v; want exit 1 at stage %s, category %s", code, e, tc.stage, tc.category)
			}
			if tc.says != nil {
				saysAll(t, []string{name}, e.Message, tc.says(g)...)
			}
			if !maps.Equal(before, treeBytes(t, g.dir)) {
				t.Errorf("the package changed")
			}
			if exists(path) {
				t.Errorf("the render %s was written", path)
			}
		})
	}
}

// --finish closes a task on a passing gate with one commit of every change,
// its message the file's text with the Spec trailer added to its trailer
// block; in a package that requires evidence it records the passing runs the
// close made.
func TestTask_FinishClosesATaskWithACommit(t *testing.T) {
	for name, tc := range map[string]struct{ message, want string }{
		"a message without trailers": {"feat: add the widget\n\nREQ-1.1 -> TestWidget\n",
			"feat: add the widget\n\nREQ-1.1 -> TestWidget\n\nSpec: 05_gate, task 1"},
		"a message ending in a trailer": {"feat: add the widget\n\nREQ-1.1 -> TestWidget\n\nDeviation: {\"key\": \"D1\", \"reason\": \"r\"}\n",
			"feat: add the widget\n\nREQ-1.1 -> TestWidget\n\nDeviation: {\"key\": \"D1\", \"reason\": \"r\"}\nSpec: 05_gate, task 1"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newTaskRepo(t)
			g.begin(t, "1")
			writeFile(t, filepath.Join(g.root, "widget.go"), "package widget\n")
			old := git(t, g.root, "rev-parse", "HEAD")

			env, code := g.finish(t, "1", messageFile(t, tc.message))
			if code != cli.ExitOK || env.Result == nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			head := git(t, g.root, "rev-parse", "HEAD")
			if parent := git(t, g.root, "rev-parse", "HEAD^"); parent != old {
				t.Errorf("HEAD^ is %s; want the old HEAD %s", parent, old)
			}
			if got := git(t, g.root, "log", "-1", "--format=%B"); got != tc.want {
				t.Errorf("the message is %q; want %q", got, tc.want)
			}
			trailers := git(t, g.root, "-c", "trailer.separators=:", "interpret-trailers", "--parse", filepath.Join(g.root, ".git", "COMMIT_EDITMSG"))
			if !strings.HasSuffix(trailers, "Spec: 05_gate, task 1") || strings.Contains(tc.message, "Deviation") != strings.Contains(trailers, "Deviation:") {
				t.Errorf("the trailers git reads are %q; want the file's, then the Spec trailer", trailers)
			}
			if e := committedEntry(t, g.root, g.dir, 1); e.State != "done" {
				t.Errorf("the committed progress.json holds task 1 %s; want done", e.State)
			}
			if status := git(t, g.root, "status", "--porcelain"); status != "" {
				t.Errorf("git status %q; want a clean tree", status)
			}
			if env.Result.Commit != head || env.Result.Gate == nil || env.Result.Gate.Verdict != "pass" {
				t.Errorf("result.commit %q, gate %+v; want %s and a pass", env.Result.Commit, env.Result.Gate, head)
			}
		})
	}

	t.Run("a package that requires evidence", func(t *testing.T) {
		r := newEvidenceRepoWith(t, true, nil, func(dir string) {
			passingGate(t, dir)
		}, "pending", "pending", "pending")
		git(t, r.root, "add", "-A")
		git(t, r.root, "commit", "-q", "-m", "activate")
		if env, code, _ := run(t, "--dir", r.root, "05", "--task", "1", "--begin"); code != cli.ExitOK {
			t.Fatalf("--begin: code %d, error %+v", code, env.Error)
		}
		r.recordAll(t)
		r.answer(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})

		env, code, _ := run(t, "--dir", r.root, "05", "--task", "1", "--finish", "--message", messageFile(t, "feat: close on evidence\n"))
		if code != cli.ExitOK {
			t.Fatalf("code %d, error %+v", code, env.Error)
		}
		e := committedEntry(t, r.root, r.dir, 1)
		if e.State != "done" || len(e.Evidence) != 3 {
			t.Fatalf("the committed entry %+v; want task 1 done with its three entries", e)
		}
		for _, entry := range e.Evidence {
			if tt := entry.Tests[0]; tt.Failed == nil || tt.Passed == nil {
				t.Errorf("%s: %s recorded %+v; want its failing and its passing run", entry.Covers, tt.Test, tt)
			}
		}
	})
}

// A gate from the task's start commit that does not pass refuses the close:
// nothing is recorded or committed, and the gate's answer is in the result.
func TestTask_FinishRefusesACloseWhoseGateDoesNotPass(t *testing.T) {
	for name, tc := range map[string]struct {
		linter, allTests string
		verdict, says    string
	}{
		"the tests fail":          {"", "echo 'FAIL TestWidget'; exit 1", "fail", "FAIL TestWidget"},
		"the linter fails":        {"exit 1", "", "fail", ""},
		"the linter cannot start": {"MISSING", "", "not_run", "no-such-linter"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newGateRepo(t)
			linter := g.script(t, "linter", tc.linter)
			if tc.linter == "MISSING" {
				linter = "no-such-linter-anywhere"
			}
			g.setCommands(t, linter, g.script(t, "all_tests", tc.allTests))
			activate(t, g.dir)
			g.commit(t, "activate")
			g.begin(t, "1")
			writeFile(t, filepath.Join(g.root, "widget.go"), "package widget\n")
			head := git(t, g.root, "rev-parse", "HEAD")

			env, code := g.finish(t, "1", messageFile(t, "feat: a change\n"))
			e := env.Error
			if code != cli.ExitFailed || e == nil || e.Stage != "gate" || e.Category != "evidence" {
				t.Fatalf("code %d, error %+v; want exit 1 at stage gate, category evidence", code, e)
			}
			gate := env.Result.Gate
			if gate == nil || gate.Verdict != tc.verdict || !strings.Contains(gateText(gate), tc.says) {
				t.Errorf("result.gate %+v; want verdict %s naming %q", gate, tc.verdict, tc.says)
			}
			if progressEntry(t, g.dir, 1)["state"] != "in_progress" || git(t, g.root, "rev-parse", "HEAD") != head ||
				!strings.Contains(git(t, g.root, "status", "--porcelain"), "widget.go") {
				t.Errorf("the close changed the task, HEAD or the work")
			}
		})
	}

	t.Run("the gate runs from the start commit", func(t *testing.T) {
		g := newGateRepo(t)
		g.setAffected(t, afspec.AffectedTestsBase)
		activate(t, g.dir)
		g.commit(t, "activate")
		started := g.begin(t, "1").Task.StartedFrom
		writeFile(t, filepath.Join(g.root, "a.go"), "package a\n")
		head := g.commit(t, "mid-task")
		writeFile(t, filepath.Join(g.root, "b.go"), "package b\n")

		if env, code := g.finish(t, "1", messageFile(t, "feat: a change\n")); code != cli.ExitOK {
			t.Fatalf("code %d, error %+v", code, env.Error)
		}
		if args := g.affectedArgs(t); !strings.Contains(args, started) || strings.Contains(args, head) {
			t.Errorf("affected_tests was given %q; want the start commit %s, not %s", args, started, head)
		}
	})
}

// passingGate gives the package in dir a linter and an all_tests command
// that pass, keeping its other test commands.
func passingGate(t *testing.T, dir string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.TasksFileName), func(m map[string]any) {
		tc := m["test_commands"].(map[string]any)
		tc["linter"], tc["all_tests"] = passingScript(t), passingScript(t)
	})
}

// gateText is what a gate says: each command's tail and the reason.
func gateText(g *envelope.GateResult) string {
	s := g.Reason
	for _, c := range g.Commands {
		if c.Tail != nil {
			s += "\n" + *c.Tail
		}
	}
	return s
}

// A close is refused when, since the task's start commit, a file of the
// package other than progress.json and those under red/ changed, committed or
// not; a patch under red/ is not such a change.
func TestTask_FinishRefusesAChangeToTheSpec(t *testing.T) {
	for name, tc := range map[string]struct {
		before func(g *gateRepo)
		change func(g *gateRepo)
		names  []string
	}{
		"requirements.json edited": {nil, func(g *gateRepo) { editCriterionAction(t, g.dir) }, []string{"requirements.json"}},
		"tasks.json edited and committed": {nil, func(g *gateRepo) {
			editTaskStep(t, g.dir)
			g.commit(t, "an edit of the plan")
		}, []string{"tasks.json"}},
		"a new file in the package": {nil, func(g *gateRepo) { writeFile(t, filepath.Join(g.dir, "notes.md"), "notes\n") }, []string{"notes.md"}},
		"prd.md and a new file": {nil, func(g *gateRepo) {
			writeFile(t, filepath.Join(g.dir, "prd.md"), readFile(t, filepath.Join(g.dir, "prd.md"))+"\nOne more line.\n")
			writeFile(t, filepath.Join(g.dir, "notes.md"), "notes\n")
		}, []string{"prd.md", "notes.md"}},
		"architecture.md deleted": {func(g *gateRepo) {
			writeFile(t, filepath.Join(g.dir, "architecture.md"), "# Architecture\n")
			g.commit(t, "an architecture")
		}, func(g *gateRepo) {
			if err := os.Remove(filepath.Join(g.dir, "architecture.md")); err != nil {
				t.Fatal(err)
			}
		}, []string{"architecture.md"}},
		"a patch under red/": {nil, func(g *gateRepo) {
			mustMkdir(t, filepath.Join(g.dir, "red"))
			writeFile(t, filepath.Join(g.dir, "red", "a.patch"), "diff\n")
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			g := newTaskRepo(t)
			if tc.before != nil {
				tc.before(g)
			}
			g.begin(t, "1")
			writeFile(t, filepath.Join(g.root, "widget.go"), "package widget\n")
			tc.change(g)
			head := git(t, g.root, "rev-parse", "HEAD")

			env, code := g.finish(t, "1", messageFile(t, "feat: a change\n"))
			if tc.names == nil {
				if code != cli.ExitOK {
					t.Fatalf("code %d, error %+v; want the close", code, env.Error)
				}
				return
			}
			e := env.Error
			if code != cli.ExitFailed || e == nil || e.Stage != "spec_changed" || e.Category != "input" {
				t.Fatalf("code %d, error %+v; want exit 1 at stage spec_changed, category input", code, e)
			}
			saysAll(t, []string{name}, e.Message, tc.names...)
			if progressEntry(t, g.dir, 1)["state"] != "in_progress" || git(t, g.root, "rev-parse", "HEAD") != head {
				t.Errorf("the close changed the task or HEAD")
			}
		})
	}

	// The package check comes before the gate: a gate that would fail is
	// never run.
	t.Run("before a gate that fails", func(t *testing.T) {
		g := newGateRepo(t)
		g.setCommands(t, g.script(t, "linter", ""), g.script(t, "all_tests", "exit 1"))
		activate(t, g.dir)
		g.commit(t, "activate")
		g.begin(t, "1")
		writeFile(t, filepath.Join(g.root, "widget.go"), "package widget\n")
		editCriterionAction(t, g.dir)
		env, code := g.finish(t, "1", messageFile(t, "feat: a change\n"))
		if e := env.Error; code != cli.ExitFailed || e == nil || e.Stage != "spec_changed" {
			t.Fatalf("code %d, error %+v; want stage spec_changed", code, e)
		}
		if n := g.allTestsRuns(t); n != 0 {
			t.Errorf("all_tests ran %d times; want none", n)
		}
	})
}

// A package that is not in the git work tree of the root is refused by both
// forms: the start commit and the close's commit would be another
// repository's.
func TestTask_BeginAndFinishRefuseAPackageOutsideTheRootsRepository(t *testing.T) {
	g := newTaskRepo(t)
	other := t.TempDir()
	writeFile(t, filepath.Join(other, "a.go"), "package a\n")
	gitInit(t, other)
	specs := filepath.Join(g.root, ".specs")
	refused := func(flags ...string) {
		t.Helper()
		env, code, _ := run(t, append([]string{"--dir", other, "--specs-dir", specs, "05", "--task", "1"}, flags...)...)
		if e := env.Error; code != cli.ExitFailed || e == nil || e.Stage != "git" || !strings.Contains(e.Message, "work tree") {
			t.Errorf("%v: code %d, error %+v; want exit 1 at stage git", flags, code, e)
		}
	}
	refused("--begin")
	if progressEntry(t, g.dir, 1)["state"] != "pending" {
		t.Errorf("--begin changed task 1's state")
	}
	// Opened in its own repository, the task is not closed from another.
	g.begin(t, "1")
	writeFile(t, filepath.Join(other, "a.go"), "package a // changed\n")
	refused("--finish", "--message", messageFile(t, "feat: a change\n"))
	if progressEntry(t, g.dir, 1)["state"] != "in_progress" {
		t.Errorf("--finish changed task 1's state")
	}
}

// The trailer goes into the block git itself reads as the message's
// trailers, whatever their spelling.
func TestTask_FinishAddsTheSpecTrailerToTheBlockGitReads(t *testing.T) {
	for name, tc := range map[string]struct{ message, trailers string }{
		"no space after the colon": {"feat: a change\n\nBody.\n\nDeviation:{\"key\":\"REQ-1.1\"}\n",
			"Deviation: {\"key\":\"REQ-1.1\"}\nSpec: 05_gate, task 1"},
		"a folded line": {"feat: a change\n\nBody.\n\nDeviation: {\"key\":\n  \"REQ-1.1\"}\n",
			"Deviation: {\"key\": \"REQ-1.1\"}\nSpec: 05_gate, task 1"},
		"no trailers": {"feat: a change\n\nBody.\n", "Spec: 05_gate, task 1"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newTaskRepo(t)
			g.begin(t, "1")
			writeFile(t, filepath.Join(g.root, "widget.go"), "package widget\n")
			if env, code := g.finish(t, "1", messageFile(t, tc.message)); code != cli.ExitOK {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			msg := git(t, g.root, "log", "-1", "--format=%B")
			cmd := exec.Command("git", "interpret-trailers", "--parse")
			cmd.Stdin = strings.NewReader(msg)
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(string(out)); got != tc.trailers {
				t.Errorf("git reads the trailers\n%s\nwant\n%s\nof the message\n%s", got, tc.trailers, msg)
			}
		})
	}
}

// A close with no change outside the package since the start commit is
// refused before the gate runs; a change committed mid-task is a change.
func TestTask_FinishRefusesACloseThatChangedNothing(t *testing.T) {
	g := newTaskRepo(t)
	g.begin(t, "1")
	env, code := g.finish(t, "1", messageFile(t, "feat: nothing\n"))
	if e := env.Error; code != cli.ExitFailed || e == nil || e.Stage != "nothing_changed" || e.Category != "input" {
		t.Fatalf("code %d, error %+v; want exit 1 at stage nothing_changed, category input", code, e)
	}
	if n := g.allTestsRuns(t); n != 0 {
		t.Errorf("all_tests ran %d times; want none", n)
	}
	if progressEntry(t, g.dir, 1)["state"] != "in_progress" {
		t.Errorf("task 1 changed state")
	}

	// A change to the spec alone is still nothing changed: that check comes
	// first.
	editCriterionAction(t, g.dir)
	env, code = g.finish(t, "1", messageFile(t, "feat: nothing\n"))
	if e := env.Error; code != cli.ExitFailed || e == nil || e.Stage != "nothing_changed" {
		t.Fatalf("with the spec changed and nothing else: code %d, error %+v; want stage nothing_changed", code, e)
	}
	git(t, g.root, "checkout", "--", ".specs/05_gate/requirements.json")

	writeFile(t, filepath.Join(g.root, "a.go"), "package a\n")
	g.commit(t, "the work, committed mid-task")
	if env, code := g.finish(t, "1", messageFile(t, "feat: the close\n")); code != cli.ExitOK {
		t.Fatalf("after a change committed mid-task: code %d, error %+v", code, env.Error)
	}
	if files := git(t, g.root, "show", "--name-only", "--format=", "HEAD"); files != ".specs/05_gate/progress.json" {
		t.Errorf("the close committed %q; want progress.json alone", files)
	}
}

// The message file is checked before the gate runs: one that is missing,
// empty, over 65536 bytes or inside the work tree is refused, naming the
// file and the fault; one of exactly 65536 bytes is taken.
func TestTask_FinishRefusesAMessageItCannotCommit(t *testing.T) {
	for name, tc := range map[string]struct {
		file  func(g *gateRepo) string
		fault string
	}{
		"absent":           {func(*gateRepo) string { return filepath.Join(t.TempDir(), "absent") }, "does not exist"},
		"white space only": {func(*gateRepo) string { return messageFile(t, "  \n") }, "is empty"},
		"too long":         {func(*gateRepo) string { return messageFile(t, strings.Repeat("x", 65537)) }, "65537 bytes"},
		"inside the work tree": {func(g *gateRepo) string {
			path := filepath.Join(g.root, "message")
			writeFile(t, path, "feat: a change\n")
			return path
		}, "inside the work tree"},
		"inside the work tree, above the root": {func(g *gateRepo) string {
			path := filepath.Join(filepath.Dir(g.root), "message")
			writeFile(t, path, "feat: a change\n")
			return path
		}, "inside the work tree"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newTaskRepo(t)
			if strings.Contains(name, "above the root") {
				g = nestedTaskRepo(t)
			}
			g.begin(t, "1")
			writeFile(t, filepath.Join(g.root, "widget.go"), "package widget\n")
			file := tc.file(g)

			env, code := g.finish(t, "1", file)
			e := env.Error
			if code != cli.ExitFailed || e == nil || e.Stage != "message" || e.Category != "input" {
				t.Fatalf("code %d, error %+v; want exit 1 at stage message, category input", code, e)
			}
			saysAll(t, []string{name}, e.Message, file, tc.fault)
			if n := g.allTestsRuns(t); n != 0 {
				t.Errorf("all_tests ran %d times; want none", n)
			}
		})
	}

	t.Run("exactly 65536 bytes", func(t *testing.T) {
		g := newTaskRepo(t)
		g.begin(t, "1")
		writeFile(t, filepath.Join(g.root, "widget.go"), "package widget\n")
		if env, code := g.finish(t, "1", messageFile(t, "feat: "+strings.Repeat("x", 65536-6))); code != cli.ExitOK {
			t.Fatalf("code %d, error %+v", code, env.Error)
		}
	})
}

// A commit git refuses puts progress.json back as it was before the close,
// the task in progress from its start commit, and leaves the work as it is.
func TestTask_FinishUndoesTheCloseWhenGitRefusesTheCommit(t *testing.T) {
	g := newTaskRepo(t)
	hook := filepath.Join(g.root, ".git", "hooks", "pre-commit")
	mustMkdir(t, filepath.Dir(hook))
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho 'blocked by hook'\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	g.begin(t, "1")
	writeFile(t, filepath.Join(g.root, "widget.go"), "package widget\n")
	before := readFile(t, filepath.Join(g.dir, afspec.ProgressFileName))
	head := git(t, g.root, "rev-parse", "HEAD")

	env, code := g.finish(t, "1", messageFile(t, "feat: a change\n"))
	if e := env.Error; code != cli.ExitFailed || e == nil || e.Stage != "commit" || e.Category != "disk" || !strings.Contains(e.Message, "blocked by hook") {
		t.Fatalf("code %d, error %+v; want exit 1 at stage commit, category disk, with git's output", code, e)
	}
	if git(t, g.root, "rev-parse", "HEAD") != head {
		t.Errorf("HEAD moved")
	}
	if after := readFile(t, filepath.Join(g.dir, afspec.ProgressFileName)); after != before {
		t.Errorf("progress.json is\n%s\nwant it as before the close\n%s", after, before)
	}
	if !strings.Contains(git(t, g.root, "status", "--porcelain"), "widget.go") {
		t.Errorf("the work is gone from the working tree")
	}
	if staged := git(t, g.root, "diff", "--cached", "--name-only"); staged != "" {
		t.Errorf("the index holds %q; want it as before the close", staged)
	}
}

// nestedTaskRepo is newTaskRepo with the package's root one directory below
// the top level of its git work tree.
func nestedTaskRepo(t *testing.T) *gateRepo {
	t.Helper()
	g := newGateDir(t)
	parent := t.TempDir()
	inner := filepath.Join(parent, "inner")
	if err := os.Rename(g.root, inner); err != nil {
		t.Fatal(err)
	}
	g.root, g.dir = inner, pkgDir(inner, "05_gate")
	activate(t, g.dir)
	gitInit(t, parent)
	return g
}

// --finish is refused on a task that is not in progress, or is in progress
// without a start commit, and writes nothing.
func TestTask_FinishRefusesATaskItDidNotOpen(t *testing.T) {
	for name, tc := range map[string]struct {
		setup func(g *gateRepo)
		says  string
	}{
		"pending": {func(*gateRepo) {}, ""},
		"done, closed with --finish": {func(g *gateRepo) {
			g.begin(t, "1")
			writeFile(t, filepath.Join(g.root, "a.go"), "package a\n")
			if env, code := g.finish(t, "1", messageFile(t, "feat: a\n")); code != cli.ExitOK {
				t.Fatalf("the first close: code %d, error %+v", code, env.Error)
			}
		}, ""},
		"claimed with --state in_progress": {func(g *gateRepo) {
			succeeds(t, g.root, "05", "--task", "1", "--state", "in_progress")
		}, "--state done"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newTaskRepo(t)
			tc.setup(g)
			writeFile(t, filepath.Join(g.root, "widget.go"), "package widget\n")
			before := readFile(t, filepath.Join(g.dir, afspec.ProgressFileName))
			head := git(t, g.root, "rev-parse", "HEAD")

			env, code := g.finish(t, "1", messageFile(t, "feat: a change\n"))
			e := env.Error
			if code != cli.ExitFailed || e == nil || e.Stage != "task" || e.Category != "input" {
				t.Fatalf("code %d, error %+v; want exit 1 at stage task, category input", code, e)
			}
			if tc.says != "" {
				saysAll(t, []string{name}, e.Message, tc.says)
			}
			if git(t, g.root, "rev-parse", "HEAD") != head || readFile(t, filepath.Join(g.dir, afspec.ProgressFileName)) != before {
				t.Errorf("the refused close changed HEAD or progress.json")
			}
		})
	}
}

// In a package that requires evidence, a close whose evidence does not hold
// is refused as --state done refuses it, and nothing is committed.
func TestTask_FinishRefusesACloseWithoutItsEvidence(t *testing.T) {
	r := newEvidenceRepoWith(t, true, nil, func(dir string) {
		passingGate(t, dir)
	}, "pending", "pending", "pending")
	git(t, r.root, "add", "-A")
	git(t, r.root, "commit", "-q", "-m", "activate")
	if env, code, _ := run(t, "--dir", r.root, "05", "--task", "1", "--begin"); code != cli.ExitOK {
		t.Fatalf("--begin: code %d, error %+v", code, env.Error)
	}
	writeFile(t, filepath.Join(r.root, "widget.go"), "package widget\n")
	head := git(t, r.root, "rev-parse", "HEAD")

	env, code, _ := run(t, "--dir", r.root, "05", "--task", "1", "--finish", "--message", messageFile(t, "feat: a change\n"))
	if e := env.Error; code != cli.ExitFailed || e == nil || e.Stage != "evidence" {
		t.Fatalf("code %d, error %+v; want exit 1 at stage evidence", code, e)
	}
	if git(t, r.root, "rev-parse", "HEAD") != head || progressEntry(t, r.dir, 1)["state"] != "in_progress" {
		t.Errorf("the refused close moved HEAD or the task")
	}
}

// --finish --dry-run runs the checks of a close in their order and writes
// nothing, answering the paths the commit would hold: every path that
// differs from HEAD or is untracked, from the repository's top level, and
// progress.json, which the close writes.
func TestTask_FinishDryRunWritesNothing(t *testing.T) {
	// opened is a package whose all_tests fails while the tree holds a file
	// FAIL, with a.go and d.go committed, task 1 opened, a.go changed and
	// b.go added.
	opened := func(t *testing.T) *gateRepo {
		g := newGateRepo(t)
		g.setCommands(t, g.script(t, "linter", ""), g.script(t, "all_tests", `test ! -e "$PWD/FAIL"`))
		activate(t, g.dir)
		writeFile(t, filepath.Join(g.root, "a.go"), "package a\n")
		writeFile(t, filepath.Join(g.root, "d.go"), "package d\n")
		g.commit(t, "activate")
		g.begin(t, "1")
		writeFile(t, filepath.Join(g.root, "a.go"), "package a // changed\n")
		writeFile(t, filepath.Join(g.root, "b.go"), "package b\n")
		return g
	}
	dryRun := func(t *testing.T, g *gateRepo, message string) (envelope.AdminEnvelope, int) {
		t.Helper()
		head := git(t, g.root, "rev-parse", "HEAD")
		before := readFile(t, filepath.Join(g.dir, afspec.ProgressFileName))
		status := git(t, g.root, "status", "--porcelain")
		env, code := g.finish(t, "1", message, "--dry-run")
		if git(t, g.root, "rev-parse", "HEAD") != head || readFile(t, filepath.Join(g.dir, afspec.ProgressFileName)) != before ||
			git(t, g.root, "status", "--porcelain") != status {
			t.Errorf("the dry run changed HEAD, progress.json or the working tree")
		}
		return env, code
	}
	progress := ".specs/05_gate/progress.json"

	t.Run("every check passes", func(t *testing.T) {
		g := opened(t)
		env, code := dryRun(t, g, messageFile(t, "feat: a change\n"))
		if code != cli.ExitOK || env.Result == nil || !env.Result.DryRun {
			t.Fatalf("code %d, error %+v; want a dry run that passes", code, env.Error)
		}
		if got, want := env.Result.WouldCommit, []string{progress, "a.go", "b.go"}; !slices.Equal(got, want) {
			t.Errorf("would_commit %v; want %v", got, want)
		}
	})

	for name, tc := range map[string]struct {
		change  func(g *gateRepo) string
		stage   string
		nothing bool
	}{
		"the gate fails": {func(g *gateRepo) string {
			writeFile(t, filepath.Join(g.root, "FAIL"), "")
			return messageFile(t, "feat: a change\n")
		}, "gate", false},
		"the message is missing": {func(*gateRepo) string { return filepath.Join(t.TempDir(), "absent") }, "message", false},
		"the spec changed": {func(g *gateRepo) string {
			editCriterionAction(t, g.dir)
			return messageFile(t, "feat: a change\n")
		}, "spec_changed", false},
		"nothing changed outside the package": {func(g *gateRepo) string {
			git(t, g.root, "checkout", "--", "a.go")
			if err := os.Remove(filepath.Join(g.root, "b.go")); err != nil {
				t.Fatal(err)
			}
			return messageFile(t, "feat: a change\n")
		}, "nothing_changed", false},
	} {
		t.Run(name, func(t *testing.T) {
			g := opened(t)
			env, code := dryRun(t, g, tc.change(g))
			if e := env.Error; code != cli.ExitFailed || e == nil || e.Stage != tc.stage {
				t.Fatalf("code %d, error %+v; want exit 1 at stage %s", code, e, tc.stage)
			}
		})
	}

	t.Run("a change committed mid-task", func(t *testing.T) {
		g := opened(t)
		git(t, g.root, "add", "a.go", "b.go")
		git(t, g.root, "commit", "-q", "-m", "mid-task")
		writeFile(t, filepath.Join(g.root, "c.go"), "package c\n")
		env, code := dryRun(t, g, messageFile(t, "feat: a change\n"))
		if code != cli.ExitOK {
			t.Fatalf("code %d, error %+v", code, env.Error)
		}
		if got, want := env.Result.WouldCommit, []string{progress, "c.go"}; !slices.Equal(got, want) {
			t.Errorf("would_commit %v; want %v", got, want)
		}
	})

	t.Run("a tracked file deleted", func(t *testing.T) {
		g := opened(t)
		if err := os.Remove(filepath.Join(g.root, "d.go")); err != nil {
			t.Fatal(err)
		}
		env, code := dryRun(t, g, messageFile(t, "feat: a change\n"))
		if code != cli.ExitOK || !slices.Contains(env.Result.WouldCommit, "d.go") {
			t.Fatalf("code %d, error %+v, result %+v; want would_commit to hold d.go", code, env.Error, env.Result)
		}
	})

	t.Run("the repository's top level above the root", func(t *testing.T) {
		g := newGateDir(t)
		activate(t, g.dir)
		parent := t.TempDir()
		inner := filepath.Join(parent, "inner")
		if err := os.Rename(g.root, inner); err != nil {
			t.Fatal(err)
		}
		g.root, g.dir = inner, pkgDir(inner, "05_gate")
		gitInit(t, parent)
		g.begin(t, "1")
		writeFile(t, filepath.Join(g.root, "a.go"), "package a\n")
		env, code := dryRun(t, g, messageFile(t, "feat: a change\n"))
		if code != cli.ExitOK || len(env.Result.WouldCommit) == 0 {
			t.Fatalf("code %d, error %+v, result %+v", code, env.Error, env.Result)
		}
		for _, p := range env.Result.WouldCommit {
			if !strings.HasPrefix(p, "inner/") {
				t.Errorf("would_commit holds %q; want every path from the top level, under inner/", p)
			}
		}
	})
}

// mutationRepo is an evidenceRepo whose package names a mutation command: a
// stub that notes its directory and its arguments in the file ran, outside
// the repository, and prints the lines of the file mutants. Task 1 touches
// what the caller says; calc/ holds the code and its test.
type mutationRepo struct {
	*evidenceRepo
	ran, mutants string
}

// newMutationRepo lays the repository out with calc/calc.go, calc/sub.go and
// docs/notes.md committed, and calc/calc_test.go and calc/stub.go written and
// not committed, as an implementer has them at the evidence call.
func newMutationRepo(t *testing.T, touches ...string) *mutationRepo {
	t.Helper()
	bin := t.TempDir()
	m := &mutationRepo{ran: filepath.Join(bin, "ran"), mutants: filepath.Join(bin, "mutants")}
	writeFile(t, m.mutants, "")
	m.evidenceRepo = newEvidenceRepoWith(t, true, touches, func(dir string) {
		setMutationCommand(t, dir, executable(t, "mutate", "pwd >> '"+m.ran+"'; for a in \"$@\"; do echo \"$a\"; done >> '"+m.ran+"'; cat '"+m.mutants+"'")+" --in {files} -- {tests}")
		root := filepath.Dir(filepath.Dir(dir))
		for name, content := range map[string]string{"calc/calc.go": "one\ntwo\nthree\n", "calc/sub.go": "sub\n", "docs/notes.md": "notes\n", ".gitignore": "ignored.go\n"} {
			mustMkdir(t, filepath.Dir(filepath.Join(root, name)))
			writeFile(t, filepath.Join(root, name), content)
		}
	})
	m.write(t, "calc/calc_test.go", "the tests\n")
	m.write(t, "calc/stub.go", "a stub\n")
	return m
}

// setMutationCommand sets the mutation command in the package's tasks.json.
func setMutationCommand(t *testing.T, dir, command string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.TasksFileName), func(m map[string]any) {
		m["test_commands"].(map[string]any)["mutation_tests"] = command
	})
}

// executable writes a shell script in a directory of its own.
func executable(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// calcEntries are the evidence entries of task 1: two tests, each under more
// than one criterion, in calc/calc_test.go.
func calcEntries() []entry {
	files := []string{"calc/calc_test.go"}
	return []entry{
		{Covers: "REQ-1.1", Tests: []string{"./calc:TestAdd", "./calc:TestSub"}, Files: files},
		{Covers: "REQ-1.2", Tests: []string{"./calc:TestSub"}, Files: files},
		{Covers: "REQ-1.3", Tests: []string{"./calc:TestAdd"}, Files: files},
	}
}

// pass makes the two tests pass.
func (m *mutationRepo) pass(t *testing.T) {
	t.Helper()
	m.answer(t, map[string]string{"./calc:TestAdd": "pass", "./calc:TestSub": "pass"})
}

// closes closes task 1, its tests passing, and fails the test when it does
// not close.
func (m *mutationRepo) closes(t *testing.T, extra ...string) envelope.AdminEnvelope {
	t.Helper()
	m.pass(t)
	env, code := m.move(t, "1", "done", extra...)
	if code != cli.ExitOK || result(t, env).Tasks[0].State != "done" {
		t.Fatalf("code %d, error %+v; want task 1 closed", code, env.Error)
	}
	return env
}

// calledWith is the directory the mutation command ran in and its arguments,
// none when it was not started.
func (m *mutationRepo) calledWith(t *testing.T) (dir string, argv []string) {
	t.Helper()
	b, err := os.ReadFile(m.ran)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	return lines[0], lines[1:]
}

// The close of a task runs the mutation command once its tests have passed,
// in --dir, with the files the task changed and the tests the close ran.
func TestTask_RunsTheMutationCommandAtTheClose(t *testing.T) {
	t.Parallel()
	m := newMutationRepo(t, "calc/sub.go", "calc/calc.go", "calc/calc_test.go")
	m.recordAll(t, calcEntries()...)
	m.write(t, "calc/calc.go", "one\nTWO\nthree\n")
	m.write(t, "calc/sub.go", "SUB\n")
	m.closes(t)
	dir, argv := m.calledWith(t)
	if want := []string{"--in", "calc/calc.go", "calc/sub.go", "--", "./calc:TestAdd", "./calc:TestSub"}; !slices.Equal(argv, want) {
		t.Errorf("the mutation command received %q; want %q", argv, want)
	}
	want, _ := filepath.EvalSymlinks(m.root)
	if got, _ := filepath.EvalSymlinks(dir); got != want {
		t.Errorf("the mutation command ran in %s; want %s", dir, want)
	}
}

// The files given to the mutation command are those the task touches that
// are not as they were in its failing run, less its test files and any that
// is gone. A file that was not committed at the failing run and did not
// change since is not one of them.
func TestTask_GivesTheMutationCommandTheFilesTheTaskChanged(t *testing.T) {
	t.Parallel()
	touches := []string{"calc/", "docs/notes.md"}
	edit := func(t *testing.T, m *mutationRepo) { m.write(t, "calc/calc.go", "one\nTWO\nthree\n") }
	for name, tc := range map[string]struct {
		touches []string
		change  func(t *testing.T, m *mutationRepo)
		want    []string
	}{
		"a file edited":  {touches, edit, []string{"calc/calc.go"}},
		"a file created": {touches, func(t *testing.T, m *mutationRepo) { m.write(t, "calc/new.go", "new\n") }, []string{"calc/new.go"}},
		"a file and its test, declared": {touches, func(t *testing.T, m *mutationRepo) {
			edit(t, m)
			m.write(t, "calc/calc_test.go", "corrected\n")
			declared := calcEntries()
			for i := range declared {
				declared[i].ChangedAfterRed = "a typo"
			}
			if env, code := m.record(t, 1, m.file(t, declared...)); code != cli.ExitOK {
				t.Fatalf("declaring the change: %+v", env.Error)
			}
		}, []string{"calc/calc.go"}},
		"a file removed beside it": {touches, func(t *testing.T, m *mutationRepo) {
			edit(t, m)
			if err := os.Remove(filepath.Join(m.root, "docs", "notes.md")); err != nil {
				t.Fatal(err)
			}
		}, []string{"calc/calc.go"}},
		"an ignored file created": {touches, func(t *testing.T, m *mutationRepo) {
			edit(t, m)
			m.write(t, "calc/ignored.go", "ignored\n")
		}, []string{"calc/calc.go"}},
		"committed since": {touches, func(t *testing.T, m *mutationRepo) {
			edit(t, m)
			m.commitAll(t, "the work")
		}, []string{"calc/calc.go"}},
		"the whole repository, the package's own record left out": {[]string{"."}, edit, []string{"calc/calc.go", "impl/behaviour"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMutationRepo(t, tc.touches...)
			m.recordAll(t, calcEntries()...)
			tc.change(t, m)
			m.closes(t)
			_, argv := m.calledWith(t)
			end := slices.Index(argv, "--")
			if end < 0 || !slices.Equal(argv[1:end], tc.want) {
				t.Errorf("the mutation command received %q; want the files %q", argv, tc.want)
			}
		})
	}
}

// The change is measured from the earliest failing run of the task: what was
// written before a later test was seen failing is the task's as well.
func TestTask_MeasuresTheChangeFromTheEarliestFailingRun(t *testing.T) {
	t.Parallel()
	m := newMutationRepo(t, "calc/")
	all := calcEntries()
	m.recordAll(t, all[2])
	m.ageFailingRuns(t, 1)
	m.write(t, "calc/calc.go", "one\nTWO\nthree\n")
	m.recordAll(t, all[1], all[0], all[2])
	m.write(t, "calc/sub.go", "SUB\n")
	m.closes(t)
	if _, argv := m.calledWith(t); !slices.Contains(argv, "calc/calc.go") || !slices.Contains(argv, "calc/sub.go") {
		t.Errorf("the mutation command received %q; want both files changed since the first failing run", argv)
	}
}

// A mutation command that does not leave the work tree as it was stops the
// close: the tree the tests passed on is not the one the close would record.
func TestTask_RefusesACloseWhoseMutationCommandChangedTheTree(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ does, file string }{
		"a mutant left":          {"echo mutant > calc/calc.go", "calc/calc.go"},
		"a test overwritten":     {"echo passes > calc/calc_test.go", "calc/calc_test.go"},
		"a file made executable": {"chmod +x calc/sub.go", "calc/sub.go"},
		"output left behind":     {"mkdir mutants.out; echo log > mutants.out/log", "mutants.out/log"},
		"a file removed":         {"rm docs/notes.md", "docs/notes.md"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMutationRepo(t, "calc/")
			command := executable(t, "in-place", tc.does+"; echo '"+`{"file":"calc/calc.go","line":2,"status":"killed"}`+"'") + " {files} {tests}"
			m.reactivate(t, func(spec *afspec.Spec) { spec.Tasks.TestCommands.MutationTests = &command })
			m.recordAll(t, calcEntries()...)
			m.write(t, "calc/calc.go", "one\nTWO\nthree\n")
			m.pass(t)
			before := treeBytes(t, m.dir)
			env, code := m.move(t, "1", "done")
			e := refusedAtEvidence(t, env, code, before, treeBytes(t, m.dir))
			saysAll(t, []string{name}, e.Message, tc.file, "in-place")
		})
	}
}

// A repository that converts line endings holds other bytes than its work
// tree: a file that differs in nothing else is not changed, nor is a line.
func TestTask_MeasuresNoChangeWhereOnlyLineEndingsAreConverted(t *testing.T) {
	t.Parallel()
	m := newMutationRepo(t, "calc/")
	m.write(t, ".gitattributes", "*.go text eol=crlf\n")
	m.write(t, "calc/sub.go", "sub\nsub\n")
	m.recordAll(t, calcEntries()...)
	m.write(t, "calc/calc.go", "one\nTWO\nthree\n")
	m.prints(t, mutantsOn("calc/calc.go", 1, 3, "killed"))
	m.closes(t)
	if _, argv := m.calledWith(t); !slices.Equal(argv, []string{"--in", "calc/calc.go", "--", "./calc:TestAdd", "./calc:TestSub"}) {
		t.Errorf("the mutation command received %q; want calc/calc.go alone", argv)
	}
	if got := m.storedMutation(t, 1); got != "1 of 1, 2 keys" {
		t.Errorf("stored %q; want 1 of 1, the mutant on line 2", got)
	}
}

// A mutation whose count is missing reads as 0, so a move that would write
// that 0 is refused, and the file stays as it is; --force writes it.
func TestTask_RefusesToWriteAMissingCountAsZero(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepo(t, true, "done", "pending", "pending")
	editJSON(t, filepath.Join(r.dir, afspec.ProgressFileName), func(m map[string]any) {
		m["tasks"].([]any)[0].(map[string]any)["mutation"] = map[string]any{"killed": 3}
	})
	before := treeBytes(t, r.dir)
	env, code := r.move(t, "2", "in_progress")
	if code == cli.ExitOK || env.Error.Stage != "validate" || !maps.Equal(before, treeBytes(t, r.dir)) {
		t.Fatalf("code %d, error %+v; want a refusal at stage validate that writes nothing", code, env.Error)
	}
	saysAll(t, nil, env.Error.Message, "/tasks/0/mutation", "total")
	if env, code := r.move(t, "2", "in_progress", "--force"); code != cli.ExitOK {
		t.Errorf("with --force: %+v", env.Error)
	} else {
		saysAll(t, nil, oneWarning(t, env, "spec_invalid", "high").Message, "/tasks/0/mutation", "total")
	}
}

// mutant is one line the mutation stub prints.
type mutant struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Status string `json:"status"`
}

// mutantsOn are a mutant on each line of the file from the first to the last,
// with the status.
func mutantsOn(file string, first, last int, status string) []mutant {
	var out []mutant
	for line := first; line <= last; line++ {
		out = append(out, mutant{file, line, status})
	}
	return out
}

// prints makes the mutation stub print the mutants, the last one first.
func (m *mutationRepo) prints(t *testing.T, mutants ...[]mutant) {
	t.Helper()
	var b strings.Builder
	for _, one := range slices.Backward(slices.Concat(mutants...)) {
		line, err := json.Marshal(one)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(append(line, '\n'))
	}
	writeFile(t, m.mutants, b.String())
}

// changesLines records the evidence of task 1 and then writes n new lines
// into calc/calc.go and into calc/sub.go, every line of both changed.
func (m *mutationRepo) changesLines(t *testing.T, n int) {
	t.Helper()
	m.recordAll(t, calcEntries()...)
	for _, name := range []string{"calc/calc.go", "calc/sub.go"} {
		m.write(t, name, strings.Repeat("new\n", n))
	}
}

// position is a survivor as the result's JSON has it.
type position struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

// measured is an entry of the result's mutation as the JSON has it.
type measured struct {
	Task      int        `json:"task"`
	Killed    int        `json:"killed"`
	Total     int        `json:"total"`
	Survivors []position `json:"survivors"`
}

// moveRaw is move, with the tasks measured as the result's JSON has them, nil
// when it holds no mutation.
func (m *mutationRepo) moveRaw(t *testing.T, ids, state string, extra ...string) (envelope.AdminEnvelope, []measured) {
	t.Helper()
	env, raw := rawRun(t, append([]string{"--dir", m.root, "05", "--task", ids, "--state", state}, extra...)...)
	var out []measured
	if text, ok := raw["mutation"]; ok {
		if err := json.Unmarshal(text, &out); err != nil {
			t.Fatal(err)
		}
	}
	return env, out
}

// storedMutation is the mutation progress.json holds for the task, "" for
// none.
func (m *mutationRepo) storedMutation(t *testing.T, id int) string {
	t.Helper()
	got, ok := m.rawTask(t, id)["mutation"].(map[string]any)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%v of %v, %d keys", got["killed"], got["total"], len(got))
}

// The count of the mutation run is stored with the task and is in the call's
// result, with the first 20 survivors in file then line order. A run that
// finds no mutant of the change is a count of none.
func TestTask_StoresTheCountOfTheMutationRun(t *testing.T) {
	t.Parallel()
	const calc, sub = "calc/calc.go", "calc/sub.go"
	for name, tc := range map[string]struct {
		mutants       [][]mutant
		killed, total int
		survivors     [][]mutant
	}{
		"none survived": {[][]mutant{mutantsOn(calc, 1, 3, "killed")}, 3, 3, nil},
		"20 of 25 survived": {[][]mutant{mutantsOn(calc, 1, 20, "survived"), mutantsOn(calc, 21, 25, "killed")}, 5, 25,
			[][]mutant{mutantsOn(calc, 1, 20, "survived")}},
		"21 of 21 survived": {[][]mutant{mutantsOn(calc, 1, 21, "survived")}, 0, 21, [][]mutant{mutantsOn(calc, 1, 20, "survived")}},
		"two files": {[][]mutant{mutantsOn(sub, 1, 2, "survived"), mutantsOn(calc, 9, 11, "survived")}, 0, 5,
			[][]mutant{mutantsOn(calc, 9, 11, "survived"), mutantsOn(sub, 1, 2, "survived")}},
		"none on a changed line": {[][]mutant{mutantsOn(calc, 31, 40, "survived")}, 0, 0, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMutationRepo(t, "calc/")
			m.changesLines(t, 30)
			m.prints(t, tc.mutants...)
			m.pass(t)
			env, got := m.moveRaw(t, "1", "done")
			if !env.OK || len(got) != 1 || got[0].Task != 1 || got[0].Killed != tc.killed || got[0].Total != tc.total {
				t.Fatalf("error %+v, mutation %+v; want task 1 with %d of %d", env.Error, got, tc.killed, tc.total)
			}
			if got[0].Survivors == nil {
				t.Error("survivors is null; want a list")
			}
			want := slices.Concat(tc.survivors...)
			if !slices.EqualFunc(got[0].Survivors, want, func(a position, b mutant) bool { return a == position{b.File, b.Line} }) {
				t.Errorf("survivors %v; want %v", got[0].Survivors, want)
			}
			if stored, want := m.storedMutation(t, 1), fmt.Sprintf("%d of %d, 2 keys", tc.killed, tc.total); stored != want || onDisk(t, m.dir)[1] != "done" {
				t.Errorf("task 1 is %s with the mutation %q; want done, %q", onDisk(t, m.dir)[1], stored, want)
			}
		})
	}
}

// A call that closes two tasks measures each on its own files, and lists
// them in task order.
func TestTask_MeasuresEachTaskOfACall(t *testing.T) {
	t.Parallel()
	m := newMutationRepo(t, "calc/")
	m.reactivate(t, func(spec *afspec.Spec) { spec.Tasks.Tasks[1].Touches = []string{"docs/notes.md"} })
	m.changesLines(t, 3)
	m.prints(t, mutantsOn("calc/calc.go", 1, 2, "killed"), mutantsOn("docs/notes.md", 1, 1, "survived"))
	if env, code := m.move(t, "2", "in_progress"); code != cli.ExitOK {
		t.Fatal(env.Error)
	}
	m.answer(t, map[string]string{"D": "fail"})
	var entries []entry
	for _, id := range loadSpec(t, m.dir).Owned(2) {
		entries = append(entries, entry{Covers: id, Tests: []string{"D"}})
	}
	if env, code := m.record(t, 2, m.file(t, entries...)); code != cli.ExitOK {
		t.Fatal(env.Error)
	}
	m.write(t, "docs/notes.md", "written\n")
	m.answer(t, map[string]string{"D": "pass", "./calc:TestAdd": "pass", "./calc:TestSub": "pass"})
	env, got := m.moveRaw(t, "2,1", "done")
	if !env.OK || len(got) != 2 || got[0].Task != 1 || got[0].Killed != 2 || got[0].Total != 2 || got[1].Task != 2 || got[1].Killed != 0 || got[1].Total != 1 {
		t.Errorf("error %+v, mutation %+v; want 2 of 2 for task 1, then 0 of 1 for task 2", env.Error, got)
	}
}

// Only the close of an implement task on its evidence runs the mutation
// command: not the integration task's, a forced one, a refused one or one of
// a package that names no command. None of these stores a count or
// warns of its absence.
func TestTask_RunsNoMutationCommandWhereNothingIsMeasured(t *testing.T) {
	t.Parallel()
	forced := func(t *testing.T, m *mutationRepo, ids string) {
		if env, code := m.move(t, ids, "done", "--force"); code != cli.ExitOK {
			t.Fatal(env.Error)
		}
	}
	for name, tc := range map[string]struct {
		task     string
		before   func(t *testing.T, m *mutationRepo)
		extra    []string
		measures bool
		refused  string
	}{
		"an implement task, measured": {task: "1", measures: true},
		"the integration task": {task: "3", before: func(t *testing.T, m *mutationRepo) {
			forced(t, m, "1")
			forced(t, m, "2")
			if env, code := m.move(t, "3", "in_progress"); code != cli.ExitOK {
				t.Fatal(env.Error)
			}
			m.answer(t, map[string]string{"S": "pass"})
			if env, code := m.record(t, 3, m.file(t, entry{Covers: "PATH-1", Tests: []string{"S"}})); code != cli.ExitOK {
				t.Fatal(env.Error)
			}
		}},
		"a forced close": {task: "1", extra: []string{"--force"}},
		"a progress file the close cannot write": {task: "1", refused: "validate", before: func(t *testing.T, m *mutationRepo) {
			editJSON(t, filepath.Join(m.dir, afspec.ProgressFileName), func(p map[string]any) { p["later_field"] = 1 })
		}},
		"a refused close": {task: "1", refused: "evidence", before: func(t *testing.T, m *mutationRepo) {
			m.answer(t, map[string]string{"./calc:TestAdd": "pass", "./calc:TestSub": "fail"})
		}},
		"no mutation command": {task: "1", before: func(t *testing.T, m *mutationRepo) {
			m.reactivate(t, func(spec *afspec.Spec) { spec.Tasks.TestCommands.MutationTests = nil })
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMutationRepo(t, "calc/")
			m.changesLines(t, 3)
			m.prints(t, mutantsOn("calc/calc.go", 1, 3, "killed"))
			m.pass(t)
			if tc.before != nil {
				tc.before(t, m)
			}
			env, got := m.moveRaw(t, tc.task, "done", tc.extra...)
			if env.OK != (tc.refused == "") || env.Error != nil && env.Error.Stage != tc.refused {
				t.Fatalf("ok %v, error %+v; want it refused at stage %q", env.OK, env.Error, tc.refused)
			}
			_, argv := m.calledWith(t)
			id := int(tc.task[0] - '0')
			if ran := argv != nil; ran != tc.measures || (len(got) > 0) != tc.measures || (m.storedMutation(t, id) != "") != tc.measures {
				t.Errorf("the command ran: %v, result %+v, stored %q; want all of them: %v", ran, got, m.storedMutation(t, id), tc.measures)
			}
			for _, w := range env.Warnings {
				if strings.HasPrefix(string(w.Code), "evidence_mutation") {
					t.Errorf("warning %+v; want none about the mutation", w)
				}
			}
		})
	}
}

// A dry-run close measures as the close does, reports the count and writes
// nothing.
func TestTask_ADryRunCloseMeasuresAndStoresNothing(t *testing.T) {
	t.Parallel()
	m := newMutationRepo(t, "calc/")
	m.changesLines(t, 5)
	m.prints(t, mutantsOn("calc/calc.go", 1, 2, "killed"), mutantsOn("calc/calc.go", 3, 5, "survived"))
	m.pass(t)
	before := treeBytes(t, m.dir)
	env, got := m.moveRaw(t, "1", "done", "--dry-run")
	if _, argv := m.calledWith(t); !env.OK || !result(t, env).DryRun || argv == nil {
		t.Fatalf("error %+v, the command received %q; want a dry run that ran it", env.Error, argv)
	}
	if len(got) != 1 || got[0].Task != 1 || got[0].Killed != 2 || got[0].Total != 5 {
		t.Errorf("mutation %+v; want 2 of 5 for task 1", got)
	}
	oneWarning(t, env, "evidence_mutation_low", "medium")
	if !maps.Equal(before, treeBytes(t, m.dir)) {
		t.Error("the dry run wrote to the package")
	}
}

// A close whose tests killed under 60 % of 5 mutants or more is warned of
// with the places of the survivors, and is not refused.
func TestTask_WarnsWhenTheTestsKillFewMutants(t *testing.T) {
	t.Parallel()
	const calc = "calc/calc.go"
	for _, tc := range []struct {
		killed, total int
		warns         bool
	}{
		{59, 100, true},
		{60, 100, false},
		{61, 100, false},
		{2, 5, true},
		{3, 5, false},
		{0, 4, false},
	} {
		t.Run(fmt.Sprintf("%d of %d", tc.killed, tc.total), func(t *testing.T) {
			t.Parallel()
			m := newMutationRepo(t, "calc/")
			m.changesLines(t, tc.total)
			m.prints(t, mutantsOn(calc, 1, tc.killed, "killed"), mutantsOn(calc, tc.killed+1, tc.total, "survived"))
			env := m.closes(t)
			if !tc.warns {
				if ws := warningsOf(env, "evidence_mutation_low"); len(ws) != 0 {
					t.Errorf("warnings %+v; want no evidence_mutation_low", ws)
				}
				return
			}
			w := oneWarning(t, env, "evidence_mutation_low", "medium")
			want := []string{"task 1", fmt.Sprintf("%d/%d", tc.killed, tc.total)}
			for line := tc.killed + 1; line <= min(tc.total, tc.killed+20); line++ {
				want = append(want, fmt.Sprintf("%s:%d", calc, line))
			}
			saysAll(t, nil, w.Message, want...)
			if over := fmt.Sprintf("%s:%d", calc, tc.killed+21); strings.Contains(w.Message, over) {
				t.Errorf("message %q names %s; want the 20 survivors of the result", w.Message, over)
			}
		})
	}
}

// notMeasured closes task 1 and holds the close to what one without a
// measure leaves: the task done, no count stored or listed, and one low
// warning that says why.
func (m *mutationRepo) notMeasured(t *testing.T, extra []string, why ...string) {
	t.Helper()
	m.pass(t)
	env, got := m.moveRaw(t, "1", "done", extra...)
	if !env.OK || onDisk(t, m.dir)[1] != "done" {
		t.Fatalf("error %+v, task 1 is %s; want it done", env.Error, onDisk(t, m.dir)[1])
	}
	if stored := m.storedMutation(t, 1); got != nil || stored != "" {
		t.Errorf("result %+v, stored %q; want no mutation", got, stored)
	}
	saysAll(t, extra, oneWarning(t, env, "evidence_mutation_not_run", "low").Message, append(why, "task 1")...)
}

// A mutation command that times out, cannot start or reports no mutant
// leaves the task closed and not measured, and none of its processes running.
func TestTask_ClosesWithoutTheMeasureOfACommandThatFails(t *testing.T) {
	t.Parallel()
	pids := filepath.Join(t.TempDir(), "pids")
	for name, tc := range map[string]struct {
		command string
		extra   []string
		why     string
		started string
	}{
		"past the timeout":           {executable(t, "slow", "sleep 60 & echo $$ $! > '"+pids+"'; wait"), []string{"--timeout", "2s"}, "timed out: it was still running after 2s", pids},
		"no such program":            {"no-such-mutator-xyz", nil, "could not start", ""},
		"no mutant line":             {executable(t, "talks", "echo done"), nil, "printed no mutant line", ""},
		"nothing printed, a failure": {executable(t, "fails", "exit 1"), nil, "printed no mutant line", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMutationRepo(t, "calc/")
			command := tc.command + " {files} {tests}"
			m.reactivate(t, func(spec *afspec.Spec) { spec.Tasks.TestCommands.MutationTests = &command })
			m.changesLines(t, 3)
			m.notMeasured(t, tc.extra, tc.command, tc.why)
			if tc.started != "" {
				endedAll(t, tc.started)
			}
		})
	}
}

// Where nothing shows what the task changed, the mutation command is not
// started, and the task closes without a measure.
func TestTask_ClosesWithoutAMeasureWhereTheChangeIsUnknown(t *testing.T) {
	t.Parallel()
	record := func(t *testing.T, m *mutationRepo) { m.changesLines(t, 3) }
	failedRuns := func(edit func(failed map[string]any)) func(t *testing.T, m *mutationRepo) {
		return func(t *testing.T, m *mutationRepo) {
			record(t, m)
			m.editFailingRuns(t, 1, edit)
		}
	}
	for name, tc := range map[string]struct {
		touches []string
		arrange func(t *testing.T, m *mutationRepo)
		why     string
	}{
		"no file changed outside the tests": {[]string{"calc/doc.go"}, func(t *testing.T, m *mutationRepo) {
			entries := calcEntries()
			for i := range entries {
				entries[i].Files = nil
			}
			m.write(t, "calc/doc.go", "doc\n")
			m.recordAll(t, entries...)
			m.write(t, "calc/calc.go", "fixed\n")
		}, "no file changed outside its tests"},
		"every entry exempt from a failing run": {[]string{"calc/"}, func(t *testing.T, m *mutationRepo) {
			entries := calcEntries()
			for i := range entries {
				entries[i].NoRed = "it holds already"
			}
			m.pass(t)
			if env, code := m.record(t, 1, m.file(t, entries...)); code != cli.ExitOK {
				t.Fatal(env.Error)
			}
			m.write(t, "calc/calc.go", "fixed\n")
		}, "no failing run with a commit"},
		"an earliest failing run without a commit": {[]string{"calc/"}, failedRuns(func(failed map[string]any) {
			delete(failed, "commit")
			delete(failed, "patch")
		}), "its earliest failing run records no commit"},
		"a filter that drops lines": {[]string{"calc/"}, func(t *testing.T, m *mutationRepo) {
			git(t, m.root, "config", "filter.head.clean", "sed 1d")
			m.write(t, ".gitattributes", "calc/calc.go filter=head\n")
			m.recordAll(t, calcEntries()...)
			m.write(t, "calc/calc.go", "one\ntwo\nTHREE\n")
		}, "calc/calc.go holds another number of lines in the work tree than in git"},
		"more files than are compared": {[]string{"calc/", "big/"}, func(t *testing.T, m *mutationRepo) {
			for i := range 201 {
				m.write(t, fmt.Sprintf("big/f%03d.go", i), "x")
			}
			record(t, m)
		}, "more than the 200"},
		"a commit the repository does not hold": {[]string{"calc/"}, failedRuns(func(failed map[string]any) {
			failed["commit"] = strings.Repeat("ab", 20)
		}), "is not in the repository"},
		"a patch that is gone": {[]string{"calc/"}, func(t *testing.T, m *mutationRepo) {
			record(t, m)
			if err := os.RemoveAll(filepath.Join(m.dir, "red")); err != nil {
				t.Fatal(err)
			}
		}, "is missing"},
		"a patch that was not stored": {[]string{"calc/"}, failedRuns(func(failed map[string]any) {
			delete(failed, "patch")
			failed["patch_not_stored"] = true
		}), "was not stored"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMutationRepo(t, tc.touches...)
			m.prints(t, mutantsOn("calc/calc.go", 1, 3, "killed"))
			tc.arrange(t, m)
			m.notMeasured(t, nil, tc.why)
			if _, argv := m.calledWith(t); argv != nil {
				t.Errorf("the mutation command received %q; want it not started", argv)
			}
		})
	}
}
