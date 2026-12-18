package specgen

import (
	"math/rand/v2"

	"github.com/agent-fox-dev/spec/afspec"
)

// discriminationLimit is how many of the criteria that are neither unwanted
// nor shared the discrimination rubric reads in a plan that has more.
const discriminationLimit = 20

// maxDiscriminationSeed is the largest seed drawn, 2^53-1, so that a JSON
// reader that holds numbers as doubles keeps it exact.
const maxDiscriminationSeed = 1<<53 - 1

// discriminationSample are the ids of the criteria the discrimination rubric
// reads, in plan order: every unwanted criterion and every criterion whose
// check is another's, where most of the flaws a wrong implementation slips
// through are, and of the others every one, unless the plan holds more than
// discriminationLimit criteria and more than discriminationLimit others.
// Then seed chooses discriminationLimit of them, the same ones every time.
func discriminationSample(plan *afspec.PartialSpec, seed uint64) []string {
	all, others := criteriaOf(plan)
	chosen := map[int]bool{}
	if needsSample(len(all), len(others)) {
		gen := rand.New(rand.NewPCG(seed, seed))
		for _, k := range gen.Perm(len(others))[:discriminationLimit] {
			chosen[others[k]] = true
		}
	}
	ids := []string{}
	for i, c := range all {
		if alwaysRead(c) || len(chosen) == 0 || chosen[i] {
			ids = append(ids, c.Id)
		}
	}
	return ids
}

// drawDiscriminationSample draws the criteria the discrimination rubric
// reads, and the seed it drew them with, nil when the rubric reads every
// criterion.
func drawDiscriminationSample(plan *afspec.PartialSpec) ([]string, *uint64) {
	if all, others := criteriaOf(plan); !needsSample(len(all), len(others)) {
		return discriminationSample(plan, 0), nil
	}
	seed := rand.Uint64N(maxDiscriminationSeed) + 1
	return discriminationSample(plan, seed), &seed
}

// criteriaOf are the plan's criteria in plan order, and the positions of
// those the rubric does not always read.
func criteriaOf(plan *afspec.PartialSpec) (all []afspec.Criterion, others []int) {
	if plan == nil || plan.Requirements == nil {
		return nil, nil
	}
	for _, r := range plan.Requirements.Requirements {
		all = append(all, r.Criteria...)
	}
	for i, c := range all {
		if !alwaysRead(c) {
			others = append(others, i)
		}
	}
	return all, others
}

func alwaysRead(c afspec.Criterion) bool {
	return c.Pattern == afspec.CriterionPatternUnwanted || c.Check.SameAs != nil
}

func needsSample(total, others int) bool {
	return total > discriminationLimit && others > discriminationLimit
}
