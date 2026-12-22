package specrun

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/agent-fox-dev/aflib/envelope"
	"github.com/agent-fox-dev/aflib/issuex"
	"github.com/agent-fox-dev/spec/afspec"
)

// example is the worked example of format v3 the fixture's packages copy, by
// an absolute path.
var example, _ = filepath.Abs(filepath.Join("..", "..", "afspec", "testdata", "v3_example"))

// schemaDir is the directory of the published JSON Schemas, by an absolute
// path.
var schemaDir, _ = filepath.Abs(filepath.Join("..", "..", "specification", "schemas"))

// moduleDir is this package's directory, goCache the build cache of the go
// tool and goModCache its module cache, all read before TestMain gives the
// process a HOME of its own: a build under that HOME would find neither, and
// compile every dependency again.
var (
	moduleDir, _ = os.Getwd()
	goCache      = goEnv("GOCACHE")
	goModCache   = goEnv("GOMODCACHE")
)

// goEnv is the value the go tool gives one of its settings.
func goEnv(name string) string {
	out, _ := exec.Command("go", "env", name).Output()
	return strings.TrimSpace(string(out))
}

// realSpeca is the speca command, built once for the tests that run it.
var realSpeca struct {
	once sync.Once
	dir  string
	err  error
}

// specaBin is the directory that holds the built speca.
func specaBin(t *testing.T) string {
	t.Helper()
	realSpeca.once.Do(func() {
		if realSpeca.dir, realSpeca.err = os.MkdirTemp("", "specrun-real-speca"); realSpeca.err != nil {
			return
		}
		cmd := exec.Command("go", "build", "-o", filepath.Join(realSpeca.dir, "speca"), "github.com/agent-fox-dev/spec/cmd/speca")
		cmd.Dir, cmd.Env = moduleDir, append(os.Environ(), "GOCACHE="+goCache, "GOMODCACHE="+goModCache)
		if out, err := cmd.CombinedOutput(); err != nil {
			realSpeca.err = fmt.Errorf("building speca: %v\n%s", err, out)
		}
	})
	if realSpeca.err != nil {
		t.Fatal(realSpeca.err)
	}
	return realSpeca.dir
}

// fakeClaude is the fake claude, built once per run of the package's tests.
var fakeClaude struct {
	once sync.Once
	dir  string
	err  error
}

// buildFakeClaude builds the fake claude into a directory of its own.
func buildFakeClaude() {
	if fakeClaude.dir, fakeClaude.err = os.MkdirTemp("", "specrun-fake-claude"); fakeClaude.err != nil {
		return
	}
	out, err := exec.Command("go", "build", "-o", filepath.Join(fakeClaude.dir, "claude"),
		"github.com/agent-fox-dev/spec/internal/specrun/testdata/fakeclaude").CombinedOutput()
	if err != nil {
		fakeClaude.err = fmt.Errorf("building the fake claude: %v\n%s", err, out)
	}
}

// fakeBin is the directory of the fake claude, which TestMain built.
func fakeBin(t *testing.T) string {
	t.Helper()
	if fakeClaude.err != nil || fakeClaude.dir == "" {
		t.Fatalf("the fake claude was not built: %v", fakeClaude.err)
	}
	return fakeClaude.dir
}

