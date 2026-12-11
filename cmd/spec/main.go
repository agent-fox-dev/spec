// Command spec turns a product idea into a complete, validated version 3
// specification package.
//
//	spec [flags] <text | file | NN-name.prd.json | issue-url | ->
//
// It takes exactly one input and writes exactly one JSON object to stdout.
// Progress goes to stderr, so the two never interleave. Its siblings are specr,
// which renders a package as Markdown, speca, which reports a package's state
// and changes it, and specp, which reads and renders a PRD document.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/agent-fox-dev/spec"
	"github.com/agent-fox-dev/spec/internal/agentrun"
	"github.com/agent-fox-dev/spec/internal/cli"
	"github.com/agent-fox-dev/spec/internal/codeindex"
	"github.com/agent-fox-dev/spec/specgen"
)

const usage = `spec — turn a product idea into a validated specification package

` + cli.SiblingCommands + `

Usage:
  spec [flags] <input>

The input is exactly one of:
  a GitHub or GitLab issue or pull/merge-request URL
                                       the issue and its comments are the idea
  a path to a PRD document, NN-name.prd.json
                                       the document's render is the idea; a
                                       document that does not load, or whose
                                       must lines (specp <file> --check) do not
                                       all pass, is refused before any model
                                       call, and a draft is a warning
  a path to a readable file            the file's contents are the idea
  any other text                       the text is the idea
  -                                    the idea is read from stdin

Output is one JSON object on stdout; progress goes to stderr.

--dry-run changes nothing: it writes no files under the spec root, posts no
comment on the issue, and reports the package that would have been written. --total-budget is
checked before every phase: no phase starts once the run has spent it, and a
phase that starts may spend what is left of it at most. A split that stops
there keeps its plan to resume from; an input that is one spec's worth of
work writes no package.

The run is unattended: nobody is waiting to answer questions, so the PRD phase
resolves every open question itself, records each in a '## Design Decisions'
section, and reports the ones it is least sure of as open_questions in the
result. It then generates requirements.json, with a check on every criterion
and a smoke check on every path, and tasks.json, each validated against the
format's schema and its cross-file rules before it is written, writes the
package under .specs/NN_name/ with its progress.json and spec.md, checks
it against the other specs of the spec root (an unknown dependency, a cycle, a
dependency it shares no actor with), and activates it if it validates.

An input that is more than one spec's worth of work is split: the PRD phase
reports every scope in the order they are to be implemented, and spec writes
all of them, one package per scope, numbered in that order, each
built on the ones before it. The scopes' PRDs are written in order; a scope's
package is generated as soon as its PRD exists, up to --max-parallel at once. The split is recorded in the spec root as
<first_scope>.split.json until the last package is written; a run that stops
early is resumed by running spec on the same input again.

--adversarial reviews every PRD before its package is generated: a fresh
agent looks for its flaws and another revises it to answer them, for up to
--adversarial-rounds rounds (default 1). A review that cannot finish is a
warning, not a failure: the package is generated from the last complete PRD.
--adversarial-plan reviews every package's plan — its requirements with their
checks, and its tasks — after the tasks phase and before the package is written, against the
Zero-Decision Rule and codebase grounding; the two reviews are independent.

Everything the model does here is read-only. The only thing written is the
spec package itself, by this program, after the run.

Exit codes:
  0  a valid package was written
  1  failed; the stage is named in the JSON. An 'invalid_spec' failure still
     leaves the package on disk with the broken rules named. A split that
     stopped early names the scope, and the plan remains to resume from.
  2  usage error — nothing was fetched, nothing was written

Flags:
`

// specFlags holds the values of spec's own flags. Both Exec and
// PreflightExec read them through specOptions, so a check run under
// --preflight cannot pass against a configuration the real run would not use.
type specFlags struct {
	specsDir     string
	name         string
	architecture bool
	noActivate   bool
	comment      bool
	maxParallel  int
	adversarial  bool
	plan         bool
	rounds       roundsFlag
}

// roundsFlag is --adversarial-rounds: an integer that remembers whether it
// was given, so an explicit 0 is refused rather than read as "not given", and
// a count with no --adversarial to count for is refused rather than ignored.
type roundsFlag struct {
	n   int
	set bool
}

func (f *roundsFlag) String() string {
	if f == nil || !f.set {
		return ""
	}
	return strconv.Itoa(f.n)
}

func (f *roundsFlag) Set(raw string) error {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("not an integer: %q", raw)
	}
	f.n, f.set = n, true
	return nil
}

// maxAdversarialRounds is the most review rounds --adversarial-rounds allows.
const maxAdversarialRounds = 5

// adversarialRounds is the round limit the run uses: the count given, or 1.
func (f *specFlags) adversarialRounds() int {
	if f.rounds.set {
		return f.rounds.n
	}
	return 1
}

