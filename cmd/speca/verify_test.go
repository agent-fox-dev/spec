package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/gate"
)

// doneWithEvidence lays out the repository of the verify form's tests: tasks 1
// and 2 done on their evidence (T1 to T3, then T4 and T5), and the integration
// task in progress with its own (S1).
func doneWithEvidence(t *testing.T) *evidenceRepo {
	t.Helper()
	r := newEvidenceRepo(t, true)
	r.recordAll(t)
	r.answer(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
	steps := []func() (envelope.AdminEnvelope, int){
		func() (envelope.AdminEnvelope, int) { return r.move(t, "1", "done") },
		func() (envelope.AdminEnvelope, int) { return r.move(t, "2", "in_progress") },
		func() (envelope.AdminEnvelope, int) {
			r.answer(t, map[string]string{"T4": "fail", "T5": "fail"})
			return r.record(t, 2, r.file(t, entry{Covers: "REQ-2.1", Tests: []string{"T4"}}, entry{Covers: "REQ-2.2", Tests: []string{"T5"}}))
		},
		func() (envelope.AdminEnvelope, int) {
			r.answer(t, map[string]string{"T4": "pass", "T5": "pass"})
			return r.move(t, "2", "done")
		},
		func() (envelope.AdminEnvelope, int) { return r.move(t, "3", "in_progress") },
		func() (envelope.AdminEnvelope, int) {
			r.answer(t, map[string]string{"S1": "pass"})
			return r.record(t, 3, r.file(t, entry{Covers: "PATH-1", Tests: []string{"S1"}}))
		},
	}
	for i, step := range steps {
		if env, code := step(); code != cli.ExitOK {
			t.Fatalf("step %d: code %d, error %+v", i+1, code, env.Error)
		}
	}
	r.forget(t)
	return r
}

func (r *evidenceRepo) verify(t *testing.T, extra ...string) (envelope.AdminEnvelope, int) {
	t.Helper()
	env, code, _ := run(t, append([]string{"--dir", r.root, "05", "--verify-evidence"}, extra...)...)
	return env, code
}

// The verify form runs every test recorded for every done task once, on the
// tree as it is, and answers with one verdict and each test's status, writing
// nothing to the package.
func TestVerifyEvidence_RunsEveryRecordedTestOfEveryDoneTask(t *testing.T) {
	t.Parallel()
	r := doneWithEvidence(t)
	all := map[string]string{"T1": "pass", "T2": "pass", "T3": "pass", "T4": "pass", "T5": "pass", "S1": "pass"}
	r.answer(t, all)
	before := treeBytes(t, r.dir)

	env, code := r.verify(t)
	check := result(t, env).EvidenceCheck
	if code != cli.ExitOK || check == nil || check.Verdict != "pass" {
		t.Fatalf("code %d, error %+v, evidence_check %+v; want pass", code, env.Error, check)
	}
	if len(check.Tasks) != 2 || check.Tasks[0].ID != 1 || check.Tasks[1].ID != 2 {
		t.Fatalf("tasks %+v; want the two done tasks", check.Tasks)
	}
	for _, task := range check.Tasks {
		for _, e := range task.Evidence {
			for _, test := range e.Tests {
				if test.Status != "pass" {
					t.Errorf("task %d %s %s: %s; want pass", task.ID, e.Covers, test.Test, test.Status)
				}
			}
		}
	}
	if covers := check.Tasks[1].Evidence; len(covers) != 2 || covers[0].Covers != "REQ-2.1" || covers[0].Tests[0].Test != "T4" {
		t.Errorf("task 2's entries %+v; want REQ-2.1 with T4, then REQ-2.2", covers)
	}
	asked := r.askedTests(t)
	slices.Sort(asked)
	if want := []string{"T1", "T2", "T3", "T4", "T5"}; !slices.Equal(asked, want) {
		t.Errorf("the tests run %v; want each of the done tasks' once, and not S1", asked)
	}

	all["T5"] = "fail"
	r.answer(t, all)
	env, code = r.verify(t)
	check = result(t, env).EvidenceCheck
	if code != cli.ExitOK || check.Verdict != "fail" || check.Tasks[1].Evidence[1].Tests[0].Status != "fail" {
		t.Errorf("code %d, evidence_check %+v; want fail, T5 fail", code, check)
	}
	if !maps.Equal(before, treeBytes(t, r.dir)) {
		t.Error("the verify form wrote to the package")
	}
}

// When nothing can be checked, the verdict is not_run, with the reason, and
// the call is still a success.
func TestVerifyEvidence_AnswersNotRunWhenNothingCanBeChecked(t *testing.T) {
	t.Parallel()
	missing, open := "no-such-program-xyz {tests}", `run-tests "open {tests}`
	for name, tc := range map[string]struct {
		setup func(t *testing.T) (*evidenceRepo, []string)
		says  []string
	}{
		"no done task has evidence": {func(t *testing.T) (*evidenceRepo, []string) {
			return newEvidenceRepo(t, true), nil
		}, []string{"no done task"}},
		"no evidence_tests and no go.mod": {func(t *testing.T) (*evidenceRepo, []string) {
			r := doneWithEvidence(t)
			r.setCommand(t, nil)
			return r, nil
		}, []string{"evidence_tests", "go.mod"}},
		"a program not found": {func(t *testing.T) (*evidenceRepo, []string) {
			r := doneWithEvidence(t)
			r.setCommand(t, &missing)
			return r, nil
		}, []string{"no-such-program-xyz", "could not start"}},
		"a command that cannot be split": {func(t *testing.T) (*evidenceRepo, []string) {
			r := doneWithEvidence(t)
			r.setCommand(t, &open)
			return r, nil
		}, []string{"quote"}},
		"a command past --timeout": {func(t *testing.T) (*evidenceRepo, []string) {
			r := doneWithEvidence(t)
			slow := filepath.Join(r.bin, "slow")
			writeFile(t, slow, "#!/bin/sh\nsleep 60\n")
			if err := os.Chmod(slow, 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := slow + " {tests}"
			r.setCommand(t, &cmd)
			return r, []string{"--timeout", "300ms"}
		}, []string{"timed out"}},
	} {
		t.Run(name, func(t *testing.T) {
			r, extra := tc.setup(t)
			before := treeBytes(t, r.dir)
			env, code := r.verify(t, extra...)
			check := result(t, env).EvidenceCheck
			if code != cli.ExitOK || env.Error != nil || check == nil || check.Verdict != "not_run" {
				t.Fatalf("code %d, error %+v, evidence_check %+v; want not_run", code, env.Error, check)
			}
			saysAll(t, []string{name}, check.Reason, tc.says...)
			if !maps.Equal(before, treeBytes(t, r.dir)) {
				t.Error("the verify form wrote to the package")
			}
			if strings.TrimSpace(env.Summary) == "" {
				t.Error("no summary")
			}
		})
	}
}

// In a package that requires evidence, a done task that was closed with
// --force, or that has no evidence, cannot be verified: it is listed with the
// reason, the tests of the other tasks run all the same, and the verdict is
// fail. A package that requires none is answered as it always was.
func TestVerifyEvidence_ListsTheTasksItCannotVerify(t *testing.T) {
	t.Parallel()
	byHand := func(t *testing.T, r *evidenceRepo) {
		editJSON(t, filepath.Join(r.dir, afspec.ProgressFileName), func(m map[string]any) {
			m["tasks"].([]any)[1].(map[string]any)["state"] = "done"
		})
	}
	forced := func(t *testing.T, r *evidenceRepo) {
		for _, argv := range [][]string{{"in_progress"}, {"done", "--force"}} {
			if env, code := r.move(t, "2", argv[0], argv[1:]...); code != cli.ExitOK {
				t.Fatalf("moving task 2 to %v: %+v", argv, env.Error)
			}
		}
	}
	for name, tc := range map[string]struct {
		close      func(t *testing.T, r *evidenceRepo)
		required   bool
		unverified string
		verdict    string
	}{
		"a forced task":                          {forced, true, "forced", "fail"},
		"a task without evidence":                {byHand, true, "no evidence", "fail"},
		"a task without evidence, none required": {byHand, false, "", "pass"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepo(t, true)
			r.recordAll(t)
			r.answer(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
			if env, code := r.move(t, "1", "done"); code != cli.ExitOK {
				t.Fatalf("closing task 1: %+v", env.Error)
			}
			tc.close(t, r)
			if !tc.required {
				spec := loadSpec(t, r.dir)
				spec.ContractHash = nil
				asActivatedNow(spec)
				if err := spec.Save(r.dir); err != nil {
					t.Fatal(err)
				}
			}
			r.forget(t)
			env, raw, code, _ := runRaw(t, "--dir", r.root, "05", "--verify-evidence")
			check := result(t, env).EvidenceCheck
			if code != cli.ExitOK || check == nil || check.Verdict != tc.verdict {
				t.Fatalf("code %d, error %+v, evidence_check %+v; want %s", code, env.Error, check, tc.verdict)
			}
			if len(check.Tasks) == 0 || check.Tasks[0].ID != 1 || check.Tasks[0].Evidence[0].Tests[0].Status != "pass" {
				t.Fatalf("tasks %+v; want task 1 first, with its tests' statuses", check.Tasks)
			}
			if asked := r.askedTests(t); len(asked) != 3 {
				t.Errorf("the tests run %v; want the three of task 1", asked)
			}
			if tc.unverified == "" {
				if len(check.Tasks) != 1 || strings.Contains(string(raw["evidence_check"]), "unverified") {
					t.Errorf("evidence_check %s; want task 1 alone and no unverified task", raw["evidence_check"])
				}
				return
			}
			var tasks struct {
				Tasks []struct {
					ID         int               `json:"id"`
					Unverified string            `json:"unverified"`
					Evidence   []json.RawMessage `json:"evidence"`
				} `json:"tasks"`
			}
			if err := json.Unmarshal(raw["evidence_check"], &tasks); err != nil {
				t.Fatal(err)
			}
			if len(tasks.Tasks) != 2 || tasks.Tasks[1].ID != 2 || tasks.Tasks[1].Unverified != tc.unverified || len(tasks.Tasks[1].Evidence) != 0 || tasks.Tasks[0].Unverified != "" {
				t.Errorf("evidence_check %s; want task 2 unverified as %q, with no tests", raw["evidence_check"], tc.unverified)
			}
		})
	}

	// With no done task that has evidence, and none required, nothing is
	// checked.
	root := newRepo(t)
	activePackage(t, root, "03_a", "03", "a", planTask(1, "done", nil), integrationTask("pending"))
	_, r := succeeds(t, root, "03_a", "--verify-evidence")
	if r.EvidenceCheck == nil || r.EvidenceCheck.Verdict != "not_run" || len(r.EvidenceCheck.Tasks) != 0 {
		t.Errorf("evidence_check %+v; want not_run and no task", r.EvidenceCheck)
	}
}

// allRoot is a repository of several packages whose evidence the --all form
// checks. Each package's tests run through a stub command of the root, which
// writes the arguments of each call it gets on a line of its own file and
// answers each test with the statuses answer gave it, in turn, the last one
// repeating.
type allRoot struct{ root, bin string }

func newAllRoot(t *testing.T) *allRoot {
	t.Helper()
	return &allRoot{root: t.TempDir(), bin: t.TempDir()}
}

// command writes the stub called name and returns the evidence command that
// runs it.
func (a *allRoot) command(t *testing.T, name string) string {
	t.Helper()
	base := filepath.Join(a.bin, name)
	for _, f := range []string{".calls", ".asked", ".answers"} {
		if _, err := os.Stat(base + f); errors.Is(err, os.ErrNotExist) {
			writeFile(t, base+f, "")
		}
	}
	body := `#!/bin/sh
echo "$*" >> '` + base + `.calls'
for a in "$@"; do
  n=$(grep -cxF -- "$a" '` + base + `.asked')
  echo "$a" >> '` + base + `.asked'
  s=$(awk -v t="$a" -v n="$n" '$1 == t { i = n + 2; if (i > NF) i = NF; print $i }' '` + base + `.answers')
  if [ -n "$s" ]; then printf '{"test":"%s","status":"%s"}\n' "$a" "$s"; fi
done
`
	if err := os.WriteFile(base, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return base + " {tests}"
}

// answer sets the statuses the stub called name gives each test, in turn.
func (a *allRoot) answer(t *testing.T, name string, statuses map[string][]string) {
	t.Helper()
	var b strings.Builder
	for _, test := range slices.Sorted(maps.Keys(statuses)) {
		b.WriteString(test + " " + strings.Join(statuses[test], " ") + "\n")
	}
	writeFile(t, filepath.Join(a.bin, name+".answers"), b.String())
}

// calls are the calls the stub called name got, each as its arguments.
func (a *allRoot) calls(t *testing.T, name string) [][]string {
	t.Helper()
	var out [][]string
	for line := range strings.Lines(readFile(t, filepath.Join(a.bin, name+".calls"))) {
		out = append(out, strings.Fields(line))
	}
	return out
}

// pkg adds the package dirName (under archive/ when it starts so), active
// with its contract hash and its tests run by command ("" for none), whose
// task 1 is done on the evidence given.
func (a *allRoot) pkg(t *testing.T, dirName, command string, evidence ...entry) string {
	t.Helper()
	id, name, _ := strings.Cut(filepath.Base(dirName), "_")
	dir := addPackage(t, a.root, dirName, id, name)
	task := func(id int, criteria string) map[string]any {
		m := planTask(id, "pending", nil)
		m["criteria"] = []any{criteria}
		return m
	}
	setTasks(t, dir, task(1, "REQ-1"), task(2, "REQ-2"), integrationTask("pending"))
	if command != "" {
		setEvidenceCommand(t, dir, command)
	}
	activateWithContract(t, dir)
	if len(evidence) > 0 {
		doneOn(t, dir, 1, evidence...)
	}
	return dir
}

// doneOn records the task done on the evidence given, as a close would.
func doneOn(t *testing.T, dir string, id int, evidence ...entry) {
	t.Helper()
	run := map[string]any{"at": "2026-12-01T10:00:00Z"}
	var entries []any
	for _, e := range evidence {
		var tests []any
		for _, test := range e.Tests {
			tests = append(tests, map[string]any{"test": test, "failed": run, "passed": run})
		}
		entries = append(entries, map[string]any{"covers": e.Covers, "tests": tests})
	}
	editJSON(t, filepath.Join(dir, afspec.ProgressFileName), func(m map[string]any) {
		for _, task := range m["tasks"].([]any) {
			if task := task.(map[string]any); int(task["id"].(float64)) == id {
				task["state"], task["evidence"] = "done", entries
			}
		}
	})
}

// setFrontmatterStatus moves an active package to status by the text of its
// frontmatter.
func setFrontmatterStatus(t *testing.T, dir, status string) {
	t.Helper()
	editFile(t, filepath.Join(dir, "prd.md"), `status: "active"`, `status: "`+status+`"`)
}

func (a *allRoot) verifyAll(t *testing.T, extra ...string) (*envelope.EvidenceCheckAll, int) {
	t.Helper()
	env, code, _ := run(t, append([]string{"--dir", a.root, "--verify-evidence", "--all"}, extra...)...)
	if env.Error != nil {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	check := result(t, env).EvidenceCheckAll
	if check == nil {
		t.Fatalf("no evidence_check_all in %+v", result(t, env))
	}
	return check, code
}

// statusOf is the status the package's entry gives test, "" when none does.
func statusOf(p envelope.EvidenceCheckPackage, test string) string {
	return checkedTest(p, test).Status
}

// The --all form checks the evidence of every package that requires it, the
// archived ones included, in the order of the list, and answers one verdict;
// it writes nothing, and a root with no package that requires evidence has
// nothing to answer for.
func TestVerifyEvidence_AllChecksEveryPackageThatRequiresEvidence(t *testing.T) {
	t.Parallel()
	a := newAllRoot(t)
	cmd := a.command(t, "run")
	a.pkg(t, "05_a", cmd, entry{Covers: "REQ-1.1", Tests: []string{"./a:TestA"}})
	b := a.pkg(t, "archive/03_b", cmd, entry{Covers: "REQ-1.1", Tests: []string{"./b:TestB"}})
	setFrontmatterStatus(t, b, "archived")
	activePackage(t, a.root, "07_c", "07", "c", planTask(1, "done", nil), integrationTask("pending"))
	a.answer(t, "run", map[string][]string{"./a:TestA": {"pass"}, "./b:TestB": {"fail"}})
	before := treeBytes(t, a.root)

	check, code := a.verifyAll(t)
	if code != cli.ExitOK {
		t.Fatalf("code %d; want 0", code)
	}
	var ids []string
	for _, p := range check.Packages {
		ids = append(ids, p.SpecID)
	}
	if !slices.Equal(ids, []string{"05", "03"}) {
		t.Fatalf("packages %v; want 05, then the archived 03, and not 07", ids)
	}
	pa, pb := check.Packages[0], check.Packages[1]
	if pa.SpecDir != ".specs/05_a" || pa.Verdict != "pass" || pb.SpecDir != ".specs/archive/03_b" || pb.Verdict != "fail" ||
		statusOf(pb, "./b:TestB") != "fail" || pb.Counts.Fail != 1 || pa.Counts.Pass != 1 {
		t.Errorf("packages %+v; want 05 pass and 03 fail with ./b:TestB fail", check.Packages)
	}
	if check.Verdict != "fail" || check.Flaky == nil {
		t.Errorf("verdict %q, flaky %v; want fail and a list", check.Verdict, check.Flaky)
	}
	if !maps.Equal(before, treeBytes(t, a.root)) {
		t.Error("the --all form wrote to the repository")
	}

	none := newAllRoot(t)
	activePackage(t, none.root, "07_c", "07", "c", planTask(1, "done", nil), integrationTask("pending"))
	check, code = none.verifyAll(t)
	if code != cli.ExitOK || check.Verdict != "not_run" || check.Reason != "no package requires evidence" ||
		check.Packages == nil || len(check.Packages) != 0 {
		t.Errorf("code %d, %+v; want not_run, no package requires evidence, packages []", code, check)
	}
}

// The overall verdict is fail when a package fails, else not_run when one
// was not run, else pass; a package with nothing to check, or superseded,
// does not count, and nothing that counts is not_run.
func TestOverallVerdict_FailsBeforeNotRunAndLeavesOutWhatDoesNotCount(t *testing.T) {
	t.Parallel()
	all := []string{"pass", "fail", "not_run", "nothing_to_check", "superseded"}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		list := make([]string, rng.IntN(13))
		for i := range list {
			list[i] = all[rng.IntN(len(all))]
		}
		var counted []string
		for _, v := range list {
			if v != "nothing_to_check" && v != "superseded" {
				counted = append(counted, v)
			}
		}
		want := "pass"
		switch {
		case slices.Contains(counted, "fail"):
			want = "fail"
		case slices.Contains(counted, "not_run"):
			want = "not_run"
		}
		if got := overallVerdict(list); got != want {
			t.Fatalf("overallVerdict(%v) = %q; want %q", list, got, want)
		}
		shuffled := slices.Clone(list)
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		if got := overallVerdict(shuffled); got != want {
			t.Fatalf("overallVerdict(%v) = %q, and %q in another order", shuffled, got, want)
		}
	}
}

// A test recorded by several packages that one command runs is run once, in
// one call of that command, and its status counts for each of them; another
// command is another call.
func TestVerifyEvidence_AllRunsATestOnceForEveryRunnerThatRunsIt(t *testing.T) {
	t.Parallel()
	a := newAllRoot(t)
	one, two := a.command(t, "one"), a.command(t, "two")
	shared := entry{Covers: "REQ-1.1", Tests: []string{"./a:TestShared"}}
	a.pkg(t, "05_a", one, shared, entry{Covers: "REQ-1.2", Tests: []string{"./a:TestShared", "./a:TestA"}})
	a.pkg(t, "06_b", one, shared)
	a.pkg(t, "07_d", two, shared)
	a.answer(t, "one", map[string][]string{"./a:TestShared": {"fail"}, "./a:TestA": {"pass"}})
	a.answer(t, "two", map[string][]string{"./a:TestShared": {"pass"}})

	check, _ := a.verifyAll(t)
	// One call of the first command for the three packages' tests, each
	// test once, then ./a:TestShared alone again, since it failed.
	calls := a.calls(t, "one")
	if len(calls) != 2 {
		t.Fatalf("the first command's calls %v; want two", calls)
	}
	if n := slices.Index(calls[0], "./a:TestShared"); n < 0 || slices.Index(calls[0][n+1:], "./a:TestShared") >= 0 || !slices.Contains(calls[0], "./a:TestA") {
		t.Errorf("the first command's first call %v; want ./a:TestShared once and ./a:TestA", calls[0])
	}
	if slices.Contains(calls[1], "./a:TestA") || !slices.Contains(calls[1], "./a:TestShared") {
		t.Errorf("the first command's second call %v; want ./a:TestShared alone", calls[1])
	}
	if got := a.calls(t, "two"); len(got) != 1 {
		t.Errorf("the second command's calls %v; want one", got)
	}
	pa, pb, pd := check.Packages[0], check.Packages[1], check.Packages[2]
	if statusOf(pa, "./a:TestShared") != "fail" || statusOf(pb, "./a:TestShared") != "fail" || statusOf(pd, "./a:TestShared") != "pass" {
		t.Errorf("packages %+v; want ./a:TestShared fail for 05 and 06, pass for 07", check.Packages)
	}
	if pa.Counts.Fail != 2 || pb.Counts.Fail != 1 || pd.Counts.Pass != 1 {
		t.Errorf("counts %+v, %+v, %+v; want each entry's test counted", pa.Counts, pb.Counts, pd.Counts)
	}
}

// A superseded package, or one with nothing done on evidence, is listed and
// run nothing, and does not count in the overall verdict.
func TestVerifyEvidence_AllListsWhatItDoesNotRun(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		set     func(t *testing.T, dir string)
		verdict string
	}{
		"superseded":         {func(t *testing.T, dir string) { setFrontmatterStatus(t, dir, "superseded") }, "superseded"},
		"every task pending": {func(t *testing.T, dir string) { setTaskState(t, dir, 1, "pending") }, "nothing_to_check"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAllRoot(t)
			cmd := a.command(t, "run")
			tc.set(t, a.pkg(t, "05_a", cmd, entry{Covers: "REQ-1.1", Tests: []string{"./a:TestA"}}))
			a.pkg(t, "06_b", cmd, entry{Covers: "REQ-1.1", Tests: []string{"./b:TestB"}})
			a.answer(t, "run", map[string][]string{"./a:TestA": {"fail"}, "./b:TestB": {"pass"}})

			check, _ := a.verifyAll(t)
			pa := check.Packages[0]
			if pa.Verdict != tc.verdict || pa.Tasks == nil || len(pa.Tasks) != 0 || pa.Counts != (envelope.EvidenceCounts{}) {
				t.Errorf("05's entry %+v; want %s, tasks [] and counts zero", pa, tc.verdict)
			}
			for _, call := range a.calls(t, "run") {
				if slices.Contains(call, "./a:TestA") {
					t.Errorf("the stub was given 05's test: %v", call)
				}
			}
			if check.Verdict != "pass" {
				t.Errorf("verdict %q; want pass", check.Verdict)
			}

			// Alone, it leaves nothing that can have decayed: the call
			// passes, not to stop a landing before any work is done.
			if err := os.RemoveAll(filepath.Join(a.root, ".specs", "06_b")); err != nil {
				t.Fatal(err)
			}
			if check, _ := a.verifyAll(t); check.Verdict != "pass" || len(check.Packages) != 1 || check.Packages[0].Verdict != tc.verdict {
				t.Errorf("the call over 05 alone %+v; want pass, 05 %s", check, tc.verdict)
			}
		})
	}
}

// A package that cannot be read, has no runner, or whose runner cannot start
// or runs past --timeout is not_run, with the reason; the other packages are
// checked all the same, and the call answers not_run unless one fails.
func TestVerifyEvidence_AllGoesOnPastAPackageItCannotCheck(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fault func(t *testing.T, a *allRoot) string
		extra []string
		says  []string
	}{
		"requirements.json that is not JSON": {func(t *testing.T, a *allRoot) string {
			dir := a.pkg(t, "05_a", a.command(t, "a"), entry{Covers: "REQ-1.1", Tests: []string{"./a:TestA"}})
			writeFile(t, filepath.Join(dir, afspec.RequirementsFileName), "{")
			return dir
		}, nil, []string{"could not be read", afspec.RequirementsFileName}},
		"no evidence_tests and no go.mod": {func(t *testing.T, a *allRoot) string {
			return a.pkg(t, "05_a", "", entry{Covers: "REQ-1.1", Tests: []string{"./a:TestA"}})
		}, nil, []string{"evidence_tests", "go.mod"}},
		"a program that does not exist": {func(t *testing.T, a *allRoot) string {
			return a.pkg(t, "05_a", "no-such-program-xyz {tests}", entry{Covers: "REQ-1.1", Tests: []string{"./a:TestA"}})
		}, nil, []string{"no-such-program-xyz", "could not start"}},
		"a command past --timeout": {func(t *testing.T, a *allRoot) string {
			slow := filepath.Join(a.bin, "slow")
			writeFile(t, slow, "#!/bin/sh\nsleep 60\n")
			if err := os.Chmod(slow, 0o755); err != nil {
				t.Fatal(err)
			}
			return a.pkg(t, "05_a", slow+" {tests}", entry{Covers: "REQ-1.1", Tests: []string{"./a:TestA"}})
		}, []string{"--timeout", "1s"}, []string{"timed out"}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, bFails := range []bool{false, true} {
				a := newAllRoot(t)
				tc.fault(t, a)
				a.pkg(t, "06_b", a.command(t, "b"), entry{Covers: "REQ-1.1", Tests: []string{"./b:TestB"}})
				status, want := "pass", "not_run"
				if bFails {
					status, want = "fail", "fail"
				}
				a.answer(t, "b", map[string][]string{"./b:TestB": {status}})

				check, code := a.verifyAll(t, tc.extra...)
				if code != cli.ExitOK || len(check.Packages) != 2 {
					t.Fatalf("code %d, packages %+v; want 0 and two entries", code, check.Packages)
				}
				pa, pb := check.Packages[0], check.Packages[1]
				if pa.SpecDir != ".specs/05_a" || pa.SpecID != "05" || pa.Verdict != "not_run" {
					t.Errorf("05's entry %+v; want not_run", pa)
				}
				saysAll(t, []string{name}, pa.Reason, tc.says...)
				if pb.Verdict != status || check.Verdict != want {
					t.Errorf("06 %q, overall %q; want %s and %s", pb.Verdict, check.Verdict, status, want)
				}
			}
		})
	}
}

