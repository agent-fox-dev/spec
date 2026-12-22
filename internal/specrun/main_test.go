package specrun

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// Whatever a session prints, stdout holds one envelope, and stderr one line
// per step.
func TestMain_WritesOneEnvelopeAndOneLinePerStep(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	plan := land(0)
	plan["events"] = 200
	f.plan(t, plan)
	var stdout, stderr bytes.Buffer
	if code := runOn(f.host(), nil, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d\n%s", code, stderr.String())
	}
	dec := json.NewDecoder(&stdout)
	var env map[string]any
	if err := dec.Decode(&env); err != nil || env["tool"] != "specrun" || dec.More() {
		t.Fatalf("stdout is not one specrun envelope: %v %v", err, env)
	}
	var steps []string
	for _, line := range strings.Split(strings.TrimSpace(stderr.String()), "\n") {
		if strings.Contains(line, "implement-01_a") || strings.Contains(line, "implement 01_a") {
			steps = append(steps, line)
		}
	}
	if len(steps) != 1 {
		t.Errorf("stderr names the step on %d lines; want one:\n%s", len(steps), stderr.String())
	}
}

// An operator lands every open package with one call: each package's session
// runs in dependency order, each landing is checked and recorded, and the
// call ends with every package done.
func TestMain_LandsEveryOpenPackageWithOneCall(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.addPackage(t, "02_b", "02", "pending", "01")
	f.plan(t, land(0))
	env, code, stderr := runMain(t)
	if code != 0 || env.Result == nil || !env.Result.AllDone || len(env.Result.Landed) != 2 {
		t.Fatalf("code %d, result %+v, error %+v\n%s", code, env.Result, env.Error, stderr)
	}
	for _, dir := range []string{"01_a", "02_b"} {
		b, err := os.ReadFile(filepath.Join(f.root, ".specs", dir, "progress.json"))
		if err != nil || strings.Contains(string(b), `"pending"`) || strings.Contains(string(b), `"in_progress"`) {
			t.Errorf("%s still has an open task: %s", dir, b)
		}
		if log := git(t, f.root, "log", "--merges", "--oneline", "main"); !strings.Contains(log, "Merge "+dir+":") {
			t.Errorf("no merge of %s on main:\n%s", dir, log)
		}
	}
	if got := outcomes(f.ledgerLines(t)); strings.Join(got, ",") != "landed,landed,reconciled" {
		t.Errorf("ledger outcomes %v", got)
	}
	entries, _ := os.ReadDir(f.runDirs(t)[0])
	var logs []string
	for _, e := range entries {
		if strings.Contains(e.Name(), "-implement-") && (strings.HasSuffix(e.Name(), ".jsonl") || strings.HasSuffix(e.Name(), ".log")) {
			logs = append(logs, e.Name())
		}
	}
	if len(logs) != 8 {
		t.Errorf("the log directory holds %v; want a .jsonl and a .log per session, two sessions per step", logs)
	}
	b, _ := os.ReadFile(f.statePath())
	var s struct {
		Running any `json:"running"`
	}
	if err := json.Unmarshal(b, &s); err != nil || s.Running != nil {
		t.Errorf("the state %s still records a running step (%v)", b, err)
	}
}

// An operator restarts specrun after a session stalled: the stalled session is
// ended with what it started, and the next call takes up the same package,
// whose branch the stalled session left, and lands it.
func TestMain_TakesUpAStalledPackageWhenStartedAgain(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.addPackage(t, "02_b", "02", "pending")
	pids := filepath.Join(f.scratch, "pids")
	f.setenv("SPECRUN_FAKE_PIDS", pids)
	f.plan(t, map[string]any{"events": 1, "actions": []string{"done_one"}, "child": true, "silence_s": 60}, land(0))

	if _, code, stderr := runMain(t, "--stall", "300ms"); code != 1 {
		t.Fatalf("the first call: code %d\n%s", code, stderr)
	}
	if got := outcomes(f.ledgerLines(t)); strings.Join(got, ",") != "stalled" {
		t.Fatalf("after the first call the ledger is %v", got)
	}
	if alive := pidsAlive(t, pids); len(alive) != 0 {
		t.Errorf("processes %v of the stalled session are alive", alive)
	}

	env, code, stderr := runMain(t, "--max", "1")
	if code != 0 || env.Result == nil || strings.Join(env.Result.Landed, ",") != "01_a" {
		t.Fatalf("the second call: code %d, result %+v, error %+v\n%s", code, env.Result, env.Error, stderr)
	}
	if got := specDirs(f.starts(t)); strings.Join(got, ",") != ".specs/01_a,.specs/01_a" {
		t.Errorf("sessions for %v; want the same package twice", got)
	}
	if got := outcomes(f.ledgerLines(t)); strings.Join(got, ",") != "stalled,landed" {
		t.Errorf("the ledger is %v", got)
	}
}

