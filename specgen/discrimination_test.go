package specgen

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/agent-fox-dev/spec/afspec"
)

// samplePlan is a plan of one requirement whose criteria are, in order, of
// the kinds given: 'u' an unwanted criterion with its own check, 's' one
// whose check is another's, 'o' any other.
func samplePlan(kinds string) *afspec.PartialSpec {
	unit, other := afspec.CheckKindUnit, "REQ-1.1"
	req := afspec.Requirement{Id: "REQ-1"}
	for i, k := range kinds {
		c := afspec.Criterion{Id: fmt.Sprintf("REQ-1.%d", i+1), Pattern: afspec.CriterionPatternEventDriven,
			Action: "act", Check: afspec.Check{Kind: &unit}}
		switch k {
		case 'u':
			c.Pattern = afspec.CriterionPatternUnwanted
		case 's':
			c.Check = afspec.Check{SameAs: &other}
		}
		req.Criteria = append(req.Criteria, c)
	}
	return &afspec.PartialSpec{Requirements: &afspec.RequirementsV3Json{Requirements: []afspec.Requirement{req}}}
}

// The discrimination rubric reads every unwanted and every shared criterion,
// and of the others all of them, unless the plan holds more than 20
// criteria and more than 20 others: then 20 of them, chosen with a seed
// drawn for the purpose, and the same 20 for the same seed every time.
func TestDiscriminationSample_ReadsTheFailuresTheSharedAndTwentyOthers(t *testing.T) {
	const maxSeed = 1<<53 - 1
	gen := rand.New(rand.NewPCG(7, 11))
	plans := []string{
		"",
		repeat('o', 20), // 20 in all, 20 others: all, no seed
		repeat('o', 21), // 21 in all, 21 others: 20 others, a seed
		repeat('u', 5) + repeat('s', 5) + repeat('o', 20), // 30 in all, 20 others: all, no seed
	}
	for range 300 {
		var kinds []byte
		for _, k := range []byte{'u', 's', 'o'} {
			for range gen.IntN(41) {
				kinds = append(kinds, k)
			}
		}
		gen.Shuffle(len(kinds), func(i, j int) { kinds[i], kinds[j] = kinds[j], kinds[i] })
		plans = append(plans, string(kinds))
	}
	for _, kinds := range plans {
		plan := samplePlan(kinds)
		ids, seed := drawDiscriminationSample(plan)
		others := 0
		for i, k := range kinds {
			if k == 'o' {
				others++
				continue
			}
			if id := fmt.Sprintf("REQ-1.%d", i+1); !slices.Contains(ids, id) {
				t.Fatalf("%q: %s is not read", kinds, id)
			}
		}
		samples := len(kinds) > 20 && others > 20
		wantOthers := others
		if samples {
			wantOthers = 20
		}
		if got := len(ids) - (len(kinds) - others); got != wantOthers {
			t.Fatalf("%q: %d others read, want %d", kinds, got, wantOthers)
		}
		position := -1
		for _, id := range ids {
			var n int
			if _, err := fmt.Sscanf(id, "REQ-1.%d", &n); err != nil || n < 1 || n > len(kinds) {
				t.Fatalf("%q: %q is not a criterion of the plan", kinds, id)
			}
			if n-1 <= position {
				t.Fatalf("%q: %v is not in plan order without repeats", kinds, ids)
			}
			position = n - 1
		}
		if (seed != nil) != samples {
			t.Fatalf("%q: a seed %v, want one %v", kinds, seed, samples)
		}
		if seed == nil {
			continue
		}
		if *seed < 1 || *seed > maxSeed {
			t.Fatalf("%q: seed %d outside 1..2^53-1", kinds, *seed)
		}
		// The same plan and seed choose the same criteria.
		if again := discriminationSample(plan, *seed); !slices.Equal(again, ids) {
			t.Fatalf("%q: seed %d chose %v, then %v", kinds, *seed, ids, again)
		}
	}
}

// Another seed chooses other criteria: the seed is what chooses them.
func TestDiscriminationSample_ChoosesWithItsSeed(t *testing.T) {
	plan := samplePlan(repeat('o', 40))
	if one, two := discriminationSample(plan, 1), discriminationSample(plan, 2); slices.Equal(one, two) {
		t.Errorf("seeds 1 and 2 both chose %v", one)
	}
}

func repeat(b byte, n int) string {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return string(out)
}