// checked is what either verify form answered for the one package of a
// root, with the flaky tests of the call.
type checked struct {
	verdict, reason string
	counts          envelope.EvidenceCounts
	flaky           []envelope.EvidenceFlakyTest
	pkg             envelope.EvidenceCheckPackage
}

// verifyBoth runs the one-package form on 05, or with all the --all form,
// and returns what it answered for 05, the verdict and reason of the call.
func (a *allRoot) verifyBoth(t *testing.T, all bool) checked {
	t.Helper()
	if all {
		check, _ := a.verifyAll(t)
		return checked{check.Verdict, check.Reason, check.Packages[0].Counts, check.Flaky, check.Packages[0]}
	}
	env, code, _ := run(t, "--dir", a.root, "05", "--verify-evidence")
	check := result(t, env).EvidenceCheck
	if code != cli.ExitOK || check == nil {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	return checked{check.Verdict, check.Reason, check.Counts, check.Flaky,
		envelope.EvidenceCheckPackage{Verdict: check.Verdict, Counts: check.Counts, Tasks: check.Tasks}}
}

// A recorded test that does not pass is run once more, alone: when it passes
// then, it is flaky, listed with its package and counted, and does not fail
// the package; when it does not, it keeps the status of its first run.
func TestVerifyEvidence_RunsATestThatDidNotPassAgainAlone(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		statuses []string
		status   string
		verdict  string
	}{
		"fail, then pass":     {[]string{"fail", "pass"}, "flaky", "pass"},
		"fail, then fail":     {[]string{"fail", "fail"}, "fail", "fail"},
		"error, then missing": {[]string{"error", "missing"}, "error", "fail"},
		"pass":                {[]string{"pass"}, "pass", "pass"},
	} {
		for _, all := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, all %v", name, all), func(t *testing.T) {
				a := newAllRoot(t)
				a.pkg(t, "05_a", a.command(t, "run"), entry{Covers: "REQ-1.1", Tests: []string{"./a:TestX", "./a:TestOK"}})
				a.answer(t, "run", map[string][]string{"./a:TestX": tc.statuses, "./a:TestOK": {"pass"}})

				got := a.verifyBoth(t, all)
				if s := statusOf(got.pkg, "./a:TestX"); s != tc.status || got.verdict != tc.verdict {
					t.Errorf("./a:TestX %q, verdict %q; want %s and %s", s, got.verdict, tc.status, tc.verdict)
				}
				calls := a.calls(t, "run")
				switch {
				case tc.status == "pass" && len(calls) != 1:
					t.Errorf("calls %v; want one", calls)
				case tc.status != "pass" && (len(calls) != 2 || !slices.Equal(calls[1], []string{"./a:TestX"})):
					t.Errorf("calls %v; want a second one with ./a:TestX alone", calls)
				}
				flaky := []envelope.EvidenceFlakyTest{}
				if tc.status == "flaky" {
					flaky = []envelope.EvidenceFlakyTest{{SpecDir: ".specs/05_a", Test: "./a:TestX"}}
				}
				if !slices.Equal(got.flaky, flaky) || got.counts.Flaky != len(flaky) {
					t.Errorf("flaky %v, counted %d; want %v", got.flaky, got.counts.Flaky, flaky)
				}
			})
		}
	}
}