// A package lands with one labelled issue, one unlabelled, and a trailer,
// after a review whose binding finding a rework fixed and a second, clean
// review: specrun has created the scheme, leaves the labelled issue alone,
// makes the unlabelled one a deviation with a comment, merges the work
// branch's last tip and deletes it, opens the issue of the result's open
// item, and files the trailer's counts, the review rounds and what each
// session spent in the ledger.
func TestMain_FilesTheIssuesAndTheTrailerOfALandedPackage(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.stubClock(time.Minute)
	labelled := f.forge.add("01_a: a minor slip", "open", "af:defect", "af:severity-minor", "af:from-01")
	bare := f.forge.add("01_a: no caller", "open")
	bash := func(command string, subagent bool) map[string]any {
		return map[string]any{"name": "Bash", "command": command, "subagent": subagent}
	}
	implement := landWith(t, `{"gate":{"full":{"runs":3,"seconds":412.5,"reused":1},"task":{"runs":9,"seconds":95,"reused":0},"baseline_full_seconds":130.2,"last_full_seconds":141},"open_items":{"opened":{"defect:minor":1,"deviation":1},"closed":{},"passed_on":{},"reclassified":{}}}`)
	maps.Copy(implement["writes"].(map[string]any), withOpenItems(untestedItem("an untested branch")))
	implement["tools"] = []any{bash("speca .specs/01_a --task 1 --state in_progress", false), bash("go test ./... && git commit -m x", false),
		map[string]any{"name": "Read"}, map[string]any{"name": "Edit", "subagent": true}, bash("git status", true)}
	finds := reviewing(reviewFinding("f1", true, "REQ-1.1"))
	finds["tools"] = []any{bash("specr 01 --markdown-file /tmp/x.md", false), map[string]any{"name": "Read"}}
	rework := reworking(map[string]any{}, "commit", "push")
	rework["tools"] = []any{bash("git push", false)}
	f.plans(t, map[string]any{"runs": []any{implement}, "review": []any{finds, reviewing()}, "rework": []any{rework}})
	if _, code, stderr := runMain(t, "--max", "1"); code != 0 {
		t.Fatalf("code %d\n%s", code, stderr)
	}
	for _, l := range append(slices.Clone(fixedLabels), "af:from-01", "af:awaits-01") {
		if !f.forge.labels[l] {
			t.Errorf("the forge has no %s", l)
		}
	}
	for _, w := range f.forge.writes() {
		if strings.HasPrefix(w, fmt.Sprintf("AddLabels %d ", labelled)) || strings.HasPrefix(w, fmt.Sprintf("RemoveLabel %d ", labelled)) ||
			w == fmt.Sprintf("AddComment %d", labelled) {
			t.Errorf("the labelled issue was written: %s", w)
		}
	}
	base := git(t, f.root, "rev-parse", "main")
	if got := f.forge.labelsOf(bare); strings.Join(got, ",") != "af:deviation,af:from-01" {
		t.Errorf("the unlabelled issue carries %v", got)
	}
	if c := f.forge.comments[bare]; len(c) != 1 || !strings.Contains(c[0], "incomplete-labels") || !strings.Contains(c[0], base) {
		t.Errorf("comments %q", c)
	}

	merge := f.originTip(t, "main")
	parents := strings.Fields(git(t, f.origin, "log", "-1", "--format=%P", merge))
	body := git(t, f.origin, "log", "-1", "--format=%B", merge)
	if len(parents) != 2 || git(t, f.origin, "log", "-1", "--format=%s", parents[1]) != "work on .specs/01_a" {
		t.Errorf("origin's main is %s with parents %v; want the merge of the rework's commit", merge, parents)
	}
	if !strings.Contains(body, "AF-Run: {") || !strings.Contains(body, "Reviews: 2, binding findings: [1, 0]") {
		t.Errorf("the merge commit's message:\n%s", body)
	}
	if b := git(t, f.origin, "branch", "--list", "specrun/01_a"); b != "" {
		t.Errorf("origin keeps %s", b)
	}
	var filed []string
	for _, is := range f.forge.issues {
		if is.Title == "01_a: an untested branch" && is.State == "open" {
			filed = append(filed, strings.Join(f.forge.labelsOf(is.Number), ","))
		}
	}
	if len(filed) != 1 || !strings.Contains(filed[0], "af:untested") || !strings.Contains(filed[0], "af:from-01") {
		t.Errorf("the open item's issues, by labels: %v; want one, af:untested and af:from-01", filed)
	}

	l := f.ledgerLines(t)[0]
	gate, _ := l["gate"].(map[string]any)
	full, _ := gate["full"].(map[string]any)
	if l["outcome"] != "landed" || full["runs"] != 3.0 || l["open_items"] == nil {
		t.Errorf("ledger line %v", l)
	}
	if l["review_rounds"] != 2.0 || fmt.Sprint(l["binding_findings"]) != "[1 0]" || l["rework_rounds"] != 1.0 {
		t.Errorf("review_rounds %v, binding_findings %v, rework_rounds %v; want 2, [1 0], 1", l["review_rounds"], l["binding_findings"], l["rework_rounds"])
	}
	counted := func(kind string, calls, speca, specr, git, issue float64) map[string]any {
		return map[string]any{"kind": kind, "minutes": 1.0, "tool_calls": calls, "speca": speca, "specr": specr, "git": git, "issue": issue}
	}
	want := []any{counted("implement", 5, 1, 0, 2, 0), counted("review", 2, 0, 1, 0, 0), counted("rework", 1, 0, 0, 1, 0), counted("review", 0, 0, 0, 0, 0)}
	if !reflect.DeepEqual(l["sessions"], want) {
		t.Errorf("sessions %v;\nwant %v", l["sessions"], want)
	}
	matchesLedger(t, l)
}

