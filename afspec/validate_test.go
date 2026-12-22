package afspec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The checked-in fixtures satisfy schema validation and every rule C1 to C8.
func TestValidate_AcceptsEveryValidFixture(t *testing.T) {
	for _, fixture := range validFixtures {
		t.Run(filepath.Base(fixture), func(t *testing.T) {
			result := loadFixture(t, fixture).Validate()
			if !result.Valid {
				t.Fatalf("Validate reported %d errors on a valid fixture: %v", len(result.Errors), result.Errors)
			}
		})
	}
}

// The evidence of a task and the contract hash are optional: a package
// validates with or without them, and one that breaks their shape does not.
func TestValidate_TakesTheEvidenceAndTheContractHashAsOptional(t *testing.T) {
	hash := strings.Repeat("a", 64)
	withEvidence := func(s *Spec) {
		s.Progress = s.CompleteTaskStates(nil)
		s.Progress.Tasks[0].Evidence = []EvidenceEntry{{Covers: "REQ-1.1", Tests: []EvidenceTest{{Test: "./p:TestA", Failed: &EvidenceRun{At: "2026-11-13T10:00:00Z"}}}}}
	}
	for name, tc := range map[string]struct {
		edit  func(s *Spec)
		valid bool
	}{
		"neither":            {func(*Spec) {}, true},
		"evidence on a task": {withEvidence, true},
		"a contract hash of both files": {func(s *Spec) {
			s.ContractHash = map[string]string{RequirementsFileName: hash, TasksFileName: hash}
		}, true},
		"a contract hash without tasks.json": {func(s *Spec) { s.ContractHash = map[string]string{RequirementsFileName: hash} }, false},
		"a contract hash with a third file": {func(s *Spec) {
			s.ContractHash = map[string]string{RequirementsFileName: hash, TasksFileName: hash, "prd.md": hash}
		}, false},
		"a contract hash of 63 digits": {func(s *Spec) {
			s.ContractHash = map[string]string{RequirementsFileName: hash[1:], TasksFileName: hash}
		}, false},
		"an evidence entry without covers": {func(s *Spec) { withEvidence(s); s.Progress.Tasks[0].Evidence[0].Covers = "" }, false},
		"an evidence entry without tests":  {func(s *Spec) { withEvidence(s); s.Progress.Tasks[0].Evidence[0].Tests = nil }, false},
		"a test identifier with a line break": {func(s *Spec) {
			withEvidence(s)
			s.Progress.Tasks[0].Evidence[0].Tests[0].Test = "a\nb"
		}, false},
		"a criterion that amends one of another package": {func(s *Spec) { amend(s, "05:REQ-1.1") }, true},
		"a criterion that amends 20": {func(s *Spec) {
			var entries []string
			for i := range 20 {
				entries = append(entries, fmt.Sprintf("05:REQ-1.%d", i+1))
			}
			amend(s, entries...)
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := loadFixture(t, fixtureValidSpec)
			tc.edit(s)
			v := s.Validate()
			if v.Valid != tc.valid {
				t.Fatalf("valid %v, errors %v; want valid %v", v.Valid, v.Errors, tc.valid)
			}
			if !tc.valid && !hasCheck(v, "json_schema") {
				t.Errorf("errors %v; want a json_schema error", v.Errors)
			}
		})
	}

	// Every version 3 package of this repository keeps its verdict.
	for _, root := range []string{filepath.Join("..", ".specs"), filepath.Join("..", ".specs", "archive")} {
		names, err := ListSpecDirs(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			s, err := LoadSpec(filepath.Join(root, name))
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			if v := s.Validate(); s.SchemaVersion == SchemaVersion && !v.Valid {
				t.Errorf("%s no longer validates: %v", name, v.Errors)
			}
		}
	}

	// The environment of a check or a smoke check, the record of a test run
	// there, and the commit and the patch of a failing run are optional too.
	commit, sha := strings.Repeat("c", 40), strings.Repeat("d", 64)
	for name, edit := range map[string]func(dir string){
		"an environment on a check":                withEnvironment(t, "cluster"),
		"an environment of 40 characters":          withEnvironment(t, strings.Repeat("a", 39)+"b"),
		"the record of a test run there":           withRunRecord(t, func(map[string]any) {}),
		"a failing run with its commit":            withFailedRun(t, map[string]any{"commit": commit}),
		"a failing run with commit and patch":      withFailedRun(t, map[string]any{"commit": commit, "patch": sha}),
		"a failing run whose patch was not stored": withFailedRun(t, map[string]any{"commit": sha, "patch_not_stored": true}),
		"an environment on a smoke check": func(dir string) {
			editRaw(t, filepath.Join(dir, RequirementsFileName), func(m map[string]any) { firstSmoke(m)["environment"] = "k8s-cluster" })
		},
	} {
		dir := copyFixture(t, fixtureValidSpec)
		edit(dir)
		if v := loadFixture(t, dir).Validate(); !v.Valid {
			t.Errorf("%s: errors %v; want it valid", name, v.Errors)
		}
	}

	// What a close records about its test files, the files a task touches
	// and a forced close is optional too.
	dir := copyFixture(t, fixtureValidSpec)
	rawProgress(t, dir, func(tasks []map[string]any) { recordedTask(tasks[0]) })
	if v := loadFixture(t, dir).Validate(); !v.Valid {
		t.Errorf("a progress that holds files, changed_after_red, touched and forced: errors %v; want it valid", v.Errors)
	}
}

// The proofs of format v2 that moved into the schema: a criterion without a
// check, a path without a smoke check, and a check that mixes its two forms
// cannot be written at all.
func TestValidateSchema_RequiresACheckAndASmokeCheck(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Spec)
		path   string
	}{
		{"a criterion with no check", func(s *Spec) { s.Requirements.Requirements[0].Criteria[0].Check = Check{} }, "/requirements/0/criteria/0/check"},
		{"a check with both forms", func(s *Spec) {
			c := &s.Requirements.Requirements[0].Criteria[0]
			c.Check.SameAs = strPtr("REQ-1.2")
		}, "/requirements/0/criteria/0/check"},
		{"a path with no real components", func(s *Spec) { s.Requirements.ExecutionPaths[0].Smoke.RealComponents = nil }, "/execution_paths/0/smoke"},
		{"a path with no end state", func(s *Spec) { s.Requirements.ExecutionPaths[0].Smoke.EndState = []string{} }, "/execution_paths/0/smoke/end_state"},
		{"a complex_event criterion", func(s *Spec) { s.Requirements.Requirements[0].Criteria[0].Pattern = "complex_event" }, "/requirements/0/criteria/0/pattern"},
		{"a task with tests", func(s *Spec) { s.Tasks.Tasks[0].Criteria = nil }, "/tasks/0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := mutateFixture(t, tc.mutate).ValidateSchema()
			if result.Valid {
				t.Fatal("the schema accepted the package")
			}
			found := false
			for _, e := range result.Errors {
				if e.Check == "json_schema" && strings.HasPrefix(e.Path, tc.path) {
					found = true
				}
			}
			if !found {
				t.Errorf("no json_schema error under %s; got %+v", tc.path, result.Errors)
			}
		})
	}
}

