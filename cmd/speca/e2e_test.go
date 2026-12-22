package main

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
)

// An agent reads a package's state, renders the task it is pointed at with the
// real specr, claims it as suggested, has it rendered again, and finishes it.
// Only the built specr proves that the calls speca suggests are calls specr
// takes, and that the two agree on the tasks. Reading and rendering change
// nothing; the claim and the finish are on disk.
func TestAnAgentFollowsNextFromTheReportToTheFinishedTask(t *testing.T) {
	bin := specr(t)
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	t.Chdir(root)
	before := snapshot(t, root)

	// The report: a draft that validates is told to activate, then to claim task
	// 1, then to render it.
	report, code, _ := run(t, "09")
	r := result(t, report)
	if code != cli.ExitOK || r.SpecID != "09" || len(r.Tasks) != 3 || r.NextTask == nil || r.NextTask.ID != 1 || !r.Tasks[0].Ready || r.Tasks[1].Ready ||
		r.Tasks[2].Kind != "integration" || r.Tasks[2].Ready {
		t.Fatalf("code %d: %+v", code, r)
	}
	const input = ".specs/09_agent_mode"
	want := []envelope.Next{
		{Tool: "speca", Input: input, Flags: []string{"--status", "active"}},
		claim(input, 1),
		{Tool: "specr", Input: input, Flags: []string{"--task", "1"}},
	}
	if len(report.Next) != 3 || !sameCall(report.Next[0], want[0]) || !sameCall(report.Next[1], want[1]) || !sameCall(report.Next[2], want[2]) {
		t.Fatalf("next = %+v; want %+v", report.Next, want)
	}

	rendered := runSpecr(t, bin, root, report.Next[2])
	if task := rendered.Result.Task; task == nil || task.ID != 1 || !task.Ready || rendered.Result.Scope != "task" {
		t.Errorf("specr rendered %+v; want task 1, ready", task)
	}
	for i, task := range rendered.Result.Tasks {
		if task.Ready != r.Tasks[i].Ready {
			t.Errorf("task %d: speca says ready %v, specr %v", task.ID, r.Tasks[i].Ready, task.Ready)
		}
	}
	if !maps.Equal(before, snapshot(t, root)) {
		t.Error("reading and rendering changed the repository")
	}

	claimed, code, _ := run(t, append([]string{report.Next[1].Input}, report.Next[1].Flags...)...)
	if code != cli.ExitOK || onDisk(t, dir)[1] != "in_progress" ||
		!slices.Equal(result(t, claimed).Changes, []envelope.Change{{Kind: "task", ID: 1, From: "pending", To: "in_progress"}}) {
		t.Fatalf("the claim: code %d, %+v, on disk %v", code, claimed.Error, onDisk(t, dir))
	}
	if len(claimed.Next) != 1 || !sameCall(claimed.Next[0], want[2]) {
		t.Fatalf("after the claim: next = %+v; want the render of task 1", claimed.Next)
	}
	if task := runSpecr(t, bin, root, claimed.Next[0]).Result.Task; task == nil || task.ID != 1 || task.State != "in_progress" {
		t.Errorf("specr rendered %+v; want task 1, in progress", task)
	}

	done, code, _ := run(t, "09", "--task", "1", "--state", "done")
	if code != cli.ExitOK || onDisk(t, dir)[1] != "done" {
		t.Fatalf("code %d: %+v; on disk %v", code, done.Error, onDisk(t, dir))
	}
	if len(done.Next) == 0 || !sameCall(done.Next[0], claim(input, 2)) {
		t.Errorf("after task 1 is done: next = %+v; want the claim of task 2", done.Next)
	}
}

// An agent activates a draft whose render is current, and the activation writes
// the render of the activated package: its new status and its intent hash.
func TestAnAgentActivatesAPackageAndItsRenderIsWrittenWithIt(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	succeeds(t, root, "09", "--render")

	_, r := succeeds(t, root, "09", "--status", "active")
	if !slices.Equal(r.Changes, []envelope.Change{{Kind: "status", From: "draft", To: "active"}}) {
		t.Fatalf("changes %+v; want draft → active", r.Changes)
	}
	got := renderedFile(t, dir)
	if got != renderOf(t, dir) {
		t.Error("spec.md is not the render of the activated package")
	}
	if !strings.Contains(got, "**Status:** active") || r.IntentHash == "" || !strings.Contains(got, r.IntentHash) {
		t.Errorf("spec.md does not carry the new status and the intent hash %q", r.IntentHash)
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "*.tmp.*")); len(matches) > 0 {
		t.Errorf("temp files were left behind: %v", matches)
	}
}

// An agent edits a package by hand, is told by the verdict that its render is
// stale and how to repair it, repairs it with one call, and the verdict is
// clean again.
func TestAnAgentIsToldItsRenderIsStaleAndRepairsIt(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	setDependencies(t, dir) // the example depends on a spec 08 the root does not hold
	succeeds(t, root, "09", "--render")
	editFile(t, filepath.Join(dir, "requirements.json"), `"JSON-only stdout in agent mode"`, `"JSON-only stdout in agent mode, edited by hand"`)

	_, v := succeeds(t, root, "09", "--validate")
	var finding *envelope.ValidationItem
	for i, e := range v.Validation.Errors {
		if e.Check == "rendered" {
			finding = &v.Validation.Errors[i]
		}
	}
	if *v.Valid || finding == nil {
		t.Fatalf("valid %v, errors %+v; want a rendered error", *v.Valid, v.Validation.Errors)
	}
	if !regexp.MustCompile(`line \d+`).MatchString(finding.Message) || !strings.Contains(finding.Message, "speca 09_agent_mode --render") {
		t.Errorf("message %q does not name the line and the call that repairs it", finding.Message)
	}

	before := withoutRender(treeBytes(t, dir))
	_, r := succeeds(t, root, "09", "--render")
	if got := outcomes(r.Rendered); !slices.Equal(got, []string{".specs/09_agent_mode written"}) {
		t.Errorf("rendered %v", got)
	}
	if !maps.Equal(before, withoutRender(treeBytes(t, dir))) {
		t.Error("the render changed a file other than spec.md")
	}

	_, v = succeeds(t, root, "09", "--validate")
	if !*v.Valid {
		t.Errorf("the repaired package does not validate: %+v", v.Validation.Errors)
	}
	for _, e := range append(v.Validation.Errors, v.Validation.Warnings...) {
		if e.Check == "rendered" {
			t.Errorf("a rendered finding is left: %+v", e)
		}
	}
}

