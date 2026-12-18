// Package authoring holds the checks on how a package is written that are not
// the format's rules: a vague word in a criterion, a check whose shape lets a
// wrong implementation through, a step or touches entry that names a line of
// a file, and a test command from an ecosystem the project does not have.
//
// The format's validation matches no words (format §0, rule 3; ADR 18), so
// none of these is part of a package's verdict and none makes it invalid.
// spec sends them back to a generation phase once, while it can still act on
// them (ADR 04); speca --validate reports them beside the verdict as hints,
// for whoever writes a package by hand or in a session (ADR 20).
package authoring

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/internal/project"
)

// The checks, as each hint names its own.
const (
	CheckVagueLanguage      = "vague_language"
	CheckLineReference      = "line_reference"
	CheckForeignTestCommand = "foreign_test_command"
	CheckLimitOneSide       = "check_limit_one_side"
	CheckForAnyNotProperty  = "check_for_any_not_property"
	CheckUnwantedShared     = "check_unwanted_shared"
	CheckChecksMostlyShared = "checks_mostly_shared"
)

// vagueWordsRe matches the words the format asks a criterion to avoid
// (§6.5.4). The PRD review and the plan review rubrics list the same words.
var vagueWordsRe = regexp.MustCompile(`(?i)\b(appropriate|properly|correctly|reasonable|relevant|adequate|suitable|as needed|if necessary|etc)\b`)

// lineReferenceRe matches a reference to a line of a file: a path with an
// extension followed by a colon and a line or a range (`afspec/afspec.go:88`,
// `render.go:12-30`), or the word line or lines followed by a number.
var lineReferenceRe = regexp.MustCompile(`(?i)(\b[\w./-]+\.[A-Za-z0-9]+:\d+(?:-\d+)?\b|\blines? \d+\b)`)

// Hints are every hint on a loaded package: the vague words of its criteria,
// the check shapes that let a wrong implementation through, the line
// references of its tasks, and its foreign test commands under profile, in
// that order. A package missing an artifact gets the hints of the
// ones it has.
func Hints(spec *afspec.Spec, profile project.Profile) []afspec.ValidationEntry {
	out := []afspec.ValidationEntry{}
	if spec == nil {
		return out
	}
	out = append(out, VagueWords(spec.Requirements)...)
	out = append(out, CheckShapes(spec.Requirements)...)
	out = append(out, LineReferences(spec.Tasks)...)
	out = append(out, ForeignTestCommands(spec.Tasks, profile)...)
	return out
}

func hint(check, artifact, entity, msg string) afspec.ValidationEntry {
	return afspec.ValidationEntry{Category: "warning", Check: check, Artifact: artifact, EntityID: entity, Message: msg}
}

// VagueWords names each vague word in a criterion's action and condition, in
// that order of fields.
func VagueWords(r *afspec.RequirementsV3Json) []afspec.ValidationEntry {
	if r == nil {
		return nil
	}
	var out []afspec.ValidationEntry
	for _, req := range r.Requirements {
		for _, c := range req.Criteria {
			fields := []struct{ name, text string }{{"action", c.Action}}
			if c.Condition != nil {
				fields = append(fields, struct{ name, text string }{"condition", *c.Condition})
			}
			for _, f := range fields {
				for _, match := range vagueWordsRe.FindAllString(f.text, -1) {
					out = append(out, hint(CheckVagueLanguage, "requirements.json", c.Id,
						fmt.Sprintf("vague term %q in field %s of criterion %s", strings.ToLower(match), f.name, c.Id)))
				}
			}
		}
	}
	return out
}