// One case per way of breaking each cross-file rule of §10.2. entity, when
// set, is the id the error must name; message, when set, a phrase it must
// contain.
func TestValidateCrossFile_ReportsEachBrokenRule(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mutate  func(*Spec)
		check   string
		entity  string
		message string
	}{
		{name: "requirements disagrees on spec_id", check: "C1",
			mutate: func(s *Spec) { s.Requirements.SpecId = "99" }},
		{name: "tasks disagrees on spec_name", check: "C1",
			mutate: func(s *Spec) { s.Tasks.SpecName = "other_name" }},
		{name: "progress disagrees on spec_id", check: "C1",
			mutate: func(s *Spec) { s.Progress.SpecId = "99" }},
		{name: "folder name disagrees with spec_id", check: "C1",
			mutate: func(s *Spec) { s.Dir = "/tmp/07_test_feature" }},

		{name: "criterion ID in the wrong format", check: "C2",
			mutate: func(s *Spec) { s.Requirements.Requirements[0].Criteria[0].Id = "REQ-1.E1" }},
		{name: "requirement ID carries a spec prefix", check: "C2",
			mutate: func(s *Spec) { s.Requirements.Requirements[0].Id = "01-REQ-1" }},
		{name: "duplicate task ID", check: "C2",
			mutate: func(s *Spec) { s.Tasks.Tasks[1].Id = s.Tasks.Tasks[0].Id }},
		{name: "criterion listed under the wrong requirement", check: "C2",
			mutate: func(s *Spec) { s.Requirements.Requirements[1].Criteria[0].Id = "REQ-1.9" }},
		{name: "duplicate path ID", check: "C2",
			mutate: func(s *Spec) {
				s.Requirements.ExecutionPaths = append(s.Requirements.ExecutionPaths, s.Requirements.ExecutionPaths[0])
			}},

		{name: "same_as names an unknown criterion", check: "C3", entity: "REQ-2.1", message: "REQ-9.9",
			mutate: func(s *Spec) { s.Requirements.Requirements[1].Criteria[0].Check = SameAs("REQ-9.9") }},
		{name: "same_as names the criterion itself", check: "C3", entity: "REQ-2.1",
			mutate: func(s *Spec) { s.Requirements.Requirements[1].Criteria[0].Check = SameAs("REQ-2.1") }},
		{name: "same_as chains through a shared check", check: "C3", entity: "REQ-1.3", message: "itself shared",
			mutate: func(s *Spec) {
				s.Requirements.Requirements[0].Criteria[1].Check = SameAs("REQ-1.1")
				s.Requirements.Requirements[0].Criteria[2].Check = SameAs("REQ-1.2")
			}},

		{name: "task names an unknown criterion", check: "C4",
			mutate: func(s *Spec) { s.Tasks.Tasks[0].Criteria = []string{"REQ-8"} }},
		{name: "depends_on names a missing task", check: "C4",
			mutate: func(s *Spec) { s.Tasks.Tasks[1].DependsOn = []int{42} }},
		{name: "depends_on names a later task", check: "C4", message: "lower task IDs",
			mutate: func(s *Spec) { s.Tasks.Tasks[0].DependsOn = []int{2} }},

		{name: "criterion claimed by no task", check: "C5", entity: "REQ-2.1",
			mutate: func(s *Spec) { s.Tasks.Tasks[1].Criteria = []string{"REQ-1.1"} }},

		// REQ-1.2 is the unwanted criterion.
		{name: "unwanted criterion without a contract", check: "C6", entity: "REQ-1.2",
			mutate: func(s *Spec) { s.Requirements.Requirements[0].Criteria[1].Contract = nil }},

		{name: "a full package without a path", check: "C7", message: "profile: lite",
			mutate: func(s *Spec) { s.Requirements.ExecutionPaths = nil }},
		{name: "a lite package with a path", check: "C7", message: "lite",
			mutate: func(s *Spec) { s.Profile = ProfileLite }},
		{name: "a lite package with four requirements", check: "C7", message: "at most 3",
			mutate: func(s *Spec) {
				s.Profile = ProfileLite
				s.Requirements.ExecutionPaths = nil
				for i := 3; i <= 5; i++ {
					s.Requirements.Requirements = append(s.Requirements.Requirements, Requirement{
						Id: fmt.Sprintf("REQ-%d", i), Title: "more",
						Criteria: []Criterion{UbiquitousCriterion(fmt.Sprintf("REQ-%d.1", i), "", "do").WithCheck(CheckKindUnit, nil, "")},
					})
					s.Tasks.Tasks[0].Criteria = append(s.Tasks.Tasks[0].Criteria, fmt.Sprintf("REQ-%d", i))
				}
			}},

		{name: "a progress entry for a task that is not in the plan", check: "C8", entity: "9",
			mutate: func(s *Spec) { s.Progress.Tasks = append(s.Progress.Tasks, TaskProgress{Id: 9, State: TaskStateDone}) }},
		{name: "two progress entries for one task", check: "C8", entity: "1", message: "twice",
			mutate: func(s *Spec) { s.Progress.Tasks = append(s.Progress.Tasks, TaskProgress{Id: 1, State: TaskStateDone}) }},
	} {
		t.Run(tc.check+" "+tc.name, func(t *testing.T) {
			result := mutateFixture(t, tc.mutate).ValidateCrossFile()
			if result.Valid {
				t.Fatalf("ValidateCrossFile reported the spec as valid; want a %s violation", tc.check)
			}
			if !hasCheck(result, tc.check) {
				t.Fatalf("no %s error; got checks %v (messages: %v)", tc.check, errorChecks(result), result.Errors)
			}
			if tc.entity != "" && !hasEntityID(result, tc.entity) {
				t.Errorf("%s did not name %s; got %v", tc.check, tc.entity, result.Errors)
			}
			if tc.message != "" && !strings.Contains(strings.Join(messages(result), " "), tc.message) {
				t.Errorf("no error says %q: %v", tc.message, messages(result))
			}
		})
	}
}

func TestValidateCrossFile_LetsARequirementIDClaimAllItsCriteria(t *testing.T) {
	spec := mutateFixture(t, func(s *Spec) {
		s.Tasks.Tasks[0].Criteria = []string{"REQ-1"}
		s.Tasks.Tasks[1].Criteria = []string{"REQ-2"}
	})
	if result := spec.ValidateCrossFile(); !result.Valid {
		t.Fatalf("claiming a requirement wholesale should cover its criteria; got %v", result.Errors)
	}
}

// A shared check may name a criterion with its own check, or a path; the
// integration task's progress entry is a task of the package.
func TestValidateCrossFile_AcceptsSharedChecksAndTheIntegrationEntry(t *testing.T) {
	spec := mutateFixture(t, func(s *Spec) {
		s.Requirements.Requirements[0].Criteria[1].Check = SameAs("REQ-1.1")
		s.Requirements.Requirements[1].Criteria[0].Check = SameAs("PATH-1")
		s.Progress.Tasks = []TaskProgress{{Id: 3, State: TaskStateDone}}
	})
	if result := spec.ValidateCrossFile(); !result.Valid {
		t.Fatalf("got %v", result.Errors)
	}
}

// A lite package of three requirements and no path validates, and has no
// integration task; a package with no progress file validates too.
func TestValidateCrossFile_AcceptsALitePackageAndAPackageWithoutProgress(t *testing.T) {
	lite := mutateFixture(t, func(s *Spec) {
		s.Profile = ProfileLite
		s.Requirements.ExecutionPaths = nil
		s.Progress = nil
	})
	if result := lite.Validate(); !result.Valid {
		t.Fatalf("a lite package does not validate: %v", result.Errors)
	}
	if _, ok := lite.IntegrationTaskID(); ok {
		t.Error("a lite package has an integration task")
	}
	if len(lite.Plan()) != 2 {
		t.Errorf("plan = %d tasks; want the two of tasks.json", len(lite.Plan()))
	}
}

// The ownership error says how to fix it, not just what is wrong.
func TestValidateCrossFile_OwnershipErrorCarriesARemedy(t *testing.T) {
	spec := mutateFixture(t, func(s *Spec) {
		for i := range s.Tasks.Tasks {
			s.Tasks.Tasks[i].Criteria = []string{"REQ-1.1"}
		}
	})
	var c5 string
	for _, e := range spec.ValidateCrossFile().Errors {
		if e.Check == "C5" {
			c5 = e.Message
		}
	}
	if !strings.Contains(c5, "add ") || !strings.Contains(c5, "task that builds it") {
		t.Errorf("C5 = %q", c5)
	}
}

// The validator matches no words (§0, rule 3): a criterion worded vaguely is
// for the generator's hint and the review rubrics, not a warning of the
// package's verdict.
func TestValidateCrossFile_DoesNotMatchVagueWords(t *testing.T) {
	result := mutateFixture(t, func(s *Spec) {
		s.Requirements.Requirements[0].Criteria[0].Action =
			"handle the request appropriately and return a reasonable result, etc"
	}).ValidateCrossFile()
	for _, w := range result.Warnings {
		if w.Check == "vague_language" || strings.Contains(w.Message, "vague") {
			t.Errorf("the validator warned on wording: %+v", w)
		}
	}
}

// Warnings never block, and each names the check that raised it, so a
// consumer printing "check: message" never renders a leading ": ".
func TestValidateCrossFile_WarnsWithoutFailing(t *testing.T) {
	for _, tc := range []struct {
		name, warning string
		mutate        func(*Spec)
	}{
		{"a task over the step limit", "steps (limit 12)", func(s *Spec) {
			s.Tasks.Tasks[0].Steps = make([]string, maxStepsPerTask+1)
			for i := range s.Tasks.Tasks[0].Steps {
				s.Tasks.Tasks[0].Steps[i] = "do a thing"
			}
		}},
		{"a spec over the task limit", fmt.Sprintf("spec has %d tasks (limit %d)", maxTasksPerSpec+1, maxTasksPerSpec), func(s *Spec) {
			for id := len(s.Tasks.Tasks) + 1; len(s.Tasks.Tasks) <= maxTasksPerSpec; id++ {
				task := s.Tasks.Tasks[0]
				task.Id, task.DependsOn = id, nil
				s.Tasks.Tasks = append(s.Tasks.Tasks, task)
			}
		}},
		{"a requirement id that skips a number", "requirement REQ-3 is at position 2", func(s *Spec) {
			renumber(s, "REQ-2", "REQ-3")
		}},
		{"a criterion id out of order", "criterion REQ-1.2 is at position 1 of REQ-1", func(s *Spec) {
			c := s.Requirements.Requirements[0].Criteria
			c[0], c[1] = c[1], c[0]
		}},
		{"a path id that does not start at 1", "path PATH-2 is at position 1", func(s *Spec) {
			s.Requirements.ExecutionPaths[0].Id = "PATH-2"
		}},
		{"task ids out of array order", "task 2 is at position 1", func(s *Spec) {
			tasks := s.Tasks.Tasks
			tasks[0], tasks[1] = tasks[1], tasks[0]
			tasks[0].DependsOn, tasks[1].DependsOn = []int{}, []int{}
		}},
		{"an error outcome without a contract", "describes an error outcome but has no contract", func(s *Spec) {
			c := &s.Requirements.Requirements[0].Criteria[2] // the ubiquitous one
			c.Action = "for any malformed input, reject the request as invalid"
			c.Contract = nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := mutateFixture(t, tc.mutate).ValidateCrossFile()
			if !result.Valid {
				t.Fatalf("this must warn, not fail; got %v", result.Errors)
			}
			if !hasWarningContaining(result, tc.warning) {
				t.Errorf("no warning containing %q; got %v", tc.warning, result.Warnings)
			}
			for _, w := range result.Warnings {
				if w.Check == "" {
					t.Errorf("warning without a check: %+v", w)
				}
			}
		})
	}
}

