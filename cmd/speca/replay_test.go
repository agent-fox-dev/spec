package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
)

// newReplayRepo is newEvidenceRepo in a git work tree whose evidence command
// answers each test with the status impl/behaviour gives it in the tree it
// runs in, so that a tree the replay rebuilds answers as the tree it was
// recorded on did.
func newReplayRepo(t *testing.T) *evidenceRepo {
	t.Helper()
	bin := t.TempDir()
	stub := filepath.Join(bin, "run-in-tree")
	body := `#!/bin/sh
for a in "$@"; do
  s=$(awk -v t="$a" '$1 == t { print $2 }' impl/behaviour 2>/dev/null)
  if [ -n "$s" ]; then printf '{"test":"%s","status":"%s"}\n' "$a" "$s"; fi
done
`
	if err := os.WriteFile(stub, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return newEvidenceRepoWith(t, true, nil, func(dir string) { setEvidenceCommand(t, dir, stub+" {tests}") })
}

// replay runs speca 05 --replay-red --task <task> [extra] and returns its
// replay, failing the test when there is none.
func (r *evidenceRepo) replay(t *testing.T, task string, extra ...string) *envelope.Replay {
	t.Helper()
	env, code, _ := run(t, append([]string{"--dir", r.root, "05", "--replay-red", "--task", task}, extra...)...)
	if code != cli.ExitOK || env.Result == nil || env.Result.Replay == nil {
		t.Fatalf("code %d, error %+v; want a replay", code, env.Error)
	}
	return env.Result.Replay
}

// commitAll commits every change of the work tree.
func (r *evidenceRepo) commitAll(t *testing.T, message string) {
	t.Helper()
	git(t, r.root, "add", "-A")
	git(t, r.root, "commit", "-q", "-m", message)
}

// statuses are the statuses of a replayed run's tests, by test.
func statuses(run envelope.ReplayRun) map[string]string {
	out := map[string]string{}
	for _, test := range run.Tests {
		out[test.Test] = test.Status
	}
	return out
}

// A task's failing runs are rebuilt from their commits and patches and run
// again: each test fails as it did, on the tree it was recorded on, one run
// for each failing run, in the order the task's tests first name them.
func TestReplay_MakesEveryFailingRunOfATaskAgain(t *testing.T) {
	t.Parallel()
	r := newReplayRepo(t)
	r.recordAll(t)
	failed := *testOf(r.evidenceOnDisk(t, 1), "REQ-1.1", "T1").Failed
	r.answer(t, map[string]string{"T1": "pass", "T2": "pass", "T3": "pass"})
	r.commitAll(t, "the implementation")
	if env, code := r.move(t, "1", "done"); code != cli.ExitOK {
		t.Fatalf("closing task 1: code %d, error %+v", code, env.Error)
	}

	got := r.replay(t, "1")
	want := map[string]string{"T1": "fail", "T2": "fail", "T3": "fail"}
	if got.Verdict != "reproduced" || len(got.Runs) != 1 || got.Runs[0].Commit != *failed.Commit || got.Runs[0].Patch != *failed.Patch ||
		!got.Runs[0].TreeMatches || !maps.Equal(statuses(got.Runs[0]), want) {
		t.Errorf("replay %+v; want reproduced, one run on %s with its patch, its tree, and every test failing", got, *failed.Commit)
	}

	// A test first seen failing on a later commit is a second run.
	r = newReplayRepo(t)
	r.answer(t, map[string]string{"T1": "fail"})
	if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}})); code != cli.ExitOK {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	r.commitAll(t, "T1")
	r.answer(t, map[string]string{"T1": "fail", "T2": "fail"})
	if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}}, entry{Covers: "REQ-1.2", Tests: []string{"T2"}})); code != cli.ExitOK {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	ev := r.evidenceOnDisk(t, 1)
	first, second := testOf(ev, "REQ-1.1", "T1").Failed, testOf(ev, "REQ-1.2", "T2").Failed
	got = r.replay(t, "1")
	if got.Verdict != "reproduced" || len(got.Runs) != 2 || got.Runs[0].Commit != *first.Commit || got.Runs[1].Commit != *second.Commit ||
		*first.Commit == *second.Commit || !maps.Equal(statuses(got.Runs[0]), map[string]string{"T1": "fail"}) ||
		!maps.Equal(statuses(got.Runs[1]), map[string]string{"T2": "fail"}) {
		t.Errorf("replay %+v; want T1's run on %s, then T2's on %s, both reproduced", got, *first.Commit, *second.Commit)
	}
}