// A package lands with a data-loss defect and an item awaiting a package
// that landed long ago: specrun relabels the item, stops without starting the
// next package, and starts it once the person closed the defect.
func TestMain_StopsOnADataLossDefectUntilItIsClosed(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "archive/00_old", "00", "done")
	f.addPackage(t, "01_a", "01", "pending")
	f.addPackage(t, "02_b", "02", "pending")
	defect := f.forge.add("01_a: lost write", "open", "af:defect", "af:severity-data-loss", "af:from-01")
	awaiting := f.forge.add("01_a: wire it in 00", "open", "af:awaits", "af:awaits-00", "af:from-01")
	f.plan(t, land(0))

	env, code, _ := runMain(t)
	s := env.Result.Stopped
	if code != 1 || s == nil || s.Reason != "serious defect" || len(s.Issues) != 1 || s.Issues[0].Number != defect {
		t.Fatalf("the first call: code %d, stopped %+v; want a stop naming #%d", code, s, defect)
	}
	if got := strings.Join(f.forge.labelsOf(awaiting), ","); got != "af:defect,af:from-01,af:severity-correctness" || len(f.forge.comments[awaiting]) != 1 {
		t.Errorf("the awaiting issue: %s, comments %q", got, f.forge.comments[awaiting])
	}
	if got := specDirs(f.starts(t)); strings.Join(got, ",") != ".specs/01_a" {
		t.Errorf("sessions %v; want 01 alone", got)
	}

	f.forge.issue(defect).State = "closed"
	if _, code, stderr := runMain(t, "--max", "1"); code != 0 {
		t.Fatalf("the second call: code %d\n%s", code, stderr)
	}
	if got := specDirs(f.starts(t)); strings.Join(got, ",") != ".specs/01_a,.specs/02_b" {
		t.Errorf("sessions %v; want 02 next", got)
	}
}