// renumber gives the requirement with the id from the id to, its criteria and
// every reference to either with it.
func renumber(s *Spec, from, to string) {
	swap := func(id string) string {
		if id == from || strings.HasPrefix(id, from+".") {
			return to + strings.TrimPrefix(id, from)
		}
		return id
	}
	for i := range s.Requirements.Requirements {
		r := &s.Requirements.Requirements[i]
		r.Id = swap(r.Id)
		for j := range r.Criteria {
			r.Criteria[j].Id = swap(r.Criteria[j].Id)
			if r.Criteria[j].Check.SameAs != nil {
				same := swap(*r.Criteria[j].Check.SameAs)
				r.Criteria[j].Check.SameAs = &same
			}
		}
	}
	for i := range s.Tasks.Tasks {
		for j, id := range s.Tasks.Tasks[i].Criteria {
			s.Tasks.Tasks[i].Criteria[j] = swap(id)
		}
	}
}

// A package whose ids count up from 1 in the order of its arrays has no
// warning about them.
func TestValidateCrossFile_SaysNothingOfIdsInSequence(t *testing.T) {
	for _, w := range loadFixture(t, fixtureValidSpec).ValidateCrossFile().Warnings {
		if w.Check == "id_sequence" {
			t.Errorf("unexpected warning: %+v", w)
		}
	}
}

// The glossary is a PRD section now: a backticked term in the criteria is
// nobody's hint.
func TestValidateCrossFile_GivesNoGlossaryHint(t *testing.T) {
	spec := mutateFixture(t, func(s *Spec) {
		for i := range s.Requirements.Requirements[0].Criteria {
			s.Requirements.Requirements[0].Criteria[i].Action += " using the `WidgetRegistry`"
		}
	})
	if hasWarningContaining(spec.ValidateCrossFile(), "WidgetRegistry") {
		t.Error("a backticked term produced a glossary hint")
	}
}

func TestValidateCrossFile_ReportsAMissingArtifactAsIncomplete(t *testing.T) {
	spec := loadFixture(t, fixtureValidSpec)
	spec.Tasks = nil
	result := spec.ValidateCrossFile()
	if result.Valid {
		t.Fatal("a spec with no tasks artifact validated")
	}
	if result.Errors[0].Check != "completeness" {
		t.Errorf("check = %q; want completeness", result.Errors[0].Check)
	}
}

func TestValidate_ReportsAScaffoldAsIncompleteNotSchemaInvalid(t *testing.T) {
	spec := CreateSpec("07", "new_feature")
	spec.Title = "New Feature"
	spec.PRDBody = "# New Feature\n\n## Intent\n\nSomething.\n"

	if !spec.IsScaffold() {
		t.Fatal("a freshly created spec is not reported as a scaffold")
	}
	result := spec.Validate()
	if result.Valid {
		t.Fatal("an empty scaffold must not validate")
	}
	if len(result.Errors) != 1 || result.Errors[0].Check != "completeness" {
		t.Fatalf("want a single completeness error, got %v", result.Errors)
	}
	if !strings.Contains(result.Errors[0].Message, "generate its requirements") {
		t.Errorf("the completeness message does not say what to do next: %q", result.Errors[0].Message)
	}
}

// A spec of another version produces one sentence naming the version and the
// way to convert it, not a schema error per artifact plus every shape
// difference underneath.
func TestValidate_ReportsALegacySpecAsOneVersionMismatch(t *testing.T) {
	for _, tc := range []struct {
		version int
		want    string
	}{
		{2, "speca <package> --migrate"},
		{1, "no conversion"},
	} {
		t.Run(fmt.Sprint(tc.version), func(t *testing.T) {
			spec := loadFixture(t, fixtureValidSpec)
			spec.SchemaVersion = tc.version

			result := spec.Validate()
			if result.Valid {
				t.Fatalf("a version %d spec validated against the version 3 rules", tc.version)
			}
			if len(result.Errors) != 1 {
				t.Fatalf("want a single version error, got %d: %v", len(result.Errors), result.Errors)
			}
			if result.Errors[0].Check != "schema_version" {
				t.Errorf("check = %q; want schema_version", result.Errors[0].Check)
			}
			if m := result.Errors[0].Message; !strings.Contains(m, "§13") || !strings.Contains(m, tc.want) {
				t.Errorf("the message does not say where the conversion is described and how it is made: %q", m)
			}
		})
	}
	// A version 2 package on disk loads, and is reported the same way.
	result := loadFixture(t, fixtureV2Example).Validate()
	if result.Valid || len(result.Errors) != 1 || result.Errors[0].Check != "schema_version" {
		t.Errorf("a v2 package on disk: valid %v, errors %v", result.Valid, result.Errors)
	}
}

// A package on disk with a key the schema does not allow still loads, and
// validation reports the key as a schema error.
func TestValidate_ReportsAnUnknownKeyOnDisk(t *testing.T) {
	dir := copyFixture(t, fixtureValidSpec)
	if clean := loadFixture(t, dir).Validate(); slices.Contains(errorChecks(clean), "unknown_field") {
		t.Fatalf("the clean fixture reports an unknown field: %+v", clean.Errors)
	}

	path := filepath.Join(dir, "tasks.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["traceability"] = []any{}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}

	res := loadFixture(t, dir).Validate()
	found := false
	for _, e := range res.Errors {
		if e.Check == "unknown_field" && e.Artifact == "tasks.json" && strings.Contains(e.Message, "/traceability") {
			found = true
		}
	}
	if !found || res.Valid {
		t.Errorf("valid=%v errors=%+v, want an unknown_field error for /traceability", res.Valid, res.Errors)
	}
}

// The frontmatter of prd.md is held to its schema like the JSON artifacts: a
// key it does not allow is an error on prd.md, and an x- key is kept and
// reported by nobody.
func TestValidate_ReportsAnUnknownKeyOfTheFrontmatter(t *testing.T) {
	withKey := func(line string) ValidationResult {
		dir := copyFixture(t, fixtureValidSpec)
		path := filepath.Join(dir, "prd.md")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		edited := strings.Replace(string(raw), "schema_version: 3\n", "schema_version: 3\n"+line+"\n", 1)
		if edited == string(raw) {
			t.Fatal("the fixture's frontmatter has no schema_version line to add a key after")
		}
		if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
			t.Fatal(err)
		}
		return loadFixture(t, dir).Validate()
	}

	res := withKey("owner: someone")
	found := false
	for _, e := range res.Errors {
		if e.Check == "unknown_field" && e.Artifact == "prd.md" && strings.Contains(e.Message, "/owner") {
			found = true
		}
	}
	if !found || res.Valid {
		t.Errorf("valid=%v errors=%+v, want an unknown_field error on prd.md for /owner", res.Valid, res.Errors)
	}
	if res := withKey("x-owner: someone"); slices.Contains(errorChecks(res), "unknown_field") {
		t.Errorf("an extension key is reported: %+v", res.Errors)
	}
}

