package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/gate"
)

// The four statuses the status form moves a package to, in the order of the
// lifecycle, written out so that changing them is a change to a test.
var wantStatusTargets = []string{"active", "sealed", "superseded", "archived"}

// The four task states, in the order of a task's life.
var wantTaskStates = []string{"pending", "in_progress", "done", "dropped"}

// fixture is a package under afspec/testdata.
func fixture(name string) string { return filepath.Join("..", "..", "afspec", "testdata", name) }

// newRepo lays out a repository with two packages under .specs: the v3
// example as 09_agent_mode, and the fixture with an architecture.md as
// 01_test_feature. It returns the repository root.
func newRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	copyDir(t, fixture("v3_example"), pkgDir(root, "09_agent_mode"))
	copyDir(t, fixture("valid_spec_with_arch"), pkgDir(root, "01_test_feature"))
	return root
}

func copyDir(t *testing.T, from, to string) {
	t.Helper()
	entries, err := os.ReadDir(from)
	if err != nil {
		t.Fatal(err)
	}
	mustMkdir(t, to)
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(from, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(to, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func pkgDir(root, name string) string { return filepath.Join(root, ".specs", name) }

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// addPackage copies the v3 example into .specs/dirName (which may be under
// archive/) under the given id and name, in every artifact, and without the
// example's dependency on spec 08, so that the copy validates on its own.
func addPackage(t *testing.T, root, dirName, id, name string) string {
	t.Helper()
	dir := pkgDir(root, dirName)
	copyDir(t, fixture("v3_example"), dir)
	editFile(t, filepath.Join(dir, "prd.md"), `spec_id: "09"`, `spec_id: "`+id+`"`)
	editFile(t, filepath.Join(dir, "prd.md"), `spec_name: "agent_mode"`, `spec_name: "`+name+`"`)
	for _, f := range []string{afspec.RequirementsFileName, afspec.TasksFileName, afspec.ProgressFileName} {
		editJSON(t, filepath.Join(dir, f), func(m map[string]any) {
			m["spec_id"], m["spec_name"] = id, name
			if f == afspec.TasksFileName {
				m["dependencies"] = []any{}
			}
		})
	}
	return dir
}

// packageWith adds a package in the given lifecycle status, by the text of its
// frontmatter: a refusal needs the status and nothing the library would compute.
func packageWith(t *testing.T, root, dirName, id, name, status string) string {
	t.Helper()
	dir := addPackage(t, root, dirName, id, name)
	if status != "draft" {
		setStatus(t, dir, status)
	}
	return dir
}

// activePackage adds a package, activates it through the library, which records
// the hash of its intent, and gives it the plan.
func activePackage(t *testing.T, root, dirName, id, name string, tasks ...map[string]any) string {
	t.Helper()
	dir := addPackage(t, root, dirName, id, name)
	activate(t, dir)
	if len(tasks) > 0 {
		setTasks(t, dir, tasks...)
	}
	return dir
}

// addV2Package copies the v2 example, the worked example of format version 2
// with its test_spec.json, into .specs/dirName under the given id and name,
// the ids of its requirements, paths and tests renamed with it, so that the
// copy converts to a version 3 package that validates on its own. It is what
// the migrate form converts, and what every other form refuses to change.
func addV2Package(t *testing.T, root, dirName, id, name string) string {
	t.Helper()
	dir := pkgDir(root, dirName)
	copyDir(t, fixture("v2_example"), dir)
	for _, f := range []string{"prd.md", afspec.RequirementsFileName, afspec.TasksFileName, afspec.TestSpecFileName} {
		replaceAll(t, filepath.Join(dir, f),
			`spec_id: "09"`, `spec_id: "`+id+`"`, `spec_name: "agent_mode"`, `spec_name: "`+name+`"`,
			`"spec_id": "09"`, `"spec_id": "`+id+`"`, `"spec_name": "agent_mode"`, `"spec_name": "`+name+`"`,
			`"09-`, `"`+id+`-`, `TS-09-`, `TS-`+id+`-`)
	}
	editJSON(t, filepath.Join(dir, afspec.TasksFileName), func(m map[string]any) { m["dependencies"] = []any{} })
	return dir
}

// addLegacyPackage adds a package in format version 2 as 07_legacy, whose
// task states and tests the version 3 types do not read.
func addLegacyPackage(t *testing.T, root string) {
	t.Helper()
	addV2Package(t, root, "07_legacy", "07", "legacy")
}

// breakV2Package gives a version 2 package a gap the conversion refuses: a
// criterion no test verifies, which format v2 forbade.
func breakV2Package(t *testing.T, dir, id string) {
	t.Helper()
	editFile(t, filepath.Join(dir, afspec.TestSpecFileName), `"`+id+`-REQ-2.2"`, `"`+id+`-REQ-2.1"`)
}

// editFile replaces the one occurrence of old in path with new.
func editFile(t *testing.T, path, old, new string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), old) {
		t.Fatalf("%s does not contain %q", path, old)
	}
	writeFile(t, path, strings.Replace(string(b), old, new, 1))
}

// replaceAll replaces every occurrence of each old with its new in path, in
// order; a pair that matches nothing is no error.
func replaceAll(t *testing.T, path string, pairs ...string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, strings.NewReplacer(pairs...).Replace(string(b)))
}

// editJSON reads the JSON object in path, applies edit to it and writes it back.
func editJSON(t *testing.T, path string, edit func(m map[string]any)) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	edit(m)
	if b, err = json.MarshalIndent(m, "", "  "); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(b))
}

// setDependencies makes the package depend on the given spec ids, in order.
func setDependencies(t *testing.T, dir string, ids ...string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, "tasks.json"), func(m map[string]any) {
		deps := []any{}
		for _, id := range ids {
			deps = append(deps, map[string]any{"spec": id, "reason": "needs " + id})
		}
		m["dependencies"] = deps
	})
}

// setActors gives every step of every execution path of the package this actor.
func setActors(t *testing.T, dir, actor string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, "requirements.json"), func(m map[string]any) {
		for _, p := range m["execution_paths"].([]any) {
			for _, step := range p.(map[string]any)["steps"].([]any) {
				step.(map[string]any)["actor"] = actor
			}
		}
	})
}