// More than 3 flaky tests in one call make its verdict fail, with a reason
// that names each of them; 3 do not.
func TestVerifyEvidence_FailsWhenMoreThanThreeTestsAreFlaky(t *testing.T) {
	t.Parallel()
	for _, n := range []int{3, 4} {
		for _, all := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d flaky, all %v", n, all), func(t *testing.T) {
				a := newAllRoot(t)
				cmd := a.command(t, "run")
				answers := map[string][]string{}
				var tests []string
				for i := range n {
					test := fmt.Sprintf("./a:TestFlaky%d", i+1)
					tests, answers[test] = append(tests, test), []string{"fail", "pass"}
				}
				a.answer(t, "run", answers)
				if all {
					// Spread over two packages.
					a.pkg(t, "05_a", cmd, entry{Covers: "REQ-1.1", Tests: tests[:2]})
					a.pkg(t, "06_b", cmd, entry{Covers: "REQ-1.1", Tests: tests[2:]})
				} else {
					a.pkg(t, "05_a", cmd, entry{Covers: "REQ-1.1", Tests: tests})
				}

				if all && n == 3 {
					// A test two packages recorded is one test.
					a.pkg(t, "07_c", cmd, entry{Covers: "REQ-1.1", Tests: tests})
				}

				got := a.verifyBoth(t, all)
				if n == 3 {
					if got.verdict != "pass" || len(got.flaky) < 3 {
						t.Errorf("verdict %q, flaky %v; want pass with 3 flaky tests", got.verdict, got.flaky)
					}
					return
				}
				if got.verdict != "fail" {
					t.Errorf("verdict %q; want fail", got.verdict)
				}
				saysAll(t, []string{fmt.Sprint(n)}, got.reason, append([]string{"4 tests are flaky, more than 3"}, tests...)...)
			})
		}
	}
}