// A maintainer sees which renders a renderer change made stale, brings every
// one of them up to date, archive included, and finds only spec.md changed.
func TestAMaintainerBringsEveryRenderUpToDate(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dirs := []string{
		addPackage(t, root, "01_a", "01", "a"), addPackage(t, root, "02_b", "02", "b"),
		addPackage(t, root, "03_c", "03", "c"), addPackage(t, root, "archive/04_d", "04", "d"),
	}
	for _, dir := range dirs {
		writeFile(t, filepath.Join(dir, afspec.RenderedFileName), "<!-- an earlier renderer -->\n\n# PRD\n")
	}
	specs := filepath.Join(root, ".specs")
	before := snapshot(t, specs)
	contents := treeBytes(t, specs)

	_, dry := succeeds(t, root, "--render", "--all", "--dry-run")
	want := []string{".specs/01_a written", ".specs/02_b written", ".specs/03_c written", ".specs/archive/04_d written"}
	if got := outcomes(dry.Rendered); !dry.DryRun || !slices.Equal(got, want) {
		t.Errorf("the dry run: dry_run %v, rendered %v; want %v", dry.DryRun, got, want)
	}
	if !maps.Equal(before, snapshot(t, specs)) {
		t.Fatal("the dry run wrote to the spec root")
	}

	env, r := succeeds(t, root, "--render", "--all")
	if got := outcomes(r.Rendered); !slices.Equal(got, want) {
		t.Errorf("rendered %v; want %v", got, want)
	}
	if env.Summary != "speca: 4 written, 0 unchanged, 0 failed" {
		t.Errorf("summary %q", env.Summary)
	}
	for _, dir := range dirs {
		if renderedFile(t, dir) != renderOf(t, dir) {
			t.Errorf("%s holds no current spec.md", dir)
		}
	}
	after := treeBytes(t, specs)
	for name := range after {
		if after[name] != contents[name] && filepath.Base(name) != afspec.RenderedFileName {
			t.Errorf("%s changed, and it is not a spec.md", name)
		}
	}
}

// A maintainer amends the steering, is told which amendment an active package
// was written before, checks the package, and clears the warning by moving the
// package's steering_version.
func TestAMaintainerAmendsTheSteeringAndClearsWhatAPackageMissed(t *testing.T) {
	t.Parallel()
	root := newRepo(t)
	dir := pkgDir(root, "09_agent_mode")
	setDependencies(t, dir) // the example depends on a spec 08 the root does not hold
	editFile(t, filepath.Join(dir, "prd.md"), "schema_version: 3\n", "schema_version: 3\nsteering_version: \"1.0.0\"\n")
	activate(t, dir)
	steering := filepath.Join(root, ".specs", "steering.md")
	const baseline = "  - version: 1.0.0\n    date: 2026-10-15\n    change: The baseline.\n"
	writeFile(t, steering, "---\nversion: 1.0.0\namendments:\n"+baseline+"---\n# Steering\n\nUse make check.\n")

	// The amendment: a directive, and a record of it at 1.1.0.
	writeFile(t, steering, "---\nversion: 1.1.0\namendments:\n"+
		"  - version: 1.1.0\n    date: 2026-11-06\n    change: Every command writes one JSON object.\n"+baseline+
		"---\n# Steering\n\nUse make check.\n\nEvery command writes one JSON object.\n")
	before := withoutPRD(treeBytes(t, dir))

	_, v := succeeds(t, root, "09", "--validate")
	var found []envelope.ValidationItem
	for _, w := range v.Validation.Warnings {
		if w.Check == "steering_version" {
			found = append(found, w)
		}
	}
	if !*v.Valid || len(found) != 1 {
		t.Fatalf("valid %v, steering_version findings %+v; want valid and one warning", *v.Valid, found)
	}
	for _, s := range []string{"1.0.0", "1.1.0", "2026-11-06", "Every command writes one JSON object."} {
		if !strings.Contains(found[0].Message, s) {
			t.Errorf("message %q lacks %q", found[0].Message, s)
		}
	}

	// A hand edit of prd.md leaves spec.md behind it, so the edit is rendered.
	editFile(t, filepath.Join(dir, "prd.md"), `steering_version: "1.0.0"`, `steering_version: "1.1.0"`)
	succeeds(t, root, "09", "--render")
	_, v = succeeds(t, root, "09", "--validate")
	if !*v.Valid {
		t.Errorf("the package does not validate: %+v", v.Validation.Errors)
	}
	for _, w := range append(v.Validation.Errors, v.Validation.Warnings...) {
		if w.Check == "steering_version" {
			t.Errorf("a finding is left: %+v", w)
		}
	}
	if !maps.Equal(before, withoutPRD(treeBytes(t, dir))) {
		t.Error("a file of the package other than prd.md and its render changed")
	}
}

// withoutPRD is the files of a tree, prd.md and its render left out.
func withoutPRD(tree map[string]string) map[string]string {
	out := withoutRender(tree)
	delete(out, "prd.md")
	return out
}