func TestValidateStructured_ShapesEachKindOfEntry(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		out := loadFixture(t, withRender(t, copyFixture(t, fixtureValidSpec))).ValidateStructured()
		if valid, _ := out["valid"].(bool); !valid {
			t.Fatalf("valid = false on the canonical fixture: %v", out["errors"])
		}
		if entries, ok := out["errors"].([]map[string]any); !ok || len(entries) != 0 {
			t.Errorf("errors = %#v; want an empty []map[string]any", out["errors"])
		}
		if _, present := out["warnings"]; present {
			t.Errorf("the warnings key is present with no warnings: %v", out["warnings"])
		}
	})
	t.Run("integrity", func(t *testing.T) {
		out := mutateFixture(t, func(s *Spec) { s.Tasks.Tasks[1].Criteria = []string{"REQ-1.1"} }).ValidateStructured()
		if valid, _ := out["valid"].(bool); valid {
			t.Fatal("valid = true on a spec with an unowned criterion")
		}
		entries := out["errors"].([]map[string]any)
		if len(entries) == 0 {
			t.Fatal("no error entries")
		}
		if entries[0]["category"] != "integrity" || entries[0]["check"] == "" || entries[0]["entity_id"] == nil {
			t.Errorf("integrity entry has the wrong shape: %v", entries[0])
		}
	})
	t.Run("schema", func(t *testing.T) {
		out := mutateFixture(t, func(s *Spec) { s.Requirements.Requirements[0].Title = "" }).ValidateStructured()
		entries := out["errors"].([]map[string]any)
		if len(entries) == 0 {
			t.Fatal("no error entries")
		}
		e := entries[0]
		if e["category"] != "schema" || e["artifact"] != "requirements.json" || e["path"] == nil {
			t.Errorf("schema entry has the wrong shape: %v", e)
		}
	})
	t.Run("warning", func(t *testing.T) {
		out := mutateFixture(t, func(s *Spec) {
			c := &s.Requirements.Requirements[0].Criteria[2]
			c.Action = "for any malformed input, reject the request as invalid"
			c.Contract = nil
		}).ValidateStructured()
		warnings, ok := out["warnings"].([]map[string]any)
		if !ok || len(warnings) == 0 || warnings[0]["category"] != "warning" {
			t.Errorf("warnings = %v; want warning entries", out["warnings"])
		}
	})
}

// ---------------------------------------------------------------------------
// ValidateCrossSpec (§10.3)
// ---------------------------------------------------------------------------

func TestValidateCrossSpec_AcceptsTwoConsistentSpecs(t *testing.T) {
	root := specRoot(t, map[string]string{
		"01_test_feature":  fixtureValidSpec,
		"02_draft_feature": fixtureDraft,
	})
	metas, err := DiscoverSpecs(root)
	if err != nil {
		t.Fatal(err)
	}
	graph, err := BuildDependencyGraph(metas, root)
	if err != nil {
		t.Fatal(err)
	}
	specs := []*Spec{loadFixture(t, metas[0].Dir), loadFixture(t, metas[1].Dir)}
	if result := ValidateCrossSpec(specs, graph); !result.Valid {
		t.Fatalf("cross-spec validation failed on two consistent specs: %v", result.Errors)
	}
}

func TestValidateCrossSpec_ReportsEachBrokenRule(t *testing.T) {
	for _, tc := range []struct {
		name  string
		check string
		build func(t *testing.T) ([]*Spec, *DependencyGraph)
	}{
		{"a dependency outside the root", "cross_spec_unknown_dependency", func(t *testing.T) ([]*Spec, *DependencyGraph) {
			return []*Spec{loadFixture(t, fixtureDraft)}, &DependencyGraph{}
		}},
		{"a dependency with no shared actor", "cross_spec_actor", func(t *testing.T) ([]*Spec, *DependencyGraph) {
			downstream := loadFixture(t, fixtureDraft)
			for i := range downstream.Requirements.ExecutionPaths {
				for j := range downstream.Requirements.ExecutionPaths[i].Steps {
					downstream.Requirements.ExecutionPaths[i].Steps[j].Actor = "unrelated actor"
				}
			}
			graph := &DependencyGraph{Edges: []DependencyEdge{{FromSpec: "02", ToSpec: "01"}}}
			return []*Spec{loadFixture(t, fixtureValidSpec), downstream}, graph
		}},
		{"a cycle", "cross_spec_cycle", func(t *testing.T) ([]*Spec, *DependencyGraph) {
			a, b := loadFixture(t, fixtureValidSpec), loadFixture(t, fixtureValidSpec)
			b.SpecID = "02"
			a.Tasks.Dependencies = []Dependency{{Spec: "02", Reason: "x"}}
			b.Tasks.Dependencies = []Dependency{{Spec: "01", Reason: "y"}}
			graph := &DependencyGraph{Edges: []DependencyEdge{
				{FromSpec: "01", ToSpec: "02"},
				{FromSpec: "02", ToSpec: "01"},
			}}
			return []*Spec{a, b}, graph
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := ValidateCrossSpec(tc.build(t))
			if result.Valid || !hasCheck(result, tc.check) {
				t.Errorf("valid=%v checks=%v; want a %s error", result.Valid, errorChecks(result), tc.check)
			}
		})
	}
}

// A package under archive/ has landed, so a dependency on it is known, and
// the edge to it is held to the actor rule as an edge inside the root is.
func TestValidateCrossSpec_KnowsADependencyUnderArchive(t *testing.T) {
	graph := &DependencyGraph{Edges: []DependencyEdge{{FromSpec: "02", ToSpec: "01"}}}
	for _, tc := range []struct {
		name  string
		actor string // the downstream's actors; empty keeps the fixture's
		want  []string
	}{
		{"sharing an actor with it", "", nil},
		{"sharing no actor with it", "unrelated actor", []string{"cross_spec_actor"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			downstream := loadFixture(t, fixtureDraft)
			if tc.actor != "" {
				for i := range downstream.Requirements.ExecutionPaths {
					for j := range downstream.Requirements.ExecutionPaths[i].Steps {
						downstream.Requirements.ExecutionPaths[i].Steps[j].Actor = tc.actor
					}
				}
			}
			result := ValidateCrossSpec([]*Spec{downstream}, graph, loadFixture(t, fixtureValidSpec))
			if got := errorChecks(result); !slices.Equal(got, tc.want) {
				t.Errorf("errors %v; want %v", got, tc.want)
			}
		})
	}
}

// A dependency should name an earlier package: one on a package with a
// higher number is a warning of the package that declares it, and never an
// error.
func TestValidateCrossSpec_WarnsAboutADependencyOnALaterPackage(t *testing.T) {
	for _, tc := range []struct {
		name       string
		from, to   string
		wantWarned bool
	}{
		{"on an earlier package", "02", "01", false},
		{"on a later package", "01", "02", true},
		{"on a later package past 99", "99", "100", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := loadFixture(t, fixtureValidSpec), loadFixture(t, fixtureValidSpec)
			a.SpecID, b.SpecID = tc.from, tc.to
			a.Tasks.Dependencies = []Dependency{{Spec: tc.to, Reason: "x"}}
			b.Tasks.Dependencies = nil
			graph := &DependencyGraph{Edges: []DependencyEdge{{FromSpec: tc.from, ToSpec: tc.to}}}
			result := ValidateCrossSpec([]*Spec{a, b}, graph)
			if !result.Valid {
				t.Fatalf("got errors %v; the order is never an error", result.Errors)
			}
			warned := false
			for _, w := range result.Warnings {
				if w.Check == CheckDependencyOrder && w.EntityID == tc.from && w.Artifact == TasksFileName {
					warned = true
				}
			}
			if warned != tc.wantWarned {
				t.Errorf("warned = %v, want %v; warnings: %v", warned, tc.wantWarned, result.Warnings)
			}
		})
	}
}

// A package that an active or sealed package says it supersedes, and that is
// still under the spec root unretired, is a warning of the superseded package.
func TestValidateCrossSpec_WarnsAboutASupersededPackageNotRetired(t *testing.T) {
	for _, tc := range []struct {
		name    string
		by, old string
		calls   string // empty when no warning is wanted
	}{
		{"the old one a draft", "active", "draft", "speca 01 --status archived"},
		{"the old one active", "active", "active", "speca 01 --status sealed --force, then speca 01 --status superseded --by 02"},
		{"the old one sealed", "sealed", "sealed", "; retire it with speca 01 --status superseded --by 02"},
		{"by a draft", "draft", "active", ""},
		{"the old one already superseded", "sealed", "superseded", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old, by := loadFixture(t, fixtureValidSpec), loadFixture(t, fixtureValidSpec)
			old.SpecID, by.SpecID = "01", "02"
			old.Status, by.Status = tc.old, tc.by
			by.Supersedes = []string{"01"}
			old.Tasks.Dependencies, by.Tasks.Dependencies = nil, nil
			result := ValidateCrossSpec([]*Spec{old, by}, &DependencyGraph{})
			if !result.Valid {
				t.Fatalf("got errors %v; a package left unretired is never an error", result.Errors)
			}
			warned := false
			for _, w := range result.Warnings {
				if w.Check == CheckSupersededNotRetired && w.EntityID == "01" && w.Artifact == "prd.md" &&
					strings.Contains(w.Message, tc.calls) {
					warned = true
				}
			}
			if warned != (tc.calls != "") {
				t.Errorf("warned = %v, want a warning naming %q; warnings: %v", warned, tc.calls, result.Warnings)
			}
		})
	}
}

