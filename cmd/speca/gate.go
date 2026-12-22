package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/envelope"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/gate"
	"github.com/agent-fox-dev/spec/internal/project"
	"github.com/agent-fox-dev/spec/internal/specpkg"
)

// gateClock is the clock the gate's commands are timed by; nil is
// time.Now. A test replaces it.
var gateClock func() time.Time

// gateLevels are the gate's two levels, in the order the help names them.
var gateLevels = []string{envelope.GateLevelTask, envelope.GateLevelFull}

// givenDuration is a duration flag that knows whether it was given, so that
// --timeout without --gate is refused rather than ignored.
type givenDuration struct {
	value time.Duration
	given bool
}

func (f *givenDuration) String() string { return f.value.String() }

func (f *givenDuration) Set(v string) error {
	d, err := time.ParseDuration(v)
	if err != nil {
		return errors.New("not a duration, such as 90s or 20m")
	}
	f.value, f.given = d, true
	return nil
}

// Get makes the flag a flag.Getter, so that --schema types it as a duration.
func (f *givenDuration) Get() any { return f.value }

// executeGate is the gate form of speca <spec> --gate task|full: the
// package's linter command, then its all_tests command, run in the repository
// whatever the package's status, or the recorded pass of the same tree reused.
// Every verdict is a successful call; only a package that cannot be read fails
// it. It writes nothing under --dir: what it keeps goes to the state directory.
func executeGate(c *call, dir string) (*Result, *cli.ErrorInfo) {
	spec, failure := load(dir)
	if failure != nil {
		return nil, failure
	}
	result := func(g envelope.GateResult) *Result {
		return &Result{AdminResult: envelope.AdminResult{
			SpecDir: specpkg.Display(dir, c.root), SpecID: spec.SpecID, SpecName: spec.SpecName, Status: spec.Status, Gate: &g,
		}}
	}
	k, notRun, refusal := gateKeyOf(c, spec)
	if refusal != nil {
		return nil, refusal
	}
	if notRun != nil {
		return result(*notRun), nil
	}
	// The tree is read before anything runs: a command may change it.
	w := openGateStore(c, &k.key)
	at := time.Now().UTC()
	g := runOrReuse(c, w, k, at)
	g.Level, g.CleanEnv, g.Base = k.key.Level, k.key.CleanEnv, k.base
	measureGate(c, w, k.key, &g)
	appendGateRun(c, w, spec.SpecID, at, g)
	return result(g), nil
}

// gateKey is what a gate runs and the key its pass is recorded under, before
// the tree is read: the two commands, and the base commit when the task gate
// runs the affected tests from one.
type gateKey struct {
	key  gate.Key
	cmds []gate.Command
	base string
}

// gateKeyOf works out the gate's commands and key from the package and the
// flags. A task gate of a package with affected_tests runs them from --base,
// or the commit it resolves to; a command that does not hold the placeholder
// exactly once is a gate that cannot run, which notRun answers.
func gateKeyOf(c *call, spec *afspec.Spec) (k gateKey, notRun *envelope.GateResult, refusal *cli.ErrorInfo) {
	k.cmds = gateCommands(spec)
	k.key = gate.Key{Level: c.opts.gate.value, Linter: k.cmds[0].Line, AllTests: k.cmds[1].Line, CleanEnv: c.opts.cleanEnv}
	affected := affectedTests(spec)
	useBase := affected != "" && k.key.Level == envelope.GateLevelTask
	if !useBase && !c.opts.base.given {
		return k, nil, nil
	}
	id, refusal := baseCommit(c, useBase)
	if refusal != nil || !useBase {
		return k, nil, refusal
	}
	if n := strings.Count(affected, afspec.AffectedTestsBase); n != 1 {
		return k, &envelope.GateResult{Level: k.key.Level, Verdict: envelope.GateVerdictNotRun, Commands: []envelope.GateCommand{},
			Reason: fmt.Sprintf("the affected_tests command %q holds %d %s placeholder(s), and exactly one is needed", affected, n, afspec.AffectedTestsBase)}, nil
	}
	k.base = id
	k.cmds[1] = gate.Command{Name: gate.AffectedTests, Line: strings.Replace(affected, afspec.AffectedTestsBase, id, 1)}
	k.key.AllTests, k.key.AffectedTests = "", k.cmds[1].Line
	return k, nil, nil
}

// gateStore is where a gate keeps what it measured: the tree it ran on and
// the state directory. recording is false when either could not be had, and
// the gate then runs without reusing or recording anything.
type gateStore struct {
	tree      gate.Tree
	store     *gate.Store
	recording bool
}