// An implementer gates the base branch, gates a change on a branch, merges it
// with --no-ff and gates the merged tree before committing the merge, and
// reads the report for the merge commit. The merged tree is the branch tip's,
// so its gate is answered from the tip's pass and runs nothing; the report
// counts what ran and what was reused; the repository holds nothing the gates
// wrote.
func TestAnImplementerGatesABranchThroughItsMergeAndReadsTheReport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the gate's test commands are shell scripts")
	}
	g := newGateDir(t)
	g.setCommands(t, g.script(t, "linter", ""), g.script(t, "all_tests",
		`printf 'ok  \tpkg/slow\t0.200s\nok  \tpkg/fast\t0.100s\n'`))
	gitInit(t, g.root)
	base := git(t, g.root, "rev-parse", "main")

	baseline := g.gateOf(t, "05", "full").Result.Gate
	if baseline.Verdict != "pass" {
		t.Fatalf("the baseline: %q", baseline.Verdict)
	}
	git(t, g.root, "switch", "-q", "-c", "feature")
	writeFile(t, filepath.Join(g.root, "feature.txt"), "feature")
	tip := g.commit(t, "the feature")
	g.gateOf(t, "05", "task")
	g.gateOf(t, "05", "full")
	if n := g.allTestsRuns(t); n != 3 {
		t.Fatalf("all_tests ran %d times before the merge; want 3", n)
	}

	git(t, g.root, "switch", "-q", "main")
	git(t, g.root, "merge", "-q", "--no-ff", "--no-commit", "feature")
	merged := g.gateOf(t, "05", "full").Result.Gate
	if merged.Verdict != "pass" || merged.Reused == nil || merged.Reused.Commit != tip {
		t.Fatalf("the merged tree's gate %+v; want a pass reused from %s", merged, tip)
	}
	if n := g.allTestsRuns(t); n != 3 {
		t.Errorf("all_tests ran for the merged tree (%d runs)", n)
	}

	env, _ := g.report(t, "05", "--since", base)
	r := env.Result.GateReport
	if r.Full.Runs != 3 || r.Full.Reused != 1 || r.Task.Runs != 1 || len(r.Slowest) != 2 ||
		r.BaselineFullSeconds == nil || *r.BaselineFullSeconds != baseline.Seconds {
		t.Errorf("report %+v; want 3 full runs with one reused, one task run, two slowest units and the baseline's %v seconds", r, baseline.Seconds)
	}
	if status := git(t, g.root, "status", "--porcelain"); status != "A  feature.txt" {
		t.Errorf("status %q; want the merge's own change alone", status)
	}
}

// A conformance pass runs the gate in a clean environment on a branch whose
// tests pass only with this machine's git identity: the clean gate is not
// answered by the normal pass, fails, and carries the last 40 lines of the
// failure; it runs again when called again, and its HOME is gone.
func TestAConformancePassFindsATestThatNeedsThisMachinesConfiguration(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the gate's test commands are shell scripts")
	}
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".gitconfig"), "[user]\n\tname = Gate Probe\n")
	t.Setenv("HOME", home)
	homeGitConfig(t)
	g := newGateDir(t)
	seen := filepath.Join(g.bin, "home")
	g.setCommands(t, g.script(t, "linter", ""), g.script(t, "all_tests", `echo "$HOME" > '`+seen+`'
if [ -n "$(git config --global user.name)" ]; then exit 0; fi
`+numbered(60)+`; exit 1`))
	gitInit(t, g.root)

	if v := g.gateOf(t, "05", "full").Result.Gate.Verdict; v != "pass" {
		t.Fatalf("the gate on this machine: %q", v)
	}
	clean := g.gateOf(t, "05", "full", "--clean-env").Result.Gate
	if clean.Reused != nil || clean.Verdict != "fail" || !clean.CleanEnv || len(clean.Commands) != 2 || clean.Commands[1].Tail == nil {
		t.Fatalf("the clean gate %+v; want a failure that ran, with a tail", clean)
	}
	var want []string
	for i := 21; i <= 60; i++ {
		want = append(want, "line "+strconv.Itoa(i))
	}
	if got := strings.Split(*clean.Commands[1].Tail, "\n"); !slices.Equal(got, want) {
		t.Errorf("tail %q; want lines 21 to 60", got)
	}
	again := g.gateOf(t, "05", "full", "--clean-env").Result.Gate
	if again.Reused != nil || g.allTestsRuns(t) != 3 {
		t.Errorf("the second clean gate: reused %+v, all_tests ran %d times; want it run again", again.Reused, g.allTestsRuns(t))
	}
	b, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	if h := strings.TrimSpace(string(b)); h == home || exists(h) {
		t.Errorf("the clean HOME %q is still there, or was the test's", h)
	}
}

// An implementer gates a task on the tests its change can affect, from the
// commit it started from, and learns from the full gate and the report that
// the suite is over the steering's budget.
func TestAnImplementerGatesATaskOnItsAffectedTestsAndFindsTheSuiteOverBudget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the gate's test commands are shell scripts")
	}
	g := newGateDir(t)
	g.setCommands(t, g.script(t, "linter", ""), g.script(t, "all_tests", "sleep 1.2"))
	g.setAffected(t, "BASE={base}")
	g.writeSteering(t, "gate_budget_seconds: 1\n")
	gitInit(t, g.root)
	base := git(t, g.root, "rev-parse", "HEAD")
	writeFile(t, filepath.Join(g.root, "change.txt"), "the task's change")
	g.commit(t, "the task")

	task := g.gateOf(t, "05", "task", "--base", base).Result.Gate
	if got := commandNames(task.Commands); !slices.Equal(got, []string{"linter", "affected_tests"}) || task.Verdict != "pass" {
		t.Fatalf("the task gate ran %v, %s; want linter, then affected_tests, passing", got, task.Verdict)
	}
	if g.affectedArgs(t) != "BASE="+base || g.allTestsRuns(t) != 0 {
		t.Errorf("the affected tests got %q and all_tests ran %d times; want BASE=%s and none", g.affectedArgs(t), g.allTestsRuns(t), base)
	}

	full := g.gateOf(t, "05", "full").Result.Gate
	if full.Budget == nil || !full.Budget.Exceeded || full.Budget.Seconds != 1 {
		t.Fatalf("the full gate's budget %+v; want 1 s, exceeded", full.Budget)
	}
	env, _ := g.report(t, "05", "--since", base)
	if c := env.Result.GateReport.TestCost; c == nil || !c.Finding || !c.Exceeded {
		t.Errorf("test_cost %+v; want a finding, the budget exceeded", c)
	}
	if n := g.allTestsRuns(t); n != 1 {
		t.Errorf("all_tests ran %d times; want once, in the full gate", n)
	}
	if status := git(t, g.root, "status", "--porcelain"); status != "" {
		t.Errorf("the gates wrote into the repository: %q", status)
	}
}

