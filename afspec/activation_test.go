package afspec

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

// activatedCopy is a copy of the valid fixture, activated through Transition,
// so that its progress.json holds the activation record.
func activatedCopy(t *testing.T) string {
	t.Helper()
	dir := copyFixture(t, fixtureValidSpec)
	if _, err := loadFixture(t, dir).Transition("active", dir); err != nil {
		t.Fatalf("Transition = %v", err)
	}
	return dir
}

// editFrontmatter replaces what pattern matches in the package's prd.md.
func editFrontmatter(t *testing.T, dir, pattern, with string) {
	t.Helper()
	path := filepath.Join(dir, "prd.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(pattern)
	if !re.Match(data) {
		t.Fatalf("%s matches nothing in %s", pattern, path)
	}
	if err := os.WriteFile(path, re.ReplaceAll(data, []byte(with)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTransition_RecordsWhatThePackageWasActivatedWith(t *testing.T) {
	dir := activatedCopy(t)
	spec := loadFixture(t, dir)
	a := spec.Activation
	if a == nil {
		t.Fatal("the activated package read back holds no activation record")
	}
	if spec.IntentHash == nil || a.IntentHash != *spec.IntentHash || a.Profile != ActivationProfileFull ||
		len(a.ContractHash) != len(ContractFiles) || !slices.Equal(spec.ContractDrift(), nil) {
		t.Errorf("record = %+v; want the frontmatter's hashes and the full profile", a)
	}
	if drift := spec.ActivationDrift(); drift != nil {
		t.Errorf("ActivationDrift = %v on a package nobody edited", drift)
	}

	// A task move writes the progress file again, and the record with it.
	spec.Progress = spec.ResetTaskStates(nil)
	if err := spec.SaveProgress(dir); err != nil {
		t.Fatalf("SaveProgress = %v", err)
	}
	if loadFixture(t, dir).Activation == nil {
		t.Error("a save of the progress dropped the activation record")
	}
}

// Each of these edits of the frontmatter switches a check off without
// touching a contract file; the record names it, and the package takes no
// write and no lifecycle move until it is undone.
func TestActivationDrift_NamesTheFrontmatterFieldThatChanged(t *testing.T) {
	for name, tc := range map[string]struct {
		pattern, with string
		want          []string
		move          string
	}{
		"the status set back to draft": {`status: "?active"?`, `status: "draft"`, []string{ActivationFieldStatus}, "active"},
		"a lite profile added":         {`schema_version: 3`, "schema_version: 3\nprofile: \"lite\"", []string{ActivationFieldProfile}, "sealed"},
		"the intent hash emptied":      {`intent_hash: .*`, `intent_hash: null`, []string{ActivationFieldIntentHash}, "sealed"},
		"the contract hash removed":    {`contract_hash:\n(  .*\n)+`, ``, []string{ActivationFieldContractHash}, "sealed"},
		"a contract hash replaced": {`(requirements\.json: )"[0-9a-f]{64}"`, `$1"` + "0000000000000000000000000000000000000000000000000000000000000000" + `"`,
			[]string{ActivationFieldContractHash}, "sealed"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := activatedCopy(t)
			editFrontmatter(t, dir, tc.pattern, tc.with)
			spec, err := LoadSpec(dir)
			if err != nil {
				t.Fatalf("LoadSpec = %v", err)
			}
			if got := spec.ActivationDrift(); !slices.Equal(got, tc.want) {
				t.Fatalf("ActivationDrift = %v; want %v", got, tc.want)
			}
			before := treeOf(t, dir)
			var refused *LifecycleError
			if err := spec.SaveProgress(dir); !errors.As(err, &refused) {
				t.Errorf("SaveProgress = %v; want a lifecycle refusal", err)
			}
			if err := spec.Save(dir); !errors.As(err, &refused) {
				t.Errorf("Save = %v; want a lifecycle refusal", err)
			}
			if _, err := spec.Transition(tc.move, dir); !errors.As(err, &refused) {
				t.Errorf("Transition to %s = %v; want a lifecycle refusal", tc.move, err)
			}
			if !sameTree(before, treeOf(t, dir)) {
				t.Errorf("a refused call wrote: %v", changedFiles(before, treeOf(t, dir)))
			}
		})
	}
}

// A package activated before the record was kept has none, and is judged as
// it was: nothing is reported for it.
func TestActivationDrift_IsNilWithoutARecord(t *testing.T) {
	dir := activatedCopy(t)
	editProgress(t, filepath.Join(dir, ProgressFileName), func(p *ProgressV3Json) { p.Activation = nil })
	editFrontmatter(t, dir, `contract_hash:\n(  .*\n)+`, ``)
	spec := loadFixture(t, dir)
	if spec.Activation != nil || spec.ActivationDrift() != nil {
		t.Errorf("record %+v, drift %v; want neither", spec.Activation, spec.ActivationDrift())
	}
}