// LineReferences names each step and touches entry of a task that points at
// a line of a file, which is wrong after the first commit that moves it.
func LineReferences(t *afspec.TasksV3Json) []afspec.ValidationEntry {
	if t == nil {
		return nil
	}
	var out []afspec.ValidationEntry
	for _, task := range t.Tasks {
		id := fmt.Sprint(task.Id)
		for i, step := range task.Steps {
			for _, ref := range lineReferenceRe.FindAllString(step, -1) {
				out = append(out, hint(CheckLineReference, "tasks.json", id,
					fmt.Sprintf("step %d.%d names a line of a file, %q: say the behaviour or the decision, and name the file in touches", task.Id, i+1, ref)))
			}
		}
		for _, path := range task.Touches {
			for _, ref := range lineReferenceRe.FindAllString(path, -1) {
				out = append(out, hint(CheckLineReference, "tasks.json", id,
					fmt.Sprintf("touches entry %q of task %d names a line of a file, %q: name the file alone", path, task.Id, ref)))
			}
		}
	}
	return out
}

// ForeignTestCommands names each test command of the plan whose program
// belongs to a known ecosystem the project does not have, with the project's
// own command where it has one. It is the check spec refuses a tasks
// artifact on (project.Profile.AuditTasks), reported instead of refused.
func ForeignTestCommands(t *afspec.TasksV3Json, profile project.Profile) []afspec.ValidationEntry {
	if t == nil {
		return nil
	}
	commands := map[string]string{"all_tests": t.TestCommands.AllTests, "linter": t.TestCommands.Linter}
	if t.TestCommands.SpecTests != nil {
		commands["spec_tests"] = *t.TestCommands.SpecTests
	}
	if t.TestCommands.AffectedTests != nil {
		commands["affected_tests"] = *t.TestCommands.AffectedTests
	}
	var out []afspec.ValidationEntry
	for _, f := range profile.ForeignCommands(commands) {
		msg := fmt.Sprintf("%s, but this project is %s (detected from %s)", f, profile.Language, profile.Manifest)
		if own := ownCommand(profile, f.Field); own != "" {
			msg += fmt.Sprintf("; the project's own is %q", own)
		}
		out = append(out, hint(CheckForeignTestCommand, "tasks.json", "test_commands."+f.Field, msg))
	}
	return out
}

// ownCommand is the project's command for a test_commands field, or "" when
// detection found none or the field has no project-wide equivalent.
func ownCommand(p project.Profile, field string) string {
	switch field {
	case "all_tests":
		return p.AllTests
	case "linter":
		return p.Linter
	}
	return ""
}

// CheckShapes are the hints on the shapes of the checks that let a wrong
// implementation through, in their order: the limits checked on one side,
// the for-any criteria without a property check, the unwanted criteria that
// share a check, and a package whose checks are mostly shared.
func CheckShapes(r *afspec.RequirementsV3Json) []afspec.ValidationEntry {
	var out []afspec.ValidationEntry
	out = append(out, LimitOneSide(r)...)
	out = append(out, ForAnyNotProperty(r)...)
	out = append(out, UnwantedShared(r)...)
	return append(out, MostlyShared(r)...)
}

// limitRe matches a whole number right after a phrase that states a limit.
// The digits are taken only when no decimal point or comma and another digit
// follow, so 1.5 and 1,000 are not the limits 1.
var limitRe = regexp.MustCompile(`(?i)\b(?:at most|at least|more than|fewer than|less than|up to|exceeds|within)\s+(\d+)([.,]\d)?`)

// LimitOneSide names each limit a criterion states whose check names fewer
// than two of the values beside it: a check that asserts only one side of a
// limit passes an implementation that is off by one.
func LimitOneSide(r *afspec.RequirementsV3Json) []afspec.ValidationEntry {
	var out []afspec.ValidationEntry
	eachOwnCheck(r, func(c afspec.Criterion) {
		pseudocode := ""
		if c.Check.Pseudocode != nil {
			pseudocode = *c.Check.Pseudocode
		}
		seen := map[uint64]bool{}
		for _, text := range []string{deref(c.Condition), c.Action} {
			for _, m := range limitRe.FindAllStringSubmatch(text, -1) {
				if m[2] != "" {
					continue
				}
				n, err := strconv.ParseUint(m[1], 10, 63)
				if err != nil || seen[n] {
					continue
				}
				seen[n] = true
				if namedNeighbours(pseudocode, n) >= 2 {
					continue
				}
				values := fmt.Sprintf("%d, %d and %d", n-1, n, n+1)
				if n == 0 {
					values = "0 and 1"
				}
				out = append(out, hint(CheckLimitOneSide, "requirements.json", c.Id, fmt.Sprintf(
					"criterion %s states the limit %d, and its check's pseudocode names fewer than two of %s: "+
						"assert the limit and one past it", c.Id, n, values)))
			}
		}
	})
	return out
}

