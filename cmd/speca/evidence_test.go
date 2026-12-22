package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/gate"
)

// evidenceRepo is a repository with one package, 05_ev, that requires
// evidence: task 1 owns REQ-1 (REQ-1.1 to REQ-1.3), task 2 owns REQ-2, and
// the integration task 3 owns PATH-1. Its evidence command is a stub that
// answers for each test it is given the status the test set with answer, and
// notes every test it was asked in a file outside the repository.
type evidenceRepo struct {
	root, dir, bin string
	answers, asked string
}

// newEvidenceRepo lays the repository out, in a git work tree when inGit, with
// the tasks in the given states, and activates the package with its contract
// hash. It points XDG_STATE_HOME at a directory of its own, for the
// run's log, so its tests run serially.
func newEvidenceRepo(t *testing.T, inGit bool, states ...string) *evidenceRepo {
	t.Helper()
	return newEvidenceRepoTouching(t, inGit, nil, states...)
}

// newEvidenceRepoTouching is newEvidenceRepo with the touches of task 1.
func newEvidenceRepoTouching(t *testing.T, inGit bool, touches []string, states ...string) *evidenceRepo {
	t.Helper()
	return newEvidenceRepoWith(t, inGit, touches, func(string) {}, states...)
}

// newEvidenceRepoWith is newEvidenceRepoTouching with edit applied to the
// package before it is committed and activated.
func newEvidenceRepoWith(t *testing.T, inGit bool, touches []string, edit func(dir string), states ...string) *evidenceRepo {
	t.Helper()
	r := &evidenceRepo{root: t.TempDir(), bin: t.TempDir()}
	r.answers, r.asked = filepath.Join(r.bin, "answers"), filepath.Join(r.bin, "asked")
	writeFile(t, r.answers, "")
	r.dir = addPackage(t, r.root, "05_ev", "05", "ev")
	if len(states) == 0 {
		states = []string{"in_progress", "pending", "pending"}
	}
	task := func(id int, criteria string, deps []int) map[string]any {
		m := planTask(id, states[id-1], deps)
		m["criteria"] = []any{criteria}
		if id == 1 && touches != nil {
			m["touches"] = touches
		}
		return m
	}
	setTasks(t, r.dir, task(1, "REQ-1", nil), task(2, "REQ-2", []int{}), integrationTask(states[2]))
	setEvidenceCommand(t, r.dir, r.stub(t)+" {tests}")
	edit(r.dir)
	if inGit {
		gitInit(t, r.root)
	}
	activateWithContract(t, r.dir)
	return r
}

// stub writes the evidence command: for each test it is given it notes the
// test and prints a result line with the status answers holds for it, or none.
func (r *evidenceRepo) stub(t *testing.T) string {
	t.Helper()
	path := filepath.Join(r.bin, "run-tests")
	body := `#!/bin/sh
for a in "$@"; do
  echo "$a" >> '` + r.asked + `'
  s=$(awk -v t="$a" '$1 == t { print $2 }' '` + r.answers + `')
  if [ -n "$s" ]; then printf '{"test":"%s","status":"%s"}\n' "$a" "$s"; fi
done
`
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// answer sets the status the stub gives each test, and writes the statuses to
// a file of the repository as well: a test answers differently because the
// code changed, and that file stands for the code.
func (r *evidenceRepo) answer(t *testing.T, statuses map[string]string) {
	t.Helper()
	r.answerAlone(t, statuses)
	r.write(t, "impl/behaviour", readFile(t, r.answers))
}

// answerAlone sets the status the stub gives each test and leaves the
// repository as it is.
func (r *evidenceRepo) answerAlone(t *testing.T, statuses map[string]string) {
	t.Helper()
	var b strings.Builder
	for _, test := range slices.Sorted(maps.Keys(statuses)) {
		b.WriteString(test + " " + statuses[test] + "\n")
	}
	writeFile(t, r.answers, b.String())
}

// askedTests are the tests the stub was asked, in order, since the last
// forget.
func (r *evidenceRepo) askedTests(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(r.asked)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(b))
}