// amendCriterion has the package's criterion amend the entries.
func amendCriterion(t *testing.T, dir, criterion string, entries ...string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.RequirementsFileName), func(m map[string]any) {
		for _, r := range m["requirements"].([]any) {
			for _, c := range r.(map[string]any)["criteria"].([]any) {
				if c := c.(map[string]any); c["id"] == criterion {
					list := make([]any, len(entries))
					for i, e := range entries {
						list[i] = e
					}
					c["amends"], c["amends_reason"] = list, "the behaviour changed"
				}
			}
		}
	})
}

// checkedTest is the package's entry for test, the first that records it.
func checkedTest(p envelope.EvidenceCheckPackage, test string) envelope.EvidenceCheckTest {
	for _, task := range p.Tasks {
		for _, e := range task.Evidence {
			for _, x := range e.Tests {
				if x.Test == test {
					return x
				}
			}
		}
	}
	return envelope.EvidenceCheckTest{}
}

// A test that the package's evidence maps only to criteria that an active,
// sealed or archived package amends is not run and is listed amended, naming the
// amending criteria; a test also mapped to a criterion that is not amended
// runs. The amendments of a draft or a superseded package amend nothing.
func TestVerifyEvidence_ListsTheTestsOfAnAmendedCriterionAmended(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"active", "sealed", "archived", "draft", "superseded"} {
		for _, all := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, all %v", status, all), func(t *testing.T) {
				a := newAllRoot(t)
				a.pkg(t, "05_a", a.command(t, "run"), entry{Covers: "REQ-1.1", Tests: []string{"./a:TestOld", "./a:TestBoth"}},
					entry{Covers: "REQ-1.2", Tests: []string{"./a:TestBoth"}})
				a.answer(t, "run", map[string][]string{"./a:TestOld": {"fail"}, "./a:TestBoth": {"fail"}})
				later := addPackage(t, a.root, "06_b", "06", "b")
				amendCriterion(t, later, "REQ-2.1", "05:REQ-1.1")
				if status != "draft" {
					activate(t, later)
					if status != "active" {
						setFrontmatterStatus(t, later, status)
					}
					if status == "archived" || status == "superseded" {
						moved := filepath.Join(filepath.Dir(later), "archive", filepath.Base(later))
						mustMkdir(t, filepath.Dir(moved))
						if err := os.Rename(later, moved); err != nil {
							t.Fatal(err)
						}
					}
				}

				got := a.verifyBoth(t, all)
				old, both := checkedTest(got.pkg, "./a:TestOld"), checkedTest(got.pkg, "./a:TestBoth")
				if both.Status != "fail" {
					t.Errorf("./a:TestBoth %+v; want it run, fail", both)
				}
				if status == "draft" || status == "superseded" {
					if old.Status != "fail" || old.AmendedBy != nil {
						t.Errorf("./a:TestOld %+v; want it run, fail", old)
					}
					return
				}
				if old.Status != "amended" || !slices.Equal(old.AmendedBy, []string{"06:REQ-2.1"}) || got.counts.Amended != 1 {
					t.Errorf("./a:TestOld %+v, counts %+v; want amended by 06:REQ-2.1, counted", old, got.counts)
				}
				for _, call := range a.calls(t, "run") {
					if slices.Contains(call, "./a:TestOld") {
						t.Errorf("the stub was given ./a:TestOld: %v", call)
					}
				}
			})
		}
	}
}