// TestMain builds the fake claude, puts it first on PATH and gives the test
// process an empty HOME, as its working directory too, so that no git a test
// starts reads the user's configuration and nothing runs in this repository. Every fixture's specrun runs on a host of its own (see
// fixture.host), so the fixture tests run side by side.
func TestMain(m *testing.M) {
	code := func() int {
		home, err := os.MkdirTemp("", "specrun-test-home")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer os.RemoveAll(home)
		fakeClaude.once.Do(buildFakeClaude)
		if fakeClaude.err != nil {
			fmt.Fprintln(os.Stderr, fakeClaude.err)
			return 1
		}
		_ = os.Setenv("PATH", fakeClaude.dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		_ = os.Setenv("HOME", home)
		// No git a test starts runs maintenance or gc in the background:
		// they cost processes and repositories this small never need them.
		// specrun commits its merges with the identity the user's git
		// configuration gives, which the empty HOME does not hold.
		for k, v := range map[string]string{"GIT_CONFIG_COUNT": "5",
			"GIT_CONFIG_KEY_0": "maintenance.auto", "GIT_CONFIG_VALUE_0": "false",
			"GIT_CONFIG_KEY_1": "gc.auto", "GIT_CONFIG_VALUE_1": "0",
			"GIT_CONFIG_KEY_2": "user.name", "GIT_CONFIG_VALUE_2": "Specrun Test",
			"GIT_CONFIG_KEY_3": "user.email", "GIT_CONFIG_VALUE_3": "specrun@example.com",
			"GIT_CONFIG_KEY_4": "commit.gpgsign", "GIT_CONFIG_VALUE_4": "false"} {
			_ = os.Setenv(k, v)
		}
		// A run that is given the process's own host by mistake finds no
		// repository and no token, instead of the developer's.
		for _, v := range []string{"GITHUB_TOKEN", "GH_TOKEN", "GITLAB_TOKEN"} {
			_ = os.Unsetenv(v)
		}
		if err := os.Chdir(home); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return m.Run()
	}()
	for _, dir := range []string{fakeClaude.dir, template.dir, realSpeca.dir} {
		if dir != "" {
			_ = os.RemoveAll(dir)
		}
	}
	os.Exit(code)
}

// fixture is a repository with a bare origin and a branch main, holding
// packages under .specs, with HOME, XDG_STATE_HOME and XDG_CACHE_HOME of its
// own and the fake claude first on PATH. The test's working directory is the
// repository.
type fixture struct {
	root, origin, home, state, cache string
	record                           string // what the fake claude was started with, one line per start
	script                           string // the fake claude's plan
	scratch                          string // a directory for the test's own files
	forge                            *memForge
	// env is the variables the fixture's specrun and its sessions see over
	// the test process's own, and newForge how its specrun makes its forge.
	env      map[string]string
	newForge func(root string) (issuex.Client, issuex.Repo, error)
	// now is the clock of the fixture's specrun, and builtSkill the skill
	// hash it was built with.
	now        func() time.Time
	builtSkill string
	// baseWatch is how often its specrun checks the base branch while a
	// session runs; never when 0, as for every test that does not ask.
	baseWatch time.Duration
	// evidenceLimit is how long its specrun waits for speca to verify a
	// package's evidence; the host's own limit when 0.
	evidenceLimit time.Duration
}

// template is a bare origin and its clone on a branch main with one commit
// pushed, origin/HEAD set, made once for every fixture to copy.
var template struct {
	once sync.Once
	dir  string
	err  error
}

// fixtureTemplate makes the template the first time it is asked for, and
// returns its directory.
func fixtureTemplate(t *testing.T) string {
	t.Helper()
	template.once.Do(func() {
		if template.dir, template.err = os.MkdirTemp("", "specrun-fixture"); template.err != nil {
			return
		}
		origin, repo := filepath.Join(template.dir, "origin.git"), filepath.Join(template.dir, "repo")
		steps := [][]string{{"init", "-q", "--bare", "-b", "main", origin}, {"clone", "-q", origin, repo}}
		for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "base"}, {"push", "-q", "-u", "origin", "main"},
			{"remote", "set-head", "origin", "main"}} {
			steps = append(steps, append([]string{"-C", repo}, args...))
		}
		for i, args := range steps {
			if i == 2 {
				if template.err = os.WriteFile(filepath.Join(repo, "README.md"), []byte("fixture\n"), 0o644); template.err != nil {
					return
				}
			}
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
				template.err = fmt.Errorf("git %s: %v\n%s", strings.Join(args, " "), err, out)
				return
			}
		}
	})
	if template.err != nil {
		t.Fatal(template.err)
	}
	return template.dir
}

// fixtures maps a test to its fixture, so that runMain finds the host of the
// test's run.
var fixtures sync.Map

// specrunVars are the variables of the test process that no fixture's
// specrun sees: its settings, and the tokens of the real forge.
var specrunVars = []string{"SPECRUN_", "AF_SPEC_DIR=", "GITHUB_TOKEN=", "GH_TOKEN=", "GITLAB_TOKEN=", "GITHUB_API_URL=", "GITLAB_API_URL="}

// setenv sets a variable the fixture's specrun and its sessions see.
func (f *fixture) setenv(name, value string) { f.env[name] = value }

// host is the host the fixture's specrun runs on: the repository as its
// working directory, the test process's environment without specrun's own
// settings, with the fixture's variables over it, and the fixture's forge.
func (f *fixture) host() host {
	var env []string
	for _, kv := range os.Environ() {
		if !slices.ContainsFunc(specrunVars, func(p string) bool { return strings.HasPrefix(kv, p) }) {
			env = append(env, kv)
		}
	}
	for k, v := range f.env {
		env = append(env, k+"="+v)
	}
	return host{dir: f.root, env: env, newForge: f.newForge, now: f.now, builtSkill: f.builtSkill, baseWatch: f.baseWatch,
		evidenceLimit: f.evidenceLimit}
}

// newFixture is the fixture of a test that runs side by side with the
// others: it calls t.Parallel.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	if _, again := parallel.LoadOrStore(t, true); !again {
		t.Parallel()
	}
	return setUpFixture(t)
}

// parallel holds the tests that called t.Parallel, which a test may call once.
var parallel sync.Map