// The actor rule holds only between two packages that have paths: a lite
// package, on either side of the edge, is held to nothing.
func TestValidateCrossSpec_SkipsTheActorRuleForALitePackage(t *testing.T) {
	graph := &DependencyGraph{Edges: []DependencyEdge{{FromSpec: "02", ToSpec: "01"}}}
	t.Run("lite downstream", func(t *testing.T) {
		downstream := loadFixture(t, fixtureDraft)
		downstream.Profile, downstream.Requirements.ExecutionPaths = ProfileLite, nil
		if result := ValidateCrossSpec([]*Spec{loadFixture(t, fixtureValidSpec), downstream}, graph); !result.Valid {
			t.Errorf("got %v", result.Errors)
		}
	})
	t.Run("lite upstream", func(t *testing.T) {
		upstream := loadFixture(t, fixtureValidSpec)
		upstream.Profile, upstream.Requirements.ExecutionPaths = ProfileLite, nil
		downstream := loadFixture(t, fixtureDraft)
		for i := range downstream.Requirements.ExecutionPaths {
			for j := range downstream.Requirements.ExecutionPaths[i].Steps {
				downstream.Requirements.ExecutionPaths[i].Steps[j].Actor = "unrelated actor"
			}
		}
		if result := ValidateCrossSpec([]*Spec{upstream, downstream}, graph); !result.Valid {
			t.Errorf("got %v", result.Errors)
		}
	})
}

// renderedFindings returns the errors and the warnings the rendered rule
// raised.
func renderedFindings(result ValidationResult) (errs, warns []ValidationEntry) {
	for _, e := range result.Errors {
		if e.Check == "rendered" {
			errs = append(errs, e)
		}
	}
	for _, w := range result.Warnings {
		if w.Check == "rendered" {
			warns = append(warns, w)
		}
	}
	return errs, warns
}

var everyStatus = []string{"draft", "active", "sealed", "superseded", "archived"}

// A package read from disk with no spec.md is warned, in every status; one
// whose spec.md is its render gets nothing under the rule.
func TestValidate_WarnsAboutAMissingRenderAndPassesACurrentOne(t *testing.T) {
	for _, status := range everyStatus {
		t.Run(status+"/missing", func(t *testing.T) {
			dir := withRender(t, packageIn(t, t.TempDir(), "01_test_feature", status))
			if err := os.Remove(filepath.Join(dir, RenderedFileName)); err != nil {
				t.Fatal(err)
			}
			result := loadFixture(t, dir).Validate()
			errs, warns := renderedFindings(result)
			if len(errs) != 0 || len(warns) != 1 {
				t.Fatalf("rendered errors %v, warnings %v; want one warning", errs, warns)
			}
			w := warns[0]
			if w.Artifact != RenderedFileName || !strings.Contains(w.Message, "spec.md is missing") ||
				!strings.Contains(w.Message, "speca 01_test_feature --render") {
				t.Errorf("warning = %+v; want it on spec.md, saying it is missing and naming the call that renders it", w)
			}
			if !result.Valid {
				t.Errorf("a missing render made the package invalid: %v", result.Errors)
			}
		})
		t.Run(status+"/current", func(t *testing.T) {
			dir := withRender(t, packageIn(t, t.TempDir(), "01_test_feature", status))
			result := loadFixture(t, dir).Validate()
			if errs, warns := renderedFindings(result); len(errs)+len(warns) != 0 {
				t.Errorf("a current render was reported: errors %v, warnings %v", errs, warns)
			}
		})
	}
}

// A render that differs from the package is an error while the package can
// be saved, and a warning once it is history.
func TestValidate_ReportsAStaleRenderByStatus(t *testing.T) {
	for _, status := range everyStatus {
		t.Run(status, func(t *testing.T) {
			dir := withRender(t, packageIn(t, t.TempDir(), "01_test_feature", status))
			path := filepath.Join(dir, RenderedFileName)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(string(data), "\n")
			const changed = 7
			lines[changed-1] = "an edited line"
			if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
				t.Fatal(err)
			}

			result := loadFixture(t, dir).Validate()
			errs, warns := renderedFindings(result)
			editable := status == "draft" || status == "active"
			var found []ValidationEntry
			if editable {
				found = errs
				if len(warns) != 0 || result.Valid {
					t.Errorf("valid %v, rendered warnings %v; want an error and an invalid package", result.Valid, warns)
				}
			} else {
				found = warns
				if len(errs) != 0 || !result.Valid {
					t.Errorf("valid %v, rendered errors %v; want a warning and a valid package", result.Valid, errs)
				}
			}
			if len(found) != 1 {
				t.Fatalf("rendered findings = %v; want exactly one", found)
			}
			if f := found[0]; f.Artifact != RenderedFileName || !strings.Contains(f.Message, fmt.Sprintf("line %d", changed)) ||
				!strings.Contains(f.Message, "speca 01_test_feature --render") {
				t.Errorf("finding = %+v; want it to name line %d and the call that renders it", f, changed)
			}
		})
	}
}

// A package the library did not load is not held to a file on disk, wherever
// its Dir points: a dry run sets Dir on a package it never wrote.
func TestValidate_SaysNothingOfTheRenderOfAPackageNotReadFromDisk(t *testing.T) {
	other := packageIn(t, t.TempDir(), "01_test_feature", "draft")
	if err := os.WriteFile(filepath.Join(other, RenderedFileName), []byte("another package's render\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, dir string }{
		{"a directory that does not exist", filepath.Join(t.TempDir(), "missing")},
		{"an empty directory", t.TempDir()},
		{"a directory holding another package's spec.md", other},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := inMemory(t)
			want := spec.Validate()
			spec.Dir = tc.dir
			got := spec.Validate()
			if errs, warns := renderedFindings(got); len(errs)+len(warns) != 0 {
				t.Errorf("a package held in memory was reported: errors %v, warnings %v", errs, warns)
			}
			if len(got.Errors) != len(want.Errors) || len(got.Warnings) != len(want.Warnings) {
				t.Errorf("the other findings changed: %d errors, %d warnings; want %d and %d",
					len(got.Errors), len(got.Warnings), len(want.Errors), len(want.Warnings))
			}
		})
	}
}

// A spec.md that is there and cannot be read is a difference, with the
// reason, not a missing file.
func TestValidate_ReportsAnUnreadableRenderAsADifference(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("a file without read permission is readable as root")
	}
	for _, status := range []string{"draft", "sealed"} {
		t.Run(status, func(t *testing.T) {
			dir := withRender(t, packageIn(t, t.TempDir(), "01_test_feature", status))
			path := filepath.Join(dir, RenderedFileName)
			if err := os.Chmod(path, 0o000); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(path, 0o644) })

			errs, warns := renderedFindings(loadFixture(t, dir).Validate())
			found := warns
			if status == "draft" {
				found = errs
			}
			if len(errs)+len(warns) != 1 || len(found) != 1 {
				t.Fatalf("rendered errors %v, warnings %v; want one %s", errs, warns, map[bool]string{true: "error", false: "warning"}[status == "draft"])
			}
			if m := found[0].Message; !strings.Contains(m, "permission denied") || strings.Contains(m, "missing") {
				t.Errorf("message = %q; want the reason the read failed, and not that the file is missing", m)
			}
		})
	}
}

// inMemory is the valid fixture built in memory, as a generation run builds a
// package, rather than loaded by the library.
func inMemory(t *testing.T) *Spec {
	t.Helper()
	loaded := loadFixture(t, fixtureValidSpec)
	s := CreateSpec(loaded.SpecID, loaded.SpecName)
	s.Title, s.CreatedAt, s.UpdatedAt, s.PRDBody = loaded.Title, loaded.CreatedAt, loaded.UpdatedAt, loaded.PRDBody
	s.Requirements, s.Tasks, s.Progress = loaded.Requirements, loaded.Tasks, loaded.Progress
	return s
}

// A steering_version outside MAJOR.MINOR.PATCH is a schema error on prd.md; an
// empty one is the field being absent.
func TestValidate_RefusesASteeringVersionOutsideTheVersionForm(t *testing.T) {
	for _, value := range []string{"2.1", "2.1.0.0", "02.1.0", "v2.1.0", "2.1.x", "2.1.0-rc1"} {
		t.Run(value, func(t *testing.T) {
			dir := copyFixture(t, fixtureValidSpec)
			withFrontmatterLine(t, dir, `steering_version: "`+value+`"`)
			v := loadFixture(t, dir).Validate()
			var found []ValidationEntry
			for _, e := range v.Errors {
				if e.Check == "json_schema" && e.Artifact == "prd.md" && strings.Contains(e.Path, "steering_version") {
					found = append(found, e)
				}
			}
			if len(found) != 1 || v.Valid {
				t.Errorf("valid %v, errors %+v; want one json_schema error on prd.md naming steering_version", v.Valid, v.Errors)
			}
		})
	}
	t.Run("empty", func(t *testing.T) {
		dir := copyFixture(t, fixtureValidSpec)
		withFrontmatterLine(t, dir, `steering_version: ""`)
		spec := loadFixture(t, dir)
		if v := spec.Validate(); !v.Valid {
			t.Errorf("an empty steering_version made the package invalid: %v", v.Errors)
		}
		if out := string(renderPRD(spec)); strings.Contains(out, "steering_version") {
			t.Errorf("an empty steering_version was written back:\n%s", out)
		}
	})
}

