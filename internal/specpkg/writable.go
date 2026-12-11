package specpkg

import "github.com/agent-fox-dev/spec/afspec"

// IntentDrift reports whether the intent of an active package has been changed
// since it was activated: its status is active, it has an intent_hash, and the
// hash of its PRD's ## Intent section either cannot be computed (the section is
// gone) or is another. It is the rule by which the library refuses to save an
// active package, so a caller learns here why. A nil package has not drifted.
func IntentDrift(spec *afspec.Spec) bool {
	if spec == nil || spec.Status != string(afspec.PrdFrontmatterV3JsonStatusActive) || spec.IntentHash == nil {
		return false
	}
	hash, err := afspec.ComputeIntentHash(spec.PRDBody)
	return err != nil || hash != *spec.IntentHash
}

// ContractDrift names the contract files of an active package that no longer
// hash to the contract_hash it was activated with, in the order of
// afspec.ContractFiles; nil for a package that is not active, has no
// contract_hash, or matches it. speca refuses the package's task changes and
// its sealing while the list is not empty (ADR 26).
func ContractDrift(spec *afspec.Spec) []string {
	if spec == nil || spec.Status != string(afspec.PrdFrontmatterV3JsonStatusActive) {
		return nil
	}
	return spec.ContractDrift()
}

// ActivationDrift names the fields of the package's frontmatter that no longer
// say what it was activated with, as progress.json records it (status,
// profile, intent_hash, contract_hash); nil for a package with no record or
// one that agrees with it. speca refuses the package's task changes and its
// lifecycle moves while the list is not empty (ADR 36).
func ActivationDrift(spec *afspec.Spec) []string { return spec.ActivationDrift() }

// Writable reports whether a package can take a write: its frontmatter says
// what it was activated with, and it is a draft, or it is
// active and neither its intent nor its contract has drifted. A sealed, superseded or archived package
// cannot, and neither can an active one whose intent drifted. speca's task form
// accepts only a writable package, and its report and specr's next suggest a
// claim only for one, so the two ask this one question. (The status form moves a
// package through the lifecycle, which includes the ones that cannot take a task
// change.) A nil package cannot.
func Writable(spec *afspec.Spec) bool {
	if spec == nil || len(ActivationDrift(spec)) > 0 {
		return false
	}
	switch spec.Status {
	case string(afspec.PrdFrontmatterV3JsonStatusDraft):
		return true
	case string(afspec.PrdFrontmatterV3JsonStatusActive):
		return !IntentDrift(spec) && len(ContractDrift(spec)) == 0
	}
	return false
}