// planTask is one task of a plan written by setTasks: a task of tasks.json
// that owns every criterion of the example, and its state, which setTasks
// writes to progress.json. A nil deps leaves depends_on out, which format v3
// §8.2 reads as the previous task.
func planTask(id int, state string, deps []int) map[string]any {
	task := map[string]any{"id": id, "title": fmt.Sprintf("Task %d", id),
		"criteria": []any{"REQ-1", "REQ-2"}, "steps": []any{fmt.Sprintf("Build task %d", id)}, "state": state}
	if deps != nil {
		task["depends_on"] = deps
	}
	return task
}

// integrationTask is the state of the derived integration task, for setTasks
// and plan: the plan derives the task itself (format v3 §8.4), and only its
// state is stored. Without it the task is pending.
func integrationTask(state string) map[string]any {
	return map[string]any{"integration": true, "state": state}
}

// planWithOpenTasks is a plan with a pending task and one in progress.
func planWithOpenTasks() []map[string]any {
	return []map[string]any{planTask(1, "pending", nil), planTask(2, "in_progress", []int{})}
}

// setTasks replaces the package's plan: the tasks of tasks.json, and in
// progress.json the state of each of them and of the integration task, which
// is one past the highest id (pending unless integrationTask says otherwise).
// A plan with no tasks has no integration task.
func setTasks(t *testing.T, dir string, tasks ...map[string]any) {
	t.Helper()
	stored, states, integration := splitPlan(tasks)
	editJSON(t, filepath.Join(dir, afspec.TasksFileName), func(m map[string]any) {
		plan := []any{}
		for _, task := range stored {
			task = maps.Clone(task)
			delete(task, "state")
			plan = append(plan, task)
		}
		m["tasks"] = plan
	})
	editJSON(t, filepath.Join(dir, afspec.ProgressFileName), func(m map[string]any) {
		entries := []any{}
		for _, task := range stored {
			entries = append(entries, map[string]any{"id": task["id"], "state": states[task["id"].(int)]})
		}
		if id, ok := integrationIDOf(stored); ok {
			entries = append(entries, map[string]any{"id": id, "state": integration})
		}
		m["tasks"] = entries
	})
}

// splitPlan tells the stored tasks of a plan from the integration task's
// state, and maps each stored id to its state.
func splitPlan(tasks []map[string]any) (stored []map[string]any, states map[int]string, integration string) {
	states = map[int]string{}
	integration = "pending"
	for _, task := range tasks {
		if task["integration"] == true {
			integration = task["state"].(string)
			continue
		}
		stored = append(stored, task)
		states[task["id"].(int)] = task["state"].(string)
	}
	return stored, states, integration
}

// integrationIDOf is the id of the integration task of a plan with these
// stored tasks: one past the highest id, and none for an empty plan.
func integrationIDOf(stored []map[string]any) (int, bool) {
	highest := 0
	for _, task := range stored {
		highest = max(highest, task["id"].(int))
	}
	return highest + 1, len(stored) > 0
}

func setStatus(t *testing.T, dir, status string) {
	t.Helper()
	editFile(t, filepath.Join(dir, "prd.md"), `status: "draft"`, `status: "`+status+`"`)
}

// setUpdatedAt sets the updated_at of the package's progress.json.
func setUpdatedAt(t *testing.T, dir, ts string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.ProgressFileName), func(m map[string]any) { m["updated_at"] = ts })
}

// activate moves the package to active through the library, which records the
// hash of its Intent section, and leaves it as a package activated before the
// contract hash was recorded: one whose contract files a test may still edit,
// and whose tasks close without evidence.
func activate(t *testing.T, dir string) {
	t.Helper()
	active := activateWithContract(t, dir)
	// Such a package has no activation record either: the record came later.
	active.ContractHash, active.Activation = nil, nil
	if err := active.Save(dir); err != nil {
		t.Fatal(err)
	}
}

// activateWithContract moves the package to active through the library, which
// records the hash of its Intent section and of its contract files: a package
// that requires evidence.
func activateWithContract(t *testing.T, dir string) *afspec.Spec {
	t.Helper()
	spec, err := afspec.LoadSpec(dir)
	if err != nil {
		t.Fatal(err)
	}
	active, err := spec.Transition("active", dir)
	if err != nil {
		t.Fatal(err)
	}
	return active
}

// asActivatedNow makes the package's activation record say what its
// frontmatter says now, for a test that changes the contract of an active
// package and stands for its activation with the new one: the record of a
// package without a contract hash is none, as before the record was kept.
func asActivatedNow(spec *afspec.Spec) {
	if spec.ContractHash == nil || spec.Activation == nil {
		spec.Activation = nil
		return
	}
	spec.Activation.ContractHash = maps.Clone(spec.ContractHash)
}

// contractPackage adds a package, gives it the plan, and activates it with its
// contract hash recorded.
func contractPackage(t *testing.T, root, dirName, id, name string, tasks ...map[string]any) string {
	t.Helper()
	dir := addPackage(t, root, dirName, id, name)
	if len(tasks) > 0 {
		setTasks(t, dir, tasks...)
	}
	activateWithContract(t, dir)
	return dir
}

// editCriterionAction changes the action of the package's first criterion: a
// change to its contract.
func editCriterionAction(t *testing.T, dir string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.RequirementsFileName), func(m map[string]any) {
		r := m["requirements"].([]any)[0].(map[string]any)
		r["criteria"].([]any)[0].(map[string]any)["action"] = "do something the package was not activated with"
	})
}

// editTaskStep changes the steps of the package's first task: a change to its
// contract.
func editTaskStep(t *testing.T, dir string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.TasksFileName), func(m map[string]any) {
		m["tasks"].([]any)[0].(map[string]any)["steps"] = []any{"a step the package was not activated with"}
	})
}

// setEvidenceCommand names command as the package's evidence_tests.
func setEvidenceCommand(t *testing.T, dir, command string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.TasksFileName), func(m map[string]any) {
		m["test_commands"].(map[string]any)["evidence_tests"] = command
	})
}