func (r *evidenceRepo) forget(t *testing.T) {
	t.Helper()
	if err := os.Remove(r.asked); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

// entry is one entry of an evidence file.
type entry struct {
	Covers          string   `json:"covers"`
	Tests           []string `json:"tests"`
	NoRed           string   `json:"no_red,omitempty"`
	Files           []string `json:"files,omitempty"`
	ChangedAfterRed string   `json:"changed_after_red,omitempty"`
}

// rawTask is the task's entry in progress.json as JSON, so that a test reads
// what was written and not what the types hold.
func (r *evidenceRepo) rawTask(t *testing.T, id int) map[string]any {
	t.Helper()
	var p struct {
		Tasks []map[string]any `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(r.dir, afspec.ProgressFileName))), &p); err != nil {
		t.Fatal(err)
	}
	for _, task := range p.Tasks {
		if n, _ := task["id"].(float64); int(n) == id {
			return task
		}
	}
	t.Fatalf("progress.json has no task %d", id)
	return nil
}

// rawEntry is the evidence entry of the task that covers the id, as JSON.
func (r *evidenceRepo) rawEntry(t *testing.T, id int, covers string) map[string]any {
	t.Helper()
	list, _ := r.rawTask(t, id)["evidence"].([]any)
	for _, e := range list {
		if m, _ := e.(map[string]any); m["covers"] == covers {
			return m
		}
	}
	t.Fatalf("task %d has no evidence entry for %s: %v", id, covers, list)
	return nil
}

// rawFiles are the files an evidence entry records, each with its members.
func rawFiles(entry map[string]any) []map[string]any {
	list, _ := entry["files"].([]any)
	out := make([]map[string]any, len(list))
	for i, f := range list {
		out[i], _ = f.(map[string]any)
	}
	return out
}

// failedAt is when the entry's first test was seen failing, "" when it was
// not.
func failedAt(entry map[string]any) string {
	tests, _ := entry["tests"].([]any)
	if len(tests) == 0 {
		return ""
	}
	failed, _ := tests[0].(map[string]any)["failed"].(map[string]any)
	at, _ := failed["at"].(string)
	return at
}

// write puts a file of the repository in place, under its top level.
func (r *evidenceRepo) write(t *testing.T, name, content string) {
	t.Helper()
	path := filepath.Join(r.root, filepath.FromSlash(name))
	mustMkdir(t, filepath.Dir(path))
	writeFile(t, path, content)
}

// sha256Of is the SHA-256 of the content, as the record holds it.
func sha256Of(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// longAgo is a time no call of a test is made at, which a test writes over a
// recorded failing run to see afterwards whether the run was kept.
const longAgo = "2000-01-01T00:00:00Z"

// ageFailingRuns rewrites the time of every failing run of the task to
// longAgo.
func (r *evidenceRepo) ageFailingRuns(t *testing.T, id int) {
	t.Helper()
	r.editFailingRuns(t, id, func(failed map[string]any) { failed["at"] = longAgo })
}

// editFailingRuns edits every failing run of the task in progress.json.
func (r *evidenceRepo) editFailingRuns(t *testing.T, id int, edit func(failed map[string]any)) {
	t.Helper()
	editJSON(t, filepath.Join(r.dir, afspec.ProgressFileName), func(m map[string]any) {
		for _, raw := range m["tasks"].([]any) {
			task := raw.(map[string]any)
			if n, _ := task["id"].(float64); int(n) != id {
				continue
			}
			list, _ := task["evidence"].([]any)
			for _, e := range list {
				for _, test := range e.(map[string]any)["tests"].([]any) {
					if failed, ok := test.(map[string]any)["failed"].(map[string]any); ok {
						edit(failed)
					}
				}
			}
		}
	})
}

// file writes an evidence file of the entries outside the repository and
// returns its path.
func (r *evidenceRepo) file(t *testing.T, entries ...entry) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"evidence": entries})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "map.json")
	writeFile(t, path, string(b))
	return path
}

// record runs speca 05 --task <task> --evidence <file> [extra] in the
// repository.
func (r *evidenceRepo) record(t *testing.T, task int, file string, extra ...string) (envelope.AdminEnvelope, int) {
	t.Helper()
	env, code, _ := run(t, append([]string{"--dir", r.root, "05", "--task", strconv.Itoa(task), "--evidence", file}, extra...)...)
	return env, code
}

// evidenceOnDisk is the evidence progress.json holds for the task.
func (r *evidenceRepo) evidenceOnDisk(t *testing.T, task int) []afspec.EvidenceEntry {
	t.Helper()
	return loadSpec(t, r.dir).TaskEvidence(task)
}

// runOf finds the recorded test of the evidence.
func testOf(entries []afspec.EvidenceEntry, covers, test string) *afspec.EvidenceTest {
	for _, e := range entries {
		if e.Covers != covers {
			continue
		}
		for i := range e.Tests {
			if e.Tests[i].Test == test {
				return &e.Tests[i]
			}
		}
	}
	return nil
}

// refusedAtEvidence checks that the call was refused at stage evidence with
// exit 1, and that the package is as it was.
func refusedAtEvidence(t *testing.T, env envelope.AdminEnvelope, code int, before map[string]string, after map[string]string) *envelope.ErrorInfo {
	t.Helper()
	if code != cli.ExitFailed || env.Error == nil || env.Error.Stage != "evidence" {
		t.Fatalf("code %d, error %+v; want exit 1 at stage evidence", code, env.Error)
	}
	if !maps.Equal(before, after) {
		t.Error("the package changed")
	}
	return env.Error
}

// A first call records, for every test, the failing run with its time and the
// tree it ran on, which leaves progress.json out, since speca writes that
// file between the two runs it compares; it writes progress.json alone; a second call keeps the
// failing run of a test still listed and drops the tests no longer listed.
func TestEvidence_RecordsTheFailingRunOfEachTest(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepoWith(t, true, nil, func(dir string) {
		writeFile(t, filepath.Join(filepath.Dir(filepath.Dir(dir)), "tracked.txt"), "tracked\n")
	})
	r.answer(t, map[string]string{"T1": "fail", "T2": "fail"})
	r.write(t, "x_test.go", "package x // fails\n")
	appendFile(t, filepath.Join(r.root, "tracked.txt"), "an edit\n")
	tree, err := gate.ReadTreeWithout(r.root, filepath.Join(r.dir, afspec.ProgressFileName))
	if err != nil {
		t.Fatal(err)
	}
	updatedBefore := loadSpec(t, r.dir).UpdatedAt
	changedBefore := strings.Fields(git(t, r.root, "ls-files", "--modified", "--others", "--exclude-standard"))

	env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}}, entry{Covers: "REQ-1.2", Tests: []string{"T2"}}))
	if code != cli.ExitOK || env.Error != nil {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	ev := r.evidenceOnDisk(t, 1)
	for _, c := range []struct{ covers, test string }{{"REQ-1.1", "T1"}, {"REQ-1.2", "T2"}} {
		got := testOf(ev, c.covers, c.test)
		if got == nil || got.Failed == nil || got.Failed.At == "" || got.Failed.Tree == nil || *got.Failed.Tree != tree.ID || got.Passed != nil {
			t.Errorf("%s %s recorded as %+v; want a failed run on tree %s and no passed run", c.covers, c.test, got, tree.ID)
		}
	}
	if loadSpec(t, r.dir).UpdatedAt == updatedBefore {
		t.Error("updated_at was not set")
	}
	res := result(t, env)
	if want := []envelope.Change{{Kind: "evidence", ID: 1}}; !slices.Equal(res.Changes, want) {
		t.Errorf("changes %+v; want %+v", res.Changes, want)
	}
	if len(res.Tasks[0].Evidence) != 2 {
		t.Errorf("the result's task 1 has evidence %+v; want the two entries written", res.Tasks[0].Evidence)
	}
	first := *testOf(ev, "REQ-1.1", "T1").Failed
	head := git(t, r.root, "rev-parse", "HEAD")
	patch := redPatch(t, r, first)
	pkg, err := filepath.Rel(r.root, r.dir)
	if err != nil {
		t.Fatal(err)
	}
	written := []string{filepath.ToSlash(filepath.Join(pkg, afspec.ProgressFileName)), filepath.ToSlash(filepath.Join(pkg, "red", *first.Patch+".patch"))}
	for _, f := range strings.Fields(git(t, r.root, "ls-files", "--modified", "--others", "--exclude-standard")) {
		if !slices.Contains(changedBefore, f) && !slices.Contains(written, f) {
			t.Errorf("%s changed; want progress.json and the patch alone written", f)
		}
	}
	if first.Commit == nil || *first.Commit != head {
		t.Errorf("the failing run's commit is %v; want HEAD, %s", first.Commit, head)
	}
	for _, want := range []string{"b/x_test.go", "b/tracked.txt", "+an edit"} {
		if !strings.Contains(patch, want) {
			t.Errorf("the patch holds no %q:\n%s", want, patch)
		}
	}
	if strings.Contains(patch, afspec.ProgressFileName) {
		t.Errorf("the patch holds the package's progress.json:\n%s", patch)
	}

	r.answer(t, map[string]string{"T1": "pass", "T3": "fail"})
	if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1", "T3"}})); code != cli.ExitOK {
		t.Fatalf("the second call: code %d, error %+v", code, env.Error)
	}
	ev = r.evidenceOnDisk(t, 1)
	if got := testOf(ev, "REQ-1.1", "T1"); got == nil || got.Failed == nil || got.Failed.At != first.At {
		t.Errorf("T1 recorded as %+v; want its first failed run kept", got)
	}
	if got := testOf(ev, "REQ-1.1", "T3"); got == nil || got.Failed == nil {
		t.Errorf("T3 recorded as %+v; want a failed run", got)
	}
	if len(ev) != 1 || testOf(ev, "REQ-1.2", "T2") != nil {
		t.Errorf("evidence %+v; want T2 and its entry dropped", ev)
	}

	// Outside a git work tree a run has no tree.
	outside := newEvidenceRepo(t, false)
	outside.answer(t, map[string]string{"T1": "fail"})
	if env, code := outside.record(t, 1, outside.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}})); code != cli.ExitOK {
		t.Fatalf("outside git: code %d, error %+v", code, env.Error)
	}
	if got := testOf(outside.evidenceOnDisk(t, 1), "REQ-1.1", "T1"); got == nil || got.Failed == nil || got.Failed.Tree != nil {
		t.Errorf("outside git, T1 recorded as %+v; want a failed run without a tree", got)
	}

	// A second call on the same tree writes no second patch.
	r = newEvidenceRepo(t, true)
	r.answer(t, map[string]string{"T1": "fail", "T2": "fail"})
	for _, entries := range [][]entry{{{Covers: "REQ-1.1", Tests: []string{"T1"}}},
		{{Covers: "REQ-1.1", Tests: []string{"T1"}}, {Covers: "REQ-1.2", Tests: []string{"T2"}}}} {
		if env, code := r.record(t, 1, r.file(t, entries...)); code != cli.ExitOK {
			t.Fatalf("code %d, error %+v", code, env.Error)
		}
	}
	if files := redFiles(t, r); len(files) != 1 {
		t.Errorf("red/ holds %v; want the one patch of the tree", files)
	}
}

// A test every entry of which is exempt, and every test of the integration
// task, must pass or fail, and gets no failing run; a test one entry of which
// is not exempt must fail.
func TestEvidence_AsksAnExemptOrSmokeTestOnlyToRun(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		task    int
		entries []entry
		status  string
		refused bool
	}{
		"exempt, passing": {1, []entry{{Covers: "REQ-1.1", Tests: []string{"T1"}, NoRed: "already reported"}}, "pass", false},
		"exempt, failing": {1, []entry{{Covers: "REQ-1.1", Tests: []string{"T1"}, NoRed: "already reported"}}, "fail", false},
		"exempt in one entry only, passing": {1, []entry{
			{Covers: "REQ-1.1", Tests: []string{"T1"}, NoRed: "already reported"}, {Covers: "REQ-1.2", Tests: []string{"T1"}}}, "pass", true},
		"a smoke test of the integration task, passing": {3, []entry{{Covers: "PATH-1", Tests: []string{"T1"}}}, "pass", false},
	} {
		t.Run(name, func(t *testing.T) {
			states := []string{"in_progress", "pending", "pending"}
			if tc.task == 3 {
				states = []string{"done", "done", "in_progress"}
			}
			r := newEvidenceRepo(t, true, states...)
			r.answer(t, map[string]string{"T1": tc.status})
			before := treeBytes(t, r.dir)
			env, code := r.record(t, tc.task, r.file(t, tc.entries...))
			if tc.refused {
				refusedAtEvidence(t, env, code, before, treeBytes(t, r.dir))
				return
			}
			if code != cli.ExitOK {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			if got := testOf(r.evidenceOnDisk(t, tc.task), tc.entries[0].Covers, "T1"); got == nil || got.Failed != nil {
				t.Errorf("T1 recorded as %+v; want it recorded without a failed run", got)
			}
		})
	}
}

// A test that had to fail and did not, and an exempt test that neither passed
// nor failed, refuse the call, which names every one of them with its status
// and writes nothing.
func TestEvidence_RefusesATestThatDidNotFailFirst(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		entries []entry
		answers map[string]string
		says    []string
	}{
		"passing":           {[]entry{{Covers: "REQ-1.1", Tests: []string{"T1"}}}, map[string]string{"T1": "pass"}, []string{"T1", "pass", "without the implementation", "no_red"}},
		"not built":         {[]entry{{Covers: "REQ-1.1", Tests: []string{"T1"}}}, map[string]string{"T1": "error"}, []string{"T1", "error", "not a failing test"}},
		"missing":           {[]entry{{Covers: "REQ-1.1", Tests: []string{"T1"}}}, map[string]string{}, []string{"T1", "missing"}},
		"skipped":           {[]entry{{Covers: "REQ-1.1", Tests: []string{"T1"}}}, map[string]string{"T1": "skipped"}, []string{"T1", "skipped"}},
		"exempt, not built": {[]entry{{Covers: "REQ-1.1", Tests: []string{"T1"}, NoRed: "x"}}, map[string]string{"T1": "error"}, []string{"T1", "error"}},
		"exempt, missing":   {[]entry{{Covers: "REQ-1.1", Tests: []string{"T1"}, NoRed: "x"}}, map[string]string{}, []string{"T1", "missing"}},
		"exempt, skipped":   {[]entry{{Covers: "REQ-1.1", Tests: []string{"T1"}, NoRed: "x"}}, map[string]string{"T1": "skipped"}, []string{"T1", "skipped"}},
		"two at once": {[]entry{{Covers: "REQ-1.1", Tests: []string{"T1", "T2", "T3"}}}, map[string]string{"T1": "pass", "T2": "fail", "T3": "error"},
			[]string{"T1", "pass", "T3", "error"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepo(t, true)
			r.answer(t, tc.answers)
			before := treeBytes(t, r.dir)
			env, code := r.record(t, 1, r.file(t, tc.entries...))
			e := refusedAtEvidence(t, env, code, before, treeBytes(t, r.dir))
			saysAll(t, []string{name}, e.Message, tc.says...)
			if strings.Contains(e.Message, "T2") {
				t.Errorf("message %q names T2, which failed as it had to", e.Message)
			}
		})
	}
}

// A covers the task does not own, and a covers given twice, refuse the call,
// which names every one of them before any test runs.
func TestEvidence_RefusesACoversTheTaskDoesNotOwn(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		entries []entry
		names   []string
	}{
		"owned by task 2 only":        {[]entry{{Covers: "REQ-2.1", Tests: []string{"T1"}}}, []string{"REQ-2.1"}},
		"no such criterion":           {[]entry{{Covers: "REQ-9.9", Tests: []string{"T1"}}}, []string{"REQ-9.9"}},
		"a path on an implement task": {[]entry{{Covers: "PATH-1", Tests: []string{"T1"}}}, []string{"PATH-1"}},
		"given twice":                 {[]entry{{Covers: "REQ-1.1", Tests: []string{"T1"}}, {Covers: "REQ-1.1", Tests: []string{"T2"}}}, []string{"REQ-1.1"}},
		"two at once":                 {[]entry{{Covers: "REQ-2.1", Tests: []string{"T1"}}, {Covers: "REQ-9.9", Tests: []string{"T2"}}}, []string{"REQ-2.1", "REQ-9.9"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepo(t, true)
			r.answer(t, map[string]string{"T1": "fail", "T2": "fail"})
			before := treeBytes(t, r.dir)
			env, code := r.record(t, 1, r.file(t, tc.entries...))
			e := refusedAtEvidence(t, env, code, before, treeBytes(t, r.dir))
			saysAll(t, []string{name}, e.Message, tc.names...)
			if asked := r.askedTests(t); len(asked) != 0 {
				t.Errorf("the tests %v ran; want none", asked)
			}
		})
	}
}

// A call that cannot hold, or whose file is not an evidence file, is a usage
// error, and nothing runs.
func TestEvidence_RefusesAMalformedCallBeforeReadingThePackage(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepo(t, true)
	good := r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}})
	raw := func(content string) string {
		path := filepath.Join(t.TempDir(), "map.json")
		writeFile(t, path, content)
		return path
	}
	tests := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "T" + strconv.Itoa(i)
		}
		return out
	}
	many := make([]entry, 11)
	for i := range many {
		many[i] = entry{Covers: "REQ-1.1", Tests: tests(50)}
		for j := range many[i].Tests {
			many[i].Tests[j] = "E" + strconv.Itoa(i*50+j)
		}
	}
	for name, argv := range map[string][]string{
		"without --task":                        {"05", "--evidence", good},
		"with --state":                          {"05", "--task", "1", "--state", "in_progress", "--evidence", good},
		"two tasks":                             {"05", "--task", "1,2", "--evidence", good},
		"next":                                  {"05", "--task", "next", "--evidence", good},
		"all":                                   {"05", "--task", "all", "--evidence", good},
		"no file":                               {"05", "--task", "1", "--evidence", filepath.Join(t.TempDir(), "none.json")},
		"too large":                             {"05", "--task", "1", "--evidence", raw(`{"evidence":[]}` + strings.Repeat(" ", 1<<20))},
		"not JSON":                              {"05", "--task", "1", "--evidence", raw("evidence: []")},
		"an unknown key":                        {"05", "--task", "1", "--evidence", raw(`{"evidence":[{"covers":"REQ-1.1","tests":["T1"],"why":"x"}]}`)},
		"no evidence key":                       {"05", "--task", "1", "--evidence", raw(`{}`)},
		"an entry without covers":               {"05", "--task", "1", "--evidence", raw(`{"evidence":[{"tests":["T1"]}]}`)},
		"no tests":                              {"05", "--task", "1", "--evidence", r.file(t, entry{Covers: "REQ-1.1", Tests: []string{}})},
		"51 tests":                              {"05", "--task", "1", "--evidence", r.file(t, entry{Covers: "REQ-1.1", Tests: tests(51)})},
		"an empty identifier":                   {"05", "--task", "1", "--evidence", r.file(t, entry{Covers: "REQ-1.1", Tests: []string{""}})},
		"an identifier of 501":                  {"05", "--task", "1", "--evidence", r.file(t, entry{Covers: "REQ-1.1", Tests: []string{strings.Repeat("a", 501)}})},
		"a line break":                          {"05", "--task", "1", "--evidence", r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"a\nb"}})},
		"an identifier that begins with a dash": {"05", "--task", "1", "--evidence", r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"-run=TestX"}})},
		"an empty no_red":                       {"05", "--task", "1", "--evidence", raw(`{"evidence":[{"covers":"REQ-1.1","tests":["T1"],"no_red":""}]}`)},
		"a no_red of 501":                       {"05", "--task", "1", "--evidence", r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}, NoRed: strings.Repeat("a", 501)})},
		"501 distinct tests":                    {"05", "--task", "1", "--evidence", r.file(t, many...)},
		"two JSON values":                       {"05", "--task", "1", "--evidence", raw(`{"evidence":[]} {}`)},
	} {
		t.Run(name, func(t *testing.T) {
			env, code, _ := run(t, append([]string{"--dir", r.root}, argv...)...)
			if code != cli.ExitUsage || env.Error == nil || env.Error.Category != envelope.CategoryUsage {
				t.Fatalf("code %d, error %+v; want a usage error", code, env.Error)
			}
			if asked := r.askedTests(t); len(asked) != 0 {
				t.Errorf("the tests %v ran; want none", asked)
			}
		})
	}
}

// A package that does not require evidence, and a task that is not in
// progress, take no evidence: the refusal says why, and nothing runs.
func TestEvidence_RefusesAPackageOrTaskThatTakesNoEvidence(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		setup func(t *testing.T, r *evidenceRepo)
		says  string
	}{
		"a draft": {func(t *testing.T, r *evidenceRepo) {
			editFile(t, filepath.Join(r.dir, "prd.md"), `status: "active"`, `status: "draft"`)
			editJSON(t, filepath.Join(r.dir, afspec.ProgressFileName), func(m map[string]any) { delete(m, "activation") })
		}, "draft"},
		"an active package without contract_hash": {func(t *testing.T, r *evidenceRepo) {
			spec := loadSpec(t, r.dir)
			spec.ContractHash = nil
			asActivatedNow(spec)
			if err := spec.Save(r.dir); err != nil {
				t.Fatal(err)
			}
		}, "contract_hash"},
		"a pending task": {func(t *testing.T, r *evidenceRepo) {
			setTaskState(t, r.dir, 1, "pending")
		}, "in_progress"},
		"a done task": {func(t *testing.T, r *evidenceRepo) {
			setTaskState(t, r.dir, 1, "done")
		}, "in_progress"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepo(t, true)
			r.answer(t, map[string]string{"T1": "fail"})
			tc.setup(t, r)
			before := treeBytes(t, r.dir)
			env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}}))
			e := refusedAtEvidence(t, env, code, before, treeBytes(t, r.dir))
			saysAll(t, []string{name}, e.Message, tc.says)
			if asked := r.askedTests(t); len(asked) != 0 {
				t.Errorf("the tests %v ran; want none", asked)
			}
		})
	}
}

// --dry-run runs the tests and every check and writes nothing: its result is
// the real call's, and so is its refusal.
func TestEvidence_ADryRunWritesNothing(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepo(t, true)
	r.answer(t, map[string]string{"T1": "fail"})
	before := treeBytes(t, r.dir)
	file := r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}})

	env, code := r.record(t, 1, file, "--dry-run")
	if code != cli.ExitOK || !result(t, env).DryRun {
		t.Fatalf("code %d, error %+v; want a dry run", code, env.Error)
	}
	if !maps.Equal(before, treeBytes(t, r.dir)) || len(redFiles(t, r)) != 0 {
		t.Error("the dry run wrote to the package")
	}
	got := result(t, env).Tasks[0].Evidence
	if len(got) != 1 || got[0].Covers != "REQ-1.1" || got[0].Tests[0].Failed == nil {
		t.Errorf("the dry run reported %+v; want T1 with the failed run the call would record", got)
	}
	if asked := r.askedTests(t); !slices.Equal(asked, []string{"T1"}) {
		t.Errorf("the dry run asked %v; want T1 run", asked)
	}

	r.answer(t, map[string]string{"T1": "pass"})
	dry, dryCode := r.record(t, 1, file, "--dry-run")
	real, realCode := r.record(t, 1, file)
	if dryCode != cli.ExitFailed || realCode != cli.ExitFailed || dry.Error.Message != real.Error.Message {
		t.Errorf("the dry run's refusal %+v; want the real call's, %+v", dry.Error, real.Error)
	}
}

// Where the state directory cannot be written, the command runs without a
// log, the result names none, and a low warning says so.
func TestEvidence_RunsWithoutALogWhereTheStateDirectoryCannotBeWritten(t *testing.T) {
	for name, block := range map[string]func(t *testing.T, r *evidenceRepo){
		"a state directory that is a file": func(t *testing.T, r *evidenceRepo) {
			blocked := filepath.Join(t.TempDir(), "a-file")
			writeFile(t, blocked, "")
			t.Setenv(gate.StateEnv, blocked)
		},
		"a log directory that cannot be written": func(t *testing.T, r *evidenceRepo) {
			tree, err := gate.ReadTree(r.root)
			if err != nil {
				t.Fatal(err)
			}
			store, err := gate.OpenStore(tree.Top)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(store.LogDir(), 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(store.LogDir(), 0o700) })
		},
	} {
		t.Run(name, func(t *testing.T) { runsWithoutALog(t, block) })
	}
}

func runsWithoutALog(t *testing.T, block func(t *testing.T, r *evidenceRepo)) {
	r := newEvidenceRepo(t, true)
	block(t, r)
	r.answer(t, map[string]string{"T1": "fail"})

	env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}}))
	if code != cli.ExitOK {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	if got := testOf(r.evidenceOnDisk(t, 1), "REQ-1.1", "T1"); got == nil || got.Failed == nil {
		t.Errorf("T1 recorded as %+v; want a failed run", got)
	}
	if log := result(t, env).EvidenceLog; log != "" {
		t.Errorf("the result names the log %q; want none", log)
	}
	var found bool
	for _, w := range env.Warnings {
		found = found || (w.Code == "evidence_log_not_written" && w.Severity == "low")
	}
	if !found {
		t.Errorf("warnings %+v; want a low evidence_log_not_written", env.Warnings)
	}
}

// An evidence command still running at --timeout is ended with every process
// it started, and the call fails, writing nothing.
func TestEvidence_EndsACommandAndItsProcessesAtTheTimeout(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepo(t, true)
	pids := filepath.Join(r.bin, "pids")
	slow := filepath.Join(r.bin, "slow")
	writeFile(t, slow, "#!/bin/sh\nsleep 60 & echo $$ $! > '"+pids+"'; wait\n")
	if err := os.Chmod(slow, 0o755); err != nil {
		t.Fatal(err)
	}
	// The command is part of the contract, so the package is activated again
	// with it.
	spec := loadSpec(t, r.dir)
	cmd := slow + " {tests}"
	spec.Tasks.TestCommands.EvidenceTests = &cmd
	spec.ContractHash, _ = spec.ComputeContractHash()
	asActivatedNow(spec)
	if err := spec.Save(r.dir); err != nil {
		t.Fatal(err)
	}
	before := treeBytes(t, r.dir)

	start := time.Now()
	env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}}), "--timeout", "300ms")
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("the call took %v", took)
	}
	e := refusedAtEvidence(t, env, code, before, treeBytes(t, r.dir))
	if e.Category != "evidence" || !strings.Contains(e.Message, "timed out") {
		t.Errorf("error %+v; want category evidence, saying it timed out", e)
	}
	endedAll(t, pids)
}

// endedAll fails the test when a process whose id the file holds is still
// running, and ends it.
func endedAll(t *testing.T, pids string) {
	t.Helper()
	b, err := os.ReadFile(pids)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range strings.Fields(string(b)) {
		pid, err := strconv.Atoi(field)
		if err != nil {
			t.Fatal(err)
		}
		alive := func() bool { return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
		for deadline := time.Now().Add(5 * time.Second); alive() && time.Now().Before(deadline); {
			time.Sleep(20 * time.Millisecond)
		}
		if alive() {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Errorf("process %d the command started is still running", pid)
		}
	}
}

// setCommand sets the package's evidence command, nil for none, and activates
// it again with that contract.
func (r *evidenceRepo) setCommand(t *testing.T, command *string) {
	t.Helper()
	r.reactivate(t, func(spec *afspec.Spec) { spec.Tasks.TestCommands.EvidenceTests = command })
}

// reactivate activates the package again with the edit made to its contract.
func (r *evidenceRepo) reactivate(t *testing.T, edit func(spec *afspec.Spec)) {
	t.Helper()
	spec := loadSpec(t, r.dir)
	edit(spec)
	spec.ContractHash, _ = spec.ComputeContractHash()
	asActivatedNow(spec)
	if err := spec.Save(r.dir); err != nil {
		t.Fatal(err)
	}
}

// When the evidence command cannot be started, neither the evidence form nor
// a close goes ahead: the refusal names why, and nothing is written.
func TestEvidence_RefusesWhenTheTestsCannotRun(t *testing.T) {
	t.Parallel()
	missing, open := "no-such-program-xyz {tests}", `run-tests "open {tests}`
	for name, tc := range map[string]struct {
		command *string
		says    []string
	}{
		"no evidence_tests and no go.mod": {nil, []string{"evidence_tests", "tasks.json"}},
		"a program not found":             {&missing, []string{"no-such-program-xyz", "could not start"}},
		"a command that cannot be split":  {&open, []string{`run-tests \"open {tests}`, "quote"}},
	} {
		for _, call := range []string{"--evidence", "--state done"} {
			t.Run(name+", "+call, func(t *testing.T) {
				r := newEvidenceRepo(t, true)
				r.recordAll(t)
				r.answer(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
				r.setCommand(t, tc.command)
				before := treeBytes(t, r.dir)
				var env envelope.AdminEnvelope
				var code int
				if call == "--evidence" {
					env, code = r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}}))
				} else {
					env, code = r.move(t, "1", "done")
				}
				e := refusedAtEvidence(t, env, code, before, treeBytes(t, r.dir))
				if e.Category != "evidence" {
					t.Errorf("category %q; want evidence", e.Category)
				}
				saysAll(t, []string{name}, e.Message, tc.says...)
			})
		}
	}
}

