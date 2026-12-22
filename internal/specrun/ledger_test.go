package specrun

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Every step adds one ledger line with the run that wrote it, its kind,
// subject, times, wall minutes and outcome, and the session_id of its claude
// stream when the stream gave one.
func TestLedger_HasOneLinePerStep(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.addPackage(t, "02_b", "02", "pending")
	f.addPackage(t, "03_c", "03", "pending")
	f.stubClock(time.Minute)
	landing := land(0)
	landing["session_id"] = "sess-1"
	f.plan(t, landing, map[string]any{"events": 1}, map[string]any{"events": 1, "silence_s": 30})
	runMain(t)                     // 01 lands, 02 changes nothing and stops
	runMain(t, "--stall", "300ms") // 02 again, and it stalls
	lines := f.ledgerLines(t)
	if got := outcomes(lines); strings.Join(got, ",") != "landed,stopped,stalled" {
		t.Fatalf("outcomes %v", got)
	}
	for i, l := range lines {
		for _, k := range []string{"kind", "subject", "started_at", "ended_at", "wall_minutes", "outcome"} {
			if _, ok := l[k]; !ok {
				t.Errorf("line %d has no %s: %v", i+1, k, l)
			}
		}
		start, err1 := time.Parse(time.RFC3339, fmt.Sprint(l["started_at"]))
		end, err2 := time.Parse(time.RFC3339, fmt.Sprint(l["ended_at"]))
		if err1 != nil || err2 != nil {
			t.Fatalf("line %d times: %v %v", i+1, err1, err2)
		}
		// The clock moves a minute each time it is read, and a step reads it
		// at its start and at its end.
		if got := l["wall_minutes"].(float64); got != end.Sub(start).Minutes() || got != 1 {
			t.Errorf("line %d wall_minutes %v; want the clock's 1 minute", i+1, got)
		}
	}
	if lines[0]["kind"] != "implement" || lines[0]["subject"] != "01_a" || lines[2]["subject"] != "02_b" {
		t.Errorf("kinds and subjects %v", lines)
	}
	if lines[0]["run_id"] == nil || lines[0]["run_id"] != lines[1]["run_id"] || lines[2]["run_id"] == lines[0]["run_id"] {
		t.Errorf("run IDs %v, %v, %v; want the first two steps' run, then the second run's", lines[0]["run_id"], lines[1]["run_id"], lines[2]["run_id"])
	}
	if lines[0]["claude_session_id"] != "sess-1" || lines[1]["claude_session_id"] != nil {
		t.Errorf("claude session IDs %v, %v; want sess-1, then none", lines[0]["claude_session_id"], lines[1]["claude_session_id"])
	}
}

// A landed package that took more than twice the median of the packages that
// landed before it is called out; stopped and stalled steps are no part of the
// median.
func TestLedger_CallsOutAPackageThatTookTwiceTheMedian(t *testing.T) {
	landed := func(minutes ...float64) []ledgerLine {
		var out []ledgerLine
		for _, m := range minutes {
			out = append(out, ledgerLine{Kind: kindImplement, Outcome: outcomeLanded, WallMinutes: m})
		}
		return out
	}
	for name, tc := range map[string]struct {
		earlier []ledgerLine
		minutes float64
		warn    bool
		median  float64
	}{
		"none before":     {nil, 50, false, 0},
		"more than twice": {landed(20), 41, true, 20},
		"exactly twice":   {landed(20), 40, false, 20},
		"an odd count":    {landed(20, 30, 100), 61, true, 30},
		"an even count":   {landed(20, 30), 51, true, 25},
		"stopped and stalled out": {append(landed(20), ledgerLine{Kind: kindImplement, Outcome: outcomeStopped, WallMinutes: 1},
			ledgerLine{Kind: kindImplement, Outcome: outcomeStalled, WallMinutes: 1}), 41, true, 20},
	} {
		t.Run(name, func(t *testing.T) {
			median, warn := slowerThanUsual(tc.earlier, tc.minutes)
			if warn != tc.warn || (warn && median != tc.median) {
				t.Errorf("slowerThanUsual = %v, %v; want %v, %v", median, warn, tc.median, tc.warn)
			}
		})
	}
}