// A spec author writes a handoff the wrong way, is told so, moves it to the
// package that offers the hook, makes the receiver take it, and the
// receiver's coder sees with the built specr what to wire.
func TestASpecAuthorDeclaresAHandoffAndTheReceiversCoderSeesWhatToWire(t *testing.T) {
	t.Parallel()
	bin := specr(t)
	root, dirs := handoffRoot(t)
	setHandoffs(t, dirs["02"], [4]string{"H-1", "the after-landing hooks", "01", "REQ-1.1"})
	if v := validation(t, root, dirs["02"]); v.Valid || !slices.Equal(checks(v.Errors), []string{"cross_spec_handoff_direction"}) {
		t.Fatalf("02 with a handoff to 01: valid %v, errors %+v; want one cross_spec_handoff_direction", v.Valid, v.Errors)
	}

	setHandoffs(t, dirs["02"])
	setHandoffs(t, dirs["01"], [4]string{"H-1", "the after-landing hooks", "02", "REQ-1.1"})
	if v := validation(t, root, dirs["01"]); !v.Valid {
		t.Fatalf("01 after the move: %+v", v.Errors)
	}
	v := validation(t, root, dirs["02"])
	if !v.Valid || len(itemsOf(v.Warnings, "handoff_not_taken")) != 1 {
		t.Fatalf("02 after the move: valid %v, warnings %+v; want valid with one handoff_not_taken", v.Valid, v.Warnings)
	}

	setTakes(t, dirs["02"], "01:H-1")
	if v := validation(t, root, dirs["02"], "--strict-handoffs"); !v.Valid {
		t.Fatalf("02 taking the handoff, strict: %+v", v.Errors)
	}
	md := runSpecr(t, bin, root, envelope.Next{Tool: "specr", Input: dirs["02"], Flags: []string{"--task", "1"}}).Result.Markdown
	sender, err := afspec.LoadSpec(dirs["01"])
	if err != nil {
		t.Fatal(err)
	}
	sentence := sender.Requirements.Requirements[0].Resolve(sender.Requirements.Requirements[0].Criteria[0]).RenderEARSSentence()
	for _, want := range []string{"the after-landing hooks", sentence} {
		if !strings.Contains(md, want) {
			t.Errorf("the render of 02's task 1 lacks %q", want)
		}
	}
}

// calcRepo is a git repository holding a Go module, whose package ./calc has
// an Add that returns 0 and a TestAdd that expects the sum, and a package,
// 05_calc, whose task 1 owns REQ-1.1 alone, activated through speca with its
// contract hash and with task 1 claimed. Nothing is stubbed: speca's Main runs
// the module's tests with the go toolchain.
type calcRepo struct {
	root, dir string
	contract  map[string][]byte
}

func newCalcRepo(t *testing.T) *calcRepo {
	t.Helper()
	return newCalcRepoWith(t, func(string) {})
}

// newCalcRepoWith is newCalcRepo with edit applied to the package before it
// is committed and activated.
func newCalcRepoWith(t *testing.T, edit func(dir string)) *calcRepo {
	t.Helper()
	if testing.Short() {
		t.Skip("-short: the evidence runs go test")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go tool is not on the path")
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	r := &calcRepo{root: t.TempDir()}
	writeFile(t, filepath.Join(r.root, "go.mod"), "module example.com/calc\n\ngo 1.27\n")
	mustMkdir(t, filepath.Join(r.root, "calc"))
	r.setAdd(t, "0")
	writeFile(t, filepath.Join(r.root, "calc", "calc_test.go"), `package calc

import "testing"

func TestAdd(t *testing.T) {
	if got := Add(2, 3); got != 5 {
		t.Fatalf("Add(2, 3) = %d; want 5", got)
	}
}
`)
	r.dir = addPackage(t, r.root, "05_calc", "05", "calc")
	task := func(id int, criteria ...any) map[string]any {
		m := planTask(id, "pending", nil)
		m["criteria"] = criteria
		return m
	}
	first := task(1, "REQ-1.1")
	first["touches"] = []any{"calc/calc.go", "calc/calc_test.go"}
	setTasks(t, r.dir, first, task(2, "REQ-1.2", "REQ-1.3", "REQ-2"))
	edit(r.dir)
	gitInit(t, r.root)
	for _, argv := range [][]string{{"05", "--render"}, {"05", "--status", "active"}, {"05", "--task", "1", "--state", "in_progress"}} {
		succeeds(t, r.root, argv...)
	}
	if loadSpec(t, r.dir).ContractHash == nil {
		t.Fatal("the activation recorded no contract hash")
	}
	r.contract = map[string][]byte{}
	for _, f := range []string{afspec.RequirementsFileName, afspec.TasksFileName} {
		r.contract[f] = []byte(readFile(t, filepath.Join(r.dir, f)))
	}
	return r
}

// setAdd makes Add return the expression.
func (r *calcRepo) setAdd(t *testing.T, expr string) {
	t.Helper()
	writeFile(t, filepath.Join(r.root, "calc", "calc.go"), "package calc\n\n// Add adds.\nfunc Add(a, b int) int { return "+expr+" }\n")
}

// recordEvidence maps REQ-1.1 to TestAdd and records it, while Add is wrong.
func (r *calcRepo) recordEvidence(t *testing.T) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "map.json")
	writeFile(t, file, `{"evidence": [{"covers": "REQ-1.1", "tests": ["./calc:TestAdd"]}]}`)
	succeeds(t, r.root, "05", "--task", "1", "--evidence", file)
}

