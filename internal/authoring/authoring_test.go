package authoring

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agent-fox-dev/spec/afspec"
	"github.com/agent-fox-dev/spec/internal/project"
)

func goProfile(t *testing.T) project.Profile {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return project.DetectProfile(dir)
}

func messages(entries []afspec.ValidationEntry) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Message)
	}
	return out
}

func TestLineReferenceRe_FindsALineOfAFile(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"edit afspec/afspec.go:88 to add it", []string{"afspec/afspec.go:88"}},
		{"see render.go:12-30", []string{"render.go:12-30"}},
		{"around line 40 of the file", []string{"line 40"}},
		{"Lines 3 to 9", []string{"Lines 3"}},
		{"add RenderedBytes to afspec/render.go", nil},
		{"listen on localhost:8080", nil},
		{"REQ-1.4 shares the check of REQ-1.2", nil},
		{"a timeout of 30s", nil},
	} {
		if got := lineReferenceRe.FindAllString(tc.text, -1); !slices.Equal(got, tc.want) {
			t.Errorf("%q: found %q, want %q", tc.text, got, tc.want)
		}
	}
}

func TestVagueWords_NamesEachWordOfACriterionInFieldOrder(t *testing.T) {
	cond := "the input is handled properly"
	got := VagueWords(&afspec.RequirementsV3Json{Requirements: []afspec.Requirement{{
		Id: "REQ-1", Criteria: []afspec.Criterion{{Id: "REQ-1.1", Condition: &cond, Action: "return a reasonable result, etc"}},
	}}})
	for _, h := range got {
		if h.Category != "warning" || h.Check != CheckVagueLanguage || h.Artifact != "requirements.json" || h.EntityID != "REQ-1.1" {
			t.Errorf("hint %+v", h)
		}
	}
	want := []string{
		`vague term "reasonable" in field action of criterion REQ-1.1`,
		`vague term "etc" in field action of criterion REQ-1.1`,
		`vague term "properly" in field condition of criterion REQ-1.1`,
	}
	if msgs := messages(got); !slices.Equal(msgs, want) {
		t.Errorf("hints = %q, want %q", msgs, want)
	}
}

func TestLineReferences_NamesStepsAndTouches(t *testing.T) {
	got := LineReferences(&afspec.TasksV3Json{Tasks: []afspec.Task{{
		Id:      2,
		Steps:   []string{"Add the field", "Fix the slice around store.go:88"},
		Touches: []string{"store.go", "render.go:12-30"},
	}}})
	want := []string{
		`step 2.2 names a line of a file, "store.go:88": say the behaviour or the decision, and name the file in touches`,
		`touches entry "render.go:12-30" of task 2 names a line of a file, "render.go:12-30": name the file alone`,
	}
	if msgs := messages(got); !slices.Equal(msgs, want) {
		t.Errorf("hints = %q, want %q", msgs, want)
	}
	for _, h := range got {
		if h.Check != CheckLineReference || h.Artifact != "tasks.json" || h.EntityID != "2" {
			t.Errorf("hint %+v", h)
		}
	}
}

func TestForeignTestCommands_NamesTheFieldAndTheProjectsOwnCommand(t *testing.T) {
	spec := "pytest tests/widget"
	got := ForeignTestCommands(&afspec.TasksV3Json{TestCommands: afspec.TestCommands{
		AllTests: "pytest -q", Linter: "go vet ./...", SpecTests: &spec,
	}}, goProfile(t))
	want := []string{
		`test_commands.all_tests is "pytest -q", which is a python command, but this project is go (detected from go.mod); the project's own is "go test ./... -count=1"`,
		`test_commands.spec_tests is "pytest tests/widget", which is a python command, but this project is go (detected from go.mod)`,
	}
	if msgs := messages(got); !slices.Equal(msgs, want) {
		t.Errorf("hints = %q, want %q", msgs, want)
	}
	if got[0].Check != CheckForeignTestCommand || got[0].EntityID != "test_commands.all_tests" {
		t.Errorf("hint %+v", got[0])
	}
}