// openGateStore reads the tree, completes the key with it, and opens the
// state directory of its repository, warning of what keeps the gate from
// being recorded.
func openGateStore(c *call, key *gate.Key) gateStore {
	repo := c.root
	tree, treeErr := gate.ReadTree(c.root)
	if treeErr == nil {
		repo, key.Tree, key.Dir = tree.Top, tree.ID, dirIn(tree.Top, c.root)
		key.Toolchain = gateToolchain(c.root, tree.Top)
	}
	store, storeErr := gate.OpenStore(repo)
	switch {
	case storeErr != nil:
		c.run.Warn(cli.WarnGateNotRecorded, "low", "the state directory could not be written (%v): the gate runs, "+
			"with no log, and its result is not recorded for reuse", storeErr)
	case treeErr != nil:
		c.run.Warn(cli.WarnGateNotRecorded, "low", "there is no tree id to record the result under (%v): the gate runs, "+
			"and its result is not recorded for reuse", treeErr)
	}
	return gateStore{tree: tree, store: store, recording: storeErr == nil && treeErr == nil}
}

// runOrReuse is the recorded pass of the key reused, or the commands run, a
// pass then recorded for the tree they ran on.
func runOrReuse(c *call, w gateStore, k gateKey, at time.Time) envelope.GateResult {
	if p, ok := lookup(w.store, k.key, w.recording); ok {
		return reusedPass(p)
	}
	runner := gate.Runner{Dir: c.root, Timeout: c.opts.timeout.value, Now: gateClock}
	if w.store != nil {
		runner.LogDir = w.store.LogDir()
	}
	if k.key.Level == envelope.GateLevelFull {
		runner.Units = gate.AllTests
	}
	g := runGate(runner, k.cmds, c.opts.cleanEnv)
	if k.key.Level == envelope.GateLevelFull && g.Slowest == nil {
		g.Slowest = []envelope.GateUnit{}
	}
	if w.recording && g.Verdict == envelope.GateVerdictPass {
		recordPass(c, w, k.key, at, g)
	}
	return g
}

// recordPass records a pass for reuse. The pass is of the tree the commands
// ran on: one that changed while they ran, by an edit or by a command, is
// neither the tree before nor surely the tree after, and nothing is recorded.
func recordPass(c *call, w gateStore, key gate.Key, at time.Time, g envelope.GateResult) {
	switch after, err := gate.ReadTree(c.root); {
	case err != nil:
		c.run.Warn(cli.WarnGateNotRecorded, "low", "the tree could not be read again after the gate (%v): the pass is not recorded for reuse", err)
	case after.ID != w.tree.ID:
		c.run.Warn(cli.WarnGateNotRecorded, "low", "the work tree changed while the gate ran (tree %s before, %s after): "+
			"the pass is of neither, and is not recorded for reuse", short(w.tree.ID), short(after.ID))
	default:
		p := gate.Pass{Key: key, Commit: w.tree.Commit, At: at.Format(time.RFC3339), Seconds: g.Seconds, Slowest: g.Slowest}
		if err := w.store.Record(p); err != nil {
			c.run.Warn(cli.WarnGateNotRecorded, "low", "the pass could not be recorded under %s (%v): the next gate of this tree runs again", w.store.Dir, err)
		}
	}
}

// measureGate measures a full gate that ran or was reused against the budget
// and, when it is recorded, against the base's run; a task gate keeps no
// slowest units.
func measureGate(c *call, w gateStore, key gate.Key, g *envelope.GateResult) {
	if key.Level != envelope.GateLevelFull {
		g.Slowest = nil
		return
	}
	if g.Verdict == envelope.GateVerdictNotRun {
		return
	}
	// A full gate that failed is measured too: a suite over budget is over
	// budget whatever its verdict.
	seconds := g.Seconds
	if g.Reused != nil {
		seconds = g.Reused.Seconds
	}
	b := gate.MeasureBudget(seconds, gateBudget(c, true))
	g.Budget = &b
	if w.recording {
		g.Growth = baseGrowth(w.store, w.tree.Top, key, seconds)
	}
}

// appendGateRun adds a gate that ran or was reused to the run log the gate
// report reads.
func appendGateRun(c *call, w gateStore, specID string, at time.Time, g envelope.GateResult) {
	if !w.recording || g.Verdict == envelope.GateVerdictNotRun {
		return
	}
	r := gate.Run{SpecID: specID, At: at.Format(time.RFC3339), Commit: w.tree.Commit, Level: g.Level, CleanEnv: g.CleanEnv,
		Verdict: g.Verdict, Seconds: g.Seconds, Reused: g.Reused, Slowest: g.Slowest, Budget: g.Budget, Growth: g.Growth}
	if err := w.store.AppendRun(r); err != nil {
		c.run.Warn(cli.WarnGateNotRecorded, "low", "the run could not be added to the run log under %s (%v): the gate report will not count it", w.store.Dir, err)
	}
}