// setTaskState sets the state of one task in the package's progress.json.
func setTaskState(t *testing.T, dir string, id int, state string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.ProgressFileName), func(m map[string]any) {
		for _, e := range m["tasks"].([]any) {
			if e := e.(map[string]any); int(e["id"].(float64)) == id {
				e["state"] = state
			}
		}
	})
}

// readFile is the content of the file at path.
func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// driftIntent edits the ## Intent section, so that an active package no longer
// matches its intent_hash.
func driftIntent(t *testing.T, dir string) {
	t.Helper()
	editFile(t, filepath.Join(dir, "prd.md"), "Coding agents drive", "Coding agents might drive")
}

// removeIntent renames the ## Intent heading, so that the package has none.
func removeIntent(t *testing.T, dir string) {
	t.Helper()
	editFile(t, filepath.Join(dir, "prd.md"), "## Intent", "## Purpose")
}

// breakValidity makes the example fail validation without touching its intent:
// a task claims a criterion the package does not have, which breaks the
// cross-file rule C4, and the criterion it claimed no longer is owned, which
// breaks C5.
func breakValidity(t *testing.T, dir string) {
	t.Helper()
	editFile(t, filepath.Join(dir, "tasks.json"), `"REQ-2.2"`, `"REQ-99"`)
}

// withFrontmatterKey adds a key of its own to the frontmatter of prd.md, which
// the schema does not allow and a write would drop.
func withFrontmatterKey(t *testing.T, dir string) {
	t.Helper()
	editFile(t, filepath.Join(dir, "prd.md"), "schema_version: 3", "schema_version: 3\nbadkey: \"x\"")
}

// addUnknownKey gives tasks.json a key the schema does not allow, as a leaked
// version 2 traceability or a newer format's field would be.
func addUnknownKey(t *testing.T, dir string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, "tasks.json"), func(m map[string]any) { m["traceability"] = []any{} })
}

// addProgressKey gives progress.json a key the schema does not allow, which
// a task move, the one write of that file, would drop.
func addProgressKey(t *testing.T, dir string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.ProgressFileName), func(m map[string]any) { m["stale"] = 1 })
}

// run runs speca and decodes the one JSON object it printed with the public
// decoder, so the tests read the output the way a program would.
func run(t *testing.T, argv ...string) (envelope.AdminEnvelope, int, string) {
	t.Helper()
	env, _, code, stderr := runRaw(t, argv...)
	return env, code, stderr
}

// runRaw is run that also returns the members of the envelope's result as they
// were written, so that a test can tell a field that is absent from one that is
// empty.
func runRaw(t *testing.T, argv ...string) (envelope.AdminEnvelope, map[string]json.RawMessage, int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Main(argv, &stdout, &stderr)
	env, err := envelope.DecodeSpeca(stdout.Bytes())
	if err != nil {
		t.Fatalf("stdout is not one envelope (%v):\n%s", err, stdout.String())
	}
	if code != env.ExitCode {
		t.Fatalf("exit code %d, envelope says %d", code, env.ExitCode)
	}
	var top struct {
		Result map[string]json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &top); err != nil {
		t.Fatal(err)
	}
	return env, top.Result, code, stderr.String()
}

// rawRun is runRaw without the exit code and stderr.
func rawRun(t *testing.T, argv ...string) (envelope.AdminEnvelope, map[string]json.RawMessage) {
	t.Helper()
	env, raw, _, _ := runRaw(t, argv...)
	return env, raw
}

// rawPackages runs speca and returns the members of each entry of packages as
// they were written.
func rawPackages(t *testing.T, argv ...string) (envelope.AdminEnvelope, []map[string]json.RawMessage) {
	t.Helper()
	env, raw := rawRun(t, argv...)
	var packages []map[string]json.RawMessage
	if err := json.Unmarshal(raw["packages"], &packages); err != nil {
		t.Fatalf("packages = %s (%v); error %+v", raw["packages"], err, env.Error)
	}
	return env, packages
}

// result is the envelope's result, or a stop for the test that finds none.
func result(t *testing.T, env envelope.AdminEnvelope) *envelope.AdminResult {
	t.Helper()
	if env.Result == nil {
		t.Fatalf("the call has no result; error: %+v", env.Error)
	}
	return env.Result
}

// succeeds runs the call in root and fails the test unless it exits 0 with a
// result.
func succeeds(t *testing.T, root string, argv ...string) (envelope.AdminEnvelope, *envelope.AdminResult) {
	t.Helper()
	env, code, _ := run(t, append([]string{"--dir", root}, argv...)...)
	if code != cli.ExitOK || !env.OK || env.Result == nil {
		t.Fatalf("%v: code %d, error %+v", argv, code, env.Error)
	}
	return env, env.Result
}

// followed runs the call a next entry names, from the repository, and returns
// its envelope. It is how an agent takes a suggestion.
func followed(t *testing.T, root string, n envelope.Next) (envelope.AdminEnvelope, int) {
	t.Helper()
	env, code, _ := run(t, append([]string{"--dir", root, n.Input}, n.Flags...)...)
	return env, code
}

// refusedAsUsage runs the call and fails the test unless it is a usage error
// that wrote nothing, with no result, the message on stderr and saying each of
// want.
func refusedAsUsage(t *testing.T, root string, argv []string, want ...string) *cli.ErrorInfo {
	t.Helper()
	before := snapshot(t, root)
	env, code, stderr := run(t, argv...)
	e := env.Error
	if code != cli.ExitUsage || e == nil || e.Stage != "usage" || e.Category != "usage" || env.Result != nil || env.OK {
		t.Errorf("%v: code %d: %+v", argv, code, e)
		return e
	}
	if e.Retryable || e.Resumable {
		t.Errorf("%v: retryable %v, resumable %v", argv, e.Retryable, e.Resumable)
	}
	saysAll(t, argv, e.Message, want...)
	if e.Message == "" || !strings.Contains(stderr, e.Message) {
		t.Errorf("%v: stderr %q does not hold the message %q", argv, stderr, e.Message)
	}
	if !maps.Equal(before, snapshot(t, root)) {
		t.Errorf("%v: the repository changed", argv)
	}
	return e
}