// register adds spec's own flags to fs.
func (f *specFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&f.specsDir, "specs-dir", "", "where NN_name packages live; default <dir>/"+specgen.DefaultSpecDirName+" or $"+specgen.SpecDirEnv)
	fs.StringVar(&f.name, "name", "", "override the spec name the model chooses; must match [a-z][a-z0-9]*(_[a-z0-9]+)*")
	fs.BoolVar(&f.architecture, "architecture", false, "also write the optional architecture.md")
	fs.BoolVar(&f.noActivate, "no-activate", false, "leave a valid package in draft instead of activating it")
	fs.BoolVar(&f.comment, "comment", false, "post the finished PRD back to the issue the input came from")
	fs.IntVar(&f.maxParallel, "max-parallel", specgen.DefaultMaxParallel,
		"how many packages of a split are generated at once, beside the next scope's PRD; 1 writes the scopes one after another")
	fs.BoolVar(&f.adversarial, "adversarial", false,
		"have a fresh agent look for flaws in every PRD, and another revise it to answer them, before the package is generated")
	fs.BoolVar(&f.plan, "adversarial-plan", false,
		"have a fresh agent look for the flaws in every plan the run generates — a design choice left to the coder, a path or "+
			"symbol that is not there — and another revise it, after the tasks phase and before the package is written")
	fs.Var(&f.rounds, "adversarial-rounds",
		"the most rounds of each review, the PRD's (--adversarial) and the plan's (--adversarial-plan) counted separately, 1 to 5 "+
			"(default 1); the rounds stop once two consecutive reviews find nothing critical or major")
}

// specOptions builds the specgen.Options for one run from the parsed flags
// and what the shell resolved.
func (f *specFlags) specOptions(d cli.Deps) specgen.Options {
	return specgen.Options{
		Index:             d.Index,
		IndexUnavailable:  d.IndexUnavailable,
		Input:             d.Input,
		Workspace:         d.Workspace,
		SpecsDir:          f.specsDir,
		Name:              f.name,
		Architecture:      f.architecture,
		Activate:          !f.noActivate,
		Comment:           f.comment,
		MaxParallel:       f.maxParallel,
		Adversarial:       f.adversarial,
		AdversarialPlan:   f.plan,
		AdversarialRounds: f.adversarialRounds(),
		DryRun:            d.Common.DryRun,
		TotalBudgetUSD:    d.Common.TotalBudgetUSD,
		RepoMapTokens:     d.Common.RepoMapTokens,
		Runner:            d.Runner,
		Forge:             d.Forge,
		Run:               d.Run,
		Progress:          d.Progress,
	}
}

// response maps a pipeline outcome onto the exit code, the result and the
// error object, the same way for the ordinary run and for --preflight. A
// failure before there is a result passes no result: a nil *Result in the
// interface is not a nil result.
func response(result *specgen.Result, err error) (int, any, *cli.ErrorInfo) {
	if err == nil {
		return cli.ExitOK, result, nil
	}
	info := cli.ErrorFrom("run", err)
	if result == nil {
		return cli.ExitCodeFor(info.Category), nil, info
	}
	return cli.ExitCodeFor(info.Category), result, info
}

func newApp() cli.App {
	f := &specFlags{}
	var common *cli.Common

	return cli.App{
		Name:      "spec",
		Version:   spec.Identity(),
		Usage:     usage,
		Flags:     f.register,
		OpenIndex: codeindex.OpenIndex,
		// Generating an artifact is one long structured answer plus however
		// many repairs the rules demand. The turn ceiling is the repair
		// budget, and 60 is enough for a model that is converging and a stop
		// for one that is not.
		DefaultBounds: agentrun.Bounds{MaxTurns: 60, MaxBudgetUSD: 5.00},
		// No phase may spend more than the whole run, so --total-budget also
		// lowers the per-phase ceiling; the run checks it before every phase.
		SinglePhase: true,

		PreCheck: func(c *cli.Common) error {
			common = c
			if f.maxParallel < 1 {
				return cli.Usagef("--max-parallel must be at least 1, got %d", f.maxParallel)
			}
			if f.name != "" && !specgen.ValidSpecName(f.name) {
				return cli.Usagef("--name %q must match [a-z][a-z0-9]*(_[a-z0-9]+)*", f.name)
			}
			if f.rounds.set && !f.adversarial && !f.plan {
				return cli.Usagef("--adversarial-rounds %d was given without --adversarial or --adversarial-plan; it sets the "+
					"rounds of each review they turn on", f.rounds.n)
			}
			if f.rounds.set && (f.rounds.n < 1 || f.rounds.n > maxAdversarialRounds) {
				return cli.Usagef("--adversarial-rounds must be 1 to %d, got %d", maxAdversarialRounds, f.rounds.n)
			}
			return nil
		},
		CheckInput: func(in cli.Input) error {
			if f.comment && !common.DryRun && in.Issue == nil {
				return cli.Usagef("--comment posts the PRD back to the forge issue it came from (GitHub or GitLab), "+
					"and %s is %s", in.Origin, in.Kind)
			}
			return nil
		},
		Exec: func(ctx context.Context, d cli.Deps) (int, any, *cli.ErrorInfo) {
			return response(specgen.Run(ctx, f.specOptions(d)))
		},
		// --preflight: every check the ordinary run makes before its first
		// model call, against the identical options, then stop.
		PreflightExec: func(ctx context.Context, d cli.Deps) (int, any, *cli.ErrorInfo) {
			return response(specgen.RunPreflight(ctx, f.specOptions(d)))
		},
	}
}

func main() {
	os.Exit(newApp().Main(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
