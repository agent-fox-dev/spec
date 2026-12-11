package afspec

import (
	"fmt"
	"maps"
	"strings"
)

// The names ActivationDrift gives the frontmatter fields an activation fixes.
const (
	ActivationFieldStatus       = "status"
	ActivationFieldProfile      = "profile"
	ActivationFieldIntentHash   = "intent_hash"
	ActivationFieldContractHash = "contract_hash"
)

// clone returns a copy of the record that shares nothing with it, nil for nil.
func (a *Activation) clone() *Activation {
	if a == nil {
		return nil
	}
	out := *a
	out.ContractHash = maps.Clone(a.ContractHash)
	return &out
}

// profile is the package's profile with the default written out: full for a
// frontmatter that names none.
func (s *Spec) profile() string {
	if s.IsLite() {
		return ProfileLite
	}
	return ProfileFull
}

// ActivationDrift names, in the order status, profile, intent_hash,
// contract_hash, each field of the PRD frontmatter that no longer says what
// the package was activated with, as progress.json records it: a status set
// back to draft, another profile, and a hash that is gone or another. Each of
// them switches a check off without touching a contract file: a lite package
// has no integration task, a package without a contract hash closes its tasks
// without evidence, one without an intent hash takes any intent, and a draft
// takes any edit (ADR 36). It is nil for a package with no record, which is a
// draft or was activated before the record was kept, and for one that agrees
// with it.
func (s *Spec) ActivationDrift() []string {
	if s == nil || s.Activation == nil {
		return nil
	}
	var out []string
	if s.Status == string(PrdFrontmatterV3JsonStatusDraft) {
		out = append(out, ActivationFieldStatus)
	}
	if s.profile() != string(s.Activation.Profile) {
		out = append(out, ActivationFieldProfile)
	}
	if s.IntentHash == nil || *s.IntentHash != s.Activation.IntentHash {
		out = append(out, ActivationFieldIntentHash)
	}
	if !maps.Equal(s.ContractHash, map[string]string(s.Activation.ContractHash)) {
		out = append(out, ActivationFieldContractHash)
	}
	return out
}

// activationError is the refusal of a write or a lifecycle move of a package
// whose frontmatter drifted from its activation record, nil when it has not.
func (s *Spec) activationError() error {
	fields := s.ActivationDrift()
	if len(fields) == 0 {
		return nil
	}
	msg := fmt.Sprintf("activation drift detected: the frontmatter no longer says what the package was activated with (%s)",
		strings.Join(fields, ", "))
	return &LifecycleError{Msg: msg, Err: &SpecError{Msg: msg}}
}
