package evidence

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/internal/gate"
)

// NoMutants: the mutation command ended and printed no mutant line, so it
// said nothing of the tests.
const NoMutants FailureKind = "no_mutants"

// MutantStatus is what became of one mutant.
type MutantStatus string

// The statuses a mutant line may carry.
const (
	// Killed is a mutant a test failed on.
	Killed MutantStatus = "killed"
	// Survived is a mutant every test passed on.
	Survived MutantStatus = "survived"
	// TimedOutMutant is a mutant the tests did not end on, which counts as
	// killed.
	TimedOutMutant MutantStatus = "timeout"
	// Invalid is a mutant that is no program, which counts as nothing.
	Invalid MutantStatus = "invalid"
)

// Mutant is one mutant line of the command: where the mutant is, and what
// became of it.
type Mutant struct {
	File   string
	Line   int
	Status MutantStatus
}

// MutationRunner runs a package's mutation command (ADR 49).
type MutationRunner struct {
	// Command is the package's mutation_tests command.
	Command string
	// Dir is the directory the command runs in.
	Dir string
	// Timeout is how long the run may take; zero is gate.DefaultTimeout.
	Timeout time.Duration
}

// Run starts the command once, as an evidence command is started, with one
// argument per file in place of {files} and one per test in place of {tests},
// and returns the mutants it reports in the files. A command that ends in
// failure after it reported one is read as one that did not: mutation tools
// end so when a mutant survives. A run that times out, cannot start or
// reports no mutant is a *Failure.
func (r MutationRunner) Run(files, tests []string) ([]Mutant, error) {
	filesAt, testsAt := afspec.MutationTestsArguments(r.Command)
	argv, err := gate.Split(r.Command)
	if err != nil || filesAt < 0 || testsAt < 0 {
		return nil, &Failure{Kind: Unsplittable, Command: r.Command,
			Message: fmt.Sprintf("the mutation command %q does not hold %s and %s once each, as arguments of their own",
				r.Command, afspec.MutationFilesPlaceholder, afspec.EvidenceTestsPlaceholder)}
	}
	var full []string
	for i, arg := range argv {
		switch i {
		case filesAt:
			full = append(full, files...)
		case testsAt:
			full = append(full, tests...)
		default:
			full = append(full, arg)
		}
	}
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = gate.DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	stdout, _, err := run(ctx, r.Dir, "mutation", r.Command, full, io.Discard, timeout)
	if err != nil {
		return nil, err
	}
	mutants := parseMutants(stdout, files)
	if len(mutants) == 0 {
		return nil, &Failure{Kind: NoMutants, Command: r.Command,
			Message: fmt.Sprintf("the mutation command %q printed no mutant line", r.Command)}
	}
	return mutants, nil
}

// parseMutants reads the mutant lines of the command's stdout: JSON objects
// whose file is one of those given, whose line is 1 or more and whose status
// is one of the four. Every other line is ignored.
func parseMutants(stdout []byte, files []string) []Mutant {
	var out []Mutant
	sc := bufio.NewScanner(bytes.NewReader(stdout))
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var m struct {
			File   string       `json:"file"`
			Line   int          `json:"line"`
			Status MutantStatus `json:"status"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Line < 1 || !slices.Contains(files, m.File) {
			continue
		}
		switch m.Status {
		case Killed, Survived, TimedOutMutant, Invalid:
			out = append(out, Mutant(m))
		}
	}
	return out
}

// Position is a line of a file.
type Position struct {
	File string
	Line int
}

// MutantCount is what a run says of the lines a task changed: how many of
// the mutants on them were killed, and where the others are, in file then
// line order.
type MutantCount struct {
	Killed, Total int
	Survivors     []Position
}

// CountMutants counts the mutants on changed lines, given by file: a killed
// one and one the tests did not end on as killed, an invalid one not at all.
func CountMutants(mutants []Mutant, changed map[string]map[int]bool) MutantCount {
	var c MutantCount
	for _, m := range mutants {
		if !changed[m.File][m.Line] || m.Status == Invalid {
			continue
		}
		c.Total++
		if m.Status == Survived {
			c.Survivors = append(c.Survivors, Position{m.File, m.Line})
		} else {
			c.Killed++
		}
	}
	slices.SortFunc(c.Survivors, func(a, b Position) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
	})
	return c
}