// The affected-tests command is read as the other test commands are.
func TestForeignTestCommands_ReadsTheAffectedTestsCommand(t *testing.T) {
	for command, want := range map[string]int{"pytest --since {base}": 1, "make test-affected BASE={base}": 0} {
		got := ForeignTestCommands(&afspec.TasksV3Json{TestCommands: afspec.TestCommands{
			AllTests: "go test ./...", Linter: "go vet ./...", AffectedTests: &command,
		}}, goProfile(t))
		if len(got) != want || (want == 1 && (got[0].Check != CheckForeignTestCommand || got[0].EntityID != "test_commands.affected_tests")) {
			t.Errorf("%q: hints %+v; want %d naming affected_tests", command, got, want)
		}
	}
}

// A clean package, a package missing its artifacts and a project of no known
// language all give an empty list, never nil, so a caller can write it as [].
func TestHints_IsEmptyWhenNothingIsFound(t *testing.T) {
	for name, spec := range map[string]*afspec.Spec{
		"nil":      nil,
		"no files": {},
		"clean": {
			Requirements: &afspec.RequirementsV3Json{Requirements: []afspec.Requirement{{Id: "REQ-1",
				Criteria: []afspec.Criterion{{Id: "REQ-1.1", Action: "return the cached widget"}}}}},
			Tasks: &afspec.TasksV3Json{TestCommands: afspec.TestCommands{AllTests: "pytest"},
				Tasks: []afspec.Task{{Id: 1, Steps: []string{"Add the cache"}, Touches: []string{"cache.go"}}}},
		},
	} {
		if got := Hints(spec, project.Profile{}); got == nil || len(got) != 0 {
			t.Errorf("%s: hints = %#v, want []", name, got)
		}
	}
}

func TestHints_OrdersRequirementsThenLinesThenCommands(t *testing.T) {
	got := Hints(&afspec.Spec{
		Requirements: requirements(
			criterion("REQ-1.1", afspec.CriterionPatternEventDriven, "a request arrives", "respond properly", own(afspec.CheckKindUnit, "assert it")),
			criterion("REQ-1.2", afspec.CriterionPatternEventDriven, "a list arrives", "keep at most 6 items", shared("REQ-1.1")),
			criterion("REQ-1.3", afspec.CriterionPatternEventDriven, "a list arrives", "keep up to 9 items", own(afspec.CheckKindUnit, "")),
			criterion("REQ-1.4", afspec.CriterionPatternUbiquitous, "", "for any list, keep its order", own(afspec.CheckKindUnit, "")),
			criterion("REQ-1.5", afspec.CriterionPatternUnwanted, "the list is empty", "refuse it", shared("REQ-1.1")),
			criterion("REQ-1.6", afspec.CriterionPatternEventDriven, "a list arrives", "answer within 5 seconds", own(afspec.CheckKindUnit, "")),
			criterion("REQ-1.7", afspec.CriterionPatternEventDriven, "a map arrives", "keep it", shared("REQ-1.1")),
			criterion("REQ-1.8", afspec.CriterionPatternEventDriven, "a set arrives", "keep it", shared("REQ-1.1")),
			criterion("REQ-1.9", afspec.CriterionPatternEventDriven, "a bag arrives", "keep it", shared("REQ-1.1")),
		),
		Tasks: &afspec.TasksV3Json{TestCommands: afspec.TestCommands{AllTests: "npm test"},
			Tasks: []afspec.Task{{Id: 1, Steps: []string{"see line 4"}}}},
	}, goProfile(t))
	var checks []string
	for _, h := range got {
		checks = append(checks, h.Check)
	}
	want := []string{CheckVagueLanguage, CheckLimitOneSide, CheckLimitOneSide, CheckForAnyNotProperty, CheckUnwantedShared,
		CheckChecksMostlyShared, CheckLineReference, CheckForeignTestCommand}
	if !slices.Equal(checks, want) {
		t.Fatalf("checks = %q, want %q", checks, want)
	}
	if got[1].EntityID != "REQ-1.3" || got[2].EntityID != "REQ-1.6" {
		t.Errorf("the limit hints name %s and %s, want REQ-1.3 then REQ-1.6", got[1].EntityID, got[2].EntityID)
	}
}