// refusedAt runs the call in root and fails the test unless it is exit 1 at the
// stage, in the category, with no result and nothing written. It returns the
// error.
func refusedAt(t *testing.T, root string, stage, category string, argv ...string) *cli.ErrorInfo {
	t.Helper()
	before := snapshot(t, root)
	env, code, _ := run(t, append([]string{"--dir", root}, argv...)...)
	if code != cli.ExitFailed || env.Error == nil || env.Error.Stage != stage || env.Error.Category != category || env.Result != nil || env.OK {
		t.Errorf("%v: code %d, error %+v, result %v; want exit 1 at stage %s, category %s, no result", argv, code, env.Error, env.Result != nil, stage, category)
		return env.Error
	}
	if !maps.Equal(before, snapshot(t, root)) {
		t.Errorf("%v: the repository changed", argv)
	}
	return env.Error
}

// interrupted runs the call with .specs made read-only, so that the status is
// written and the move under archive/ is not, and returns the envelope.
func interrupted(t *testing.T, root string, argv ...string) envelope.AdminEnvelope {
	t.Helper()
	readOnly(t, filepath.Join(root, ".specs"))
	env, code, _ := run(t, append([]string{"--dir", root}, argv...)...)
	if code != cli.ExitFailed {
		t.Fatalf("%v: code %d, error %+v; want exit 1", argv, code, env.Error)
	}
	return env
}

// readOnly makes the directory unwritable for the rest of the test, and
// writable again when it ends so that its temporary directory can be removed.
// It skips as root, who is stopped by nothing.
func readOnly(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("a read-only directory stops nothing as root")
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
}

// writable undoes readOnly before the test ends.
func writable(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

// failWith replaces a library call of the command for the rest of the test.
func failWith[T any](t *testing.T, call *T, replacement T) {
	t.Helper()
	was := *call
	t.Cleanup(func() { *call = was })
	*call = replacement
}

func saysAll(t *testing.T, argv []string, message string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(message, w) {
			t.Errorf("%v: message %q does not say %q", argv, message, w)
		}
	}
}

func warningCodes(env envelope.AdminEnvelope) []string {
	var out []string
	for _, w := range env.Warnings {
		out = append(out, string(w.Code))
	}
	return out
}

// warningsOf lists the warnings of the code.
func warningsOf(env envelope.AdminEnvelope, code string) []envelope.Warning {
	var out []envelope.Warning
	for _, w := range env.Warnings {
		if string(w.Code) == code {
			out = append(out, w)
		}
	}
	return out
}

// oneWarning returns the only warning with the code, or fails the test.
func oneWarning(t *testing.T, env envelope.AdminEnvelope, code, severity string) envelope.Warning {
	t.Helper()
	ws := warningsOf(env, code)
	if len(ws) != 1 || ws[0].Severity != severity {
		t.Fatalf("warnings %+v; want one %s warning of severity %s", env.Warnings, code, severity)
	}
	return ws[0]
}

// checks lists the rule of each finding.
func checks(items []envelope.ValidationItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Check)
	}
	return out
}

// ownChecks are the rules the package breaks on its own, read straight from
// the library, in the order it reports them.
func ownChecks(t *testing.T, dir string) (errs, warns []string) {
	t.Helper()
	spec, err := afspec.LoadSpec(dir)
	if err != nil {
		t.Fatal(err)
	}
	v := spec.Validate()
	for _, e := range v.Errors {
		errs = append(errs, e.Check)
	}
	for _, w := range v.Warnings {
		warns = append(warns, w.Check)
	}
	return errs, warns
}

func dirs(packages []envelope.PackageInfo) []string {
	var out []string
	for _, p := range packages {
		out = append(out, filepath.ToSlash(p.SpecDir))
	}
	return out
}

func kinds(changes []envelope.Change) []string {
	out := make([]string, len(changes))
	for i, c := range changes {
		out[i] = c.Kind
	}
	return out
}

// changed lists the ids of a result's changes.
func changed(r *envelope.AdminResult) []int {
	var out []int
	for _, c := range r.Changes {
		out = append(out, c.ID)
	}
	return out
}

func changeFor(r *envelope.AdminResult, id int) *envelope.Change {
	for i := range r.Changes {
		if r.Changes[i].ID == id {
			return &r.Changes[i]
		}
	}
	return nil
}

// statusCalls lists the suggestions in next that change a package's status.
func statusCalls(next []envelope.Next) []envelope.Next {
	var out []envelope.Next
	for _, n := range next {
		if slices.Contains(n.Flags, "--status") {
			out = append(out, n)
		}
	}
	return out
}

// claim is the call that claims task id of the package at dir.
func claim(dir string, id int) envelope.Next {
	return envelope.Next{Tool: "speca", Input: dir, Flags: []string{"--task", fmt.Sprint(id), "--state", "in_progress"}}
}

// sameCall reports whether n is a call to the tool with the flags for the input.
func sameCall(n, want envelope.Next) bool {
	return n.Tool == want.Tool && n.Input == want.Input && slices.Equal(n.Flags, want.Flags)
}

// hasCall reports whether next holds the call.
func hasCall(next []envelope.Next, want envelope.Next) bool {
	return slices.ContainsFunc(next, func(n envelope.Next) bool { return sameCall(n, want) })
}