// After a landed step, stderr has the ledger line in short form, and the
// warning when the package took more than twice the median.
func TestLedger_IsPrintedOnStderrWithItsWarning(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	writeFile(t, filepath.Join(f.logDir(), "ledger.jsonl"),
		`{"kind":"implement","subject":"00_x","started_at":"2026-11-12T08:00:00Z","ended_at":"2026-11-12T08:00:30Z","wall_minutes":0.5,"outcome":"landed"}`+"\n")
	f.stubClock(2 * time.Minute) // a step of two minutes, four times the median
	f.plan(t, land(0))
	_, code, stderr := runMain(t)
	if code != 0 {
		t.Fatalf("code %d\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "0002-implement-01_a landed in") {
		t.Errorf("stderr has no short ledger line:\n%s", stderr)
	}
	if !strings.Contains(stderr, "warning: 01_a took") || !strings.Contains(stderr, "median of 0.5") {
		t.Errorf("stderr has no warning:\n%s", stderr)
	}
}

// --ledger prints the ledger as a table with the run of each step, skipping
// a line that does not parse, and starts nothing; --run keeps one run's
// steps, each with its number in the whole ledger.
func TestLedger_PrintsTheLedgerAsATable(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	var stdout, stderr bytes.Buffer
	if code := runOn(f.host(), []string{"--ledger"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "no step is recorded") {
		t.Errorf("with no ledger: code %d, stdout %q", code, stdout.String())
	}
	line := func(run, subject, outcome string) string {
		return `{"run_id":"` + run + `","kind":"implement","subject":"` + subject + `","started_at":"2026-11-12T08:00:00Z","ended_at":"2026-11-12T08:12:00Z","wall_minutes":12,"outcome":"` + outcome + `"}` + "\n"
	}
	writeFile(t, filepath.Join(f.logDir(), "ledger.jsonl"),
		line("", "01_a", "landed")+"not json\n"+line("20261112T080000Z-aaaa", "02_b", "stopped")+line("20261112T090000Z-bbbb", "02_b", "stalled"))
	table := func(argv ...string) []string {
		t.Helper()
		stdout.Reset()
		if code := runOn(f.host(), argv, &stdout, &stderr); code != 0 {
			t.Fatalf("%v: code %d", argv, code)
		}
		return strings.Split(strings.TrimSpace(stdout.String()), "\n")
	}
	rows := table("--ledger")
	if len(rows) != 4 || !strings.Contains(rows[0], "RUN") || !strings.Contains(rows[0], "OUTCOME") ||
		!strings.Contains(rows[1], "0001  -") || !strings.Contains(rows[3], "20261112T090000Z-bbbb") || !strings.Contains(rows[3], "stalled") {
		t.Errorf("table:\n%s", stdout.String())
	}
	if rows := table("--ledger", "--run", "20261112T080000Z-aaaa"); len(rows) != 2 || !strings.HasPrefix(rows[1], "0002") || !strings.Contains(rows[1], "stopped") {
		t.Errorf("one run's table:\n%s", stdout.String())
	}
	if rows := table("--ledger", "--run", "20261112T100000Z-cccc"); len(rows) != 1 || !strings.Contains(rows[0], "no step of run 20261112T100000Z-cccc") {
		t.Errorf("an unknown run's table:\n%s", stdout.String())
	}
	if len(f.starts(t)) != 0 || exists(filepath.Join(f.state, "agent-fox", "specrun")) {
		t.Error("--ledger started a session or wrote state")
	}
	if exists(filepath.Join(f.logDir(), "runs")) {
		t.Error("--ledger started a run")
	}
}

// landWith is a plan for an implementing session whose result holds run,
// the AF-Run trailer's object, as JSON.
func landWith(t *testing.T, run string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(run), &v); err != nil {
		t.Fatal(err)
	}
	return implementing(0, map[string]any{"run": v}, "done", "push")
}

// The run object of a landed package's result goes into its merge commit's
// AF-Run trailer, and from there into its ledger line, its gate and
// open-item counts into the short form.
func TestLedger_ReadsTheTrailerOfTheMergeCommit(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	f.plan(t, landWith(t, `{"gate":{"full":{"runs":3,"seconds":412.5,"reused":1},"task":{"runs":9,"seconds":95,"reused":0},"baseline_full_seconds":130.2,"last_full_seconds":141},"open_items":{"opened":{"awaits":1,"defect:minor":2},"closed":{},"passed_on":{},"reclassified":{}}}`))
	env, code, stderr := runMain(t, "--max", "1")
	if code != 0 || len(env.Warnings) != 0 {
		t.Fatalf("code %d, warnings %+v\n%s", code, env.Warnings, stderr)
	}
	l := f.ledgerLines(t)[0]
	gate, _ := l["gate"].(map[string]any)
	full, _ := gate["full"].(map[string]any)
	items, _ := l["open_items"].(map[string]any)
	opened, _ := items["opened"].(map[string]any)
	if full["runs"] != 3.0 || opened["defect:minor"] != 2.0 {
		t.Errorf("ledger line %v", l)
	}
	for _, want := range []string{"3 full", "412.5", "1 reused", "3 opened"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr does not say %q:\n%s", want, stderr)
		}
	}
}