// An implementer claims a task of a package that requires evidence, records
// its test failing before the code exists, writes the code, closes the task
// as speca sees the test pass, and checks the evidence again: the failing
// and the passing runs are on two trees, and the contract is untouched.
func TestAnImplementerClosesATaskOnItsEvidenceAndChecksItAgain(t *testing.T) {
	r := newCalcRepo(t)
	r.recordEvidence(t)
	recorded := loadSpec(t, r.dir).TaskEvidence(1)
	if len(recorded) != 1 || recorded[0].Tests[0].Failed == nil {
		t.Fatalf("evidence %+v; want TestAdd's failing run", recorded)
	}

	r.setAdd(t, "a + b")
	succeeds(t, r.root, "05", "--task", "1", "--state", "done")
	ev := loadSpec(t, r.dir).TaskEvidence(1)
	if onDisk(t, r.dir)[1] != "done" || len(ev) != 1 || ev[0].Covers != "REQ-1.1" || ev[0].Tests[0].Test != "./calc:TestAdd" {
		t.Fatalf("task 1 is %s with evidence %+v; want done, REQ-1.1 covered by ./calc:TestAdd", onDisk(t, r.dir)[1], ev)
	}
	test := ev[0].Tests[0]
	if test.Failed == nil || test.Passed == nil || test.Failed.Tree == nil || test.Passed.Tree == nil || *test.Failed.Tree == *test.Passed.Tree {
		t.Errorf("TestAdd recorded as %+v; want a failed and a passed run on two trees", test)
	}

	_, report := succeeds(t, r.root, "05")
	if got := report.Tasks[0].Evidence; len(got) != 1 || got[0].Tests[0].Passed == nil || got[0].Tests[0].Passed.Tree != *test.Passed.Tree {
		t.Errorf("the report holds %+v; want the evidence on disk", got)
	}
	_, verified := succeeds(t, r.root, "05", "--verify-evidence")
	if c := verified.EvidenceCheck; c == nil || c.Verdict != "pass" || len(c.Tasks) != 1 || c.Tasks[0].Evidence[0].Tests[0].Status != "pass" {
		t.Errorf("evidence_check %+v; want pass, TestAdd pass", c)
	}
	for f, want := range r.contract {
		if got := readFile(t, filepath.Join(r.dir, f)); got != string(want) {
			t.Errorf("%s changed after activation", f)
		}
	}
}

// commit commits every change of the calc repository.
func (r *calcRepo) commit(t *testing.T, message string) {
	t.Helper()
	git(t, r.root, "add", "-A")
	git(t, r.root, "commit", "-q", "-m", message)
}

// An implementer whose criterion needs a cluster records its test failing
// there and closes the task without it; an operator on the cluster records
// its pass, which the report counts; once a file the task touches changes,
// the record is stale, which fails the evidence check only when asked to.
func TestAnOperatorRecordsAClusterTestThatGoesStaleWhenTheCodeChanges(t *testing.T) {
	r := newCalcRepoWith(t, func(dir string) { setEnvironments(t, dir, map[string]string{"REQ-1.1": "cluster"}) })
	writeFile(t, filepath.Join(r.root, "calc", "cluster_test.go"), `package calc

import (
	"os"
	"testing"
)

func TestAddOnTheCluster(t *testing.T) {
	if os.Getenv("CLUSTER") != "1" {
		t.Skip("needs the cluster")
	}
	if got := Add(2, 3); got != 5 {
		t.Fatalf("Add(2, 3) = %d; want 5", got)
	}
}
`)
	file := filepath.Join(t.TempDir(), "map.json")
	writeFile(t, file, `{"evidence": [{"covers": "REQ-1.1", "tests": ["./calc:TestAddOnTheCluster"]}]}`)
	t.Setenv("CLUSTER", "1")
	succeeds(t, r.root, "05", "--task", "1", "--evidence", file)

	r.setAdd(t, "a + b")
	t.Setenv("CLUSTER", "")
	succeeds(t, r.root, "05", "--task", "1", "--state", "done")
	test := loadSpec(t, r.dir).TaskEvidence(1)[0].Tests[0]
	if onDisk(t, r.dir)[1] != "done" || test.Failed == nil || test.Passed != nil {
		t.Fatalf("task 1 is %s with %+v; want done, the cluster test with a failing run and no passing run", onDisk(t, r.dir)[1], test)
	}
	r.commit(t, "Add adds")

	t.Setenv("CLUSTER", "1")
	_, recorded := succeeds(t, r.root, "05", "--verify-evidence", "--environment", "cluster")
	head := git(t, r.root, "rev-parse", "HEAD")
	run := loadSpec(t, r.dir).TaskEvidence(1)[0].Tests[0].EnvironmentRun
	if recorded.EvidenceCheck.Verdict != "pass" || run == nil || run.Environment != "cluster" || run.Status != afspec.EnvironmentRunStatusPass ||
		run.Commit != head || run.Dirty {
		t.Fatalf("the cluster run answers %+v and records %+v; want pass, {cluster, pass, %s, clean}", recorded.EvidenceCheck, run, head)
	}
	_, report := succeeds(t, r.root, "05")
	if want := []envelope.EnvironmentCriteria{{Name: "cluster", Criteria: 1, Current: 1}}; !reflect.DeepEqual(report.Environments, want) {
		t.Errorf("the report's environments %+v; want %+v", report.Environments, want)
	}

	t.Setenv("CLUSTER", "")
	appendFile(t, filepath.Join(r.root, "calc", "calc.go"), "\n// Sub is next.\n")
	r.commit(t, "a touched file changes")
	_, verified := succeeds(t, r.root, "05", "--verify-evidence")
	listed := checkedTestOf(verified.EvidenceCheck, "./calc:TestAddOnTheCluster")
	if verified.EvidenceCheck.Verdict != "pass" || listed.Status != "environment" || listed.Record != "stale" {
		t.Errorf("--verify-evidence answers %+v with the test %+v; want pass, the test environment and stale", verified.EvidenceCheck, listed)
	}
	_, strict := succeeds(t, r.root, "05", "--verify-evidence", "--strict-environments")
	if strict.EvidenceCheck.Verdict != "fail" || !strings.Contains(strict.EvidenceCheck.Reason, "cluster (1 stale, 0 missing)") {
		t.Errorf("--strict-environments answers %+v; want fail naming cluster's stale record", strict.EvidenceCheck)
	}
}