// rewritePatch replaces old with new in the patch file of the test's failing
// run, keeping its name.
func rewritePatch(t *testing.T, r *evidenceRepo, covers, test, old, new string) {
	t.Helper()
	run := testOf(r.evidenceOnDisk(t, 1), covers, test).Failed
	path := filepath.Join(r.dir, "red", *run.Patch+".patch")
	editFile(t, path, old, new)
}

// A test that passes on the tree it was recorded failing on is not
// reproduced, and the replay names it, whatever else kept a test of the task
// from running.
func TestReplay_NamesATestThatPassesOnItsRebuiltTree(t *testing.T) {
	t.Parallel()
	r := newReplayRepo(t)
	r.answer(t, map[string]string{"T1": "fail", "T2": "fail"})
	if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}}, entry{Covers: "REQ-1.2", Tests: []string{"T2"}})); code != cli.ExitOK {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	rewritePatch(t, r, "REQ-1.1", "T1", "+T1 fail", "+T1 pass")
	rewritePatch(t, r, "REQ-1.1", "T1", "+T2 fail", "+T2 error")
	got := r.replay(t, "1")
	if got.Verdict != "not_reproduced" || !strings.Contains(got.Reason, "T1") || !strings.Contains(got.Reason, "T2") || len(got.Runs) != 1 ||
		got.Runs[0].TreeMatches || !maps.Equal(statuses(got.Runs[0]), map[string]string{"T1": "pass", "T2": "error"}) {
		t.Errorf("replay %+v; want not_reproduced naming T1 and T2's error, on a tree that does not match", got)
	}
}

// The tree a replay rebuilds is the commit's own, whatever the attributes
// of the repository say about an export: a file marked export-ignore is
// there, and one marked export-subst keeps its placeholders.
func TestReplay_RebuildsTheCommitsOwnFiles(t *testing.T) {
	t.Parallel()
	r := newReplayRepo(t)
	writeFile(t, filepath.Join(r.root, ".gitattributes"), "notes.txt export-ignore\nversion.txt export-subst\n")
	writeFile(t, filepath.Join(r.root, "notes.txt"), "kept out of an archive\n")
	writeFile(t, filepath.Join(r.root, "version.txt"), "$Format:%H$\n")
	r.commitAll(t, "files an archive would change")
	r.answer(t, map[string]string{"T1": "fail"})
	if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}})); code != cli.ExitOK {
		t.Fatalf("code %d, error %+v", code, env.Error)
	}
	got := r.replay(t, "1")
	if got.Verdict != "reproduced" || len(got.Runs) != 1 || !got.Runs[0].TreeMatches {
		t.Errorf("replay %+v; want reproduced on the tree the run recorded", got)
	}
}