// newSerialFixture is the fixture of a test that changes something every run
// reads, the process's variables or its signals, and so runs alone.
func newSerialFixture(t *testing.T) *fixture {
	t.Helper()
	return setUpFixture(t)
}

func setUpFixture(t *testing.T) *fixture {
	t.Helper()
	base := t.TempDir()
	f := &fixture{root: filepath.Join(base, "repo"), origin: filepath.Join(base, "origin.git"),
		home: filepath.Join(base, "home"), state: filepath.Join(base, "state"), cache: filepath.Join(base, "cache"),
		scratch: filepath.Join(base, "scratch")}
	for _, d := range []string{f.home, f.state, f.cache, f.scratch} {
		mustMkdir(t, d)
	}
	f.record, f.script = filepath.Join(f.scratch, "record.jsonl"), filepath.Join(f.scratch, "script.json")
	f.now = time.Now
	f.forge = newMemForge()
	f.forge.starts = func() int { return len(f.starts(t)) }
	f.forge.actions = filepath.Join(f.scratch, "forge-actions.jsonl")
	f.newForge = func(string) (issuex.Client, issuex.Repo, error) {
		return f.forge, issuex.Repo{Owner: "acme", Name: "widgets"}, nil
	}
	f.env = map[string]string{
		"HOME": f.home, "XDG_STATE_HOME": f.state, "XDG_CACHE_HOME": f.cache,
		"SPECRUN_FAKE_RECORD": f.record, "SPECRUN_FAKE_SCRIPT": f.script, "SPECRUN_FAKE_FORGE": f.forge.actions,
		// A reconcile repairs nothing unless a test asks it to, with
		// --repair-max: the defects and untested items the other tests
		// leave are theirs.
		"SPECRUN_REPAIR_MAX": "0",
	}
	// A copy of the template, its clone pointed at its own origin, costs one
	// git process where making it costs seven.
	tmpl := fixtureTemplate(t)
	for _, d := range []string{"origin.git", "repo"} {
		if err := os.CopyFS(filepath.Join(base, d), os.DirFS(filepath.Join(tmpl, d))); err != nil {
			t.Fatal(err)
		}
	}
	git(t, f.root, "remote", "set-url", "origin", f.origin)
	// Every landing has speca check the evidence of every package: the
	// fixture's packages require none until a test says otherwise.
	f.fakeSpeca(t, f.answering(t, noneRequired))
	fixtures.Store(t, f)
	t.Cleanup(func() { fixtures.Delete(t) })
	return f
}

// addPackage copies the v3 example into .specs/dirName as the package id,
// depending on deps, with every task in state, and commits and pushes it.
func (f *fixture) addPackage(t *testing.T, dirName, id, state string, deps ...string) string {
	t.Helper()
	dir := filepath.Join(f.root, ".specs", dirName)
	_, name, _ := strings.Cut(filepath.Base(dirName), "_")
	copyDir(t, example, dir)
	replaceIn(t, filepath.Join(dir, "prd.md"), `spec_id: "09"`, `spec_id: "`+id+`"`, `spec_name: "agent_mode"`, `spec_name: "`+name+`"`)
	for _, file := range []string{"requirements.json", "tasks.json", "progress.json"} {
		editJSON(t, filepath.Join(dir, file), func(m map[string]any) {
			m["spec_id"], m["spec_name"] = id, name
			switch file {
			case "tasks.json":
				list := []any{}
				for _, d := range deps {
					list = append(list, map[string]any{"spec": d, "reason": "needs " + d})
				}
				m["dependencies"] = list
			case "progress.json":
				for _, task := range m["tasks"].([]any) {
					task.(map[string]any)["state"] = state
				}
			}
		})
	}
	f.commit(t, "add "+dirName)
	git(t, f.root, "push", "-q")
	return dir
}

// commit commits everything in the repository and returns the commit.
func (f *fixture) commit(t *testing.T, message string) string {
	t.Helper()
	git(t, f.root, "add", "-A")
	git(t, f.root, "commit", "-q", "--allow-empty", "-m", message)
	return git(t, f.root, "rev-parse", "HEAD")
}

// plan writes the fake claude's plan, one entry per implementing start.
func (f *fixture) plan(t *testing.T, runs ...map[string]any) {
	t.Helper()
	f.plans(t, map[string]any{"runs": runs})
}

// plans writes the fake claude's whole script: the plans of each mode.
func (f *fixture) plans(t *testing.T, script map[string]any) {
	t.Helper()
	b, err := json.Marshal(script)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.script, string(b))
}

// land is the plan of an implementing session that marks every task done,
// pushes the work branch and writes a complete result, exiting with code.
// The review that follows has no plan, and finds nothing.
func land(code int) map[string]any {
	return implementing(code, map[string]any{}, "done", "push")
}