// An entry that names the files of its tests has the hash of each recorded
// with it, in the file's order, and the report shows what was written.
func TestEvidence_RecordsTheHashOfEachNamedFile(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepo(t, true)
	r.write(t, "a/x_test.go", "one")
	r.write(t, "a/y_test.go", "two")
	r.answer(t, map[string]string{"T1": "fail"})
	file := r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}, Files: []string{"a/y_test.go", "a/x_test.go"}})
	env, raw, code, _ := runRaw(t, "--dir", r.root, "05", "--task", "1", "--evidence", file)
	if code != cli.ExitOK {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	want := []map[string]any{{"path": "a/y_test.go", "red": sha256Of("two")}, {"path": "a/x_test.go", "red": sha256Of("one")}}
	if got := rawFiles(r.rawEntry(t, 1, "REQ-1.1")); !reflect.DeepEqual(got, want) {
		t.Errorf("progress.json records the files %v; want %v", got, want)
	}
	var tasks []struct {
		Evidence []map[string]any `json:"evidence"`
	}
	if err := json.Unmarshal(raw["tasks"], &tasks); err != nil || len(tasks) == 0 || len(tasks[0].Evidence) != 1 {
		t.Fatalf("the result's tasks are %s (%v); want task 1 with its entry", raw["tasks"], err)
	}
	if got := rawFiles(tasks[0].Evidence[0]); !reflect.DeepEqual(got, want) {
		t.Errorf("the report shows the files %v; want %v", got, want)
	}
}