// A package an older specrun's session merged itself, with no trailer or
// one that is not a JSON object, is recorded landed when the step is taken
// up, with a warning naming the merge commit.
func TestLedger_WarnsWhenTheTrailerIsMissing(t *testing.T) {
	for name, trailer := range map[string]string{"no trailer": "", "not json": "AF-Run: not json", "an array": "AF-Run: [1]"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addPackage(t, "01_a", "01", "pending")
			f.writeState(t, ".specs/01_a", git(t, f.root, "rev-parse", "HEAD"), 0)
			git(t, f.root, "switch", "-q", "-c", "feature/01-a")
			done(t, f, "01_a")
			git(t, f.root, "switch", "-q", "main")
			message := []string{"merge", "-q", "--no-ff", "-m", "merge 01"}
			if trailer != "" {
				message = append(message, "-m", trailer)
			}
			git(t, f.root, append(message, "feature/01-a")...)
			git(t, f.root, "push", "-q")
			env, code, stderr := runMain(t)
			if code != 0 {
				t.Fatalf("code %d, result %+v\n%s", code, env.Result, stderr)
			}
			l := f.ledgerLines(t)[0]
			_, hasGate := l["gate"]
			_, hasItems := l["open_items"]
			if l["outcome"] != "landed" || hasGate || hasItems {
				t.Errorf("ledger line %v", l)
			}
			var codes []string
			for _, w := range env.Warnings {
				codes = append(codes, string(w.Code))
			}
			if strings.Join(codes, ",") != "trailer_missing" {
				t.Errorf("warnings %v; want trailer_missing", codes)
			} else if head := git(t, f.root, "rev-parse", "main"); !strings.Contains(env.Warnings[0].Message, head) {
				t.Errorf("warning %q does not name the merge commit %s", env.Warnings[0].Message, head)
			}
		})
	}
}

// Someone reads the logs with a tool of their own, written against the
// published schemas: every ledger line and every run.json of a run that
// lands packages, reconciles and repairs matches its schema.
func TestLedger_AndTheRunRecordMatchTheirSchemas(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "archive/00_zero", "00", "done")
	f.addPackage(t, "01_a", "01", "pending")
	f.addPackage(t, "02_b", "02", "pending")
	f.forge.add("00_zero: the order is not tested", "open", "af:untested", "af:from-00")
	f.forge.add("00_zero: the order is wrong", "open", "af:defect", "af:severity-correctness", "af:from-00")
	repairPlan(t, f, map[string]any{"merge": true, "outcome": "fixed", "close": true},
		map[string]any{"merge": true, "outcome": "already_fixed", "close": true})
	f.fakeSpeca(t, f.answering(t, flakyIn([2]string{".specs/01_a", "./a:TestX"})))
	if _, code, stderr := runMain(t, "--reconcile-every", "1", "--max", "2", "--repair-max", "5"); code != 0 {
		t.Fatalf("code %d\n%s", code, stderr)
	}
	if lines := f.landedLines(t); len(lines) == 0 || lines[0]["flaky_tests"] == nil {
		t.Errorf("landed lines %v; want one with flaky tests", lines)
	}

	c := jsonschema.NewCompiler()
	c.AssertFormat()
	matches := func(schema, name string, doc []byte) {
		t.Helper()
		s, err := c.Compile(filepath.Join(schemaDir, schema))
		if err != nil {
			t.Fatal(err)
		}
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := s.Validate(v); err != nil {
			t.Errorf("%s does not match %s: %v\n%s", name, schema, err, doc)
		}
	}
	ledger, err := os.ReadFile(filepath.Join(f.logDir(), "ledger.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(ledger), []byte("\n"))
	if len(lines) < 5 {
		t.Fatalf("%d ledger lines; want the two packages, a reconcile and the two repairs:\n%s", len(lines), ledger)
	}
	for i, line := range lines {
		matches("specrun-ledger.v1.json", fmt.Sprintf("ledger line %d", i+1), line)
	}
	for _, dir := range f.runDirs(t) {
		record, err := os.ReadFile(filepath.Join(dir, "run.json"))
		if err != nil {
			t.Fatal(err)
		}
		matches("specrun-run.v1.json", filepath.Join(filepath.Base(dir), "run.json"), record)
	}
}

// --ledger prints a ledger that is still under the directory's name.
func TestLedger_ReadsALedgerNamedForTheDirectoryAlone(t *testing.T) {
	f := newFixture(t)
	f.addPackage(t, "01_a", "01", "pending")
	old := filepath.Join(f.cache, "agent-fox", "specrun", filepath.Base(f.root))
	writeFile(t, filepath.Join(old, "ledger.jsonl"),
		`{"run_id":"20261112T080000Z-aaaa","kind":"implement","subject":"01_a","started_at":"2026-11-12T08:00:00Z","ended_at":"2026-11-12T08:12:00Z","wall_minutes":12,"outcome":"landed"}`+"\n")
	var stdout, stderr bytes.Buffer
	if code := runOn(f.host(), []string{"--ledger"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "20261112T080000Z-aaaa") {
		t.Errorf("code %d, stdout %q; want the step recorded under the old name", code, stdout.String())
	}
	if !exists(old) || exists(f.logDir()) {
		t.Error("--ledger moved the log directory; it writes nothing")
	}
}