// snapshot records every file and directory under root with its mode, size and
// modification time.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		out[rel] = info.Mode().String() + " " + strconv.FormatInt(info.Size(), 10) + " " + strconv.FormatInt(info.ModTime().UnixNano(), 10)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// treeBytes records what every file under dir holds and when it was written.
func treeBytes(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		out[rel] = info.ModTime().String() + "\x00" + string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// normalized is the stdout of a call without the two members that say when it
// ran, so that two calls can be compared.
func normalized(t *testing.T, stdout []byte) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(stdout, &m); err != nil {
		t.Fatalf("%v:\n%s", err, stdout)
	}
	delete(m, "duration_ms")
	delete(m, "started_at")
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func loadSpec(t *testing.T, dir string) *afspec.Spec {
	t.Helper()
	spec, err := afspec.LoadSpec(dir)
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func statusOnDisk(t *testing.T, dir string) string { t.Helper(); return loadSpec(t, dir).Status }

// supersedesOf is the supersedes list of the package, read from disk.
func supersedesOf(t *testing.T, dir string) []string { t.Helper(); return loadSpec(t, dir).Supersedes }

// onDisk loads the package and returns the state of each task of its plan, the
// integration task included, by id.
func onDisk(t *testing.T, dir string) map[int]string {
	t.Helper()
	out := map[int]string{}
	for _, task := range loadSpec(t, dir).Plan() {
		out[task.Id] = string(task.State)
	}
	return out
}

// updatedAtIn is the updated_at of the progress.json in dir, which must be a
// UTC time in RFC 3339.
func updatedAtIn(t *testing.T, dir string) time.Time {
	t.Helper()
	raw := loadSpec(t, dir).UpdatedAt
	ts, err := time.Parse(time.RFC3339, raw)
	if err != nil || !strings.HasSuffix(raw, "Z") {
		t.Fatalf("updated_at %q is not a UTC time in RFC 3339 (%v)", raw, err)
	}
	return ts
}

// plan is a package in memory with a plan from tasks made by planTask: the
// tasks in tasks.json, their states and the integration task's in
// progress.json. The package is full, so it has an integration task, one past
// the highest id, when it has a task.
func plan(tasks ...map[string]any) *afspec.Spec {
	stored, states, integration := splitPlan(tasks)
	s := &afspec.Spec{Tasks: &afspec.TasksV3Json{}, Progress: &afspec.ProgressV3Json{}}
	for _, m := range stored {
		task := afspec.Task{Id: m["id"].(int), Title: m["title"].(string)}
		if d, ok := m["depends_on"]; ok {
			task.DependsOn = d.([]int)
		}
		s.Tasks.Tasks = append(s.Tasks.Tasks, task)
		s.Progress.Tasks = append(s.Progress.Tasks, afspec.TaskProgress{Id: task.Id, State: afspec.TaskState(states[task.Id])})
	}
	if id, ok := integrationIDOf(stored); ok {
		s.Progress.Tasks = append(s.Progress.Tasks, afspec.TaskProgress{Id: id, State: afspec.TaskState(integration)})
	}
	return s
}

func ids(moves []move) []int {
	var out []int
	for _, m := range moves {
		out = append(out, m.id)
	}
	return out
}

// statesOf is the state of each task of a progress, by id.
func statesOf(p *afspec.ProgressV3Json) map[int]afspec.TaskState {
	out := map[int]afspec.TaskState{}
	if p == nil {
		return out
	}
	for _, e := range p.Tasks {
		out[e.Id] = e.State
	}
	return out
}

func ptr[T any](v T) *T { return &v }

// roundTripFunc is an http.RoundTripper.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// specrBinary is the real specr command, built once per run of the package's
// tests: its Main is in a package main, which a test cannot import, and the
// end-to-end test must not stand a double in its place.
var specrBinary struct {
	once sync.Once
	dir  string
	path string
	err  error
}

// specr returns the path of the built specr. Building takes seconds, so -short
// skips what needs it.
func specr(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("-short: building specr takes seconds")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go tool is not on the path, so specr cannot be built")
	}
	specrBinary.once.Do(func() {
		if specrBinary.dir, specrBinary.err = os.MkdirTemp("", "speca-test-specr"); specrBinary.err != nil {
			return
		}
		specrBinary.path = filepath.Join(specrBinary.dir, "specr")
		if out, err := exec.Command(goTool, "build", "-o", specrBinary.path, "github.com/agent-fox-dev/spec/cmd/specr").CombinedOutput(); err != nil {
			specrBinary.err = fmt.Errorf("building specr: %v\n%s", err, out)
		}
	})
	if specrBinary.err != nil {
		t.Fatal(specrBinary.err)
	}
	return specrBinary.path
}

// runSpecr runs the built specr with the call a next entry names, from root,
// and decodes its envelope.
func runSpecr(t *testing.T, bin, root string, n envelope.Next) envelope.RenderEnvelope {
	t.Helper()
	cmd := exec.Command(bin, append([]string{n.Input}, n.Flags...)...)
	cmd.Dir = root
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("specr %s %s: %v\n%s", n.Input, strings.Join(n.Flags, " "), err, stderr.String())
	}
	env, err := envelope.DecodeSpecr(stdout.Bytes())
	if err != nil || env.Result == nil {
		t.Fatalf("specr's output: %v\n%s", err, stdout.String())
	}
	return env
}

// siblingLine fails the test unless help carries the sentence naming the three
// commands on a line of its own, after the title line and before Usage:, with a
// blank line on each side, so that an agent that finds one command knows the
// other two.
func siblingLine(t *testing.T, what, help string) {
	t.Helper()
	usage := strings.Index(help, "Usage:")
	if usage < 0 {
		t.Errorf("%s: the help has no Usage: line:\n%s", what, help)
		return
	}
	before := help[:usage]
	if !strings.Contains(before, "\n\n"+cli.SiblingCommands+"\n\n") {
		t.Errorf("%s: the sentence is not on a line of its own, with a blank line on each side, before Usage::\n%s", what, before)
	}
	if title, _, _ := strings.Cut(help, "\n"); title == "" || strings.Index(before, cli.SiblingCommands) < len(title) {
		t.Errorf("%s: the title line %q does not come before the sentence:\n%s", what, title, before)
	}
}

// intentHashOf is the intent_hash the package on disk records.
func intentHashOf(t *testing.T, dir string) string {
	t.Helper()
	spec := loadSpec(t, dir)
	if spec.IntentHash == nil {
		t.Fatalf("%s has no intent_hash", dir)
	}
	return *spec.IntentHash
}