// implementing is the plan of an implementing session that does the actions
// and writes a complete result with the members given over it, exiting with
// code.
func implementing(code int, writes map[string]any, actions ...string) map[string]any {
	return map[string]any{"events": 2, "actions": actions, "result": "implemented", "exit": code, "writes": writes}
}

// untestedItem is an open item of kind untested, as a result carries it.
func untestedItem(title string) map[string]any {
	return map[string]any{"kind": "untested", "title": title, "missing": "a test of " + title, "why": "no seam",
		"ids": []any{"REQ-1.1"}, "evidence": []any{"a.go:1"}, "closes": "a test of " + title}
}

// starts is what the fake claude was started with, one entry per session.
func (f *fixture) starts(t *testing.T) []fakeStart {
	t.Helper()
	b, err := os.ReadFile(f.record)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []fakeStart
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var s fakeStart
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			t.Fatalf("record line %q: %v", line, err)
		}
		out = append(out, s)
	}
	return out
}

type fakeStart struct {
	Argv   []string `json:"argv"`
	Cwd    string   `json:"cwd"`
	WaitMS string   `json:"wait_ms"`
	Head   string   `json:"head"`
	Branch string   `json:"branch"`
	Mode   string   `json:"mode"`
	RunID  string   `json:"run_id"`
}

// prompt is the start's prompt, the argument after -p.
func (s fakeStart) prompt() string {
	for i, a := range s.Argv {
		if a == "-p" && i+1 < len(s.Argv) {
			return s.Argv[i+1]
		}
	}
	return ""
}

// specDirs is the spec_dir each implementing session was started for.
func specDirs(starts []fakeStart) []string {
	var out []string
	for _, s := range starts {
		if fields := strings.Fields(s.prompt()); s.Mode == "implement" && len(fields) > 1 {
			out = append(out, fields[1])
		}
	}
	return out
}

// modes is the mode of each session, in order.
func modes(starts []fakeStart) []string {
	var out []string
	for _, s := range starts {
		out = append(out, s.Mode)
	}
	return out
}

// runMain runs specrun on the test's fixture, in its repository, and decodes
// its envelope.
func runMain(t *testing.T, argv ...string) (envelope.Envelope[*Result], int, string) {
	t.Helper()
	f, ok := fixtures.Load(t)
	if !ok {
		t.Fatal("runMain needs the test's fixture: call newFixture with this t first")
	}
	var stdout, stderr bytes.Buffer
	code := runOn(f.(*fixture).host(), argv, &stdout, &stderr)
	env, err := envelope.Decode[*Result](stdout.Bytes())
	if err != nil {
		t.Fatalf("stdout is not one envelope (%v):\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	if env.ExitCode != code {
		t.Fatalf("exit code %d, envelope says %d", code, env.ExitCode)
	}
	return env, code, stderr.String()
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "init.defaultBranch=main", "-c", "commit.gpgsign=false",
		"-c", "user.name=Specrun Test", "-c", "user.email=specrun@example.com", "-c", "core.hooksPath=" + os.DevNull}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	mustMkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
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
		writeFile(t, filepath.Join(to, e.Name()), string(b))
	}
}

func replaceIn(t *testing.T, path string, pairs ...string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, strings.NewReplacer(pairs...).Replace(string(b)))
}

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
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, string(out)+"\n")
}

// realPath is path with its symbolic links resolved, as a process sees its
// working directory.
func realPath(t *testing.T, path string) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// logDir is the log directory specrun uses for the fixture when --log-dir is
// not given.
func (f *fixture) logDir() string {
	return filepath.Join(f.cache, "agent-fox", "specrun", repoKey(f.root))
}

// runDirs are the runs' directories in the default log directory, oldest
// first.
func (f *fixture) runDirs(t *testing.T) []string {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(f.logDir(), "runs", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}

// stepFile is the path of a step's file, name, in the directory of the run
// that wrote it; "" when no run holds one.
func (f *fixture) stepFile(t *testing.T, name string) string {
	t.Helper()
	for _, d := range f.runDirs(t) {
		if p := filepath.Join(d, name); exists(p) {
			return p
		}
	}
	return ""
}

// ledgerLines is the ledger in the default log directory, one map per line.
func (f *fixture) ledgerLines(t *testing.T) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.logDir(), "ledger.jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("ledger line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

// outcomes lists the outcome of each ledger line.
func outcomes(lines []map[string]any) []string {
	var out []string
	for _, l := range lines {
		out = append(out, fmt.Sprint(l["outcome"]))
	}
	return out
}

// pidsAlive reports which of the process ids the fake claude recorded in path
// are still running, after giving them a moment to go.
func pidsAlive(t *testing.T, path string) []int {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var alive []int
	for _, field := range strings.Fields(string(b)) {
		pid, err := strconv.Atoi(field)
		if err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(5 * time.Second); processAlive(pid) && time.Now().Before(deadline); {
			time.Sleep(20 * time.Millisecond)
		}
		if processAlive(pid) {
			alive = append(alive, pid)
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
		}
	}
	return alive
}

// stubClock gives the fixture's specrun a clock that advances by step every
// time it is read.
func (f *fixture) stubClock(step time.Duration) {
	at := time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC)
	f.now = func() time.Time { at = at.Add(step); return at }
}