// A file an entry names must be one speca can hash, a file of the repository
// named once, and a declared change needs its reason and its files: anything
// else is a usage error that names the entry, and nothing is written.
func TestEvidence_RefusesFilesAndReasonsItCannotTake(t *testing.T) {
	t.Parallel()
	paths := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "a/f" + strconv.Itoa(i) + "_test.go"
		}
		return out
	}
	for name, tc := range map[string]struct {
		entry string
		says  string
	}{
		"a file that is not there":          {`"files":["gone_test.go"]`, "gone_test.go"},
		"a directory":                       {`"files":["a"]`, `"a"`},
		"a link to a file":                  {`"files":["a/link_test.go"]`, "a/link_test.go"},
		"an absolute path":                  {`"files":["/etc/hosts"]`, "/etc/hosts"},
		"a path out of the repository":      {`"files":["../out_test.go"]`, "../out_test.go"},
		"an empty path":                     {`"files":[""]`, "files"},
		"a path of 501 characters":          {`"files":["` + strings.Repeat("p", 501) + `"]`, "501"},
		"21 files":                          {`"files":["` + strings.Join(paths(21), `","`) + `"]`, "21"},
		"a file named twice":                {`"files":["a/x_test.go","a/x_test.go"]`, "a/x_test.go"},
		"no files at all":                   {`"files":[]`, "files"},
		"an empty reason":                   {`"files":["a/x_test.go"],"changed_after_red":""`, "changed_after_red"},
		"a reason of 501 characters":        {`"files":["a/x_test.go"],"changed_after_red":"` + strings.Repeat("r", 501) + `"`, "changed_after_red"},
		"a reason for an entry of no files": {`"changed_after_red":"the test was wrong"`, "changed_after_red"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepo(t, true)
			r.write(t, "a/x_test.go", "one")
			for _, p := range paths(21) {
				r.write(t, p, "x")
			}
			if err := os.Symlink(filepath.Join(r.root, "a", "x_test.go"), filepath.Join(r.root, "a", "link_test.go")); err != nil {
				t.Fatal(err)
			}
			r.answer(t, map[string]string{"T1": "fail"})
			path := filepath.Join(t.TempDir(), "map.json")
			writeFile(t, path, `{"evidence":[{"covers":"REQ-1.1","tests":["T1"],`+tc.entry+`}]}`)
			before := treeBytes(t, r.dir)
			env, code := r.record(t, 1, path)
			if code != cli.ExitUsage || env.Error == nil || env.Error.Category != envelope.CategoryUsage {
				t.Fatalf("code %d, error %+v; want a usage error", code, env.Error)
			}
			saysAll(t, []string{name}, env.Error.Message, "entry 1", tc.says)
			if !maps.Equal(before, treeBytes(t, r.dir)) {
				t.Error("the package changed")
			}
			if asked := r.askedTests(t); len(asked) != 0 {
				t.Errorf("the tests %v ran; want none", asked)
			}
		})
	}
}