// A profile outside full and lite is a schema error on prd.md.
func TestValidate_RefusesAnUnknownProfile(t *testing.T) {
	dir := copyFixture(t, fixtureValidSpec)
	withFrontmatterLine(t, dir, `profile: "medium"`)
	v := loadFixture(t, dir).Validate()
	found := false
	for _, e := range v.Errors {
		if e.Check == "json_schema" && e.Artifact == "prd.md" && strings.Contains(e.Path, "profile") {
			found = true
		}
	}
	if !found || v.Valid {
		t.Errorf("valid %v, errors %+v; want a json_schema error on prd.md naming profile", v.Valid, v.Errors)
	}
}

// An evidence command holds the placeholder {tests} exactly once, as an
// argument of its own once the command is split as the gate splits it; an
// empty one is a schema error.
func TestValidate_ChecksThePlaceholderOfTheEvidenceCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		command string
		check   string
	}{
		"an argument of its own": {"run-tests {tests}", ""},
		"quoted, still its own":  {`run-tests "{tests}"`, ""},
		"none":                   {"run-tests", "evidence_tests_placeholder"},
		"twice":                  {"run-tests {tests} {tests}", "evidence_tests_placeholder"},
		"inside an argument":     {"run-tests --only={tests}", "evidence_tests_placeholder"},
		"an open quote":          {`run-tests "{tests}`, "evidence_tests_placeholder"},
		"empty":                  {"", "json_schema"},
	} {
		t.Run(name, func(t *testing.T) {
			s := loadFixture(t, fixtureValidSpec)
			s.Tasks.TestCommands.EvidenceTests = &tc.command
			v := s.Validate()
			if tc.check == "" {
				if !v.Valid {
					t.Fatalf("errors %v; want valid", v.Errors)
				}
				return
			}
			if v.Valid || len(v.Errors) != 1 || v.Errors[0].Check != tc.check {
				t.Fatalf("errors %v; want exactly one %s", v.Errors, tc.check)
			}
			e := v.Errors[0]
			if tc.check == "evidence_tests_placeholder" &&
				(e.Artifact != TasksFileName || e.EntityID != "test_commands.evidence_tests" ||
					!strings.Contains(e.Message, strconv.Quote(tc.command)) || !strings.Contains(e.Message, "{tests}")) {
				t.Errorf("error %+v; want it on tasks.json, test_commands.evidence_tests, naming the command and {tests}", e)
			}
		})
	}
}

// A mutation command holds {files} and {tests} once each, as arguments of
// their own, and one that does is kept as written by a save; any other is the
// one error that names the command and both placeholders.
func TestValidate_ChecksThePlaceholdersOfTheMutationCommand(t *testing.T) {
	for command, valid := range map[string]bool{
		"mutate {files} -- {tests}":        true,
		"mutate --run {tests} {files}":     true,
		"mutate '{files}' {tests}":         true,
		"mutate {tests}":                   false,
		"mutate {files}":                   false,
		"mutate {files} {files} {tests}":   false,
		"mutate {files} {tests} {tests}":   false,
		"mutate --files={files} {tests}":   false,
		"mutate {files} --run={tests}":     false,
		"mutate {files} {tests} x={files}": false,
		`mutate {files} {tests} "open`:     false,
	} {
		t.Run(command, func(t *testing.T) {
			dir := copyFixture(t, fixtureValidSpec)
			editRaw(t, filepath.Join(dir, TasksFileName), func(m map[string]any) {
				m["test_commands"].(map[string]any)["mutation_tests"] = command
			})
			s := loadFixture(t, dir)
			v := s.Validate()
			if !valid {
				if v.Valid || len(v.Errors) != 1 || v.Errors[0].Check != "mutation_tests_placeholder" {
					t.Fatalf("errors %v; want exactly one mutation_tests_placeholder", v.Errors)
				}
				e := v.Errors[0]
				if e.Artifact != TasksFileName || e.EntityID != "test_commands.mutation_tests" {
					t.Errorf("error %+v; want it on tasks.json, test_commands.mutation_tests", e)
				}
				// What is left without the command names the placeholders itself.
				rest := strings.Replace(e.Message, strconv.Quote(command), "", 1)
				if rest == e.Message || !strings.Contains(rest, "{files}") || !strings.Contains(rest, "{tests}") {
					t.Errorf("message %q; want it to name the command, {files} and {tests}", e.Message)
				}
				return
			}
			if !v.Valid {
				t.Fatalf("errors %v; want valid", v.Errors)
			}
			if err := s.Save(dir); err != nil {
				t.Fatal(err)
			}
			var saved struct {
				TestCommands map[string]string `json:"test_commands"`
			}
			data, err := os.ReadFile(filepath.Join(dir, TasksFileName))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			if got := saved.TestCommands["mutation_tests"]; got != command {
				t.Errorf("mutation_tests saved as %q; want %q", got, command)
			}
		})
	}
}

// A task's mutation is exactly two counts of 0 or more. It is read as the file
// has it: a count that is not there is not one of 0, and a key too many is not
// dropped. A save keeps a well-formed one.
func TestValidate_HoldsATasksMutationToItsTwoCounts(t *testing.T) {
	for name, tc := range map[string]struct {
		mutation map[string]any
		valid    bool
	}{
		"both counts":           {map[string]any{"killed": 3.0, "total": 5.0}, true},
		"nothing counted":       {map[string]any{"killed": 0.0, "total": 0.0}, true},
		"a negative count":      {map[string]any{"killed": -1.0, "total": 5.0}, false},
		"a negative total":      {map[string]any{"killed": 0.0, "total": -5.0}, false},
		"no total":              {map[string]any{"killed": 3.0}, false},
		"no killed":             {map[string]any{"total": 5.0}, false},
		"a key too many":        {map[string]any{"killed": 3.0, "total": 5.0, "score": 0.6}, false},
		"no mutation, as today": {nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := copyFixture(t, fixtureValidSpec)
			if err := loadFixture(t, dir).Save(dir); err != nil {
				t.Fatal(err)
			}
			rawProgress(t, dir, func(tasks []map[string]any) {
				if tc.mutation != nil {
					tasks[0]["mutation"] = tc.mutation
				}
			})
			s := loadFixture(t, dir)
			v := s.Validate()
			if v.Valid != tc.valid {
				t.Fatalf("valid %v, errors %v; want valid %v", v.Valid, v.Errors, tc.valid)
			}
			if !tc.valid {
				if !slices.ContainsFunc(v.Errors, func(e ValidationEntry) bool {
					return e.Check == "json_schema" && e.Artifact == ProgressFileName && strings.Contains(e.Message, "mutation")
				}) {
					t.Errorf("errors %v; want a json_schema error on progress.json naming the mutation", v.Errors)
				}
				return
			}
			if err := s.SaveProgress(dir); err != nil {
				t.Fatal(err)
			}
			got, _ := readRawTasks(t, dir)[0]["mutation"].(map[string]any)
			if !reflect.DeepEqual(got, tc.mutation) {
				t.Errorf("a save left the mutation %v; want %v", got, tc.mutation)
			}
		})
	}
}

// An affected-tests command holds the placeholder {base} exactly once; an
// empty one is a schema error.
func TestValidate_ChecksTheBaseOfTheAffectedTestsCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		command string
		check   string
		found   string
	}{
		"none":        {"make test-affected", "affected_tests_base", "0"},
		"twice":       {"x {base} {base}", "affected_tests_base", "2"},
		"upper case":  {"x {BASE}", "affected_tests_base", "0"},
		"exactly one": {"{base}", "", ""},
		"in a word":   {"make test-affected BASE={base}", "", ""},
		"empty":       {"", "json_schema", ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := loadFixture(t, fixtureValidSpec)
			s.Tasks.TestCommands.AffectedTests = &tc.command
			v := s.Validate()
			if tc.check == "" {
				if !v.Valid {
					t.Fatalf("errors %v; want valid", v.Errors)
				}
				return
			}
			if v.Valid {
				t.Fatal("valid; want an error")
			}
			var e *ValidationEntry
			for i := range v.Errors {
				if v.Errors[i].Check == tc.check {
					e = &v.Errors[i]
				}
			}
			if e == nil || e.Artifact != TasksFileName {
				t.Fatalf("errors %v; want one %s on %s", v.Errors, tc.check, TasksFileName)
			}
			if tc.found != "" && (!strings.Contains(e.Message, "found "+tc.found) || !strings.Contains(e.Message, "exactly one")) {
				t.Errorf("message %q; want it to say it found %s and that exactly one is needed", e.Message, tc.found)
			}
		})
	}
}