// dirIn is dir as a path under the work tree's top level, "." for the top
// itself: two directories of one repository run different gates.
func dirIn(top, dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	if realTop, err := filepath.EvalSymlinks(top); err == nil {
		top = realTop
	}
	rel, err := filepath.Rel(top, dir)
	if err != nil {
		return dir
	}
	return filepath.ToSlash(rel)
}

// gateToolchain is how the gate reads the versions of the project's
// toolchains for its key; a test replaces it.
var gateToolchain = gate.Toolchain

// short is the first twelve characters of an object id, for a message.
func short(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// lookup is the pass recorded under key, when the gate can be recorded at all.
func lookup(store *gate.Store, key gate.Key, recording bool) (gate.Pass, bool) {
	if !recording {
		return gate.Pass{}, false
	}
	return store.Lookup(key)
}

// reusedPass is the verdict of a gate answered from the recorded pass p: it
// ran nothing, so it has no command and no seconds of its own.
func reusedPass(p gate.Pass) envelope.GateResult {
	slowest := p.Slowest
	if slowest == nil {
		slowest = []envelope.GateUnit{}
	}
	return envelope.GateResult{Verdict: envelope.GateVerdictPass, Commands: []envelope.GateCommand{}, Slowest: slowest,
		Reused: &envelope.GateReuse{Commit: p.Commit, At: p.At, Seconds: p.Seconds}}
}

// runGate runs the commands, in a clean environment when clean is true: an
// empty HOME made for this gate, removed when it ends whatever the verdict.
func runGate(runner gate.Runner, cmds []gate.Command, clean bool) envelope.GateResult {
	if clean {
		home, remove, err := gate.NewHome()
		if err != nil {
			return envelope.GateResult{Verdict: envelope.GateVerdictNotRun, Commands: []envelope.GateCommand{},
				Reason: fmt.Sprintf("the clean environment could not be made: %v", err)}
		}
		defer remove()
		runner.Env = gate.CleanEnv(os.Environ(), home)
	}
	return runner.Run(cmds)
}

// gateBudget is the seconds a full gate may take: the steering's
// gate_budget_seconds, else the default. With warn, a steering frontmatter
// that breaks a rule is a steering_malformed warning, since the budget may be
// the rule it breaks.
func gateBudget(c *call, warn bool) int {
	s := project.ReadSteering(c.specsDir)
	if msg := s.Malformed(c.specsDir); warn && msg != "" {
		c.run.Warn(cli.WarnSteeringMalformed, "high", "%s", msg)
	}
	if s.GateBudgetSeconds > 0 {
		return s.GateBudgetSeconds
	}
	return gate.DefaultBudgetSeconds
}

// baseGrowth is the growth of a full gate of seconds over the passing full
// gate recorded for the base branch's tree under the same key otherwise; nil
// when there is no such record or no base branch.
func baseGrowth(store *gate.Store, top string, key gate.Key, seconds float64) *envelope.GateGrowth {
	tree, err := gate.BaseTree(top)
	// On the base branch's own tree the gate would be measured against
	// itself.
	if err != nil || tree == "" || tree == key.Tree {
		return nil
	}
	key.Tree = tree
	p, ok := store.Lookup(key)
	if !ok || p.Seconds <= 0 {
		return nil
	}
	g := gate.MeasureGrowth(seconds, p.Seconds)
	return &g
}

// affectedTests is the package's affected_tests command, "" when it names
// none.
func affectedTests(spec *afspec.Spec) string {
	if spec.Tasks == nil || spec.Tasks.TestCommands.AffectedTests == nil {
		return ""
	}
	return *spec.Tasks.TestCommands.AffectedTests
}

// baseCommit is the full id of the commit --base names, HEAD when it is not
// given, in the git work tree of --dir; anything else is a usage error, made
// before a command runs. A --base given is checked whether or not the gate
// uses it (affected), so that a mistyped one is never silently ignored.
func baseCommit(c *call, affected bool) (string, *cli.ErrorInfo) {
	top, err := gate.Top(c.root)
	if err != nil {
		if affected {
			return "", cli.UsageFailure(fmt.Errorf("the package has affected_tests, which runs from a base commit, and %v", err), nil)
		}
		return "", cli.UsageFailure(fmt.Errorf("--base names a commit, and %v", err), nil)
	}
	rev := "HEAD"
	if c.opts.base.given {
		rev = c.opts.base.value
	}
	id, err := gate.Commit(top, rev)
	if err != nil {
		return "", cli.UsageFailure(fmt.Errorf("--base %v", err), nil)
	}
	return id, nil
}

// gateCommands are the package's linter and all_tests commands, in the order
// the gate runs them; a command the package does not name is empty.
func gateCommands(spec *afspec.Spec) []gate.Command {
	var tc afspec.TestCommands
	if spec.Tasks != nil {
		tc = spec.Tasks.TestCommands
	}
	return []gate.Command{{Name: gate.Linter, Line: tc.Linter}, {Name: gate.AllTests, Line: tc.AllTests}}
}