// specrun reconciles after a package: the session adopts an old issue and
// closes a resolved one, and specrun closes the deviation a person
// accepted, counts it all and lists the deviation still open.
func TestMain_ReconcilesAfterAPackage(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "archive/00_zero", "00", "done")
	f.addPackage(t, "01_a", "01", "pending")
	old := f.forge.add("00_zero: no caller", "open")
	resolved := f.forge.add("00_zero: wire the cache", "open", "af:awaits", "af:awaits-01", "af:from-00")
	accepted := f.forge.add("00_zero: kept the old order", "open", "af:deviation", "af:accepted", "af:from-00")
	f.forge.issue(accepted).Body = "Recorded in docs/adr/03-x.md."
	f.forge.add("00_zero: renamed a flag", "open", "af:deviation", "af:from-00")
	b, _ := json.Marshal(map[string]any{"runs": []any{land(0)}, "reconcile": []any{map[string]any{"forge": []any{
		map[string]any{"op": "add_labels", "issue": old, "labels": []string{"af:untested", "af:from-00"}},
		map[string]any{"op": "close", "issue": resolved},
	}}}})
	writeFile(t, f.script, string(b))

	env, code, stderr := runMain(t, "--reconcile-every", "1")
	if code != 0 {
		t.Fatalf("code %d\n%s", code, stderr)
	}
	if got := prompts(f.starts(t)); strings.Join(got, ",") != ".specs/01_a,reconcile" {
		t.Errorf("sessions %v; want the package, then a reconcile", got)
	}
	adopt, _ := filepath.Glob(filepath.Join(f.logDir(), "runs", "*", "*-adopt.json"))
	if len(adopt) != 1 {
		t.Fatalf("adopt files %v", adopt)
	}
	report := strings.TrimSuffix(adopt[0], "-adopt.json") + "-report.md"
	if want := "/af-impl --reconcile " + adopt[0] + " --report " + report; startsOf(f.starts(t), "reconcile")[0].prompt() != want {
		t.Errorf("the reconcile's prompt %q; want %q", startsOf(f.starts(t), "reconcile")[0].prompt(), want)
	}
	if b, _ := os.ReadFile(adopt[0]); strings.Count(string(b), `"number"`) != 1 || !strings.Contains(string(b), fmt.Sprintf(`"number": %d`, old)) {
		t.Errorf("the adopt file holds %s; want the one old issue", b)
	}
	if got := strings.Join(f.forge.labelsOf(old), ","); got != "af:from-00,af:untested" {
		t.Errorf("the adopted issue carries %s", got)
	}
	for _, w := range f.forge.writes() {
		if strings.Contains(w, fmt.Sprintf(" %d ", old)) || strings.HasSuffix(w, fmt.Sprintf(" %d", old)) {
			t.Errorf("specrun wrote to the adopted issue: %s", w)
		}
	}
	if f.forge.issue(accepted).State != "closed" || !strings.Contains(strings.Join(f.forge.comments[accepted], ""), "docs/adr/03-x.md") {
		t.Errorf("the accepted deviation: %s, %q", f.forge.issue(accepted).State, f.forge.comments[accepted])
	}
	lines := f.ledgerLines(t)
	if l := lines[len(lines)-1]; l["kind"] != "reconcile" || l["adopted"] != 1.0 || l["closed"] != 2.0 || l["settled"] != 1.0 {
		t.Errorf("the reconcile's line %v", l)
	}
	if len(env.Result.OpenDeviations) != 1 {
		t.Errorf("open deviations %+v; want one", env.Result.OpenDeviations)
	}
}