// statePath is the fixture repository's state file.
func (f *fixture) statePath() string {
	return filepath.Join(f.state, "agent-fox", "specrun", repoKey(f.root)+".json")
}

// earlierRun is the run a state file of writeState says started its step.
const earlierRun = "20261112T080000Z-0a0a"

// writeState writes the state file as specrun would have left it with the
// package in specDir running since the commit head, by the process pid.
func (f *fixture) writeState(t *testing.T, specDir, head string, pid int) {
	t.Helper()
	b, err := json.Marshal(map[string]any{"done": []any{}, "running": map[string]any{
		"kind": "implement", "subject": filepath.Base(specDir), "spec_dir": specDir,
		"started_at": "2026-11-12T08:00:00Z", "head": head, "pid": pid, "run_id": earlierRun}})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.statePath(), string(b))
}

// processAlive reports whether a process with the id runs.
func processAlive(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscall.Signal(0)) == nil
}

// prompts is the prompt of each step's first session, a reconcile's
// shortened to "reconcile", a repair's to "repair" and its issue and a
// package's to its spec_dir; the review and rework sessions of a package's
// step are left out, as phases of the step (modes lists them).
func prompts(starts []fakeStart) []string {
	var out []string
	for _, s := range starts {
		a := s.prompt()
		fields := strings.Fields(a)
		switch {
		case strings.HasPrefix(a, "/af-impl --reconcile "):
			out = append(out, "reconcile")
		case strings.HasPrefix(a, "/af-impl --repair "):
			out = append(out, "repair "+strings.TrimPrefix(a, "/af-impl --repair "))
		case s.Mode == "review" || s.Mode == "rework":
		case len(fields) > 1:
			out = append(out, fields[1])
		}
	}
	return out
}

// startsOf are the sessions of the mode, in order.
func startsOf(starts []fakeStart, mode string) []fakeStart {
	var out []fakeStart
	for _, s := range starts {
		if s.Mode == mode {
			out = append(out, s)
		}
	}
	return out
}

// memForge is an in-memory forge: it holds labels, issues and comments,
// records every call in order, and fails a named call when told to.
type memForge struct {
	*issuex.NoOpClient
	mu       sync.Mutex
	labels   map[string]bool
	issues   []issuex.Issue
	comments map[int][]string
	calls    []string
	fail     map[string]int // a method's name, and how many of its calls fail
	// failAt is a method's name and the call of it, counted from one, that
	// fails; count is the calls of each method so far.
	failAt map[string]int
	count  map[string]int
	// starts, when set, counts the sessions started so far; EnsureLabel
	// records it, so a test can tell the labels came first.
	starts         func() int
	startsAtLabels []int
	startsAtCreate []int // the sessions started at each CreateIssue
	// actions is the file a fake session writes its forge actions to; they
	// are applied before the next call, and are not the run's own calls.
	actions string
	applied int
}

// replay applies the actions a session wrote since the last call.
func (m *memForge) replay() {
	if m.actions == "" {
		return
	}
	b, err := os.ReadFile(m.actions)
	if err != nil {
		return
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for ; m.applied < len(lines); m.applied++ {
		var a struct {
			Op     string   `json:"op"`
			Issue  int      `json:"issue"`
			Labels []string `json:"labels"`
			Title  string   `json:"title"`
		}
		if json.Unmarshal([]byte(lines[m.applied]), &a) != nil {
			continue
		}
		if a.Op == "open" {
			n := len(m.issues) + 1
			m.issues = append(m.issues, issuex.Issue{Number: n, Title: a.Title, State: "open", Labels: a.Labels,
				HTMLURL:   fmt.Sprintf("https://forge.example/acme/widgets/issues/%d", n),
				CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n)})
			continue
		}
		is := m.issue(a.Issue)
		switch a.Op {
		case "add_labels":
			for _, l := range a.Labels {
				if !slices.Contains(is.Labels, l) {
					is.Labels = append(is.Labels, l)
				}
			}
		case "close":
			is.State = "closed"
		}
	}
}

func (m *memForge) CloseIssue(_ context.Context, ref issuex.IssueRef, comment string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.replay()
	if err := m.call("CloseIssue", fmt.Sprint(ref.Number)); err != nil {
		return err
	}
	m.issue(ref.Number).State = "closed"
	m.comments[ref.Number] = append(m.comments[ref.Number], comment)
	return nil
}