// A failing run that cannot be rebuilt or run, or a task without one, is
// not_run, and the reason names why.
func TestReplay_SaysWhyAFailingRunCannotBeMadeAgain(t *testing.T) {
	t.Parallel()
	failedRun := func(edit func(run map[string]any)) func(t *testing.T, r *evidenceRepo) {
		return func(t *testing.T, r *evidenceRepo) {
			editJSON(t, filepath.Join(r.dir, afspec.ProgressFileName), func(m map[string]any) {
				test := m["tasks"].([]any)[0].(map[string]any)["evidence"].([]any)[0].(map[string]any)["tests"].([]any)[0].(map[string]any)
				edit(test["failed"].(map[string]any))
			})
		}
	}
	absent := strings.Repeat("e", 40)
	for name, tc := range map[string]struct {
		fault func(t *testing.T, r *evidenceRepo)
		task  string
		says  []string
	}{
		"a run recorded without its commit": {failedRun(func(run map[string]any) { delete(run, "commit"); delete(run, "patch") }), "1",
			[]string{"T1", "recorded before the commit was kept"}},
		"a commit the repository does not hold": {failedRun(func(run map[string]any) { run["commit"] = absent }), "1", []string{absent}},
		"a patch file that is gone": {func(t *testing.T, r *evidenceRepo) {
			if err := os.RemoveAll(filepath.Join(r.dir, "red")); err != nil {
				t.Fatal(err)
			}
		}, "1", []string{".patch", "missing"}},
		"a patch that was not stored": {failedRun(func(run map[string]any) { delete(run, "patch"); run["patch_not_stored"] = true }), "1",
			[]string{"T1", "the patch was not stored"}},
		"a task with no failing run": {func(*testing.T, *evidenceRepo) {}, "2", []string{"task 2", "no failing run"}},
		"no runner": {func(t *testing.T, r *evidenceRepo) {
			editJSON(t, filepath.Join(r.dir, afspec.TasksFileName), func(m map[string]any) {
				delete(m["test_commands"].(map[string]any), "evidence_tests")
			})
		}, "1", []string{"go.mod"}},
		"a test that does not build on its tree": {func(t *testing.T, r *evidenceRepo) { rewritePatch(t, r, "REQ-1.1", "T1", "+T1 fail", "+T1 error") }, "1",
			[]string{"T1", "error"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newReplayRepo(t)
			r.answer(t, map[string]string{"T1": "fail"})
			if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}})); code != cli.ExitOK {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			tc.fault(t, r)
			got := r.replay(t, tc.task)
			if got.Verdict != "not_run" {
				t.Errorf("replay %+v; want not_run", got)
			}
			for _, want := range tc.says {
				if !strings.Contains(got.Reason, want) {
					t.Errorf("the reason %q does not say %q", got.Reason, want)
				}
			}
		})
	}
}

// A replay writes nothing under --dir, .git included, and leaves no
// directory of its own behind, whether it reproduces the run, cannot rebuild
// it, or runs out of time.
func TestReplay_WritesNothingAndLeavesNothingBehind(t *testing.T) {
	for name, tc := range map[string]struct {
		fault   func(t *testing.T, r *evidenceRepo)
		extra   []string
		verdict string
	}{
		"a reproduced run": {func(*testing.T, *evidenceRepo) {}, nil, "reproduced"},
		"a patch file that is gone": {func(t *testing.T, r *evidenceRepo) {
			if err := os.RemoveAll(filepath.Join(r.dir, "red")); err != nil {
				t.Fatal(err)
			}
		}, nil, "not_run"},
		"a run past its timeout": {func(t *testing.T, r *evidenceRepo) {
			slow := filepath.Join(r.bin, "slow")
			writeFile(t, slow, "#!/bin/sh\nsleep 30\n")
			if err := os.Chmod(slow, 0o755); err != nil {
				t.Fatal(err)
			}
			setEvidenceCommand(t, r.dir, slow+" {tests}")
		}, []string{"--timeout", "1s"}, "not_run"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newReplayRepo(t)
			r.answer(t, map[string]string{"T1": "fail"})
			if env, code := r.record(t, 1, r.file(t, entry{Covers: "REQ-1.1", Tests: []string{"T1"}})); code != cli.ExitOK {
				t.Fatalf("code %d, error %+v", code, env.Error)
			}
			tc.fault(t, r)
			tmp := t.TempDir()
			before := treeBytes(t, r.root)
			t.Setenv("TMPDIR", tmp)
			if got := r.replay(t, "1", tc.extra...); got.Verdict != tc.verdict {
				t.Errorf("replay %+v; want %s", got, tc.verdict)
			}
			after := treeBytes(t, r.root)
			if !maps.Equal(before, after) {
				var changed []string
				for name := range after {
					if before[name] != after[name] {
						changed = append(changed, name)
					}
				}
				for name := range before {
					if _, ok := after[name]; !ok {
						changed = append(changed, name)
					}
				}
				slices.Sort(changed)
				t.Errorf("the replay changed %v under --dir", changed)
			}
			if left, _ := os.ReadDir(tmp); len(left) != 0 {
				t.Errorf("the replay left %v in the temporary directory", left)
			}
		})
	}
}