// A test of an environment whose every criterion a later package amends is
// listed amended, like any other, and not held to its record: it fails no
// verdict under --strict-environments.
func TestVerifyEvidence_ListsAnAmendedTestOfAnEnvironmentAmended(t *testing.T) {
	t.Parallel()
	a, _ := envRepo(t, map[string]string{"REQ-1.1": "cluster"},
		entry{Covers: "REQ-1.1", Tests: []string{"./a:TestC"}}, entry{Covers: "REQ-1.2", Tests: []string{"./a:TestG"}})
	a.answer(t, "run", map[string][]string{"./a:TestG": {"pass"}})
	later := addPackage(t, a.root, "06_b", "06", "b")
	amendCriterion(t, later, "REQ-2.1", "05:REQ-1.1")
	activate(t, later)
	for _, form := range [][]string{{"05", "--verify-evidence"}, {"--verify-evidence", "--all"}} {
		env, code, _ := run(t, append([]string{"--dir", a.root, "--strict-environments"}, form...)...)
		check := result(t, env).EvidenceCheck
		var pkg envelope.EvidenceCheckPackage
		if all := result(t, env).EvidenceCheckAll; all != nil {
			check = &envelope.EvidenceCheck{Verdict: all.Verdict, Reason: all.Reason}
			pkg = all.Packages[0]
		} else if check != nil {
			pkg = envelope.EvidenceCheckPackage{Verdict: check.Verdict, Tasks: check.Tasks, Environments: check.Environments}
		}
		if code != cli.ExitOK || check == nil || check.Verdict != "pass" {
			t.Fatalf("%v: code %d, error %+v, verdict %+v; want pass", form, code, env.Error, check)
		}
		if got := checkedTest(pkg, "./a:TestC"); got.Status != "amended" || !slices.Equal(got.AmendedBy, []string{"06:REQ-2.1"}) || len(pkg.Environments) != 0 {
			t.Errorf("%v: ./a:TestC %+v, environments %+v; want amended by 06:REQ-2.1, and no record counted", form, got, pkg.Environments)
		}
	}
}