func newMemForge() *memForge {
	return &memForge{NoOpClient: &issuex.NoOpClient{}, labels: map[string]bool{}, comments: map[int][]string{}, fail: map[string]int{},
		failAt: map[string]int{}, count: map[string]int{}}
}

func (m *memForge) Authenticated() bool { return true }

func (m *memForge) call(name, detail string) error {
	m.replay()
	m.calls = append(m.calls, name+" "+detail)
	m.count[name]++
	if m.fail[name] > 0 || m.failAt[name] == m.count[name] {
		if m.fail[name] > 0 {
			m.fail[name]--
		}
		return fmt.Errorf("%s: the forge said 502", name)
	}
	return nil
}

func (m *memForge) CreateIssue(_ context.Context, _ issuex.Repo, req issuex.CreateIssueRequest) (issuex.Issue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.starts != nil {
		m.startsAtCreate = append(m.startsAtCreate, m.starts())
	}
	if err := m.call("CreateIssue", req.Title); err != nil {
		return issuex.Issue{}, err
	}
	is := issuex.Issue{Number: len(m.issues) + 1, Title: req.Title, Body: req.Body, State: "open", Labels: slices.Clone(req.Labels)}
	m.issues = append(m.issues, is)
	return is, nil
}

func (m *memForge) EnsureLabel(_ context.Context, _ issuex.Repo, l issuex.Label) (issuex.Label, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.starts != nil {
		m.startsAtLabels = append(m.startsAtLabels, m.starts())
	}
	if err := m.call("EnsureLabel", l.Name); err != nil {
		return issuex.Label{}, false, err
	}
	existed := m.labels[l.Name]
	m.labels[l.Name] = true
	return l, existed, nil
}

func (m *memForge) ListIssues(_ context.Context, _ issuex.Repo, f issuex.IssueFilter, _ issuex.Page) (issuex.List[issuex.Issue], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.call("ListIssues", strings.Join(f.Labels, ",")); err != nil {
		return issuex.List[issuex.Issue]{}, err
	}
	var out []issuex.Issue
	for _, is := range m.issues {
		if f.State != "" && f.State != "all" && is.State != f.State {
			continue
		}
		if !hasAll(is.Labels, f.Labels) {
			continue
		}
		out = append(out, is)
	}
	return issuex.List[issuex.Issue]{Items: out}, nil
}

func (m *memForge) AddLabels(_ context.Context, ref issuex.IssueRef, labels []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.call("AddLabels", fmt.Sprint(ref.Number, labels)); err != nil {
		return err
	}
	is := m.issue(ref.Number)
	for _, l := range labels {
		if !slices.Contains(is.Labels, l) {
			is.Labels = append(is.Labels, l)
		}
	}
	return nil
}

func (m *memForge) RemoveLabel(_ context.Context, ref issuex.IssueRef, label string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.call("RemoveLabel", fmt.Sprint(ref.Number, " ", label)); err != nil {
		return err
	}
	is := m.issue(ref.Number)
	is.Labels = slices.DeleteFunc(is.Labels, func(l string) bool { return l == label })
	return nil
}

func (m *memForge) AddComment(_ context.Context, ref issuex.IssueRef, body string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.call("AddComment", fmt.Sprint(ref.Number)); err != nil {
		return "", err
	}
	m.comments[ref.Number] = append(m.comments[ref.Number], body)
	return fmt.Sprintf("https://forge.example/acme/widgets/issues/%d#c%d", ref.Number, len(m.comments[ref.Number])), nil
}

func (m *memForge) issue(n int) *issuex.Issue {
	for i := range m.issues {
		if m.issues[i].Number == n {
			return &m.issues[i]
		}
	}
	panic(fmt.Sprintf("no issue %d", n))
}

// add puts an issue on the forge, as a session would have opened it.
func (m *memForge) add(title, state string, labels ...string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.issues) + 1
	m.issues = append(m.issues, issuex.Issue{Number: n, Title: title, State: state, Labels: labels,
		HTMLURL:   fmt.Sprintf("https://forge.example/acme/widgets/issues/%d", n),
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n)})
	return n
}

func (m *memForge) ReadIssue(_ context.Context, ref issuex.IssueRef) (issuex.IssueThread, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.call("ReadIssue", fmt.Sprint(ref.Number)); err != nil {
		return issuex.IssueThread{}, err
	}
	for _, is := range m.issues {
		if is.Number == ref.Number {
			return issuex.IssueThread{Issue: is}, nil
		}
	}
	return issuex.IssueThread{}, fmt.Errorf("issue %d: %w", ref.Number, issuex.ErrNotFound)
}

