package evidence

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The mutants the command reports on changed lines are counted, a killed one
// and one that timed out as killed and an invalid one not at all; every other
// line of its output is ignored, and its exit code decides nothing once it
// has reported one.
func TestMutationRun_CountsTheMutantsOnChangedLines(t *testing.T) {
	t.Parallel()
	out := filepath.Join(t.TempDir(), "out")
	lines := []string{
		`{"file":"b.go","line":7,"status":"survived"}`,
		`{"file":"a.go","line":1,"status":"killed"}`,
		`{"file":"a.go","line":2,"status":"timeout"}`,
		`{"file":"a.go","line":3,"status":"survived"}`,
		`{"file":"a.go","line":3,"status":"invalid"}`,
		`{"file":"b.go","line":9,"status":"killed"}`,
		`{"file":"c.go","line":1,"status":"killed"}`,
		`{"file":"a.go","line":0,"status":"killed"}`,
		`{"file":"a.go","line":2,"status":"weird"}`,
		`{"file":"a.go","line":"2","status":"killed"}`,
		`not json`,
		`{"test":"x"}`,
	}
	if err := os.WriteFile(out, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed := map[string]map[int]bool{"a.go": {1: true, 2: true, 3: true}, "b.go": {7: true}}
	for name, exit := range map[string]string{"exit 0": "0", "exit 1": "1"} {
		t.Run(name, func(t *testing.T) {
			stub := script(t, "mutate", "cat '"+out+"'; exit "+exit)
			mutants, err := (MutationRunner{Command: stub + " {files} {tests}", Dir: t.TempDir()}).Run([]string{"a.go", "b.go"}, []string{"T"})
			if err != nil {
				t.Fatal(err)
			}
			got := CountMutants(mutants, changed)
			if got.Killed != 2 || got.Total != 4 {
				t.Errorf("killed %d of %d; want 2 of 4", got.Killed, got.Total)
			}
			if want := []Position{{"a.go", 3}, {"b.go", 7}}; !slices.Equal(got.Survivors, want) {
				t.Errorf("survivors %v; want %v", got.Survivors, want)
			}
		})
	}
}

// A line of any length before a mutant line does not hide it.
func TestMutationRun_ReadsAMutantAfterAVeryLongLine(t *testing.T) {
	t.Parallel()
	stub := script(t, "mutate", "head -c 17000000 /dev/zero | tr '\\0' x; echo; echo '"+`{"file":"a.go","line":1,"status":"killed"}`+"'")
	mutants, err := (MutationRunner{Command: stub + " {files} {tests}", Dir: t.TempDir()}).Run([]string{"a.go"}, []string{"T"})
	if err != nil || !slices.Equal(mutants, []Mutant{{"a.go", 1, Killed}}) {
		t.Errorf("mutants %v, error %v; want the one killed", mutants, err)
	}
}

// A command without a place for the files or for the tests is not started.
func TestMutationRun_RefusesACommandWithoutItsPlaceholders(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"mutate {tests}", "mutate {files}"} {
		_, err := (MutationRunner{Command: command, Dir: t.TempDir()}).Run([]string{"a.go"}, []string{"T"})
		var failure *Failure
		if !errors.As(err, &failure) || failure.Kind != Unsplittable || !strings.Contains(failure.Message, command) {
			t.Errorf("%s: error %v; want a failure of kind %s naming the command", command, err, Unsplittable)
		}
	}
}