// namedNeighbours counts which of n-1 (for n above 0), n and n+1 the text
// holds as a number of its own, with no digit right before or after it.
func namedNeighbours(text string, n uint64) int {
	values := []uint64{n, n + 1}
	if n > 0 {
		values = append(values, n-1)
	}
	count := 0
	for _, v := range values {
		if holdsNumber(text, strconv.FormatUint(v, 10)) {
			count++
		}
	}
	return count
}

func holdsNumber(text, digits string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], digits)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(digits)
		if (start == 0 || !isDigit(text[start-1])) && (end == len(text) || !isDigit(text[end])) {
			return true
		}
		from = start + 1
	}
}

func isDigit(b byte) bool { return '0' <= b && b <= '9' }

// ForAnyNotProperty names each criterion that says it holds for any or every
// input and whose check is not a property check: a table of chosen inputs
// passes an implementation that is right for those inputs only.
func ForAnyNotProperty(r *afspec.RequirementsV3Json) []afspec.ValidationEntry {
	var out []afspec.ValidationEntry
	eachOwnCheck(r, func(c afspec.Criterion) {
		action := strings.ToLower(strings.TrimSpace(c.Action))
		if !strings.HasPrefix(action, "for any ") && !strings.HasPrefix(action, "for every ") {
			return
		}
		kind := ""
		if c.Check.Kind != nil {
			kind = string(*c.Check.Kind)
		}
		if kind == string(afspec.CheckKindProperty) {
			return
		}
		out = append(out, hint(CheckForAnyNotProperty, "requirements.json", c.Id, fmt.Sprintf(
			"criterion %s says for any, and its check is a %s check: a table of chosen inputs does not check every input; "+
				"make it a property check over the input domain, or name the inputs the criterion covers", c.Id, kind)))
	})
	return out
}

// UnwantedShared names each unwanted criterion whose check is another's: the
// contract of an error case is asserted only if the shared check asserts it.
func UnwantedShared(r *afspec.RequirementsV3Json) []afspec.ValidationEntry {
	var out []afspec.ValidationEntry
	eachCriterion(r, func(c afspec.Criterion) {
		if c.Pattern != afspec.CriterionPatternUnwanted || c.Check.SameAs == nil {
			return
		}
		out = append(out, hint(CheckUnwantedShared, "requirements.json", c.Id, fmt.Sprintf(
			"criterion %s is unwanted and shares the check of %s: its contract is asserted only if that check asserts it",
			c.Id, *c.Check.SameAs)))
	})
	return out
}

// MostlyShared names a package in which more than half of the criteria share
// another criterion's or a path's check.
func MostlyShared(r *afspec.RequirementsV3Json) []afspec.ValidationEntry {
	shared, total := 0, 0
	eachCriterion(r, func(c afspec.Criterion) {
		total++
		if c.Check.SameAs != nil {
			shared++
		}
	})
	if 2*shared <= total {
		return nil
	}
	return []afspec.ValidationEntry{hint(CheckChecksMostlyShared, "requirements.json", r.SpecId, fmt.Sprintf(
		"%d of %d criteria share another check through same_as: a shared check asserts its own criterion's contract, "+
			"not necessarily theirs", shared, total))}
}

// eachCriterion calls f on every criterion, in requirements order.
func eachCriterion(r *afspec.RequirementsV3Json, f func(afspec.Criterion)) {
	if r == nil {
		return
	}
	for _, req := range r.Requirements {
		for _, c := range req.Criteria {
			f(c)
		}
	}
}

// eachOwnCheck calls f on every criterion whose check is its own.
func eachOwnCheck(r *afspec.RequirementsV3Json, f func(afspec.Criterion)) {
	eachCriterion(r, func(c afspec.Criterion) {
		if c.Check.SameAs == nil {
			f(c)
		}
	})
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