// A second call judges again a test whose failing run is no longer bound to
// the files its entry names: a file changed, is named for the first time, or
// is named no more. The test must fail, on the files as they are now, unless
// its entry is exempt. A test whose files are as they were keeps its failing
// run.
func TestEvidence_JudgesATestAgainWhoseFileChanged(t *testing.T) {
	t.Parallel()
	x, y := []string{"a/x_test.go"}, []string{"a/y_test.go"}
	for name, tc := range map[string]struct {
		first, second []string
		change        bool
		status        string
		noRed         string
		refused       bool
		kept          bool
	}{
		"the file changed and the test still fails":         {first: x, second: x, change: true, status: "fail"},
		"the file changed and the test passes":              {first: x, second: x, change: true, status: "pass", refused: true},
		"the file changed and the entry is exempt":          {first: x, second: x, change: true, status: "pass", noRed: "the behaviour was there"},
		"the file is as it was and the test passes":         {first: x, second: x, status: "pass", kept: true},
		"a file is named for the first time and it passes":  {second: x, status: "pass", refused: true},
		"a file is named for the first time and it fails":   {second: x, status: "fail"},
		"the file is named no more and the test passes":     {first: x, status: "pass", refused: true},
		"another file is named and the test passes":         {first: x, second: y, status: "pass", refused: true},
		"no file was ever named and the test passes":        {status: "pass", kept: true},
		"a file is added to the one named, and it passes":   {first: x, second: []string{"a/x_test.go", "a/y_test.go"}, status: "pass", refused: true},
		"a file is named for the first time, with a reason": {second: x, status: "pass", refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepo(t, true)
			r.write(t, "a/x_test.go", "one")
			r.write(t, "a/y_test.go", "why")
			r.answer(t, map[string]string{"T1": "fail"})
			if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}, Files: tc.first})); code != cli.ExitOK {
				t.Fatalf("the first call: code %d, error %+v", code, env.Error)
			}
			r.ageFailingRuns(t, 1)
			content := "one"
			if tc.change {
				content = "two"
				r.write(t, "a/x_test.go", content)
			}
			r.answer(t, map[string]string{"T1": tc.status})
			before := treeBytes(t, r.dir)
			second := entry{Covers: "REQ-1.1", Tests: []string{"T1"}, Files: tc.second, NoRed: tc.noRed}
			if strings.HasSuffix(name, "with a reason") {
				second.ChangedAfterRed = "the file was not named before"
			}
			env, code := r.record(t, 1, r.file(t, second))
			if tc.refused {
				e := refusedAtEvidence(t, env, code, before, treeBytes(t, r.dir))
				saysAll(t, []string{name}, e.Message, "T1")
				return
			}
			if code != cli.ExitOK {
				t.Fatalf("the second call: code %d, error %+v", code, env.Error)
			}
			got := r.rawEntry(t, 1, "REQ-1.1")
			switch at := failedAt(got); {
			case tc.kept && at != longAgo:
				t.Errorf("the failing run is at %q; want the first call's kept", at)
			case tc.noRed != "" && at != "":
				t.Errorf("the failing run is at %q; want none for an exempt test judged again", at)
			case !tc.kept && tc.noRed == "" && (at == "" || at == longAgo):
				t.Errorf("the failing run is at %q; want the run of the second call", at)
			}
			files := rawFiles(got)
			if len(files) != len(tc.second) || len(files) == 1 && files[0]["red"] != sha256Of(content) {
				t.Errorf("the files are %v; want %v with the hash of the file as it is", files, tc.second)
			}
		})
	}
}