// An implementer records a new test failing before committing it, commits
// the test, the code and the patch the evidence wrote, and closes the task;
// the failing run, rebuilt from its commit and its patch, fails again, and
// making it again changes nothing in the repository.
func TestAnImplementerMakesAFailingRunAgainAfterTheTaskIsClosed(t *testing.T) {
	r := newCalcRepo(t)
	writeFile(t, filepath.Join(r.root, "calc", "x_test.go"), `package calc

import "testing"

func TestAddSmall(t *testing.T) {
	if got := Add(1, 1); got != 2 {
		t.Fatalf("Add(1, 1) = %d; want 2", got)
	}
}
`)
	file := filepath.Join(t.TempDir(), "map.json")
	writeFile(t, file, `{"evidence": [{"covers": "REQ-1.1", "tests": ["./calc:TestAddSmall"]}]}`)
	succeeds(t, r.root, "05", "--task", "1", "--evidence", file)
	failed := *loadSpec(t, r.dir).TaskEvidence(1)[0].Tests[0].Failed
	if failed.Commit == nil || failed.Patch == nil {
		t.Fatalf("the failing run %+v; want its commit and its patch", failed)
	}

	r.setAdd(t, "a + b")
	r.commit(t, "Add adds")
	succeeds(t, r.root, "05", "--task", "1", "--state", "done")
	r.commit(t, "task 1 done")
	patch := ".specs/05_calc/red/" + *failed.Patch + ".patch"
	if got := git(t, r.root, "ls-files", ".specs/05_calc/red"); got != patch {
		t.Fatalf("the repository holds %q under red/; want %s", got, patch)
	}

	before := treeBytes(t, r.root)
	_, replayed := succeeds(t, r.root, "05", "--replay-red", "--task", "1")
	got := replayed.Replay
	if got.Verdict != "reproduced" || len(got.Runs) != 1 || !got.Runs[0].TreeMatches || got.Runs[0].Tests[0].Status != "fail" {
		t.Errorf("replay %+v; want reproduced on the recorded tree, TestAddSmall failing", got)
	}
	if !maps.Equal(before, treeBytes(t, r.root)) {
		t.Error("the replay changed the repository")
	}
}

// An implementer writes a later package one of whose criteria amends a
// criterion of an earlier one, and changes the behaviour, so that the earlier
// package's test fails: the evidence of every package still holds, that test
// amended and not run, and the earlier package names what amends it, its
// render untouched.
func TestAnImplementerAmendsAnEarlierCriterionAndEveryPackagesEvidenceHolds(t *testing.T) {
	r := newCalcRepo(t)
	r.recordEvidence(t)
	r.setAdd(t, "a + b")
	succeeds(t, r.root, "05", "--task", "1", "--state", "done")
	render := readFile(t, filepath.Join(r.dir, "spec.md"))

	later := addPackage(t, r.root, "06_plus", "06", "plus")
	task := func(id int, criteria ...any) map[string]any {
		m := planTask(id, "pending", nil)
		m["criteria"] = criteria
		return m
	}
	first := task(1, "REQ-1.1")
	first["touches"] = []any{"calc/calc.go", "calc/plus_test.go"}
	setTasks(t, later, first, task(2, "REQ-1.2", "REQ-1.3", "REQ-2"))
	editJSON(t, filepath.Join(later, afspec.TasksFileName), func(m map[string]any) {
		m["dependencies"] = []any{map[string]any{"spec": "05", "reason": "Add changes"}}
	})
	amendCriterion(t, later, "REQ-1.1", "05:REQ-1.1")
	for _, argv := range [][]string{{"06", "--render"}, {"06", "--status", "active"}, {"06", "--task", "1", "--state", "in_progress"}} {
		succeeds(t, r.root, argv...)
	}
	writeFile(t, filepath.Join(r.root, "calc", "plus_test.go"), `package calc

import "testing"

func TestAddPlusOne(t *testing.T) {
	if got := Add(2, 3); got != 6 {
		t.Fatalf("Add(2, 3) = %d; want 6", got)
	}
}
`)
	file := filepath.Join(t.TempDir(), "map.json")
	writeFile(t, file, `{"evidence": [{"covers": "REQ-1.1", "tests": ["./calc:TestAddPlusOne"]}]}`)
	succeeds(t, r.root, "06", "--task", "1", "--evidence", file)
	r.setAdd(t, "a + b + 1")
	succeeds(t, r.root, "06", "--task", "1", "--state", "done")

	env, code, _ := run(t, "--dir", r.root, "--verify-evidence", "--all")
	all := result(t, env).EvidenceCheckAll
	if code != cli.ExitOK || all == nil || all.Verdict != "pass" || len(all.Packages) != 2 {
		t.Fatalf("code %d, error %+v, evidence_check_all %+v; want pass over 05 and 06", code, env.Error, all)
	}
	old := checkedTest(all.Packages[0], "./calc:TestAdd")
	if old.Status != "amended" || !slices.Equal(old.AmendedBy, []string{"06:REQ-1.1"}) {
		t.Errorf("05's ./calc:TestAdd %+v; want amended by 06:REQ-1.1", old)
	}
	if s := statusOf(all.Packages[1], "./calc:TestAddPlusOne"); s != "pass" {
		t.Errorf("06's ./calc:TestAddPlusOne is %q; want pass", s)
	}

	_, report := succeeds(t, r.root, "05")
	if want := []envelope.AmendedCriterion{{Criterion: "REQ-1.1", By: []string{"06:REQ-1.1"}}}; !reflect.DeepEqual(report.AmendedBy, want) {
		t.Errorf("05's amended_by %+v; want %+v", report.AmendedBy, want)
	}
	if readFile(t, filepath.Join(r.dir, "spec.md")) != render {
		t.Error("05's spec.md changed")
	}
}