// A save keeps the affected-tests command, after the other test commands.
func TestSave_KeepsTheAffectedTestsCommand(t *testing.T) {
	dir := copyFixture(t, fixtureValidSpec)
	s := loadFixture(t, dir)
	spec, affected := "go test ./afspec", "make test-affected BASE={base}"
	s.Tasks.TestCommands.SpecTests, s.Tasks.TestCommands.AffectedTests = &spec, &affected
	if err := s.Save(dir); err != nil {
		t.Fatal(err)
	}
	again := loadFixture(t, dir)
	if got := again.Tasks.TestCommands.AffectedTests; got == nil || *got != affected {
		t.Errorf("affected_tests after a round trip = %v; want %q", got, affected)
	}
	b, _ := os.ReadFile(filepath.Join(dir, TasksFileName))
	at := func(k string) int { return strings.Index(string(b), `"`+k+`"`) }
	if !(at("all_tests") < at("linter") && at("linter") < at("spec_tests") && at("spec_tests") < at("affected_tests")) {
		t.Errorf("the test commands are out of order:\n%s", b)
	}
}

// handoffFixture is the v3 example with one handoff and one task taking one.
func handoffFixture(t *testing.T, dir string) *Spec {
	t.Helper()
	s := loadFixture(t, dir)
	s.Requirements.Handoffs = []Handoff{{Id: "H-1", What: "after-landing hooks of internal/land", To: "02", Criteria: []string{"REQ-1.1"}}}
	s.Tasks.Tasks[0].TakesHandoffs = []string{"01:H-1"}
	return s
}

// A package may declare handoffs and list the handoffs a task takes; a save
// keeps both, and a package with neither saves as it did.
func TestSave_KeepsTheHandoffs(t *testing.T) {
	plain := copyFixture(t, "testdata/v3_example")
	before := map[string][]byte{}
	for _, f := range []string{RequirementsFileName, TasksFileName} {
		before[f], _ = os.ReadFile(filepath.Join(plain, f))
	}
	if err := loadFixture(t, plain).Save(plain); err != nil {
		t.Fatal(err)
	}
	for f, b := range before {
		if after, _ := os.ReadFile(filepath.Join(plain, f)); !bytes.Equal(after, b) {
			t.Errorf("%s changed on a save of a package without handoffs", f)
		}
	}

	dir := copyFixture(t, "testdata/v3_example")
	s := handoffFixture(t, dir)
	if v := s.ValidateSchema(); !v.Valid {
		t.Fatalf("schema errors %v", v.Errors)
	}
	if err := s.Save(dir); err != nil {
		t.Fatal(err)
	}
	again := loadFixture(t, dir)
	if !reflect.DeepEqual(again.Requirements.Handoffs, s.Requirements.Handoffs) || !slices.Equal(again.Tasks.Tasks[0].TakesHandoffs, []string{"01:H-1"}) {
		t.Errorf("after a round trip: handoffs %+v, takes %v", again.Requirements.Handoffs, again.Tasks.Tasks[0].TakesHandoffs)
	}
}

// A malformed handoff or takes_handoffs entry makes the package invalid: a
// value the schema refuses, a duplicate id (C2), a criterion it does not have
// (C4).
func TestValidate_RefusesAMalformedHandoff(t *testing.T) {
	for name, tc := range map[string]struct {
		edit  func(s *Spec)
		check string
		names []string
	}{
		"an id without its hyphen": {func(s *Spec) { s.Requirements.Handoffs[0].Id = "H1" }, "json_schema", nil},
		"an id twice": {func(s *Spec) {
			s.Requirements.Handoffs = append(s.Requirements.Handoffs, s.Requirements.Handoffs[0])
		}, "C2", []string{"H-1"}},
		"an empty what":          {func(s *Spec) { s.Requirements.Handoffs[0].What = "" }, "json_schema", nil},
		"no criteria":            {func(s *Spec) { s.Requirements.Handoffs[0].Criteria = []string{} }, "json_schema", nil},
		"an unknown criterion":   {func(s *Spec) { s.Requirements.Handoffs[0].Criteria = []string{"REQ-9.9"} }, "C4", []string{"H-1", "REQ-9.9"}},
		"a requirement id":       {func(s *Spec) { s.Requirements.Handoffs[0].Criteria = []string{"REQ-1"} }, "json_schema", nil},
		"a take with no package": {func(s *Spec) { s.Tasks.Tasks[0].TakesHandoffs = []string{"H-1"} }, "json_schema", nil},
		"a take twice":           {func(s *Spec) { s.Tasks.Tasks[0].TakesHandoffs = []string{"01:H-1", "01:H-1"} }, "json_schema", nil},
	} {
		t.Run(name, func(t *testing.T) {
			s := handoffFixture(t, "testdata/v3_example")
			if v := s.Validate(); !v.Valid {
				t.Fatalf("the fixture is invalid before the edit: %v", v.Errors)
			}
			tc.edit(s)
			v := s.Validate()
			if v.Valid {
				t.Fatal("valid; want an error")
			}
			var found bool
			for _, e := range v.Errors {
				if e.Check != tc.check {
					continue
				}
				found = true
				for _, n := range tc.names {
					if !strings.Contains(e.Message, n) {
						t.Errorf("%s message %q does not name %s", tc.check, e.Message, n)
					}
				}
			}
			if !found {
				t.Errorf("errors %v; want one of %s", v.Errors, tc.check)
			}
		})
	}
}

// Each value of the record of a close has one shape: another one makes the
// package invalid, with one schema error that names where the value is.
func TestValidate_RefusesAMalformedEvidenceRecord(t *testing.T) {
	hash := strings.Repeat("a", 64)
	entry := func(task map[string]any) map[string]any { return task["evidence"].([]any)[0].(map[string]any) }
	file := func(task map[string]any) map[string]any { return entry(task)["files"].([]any)[0].(map[string]any) }
	touched := func(task map[string]any) map[string]any { return task["touched"].([]any)[0].(map[string]any) }
	files := func(n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = map[string]any{"path": "p/f" + strconv.Itoa(i), "red": hash}
		}
		return out
	}
	for name, tc := range map[string]struct {
		edit    func(task map[string]any)
		pointer string
	}{
		"a red that is not a hash":       {func(task map[string]any) { file(task)["red"] = "abc" }, "/tasks/0/evidence/0/files/0/red"},
		"a green of 63 digits":           {func(task map[string]any) { file(task)["green"] = hash[1:] }, "/tasks/0/evidence/0/files/0/green"},
		"a sha256 in upper case":         {func(task map[string]any) { touched(task)["sha256"] = strings.ToUpper(hash) }, "/tasks/0/touched/0/sha256"},
		"an empty path":                  {func(task map[string]any) { file(task)["path"] = "" }, "/tasks/0/evidence/0/files/0/path"},
		"no files":                       {func(task map[string]any) { entry(task)["files"] = []any{} }, "/tasks/0/evidence/0/files"},
		"21 files":                       {func(task map[string]any) { entry(task)["files"] = files(21) }, "/tasks/0/evidence/0/files"},
		"touched with a hash and absent": {func(task map[string]any) { touched(task)["absent"] = true }, "/tasks/0/touched/0"},
		"touched with neither":           {func(task map[string]any) { delete(touched(task), "sha256") }, "/tasks/0/touched/0"},
		"an empty changed_after_red":     {func(task map[string]any) { entry(task)["changed_after_red"] = "" }, "/tasks/0/evidence/0/changed_after_red"},
		"a changed_after_red of 501":     {func(task map[string]any) { entry(task)["changed_after_red"] = strings.Repeat("a", 501) }, "/tasks/0/evidence/0/changed_after_red"},
		"an empty forced":                {func(task map[string]any) { task["forced"] = "" }, "/tasks/0/forced"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := copyFixture(t, fixtureValidSpec)
			rawProgress(t, dir, func(tasks []map[string]any) {
				recordedTask(tasks[0])
				tc.edit(tasks[0])
			})
			v := loadFixture(t, dir).Validate()
			if v.Valid || len(v.Errors) != 1 {
				t.Fatalf("valid %v, errors %v; want one error", v.Valid, v.Errors)
			}
			if e := v.Errors[0]; e.Check != "json_schema" || e.Artifact != ProgressFileName || !strings.Contains(e.Message, tc.pointer) {
				t.Errorf("error %+v; want a json_schema error of %s that names %s", e, ProgressFileName, tc.pointer)
			}
		})
	}
}

// withCheck, withEnvironment, withRecordedTest, withRunRecord and
// withFailedRun edit a package directory: the first criterion's check, its
// environment, the first recorded test of task 1, that test's record of a
// run in its environment (from a valid one), and its failing run (from one
// with only its time).
func withCheck(t *testing.T, edit func(c map[string]any)) func(dir string) {
	return func(dir string) {
		editRaw(t, filepath.Join(dir, RequirementsFileName), func(m map[string]any) { edit(firstCheck(m)) })
	}
}

func withEnvironment(t *testing.T, name string) func(dir string) {
	return withCheck(t, func(c map[string]any) { c["environment"] = name })
}