// Two entries that name one file each keep their own hash of it: one that
// declares a change keeps the hash of its failing run, one that does not is
// judged again on the file as it is, and a later call with the file untouched
// keeps both, in whichever order the entries stand.
func TestEvidence_KeepsTheHashOfAFilePerEntry(t *testing.T) {
	t.Parallel()
	reason := "the assertion compared the wrong field"
	declared := entry{Covers: "REQ-1.1", Tests: []string{"T1"}, Files: []string{"a/x_test.go"}, ChangedAfterRed: reason}
	plain := entry{Covers: "REQ-1.2", Tests: []string{"T2"}, Files: []string{"a/x_test.go"}}
	for name, entries := range map[string][]entry{
		"the declared entry first": {declared, plain},
		"the declared entry last":  {plain, declared},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepo(t, true)
			r.write(t, "a/x_test.go", "one")
			r.answer(t, map[string]string{"T1": "fail", "T2": "fail"})
			undeclared := declared
			undeclared.ChangedAfterRed = ""
			if env, code := r.record(t, 1, r.file(t, undeclared, plain)); code != cli.ExitOK {
				t.Fatalf("the first call: code %d, error %+v", code, env.Error)
			}
			r.write(t, "a/x_test.go", "two")
			r.answer(t, map[string]string{"T1": "pass", "T2": "fail"})
			if env, code := r.record(t, 1, r.file(t, entries...)); code != cli.ExitOK {
				t.Fatalf("the second call: code %d, error %+v", code, env.Error)
			}
			r.ageFailingRuns(t, 1)
			r.answer(t, map[string]string{"T1": "pass", "T2": "pass"})
			if env, code := r.record(t, 1, r.file(t, entries...)); code != cli.ExitOK {
				t.Fatalf("the third call, with the file untouched: code %d, error %+v", code, env.Error)
			}
			for covers, want := range map[string]string{"REQ-1.1": sha256Of("one"), "REQ-1.2": sha256Of("two")} {
				got := r.rawEntry(t, 1, covers)
				if files := rawFiles(got); len(files) != 1 || files[0]["red"] != want {
					t.Errorf("%s: the files are %v; want the hash %s", covers, files, want)
				}
				if at := failedAt(got); at != longAgo {
					t.Errorf("%s: the failing run is at %q; want the one recorded before the third call", covers, at)
				}
			}
		})
	}
}