// After a reconcile a defect and an untested item are repaired, each on a
// merge of its own, before the next package.
func TestMain_RepairsADefectAndAnUntestedItemAfterAReconcile(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "archive/00_zero", "00", "done")
	f.addPackage(t, "01_a", "01", "pending")
	f.addPackage(t, "02_b", "02", "pending")
	item := f.forge.add("00_zero: the order is not tested", "open", "af:untested", "af:from-00")
	defect := f.forge.add("00_zero: the order is wrong", "open", "af:defect", "af:severity-correctness", "af:from-00")
	repairPlan(t, f, map[string]any{"merge": true, "outcome": "fixed", "close": true},
		map[string]any{"merge": true, "outcome": "already_fixed", "close": true})

	_, code, stderr := runMain(t, "--reconcile-every", "1", "--max", "2", "--repair-max", "5")
	if code != 0 {
		t.Fatalf("code %d\n%s", code, stderr)
	}
	want := []string{".specs/01_a", "reconcile", fmt.Sprint("repair ", defect), fmt.Sprint("repair ", item), ".specs/02_b"}
	if got := prompts(f.starts(t)); len(got) < 5 || strings.Join(got[:5], ",") != strings.Join(want, ",") {
		t.Errorf("sessions %v; want %v first", got, want)
	}
	for _, n := range []int{defect, item} {
		if f.forge.issue(n).State != "closed" {
			t.Errorf("issue #%d is %s; want closed", n, f.forge.issue(n).State)
		}
	}
	var got []string
	for _, l := range repairLines(f, t) {
		got = append(got, fmt.Sprint(l["subject"], ":", l["outcome"]))
	}
	if w := fmt.Sprintf("%d:fixed,%d:already_fixed", defect, item); strings.Join(got, ",") != w {
		t.Errorf("repair lines %v; want %s", got, w)
	}
	merges := git(t, f.root, "log", "--merges", "--format=%(trailers:key=AF-Run,valueonly)", "main")
	for _, n := range []int{defect, item} {
		if !strings.Contains(merges, fmt.Sprintf(`"issue":%d`, n)) {
			t.Errorf("no merge commit on main names repair #%d:\n%s", n, merges)
		}
	}
	if s := git(t, f.root, "status", "--porcelain"); s != "" || git(t, f.root, "branch", "--show-current") != "main" {
		t.Errorf("main is not checked out clean: %q", s)
	}
}

// An operator runs the loop with --strict-handoffs: a package that leaves an
// inbound handoff untaken is refused before any session, and once its plan
// takes the handoff it is started.
func TestMain_RefusesAPackageThatLeavesAHandoffUntakenUntilItsPlanTakesIt(t *testing.T) {
	f := handoffFixture(t, false)
	env, code, _ := runMain(t, "--strict-handoffs")
	if code != 1 || env.Result.Stopped == nil || !strings.Contains(env.Result.Stopped.Reason, "01:H-1") || len(f.starts(t)) != 0 {
		t.Fatalf("code %d, stopped %+v, sessions %v; want a stop naming 01:H-1 and no session", code, env.Result.Stopped, f.starts(t))
	}
	editJSON(t, filepath.Join(f.root, ".specs", "02_b", "tasks.json"), func(m map[string]any) {
		m["tasks"].([]any)[0].(map[string]any)["takes_handoffs"] = []any{"01:H-1"}
	})
	f.commit(t, "02 takes the handoff")
	git(t, f.root, "push", "-q")
	if _, code, stderr := runMain(t, "--strict-handoffs", "--max", "1"); code != 0 {
		t.Fatalf("code %d\n%s", code, stderr)
	}
	if got := specDirs(f.starts(t)); strings.Join(got, ",") != ".specs/02_b" {
		t.Errorf("sessions %v; want 02 started", got)
	}
}

// Run IDs sort by when the runs started, two runs a millisecond apart in the
// same second included, and a person can read the time off them.
func TestMain_RunIDsSortByWhenTheRunsStarted(t *testing.T) {
	start := time.Date(2026, 11, 16, 7, 37, 40, 0, time.UTC)
	for _, at := range []time.Duration{0, time.Millisecond, 42 * time.Millisecond, 999 * time.Millisecond, time.Second} {
		earlier, later := newRunID(start.Add(at)), newRunID(start.Add(at+time.Millisecond))
		if earlier >= later {
			t.Errorf("%v past the second: %q does not sort before %q, a millisecond later", at, earlier, later)
		}
	}
	if id := newRunID(start.Add(42 * time.Millisecond)); !regexp.MustCompile(`^20261116T073740Z-042[0-9a-f]$`).MatchString(id) {
		t.Errorf("run ID %q; want the time and the milliseconds", id)
	}
}