func withRecordedTest(t *testing.T, edit func(test map[string]any)) func(dir string) {
	return func(dir string) {
		rawProgress(t, dir, func(tasks []map[string]any) {
			recordedTask(tasks[0])
			edit(tasks[0]["evidence"].([]any)[0].(map[string]any)["tests"].([]any)[0].(map[string]any))
		})
	}
}

func withRunRecord(t *testing.T, edit func(r map[string]any)) func(dir string) {
	return withRecordedTest(t, func(test map[string]any) {
		r := map[string]any{"environment": "cluster", "status": "pass", "at": "2026-12-18T10:00:00Z", "commit": strings.Repeat("c", 40), "dirty": false}
		edit(r)
		test["environment_run"] = r
	})
}

func withFailedRun(t *testing.T, fields map[string]any) func(dir string) {
	return withRecordedTest(t, func(test map[string]any) {
		f := map[string]any{"at": "2026-12-18T10:00:00Z"}
		maps.Copy(f, fields)
		test["failed"] = f
	})
}

// An environment or a run record of another shape is one schema error that
// names the field.
func TestValidate_RefusesAMalformedEnvironmentOrRunRecord(t *testing.T) {
	commit, sha := strings.Repeat("c", 40), strings.Repeat("d", 64)
	for name, tc := range map[string]struct {
		edit     func(dir string)
		artifact string
		pointer  string
	}{
		"an environment beside same_as": {withCheck(t, func(c map[string]any) {
			for k := range c {
				delete(c, k)
			}
			c["same_as"], c["environment"] = "REQ-1.2", "cluster"
		}), RequirementsFileName, "check/environment"},
		"an empty environment":                  {withEnvironment(t, ""), RequirementsFileName, "environment"},
		"an environment of 41 characters":       {withEnvironment(t, strings.Repeat("a", 41)), RequirementsFileName, "environment"},
		"an environment in upper case":          {withEnvironment(t, "Cluster"), RequirementsFileName, "environment"},
		"an environment with a doubled hyphen":  {withEnvironment(t, "a--b"), RequirementsFileName, "environment"},
		"an environment with a trailing hyphen": {withEnvironment(t, "a-"), RequirementsFileName, "environment"},
		"a record without its commit":           {withRunRecord(t, func(r map[string]any) { delete(r, "commit") }), ProgressFileName, "environment_run"},
		"a record with the status flaky":        {withRunRecord(t, func(r map[string]any) { r["status"] = "flaky" }), ProgressFileName, "environment_run/status"},
		"a commit of 39 digits":                 {withFailedRun(t, map[string]any{"commit": commit[1:]}), ProgressFileName, "failed/commit"},
		"a commit in upper case":                {withFailedRun(t, map[string]any{"commit": strings.ToUpper(commit)}), ProgressFileName, "failed/commit"},
		"a patch of 63 digits":                  {withFailedRun(t, map[string]any{"commit": commit, "patch": sha[1:]}), ProgressFileName, "failed/patch"},
		"a patch beside patch_not_stored": {withFailedRun(t, map[string]any{"commit": commit, "patch": sha, "patch_not_stored": true}),
			ProgressFileName, "failed/patch"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := copyFixture(t, fixtureValidSpec)
			tc.edit(dir)
			v := loadFixture(t, dir).Validate()
			if v.Valid || len(v.Errors) != 1 {
				t.Fatalf("valid %v, errors %v; want one error", v.Valid, v.Errors)
			}
			if e := v.Errors[0]; e.Check != "json_schema" || e.Artifact != tc.artifact || !strings.Contains(e.Message, tc.pointer) {
				t.Errorf("error %+v; want a json_schema error of %s that names %s", e, tc.artifact, tc.pointer)
			}
		})
	}
}

// firstCheck and firstSmoke are the first criterion's check and the first
// path's smoke check of a raw requirements.json.
func firstCheck(m map[string]any) map[string]any {
	return m["requirements"].([]any)[0].(map[string]any)["criteria"].([]any)[0].(map[string]any)["check"].(map[string]any)
}

func firstSmoke(m map[string]any) map[string]any {
	return m["execution_paths"].([]any)[0].(map[string]any)["smoke"].(map[string]any)
}

// amend has the first criterion of s amend the entries, for a reason.
func amend(s *Spec, entries ...string) {
	reason := "the limit moved"
	c := &s.Requirements.Requirements[0].Criteria[0]
	c.Amends, c.AmendsReason = entries, &reason
}

// The amendments of a criterion have one shape: another one makes the
// package invalid, with one schema error that names the field.
func TestValidate_RefusesAMalformedAmendment(t *testing.T) {
	entries := func(n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = fmt.Sprintf("05:REQ-1.%d", i+1)
		}
		return out
	}
	for name, tc := range map[string]struct {
		amends any
		reason any
		valid  bool
	}{
		"an id of one digit":      {[]any{"5:REQ-1.1"}, "r", false},
		"a dash for the colon":    {[]any{"05-REQ-1.1"}, "r", false},
		"a requirement":           {[]any{"05:REQ-1"}, "r", false},
		"no entry":                {[]any{}, "r", false},
		"20 entries":              {entries(20), "r", true},
		"21 entries":              {entries(21), "r", false},
		"an entry twice":          {[]any{"05:REQ-1.1", "05:REQ-1.1"}, "r", false},
		"an empty reason":         {[]any{"05:REQ-1.1"}, "", false},
		"a reason of 500":         {[]any{"05:REQ-1.1"}, strings.Repeat("a", 500), true},
		"a reason of 501":         {[]any{"05:REQ-1.1"}, strings.Repeat("a", 501), false},
		"amends without a reason": {[]any{"05:REQ-1.1"}, nil, false},
		"a reason without amends": {nil, "r", false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := copyFixture(t, fixtureValidSpec)
			path := filepath.Join(dir, RequirementsFileName)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]any
			if err := json.Unmarshal(data, &m); err != nil {
				t.Fatal(err)
			}
			c := m["requirements"].([]any)[0].(map[string]any)["criteria"].([]any)[0].(map[string]any)
			if tc.amends != nil {
				c["amends"] = tc.amends
			}
			if tc.reason != nil {
				c["amends_reason"] = tc.reason
			}
			if data, err = json.MarshalIndent(m, "", "  "); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
			v := loadFixture(t, dir).Validate()
			if tc.valid {
				if !v.Valid {
					t.Fatalf("errors %v; want valid", v.Errors)
				}
				return
			}
			if v.Valid || len(v.Errors) != 1 {
				t.Fatalf("valid %v, errors %v; want one error", v.Valid, v.Errors)
			}
			if e := v.Errors[0]; e.Check != "json_schema" || e.Artifact != RequirementsFileName || !strings.Contains(e.Message, "amends") {
				t.Errorf("error %+v; want a json_schema error of %s that names amends", e, RequirementsFileName)
			}
		})
	}
}

// A criterion amends a criterion of a package it depends on, directly or
// transitively, or of an archived one: anything else is an error of the
// amending package that names the criterion and the entry.
func TestValidateCrossSpec_HoldsAnAmendmentToAnEarlierCriterion(t *testing.T) {
	build := func(id string, deps ...string) *Spec {
		s := loadFixture(t, fixtureValidSpec)
		s.SpecID = id
		s.Tasks.Dependencies = nil
		for _, d := range deps {
			s.Tasks.Dependencies = append(s.Tasks.Dependencies, Dependency{Spec: d, Reason: "needs " + d})
		}
		return s
	}
	for entry, wantError := range map[string]bool{
		"06:REQ-1.1": false, // direct
		"05:REQ-1.1": false, // transitive
		"03:REQ-1.1": false, // archived
		"08:REQ-1.1": true,  // no dependency
		"06:REQ-9.9": true,  // no such criterion
		"07:REQ-1.2": true,  // itself
		"99:REQ-1.1": true,  // no package
	} {
		t.Run(entry, func(t *testing.T) {
			s05, s06, s07, s08 := build("05"), build("06", "05"), build("07", "06"), build("08")
			amend(s07, entry)
			graph := &DependencyGraph{Edges: []DependencyEdge{{FromSpec: "06", ToSpec: "05"}, {FromSpec: "07", ToSpec: "06"}}}
			result := ValidateCrossSpec([]*Spec{s05, s06, s07, s08}, graph, build("03"))
			var found []ValidationEntry
			for _, e := range result.Errors {
				if e.Check == "cross_spec_amends_target" {
					found = append(found, e)
				}
			}
			if !wantError {
				if len(found) != 0 {
					t.Errorf("errors %v; want none", found)
				}
				return
			}
			if len(found) != 1 {
				t.Fatalf("errors %v; want one cross_spec_amends_target", result.Errors)
			}
			if e := found[0]; e.EntityID != "07" || e.Artifact != RequirementsFileName || !strings.Contains(e.Message, "REQ-1.1") || !strings.Contains(e.Message, entry) {
				t.Errorf("error %+v; want one of 07 on %s naming REQ-1.1 and %s", e, RequirementsFileName, entry)
			}
		})
	}
}