// An implementer names the file of a task's test, corrects that test after
// speca saw it fail, and is refused at the close until the change is
// declared: the task then closes with a warning, the record holds the file's
// two hashes and the files the task touched, the report counts the declared
// change, and the evidence still verifies.
func TestAnImplementerWhoChangesATestAfterItFailedIsHeldToSayIt(t *testing.T) {
	r := newCalcRepo(t)
	record := func(extra string) {
		t.Helper()
		file := filepath.Join(t.TempDir(), "map.json")
		writeFile(t, file, `{"evidence": [{"covers": "REQ-1.1", "tests": ["./calc:TestAdd"], "files": ["calc/calc_test.go"]`+extra+`}]}`)
		succeeds(t, r.root, "05", "--task", "1", "--evidence", file)
	}
	record("")

	r.setAdd(t, "a + b")
	test := filepath.Join(r.root, "calc", "calc_test.go")
	writeFile(t, test, readFile(t, test)+"\n// TestAdd adds two small numbers.\n")
	env, code, _ := run(t, "--dir", r.root, "05", "--task", "1", "--state", "done")
	if code != cli.ExitFailed || env.Error == nil || env.Error.Stage != "evidence" || !strings.Contains(env.Error.Message, "calc/calc_test.go") {
		t.Fatalf("code %d, error %+v; want the close refused at stage evidence, naming calc/calc_test.go", code, env.Error)
	}

	record(`, "changed_after_red": "a comment was added to the test"`)
	closed, _ := succeeds(t, r.root, "05", "--task", "1", "--state", "done")
	oneWarning(t, closed, "evidence_test_changed", "medium")
	spec := loadSpec(t, r.dir)
	ev, touched := spec.TaskEvidence(1), spec.TaskTouched(1)
	if onDisk(t, r.dir)[1] != "done" || len(ev) != 1 || len(ev[0].Files) != 1 || ev[0].ChangedAfterRed == nil {
		t.Fatalf("task 1 is %s with evidence %+v; want done, with its file and the declared change", onDisk(t, r.dir)[1], ev)
	}
	if f := ev[0].Files[0]; f.Path != "calc/calc_test.go" || f.Green == nil || f.Red == *f.Green {
		t.Errorf("the file is recorded as %+v; want its hash at the failing run and another at the close", f)
	}
	if len(touched) != 2 || touched[0].Path != "calc/calc.go" || touched[0].Sha256 == nil {
		t.Errorf("touched is %+v; want the two files the task touches, with their hashes", touched)
	}

	_, report := succeeds(t, r.root, "05")
	if sum := report.EvidenceSummary; sum == nil || sum.ChangedAfterRed != 1 || sum.Forced != 0 || sum.DoneTasks != 1 {
		t.Errorf("evidence_summary %+v; want one done task, one declared change and no forced close", sum)
	}
	_, verified := succeeds(t, r.root, "05", "--verify-evidence")
	if c := verified.EvidenceCheck; c == nil || c.Verdict != "pass" {
		t.Errorf("evidence_check %+v; want pass", c)
	}
}

// An implementer edits a criterion while a task is in progress: the close is
// refused, naming the file, with nothing written, and the report says the
// contract drifted; once the file is restored, the same close succeeds.
func TestAChangedContractStopsTheWorkUntilItIsRestored(t *testing.T) {
	r := newCalcRepo(t)
	r.recordEvidence(t)
	r.setAdd(t, "a + b")
	editCriterionAction(t, r.dir)
	progress := readFile(t, filepath.Join(r.dir, afspec.ProgressFileName))

	env, code, _ := run(t, "--dir", r.root, "05", "--task", "1", "--state", "done")
	if code != cli.ExitFailed || env.Error == nil || env.Error.Stage != "status" || !strings.Contains(env.Error.Message, "requirements.json") {
		t.Fatalf("code %d, error %+v; want a refusal at stage status naming requirements.json", code, env.Error)
	}
	if readFile(t, filepath.Join(r.dir, afspec.ProgressFileName)) != progress {
		t.Error("the refused close wrote progress.json")
	}
	if _, raw := rawRun(t, "--dir", r.root, "05"); string(raw["contract_drift"]) != "true" {
		t.Errorf("contract_drift = %s with the edit; want true", raw["contract_drift"])
	}

	writeFile(t, filepath.Join(r.dir, afspec.RequirementsFileName), string(r.contract[afspec.RequirementsFileName]))
	if _, raw := rawRun(t, "--dir", r.root, "05"); string(raw["contract_drift"]) != "false" {
		t.Errorf("contract_drift = %s after the restore; want false", raw["contract_drift"])
	}
	succeeds(t, r.root, "05", "--task", "1", "--state", "done")
	if onDisk(t, r.dir)[1] != "done" {
		t.Errorf("task 1 is %s; want done", onDisk(t, r.dir)[1])
	}
}