// own is a criterion's own check of kind, with pseudocode when it is not "".
func own(kind afspec.CheckKind, pseudocode string) afspec.Check {
	c := afspec.Check{Kind: &kind}
	if pseudocode != "" {
		c.Pseudocode = &pseudocode
	}
	return c
}

// shared is a check that is the same as target's.
func shared(target string) afspec.Check { return afspec.Check{SameAs: &target} }

// criterion is a criterion of pattern with an optional condition.
func criterion(id string, pattern afspec.CriterionPattern, condition, action string, check afspec.Check) afspec.Criterion {
	c := afspec.Criterion{Id: id, Pattern: pattern, Action: action, Check: check}
	if condition != "" {
		c.Condition = &condition
	}
	return c
}

// requirements holds the criteria under one requirement of package 07.
func requirements(criteria ...afspec.Criterion) *afspec.RequirementsV3Json {
	return &afspec.RequirementsV3Json{SpecId: "07", Requirements: []afspec.Requirement{{Id: "REQ-1", Criteria: criteria}}}
}

func TestLimitOneSide_NamesALimitWhoseCheckDoesNotAssertBothSides(t *testing.T) {
	type row struct {
		name, condition, action, pseudocode string
		check                               *afspec.Check
		want                                []string
	}
	rows := []row{
		{name: "both sides named, above", action: "accept at most 20 items", pseudocode: "assert accepts(20); assert refuses(21)"},
		{name: "both sides named, below", action: "accept at most 20 items", pseudocode: "assert accepts(19); assert accepts(20)"},
		{name: "a longer number is not the limit", action: "accept at most 20 items", pseudocode: "assert accepts(200) and refuses(120)", want: []string{"20"}},
		{name: "case is ignored", action: "accept AT MOST 20 items", pseudocode: "assert accepts(20)", want: []string{"20"}},
		{name: "a decimal is no whole number", action: "answer within 1.5 seconds", pseudocode: "assert elapsed < 2"},
		{name: "the limit 0 and one past it", action: "hold at least 0 items", pseudocode: "assert holds(0); assert holds(1)"},
		{name: "the limit 0 alone", action: "hold at least 0 items", pseudocode: "assert holds(0)", want: []string{"0"}},
		{name: "a number with a thousands comma", action: "answer within 1,000 ms", pseudocode: "assert elapsed < 999"},
		{name: "one number stated twice", condition: "the list holds at most 6 items", action: "keep at most 6 of them", pseudocode: "assert len(kept) == 6", want: []string{"6"}},
		{name: "two numbers, condition then action", condition: "the list holds at most 6 items", action: "keep up to 9 of them", pseudocode: "assert kept", want: []string{"6", "9"}},
		{name: "no pseudocode", action: "accept at most 20 items", want: []string{"20"}},
	}
	for _, phrase := range []string{"at most", "at least", "more than", "fewer than", "less than", "up to", "exceeds", "within"} {
		rows = append(rows, row{name: phrase, action: "act on " + phrase + " 20 items", pseudocode: "assert acts(20)", want: []string{"20"}})
	}
	same := shared("REQ-1.2")
	rows = append(rows, row{name: "a shared check", action: "accept at most 20 items", check: &same})
	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			check := own(afspec.CheckKindUnit, tc.pseudocode)
			if tc.check != nil {
				check = *tc.check
			}
			got := LimitOneSide(requirements(criterion("REQ-1.1", afspec.CriterionPatternEventDriven, tc.condition, tc.action, check)))
			if len(got) != len(tc.want) {
				t.Fatalf("hints = %q, want one naming each of %q", messages(got), tc.want)
			}
			for i, h := range got {
				if h.Category != "warning" || h.Check != CheckLimitOneSide || h.Artifact != "requirements.json" || h.EntityID != "REQ-1.1" {
					t.Errorf("hint %+v", h)
				}
				if !strings.Contains(h.Message, "limit "+tc.want[i]+",") {
					t.Errorf("hint %d does not name the limit %s: %s", i, tc.want[i], h.Message)
				}
			}
		})
	}
}