// envRepo is a git work tree holding the package 05_a, active with its
// contract hash, whose criteria's checks name the environments given and
// whose task 1 is done on the evidence given, its tests run by the stub
// called run. It returns the root and the package's directory.
func envRepo(t *testing.T, environments map[string]string, evidence ...entry) (*allRoot, string) {
	t.Helper()
	return envRepoWith(t, environments, nil, nil, evidence...)
}

// envRepoWith is envRepo with task 1 touching touches, and the files given,
// by path from the root, written before the first commit.
func envRepoWith(t *testing.T, environments map[string]string, touches []string, files map[string]string, evidence ...entry) (*allRoot, string) {
	t.Helper()
	a := newAllRoot(t)
	cmd := a.command(t, "run")
	dir := addPackage(t, a.root, "05_a", "05", "a")
	setEnvironments(t, dir, environments)
	for path, content := range files {
		full := filepath.Join(a.root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, full, content)
	}
	task := func(id int, criteria string) map[string]any {
		m := planTask(id, "pending", nil)
		m["criteria"] = []any{criteria}
		if id == 1 && touches != nil {
			m["touches"] = touches
		}
		return m
	}
	setTasks(t, dir, task(1, "REQ-1"), task(2, "REQ-2"), integrationTask("pending"))
	setEvidenceCommand(t, dir, cmd)
	activateWithContract(t, dir)
	doneOn(t, dir, 1, evidence...)
	gitInit(t, a.root)
	return a, dir
}

// setEnvironments has the check of each criterion named name the environment
// given.
func setEnvironments(t *testing.T, dir string, environments map[string]string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.RequirementsFileName), func(m map[string]any) {
		for _, r := range m["requirements"].([]any) {
			for _, c := range r.(map[string]any)["criteria"].([]any) {
				c := c.(map[string]any)
				if env, ok := environments[c["id"].(string)]; ok {
					c["check"].(map[string]any)["environment"] = env
				}
			}
		}
	})
}