// Each run has a run ID: its sessions' files and its run.json, with the
// envelope it ended with, go in a directory of its own under runs/, its
// sessions are given the ID as SPECRUN_RUN_ID, and stderr and the envelope
// name it.
func TestMain_KeepsEachRunInADirectoryOfItsOwn(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.addPackage(t, "02_b", "02", "pending")
	f.plan(t, land(0))
	var ids []string
	for i := range 2 {
		env, code, stderr := runMain(t, "--max", "1")
		if code != 0 {
			t.Fatalf("run %d: code %d\n%s", i+1, code, stderr)
		}
		id := env.Result.RunID
		if !regexp.MustCompile(`^\d{8}T\d{6}Z-[0-9a-f]{4}$`).MatchString(id) || slices.Contains(ids, id) {
			t.Fatalf("run %d has the ID %q after %v", i+1, id, ids)
		}
		if want := filepath.Join(f.logDir(), "runs", id); env.Result.RunDir != want || !strings.Contains(stderr, "run "+id) {
			t.Errorf("run %d: run_dir %q; want %q, named on stderr:\n%s", i+1, env.Result.RunDir, want, stderr)
		}
		var rec struct {
			RunID    string         `json:"run_id"`
			EndedAt  string         `json:"ended_at"`
			Settings map[string]any `json:"settings"`
			Envelope map[string]any `json:"envelope"`
		}
		b, err := os.ReadFile(filepath.Join(env.Result.RunDir, "run.json"))
		if err != nil || json.Unmarshal(b, &rec) != nil {
			t.Fatalf("run %d: run.json %v\n%s", i+1, err, b)
		}
		if rec.RunID != id || rec.EndedAt == "" || rec.Settings["max"] != float64(1) || rec.Envelope["summary"] != env.Summary {
			t.Errorf("run %d: run.json %s", i+1, b)
		}
		ids = append(ids, id)
	}
	if got := f.runDirs(t); len(got) != 2 || filepath.Base(got[0]) != ids[0] || filepath.Base(got[1]) != ids[1] {
		t.Errorf("runs %v; want %v, oldest first", got, ids)
	}
	for i, name := range []string{"0001-implement-01_a.jsonl", "0002-implement-02_b.jsonl"} {
		if got := f.stepFile(t, name); filepath.Base(filepath.Dir(got)) != ids[i] {
			t.Errorf("%s is at %q; want it in run %s", name, got, ids[i])
		}
	}
	starts := startsOf(f.starts(t), "implement")
	if starts[0].RunID != ids[0] || starts[1].RunID != ids[1] {
		t.Errorf("the sessions were given SPECRUN_RUN_ID %q and %q; want %v", starts[0].RunID, starts[1].RunID, ids)
	}
}