// A change declared with its reason keeps the failing run and the hash the
// file had then, and the reason is stored with the entry.
func TestEvidence_KeepsTheFailingRunOfADeclaredChange(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepo(t, true)
	r.write(t, "a/x_test.go", "one")
	r.answer(t, map[string]string{"T1": "fail"})
	if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}, Files: []string{"a/x_test.go"}})); code != cli.ExitOK {
		t.Fatalf("the first call: code %d, error %+v", code, env.Error)
	}
	r.ageFailingRuns(t, 1)
	r.write(t, "a/x_test.go", "two")
	r.answer(t, map[string]string{"T1": "pass"})
	reason := "the assertion compared the wrong field"
	env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}, Files: []string{"a/x_test.go"}, ChangedAfterRed: reason}))
	if code != cli.ExitOK {
		t.Fatalf("the second call: code %d, error %+v", code, env.Error)
	}
	got := r.rawEntry(t, 1, "REQ-1.1")
	if got["changed_after_red"] != reason {
		t.Errorf("changed_after_red is %v; want the reason given", got["changed_after_red"])
	}
	if at := failedAt(got); at != longAgo {
		t.Errorf("the failing run is at %q; want the first call's kept", at)
	}
	if files := rawFiles(got); len(files) != 1 || files[0]["red"] != sha256Of("one") {
		t.Errorf("the files are %v; want the hash the file had at the failing run", files)
	}
}

// touchedOf are the files progress.json records for the task, each as
// "path sha256" or "path absent", and nil when it records none.
func (r *evidenceRepo) touchedOf(t *testing.T, id int) []string {
	t.Helper()
	list, _ := r.rawTask(t, id)["touched"].([]any)
	var out []string
	for _, e := range list {
		f := e.(map[string]any)
		switch {
		case f["absent"] == true && f["sha256"] == nil:
			out = append(out, f["path"].(string)+" absent")
		default:
			out = append(out, fmt.Sprintf("%v %v", f["path"], f["sha256"]))
		}
	}
	return out
}

// The evidence call of an implement task records what the task's touches
// name: a file with its hash, a path that names nothing as absent, and a
// directory as the files in it that git does not ignore.
func TestEvidence_RecordsTheFilesATaskTouches(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepoTouching(t, true, []string{"b", "a/new.go", "a/impl.go"})
	r.write(t, ".gitignore", "*.log\n")
	r.write(t, "a/impl.go", "impl")
	r.write(t, "b/one.go", "one")
	git(t, r.root, "add", "-A")
	r.write(t, "b/two.go", "two")
	r.write(t, "b/x.log", "ignored")
	outside := filepath.Join(t.TempDir(), "outside.go")
	writeFile(t, outside, "outside")
	if err := os.Symlink(outside, filepath.Join(r.root, "b", "link.go")); err != nil {
		t.Fatal(err)
	}
	r.answer(t, map[string]string{"T1": "fail"})
	if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}})); code != cli.ExitOK {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	want := []string{"a/impl.go " + sha256Of("impl"), "a/new.go absent", "b/one.go " + sha256Of("one"), "b/two.go " + sha256Of("two")}
	if got := r.touchedOf(t, 1); !slices.Equal(got, want) {
		t.Errorf("touched is %v; want %v", got, want)
	}
}

// The files a task touches stay as its first evidence call recorded them
// while no test is seen failing anew: a later call of a task whose entries
// are all exempt does not take the implementation for the starting point.
func TestEvidence_KeepsTheTouchedFilesOfATaskWithoutFailingRuns(t *testing.T) {
	t.Parallel()
	r := newEvidenceRepoTouching(t, true, []string{"a/impl.go"})
	r.write(t, "a/impl.go", "before")
	r.answer(t, map[string]string{"T1": "pass"})
	exempt := entry{Covers: "REQ-1.1", Tests: []string{"T1"}, NoRed: "the behaviour was there"}
	if env, code := r.record(t, 1, r.file(t, exempt)); code != cli.ExitOK {
		t.Fatalf("the first call: code %d, error %+v", code, env.Error)
	}
	r.write(t, "a/impl.go", "after")
	if env, code := r.record(t, 1, r.file(t, exempt)); code != cli.ExitOK {
		t.Fatalf("the second call: code %d, error %+v", code, env.Error)
	}
	if got, want := r.touchedOf(t, 1), []string{"a/impl.go " + sha256Of("before")}; !slices.Equal(got, want) {
		t.Errorf("touched is %v; want %v, the file as the first call found it", got, want)
	}
}

// Up to 200 files are hashed for a task; past that none is, with a warning
// that gives the count and the limit.
func TestEvidence_HashesAtMostTwoHundredTouchedFiles(t *testing.T) {
	t.Parallel()
	for _, n := range []int{200, 201} {
		t.Run(strconv.Itoa(n)+" files", func(t *testing.T) {
			r := newEvidenceRepoTouching(t, true, []string{"b"})
			for i := range n {
				r.write(t, fmt.Sprintf("b/f%03d.go", i), "x")
			}
			r.answer(t, map[string]string{"T1": "fail"})
			env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}}))
			if code != cli.ExitOK {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			got, warned := r.touchedOf(t, 1), warningsOf(env, "evidence_touches_unhashed")
			if n == 200 {
				if len(got) != 200 || len(warned) != 0 {
					t.Errorf("%d files recorded, warnings %+v; want 200 and no warning", len(got), warned)
				}
				return
			}
			if got != nil {
				t.Errorf("%d files recorded; want none", len(got))
			}
			w := oneWarning(t, env, "evidence_touches_unhashed", "low")
			saysAll(t, []string{"evidence_touches_unhashed"}, w.Message, "201", "200")
		})
	}
}

// redPatch is the patch file the failing run names under the package's red/,
// after checking that its name is the SHA-256 of its bytes.
func redPatch(t *testing.T, r *evidenceRepo, run afspec.EvidenceRun) string {
	t.Helper()
	if run.Patch == nil || len(*run.Patch) != 64 {
		t.Fatalf("the failing run %+v names no patch", run)
	}
	b, err := os.ReadFile(filepath.Join(r.dir, "red", *run.Patch+".patch"))
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != *run.Patch {
		t.Errorf("red/%s.patch has the SHA-256 %x", *run.Patch, sum)
	}
	return string(b)
}

// redFiles are the files under the package's red/, none when it is absent.
func redFiles(t *testing.T, r *evidenceRepo) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(r.dir, "red"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// appendFile adds content to the end of the file, creating it.
func appendFile(t *testing.T, path, content string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(b)+content)
}