// environmentRuns are the environment_run records of the package's tests,
// by test, as progress.json holds them.
func environmentRuns(t *testing.T, dir string) map[string]map[string]any {
	t.Helper()
	var p struct {
		Tasks []struct {
			Evidence []struct {
				Tests []struct {
					Test           string         `json:"test"`
					EnvironmentRun map[string]any `json:"environment_run"`
				} `json:"tests"`
			} `json:"evidence"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, afspec.ProgressFileName))), &p); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, task := range p.Tasks {
		for _, e := range task.Evidence {
			for _, test := range e.Tests {
				if test.EnvironmentRun != nil {
					out[test.Test] = test.EnvironmentRun
				}
			}
		}
	}
	return out
}

// A caller in an environment runs the recorded tests of the entries whose
// check names it, and records each one's status with the commit and whether
// the tree differed from it, writing progress.json and nothing else; a later
// call replaces the record.
func TestVerifyEvidence_RecordsTheTestsOfAnEnvironmentWhereTheyRun(t *testing.T) {
	t.Parallel()
	a, dir := envRepo(t, map[string]string{"REQ-1.1": "cluster"},
		entry{Covers: "REQ-1.1", Tests: []string{"./a:TestC1", "./a:TestC2"}}, entry{Covers: "REQ-1.2", Tests: []string{"./a:TestG"}})
	head := git(t, a.root, "rev-parse", "HEAD")
	progress := filepath.ToSlash(filepath.Join(".specs", "05_a", afspec.ProgressFileName))
	for _, tc := range []struct {
		name, status, verdict string
		dirty                 bool
		untracked             []string
	}{
		{"on the commit", "pass", "pass", false, nil},
		{"with an untracked file", "fail", "fail", true, []string{"notes.txt"}},
	} {
		if tc.dirty {
			writeFile(t, filepath.Join(a.root, "notes.txt"), "a note\n")
		}
		a.answer(t, "run", map[string][]string{"./a:TestC1": {tc.status}, "./a:TestC2": {tc.status}, "./a:TestG": {"pass"}})
		env, code, _ := run(t, "--dir", a.root, "05", "--verify-evidence", "--environment", "cluster")
		check := result(t, env).EvidenceCheck
		if code != cli.ExitOK || check == nil || check.Verdict != tc.verdict {
			t.Fatalf("%s: code %d, error %+v, evidence_check %+v; want %s", tc.name, code, env.Error, check, tc.verdict)
		}
		for _, call := range a.calls(t, "run") {
			if slices.Contains(call, "./a:TestG") {
				t.Errorf("%s: the stub was given the test of an entry the gate runs: %v", tc.name, call)
			}
		}
		runs := environmentRuns(t, dir)
		for _, test := range []string{"./a:TestC1", "./a:TestC2"} {
			r := runs[test]
			if r["environment"] != "cluster" || r["status"] != tc.status || r["commit"] != head || r["dirty"] != tc.dirty || r["at"] == "" || r["at"] == nil {
				t.Errorf("%s: %s environment_run %v; want {cluster, %s, a time, %s, %v}", tc.name, test, r, tc.status, head, tc.dirty)
			}
		}
		if _, ok := runs["./a:TestG"]; ok {
			t.Errorf("%s: the test the gate runs has an environment_run", tc.name)
		}
		changed := strings.Fields(git(t, a.root, "ls-files", "--modified", "--others", "--exclude-standard"))
		slices.Sort(changed)
		want := append([]string{progress}, tc.untracked...)
		if slices.Sort(want); !slices.Equal(changed, want) {
			t.Errorf("%s: git status lists %v; want %v", tc.name, changed, want)
		}
	}
	if calls := a.calls(t, "run"); len(calls) != 2 {
		t.Errorf("the stub's calls %v; want one for each call", calls)
	}
}

// A test the runner skips in its environment did not pass there: it is
// recorded skipped, and the verdict is fail.
func TestVerifyEvidence_RecordsATestSkippedInItsEnvironment(t *testing.T) {
	t.Parallel()
	a, dir := envRepo(t, map[string]string{"REQ-1.1": "cluster"}, entry{Covers: "REQ-1.1", Tests: []string{"./a:TestC1", "./a:TestC2"}})
	a.answer(t, "run", map[string][]string{"./a:TestC1": {"skipped"}, "./a:TestC2": {"pass"}})
	env, code, _ := run(t, "--dir", a.root, "05", "--verify-evidence", "--environment", "cluster")
	check := result(t, env).EvidenceCheck
	if code != cli.ExitOK || check == nil || check.Verdict != "fail" {
		t.Fatalf("code %d, error %+v, evidence_check %+v; want fail", code, env.Error, check)
	}
	if s := checkedTestOf(check, "./a:TestC1").Status; s != "skipped" {
		t.Errorf("./a:TestC1 is %q; want skipped", s)
	}
	runs := environmentRuns(t, dir)
	if runs["./a:TestC1"]["status"] != "skipped" || runs["./a:TestC2"]["status"] != "pass" {
		t.Errorf("records %v; want ./a:TestC1 skipped and ./a:TestC2 pass", runs)
	}
}

// An environment no entry of a done task runs in has nothing to record: the
// call answers not_run, runs nothing and writes nothing.
func TestVerifyEvidence_RecordsNothingForAnEnvironmentNoDoneTaskRunsIn(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		environment string
		edit        func(t *testing.T, dir string)
	}{
		"no check names it":    {"device", func(*testing.T, string) {}},
		"its task is not done": {"cluster", func(t *testing.T, dir string) { setTaskState(t, dir, 1, "in_progress") }},
	} {
		t.Run(name, func(t *testing.T) {
			a, dir := envRepo(t, map[string]string{"REQ-1.1": "cluster"}, entry{Covers: "REQ-1.1", Tests: []string{"./a:TestC1"}})
			tc.edit(t, dir)
			before := readFile(t, filepath.Join(dir, afspec.ProgressFileName))
			env, code, _ := run(t, "--dir", a.root, "05", "--verify-evidence", "--environment", tc.environment)
			check := result(t, env).EvidenceCheck
			if code != cli.ExitOK || check == nil || check.Verdict != "not_run" || !strings.Contains(check.Reason, tc.environment) ||
				!strings.Contains(check.Reason, "no done task") {
				t.Fatalf("code %d, error %+v, evidence_check %+v; want not_run naming %s", code, env.Error, check, tc.environment)
			}
			if readFile(t, filepath.Join(dir, afspec.ProgressFileName)) != before {
				t.Error("progress.json changed")
			}
			if calls := a.calls(t, "run"); len(calls) != 0 {
				t.Errorf("the stub was called: %v", calls)
			}
		})
	}
}

// The environment call writes, and is refused, writing nothing, for a
// package that does not require evidence or whose contract changed.
func TestVerifyEvidence_RefusesToRecordAnEnvironmentWhereNoWriteIsAllowed(t *testing.T) {
	for name, tc := range map[string]struct {
		setup func(t *testing.T, root string) string
		stage string
	}{
		"a draft": {func(t *testing.T, root string) string {
			dir := addPackage(t, root, "05_a", "05", "a")
			setEnvironments(t, dir, map[string]string{"REQ-1.1": "cluster"})
			return dir
		}, "evidence"},
		"a contract that changed": {func(t *testing.T, root string) string {
			dir := addPackage(t, root, "05_a", "05", "a")
			setEnvironments(t, dir, map[string]string{"REQ-1.1": "cluster"})
			activateWithContract(t, dir)
			doneOn(t, dir, 1, entry{Covers: "REQ-1.1", Tests: []string{"./a:TestC1"}})
			setEnvironments(t, dir, map[string]string{"REQ-1.2": "device"})
			return dir
		}, "status"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv(gate.StateEnv, t.TempDir())
			dir := tc.setup(t, root)
			before := readFile(t, filepath.Join(dir, afspec.ProgressFileName))
			env, code, _ := run(t, "--dir", root, "05", "--verify-evidence", "--environment", "cluster")
			if code != cli.ExitFailed || env.Error == nil || env.Error.Stage != tc.stage {
				t.Fatalf("code %d, error %+v; want exit 1 at stage %s", code, env.Error, tc.stage)
			}
			if readFile(t, filepath.Join(dir, afspec.ProgressFileName)) != before {
				t.Error("progress.json changed")
			}
		})
	}
}

// checkedTestOf is the entry of the one-package check for test.
func checkedTestOf(check *envelope.EvidenceCheck, test string) envelope.EvidenceCheckTest {
	return checkedTest(envelope.EvidenceCheckPackage{Tasks: check.Tasks}, test)
}

// setRecord gives the recorded test of the package an environment_run of
// cluster with the status and the commit given, or none when status is "".
func setRecord(t *testing.T, dir, test, status, commit string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, afspec.ProgressFileName), func(m map[string]any) {
		for _, task := range m["tasks"].([]any) {
			entries, _ := task.(map[string]any)["evidence"].([]any)
			for _, e := range entries {
				for _, rec := range e.(map[string]any)["tests"].([]any) {
					rec := rec.(map[string]any)
					switch {
					case rec["test"] != test:
					case status == "":
						delete(rec, "environment_run")
					default:
						rec["environment_run"] = map[string]any{"environment": "cluster", "status": status,
							"at": "2026-12-18T10:00:00Z", "commit": commit, "dirty": false}
					}
				}
			}
		}
	})
}

// The verify forms run no test whose check runs in an environment: each is
// listed with its environment and its record, current, stale or missing, its
// task names the environments not current, the check counts the records per
// environment, and the verdict is what the other tests make it; with
// --strict-environments a record not current fails it, naming the counts.
func TestVerifyEvidence_HoldsAnEnvironmentTestToItsRecord(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		records     [2]string
		want        [2]string
		unverified  []string
		counts      envelope.EnvironmentRecords
		strict      string
		strictCount string
	}{
		"both current":             {[2]string{"pass", "pass"}, [2]string{"current", "current"}, nil, envelope.EnvironmentRecords{Name: "cluster", Current: 2}, "pass", ""},
		"one current, one failing": {[2]string{"pass", "fail"}, [2]string{"current", "missing"}, []string{"cluster"}, envelope.EnvironmentRecords{Name: "cluster", Current: 1, Missing: 1}, "fail", "1 missing"},
		"none":                     {[2]string{"", ""}, [2]string{"missing", "missing"}, []string{"cluster"}, envelope.EnvironmentRecords{Name: "cluster", Missing: 2}, "fail", "2 missing"},
	} {
		t.Run(name, func(t *testing.T) {
			a, dir := envRepo(t, map[string]string{"REQ-1.1": "cluster"},
				entry{Covers: "REQ-1.1", Tests: []string{"./a:TestC1", "./a:TestC2"}}, entry{Covers: "REQ-1.2", Tests: []string{"./a:TestG"}})
			head := git(t, a.root, "rev-parse", "HEAD")
			setRecord(t, dir, "./a:TestC1", tc.records[0], head)
			setRecord(t, dir, "./a:TestC2", tc.records[1], head)
			a.answer(t, "run", map[string][]string{"./a:TestG": {"pass"}})

			for _, strict := range []bool{false, true} {
				args := []string{"--dir", a.root, "05", "--verify-evidence"}
				verdict := "pass"
				if strict {
					args, verdict = append(args, "--strict-environments"), tc.strict
				}
				env, code, _ := run(t, args...)
				check := result(t, env).EvidenceCheck
				if code != cli.ExitOK || check == nil || check.Verdict != verdict {
					t.Fatalf("strict %v: code %d, error %+v, evidence_check %+v; want %s", strict, code, env.Error, check, verdict)
				}
				if strict && tc.strictCount != "" && (!strings.Contains(check.Reason, "cluster") || !strings.Contains(check.Reason, tc.strictCount)) {
					t.Errorf("reason %q; want cluster and %q in it", check.Reason, tc.strictCount)
				}
				for i, test := range []string{"./a:TestC1", "./a:TestC2"} {
					if got := checkedTestOf(check, test); got.Status != "environment" || got.Environment != "cluster" || got.Record != tc.want[i] {
						t.Errorf("strict %v: %s listed as %+v; want status environment, cluster, %s", strict, test, got, tc.want[i])
					}
				}
				if got := check.Tasks[0].UnverifiedEnvironments; !slices.Equal(got, tc.unverified) {
					t.Errorf("unverified_environments %v; want %v", got, tc.unverified)
				}
				if want := []envelope.EnvironmentRecords{tc.counts}; !reflect.DeepEqual(check.Environments, want) {
					t.Errorf("environments %+v; want %+v", check.Environments, want)
				}
				if check.Counts.Pass != 1 {
					t.Errorf("counts %+v; want the one test the gate runs counted alone", check.Counts)
				}
			}
			for _, call := range a.calls(t, "run") {
				if slices.Contains(call, "./a:TestC1") || slices.Contains(call, "./a:TestC2") {
					t.Errorf("the stub was given a test of an environment: %v", call)
				}
			}

			// The --all form gives the package the same, and with
			// --strict-environments its verdict and the overall one.
			for _, strict := range []bool{false, true} {
				var extra []string
				verdict := "pass"
				if strict {
					extra, verdict = []string{"--strict-environments"}, tc.strict
				}
				all, _ := a.verifyAll(t, extra...)
				p := all.Packages[0]
				if all.Verdict != verdict || p.Verdict != verdict || statusOf(p, "./a:TestC1") != "environment" ||
					checkedTest(p, "./a:TestC2").Record != tc.want[1] || !reflect.DeepEqual(p.Environments, []envelope.EnvironmentRecords{tc.counts}) {
					t.Errorf("strict %v: --all answers %s with %+v; want %s and the package as the one-package form gives it", strict, all.Verdict, p, verdict)
				}
			}
		})
	}
}

// A pass recorded in an environment is stale once a file under a path the
// task touches differs from the record's commit, or the repository does not
// hold that commit; anything else leaves it current.
func TestVerifyEvidence_CallsARecordStaleWhenTheTouchedFilesChanged(t *testing.T) {
	t.Parallel()
	files := map[string]string{"internal/x/a.go": "package x\n", "cmd/y.go": "package main\n", "docs/z.md": "z\n", ".gitignore": "*.log\n"}
	for name, tc := range map[string]struct {
		change func(t *testing.T, root, dir string) string
		want   string
	}{
		"no change": {func(*testing.T, string, string) string { return "" }, "current"},
		"a touched file edited": {func(t *testing.T, root, _ string) string {
			writeFile(t, filepath.Join(root, "internal/x/a.go"), "package x // edited\n")
			return ""
		}, "stale"},
		"a touched path gains a file": {func(t *testing.T, root, _ string) string {
			writeFile(t, filepath.Join(root, "internal/x/new.go"), "package x\n")
			return ""
		}, "stale"},
		"a touched file deleted": {func(t *testing.T, root, _ string) string {
			if err := os.Remove(filepath.Join(root, "cmd/y.go")); err != nil {
				t.Fatal(err)
			}
			return ""
		}, "stale"},
		"a file outside the touches edited": {func(t *testing.T, root, _ string) string {
			writeFile(t, filepath.Join(root, "docs/z.md"), "edited\n")
			return ""
		}, "current"},
		"an ignored file under a touched path": {func(t *testing.T, root, _ string) string {
			writeFile(t, filepath.Join(root, "internal/x/run.log"), "log\n")
			return ""
		}, "current"},
		"a commit the repository does not hold": {func(*testing.T, string, string) string { return strings.Repeat("0", 40) }, "stale"},
		"the package's own progress.json edited": {func(t *testing.T, _, dir string) string {
			editJSON(t, filepath.Join(dir, afspec.ProgressFileName), func(m map[string]any) { m["updated_at"] = "2026-12-18T11:00:00Z" })
			return ""
		}, "current"},
	} {
		t.Run(name, func(t *testing.T) {
			a, dir := envRepoWith(t, map[string]string{"REQ-1.1": "cluster"}, []string{"internal/x", "cmd/y.go"}, files,
				entry{Covers: "REQ-1.1", Tests: []string{"./a:TestC1"}})
			commit := git(t, a.root, "rev-parse", "HEAD")
			if other := tc.change(t, a.root, dir); other != "" {
				commit = other
			}
			setRecord(t, dir, "./a:TestC1", "pass", commit)
			env, code, _ := run(t, "--dir", a.root, "05", "--verify-evidence")
			check := result(t, env).EvidenceCheck
			if code != cli.ExitOK || check == nil {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if got := checkedTestOf(check, "./a:TestC1").Record; got != tc.want {
				t.Errorf("the record is %q; want %s", got, tc.want)
			}
		})
	}
}