// An operator's loop refuses a landing whose evidence does not hold. The
// session implements a package that requires evidence with the real speca,
// closes one task with --force and pushes its work branch; specrun merges
// it, has speca verify the evidence on the merged tree, and with no rework
// round left stops, naming the task, with nothing recorded as landed. Once
// the task is closed on evidence, the next run records the landing with its
// verdict.
func TestMain_RefusesALandingWhoseEvidenceDoesNotHold(t *testing.T) {
	if testing.Short() {
		t.Skip("-short: the evidence runs go test")
	}
	f := newFixture(t)
	f.setenv("PATH", specaBin(t)+string(os.PathListSeparator)+os.Getenv("PATH"))
	f.setenv("GOCACHE", goCache)
	writeFile(t, filepath.Join(f.root, "go.mod"), "module example.com/calc\n\ngo 1.27\n")
	mustMkdir(t, filepath.Join(f.root, "calc"))
	writeFile(t, filepath.Join(f.root, "calc", "calc.go"), "package calc\n\n// Add adds.\nfunc Add(a, b int) int { return 0 }\n")
	writeFile(t, filepath.Join(f.root, "calc", "calc_test.go"), `package calc

import "testing"

func TestAdd(t *testing.T) {
	if got := Add(2, 3); got != 5 {
		t.Fatalf("Add(2, 3) = %d; want 5", got)
	}
}
`)
	// The evidence is what this test is about: the full gate of each
	// landing builds the module, and leaves the tests to the evidence check.
	dir := f.addPackage(t, "01_a", "01", "pending")
	cheapGate(t, f, dir)
	f.requireEvidence(t, dir)

	covers := func(reason string, ids ...string) string { return evidenceFile(t, f, "./calc:TestAdd", reason, ids...) }
	session := filepath.Join(f.scratch, "implement.sh")
	writeFile(t, session, `set -e
pkg="$1"
export GIT_AUTHOR_NAME=Session GIT_AUTHOR_EMAIL=session@example.com GIT_COMMITTER_NAME=Session GIT_COMMITTER_EMAIL=session@example.com
speca "$pkg" --task 1 --state in_progress > /dev/null
speca "$pkg" --task 1 --evidence '`+covers("", "REQ-1.1", "REQ-1.2", "REQ-1.3")+`' > /dev/null
printf 'package calc\n\n// Add adds.\nfunc Add(a, b int) int { return a + b }\n' > calc/calc.go
speca "$pkg" --task 1 --state done > /dev/null
speca "$pkg" --task 2 --state in_progress > /dev/null
speca "$pkg" --task 2 --state done --force > /dev/null
speca "$pkg" --task 3 --state in_progress > /dev/null
speca "$pkg" --task 3 --evidence '`+covers("", "PATH-1")+`' > /dev/null
speca "$pkg" --task 3 --state done > /dev/null
git add -A
git commit -q -m "feat: implement 01_a"
git push -q -u origin HEAD
`)
	// Taken up again, af-impl finds every task done and goes on to its
	// result.
	f.plan(t, implementing(0, map[string]any{}, "script:"+session), implementing(0, map[string]any{}))

	env, code, stderr := runMain(t, "--rework-rounds", "0")
	r := env.Result
	if code != 1 || r == nil || r.Stopped == nil || r.Stopped.Reason != "review unresolved" || !strings.Contains(r.Stopped.Detail, "task 2") {
		t.Fatalf("code %d, result %+v, error %+v; want a stop: review unresolved, naming task 2\n%s", code, r, env.Error, stderr)
	}
	if strings.Contains(r.Stopped.Detail, "TestAdd") {
		t.Errorf("the stop says %q; want the forced task alone, the tests of the others passing", r.Stopped.Detail)
	}
	if lines := f.landedLines(t); len(lines) != 0 {
		t.Fatalf("landed lines %v; want none", lines)
	}

	// The task is closed again on the work branch, this time on evidence.
	git(t, f.root, "switch", "-q", "specrun/01_a")
	f.speca(t, ".specs/01_a", "--task", "2", "--state", "pending")
	f.speca(t, ".specs/01_a", "--task", "2", "--state", "in_progress")
	f.speca(t, ".specs/01_a", "--task", "2", "--evidence", covers("the behaviour came with the close that was forced", "REQ-2.1", "REQ-2.2"))
	f.speca(t, ".specs/01_a", "--task", "2", "--state", "done")
	f.commit(t, "fix: close task 2 on its evidence")
	git(t, f.root, "push", "-q")
	git(t, f.root, "switch", "-q", "main")

	env, code, stderr = runMain(t)
	lines := f.landedLines(t)
	if code != 0 || len(lines) != 1 || lines[0]["subject"] != "01_a" || lines[0]["evidence"] != "pass" {
		t.Fatalf("code %d, landed lines %v, error %+v; want 01_a landed with evidence pass\n%s", code, lines, env.Error, stderr)
	}

	// A later package closes its own tasks on real evidence and deletes the
	// test the earlier package's evidence names: its landing finds that.
	later := f.addPackage(t, "02_b", "02", "pending", "01")
	cheapGate(t, f, later)
	f.requireEvidence(t, later)
	script := laterSessionDeletingTestAdd(t, f)
	f.plan(t, implementing(0, map[string]any{}, "script:"+script))

	env, code, stderr = runMain(t, "--rework-rounds", "0")
	r = env.Result
	if code != 1 || r == nil || r.Stopped == nil || r.Stopped.Reason != "review unresolved" ||
		!strings.Contains(r.Stopped.Detail, ".specs/01_a: ./calc:TestAdd is missing") {
		t.Fatalf("code %d, result %+v, error %+v; want a stop: review unresolved, naming 01_a's TestAdd missing\n%s", code, r, env.Error, stderr)
	}
	for _, line := range f.landedLines(t) {
		if line["subject"] == "02_b" {
			t.Errorf("02_b was recorded landed: %v", line)
		}
	}
}