// For any working tree on a commit, the recorded patch applied to the
// commit's files makes the tree the failing run recorded.
func TestEvidence_RecordsAPatchThatRebuildsTheTreeOfTheFailingRun(t *testing.T) {
	t.Parallel()
	seed := rand.Uint64()
	rng := rand.New(rand.NewPCG(seed, seed))
	t.Logf("seed %d", seed)
	for i := range 6 {
		var files []string
		r := newEvidenceRepoWith(t, true, nil, func(dir string) {
			root := filepath.Dir(filepath.Dir(dir))
			writeFile(t, filepath.Join(root, ".gitignore"), "*.ign\n")
			for n := range 1 + rng.IntN(10) {
				name := fmt.Sprintf("d%d/f%d.txt", rng.IntN(3), n)
				appendFile(t, filepath.Join(root, name), fmt.Sprintf("line %d\n", rng.IntN(1000)))
				files = append(files, name)
			}
		})
		for _, change := range rng.Perm(6) {
			name := files[rng.IntN(len(files))]
			switch change {
			case 0:
				appendFile(t, filepath.Join(r.root, name), "an edit\n")
			case 1:
				appendFile(t, filepath.Join(r.root, fmt.Sprintf("new%d/n.txt", i)), "new\n")
			case 2:
				appendFile(t, filepath.Join(r.root, filepath.Dir(name), "beside.txt"), "beside\n")
			case 3:
				if err := os.Remove(filepath.Join(r.root, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
			case 4:
				bin := make([]byte, 64+rng.IntN(512))
				for j := range bin {
					bin[j] = byte(rng.IntN(256))
				}
				writeFile(t, filepath.Join(r.root, "blob.bin"), string(bin))
			case 5:
				appendFile(t, filepath.Join(r.root, "d0/skipped.ign"), "ignored\n")
			}
		}
		editJSON(t, filepath.Join(r.dir, afspec.ProgressFileName), func(m map[string]any) { m["updated_at"] = "2026-12-18T09:00:00Z" })
		r.answerAlone(t, map[string]string{"T1": "fail"})
		if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}})); code != cli.ExitOK {
			t.Fatalf("seed %d, tree %d: code %d, error %+v", seed, i, code, env.Error)
		}
		run := *testOf(r.evidenceOnDisk(t, 1), "REQ-1.1", "T1").Failed
		if run.Commit == nil || run.Patch == nil || run.Tree == nil {
			t.Fatalf("seed %d, tree %d: the failing run %+v names no commit, patch and tree", seed, i, run)
		}
		patch := filepath.Join(r.dir, "red", *run.Patch+".patch")
		out := t.TempDir()
		archive := exec.Command("sh", "-c", "git -C '"+r.root+"' archive "+*run.Commit+" | tar -x -C '"+out+"'")
		if b, err := archive.CombinedOutput(); err != nil {
			t.Fatalf("git archive: %v: %s", err, b)
		}
		git(t, out, "init", "-q")
		git(t, out, "apply", "--binary", patch)
		pkg := filepath.Join(out, ".specs", "05_ev")
		rebuilt, err := gate.ReadTreeWithout(out, filepath.Join(pkg, afspec.ProgressFileName), filepath.Join(pkg, "red"))
		if err != nil {
			t.Fatal(err)
		}
		if rebuilt.ID != *run.Tree {
			t.Errorf("seed %d, tree %d: the commit with the patch applied is the tree %s; want the failing run's, %s", seed, i, rebuilt.ID, *run.Tree)
		}
	}
}

// A failing run whose progress.json cannot be written leaves no patch of it
// behind: the call recorded nothing, and red/ holds nothing it does not.
func TestEvidence_LeavesNoPatchWhenTheRecordIsNotWritten(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root writes into a directory without write permission")
	}
	r := newEvidenceRepo(t, true)
	r.answer(t, map[string]string{"T1": "fail"})
	r.write(t, "x_test.go", "package x // fails\n")
	mustMkdir(t, filepath.Join(r.dir, "red"))
	if err := os.Chmod(r.dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(r.dir, 0o755) })
	if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}})); code == cli.ExitOK {
		t.Fatalf("the record was written into a package directory without write permission: %+v", env.Result)
	}
	if files := redFiles(t, r); len(files) != 0 {
		t.Errorf("red/ holds %v; want no patch of a run that was not recorded", files)
	}
}

// A patch over 1 MiB is not stored: the run records the commit and that its
// patch was not stored, and a low warning says why; a patch of 1 MiB exactly
// is stored.
func TestEvidence_StoresNoPatchOverOneMebibyte(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		over   int
		stored bool
	}{
		"exactly 1 MiB":    {0, true},
		"one byte over it": {1, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepo(t, true)
			r.answer(t, map[string]string{"T1": "fail"})
			big := filepath.Join(r.root, "big.txt")
			fill := func(n int) int {
				writeFile(t, big, strings.Repeat("q", n)+"\n")
				patch, err := gate.Diff(r.root, git(t, r.root, "rev-parse", "HEAD"), filepath.Join(r.dir, afspec.ProgressFileName), filepath.Join(r.dir, "red"))
				if err != nil {
					t.Fatal(err)
				}
				return len(patch)
			}
			const limit = 1 << 20
			n := 1000
			n += limit + tc.over - fill(n)
			if got := fill(n); got != limit+tc.over {
				t.Fatalf("the patch is %d bytes; want %d", got, limit+tc.over)
			}
			env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}}))
			if code != cli.ExitOK {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			run := *testOf(r.evidenceOnDisk(t, 1), "REQ-1.1", "T1").Failed
			if tc.stored {
				redPatch(t, r, run)
				if len(warningsOf(env, "evidence_red_not_stored")) != 0 {
					t.Errorf("warnings %+v; want none of a patch not stored", env.Warnings)
				}
				return
			}
			if run.Commit == nil || run.Patch != nil || run.PatchNotStored == nil || !*run.PatchNotStored || len(redFiles(t, r)) != 0 {
				t.Errorf("the failing run %+v, red/ %v; want the commit, patch_not_stored and no patch", run, redFiles(t, r))
			}
			w := oneWarning(t, env, "evidence_red_not_stored", "low")
			for _, want := range []string{"task 1", strconv.Itoa(limit + 1), strconv.Itoa(limit)} {
				if !strings.Contains(w.Message, want) {
					t.Errorf("the warning says %q; want %q in it", w.Message, want)
				}
			}
		})
	}
}

// A failing run on a tree equal to HEAD records the commit alone; outside a
// work tree or before the first commit it records neither, as before; a dry
// run on a changed tree writes no patch and no progress.json.
func TestEvidence_RecordsTheCommitOfAFailingRunWhereThereIsOne(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		setup  func(t *testing.T, r *evidenceRepo)
		inGit  bool
		commit bool
	}{
		"a clean tree": {func(t *testing.T, r *evidenceRepo) {
			git(t, r.root, "add", "-A")
			git(t, r.root, "commit", "-q", "-m", "the failing test")
		}, true, true},
		"no work tree": {func(*testing.T, *evidenceRepo) {}, false, false},
		"no commit":    {func(t *testing.T, r *evidenceRepo) { git(t, r.root, "init", "-q") }, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newEvidenceRepo(t, tc.inGit)
			r.answer(t, map[string]string{"T1": "fail"})
			tc.setup(t, r)
			env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}}))
			if code != cli.ExitOK {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			run := *testOf(r.evidenceOnDisk(t, 1), "REQ-1.1", "T1").Failed
			if (run.Commit != nil) != tc.commit || run.Patch != nil || run.PatchNotStored != nil || len(redFiles(t, r)) != 0 {
				t.Errorf("the failing run %+v, red/ %v; want a commit %v and no patch", run, redFiles(t, r), tc.commit)
			}
			if tc.commit && run.Commit != nil && *run.Commit != git(t, r.root, "rev-parse", "HEAD") {
				t.Errorf("the commit %s is not HEAD", *run.Commit)
			}
		})
	}
}