// writes lists the calls that change the forge.
func (m *memForge) writes() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, c := range m.calls {
		if !strings.HasPrefix(c, "ListIssues") && !strings.HasPrefix(c, "ReadIssue") {
			out = append(out, c)
		}
	}
	return out
}

// labelsOf is the labels of the issue, sorted.
func (m *memForge) labelsOf(n int) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.replay()
	out := slices.Clone(m.issue(n).Labels)
	slices.Sort(out)
	return out
}

func hasAll(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

// realForge makes specrun build its forge client as it does outside the
// tests, from the origin remote and the token variables, none of them set.
//
// The client reads its token from the test process's variables, so a test
// that calls it uses newSerialFixture.
func (f *fixture) realForge(t *testing.T) {
	t.Helper()
	f.newForge = defaultForge
	for _, v := range []string{"GITHUB_TOKEN", "GH_TOKEN", "GITLAB_TOKEN", "GITHUB_API_URL", "GITLAB_API_URL"} {
		t.Setenv(v, "")
		_ = os.Unsetenv(v)
	}
}

// requireEvidence activates the package in dir with its contract hash, so
// that its tasks close on evidence, and commits and pushes it.
func (f *fixture) requireEvidence(t *testing.T, dir string) {
	t.Helper()
	spec, err := afspec.LoadSpec(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := spec.Transition("active", dir); err != nil {
		t.Fatal(err)
	}
	f.commit(t, "activate "+filepath.Base(dir))
	git(t, f.root, "push", "-q")
}

// fakeSpeca puts a speca first on the PATH of the fixture's specrun. Each
// call notes its directory, its arguments, whether a session had started by
// then, whether the ledger was written and the commit HEAD was at, on one
// line. A call of --gate full then does what the gate's body says, which
// passes until a test sets it with fakeGate, and every other call what
// body, a piece of shell, says.
func (f *fixture) fakeSpeca(t *testing.T, body string) {
	t.Helper()
	writeFile(t, filepath.Join(f.scratch, "speca-body"), body+"\n")
	if !exists(filepath.Join(f.scratch, "speca-gate")) {
		f.fakeGate(t, f.gateAnswer(t, "pass", ""))
	}
	bin := filepath.Join(f.scratch, "bin")
	mustMkdir(t, bin)
	script := `#!/bin/sh
[ -s '` + f.record + `' ] && s=after-session || s=before-session
[ -e '` + filepath.Join(f.logDir(), "ledger.jsonl") + `' ] && l=ledger-written || l=ledger-unwritten
printf '%s\t%s\t%s %s\t%s\n' "$PWD" "$*" "$s" "$l" "$(git rev-parse HEAD 2>/dev/null)" >> '` + filepath.Join(f.scratch, "speca-calls") + `'
case " $* " in
*" --gate full "*) . '` + filepath.Join(f.scratch, "speca-gate") + `' ;;
*) . '` + filepath.Join(f.scratch, "speca-body") + `' ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "speca"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	f.setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// fakeGate sets what the fake speca does for a call of --gate full: body, a
// piece of shell.
func (f *fixture) fakeGate(t *testing.T, body string) {
	t.Helper()
	writeFile(t, filepath.Join(f.scratch, "speca-gate"), body+"\n")
}

// gateAnswer is the body of a fake speca that answers a full gate with the
// verdict, a failing command's tail or a not_run's reason, and exits 0.
func (f *fixture) gateAnswer(t *testing.T, verdict, detail string) string {
	t.Helper()
	gate := map[string]any{"level": "full", "verdict": verdict, "clean_env": false, "commands": []any{}, "seconds": 0.1}
	switch verdict {
	case "fail":
		gate["commands"] = []any{map[string]any{"name": "all_tests", "exit_code": 1, "seconds": 0.1, "tail": detail}}
	case "not_run":
		gate["reason"] = detail
	}
	b, err := json.Marshal(map[string]any{"tool": "speca", "ok": true, "exit_code": 0, "result": map[string]any{"gate": gate}})
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(f.scratch, "speca-gate-"+verdict+".json")
	writeFile(t, out, string(b))
	return fmt.Sprintf("cat '%s'\nexit 0", out)
}

// specaHeads are the commit HEAD was at for each call the fake speca noted,
// with the call's arguments: [arguments, head].
func (f *fixture) specaHeads(t *testing.T) [][2]string {
	t.Helper()
	var out [][2]string
	for _, line := range f.specaCalls(t) {
		parts := strings.Split(line, "\t")
		if len(parts) == 4 {
			out = append(out, [2]string{parts[1], parts[3]})
		}
	}
	return out
}

// specaCalls are the calls the fake speca noted, one line each.
func (f *fixture) specaCalls(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.scratch, "speca-calls"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// answering is the body of a fake speca that prints the envelope of a call
// of speca --verify-evidence --all with the check given, and exits 0.
func (f *fixture) answering(t *testing.T, check map[string]any) string {
	t.Helper()
	return f.printing(t, map[string]any{"tool": "speca", "ok": true, "exit_code": 0, "result": map[string]any{"evidence_check_all": check}}, 0)
}

// printing is the body of a fake speca that prints the value as JSON and
// exits with the code.
func (f *fixture) printing(t *testing.T, value any, code int) string {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(f.scratch, "speca-out-*.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := out.Write(b); err != nil {
		t.Fatal(err)
	}
	out.Close()
	return fmt.Sprintf("cat '%s'\nexit %d", out.Name(), code)
}

// onFirstCall is a body of the fake speca that runs first on the first call
// it answers, and then on every later one; kind names its count.
func (f *fixture) onFirstCall(kind, first, then string) string {
	counter := filepath.Join(f.scratch, "first-call-"+kind)
	return fmt.Sprintf("if [ -e '%s' ]; then\n%s\nfi\n: > '%s'\n%s", counter, then, counter, first)
}

// reviewFinding is a review's finding, binding or not, about the criterion or
// path about names, or else about the file about.
func reviewFinding(id string, binding bool, about string) map[string]any {
	f := map[string]any{"id": id, "source": "review", "text": "the finding " + id, "binding": binding}
	if strings.HasPrefix(about, "REQ-") || strings.HasPrefix(about, "PATH-") {
		f["criterion"] = about
	} else {
		f["file"] = about
	}
	return f
}

// reviewing is the plan of a review that writes the findings and the
// outcome they give.
func reviewing(findings ...map[string]any) map[string]any {
	return map[string]any{"events": 1, "writes": map[string]any{}, "findings": findings}
}

// reworking is the plan of a rework that runs the actions and writes its
// result, a reply fixed to each finding, with writes over it.
func reworking(writes map[string]any, actions ...string) map[string]any {
	return map[string]any{"events": 1, "writes": writes, "actions": actions}
}

// findingsIn are the findings of the findings file at path.
func findingsIn(t *testing.T, path string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return out
}

// ids are the ids of the findings.
func ids[F map[string]any | StopFinding](findings []F) []string {
	var out []string
	for _, f := range findings {
		switch f := any(f).(type) {
		case map[string]any:
			out = append(out, fmt.Sprint(f["id"]))
		case StopFinding:
			out = append(out, f.ID)
		}
	}
	return out
}

// passes, fails and noneRequired are checks of every package's evidence:
// every test passing; one test of one package failing beside a task of
// another that cannot be verified; and no package that requires evidence.
var (
	passes = map[string]any{"verdict": "pass", "flaky": []any{}, "packages": []any{map[string]any{
		"spec_dir": ".specs/01_a", "spec_id": "01", "verdict": "pass", "counts": map[string]any{"pass": 1},
		"tasks": []any{map[string]any{"id": 1, "evidence": []any{
			map[string]any{"covers": "REQ-1.1", "tests": []any{map[string]any{"test": "./a:TestY", "status": "pass"}}}}}}}}}
	fails = map[string]any{"verdict": "fail", "flaky": []any{}, "packages": []any{
		map[string]any{"spec_dir": ".specs/05_x", "spec_id": "05", "verdict": "fail", "tasks": []any{
			map[string]any{"id": 2, "evidence": []any{map[string]any{"covers": "REQ-1.1", "tests": []any{
				map[string]any{"test": "./a:TestX", "status": "fail"}, map[string]any{"test": "./a:TestY", "status": "pass"}}}}}}},
		map[string]any{"spec_dir": ".specs/06_y", "spec_id": "06", "verdict": "fail", "tasks": []any{
			map[string]any{"id": 1, "unverified": "forced", "evidence": []any{}}}}}}
	noneRequired = map[string]any{"verdict": "not_run", "reason": "no package requires evidence", "packages": []any{}, "flaky": []any{}}
)

// flakyIn is passes with the flaky tests given, each [spec_dir, test].
func flakyIn(tests ...[2]string) map[string]any {
	check := maps.Clone(passes)
	list := []any{}
	for _, t := range tests {
		list = append(list, map[string]any{"spec_dir": t[0], "test": t[1]})
	}
	check["flaky"] = list
	return check
}

// landedLines are the ledger's lines of a package that landed.
func (f *fixture) landedLines(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range f.ledgerLines(t) {
		if l["outcome"] == "landed" {
			out = append(out, l)
		}
	}
	return out
}

// speca runs the built speca in the fixture's repository, with the
// environment its specrun has, and fails the test when the call fails.
func (f *fixture) speca(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command(filepath.Join(specaBin(t), "speca"), args...)
	cmd.Dir, cmd.Env = f.root, f.host().env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("speca %v: %v\n%s", args, err, out)
	}
}