// An implementer opens a task, writes its change and a message, closes it,
// and follows the close's next to the next task. The gate runs the
// package's own scripts, and git makes the commit: only the two together
// prove that one call opens a task and one closes it in a commit.
func TestAnImplementerOpensATaskClosesItInACommitAndFollowsNext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the gate's test commands are shell scripts")
	}
	g := newTaskRepo(t)
	render := filepath.Join(t.TempDir(), "task-1.md")
	opened := g.begin(t, "1", "--markdown-file", render)
	if opened.Task == nil || opened.Task.StartedFrom != git(t, g.root, "rev-parse", "HEAD") {
		t.Fatalf("--begin answered %+v; want task 1 started from HEAD", opened.Task)
	}
	if !strings.Contains(readFile(t, render), "### 1.") {
		t.Fatalf("the scoped render does not hold task 1:\n%s", readFile(t, render))
	}

	writeFile(t, filepath.Join(g.root, "feature.go"), "package feature\n")
	closed, code := g.finish(t, "1", messageFile(t, "feat: the feature\n\nWhat it does.\n"))
	if code != cli.ExitOK || closed.Result == nil {
		t.Fatalf("--finish: code %d, error %+v", code, closed.Error)
	}
	head := git(t, g.root, "rev-parse", "HEAD")
	if closed.Result.Commit != head {
		t.Errorf("result.commit %q; want HEAD %q", closed.Result.Commit, head)
	}
	if v := closed.Result.Gate; v == nil || v.Verdict != envelope.GateVerdictPass || len(v.Commands) == 0 {
		t.Errorf("result.gate %+v; want a task gate that ran and passed", v)
	}
	if files := strings.Fields(git(t, g.root, "show", "--name-only", "--format=", "HEAD")); !slices.Contains(files, "feature.go") ||
		!slices.Contains(files, ".specs/05_gate/progress.json") {
		t.Errorf("the commit holds %v; want feature.go and the package's progress.json", files)
	}
	if e := committedEntry(t, g.root, g.dir, 1); e.State != afspec.TaskStateDone {
		t.Errorf("the committed progress.json says task 1 is %s; want done", e.State)
	}
	if msg := git(t, g.root, "log", "-1", "--format=%B"); !strings.HasSuffix(strings.TrimSpace(msg), "\n\nSpec: 05_gate, task 1") {
		t.Errorf("the commit message %q does not end in the trailer Spec: 05_gate, task 1", msg)
	}
	if status := git(t, g.root, "status", "--porcelain"); status != "" {
		t.Errorf("the close left the working tree with %q", status)
	}
	if len(closed.Next) != 1 || !sameCall(closed.Next[0], envelope.Next{Tool: "speca", Input: ".specs/05_gate", Flags: []string{"--task", "2", "--begin"}}) {
		t.Fatalf("after the close: next = %+v; want --begin of task 2", closed.Next)
	}

	n := closed.Next[0]
	next, code, _ := run(t, append([]string{"--dir", g.root, n.Input}, n.Flags...)...)
	if code != cli.ExitOK || next.Result == nil || next.Result.Task == nil || next.Result.Task.ID != 2 || next.Result.Task.State != "in_progress" ||
		next.Result.Task.StartedFrom != head {
		t.Fatalf("the call next named: code %d, error %+v, result %+v; want task 2 in progress from the close's commit", code, next.Error, next.Result)
	}
}

// An implementer closes a task of a package that names a mutation command:
// the close counts the mutants of the line the task changed, and the report
// shows the count afterwards.
func TestAnImplementerLearnsHowManyMutantsTheTestsKill(t *testing.T) {
	r := newCalcRepoWith(t, func(dir string) {
		root := filepath.Dir(filepath.Dir(dir))
		var lines strings.Builder
		for _, status := range []string{"killed", "survived", "killed", "survived", "killed"} {
			lines.WriteString("echo '" + `{"file":"calc/calc.go","line":4,"status":"` + status + `"}` + "'\n")
		}
		writeFile(t, filepath.Join(root, "mutate.sh"), "#!/bin/sh\n[ \"$1\" = calc/calc.go ] && [ \"$2\" = ./calc:TestAdd ] || exit 3\n"+lines.String()+"exit 1\n")
		setMutationCommand(t, dir, "sh mutate.sh {files} {tests}")
	})
	r.recordEvidence(t)
	r.setAdd(t, "a + b")
	_, closed := succeeds(t, r.root, "05", "--task", "1", "--state", "done")
	if len(closed.Mutation) != 1 || closed.Mutation[0].Task != 1 || len(closed.Mutation[0].Survivors) != 2 {
		t.Errorf("the close reports %+v; want task 1 with two survivors", closed.Mutation)
	}

	stored := loadSpec(t, r.dir).TaskMutation(1)
	if onDisk(t, r.dir)[1] != "done" || stored == nil || stored.Killed != 3 || stored.Total != 5 {
		t.Fatalf("task 1 is %s with the mutation %+v; want done, 3 of 5", onDisk(t, r.dir)[1], stored)
	}
	_, report := succeeds(t, r.root, "05")
	if got := report.Tasks[0].Mutation; got == nil || got.Killed != 3 || got.Total != 5 {
		t.Errorf("the report shows the mutation %+v; want 3 of 5", got)
	}
}