// refusedWithReport runs the call and fails the test unless it is exit 1 at
// the stage, in the category, with nothing written, and with the result the
// report of the package as it is on disk: no changes and no next, so that the
// caller sees its tasks without another call and is pointed at nothing another
// agent may hold. The summary is the refusal. It returns the envelope.
func refusedWithReport(t *testing.T, root, stage, category string, argv ...string) envelope.AdminEnvelope {
	t.Helper()
	before := snapshot(t, root)
	env, code, _ := run(t, append([]string{"--dir", root}, argv...)...)
	e := env.Error
	if code != cli.ExitFailed || e == nil || e.Stage != stage || e.Category != category || env.OK {
		t.Fatalf("%v: code %d: %+v; want exit 1 at stage %s, category %s", argv, code, e, stage, category)
	}
	if e.Retryable || e.Resumable {
		t.Errorf("%v: retryable %v, resumable %v", argv, e.Retryable, e.Resumable)
	}
	r := env.Result
	if r == nil || len(r.Tasks) == 0 || r.Tasks[0].ID != 1 || r.Valid == nil || r.TaskCounts == nil || len(r.Changes) != 0 || len(env.Next) != 0 {
		t.Errorf("%v: result %+v, next %+v; want the report of the package on disk, without changes or next", argv, r, env.Next)
	}
	if env.Summary != e.Message && !strings.HasPrefix(e.Message, env.Summary) {
		t.Errorf("%v: summary %q is not the refusal %q", argv, env.Summary, e.Message)
	}
	if !maps.Equal(before, snapshot(t, root)) {
		t.Errorf("%v: the repository changed", argv)
	}
	return env
}

// report16 is the result of the report form for a package in .specs. A draft and
// an active package can take a write, as the report form says of a package whose
// intent has not drifted.
func report16(status string, done, total int, next *envelope.TaskInfo, valid bool) *Result {
	return &Result{AdminResult: envelope.AdminResult{
		SpecDir: ".specs/16_indexed_code_search", SpecID: "16", SpecName: "indexed_code_search", Status: status,
		Valid: ptr(valid), TaskCounts: &envelope.TaskCounts{Done: done, Total: total}, NextTask: next,
	}, writable: status == "draft" || status == "active"}
}

// listOf is a list result of packages with these statuses; "" is one that did
// not load.
func listOf(statuses ...string) *Result {
	out := []envelope.PackageInfo{}
	for i, s := range statuses {
		p := envelope.PackageInfo{SpecDir: fmt.Sprintf(".specs/%02d_p", i+1)}
		if s == "" {
			p.LoadError = "cannot read prd.md"
		} else {
			p.Status = s
		}
		out = append(out, p)
	}
	return &Result{AdminResult: envelope.AdminResult{Packages: out}}
}

// verdictOf is a verdict result with these rules broken.
func verdictOf(dir string, rules ...string) *Result {
	v := &envelope.ValidationReport{Valid: len(rules) == 0, ErrorCount: len(rules)}
	for _, r := range rules {
		v.Errors = append(v.Errors, envelope.ValidationItem{Check: r})
	}
	return &Result{AdminResult: envelope.AdminResult{SpecDir: dir, Valid: ptr(v.Valid), Validation: v}}
}

// migrateOutcomes is each entry of a migrate result as "spec_dir migrated".
func migrateOutcomes(entries []envelope.MigratedInfo) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e.SpecDir+" "+e.Migrated)
	}
	return out
}

// versionOnDisk is the schema_version the package's prd.md declares.
func versionOnDisk(t *testing.T, dir string) int { t.Helper(); return loadSpec(t, dir).SchemaVersion }

// envelopeSummary is the summary of the envelope the run builds around r.
func envelopeSummary(r *Result) string {
	return cli.NewRun(tool, "v").Envelope(cli.ExitOK, r, nil).Summary
}

// gateRepo is a repository with one package, 05_gate, whose linter and
// all_tests commands are shell scripts in a directory outside the repository,
// and a state directory of its own in $XDG_STATE_HOME.
type gateRepo struct {
	root  string // the repository
	dir   string // the package
	bin   string // the scripts, outside the repository
	ran   string // the file each script appends its name to when it runs
	state string // $XDG_STATE_HOME
}

func newGateRepo(t *testing.T) *gateRepo {
	t.Helper()
	g := newGateDir(t)
	gitInit(t, g.root)
	return g
}

// newGateDir is newGateRepo without git: a directory with the package and no
// .git.
func newGateDir(t *testing.T) *gateRepo {
	t.Helper()
	g := &gateRepo{root: t.TempDir(), bin: t.TempDir(), state: t.TempDir()}
	t.Setenv("XDG_STATE_HOME", g.state)
	g.ran = filepath.Join(g.bin, "ran")
	g.dir = addPackage(t, g.root, "05_gate", "05", "gate")
	g.setCommands(t, g.script(t, "linter", ""), g.script(t, "all_tests", ""))
	return g
}

// gitInit makes root a git repository on a branch main with everything in it
// committed. Its own configuration holds an identity, no signing and its own
// hooks directory, so that a commit speca makes in it needs nothing of the
// machine's configuration.
func gitInit(t *testing.T, root string) {
	t.Helper()
	git(t, root, "init", "-q")
	for _, kv := range [][2]string{{"user.name", "Gate Test"}, {"user.email", "gate@example.com"},
		{"commit.gpgsign", "false"}, {"core.hooksPath", ".git/hooks"}} {
		git(t, root, "config", kv[0], kv[1])
	}
	git(t, root, "add", "-A")
	git(t, root, "commit", "-q", "-m", "base")
}

// newTaskRepo is a gate repository whose package is activated without a
// contract hash, all of it committed: a task is opened and closed in it with
// --begin and --finish.
func newTaskRepo(t *testing.T) *gateRepo {
	t.Helper()
	g := newGateRepo(t)
	activate(t, g.dir)
	g.commit(t, "activate")
	return g
}

// begin opens task id of the package with --begin and the flags after it,
// and fails the test unless it succeeds.
func (g *gateRepo) begin(t *testing.T, id string, flags ...string) *envelope.AdminResult {
	t.Helper()
	env, code, _ := run(t, append([]string{"--dir", g.root, "05", "--task", id, "--begin"}, flags...)...)
	if code != cli.ExitOK || env.Result == nil {
		t.Fatalf("--task %s --begin %v: code %d, error %+v", id, flags, code, env.Error)
	}
	return env.Result
}