func TestForAnyNotProperty_NamesAForAnyCriterionWithoutAPropertyCheck(t *testing.T) {
	for _, tc := range []struct {
		name, action string
		check        afspec.Check
		want         string
	}{
		{"for any, unit", "for any input, return the same result", own(afspec.CheckKindUnit, "a table"), "unit"},
		{"For every, integration", "  For every package, keep its order", own(afspec.CheckKindIntegration, ""), "integration"},
		{"for any, property", "for any input, return the same result", own(afspec.CheckKindProperty, ""), ""},
		{"for any, shared", "for any input, return the same result", shared("REQ-1.2"), ""},
		{"for any later in the action", "return the result for any input", own(afspec.CheckKindUnit, ""), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ForAnyNotProperty(requirements(criterion("REQ-1.1", afspec.CriterionPatternUbiquitous, "", tc.action, tc.check)))
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("hints = %q, want none", messages(got))
				}
				return
			}
			if len(got) != 1 || got[0].Check != CheckForAnyNotProperty || got[0].EntityID != "REQ-1.1" || got[0].Artifact != "requirements.json" {
				t.Fatalf("hints = %+v, want one on REQ-1.1", got)
			}
			if !strings.Contains(got[0].Message, "is a "+tc.want+" check") {
				t.Errorf("the hint does not name the kind %s: %s", tc.want, got[0].Message)
			}
		})
	}
}

func TestUnwantedShared_NamesAnUnwantedCriterionWithASharedCheck(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pattern afspec.CriterionPattern
		check   afspec.Check
		names   string
	}{
		{"unwanted, shared with a criterion", afspec.CriterionPatternUnwanted, shared("REQ-1.1"), "REQ-1.1"},
		{"unwanted, shared with a path", afspec.CriterionPatternUnwanted, shared("PATH-1"), "PATH-1"},
		{"unwanted, its own check", afspec.CriterionPatternUnwanted, own(afspec.CheckKindUnit, "assert refused"), ""},
		{"event driven, shared", afspec.CriterionPatternEventDriven, shared("REQ-1.1"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := UnwantedShared(requirements(criterion("REQ-1.2", tc.pattern, "the input is empty", "refuse it", tc.check)))
			if tc.names == "" {
				if len(got) != 0 {
					t.Fatalf("hints = %q, want none", messages(got))
				}
				return
			}
			if len(got) != 1 || got[0].Check != CheckUnwantedShared || got[0].EntityID != "REQ-1.2" || got[0].Artifact != "requirements.json" {
				t.Fatalf("hints = %+v, want one on REQ-1.2", got)
			}
			if !strings.Contains(got[0].Message, tc.names) || !strings.Contains(got[0].Message, "contract") {
				t.Errorf("the hint does not name %s and the contract: %s", tc.names, got[0].Message)
			}
		})
	}
}

func TestMostlyShared_NamesAPackageWhoseCriteriaMostlyShareChecks(t *testing.T) {
	for _, tc := range []struct{ shared, total int }{{2, 4}, {3, 5}, {3, 4}, {1, 1}, {0, 0}} {
		t.Run(fmt.Sprintf("%d of %d", tc.shared, tc.total), func(t *testing.T) {
			var criteria []afspec.Criterion
			for i := range tc.total {
				check := own(afspec.CheckKindUnit, "assert it")
				if i < tc.shared {
					check = shared("REQ-9.9")
				}
				criteria = append(criteria, criterion(fmt.Sprintf("REQ-1.%d", i+1), afspec.CriterionPatternUbiquitous, "", "act", check))
			}
			got := MostlyShared(requirements(criteria...))
			if 2*tc.shared <= tc.total {
				if len(got) != 0 {
					t.Fatalf("hints = %q, want none", messages(got))
				}
				return
			}
			if len(got) != 1 || got[0].Check != CheckChecksMostlyShared || got[0].EntityID != "07" || got[0].Artifact != "requirements.json" {
				t.Fatalf("hints = %+v, want one on the package 07", got)
			}
			if want := fmt.Sprintf("%d of %d criteria", tc.shared, tc.total); !strings.Contains(got[0].Message, want) {
				t.Errorf("the hint does not say %q: %s", want, got[0].Message)
			}
		})
	}
}