// cheapGate gives the package in dir a full gate that builds the module and
// runs no test, and commits it.
func cheapGate(t *testing.T, f *fixture, dir string) {
	t.Helper()
	editJSON(t, filepath.Join(dir, "tasks.json"), func(m map[string]any) {
		m["test_commands"] = map[string]any{"linter": "go build ./...", "all_tests": "go build ./..."}
	})
	f.commit(t, "a cheap gate for "+filepath.Base(dir))
	git(t, f.root, "push", "-q")
}

// laterSessionDeletingTestAdd writes the script of a session that
// implements 02_b on Sub, closing its tasks on real evidence, deletes the
// test 01_a's evidence names, and pushes its work branch; it returns the
// script's path.
func laterSessionDeletingTestAdd(t *testing.T, f *fixture) string {
	t.Helper()
	covers := func(reason string, ids ...string) string { return evidenceFile(t, f, "./calc:TestSub", reason, ids...) }
	later := filepath.Join(f.scratch, "implement-later.sh")
	writeFile(t, later, `set -e
pkg="$1"
export GIT_AUTHOR_NAME=Session GIT_AUTHOR_EMAIL=session@example.com GIT_COMMITTER_NAME=Session GIT_COMMITTER_EMAIL=session@example.com
printf 'package calc\n\n// Sub subtracts.\nfunc Sub(a, b int) int { return 0 }\n' > calc/sub.go
printf 'package calc\n\nimport "testing"\n\nfunc TestSub(t *testing.T) {\n\tif got := Sub(5, 3); got != 2 {\n\t\tt.Fatalf("Sub(5, 3) = %%d; want 2", got)\n\t}\n}\n' > calc/sub_test.go
speca "$pkg" --task 1 --state in_progress > /dev/null
speca "$pkg" --task 1 --evidence '`+covers("", "REQ-1.1", "REQ-1.2", "REQ-1.3")+`' > /dev/null
printf 'package calc\n\n// Sub subtracts.\nfunc Sub(a, b int) int { return a - b }\n' > calc/sub.go
speca "$pkg" --task 1 --state done > /dev/null
speca "$pkg" --task 2 --state in_progress > /dev/null
speca "$pkg" --task 2 --evidence '`+covers("Sub came with task 1", "REQ-2.1", "REQ-2.2")+`' > /dev/null
speca "$pkg" --task 2 --state done > /dev/null
speca "$pkg" --task 3 --state in_progress > /dev/null
speca "$pkg" --task 3 --evidence '`+covers("", "PATH-1")+`' > /dev/null
speca "$pkg" --task 3 --state done > /dev/null
git rm -q calc/calc_test.go
git add -A
git commit -q -m "feat: implement 02_b"
git push -q -u origin HEAD
`)
	return later
}

// evidenceFile writes an evidence file that maps each id to the test,
// exempt with the reason when it is not "", and returns its path.
func evidenceFile(t *testing.T, f *fixture, test, reason string, ids ...string) string {
	t.Helper()
	var entries []map[string]any
	for _, id := range ids {
		e := map[string]any{"covers": id, "tests": []string{test}}
		if reason != "" {
			e["no_red"] = reason
		}
		entries = append(entries, e)
	}
	b, err := json.Marshal(map[string]any{"evidence": entries})
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.CreateTemp(f.scratch, "evidence-*.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return file.Name()
}