// messageFile writes a commit message file outside the repository and
// returns its path.
func messageFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "message")
	writeFile(t, path, text)
	return path
}

// finish closes task id of the package with --finish, the message file and
// the flags after them.
func (g *gateRepo) finish(t *testing.T, id, message string, flags ...string) (envelope.AdminEnvelope, int) {
	t.Helper()
	env, code, _ := run(t, append([]string{"--dir", g.root, "05", "--task", id, "--finish", "--message", message}, flags...)...)
	return env, code
}

// committedEntry is the entry the progress.json of the commit HEAD holds for
// the task with the given id, in the package at dir under root.
func committedEntry(t *testing.T, root, dir string, id int) afspec.TaskProgress {
	t.Helper()
	rel, _ := filepath.Rel(root, filepath.Join(dir, afspec.ProgressFileName))
	var p afspec.ProgressV3Json
	if err := json.Unmarshal([]byte(git(t, root, "show", "HEAD:"+filepath.ToSlash(rel))), &p); err != nil {
		t.Fatal(err)
	}
	for _, e := range p.Tasks {
		if e.Id == id {
			return e
		}
	}
	t.Fatalf("the committed progress.json holds no task %d", id)
	return afspec.TaskProgress{}
}

// passingScript writes a script that exits 0 and returns its path.
func passingScript(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pass")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// progressEntry is the entry progress.json holds for the task with the given
// id, as written.
func progressEntry(t *testing.T, dir string, id int) map[string]any {
	t.Helper()
	var p struct {
		Tasks []map[string]any `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, afspec.ProgressFileName))), &p); err != nil {
		t.Fatal(err)
	}
	for _, e := range p.Tasks {
		if e["id"] == float64(id) {
			return e
		}
	}
	return nil
}

// specrRender is the Markdown the built specr writes for the package scoped
// to task id.
func (g *gateRepo) specrRender(t *testing.T, id string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "specr.md")
	runSpecr(t, specr(t), g.root, envelope.Next{Input: "05", Flags: []string{"--task", id, "--markdown-file", path}})
	return readFile(t, path)
}

// git runs git in root with an identity, a default branch and no signing of
// its own, so that it needs nothing of the machine's configuration and runs in
// a clean environment, and returns its output, trimmed. It takes no optional
// lock, so that reading the status does not rewrite the index.
func git(t *testing.T, root string, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	cmd := exec.Command("git", append([]string{"-c", "init.defaultBranch=main", "-c", "commit.gpgsign=false",
		"-c", "user.name=Gate Test", "-c", "user.email=gate@example.com", "-c", "core.hooksPath=" + os.DevNull}, args...)...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// allTestsRuns counts the times the all_tests script ran.
func (g *gateRepo) allTestsRuns(t *testing.T) int {
	t.Helper()
	n := 0
	for _, r := range g.runs(t) {
		if r == "all_tests" {
			n++
		}
	}
	return n
}

// script writes an executable script called name to the scripts directory,
// which appends its name to the run file and then runs body, and returns its
// path.
func (g *gateRepo) script(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(g.bin, name)
	content := "#!/bin/sh\necho " + name + " >> '" + g.ran + "'\n" + body + "\n"
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// setCommands names the package's linter and all_tests commands.
func (g *gateRepo) setCommands(t *testing.T, linter, allTests string) {
	t.Helper()
	setCommandsOf(t, g.dir, linter, allTests)
}

// setCommandsOf names the linter and all_tests commands of the package in dir.
func setCommandsOf(t *testing.T, dir, linter, allTests string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.TasksFileName), func(m map[string]any) {
		m["test_commands"] = map[string]any{"linter": linter, "all_tests": allTests}
	})
}

// gateOf runs speca's gate form on the package ref of the repository.
func (g *gateRepo) gateOf(t *testing.T, ref string, args ...string) envelope.AdminEnvelope {
	t.Helper()
	env, code, _ := run(t, append([]string{"--dir", g.root, ref, "--gate"}, args...)...)
	if code != cli.ExitOK || env.Result == nil || env.Result.Gate == nil {
		t.Fatalf("%s --gate %v: code %d, error %+v", ref, args, code, env.Error)
	}
	return env
}

// report runs speca's gate report on the package ref of the repository and
// returns the envelope and the members of gate_report as they were written.
func (g *gateRepo) report(t *testing.T, ref string, args ...string) (envelope.AdminEnvelope, map[string]json.RawMessage) {
	t.Helper()
	env, raw, code, _ := runRaw(t, append([]string{"--dir", g.root, ref, "--gate-report"}, args...)...)
	if code != cli.ExitOK || env.Result == nil || env.Result.GateReport == nil {
		t.Fatalf("%s --gate-report %v: code %d, error %+v", ref, args, code, env.Error)
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw["gate_report"], &members); err != nil {
		t.Fatal(err)
	}
	return env, members
}

// commit commits everything in the repository with the message, and returns
// the commit.
func (g *gateRepo) commit(t *testing.T, message string) string {
	t.Helper()
	git(t, g.root, "add", "-A")
	git(t, g.root, "commit", "-q", "-m", message)
	return git(t, g.root, "rev-parse", "HEAD")
}

// gate runs speca's gate form on the package with the flags after --gate, and
// returns the envelope and the members of its gate as they were written.
func (g *gateRepo) gate(t *testing.T, args ...string) (envelope.AdminEnvelope, map[string]json.RawMessage) {
	t.Helper()
	env, raw, code, _ := runRaw(t, append([]string{"--dir", g.root, "05", "--gate"}, args...)...)
	if code != cli.ExitOK || !env.OK || env.Result == nil || env.Result.Gate == nil {
		t.Fatalf("--gate %v: code %d, error %+v", args, code, env.Error)
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw["gate"], &members); err != nil {
		t.Fatal(err)
	}
	return env, members
}

// runs lists the scripts that ran, in order, from the run file.
func (g *gateRepo) runs(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(g.ran)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(b))
}

// numbered is a shell loop that prints n numbered lines, "line 1" to "line n".
func numbered(n int) string {
	return `i=1; while [ $i -le ` + strconv.Itoa(n) + ` ]; do echo "line $i"; i=$((i+1)); done`
}

// homeGitConfig makes git read its global configuration from $HOME for the
// rest of the test, whatever the environment the tests run in says: a clean
// environment points GIT_CONFIG_GLOBAL at the null device.
func homeGitConfig(t *testing.T) {
	t.Helper()
	for _, name := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM"} {
		t.Setenv(name, "") // restores the value when the test ends
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

// commandNames lists the name of each command of a gate.
func commandNames(cmds []envelope.GateCommand) []string {
	var out []string
	for _, c := range cmds {
		out = append(out, c.Name)
	}
	return out
}

// TestMain turns git's background maintenance and gc off for every git the
// tests start: one left running from a test's commit writes under .git
// while a later check of that repository reads it.
func TestMain(m *testing.M) {
	// The state directory is the package's own, shared by the tests that run
	// in parallel: each writes under its repository's key, so none sees
	// another's. A test that reads the directory sets one of its own and
	// runs alone.
	state, err := os.MkdirTemp("", "speca-test-state-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for k, v := range map[string]string{"GIT_CONFIG_COUNT": "2",
		"GIT_CONFIG_KEY_0": "maintenance.auto", "GIT_CONFIG_VALUE_0": "false",
		"GIT_CONFIG_KEY_1": "gc.auto", "GIT_CONFIG_VALUE_1": "0", gate.StateEnv: state} {
		_ = os.Setenv(k, v)
	}
	code := m.Run()
	if specrBinary.dir != "" {
		_ = os.RemoveAll(specrBinary.dir)
	}
	_ = os.RemoveAll(state)
	os.Exit(code)
}

// setAffected names the package's affected_tests command: a script that
// records its arguments in the scripts directory, with argument after it.
func (g *gateRepo) setAffected(t *testing.T, argument string) {
	t.Helper()
	script := g.script(t, "affected_tests", `printf '%s' "$*" > '`+filepath.Join(g.bin, "affected-args")+`'`)
	editJSON(t, filepath.Join(g.dir, afspec.TasksFileName), func(m map[string]any) {
		m["test_commands"].(map[string]any)["affected_tests"] = script + " " + argument
	})
}

// affectedArgs is what the affected_tests script was last given.
func (g *gateRepo) affectedArgs(t *testing.T) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(g.bin, "affected-args"))
	return string(b)
}

// writeSteering writes the spec root's steering, with lines in its
// frontmatter beside a version.
func (g *gateRepo) writeSteering(t *testing.T, lines string) {
	t.Helper()
	writeFile(t, filepath.Join(g.root, ".specs", "steering.md"), "---\nversion: 1.0.0\n"+lines+
		"amendments:\n  - version: 1.0.0\n    date: 2026-10-15\n    change: A.\n---\n# Steering\n\nKeep tests fast.\n")
}

// handoffRoot is a spec root with 01, 02 depending on 01, and 03 depending on
// 02, and an archived 00; it returns the root and the three package
// directories.
func handoffRoot(t *testing.T) (root string, dirs map[string]string) {
	t.Helper()
	root = t.TempDir()
	dirs = map[string]string{
		"01": addPackage(t, root, "01_one", "01", "one"),
		"02": addPackage(t, root, "02_two", "02", "two"),
		"03": addPackage(t, root, "03_three", "03", "three"),
	}
	setDependencies(t, dirs["02"], "01")
	setDependencies(t, dirs["03"], "02")
	for _, dir := range dirs {
		setActors(t, dir, "operator")
		renderPackage(t, root, dir)
	}
	addPackage(t, root, "archive/00_zero", "00", "zero")
	return root, dirs
}

// setHandoffs gives the package in dir these handoffs, each its id, what, to
// and one criterion.
func setHandoffs(t *testing.T, dir string, handoffs ...[4]string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.RequirementsFileName), func(m map[string]any) {
		var hs []any
		for _, h := range handoffs {
			hs = append(hs, map[string]any{"id": h[0], "what": h[1], "to": h[2], "criteria": []any{h[3]}})
		}
		if hs == nil {
			delete(m, "handoffs")
		} else {
			m["handoffs"] = hs
		}
	})
	renderPackage(t, filepath.Dir(filepath.Dir(dir)), dir)
}

// setTakes makes task 1 of the package in dir take these handoffs.
func setTakes(t *testing.T, dir string, takes ...string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.TasksFileName), func(m map[string]any) {
		task := m["tasks"].([]any)[0].(map[string]any)
		if len(takes) == 0 {
			delete(task, "takes_handoffs")
			return
		}
		var ts []any
		for _, x := range takes {
			ts = append(ts, x)
		}
		task["takes_handoffs"] = ts
	})
	renderPackage(t, filepath.Dir(filepath.Dir(dir)), dir)
}

// validation is the verdict of the package ref of the root, with flags.
func validation(t *testing.T, root, ref string, flags ...string) *envelope.ValidationReport {
	t.Helper()
	env, _ := rawRun(t, append([]string{"--dir", root, "--validate", ref}, flags...)...)
	r := result(t, env)
	if env.ExitCode != cli.ExitOK || r.Validation == nil {
		t.Fatalf("speca --validate %s %v: exit %d, %+v", ref, flags, env.ExitCode, env.Error)
	}
	return r.Validation
}

// itemsOf are the items of the check among items.
func itemsOf(items []envelope.ValidationItem, check string) []envelope.ValidationItem {
	var out []envelope.ValidationItem
	for _, it := range items {
		if it.Check == check {
			out = append(out, it)
		}
	}
	return out
}

// renderPackage writes the package's spec.md, so that its verdict does not
// warn that the render is missing.
func renderPackage(t *testing.T, root, dir string) {
	t.Helper()
	if _, code, _ := run(t, "--dir", root, dir, "--render"); code != cli.ExitOK {
		t.Fatalf("speca %s --render: exit %d", dir, code)
	}
}
